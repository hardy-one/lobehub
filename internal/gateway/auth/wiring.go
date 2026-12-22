package auth

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	authnstore "github.com/hardy-one/lobehub-native/internal/edge/authn/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

const maxWebhookBodyBytes = 5 << 20

// Config describes the reusable authn components the gateway can enable.
type Config struct {
	DB               *sql.DB
	Clock            func() time.Time
	KeyVaultsSecrets crypto.KeyVaultsSecrets
	GateKeeper       *crypto.KeyVaultsGateKeeper
	JWKS             *authn.JWKS
	OIDCIssuer       string
	OIDCAudiences    []string
	EnableOIDC       bool
	CookiePrefix     string
	CookieSecure     bool
	TrustedProxies   []string
	Webhooks         map[string]authn.WebhookVerifier
	EnableInternal   bool
}

// Wiring is the gateway-side authentication composition. It reuses the exact
// L3 verifiers and store adapters and exposes HTTP entry points for the event
// bus and device API.
type Wiring struct {
	Authenticator *authn.Authenticator
	Internal      *authn.InternalCallVerifier
	Resolver      *authn.EdgeResolver
	Webhooks      map[string]authn.WebhookVerifier
	Workspace     authn.WorkspaceAccessPort
}

// New wires stores, verifiers, and the optional internal/webhook ports.
func New(cfg Config) (*Wiring, error) {
	if cfg.DB == nil {
		return nil, errors.New("gateway/auth: database is required")
	}
	clock := cfg.Clock
	if clock == nil {
		clock = time.Now
	}

	apiKeyStore, err := authnstore.NewAPIKeyStore(
		cfg.DB,
		authnstore.WithClock(clock),
		authnstore.WithHashSecrets(
			cfg.KeyVaultsSecrets.Active,
			cfg.KeyVaultsSecrets.Fallback,
		),
	)
	if err != nil {
		return nil, err
	}
	workspaceAccess, err := authnstore.NewWorkspaceAccess(cfg.DB)
	if err != nil {
		return nil, err
	}
	sessionStore, err := NewSessionStore(cfg.DB, clock)
	if err != nil {
		return nil, err
	}
	users, err := NewActiveUsers(cfg.DB, clock)
	if err != nil {
		return nil, err
	}
	proxyConfig, err := authn.NewTrustedProxyConfig(cfg.TrustedProxies...)
	if err != nil {
		return nil, err
	}

	authenticator := &authn.Authenticator{
		APIKeys: &authn.APIKeyVerifier{
			Store:     apiKeyStore,
			LastUsed:  apiKeyStore,
			Workspace: workspaceAccess,
			Clock:     clock,
		},
		Sessions: &authn.SessionVerifier{
			Store: sessionStore,
			Cookies: authn.SessionCookieConfig{
				Prefix: cfg.CookiePrefix,
				Secure: cfg.CookieSecure,
			},
			Clock: clock,
		},
	}
	if cfg.JWKS != nil && cfg.EnableOIDC {
		authenticator.OIDC = &authn.OIDCVerifier{
			Validator: &authn.JWKSOIDCValidator{
				Keys:             cfg.JWKS,
				Issuer:           cfg.OIDCIssuer,
				AllowedAudiences: append([]string(nil), cfg.OIDCAudiences...),
				Clock:            clock,
			},
			Users: users,
			Clock: clock,
		}
	} else if cfg.EnableOIDC {
		return nil, errors.New("gateway/auth: OIDC is enabled without JWKS")
	}

	wiring := &Wiring{
		Authenticator: authenticator,
		Resolver:      &authn.EdgeResolver{Proxies: proxyConfig},
		Webhooks:      cloneWebhooks(cfg.Webhooks),
		Workspace:     workspaceAccess,
	}
	if cfg.EnableInternal {
		if cfg.JWKS == nil || cfg.GateKeeper == nil {
			return nil, errors.New("gateway/auth: internal auth requires JWKS and a KeyVaults gatekeeper")
		}
		decrypter, decrypterErr := NewChatAuthDecrypter(cfg.GateKeeper)
		if decrypterErr != nil {
			return nil, decrypterErr
		}
		wiring.Internal = &authn.InternalCallVerifier{
			Keys:     cfg.JWKS,
			ChatAuth: decrypter,
			Users:    users,
			Clock:    clock,
		}
	}
	return wiring, nil
}

func cloneWebhooks(source map[string]authn.WebhookVerifier) map[string]authn.WebhookVerifier {
	if len(source) == 0 {
		return map[string]authn.WebhookVerifier{}
	}
	copy := make(map[string]authn.WebhookVerifier, len(source))
	for platform, verifier := range source {
		if verifier != nil {
			copy[strings.ToLower(strings.TrimSpace(platform))] = verifier
		}
	}
	return copy
}

// AuthenticateHTTP is the common HTTP entrypoint for the event bus and device
// API. It accepts internal tokens, API keys, browser sessions, and OIDC
// credentials through the same edge authn pipeline.
func (w *Wiring) AuthenticateHTTP(
	ctx context.Context,
	req *http.Request,
) (*kernel.ActorContext, error) {
	if w == nil || w.Authenticator == nil || req == nil {
		return nil, authn.ErrUnauthenticated
	}
	authReq := authn.NewRequest(req.Method, req.URL.Path, req.Header, nil)
	edge := authn.EdgeInfo{}
	if w.Resolver != nil {
		if resolved, err := w.Resolver.Resolve(ctx, authReq, req.RemoteAddr); err == nil {
			edge = resolved
		}
	}

	if w.Internal != nil && req.Header.Get(authn.HeaderAuthorization) != "" {
		if result, err := w.Internal.Verify(ctx, authReq, edge); err == nil && result != nil {
			return result.Actor, nil
		}
	}

	transport := authn.TransportRouteHandler
	switch {
	case req.Header.Get(authn.HeaderAPIKey) != "":
		transport = authn.TransportTRPC
	case req.Header.Get(authn.HeaderOIDCAuth) == "" && req.Header.Get("Cookie") == "":
		if req.Header.Get(authn.HeaderAuthorization) != "" {
			transport = authn.TransportOpenAPI
		}
	}
	outcome, err := w.Authenticator.Authenticate(ctx, transport, authReq, edge)
	if err != nil {
		return nil, err
	}
	if outcome == nil || outcome.Actor == nil {
		return nil, authn.ErrUnauthenticated
	}
	return outcome.Actor, nil
}

// VerifyWebhook verifies one configured platform's raw signed webhook body.
func (w *Wiring) VerifyWebhook(
	ctx context.Context,
	platform string,
	req *http.Request,
) (*authn.WebhookResult, error) {
	if w == nil || req == nil {
		return nil, authn.ErrUnauthenticated
	}
	verifier := w.Webhooks[strings.ToLower(strings.TrimSpace(platform))]
	if verifier == nil {
		return nil, authn.ErrMisconfigured
	}
	if req.Body == nil {
		return nil, authn.ErrMissingSignature
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, maxWebhookBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxWebhookBodyBytes {
		return nil, errors.New("gateway/auth: webhook body is too large")
	}
	req.Body = io.NopCloser(strings.NewReader(string(body)))
	return verifier.Verify(ctx, authn.NewRequest(req.Method, req.URL.Path, req.Header, body))
}
