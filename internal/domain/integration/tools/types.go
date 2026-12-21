// Package tools implements the integration bounded context tool registry and
// the first batch of in-process Tier 1 builtin tools (spec §6.5).
//
// Tools are registered with a JSON Schema Manifest, permission declarations
// and an InterventionPolicy. Executors receive validated arguments plus the
// caller's actor/workspace scope and depend only on domain ports injected by
// the composition root; they never reach into another domain's store.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Builtin tool identifiers mirror packages/builtin-tool-* /src/types.ts.
const (
	CalculatorIdentifier    = "lobe-calculator"
	KnowledgeBaseIdentifier = "lobe-knowledge-base"
	MemoryIdentifier        = "lobe-user-memory"
	MessageIdentifier       = "lobe-message"
	TaskIdentifier          = "lobe-task"
	GoalIdentifier          = "builtin-goal"
	LegacyGoalIdentifier    = "lobe-goal"
)

// Permission names declared by action manifests and granted through Scope.
const (
	PermissionCalculatorUse      = "calculator:use"
	PermissionKnowledgeBaseRead  = "knowledge-base:read"
	PermissionKnowledgeBaseWrite = "knowledge-base:write"
	PermissionMemoryRead         = "memory:read"
	PermissionMemoryWrite        = "memory:write"
	PermissionMessageRead        = "message:read"
	PermissionMessageWrite       = "message:write"
	PermissionTaskRead           = "task:read"
	PermissionTaskWrite          = "task:write"
	PermissionGoalWrite          = "goal:write"
)

// Intervention modes mirror the baseline HumanInterventionPolicy values that
// apply to builtin tool calls (never / required / always).
const (
	InterventionNever    = "never"
	InterventionRequired = "required"
	InterventionAlways   = "always"
)

// Error codes returned by Registry.Execute and tool executors.
const (
	ErrorCodeUnknownTool          = "unknown_tool"
	ErrorCodeUnknownAction        = "unknown_action"
	ErrorCodeInvalidArguments     = "invalid_arguments"
	ErrorCodeUnauthenticated      = "unauthenticated"
	ErrorCodePermissionDenied     = "permission_denied"
	ErrorCodeInterventionRequired = "intervention_required"
	ErrorCodeNotFound             = "not_found"
	ErrorCodeConflict             = "conflict"
	ErrorCodeFailedPrecondition   = "failed_precondition"
	ErrorCodeUnavailable          = "unavailable"
	ErrorCodeInternal             = "internal"
)

// Sentinel errors that ports may return (or wrap) to be classified safely.
// Any other error is reported as a sanitized internal error and never leaks
// its message to the tool caller.
var (
	ErrPermissionDenied   = errors.New("tools: permission denied")
	ErrNotFound           = errors.New("tools: not found")
	ErrConflict           = errors.New("tools: conflict")
	ErrInvalidInput       = errors.New("tools: invalid input")
	ErrFailedPrecondition = errors.New("tools: failed precondition")
	ErrUnavailable        = errors.New("tools: unavailable")
)

// Error is a classified, caller-safe tool error. Message never contains SQL,
// bound values or raw upstream errors; Cause is only exposed through Unwrap
// for internal logging.
type Error struct {
	Code         string
	Message      string
	Intervention *InterventionPolicy
	cause        error
}

// Error implements error.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// Unwrap exposes the wrapped cause to errors.Is/errors.As for logging.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// Kind returns the stable error code (kept as an alias of Code for callers
// that prefer categorization language).
func (e *Error) Kind() string {
	if e == nil {
		return ""
	}
	return e.Code
}

// NewError builds a classified tool error without an underlying cause.
func NewError(code, message string) *Error {
	return &Error{Code: code, Message: message}
}

func newCodedError(code, message string, cause error) *Error {
	return &Error{Code: code, Message: message, cause: cause}
}

// ErrorCategory maps an arbitrary error onto a classified *Error. Messages are
// fixed for infrastructure errors so upstream details cannot leak.
func ErrorCategory(err error) *Error {
	if err == nil {
		return nil
	}
	var toolErr *Error
	if errors.As(err, &toolErr) && toolErr != nil {
		if toolErr.Code == "" {
			toolErr = &Error{
				Code:    ErrorCodeInternal,
				Message: "tool execution failed",
				cause:   toolErr,
			}
		}
		return toolErr
	}
	switch {
	case errors.Is(err, context.Canceled):
		return &Error{Code: ErrorCodeUnavailable, Message: "operation canceled", cause: err}
	case errors.Is(err, context.DeadlineExceeded):
		return &Error{Code: ErrorCodeUnavailable, Message: "operation timed out", cause: err}
	case errors.Is(err, ErrPermissionDenied):
		return &Error{Code: ErrorCodePermissionDenied, Message: "permission denied", cause: err}
	case errors.Is(err, ErrNotFound):
		return &Error{Code: ErrorCodeNotFound, Message: "resource not found", cause: err}
	case errors.Is(err, ErrConflict):
		return &Error{Code: ErrorCodeConflict, Message: "resource conflict", cause: err}
	case errors.Is(err, ErrInvalidInput):
		return &Error{Code: ErrorCodeInvalidArguments, Message: "invalid input", cause: err}
	case errors.Is(err, ErrFailedPrecondition):
		return &Error{Code: ErrorCodeFailedPrecondition, Message: "operation is not available in the current state", cause: err}
	case errors.Is(err, ErrUnavailable):
		return &Error{Code: ErrorCodeUnavailable, Message: "tool dependency unavailable", cause: err}
	default:
		return &Error{Code: ErrorCodeInternal, Message: "tool execution failed", cause: err}
	}
}

// InterventionPolicy describes whether an action needs human approval and
// which approval type applies.
type InterventionPolicy struct {
	Mode   string `json:"mode"`
	Type   string `json:"type,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// Normalized returns the policy with an empty mode defaulted to never.
func (p InterventionPolicy) Normalized() InterventionPolicy {
	if strings.TrimSpace(p.Mode) == "" {
		p.Mode = InterventionNever
	}
	return p
}

// RequiresApproval reports whether the action must wait for human approval.
func (p InterventionPolicy) RequiresApproval() bool {
	mode := p.Normalized().Mode
	return mode == InterventionRequired || mode == InterventionAlways
}

// ActionManifest declares one callable action of a tool.
type ActionManifest struct {
	Name                 string             `json:"name"`
	Description          string             `json:"description"`
	Parameters           map[string]any     `json:"parameters"`
	Permissions          []string           `json:"permissions,omitempty"`
	Intervention         InterventionPolicy `json:"intervention"`
	MaxCallsPerOperation int                `json:"maxCallsPerOperation,omitempty"`
	Ordered              bool               `json:"ordered,omitempty"`
}

// Manifest is the registry-visible metadata of a builtin tool.
type Manifest struct {
	Identifier    string           `json:"identifier"`
	Aliases       []string         `json:"aliases,omitempty"`
	Name          string           `json:"name"`
	Description   string           `json:"description"`
	Avatar        string           `json:"avatar,omitempty"`
	SystemRole    string           `json:"systemRole,omitempty"`
	Type          string           `json:"type"`
	RequiresActor bool             `json:"requiresActor"`
	Actions       []ActionManifest `json:"actions"`
}

// Action looks up one action manifest by name.
func (m Manifest) Action(name string) (ActionManifest, bool) {
	for _, action := range m.Actions {
		if action.Name == name {
			return action, true
		}
	}
	return ActionManifest{}, false
}

// Scope carries verified actor/workspace identity and the caller's granted
// permissions into tool execution. Callers must populate it from
// authentication, never from tool arguments.
type Scope struct {
	UserID      string `json:"userId,omitempty"`
	WorkspaceID string `json:"workspaceId,omitempty"`
	AgentID     string `json:"agentId,omitempty"`
	ProjectID   string `json:"projectId,omitempty"`
	GroupID     string `json:"groupId,omitempty"`
	TopicID     string `json:"topicId,omitempty"`
	// DocumentID identifies the open page/document for page-scoped tools.
	DocumentID  string `json:"documentId,omitempty"`
	TaskID      string `json:"taskId,omitempty"`
	MessageID   string `json:"messageId,omitempty"`
	DeviceID    string `json:"deviceId,omitempty"`
	OperationID string `json:"operationId,omitempty"`
	// ToolCallID is the runtime tool-call id used for idempotent source ids.
	ToolCallID  string   `json:"toolCallId,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
}

// HasPermission reports whether the scope grants perm. "*" grants everything
// and "<resource>:*" grants every action within that resource.
func (s Scope) HasPermission(perm string) bool {
	for _, granted := range s.Permissions {
		granted = strings.TrimSpace(granted)
		switch {
		case granted == "":
		case granted == "*" || granted == perm:
			return true
		case strings.HasSuffix(granted, ":*") &&
			strings.HasPrefix(perm, strings.TrimSuffix(granted, "*")):
			return true
		}
	}
	return false
}

// Call is the uniform registry input. Arguments must be a JSON object.
type Call struct {
	Identifier string          `json:"identifier"`
	Action     string          `json:"action"`
	Arguments  json.RawMessage `json:"arguments,omitempty"`
	Scope      Scope           `json:"scope,omitempty"`
	// Approved signals that a required human intervention was granted.
	Approved bool `json:"approved,omitempty"`
}

// Execution is the successful result of a tool call.
type Execution struct {
	ToolIdentifier string       `json:"toolIdentifier"`
	Action         string       `json:"action"`
	Content        string       `json:"content"`
	Output         any          `json:"output,omitempty"`
	Success        bool         `json:"success"`
	Status         string       `json:"status,omitempty"`
	Parked         *ParkedState `json:"parked,omitempty"`
}

// Invocation is handed to a Tool executor after the registry has validated
// arguments, actor scope, permissions and intervention policy.
type Invocation struct {
	Action    string
	Arguments map[string]any
	Scope     Scope
}

// ToolOutput is what an executor returns on success.
type ToolOutput struct {
	Content string
	Output  any
	Status  string
	Parked  *ParkedState
}

// Tool is implemented by every builtin tool executor.
type Tool interface {
	Manifest() Manifest
	Execute(ctx context.Context, inv Invocation) (ToolOutput, error)
}

// actionError builds an invalid-arguments error with a safe message.
func actionError(action, field, reason string) *Error {
	msg := fmt.Sprintf("invalid arguments for %s", action)
	if field != "" {
		msg = fmt.Sprintf("invalid arguments for %s: %s", action, field)
	}
	if reason != "" {
		msg = msg + " " + reason
	}
	return NewError(ErrorCodeInvalidArguments, msg)
}
