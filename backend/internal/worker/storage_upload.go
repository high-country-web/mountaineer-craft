package worker

import (
	"context"
	"errors"
	"fmt"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"io"
	"log"
	"os"
	"path"
	"strings"
	"time"
)

type archiveStore interface {
	check(context.Context) error
	upload(context.Context, string, string, func(int64, int64)) error
}
type r2Store struct {
	client      *s3.Client
	bucket, key string
}

func newR2(c Config) *r2Store {
	return &r2Store{client: s3.New(s3.Options{Region: "auto", BaseEndpoint: aws.String("https://" + c.Account + ".r2.cloudflarestorage.com"), Credentials: credentials.NewStaticCredentialsProvider(c.AccessKey, c.Secret, ""), UsePathStyle: true, RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired, ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired}), bucket: c.Bucket, key: c.Key}
}
func (r *r2Store) check(ctx context.Context) error {
	_, err := r.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(r.bucket)})
	if err != nil {
		return fmt.Errorf("R2 bucket check: %w", err)
	}
	return nil
}

// Upload disk sections sequentially: constant memory, multipart support above 5 GiB,
// and the previous object remains live until CompleteMultipartUpload succeeds.
func (r *r2Store) uploadObject(ctx context.Context, file string, progress func(int64, int64)) (err error) {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	progress(0, info.Size())
	created, err := r.client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{Bucket: aws.String(r.bucket), Key: aws.String(r.key), ContentType: aws.String("application/zip"), ContentDisposition: aws.String(`attachment; filename="` + path.Base(r.key) + `"`), CacheControl: aws.String("private, no-store")})
	if err != nil {
		return fmt.Errorf("R2 create upload: %w", err)
	}
	if created.UploadId == nil {
		return errors.New("R2 returned no multipart upload ID")
	}
	complete := false
	defer func() {
		if !complete {
			cleanup, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			_, abortErr := r.client.AbortMultipartUpload(cleanup, &s3.AbortMultipartUploadInput{Bucket: aws.String(r.bucket), Key: aws.String(r.key), UploadId: created.UploadId})
			if abortErr != nil {
				err = errors.Join(err, fmt.Errorf("R2 abort upload: %w", abortErr))
			}
		}
	}()
	const partSize int64 = 64 << 20
	parts := []types.CompletedPart{}
	for offset := int64(0); offset < info.Size(); offset += partSize {
		size := min(partSize, info.Size()-offset)
		number := int32(len(parts) + 1)
		part, uploadErr := r.client.UploadPart(ctx, &s3.UploadPartInput{Bucket: aws.String(r.bucket), Key: aws.String(r.key), UploadId: created.UploadId, PartNumber: aws.Int32(number), Body: io.NewSectionReader(f, offset, size), ContentLength: aws.Int64(size)})
		if uploadErr != nil {
			return fmt.Errorf("R2 upload part %d: %w", number, uploadErr)
		}
		if part.ETag == nil {
			return errors.New("R2 returned no part ETag")
		}
		parts = append(parts, types.CompletedPart{ETag: part.ETag, PartNumber: aws.Int32(number)})
		progress(offset+size, info.Size())
	}
	_, err = r.client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{Bucket: aws.String(r.bucket), Key: aws.String(r.key), UploadId: created.UploadId, MultipartUpload: &types.CompletedMultipartUpload{Parts: parts}})
	if err != nil {
		return fmt.Errorf("R2 complete upload: %w", err)
	}
	complete = true
	return nil
}

// Clamp to the last day of the preceding month when that day doesn't exist.
func retentionCutoff(day time.Time) string {
	last := time.Date(day.Year(), day.Month(), 0, 0, 0, 0, 0, time.UTC)
	return last.AddDate(0, 0, min(day.Day(), last.Day())-last.Day()).Format(time.DateOnly)
}

func expiredNightly(key, prefix, cutoff string) bool {
	date, err := time.Parse(time.DateOnly, strings.TrimSuffix(strings.TrimPrefix(key, prefix), ".zip"))
	return err == nil && key == prefix+date.Format(time.DateOnly)+".zip" && date.Format(time.DateOnly) <= cutoff
}

func (r *r2Store) prune(ctx context.Context, prefix, cutoff string) error {
	pages := s3.NewListObjectsV2Paginator(r.client, &s3.ListObjectsV2Input{Bucket: aws.String(r.bucket), Prefix: aws.String(prefix)})
	var expired []string
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return err
		}
		for _, obj := range page.Contents {
			key := aws.ToString(obj.Key)
			if expiredNightly(key, prefix, cutoff) {
				expired = append(expired, key)
			}
		}
	}
	for _, key := range expired {
		if _, err := r.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(r.bucket), Key: aws.String(key)}); err != nil {
			return err
		}
	}
	return nil
}

func (r *r2Store) upload(ctx context.Context, file, nightly string, progress func(int64, int64)) error {
	if nightly == "" {
		return r.uploadObject(ctx, file, progress)
	}
	day, err := time.Parse(time.DateOnly, nightly)
	if err != nil {
		return err
	}
	dir, _ := path.Split(r.key)
	prefix := dir + "mountaineer-nightly/"
	archive := *r
	archive.key = prefix + nightly + ".zip"
	if err := archive.uploadObject(ctx, file, func(done, total int64) { progress(done, total*2) }); err != nil {
		return err
	}
	if err := r.uploadObject(ctx, file, func(done, total int64) { progress(total+done, total*2) }); err != nil {
		return err
	}
	// A cleanup failure should never cause a multi-gigabyte re-upload.
	if err := r.prune(ctx, prefix, retentionCutoff(day)); err != nil {
		log.Printf("[WARN] Nightly R2 cleanup failed (%T), will retry after next nightly upload", err)
	}
	return nil
}
