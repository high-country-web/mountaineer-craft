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

	"os"
	"path"

	"time"
)

type archiveStore interface {
	check(context.Context) error
	upload(context.Context, string, func(int64, int64)) error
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
func (r *r2Store) upload(ctx context.Context, file string, progress func(int64, int64)) (err error) {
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
