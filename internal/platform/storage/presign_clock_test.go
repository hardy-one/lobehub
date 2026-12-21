package storage

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

const (
	awsVectorAccessKey = "TESTACCESSKEY000001"
	awsVectorSecretKey = "test-secret-key-for-sigv4-vector-0001"
	awsVectorSignature = "354a0a678c04e4b969cbbed05dbd6562b789379c3d9324d988d6afcdd7da470c"
)

func TestPresignGetMatchesFixedVector(t *testing.T) {
	signingTime := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	cfg := Config{
		AccessKeyID:     awsVectorAccessKey,
		SecretAccessKey: awsVectorSecretKey,
		Endpoint:        "https://s3.amazonaws.com",
		Bucket:          "examplebucket",
		Region:          "us-east-1",
		Clock:           func() time.Time { return signingTime },
	}

	client, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	signed, err := client.PresignGet(context.Background(), "test.txt", PresignGetOptions{
		Expires: 24 * time.Hour,
	})
	if err != nil {
		t.Fatalf("PresignGet: %v", err)
	}

	parsed, err := url.Parse(signed)
	if err != nil {
		t.Fatalf("parse signed URL: %v", err)
	}
	if parsed.Scheme != "https" || parsed.Host != "examplebucket.s3.amazonaws.com" ||
		parsed.Path != "/test.txt" {
		t.Fatalf("signed URL target = %s", signed)
	}
	query := parsed.Query()
	if got := query.Get("X-Amz-Algorithm"); got != "AWS4-HMAC-SHA256" {
		t.Fatalf("X-Amz-Algorithm = %q", got)
	}
	if got := query.Get("X-Amz-Credential"); got !=
		awsVectorAccessKey+"/20130524/us-east-1/s3/aws4_request" {
		t.Fatalf("X-Amz-Credential = %q", got)
	}
	if got := query.Get("X-Amz-Date"); got != "20130524T000000Z" {
		t.Fatalf("X-Amz-Date = %q", got)
	}
	if got := query.Get("X-Amz-Expires"); got != "86400" {
		t.Fatalf("X-Amz-Expires = %q", got)
	}
	if got := query.Get("X-Amz-SignedHeaders"); got != "host" {
		t.Fatalf("X-Amz-SignedHeaders = %q", got)
	}
	if got := query.Get("X-Amz-Signature"); got != awsVectorSignature {
		t.Fatalf("X-Amz-Signature = %q, want %q", got, awsVectorSignature)
	}
	if strings.Contains(signed, awsVectorSecretKey) {
		t.Fatal("signed URL leaked the secret access key")
	}
}

func TestPresignClockInjectionIsDeterministic(t *testing.T) {
	signingTime := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	cfg := Config{
		AccessKeyID:     "test-access",
		SecretAccessKey: "test-secret",
		Endpoint:        "https://s3.example.com",
		Bucket:          "bucket",
		Region:          "eu-west-1",
		ForcePathStyle:  true,
		Clock:           func() time.Time { return signingTime },
	}
	presigner, err := NewPresigner(cfg)
	if err != nil {
		t.Fatalf("NewPresigner: %v", err)
	}
	credentials := Credentials{
		AccessKeyID:     cfg.AccessKeyID,
		SecretAccessKey: cfg.SecretAccessKey,
	}

	first, err := presigner.PresignGet(
		context.Background(), "files/拼贴 动画.mp4",
		PresignGetOptions{Expires: time.Hour, ContentDisposition: AttachmentDisposition("拼贴 动画.mp4")},
		credentials,
	)
	if err != nil {
		t.Fatalf("PresignGet first: %v", err)
	}
	second, err := presigner.PresignGet(
		context.Background(), "files/拼贴 动画.mp4",
		PresignGetOptions{Expires: time.Hour, ContentDisposition: AttachmentDisposition("拼贴 动画.mp4")},
		credentials,
	)
	if err != nil {
		t.Fatalf("PresignGet second: %v", err)
	}
	if first != second {
		t.Fatalf("same injected clock produced different URLs:\n%s\n%s", first, second)
	}

	parsed, err := url.Parse(first)
	if err != nil {
		t.Fatalf("parse signed URL: %v", err)
	}
	if parsed.Query().Get("X-Amz-Date") != "20261221T120000Z" ||
		parsed.Query().Get("X-Amz-Expires") != "3600" {
		t.Fatalf("clock/expiry query = %v", parsed.Query())
	}
	if got := parsed.Query().Get("response-content-disposition"); got !=
		"attachment; filename*=UTF-8''%E6%8B%BC%E8%B4%B4%20%E5%8A%A8%E7%94%BB.mp4" {
		t.Fatalf("response-content-disposition = %q", got)
	}

	signingTime = signingTime.Add(time.Second)
	next, err := presigner.PresignGet(
		context.Background(), "files/拼贴 动画.mp4",
		PresignGetOptions{Expires: time.Hour, ContentDisposition: AttachmentDisposition("拼贴 动画.mp4")},
		credentials,
	)
	if err != nil {
		t.Fatalf("PresignGet next: %v", err)
	}
	if next == first {
		t.Fatal("advancing the injected clock did not change the signature")
	}
}

func TestPresignPutUsesInjectedClockAndACL(t *testing.T) {
	signingTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	cfg := Config{
		AccessKeyID:       "access",
		SecretAccessKey:   "secret",
		Endpoint:          "https://s3.example.com",
		Bucket:            "bucket",
		Region:            "us-east-1",
		ForcePathStyle:    true,
		SetACL:            true,
		UploadURLExpireIn: 60 * time.Second,
		Clock:             func() time.Time { return signingTime },
	}
	client, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	upload, err := client.PresignPut(context.Background(), "files/a.txt", PresignPutOptions{
		ContentLength: 12,
	})
	if err != nil {
		t.Fatalf("PresignPut: %v", err)
	}
	parsed, err := url.Parse(upload.URL)
	if err != nil {
		t.Fatalf("parse presigned PUT: %v", err)
	}
	if upload.Method != http.MethodPut ||
		parsed.Query().Get("X-Amz-Date") != "20260102T030405Z" ||
		parsed.Query().Get("X-Amz-Expires") != "60" {
		t.Fatalf("presigned PUT = %+v, query=%v", upload, parsed.Query())
	}
	if upload.Headers.Get("X-Amz-Acl") != "public-read" {
		t.Fatalf("signed ACL header = %q, want public-read", upload.Headers.Get("X-Amz-Acl"))
	}

	privateUpload, err := client.PresignPut(context.Background(), "files/private.txt", PresignPutOptions{
		Private: true,
	})
	if err != nil {
		t.Fatalf("PresignPut private: %v", err)
	}
	if privateUpload.Headers.Get("X-Amz-Acl") != "" {
		t.Fatalf("private upload ACL header = %q, want empty", privateUpload.Headers.Get("X-Amz-Acl"))
	}
}

func TestPresignMissingCredentialsDoesNotLeakSecrets(t *testing.T) {
	cfg := Config{
		Endpoint: "https://s3.example.com",
		Bucket:   "bucket",
	}
	presigner, err := NewPresigner(cfg)
	if err != nil {
		t.Fatalf("NewPresigner: %v", err)
	}
	_, err = presigner.PresignGet(
		context.Background(), "secret-key.txt", PresignGetOptions{},
		Credentials{AccessKeyID: "ak_secret_value"},
	)
	if err == nil {
		t.Fatal("PresignGet succeeded without a secret access key")
	}
	for _, forbidden := range []string{"ak_secret_value", cfg.Endpoint, "secret-key.txt"} {
		if strings.Contains(err.Error(), forbidden) {
			t.Fatalf("error leaked %q: %v", forbidden, err)
		}
	}
	if !strings.Contains(err.Error(), EnvSecretAccessKey) {
		t.Fatalf("error should name the missing env key, got %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestStorageUsesInjectedHTTPClient(t *testing.T) {
	requests := 0
	httpClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.Method != http.MethodHead || req.URL.Path != "/bucket/folder/file.txt" {
			t.Fatalf("unexpected S3 request: %s %s", req.Method, req.URL.String())
		}
		headers := http.Header{}
		headers.Set("Content-Length", "12")
		headers.Set("Content-Type", "text/plain")
		headers.Set("ETag", `"injected-etag"`)
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     headers,
			Body:       io.NopCloser(strings.NewReader("")),
			Request:    req,
		}, nil
	})}
	cfg := Config{
		AccessKeyID:     "access",
		SecretAccessKey: "secret",
		Endpoint:        "http://127.0.0.1:1",
		Bucket:          "bucket",
		ForcePathStyle:  true,
		HTTPClient:      httpClient,
	}
	client, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	info, err := client.Head(context.Background(), "folder/file.txt")
	if err != nil {
		t.Fatalf("Head via injected HTTP client: %v", err)
	}
	if requests != 1 || info.Size != 12 || info.ContentType != "text/plain" ||
		info.ETag != "injected-etag" {
		t.Fatalf("Head result = %+v, requests=%d", info, requests)
	}
}
