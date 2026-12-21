// Package workspace is the top-level bounded context package. Its ports.go file is the
// only cross-domain surface; other contexts must import this package instead of
// its api, app, or store subpackages.
package workspace

import "context"

// AuditLogAppend is a domain-safe audit event supplied to a scoped audit
// writer. Workspace and actor identity are bound by the writer created from a
// verified ActorContext and are intentionally absent from this payload.
type AuditLogAppend struct {
	ID           string
	Action       string
	ResourceType *string
	ResourceID   *string
	Metadata     map[string]any
	IPAddress    *string
}

// AuditLogWriter is the reusable cross-domain port for appending workspace
// audit events. Implementations must be bound to one verified workspace and
// actor; callers cannot override either identity.
type AuditLogWriter interface {
	AppendAuditLog(ctx context.Context, input AuditLogAppend) (string, error)
}
