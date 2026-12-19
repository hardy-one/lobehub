package api

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
)

// Service is the app-layer contract consumed by LLMGenerationTracingHandler.
// *tracing.TracingService is the production implementation; tests may
// substitute a fake without a database.
type Service interface {
	RecordFeedback(ctx context.Context, userID, workspaceID, tracingID string, params tracing.FeedbackParams) error
	FindByID(ctx context.Context, userID, workspaceID, tracingID string) (*tracing.Record, error)
	ListRecent(ctx context.Context, userID, workspaceID string, limit int) ([]tracing.Record, error)
}

var _ Service = (*tracing.TracingService)(nil)
