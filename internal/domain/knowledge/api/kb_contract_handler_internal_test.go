package api

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

type recordingQuotaChecker struct {
	calls []app.FileTransferStorageCheckParams
	err   error
}

func (c *recordingQuotaChecker) CheckFileTransferStorage(
	_ context.Context,
	params app.FileTransferStorageCheckParams,
) error {
	c.calls = append(c.calls, params)
	return c.err
}

type recordingResourceEventPublisher struct {
	events []app.ResourceEvent
	err    error
}

func (p *recordingResourceEventPublisher) PublishResourceEvent(
	_ context.Context,
	event app.ResourceEvent,
) error {
	p.events = append(p.events, event)
	return p.err
}

func requireConnectMsg(t *testing.T, err error, want connect.Code, message string) {
	t.Helper()
	connectErr := requireConnectCode(t, err, want)
	if connectErr.Message() != message {
		t.Fatalf("message = %q, want %q", connectErr.Message(), message)
	}
}

func TestKnowledgeBaseContractHandlerStorageQuotaPort(t *testing.T) {
	ctx := actorContext(t, "user-1", "ws-1")
	fake := &fakeKnowledgeBaseStore{
		record:    &store.KnowledgeBaseRecord{ID: "kb-1", UserID: "user-1", Visibility: "private"},
		fileUsage: 1234,
	}
	handler, _ := newFakeHandler(fake)

	// Default nil quota port: no quota call and no CountFileUsage read.
	if _, err := handler.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb-1",
		TargetWorkspaceId: stringPointer("ws-2"),
	})); err != nil {
		t.Fatalf("TransferKnowledgeBase default quota: %v", err)
	}
	if !fake.transferCalled || fake.fileUsageCalls != 0 {
		t.Fatalf("default quota transferCalled=%v fileUsageCalls=%d, want true/0",
			fake.transferCalled, fake.fileUsageCalls)
	}

	fake.transferCalled = false
	fake.copyCalled = false
	checker := &recordingQuotaChecker{}
	WithKnowledgeBaseStorageQuota(checker)(handler)

	if _, err := handler.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb-1",
		TargetWorkspaceId: stringPointer("ws-2"),
		TargetVisibility:  visibilityPointer(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC),
	})); err != nil {
		t.Fatalf("TransferKnowledgeBase with quota: %v", err)
	}
	if !fake.transferCalled || fake.fileUsageCalls != 1 || fake.fileUsageID != "kb-1" {
		t.Fatalf("quota transfer = called=%v usageCalls=%d usageID=%q",
			fake.transferCalled, fake.fileUsageCalls, fake.fileUsageID)
	}
	if len(checker.calls) != 1 {
		t.Fatalf("quota calls = %d, want 1", len(checker.calls))
	}
	got := checker.calls[0]
	if got.AdditionalSize != 1234 || got.TargetUserID != "user-1" ||
		got.TargetWorkspaceID == nil || *got.TargetWorkspaceID != "ws-2" {
		t.Fatalf("quota params = %+v", got)
	}

	fake.transferCalled = false
	fake.copyCalled = false
	fake.copyResultID = "kb-copied"
	if _, err := handler.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{
		Id:                "kb-1",
		TargetWorkspaceId: stringPointer("ws-2"),
	})); err != nil {
		t.Fatalf("CopyKnowledgeBaseToWorkspace with quota: %v", err)
	}
	if !fake.copyCalled || len(checker.calls) != 2 || fake.fileUsageCalls != 2 {
		t.Fatalf("quota copy = called=%v calls=%d usageCalls=%d",
			fake.copyCalled, len(checker.calls), fake.fileUsageCalls)
	}

	// Quota rejection maps to ResourceExhausted and never calls the store write.
	checker.err = app.ErrStorageQuotaExceeded
	fake.transferCalled = false
	fake.copyCalled = false
	_, err := handler.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb-1",
		TargetWorkspaceId: stringPointer("ws-2"),
	}))
	requireConnectMsg(t, err, connect.CodeResourceExhausted, "storage quota exceeded")
	if fake.transferCalled || len(checker.calls) != 3 {
		t.Fatalf("rejected transfer called=%v calls=%d", fake.transferCalled, len(checker.calls))
	}
	_, err = handler.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{
		Id:                "kb-1",
		TargetWorkspaceId: stringPointer("ws-2"),
	}))
	requireConnectMsg(t, err, connect.CodeResourceExhausted, "storage quota exceeded")
	if fake.copyCalled || len(checker.calls) != 4 {
		t.Fatalf("rejected copy called=%v calls=%d", fake.copyCalled, len(checker.calls))
	}

	// A typed app error from the port preserves its refusal kind/message.
	checker.err = app.NewForbiddenError("quota policy denied")
	_, err = handler.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{
		Id:                "kb-1",
		TargetWorkspaceId: stringPointer("ws-2"),
	}))
	requireConnectMsg(t, err, connect.CodePermissionDenied, "quota policy denied")
	if fake.copyCalled {
		t.Fatal("copy write ran after quota port refusal")
	}

	// A generic port failure collapses to the sanitized Internal error.
	checker.err = errors.New("quota backend unavailable")
	_, err = handler.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb-1",
		TargetWorkspaceId: stringPointer("ws-2"),
	}))
	requireConnectMsg(t, err, connect.CodeInternal, "internal error")
}

func TestKnowledgeBaseContractHandlerAgentSpacesFlag(t *testing.T) {
	ctx := actorContext(t, "user-1", "ws-1")
	fake := &fakeKnowledgeBaseStore{
		record: &store.KnowledgeBaseRecord{ID: "kb-1", UserID: "user-1"},
		agentSpaces: []store.AgentSpaceRecord{{
			ID: "kb-space", AgentID: "agt_1", Title: "Agent",
		}},
	}
	handler, _ := newFakeHandler(fake)

	enabled, err := handler.GetAgentSpaces(ctx, connect.NewRequest(&knowledgev1.GetAgentSpacesRequest{}))
	if err != nil {
		t.Fatalf("GetAgentSpaces enabled: %v", err)
	}
	if len(enabled.Msg.GetSpaces()) != 1 || fake.agentSpacesCalls != 1 {
		t.Fatalf("enabled spaces=%d calls=%d, want 1/1",
			len(enabled.Msg.GetSpaces()), fake.agentSpacesCalls)
	}

	WithKnowledgeBaseAgentSpacesEnabled(false)(handler)
	disabled, err := handler.GetAgentSpaces(ctx, connect.NewRequest(&knowledgev1.GetAgentSpacesRequest{}))
	if err != nil {
		t.Fatalf("GetAgentSpaces disabled: %v", err)
	}
	if len(disabled.Msg.GetSpaces()) != 0 || fake.agentSpacesCalls != 1 {
		t.Fatalf("disabled spaces=%d calls=%d, want 0/1",
			len(disabled.Msg.GetSpaces()), fake.agentSpacesCalls)
	}
}

func TestKnowledgeBaseContractHandlerVisibilityEventHook(t *testing.T) {
	ctx := actorContext(t, "user-1", "ws-1")
	fake := &fakeKnowledgeBaseStore{
		record: &store.KnowledgeBaseRecord{
			ID: "kb-1", UserID: "user-1", Visibility: "private",
		},
		copyResultID: "kb-copied",
	}
	handler, _ := newFakeHandler(fake)
	publisher := &recordingResourceEventPublisher{}
	WithKnowledgeBaseResourceEventPublisher(publisher)(handler)

	if _, err := handler.SetKnowledgeBaseVisibility(ctx, connect.NewRequest(&knowledgev1.SetKnowledgeBaseVisibilityRequest{
		Id:         "kb-1",
		Visibility: knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC,
	})); err != nil {
		t.Fatalf("SetKnowledgeBaseVisibility: %v", err)
	}
	if len(publisher.events) != 1 {
		t.Fatalf("events after set visibility = %d, want 1", len(publisher.events))
	}
	event := publisher.events[0]
	if event.ActorID != "user-1" || event.ResourceType != knowledgeBaseResourceType ||
		event.ResourceID != "kb-1" || event.Type != knowledgeBaseVisibilityChangedEventType {
		t.Fatalf("visibility event = %+v", event)
	}
	if event.Data["action"] != knowledgeBaseActionSetVisibility ||
		event.Data["previousVisibility"] != "private" ||
		event.Data["visibility"] != "public" {
		t.Fatalf("visibility event data = %+v", event.Data)
	}

	if _, err := handler.PublishKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishKnowledgeBaseToWorkspaceRequest{
		Id: "kb-1",
	})); err != nil {
		t.Fatalf("PublishKnowledgeBaseToWorkspace: %v", err)
	}
	if len(publisher.events) != 2 {
		t.Fatalf("events after publish = %d, want 2", len(publisher.events))
	}
	publishEvent := publisher.events[1]
	if publishEvent.Data["action"] != knowledgeBaseActionPublish ||
		publishEvent.Data["previousVisibility"] != "private" ||
		publishEvent.Data["visibility"] != "public" {
		t.Fatalf("publish event data = %+v", publishEvent.Data)
	}

	if _, err := handler.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb-1",
		TargetWorkspaceId: stringPointer("ws-2"),
		TargetVisibility:  visibilityPointer(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PRIVATE),
	})); err != nil {
		t.Fatalf("TransferKnowledgeBase: %v", err)
	}
	if len(publisher.events) != 3 {
		t.Fatalf("events after transfer = %d, want 3", len(publisher.events))
	}
	transferEvent := publisher.events[2]
	if transferEvent.Data["action"] != knowledgeBaseActionTransfer ||
		transferEvent.Data["previousVisibility"] != "private" ||
		transferEvent.Data["visibility"] != "private" ||
		transferEvent.Data["targetWorkspaceId"] != "ws-2" {
		t.Fatalf("transfer event data = %+v", transferEvent.Data)
	}

	fake.record.Visibility = "private"
	// Copy derives its event resource id from the newly created library.
	publisher.events = nil
	fake.copyResultID = "kb-copied"
	// Transfer target workspace is kept in the event even without visibility
	// override for copy (baseline default visibility public).
	if _, err := handler.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{
		Id:                "kb-1",
		TargetWorkspaceId: stringPointer("ws-1"),
	})); err != nil {
		t.Fatalf("CopyKnowledgeBaseToWorkspace: %v", err)
	}
	if len(publisher.events) != 1 {
		t.Fatalf("events after copy = %d, want 1", len(publisher.events))
	}
	copyEvent := publisher.events[0]
	if copyEvent.ResourceID != "kb-copied" || copyEvent.Data["action"] != knowledgeBaseActionCopy ||
		copyEvent.Data["previousVisibility"] != "private" ||
		copyEvent.Data["visibility"] != "public" ||
		copyEvent.Data["targetWorkspaceId"] != "ws-1" {
		t.Fatalf("copy event = %+v data = %+v", copyEvent, copyEvent.Data)
	}
}

func TestKnowledgeBaseContractHandlerTreeHealthSkipsPrefixLookup(t *testing.T) {
	// Personal/baseline behavior: GetKnowledgeTreeHealth does not require a
	// visible knowledge-base row before inspecting the tree; a nil record still
	// returns the store's health projection.
	ctx := actorContext(t, "user-1", "")
	fake := &fakeKnowledgeBaseStore{
		record: nil,
		treeHealth: store.KnowledgeTreeHealth{
			Cycle:       []store.KnowledgeTreeHealthIssue{{ID: "cycle", Name: "Cycle"}},
			Orphan:      []store.KnowledgeTreeHealthIssue{},
			Unreachable: 1,
		},
	}
	handler, _ := newFakeHandler(fake)
	resp, err := handler.GetKnowledgeTreeHealth(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeTreeHealthRequest{
		KnowledgeBaseId: "kb_missing",
	}))
	if err != nil {
		t.Fatalf("GetKnowledgeTreeHealth personal missing: %v", err)
	}
	if resp.Msg.GetUnreachable() != 1 || len(resp.Msg.GetCycle()) != 1 {
		t.Fatalf("tree health = %+v", resp.Msg)
	}
	if !fake.treeHealthCall || fake.treeHealthID != "kb_missing" {
		t.Fatalf("InspectDocumentTree called=%v id=%q", fake.treeHealthCall, fake.treeHealthID)
	}
}

func TestKnowledgeBaseContractHandlerMissingTargetWorkspaceError(t *testing.T) {
	ctx := actorContext(t, "user-1", "ws-1")
	fake := &fakeKnowledgeBaseStore{
		record:      &store.KnowledgeBaseRecord{ID: "kb-1", UserID: "user-1"},
		transferErr: store.ErrTargetWorkspaceNotFound,
	}
	handler, _ := newFakeHandler(fake)
	_, err := handler.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
		Id:                "kb-1",
		TargetWorkspaceId: stringPointer("ws-2"),
	}))
	requireConnectMsg(t, err, connect.CodeNotFound, "target workspace not found")
}
