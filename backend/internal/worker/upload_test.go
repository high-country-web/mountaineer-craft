package worker

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestMultipartUploadCompletesOrAborts(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "complete", true: "abort"}[fail], func(t *testing.T) {
			completed, aborted, parts := false, false, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == "POST" && r.URL.Query().Has("uploads"):
					w.Header().Set("Content-Type", "application/xml")
					io.WriteString(w, `<InitiateMultipartUploadResult><UploadId>upload-1</UploadId></InitiateMultipartUploadResult>`)
				case r.Method == "PUT":
					parts++
					io.Copy(io.Discard, r.Body)
					if fail {
						w.WriteHeader(403)
						io.WriteString(w, `<Error><Code>AccessDenied</Code></Error>`)
						return
					}
					w.Header().Set("ETag", `"part-1"`)
				case r.Method == "POST" && r.URL.Query().Get("uploadId") == "upload-1":
					completed = true
					io.WriteString(w, `<CompleteMultipartUploadResult><ETag>complete</ETag></CompleteMultipartUploadResult>`)
				case r.Method == "DELETE":
					aborted = true
					w.WriteHeader(204)
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					w.WriteHeader(400)
				}
			}))
			defer server.Close()
			store := &r2Store{client: s3.New(s3.Options{Region: "auto", BaseEndpoint: aws.String(server.URL), UsePathStyle: true, Credentials: credentials.NewStaticCredentialsProvider("test", "test", ""), RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired, ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired}), bucket: "worlds", key: "worlds/mountaineer-latest.zip"}
			file := filepath.Join(t.TempDir(), "world.zip")
			if err := os.WriteFile(file, []byte("zip contents"), 0600); err != nil {
				t.Fatal(err)
			}
			err := store.upload(context.Background(), file)
			if (err != nil) != fail || completed == fail || aborted != fail || parts != 1 {
				t.Fatalf("err=%v complete=%t abort=%t parts=%d", err, completed, aborted, parts)
			}
		})
	}
}

func TestCancellationDuringCaptureStillRestartsMinecraft(t *testing.T) {
	b, p, _ := prepareBackup(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.onStop = cancel
	if err := b.capture(ctx, "/plugins"); err == nil {
		t.Fatal("expected canceled capture")
	}
	if p.power != "running" || b.state.RestartNeeded {
		t.Fatal("cancellation skipped independent restart recovery")
	}
}
