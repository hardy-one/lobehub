package storage

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
)

const (
	// s3PresignMaxExpires is S3's maximum SigV4 query expiry (7 days).
	s3PresignMaxExpires = 7 * 24 * time.Hour
	s3UnsignedPayload   = "UNSIGNED-PAYLOAD"
)

// Credentials are the SigV4 credentials used by a presigner. They are never
// included in errors or logs.
type Credentials struct {
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
}

func (c Credentials) validate() error {
	var missing []string
	if strings.TrimSpace(c.AccessKeyID) == "" {
		missing = append(missing, EnvAccessKeyID)
	}
	if strings.TrimSpace(c.SecretAccessKey) == "" {
		missing = append(missing, EnvSecretAccessKey)
	}
	if len(missing) > 0 {
		return fmt.Errorf("storage: missing required presign credentials: %s", strings.Join(missing, ", "))
	}
	return nil
}

func (c Credentials) aws() aws.Credentials {
	return aws.Credentials{
		AccessKeyID:     c.AccessKeyID,
		SecretAccessKey: c.SecretAccessKey,
		SessionToken:    c.SessionToken,
	}
}

// PresignPutOptions controls a presigned upload URL.
type PresignPutOptions struct {
	// Expires overrides Config.UploadURLExpireIn when positive.
	Expires       time.Duration
	ContentLength int64
	// Private prevents the public-read ACL even when S3_SET_ACL is enabled.
	Private bool
}

// PresignGetOptions controls a presigned download URL.
type PresignGetOptions struct {
	// Expires overrides Config.PreviewURLExpireIn when positive.
	Expires time.Duration
	// ContentDisposition sets response-content-disposition on the signed URL.
	ContentDisposition string
}

// PresignedRequest is the result of presigning a direct upload.
type PresignedRequest struct {
	URL     string
	Method  string
	Headers http.Header
}

// Presigner implements deterministic S3 SigV4 query-string presigning. The
// signing timestamp comes from Config.Clock (default time.Now) and no network
// request is made, so callers and tests can inject both time and an HTTP
// client without making external calls.
type Presigner struct {
	cfg    Config
	clock  func() time.Time
	signer *v4.Signer
}

// NewPresigner builds a presigner from cfg. Credentials are supplied per call
// so a deployment may resolve them from environment variables or a KeyVault
// without mutating shared client state.
func NewPresigner(cfg Config) (*Presigner, error) {
	cfg = cfg.withDefaults()
	if err := cfg.validatePresign(); err != nil {
		return nil, err
	}
	clock := cfg.Clock
	if clock == nil {
		clock = time.Now
	}
	return &Presigner{
		cfg:   cfg,
		clock: clock,
		signer: v4.NewSigner(func(options *v4.SignerOptions) {
			// S3 paths are escaped by net/url before signing; the signer must
			// not escape them a second time.
			options.DisableURIPathEscaping = true
		}),
	}, nil
}

func (p *Presigner) now() time.Time {
	if p == nil || p.clock == nil {
		return time.Now().UTC()
	}
	return p.clock().UTC()
}

func (p *Presigner) endpointURL(key string) (*url.URL, error) {
	if key == "" {
		return nil, errors.New("storage: object key is required")
	}
	base, err := url.Parse(p.cfg.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("storage: invalid %s: %w", EnvEndpoint, err)
	}
	if base.Scheme == "" || base.Host == "" {
		return nil, fmt.Errorf("storage: invalid %s %q", EnvEndpoint, p.cfg.Endpoint)
	}

	host := base.Hostname()
	port := base.Port()
	path := strings.TrimRight(base.Path, "/")
	trimmedKey := strings.TrimLeft(key, "/")

	if p.cfg.ForcePathStyle || isIPLiteral(host) {
		base.Path = path + "/" + p.cfg.Bucket + "/" + trimmedKey
	} else {
		if !strings.HasPrefix(host, p.cfg.Bucket+".") && host != p.cfg.Bucket {
			host = p.cfg.Bucket + "." + host
		}
		if port != "" {
			base.Host = net.JoinHostPort(host, port)
		} else {
			base.Host = host
		}
		base.Path = path + "/" + trimmedKey
	}
	base.RawPath = ""
	base.RawQuery = ""
	base.Fragment = ""
	return base, nil
}

func isIPLiteral(host string) bool {
	return net.ParseIP(strings.Trim(host, "[]")) != nil
}

func (p *Presigner) presign(
	ctx context.Context,
	method string,
	key string,
	expires time.Duration,
	query url.Values,
	headers http.Header,
	contentLength int64,
	credentials Credentials,
) (string, http.Header, error) {
	if p == nil || p.signer == nil {
		return "", nil, errors.New("storage: nil presigner")
	}
	if err := credentials.validate(); err != nil {
		return "", nil, err
	}
	if expires <= 0 || expires > s3PresignMaxExpires {
		return "", nil, fmt.Errorf("storage: invalid presign expiry %s", expires)
	}

	target, err := p.endpointURL(key)
	if err != nil {
		return "", nil, err
	}
	if query == nil {
		query = url.Values{}
	}
	query.Set("X-Amz-Expires", strconv.FormatInt(int64(expires/time.Second), 10))
	target.RawQuery = query.Encode()

	request, err := http.NewRequestWithContext(nonNilContext(ctx), method, target.String(), nil)
	if err != nil {
		return "", nil, fmt.Errorf("storage: build presign request for %q: %w", key, err)
	}
	if headers != nil {
		request.Header = headers.Clone()
	}
	if contentLength > 0 {
		request.ContentLength = contentLength
	}

	signedURL, signedHeaders, err := p.signer.PresignHTTP(
		nonNilContext(ctx),
		credentials.aws(),
		request,
		s3UnsignedPayload,
		"s3",
		p.cfg.Region,
		p.now(),
	)
	if err != nil {
		return "", nil, fmt.Errorf("storage: presign %s %q: %w", method, key, err)
	}
	return signedURL, signedHeaders.Clone(), nil
}

func nonNilContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// PresignGet signs one object GET using credentials. The result is a
// query-string SigV4 URL; no network request is issued.
func (p *Presigner) PresignGet(
	ctx context.Context,
	key string,
	opts PresignGetOptions,
	credentials Credentials,
) (string, error) {
	if p == nil {
		return "", errors.New("storage: nil presigner")
	}
	expires := opts.Expires
	if expires <= 0 {
		expires = p.cfg.PreviewURLExpireIn
	}
	query := url.Values{}
	if opts.ContentDisposition != "" {
		query.Set("response-content-disposition", opts.ContentDisposition)
	}
	signedURL, _, err := p.presign(
		ctx, http.MethodGet, key, expires, query, nil, 0, credentials,
	)
	return signedURL, err
}

// PresignPut signs one object PUT using credentials. No network request is
// issued.
func (p *Presigner) PresignPut(
	ctx context.Context,
	key string,
	opts PresignPutOptions,
	credentials Credentials,
) (*PresignedRequest, error) {
	if p == nil {
		return nil, errors.New("storage: nil presigner")
	}
	expires := opts.Expires
	if expires <= 0 {
		expires = p.cfg.UploadURLExpireIn
	}
	headers := http.Header{}
	if p.cfg.SetACL && !opts.Private {
		headers.Set("X-Amz-Acl", "public-read")
	}
	signedURL, signedHeaders, err := p.presign(
		ctx, http.MethodPut, key, expires, nil, headers, opts.ContentLength, credentials,
	)
	if err != nil {
		return nil, err
	}
	return &PresignedRequest{
		URL:     signedURL,
		Method:  http.MethodPut,
		Headers: signedHeaders,
	}, nil
}

// PresignPut uses the client's configured credentials and clock.
func (c *Client) PresignPut(ctx context.Context, key string, opts PresignPutOptions) (*PresignedRequest, error) {
	if c == nil || c.presigner == nil {
		return nil, errors.New("storage: nil client")
	}
	return c.presigner.PresignPut(ctx, key, opts, Credentials{
		AccessKeyID:     c.cfg.AccessKeyID,
		SecretAccessKey: c.cfg.SecretAccessKey,
		SessionToken:    c.cfg.SessionToken,
	})
}

// PresignGet uses the client's configured credentials and clock.
func (c *Client) PresignGet(ctx context.Context, key string, opts PresignGetOptions) (string, error) {
	if c == nil || c.presigner == nil {
		return "", errors.New("storage: nil client")
	}
	return c.presigner.PresignGet(ctx, key, opts, Credentials{
		AccessKeyID:     c.cfg.AccessKeyID,
		SecretAccessKey: c.cfg.SecretAccessKey,
		SessionToken:    c.cfg.SessionToken,
	})
}

// PresignPreview returns a presigned URL suitable for previewing key.
func (c *Client) PresignPreview(ctx context.Context, key string, expires time.Duration) (string, error) {
	return c.PresignGet(ctx, key, PresignGetOptions{Expires: expires})
}

// PresignDownload returns a presigned URL that downloads key as fileName.
func (c *Client) PresignDownload(
	ctx context.Context,
	key string,
	fileName string,
	expires time.Duration,
) (string, error) {
	return c.PresignGet(ctx, key, PresignGetOptions{
		Expires:            expires,
		ContentDisposition: AttachmentDisposition(fileName),
	})
}
