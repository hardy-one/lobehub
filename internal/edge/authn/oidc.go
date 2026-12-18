package authn

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// OIDCTokenClaims is the raw verified token content handed to OIDCVerifier by
// an injected validator port.
type OIDCTokenClaims struct {
	Subject  string
	ClientID string
	Purpose  string
	Scope    string
	Issuer   string
	Audience []string
	Claims   map[string]any
}

// OIDCValidator is the injectable token verification port. The production
// implementation is JWKSOIDCValidator (RS256 signature + exp/nbf); tests and
// deployments with an external JWKS provider can supply their own.
type OIDCValidator interface {
	ValidateOIDC(ctx context.Context, token string) (*OIDCTokenClaims, error)
}

// JWKSOIDCValidator validates OIDC access tokens against a JWKS key set.
type JWKSOIDCValidator struct {
	Keys             *JWKS
	Issuer           string
	AllowedAudiences []string
	Clock            func() time.Time
}

// ValidateOIDC verifies an RS256 OIDC access token and extracts claims.
func (v *JWKSOIDCValidator) ValidateOIDC(_ context.Context, token string) (*OIDCTokenClaims, error) {
	if v == nil || v.Keys == nil {
		return nil, fmt.Errorf("%w: OIDC JWKS keys missing", ErrMisconfigured)
	}
	opts := JWTVerifyOptions{RequireExp: true}
	if v.Clock != nil {
		opts.Now = v.Clock()
	}
	verified, err := v.Keys.VerifyRS256(token, opts)
	if err != nil {
		return nil, err
	}
	claims := verified.Claims
	if v.Issuer != "" {
		issuer, ok := claimString(claims, "iss")
		if !ok || issuer != v.Issuer {
			return nil, fmt.Errorf("%w: OIDC issuer mismatch", ErrInvalidCredential)
		}
	}
	audiences := normalizeAudience(claims["aud"])
	if len(v.AllowedAudiences) > 0 {
		if !audienceIntersects(audiences, v.AllowedAudiences) {
			return nil, fmt.Errorf("%w: OIDC audience not allowed", ErrInvalidCredential)
		}
	}
	subject, _ := claimString(claims, "sub")
	clientID, _ := claimString(claims, "client_id")
	purpose, _ := claimString(claims, "purpose")
	scope, _ := claimString(claims, "scope")
	issuer, _ := claimString(claims, "iss")
	return &OIDCTokenClaims{
		Subject:  subject,
		ClientID: clientID,
		Purpose:  purpose,
		Scope:    scope,
		Issuer:   issuer,
		Audience: audiences,
		Claims:   claims,
	}, nil
}

func normalizeAudience(raw any) []string {
	switch typed := raw.(type) {
	case string:
		return []string{typed}
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if str, ok := item.(string); ok {
				out = append(out, str)
			}
		}
		return out
	default:
		return nil
	}
}

func audienceIntersects(got, allowed []string) bool {
	for _, candidate := range allowed {
		for _, actual := range got {
			if candidate == actual {
				return true
			}
		}
	}
	return false
}

// OIDCVerifier verifies OIDC Bearer JWTs on tRPC/route-handler (Oidc-Auth) and
// OpenAPI (Authorization: Bearer) surfaces.
type OIDCVerifier struct {
	Validator OIDCValidator
	Users     ActiveUserChecker
	// Transport selects the token header: TransportOpenAPI reads Authorization
	// Bearer; all others read Oidc-Auth.
	Transport Transport
	// AllowClientCredentials enables client_credentials tokens (OpenAPI only).
	AllowClientCredentials bool
	// AllowScopedTokens enables OAuth-scoped tokens (OpenAPI only in baseline).
	AllowScopedTokens bool
	Clock             func() time.Time
}

// OIDCResult is the strongly typed OIDC verification result.
type OIDCResult struct {
	Actor             *kernel.ActorContext
	UserID            string
	ClientID          string
	Purpose           string
	Scopes            []string
	ClientCredentials bool
	WorkspaceID       string
	Audience          []string
	Claims            map[string]any
}

var deviceGatewayOnlyPurposes = map[string]struct{}{
	ManagedDeviceJWTPurpose:       {},
	WorkspaceDeviceConnectPurpose: {},
	TunnelAccessJWTPurpose:        {},
	DeviceExecJWTPurpose:          {},
}

var apiScopeSet = func() map[string]struct{} {
	set := make(map[string]struct{}, len(APIKeyScopeCatalog)+len(InternalAPIKeyScopes))
	for _, scope := range APIKeyScopeCatalog {
		set[scope] = struct{}{}
	}
	for _, scope := range InternalAPIKeyScopes {
		set[scope] = struct{}{}
	}
	return set
}()

// OAuthTokenAPIScopes mirrors oauthTokenApiScopes: a token is narrowed when it
// carries API scopes, or always for client_credentials / dynamic clients.
func OAuthTokenAPIScopes(scope string, clientID string, clientCredentials bool) ([]string, bool) {
	scopes := APIScopesFromOAuthScope(scope)
	if len(scopes) > 0 || clientCredentials || IsDynamicClientID(clientID) {
		return scopes, true
	}
	return nil, false
}

// APIScopesFromOAuthScope picks capability scopes out of a space-separated
// OAuth scope value.
func APIScopesFromOAuthScope(scope string) []string {
	if scope == "" {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	for _, item := range strings.Split(scope, " ") {
		if _, ok := apiScopeSet[item]; !ok {
			continue
		}
		if _, dup := seen[item]; dup {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

const dynamicClientIDPrefix = "lcd_"

// IsDynamicClientID mirrors isDynamicClientId.
func IsDynamicClientID(clientID string) bool {
	return strings.HasPrefix(clientID, dynamicClientIDPrefix)
}

func (v *OIDCVerifier) extractToken(req Request) (string, error) {
	if v.Transport == TransportOpenAPI {
		token, ok := req.BearerToken()
		if !ok {
			return "", fmt.Errorf("%w: bearer token missing", ErrUnauthenticated)
		}
		return token, nil
	}
	token := req.HeaderValue(HeaderOIDCAuth)
	if token == "" {
		return "", fmt.Errorf("%w: %s header missing", ErrUnauthenticated, HeaderOIDCAuth)
	}
	return token, nil
}

// Verify validates the OIDC token signature/expiry through the port, applies
// baseline token-kind restrictions, checks runtime user activation and builds
// the ActorContext.
func (v *OIDCVerifier) Verify(ctx context.Context, req Request, edge EdgeInfo) (*OIDCResult, error) {
	if v.Validator == nil || v.Users == nil {
		return nil, fmt.Errorf("%w: OIDC validator or user status port is not configured", ErrMisconfigured)
	}
	token, err := v.extractToken(req)
	if err != nil {
		return nil, err
	}
	claims, err := v.Validator.ValidateOIDC(ctx, token)
	if err != nil {
		return nil, err
	}
	if claims == nil {
		return nil, fmt.Errorf("%w: empty OIDC claims", ErrInvalidCredential)
	}
	if claims.Purpose == MCPDeviceCallbackPurpose {
		return nil, fmt.Errorf("%w: MCP device callback tickets cannot authenticate a user", ErrInvalidCredential)
	}
	if _, devicePurpose := deviceGatewayOnlyPurposes[claims.Purpose]; devicePurpose {
		return nil, fmt.Errorf("%w: device gateway tokens are not accepted here", ErrInvalidCredential)
	}
	owner, _ := claimString(claims.Claims, "lobehub_owner")
	clientCredentials := owner != ""
	if !clientCredentials && claims.Subject != "" && claims.Subject == claims.ClientID {
		return nil, fmt.Errorf("%w: client tokens without an owner are not accepted", ErrInvalidCredential)
	}
	if clientCredentials && !v.AllowClientCredentials {
		return nil, fmt.Errorf("%w: client_credentials tokens are only accepted by the public API", ErrInvalidCredential)
	}
	scoped, narrowed := OAuthTokenAPIScopes(claims.Scope, claims.ClientID, clientCredentials)
	if narrowed && !clientCredentials && !v.AllowScopedTokens {
		return nil, fmt.Errorf("%w: scoped OAuth tokens are only accepted by the public API", ErrInvalidCredential)
	}
	userID := claims.Subject
	workspaceID := req.HeaderValue(HeaderWorkspaceID)
	if clientCredentials {
		userID = owner
		workspaceID = ""
		if claim, ok := claimString(claims.Claims, "lobehub_workspace"); ok {
			workspaceID = claim
		}
	}
	if strings.TrimSpace(userID) == "" {
		return nil, fmt.Errorf("%w: JWT token is missing user ID (sub)", ErrInvalidCredential)
	}
	active, err := v.Users.IsUserActive(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("%w: user status lookup failed: %v", ErrUserInactive, err)
	}
	if !active {
		return nil, fmt.Errorf("%w: OIDC user is no longer active", ErrUserInactive)
	}
	principal, err := kernel.NewOIDCPrincipal(userID, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCredential, err)
	}
	actor, err := NewActor(principal, edge)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCredential, err)
	}
	var scopes []string
	if narrowed {
		scopes = scoped
		if scopes == nil {
			scopes = []string{}
		}
	}
	return &OIDCResult{
		Actor:             actor,
		UserID:            userID,
		ClientID:          claims.ClientID,
		Purpose:           claims.Purpose,
		Scopes:            scopes,
		ClientCredentials: clientCredentials,
		WorkspaceID:       workspaceID,
		Audience:          claims.Audience,
		Claims:            claims.Claims,
	}, nil
}
