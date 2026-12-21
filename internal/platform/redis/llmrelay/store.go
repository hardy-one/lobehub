// Package llmrelay stores the Redis state for local-model LLM relay attempts.
package llmrelay

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

const (
	LeaseHeader       = "x-llm-relay-lease"
	MaxBatchBytes     = 256 * 1024
	MaxCallBytes      = 16 * 1024 * 1024
	StreamMaxLen      = 5000
	KeyGrace          = 60 * time.Second
	DefaultCallTTL    = 9 * time.Minute
	defaultStreamName = "llm_relay"
)

var (
	ErrClosed    = errors.New("llmrelay: call is closed")
	ErrClaimed   = errors.New("llmrelay: call claimed by another client")
	ErrTooLarge  = errors.New("llmrelay: call output too large")
	ErrForbidden = errors.New("llmrelay: call owner mismatch")
	ErrAvailable = errors.New("llmrelay: redis is unavailable")
)

// Ack is the accepted batch acknowledgement returned to a device.
type Ack struct {
	AckSeq int64 `json:"ackSeq"`
	Cancel bool  `json:"cancel,omitempty"`
}

// Store owns the baseline-compatible llm_relay:* key layout. The stream keeps
// only validated batch references; large payloads live under their own keys.
type Store struct {
	mgr *platformredis.Manager
}

// NewStore constructs a relay store over the manager's AgentRuntime Redis
// client, matching the Node baseline keyspace.
func NewStore(mgr *platformredis.Manager) (*Store, error) {
	if mgr == nil {
		return nil, errors.New("llmrelay: redis manager is required")
	}
	return &Store{mgr: mgr}, nil
}

func (s *Store) client(ctx context.Context) (*platformredis.ScopedClient, error) {
	client := s.mgr.AgentRuntimeClient(ctx)
	if client == nil {
		return nil, ErrAvailable
	}
	return client, nil
}

func key(kind, callID string) string {
	return defaultStreamName + ":" + kind + ":" + callID
}

func validateCallID(callID string) error {
	if strings.TrimSpace(callID) == "" || len(callID) > 512 {
		return errors.New("llmrelay: invalid call id")
	}
	return nil
}

// PrepareCall writes the open marker and request payload with one TTL. The
// gateway exposes this for integration wiring and tests; lobe-core may write
// the same keys directly.
func (s *Store) PrepareCall(
	ctx context.Context,
	callID, userID string,
	payload []byte,
	ttl time.Duration,
) error {
	if err := validateCallID(callID); err != nil {
		return err
	}
	if strings.TrimSpace(userID) == "" {
		return errors.New("llmrelay: user id is required")
	}
	if ttl <= 0 {
		ttl = DefaultCallTTL
	}
	client, err := s.client(ctx)
	if err != nil {
		return err
	}
	if err := client.Set(ctx, key("open", callID), userID, ttl); err != nil {
		return fmt.Errorf("llmrelay: store open marker: %w", err)
	}
	if err := client.Set(ctx, key("payload", callID), payload, ttl); err != nil {
		return fmt.Errorf("llmrelay: store payload: %w", err)
	}
	return nil
}

// LoadPayload returns the stored request payload and the owning user id.
func (s *Store) LoadPayload(ctx context.Context, callID string) ([]byte, string, error) {
	if err := validateCallID(callID); err != nil {
		return nil, "", err
	}
	client, err := s.client(ctx)
	if err != nil {
		return nil, "", err
	}
	owner, open, err := client.Get(ctx, key("open", callID))
	if err != nil {
		return nil, "", err
	}
	if !open || owner == "" {
		return nil, "", ErrClosed
	}
	payload, found, err := client.Get(ctx, key("payload", callID))
	if err != nil {
		return nil, "", err
	}
	if !found {
		return nil, "", ErrClosed
	}
	return []byte(payload), owner, nil
}

// Append stores one ordered batch after claiming the call for clientID. The
// first uploader wins via SET NX; oversized total output is rejected.
func (s *Store) Append(
	ctx context.Context,
	callID, clientID string,
	seq int64,
	body []byte,
) (Ack, error) {
	if err := validateCallID(callID); err != nil {
		return Ack{}, err
	}
	if strings.TrimSpace(clientID) == "" || seq <= 0 {
		return Ack{}, errors.New("llmrelay: client id and positive seq are required")
	}
	client, err := s.client(ctx)
	if err != nil {
		return Ack{}, err
	}
	openTTL, err := client.PTTL(ctx, key("open", callID))
	if err != nil {
		return Ack{}, err
	}
	if openTTL <= 0 {
		return Ack{}, ErrClosed
	}
	ttl := openTTL + KeyGrace

	claimed, err := client.SetNX(ctx, key("lease", callID), clientID, ttl)
	if err != nil {
		return Ack{}, err
	}
	_ = claimed
	holder, found, err := client.Get(ctx, key("lease", callID))
	if err != nil {
		return Ack{}, err
	}
	if !found || holder != clientID {
		return Ack{}, ErrClaimed
	}

	total, err := client.Incr(ctx, key("bytes", callID))
	if err != nil {
		return Ack{}, err
	}
	if _, err := client.Expire(ctx, key("bytes", callID), ttl); err != nil {
		return Ack{}, err
	}
	if total > MaxCallBytes {
		return Ack{}, ErrTooLarge
	}

	cancelValue, cancelled, err := client.Get(ctx, key("cancel", callID))
	if err != nil {
		return Ack{}, err
	}

	if _, err := client.XAdd(ctx, key("stream", callID), "", map[string]any{
		"seq":  strconv.FormatInt(seq, 10),
		"body": string(body),
	}, StreamMaxLen); err != nil {
		return Ack{}, err
	}
	if _, err := client.Expire(ctx, key("stream", callID), ttl); err != nil {
		return Ack{}, err
	}
	return Ack{
		AckSeq: seq,
		Cancel: cancelled && cancelValue != "",
	}, nil
}
