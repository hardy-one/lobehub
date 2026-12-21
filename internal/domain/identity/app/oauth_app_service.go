package app

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

const oauthAPIScopesEnv = "OIDC_ENABLE_API_SCOPES"

// OAuthAppActor is the verified caller derived exclusively from
// kernel.ActorContext by the API adapter.
type OAuthAppActor struct {
	UserID        string
	WorkspaceID   string
	PrincipalType kernel.AuthPrincipalType
}

// OAuthAppServiceOption configures an OAuthAppService.
type OAuthAppServiceOption func(*OAuthAppService)

// WithOAuthAppClock overrides the service clock.
func WithOAuthAppClock(now func() time.Time) OAuthAppServiceOption {
	return func(s *OAuthAppService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithOAuthAppGateKeeper injects the KeyVaults gatekeeper used to encrypt
// client secrets.
func WithOAuthAppGateKeeper(gateKeeper *crypto.KeyVaultsGateKeeper) OAuthAppServiceOption {
	return func(s *OAuthAppService) {
		s.gateKeeper = gateKeeper
	}
}

// WithOAuthAppIDGenerator injects the client id generator.
func WithOAuthAppIDGenerator(fn func() (string, error)) OAuthAppServiceOption {
	return func(s *OAuthAppService) {
		if fn != nil {
			s.idGenerator = fn
		}
	}
}

// WithOAuthAppSecretGenerator injects the plaintext client secret generator.
func WithOAuthAppSecretGenerator(fn func() (string, error)) OAuthAppServiceOption {
	return func(s *OAuthAppService) {
		if fn != nil {
			s.secretGenerator = fn
		}
	}
}

// WithOAuthAppAPIScopesEnabled overrides OIDC_ENABLE_API_SCOPES.
func WithOAuthAppAPIScopesEnabled(enabled bool) OAuthAppServiceOption {
	return func(s *OAuthAppService) {
		copied := enabled
		s.apiScopesEnabled = &copied
	}
}

// OAuthAppService owns OIDC client configuration rules, actor/workspace
// authorization, defaults and secret-once response semantics.
type OAuthAppService struct {
	db               *sql.DB
	now              func() time.Time
	gateKeeper       *crypto.KeyVaultsGateKeeper
	idGenerator      func() (string, error)
	secretGenerator  func() (string, error)
	apiScopesEnabled *bool
}

// NewOAuthAppService creates the service over db.
func NewOAuthAppService(db *sql.DB, opts ...OAuthAppServiceOption) *OAuthAppService {
	s := &OAuthAppService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *OAuthAppService) clock() func() time.Time {
	if s != nil && s.now != nil {
		return s.now
	}
	return time.Now
}

func (s *OAuthAppService) apiScopesAreEnabled() bool {
	if s != nil && s.apiScopesEnabled != nil {
		return *s.apiScopesEnabled
	}
	return os.Getenv(oauthAPIScopesEnv) == "1"
}

func (s *OAuthAppService) normalizeActor(actor OAuthAppActor) (OAuthAppActor, error) {
	userID, workspaceID, err := normalizeDataActor(actor.UserID, actor.WorkspaceID, actor.PrincipalType)
	if err != nil {
		return OAuthAppActor{}, err
	}
	return OAuthAppActor{UserID: userID, WorkspaceID: workspaceID, PrincipalType: actor.PrincipalType}, nil
}

func (s *OAuthAppService) storeFor(actor OAuthAppActor) *store.OIDCClientStore {
	var workspaceID *string
	if actor.WorkspaceID != "" {
		workspaceID = &actor.WorkspaceID
	}
	return store.NewOIDCClientStore(s.db, store.OIDCClientStoreOptions{
		UserID:          actor.UserID,
		WorkspaceID:     workspaceID,
		Clock:           s.clock(),
		GateKeeper:      s.gateKeeper,
		IDGenerator:     s.idGenerator,
		SecretGenerator: s.secretGenerator,
	})
}

func oauthAppValidationError(err error) error {
	if err == nil {
		return nil
	}
	return badRequest(err.Error())
}

// CreateOauthAppInput mirrors oauthApp.create after proto enum decoding.
type CreateOauthAppInput struct {
	Name         string
	Description  *string
	LogoURI      *string
	RedirectURIs []string
	Scopes       []string
	Type         string
	IssueSecret  *bool
}

// UpdateOauthAppInput is a validated partial OIDC client update.
type UpdateOauthAppInput struct {
	Name         *string
	Description  store.Optional[*string]
	LogoURI      store.Optional[*string]
	RedirectURIs *[]string
	Scopes       *[]string
}

// CreateOauthApp creates one OIDC client in caller scope.
func (s *OAuthAppService) CreateOauthApp(
	ctx context.Context,
	actor OAuthAppActor,
	input CreateOauthAppInput,
) (*store.OIDCClientCreateResult, error) {
	normalized, err := s.normalizeActor(actor)
	if err != nil {
		return nil, err
	}
	if err := requireWorkspaceAdminRole(ctx, s.db, normalized.UserID, normalized.WorkspaceID); err != nil {
		return nil, err
	}
	appType, err := core.ValidateOAuthAppType(input.Type)
	if err != nil {
		return nil, oauthAppValidationError(err)
	}
	if err := core.ValidateOAuthAppName(input.Name); err != nil {
		return nil, oauthAppValidationError(err)
	}
	if err := core.ValidateOAuthAppDescription(input.Description); err != nil {
		return nil, oauthAppValidationError(err)
	}
	if err := core.ValidateOAuthAppLogoURI(input.LogoURI); err != nil {
		return nil, oauthAppValidationError(err)
	}

	redirectURIs := []string{}
	if len(input.RedirectURIs) > 0 {
		redirectURIs, err = core.NormalizeAndValidateRedirectURIs(input.RedirectURIs)
		if err != nil {
			return nil, oauthAppValidationError(err)
		}
	}
	scopes := core.DefaultOAuthScopes()
	if len(input.Scopes) > 0 {
		scopes, err = core.NormalizeAndValidateOAuthScopes(
			input.Scopes, s.apiScopesAreEnabled(), IsValidAPIKeyScope)
		if err != nil {
			return nil, oauthAppValidationError(err)
		}
	}

	isWeb := appType == core.OAuthAppTypeWeb
	applicationType := "native"
	tokenAuthMethod := "none"
	grants := core.DeviceOAuthGrants()
	responseTypes := []string{}
	if isWeb {
		applicationType = "web"
		tokenAuthMethod = "client_secret_post"
		grants = core.WebOAuthGrants()
		responseTypes = []string{"code"}
	} else {
		redirectURIs = []string{}
	}
	issueSecret := true
	if input.IssueSecret != nil {
		issueSecret = *input.IssueSecret
	}

	result, err := s.storeFor(normalized).Create(ctx, store.OIDCClientCreateParams{
		Name:                    input.Name,
		Description:             input.Description,
		LogoURI:                 input.LogoURI,
		RedirectURIs:            redirectURIs,
		Grants:                  grants,
		ResponseTypes:           responseTypes,
		Scopes:                  scopes,
		TokenEndpointAuthMethod: &tokenAuthMethod,
		ApplicationType:         &applicationType,
		IsFirstParty:            false,
		IssueSecret:             isWeb && issueSecret,
	})
	if err != nil {
		return nil, mapIdentityDataStoreError("create oauth app", err)
	}
	if result == nil || result.Client == nil {
		return nil, internalError("create oauth app", errNilStoreResult())
	}
	return result, nil
}

// ListOauthApps lists visible clients in caller scope.
func (s *OAuthAppService) ListOauthApps(
	ctx context.Context,
	actor OAuthAppActor,
) ([]store.OIDCClientRecord, error) {
	normalized, err := s.normalizeActor(actor)
	if err != nil {
		return nil, err
	}
	if err := requireActiveWorkspaceMembership(ctx, s.db, normalized.UserID, normalized.WorkspaceID); err != nil {
		return nil, err
	}
	records, err := s.storeFor(normalized).List(ctx)
	if err != nil {
		return nil, mapIdentityDataStoreError("list oauth apps", err)
	}
	return records, nil
}

// GetOauthAppById returns one visible OIDC client.
func (s *OAuthAppService) GetOauthAppById(
	ctx context.Context,
	actor OAuthAppActor,
	id string,
) (*store.OIDCClientRecord, error) {
	normalized, err := s.normalizeActor(actor)
	if err != nil {
		return nil, err
	}
	if err := requireActiveWorkspaceMembership(ctx, s.db, normalized.UserID, normalized.WorkspaceID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	rec, err := s.storeFor(normalized).FindByID(ctx, id)
	if err != nil {
		return nil, mapIdentityDataStoreError("get oauth app", err)
	}
	if rec == nil {
		return nil, notFoundMessage("oauth app not found")
	}
	return rec, nil
}

// UpdateOauthApp applies a partial update to one visible client.
func (s *OAuthAppService) UpdateOauthApp(
	ctx context.Context,
	actor OAuthAppActor,
	id string,
	input UpdateOauthAppInput,
) (*store.OIDCClientRecord, error) {
	normalized, err := s.normalizeActor(actor)
	if err != nil {
		return nil, err
	}
	if err := requireWorkspaceAdminRole(ctx, s.db, normalized.UserID, normalized.WorkspaceID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	hasPatch := input.Name != nil || input.Description.Set || input.LogoURI.Set ||
		input.RedirectURIs != nil || input.Scopes != nil
	if !hasPatch {
		return nil, badRequest("value must contain at least one field")
	}
	if input.Name != nil {
		if err := core.ValidateOAuthAppName(*input.Name); err != nil {
			return nil, oauthAppValidationError(err)
		}
	}
	if input.Description.Set {
		if err := core.ValidateOAuthAppDescription(input.Description.Value); err != nil {
			return nil, oauthAppValidationError(err)
		}
	}
	if input.LogoURI.Set {
		if err := core.ValidateOAuthAppLogoURI(input.LogoURI.Value); err != nil {
			return nil, oauthAppValidationError(err)
		}
	}
	if input.RedirectURIs != nil {
		normalizedURIs, validateErr := core.NormalizeAndValidateRedirectURIs(*input.RedirectURIs)
		if validateErr != nil {
			return nil, oauthAppValidationError(validateErr)
		}
		input.RedirectURIs = &normalizedURIs
	}
	if input.Scopes != nil {
		normalizedScopes, validateErr := core.NormalizeAndValidateOAuthScopes(
			*input.Scopes, s.apiScopesAreEnabled(), IsValidAPIKeyScope)
		if validateErr != nil {
			return nil, oauthAppValidationError(validateErr)
		}
		input.Scopes = &normalizedScopes
	}

	rec, err := s.storeFor(normalized).Update(ctx, id, store.OIDCClientUpdateParams{
		Name:         input.Name,
		Description:  input.Description,
		LogoURI:      input.LogoURI,
		RedirectURIs: input.RedirectURIs,
		Scopes:       input.Scopes,
	})
	if err != nil {
		return nil, mapIdentityDataStoreError("update oauth app", err)
	}
	if rec == nil {
		return nil, notFoundMessage("oauth app not found")
	}
	return rec, nil
}

// SetOauthAppEnabled toggles one visible client.
func (s *OAuthAppService) SetOauthAppEnabled(
	ctx context.Context,
	actor OAuthAppActor,
	id string,
	enabled bool,
) (*store.OIDCClientRecord, error) {
	normalized, err := s.normalizeActor(actor)
	if err != nil {
		return nil, err
	}
	if err := requireWorkspaceAdminRole(ctx, s.db, normalized.UserID, normalized.WorkspaceID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	clients := s.storeFor(normalized)
	existing, err := clients.FindByID(ctx, id)
	if err != nil {
		return nil, mapIdentityDataStoreError("get oauth app", err)
	}
	if existing == nil {
		return nil, notFoundMessage("oauth app not found")
	}
	if enabled && core.IsMachineOAuthClient(existing.Grants) &&
		(existing.UserID == nil || *existing.UserID != normalized.UserID) {
		return nil, forbidden("Only the creator of a client_credentials app can enable it")
	}
	rec, err := clients.SetEnabled(ctx, id, enabled)
	if err != nil {
		return nil, mapIdentityDataStoreError("set oauth app enabled", err)
	}
	if rec == nil {
		return nil, notFoundMessage("oauth app not found")
	}
	return rec, nil
}

// RotateOauthAppSecret issues a new plaintext secret exactly once.
func (s *OAuthAppService) RotateOauthAppSecret(
	ctx context.Context,
	actor OAuthAppActor,
	id string,
) (string, error) {
	normalized, err := s.normalizeActor(actor)
	if err != nil {
		return "", err
	}
	if err := requireWorkspaceAdminRole(ctx, s.db, normalized.UserID, normalized.WorkspaceID); err != nil {
		return "", err
	}
	if strings.TrimSpace(id) == "" {
		return "", badRequest("id is required")
	}
	clients := s.storeFor(normalized)
	existing, err := clients.FindByID(ctx, id)
	if err != nil {
		return "", mapIdentityDataStoreError("get oauth app", err)
	}
	if existing == nil {
		return "", notFoundMessage("oauth app not found")
	}
	if core.IsMachineOAuthClient(existing.Grants) &&
		(existing.UserID == nil || *existing.UserID != normalized.UserID) {
		return "", forbidden("Only the creator of a client_credentials app can rotate its secret")
	}
	if !core.IsConfidentialOAuthClient(existing.TokenEndpointAuthMethod) {
		return "", notFoundMessage("oauth app secret not found")
	}
	secret, found, err := clients.RotateSecret(ctx, id)
	if err != nil {
		return "", mapIdentityDataStoreError("rotate oauth app secret", err)
	}
	if !found {
		return "", notFoundMessage("oauth app secret not found")
	}
	return secret, nil
}

// DeleteOauthApp deletes one visible client.
func (s *OAuthAppService) DeleteOauthApp(
	ctx context.Context,
	actor OAuthAppActor,
	id string,
) (bool, error) {
	normalized, err := s.normalizeActor(actor)
	if err != nil {
		return false, err
	}
	if err := requireWorkspaceAdminRole(ctx, s.db, normalized.UserID, normalized.WorkspaceID); err != nil {
		return false, err
	}
	if strings.TrimSpace(id) == "" {
		return false, badRequest("id is required")
	}
	deleted, err := s.storeFor(normalized).Delete(ctx, id)
	if err != nil {
		return false, mapIdentityDataStoreError("delete oauth app", err)
	}
	return deleted, nil
}
