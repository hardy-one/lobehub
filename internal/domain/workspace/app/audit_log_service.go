package app

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// AuditLogService is the app-layer entry point for immutable workspace audit
// records. It binds the verified actor scope and shared clock to per-request
// stores; workspace and actor identity are never accepted from request data.
type AuditLogService struct {
	db  *sql.DB
	now func() time.Time
}

// NewAuditLogService creates the audit log service over db.
func NewAuditLogService(db *sql.DB, opts ...ServiceOption) *AuditLogService {
	probe := &LifecycleService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(probe)
		}
	}
	return &AuditLogService{db: db, now: probe.now}
}

func (s *AuditLogService) auditLogStore(actor Actor) *store.AuditLogStore {
	return store.NewAuditLogStore(s.db, store.AuditLogStoreOptions{
		UserID:      strings.TrimSpace(actor.UserID),
		WorkspaceID: projectActorOptions(actor),
		Clock:       s.now,
	})
}

// AppendAuditLog is the reusable internal write entry point for future domain
// instrumentation. The actor's verified workspace and user id are bound by the
// store, and metadata is sanitized before persistence.
func (s *AuditLogService) AppendAuditLog(
	ctx context.Context,
	actor Actor,
	input store.AuditLogAppendInput,
) (string, error) {
	return s.auditLogStore(actor).AppendAuditLog(ctx, input)
}

// ListAuditLogs lists records in the actor's workspace for owners/admins.
func (s *AuditLogService) ListAuditLogs(
	ctx context.Context,
	actor Actor,
	filter store.AuditLogFilter,
) (*store.AuditLogPage, error) {
	return s.auditLogStore(actor).List(ctx, filter)
}

// GetAuditLog returns one record from the actor's workspace for owners/admins.
func (s *AuditLogService) GetAuditLog(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AuditLogRecord, error) {
	return s.auditLogStore(actor).Get(ctx, id)
}
