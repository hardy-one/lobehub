package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// OAuthServerActor is the verified caller derived exclusively from
// kernel.ActorContext by the API adapter.
type OAuthServerActor struct {
	UserID        string
	WorkspaceID   string
	PrincipalType kernel.AuthPrincipalType
}

// OAuthServerServiceOption configures an OAuthServerService.
type OAuthServerServiceOption func(*OAuthServerService)

// WithOAuthServerClock overrides the expiry/grace clock.
func WithOAuthServerClock(now func() time.Time) OAuthServerServiceOption {
	return func(s *OAuthServerService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithOAuthServerHashSecrets overrides KEY_VAULTS_SECRET /
// KEY_VAULTS_FALLBACK_SECRET for code/token hashing.
func WithOAuthServerHashSecrets(secrets store.HashSecrets) OAuthServerServiceOption {
	return func(s *OAuthServerService) {
		copied := secrets
		s.hashSecrets = &copied
	}
}

// WithOAuthServerTokenGenerator injects the opaque code/token generator.
func WithOAuthServerTokenGenerator(fn func(prefix string) (string, error)) OAuthServerServiceOption {
	return func(s *OAuthServerService) {
		if fn != nil {
			s.tokenGenerator = fn
		}
	}
}

// WithOAuthServerUserCodeGenerator injects the device user_code generator.
func WithOAuthServerUserCodeGenerator(fn func() (string, error)) OAuthServerServiceOption {
	return func(s *OAuthServerService) {
		if fn != nil {
			s.userCodeGenerator = fn
		}
	}
}

// OAuthServerService owns OAuth/OIDC authorization-server persistence rules,
// actor/workspace/client scope checks, input validation and typed errors.
type OAuthServerService struct {
	db                *sql.DB
	now               func() time.Time
	hashSecrets       *store.HashSecrets
	tokenGenerator    func(prefix string) (string, error)
	userCodeGenerator func() (string, error)
}

// NewOAuthServerService creates the service over db.
func NewOAuthServerService(db *sql.DB, opts ...OAuthServerServiceOption) *OAuthServerService {
	s := &OAuthServerService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *OAuthServerService) clock() func() time.Time {
	if s != nil && s.now != nil {
		return s.now
	}
	return time.Now
}

func (s *OAuthServerService) nowUTC() time.Time {
	return s.clock()().UTC()
}

func (s *OAuthServerService) authorize(
	ctx context.Context,
	actor OAuthServerActor,
) (OAuthServerActor, error) {
	userID, workspaceID, err := normalizeDataActor(actor.UserID, actor.WorkspaceID, actor.PrincipalType)
	if err != nil {
		return OAuthServerActor{}, err
	}
	if err := requireActiveWorkspaceMembership(ctx, s.db, userID, workspaceID); err != nil {
		return OAuthServerActor{}, err
	}
	return OAuthServerActor{
		UserID:        userID,
		WorkspaceID:   workspaceID,
		PrincipalType: actor.PrincipalType,
	}, nil
}

func (s *OAuthServerService) storeFor(actor OAuthServerActor) *store.OAuthServerStore {
	var workspaceID *string
	if actor.WorkspaceID != "" {
		copied := actor.WorkspaceID
		workspaceID = &copied
	}
	var secrets *store.HashSecrets
	if s != nil && s.hashSecrets != nil {
		copied := *s.hashSecrets
		secrets = &copied
	}
	var tokenGenerator func(string) (string, error)
	var userCodeGenerator func() (string, error)
	if s != nil {
		tokenGenerator = s.tokenGenerator
		userCodeGenerator = s.userCodeGenerator
	}
	var db *sql.DB
	if s != nil {
		db = s.db
	}
	return store.NewOAuthServerStore(db, store.OAuthServerStoreOptions{
		UserID:            actor.UserID,
		WorkspaceID:       workspaceID,
		Clock:             s.clock(),
		HashSecrets:       secrets,
		TokenGenerator:    tokenGenerator,
		UserCodeGenerator: userCodeGenerator,
	})
}

func oauthServerValidationError(err error) error {
	if err == nil {
		return nil
	}
	return badRequest(err.Error())
}

func oauthServerInternalIfNil(operation string, values ...any) error {
	for _, value := range values {
		if value == nil {
			return internalError(operation, errNilStoreResult())
		}
	}
	return nil
}

func mapOAuthServerStoreError(operation, resource string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	switch {
	case errors.Is(err, store.ErrOAuthClientUnavailable):
		return notFoundMessage("oauth client not found")
	case errors.Is(err, store.ErrOAuthClientDisabled):
		return failedPrecondition("oauth client is disabled")
	case errors.Is(err, store.ErrOAuthArtifactNotFound):
		return notFoundMessage(resource + " not found")
	case errors.Is(err, store.ErrOAuthArtifactExpired):
		return failedPrecondition(resource + " expired")
	case errors.Is(err, store.ErrOAuthCodeReused):
		return failedPrecondition("authorization code already consumed")
	case errors.Is(err, store.ErrOAuthRefreshTokenReused):
		return failedPrecondition("refresh token reuse detected")
	case errors.Is(err, store.ErrOAuthDeviceCodeNotApproved):
		return failedPrecondition("device code has not been approved")
	case errors.Is(err, store.ErrOAuthDeviceCodeDenied):
		return failedPrecondition("device code was denied")
	case errors.Is(err, store.ErrOAuthDeviceCodeAlreadyApproved):
		return failedPrecondition("device code already approved")
	case errors.Is(err, store.ErrOAuthDeviceCodeReused):
		return failedPrecondition("device code already consumed")
	case errors.Is(err, store.ErrDataInvalidArgument):
		return badRequest("invalid request")
	case errors.Is(err, store.ErrDataConflict):
		return alreadyExists("resource already exists")
	case errors.Is(err, store.ErrDataInvalidInput):
		return badRequest("invalid input")
	case errors.Is(err, store.ErrDataReferenceViolation):
		return failedPrecondition("referenced resource does not exist")
	default:
		return internalError(operation, err)
	}
}

// CreateOAuthAuthorizationCodeInput mirrors CreateAuthorizationCodeRequest.
type CreateOAuthAuthorizationCodeInput struct {
	ClientID  string
	GrantID   string
	Data      map[string]any
	ExpiresAt time.Time
}

// CreateAuthorizationCode stores one hashed authorization code.
func (s *OAuthServerService) CreateAuthorizationCode(
	ctx context.Context,
	actor OAuthServerActor,
	input CreateOAuthAuthorizationCodeInput,
) (*store.OAuthAuthorizationCodeIssue, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	clientID, err := core.ValidateOAuthClientID(input.ClientID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	grantID, err := core.ValidateOAuthGrantID(input.GrantID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	if err := core.ValidateOAuthExpiresAt(input.ExpiresAt, s.nowUTC()); err != nil {
		return nil, oauthServerValidationError(err)
	}
	issue, err := s.storeFor(normalized).CreateAuthorizationCode(ctx, store.OAuthAuthorizationCodeCreateParams{
		ClientID:  clientID,
		GrantID:   grantID,
		Data:      input.Data,
		ExpiresAt: input.ExpiresAt,
	})
	if err != nil {
		return nil, mapOAuthServerStoreError("create authorization code", "authorization code", err)
	}
	if issue == nil {
		return nil, internalError("create authorization code", errNilStoreResult())
	}
	if err := oauthServerInternalIfNil("create authorization code", issue.Record); err != nil {
		return nil, err
	}
	return issue, nil
}

// ConsumeAuthorizationCode atomically consumes one authorization code.
func (s *OAuthServerService) ConsumeAuthorizationCode(
	ctx context.Context,
	actor OAuthServerActor,
	code, clientID string,
) (*store.OAuthAuthorizationCodeRecord, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	code, err = core.ValidateOAuthCode(code)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	clientID, err = core.ValidateOAuthClientID(clientID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	rec, err := s.storeFor(normalized).ConsumeAuthorizationCode(ctx, code, clientID)
	if err != nil {
		return nil, mapOAuthServerStoreError("consume authorization code", "authorization code", err)
	}
	if err := oauthServerInternalIfNil("consume authorization code", rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// IssueOAuthAccessTokenInput mirrors IssueAccessTokenRequest.
type IssueOAuthAccessTokenInput struct {
	ClientID  string
	GrantID   string
	Data      map[string]any
	ExpiresAt time.Time
}

// IssueAccessToken stores one hashed access token.
func (s *OAuthServerService) IssueAccessToken(
	ctx context.Context,
	actor OAuthServerActor,
	input IssueOAuthAccessTokenInput,
) (*store.OAuthAccessTokenIssue, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	clientID, err := core.ValidateOAuthClientID(input.ClientID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	grantID, err := core.ValidateOAuthGrantID(input.GrantID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	if err := core.ValidateOAuthExpiresAt(input.ExpiresAt, s.nowUTC()); err != nil {
		return nil, oauthServerValidationError(err)
	}
	issue, err := s.storeFor(normalized).IssueAccessToken(ctx, store.OAuthAccessTokenCreateParams{
		ClientID:  clientID,
		GrantID:   grantID,
		Data:      input.Data,
		ExpiresAt: input.ExpiresAt,
	})
	if err != nil {
		return nil, mapOAuthServerStoreError("issue access token", "access token", err)
	}
	if issue == nil {
		return nil, internalError("issue access token", errNilStoreResult())
	}
	if err := oauthServerInternalIfNil("issue access token", issue.Record); err != nil {
		return nil, err
	}
	return issue, nil
}

// ValidateAccessToken resolves one access token in actor and client scope.
func (s *OAuthServerService) ValidateAccessToken(
	ctx context.Context,
	actor OAuthServerActor,
	token, clientID string,
) (*store.OAuthAccessTokenRecord, bool, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, false, err
	}
	token, err = core.ValidateOAuthToken(token)
	if err != nil {
		return nil, false, oauthServerValidationError(err)
	}
	clientID, err = core.ValidateOAuthClientID(clientID)
	if err != nil {
		return nil, false, oauthServerValidationError(err)
	}
	rec, active, err := s.storeFor(normalized).ValidateAccessToken(ctx, token, clientID)
	if err != nil {
		return nil, false, mapOAuthServerStoreError("validate access token", "access token", err)
	}
	if err := oauthServerInternalIfNil("validate access token", rec); err != nil {
		return nil, false, err
	}
	return rec, active, nil
}

// RevokeAccessToken deletes one access token in actor and client scope.
func (s *OAuthServerService) RevokeAccessToken(
	ctx context.Context,
	actor OAuthServerActor,
	token, clientID string,
) (bool, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return false, err
	}
	token, err = core.ValidateOAuthToken(token)
	if err != nil {
		return false, oauthServerValidationError(err)
	}
	clientID, err = core.ValidateOAuthClientID(clientID)
	if err != nil {
		return false, oauthServerValidationError(err)
	}
	revoked, err := s.storeFor(normalized).RevokeAccessToken(ctx, token, clientID)
	if err != nil {
		return false, mapOAuthServerStoreError("revoke access token", "access token", err)
	}
	return revoked, nil
}

// IssueOAuthRefreshTokenInput mirrors IssueRefreshTokenRequest.
type IssueOAuthRefreshTokenInput struct {
	ClientID  string
	GrantID   string
	Data      map[string]any
	ExpiresAt time.Time
}

// IssueRefreshToken stores one hashed refresh token.
func (s *OAuthServerService) IssueRefreshToken(
	ctx context.Context,
	actor OAuthServerActor,
	input IssueOAuthRefreshTokenInput,
) (*store.OAuthRefreshTokenIssue, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	clientID, err := core.ValidateOAuthClientID(input.ClientID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	grantID, err := core.ValidateOAuthGrantID(input.GrantID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	if err := core.ValidateOAuthExpiresAt(input.ExpiresAt, s.nowUTC()); err != nil {
		return nil, oauthServerValidationError(err)
	}
	issue, err := s.storeFor(normalized).IssueRefreshToken(ctx, store.OAuthRefreshTokenCreateParams{
		ClientID:  clientID,
		GrantID:   grantID,
		Data:      input.Data,
		ExpiresAt: input.ExpiresAt,
	})
	if err != nil {
		return nil, mapOAuthServerStoreError("issue refresh token", "refresh token", err)
	}
	if issue == nil {
		return nil, internalError("issue refresh token", errNilStoreResult())
	}
	if err := oauthServerInternalIfNil("issue refresh token", issue.Record); err != nil {
		return nil, err
	}
	return issue, nil
}

// ValidateRefreshToken resolves one refresh token in actor and client scope.
func (s *OAuthServerService) ValidateRefreshToken(
	ctx context.Context,
	actor OAuthServerActor,
	token, clientID string,
) (*store.OAuthRefreshTokenRecord, bool, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, false, err
	}
	token, err = core.ValidateOAuthToken(token)
	if err != nil {
		return nil, false, oauthServerValidationError(err)
	}
	clientID, err = core.ValidateOAuthClientID(clientID)
	if err != nil {
		return nil, false, oauthServerValidationError(err)
	}
	rec, active, err := s.storeFor(normalized).ValidateRefreshToken(ctx, token, clientID)
	if err != nil {
		return nil, false, mapOAuthServerStoreError("validate refresh token", "refresh token", err)
	}
	if err := oauthServerInternalIfNil("validate refresh token", rec); err != nil {
		return nil, false, err
	}
	return rec, active, nil
}

// RotateRefreshToken consumes one refresh token and issues its successor.
func (s *OAuthServerService) RotateRefreshToken(
	ctx context.Context,
	actor OAuthServerActor,
	token, clientID string,
	expiresAt *time.Time,
) (*store.OAuthRefreshTokenRotation, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	token, err = core.ValidateOAuthToken(token)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	clientID, err = core.ValidateOAuthClientID(clientID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	now := s.nowUTC()
	if err := core.ValidateOAuthOptionalExpiresAt(expiresAt, now); err != nil {
		return nil, oauthServerValidationError(err)
	}
	rotation, err := s.storeFor(normalized).RotateRefreshToken(ctx, token, clientID, expiresAt)
	if err != nil {
		return nil, mapOAuthServerStoreError("rotate refresh token", "refresh token", err)
	}
	if rotation != nil {
		if rotation.Previous == nil {
			return nil, internalError("rotate refresh token", errNilStoreResult())
		}
	}
	if rotation == nil {
		return nil, internalError("rotate refresh token", errNilStoreResult())
	}
	if err := oauthServerInternalIfNil("rotate refresh token", rotation.Record); err != nil {
		return nil, err
	}
	return rotation, nil
}

// RevokeRefreshToken deletes one refresh token in actor and client scope.
func (s *OAuthServerService) RevokeRefreshToken(
	ctx context.Context,
	actor OAuthServerActor,
	token, clientID string,
) (bool, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return false, err
	}
	token, err = core.ValidateOAuthToken(token)
	if err != nil {
		return false, oauthServerValidationError(err)
	}
	clientID, err = core.ValidateOAuthClientID(clientID)
	if err != nil {
		return false, oauthServerValidationError(err)
	}
	revoked, err := s.storeFor(normalized).RevokeRefreshToken(ctx, token, clientID)
	if err != nil {
		return false, mapOAuthServerStoreError("revoke refresh token", "refresh token", err)
	}
	return revoked, nil
}

// UpsertOAuthGrantInput mirrors UpsertGrantRequest.
type UpsertOAuthGrantInput struct {
	ID        string
	ClientID  string
	Data      map[string]any
	ExpiresAt time.Time
}

// UpsertGrant creates or updates one grant in actor scope.
func (s *OAuthServerService) UpsertGrant(
	ctx context.Context,
	actor OAuthServerActor,
	input UpsertOAuthGrantInput,
) (*store.OAuthGrantRecord, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	id, err := core.ValidateOAuthGrantID(input.ID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	clientID, err := core.ValidateOAuthClientID(input.ClientID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	if err := core.ValidateOAuthExpiresAt(input.ExpiresAt, s.nowUTC()); err != nil {
		return nil, oauthServerValidationError(err)
	}
	rec, err := s.storeFor(normalized).UpsertGrant(ctx, store.OAuthGrantUpsertParams{
		ID:        id,
		ClientID:  clientID,
		Data:      input.Data,
		ExpiresAt: input.ExpiresAt,
	})
	if err != nil {
		return nil, mapOAuthServerStoreError("upsert grant", "grant", err)
	}
	if err := oauthServerInternalIfNil("upsert grant", rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// GetGrant returns one grant owned by the actor.
func (s *OAuthServerService) GetGrant(
	ctx context.Context,
	actor OAuthServerActor,
	id string,
) (*store.OAuthGrantRecord, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	id, err = core.ValidateOAuthGrantLookupID(id)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	rec, err := s.storeFor(normalized).GetGrant(ctx, id)
	if err != nil {
		return nil, mapOAuthServerStoreError("get grant", "grant", err)
	}
	if err := oauthServerInternalIfNil("get grant", rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// ListGrants lists the actor's grants, optionally filtered by client.
func (s *OAuthServerService) ListGrants(
	ctx context.Context,
	actor OAuthServerActor,
	clientID string,
) ([]store.OAuthGrantRecord, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	trimmedClient := strings.TrimSpace(clientID)
	if trimmedClient != "" {
		trimmedClient, err = core.ValidateOAuthClientID(trimmedClient)
		if err != nil {
			return nil, oauthServerValidationError(err)
		}
	}
	records, err := s.storeFor(normalized).ListGrants(ctx, trimmedClient)
	if err != nil {
		return nil, mapOAuthServerStoreError("list grants", "grant", err)
	}
	return records, nil
}

// RevokeGrant deletes one grant and its dependent artifacts.
func (s *OAuthServerService) RevokeGrant(
	ctx context.Context,
	actor OAuthServerActor,
	id string,
) (bool, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return false, err
	}
	id, err = core.ValidateOAuthGrantLookupID(id)
	if err != nil {
		return false, oauthServerValidationError(err)
	}
	revoked, err := s.storeFor(normalized).RevokeGrant(ctx, id)
	if err != nil {
		return false, mapOAuthServerStoreError("revoke grant", "grant", err)
	}
	return revoked, nil
}

// GrantOAuthConsentInput mirrors GrantConsentRequest.
type GrantOAuthConsentInput struct {
	ClientID  string
	Scopes    []string
	ExpiresAt *time.Time
}

// GrantConsent creates or updates the actor's consent for a client.
func (s *OAuthServerService) GrantConsent(
	ctx context.Context,
	actor OAuthServerActor,
	input GrantOAuthConsentInput,
) (*store.OAuthConsentRecord, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	clientID, err := core.ValidateOAuthClientID(input.ClientID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	scopes, err := core.NormalizeAndValidateOAuthConsentScopes(input.Scopes)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	if err := core.ValidateOAuthOptionalExpiresAt(input.ExpiresAt, s.nowUTC()); err != nil {
		return nil, oauthServerValidationError(err)
	}
	rec, err := s.storeFor(normalized).GrantConsent(ctx, store.OAuthConsentGrantParams{
		ClientID:  clientID,
		Scopes:    scopes,
		ExpiresAt: input.ExpiresAt,
	})
	if err != nil {
		return nil, mapOAuthServerStoreError("grant consent", "consent", err)
	}
	if err := oauthServerInternalIfNil("grant consent", rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// GetConsent returns the actor's consent for a client.
func (s *OAuthServerService) GetConsent(
	ctx context.Context,
	actor OAuthServerActor,
	clientID string,
) (*store.OAuthConsentRecord, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	clientID, err = core.ValidateOAuthClientID(clientID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	rec, err := s.storeFor(normalized).GetConsent(ctx, clientID)
	if err != nil {
		return nil, mapOAuthServerStoreError("get consent", "consent", err)
	}
	if err := oauthServerInternalIfNil("get consent", rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// ListConsents lists the actor's consents.
func (s *OAuthServerService) ListConsents(
	ctx context.Context,
	actor OAuthServerActor,
) ([]store.OAuthConsentRecord, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	records, err := s.storeFor(normalized).ListConsents(ctx)
	if err != nil {
		return nil, mapOAuthServerStoreError("list consents", "consent", err)
	}
	return records, nil
}

// RevokeConsent deletes the actor's consent for a client.
func (s *OAuthServerService) RevokeConsent(
	ctx context.Context,
	actor OAuthServerActor,
	clientID string,
) (bool, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return false, err
	}
	clientID, err = core.ValidateOAuthClientID(clientID)
	if err != nil {
		return false, oauthServerValidationError(err)
	}
	revoked, err := s.storeFor(normalized).RevokeConsent(ctx, clientID)
	if err != nil {
		return false, mapOAuthServerStoreError("revoke consent", "consent", err)
	}
	return revoked, nil
}
