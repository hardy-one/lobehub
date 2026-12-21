package store

import "errors"

var (
	// ErrWorkspaceScopeRequired is returned when an audit operation has no
	// verified workspace scope bound to the store.
	ErrWorkspaceScopeRequired = errors.New("workspace/store: workspace scope is required")
	// ErrAuditLogConflict matches a duplicate workspace_audit_logs primary key.
	ErrAuditLogConflict = errors.New("workspace/store: workspace audit log already exists")
)
