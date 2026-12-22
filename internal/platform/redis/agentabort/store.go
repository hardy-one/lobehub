// Package agentabort implements the Redis Pub/Sub abort channel:
// `abort:<operationId>`. AbortOperation publishes a cancel signal and the
// worker holding the operation step subscribes to cancel upstream LLM/tool
// calls immediately.
package agentabort

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// ErrUnavailable is returned when Redis is unavailable.
var ErrUnavailable = errors.New("redis unavailable for abort channel")

// Signal is the abort broadcast payload.
type Signal struct {
	OperationID string         `json:"operationId"`
	Reason      string         `json:"reason,omitempty"`
	CanResume   *bool          `json:"canResume,omitempty"`
	RequestedAt time.Time      `json:"requestedAt"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

// ChannelName returns the logical channel `abort:<operationId>`.
func ChannelName(operationID string) string { return "abort:" + operationID }

// Store publishes and subscribes to abort signals.
type Store struct {
	mgr *platformredis.Manager
}

// New creates an agentabort Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

func (s *Store) client(ctx context.Context) *platformredis.ScopedClient {
	if s == nil || s.mgr == nil {
		return nil
	}
	return s.mgr.AgentRuntimeClient(ctx)
}

func (s *Store) channel(operationID string) string {
	channel := ChannelName(operationID)
	// AgentRuntimeClient is unprefixed in production and prefixed in tests;
	// applying the client prefix keeps isolated tests from leaking channels.
	if client := s.client(context.Background()); client != nil {
		return client.Prefix() + channel
	}
	return channel
}

// SubscribeChannel exposes the physical channel name (including the configured
// AgentRuntimePrefix in tests).
func (s *Store) SubscribeChannel(operationID string) string {
	return s.channel(operationID)
}

// Publish broadcasts an abort signal for one operation.
func (s *Store) Publish(ctx context.Context, signal Signal) (int64, error) {
	client := s.client(ctx)
	if client == nil {
		return 0, ErrUnavailable
	}
	if signal.OperationID == "" {
		return 0, errors.New("agentabort: operationId is required")
	}
	payload, err := json.Marshal(signal)
	if err != nil {
		return 0, err
	}
	return client.Publish(ctx, s.channel(signal.OperationID), payload)
}

// Subscription is an active abort listener.
type Subscription struct {
	pubsub *platformredis.PubSub
	mgr    *platformredis.Manager
}

// Subscribe listens on `abort:<operationId>`.
func (s *Store) Subscribe(ctx context.Context, operationID string) (*Subscription, error) {
	client := s.client(ctx)
	if client == nil {
		return nil, ErrUnavailable
	}
	pubsub, err := client.Subscribe(ctx, s.channel(operationID))
	if err != nil {
		return nil, err
	}
	return &Subscription{pubsub: pubsub, mgr: s.mgr}, nil
}

// Wait blocks until one abort signal arrives or ctx is canceled.
func (sub *Subscription) Wait(ctx context.Context) (Signal, error) {
	if sub == nil || sub.pubsub == nil {
		return Signal{}, errors.New("agentabort: nil subscription")
	}
	for {
		msg, err := sub.pubsub.Receive(ctx)
		if err != nil {
			return Signal{}, err
		}
		var signal Signal
		if unmarshalErr := json.Unmarshal(msg.Payload, &signal); unmarshalErr != nil {
			continue
		}
		return signal, nil
	}
}

// Close releases the Pub/Sub connection.
func (sub *Subscription) Close() error {
	if sub == nil || sub.pubsub == nil {
		return nil
	}
	return sub.pubsub.Close()
}
