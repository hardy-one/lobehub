package api

import (
	"math"
	"strconv"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
)

func mapFeedbackSignal(value modelv1.FeedbackSignal) (tracing.FeedbackSignal, error) {
	switch value {
	case modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE:
		return tracing.FeedbackSignalPositive, nil
	case modelv1.FeedbackSignal_FEEDBACK_SIGNAL_NEGATIVE:
		return tracing.FeedbackSignalNegative, nil
	case modelv1.FeedbackSignal_FEEDBACK_SIGNAL_NEUTRAL:
		return tracing.FeedbackSignalNeutral, nil
	case modelv1.FeedbackSignal_FEEDBACK_SIGNAL_UNSPECIFIED:
		return "", invalidArgument("signal is required")
	default:
		return "", invalidArgument("signal must be one of positive, negative, neutral")
	}
}

// mapFeedbackScore converts the proto double into the decimal string expected
// by the tracing service (which feeds PostgreSQL numeric(3,2) without a float
// intermediate). It validates the baseline [-1, 1] range and rejects NaN/Inf.
func mapFeedbackScore(score *float64) (*string, error) {
	if score == nil {
		return nil, nil
	}
	value := *score
	if math.IsNaN(value) || math.IsInf(value, 0) || value < -1 || value > 1 {
		return nil, invalidArgument("score must be a decimal number between -1 and 1")
	}
	formatted := strconv.FormatFloat(value, 'f', -1, 64)
	return &formatted, nil
}

// mapTracingRecord converts an app-layer tracing record into its proto
// representation, preserving optional/nil presence for nullable columns and
// Struct/Timestamp fields. A non-nil but empty map maps to a present empty
// Struct (`{}`); a nil map leaves the field unset.
func mapTracingRecord(record tracing.Record) (*modelv1.LlmGenerationTracing, error) {
	feedbackData, err := mapJSONStruct(record.FeedbackData)
	if err != nil {
		return nil, err
	}
	metadata, err := mapJSONStruct(record.Metadata)
	if err != nil {
		return nil, err
	}
	message := &modelv1.LlmGenerationTracing{
		Id:               record.ID,
		Scenario:         record.Scenario,
		PromptVersion:    record.PromptVersion,
		PromptHash:       record.PromptHash,
		SchemaName:       copyString(record.SchemaName),
		UserId:           record.UserID,
		AgentId:          copyString(record.AgentID),
		TopicId:          copyString(record.TopicID),
		Trigger:          copyString(record.Trigger),
		ParentTracingId:  copyString(record.ParentTracingID),
		Provider:         copyString(record.Provider),
		Model:            copyString(record.Model),
		Success:          record.Success,
		ErrorCode:        copyString(record.ErrorCode),
		ErrorDetail:      copyString(record.ErrorDetail),
		ValidationFailed: record.ValidationFailed,
		InputHash:        copyString(record.InputHash),
		InputHint:        copyString(record.InputHint),
		LatencyMs:        copyInt32(record.LatencyMs),
		InputTokens:      copyInt32(record.InputTokens),
		OutputTokens:     copyInt32(record.OutputTokens),
		CostUsd:          copyString(record.CostUSD),
		StorageKey:       copyString(record.StorageKey),
		FeedbackSignal:   copyString(record.FeedbackSignal),
		FeedbackScore:    copyString(record.FeedbackScore),
		FeedbackSource:   copyString(record.FeedbackSource),
		FeedbackData:     feedbackData,
		TraceId:          copyString(record.TraceID),
		SpanId:           copyString(record.SpanID),
		Metadata:         metadata,
		CreatedAt:        timestamppb.New(record.CreatedAt),
		WorkspaceId:      copyString(record.WorkspaceID),
	}
	if record.FeedbackUpdatedAt != nil {
		message.FeedbackUpdatedAt = timestamppb.New(*record.FeedbackUpdatedAt)
	}
	return message, nil
}

func mapJSONStruct(value map[string]any) (*structpb.Struct, error) {
	if value == nil {
		return nil, nil
	}
	return structpb.NewStruct(value)
}

func copyString(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func copyInt32(value *int32) *int32 {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}
