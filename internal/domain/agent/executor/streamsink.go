package executor

import (
	"context"
	"errors"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentstream"
)

// RedisStreamSink implements runtime.StreamSink by writing StreamEnvelope
// frames into Redis Streams through the agentstream domain store.
type RedisStreamSink struct {
	Store *agentstream.Store
	Clock func() time.Time
}

// NewRedisStreamSink constructs a StreamSink over a real Redis Streams store.
func NewRedisStreamSink(store *agentstream.Store, clock func() time.Time) *RedisStreamSink {
	if clock == nil {
		clock = time.Now
	}
	return &RedisStreamSink{Store: store, Clock: clock}
}

// PublishEvent writes one domain/step event as a StreamEnvelope frame.
func (s *RedisStreamSink) PublishEvent(ctx context.Context, event runtime.StreamEvent) error {
	if s == nil || s.Store == nil {
		return errors.New("executor: stream store is not configured")
	}
	streamID := event.OperationID
	if streamID == "" {
		return errors.New("executor: stream operationId is required")
	}
	payload := agentstream.Event{
		StreamID:    streamID,
		OperationID: event.OperationID,
		StepIndex:   event.StepIndex,
		Type:        event.Type,
		Data:        event.Data,
		EmittedAt:   s.now(),
	}
	if detail := errorDetailFromEvent(event); detail != nil {
		payload.Error = detail
	}
	_, err := s.Store.Append(ctx, payload)
	return err
}

// PublishChunk writes one incremental model stream chunk.
func (s *RedisStreamSink) PublishChunk(ctx context.Context, chunk runtime.StreamChunk) error {
	if s == nil || s.Store == nil {
		return errors.New("executor: stream store is not configured")
	}
	if chunk.OperationID == "" {
		return errors.New("executor: stream chunk operationId is required")
	}
	data := map[string]any{
		"operationId": chunk.OperationID,
		"stepIndex":   chunk.StepIndex,
	}
	if chunk.Text != "" {
		data["text"] = chunk.Text
	}
	if chunk.Reasoning != "" {
		data["reasoning"] = chunk.Reasoning
	}
	if chunk.ToolCallID != "" {
		data["toolCallId"] = chunk.ToolCallID
	}
	if len(chunk.Metadata) > 0 {
		data["metadata"] = chunk.Metadata
	}
	_, err := s.Store.Append(ctx, agentstream.Event{
		StreamID:    chunk.OperationID,
		OperationID: chunk.OperationID,
		StepIndex:   chunk.StepIndex,
		Type:        "stream_chunk",
		Data:        data,
		EmittedAt:   s.now(),
	})
	return err
}

func (s *RedisStreamSink) now() time.Time {
	if s.Clock != nil {
		return s.Clock().UTC()
	}
	return time.Now().UTC()
}

func errorDetailFromEvent(event runtime.StreamEvent) *agentstream.ErrorDetail {
	if event.Type != string(runtime.EventError) {
		return nil
	}
	switch typed := event.Data.(type) {
	case runtime.ErrorEvent:
		return &agentstream.ErrorDetail{Code: typed.Code, Message: typed.Message}
	case *runtime.ErrorEvent:
		if typed != nil {
			return &agentstream.ErrorDetail{Code: typed.Code, Message: typed.Message}
		}
	case map[string]any:
		code, _ := typed["code"].(string)
		message, _ := typed["message"].(string)
		return &agentstream.ErrorDetail{Code: code, Message: message}
	}
	return nil
}
