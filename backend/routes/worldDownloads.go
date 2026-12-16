package routes

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/gin-gonic/gin"
)

type worldArchive struct {
	Key       string    `json:"key"`
	Filename  string    `json:"filename"`
	SizeBytes int64     `json:"size_bytes"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (w *worldDownloads) download(c *gin.Context) {
	if w == nil {
		c.JSON(503, gin.H{"error": "downloads_unavailable"})
		return
	}
	var input struct {
		Key string `json:"key"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
	if c.ShouldBindJSON(&input) != nil || !w.validKey(input.Key) {
		c.JSON(400, gin.H{"error": "invalid_archive"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	object, err := w.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(w.bucket), Key: aws.String(input.Key)})
	if err != nil || object.ContentLength == nil || *object.ContentLength <= 0 {
		c.JSON(503, gin.H{"error": "downloads_unavailable"})
		return
	}
	url, err := s3.NewPresignClient(w.client).PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(w.bucket), Key: aws.String(input.Key),
		ResponseContentDisposition: aws.String(mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(input.Key)})),
	}, func(options *s3.PresignOptions) { options.Expires = 15 * time.Minute })
	if err != nil {
		c.JSON(503, gin.H{"error": "downloads_unavailable"})
		return
	}
	c.JSON(200, gin.H{"url": url.URL})
}

type worldDownloads struct {
	client *s3.Client
	bucket string
	prefix string
}

func newWorldDownloads() *worldDownloads {
	account := strings.TrimSpace(os.Getenv("R2_ACCOUNT_ID"))
	bucket := strings.TrimSpace(os.Getenv("R2_WORLD_BUCKET"))
	key := strings.TrimSpace(os.Getenv("R2_ACCESS_KEY_ID"))
	secret := strings.TrimSpace(os.Getenv("R2_SECRET_ACCESS_KEY"))
	if !regexp.MustCompile(`^[a-fA-F0-9]{32}$`).MatchString(account) || !regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`).MatchString(bucket) || key == "" || secret == "" {
		return nil
	}
	prefix := strings.Trim(strings.TrimSpace(os.Getenv("R2_WORLD_PREFIX")), "/")
	if prefix != "" {
		prefix += "/"
	}
	client := s3.New(s3.Options{
		Region: "auto", BaseEndpoint: aws.String("https://" + account + ".r2.cloudflarestorage.com"),
		Credentials: credentials.NewStaticCredentialsProvider(key, secret, ""), UsePathStyle: true,
		HTTPClient: &http.Client{Timeout: 12 * time.Second},
	})
	return &worldDownloads{client: client, bucket: bucket, prefix: prefix}
}

func (w *worldDownloads) validKey(key string) bool {
	return !strings.HasPrefix(key, w.prefix+"mountaineer-nightly/") && strings.HasPrefix(key, w.prefix) && len(key) > len(w.prefix) && len(key) <= 1024 && strings.HasSuffix(strings.ToLower(key), ".zip") && !strings.ContainsAny(key, "\r\n\\") && path.Clean(key) == key && !strings.HasPrefix(key, "/") && !strings.HasPrefix(key, "../")
}

// Entitlements are checked independently of the UI on every library request.
func (b *billingService) requireDownloadPurchase() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		user := c.MustGet("discord_session").(discordSession).User.ID
		unlocked, err := b.store.unlocked(ctx, b.namespace+"downloads:"+user)
		if err != nil {
			c.AbortWithStatusJSON(503, gin.H{"error": "billing_unavailable"})
			return
		}
		if !unlocked {
			c.AbortWithStatusJSON(403, gin.H{"error": "purchase_required"})
			return
		}
		c.Next()
	}
}

func (w *worldDownloads) library(c *gin.Context, sandbox bool) {

	if w == nil {
		c.JSON(200, gin.H{"configured": false, "sandbox": sandbox, "archives": []worldArchive{}})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	archives, err := w.listArchives(ctx)
	if err != nil {
		c.JSON(503, gin.H{"error": "downloads_unavailable"})
		return
	}
	sort.Slice(archives, func(i, j int) bool {
		if archives[i].UpdatedAt.Equal(archives[j].UpdatedAt) {
			return archives[i].Key < archives[j].Key
		}
		return archives[i].UpdatedAt.After(archives[j].UpdatedAt)
	})
	c.JSON(200, gin.H{"configured": true, "sandbox": sandbox, "archives": archives})
}

func (w *worldDownloads) listArchives(ctx context.Context) ([]worldArchive, error) {
	archives := []worldArchive{}
	pages := s3.NewListObjectsV2Paginator(w.client, &s3.ListObjectsV2Input{Bucket: aws.String(w.bucket), Prefix: aws.String(w.prefix)})
	for count := 0; pages.HasMorePages(); count++ {
		// Keep a request bounded; never return an incomplete library as complete.
		if count >= 10 {
			return nil, errors.New("world library exceeds page limit")
		}
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, object := range page.Contents {
			if object.Key == nil || !w.validKey(*object.Key) || object.Size == nil || *object.Size <= 0 || object.LastModified == nil {
				continue
			}
			archives = append(archives, worldArchive{Key: *object.Key, Filename: path.Base(*object.Key), SizeBytes: *object.Size, UpdatedAt: object.LastModified.UTC()})
		}
	}
	return archives, nil
}
