package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go/middleware"
)

const (
	maxMultipartParts = 10_000
	maxListPartsPages = 1_000
)

// CreateMultipartOptions controls an S3 multipart upload initialization.
type CreateMultipartOptions struct {
	ContentType  string
	CacheControl string
	// Private prevents the public-read ACL even when S3_SET_ACL is enabled.
	Private bool
}

// UploadPartOptions controls one server-side multipart part upload.
type UploadPartOptions struct {
	ContentLength int64
}

// MultipartPart describes one uploaded part. ETags are stored without quotes,
// matching ObjectInfo.ETag.
type MultipartPart struct {
	PartNumber int32
	ETag       string
	Size       int64
}

// PresignUploadPartOptions controls a presigned UploadPart URL.
type PresignUploadPartOptions struct {
	Expires       time.Duration
	ContentLength int64
}

// CreateMultipartUpload starts a multipart upload and returns its upload id.
func (c *Client) CreateMultipartUpload(
	ctx context.Context,
	key string,
	opts CreateMultipartOptions,
) (string, error) {
	if c == nil || c.client == nil {
		return "", errors.New("storage: nil client")
	}
	if key == "" {
		return "", errors.New("storage: object key is required")
	}
	input := &s3.CreateMultipartUploadInput{
		Bucket: aws.String(c.cfg.Bucket),
		Key:    aws.String(key),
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

	out, err := c.client.CreateMultipartUpload(ctx, input)
	if err != nil {
		return "", classifyStorageError("create multipart upload", key, err)
	}
	uploadID := aws.ToString(out.UploadId)
	if uploadID == "" {
		return "", fmt.Errorf("storage: create multipart upload %q: response has no upload id", key)
	}
	return uploadID, nil
}

// UploadPart uploads one part to an existing multipart upload. Non-seekable
// bodies require a positive ContentLength, matching Put.
func (c *Client) UploadPart(
	ctx context.Context,
	key string,
	uploadID string,
	partNumber int32,
	body io.Reader,
	opts UploadPartOptions,
) (MultipartPart, error) {
	if c == nil || c.client == nil {
		return MultipartPart{}, errors.New("storage: nil client")
	}
	if err := validateMultipartTarget(key, uploadID, partNumber); err != nil {
		return MultipartPart{}, err
	}
	if body == nil {
		return MultipartPart{}, errors.New("storage: object body is required")
	}
	if opts.ContentLength < 0 {
		return MultipartPart{}, errors.New("storage: content length must not be negative")
	}

	input := &s3.UploadPartInput{
		Bucket:     aws.String(c.cfg.Bucket),
		Key:        aws.String(key),
		UploadId:   aws.String(uploadID),
		PartNumber: aws.Int32(partNumber),
		Body:       body,
	}
	if opts.ContentLength > 0 {
		input.ContentLength = aws.Int64(opts.ContentLength)
	}

	var apiOpts []func(*s3.Options)
	if _, seekable := body.(io.Seeker); !seekable {
		if opts.ContentLength <= 0 {
			return MultipartPart{}, ErrContentLengthRequired
		}
		apiOpts = append(apiOpts, s3.WithAPIOptions(func(stack *middleware.Stack) error {
			return v4.SwapComputePayloadSHA256ForUnsignedPayloadMiddleware(stack)
		}))
	}

	out, err := c.client.UploadPart(ctx, input, apiOpts...)
	if err != nil {
		return MultipartPart{}, classifyStorageError("upload part", key, err)
	}
	return MultipartPart{
		PartNumber: partNumber,
		ETag:       unquoteETag(aws.ToString(out.ETag)),
	}, nil
}

// ListMultipartParts returns all uploaded parts in ascending part-number order.
// Pagination stops on a false IsTruncated flag or a non-advancing marker,
// matching the baseline R2-safe loop.
func (c *Client) ListMultipartParts(
	ctx context.Context,
	key string,
	uploadID string,
) ([]MultipartPart, error) {
	if c == nil || c.client == nil {
		return nil, errors.New("storage: nil client")
	}
	if err := validateMultipartTarget(key, uploadID, 1); err != nil {
		return nil, err
	}

	parts := make(map[int32]MultipartPart)
	marker := ""
	for page := 0; page < maxListPartsPages; page++ {
		input := &s3.ListPartsInput{
			Bucket:   aws.String(c.cfg.Bucket),
			Key:      aws.String(key),
			UploadId: aws.String(uploadID),
		}
		if marker != "" {
			input.PartNumberMarker = aws.String(marker)
		}
		out, err := c.client.ListParts(ctx, input)
		if err != nil {
			return nil, classifyStorageError("list multipart parts", key, err)
		}
		for _, part := range out.Parts {
			if part.PartNumber == nil || part.ETag == nil {
				continue
			}
			parts[*part.PartNumber] = MultipartPart{
				PartNumber: *part.PartNumber,
				ETag:       unquoteETag(*part.ETag),
				Size:       aws.ToInt64(part.Size),
			}
		}
		next := aws.ToString(out.NextPartNumberMarker)
		if !aws.ToBool(out.IsTruncated) || next == "" || next == marker {
			break
		}
		marker = next
		if page == maxListPartsPages-1 {
			return nil, fmt.Errorf("storage: list multipart parts %q: too many pages", key)
		}
	}

	result := make([]MultipartPart, 0, len(parts))
	for _, part := range parts {
		result = append(result, part)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].PartNumber < result[j].PartNumber
	})
	return result, nil
}

// CompleteMultipartUpload completes a multipart upload. Parts are sorted by
// part number before submission.
func (c *Client) CompleteMultipartUpload(
	ctx context.Context,
	key string,
	uploadID string,
	parts []MultipartPart,
) error {
	if c == nil || c.client == nil {
		return errors.New("storage: nil client")
	}
	if err := validateMultipartTarget(key, uploadID, 1); err != nil {
		return err
	}
	if len(parts) == 0 {
		return errors.New("storage: multipart parts are required")
	}

	sorted := append([]MultipartPart(nil), parts...)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].PartNumber < sorted[j].PartNumber
	})
	completed := make([]types.CompletedPart, 0, len(sorted))
	for i, part := range sorted {
		if part.PartNumber < 1 || part.PartNumber > maxMultipartParts {
			return fmt.Errorf("storage: invalid multipart part number %d", part.PartNumber)
		}
		if i > 0 && sorted[i-1].PartNumber == part.PartNumber {
			return fmt.Errorf("storage: duplicate multipart part number %d", part.PartNumber)
		}
		if part.ETag == "" {
			return fmt.Errorf("storage: multipart part %d has no etag", part.PartNumber)
		}
		completed = append(completed, types.CompletedPart{
			ETag:       aws.String(quotedETag(part.ETag)),
			PartNumber: aws.Int32(part.PartNumber),
		})
	}

	if _, err := c.client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
		Bucket:   aws.String(c.cfg.Bucket),
		Key:      aws.String(key),
		UploadId: aws.String(uploadID),
		MultipartUpload: &types.CompletedMultipartUpload{
			Parts: completed,
		},
	}); err != nil {
		return classifyStorageError("complete multipart upload", key, err)
	}
	return nil
}

// AbortMultipartUpload aborts an in-progress multipart upload.
func (c *Client) AbortMultipartUpload(ctx context.Context, key string, uploadID string) error {
	if c == nil || c.client == nil {
		return errors.New("storage: nil client")
	}
	if err := validateMultipartTarget(key, uploadID, 1); err != nil {
		return err
	}
	if _, err := c.client.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{
		Bucket:   aws.String(c.cfg.Bucket),
		Key:      aws.String(key),
		UploadId: aws.String(uploadID),
	}); err != nil {
		return classifyStorageError("abort multipart upload", key, err)
	}
	return nil
}

// PresignUploadPart signs one UploadPart request using credentials. No network
// request is issued.
func (p *Presigner) PresignUploadPart(
	ctx context.Context,
	key string,
	uploadID string,
	partNumber int32,
	opts PresignUploadPartOptions,
	credentials Credentials,
) (*PresignedRequest, error) {
	if p == nil {
		return nil, errors.New("storage: nil presigner")
	}
	if err := validateMultipartTarget(key, uploadID, partNumber); err != nil {
		return nil, err
	}
	expires := opts.Expires
	if expires <= 0 {
		expires = p.cfg.UploadURLExpireIn
	}
	query := url.Values{
		"partNumber": {strconv.FormatInt(int64(partNumber), 10)},
		"uploadId":   {uploadID},
	}
	signedURL, headers, err := p.presign(
		ctx, http.MethodPut, key, expires, query, nil, opts.ContentLength, credentials,
	)
	if err != nil {
		return nil, err
	}
	return &PresignedRequest{
		URL:     signedURL,
		Method:  http.MethodPut,
		Headers: headers,
	}, nil
}

// PresignUploadPart uses the client's configured credentials and clock.
func (c *Client) PresignUploadPart(
	ctx context.Context,
	key string,
	uploadID string,
	partNumber int32,
	opts PresignUploadPartOptions,
) (*PresignedRequest, error) {
	if c == nil || c.presigner == nil {
		return nil, errors.New("storage: nil client")
	}
	return c.presigner.PresignUploadPart(ctx, key, uploadID, partNumber, opts, Credentials{
		AccessKeyID:     c.cfg.AccessKeyID,
		SecretAccessKey: c.cfg.SecretAccessKey,
		SessionToken:    c.cfg.SessionToken,
	})
}

func validateMultipartTarget(key, uploadID string, partNumber int32) error {
	if key == "" {
		return errors.New("storage: object key is required")
	}
	if uploadID == "" {
		return errors.New("storage: multipart upload id is required")
	}
	if partNumber < 1 || partNumber > maxMultipartParts {
		return fmt.Errorf("storage: invalid multipart part number %d", partNumber)
	}
	return nil
}

func quotedETag(value string) string {
	trimmed := unquoteETag(value)
	if trimmed == "" {
		return ""
	}
	return `"` + trimmed + `"`
}
