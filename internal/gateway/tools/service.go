package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	itools "github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

// ApprovalDecision is the dynamic approval resolver outcome.
type ApprovalDecision string

const (
	// ApprovalApproved grants the intervention.
	ApprovalApproved ApprovalDecision = "approved"
	// ApprovalDenied rejects the intervention.
	ApprovalDenied ApprovalDecision = "denied"
	// ApprovalPending parks the call until a human decision arrives.
	ApprovalPending ApprovalDecision = "pending"
)

// ApprovalRequest carries the verified scope and intervention context.
type ApprovalRequest struct {
	Scope          itools.Scope              `json:"scope"`
	ToolIdentifier string                    `json:"toolIdentifier"`
	Action         string                    `json:"action"`
	Policy         itools.InterventionPolicy `json:"policy"`
	Arguments      json.RawMessage           `json:"arguments,omitempty"`
}

// ApprovalResolver dynamically decides whether an intervention is granted.
type ApprovalResolver interface {
	Evaluate(ctx context.Context, req ApprovalRequest) (ApprovalDecision, string, error)
}

// ApprovalResolverFunc adapts a function to ApprovalResolver.
type ApprovalResolverFunc func(ctx context.Context, req ApprovalRequest) (ApprovalDecision, string, error)

// Evaluate implements ApprovalResolver.
func (f ApprovalResolverFunc) Evaluate(ctx context.Context, req ApprovalRequest) (ApprovalDecision, string, error) {
	if f == nil {
		return ApprovalPending, "approval resolver is not configured", nil
	}
	return f(ctx, req)
}

// StaticApprovalResolver returns a fixed decision and reason for every request.
type StaticApprovalResolver struct {
	Decision ApprovalDecision
	Reason   string
}

// Evaluate implements ApprovalResolver.
func (s StaticApprovalResolver) Evaluate(_ context.Context, _ ApprovalRequest) (ApprovalDecision, string, error) {
	return s.Decision, s.Reason, nil
}

// ServiceConfig configures the gateway Tier 2/3 tool service.
type ServiceConfig struct {
	Registry  *itools.Registry
	Tickets   TicketStore
	Approvals ApprovalResolver
	Now       func() time.Time
}

// Service adds dynamic approval, parked tickets and resume/cancel orchestration
// on top of the L3 ToolRegistry contracts.
type Service struct {
	registry  *itools.Registry
	tickets   TicketStore
	approvals ApprovalResolver
	now       func() time.Time
}

// NewService creates the Tier 2/3 tool service.
func NewService(cfg ServiceConfig) (*Service, error) {
	if cfg.Registry == nil {
		return nil, fmt.Errorf("gateway/tools: registry is required")
	}
	if cfg.Tickets == nil {
		return nil, fmt.Errorf("gateway/tools: ticket store is required")
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Service{
		registry:  cfg.Registry,
		tickets:   cfg.Tickets,
		approvals: cfg.Approvals,
		now:       now,
	}, nil
}

// Execute runs one tool call, resolving dynamic approval before delegating to
// the ToolRegistry (which keeps the static schema/permission/intervention gate).
func (s *Service) Execute(ctx context.Context, call itools.Call) (itools.Execution, error) {
	if s == nil || s.registry == nil {
		return itools.Execution{ToolIdentifier: call.Identifier, Action: call.Action}, itools.NewError(itools.ErrorCodeUnavailable, "tool service is not configured")
	}
	_, manifest, found := s.registry.Lookup(call.Identifier)
	if !found {
		return s.registry.Execute(ctx, call)
	}
	action, hasAction := manifest.Action(call.Action)
	if !hasAction {
		return s.registry.Execute(ctx, call)
	}
	policy := action.Intervention.Normalized()
	if policy.RequiresApproval() && !call.Approved && s.approvals != nil {
		decision, reason, err := s.approvals.Evaluate(ctx, ApprovalRequest{
			Scope:          call.Scope,
			ToolIdentifier: manifest.Identifier,
			Action:         action.Name,
			Policy:         policy,
			Arguments:      append(json.RawMessage(nil), call.Arguments...),
		})
		if err != nil {
			return itools.Execution{ToolIdentifier: manifest.Identifier, Action: action.Name},
				itools.NewError(itools.ErrorCodeUnavailable, "approval service is unavailable")
		}
		switch decision {
		case ApprovalApproved:
			call.Approved = true
		case ApprovalPending:
			payload, _ := json.Marshal(call)
			parked := itools.ParkedState{
				Status:         itools.RunStatusParked,
				Kind:           "approval",
				ToolIdentifier: manifest.Identifier,
				Action:         action.Name,
				Reason:         firstNonEmptyString(reason, "awaiting human approval"),
				ResumeAction:   "decideApproval",
			}
			ticket, createErr := s.tickets.Create(ctx, Ticket{
				Kind:           TicketKindApproval,
				Scope:          call.Scope,
				ToolIdentifier: manifest.Identifier,
				Action:         action.Name,
				Status:         TicketStatusParked,
				Reason:         parked.Reason,
				Payload:        payload,
				Parked:         &parked,
			})
			if createErr != nil {
				return itools.Execution{ToolIdentifier: manifest.Identifier, Action: action.Name},
					itools.NewError(itools.ErrorCodeUnavailable, "parked ticket storage is unavailable")
			}
			parked.TicketID = ticket.ID
			return itools.Execution{
				ToolIdentifier: manifest.Identifier,
				Action:         action.Name,
				Content:        "operation parked awaiting approval",
				Success:        false,
				Status:         itools.RunStatusParked,
				Parked:         &parked,
			}, nil
		default:
			interventionErr := itools.NewError(
				itools.ErrorCodeInterventionRequired,
				fmt.Sprintf("%s.%s requires human approval", manifest.Identifier, action.Name),
			)
			interventionErr.Intervention = &policy
			return itools.Execution{ToolIdentifier: manifest.Identifier, Action: action.Name}, interventionErr
		}
	}
	return s.registry.Execute(ctx, call)
}

// Resume resumes a parked runner/device/approval ticket.
func (s *Service) Resume(
	ctx context.Context,
	scope itools.Scope,
	ticketID string,
) (itools.Execution, error) {
	ticket, err := s.loadTicket(ctx, scope, ticketID)
	if err != nil {
		return itools.Execution{}, classifyServiceError(err)
	}
	if ticketExpired(ticket, s.now()) {
		ticket.Status = TicketStatusExpired
		_, _ = s.tickets.Update(ctx, *ticket)
		return itools.Execution{
			ToolIdentifier: ticket.ToolIdentifier,
			Action:         ticket.Action,
			Content:        "operation timed out",
			Status:         itools.RunStatusTimedOut,
		}, nil
	}
	if ticket.Status == TicketStatusCanceled || ticket.Status == TicketStatusRejected {
		return itools.Execution{
			ToolIdentifier: ticket.ToolIdentifier,
			Action:         ticket.Action,
			Content:        "operation canceled",
			Status:         itools.RunStatusCanceled,
		}, nil
	}
	if ticket.Kind == TicketKindApproval {
		if ticket.Status != TicketStatusApproved {
			return itools.Execution{ToolIdentifier: ticket.ToolIdentifier, Action: ticket.Action},
				itools.NewError(itools.ErrorCodeFailedPrecondition, "approval ticket requires a decision")
		}
		return s.executeApprovedTicket(ctx, ticket)
	}
	tool, ok := s.registry.Get(ticket.ToolIdentifier)
	if !ok {
		return itools.Execution{ToolIdentifier: ticket.ToolIdentifier, Action: ticket.Action},
			itools.NewError(itools.ErrorCodeNotFound, "parked tool is not registered")
	}
	asyncTool, ok := tool.(itools.AsyncTool)
	if !ok {
		return itools.Execution{ToolIdentifier: ticket.ToolIdentifier, Action: ticket.Action},
			itools.NewError(itools.ErrorCodeFailedPrecondition, "tool does not support resume")
	}
	output, err := asyncTool.Resume(ctx, scope, ticketID)
	if err != nil {
		return itools.Execution{ToolIdentifier: ticket.ToolIdentifier, Action: ticket.Action}, itools.ErrorCategory(err)
	}
	return executionFromOutput(ticket.ToolIdentifier, ticket.Action, output), nil
}

// Cancel cancels a parked runner/device/approval ticket.
func (s *Service) Cancel(
	ctx context.Context,
	scope itools.Scope,
	ticketID string,
) (itools.Execution, error) {
	ticket, err := s.loadTicket(ctx, scope, ticketID)
	if err != nil {
		return itools.Execution{}, classifyServiceError(err)
	}
	if ticket.Kind == TicketKindApproval {
		ticket.Status = TicketStatusCanceled
		_, _ = s.tickets.Update(ctx, *ticket)
		return itools.Execution{
			ToolIdentifier: ticket.ToolIdentifier,
			Action:         ticket.Action,
			Content:        "operation canceled",
			Status:         itools.RunStatusCanceled,
		}, nil
	}
	tool, ok := s.registry.Get(ticket.ToolIdentifier)
	if !ok {
		return itools.Execution{ToolIdentifier: ticket.ToolIdentifier, Action: ticket.Action},
			itools.NewError(itools.ErrorCodeNotFound, "parked tool is not registered")
	}
	asyncTool, ok := tool.(itools.AsyncTool)
	if !ok {
		return itools.Execution{ToolIdentifier: ticket.ToolIdentifier, Action: ticket.Action},
			itools.NewError(itools.ErrorCodeFailedPrecondition, "tool does not support cancel")
	}
	output, err := asyncTool.Cancel(ctx, scope, ticketID)
	if err != nil {
		return itools.Execution{ToolIdentifier: ticket.ToolIdentifier, Action: ticket.Action}, itools.ErrorCategory(err)
	}
	return executionFromOutput(ticket.ToolIdentifier, ticket.Action, output), nil
}

// DecideApproval records a human decision for a parked approval ticket and
// executes the original call when approved.
func (s *Service) DecideApproval(
	ctx context.Context,
	scope itools.Scope,
	ticketID string,
	approved bool,
) (itools.Execution, error) {
	ticket, err := s.loadTicket(ctx, scope, ticketID)
	if err != nil {
		return itools.Execution{}, classifyServiceError(err)
	}
	if ticket.Kind != TicketKindApproval {
		return itools.Execution{ToolIdentifier: ticket.ToolIdentifier, Action: ticket.Action},
			itools.NewError(itools.ErrorCodeFailedPrecondition, "ticket is not an approval ticket")
	}
	if ticketExpired(ticket, s.now()) {
		ticket.Status = TicketStatusExpired
		_, _ = s.tickets.Update(ctx, *ticket)
		return itools.Execution{ToolIdentifier: ticket.ToolIdentifier, Action: ticket.Action,
			Content: "operation timed out", Status: itools.RunStatusTimedOut}, nil
	}
	if !approved {
		ticket.Status = TicketStatusRejected
		_, _ = s.tickets.Update(ctx, *ticket)
		return itools.Execution{
			ToolIdentifier: ticket.ToolIdentifier,
			Action:         ticket.Action,
			Content:        "operation canceled",
			Status:         itools.RunStatusCanceled,
		}, nil
	}
	ticket.Status = TicketStatusApproved
	if _, err := s.tickets.Update(ctx, *ticket); err != nil {
		return itools.Execution{}, itools.NewError(itools.ErrorCodeUnavailable, "ticket storage is unavailable")
	}
	return s.executeApprovedTicket(ctx, ticket)
}

func (s *Service) executeApprovedTicket(ctx context.Context, ticket *Ticket) (itools.Execution, error) {
	var call itools.Call
	if err := json.Unmarshal(ticket.Payload, &call); err != nil {
		return itools.Execution{ToolIdentifier: ticket.ToolIdentifier, Action: ticket.Action},
			itools.NewError(itools.ErrorCodeFailedPrecondition, "approval ticket payload is invalid")
	}
	call.Approved = true
	execution, err := s.registry.Execute(ctx, call)
	if err != nil {
		return execution, err
	}
	ticket.Status = TicketStatusCompleted
	_, _ = s.tickets.Update(ctx, *ticket)
	return execution, nil
}

func (s *Service) loadTicket(
	ctx context.Context,
	scope itools.Scope,
	ticketID string,
) (*Ticket, error) {
	return loadVisibleTicket(ctx, s.tickets, scope, ticketID)
}

func classifyServiceError(err error) error {
	if errors.Is(err, ErrTicketNotFound) {
		return itools.NewError(itools.ErrorCodeNotFound, "ticket not found")
	}
	return itools.NewError(itools.ErrorCodeUnavailable, "ticket storage is unavailable")
}

func executionFromOutput(identifier, action string, output itools.ToolOutput) itools.Execution {
	status := output.Status
	if strings.TrimSpace(status) == "" {
		status = itools.RunStatusCompleted
	}
	return itools.Execution{
		ToolIdentifier: identifier,
		Action:         action,
		Content:        output.Content,
		Output:         output.Output,
		Status:         status,
		Parked:         output.Parked,
		Success:        status == itools.RunStatusCompleted,
	}
}
