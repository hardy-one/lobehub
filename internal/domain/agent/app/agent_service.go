package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// List pagination defaults mirror the baseline queryAgents zod input
// (limit max 100).
const (
	DefaultListLimit = 20
	MaxListLimit     = 100
)

// Slug update result reasons mirror the baseline updateSlug discriminated
// result.
const (
	SlugUpdateReasonInvalid  = "invalid"
	SlugUpdateReasonBuiltin  = "builtin"
	SlugUpdateReasonReserved = "reserved"
	SlugUpdateReasonTaken    = "taken"
)

// SlugUpdateResult reports the outcome of UpdateAgentSlug.
type SlugUpdateResult struct {
	Success bool
	Reason  string
	Slug    string
}

// ServiceOption customizes an AgentService.
type ServiceOption func(*AgentService)

// WithClock overrides the clock used for persisted timestamps and credential
// hint rotation stamps.
func WithClock(now func() time.Time) ServiceOption {
	return func(s *AgentService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithSecretCipher wires the keyvault port used to encrypt agent account
// credentials. Without it, metadata-only account writes work but
// SetAgentAccountCredential returns FailedPrecondition.
func WithSecretCipher(cipher agent.SecretCipher) ServiceOption {
	return func(s *AgentService) {
		s.cipher = cipher
	}
}

// AgentService implements the Agent and AgentAccount application rules over
// the PostgreSQL stores. It is stateless and safe for concurrent use.
type AgentService struct {
	db      *sql.DB
	members *store.MembershipStore
	cipher  agent.SecretCipher
	now     func() time.Time
}

// NewAgentService creates the agent application service.
func NewAgentService(db *sql.DB, opts ...ServiceOption) *AgentService {
	s := &AgentService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     time.Now,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *AgentService) agentStore(actor Actor) *store.AgentStore {
	return store.NewAgentStore(s.db, store.AgentStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func (s *AgentService) accountStore(actor Actor) *store.AgentAccountStore {
	return store.NewAgentAccountStore(s.db, store.AgentAccountStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

// normalizeAgencyConfig validates the JSON object shape and, in workspace
// scope, fills the selection policy defaults the baseline create path persists.
func normalizeAgencyConfig(value any, workspaceMode bool) (any, error) {
	if value == nil {
		if workspaceMode {
			return core.ApplyWorkspaceAgencyDefaults(nil), nil
		}
		return nil, nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, badRequest("agencyConfig must be a JSON object")
	}
	if workspaceMode {
		return core.ApplyWorkspaceAgencyDefaults(object), nil
	}
	return object, nil
}

func validateCreateAgentInput(input store.CreateAgentInput) error {
	if err := core.ValidateAgentTitle(input.Title); err != nil {
		return validationError(err)
	}
	if err := core.ValidateAgentName(input.Name); err != nil {
		return validationError(err)
	}
	if err := core.ValidateAgentDescription(input.Description); err != nil {
		return validationError(err)
	}
	if input.Slug != nil {
		if err := core.ValidateCreateAgentSlug(*input.Slug); err != nil {
			return validationError(err)
		}
	}
	visibility := input.Visibility
	if visibility == "" {
		visibility = core.DefaultAgentVisibility
	}
	if err := core.ValidateAgentVisibility(visibility); err != nil {
		return validationError(err)
	}
	return nil
}

// CreateAgent creates one agent row in the actor's personal or workspace
// scope. The caller must be a non-viewer workspace member when workspace
// scoped.
func (s *AgentService) CreateAgent(
	ctx context.Context,
	actor Actor,
	input store.CreateAgentInput,
) (*store.AgentRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if input.Visibility == "" {
		input.Visibility = core.DefaultAgentVisibility
	}
	if err := validateCreateAgentInput(input); err != nil {
		return nil, err
	}
	agencyConfig, err := normalizeAgencyConfig(input.AgencyConfig, access.workspace)
	if err != nil {
		return nil, err
	}
	input.AgencyConfig = agencyConfig

	if input.Slug != nil {
		slug := strings.TrimSpace(*input.Slug)
		switch {
		case slug == "":
			input.Slug = nil
		case core.IsReservedAgentSlug(slug) || core.IsPlatformAgentSlug(slug):
			// stripReservedSlug: user input must never claim a builtin or
			// platform slug; the column default then assigns a random slug.
			input.Slug = nil
		default:
			input.Slug = &slug
		}
	}
	if input.Slug == nil {
		generated, genErr := generateAgentSlug()
		if genErr != nil {
			return nil, internalError("generate agent slug", genErr)
		}
		input.Slug = &generated
	}
	generatedID, err := generateAgentID()
	if err != nil {
		return nil, internalError("generate agent id", err)
	}
	input.ID = generatedID

	rec, err := s.agentStore(normalized).Create(ctx, input)
	if err != nil {
		return nil, mapStoreError("create agent", err)
	}
	return rec, nil
}

// GetAgent returns one visible live agent by id.
func (s *AgentService) GetAgent(
	ctx context.Context,
	actor Actor,
	agentID string,
) (*store.AgentRecord, error) {
	if err := core.ValidateAgentID(agentID); err != nil {
		return nil, validationError(err)
	}
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.agentStore(normalized).GetByID(ctx, agentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent not found")
	}
	if err != nil {
		return nil, mapStoreError("get agent", err)
	}
	return rec, nil
}

// ResolveAgentIdBySlug resolves a caller-scoped slug to an agent id.
func (s *AgentService) ResolveAgentIdBySlug(
	ctx context.Context,
	actor Actor,
	slug string,
) (string, bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return "", false, err
	}
	agentID, err := s.agentStore(normalized).ResolveIDBySlug(ctx, slug)
	if errors.Is(err, store.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, mapStoreError("resolve agent slug", err)
	}
	return agentID, true, nil
}

func normalizeListParams(params store.ListAgentsParams) (store.ListAgentsParams, error) {
	if params.Limit < 0 {
		return params, badRequest("limit must not be negative")
	}
	if params.Limit > MaxListLimit {
		return params, badRequest("limit must be at most 100")
	}
	if params.Limit == 0 {
		params.Limit = DefaultListLimit
	}
	if params.Offset < 0 {
		return params, badRequest("offset must not be negative")
	}
	return params, nil
}

// ListAgents returns one page of visible live agents plus the matching total.
func (s *AgentService) ListAgents(
	ctx context.Context,
	actor Actor,
	params store.ListAgentsParams,
) ([]*store.AgentRecord, int, error) {
	params, err := normalizeListParams(params)
	if err != nil {
		return nil, 0, err
	}
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, 0, err
	}
	items, total, err := s.agentStore(normalized).List(ctx, params)
	if err != nil {
		return nil, 0, mapStoreError("list agents", err)
	}
	return items, total, nil
}

// CountAgents counts visible live agents matching the list filters.
func (s *AgentService) CountAgents(
	ctx context.Context,
	actor Actor,
	params store.ListAgentsParams,
) (int, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return 0, err
	}
	total, err := s.agentStore(normalized).Count(ctx, params)
	if err != nil {
		return 0, mapStoreError("count agents", err)
	}
	return total, nil
}

func validateAgentUpdate(update store.AgentUpdate) error {
	if update.Empty() {
		return badRequest("at least one updatable field is required")
	}
	if update.Title.Set {
		if err := core.ValidateAgentTitle(update.Title.Value); err != nil {
			return validationError(err)
		}
	}
	if update.Name.Set {
		if err := core.ValidateAgentName(update.Name.Value); err != nil {
			return validationError(err)
		}
	}
	if update.Description.Set {
		if err := core.ValidateAgentDescription(update.Description.Value); err != nil {
			return validationError(err)
		}
	}
	return nil
}

// UpdateAgent patches mutable agent configuration fields on one visible live
// agent. The creator or a workspace owner/admin may write; workspace agency
// configs keep the baseline selection policy defaults.
func (s *AgentService) UpdateAgent(
	ctx context.Context,
	actor Actor,
	agentID string,
	update store.AgentUpdate,
) (*store.AgentRecord, error) {
	if err := core.ValidateAgentID(agentID); err != nil {
		return nil, validationError(err)
	}
	if err := validateAgentUpdate(update); err != nil {
		return nil, err
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if update.AgencyConfig.Set && update.AgencyConfig.Value != nil {
		agencyConfig, normErr := normalizeAgencyConfig(update.AgencyConfig.Value, access.workspace)
		if normErr != nil {
			return nil, normErr
		}
		update.AgencyConfig = store.SetOptional(agencyConfig)
	}
	agentStore := s.agentStore(normalized)
	current, err := agentStore.GetByID(ctx, agentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent not found")
	}
	if err != nil {
		return nil, mapStoreError("get agent", err)
	}
	if !core.CanEditAgent(access.role, normalized.UserID, current.UserID) {
		return nil, forbidden("only the agent creator or a workspace owner/admin can update this agent")
	}
	rec, err := agentStore.Update(ctx, agentID, update)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent not found")
	}
	if err != nil {
		return nil, mapStoreError("update agent", err)
	}
	return rec, nil
}

// UpdateAgentSlug renames one visible live agent's slug following the
// baseline updateSlug result contract.
func (s *AgentService) UpdateAgentSlug(
	ctx context.Context,
	actor Actor,
	agentID, rawSlug string,
) (SlugUpdateResult, error) {
	if err := core.ValidateAgentID(agentID); err != nil {
		return SlugUpdateResult{}, validationError(err)
	}
	next := core.NormalizeAgentSlug(rawSlug)
	if err := core.ValidateAgentSlug(next); err != nil {
		return SlugUpdateResult{Success: false, Reason: SlugUpdateReasonInvalid}, nil
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return SlugUpdateResult{}, err
	}
	agentStore := s.agentStore(normalized)
	current, err := agentStore.GetByID(ctx, agentID)
	if errors.Is(err, store.ErrNotFound) {
		return SlugUpdateResult{}, notFound("agent not found")
	}
	if err != nil {
		return SlugUpdateResult{}, mapStoreError("get agent", err)
	}
	if !core.CanEditAgent(access.role, normalized.UserID, current.UserID) {
		return SlugUpdateResult{}, forbidden("only the agent creator or a workspace owner/admin can rename this agent")
	}
	currentSlug := ""
	if current.Slug != nil {
		currentSlug = *current.Slug
	}
	if currentSlug != "" && (core.IsReservedAgentSlug(currentSlug) || core.IsPlatformAgentSlug(currentSlug)) {
		return SlugUpdateResult{Success: false, Reason: SlugUpdateReasonBuiltin, Slug: currentSlug}, nil
	}
	if core.IsReservedAgentSlug(next) {
		return SlugUpdateResult{Success: false, Reason: SlugUpdateReasonReserved, Slug: currentSlug}, nil
	}
	if currentSlug == next {
		return SlugUpdateResult{Success: true, Slug: next}, nil
	}
	rec, err := agentStore.RenameSlug(ctx, agentID, next)
	if errors.Is(err, store.ErrAgentSlugConflict) {
		return SlugUpdateResult{Success: false, Reason: SlugUpdateReasonTaken, Slug: currentSlug}, nil
	}
	if errors.Is(err, store.ErrNotFound) {
		return SlugUpdateResult{}, notFound("agent not found")
	}
	if err != nil {
		return SlugUpdateResult{}, mapStoreError("rename agent slug", err)
	}
	updatedSlug := next
	if rec.Slug != nil {
		updatedSlug = *rec.Slug
	}
	return SlugUpdateResult{Success: true, Slug: updatedSlug}, nil
}

// SetAgentVisibility toggles one workspace agent between private and public.
func (s *AgentService) SetAgentVisibility(
	ctx context.Context,
	actor Actor,
	agentID, visibility string,
) (*store.AgentRecord, error) {
	if err := core.ValidateAgentID(agentID); err != nil {
		return nil, validationError(err)
	}
	if err := core.ValidateAgentVisibility(visibility); err != nil {
		return nil, validationError(err)
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if !access.workspace {
		return nil, badRequest("agent visibility only applies inside a workspace")
	}
	agentStore := s.agentStore(normalized)
	current, err := agentStore.GetByID(ctx, agentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent not found")
	}
	if err != nil {
		return nil, mapStoreError("get agent", err)
	}
	if current.Slug != nil && core.IsBuiltinAgentSlug(*current.Slug) {
		return nil, forbidden("builtin agents cannot change visibility")
	}
	if !core.CanChangeAgentVisibility(normalized.UserID, current.UserID) {
		return nil, forbidden("only the agent creator can change agent visibility")
	}
	if current.Visibility == visibility {
		return current, nil
	}
	rec, err := agentStore.SetVisibility(ctx, agentID, visibility)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent not found")
	}
	if err != nil {
		return nil, mapStoreError("set agent visibility", err)
	}
	return rec, nil
}

// DeleteAgent moves one visible live agent to the recycle bin.
func (s *AgentService) DeleteAgent(
	ctx context.Context,
	actor Actor,
	agentID string,
) (*store.AgentRecord, error) {
	if err := core.ValidateAgentID(agentID); err != nil {
		return nil, validationError(err)
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	agentStore := s.agentStore(normalized)
	current, err := agentStore.GetByID(ctx, agentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent not found")
	}
	if err != nil {
		return nil, mapStoreError("get agent", err)
	}
	if current.Slug != nil && core.IsBuiltinAgentSlug(*current.Slug) {
		return nil, forbidden("builtin agents cannot be deleted")
	}
	if !core.CanDeleteAgent(access.role, normalized.UserID, current.UserID) {
		return nil, forbidden("only the agent creator or a workspace owner/admin can delete this agent")
	}
	rec, err := agentStore.SoftDelete(ctx, agentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent not found")
	}
	if err != nil {
		return nil, mapStoreError("delete agent", err)
	}
	return rec, nil
}

// RestoreAgent restores one trashed agent visible to the caller's trash scope.
func (s *AgentService) RestoreAgent(
	ctx context.Context,
	actor Actor,
	agentID string,
) (*store.AgentRecord, error) {
	if err := core.ValidateAgentID(agentID); err != nil {
		return nil, validationError(err)
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	agentStore := s.agentStore(normalized)
	current, err := agentStore.GetTrashedByID(ctx, agentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("trashed agent not found")
	}
	if err != nil {
		return nil, mapStoreError("get trashed agent", err)
	}
	if !core.CanEditAgent(access.role, normalized.UserID, current.UserID) {
		return nil, forbidden("only the agent creator or a workspace owner/admin can restore this agent")
	}
	rec, err := agentStore.Restore(ctx, agentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("trashed agent not found")
	}
	if err != nil {
		return nil, mapStoreError("restore agent", err)
	}
	return rec, nil
}
