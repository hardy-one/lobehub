package eventbus

import (
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	commonv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/common/v1"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/eventstream"
)

var envelopeJSON = protojson.MarshalOptions{
	UseProtoNames: true,
}

// EncodeEvent serializes one domain event into the shared StreamEnvelope wire
// shape. Field names use the protobuf snake_case names for stable clients.
func EncodeEvent(event eventstream.Event) ([]byte, error) {
	return envelopeJSON.Marshal(&commonv1.StreamEnvelope{
		StreamId:  event.StreamID,
		SeqId:     event.SeqID,
		EmittedAt: timestamppb.New(event.EmittedAt),
		Payload: &commonv1.StreamEnvelope_Event{
			Event: &commonv1.StreamEvent{
				Type:        event.Type,
				PayloadJson: string(event.Payload),
			},
		},
	})
}

// EncodeHeartbeat serializes a heartbeat envelope carrying the last sequence
// the subscription has delivered.
func EncodeHeartbeat(streamID string, lastSeqID uint64, at time.Time) ([]byte, error) {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return envelopeJSON.Marshal(&commonv1.StreamEnvelope{
		StreamId:  streamID,
		SeqId:     lastSeqID,
		EmittedAt: timestamppb.New(at),
		Payload: &commonv1.StreamEnvelope_Heartbeat{
			Heartbeat: &commonv1.StreamHeartbeat{LastSeqId: lastSeqID},
		},
	})
}

// EncodeError serializes a terminal stream error.
func EncodeError(streamID string, lastSeqID uint64, code, message string) ([]byte, error) {
	return envelopeJSON.Marshal(&commonv1.StreamEnvelope{
		StreamId:  streamID,
		SeqId:     lastSeqID,
		EmittedAt: timestamppb.Now(),
		Payload: &commonv1.StreamEnvelope_Error{
			Error: &commonv1.ErrorDetail{Code: code, Message: message},
		},
	})
}
