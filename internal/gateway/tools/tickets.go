// Package tools wires the Tier 2/3 tool contracts to real gateway ports:
// HTTP runner, device tunnel relay, SSRF-safe HTTP, dynamic approval and a
// bounded parked-ticket store.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	integrationtools "github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

const (
	// TicketKindRunner marks parked external-runner work.
	TicketKindRunner = "runner"
	// TicketKindDevice marks parked device-tunnel work.
	TicketKindDevice = "device"
	// TicketKindApproval marks a dynamic approval wait.
	TicketKindApproval = "approval"
)

const (
	TicketStatusParked    = "parked"
	TicketStatusWaiting   = "waiting"
	TicketStatusCompleted = "completed"
	TicketStatusCanceled  = "canceled"
	TicketStatusExpired   = "expired"
	TicketStatusApproved  = "approved"
	TicketStatusRejected  = "rejected"
)

var (
	// ErrTicketNotFound hides missing or cross-scope tickets.
	ErrTicketNotFound = errors.New("gateway/tools: ticket not found")
	// ErrTicketExists rejects duplicate ticket ids.
	ErrTicketExists = errors.New("gateway/tools: ticket already exists")
)

// Ticket is one parked piece of external work (runner, device, or approval).
type Ticket struct {
	ID             string                        `json:"id"`
	Kind           string                        `json:"kind"`
	Scope          integrationtools.Scope        `json:"scope"`
	ToolIdentifier string                        `json:"toolIdentifier"`
	Action         string                        `json:"action"`
	Status         string                        `json:"status"`
	Reason         string                        `json:"reason,omitempty"`
	Payload        json.RawMessage               `json:"payload,omitempty"`
	Parked         *integrationtools.ParkedState `json:"parked,omitempty"`
	CreatedAt      time.Time                     `json:"createdAt"`
	UpdatedAt      time.Time                     `json:"updatedAt"`
	ExpiresAt      time.Time                     `json:"expiresAt"`
}

// TicketStore persists parked tickets. MemoryTicketStore is the single-process
// baseline; a Redis/PG implementation can be injected later.
type TicketStore interface {
	Create(ctx context.Context, ticket Ticket) (*Ticket, error)
	Get(ctx context.Context, id string) (*Ticket, error)
	Update(ctx context.Context, ticket Ticket) (*Ticket, error)
}

// MemoryTicketStore is a concurrency-safe in-memory TicketStore with TTL.
type MemoryTicketStore struct {
	mu      sync.Mutex
	tickets map[string]*Ticket
	now     func() time.Time
	ttl     time.Duration
}

// NewMemoryTicketStore creates an in-memory ticket store.
func NewMemoryTicketStore(now func() time.Time, ttl time.Duration) *MemoryTicketStore {
	if now == nil {
		now = time.Now
	}
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	return &MemoryTicketStore{
		tickets: make(map[string]*Ticket),
		now:     now,
		ttl:     ttl,
	}
}

// Create stores a new ticket. Missing ids are generated and missing creation
// timestamps/expiry are filled from the store clock.
func (s *MemoryTicketStore) Create(ctx context.Context, ticket Ticket) (*Ticket, error) {
	if s == nil {
		return nil, ErrTicketNotFound
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	now := s.now()
	if strings.TrimSpace(ticket.ID) == "" {
		ticket.ID = "tkt_" + uuid.NewString()
	}
	if strings.TrimSpace(ticket.Status) == "" {
		ticket.Status = TicketStatusParked
	}
	if ticket.CreatedAt.IsZero() {
		ticket.CreatedAt = now
	}
	ticket.UpdatedAt = now
	if ticket.ExpiresAt.IsZero() {
		ticket.ExpiresAt = now.Add(s.ttl)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.tickets[ticket.ID]; exists {
		return nil, fmt.Errorf("%w: %s", ErrTicketExists, ticket.ID)
	}
	copied := cloneTicket(ticket)
	s.tickets[ticket.ID] = &copied
	result := cloneTicket(copied)
	return &result, nil
}

// Get returns one ticket by id.
func (s *MemoryTicketStore) Get(ctx context.Context, id string) (*Ticket, error) {
	if s == nil {
		return nil, ErrTicketNotFound
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ticket := s.tickets[strings.TrimSpace(id)]
	if ticket == nil {
		return nil, ErrTicketNotFound
	}
	copied := cloneTicket(*ticket)
	return &copied, nil
}

// Update replaces an existing ticket.
func (s *MemoryTicketStore) Update(ctx context.Context, ticket Ticket) (*Ticket, error) {
	if s == nil {
		return nil, ErrTicketNotFound
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(ticket.ID) == "" {
		return nil, ErrTicketNotFound
	}
	ticket.UpdatedAt = s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.tickets[ticket.ID]; !exists {
		return nil, ErrTicketNotFound
	}
	copied := cloneTicket(ticket)
	s.tickets[ticket.ID] = &copied
	result := cloneTicket(copied)
	return &result, nil
}

func cloneTicket(ticket Ticket) Ticket {
	out := ticket
	if len(ticket.Payload) > 0 {
		out.Payload = append(json.RawMessage(nil), ticket.Payload...)
	}
	if ticket.Parked != nil {
		parked := *ticket.Parked
		if ticket.Parked.Metadata != nil {
			parked.Metadata = make(map[string]any, len(ticket.Parked.Metadata))
			for key, value := range ticket.Parked.Metadata {
				parked.Metadata[key] = value
			}
		}
		out.Parked = &parked
	}
	if len(ticket.Scope.Permissions) > 0 {
		out.Scope.Permissions = append([]string(nil), ticket.Scope.Permissions...)
	}
	return out
}

func ticketVisible(ticket *Ticket, scope integrationtools.Scope) bool {
	if ticket == nil {
		return false
	}
	if strings.TrimSpace(ticket.Scope.UserID) != strings.TrimSpace(scope.UserID) {
		return false
	}
	if strings.TrimSpace(ticket.Scope.WorkspaceID) != strings.TrimSpace(scope.WorkspaceID) {
		return false
	}
	if ticket.Scope.OperationID != "" && scope.OperationID != "" &&
		ticket.Scope.OperationID != scope.OperationID {
		return false
	}
	return true
}

func loadVisibleTicket(
	ctx context.Context,
	store TicketStore,
	scope integrationtools.Scope,
	ticketID string,
) (*Ticket, error) {
	if store == nil {
		return nil, fmt.Errorf("%w: ticket store is not configured", integrationtools.ErrUnavailable)
	}
	ticket, err := store.Get(ctx, strings.TrimSpace(ticketID))
	if err != nil {
		if errors.Is(err, ErrTicketNotFound) {
			return nil, ErrTicketNotFound
		}
		return nil, err
	}
	if !ticketVisible(ticket, scope) {
		return nil, ErrTicketNotFound
	}
	return ticket, nil
}

func ticketExpired(ticket *Ticket, now time.Time) bool {
	return ticket != nil && !ticket.ExpiresAt.IsZero() && now.After(ticket.ExpiresAt)
}
