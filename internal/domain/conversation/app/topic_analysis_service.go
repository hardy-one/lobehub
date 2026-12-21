package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// SaveTopicAnalysisInput is the orchestration input for saving an analysis.
// When Usage is nil the service snapshots the topic's current usage itself,
// mirroring the topicAutoSummary service flow.
type SaveTopicAnalysisInput struct {
	TopicID              string
	LastMessageID        string
	LastMessageUpdatedAt time.Time
	Result               store.TopicAnalysisResult
	Usage                *store.TopicUsageSnapshot
}

// TopicAnalysisService is the domain API over topic_analyses. The baseline has
// no ConnectRPC for this model (it is consumed by the auto-summary workflow and
// calibration tooling), so the app service exposes the same capabilities in
// Go; see README.
type TopicAnalysisService struct {
	repo TopicAnalysisRepository
}

// NewTopicAnalysisService builds a service over the injected repository.
func NewTopicAnalysisService(repo TopicAnalysisRepository) *TopicAnalysisService {
	return &TopicAnalysisService{repo: repo}
}

func (s *TopicAnalysisService) repository() (TopicAnalysisRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

// SaveTopicAnalysis snapshots usage (unless provided) and upserts the
// classification under its snapshot fence. Returns nil when the fence rejects
// the write (stale analysis).
func (s *TopicAnalysisService) SaveTopicAnalysis(
	ctx context.Context,
	input SaveTopicAnalysisInput,
) (*store.TopicAnalysisRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.TopicID) == "" {
		return nil, invalidTopicInput("topic id is required")
	}
	if strings.TrimSpace(input.LastMessageID) == "" {
		return nil, invalidTopicInput("last message id is required")
	}
	if strings.TrimSpace(input.Result.TaxonomyVersion) == "" {
		return nil, invalidTopicInput("taxonomy version is required")
	}
	if strings.TrimSpace(input.Result.Category) == "" {
		return nil, invalidTopicInput("category is required")
	}
	usage := input.Usage
	if usage == nil {
		usage, err = repo.SnapshotTopicUsage(ctx, input.TopicID)
		if err != nil {
			return nil, err
		}
	}
	return repo.Save(ctx, store.SaveTopicAnalysisParams{
		TopicID:              input.TopicID,
		LastMessageID:        input.LastMessageID,
		LastMessageUpdatedAt: input.LastMessageUpdatedAt,
		Result:               input.Result,
		Usage:                usage,
	})
}

// SnapshotTopicUsage returns the topic's current usage snapshot.
func (s *TopicAnalysisService) SnapshotTopicUsage(
	ctx context.Context,
	topicID string,
) (*store.TopicUsageSnapshot, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(topicID) == "" {
		return nil, invalidTopicInput("topic id is required")
	}
	return repo.SnapshotTopicUsage(ctx, topicID)
}

// FindByTopic returns the caller-scoped analysis for (topic, taxonomy version).
func (s *TopicAnalysisService) FindByTopic(
	ctx context.Context,
	topicID, taxonomyVersion string,
) (*store.TopicAnalysisRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(topicID) == "" || strings.TrimSpace(taxonomyVersion) == "" {
		return nil, invalidTopicInput("topic id and taxonomy version are required")
	}
	return repo.FindByTopic(ctx, topicID, taxonomyVersion)
}

// FindByTopicVersion mirrors the baseline system-wide lookup (no owner scope).
func (s *TopicAnalysisService) FindByTopicVersion(
	ctx context.Context,
	topicID, taxonomyVersion string,
) (*store.TopicAnalysisRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(topicID) == "" || strings.TrimSpace(taxonomyVersion) == "" {
		return nil, invalidTopicInput("topic id and taxonomy version are required")
	}
	return repo.FindByTopicVersion(ctx, topicID, taxonomyVersion)
}

// SetReview writes or clears one review source ("human" or "judge").
func (s *TopicAnalysisService) SetReview(
	ctx context.Context,
	topicID, taxonomyVersion string,
	source string,
	review map[string]any,
) (*store.TopicAnalysisRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(topicID) == "" || strings.TrimSpace(taxonomyVersion) == "" {
		return nil, invalidTopicInput("topic id and taxonomy version are required")
	}
	switch store.TopicAnalysisReviewSource(strings.TrimSpace(source)) {
	case store.TopicAnalysisReviewSourceHuman, store.TopicAnalysisReviewSourceJudge:
	default:
		return nil, invalidTopicInput("review source must be human or judge")
	}
	return repo.SetReview(
		ctx, topicID, taxonomyVersion,
		store.TopicAnalysisReviewSource(strings.TrimSpace(source)), review,
	)
}

// ListReviewed pages reviewed analyses of one taxonomy version.
func (s *TopicAnalysisService) ListReviewed(
	ctx context.Context,
	params store.ListReviewedTopicAnalysesParams,
) (store.ListReviewedTopicAnalysesResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.ListReviewedTopicAnalysesResult{}, err
	}
	if strings.TrimSpace(params.TaxonomyVersion) == "" {
		return store.ListReviewedTopicAnalysesResult{}, invalidTopicInput("taxonomy version is required")
	}
	return repo.ListReviewed(ctx, params)
}

type invalidTopicInputError struct {
	detail string
}

func (e *invalidTopicInputError) Error() string {
	return fmt.Sprintf("conversation/app: invalid input: %s", e.detail)
}

func (e *invalidTopicInputError) Unwrap() error { return store.ErrInvalidInput }

func invalidTopicInput(detail string) error {
	return &invalidTopicInputError{detail: detail}
}
