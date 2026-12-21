package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/messengerlink"
)

// MessengerAccountLinkServiceOption customizes a MessengerAccountLinkService.
type MessengerAccountLinkServiceOption func(*MessengerAccountLinkService)

// WithMessengerAccountLinkClock overrides the clock for persisted timestamps.
func WithMessengerAccountLinkClock(now func() time.Time) MessengerAccountLinkServiceOption {
	return func(s *MessengerAccountLinkService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithMessengerAccountLinkSecretCipher wires the keyvault cipher used for
// user-scoped messenger bot credentials.
func WithMessengerAccountLinkSecretCipher(
	cipher integration.SecretCipher,
) MessengerAccountLinkServiceOption {
	return func(s *MessengerAccountLinkService) {
		s.cipher = cipher
	}
}

// WithMessengerLinkTokenStore wires the Redis-backed one-shot link token store.
func WithMessengerLinkTokenStore(
	store *messengerlink.Store,
) MessengerAccountLinkServiceOption {
	return func(s *MessengerAccountLinkService) {
		if store != nil {
			s.linkTokens = store
		}
	}
}

// UpsertMessengerLinkInput is the application payload for confirming or
// refreshing a user's messenger account link.
type UpsertMessengerLinkInput struct {
	Platform         string
	TenantID         string
	PlatformUserID   string
	PlatformUsername *string
	ApplicationID    store.Optional[*string]
	Credentials      map[string]any
	ActiveAgentID    store.Optional[*string]
}

// MessengerAccountLinkService implements identity-scoped account links and
// active-agent routing authorization.
type MessengerAccountLinkService struct {
	db         *sql.DB
	members    *store.MembershipStore
	cipher     integration.SecretCipher
	linkTokens *messengerlink.Store
	now        func() time.Time
}

// NewMessengerAccountLinkService creates the messenger account-link service.
func NewMessengerAccountLinkService(
	db *sql.DB,
	opts ...MessengerAccountLinkServiceOption,
) *MessengerAccountLinkService {
	s := &MessengerAccountLinkService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *MessengerAccountLinkService) store(actor Actor) *store.MessengerAccountLinkStore {
	return store.NewMessengerAccountLinkStore(s.db, store.MessengerAccountLinkStoreOptions{
		UserID: actor.UserID,
		Clock:  s.now,
	})
}

// resolveAuthorizedAgentScope mirrors resolveAuthorizedAgentScope in the
// baseline messenger router, tightened to the agent usability predicate:
// personal agents require ownership; workspace agents require an active
// non-viewer membership plus public visibility or ownership in that workspace.
// The returned pointer is nil for personal scope.
func (s *MessengerAccountLinkService) resolveAuthorizedAgentScope(
	ctx context.Context,
	userID, agentID string,
) (*string, error) {
	if strings.TrimSpace(agentID) == "" {
		return nil, badRequest("agentId is required")
	}
	if s == nil || s.db == nil {
		return nil, mapStoreError("resolve messenger agent", store.ErrNilDB)
	}
	var (
		owner      string
		workspace  sql.NullString
		visibility sql.NullString
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT user_id, workspace_id, visibility
		FROM agents
		WHERE id = $1 AND is_deleted IS NOT TRUE
		LIMIT 1`,
		agentID,
	).Scan(&owner, &workspace, &visibility)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFound("agent not found")
	}
	if err != nil {
		return nil, mapStoreError("resolve messenger agent", err)
	}
	workspaceID := ""
	if workspace.Valid {
		workspaceID = strings.TrimSpace(workspace.String)
	}
	if workspaceID == "" {
		if owner != userID {
			return nil, notFound("agent not found")
		}
		return nil, nil
	}
	role, err := s.members.ActiveRole(ctx, workspaceID, userID)
	if errors.Is(err, store.ErrNotMember) {
		return nil, forbidden("agent is not available in this workspace")
	}
	if err != nil {
		return nil, mapStoreError("resolve messenger agent workspace role", err)
	}
	if !core.CanWriteWorkspace(role) {
		return nil, forbidden("workspace viewers cannot configure messenger routing")
	}
	visibilityValue := ""
	if visibility.Valid {
		visibilityValue = strings.TrimSpace(visibility.String)
	}
	if visibilityValue != "" && visibilityValue != "public" && owner != userID {
		return nil, notFound("agent not found")
	}
	return &workspaceID, nil
}

func validateOptionalTenant(tenantID *string) error {
	if tenantID != nil && len(*tenantID) > core.MaxTenantIDLength {
		return badRequest("tenantId must be at most 255 characters")
	}
	return nil
}

// UpsertMessengerLink creates or refreshes one user-owned link while enforcing
// baseline uniqueness and agent-scope rules.
func (s *MessengerAccountLinkService) UpsertMessengerLink(
	ctx context.Context,
	actor Actor,
	input UpsertMessengerLinkInput,
) (*store.MessengerAccountLinkRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	var applicationID *string
	if input.ApplicationID.Set {
		applicationID = input.ApplicationID.Value
	}
	if err := core.ValidateMessengerAccountLinkFields(
		input.Platform, input.TenantID, input.PlatformUserID, applicationID,
	); err != nil {
		return nil, validationError(err)
	}
	var credentialsCiphertext *string
	if input.Credentials != nil {
		encrypted, err := encryptSecretObject(s.cipher, input.Credentials)
		if err != nil {
			return nil, err
		}
		credentialsCiphertext = &encrypted
	}
	active := input.ActiveAgentID
	var workspaceID *string
	if active.Set && active.Value != nil {
		resolved, err := s.resolveAuthorizedAgentScope(
			ctx, normalized.UserID, *active.Value,
		)
		if err != nil {
			return nil, err
		}
		workspaceID = resolved
	}
	rec, err := s.store(normalized).UpsertForPlatform(
		ctx,
		store.UpsertMessengerAccountLinkInput{
			Platform:              input.Platform,
			TenantID:              input.TenantID,
			PlatformUserID:        input.PlatformUserID,
			PlatformUsername:      input.PlatformUsername,
			ApplicationID:         input.ApplicationID,
			CredentialsCiphertext: credentialsCiphertext,
			ActiveAgentID:         active,
			WorkspaceID:           workspaceID,
		},
	)
	if err != nil {
		return nil, mapStoreError("upsert messenger account link", err)
	}
	return rec, nil
}

// GetMessengerLink returns the caller's link for a platform/tenant.
func (s *MessengerAccountLinkService) GetMessengerLink(
	ctx context.Context,
	actor Actor,
	platform string,
	tenantID *string,
) (*store.MessengerAccountLinkRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if err := core.ValidatePlatform(platform); err != nil {
		return nil, validationError(err)
	}
	if err := validateOptionalTenant(tenantID); err != nil {
		return nil, err
	}
	rec, err := s.store(normalized).GetByPlatform(ctx, platform, tenantID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("messenger link not found")
	}
	if err != nil {
		return nil, mapStoreError("get messenger account link", err)
	}
	return rec, nil
}

// ListMessengerLinks lists all links owned by the caller.
func (s *MessengerAccountLinkService) ListMessengerLinks(
	ctx context.Context,
	actor Actor,
) ([]*store.MessengerAccountLinkRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	items, err := s.store(normalized).List(ctx)
	if err != nil {
		return nil, mapStoreError("list messenger account links", err)
	}
	return items, nil
}

// SetMessengerLinkActiveAgent switches or clears the active routing agent.
func (s *MessengerAccountLinkService) SetMessengerLinkActiveAgent(
	ctx context.Context,
	actor Actor,
	platform string,
	tenantID *string,
	activeAgentID store.Optional[*string],
) (*store.MessengerAccountLinkRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if !activeAgentID.Set {
		return nil, badRequest("activeAgentId is required")
	}
	if err := core.ValidatePlatform(platform); err != nil {
		return nil, validationError(err)
	}
	if err := validateOptionalTenant(tenantID); err != nil {
		return nil, err
	}
	var workspaceID *string
	if activeAgentID.Value != nil {
		resolved, err := s.resolveAuthorizedAgentScope(
			ctx, normalized.UserID, *activeAgentID.Value,
		)
		if err != nil {
			return nil, err
		}
		workspaceID = resolved
	}
	rec, err := s.store(normalized).SetActiveAgent(
		ctx, platform, tenantID, activeAgentID.Value, workspaceID,
	)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("messenger link not found")
	}
	if err != nil {
		return nil, mapStoreError("set messenger link active agent", err)
	}
	return rec, nil
}

// UnlinkMessenger removes the caller's links for a platform (and optional
// tenant), returning the number deleted.
func (s *MessengerAccountLinkService) UnlinkMessenger(
	ctx context.Context,
	actor Actor,
	platform string,
	tenantID *string,
) (int64, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return 0, err
	}
	if err := core.ValidatePlatform(platform); err != nil {
		return 0, validationError(err)
	}
	if err := validateOptionalTenant(tenantID); err != nil {
		return 0, err
	}
	deleted, err := s.store(normalized).DeleteByPlatform(ctx, platform, tenantID)
	if err != nil {
		return 0, mapStoreError("unlink messenger", err)
	}
	return deleted, nil
}

func (s *MessengerAccountLinkService) requireLinkTokenStore() error {
	if s == nil || s.linkTokens == nil {
		return failedPrecondition("messenger link token storage is unavailable")
	}
	return nil
}

func mapMessengerLinkTokenError(operation string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, messengerlink.ErrUnavailable) {
		return unavailable("messenger link token storage is unavailable")
	}
	return internalError(operation, err)
}

func validateOptionalLinkText(field string, value *string) error {
	if value == nil {
		return nil
	}
	if len([]rune(*value)) > 255 {
		return badRequest(field + " must be at most 255 characters")
	}
	return nil
}

// IssueMessengerLinkToken issues or reuses a one-shot platform link token.
func (s *MessengerAccountLinkService) IssueMessengerLinkToken(
	ctx context.Context,
	actor Actor,
	platform, platformUserID string,
	platformUsername, tenantID, tenantName *string,
) (string, *messengerlink.Payload, error) {
	if _, _, err := contextScope(ctx, s.members, actor, false); err != nil {
		return "", nil, err
	}
	if err := s.requireLinkTokenStore(); err != nil {
		return "", nil, err
	}
	if err := core.ValidatePlatform(platform); err != nil {
		return "", nil, validationError(err)
	}
	platformUserID = strings.TrimSpace(platformUserID)
	if platformUserID == "" {
		return "", nil, badRequest("platformUserId is required")
	}
	if len([]rune(platformUserID)) > 255 {
		return "", nil, badRequest("platformUserId must be at most 255 characters")
	}
	if err := validateOptionalTenant(tenantID); err != nil {
		return "", nil, err
	}
	for field, value := range map[string]*string{
		"platformUsername": platformUsername,
		"tenantName":       tenantName,
	} {
		if err := validateOptionalLinkText(field, value); err != nil {
			return "", nil, err
		}
	}
	input := messengerlink.IssueInput{
		Platform:       strings.TrimSpace(platform),
		PlatformUserID: platformUserID,
	}
	if platformUsername != nil {
		input.PlatformUsername = strings.TrimSpace(*platformUsername)
	}
	if tenantID != nil {
		input.TenantID = strings.TrimSpace(*tenantID)
	}
	if tenantName != nil {
		input.TenantName = strings.TrimSpace(*tenantName)
	}
	token, payload, err := s.linkTokens.Issue(ctx, input)
	if err != nil {
		return "", nil, mapMessengerLinkTokenError("issue messenger link token", err)
	}
	return token, payload, nil
}

// PeekMessengerLinkToken returns the live token payload or nil.
func (s *MessengerAccountLinkService) PeekMessengerLinkToken(
	ctx context.Context,
	actor Actor,
	token string,
) (*messengerlink.Payload, error) {
	if _, _, err := contextScope(ctx, s.members, actor, false); err != nil {
		return nil, err
	}
	if err := s.requireLinkTokenStore(); err != nil {
		return nil, err
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, badRequest("token is required")
	}
	payload, err := s.linkTokens.Peek(ctx, token)
	if err != nil {
		return nil, mapMessengerLinkTokenError("peek messenger link token", err)
	}
	return payload, nil
}

// ConsumeMessengerLinkToken atomically consumes one token and returns the
// payload plus the consumed marker.
func (s *MessengerAccountLinkService) ConsumeMessengerLinkToken(
	ctx context.Context,
	actor Actor,
	token string,
) (*messengerlink.Payload, *messengerlink.ConsumedMarker, error) {
	if _, _, err := contextScope(ctx, s.members, actor, false); err != nil {
		return nil, nil, err
	}
	if err := s.requireLinkTokenStore(); err != nil {
		return nil, nil, err
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, nil, badRequest("token is required")
	}
	payload, err := s.linkTokens.Consume(ctx, token)
	if err != nil {
		return nil, nil, mapMessengerLinkTokenError("consume messenger link token", err)
	}
	if payload == nil {
		return nil, nil, nil
	}
	marker, err := s.linkTokens.PeekConsumed(ctx, token)
	if err != nil {
		return nil, nil, mapMessengerLinkTokenError("peek consumed messenger link token", err)
	}
	return payload, marker, nil
}

// PeekConsumedMessengerLinkToken returns the consumed marker for a token.
func (s *MessengerAccountLinkService) PeekConsumedMessengerLinkToken(
	ctx context.Context,
	actor Actor,
	token string,
) (*messengerlink.ConsumedMarker, error) {
	if _, _, err := contextScope(ctx, s.members, actor, false); err != nil {
		return nil, err
	}
	if err := s.requireLinkTokenStore(); err != nil {
		return nil, err
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, badRequest("token is required")
	}
	marker, err := s.linkTokens.PeekConsumed(ctx, token)
	if err != nil {
		return nil, mapMessengerLinkTokenError("peek consumed messenger link token", err)
	}
	return marker, nil
}
