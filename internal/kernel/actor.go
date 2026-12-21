package kernel

import (
	"errors"
	"fmt"
	"net/netip"
	"sort"
	"strings"
)

// AuthPrincipalType enumerates the five verified authentication principal
// classes from spec §5.1.
type AuthPrincipalType string

const (
	// PrincipalBrowserSession is a Web SPA session cookie.
	PrincipalBrowserSession AuthPrincipalType = "browser_session"
	// PrincipalOIDC is an OIDC Bearer JWT (Desktop / CLI / browser extension).
	PrincipalOIDC AuthPrincipalType = "oidc"
	// PrincipalAPIKey is a scoped X-API-Key / OpenAPI bearer key.
	PrincipalAPIKey AuthPrincipalType = "api_key"
	// PrincipalInternal is an internal capability token (hetero operation,
	// MCP callback, managed device, LLM relay lease).
	PrincipalInternal AuthPrincipalType = "internal"
	// PrincipalWebhook is an externally signed webhook / inbound webhook.
	PrincipalWebhook AuthPrincipalType = "webhook"
	// PrincipalAnonymous is an unauthenticated public request.
	PrincipalAnonymous AuthPrincipalType = "anonymous"
)

// String returns the wire value.
func (p AuthPrincipalType) String() string { return string(p) }

// IsValid reports whether p is a known principal type.
func (p AuthPrincipalType) IsValid() bool {
	switch p {
	case PrincipalBrowserSession, PrincipalOIDC, PrincipalAPIKey,
		PrincipalInternal, PrincipalWebhook, PrincipalAnonymous:
		return true
	default:
		return false
	}
}

// HeteroOperationCapability mirrors packages/trpc/src/utils/internalJwt.ts
// (`HeteroOperationCapability`).
type HeteroOperationCapability string

const (
	CapAcceptanceEvidence      HeteroOperationCapability = "acceptance:evidence"
	CapAgentNotify             HeteroOperationCapability = "agent:notify"
	CapCallerAct               HeteroOperationCapability = "caller:act"
	CapChannelMessage          HeteroOperationCapability = "channel:message"
	CapChannelOwner            HeteroOperationCapability = "channel:owner"
	CapChannelRead             HeteroOperationCapability = "channel:read"
	CapGoalManage              HeteroOperationCapability = "goal:manage"
	CapHeteroFinish            HeteroOperationCapability = "hetero:finish"
	CapHeteroIngest            HeteroOperationCapability = "hetero:ingest"
	CapHeteroInterventionRead  HeteroOperationCapability = "hetero:intervention:read"
	CapModelInvoke             HeteroOperationCapability = "model:invoke"
	CapModelRelay              HeteroOperationCapability = "model:relay"
	CapToolsExec               HeteroOperationCapability = "tools:exec"
	CapVaultRequest            HeteroOperationCapability = "vault:request"
	CapWorkWrite               HeteroOperationCapability = "work:write"
	capabilityVALID_END_MARKER                           = ""
)

var validHeteroCapabilities = map[HeteroOperationCapability]struct{}{
	CapAcceptanceEvidence:     {},
	CapAgentNotify:            {},
	CapCallerAct:              {},
	CapChannelMessage:         {},
	CapChannelOwner:           {},
	CapChannelRead:            {},
	CapGoalManage:             {},
	CapHeteroFinish:           {},
	CapHeteroIngest:           {},
	CapHeteroInterventionRead: {},
	CapModelInvoke:            {},
	CapModelRelay:             {},
	CapToolsExec:              {},
	CapVaultRequest:           {},
	CapWorkWrite:              {},
}

// IsValid reports whether c is a known capability.
func (c HeteroOperationCapability) IsValid() bool {
	_, ok := validHeteroCapabilities[c]
	return ok
}

// AgentShareVisitorIDs is the billing-safe projection of a share visitor
// (packages/types/src/agentRuntime.ts `AgentShareVisitorIds`).
type AgentShareVisitorIDs struct {
	AgentID       string
	ShareID       string
	VisitorUserID string
}

// SpendOrigin mirrors packages/types/src/agentRuntime.ts `SpendOrigin`.
type SpendOrigin struct {
	Trigger        string
	BillingAgentID string
	AgentShare     *AgentShareVisitorIDs
}

// ClientGeo mirrors RequestClientGeo (packages/utils/src/requestClientGeo.ts).
type ClientGeo struct {
	City    string
	Country string
	Region  string
}

// AuthenticatedPrincipal is an authentication result produced by the trusted
// edge authn layer. Its fields are unexported so callers cannot fabricate or
// mutate a principal via struct literals or JSON decoding.
type AuthenticatedPrincipal struct {
	kind        AuthPrincipalType
	userID      string
	workspaceID string
	scopes      []string
}

func newPrincipal(kind AuthPrincipalType, userID, workspaceID string, scopes []string) (AuthenticatedPrincipal, error) {
	if !kind.IsValid() {
		return AuthenticatedPrincipal{}, fmt.Errorf("kernel: invalid auth principal type %q", kind)
	}
	userID = strings.TrimSpace(userID)
	workspaceID = strings.TrimSpace(workspaceID)
	switch kind {
	case PrincipalBrowserSession, PrincipalOIDC, PrincipalAPIKey, PrincipalInternal:
		if userID == "" {
			return AuthenticatedPrincipal{}, errors.New("kernel: authenticated principal requires a user id")
		}
	case PrincipalWebhook, PrincipalAnonymous:
		if userID != "" {
			return AuthenticatedPrincipal{}, fmt.Errorf("kernel: %s principal must not carry a user id", kind)
		}
		if workspaceID != "" {
			return AuthenticatedPrincipal{}, fmt.Errorf("kernel: %s principal must not carry a workspace id", kind)
		}
	}
	var scopeCopy []string
	if scopes != nil {
		// Preserve the difference between nil (full access) and a non-nil
		// empty list (restricted key with no scopes).
		scopeCopy = make([]string, 0, len(scopes))
		for _, s := range scopes {
			s = strings.TrimSpace(s)
			if s != "" {
				scopeCopy = append(scopeCopy, s)
			}
		}
	}
	return AuthenticatedPrincipal{kind: kind, userID: userID, workspaceID: workspaceID, scopes: scopeCopy}, nil
}

// NewBrowserSessionPrincipal builds a browser-session principal.
func NewBrowserSessionPrincipal(userID, workspaceID string) (AuthenticatedPrincipal, error) {
	return newPrincipal(PrincipalBrowserSession, userID, workspaceID, nil)
}

// NewOIDCPrincipal builds an OIDC bearer principal.
func NewOIDCPrincipal(userID, workspaceID string) (AuthenticatedPrincipal, error) {
	return newPrincipal(PrincipalOIDC, userID, workspaceID, nil)
}

// NewAPIKeyPrincipal builds a scoped API key principal. scopes nil means a
// full-access key (matching the TypeScript `apiKeyScopes: null` semantics).
func NewAPIKeyPrincipal(userID, workspaceID string, scopes []string) (AuthenticatedPrincipal, error) {
	return newPrincipal(PrincipalAPIKey, userID, workspaceID, scopes)
}

// NewInternalPrincipal builds an internal capability-token principal.
func NewInternalPrincipal(userID, workspaceID string) (AuthenticatedPrincipal, error) {
	return newPrincipal(PrincipalInternal, userID, workspaceID, nil)
}

// NewWebhookPrincipal builds an externally signed webhook principal.
func NewWebhookPrincipal() (AuthenticatedPrincipal, error) {
	return newPrincipal(PrincipalWebhook, "", "", nil)
}

// NewAnonymousPrincipal builds an unauthenticated principal.
func NewAnonymousPrincipal() (AuthenticatedPrincipal, error) {
	return newPrincipal(PrincipalAnonymous, "", "", nil)
}

// Type returns the auth principal type.
func (p AuthenticatedPrincipal) Type() AuthPrincipalType { return p.kind }

// UserID returns the verified user id, if any.
func (p AuthenticatedPrincipal) UserID() string { return p.userID }

// WorkspaceID returns the verified workspace id, if any.
func (p AuthenticatedPrincipal) WorkspaceID() string { return p.workspaceID }

// Scopes returns a copy of the API key scopes. nil means full access / not
// applicable.
func (p AuthenticatedPrincipal) Scopes() []string {
	if p.scopes == nil {
		return nil
	}
	out := make([]string, len(p.scopes))
	copy(out, p.scopes)
	return out
}

// ActorContext is the per-request/call identity context. All fields are
// unexported and accessible through read-only getters so sensitive server-only
// attribution (ActingAgentID, SpendOrigin, HeteroOperationCapabilities, ClientIP,
// ClientGeo) can never be populated from arbitrary external request parameters
// or struct literals. Construct it through NewActorContext and the explicit
// trusted-boundary constructors/options below.
type ActorContext struct {
	principal          AuthPrincipalType
	userID             string
	workspaceID        string
	actingAgentID      string
	spendOrigin        *SpendOrigin
	heteroCapabilities []HeteroOperationCapability
	operationID        string
	clientIP           string
	clientGeo          *ClientGeo
	apiKeyScopes       []string
}

// ActorOption configures optional ActorContext fields. Options are only
// applied during construction and validate their inputs.
type ActorOption func(*actorConfig) error

type actorConfig struct {
	actingAgentID string
	spendOrigin   *SpendOrigin
	capabilities  []HeteroOperationCapability
	operationID   string
	clientIP      string
	clientGeo     *ClientGeo
}

// WithEdgeClientInfo sets the request origin located by a trusted edge. It is
// intended for the edge/authn layer, never for values read from client-supplied
// headers such as X-Forwarded-For or geo headers.
func WithEdgeClientInfo(clientIP string, geo *ClientGeo) ActorOption {
	return func(c *actorConfig) error {
		if clientIP != "" {
			addr, err := netip.ParseAddr(strings.TrimSpace(clientIP))
			if err != nil {
				return fmt.Errorf("kernel: invalid client ip %q", clientIP)
			}
			c.clientIP = addr.String()
		}
		if geo != nil {
			copied := *geo
			copied.Country = strings.ToUpper(strings.TrimSpace(copied.Country))
			copied.Region = strings.TrimSpace(copied.Region)
			copied.City = strings.TrimSpace(copied.City)
			if copied.Country == "" {
				return errors.New("kernel: client geo requires a country")
			}
			c.clientGeo = &copied
		}
		return nil
	}
}

// WithServerAttribution injects server-only spend/acting-agent attribution.
// Callers must only use this from an already-authorized server-side run
// context or token issuance chain; request handlers must never pass client
// input here.
func WithServerAttribution(actingAgentID string, spendOrigin *SpendOrigin) ActorOption {
	return func(c *actorConfig) error {
		actingAgentID = strings.TrimSpace(actingAgentID)
		if actingAgentID != "" && !strings.HasPrefix(actingAgentID, "agt_") {
			return fmt.Errorf("kernel: acting agent id %q must be an agt_ prefixed id", actingAgentID)
		}
		c.actingAgentID = actingAgentID
		if spendOrigin != nil {
			copied := *spendOrigin
			if spendOrigin.AgentShare != nil {
				share := *spendOrigin.AgentShare
				if share.AgentID == "" || share.ShareID == "" || share.VisitorUserID == "" {
					return errors.New("kernel: spend origin agent share requires agentId, shareId and visitorUserId")
				}
				copied.AgentShare = &share
			}
			if copied.Trigger == "" && copied.BillingAgentID == "" && copied.AgentShare == nil {
				return errors.New("kernel: spend origin is empty")
			}
			c.spendOrigin = &copied
		}
		return nil
	}
}

// WithHeteroCapabilities injects the capability whitelist verified from an
// internal token. Unknown capabilities are rejected.
func WithHeteroCapabilities(caps ...HeteroOperationCapability) ActorOption {
	return func(c *actorConfig) error {
		seen := make(map[HeteroOperationCapability]struct{}, len(caps))
		out := make([]HeteroOperationCapability, 0, len(caps))
		for _, cap := range caps {
			if !cap.IsValid() {
				return fmt.Errorf("kernel: unknown hetero operation capability %q", cap)
			}
			if _, dup := seen[cap]; dup {
				continue
			}
			seen[cap] = struct{}{}
			out = append(out, cap)
		}
		sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
		c.capabilities = out
		return nil
	}
}

// WithHeteroOperationID records the verified internal operation token's
// operation id. It is only accepted for PrincipalInternal and never populated
// from client request fields.
func WithHeteroOperationID(operationID string) ActorOption {
	return func(c *actorConfig) error {
		operationID = strings.TrimSpace(operationID)
		if operationID == "" {
			return errors.New("kernel: hetero operation id must not be empty")
		}
		c.operationID = operationID
		return nil
	}
}

// NewActorContext builds an immutable ActorContext from a verified principal
// and explicit trusted options.
func NewActorContext(principal AuthenticatedPrincipal, opts ...ActorOption) (*ActorContext, error) {
	if !principal.kind.IsValid() {
		return nil, errors.New("kernel: actor context requires a verified principal")
	}
	cfg := actorConfig{}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}
	// actingAgentId/spendOrigin/capabilities belong to an authenticated
	// principal; anonymous and webhook requests have no server run attribution.
	if principal.kind == PrincipalAnonymous || principal.kind == PrincipalWebhook {
		if cfg.actingAgentID != "" || cfg.spendOrigin != nil || len(cfg.capabilities) > 0 {
			return nil, fmt.Errorf("kernel: %s principal cannot carry server attribution or capabilities", principal.kind)
		}
	}
	if cfg.operationID != "" && principal.kind != PrincipalInternal {
		return nil, fmt.Errorf("kernel: %s principal cannot carry a hetero operation id", principal.kind)
	}
	ctx := &ActorContext{
		principal:     principal.kind,
		userID:        principal.userID,
		workspaceID:   principal.workspaceID,
		actingAgentID: cfg.actingAgentID,
		operationID:   cfg.operationID,
		clientIP:      cfg.clientIP,
	}
	if cfg.spendOrigin != nil {
		origin := *cfg.spendOrigin
		ctx.spendOrigin = &origin
	}
	if len(cfg.capabilities) > 0 {
		ctx.heteroCapabilities = append([]HeteroOperationCapability(nil), cfg.capabilities...)
	}
	if cfg.clientGeo != nil {
		geo := *cfg.clientGeo
		ctx.clientGeo = &geo
	}
	if principal.scopes != nil {
		ctx.apiKeyScopes = make([]string, len(principal.scopes))
		copy(ctx.apiKeyScopes, principal.scopes)
	}
	return ctx, nil
}

// PrincipalType returns the authentication principal type.
func (a *ActorContext) PrincipalType() AuthPrincipalType {
	if a == nil {
		return ""
	}
	return a.principal
}

// UserID returns the verified user id.
func (a *ActorContext) UserID() string {
	if a == nil {
		return ""
	}
	return a.userID
}

// WorkspaceID returns the verified workspace id ("" for personal scope).
func (a *ActorContext) WorkspaceID() string {
	if a == nil {
		return ""
	}
	return a.workspaceID
}

// HasWorkspace reports whether the actor is scoped to a team workspace.
func (a *ActorContext) HasWorkspace() bool {
	return a != nil && a.workspaceID != ""
}

// ActingAgentID returns the server-injected acting agent id.
func (a *ActorContext) ActingAgentID() string {
	if a == nil {
		return ""
	}
	return a.actingAgentID
}

// SpendOrigin returns a copy of the server-injected spend attribution.
func (a *ActorContext) SpendOrigin() *SpendOrigin {
	if a == nil || a.spendOrigin == nil {
		return nil
	}
	clone := *a.spendOrigin
	if a.spendOrigin.AgentShare != nil {
		share := *a.spendOrigin.AgentShare
		clone.AgentShare = &share
	}
	return &clone
}

// HeteroOperationCapabilities returns a copy of the capability whitelist.
func (a *ActorContext) HeteroOperationCapabilities() []HeteroOperationCapability {
	if a == nil || len(a.heteroCapabilities) == 0 {
		return nil
	}
	return append([]HeteroOperationCapability(nil), a.heteroCapabilities...)
}

// HasHeteroCapability reports whether the context carries the capability.
func (a *ActorContext) HasHeteroCapability(cap HeteroOperationCapability) bool {
	if a == nil {
		return false
	}
	for _, c := range a.heteroCapabilities {
		if c == cap {
			return true
		}
	}
	return false
}

// HeteroOperationID returns the verified hetero-operation id carried by an
// internal operation token, or "" for every other principal.
func (a *ActorContext) HeteroOperationID() string {
	if a == nil {
		return ""
	}
	return a.operationID
}

// ClientIP returns the edge-derived client IP.
func (a *ActorContext) ClientIP() string {
	if a == nil {
		return ""
	}
	return a.clientIP
}

// ClientGeo returns a copy of the edge-derived client geo.
func (a *ActorContext) ClientGeo() *ClientGeo {
	if a == nil || a.clientGeo == nil {
		return nil
	}
	geo := *a.clientGeo
	return &geo
}

// APIKeyScopes returns a copy of the API key scopes (nil = full access / not
// an API key principal).
func (a *ActorContext) APIKeyScopes() []string {
	if a == nil || a.apiKeyScopes == nil {
		return nil
	}
	out := make([]string, len(a.apiKeyScopes))
	copy(out, a.apiKeyScopes)
	return out
}
