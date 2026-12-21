package authn

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// AuthOutcome is the unified result of authenticating a request. An
// unauthenticated public request has a nil Actor and a non-empty AuthFailure;
// authenticated requests carry the constructed ActorContext and the typed
// verifier result.
type AuthOutcome struct {
	Actor         *kernel.ActorContext
	PrincipalType kernel.AuthPrincipalType
	Method        string
	AuthFailure   string
	APIKey        *APIKeyResult
	OIDC          *OIDCResult
	Session       *SessionResult
	Internal      *HeteroOperationResult
}

// Authenticated reports whether an actor was established.
func (o *AuthOutcome) Authenticated() bool {
	return o != nil && o.Actor != nil
}

// Authenticator is the unified recognition pipeline for HTTP surfaces. It
// preserves the baseline per-surface differences and fallback order:
//   - tRPC: X-API-Key (no fallback on failure) -> Oidc-Auth -> session cookie
//   - route handler: Oidc-Auth -> session cookie (no API keys)
//   - OpenAPI: Authorization Bearer, API key format -> API key, else OIDC (no session)
type Authenticator struct {
	APIKeys  *APIKeyVerifier
	Sessions *SessionVerifier
	OIDC     *OIDCVerifier
	// Internal verifies hetero-operation RS256 operation tokens for
	// Authorization Bearer requests on tRPC/route-handler surfaces and
	// gateway operation calls.
	Internal *HeteroOperationVerifier
	// OpenAPIAllowClientCredentials mirrors getOpenPlatformFlags().clientCredentials.
	OpenAPIAllowClientCredentials bool
}

// AuthenticateOperationToken verifies an internal hetero-operation Bearer JWT
// without running the public API-key/OIDC/session fallback chain. The caller
// still authorizes the requested route through HeteroOperationResult.AuthorizeRoute.
func (a *Authenticator) AuthenticateOperationToken(
	ctx context.Context,
	req Request,
	edge EdgeInfo,
) (*HeteroOperationResult, error) {
	if a == nil || a.Internal == nil {
		return nil, fmt.Errorf("%w: operation token verifier is not configured", ErrMisconfigured)
	}
	token, ok := req.BearerToken()
	if !ok {
		return nil, fmt.Errorf("%w: authorization bearer token missing", ErrUnauthenticated)
	}
	return a.Internal.Verify(ctx, token, req.HeaderValue(HeaderWorkspaceID), edge)
}

func (a *Authenticator) tryInternalOperation(
	ctx context.Context,
	req Request,
	edge EdgeInfo,
) (*AuthOutcome, error) {
	if a.Internal == nil {
		return nil, nil
	}
	if _, ok := req.BearerToken(); !ok {
		return nil, nil
	}
	result, err := a.AuthenticateOperationToken(ctx, req, edge)
	if err != nil {
		if errors.Is(err, ErrMisconfigured) {
			return nil, err
		}
		return nil, err
	}
	return &AuthOutcome{
		Actor:         result.Actor,
		PrincipalType: kernel.PrincipalInternal,
		Method:        "internal_operation",
		Internal:      result,
	}, nil
}

func (a *Authenticator) cloneOIDC(transport Transport, allowClientCredentials, allowScopedTokens bool) *OIDCVerifier {
	if a.OIDC == nil {
		return nil
	}
	clone := *a.OIDC
	clone.Transport = transport
	clone.AllowClientCredentials = allowClientCredentials
	clone.AllowScopedTokens = allowScopedTokens
	return &clone
}

// Authenticate runs the surface-specific authentication pipeline.
func (a *Authenticator) Authenticate(ctx context.Context, transport Transport, req Request, edge EdgeInfo) (*AuthOutcome, error) {
	switch transport {
	case TransportTRPC:
		return a.authenticateLambda(ctx, req, edge)
	case TransportRouteHandler:
		return a.authenticateRouteHandler(ctx, req, edge)
	case TransportOpenAPI:
		return a.authenticateOpenAPI(ctx, req, edge)
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedSurface, transport)
	}
}

func failureOutcome(method, reason string) *AuthOutcome {
	return &AuthOutcome{PrincipalType: kernel.PrincipalAnonymous, Method: method, AuthFailure: reason}
}

func classifyFailure(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrUserInactive):
		return "user_inactive"
	case errors.Is(err, ErrExpired):
		return "jwt_expired"
	case errors.Is(err, ErrForbidden):
		return "forbidden"
	case errors.Is(err, ErrUnauthenticated):
		return "no_token"
	case errors.Is(err, ErrInvalidCredential):
		return "jwt_invalid"
	default:
		return "invalid"
	}
}

func (a *Authenticator) authenticateLambda(ctx context.Context, req Request, edge EdgeInfo) (*AuthOutcome, error) {
	if req.HeaderValue(HeaderAPIKey) != "" {
		if a.APIKeys == nil {
			return failureOutcome("api_key", "invalid"), nil
		}
		result, err := a.APIKeys.Verify(ctx, TransportTRPC, req, edge)
		if err != nil {
			if errors.Is(err, ErrMisconfigured) {
				return nil, err
			}
			return failureOutcome("api_key", classifyFailure(err)), nil
		}
		return &AuthOutcome{
			Actor:         result.Actor,
			PrincipalType: kernel.PrincipalAPIKey,
			Method:        "api_key",
			APIKey:        result,
		}, nil
	}

	authFailure := ""
	if internal, internalErr := a.tryInternalOperation(ctx, req, edge); internalErr != nil {
		authFailure = classifyFailure(internalErr)
	} else if internal != nil {
		return internal, nil
	}
	if verifier := a.cloneOIDC(TransportTRPC, false, false); verifier != nil {
		result, err := verifier.Verify(ctx, req, edge)
		if err == nil {
			return &AuthOutcome{
				Actor:         result.Actor,
				PrincipalType: kernel.PrincipalOIDC,
				Method:        "oidc",
				OIDC:          result,
			}, nil
		}
		if errors.Is(err, ErrMisconfigured) {
			return nil, err
		}
		if errors.Is(err, ErrUserInactive) {
			// Inactive users never fall back to a session.
			return failureOutcome("oidc", "user_inactive"), nil
		}
		authFailure = classifyFailure(err)
	}
	if a.Sessions != nil {
		result, err := a.Sessions.Verify(ctx, req, edge)
		if err == nil {
			return &AuthOutcome{
				Actor:         result.Actor,
				PrincipalType: kernel.PrincipalBrowserSession,
				Method:        "session",
				Session:       result,
			}, nil
		}
		if errors.Is(err, ErrMisconfigured) {
			return nil, err
		}
		if authFailure == "" {
			authFailure = classifyFailure(err)
		}
	}
	if authFailure == "" {
		authFailure = "no_token"
	}
	return failureOutcome("", authFailure), nil
}

func (a *Authenticator) authenticateRouteHandler(ctx context.Context, req Request, edge EdgeInfo) (*AuthOutcome, error) {
	authFailure := ""
	if internal, internalErr := a.tryInternalOperation(ctx, req, edge); internalErr != nil {
		authFailure = classifyFailure(internalErr)
	} else if internal != nil {
		return internal, nil
	}
	if verifier := a.cloneOIDC(TransportRouteHandler, false, false); verifier != nil {
		result, err := verifier.Verify(ctx, req, edge)
		if err == nil {
			return &AuthOutcome{
				Actor:         result.Actor,
				PrincipalType: kernel.PrincipalOIDC,
				Method:        "oidc",
				OIDC:          result,
			}, nil
		}
		if errors.Is(err, ErrMisconfigured) {
			return nil, err
		}
		if errors.Is(err, ErrUserInactive) {
			return failureOutcome("oidc", "user_inactive"), nil
		}
		authFailure = classifyFailure(err)
	}
	if a.Sessions != nil {
		result, err := a.Sessions.Verify(ctx, req, edge)
		if err == nil {
			return &AuthOutcome{
				Actor:         result.Actor,
				PrincipalType: kernel.PrincipalBrowserSession,
				Method:        "session",
				Session:       result,
			}, nil
		}
		if errors.Is(err, ErrMisconfigured) {
			return nil, err
		}
		if authFailure == "" {
			authFailure = classifyFailure(err)
		}
	}
	if authFailure == "" {
		authFailure = "no_token"
	}
	return failureOutcome("", authFailure), nil
}

func (a *Authenticator) authenticateOpenAPI(ctx context.Context, req Request, edge EdgeInfo) (*AuthOutcome, error) {
	token, ok := req.BearerToken()
	if !ok {
		return failureOutcome("", "no_token"), nil
	}
	prefix := DefaultAPIKeyPrefix
	if a.APIKeys != nil && a.APIKeys.Prefix != "" {
		prefix = a.APIKeys.Prefix
	}
	if a.APIKeys != nil && ValidateAPIKeyFormat(token, prefix) {
		result, err := a.APIKeys.Verify(ctx, TransportOpenAPI, req, edge)
		if err != nil {
			if errors.Is(err, ErrMisconfigured) {
				return nil, err
			}
			return failureOutcome("api_key", classifyFailure(err)), nil
		}
		return &AuthOutcome{
			Actor:         result.Actor,
			PrincipalType: kernel.PrincipalAPIKey,
			Method:        "api_key",
			APIKey:        result,
		}, nil
	}
	if verifier := a.cloneOIDC(TransportOpenAPI, a.OpenAPIAllowClientCredentials, true); verifier != nil {
		result, err := verifier.Verify(ctx, req, edge)
		if err == nil {
			method := "oidc"
			if result.ClientCredentials {
				method = "oauth_client"
			}
			return &AuthOutcome{
				Actor:         result.Actor,
				PrincipalType: kernel.PrincipalOIDC,
				Method:        method,
				OIDC:          result,
			}, nil
		}
		if errors.Is(err, ErrMisconfigured) {
			return nil, err
		}
		if errors.Is(err, ErrUserInactive) {
			return failureOutcome("oidc", "user_inactive"), nil
		}
		return failureOutcome("oidc", classifyFailure(err)), nil
	}
	return failureOutcome("", "no_token"), nil
}

// TrimToken removes surrounding whitespace from a header token for callers
// that manually extract credentials.
func TrimToken(token string) string {
	return strings.TrimSpace(token)
}
