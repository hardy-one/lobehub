package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

type fakeTopicReadRepo struct {
	topic              *store.TopicRecord
	transcript         store.TranscriptResult
	transcriptCalled   bool
	messages           []*store.MessageRecord
	operation          *store.AgentOperationRecord
	named              bool
	namedCalled        bool
	lastLimit, lastOff int
}

func (f *fakeTopicReadRepo) FindViewableTopic(
	_ context.Context,
	id string,
) (*store.TopicRecord, error) {
	if f.topic == nil || f.topic.ID != id {
		return nil, nil
	}
	return f.topic, nil
}

func (f *fakeTopicReadRepo) QueryTopicTranscript(
	_ context.Context,
	_ string,
	limit, offset int,
) (store.TranscriptResult, error) {
	f.transcriptCalled = true
	f.lastLimit = limit
	f.lastOff = offset
	return f.transcript, nil
}

func (f *fakeTopicReadRepo) QueryTopicMessagesForContext(
	_ context.Context,
	_ string,
) ([]*store.MessageRecord, error) {
	return f.messages, nil
}

func (f *fakeTopicReadRepo) FindAgentOperation(
	_ context.Context,
	operationID string,
) (*store.AgentOperationRecord, error) {
	if f.operation == nil || f.operation.ID != operationID {
		return nil, nil
	}
	return f.operation, nil
}

func (f *fakeTopicReadRepo) IsNamedInConversation(
	_ context.Context,
	_, _ string,
) (bool, error) {
	f.namedCalled = true
	return f.named, nil
}

func strPtr(value string) *string { return &value }

func TestTopicReadServiceTranscriptAndContext(t *testing.T) {
	ctx := context.Background()
	topic := &store.TopicRecord{
		ID: "tpc_1", Title: strPtr("My Topic"),
	}
	repo := &fakeTopicReadRepo{
		topic:      topic,
		transcript: store.TranscriptResult{Items: []store.TranscriptMessage{{ID: "msg_1"}}, Total: 5},
	}
	service := app.NewTopicReadService(repo, app.TopicReadOptions{UserID: "alice"})

	result, err := service.GetTopicTranscript(ctx, "tpc_1", app.TopicTranscriptInput{
		IncludeMessages: true, Limit: 20, Offset: 40,
	})
	if err != nil || result.Topic != topic || len(result.Items) != 1 ||
		result.Total == nil || *result.Total != 5 || repo.lastLimit != 20 || repo.lastOff != 40 {
		t.Fatalf("transcript result = %+v, %v", result, err)
	}

	repo.transcriptCalled = false
	noMessages, err := service.GetTopicTranscript(ctx, "tpc_1", app.TopicTranscriptInput{
		IncludeMessages: false, Limit: 20,
	})
	if err != nil || noMessages.Total != nil || len(noMessages.Items) != 0 ||
		repo.transcriptCalled {
		t.Fatalf("includeMessages=false result = %+v, %v (called=%v)", noMessages, err, repo.transcriptCalled)
	}
	if _, err := service.GetTopicTranscript(ctx, "tpc_missing", app.TopicTranscriptInput{
		IncludeMessages: true,
	}); !errors.Is(err, app.ErrTopicNotFound) {
		t.Fatalf("missing topic err = %v", err)
	}
	for _, input := range []app.TopicTranscriptInput{
		{IncludeMessages: true, Limit: 501},
		{IncludeMessages: true, Limit: 10, Offset: -1},
	} {
		if _, err := service.GetTopicTranscript(ctx, "tpc_1", input); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("invalid transcript input %+v err = %v", input, err)
		}
	}

	// Context: missing/empty topic produce content strings, not errors.
	if empty, err := service.GetTopicContext(ctx, ""); err != nil ||
		empty.Success || empty.Content != "topicId is required" {
		t.Fatalf("empty context = %+v, %v", empty, err)
	}
	if missing, err := service.GetTopicContext(ctx, "tpc_missing"); err != nil ||
		missing.Success || missing.Content != "Topic not found: tpc_missing" {
		t.Fatalf("missing context = %+v, %v", missing, err)
	}

	topic.HistorySummary = strPtr("auto summary")
	summary, err := service.GetTopicContext(ctx, "tpc_1")
	if err != nil || !summary.Success ||
		summary.Content != "# Topic: My Topic\n\n## Summary\nauto summary" {
		t.Fatalf("summary context = %+v, %v", summary, err)
	}

	topic.HistorySummary = nil
	topic.Title = nil
	repo.messages = []*store.MessageRecord{
		{ID: "m0", Role: "user", Content: strPtr("  question  ")},
		{ID: "m1", Role: "assistant", Content: strPtr("answer")},
		{ID: "m2", Role: "tool", Content: strPtr("run")},
		{ID: "m3", Role: "assistant", Content: strPtr("   ")},
	}
	contextResult, err := service.GetTopicContext(ctx, "tpc_1")
	if err != nil || !contextResult.Success {
		t.Fatalf("context = %+v, %v", contextResult, err)
	}
	want := "# Topic: Untitled\n\n## Recent Messages\n\n**User**: question\n\n**Assistant**: answer\n\n**tool**: run\n"
	if contextResult.Content != want {
		t.Fatalf("context content = %q, want %q", contextResult.Content, want)
	}

	many := make([]*store.MessageRecord, 0, 35)
	for i := 0; i < 35; i++ {
		many = append(many, &store.MessageRecord{
			ID: "m", Role: "user", Content: strPtr("line"),
		})
	}
	repo.messages = many
	truncated, err := service.GetTopicContext(ctx, "tpc_1")
	if err != nil {
		t.Fatalf("context many: %v", err)
	}
	if got := strings.Count(truncated.Content, "**User**: line"); got != 30 {
		t.Fatalf("context message lines = %d, want 30", got)
	}
}

func TestTopicTranscriptOperationReachability(t *testing.T) {
	ctx := context.Background()
	topic := &store.TopicRecord{ID: "tpc_target", Title: strPtr("target")}
	operationTopic := "tpc_conv"
	repo := &fakeTopicReadRepo{
		topic: topic,
		operation: &store.AgentOperationRecord{
			ID: "op_1", UserID: "alice", WorkspaceID: strPtr("ws_1"),
			TopicID: &operationTopic, Status: "running",
		},
		transcript: store.TranscriptResult{Total: 1},
	}
	service := app.NewTopicReadService(repo, app.TopicReadOptions{
		UserID: "alice", WorkspaceID: strPtr("ws_1"),
	})
	input := app.TopicTranscriptInput{IncludeMessages: true, Limit: 10}

	if _, err := service.GetTopicTranscriptOperation(ctx, "op_missing", "tpc_target", input); !errors.Is(err, app.ErrOperationNotFound) {
		t.Fatalf("missing op err = %v", err)
	}
	if _, err := service.GetTopicTranscriptOperation(ctx, "", "tpc_target", input); !errors.Is(err, app.ErrOperationNotFound) {
		t.Fatalf("empty op err = %v", err)
	}

	// Not owner (user or workspace mismatch).
	otherUser := app.NewTopicReadService(repo, app.TopicReadOptions{UserID: "bob", WorkspaceID: strPtr("ws_1")})
	if _, err := otherUser.GetTopicTranscriptOperation(ctx, "op_1", "tpc_target", input); !errors.Is(err, app.ErrOperationNotOwner) {
		t.Fatalf("other user err = %v", err)
	}
	otherWs := app.NewTopicReadService(repo, app.TopicReadOptions{UserID: "alice", WorkspaceID: strPtr("ws_2")})
	if _, err := otherWs.GetTopicTranscriptOperation(ctx, "op_1", "tpc_target", input); !errors.Is(err, app.ErrOperationNotOwner) {
		t.Fatalf("other workspace err = %v", err)
	}

	// Inactive operation.
	repo.operation.Status = "completed"
	if _, err := service.GetTopicTranscriptOperation(ctx, "op_1", "tpc_target", input); !errors.Is(err, app.ErrOperationInactive) {
		t.Fatalf("inactive err = %v", err)
	}
	repo.operation.Status = "running"

	// The operation's own topic is always reachable.
	topic.ID = "tpc_conv"
	direct, err := service.GetTopicTranscriptOperation(ctx, "op_1", "tpc_conv", input)
	if err != nil || direct.Topic != topic {
		t.Fatalf("direct operation topic = %+v, %v", direct, err)
	}
	if repo.namedCalled {
		t.Fatal("direct conversation topic should not need named check")
	}

	// Another topic is reachable only when named in a user message.
	topic.ID = "tpc_target"
	repo.named = false
	repo.namedCalled = false
	if _, err := service.GetTopicTranscriptOperation(ctx, "op_1", "tpc_target", input); !errors.Is(err, app.ErrOperationForbidden) {
		t.Fatalf("unnamed topic err = %v", err)
	}
	if !repo.namedCalled {
		t.Fatal("unnamed topic check did not consult conversation messages")
	}
	repo.transcriptCalled = false
	repo.named = true
	if _, err := service.GetTopicTranscriptOperation(ctx, "op_1", "tpc_target", input); err != nil {
		t.Fatalf("named topic err = %v", err)
	}
	if !repo.transcriptCalled {
		t.Fatal("named reachable topic did not read transcript")
	}

	// Operation without a conversation topic cannot read anything.
	repo.operation.TopicID = nil
	if _, err := service.GetTopicTranscriptOperation(ctx, "op_1", "tpc_target", input); !errors.Is(err, app.ErrOperationForbidden) {
		t.Fatalf("missing op topic err = %v", err)
	}
}

func TestParseTopicTranscriptInput(t *testing.T) {
	// Unset fields use baseline defaults.
	input, err := app.ParseTopicTranscriptInput(nil, nil, nil)
	if err != nil || !input.IncludeMessages || input.Limit != 50 || input.Offset != 0 {
		t.Fatalf("defaults = %+v, %v", input, err)
	}
	include := false
	limit := int32(500)
	offset := int32(9)
	input, err = app.ParseTopicTranscriptInput(&include, &limit, &offset)
	if err != nil || input.IncludeMessages || input.Limit != 500 || input.Offset != 9 {
		t.Fatalf("explicit = %+v, %v", input, err)
	}
	badLimit := int32(501)
	if _, err := app.ParseTopicTranscriptInput(nil, &badLimit, nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("limit 501 err = %v", err)
	}
	zeroLimit := int32(0)
	if _, err := app.ParseTopicTranscriptInput(nil, &zeroLimit, nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("limit 0 err = %v", err)
	}
	negativeOffset := int32(-1)
	if _, err := app.ParseTopicTranscriptInput(nil, nil, &negativeOffset); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative offset err = %v", err)
	}
}
