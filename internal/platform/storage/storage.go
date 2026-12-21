// Package storage provides the S3-compatible object storage client for the
// native backend. Configuration semantics mirror the frozen TypeScript baseline
// in packages/env/src/file.ts and apps/server/src/modules/S3/index.ts.
package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go/middleware"
)

// Environment variable names matching packages/env/src/file.ts.
const (
	EnvAccessKeyID        = "S3_ACCESS_KEY_ID"
	EnvSecretAccessKey    = "S3_SECRET_ACCESS_KEY"
	EnvSessionToken       = "S3_SESSION_TOKEN"
	EnvEndpoint           = "S3_ENDPOINT"
	EnvInternalEndpoint   = "S3_INTERNAL_ENDPOINT"
	EnvRegion             = "S3_REGION"
	EnvBucket             = "S3_BUCKET"
	EnvEnablePathStyle    = "S3_ENABLE_PATH_STYLE"
	EnvSetACL             = "S3_SET_ACL"
	EnvPreviewURLExpire   = "S3_PREVIEW_URL_EXPIRE_IN"
	EnvPublicDomain       = "S3_PUBLIC_DOMAIN"
	EnvLegacyPublicDomain = "NEXT_PUBLIC_S3_DOMAIN"
)

const (
	// DefaultRegion matches the baseline S3 client default.
	DefaultRegion = "us-east-1"
	// DefaultPreviewURLExpiry matches the S3_PREVIEW_URL_EXPIRE_IN default (7200s).
	DefaultPreviewURLExpiry = 7200 * time.Second
	// DefaultUploadURLExpiry matches the baseline presigned upload expiry (3600s).
	DefaultUploadURLExpiry = 3600 * time.Second

	maxListKeys = int32(1000)
)

// ErrContentLengthRequired is returned when streaming a non-seekable body
// without a known ContentLength. S3 cannot sign or delimit such an upload.
var ErrContentLengthRequired = errors.New("storage: content length is required for non-seekable uploads")

// Config is the S3 client configuration. The zero value is not usable: Endpoint,
// Bucket, AccessKeyID and SecretAccessKey are required. Region and expiry
// durations receive baseline defaults when omitted.
type Config struct {
	AccessKeyID        string
	SecretAccessKey    string
	SessionToken       string
	Endpoint           string
	InternalEndpoint   string
	Region             string
	Bucket             string
	ForcePathStyle     bool
	SetACL             bool
	PreviewURLExpireIn time.Duration
	UploadURLExpireIn  time.Duration
	PublicDomain       string
	// Clock supplies the signing timestamp for presigned URLs. It defaults to
	// time.Now; tests and callers that need deterministic signatures inject a
	// fixed clock.
	Clock func() time.Time
	// HTTPClient optionally replaces the HTTP client used for S3 requests.
	// Presigned URL generation itself performs no network I/O.
	HTTPClient *http.Client
}

// ConfigFromEnv reads the S3_* variables using the baseline semantics:
//   - S3_ENABLE_PATH_STYLE and S3_SET_ACL are true only when exactly "1";
//   - S3_REGION defaults to us-east-1;
//   - S3_PREVIEW_URL_EXPIRE_IN is seconds, defaulting to 7200;
//   - S3_PUBLIC_DOMAIN falls back to the deprecated NEXT_PUBLIC_S3_DOMAIN.
func ConfigFromEnv() Config {
	publicDomain := os.Getenv(EnvPublicDomain)
	if publicDomain == "" {
		publicDomain = os.Getenv(EnvLegacyPublicDomain)
	}

	return Config{
		AccessKeyID:        os.Getenv(EnvAccessKeyID),
		SecretAccessKey:    os.Getenv(EnvSecretAccessKey),
		Endpoint:           os.Getenv(EnvEndpoint),
		InternalEndpoint:   os.Getenv(EnvInternalEndpoint),
		Region:             os.Getenv(EnvRegion),
		Bucket:             os.Getenv(EnvBucket),
		ForcePathStyle:     os.Getenv(EnvEnablePathStyle) == "1",
		SetACL:             os.Getenv(EnvSetACL) == "1",
		PreviewURLExpireIn: parseExpireSeconds(os.Getenv(EnvPreviewURLExpire), DefaultPreviewURLExpiry),
		UploadURLExpireIn:  DefaultUploadURLExpiry,
		PublicDomain:       publicDomain,
	}
}

// LoadConfigFromEnv reads and validates the S3 environment configuration.
func LoadConfigFromEnv() (Config, error) {
	cfg := ConfigFromEnv().withDefaults()
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Client is an S3 object storage client. Server-side operations use
// S3_INTERNAL_ENDPOINT when configured, while presigned URLs always use the
// public S3_ENDPOINT, matching the baseline S3 class.
type Client struct {
	cfg       Config
	client    *s3.Client
	presigner *Presigner
}

// ObjectInfo describes a stored object.
type ObjectInfo struct {
	Key         string
	Size        int64
	ContentType string
	ETag        string
}

// PutOptions controls an object upload.
type PutOptions struct {
	ContentType   string
	CacheControl  string
	ContentLength int64
	// Private prevents the public-read ACL even when S3_SET_ACL is enabled.
	Private bool
}

// GetOptions controls an object download.
type GetOptions struct {
	// Range is an optional RFC 7233 byte range, e.g. "bytes=0-99".
	Range string
}

// New creates a client from cfg.
func New(cfg Config) (*Client, error) {
	cfg = cfg.withDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}

	baseAWS := aws.Config{
		Region:                     cfg.Region,
		Credentials:                credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, cfg.SessionToken),
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
	if cfg.HTTPClient != nil {
		baseAWS.HTTPClient = cfg.HTTPClient
	}

	newS3Client := func(endpoint string) *s3.Client {
		return s3.NewFromConfig(baseAWS, func(options *s3.Options) {
			options.BaseEndpoint = aws.String(endpoint)
			options.UsePathStyle = cfg.ForcePathStyle
			// Matches the baseline requestChecksumCalculation/responseChecksumValidation
			// "WHEN_REQUIRED" settings for R2 and other S3-compatible stores.
			options.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
			options.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
		})
	}

	serverClient := newS3Client(cfg.Endpoint)
	if cfg.InternalEndpoint != "" && cfg.InternalEndpoint != cfg.Endpoint {
		serverClient = newS3Client(cfg.InternalEndpoint)
	}

	presigner, err := NewPresigner(cfg)
	if err != nil {
		return nil, err
	}

	return &Client{
		cfg:       cfg,
		client:    serverClient,
		presigner: presigner,
	}, nil
}

// NewFromEnv creates a client from the process environment.
func NewFromEnv() (*Client, error) {
	cfg, err := LoadConfigFromEnv()
	if err != nil {
		return nil, err
	}
	return New(cfg)
}

// Put uploads body to key. Seekable bodies are signed with their SHA-256
// payload hash. Non-seekable bodies are streamed with unsigned-payload signing
// and therefore require ContentLength to be set.
func (c *Client) Put(ctx context.Context, key string, body io.Reader, opts PutOptions) error {
	if key == "" {
		return errors.New("storage: object key is required")
	}
	if body == nil {
		return errors.New("storage: object body is required")
	}
	if opts.ContentLength < 0 {
		return errors.New("storage: content length must not be negative")
	}

	input := &s3.PutObjectInput{
		Bucket: aws.String(c.cfg.Bucket),
		Key:    aws.String(key),
		Body:   body,
	}
	if c.cfg.SetACL && !opts.Private {
		input.ACL = types.ObjectCannedACLPublicRead
	}
	if opts.ContentType != "" {
		input.ContentType = aws.String(opts.ContentType)
	}
	if opts.CacheControl != "" {
		input.CacheControl = aws.String(opts.CacheControl)
	}
	if opts.ContentLength > 0 {
		input.ContentLength = aws.Int64(opts.ContentLength)
	}

	var putOpts []func(*s3.Options)
	if _, seekable := body.(io.Seeker); !seekable {
		if opts.ContentLength <= 0 {
			return ErrContentLengthRequired
		}
		// The SDK's payload-hash middleware reads the whole body and rewinds
		// it, which fails for a stream. Swap it for signed unsigned-payload
		// mode so the body can be forwarded chunk by chunk.
		putOpts = append(putOpts, s3.WithAPIOptions(func(stack *middleware.Stack) error {
			return v4.SwapComputePayloadSHA256ForUnsignedPayloadMiddleware(stack)
		}))
	}

	if _, err := c.client.PutObject(ctx, input, putOpts...); err != nil {
		return classifyStorageError("put", key, err)
	}
	return nil
}

// Get streams an object. The caller must close the returned reader.
func (c *Client) Get(ctx context.Context, key string, opts GetOptions) (io.ReadCloser, error) {
	if key == "" {
		return nil, errors.New("storage: object key is required")
	}

	input := &s3.GetObjectInput{
		Bucket: aws.String(c.cfg.Bucket),
		Key:    aws.String(key),
	}
	if opts.Range != "" {
		input.Range = aws.String(opts.Range)
	}

	out, err := c.client.GetObject(ctx, input)
	if err != nil {
		return nil, classifyStorageError("get", key, err)
	}
	if out.Body == nil {
		return nil, fmt.Errorf("storage: get %q: response has no body", key)
	}
	return out.Body, nil
}

// Delete removes an object. Deleting a missing object is not an error, matching
// S3 semantics.
func (c *Client) Delete(ctx context.Context, key string) error {
	if key == "" {
		return errors.New("storage: object key is required")
	}
	if _, err := c.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(c.cfg.Bucket),
		Key:    aws.String(key),
	}); err != nil {
		return classifyStorageError("delete", key, err)
	}
	return nil
}

// Head returns object metadata.
func (c *Client) Head(ctx context.Context, key string) (ObjectInfo, error) {
	if key == "" {
		return ObjectInfo{}, errors.New("storage: object key is required")
	}
	out, err := c.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(c.cfg.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return ObjectInfo{}, classifyStorageError("head", key, err)
	}
	return ObjectInfo{
		Key:         key,
		Size:        aws.ToInt64(out.ContentLength),
		ContentType: aws.ToString(out.ContentType),
		ETag:        unquoteETag(aws.ToString(out.ETag)),
	}, nil
}

// List returns up to limit objects under prefix, in S3's lexical order.
func (c *Client) List(ctx context.Context, prefix string, limit int32) ([]ObjectInfo, error) {
	if limit <= 0 {
		limit = maxListKeys
	}
	if limit > maxListKeys {
		limit = maxListKeys
	}
	out, err := c.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket:  aws.String(c.cfg.Bucket),
		Prefix:  aws.String(prefix),
		MaxKeys: aws.Int32(limit),
	})
	if err != nil {
		return nil, classifyStorageError("list prefix", prefix, err)
	}

	objects := make([]ObjectInfo, 0, len(out.Contents))
	for _, object := range out.Contents {
		if object.Key == nil {
			continue
		}
		objects = append(objects, ObjectInfo{
			Key:  aws.ToString(object.Key),
			Size: aws.ToInt64(object.Size),
			ETag: unquoteETag(aws.ToString(object.ETag)),
		})
	}
	return objects, nil
}

// PublicURL returns the stable public URL for key when S3_SET_ACL and
// S3_PUBLIC_DOMAIN are configured, mirroring the baseline getFullFileUrl.
// It returns an empty string when public URLs are not configured.
func (c *Client) PublicURL(key string) string {
	if !c.cfg.SetACL || c.cfg.PublicDomain == "" {
		return ""
	}
	base := strings.TrimRight(c.cfg.PublicDomain, "/")
	key = strings.TrimLeft(key, "/")
	if c.cfg.ForcePathStyle {
		return base + "/" + c.cfg.Bucket + "/" + key
	}
	return base + "/" + key
}

func (c Config) withDefaults() Config {
	c.Endpoint = strings.TrimRight(c.Endpoint, "/")
	c.InternalEndpoint = strings.TrimRight(c.InternalEndpoint, "/")
	c.PublicDomain = strings.TrimRight(c.PublicDomain, "/")
	if c.Region == "" {
		c.Region = DefaultRegion
	}
	if c.PreviewURLExpireIn <= 0 {
		c.PreviewURLExpireIn = DefaultPreviewURLExpiry
	}
	if c.UploadURLExpireIn <= 0 {
		c.UploadURLExpireIn = DefaultUploadURLExpiry
	}
	return c
}

func (c Config) validate() error {
	var missing []string
	if c.AccessKeyID == "" {
		missing = append(missing, EnvAccessKeyID)
	}
	if c.SecretAccessKey == "" {
		missing = append(missing, EnvSecretAccessKey)
	}
	if c.Endpoint == "" {
		missing = append(missing, EnvEndpoint)
	}
	if c.Bucket == "" {
		missing = append(missing, EnvBucket)
	}
	if len(missing) > 0 {
		return fmt.Errorf("storage: missing required S3 configuration: %s", strings.Join(missing, ", "))
	}
	if err := validateEndpoint(EnvEndpoint, c.Endpoint); err != nil {
		return err
	}
	if c.InternalEndpoint != "" {
		if err := validateEndpoint(EnvInternalEndpoint, c.InternalEndpoint); err != nil {
			return err
		}
	}
	return nil
}

func (c Config) validatePresign() error {
	var missing []string
	if c.Endpoint == "" {
		missing = append(missing, EnvEndpoint)
	}
	if c.Bucket == "" {
		missing = append(missing, EnvBucket)
	}
	if len(missing) > 0 {
		return fmt.Errorf("storage: missing required S3 configuration: %s", strings.Join(missing, ", "))
	}
	return validateEndpoint(EnvEndpoint, c.Endpoint)
}

func validateEndpoint(name, raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return fmt.Errorf("storage: invalid %s %q", name, raw)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("storage: invalid %s scheme %q (want http or https)", name, parsed.Scheme)
	}
	return nil
}

func parseExpireSeconds(raw string, fallback time.Duration) time.Duration {
	if raw == "" {
		return fallback
	}
	seconds, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || seconds <= 0 {
		return fallback
	}
	return time.Duration(seconds) * time.Second
}

func unquoteETag(etag string) string {
	return strings.Trim(etag, "\"")
}

// AttachmentDisposition builds the RFC 5987 Content-Disposition used by the
// baseline download presigner.
func AttachmentDisposition(fileName string) string {
	if fileName == "" {
		fileName = "download"
	}
	return "attachment; filename*=UTF-8''" + encodeRFC5987(fileName)
}

func encodeRFC5987(value string) string {
	const hex = "0123456789ABCDEF"
	var builder strings.Builder
	for i := 0; i < len(value); i++ {
		character := value[i]
		if (character >= 'a' && character <= 'z') ||
			(character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') ||
			character == '-' || character == '_' || character == '.' || character == '~' {
			builder.WriteByte(character)
			continue
		}
		builder.WriteByte('%')
		builder.WriteByte(hex[character>>4])
		builder.WriteByte(hex[character&0x0f])
	}
	return builder.String()
}
