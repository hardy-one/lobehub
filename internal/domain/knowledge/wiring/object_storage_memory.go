package wiring

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"sync"

	"github.com/hardy-one/lobehub-native/internal/platform/storage"
)

type memoryObject struct {
	data        []byte
	contentType string
	etag        string
}

type memoryMultipart struct {
	key         string
	contentType string
	parts       map[int32]memoryPart
}

type memoryPart struct {
	data []byte
	etag string
}

// InMemoryObjectStorage is a concurrency-safe fake ObjectStorage for tests.
// It performs no network I/O and returns deterministic presigned URLs.
type InMemoryObjectStorage struct {
	mu           sync.Mutex
	objects      map[string]memoryObject
	multiparts   map[string]*memoryMultipart
	nextUploadID uint64
	nextETag     uint64
}

var _ ObjectStorage = (*InMemoryObjectStorage)(nil)

// NewInMemoryObjectStorage creates an empty fake object store.
func NewInMemoryObjectStorage() *InMemoryObjectStorage {
	return &InMemoryObjectStorage{
		objects:    make(map[string]memoryObject),
		multiparts: make(map[string]*memoryMultipart),
	}
}

func (m *InMemoryObjectStorage) nextUpload() string {
	m.nextUploadID++
	return fmt.Sprintf("memory-upload-%d", m.nextUploadID)
}

func (m *InMemoryObjectStorage) nextETagValue() string {
	m.nextETag++
	return fmt.Sprintf("memory-etag-%d", m.nextETag)
}

// PutObject stores the full body under key.
func (m *InMemoryObjectStorage) PutObject(
	ctx context.Context,
	key string,
	body io.Reader,
	opts storage.PutOptions,
) error {
	if err := memoryContextError(ctx); err != nil {
		return err
	}
	if key == "" {
		return fmt.Errorf("object key is required")
	}
	if body == nil {
		return fmt.Errorf("object body is required")
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[key] = memoryObject{
		data:        append([]byte(nil), data...),
		contentType: opts.ContentType,
		etag:        m.nextETagValue(),
	}
	return nil
}

// DeleteObject removes key when present.
func (m *InMemoryObjectStorage) DeleteObject(ctx context.Context, key string) error {
	if err := memoryContextError(ctx); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objects, key)
	return nil
}

// HeadObject returns object metadata or storage.ErrObjectNotFound.
func (m *InMemoryObjectStorage) HeadObject(
	ctx context.Context,
	key string,
) (storage.ObjectInfo, error) {
	if err := memoryContextError(ctx); err != nil {
		return storage.ObjectInfo{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	object, ok := m.objects[key]
	if !ok {
		return storage.ObjectInfo{}, fmt.Errorf("memory object %q: %w", key, storage.ErrObjectNotFound)
	}
	return storage.ObjectInfo{
		Key:         key,
		Size:        int64(len(object.data)),
		ContentType: object.contentType,
		ETag:        object.etag,
	}, nil
}

// CreateMultipartUpload allocates a new in-memory multipart upload.
func (m *InMemoryObjectStorage) CreateMultipartUpload(
	ctx context.Context,
	key string,
	opts storage.CreateMultipartOptions,
) (string, error) {
	if err := memoryContextError(ctx); err != nil {
		return "", err
	}
	if key == "" {
		return "", fmt.Errorf("object key is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	id := m.nextUpload()
	m.multiparts[id] = &memoryMultipart{
		key:         key,
		contentType: opts.ContentType,
		parts:       make(map[int32]memoryPart),
	}
	return id, nil
}

// UploadPart stores one multipart part.
func (m *InMemoryObjectStorage) UploadPart(
	ctx context.Context,
	key string,
	uploadID string,
	partNumber int32,
	body io.Reader,
	opts storage.UploadPartOptions,
) (storage.MultipartPart, error) {
	if err := memoryContextError(ctx); err != nil {
		return storage.MultipartPart{}, err
	}
	if err := validateMemoryPart(key, uploadID, partNumber); err != nil {
		return storage.MultipartPart{}, err
	}
	if body == nil {
		return storage.MultipartPart{}, fmt.Errorf("object body is required")
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return storage.MultipartPart{}, err
	}
	if opts.ContentLength > 0 && int64(len(data)) != opts.ContentLength {
		return storage.MultipartPart{}, fmt.Errorf("content length mismatch")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	upload, ok := m.multiparts[uploadID]
	if !ok || upload.key != key {
		return storage.MultipartPart{}, fmt.Errorf("memory multipart %q: %w", uploadID, storage.ErrMultipartUploadNotFound)
	}
	etag := m.nextETagValue()
	upload.parts[partNumber] = memoryPart{data: append([]byte(nil), data...), etag: etag}
	return storage.MultipartPart{
		PartNumber: partNumber,
		ETag:       etag,
		Size:       int64(len(data)),
	}, nil
}

// ListMultipartParts returns stored part metadata sorted by part number.
func (m *InMemoryObjectStorage) ListMultipartParts(
	ctx context.Context,
	key string,
	uploadID string,
) ([]storage.MultipartPart, error) {
	if err := memoryContextError(ctx); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	upload, ok := m.multiparts[uploadID]
	if !ok || upload.key != key {
		return nil, fmt.Errorf("memory multipart %q: %w", uploadID, storage.ErrMultipartUploadNotFound)
	}
	numbers := make([]int32, 0, len(upload.parts))
	for number := range upload.parts {
		numbers = append(numbers, number)
	}
	sort.Slice(numbers, func(i, j int) bool { return numbers[i] < numbers[j] })
	result := make([]storage.MultipartPart, 0, len(numbers))
	for _, number := range numbers {
		part := upload.parts[number]
		result = append(result, storage.MultipartPart{
			PartNumber: number,
			ETag:       part.etag,
			Size:       int64(len(part.data)),
		})
	}
	return result, nil
}

// CompleteMultipartUpload concatenates matching parts into one object.
func (m *InMemoryObjectStorage) CompleteMultipartUpload(
	ctx context.Context,
	key string,
	uploadID string,
	parts []storage.MultipartPart,
) error {
	if err := memoryContextError(ctx); err != nil {
		return err
	}
	if len(parts) == 0 {
		return fmt.Errorf("multipart parts are required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	upload, ok := m.multiparts[uploadID]
	if !ok || upload.key != key {
		return fmt.Errorf("memory multipart %q: %w", uploadID, storage.ErrMultipartUploadNotFound)
	}
	sorted := append([]storage.MultipartPart(nil), parts...)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].PartNumber < sorted[j].PartNumber
	})
	var combined bytes.Buffer
	for i, part := range sorted {
		if i > 0 && sorted[i-1].PartNumber == part.PartNumber {
			return fmt.Errorf("duplicate multipart part %d", part.PartNumber)
		}
		stored, exists := upload.parts[part.PartNumber]
		if !exists || stored.etag != part.ETag {
			return fmt.Errorf("multipart part %d does not match", part.PartNumber)
		}
		combined.Write(stored.data)
	}
	m.objects[key] = memoryObject{
		data:        combined.Bytes(),
		contentType: upload.contentType,
		etag:        m.nextETagValue(),
	}
	delete(m.multiparts, uploadID)
	return nil
}

// AbortMultipartUpload removes an in-progress multipart upload.
func (m *InMemoryObjectStorage) AbortMultipartUpload(
	ctx context.Context,
	key string,
	uploadID string,
) error {
	if err := memoryContextError(ctx); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	upload, ok := m.multiparts[uploadID]
	if !ok || upload.key != key {
		return fmt.Errorf("memory multipart %q: %w", uploadID, storage.ErrMultipartUploadNotFound)
	}
	delete(m.multiparts, uploadID)
	return nil
}

// PresignPutObject returns a deterministic fake PUT URL.
func (m *InMemoryObjectStorage) PresignPutObject(
	ctx context.Context,
	key string,
	opts storage.PresignPutOptions,
) (*storage.PresignedRequest, error) {
	if err := memoryContextError(ctx); err != nil {
		return nil, err
	}
	if key == "" {
		return nil, fmt.Errorf("object key is required")
	}
	return &storage.PresignedRequest{
		URL:     "https://memory.invalid/" + url.PathEscape(key) + "?X-Amz-Signature=memory",
		Method:  http.MethodPut,
		Headers: http.Header{},
	}, nil
}

// PresignUploadPart returns a deterministic fake UploadPart URL.
func (m *InMemoryObjectStorage) PresignUploadPart(
	ctx context.Context,
	key string,
	uploadID string,
	partNumber int32,
	opts storage.PresignUploadPartOptions,
) (*storage.PresignedRequest, error) {
	if err := memoryContextError(ctx); err != nil {
		return nil, err
	}
	if err := validateMemoryPart(key, uploadID, partNumber); err != nil {
		return nil, err
	}
	query := url.Values{
		"partNumber":      {strconv.FormatInt(int64(partNumber), 10)},
		"uploadId":        {uploadID},
		"X-Amz-Signature": {"memory"},
	}
	return &storage.PresignedRequest{
		URL:     "https://memory.invalid/" + url.PathEscape(key) + "?" + query.Encode(),
		Method:  http.MethodPut,
		Headers: http.Header{},
	}, nil
}

func validateMemoryPart(key, uploadID string, partNumber int32) error {
	if key == "" {
		return fmt.Errorf("object key is required")
	}
	if uploadID == "" {
		return fmt.Errorf("multipart upload id is required")
	}
	if partNumber < 1 || partNumber > 10_000 {
		return fmt.Errorf("invalid multipart part number %d", partNumber)
	}
	return nil
}

func memoryContextError(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}
