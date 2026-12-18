package storage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// PresignedRequest is the result of presigning a direct upload.
type PresignedRequest struct {
	URL     string
	Method  string
	Headers http.Header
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

// PresignPut returns a presigned PUT URL for one object. When S3_SET_ACL is
// enabled (and Private is false), the public-read ACL is included in the signed
// request.
func (c *Client) PresignPut(ctx context.Context, key string, opts PresignPutOptions) (*PresignedRequest, error) {
	if key == "" {
		return nil, errors.New("storage: object key is required")
	}
	expires := opts.Expires
	if expires <= 0 {
		expires = c.cfg.UploadURLExpireIn
	}

	input := &s3.PutObjectInput{
		Bucket: aws.String(c.cfg.Bucket),
		Key:    aws.String(key),
	}
	if c.cfg.SetACL && !opts.Private {
		input.ACL = types.ObjectCannedACLPublicRead
	}
	if opts.ContentLength > 0 {
		input.ContentLength = aws.Int64(opts.ContentLength)
	}

	presigned, err := c.presign.PresignPutObject(ctx, input, s3.WithPresignExpires(expires))
	if err != nil {
		return nil, fmt.Errorf("storage: presign put %q: %w", key, err)
	}

	headers := http.Header{}
	for name, values := range presigned.SignedHeader {
		for _, value := range values {
			headers.Add(name, value)
		}
	}
	return &PresignedRequest{
		URL:     presigned.URL,
		Method:  presigned.Method,
		Headers: headers,
	}, nil
}

// PresignGet returns a presigned GET URL for one object. The baseline preview
// and download URLs share the S3_PREVIEW_URL_EXPIRE_IN default.
func (c *Client) PresignGet(ctx context.Context, key string, opts PresignGetOptions) (string, error) {
	if key == "" {
		return "", errors.New("storage: object key is required")
	}
	expires := opts.Expires
	if expires <= 0 {
		expires = c.cfg.PreviewURLExpireIn
	}

	input := &s3.GetObjectInput{
		Bucket: aws.String(c.cfg.Bucket),
		Key:    aws.String(key),
	}
	if opts.ContentDisposition != "" {
		input.ResponseContentDisposition = aws.String(opts.ContentDisposition)
	}

	presigned, err := c.presign.PresignGetObject(ctx, input, s3.WithPresignExpires(expires))
	if err != nil {
		return "", fmt.Errorf("storage: presign get %q: %w", key, err)
	}
	return presigned.URL, nil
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
