package wiring

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
)

// StoredObjectKey normalizes a files.url value into an object key for callers
// that do not carry S3 bucket configuration (for example the in-memory fake).
// Empty, internal:// and /f/{id} proxy URLs are not stored objects and return
// ok=false.
func StoredObjectKey(storedURL string) (string, bool) {
	trimmed := strings.TrimSpace(storedURL)
	if trimmed == "" || strings.HasPrefix(trimmed, "internal://") {
		return "", false
	}
	if strings.HasPrefix(trimmed, "/f/") {
		return "", false
	}
	if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
		key := strings.TrimLeft(trimmed, "/")
		return key, key != ""
	}
	if _, isProxy := core.ExtractProxyFileID(trimmed); isProxy {
		return "", false
	}
	return core.ExtractStorageKeyFromURL(trimmed)
}

// ResolveObjectKey maps a stored files.url value to an object key using this
// adapter's bucket configuration. Full URLs are accepted only when they point
// at the configured bucket/endpoint, so deleting a row whose url is an
// external website never targets an unrelated object.
func (s *S3ObjectStorage) ResolveObjectKey(storedURL string) (string, bool) {
	if s == nil {
		return "", false
	}
	trimmed := strings.TrimSpace(storedURL)
	if trimmed == "" || strings.HasPrefix(trimmed, "internal://") {
		return "", false
	}
	if strings.HasPrefix(trimmed, "/f/") {
		return "", false
	}
	if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
		key := strings.TrimLeft(trimmed, "/")
		return key, key != ""
	}
	if _, isProxy := core.ExtractProxyFileID(trimmed); isProxy {
		return "", false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return "", false
	}
	key := strings.TrimLeft(parsed.EscapedPath(), "/")
	if key == "" {
		return "", false
	}
	if s.cfg.ForcePathStyle {
		if s.cfg.Bucket != "" {
			if trimmedKey, ok := strings.CutPrefix(key, s.cfg.Bucket+"/"); ok {
				return trimmedKey, trimmedKey != ""
			}
		}
		endpoint, endpointErr := url.Parse(s.cfg.Endpoint)
		if endpointErr != nil || endpoint.Host == "" ||
			!strings.EqualFold(endpoint.Host, parsed.Host) {
			return "", false
		}
		return key, true
	}
	if s.cfg.Bucket != "" && strings.HasPrefix(parsed.Host, s.cfg.Bucket+".") {
		return key, true
	}
	return "", false
}

// resolveStoredObjectKey prefers the bucket-aware resolver when the adapter
// provides one, falling back to generic stored-URL normalization.
func resolveStoredObjectKey(objectStorage ObjectStorage, storedURL string) (string, bool) {
	if resolver, ok := objectStorage.(interface {
		ResolveObjectKey(string) (string, bool)
	}); ok {
		return resolver.ResolveObjectKey(storedURL)
	}
	return StoredObjectKey(storedURL)
}

// FileObjectDeleter adapts ObjectStorage to store.FileObjectDeleter. Disabled
// object storage and already-missing objects are treated as no-ops so
// deployments without managed object storage keep the previous DB-only delete
// behavior and idempotent retries succeed.
type FileObjectDeleter struct {
	objectStorage ObjectStorage
}

var _ store.FileObjectDeleter = (*FileObjectDeleter)(nil)

// NewFileObjectDeleter builds the hard-delete object cleanup adapter.
func NewFileObjectDeleter(objectStorage ObjectStorage) *FileObjectDeleter {
	return &FileObjectDeleter{objectStorage: objectStorage}
}

// DeleteFileObject deletes the object backing storedURL when it maps to a
// managed storage key.
func (d *FileObjectDeleter) DeleteFileObject(ctx context.Context, storedURL string) error {
	if d == nil || d.objectStorage == nil {
		return nil
	}
	key, ok := resolveStoredObjectKey(d.objectStorage, storedURL)
	if !ok {
		return nil
	}
	err := d.objectStorage.DeleteObject(ctx, key)
	if err == nil ||
		errors.Is(err, ErrObjectStorageDisabled) ||
		errors.Is(err, storage.ErrObjectNotFound) {
		return nil
	}
	return err
}

// WriteUploadObject writes server-supplied upload content through the
// injectable object storage port.
func WriteUploadObject(
	ctx context.Context,
	objectStorage ObjectStorage,
	pathname string,
	content []byte,
	contentType string,
) error {
	if objectStorage == nil {
		return ErrObjectStorageDisabled
	}
	return objectStorage.PutObject(ctx, pathname, bytes.NewReader(content), storage.PutOptions{
		ContentType:   contentType,
		ContentLength: int64(len(content)),
	})
}

// DeleteUploadObject removes an upload reservation's multipart upload (when
// present) and stored object. Missing multipart uploads and objects are
// ignored so retries are idempotent.
func DeleteUploadObject(
	ctx context.Context,
	objectStorage ObjectStorage,
	pathname string,
	multipartUploadID string,
) error {
	if objectStorage == nil {
		return ErrObjectStorageDisabled
	}
	if multipartUploadID != "" {
		err := objectStorage.AbortMultipartUpload(ctx, pathname, multipartUploadID)
		if err != nil && !errors.Is(err, storage.ErrMultipartUploadNotFound) {
			return err
		}
	}
	err := objectStorage.DeleteObject(ctx, pathname)
	if err != nil && !errors.Is(err, storage.ErrObjectNotFound) {
		return err
	}
	return nil
}

// UploadSweepOptions configures SweepExpiredUploads.
type UploadSweepOptions struct {
	BatchSize         int
	Clock             func() time.Time
	SessionTTL        time.Duration
	CleanupLease      time.Duration
	TerminalRetention time.Duration
	// OnFailure observes per-upload cleanup failures before the row stays in
	// cleaning for a later retry. The failure never removes the row or object.
	OnFailure func(upload *store.FileUploadRecord, err error)
}

// UploadSweepOption customizes SweepExpiredUploads.
type UploadSweepOption func(*UploadSweepOptions)

// WithUploadSweepClock injects the clock used for expiry and retention checks.
func WithUploadSweepClock(clock func() time.Time) UploadSweepOption {
	return func(options *UploadSweepOptions) {
		if clock != nil {
			options.Clock = clock
		}
	}
}

// UploadSweepResult summarizes one expired-upload cleanup pass.
type UploadSweepResult struct {
	Claimed int
	Expired int
	Failed  int
	Deleted int64
}

// SweepExpiredUploads mirrors sweepFileUploads from the baseline: claim expired
// reservations (and stale cleaning leases) in the actor's scope, abort any
// multipart upload and delete the stored object, mark each successful cleanup
// expired, and prune terminal rows past their retention. A cleanup failure
// leaves the row in cleaning so a later sweep retries it.
func SweepExpiredUploads(
	ctx context.Context,
	db *sql.DB,
	actor app.Actor,
	objectStorage ObjectStorage,
	options ...UploadSweepOption,
) (UploadSweepResult, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return UploadSweepResult{}, err
	}
	if objectStorage == nil {
		return UploadSweepResult{}, ErrObjectStorageDisabled
	}
	config := UploadSweepOptions{BatchSize: 500}
	for _, option := range options {
		if option != nil {
			option(&config)
		}
	}
	if config.BatchSize <= 0 {
		config.BatchSize = 500
	}
	uploads := store.NewFileUploadStore(db, store.FileUploadStoreOptions{
		UserID:            actor.UserID,
		WorkspaceID:       workspaceIDPtr(actor.WorkspaceID),
		Clock:             config.Clock,
		SessionTTL:        config.SessionTTL,
		CleanupLease:      config.CleanupLease,
		TerminalRetention: config.TerminalRetention,
	})
	claimed, err := uploads.ClaimExpired(ctx, config.BatchSize)
	if err != nil {
		return UploadSweepResult{}, err
	}
	result := UploadSweepResult{Claimed: len(claimed)}
	for _, upload := range claimed {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if upload == nil {
			continue
		}
		if err := DeleteUploadObject(
			ctx, objectStorage, upload.Pathname, upload.MultipartUploadID,
		); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return result, ctxErr
			}
			notifyUploadSweepFailure(config.OnFailure, upload, err)
			result.Failed++
			continue
		}
		if _, err := uploads.MarkExpired(ctx, upload.ID); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return result, ctxErr
			}
			notifyUploadSweepFailure(config.OnFailure, upload, err)
			result.Failed++
			continue
		}
		result.Expired++
	}
	deleted, err := uploads.DeleteTerminal(ctx, config.BatchSize)
	if err != nil {
		return result, err
	}
	result.Deleted = deleted
	return result, nil
}

func notifyUploadSweepFailure(
	handler func(upload *store.FileUploadRecord, err error),
	upload *store.FileUploadRecord,
	err error,
) {
	if handler != nil && upload != nil && err != nil {
		handler(upload, err)
	}
}
