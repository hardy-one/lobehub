package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

type fakeTopicAnalysisRepo struct {
	saveParams     []store.SaveTopicAnalysisParams
	saveResult     *store.TopicAnalysisRecord
	snapshotCalled bool
	snapshot       *store.TopicUsageSnapshot
	reviewSource   store.TopicAnalysisReviewSource
	reviewValue    map[string]any
	listParams     store.ListReviewedTopicAnalysesParams
	listResult     store.ListReviewedTopicAnalysesResult
}

func (f *fakeTopicAnalysisRepo) Save(
	_ context.Context,
	params store.SaveTopicAnalysisParams,
) (*store.TopicAnalysisRecord, error) {
	f.saveParams = append(f.saveParams, params)
	return f.saveResult, nil
}

func (f *fakeTopicAnalysisRepo) SnapshotTopicUsage(
	_ context.Context,
	_ string,
) (*store.TopicUsageSnapshot, error) {
	f.snapshotCalled = true
	return f.snapshot, nil
}

func (f *fakeTopicAnalysisRepo) FindByTopic(
	_ context.Context,
	_, _ string,
) (*store.TopicAnalysisRecord, error) {
	return f.saveResult, nil
}

func (f *fakeTopicAnalysisRepo) FindByTopicVersion(
	_ context.Context,
	_, _ string,
) (*store.TopicAnalysisRecord, error) {
	return f.saveResult, nil
}

func (f *fakeTopicAnalysisRepo) SetReview(
	_ context.Context,
	_, _ string,
	source store.TopicAnalysisReviewSource,
	review map[string]any,
) (*store.TopicAnalysisRecord, error) {
	f.reviewSource = source
	f.reviewValue = review
	return f.saveResult, nil
}

func (f *fakeTopicAnalysisRepo) ListReviewed(
	_ context.Context,
	params store.ListReviewedTopicAnalysesParams,
) (store.ListReviewedTopicAnalysesResult, error) {
	f.listParams = params
	return f.listResult, nil
}

func TestTopicAnalysisServiceSaveAndLookups(t *testing.T) {
	ctx := context.Background()
	updatedAt := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	record := &store.TopicAnalysisRecord{ID: "uuid", Category: "coding"}
	repo := &fakeTopicAnalysisRepo{
		saveResult: record,
		snapshot:   &store.TopicUsageSnapshot{AssistantMessages: 1, UserMessages: 2},
	}
	service := app.NewTopicAnalysisService(repo)
	input := app.SaveTopicAnalysisInput{
		TopicID:              "tpc_1",
		LastMessageID:        "msg_1",
		LastMessageUpdatedAt: updatedAt,
		Result: store.TopicAnalysisResult{
			TaxonomyVersion: "v1", Category: "coding",
		},
	}
	saved, err := service.SaveTopicAnalysis(ctx, input)
	if err != nil || saved != record {
		t.Fatalf("SaveTopicAnalysis = %+v, %v", saved, err)
	}
	if !repo.snapshotCalled || len(repo.saveParams) != 1 ||
		repo.saveParams[0].Usage == nil || repo.saveParams[0].Usage.UserMessages != 2 {
		t.Fatalf("auto usage snapshot = called:%v params:%+v", repo.snapshotCalled, repo.saveParams)
	}

	// Explicit usage is forwarded without snapshotting.
	repo.snapshotCalled = false
	explicit := &store.TopicUsageSnapshot{ToolCalls: 3}
	input.Usage = explicit
	if _, err := service.SaveTopicAnalysis(ctx, input); err != nil {
		t.Fatalf("Save with explicit usage: %v", err)
	}
	if repo.snapshotCalled || repo.saveParams[1].Usage != explicit {
		t.Fatalf("explicit usage handling = called:%v usage:%+v", repo.snapshotCalled, repo.saveParams[1].Usage)
	}

	// Validation.
	badInputs := []app.SaveTopicAnalysisInput{
		{TopicID: "", LastMessageID: "m", LastMessageUpdatedAt: updatedAt, Result: input.Result},
		{TopicID: "t", LastMessageID: "", LastMessageUpdatedAt: updatedAt, Result: input.Result},
		{TopicID: "t", LastMessageID: "m", LastMessageUpdatedAt: updatedAt,
			Result: store.TopicAnalysisResult{Category: "c"}},
		{TopicID: "t", LastMessageID: "m", LastMessageUpdatedAt: updatedAt,
			Result: store.TopicAnalysisResult{TaxonomyVersion: "v1"}},
	}
	for _, bad := range badInputs {
		if _, err := service.SaveTopicAnalysis(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("invalid input %+v err = %v", bad, err)
		}
	}
	if _, err := service.SnapshotTopicUsage(ctx, ""); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty snapshot topic err = %v", err)
	}
	if found, err := service.FindByTopic(ctx, "tpc_1", "v1"); err != nil || found != record {
		t.Fatalf("FindByTopic = %+v, %v", found, err)
	}
	if _, err := service.FindByTopic(ctx, "", "v1"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("FindByTopic empty err = %v", err)
	}
	if found, err := service.FindByTopicVersion(ctx, "tpc_1", "v1"); err != nil || found != record {
		t.Fatalf("FindByTopicVersion = %+v, %v", found, err)
	}
	if _, err := service.FindByTopicVersion(ctx, "tpc_1", ""); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("FindByTopicVersion empty err = %v", err)
	}
	reviewed, err := service.SetReview(ctx, "tpc_1", "v1", "judge", map[string]any{"verdict": "correct"})
	if err != nil || reviewed != record ||
		repo.reviewSource != store.TopicAnalysisReviewSourceJudge ||
		repo.reviewValue["verdict"] != "correct" {
		t.Fatalf("SetReview = %+v, %v (source=%s)", reviewed, err, repo.reviewSource)
	}
	if _, err := service.SetReview(ctx, "tpc_1", "v1", "other", nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid source err = %v", err)
	}
	repo.listResult = store.ListReviewedTopicAnalysesResult{Items: []*store.TopicAnalysisRecord{record}}
	listed, err := service.ListReviewed(ctx, store.ListReviewedTopicAnalysesParams{
		TaxonomyVersion: "v1", Limit: 5,
	})
	if err != nil || len(listed.Items) != 1 || repo.listParams.Limit != 5 {
		t.Fatalf("ListReviewed = %+v, %v", listed, err)
	}
	if _, err := service.ListReviewed(ctx, store.ListReviewedTopicAnalysesParams{Limit: 1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("ListReviewed empty version err = %v", err)
	}

	var nilService *app.TopicAnalysisService
	if _, err := nilService.SaveTopicAnalysis(ctx, input); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil service err = %v", err)
	}
}
