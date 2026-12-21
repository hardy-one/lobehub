package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	platformcrypto "github.com/hardy-one/lobehub-native/internal/platform/crypto"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
)

var (
	// ErrObjectStorageDisabled reports that object storage URL generation is
	// disabled or lacks the endpoint/bucket configuration needed to sign.
	ErrObjectStorageDisabled = errors.New("knowledge/wiring: object storage is disabled")
	// ErrObjectStorageCredentialsMissing reports that no usable S3 credentials
	// are available. The message never includes a secret value.
	ErrObjectStorageCredentialsMissing = errors.New("knowledge/wiring: object storage credentials are missing")
	// ErrFileStorageKeyNotFound reports that a public /f/{id} URL could not be
	// resolved back to a stored file key.
	ErrFileStorageKeyNotFound = errors.New("knowledge/wiring: file storage key not found")
)

// ObjectStorageCredentialsResolver resolves S3 credentials without exposing
// them in errors or logs. Implementations may read environment variables or a
// decrypted KeyVaults payload.
type ObjectStorageCredentialsResolver interface {
	ResolveCredentials(ctx context.Context) (storage.Credentials, error)
}

// ObjectStorageCredentialsResolverFunc adapts a function to the resolver port.
type ObjectStorageCredentialsResolverFunc func(context.Context) (storage.Credentials, error)

// ResolveCredentials implements ObjectStorageCredentialsResolver.
func (f ObjectStorageCredentialsResolverFunc) ResolveCredentials(
	ctx context.Context,
) (storage.Credentials, error) {
	if f == nil {
		return storage.Credentials{}, ErrObjectStorageCredentialsMissing
	}
	return f(ctx)
}

// EnvObjectStorageCredentials reads S3_ACCESS_KEY_ID and
// S3_SECRET_ACCESS_KEY from the supplied environment lookup.
type EnvObjectStorageCredentials struct {
	Getenv func(string) string
}

// ResolveCredentials implements ObjectStorageCredentialsResolver.
func (p EnvObjectStorageCredentials) ResolveCredentials(
	_ context.Context,
) (storage.Credentials, error) {
	getenv := p.Getenv
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	credentials := storage.Credentials{
		AccessKeyID:     strings.TrimSpace(getenv(storage.EnvAccessKeyID)),
		SecretAccessKey: strings.TrimSpace(getenv(storage.EnvSecretAccessKey)),
		SessionToken:    strings.TrimSpace(getenv(storage.EnvSessionToken)),
	}
	if credentials.AccessKeyID == "" || credentials.SecretAccessKey == "" {
		return storage.Credentials{}, ErrObjectStorageCredentialsMissing
	}
	return credentials, nil
}

// StaticObjectStorageCredentials adapts already-loaded credentials. Missing
// fields are rejected at resolution time rather than at construction.
func StaticObjectStorageCredentials(credentials storage.Credentials) ObjectStorageCredentialsResolver {
	return ObjectStorageCredentialsResolverFunc(func(context.Context) (storage.Credentials, error) {
		if strings.TrimSpace(credentials.AccessKeyID) == "" ||
			strings.TrimSpace(credentials.SecretAccessKey) == "" {
			return storage.Credentials{}, ErrObjectStorageCredentialsMissing
		}
		return credentials, nil
	})
}

// KeyVaultsObjectStorageCredentials decrypts an AES-GCM KeyVaults payload and
// reads the S3 credential keys. Decryption and validation errors collapse to
// ErrObjectStorageCredentialsMissing so ciphertext, plaintext or secret values
// never appear in a returned error.
type KeyVaultsObjectStorageCredentials struct {
	GateKeeper         *platformcrypto.KeyVaultsGateKeeper
	EncryptedKeyVaults string
	UserID             string
}

// ResolveCredentials implements ObjectStorageCredentialsResolver.
func (p KeyVaultsObjectStorageCredentials) ResolveCredentials(
	_ context.Context,
) (storage.Credentials, error) {
	if p.GateKeeper == nil || p.EncryptedKeyVaults == "" {
		return storage.Credentials{}, ErrObjectStorageCredentialsMissing
	}
	values, err := p.GateKeeper.DecryptUserKeyVaults(p.EncryptedKeyVaults, p.UserID, nil)
	if err != nil || len(values) == 0 {
		return storage.Credentials{}, ErrObjectStorageCredentialsMissing
	}
	read := func(key string) string {
		value, _ := values[key].(string)
		return strings.TrimSpace(value)
	}
	credentials := storage.Credentials{
		AccessKeyID:     read(storage.EnvAccessKeyID),
		SecretAccessKey: read(storage.EnvSecretAccessKey),
		SessionToken:    read(storage.EnvSessionToken),
	}
	if credentials.AccessKeyID == "" || credentials.SecretAccessKey == "" {
		return storage.Credentials{}, ErrObjectStorageCredentialsMissing
	}
	return credentials, nil
}

// ObjectStoragePresigner abstracts deterministic SigV4 GET presigning.
// *storage.Presigner implements it.
type ObjectStoragePresigner interface {
	PresignGet(
		ctx context.Context,
		key string,
		opts storage.PresignGetOptions,
		credentials storage.Credentials,
	) (string, error)
}

// FileStorageKeyResolver resolves a /f/{id} proxy URL back to the stored file
// key. The baseline lookup (FileModel.getFileById) is intentionally unscoped.
type FileStorageKeyResolver interface {
	ResolveStorageKey(ctx context.Context, fileID string) (string, error)
}

// FileStorageKeyResolverFunc adapts a function to FileStorageKeyResolver.
type FileStorageKeyResolverFunc func(context.Context, string) (string, error)

// ResolveStorageKey implements FileStorageKeyResolver.
func (f FileStorageKeyResolverFunc) ResolveStorageKey(
	ctx context.Context,
	fileID string,
) (string, error) {
	if f == nil {
		return "", nil
	}
	return f(ctx, fileID)
}

// SQLFileStorageKeyResolver reads files.url by id, matching the baseline
// unscoped FileModel.getFileById lookup used by getKeyFromFullUrl.
type SQLFileStorageKeyResolver struct {
	db *sql.DB
}

// NewSQLFileStorageKeyResolver builds a resolver over the files table.
func NewSQLFileStorageKeyResolver(db *sql.DB) *SQLFileStorageKeyResolver {
	return &SQLFileStorageKeyResolver{db: db}
}

// ResolveStorageKey returns the stored key or "" when the file row is absent.
func (r *SQLFileStorageKeyResolver) ResolveStorageKey(
	ctx context.Context,
	fileID string,
) (string, error) {
	if r == nil || r.db == nil {
		return "", errors.New("knowledge/wiring: file key resolver database is nil")
	}
	if fileID == "" {
		return "", nil
	}
	var storedURL string
	err := r.db.QueryRowContext(ctx, `SELECT url FROM files WHERE id = $1`, fileID).Scan(&storedURL)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("knowledge/wiring: resolve file storage key: %w", err)
	}
	return storedURL, nil
}

// S3FileURLAccessor implements core.FileURLAccessor using the baseline URL
// rules: production callers receive the stable /f/{id} proxy URL, while direct
// key resolution, public-domain URLs and SigV4 preview signing are selected
// from the storage configuration.
type S3FileURLAccessor struct {
	cfg         storage.Config
	proxyBase   string
	dev         bool
	disabled    bool
	presigner   ObjectStoragePresigner
	credentials ObjectStorageCredentialsResolver
	keyResolver FileStorageKeyResolver
}

var _ core.FileURLAccessor = (*S3FileURLAccessor)(nil)

// S3FileURLAccessorOptions configures one S3FileURLAccessor.
type S3FileURLAccessorOptions struct {
	Storage      storage.Config
	ProxyBaseURL string
	Dev          bool
	Disabled     bool
	Presigner    ObjectStoragePresigner
	Credentials  ObjectStorageCredentialsResolver
	KeyResolver  FileStorageKeyResolver
	Clock        func() time.Time
	HTTPClient   *http.Client
}

// S3FileURLAccessorOption customizes the env-based constructor.
type S3FileURLAccessorOption func(*S3FileURLAccessorOptions)

// WithS3FileURLAccessorClock injects the signing clock.
func WithS3FileURLAccessorClock(clock func() time.Time) S3FileURLAccessorOption {
	return func(opts *S3FileURLAccessorOptions) { opts.Clock = clock }
}

// WithS3FileURLAccessorHTTPClient injects the S3 HTTP client.
func WithS3FileURLAccessorHTTPClient(client *http.Client) S3FileURLAccessorOption {
	return func(opts *S3FileURLAccessorOptions) { opts.HTTPClient = client }
}

// WithS3FileURLAccessorCredentials injects a credential resolver (for example
// a KeyVaults-backed resolver).
func WithS3FileURLAccessorCredentials(
	resolver ObjectStorageCredentialsResolver,
) S3FileURLAccessorOption {
	return func(opts *S3FileURLAccessorOptions) { opts.Credentials = resolver }
}

// WithS3FileURLAccessorPresigner injects a custom presigner.
func WithS3FileURLAccessorPresigner(presigner ObjectStoragePresigner) S3FileURLAccessorOption {
	return func(opts *S3FileURLAccessorOptions) { opts.Presigner = presigner }
}

// WithS3FileURLAccessorKeyResolver injects the /f/{id} key lookup.
func WithS3FileURLAccessorKeyResolver(resolver FileStorageKeyResolver) S3FileURLAccessorOption {
	return func(opts *S3FileURLAccessorOptions) { opts.KeyResolver = resolver }
}

// WithS3FileURLAccessorDevMode toggles baseline development-mode URL signing.
func WithS3FileURLAccessorDevMode(dev bool) S3FileURLAccessorOption {
	return func(opts *S3FileURLAccessorOptions) { opts.Dev = dev }
}

// WithS3FileURLAccessorDisabled disables URL generation explicitly.
func WithS3FileURLAccessorDisabled(disabled bool) S3FileURLAccessorOption {
	return func(opts *S3FileURLAccessorOptions) { opts.Disabled = disabled }
}

// WithS3FileURLAccessorProxyBaseURL sets the public proxy base URL.
func WithS3FileURLAccessorProxyBaseURL(baseURL string) S3FileURLAccessorOption {
	return func(opts *S3FileURLAccessorOptions) { opts.ProxyBaseURL = baseURL }
}

// NewS3FileURLAccessor builds an accessor from explicit options. A disabled
// accessor is returned without requiring a presigner or credentials.
func NewS3FileURLAccessor(opts S3FileURLAccessorOptions) (*S3FileURLAccessor, error) {
	if opts.Clock != nil {
		opts.Storage.Clock = opts.Clock
	}
	if opts.HTTPClient != nil {
		opts.Storage.HTTPClient = opts.HTTPClient
	}
	accessor := &S3FileURLAccessor{
		cfg:         opts.Storage,
		proxyBase:   opts.ProxyBaseURL,
		dev:         opts.Dev,
		disabled:    opts.Disabled,
		presigner:   opts.Presigner,
		credentials: opts.Credentials,
		keyResolver: opts.KeyResolver,
	}
	if accessor.credentials == nil {
		accessor.credentials = StaticObjectStorageCredentials(storage.Credentials{
			AccessKeyID:     opts.Storage.AccessKeyID,
			SecretAccessKey: opts.Storage.SecretAccessKey,
			SessionToken:    opts.Storage.SessionToken,
		})
	}
	if accessor.disabled {
		return accessor, nil
	}
	if accessor.presigner == nil {
		presigner, err := storage.NewPresigner(opts.Storage)
		if err != nil {
			return nil, fmt.Errorf("knowledge/wiring: configure object storage presigner: %w", err)
		}
		accessor.presigner = presigner
	}
	return accessor, nil
}

// NewS3FileURLAccessorFromEnv builds the default deployment accessor from
// LOBEHUB_URL / APP_URL / NODE_ENV / S3_*. Missing endpoint or bucket produces
// a disabled accessor; missing credentials are reported only when signing is
// attempted.
func NewS3FileURLAccessorFromEnv(
	db *sql.DB,
	options ...S3FileURLAccessorOption,
) (*S3FileURLAccessor, error) {
	cfg := storage.ConfigFromEnv()
	opts := S3FileURLAccessorOptions{
		Storage: cfg,
		ProxyBaseURL: core.ResolveFileProxyBaseURL(
			os.Getenv("LOBEHUB_URL"), os.Getenv("APP_URL"),
		),
		Dev:      strings.TrimSpace(os.Getenv("NODE_ENV")) == "development",
		Disabled: cfg.Endpoint == "" || cfg.Bucket == "",
		Credentials: EnvObjectStorageCredentials{
			Getenv: os.Getenv,
		},
	}
	if db != nil {
		opts.KeyResolver = NewSQLFileStorageKeyResolver(db)
	}
	for _, option := range options {
		if option != nil {
			option(&opts)
		}
	}
	return NewS3FileURLAccessor(opts)
}

// GetFileAccessURL mirrors FileService.getFileAccessUrl: non-development
// callers with a file id receive the stable proxy URL; development callers
// resolve the stored object through GetFullFileURL.
func (a *S3FileURLAccessor) GetFileAccessURL(
	ctx context.Context,
	file core.AttachmentFileRecord,
) (string, error) {
	if a == nil {
		return "", ErrObjectStorageDisabled
	}
	if file.ID != "" && !a.dev {
		return core.GetFileProxyURL(a.proxyBase, file.ID), nil
	}
	return a.GetFullFileURL(ctx, file.URL)
}

// GetFullFileURL mirrors FileService.getFullFileUrl: internal documents stay
// empty, public-domain ACL deployments resolve a stable CDN URL, and private
// objects receive a SigV4 presigned preview URL.
func (a *S3FileURLAccessor) GetFullFileURL(
	ctx context.Context,
	storedURL string,
) (string, error) {
	if a == nil {
		return "", ErrObjectStorageDisabled
	}
	if storedURL == "" || strings.HasPrefix(storedURL, "internal://") {
		return "", nil
	}
	if a.disabled {
		return "", ErrObjectStorageDisabled
	}
	key, err := a.storageKey(ctx, storedURL)
	if err != nil {
		return "", err
	}
	if key == "" {
		return "", ErrFileStorageKeyNotFound
	}
	if a.cfg.SetACL && a.cfg.PublicDomain != "" {
		return a.publicURL(key), nil
	}
	if a.presigner == nil {
		return "", ErrObjectStorageDisabled
	}
	credentials, err := a.resolveCredentials(ctx)
	if err != nil {
		return "", err
	}
	signed, err := a.presigner.PresignGet(ctx, key, storage.PresignGetOptions{
		Expires: a.cfg.PreviewURLExpireIn,
	}, credentials)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "", err
		}
		return "", errors.New("knowledge/wiring: presign file url failed")
	}
	return signed, nil
}

func (a *S3FileURLAccessor) resolveCredentials(
	ctx context.Context,
) (storage.Credentials, error) {
	if a == nil || a.credentials == nil {
		return storage.Credentials{}, ErrObjectStorageCredentialsMissing
	}
	credentials, err := a.credentials.ResolveCredentials(ctx)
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

func (a *S3FileURLAccessor) storageKey(ctx context.Context, storedURL string) (string, error) {
	if !strings.HasPrefix(storedURL, "http://") && !strings.HasPrefix(storedURL, "https://") {
		return storedURL, nil
	}
	parsed, err := url.Parse(storedURL)
	if err != nil {
		return "", ErrFileStorageKeyNotFound
	}
	path := parsed.EscapedPath()
	if strings.HasPrefix(path, "/f/") {
		fileID := strings.TrimPrefix(path, "/f/")
		if a.keyResolver == nil {
			return "", ErrFileStorageKeyNotFound
		}
		resolved, resolveErr := a.keyResolver.ResolveStorageKey(ctx, fileID)
		if resolveErr != nil {
			return "", fmt.Errorf("knowledge/wiring: resolve proxy file key: %w", resolveErr)
		}
		if resolved == "" {
			return "", ErrFileStorageKeyNotFound
		}
		// A resolved file key can itself be a full URL; normalize it once.
		if strings.HasPrefix(resolved, "http://") || strings.HasPrefix(resolved, "https://") {
			return a.storageKey(ctx, resolved)
		}
		return resolved, nil
	}
	if a.cfg.ForcePathStyle {
		if a.cfg.Bucket != "" {
			prefix := "/" + a.cfg.Bucket + "/"
			if strings.HasPrefix(path, prefix) {
				return strings.TrimPrefix(path, prefix), nil
			}
		}
		return strings.TrimPrefix(path, "/"), nil
	}
	return strings.TrimPrefix(path, "/"), nil
}

func (a *S3FileURLAccessor) publicURL(key string) string {
	base := strings.TrimRight(a.cfg.PublicDomain, "/")
	key = strings.TrimLeft(key, "/")
	if a.cfg.ForcePathStyle {
		return base + "/" + a.cfg.Bucket + "/" + key
	}
	return base + "/" + key
}
