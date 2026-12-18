package manageddeviceticket

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// TTL matches TTL_MS = 60_000 in apps/server/src/services/redis/managedDeviceTicket.ts.
const TTL = 60 * time.Second

var ticketPattern = regexp.MustCompile(`^[\w-]{43}$`)

// DeviceIdentity mirrors Pick<ManagedDevicePrincipal, 'deviceId' | 'sub' | 'workspaceId'>.
type DeviceIdentity struct {
	DeviceID    string
	Sub         string
	WorkspaceID *string
}

// Scope describes the device pool extracted from a validated grant.
type Scope struct {
	DeviceID    string
	UserID      string
	WorkspaceID *string
}

// TicketRecord is the JSON wire envelope stored in Redis.
type TicketRecord[T any] struct {
	ExpiresAt int64 `json:"expiresAt"`
	Grant     T     `json:"grant"`
}

// Consumed wraps a redeemed grant and its expiration timestamp.
type Consumed[T any] struct {
	Grant     T
	ExpiresAt int64
}

// Store implements the shared one-use managed device ticket protocol
// (apps/server/src/services/redis/managedDeviceTicket.ts).
type Store[T any] struct {
	mgr      *platformredis.Manager
	keyFn    func(digest string) string
	validate func(T) bool
	scopeOf  func(T) Scope
}

// New creates a managed device ticket Store.
func New[T any](
	mgr *platformredis.Manager,
	keyFn func(digest string) string,
	validate func(T) bool,
	scopeOf func(T) Scope,
) *Store[T] {
	return &Store[T]{
		mgr:      mgr,
		keyFn:    keyFn,
		validate: validate,
		scopeOf:  scopeOf,
	}
}

// Digest computes sha256(JSON.stringify([ticket, deviceId, sub, workspaceId]))
// matching managedDeviceTicket.ts:35-40 byte-for-byte (undefined workspaceId -> JSON null).
func Digest(ticket string, id DeviceIdentity) string {
	var ws any
	if id.WorkspaceID != nil {
		ws = *id.WorkspaceID
	}
	payload, _ := json.Marshal([]any{ticket, id.DeviceID, id.Sub, ws})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

// IsValidID matches Zod `z.string().min(1).refine((v) => v === v.trim())`.
func IsValidID(v string) bool {
	return v != "" && v == strings.TrimSpace(v)
}

// IsValidDeviceID matches Zod `z.string().min(1).max(64)`.
func IsValidDeviceID(v string) bool {
	return len(v) >= 1 && len(v) <= 64
}

// Issue validates grant, generates a 32-byte base64url ticket, and stores it atomically
// with SET NX PX 60000. Returns ("", false, nil) on validation failure, unavailable Redis,
// or NX collision; returns an error only if Redis SET fails.
func (s *Store[T]) Issue(ctx context.Context, grant T) (string, bool, error) {
	if !s.validate(grant) {
		return "", false, nil
	}

	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentRun)
	if client == nil {
		return "", false, nil
	}

	var rawBytes [32]byte
	if _, err := rand.Read(rawBytes[:]); err != nil {
		return "", false, err
	}
	ticket := base64.RawURLEncoding.EncodeToString(rawBytes[:])

	sc := s.scopeOf(grant)
	sub := sc.UserID
	if sc.WorkspaceID != nil {
		sub = *sc.WorkspaceID
	}
	key := s.keyFn(Digest(ticket, DeviceIdentity{
		DeviceID:    sc.DeviceID,
		Sub:         sub,
		WorkspaceID: sc.WorkspaceID,
	}))

	rec := TicketRecord[T]{
		ExpiresAt: s.mgr.Clock().Now().UnixMilli() + TTL.Milliseconds(),
		Grant:     grant,
	}
	encoded, err := json.Marshal(rec)
	if err != nil {
		return "", false, err
	}

	ok, err := client.SetNX(ctx, key, string(encoded), TTL)
	if err != nil {
		return "", false, err
	}
	if !ok {
		return "", false, nil
	}
	return ticket, true, nil
}

// Consume atomically redeems ticket via GETDEL, enforces strict JSON decoding (rejecting
// unknown fields), checks expiration, and verifies deviceId/workspaceId/sub binding.
// Returns (zero, false, nil) when ticket is invalid, missing, expired, malformed, or mismatched.
func (s *Store[T]) Consume(ctx context.Context, ticket string, principal DeviceIdentity) (Consumed[T], bool, error) {
	var zero Consumed[T]
	if !ticketPattern.MatchString(ticket) {
		return zero, false, nil
	}

	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentRun)
	if client == nil {
		return zero, false, nil
	}

	key := s.keyFn(Digest(ticket, principal))
	raw, exists, err := client.GetDel(ctx, key)
	if err != nil {
		return zero, false, err
	}
	if !exists || raw == "" {
		return zero, false, nil
	}

	var rec TicketRecord[T]
	if !strictUnmarshal([]byte(raw), &rec) {
		return zero, false, nil
	}
	if rec.ExpiresAt <= 0 || rec.ExpiresAt <= s.mgr.Clock().Now().UnixMilli() {
		return zero, false, nil
	}
	if !s.validate(rec.Grant) {
		return zero, false, nil
	}

	sc := s.scopeOf(rec.Grant)
	expectedSub := sc.UserID
	if sc.WorkspaceID != nil {
		expectedSub = *sc.WorkspaceID
	}
	if sc.DeviceID != principal.DeviceID ||
		!equalStringPtr(sc.WorkspaceID, principal.WorkspaceID) ||
		expectedSub != principal.Sub {
		return zero, false, nil
	}

	return Consumed[T]{
		Grant:     rec.Grant,
		ExpiresAt: rec.ExpiresAt,
	}, true, nil
}

func strictUnmarshal(data []byte, dst any) bool {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return false
	}
	return true
}

func equalStringPtr(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
