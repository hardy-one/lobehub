package messengerlink

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

const (
	// DefaultTTL mirrors LOBE_LINK_TOKEN_TTL_SECONDS default 1800.
	DefaultTTL = 30 * time.Minute
	// ConsumedMarkerTTL keeps the post-consume marker for 24h.
	ConsumedMarkerTTL = 24 * time.Hour

	tokenKeyPrefix         = "messenger:link-token:"
	reuseKeyPrefix         = "messenger:link-token-reuse:"
	consumedTokenKeyPrefix = "messenger:link-token-consumed:"
)

var (
	// ErrUnavailable is returned when Redis is disabled or unreachable for issuance.
	ErrUnavailable = errors.New("messenger link token redis is unavailable")
)

// Payload is the one-shot messenger link token payload (baseline LinkTokenPayload).
type Payload struct {
	CreatedAt        int64  `json:"createdAt"`
	Platform         string `json:"platform"`
	PlatformUserID   string `json:"platformUserId"`
	PlatformUsername string `json:"platformUsername,omitempty"`
	TenantID         string `json:"tenantId,omitempty"`
	TenantName       string `json:"tenantName,omitempty"`
}

// IssueInput is the input to Issue (baseline Omit<LinkTokenPayload, 'createdAt'>).
type IssueInput struct {
	Platform         string
	PlatformUserID   string
	PlatformUsername string
	TenantID         string
	TenantName       string
}

// ConsumedMarker is stored when a token is consumed (baseline ConsumedLinkTokenMarker).
type ConsumedMarker struct {
	ConsumedAt int64  `json:"consumedAt"`
	Platform   string `json:"platform"`
	TenantID   string `json:"tenantId,omitempty"`
}

// Store implements the AgentRuntime messenger link token Redis flow.
type Store struct {
	mgr *platformredis.Manager
	ttl time.Duration
	now func() time.Time
}

// Option customizes a Store.
type Option func(*Store)

// WithTTL overrides the token TTL. Non-positive values keep DefaultTTL.
func WithTTL(ttl time.Duration) Option {
	return func(s *Store) {
		if ttl > 0 {
			s.ttl = ttl
		}
	}
}

// WithClock overrides the clock used for createdAt/consumedAt timestamps.
func WithClock(now func() time.Time) Option {
	return func(s *Store) {
		if now != nil {
			s.now = now
		}
	}
}

// New creates a messenger link token store over mgr.
func New(mgr *platformredis.Manager, opts ...Option) *Store {
	s := &Store{mgr: mgr, ttl: DefaultTTL}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// TokenKey builds `messenger:link-token:{token}`.
func TokenKey(token string) string { return tokenKeyPrefix + token }

// ReuseKey builds `messenger:link-token-reuse:{platform}:{platformUserId}`.
func ReuseKey(platform, platformUserID string) string {
	return reuseKeyPrefix + platform + ":" + platformUserID
}

// ConsumedKey builds `messenger:link-token-consumed:{token}`.
func ConsumedKey(token string) string { return consumedTokenKeyPrefix + token }

func (s *Store) client(ctx context.Context) *platformredis.ScopedClient {
	if s == nil || s.mgr == nil {
		return nil
	}
	return s.mgr.AgentRuntimeClient(ctx)
}

func (s *Store) ttlDuration() time.Duration {
	if s == nil || s.ttl <= 0 {
		return DefaultTTL
	}
	return s.ttl
}

func (s *Store) nowTime() time.Time {
	if s != nil && s.now != nil {
		return s.now()
	}
	if s != nil && s.mgr != nil && s.mgr.Clock() != nil {
		return s.mgr.Clock().Now()
	}
	return time.Now()
}

func newToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return strings.ToLower(hex.EncodeToString(raw[:])), nil
}

// Issue creates or reuses a token for (platform, platformUserId), mirroring
// issueLinkToken: a live token is returned again rather than minting a new one.
func (s *Store) Issue(ctx context.Context, input IssueInput) (string, *Payload, error) {
	client := s.client(ctx)
	if client == nil {
		return "", nil, ErrUnavailable
	}
	ttl := s.ttlDuration()
	reuseKey := ReuseKey(input.Platform, input.PlatformUserID)
	if existing, ok, err := client.Get(ctx, reuseKey); err == nil && ok && existing != "" {
		if raw, live, getErr := client.Get(ctx, TokenKey(existing)); getErr == nil && live && raw != "" {
			if payload, decodeErr := decodePayload(raw); decodeErr == nil {
				return existing, payload, nil
			}
		}
	}
	token, err := newToken()
	if err != nil {
		return "", nil, err
	}
	payload := &Payload{
		CreatedAt:        s.nowTime().UnixMilli(),
		Platform:         input.Platform,
		PlatformUserID:   input.PlatformUserID,
		PlatformUsername: input.PlatformUsername,
		TenantID:         input.TenantID,
		TenantName:       input.TenantName,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", nil, err
	}
	if err := client.Set(ctx, TokenKey(token), string(encoded), ttl); err != nil {
		return "", nil, err
	}
	if err := client.Set(ctx, reuseKey, token, ttl); err != nil {
		return "", nil, err
	}
	return token, payload, nil
}

// Peek returns the payload for a live token, or (nil, nil) when missing/expired/malformed.
func (s *Store) Peek(ctx context.Context, token string) (*Payload, error) {
	client := s.client(ctx)
	if client == nil {
		return nil, nil
	}
	raw, ok, err := client.Get(ctx, TokenKey(token))
	if err != nil || !ok || raw == "" {
		return nil, err
	}
	payload, decodeErr := decodePayload(raw)
	if decodeErr != nil {
		return nil, nil
	}
	return payload, nil
}

// Consume atomically removes a live token, clears its reuse pointer and writes
// a consumed marker. Missing/expired/malformed tokens return (nil, nil).
func (s *Store) Consume(ctx context.Context, token string) (*Payload, error) {
	client := s.client(ctx)
	if client == nil {
		return nil, nil
	}
	raw, ok, err := client.GetDel(ctx, TokenKey(token))
	if err != nil || !ok || raw == "" {
		return nil, nil
	}
	payload, decodeErr := decodePayload(raw)
	if decodeErr != nil {
		return nil, nil
	}
	_, _ = client.Del(ctx, ReuseKey(payload.Platform, payload.PlatformUserID))
	marker := ConsumedMarker{
		ConsumedAt: s.nowTime().UnixMilli(),
		Platform:   payload.Platform,
		TenantID:   payload.TenantID,
	}
	encoded, err := json.Marshal(marker)
	if err != nil {
		return nil, err
	}
	if err := client.Set(ctx, ConsumedKey(token), string(encoded), ConsumedMarkerTTL); err != nil {
		return nil, err
	}
	return payload, nil
}

// PeekConsumed returns the consumed marker for a token, or (nil, nil).
func (s *Store) PeekConsumed(ctx context.Context, token string) (*ConsumedMarker, error) {
	client := s.client(ctx)
	if client == nil {
		return nil, nil
	}
	raw, ok, err := client.Get(ctx, ConsumedKey(token))
	if err != nil || !ok || raw == "" {
		return nil, err
	}
	var marker ConsumedMarker
	if err := json.Unmarshal([]byte(raw), &marker); err != nil {
		return nil, nil
	}
	return &marker, nil
}

func decodePayload(raw string) (*Payload, error) {
	var payload Payload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil, err
	}
	if payload.Platform == "" || payload.PlatformUserID == "" {
		return nil, errors.New("invalid messenger link token payload")
	}
	return &payload, nil
}
