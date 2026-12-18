package core

// PermissionEvaluator is the identity bounded context's unified resource
// permission port. It is pure: implementations must not perform I/O, and all
// facts are supplied by PermissionRequest.
//
// Other bounded contexts consume this port through the top-level identity
// package (internal/domain/identity/ports.go).
type PermissionEvaluator interface {
	Evaluate(req PermissionRequest) PermissionDecision
}

var _ PermissionEvaluator = (*Evaluator)(nil)
