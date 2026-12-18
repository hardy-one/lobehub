package api

import (
	"math"
	"strconv"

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
