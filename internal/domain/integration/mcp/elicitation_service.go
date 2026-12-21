package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

const (
	// MaxElicitationRounds bounds multi-round input_required continuations.
	MaxElicitationRounds = 10
	// DefaultElicitationTimeout bounds a pending user interaction when the
	// caller supplies neither a deadline nor a context deadline.
	DefaultElicitationTimeout = 5 * time.Minute
)

// ElicitationKind describes which MCP elicitation shape created a pending item.
type ElicitationKind string

const (
	ElicitationKindLegacyRequest       ElicitationKind = "legacy_request"
	ElicitationKindModernInputRequired ElicitationKind = "modern_input_required"
	ElicitationKindLegacyURL           ElicitationKind = "legacy_url"
)

// ElicitationStatus is the durable state of one pending elicitation.
type ElicitationStatus string

const (
	ElicitationStatusPending   ElicitationStatus = "pending"
	ElicitationStatusResolving ElicitationStatus = "resolving"
	ElicitationStatusResolved  ElicitationStatus = "resolved"
	ElicitationStatusDeclined  ElicitationStatus = "declined"
	ElicitationStatusCanceled  ElicitationStatus = "canceled"
	ElicitationStatusTimedOut  ElicitationStatus = "timed_out"
)

// PendingElicitation is the public projection safe for UI and model context.
// It never contains requestState, answers, arguments or transport credentials.
type PendingElicitation struct {
	ID               string                        `json:"id"`
	Kind             ElicitationKind               `json:"kind"`
	Round            int                           `json:"round"`
	Requests         map[string]core.ElicitRequest `json:"requests"`
	Status           ElicitationStatus             `json:"status"`
	Resolving        bool                          `json:"resolving"`
	ContinuationOnly bool                          `json:"continuationOnly,omitempty"`
	Deadline         time.Time                     `json:"deadline"`
}

// ElicitationOutcome is the public state result of a resolution attempt.
type ElicitationOutcome struct {
	ID     string            `json:"id"`
	Status ElicitationStatus `json:"status"`
}

// ElicitationServiceOptions configures an ElicitationService.
type ElicitationServiceOptions struct {
	Store          ElicitationStore
	Now            func() time.Time
	NewID          func() string
	OnPending      func(PendingElicitation)
	DefaultTimeout time.Duration
}

// ElicitationService owns the elicit -> suspend -> wait -> resolve/cancel/
// timeout state machine and its injectable store.
type ElicitationService struct {
	store          ElicitationStore
	now            func() time.Time
	newID          func() string
	onPending      func(PendingElicitation)
	defaultTimeout time.Duration

	mu      sync.Mutex
	waiters map[string]map[chan struct{}]struct{}
}

// requestState is the private modern continuation token. It is intentionally
// unexported so no public API, serialization or log path can expose it.
type requestState string

type elicitationCheckpoint struct {
	Round     int          `json:"round"`
	LegacyURL bool         `json:"legacyUrl,omitempty"`
	HasState  bool         `json:"hasState,omitempty"`
	State     requestState `json:"requestState,omitempty"`
}

type elicitationRecord struct {
	Pending             PendingElicitation           `json:"pending"`
	Checkpoint          elicitationCheckpoint        `json:"checkpoint"`
	ToolCallID          string                       `json:"toolCallId,omitempty"`
	CallHash            string                       `json:"callHash,omitempty"`
	Binding             string                       `json:"binding,omitempty"`
	SupersededBy        string                       `json:"supersededBy,omitempty"`
	ResolutionRequestID string                       `json:"resolutionRequestId,omitempty"`
	ResolutionHash      string                       `json:"resolutionHash,omitempty"`
	Responses           map[string]core.ElicitResult `json:"responses,omitempty"`
}

type suspension struct {
	ID         string
	Kind       ElicitationKind
	Round      int
	Requests   map[string]core.ElicitRequest
	Checkpoint elicitationCheckpoint
	Deadline   time.Time
	ToolCallID string
	CallHash   string
	Binding    string
}

// NewElicitationService creates the state machine with sensible defaults.
func NewElicitationService(opts ElicitationServiceOptions) *ElicitationService {
	store := opts.Store
	if store == nil {
		store = NewMemoryElicitationStore()
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	newID := opts.NewID
	if newID == nil {
		newID = defaultElicitationID
	}
	timeout := opts.DefaultTimeout
	if timeout <= 0 {
		timeout = DefaultElicitationTimeout
	}
	return &ElicitationService{
		store:          store,
		now:            now,
		newID:          newID,
		onPending:      opts.OnPending,
		defaultTimeout: timeout,
		waiters:        make(map[string]map[chan struct{}]struct{}),
	}
}

func defaultElicitationID() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "elc_" + hex.EncodeToString([]byte(time.Now().Format(time.RFC3339Nano)))
	}
	return "elc_" + hex.EncodeToString(raw[:])
}

func (s *ElicitationService) suspend(ctx context.Context, input suspension) (*PendingElicitation, error) {
	if input.ID == "" {
		input.ID = s.newID()
	}
	switch input.Kind {
	case ElicitationKindLegacyRequest, ElicitationKindModernInputRequired, ElicitationKindLegacyURL:
	default:
		return nil, invalidArgumentError("elicitation", "unknown MCP elicitation kind")
	}
	if input.Round <= 0 {
		input.Round = 1
	}
	if input.Round > MaxElicitationRounds {
		return nil, protocolError("elicitation", "MCP elicitation exceeded the maximum rounds")
	}
	if len(input.Requests) == 0 && !input.Checkpoint.HasState {
		return nil, invalidArgumentError("elicitation", "MCP elicitation requires input requests or request state")
	}
	for _, request := range input.Requests {
		if err := core.ValidateElicitRequest(request); err != nil {
			return nil, invalidArgumentError("elicitation", "invalid MCP elicitation request")
		}
	}
	deadline := input.Deadline
	if deadline.IsZero() {
		if ctxDeadline, ok := ctx.Deadline(); ok {
			deadline = ctxDeadline
		} else {
			deadline = s.now().Add(s.defaultTimeout)
		}
	}

	requests := cloneElicitRequests(input.Requests)
	pending := PendingElicitation{
		ID:               input.ID,
		Kind:             input.Kind,
		Round:            input.Round,
		Requests:         requests,
		Status:           ElicitationStatusPending,
		ContinuationOnly: len(requests) == 0,
		Deadline:         deadline,
	}
	record := &elicitationRecord{
		Pending:    pending,
		Checkpoint: input.Checkpoint,
		ToolCallID: input.ToolCallID,
		CallHash:   input.CallHash,
		Binding:    input.Binding,
	}
	if record.Checkpoint.Round == 0 {
		record.Checkpoint.Round = input.Round
	}
	payload, err := json.Marshal(record)
	if err != nil {
		return nil, internalError("elicitation")
	}
	if err := s.store.Create(ctx, pending.ID, payload); err != nil {
		if errors.Is(err, ErrElicitationConflict) {
			return nil, &Error{
				Kind:    ErrorKindConflict,
				Op:      "elicitation",
				Message: "MCP elicitation id already exists",
			}
		}
		return nil, s.storeError(ctx.Err(), err)
	}
	public := clonePending(pending)
	if s.onPending != nil {
		s.onPending(clonePending(public))
	}
	return &public, nil
}

// Get returns the public projection for one elicitation. A pending elicitation
// whose deadline has passed is transitioned to timed_out before projection.
func (s *ElicitationService) Get(ctx context.Context, id string) (*PendingElicitation, error) {
	for attempt := 0; attempt < 2; attempt++ {
		record, version, err := s.loadRecord(ctx, id)
		if err != nil {
			return nil, err
		}
		if record.Pending.Status == ElicitationStatusPending &&
			!record.Pending.Deadline.IsZero() &&
			!s.now().Before(record.Pending.Deadline) {
			if updated, ok := s.transition(ctx, record, version, ElicitationStatusTimedOut); ok && updated != nil {
				record = updated
			} else {
				continue
			}
		}
		public := clonePending(record.Pending)
		return &public, nil
	}
	return nil, &Error{
		Kind:    ErrorKindConflict,
		Op:      "elicitation",
		Message: "MCP elicitation state changed concurrently",
	}
}

// Binding returns the private continuation binding associated with one
// elicitation. It never exposes requestState or answers and lets the caller
// verify ownership before resolving, cancelling or resuming the item.
func (s *ElicitationService) Binding(ctx context.Context, id string) (string, error) {
	record, _, err := s.loadRecord(ctx, id)
	if err != nil {
		return "", err
	}
	return record.Binding, nil
}

// Resolve validates and stores the user's first-winner response.
func (s *ElicitationService) Resolve(
	ctx context.Context,
	id string,
	resolutionRequestID string,
	responses map[string]core.ElicitResult,
) (*ElicitationOutcome, error) {
	if resolutionRequestID == "" {
		return nil, invalidArgumentError("elicitation", "resolution request id is required")
	}
	if responses == nil {
		return nil, invalidArgumentError("elicitation", "MCP elicitation responses are required")
	}
	cloned, err := cloneElicitResults(responses)
	if err != nil {
		return nil, invalidArgumentError("elicitation", "invalid MCP elicitation response")
	}
	hash, err := hashResponses(cloned)
	if err != nil {
		return nil, invalidArgumentError("elicitation", "invalid MCP elicitation response")
	}

	for attempt := 0; attempt < 8; attempt++ {
		record, version, loadErr := s.loadRecord(ctx, id)
		if loadErr != nil {
			return nil, loadErr
		}
		if record.ResolutionRequestID != "" {
			if record.ResolutionRequestID == resolutionRequestID {
				if record.ResolutionHash == hash {
					return &ElicitationOutcome{ID: id, Status: record.Pending.Status}, nil
				}
				return nil, &Error{
					Kind:    ErrorKindConflict,
					Op:      "elicitation",
					Message: "MCP resolution id was reused for a different response",
				}
			}
			return nil, s.terminalError(record)
		}
		if record.SupersededBy != "" {
			return nil, &Error{
				Kind:    ErrorKindConflict,
				Op:      "elicitation",
				Message: "MCP elicitation was superseded by a newer round",
			}
		}
		if record.Pending.Status != ElicitationStatusPending {
			return nil, s.terminalError(record)
		}
		if !record.Pending.Deadline.IsZero() && !s.now().Before(record.Pending.Deadline) {
			if _, updated := s.transition(ctx, record, version, ElicitationStatusTimedOut); updated {
				s.broadcast(id)
			}
			continue
		}
		if validationErr := validateResolution(record, responses); validationErr != nil {
			return nil, validationErr
		}

		status := resolutionStatus(responses)
		updated := cloneRecord(record)
		updated.Pending.Status = status
		updated.Pending.Resolving = status == ElicitationStatusResolving
		updated.ResolutionRequestID = resolutionRequestID
		updated.ResolutionHash = hash
		updated.Responses = cloned
		payload, marshalErr := json.Marshal(updated)
		if marshalErr != nil {
			return nil, internalError("elicitation")
		}
		if _, updateErr := s.store.Update(ctx, id, version, payload); updateErr != nil {
			if errors.Is(updateErr, ErrElicitationConflict) {
				continue
			}
			return nil, s.storeError(ctx.Err(), updateErr)
		}
		s.broadcast(id)
		return &ElicitationOutcome{ID: id, Status: status}, nil
	}
	return nil, &Error{
		Kind:    ErrorKindConflict,
		Op:      "elicitation",
		Message: "MCP elicitation state changed concurrently",
	}
}

// Wait blocks until the elicitation reaches a resolving/resolved or terminal
// state. It never supplies an answer automatically.
func (s *ElicitationService) Wait(ctx context.Context, id string) (*ElicitationOutcome, error) {
	_, outcome, err := s.wait(ctx, id, false)
	return outcome, err
}

func (s *ElicitationService) waitForDecision(
	ctx context.Context,
	id string,
) (map[string]core.ElicitResult, *ElicitationOutcome, error) {
	return s.wait(ctx, id, true)
}

func (s *ElicitationService) wait(
	ctx context.Context,
	id string,
	needResponses bool,
) (map[string]core.ElicitResult, *ElicitationOutcome, error) {
	waiter := make(chan struct{}, 1)
	s.addWaiter(id, waiter)
	defer s.removeWaiter(id, waiter)

	for {
		record, version, err := s.loadRecord(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		switch record.Pending.Status {
		case ElicitationStatusPending:
			if record.SupersededBy != "" {
				return nil, nil, &Error{
					Kind:    ErrorKindConflict,
					Op:      "elicitation",
					Message: "MCP elicitation was superseded by a newer round",
				}
			}
		case ElicitationStatusResolving:
			if needResponses {
				return cloneElicitResultsUnchecked(record.Responses),
					&ElicitationOutcome{ID: id, Status: record.Pending.Status}, nil
			}
			return nil, &ElicitationOutcome{ID: id, Status: record.Pending.Status}, nil
		case ElicitationStatusResolved:
			return nil, &ElicitationOutcome{ID: id, Status: record.Pending.Status}, nil
		default:
			return nil, nil, s.terminalError(record)
		}

		remaining := record.Pending.Deadline.Sub(s.now())
		if remaining <= 0 {
			if _, updated := s.transition(ctx, record, version, ElicitationStatusTimedOut); updated {
				s.broadcast(id)
			}
			continue
		}
		timer := time.NewTimer(remaining)
		select {
		case <-waiter:
			stopTimer(timer)
		case <-timer.C:
		case <-ctx.Done():
			stopTimer(timer)
			if ctx.Err() == context.DeadlineExceeded {
				s.expireIfPending(ctx, id)
				return nil, nil, contextError("elicitation", ctx.Err())
			}
			s.cancelIfPending(ctx, id)
			return nil, nil, contextError("elicitation", ctx.Err())
		}
	}
}

// Cancel transitions a pending elicitation to canceled.
func (s *ElicitationService) Cancel(ctx context.Context, id string) error {
	for attempt := 0; attempt < 4; attempt++ {
		record, version, err := s.loadRecord(ctx, id)
		if err != nil {
			return err
		}
		if record.SupersededBy != "" {
			return &Error{
				Kind:    ErrorKindConflict,
				Op:      "elicitation",
				Message: "MCP elicitation was superseded by a newer round",
			}
		}
		switch record.Pending.Status {
		case ElicitationStatusCanceled:
			return nil
		case ElicitationStatusPending:
			updated := cloneRecord(record)
			updated.Pending.Status = ElicitationStatusCanceled
			updated.Pending.Resolving = false
			payload, marshalErr := json.Marshal(updated)
			if marshalErr != nil {
				return internalError("elicitation")
			}
			if _, updateErr := s.store.Update(ctx, id, version, payload); updateErr != nil {
				if errors.Is(updateErr, ErrElicitationConflict) {
					continue
				}
				return s.storeError(ctx.Err(), updateErr)
			}
			s.broadcast(id)
			return nil
		default:
			return s.terminalError(record)
		}
	}
	return &Error{Kind: ErrorKindConflict, Op: "elicitation", Message: "MCP elicitation state changed concurrently"}
}

func (s *ElicitationService) complete(ctx context.Context, id string) error {
	for attempt := 0; attempt < 4; attempt++ {
		record, version, err := s.loadRecord(ctx, id)
		if err != nil {
			return err
		}
		if record.Pending.Status == ElicitationStatusResolved {
			return nil
		}
		if record.Pending.Status != ElicitationStatusResolving && record.Pending.Status != ElicitationStatusPending {
			return nil
		}
		updated := cloneRecord(record)
		updated.Pending.Status = ElicitationStatusResolved
		updated.Pending.Resolving = false
		updated.Responses = nil
		updated.Checkpoint.State = ""
		updated.Checkpoint.HasState = false
		payload, marshalErr := json.Marshal(updated)
		if marshalErr != nil {
			return internalError("elicitation")
		}
		if _, updateErr := s.store.Update(ctx, id, version, payload); updateErr != nil {
			if errors.Is(updateErr, ErrElicitationConflict) {
				continue
			}
			return s.storeError(ctx.Err(), updateErr)
		}
		s.broadcast(id)
		return nil
	}
	return &Error{Kind: ErrorKindConflict, Op: "elicitation", Message: "MCP elicitation state changed concurrently"}
}

func (s *ElicitationService) supersede(ctx context.Context, oldID, newID string) error {
	for attempt := 0; attempt < 4; attempt++ {
		record, version, err := s.loadRecord(ctx, oldID)
		if err != nil {
			return err
		}
		if record.Pending.Status == ElicitationStatusResolved && record.SupersededBy == newID {
			return nil
		}
		updated := cloneRecord(record)
		updated.SupersededBy = newID
		updated.Pending.Status = ElicitationStatusResolved
		updated.Pending.Resolving = false
		updated.Responses = nil
		updated.Checkpoint.State = ""
		updated.Checkpoint.HasState = false
		payload, marshalErr := json.Marshal(updated)
		if marshalErr != nil {
			return internalError("elicitation")
		}
		if _, updateErr := s.store.Update(ctx, oldID, version, payload); updateErr != nil {
			if errors.Is(updateErr, ErrElicitationConflict) {
				continue
			}
			return s.storeError(ctx.Err(), updateErr)
		}
		s.broadcast(oldID)
		return nil
	}
	return &Error{Kind: ErrorKindConflict, Op: "elicitation", Message: "MCP elicitation state changed concurrently"}
}

func (s *ElicitationService) transition(
	ctx context.Context,
	record *elicitationRecord,
	version uint64,
	status ElicitationStatus,
) (*elicitationRecord, bool) {
	updated := cloneRecord(record)
	updated.Pending.Status = status
	updated.Pending.Resolving = false
	payload, err := json.Marshal(updated)
	if err != nil {
		return nil, false
	}
	if _, err := s.store.Update(ctx, record.Pending.ID, version, payload); err != nil {
		return nil, false
	}
	return updated, true
}

func (s *ElicitationService) expireIfPending(ctx context.Context, id string) {
	record, version, err := s.loadRecord(ctx, id)
	if err != nil || record.Pending.Status != ElicitationStatusPending {
		return
	}
	if updated, ok := s.transition(ctx, record, version, ElicitationStatusTimedOut); ok && updated != nil {
		s.broadcast(id)
	}
}

func (s *ElicitationService) cancelIfPending(ctx context.Context, id string) {
	record, version, err := s.loadRecord(ctx, id)
	if err != nil || record.Pending.Status != ElicitationStatusPending {
		return
	}
	if updated, ok := s.transition(ctx, record, version, ElicitationStatusCanceled); ok && updated != nil {
		s.broadcast(id)
	}
}

func (s *ElicitationService) loadRecord(ctx context.Context, id string) (*elicitationRecord, uint64, error) {
	if id == "" {
		return nil, 0, &Error{Kind: ErrorKindNotFound, Op: "elicitation", Message: "MCP elicitation not found"}
	}
	payload, version, err := s.store.Get(ctx, id)
	if err != nil {
		if errors.Is(err, ErrElicitationNotFound) {
			return nil, 0, &Error{
				Kind:    ErrorKindNotFound,
				Op:      "elicitation",
				Message: "MCP elicitation not found",
			}
		}
		return nil, 0, s.storeError(ctx.Err(), err)
	}
	var record elicitationRecord
	if err := json.Unmarshal(payload, &record); err != nil {
		return nil, 0, internalError("elicitation")
	}
	if record.Responses != nil {
		cloned, cloneErr := cloneElicitResults(record.Responses)
		if cloneErr != nil {
			return nil, 0, internalError("elicitation")
		}
		record.Responses = cloned
	}
	return &record, version, nil
}

func (s *ElicitationService) storeError(ctxErr, err error) *Error {
	if ctxErr != nil {
		if errors.Is(ctxErr, context.DeadlineExceeded) {
			return &Error{Kind: ErrorKindTimeout, Op: "elicitation", Message: "MCP elicitation timed out"}
		}
		if errors.Is(ctxErr, context.Canceled) {
			return &Error{Kind: ErrorKindCanceled, Op: "elicitation", Message: "MCP elicitation canceled"}
		}
	}
	var mcpErr *Error
	if errors.As(err, &mcpErr) {
		return mcpErr
	}
	return internalError("elicitation")
}

func (s *ElicitationService) terminalError(record *elicitationRecord) *Error {
	switch record.Pending.Status {
	case ElicitationStatusDeclined:
		return userDeclinedError("elicitation")
	case ElicitationStatusCanceled:
		return elicitationCanceledError("elicitation")
	case ElicitationStatusTimedOut:
		return elicitationTimeoutError("elicitation")
	case ElicitationStatusResolving, ElicitationStatusResolved:
		return &Error{
			Kind:    ErrorKindConflict,
			Op:      "elicitation",
			Message: "MCP elicitation is already resolved",
		}
	default:
		return &Error{
			Kind:    ErrorKindConflict,
			Op:      "elicitation",
			Message: "MCP elicitation is not pending",
		}
	}
}

func (s *ElicitationService) addWaiter(id string, ch chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	set := s.waiters[id]
	if set == nil {
		set = make(map[chan struct{}]struct{})
		s.waiters[id] = set
	}
	set[ch] = struct{}{}
}

func (s *ElicitationService) removeWaiter(id string, ch chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	set := s.waiters[id]
	if set == nil {
		return
	}
	delete(set, ch)
	if len(set) == 0 {
		delete(s.waiters, id)
	}
}

func (s *ElicitationService) broadcast(id string) {
	s.mu.Lock()
	set := s.waiters[id]
	channels := make([]chan struct{}, 0, len(set))
	for ch := range set {
		channels = append(channels, ch)
	}
	s.mu.Unlock()
	for _, ch := range channels {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func validateResolution(record *elicitationRecord, responses map[string]core.ElicitResult) error {
	if len(record.Pending.Requests) == 0 {
		if len(responses) != 1 {
			return invalidArgumentError("elicitation", "MCP elicitation response does not match pending requests")
		}
		control, exists := responses[core.ContinuationControlKey]
		if !exists {
			return invalidArgumentError("elicitation", "MCP elicitation response does not match pending requests")
		}
		if control.Content != nil {
			return invalidArgumentError("elicitation", "continuation control cannot contain form data")
		}
		switch control.Action {
		case core.ElicitActionAccept, core.ElicitActionDecline, core.ElicitActionCancel:
			return nil
		default:
			return invalidArgumentError("elicitation", "invalid MCP elicitation action")
		}
	}
	if len(responses) != len(record.Pending.Requests) {
		return invalidArgumentError("elicitation", "MCP elicitation response does not match pending requests")
	}
	for key, request := range record.Pending.Requests {
		response, exists := responses[key]
		if !exists {
			return invalidArgumentError("elicitation", "MCP elicitation response does not match pending requests")
		}
		if err := core.ValidateElicitResult(request, response); err != nil {
			return invalidArgumentError("elicitation", "invalid MCP elicitation response")
		}
	}
	return nil
}

func resolutionStatus(responses map[string]core.ElicitResult) ElicitationStatus {
	status := ElicitationStatusResolving
	for _, response := range responses {
		switch response.Action {
		case core.ElicitActionDecline:
			return ElicitationStatusDeclined
		case core.ElicitActionCancel:
			status = ElicitationStatusCanceled
		}
	}
	return status
}

func hashResponses(responses map[string]core.ElicitResult) (string, error) {
	payload, err := json.Marshal(responses)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

func cloneElicitResults(
	responses map[string]core.ElicitResult,
) (map[string]core.ElicitResult, error) {
	if responses == nil {
		return nil, nil
	}
	payload, err := json.Marshal(responses)
	if err != nil {
		return nil, err
	}
	var cloned map[string]core.ElicitResult
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if err := decoder.Decode(&cloned); err != nil {
		return nil, err
	}
	return cloned, nil
}

func cloneElicitResultsUnchecked(responses map[string]core.ElicitResult) map[string]core.ElicitResult {
	cloned, err := cloneElicitResults(responses)
	if err != nil {
		return nil
	}
	return cloned
}

func cloneRecord(record *elicitationRecord) *elicitationRecord {
	if record == nil {
		return nil
	}
	cloned := *record
	cloned.Pending = clonePending(record.Pending)
	if record.Responses != nil {
		cloned.Responses = cloneElicitResultsUnchecked(record.Responses)
	}
	return &cloned
}

func clonePending(pending PendingElicitation) PendingElicitation {
	cloned := pending
	cloned.Requests = cloneElicitRequests(pending.Requests)
	return cloned
}

func cloneElicitRequests(requests map[string]core.ElicitRequest) map[string]core.ElicitRequest {
	if requests == nil {
		return nil
	}
	out := make(map[string]core.ElicitRequest, len(requests))
	for key, request := range requests {
		copied := request
		if request.RequestedSchema != nil {
			copied.RequestedSchema = cloneFormSchema(request.RequestedSchema)
		}
		out[key] = copied
	}
	return out
}

func cloneFormSchema(schema *core.FormSchema) *core.FormSchema {
	if schema == nil {
		return nil
	}
	out := &core.FormSchema{
		Type:       schema.Type,
		Properties: make(map[string]core.FormField, len(schema.Properties)),
		Required:   append([]string(nil), schema.Required...),
	}
	for name, field := range schema.Properties {
		copied := field
		copied.Enum = append([]string(nil), field.Enum...)
		copied.EnumNames = append([]string(nil), field.EnumNames...)
		copied.OneOf = append([]core.FormOption(nil), field.OneOf...)
		if field.Items != nil {
			items := *field.Items
			items.Enum = append([]string(nil), field.Items.Enum...)
			items.AnyOf = append([]core.FormOption(nil), field.Items.AnyOf...)
			copied.Items = &items
		}
		if field.Default != nil {
			copied.Default = append(json.RawMessage(nil), field.Default...)
		}
		copied.MinLength = cloneInt(field.MinLength)
		copied.MaxLength = cloneInt(field.MaxLength)
		copied.Minimum = cloneFloat(field.Minimum)
		copied.Maximum = cloneFloat(field.Maximum)
		copied.MinItems = cloneInt(field.MinItems)
		copied.MaxItems = cloneInt(field.MaxItems)
		out.Properties[name] = copied
	}
	return out
}

func cloneInt(value *int) *int {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func cloneFloat(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func stopTimer(timer *time.Timer) {
	if timer != nil && !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
}

func internalError(op string) *Error {
	return &Error{Kind: ErrorKindInternal, Op: op, Message: "internal MCP error"}
}
