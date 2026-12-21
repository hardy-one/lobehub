package wiring

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/storage"
)

// ObjectStorage is the injectable object-storage port used by the upload
// control plane. Implementations provide synchronous object operations plus
// deterministic presigned upload URLs. Errors classified as missing objects or
// missing multipart uploads are reported with storage.ErrObjectNotFound and
// storage.ErrMultipartUploadNotFound.
type ObjectStorage interface {
	PutObject(
		ctx context.Context,
		key string,
		body io.Reader,
		opts storage.PutOptions,
	) error
	DeleteObject(ctx context.Context, key string) error
	HeadObject(ctx context.Context, key string) (storage.ObjectInfo, error)
	CreateMultipartUpload(
		ctx context.Context,
		key string,
		opts storage.CreateMultipartOptions,
	) (string, error)
	UploadPart(
		ctx context.Context,
		key string,
		uploadID string,
		partNumber int32,
		body io.Reader,
		opts storage.UploadPartOptions,
	) (storage.MultipartPart, error)
	ListMultipartParts(
		ctx context.Context,
		key string,
		uploadID string,
	) ([]storage.MultipartPart, error)
	CompleteMultipartUpload(
		ctx context.Context,
		key string,
		uploadID string,
		parts []storage.MultipartPart,
	) error
	AbortMultipartUpload(ctx context.Context, key string, uploadID string) error
	PresignPutObject(
		ctx context.Context,
		key string,
		opts storage.PresignPutOptions,
	) (*storage.PresignedRequest, error)
	PresignUploadPart(
		ctx context.Context,
		key string,
		uploadID string,
		partNumber int32,
		opts storage.PresignUploadPartOptions,
	) (*storage.PresignedRequest, error)
}

// ObjectStorageUploadPresigner abstracts SigV4 PUT and UploadPart presigning.
// *storage.Presigner implements it.
type ObjectStorageUploadPresigner interface {
	PresignPut(
		ctx context.Context,
		key string,
		opts storage.PresignPutOptions,
		credentials storage.Credentials,
	) (*storage.PresignedRequest, error)
	PresignUploadPart(
		ctx context.Context,
		key string,
		uploadID string,
		partNumber int32,
		opts storage.PresignUploadPartOptions,
		credentials storage.Credentials,
	) (*storage.PresignedRequest, error)
}

// S3ObjectStorageOptions configures the default S3-compatible adapter.
type S3ObjectStorageOptions struct {
	Storage     storage.Config
	Credentials ObjectStorageCredentialsResolver
	Presigner   ObjectStorageUploadPresigner
	Clock       func() time.Time
	HTTPClient  *http.Client
	Disabled    bool
}

// S3ObjectStorageOption customizes NewS3ObjectStorageFromEnv.
type S3ObjectStorageOption func(*S3ObjectStorageOptions)

// WithS3ObjectStorageClock injects the signing clock.
func WithS3ObjectStorageClock(clock func() time.Time) S3ObjectStorageOption {
	return func(opts *S3ObjectStorageOptions) { opts.Clock = clock }
}

// WithS3ObjectStorageHTTPClient injects the HTTP client used by S3 requests.
func WithS3ObjectStorageHTTPClient(client *http.Client) S3ObjectStorageOption {
	return func(opts *S3ObjectStorageOptions) { opts.HTTPClient = client }
}

// WithS3ObjectStorageCredentials injects a credentials resolver, for example a
// KeyVaults-backed resolver.
func WithS3ObjectStorageCredentials(
	resolver ObjectStorageCredentialsResolver,
) S3ObjectStorageOption {
	return func(opts *S3ObjectStorageOptions) { opts.Credentials = resolver }
}

// WithS3ObjectStorageDisabled explicitly disables object storage operations.
func WithS3ObjectStorageDisabled(disabled bool) S3ObjectStorageOption {
	return func(opts *S3ObjectStorageOptions) { opts.Disabled = disabled }
}

// S3ObjectStorage adapts the platform S3 client and SigV4 presigner to
// ObjectStorage. Credentials are resolved for each operation so deployments can
// source them from the environment or a decrypted KeyVaults payload.
type S3ObjectStorage struct {
	cfg         storage.Config
	credentials ObjectStorageCredentialsResolver
	presigner   ObjectStorageUploadPresigner
	disabled    bool
}

var _ ObjectStorage = (*S3ObjectStorage)(nil)

// NewS3ObjectStorage builds the default S3 adapter from explicit options.
func NewS3ObjectStorage(opts S3ObjectStorageOptions) (*S3ObjectStorage, error) {
	if opts.Clock != nil {
		opts.Storage.Clock = opts.Clock
	}
	if opts.HTTPClient != nil {
		opts.Storage.HTTPClient = opts.HTTPClient
	}
	adapter := &S3ObjectStorage{
		cfg:         opts.Storage,
		credentials: opts.Credentials,
		presigner:   opts.Presigner,
		disabled:    opts.Disabled,
	}
	if adapter.credentials == nil {
		adapter.credentials = StaticObjectStorageCredentials(storage.Credentials{
			AccessKeyID:     opts.Storage.AccessKeyID,
			SecretAccessKey: opts.Storage.SecretAccessKey,
			SessionToken:    opts.Storage.SessionToken,
		})
	}
	if adapter.disabled {
		return adapter, nil
	}
	if adapter.presigner == nil {
		presigner, err := storage.NewPresigner(opts.Storage)
		if err != nil {
			return nil, ErrObjectStorageDisabled
		}
		adapter.presigner = presigner
	}
	return adapter, nil
}

// NewS3ObjectStorageFromEnv reads the baseline S3_* environment configuration.
func NewS3ObjectStorageFromEnv(
	options ...S3ObjectStorageOption,
) (*S3ObjectStorage, error) {
	cfg := storage.ConfigFromEnv()
	opts := S3ObjectStorageOptions{
		Storage: cfg,
		Credentials: EnvObjectStorageCredentials{
			Getenv: os.Getenv,
		},
		Disabled: cfg.Endpoint == "" || cfg.Bucket == "",
	}
	for _, option := range options {
		if option != nil {
			option(&opts)
		}
	}
	return NewS3ObjectStorage(opts)
}

func (s *S3ObjectStorage) ready(ctx context.Context) error {
	if s == nil || s.disabled {
		return ErrObjectStorageDisabled
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return nil
}

func (s *S3ObjectStorage) resolveCredentials(
	ctx context.Context,
) (storage.Credentials, error) {
	if s == nil || s.credentials == nil {
		return storage.Credentials{}, ErrObjectStorageCredentialsMissing
	}
	credentials, err := s.credentials.ResolveCredentials(ctx)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return storage.Credentials{}, err
		}
		return storage.Credentials{}, ErrObjectStorageCredentialsMissing
	}
	if strings.TrimSpace(credentials.AccessKeyID) == "" ||
		strings.TrimSpace(credentials.SecretAccessKey) == "" {
		return storage.Credentials{}, ErrObjectStorageCredentialsMissing
	}
	return credentials, nil
}

func (s *S3ObjectStorage) client(
	ctx context.Context,
) (*storage.Client, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	credentials, err := s.resolveCredentials(ctx)
	if err != nil {
		return nil, err
	}
	cfg := s.cfg
	cfg.AccessKeyID = credentials.AccessKeyID
	cfg.SecretAccessKey = credentials.SecretAccessKey
	cfg.SessionToken = credentials.SessionToken
	client, err := storage.New(cfg)
	if err != nil {
		return nil, ErrObjectStorageDisabled
	}
	return client, nil
}

// PutObject uploads one object.
func (s *S3ObjectStorage) PutObject(
	ctx context.Context,
	key string,
	body io.Reader,
	opts storage.PutOptions,
) error {
	client, err := s.client(ctx)
	if err != nil {
		return err
	}
	return client.Put(ctx, key, body, opts)
}

// DeleteObject removes one object; a missing object is not an error.
func (s *S3ObjectStorage) DeleteObject(ctx context.Context, key string) error {
	client, err := s.client(ctx)
	if err != nil {
		return err
	}
	return client.Delete(ctx, key)
}

// HeadObject returns one object's metadata.
func (s *S3ObjectStorage) HeadObject(
	ctx context.Context,
	key string,
) (storage.ObjectInfo, error) {
	client, err := s.client(ctx)
	if err != nil {
		return storage.ObjectInfo{}, err
	}
	return client.Head(ctx, key)
}

// CreateMultipartUpload starts a multipart upload.
func (s *S3ObjectStorage) CreateMultipartUpload(
	ctx context.Context,
	key string,
	opts storage.CreateMultipartOptions,
) (string, error) {
	client, err := s.client(ctx)
	if err != nil {
		return "", err
	}
	return client.CreateMultipartUpload(ctx, key, opts)
}

// UploadPart uploads one part.
func (s *S3ObjectStorage) UploadPart(
	ctx context.Context,
	key string,
	uploadID string,
	partNumber int32,
	body io.Reader,
	opts storage.UploadPartOptions,
) (storage.MultipartPart, error) {
	client, err := s.client(ctx)
	if err != nil {
		return storage.MultipartPart{}, err
	}
	return client.UploadPart(ctx, key, uploadID, partNumber, body, opts)
}

// ListMultipartParts lists all uploaded parts.
func (s *S3ObjectStorage) ListMultipartParts(
	ctx context.Context,
	key string,
	uploadID string,
) ([]storage.MultipartPart, error) {
	client, err := s.client(ctx)
	if err != nil {
		return nil, err
	}
	return client.ListMultipartParts(ctx, key, uploadID)
}

// CompleteMultipartUpload completes a multipart upload.
func (s *S3ObjectStorage) CompleteMultipartUpload(
	ctx context.Context,
	key string,
	uploadID string,
	parts []storage.MultipartPart,
) error {
	client, err := s.client(ctx)
	if err != nil {
		return err
	}
	return client.CompleteMultipartUpload(ctx, key, uploadID, parts)
}

// AbortMultipartUpload aborts a multipart upload.
func (s *S3ObjectStorage) AbortMultipartUpload(
	ctx context.Context,
	key string,
	uploadID string,
) error {
	client, err := s.client(ctx)
	if err != nil {
		return err
	}
	return client.AbortMultipartUpload(ctx, key, uploadID)
}

// PresignPutObject signs one PUT request.
func (s *S3ObjectStorage) PresignPutObject(
	ctx context.Context,
	key string,
	opts storage.PresignPutOptions,
) (*storage.PresignedRequest, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	if s.presigner == nil {
		return nil, ErrObjectStorageDisabled
	}
	credentials, err := s.resolveCredentials(ctx)
	if err != nil {
		return nil, err
	}
	signed, err := s.presigner.PresignPut(ctx, key, opts, credentials)
	if err != nil {
		return nil, mapPresignError(ctx, err)
	}
	return signed, nil
}

// PresignUploadPart signs one UploadPart request.
func (s *S3ObjectStorage) PresignUploadPart(
	ctx context.Context,
	key string,
	uploadID string,
	partNumber int32,
	opts storage.PresignUploadPartOptions,
) (*storage.PresignedRequest, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	if s.presigner == nil {
		return nil, ErrObjectStorageDisabled
	}
	credentials, err := s.resolveCredentials(ctx)
	if err != nil {
		return nil, err
	}
	signed, err := s.presigner.PresignUploadPart(
		ctx, key, uploadID, partNumber, opts, credentials,
	)
	if err != nil {
		return nil, mapPresignError(ctx, err)
	}
	return signed, nil
}

func mapPresignError(ctx context.Context, err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if ctx != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
	}
	return errors.New("knowledge/wiring: presign object upload failed")
}
