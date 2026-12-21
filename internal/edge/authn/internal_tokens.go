package authn

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// heteroClaimsCapabilities mirrors the allow list embedded in
// validateHeteroOperationClaims. Note that it intentionally omits
// channel:owner even though the TypeScript type includes it; this is the
// frozen Node baseline behavior (see native-migration-authn-baseline.md
// §2.4.1 / finding 5).
var heteroClaimsCapabilities = map[string]kernel.HeteroOperationCapability{
	string(kernel.CapAcceptanceEvidence):     kernel.CapAcceptanceEvidence,
	string(kernel.CapAgentNotify):            kernel.CapAgentNotify,
	string(kernel.CapCallerAct):              kernel.CapCallerAct,
	string(kernel.CapChannelMessage):         kernel.CapChannelMessage,
	string(kernel.CapChannelRead):            kernel.CapChannelRead,
	string(kernel.CapGoalManage):             kernel.CapGoalManage,
	string(kernel.CapModelInvoke):            kernel.CapModelInvoke,
	string(kernel.CapModelRelay):             kernel.CapModelRelay,
	string(kernel.CapHeteroIngest):           kernel.CapHeteroIngest,
	string(kernel.CapHeteroFinish):           kernel.CapHeteroFinish,
	string(kernel.CapHeteroInterventionRead): kernel.CapHeteroInterventionRead,
	string(kernel.CapToolsExec):              kernel.CapToolsExec,
	string(kernel.CapVaultRequest):           kernel.CapVaultRequest,
	string(kernel.CapWorkWrite):              kernel.CapWorkWrite,
}

// HeteroOperationClaims are validated claims from an internal operation token.
type HeteroOperationClaims struct {
	Issuer       string
	Audience     string
	Purpose      string
	Subject      string
	OperationID  string
	JTI          string
	IssuedAt     int64
	ExpiresAt    int64
	Capabilities []kernel.HeteroOperationCapability
	DeviceID     string
	Model        string
	ProviderID   string
	WorkspaceID  string
}

// ValidateHeteroOperationClaims mirrors validateHeteroOperationClaims.
func ValidateHeteroOperationClaims(claims map[string]any) (*HeteroOperationClaims, error) {
	issuer, ok := claimString(claims, "iss")
	if !ok || issuer != HeteroOperationIssuer {
		return nil, fmt.Errorf("%w: operation token issuer mismatch", ErrInvalidCredential)
	}
	// The Node validator compares aud with strict equality to the string
	// constant (not array membership).
	audience, ok := claimString(claims, "aud")
	if !ok || audience != HeteroOperationAudience {
		return nil, fmt.Errorf("%w: operation token audience mismatch", ErrInvalidCredential)
	}
	purpose, ok := claimString(claims, "purpose")
	if !ok || purpose != HeteroOperationPurpose {
		return nil, fmt.Errorf("%w: operation token purpose mismatch", ErrInvalidCredential)
	}
	subject, ok := claimString(claims, "sub")
	if !ok || subject == "" {
		return nil, fmt.Errorf("%w: operation token missing sub", ErrInvalidCredential)
	}
	operationID, ok := claimString(claims, "operation_id")
	if !ok || operationID == "" {
		return nil, fmt.Errorf("%w: operation token missing operation_id", ErrInvalidCredential)
	}
	jti, ok := claimString(claims, "jti")
	if !ok || jti == "" {
		return nil, fmt.Errorf("%w: operation token missing jti", ErrInvalidCredential)
	}
	iat, ok := claimInt64(claims, "iat")
	if !ok {
		return nil, fmt.Errorf("%w: operation token missing iat", ErrInvalidCredential)
	}
	exp, ok := claimInt64(claims, "exp")
	if !ok {
		return nil, fmt.Errorf("%w: operation token missing exp", ErrInvalidCredential)
	}
	rawCaps, ok := claims["capabilities"]
	if !ok {
		return nil, fmt.Errorf("%w: operation token missing capabilities", ErrInvalidCredential)
	}
	capStrings, ok := claimStringSlice(rawCaps)
	if !ok {
		return nil, fmt.Errorf("%w: operation token capabilities must be strings", ErrInvalidCredential)
	}
	caps := make([]kernel.HeteroOperationCapability, 0, len(capStrings))
	for _, raw := range capStrings {
		capability, valid := heteroClaimsCapabilities[raw]
		if !valid {
			return nil, fmt.Errorf("%w: operation token capability %q is not allowed", ErrInvalidCredential, raw)
		}
		caps = append(caps, capability)
	}
	result := &HeteroOperationClaims{
		Issuer:       issuer,
		Audience:     audience,
		Purpose:      purpose,
		Subject:      subject,
		OperationID:  operationID,
		JTI:          jti,
		IssuedAt:     iat,
		ExpiresAt:    exp,
		Capabilities: caps,
	}
	optional := []struct {
		key    string
		target *string
	}{
		{"device_id", &result.DeviceID},
		{"model", &result.Model},
		{"provider_id", &result.ProviderID},
		{"workspace_id", &result.WorkspaceID},
	}
	for _, field := range optional {
		value, exists := claims[field.key]
		if !exists {
			continue
		}
		str, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("%w: operation token %s must be a string", ErrInvalidCredential, field.key)
		}
		*field.target = str
	}
	return result, nil
}

// HeteroOperationRouteCapabilities mirrors
// HETERO_OPERATION_ROUTE_CAPABILITIES from heteroOperationEvidence.ts.
var HeteroOperationRouteCapabilities = map[string][]kernel.HeteroOperationCapability{
	"agentNotify.notify":          {kernel.CapAgentNotify},
	"file.checkFileHash":          {kernel.CapAcceptanceEvidence, kernel.CapHeteroIngest},
	"file.createFile":             {kernel.CapAcceptanceEvidence, kernel.CapHeteroIngest},
	"upload.abortS3Upload":        {kernel.CapAcceptanceEvidence, kernel.CapHeteroIngest},
	"upload.createS3PreSignedUrl": {kernel.CapAcceptanceEvidence, kernel.CapHeteroIngest},
	"user.getUserState":           {kernel.CapAcceptanceEvidence},
	"verify.disputeCheck":         {kernel.CapAcceptanceEvidence},
	"verify.getRun":               {kernel.CapAcceptanceEvidence},
	"verify.getVerifyState":       {kernel.CapAcceptanceEvidence},
	"verify.listResults":          {kernel.CapAcceptanceEvidence},
	"verify.submitCheckEvidence":  {kernel.CapAcceptanceEvidence},
	"verify.uploadEvidence":       {kernel.CapAcceptanceEvidence},
}

// HeteroCallerFallbackRoutes mirrors HETERO_CALLER_FALLBACK_ROUTES.
var HeteroCallerFallbackRoutes = map[string]struct{}{
	"user.getUserState":     {},
	"verify.getVerifyState": {},
	"verify.uploadEvidence": {},
	"agentNotify.notify":    {},
}

// HeteroOperationVerifier verifies hetero-operation RS256 operation JWTs.
type HeteroOperationVerifier struct {
	Keys *JWKS
	Now  func() time.Time
}

// HeteroOperationResult is the strongly typed operation token result.
type HeteroOperationResult struct {
	Actor  *kernel.ActorContext
	Claims HeteroOperationClaims
}

func (v *HeteroOperationVerifier) now() time.Time {
	if v.Now != nil {
		return v.Now()
	}
	return time.Now()
}

// Verify validates the RS256 signature, expiry, claims whitelist, capability
// whitelist and workspace binding, then builds an internal-principal
// ActorContext carrying the verified capabilities.
func (v *HeteroOperationVerifier) Verify(ctx context.Context, token string, workspaceHeader string, edge EdgeInfo) (*HeteroOperationResult, error) {
	if v.Keys == nil {
		return nil, fmt.Errorf("%w: operation token JWKS missing", ErrMisconfigured)
	}
	now := v.now()
	verified, err := v.Keys.VerifyRS256(token, JWTVerifyOptions{
		Now:        now,
		RequireExp: true,
		Issuer:     HeteroOperationIssuer,
		Audience:   HeteroOperationAudience,
	})
	if err != nil {
		return nil, err
	}
	claims, err := ValidateHeteroOperationClaims(verified.Claims)
	if err != nil {
		return nil, err
	}
	headerWorkspace := strings.TrimSpace(workspaceHeader)
	if headerWorkspace != "" && headerWorkspace != claims.WorkspaceID {
		return nil, fmt.Errorf("%w: operation token is bound to another workspace", ErrForbidden)
	}
	actorWorkspace := claims.WorkspaceID
	if actorWorkspace == "" {
		actorWorkspace = headerWorkspace
	}
	principal, err := kernel.NewInternalPrincipal(claims.Subject, actorWorkspace)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCredential, err)
	}
	opts := append([]kernel.ActorOption{}, edge.actorOptions()...)
	opts = append(opts, kernel.WithHeteroCapabilities(claims.Capabilities...))
	opts = append(opts, kernel.WithHeteroOperationID(claims.OperationID))
	actor, err := kernel.NewActorContext(principal, opts...)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCredential, err)
	}
	return &HeteroOperationResult{Actor: actor, Claims: *claims}, nil
}

// HasCallerAct reports whether the token holds caller:act.
func (r *HeteroOperationResult) HasCallerAct() bool {
	if r == nil {
		return false
	}
	for _, capability := range r.Claims.Capabilities {
		if capability == kernel.CapCallerAct {
			return true
		}
	}
	return false
}

// CallerScopes returns the restricted API key scopes a caller:act token is
// narrowed to (HETERO_CALLER_SCOPES).
func (r *HeteroOperationResult) CallerScopes() []string {
	if !r.HasCallerAct() {
		return nil
	}
	return append([]string(nil), HeteroCallerScopes...)
}

// HeteroOperationPrincipal is the result of re-checking that the operation is
// still alive under an authorized principal.
type HeteroOperationPrincipal struct {
	UserID      string
	WorkspaceID string
	OperationID string
}

// OperationLivenessPort re-checks run liveness and principal authorization
// (replaces resolveActiveHeteroOperationPrincipal).
type OperationLivenessPort interface {
	ResolveActiveHeteroOperation(ctx context.Context, operationID string, capability kernel.HeteroOperationCapability) (*HeteroOperationPrincipal, error)
}

// HeteroOperationRouteScope is the scoped authorization result for a route
// open to operation tokens.
type HeteroOperationRouteScope struct {
	Capabilities []kernel.HeteroOperationCapability
	OperationID  string
	UserID       string
	WorkspaceID  string
}

// AuthorizeRoute enforces that route is in the operation route table, that the
// token carries an accepted capability, and re-checks run liveness through the
// injected port.
func (r *HeteroOperationResult) AuthorizeRoute(ctx context.Context, route string, liveness OperationLivenessPort) (*HeteroOperationRouteScope, error) {
	if r == nil {
		return nil, fmt.Errorf("%w: operation token result missing", ErrUnauthenticated)
	}
	accepted, ok := HeteroOperationRouteCapabilities[route]
	if !ok {
		return nil, fmt.Errorf("%w: %s is not open to operation tokens", ErrForbidden, route)
	}
	var chosen kernel.HeteroOperationCapability
	found := false
	for _, required := range accepted {
		for _, held := range r.Claims.Capabilities {
			if required == held {
				chosen = required
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("%w: operation token lacks the capability required by %s", ErrForbidden, route)
	}
	if liveness == nil {
		return nil, fmt.Errorf("%w: operation liveness port is not configured", ErrMisconfigured)
	}
	principal, err := liveness.ResolveActiveHeteroOperation(ctx, r.Claims.OperationID, chosen)
	if err != nil {
		return nil, fmt.Errorf("%w: operation is not active or principal is not authorized: %v", ErrForbidden, err)
	}
	if principal == nil {
		return nil, fmt.Errorf("%w: operation is not active", ErrForbidden)
	}
	return &HeteroOperationRouteScope{
		Capabilities: append([]kernel.HeteroOperationCapability(nil), r.Claims.Capabilities...),
		OperationID:  principal.OperationID,
		UserID:       principal.UserID,
		WorkspaceID:  principal.WorkspaceID,
	}, nil
}

// MCPDeviceGrant is the verified payload of an mcp-device-callback ticket.
type MCPDeviceGrant struct {
	APIName            string
	AssistantMessageID string
	DeviceID           string
	Identifier         string
	OperationID        string
	ToolCallID         string
	ToolMessageID      string
	UserID             string
	WorkspaceID        string
	Deadline           int64 // Unix milliseconds
}

// MCPDeviceGrantVerifier verifies mcp-device-callback JWTs.
type MCPDeviceGrantVerifier struct {
	Keys *JWKS
	Now  func() time.Time
}

func (v *MCPDeviceGrantVerifier) now() time.Time {
	if v.Now != nil {
		return v.Now()
	}
	return time.Now()
}

// Verify validates signature, issuer/audience, purpose, grant fields and
// deadline. This ticket is a process input, never a user login and never an
// ActorContext source (matching the Node baseline).
func (v *MCPDeviceGrantVerifier) Verify(_ context.Context, token string) (*MCPDeviceGrant, error) {
	if v.Keys == nil {
		return nil, fmt.Errorf("%w: MCP callback JWKS missing", ErrMisconfigured)
	}
	now := v.now()
	verified, err := v.Keys.VerifyRS256(token, JWTVerifyOptions{
		Now:        now,
		RequireExp: true,
		Issuer:     HeteroOperationIssuer,
		Audience:   MCPDeviceCallbackAudience,
	})
	if err != nil {
		return nil, err
	}
	claims := verified.Claims
	purpose, ok := claimString(claims, "purpose")
	if !ok || purpose != MCPDeviceCallbackPurpose {
		return nil, fmt.Errorf("%w: MCP device callback purpose mismatch", ErrInvalidCredential)
	}
	grantMap, ok := claimStringMap(claims["grant"])
	if !ok {
		return nil, fmt.Errorf("%w: MCP device callback grant missing", ErrInvalidCredential)
	}
	required := []string{
		"assistantMessageId", "apiName", "deviceId", "identifier",
		"operationId", "toolCallId", "userId", "workspaceId",
	}
	values := make(map[string]string, len(required)+1)
	for _, key := range required {
		value, ok := claimString(grantMap, key)
		if !ok || value == "" {
			return nil, fmt.Errorf("%w: MCP device callback grant missing %s", ErrInvalidCredential, key)
		}
		values[key] = value
	}
	subject, ok := claimString(claims, "sub")
	if !ok || subject != values["userId"] {
		return nil, fmt.Errorf("%w: MCP device callback subject mismatch", ErrInvalidCredential)
	}
	deadlineNumber, ok := claimNumeric(grantMap["deadline"])
	if !ok {
		return nil, fmt.Errorf("%w: MCP device callback grant deadline missing", ErrInvalidCredential)
	}
	deadline := int64(deadlineNumber)
	if float64(deadline) != deadlineNumber || deadline <= now.UnixMilli() {
		return nil, fmt.Errorf("%w: MCP device callback grant is expired", ErrExpired)
	}
	toolMessageID := ""
	if rawToolMessageID, exists := grantMap["toolMessageId"]; exists {
		str, ok := rawToolMessageID.(string)
		if !ok {
			return nil, fmt.Errorf("%w: MCP device callback toolMessageId must be a string", ErrInvalidCredential)
		}
		toolMessageID = str
	}
	return &MCPDeviceGrant{
		APIName:            values["apiName"],
		AssistantMessageID: values["assistantMessageId"],
		DeviceID:           values["deviceId"],
		Identifier:         values["identifier"],
		OperationID:        values["operationId"],
		ToolCallID:         values["toolCallId"],
		ToolMessageID:      toolMessageID,
		UserID:             values["userId"],
		WorkspaceID:        values["workspaceId"],
		Deadline:           deadline,
	}, nil
}

// MCPDeviceGrantIdentity is the caller-provided identity a grant must match.
type MCPDeviceGrantIdentity struct {
	APIName            string
	AssistantMessageID string
	DeviceID           string
	Identifier         string
	OperationID        string
	ToolCallID         string
	ToolMessageID      string
	WorkspaceID        string
	Deadline           int64
}

// ValidateIdentity mirrors resolveMcpProducerUser's grant checks.
func (g *MCPDeviceGrant) ValidateIdentity(identity MCPDeviceGrantIdentity) error {
	if g == nil {
		return fmt.Errorf("%w: MCP device grant missing", ErrInvalidCredential)
	}
	if identity.WorkspaceID == "" || identity.WorkspaceID != g.WorkspaceID {
		return fmt.Errorf("%w: MCP device grant workspace mismatch", ErrForbidden)
	}
	if identity.Deadline != 0 && identity.Deadline > g.Deadline {
		return fmt.Errorf("%w: MCP device grant deadline exceeds granted deadline", ErrForbidden)
	}
	if identity.APIName != g.APIName ||
		identity.AssistantMessageID != g.AssistantMessageID ||
		identity.DeviceID != g.DeviceID ||
		identity.Identifier != g.Identifier ||
		identity.OperationID != g.OperationID ||
		identity.ToolCallID != g.ToolCallID ||
		identity.ToolMessageID != g.ToolMessageID {
		return fmt.Errorf("%w: MCP device grant identity mismatch", ErrForbidden)
	}
	return nil
}

// ManagedDevicePrincipal is a verified managed-device token principal. It is
// device-only identity, not an alternative to OIDC user authentication.
type ManagedDevicePrincipal struct {
	DeviceID    string
	ExpiresAt   int64 // Unix milliseconds
	Sub         string
	WorkspaceID string
}

// ManagedDeviceVerifier validates managed-device RS256 JWTs.
type ManagedDeviceVerifier struct {
	Keys *JWKS
	Now  func() time.Time
}

// Verify checks signature/expiry and the managed-device claim shape.
func (v *ManagedDeviceVerifier) Verify(_ context.Context, token string) (*ManagedDevicePrincipal, error) {
	if v.Keys == nil {
		return nil, fmt.Errorf("%w: managed device JWKS missing", ErrMisconfigured)
	}
	now := v.now()
	verified, err := v.Keys.VerifyRS256(token, JWTVerifyOptions{
		Now:            now,
		RequireExp:     true,
		RequiredClaims: []string{"exp", "sub", "purpose", "device_id"},
	})
	if err != nil {
		return nil, err
	}
	claims := verified.Claims
	purpose, ok := claimString(claims, "purpose")
	if !ok || purpose != ManagedDeviceJWTPurpose {
		return nil, fmt.Errorf("%w: managed device purpose mismatch", ErrInvalidCredential)
	}
	exp, ok := claimInt64(claims, "exp")
	if !ok {
		return nil, fmt.Errorf("%w: managed device exp invalid", ErrInvalidCredential)
	}
	deviceID, ok := claimString(claims, "device_id")
	if !ok || strings.TrimSpace(deviceID) == "" || len(deviceID) > 64 {
		return nil, fmt.Errorf("%w: managed device id invalid", ErrInvalidCredential)
	}
	sub, ok := claimString(claims, "sub")
	if !ok || strings.TrimSpace(sub) == "" {
		return nil, fmt.Errorf("%w: managed device sub invalid", ErrInvalidCredential)
	}
	workspaceID := ""
	if rawWorkspace, exists := claims["workspace_id"]; exists {
		str, ok := rawWorkspace.(string)
		if !ok || str != sub {
			return nil, fmt.Errorf("%w: managed device workspace_id must equal sub", ErrInvalidCredential)
		}
		workspaceID = str
	}
	return &ManagedDevicePrincipal{
		DeviceID:    deviceID,
		ExpiresAt:   exp * 1000,
		Sub:         sub,
		WorkspaceID: workspaceID,
	}, nil
}

func (v *ManagedDeviceVerifier) now() time.Time {
	if v.Now != nil {
		return v.Now()
	}
	return time.Now()
}

var managedDeviceTicketPattern = regexp.MustCompile(`^[\w-]{43}$`)

// ManagedDeviceTicketIdentity identifies the ticket pool.
type ManagedDeviceTicketIdentity struct {
	DeviceID    string
	Sub         string
	WorkspaceID *string
}

// ManagedDeviceTicketGrant is the strict record stored for a ticket.
type ManagedDeviceTicketGrant struct {
	DeviceID    string  `json:"deviceId"`
	UserID      string  `json:"userId"`
	WorkspaceID *string `json:"workspaceId,omitempty"`
}

// ManagedDeviceTicketRecord is the strict Redis record shape.
type ManagedDeviceTicketRecord struct {
	ExpiresAt int64                    `json:"expiresAt"`
	Grant     ManagedDeviceTicketGrant `json:"grant"`
}

// TicketStore is the atomic GETDEL port used to consume one-time tickets.
type TicketStore interface {
	GetDel(ctx context.Context, key string) (string, bool, error)
}

// ManagedDeviceTicketKey mirrors the sha256(JSON.stringify([ticket, deviceId,
// sub, workspaceId])) Redis key derivation from managedDeviceTicket.ts.
func ManagedDeviceTicketKey(ticket string, identity ManagedDeviceTicketIdentity) string {
	var workspace any
	if identity.WorkspaceID != nil {
		workspace = *identity.WorkspaceID
	}
	payload, _ := json.Marshal([]any{ticket, identity.DeviceID, identity.Sub, workspace})
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:])
}

// ManagedDeviceTicketVerifier consumes and validates one-time device tickets.
type ManagedDeviceTicketVerifier struct {
	Store TicketStore
	Now   func() time.Time
}

func (v *ManagedDeviceTicketVerifier) now() time.Time {
	if v.Now != nil {
		return v.Now()
	}
	return time.Now()
}

// Verify consumes the ticket via GETDEL port exactly once, then validates the
// strict record and identity binding.
func (v *ManagedDeviceTicketVerifier) Verify(ctx context.Context, ticket string, identity ManagedDeviceTicketIdentity) (*ManagedDeviceTicketRecord, error) {
	if v.Store == nil {
		return nil, fmt.Errorf("%w: ticket store is not configured", ErrMisconfigured)
	}
	if !managedDeviceTicketPattern.MatchString(ticket) {
		return nil, fmt.Errorf("%w: managed device ticket format invalid", ErrInvalidCredential)
	}
	if identity.DeviceID == "" || identity.Sub == "" {
		return nil, fmt.Errorf("%w: managed device ticket identity invalid", ErrInvalidCredential)
	}
	key := ManagedDeviceTicketKey(ticket, identity)
	raw, found, err := v.Store.GetDel(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("%w: ticket store error: %v", ErrUnauthenticated, err)
	}
	if !found || raw == "" {
		return nil, fmt.Errorf("%w: managed device ticket not found", ErrInvalidCredential)
	}
	record, err := parseManagedDeviceTicketRecord(raw)
	if err != nil {
		return nil, err
	}
	nowMs := v.now().UnixMilli()
	if record.ExpiresAt <= nowMs {
		return nil, fmt.Errorf("%w: managed device ticket expired", ErrExpired)
	}
	if record.Grant.DeviceID != identity.DeviceID {
		return nil, fmt.Errorf("%w: managed device ticket device mismatch", ErrForbidden)
	}
	if !stringPointersEqual(record.Grant.WorkspaceID, identity.WorkspaceID) {
		return nil, fmt.Errorf("%w: managed device ticket workspace mismatch", ErrForbidden)
	}
	sub := record.Grant.UserID
	if record.Grant.WorkspaceID != nil {
		sub = *record.Grant.WorkspaceID
	}
	if sub != identity.Sub {
		return nil, fmt.Errorf("%w: managed device ticket subject mismatch", ErrForbidden)
	}
	return record, nil
}

func parseManagedDeviceTicketRecord(raw string) (*ManagedDeviceTicketRecord, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	var record ManagedDeviceTicketRecord
	if err := decoder.Decode(&record); err != nil {
		return nil, fmt.Errorf("%w: managed device ticket record invalid", ErrInvalidCredential)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return nil, fmt.Errorf("%w: managed device ticket record trailing data", ErrInvalidCredential)
	}
	if record.ExpiresAt <= 0 || record.Grant.DeviceID == "" || record.Grant.UserID == "" {
		return nil, fmt.Errorf("%w: managed device ticket record missing fields", ErrInvalidCredential)
	}
	if record.Grant.WorkspaceID != nil && strings.TrimSpace(*record.Grant.WorkspaceID) == "" {
		return nil, fmt.Errorf("%w: managed device ticket workspace empty", ErrInvalidCredential)
	}
	return &record, nil
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("unexpected trailing JSON value")
		}
		return err
	}
	return nil
}

func stringPointersEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// LLMRelayLeaseClaims are verified claims from an HMAC relay lease token.
type LLMRelayLeaseClaims struct {
	CallID string
	Exp    int64 // Unix milliseconds
	UserID string
}

// LLMRelayLeaseVerifier verifies HMAC-SHA256 LLM relay lease tokens.
type LLMRelayLeaseVerifier struct {
	// Secrets holds active first and optional fallback secret(s).
	Secrets []string
	Clock   func() time.Time
}

func (v *LLMRelayLeaseVerifier) now() time.Time {
	if v.Clock != nil {
		return v.Clock()
	}
	return time.Now()
}

func (v *LLMRelayLeaseVerifier) secrets() []string {
	seen := make(map[string]struct{}, len(v.Secrets))
	out := make([]string, 0, len(v.Secrets))
	for _, secret := range v.Secrets {
		if strings.TrimSpace(secret) == "" || secret == "" {
			continue
		}
		if _, dup := seen[secret]; dup {
			continue
		}
		seen[secret] = struct{}{}
		out = append(out, secret)
	}
	return out
}

func leaseSignature(body, secret string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("llm-relay-lease:" + body))
	return mac.Sum(nil)
}

// Verify validates an LLM relay lease token for expectedCallID. The token is
// base64url(JSON claims) + "." + base64url(HMAC-SHA256) over
// "llm-relay-lease:"+body, using active/fallback KEY_VAULTS_SECRET values.
func (v *LLMRelayLeaseVerifier) Verify(token, expectedCallID string) (*LLMRelayLeaseClaims, error) {
	secrets := v.secrets()
	if len(secrets) == 0 {
		return nil, fmt.Errorf("%w: relay lease secrets missing", ErrMisconfigured)
	}
	if token == "" {
		return nil, fmt.Errorf("%w: relay lease missing", ErrUnauthenticated)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, fmt.Errorf("%w: malformed relay lease", ErrInvalidCredential)
	}
	body, signature := parts[0], parts[1]
	actual, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil {
		return nil, fmt.Errorf("%w: malformed relay lease signature", ErrInvalidCredential)
	}
	authentic := false
	for _, secret := range secrets {
		expected := leaseSignature(body, secret)
		if len(expected) == len(actual) && subtle.ConstantTimeCompare(expected, actual) == 1 {
			authentic = true
			break
		}
	}
	if !authentic {
		return nil, fmt.Errorf("%w: relay lease signature invalid", ErrInvalidCredential)
	}
	payload, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return nil, fmt.Errorf("%w: malformed relay lease payload", ErrInvalidCredential)
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	var raw map[string]any
	if err := decoder.Decode(&raw); err != nil {
		return nil, fmt.Errorf("%w: malformed relay lease JSON", ErrInvalidCredential)
	}
	callID, ok := claimString(raw, "callId")
	if !ok || callID != expectedCallID {
		return nil, fmt.Errorf("%w: relay lease call id mismatch", ErrInvalidCredential)
	}
	userID, ok := claimString(raw, "userId")
	if !ok {
		return nil, fmt.Errorf("%w: relay lease user id missing", ErrInvalidCredential)
	}
	exp, ok := claimNumeric(raw["exp"])
	if !ok {
		return nil, fmt.Errorf("%w: relay lease exp missing", ErrInvalidCredential)
	}
	expMs := int64(exp)
	if float64(expMs) != exp || expMs < v.now().UnixMilli() {
		return nil, fmt.Errorf("%w: relay lease expired", ErrExpired)
	}
	return &LLMRelayLeaseClaims{CallID: callID, Exp: expMs, UserID: userID}, nil
}

// AuthorizeOwner enforces the relay handler owner check (claims.userId must
// equal the call owner).
func (c *LLMRelayLeaseClaims) AuthorizeOwner(ownerUserID string) error {
	if c == nil || c.UserID != ownerUserID {
		return fmt.Errorf("%w: relay lease owner mismatch", ErrForbidden)
	}
	return nil
}

// ChatAuthDecrypter decrypts the KeyVaults-encrypted X-lobe-chat-auth payload.
type ChatAuthDecrypter interface {
	DecryptChatAuth(ctx context.Context, ciphertext string) (userID string, err error)
}

// InternalCallVerifier validates lambda → async internal calls.
type InternalCallVerifier struct {
	Keys     *JWKS
	ChatAuth ChatAuthDecrypter
	Users    ActiveUserChecker
	Clock    func() time.Time
}

// InternalCallResult is the typed server-to-server call identity.
type InternalCallResult struct {
	Actor  *kernel.ActorContext
	UserID string
}

// Verify checks the internal JWT purpose and decrypts/validates the user id.
func (v *InternalCallVerifier) Verify(ctx context.Context, req Request, edge EdgeInfo) (*InternalCallResult, error) {
	if v.Keys == nil || v.ChatAuth == nil || v.Users == nil {
		return nil, fmt.Errorf("%w: internal call verifier ports missing", ErrMisconfigured)
	}
	token := req.HeaderValue(HeaderAuthorization)
	if token == "" {
		return nil, fmt.Errorf("%w: authorization token missing", ErrUnauthenticated)
	}
	opts := JWTVerifyOptions{RequireExp: true}
	if v.Clock != nil {
		opts.Now = v.Clock()
	}
	verified, err := v.Keys.VerifyRS256(token, opts)
	if err != nil {
		return nil, err
	}
	purpose, ok := claimString(verified.Claims, "purpose")
	if !ok || purpose != InternalCallJWTPurpose {
		return nil, fmt.Errorf("%w: internal call purpose mismatch", ErrInvalidCredential)
	}
	ciphertext := req.HeaderValue(HeaderLobeChatAuth)
	if ciphertext == "" {
		return nil, fmt.Errorf("%w: %s header missing", ErrUnauthenticated, HeaderLobeChatAuth)
	}
	userID, err := v.ChatAuth.DecryptChatAuth(ctx, ciphertext)
	if err != nil {
		return nil, fmt.Errorf("%w: decrypt chat auth failed: %v", ErrInvalidCredential, err)
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, fmt.Errorf("%w: chat auth user id missing", ErrInvalidCredential)
	}
	active, err := v.Users.IsUserActive(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("%w: user status lookup failed: %v", ErrUnauthenticated, err)
	}
	if !active {
		return nil, fmt.Errorf("%w: internal call user is invalid", ErrUnauthenticated)
	}
	principal, err := kernel.NewInternalPrincipal(userID, "")
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCredential, err)
	}
	actor, err := NewActor(principal, edge)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCredential, err)
	}
	return &InternalCallResult{Actor: actor, UserID: userID}, nil
}
