package api_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

func mustStruct(t *testing.T, value map[string]any) *structpb.Struct {
	t.Helper()
	converted, err := structpb.NewStruct(value)
	if err != nil {
		t.Fatalf("NewStruct: %v", err)
	}
	return converted
}

func TestWorkHandlerPGWorkAndVersionLifecycle(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "member", "viewer", "outsider"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws-api-a", "api-a", "API A", "owner")
	insertWorkspace(t, "ws-api-b", "api-b", "API B", "outsider")
	insertWorkspaceMember(t, "ws-api-a", "owner", "owner")
	insertWorkspaceMember(t, "ws-api-a", "member", "member")
	insertWorkspaceMember(t, "ws-api-a", "viewer", "viewer")
	insertWorkspaceMember(t, "ws-api-b", "outsider", "owner")
	insertWorkTopic(t, "tpc_api", "ws-api-a", "owner")

	ctx := workspaceTestContext(t)
	owner := startWorkServer(t, testDB, testActor(t, "owner", "ws-api-a"))
	member := startWorkServer(t, testDB, testActor(t, "member", "ws-api-a"))
	viewer := startWorkServer(t, testDB, testActor(t, "viewer", "ws-api-a"))
	outsider := startWorkServer(t, testDB, testActor(t, "outsider", "ws-api-b"))
	unauthenticated := startWorkServer(t, testDB, nil)

	createResp, err := owner.client.CreateWork(ctx, connect.NewRequest(&workspacev1.CreateWorkRequest{
		Type:           "external",
		ResourceType:   "github_issue",
		ResourceId:     strPtr("owner/repo#10"),
		Title:          strPtr("Alpha API work"),
		Description:    strPtr("first api description"),
		Identifier:     strPtr("REPO-10"),
		Status:         strPtr("open"),
		Url:            strPtr("https://github.com/owner/repo/issues/10"),
		ToolName:       "gh",
		ToolIdentifier: "github",
		OriginTopicId:  strPtr("tpc_api"),
		Visibility:     workspacev1.WorkVisibility_WORK_VISIBILITY_PUBLIC.Enum(),
		Metadata:       mustStruct(t, map[string]any{"agentEditable": true}),
	}))
	if err != nil {
		t.Fatalf("CreateWork: %v", err)
	}
	work := createResp.Msg.GetWork()
	if !strings.HasPrefix(work.GetId(), "wk_") || work.GetUserId() != "owner" ||
		work.GetWorkspaceId() != "ws-api-a" ||
		work.GetVisibility() != workspacev1.WorkVisibility_WORK_VISIBILITY_PUBLIC ||
		work.GetCurrentVersionId() != "" ||
		work.GetTitle() != "Alpha API work" ||
		work.GetDescription() != "first api description" ||
		work.GetIdentifier() != "REPO-10" || work.GetStatus() != "open" ||
		work.GetUrl() != "https://github.com/owner/repo/issues/10" ||
		work.GetOriginTopicId() != "tpc_api" || work.GetCreatedAt() == nil ||
		work.GetUpdatedAt() == nil || work.GetDeletedAt() != nil || work.IsDeleted != nil {
		t.Fatalf("created work = %+v", work)
	}
	if work.GetMetadata().GetFields()["agentEditable"].GetBoolValue() != true {
		t.Fatalf("metadata = %+v", work.GetMetadata())
	}

	// Empty create fields are rejected; duplicate resource conflicts.
	_, err = owner.client.CreateWork(ctx, connect.NewRequest(&workspacev1.CreateWorkRequest{
		ResourceType: "link", ToolName: "t", ToolIdentifier: "p",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.client.CreateWork(ctx, connect.NewRequest(&workspacev1.CreateWorkRequest{
		Type: "external", ResourceType: "github_issue", ResourceId: strPtr("owner/repo#10"),
		ToolName: "gh", ToolIdentifier: "github",
	}))
	requireCode(t, err, connect.CodeAlreadyExists)

	// Member default visibility is private and hidden from other members.
	privateResp, err := member.client.CreateWork(ctx, connect.NewRequest(&workspacev1.CreateWorkRequest{
		Type:           "external",
		ResourceType:   "link",
		ResourceId:     strPtr("member-private"),
		Title:          strPtr("Member Private"),
		ToolName:       "createWork",
		ToolIdentifier: "lobe-work",
	}))
	if err != nil {
		t.Fatalf("member CreateWork: %v", err)
	}
	privateWork := privateResp.Msg.GetWork()
	if privateWork.GetVisibility() != workspacev1.WorkVisibility_WORK_VISIBILITY_PRIVATE {
		t.Fatalf("private default visibility = %v", privateWork.GetVisibility())
	}
	_, err = owner.client.GetWork(ctx, connect.NewRequest(&workspacev1.GetWorkRequest{
		Id: privateWork.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	if got, err := member.client.GetWork(ctx, connect.NewRequest(&workspacev1.GetWorkRequest{
		Id: privateWork.GetId(),
	})); err != nil || got.Msg.GetWork().GetId() != privateWork.GetId() {
		t.Fatalf("member GetWork private = %+v err=%v", got, err)
	}
	if got, err := viewer.client.GetWork(ctx, connect.NewRequest(&workspacev1.GetWorkRequest{
		Id: work.GetId(),
	})); err != nil || got.Msg.GetWork().GetId() != work.GetId() {
		t.Fatalf("viewer GetWork public = %+v err=%v", got, err)
	}
	_, err = outsider.client.GetWork(ctx, connect.NewRequest(&workspacev1.GetWorkRequest{
		Id: work.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = unauthenticated.client.GetWork(ctx, connect.NewRequest(&workspacev1.GetWorkRequest{
		Id: work.GetId(),
	}))
	requireCode(t, err, connect.CodeUnauthenticated)

	// Viewer writes are denied with PermissionDenied.
	_, err = viewer.client.CreateWork(ctx, connect.NewRequest(&workspacev1.CreateWorkRequest{
		Type: "external", ResourceType: "link", ResourceId: strPtr("viewer-create"),
		ToolName: "createWork", ToolIdentifier: "lobe-work",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewer.client.UpdateWork(ctx, connect.NewRequest(&workspacev1.UpdateWorkRequest{
		Id: work.GetId(), Title: &workspacev1.NullableString{Value: strPtr("viewer edit")},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewer.client.DeleteWork(ctx, connect.NewRequest(&workspacev1.DeleteWorkRequest{
		Id: work.GetId(),
	}))
	requireCode(t, err, connect.CodePermissionDenied)

	// UpdateWork with nullable wrappers and metadata.
	updateResp, err := owner.client.UpdateWork(ctx, connect.NewRequest(&workspacev1.UpdateWorkRequest{
		Id:          work.GetId(),
		Title:       &workspacev1.NullableString{Value: strPtr("Alpha API work v2")},
		Description: &workspacev1.NullableString{},
		Status:      &workspacev1.NullableString{Value: strPtr("in_progress")},
		Url:         &workspacev1.NullableString{},
		Metadata:    &workspacev1.WorkNullableStruct{Value: mustStruct(t, map[string]any{"source": "api"})},
	}))
	if err != nil {
		t.Fatalf("UpdateWork: %v", err)
	}
	updated := updateResp.Msg.GetWork()
	if updated.GetTitle() != "Alpha API work v2" || updated.Description != nil ||
		updated.GetStatus() != "in_progress" || updated.Url != nil ||
		updated.GetMetadata().GetFields()["source"].GetStringValue() != "api" {
		t.Fatalf("updated work = %+v", updated)
	}
	_, err = owner.client.UpdateWork(ctx, connect.NewRequest(&workspacev1.UpdateWorkRequest{
		Id:       work.GetId(),
		Metadata: &workspacev1.WorkNullableStruct{},
	}))
	if err != nil {
		t.Fatalf("clear metadata: %v", err)
	}
	if got, err := owner.client.GetWork(ctx, connect.NewRequest(&workspacev1.GetWorkRequest{
		Id: work.GetId(),
	})); err != nil || got.Msg.GetWork().GetMetadata() != nil {
		t.Fatalf("metadata after clear = %+v err=%v", got, err)
	}

	// UpdateWorkStatus set/clear and wrapper validation.
	statusResp, err := owner.client.UpdateWorkStatus(ctx, connect.NewRequest(&workspacev1.UpdateWorkStatusRequest{
		Id:     work.GetId(),
		Status: &workspacev1.NullableString{Value: strPtr("published")},
	}))
	if err != nil || statusResp.Msg.GetWork().GetStatus() != "published" {
		t.Fatalf("UpdateWorkStatus = %+v err=%v", statusResp, err)
	}
	clearedResp, err := owner.client.UpdateWorkStatus(ctx, connect.NewRequest(&workspacev1.UpdateWorkStatusRequest{
		Id:     work.GetId(),
		Status: &workspacev1.NullableString{},
	}))
	if err != nil || clearedResp.Msg.GetWork().Status != nil {
		t.Fatalf("clear status = %+v err=%v", clearedResp, err)
	}
	_, err = owner.client.UpdateWorkStatus(ctx, connect.NewRequest(&workspacev1.UpdateWorkStatusRequest{
		Id: work.GetId(),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// CreateWorkVersion: v1 projection, v2, idempotent tool_call_id dedupe.
	v1Resp, err := owner.client.CreateWorkVersion(ctx, connect.NewRequest(&workspacev1.CreateWorkVersionRequest{
		WorkId:          work.GetId(),
		Title:           strPtr("Issue v1"),
		Description:     strPtr("first body"),
		Content:         strPtr("full content"),
		Identifier:      strPtr("REPO-10"),
		Status:          strPtr("open"),
		Url:             strPtr("https://github.com/owner/repo/issues/10"),
		ChangeType:      workspacev1.WorkVersionChangeType_WORK_VERSION_CHANGE_TYPE_CREATED,
		ToolName:        "gh",
		ToolIdentifier:  "github",
		TopicId:         strPtr("tpc_api"),
		RootOperationId: strPtr("op_root"),
		ToolCallId:      strPtr("call-1"),
		Metadata:        mustStruct(t, map[string]any{"branch": "main"}),
		CumulativeCost:  strPtr("0.001234"),
		CumulativeUsage: mustStruct(t, map[string]any{"totalTokens": float64(42)}),
	}))
	if err != nil {
		t.Fatalf("CreateWorkVersion v1: %v", err)
	}
	v1 := v1Resp.Msg.GetVersion()
	if !v1Resp.Msg.GetCreated() || v1.GetVersion() != 1 ||
		v1.GetChangeType() != workspacev1.WorkVersionChangeType_WORK_VERSION_CHANGE_TYPE_CREATED ||
		v1.GetTopicId() != "tpc_api" || v1.GetToolCallId() != "call-1" ||
		v1.GetCumulativeCost() != "0.001234" ||
		v1.GetMetadata().GetFields()["branch"].GetStringValue() != "main" ||
		v1.GetCumulativeUsage().GetFields()["totalTokens"].GetNumberValue() != 42 {
		t.Fatalf("v1 = %+v", v1)
	}
	if v1Resp.Msg.GetWork().GetCurrentVersionId() != v1.GetId() ||
		v1Resp.Msg.GetWork().GetTitle() != "Issue v1" ||
		v1Resp.Msg.GetWork().GetDescription() != "first body" ||
		v1Resp.Msg.GetWork().GetStatus() != "open" {
		t.Fatalf("v1 work projection = %+v", v1Resp.Msg.GetWork())
	}

	v2Resp, err := owner.client.CreateWorkVersion(ctx, connect.NewRequest(&workspacev1.CreateWorkVersionRequest{
		WorkId:         work.GetId(),
		Title:          strPtr("Issue v2"),
		Status:         strPtr("in_progress"),
		ChangeType:     workspacev1.WorkVersionChangeType_WORK_VERSION_CHANGE_TYPE_UPDATED,
		ToolName:       "gh",
		ToolIdentifier: "github",
		ToolCallId:     strPtr("call-2"),
	}))
	if err != nil {
		t.Fatalf("CreateWorkVersion v2: %v", err)
	}
	v2 := v2Resp.Msg.GetVersion()
	if !v2Resp.Msg.GetCreated() || v2.GetVersion() != 2 ||
		v2Resp.Msg.GetWork().GetCurrentVersionId() != v2.GetId() ||
		v2Resp.Msg.GetWork().GetTitle() != "Issue v2" {
		t.Fatalf("v2 = %+v work=%+v", v2, v2Resp.Msg.GetWork())
	}
	dedupeResp, err := owner.client.CreateWorkVersion(ctx, connect.NewRequest(&workspacev1.CreateWorkVersionRequest{
		WorkId:         work.GetId(),
		Title:          strPtr("Should Not Apply"),
		ToolName:       "gh",
		ToolIdentifier: "github",
		ToolCallId:     strPtr("call-2"),
	}))
	if err != nil {
		t.Fatalf("dedupe CreateWorkVersion: %v", err)
	}
	if dedupeResp.Msg.GetCreated() || dedupeResp.Msg.GetVersion().GetId() != v2.GetId() ||
		dedupeResp.Msg.GetWork().GetTitle() != "Issue v2" {
		t.Fatalf("dedupe = %+v", dedupeResp.Msg)
	}

	// GetWorkVersion by number and id; history paging.
	if got, err := owner.client.GetWorkVersion(ctx, connect.NewRequest(&workspacev1.GetWorkVersionRequest{
		WorkId: work.GetId(), Version: int32Ptr(1),
	})); err != nil || got.Msg.GetVersion().GetId() != v1.GetId() {
		t.Fatalf("GetWorkVersion by number = %+v err=%v", got, err)
	}
	if got, err := owner.client.GetWorkVersion(ctx, connect.NewRequest(&workspacev1.GetWorkVersionRequest{
		WorkId: work.GetId(), Id: strPtr(v2.GetId()),
	})); err != nil || got.Msg.GetVersion().GetId() != v2.GetId() {
		t.Fatalf("GetWorkVersion by id = %+v err=%v", got, err)
	}
	_, err = owner.client.GetWorkVersion(ctx, connect.NewRequest(&workspacev1.GetWorkVersionRequest{
		WorkId: work.GetId(), Version: int32Ptr(99),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.GetWorkVersion(ctx, connect.NewRequest(&workspacev1.GetWorkVersionRequest{
		WorkId: work.GetId(), Id: strPtr("not-a-uuid"),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.client.GetWorkVersion(ctx, connect.NewRequest(&workspacev1.GetWorkVersionRequest{
		WorkId: work.GetId(),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	historyResp, err := owner.client.ListWorkVersions(ctx, connect.NewRequest(&workspacev1.ListWorkVersionsRequest{
		WorkId: work.GetId(), Limit: 10,
	}))
	if err != nil || historyResp.Msg.GetTotal() != 2 || len(historyResp.Msg.GetItems()) != 2 ||
		historyResp.Msg.GetItems()[0].GetVersion() != 2 ||
		historyResp.Msg.GetItems()[1].GetVersion() != 1 {
		t.Fatalf("ListWorkVersions = %+v err=%v", historyResp, err)
	}
	pagedHistory, err := owner.client.ListWorkVersions(ctx, connect.NewRequest(&workspacev1.ListWorkVersionsRequest{
		WorkId: work.GetId(), Limit: 1, Offset: 1,
	}))
	if err != nil || pagedHistory.Msg.GetTotal() != 2 ||
		len(pagedHistory.Msg.GetItems()) != 1 ||
		pagedHistory.Msg.GetItems()[0].GetVersion() != 1 {
		t.Fatalf("paged ListWorkVersions = %+v err=%v", pagedHistory, err)
	}
	_, err = owner.client.ListWorkVersions(ctx, connect.NewRequest(&workspacev1.ListWorkVersionsRequest{
		WorkId: work.GetId(), Limit: 101,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = outsider.client.ListWorkVersions(ctx, connect.NewRequest(&workspacev1.ListWorkVersionsRequest{
		WorkId: work.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Publish a historical version with a status override.
	publishResp, err := owner.client.PublishWorkVersion(ctx, connect.NewRequest(&workspacev1.PublishWorkVersionRequest{
		WorkId:  work.GetId(),
		Version: 1,
		Status:  &workspacev1.NullableString{Value: strPtr("published")},
	}))
	if err != nil {
		t.Fatalf("PublishWorkVersion: %v", err)
	}
	if publishResp.Msg.GetWork().GetCurrentVersionId() != v1.GetId() ||
		publishResp.Msg.GetWork().GetTitle() != "Issue v1" ||
		publishResp.Msg.GetWork().GetStatus() != "published" ||
		publishResp.Msg.GetVersion().GetStatus() != "open" {
		t.Fatalf("publish = %+v", publishResp.Msg)
	}
	_, err = owner.client.PublishWorkVersion(ctx, connect.NewRequest(&workspacev1.PublishWorkVersionRequest{
		WorkId: work.GetId(), Version: 99,
	}))
	requireCode(t, err, connect.CodeNotFound)

	// DeleteWorkVersion refuses the current version and removes historical rows.
	_, err = owner.client.DeleteWorkVersion(ctx, connect.NewRequest(&workspacev1.DeleteWorkVersionRequest{
		WorkId: work.GetId(), Version: 1,
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	if got, err := owner.client.DeleteWorkVersion(ctx, connect.NewRequest(&workspacev1.DeleteWorkVersionRequest{
		WorkId: work.GetId(), Version: 2,
	})); err != nil || !got.Msg.GetDeleted() {
		t.Fatalf("DeleteWorkVersion v2 = %+v err=%v", got, err)
	}
	_, err = owner.client.DeleteWorkVersion(ctx, connect.NewRequest(&workspacev1.DeleteWorkVersionRequest{
		WorkId: work.GetId(), Version: 2,
	}))
	requireCode(t, err, connect.CodeNotFound)

	// ListWorks filters and keyset pagination.
	execSQL(t, `
		INSERT INTO documents (
			id, file_type, total_char_count, total_line_count, source_type,
			source, user_id, workspace_id, visibility
		) VALUES ('doc_api_1', 'markdown', 0, 0, 'agent', 'agent', 'owner', 'ws-api-a', 'public')
		ON CONFLICT (id) DO NOTHING`)
	otherResp, err := owner.client.CreateWork(ctx, connect.NewRequest(&workspacev1.CreateWorkRequest{
		Type:           "document",
		ResourceType:   "document",
		ResourceId:     strPtr("doc_api_1"),
		Title:          strPtr("Beta Document 100%"),
		Identifier:     strPtr("DOC-1"),
		ToolName:       "registerDocument",
		ToolIdentifier: "lobe-document",
		Visibility:     workspacev1.WorkVisibility_WORK_VISIBILITY_PUBLIC.Enum(),
	}))
	if err != nil {
		t.Fatalf("CreateWork document: %v", err)
	}
	ownerList, err := owner.client.ListWorks(ctx, connect.NewRequest(&workspacev1.ListWorksRequest{}))
	if err != nil || len(ownerList.Msg.GetItems()) != 2 || ownerList.Msg.GetNextCursor() != "" {
		t.Fatalf("owner ListWorks = %+v err=%v", ownerList, err)
	}
	// Newest (document) first.
	if ownerList.Msg.GetItems()[0].GetId() != otherResp.Msg.GetWork().GetId() {
		t.Fatalf("owner list order = %+v", ownerList.Msg.GetItems())
	}
	pageOne, err := owner.client.ListWorks(ctx, connect.NewRequest(&workspacev1.ListWorksRequest{Limit: 1}))
	if err != nil || len(pageOne.Msg.GetItems()) != 1 || pageOne.Msg.GetNextCursor() == "" {
		t.Fatalf("ListWorks pageOne = %+v err=%v", pageOne, err)
	}
	pageTwo, err := owner.client.ListWorks(ctx, connect.NewRequest(&workspacev1.ListWorksRequest{
		Limit: 1, Cursor: pageOne.Msg.GetNextCursor(),
	}))
	if err != nil || len(pageTwo.Msg.GetItems()) != 1 || pageTwo.Msg.GetNextCursor() != "" {
		t.Fatalf("ListWorks pageTwo = %+v err=%v", pageTwo, err)
	}
	if pageOne.Msg.GetItems()[0].GetId() == pageTwo.Msg.GetItems()[0].GetId() {
		t.Fatalf("pagination returned duplicate work")
	}
	typeFilter := "document"
	filtered, err := owner.client.ListWorks(ctx, connect.NewRequest(&workspacev1.ListWorksRequest{
		Type: &typeFilter,
	}))
	if err != nil || len(filtered.Msg.GetItems()) != 1 ||
		filtered.Msg.GetItems()[0].GetId() != otherResp.Msg.GetWork().GetId() {
		t.Fatalf("ListWorks type filter = %+v err=%v", filtered, err)
	}
	searched, err := owner.client.ListWorks(ctx, connect.NewRequest(&workspacev1.ListWorksRequest{
		Search: "100%",
	}))
	if err != nil || len(searched.Msg.GetItems()) != 1 ||
		searched.Msg.GetItems()[0].GetId() != otherResp.Msg.GetWork().GetId() {
		t.Fatalf("ListWorks search = %+v err=%v", searched, err)
	}
	_, err = owner.client.ListWorks(ctx, connect.NewRequest(&workspacev1.ListWorksRequest{Limit: 101}))
	requireCode(t, err, connect.CodeInvalidArgument)
	outsiderList, err := outsider.client.ListWorks(ctx, connect.NewRequest(&workspacev1.ListWorksRequest{}))
	if err != nil || len(outsiderList.Msg.GetItems()) != 0 {
		t.Fatalf("outsider ListWorks = %+v err=%v", outsiderList, err)
	}
	_, err = unauthenticated.client.ListWorks(ctx, connect.NewRequest(&workspacev1.ListWorksRequest{}))
	requireCode(t, err, connect.CodeUnauthenticated)

	// Soft delete / restore / purge.
	deleteResp, err := owner.client.DeleteWork(ctx, connect.NewRequest(&workspacev1.DeleteWorkRequest{
		Id: work.GetId(),
	}))
	if err != nil || !deleteResp.Msg.GetDeleted() {
		t.Fatalf("DeleteWork = %+v err=%v", deleteResp, err)
	}
	_, err = owner.client.GetWork(ctx, connect.NewRequest(&workspacev1.GetWorkRequest{Id: work.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.DeleteWork(ctx, connect.NewRequest(&workspacev1.DeleteWorkRequest{Id: work.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	restoreResp, err := owner.client.RestoreWork(ctx, connect.NewRequest(&workspacev1.RestoreWorkRequest{
		Id: work.GetId(),
	}))
	if err != nil || restoreResp.Msg.GetWork().GetId() != work.GetId() ||
		restoreResp.Msg.GetWork().GetDeletedAt() != nil {
		t.Fatalf("RestoreWork = %+v err=%v", restoreResp, err)
	}
	if got, err := owner.client.GetWork(ctx, connect.NewRequest(&workspacev1.GetWorkRequest{
		Id: work.GetId(),
	})); err != nil || got.Msg.GetWork().GetId() != work.GetId() {
		t.Fatalf("GetWork after restore = %+v err=%v", got, err)
	}
	purgeResp, err := owner.client.PurgeWork(ctx, connect.NewRequest(&workspacev1.PurgeWorkRequest{
		Id: work.GetId(),
	}))
	if err != nil || !purgeResp.Msg.GetPurged() {
		t.Fatalf("PurgeWork = %+v err=%v", purgeResp, err)
	}
	_, err = owner.client.GetWork(ctx, connect.NewRequest(&workspacev1.GetWorkRequest{Id: work.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	if got := countRows(t, "work_versions", "work_id = $1", work.GetId()); got != 0 {
		t.Fatalf("work_versions after purge = %d, want 0", got)
	}
}
