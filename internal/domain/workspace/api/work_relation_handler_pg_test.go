package api_test

import (
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

func TestWorkHandlerPGProjectWorksAndKnowledgeBases(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "member", "viewer", "outsider", "pmviewer", "editor"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws-api-a", "api-a", "API A", "owner")
	insertWorkspace(t, "ws-api-b", "api-b", "API B", "outsider")
	insertWorkspaceMember(t, "ws-api-a", "owner", "owner")
	insertWorkspaceMember(t, "ws-api-a", "member", "member")
	insertWorkspaceMember(t, "ws-api-a", "viewer", "viewer")
	insertWorkspaceMember(t, "ws-api-a", "pmviewer", "member")
	insertWorkspaceMember(t, "ws-api-a", "editor", "member")
	insertWorkspaceMember(t, "ws-api-b", "outsider", "owner")

	insertWorkProject(t, "prj_api_public", "ws-api-a", "owner", "public")
	insertWorkProject(t, "prj_api_private", "ws-api-a", "owner", "private")
	insertWorkProject(t, "prj_api_personal", "", "owner", "public")
	insertWorkProject(t, "prj_api_other", "ws-api-b", "outsider", "public")
	insertWorkProjectMember(t, "prj_api_public", "ws-api-a", "pmviewer", "viewer")
	insertWorkProjectMember(t, "prj_api_private", "ws-api-a", "member", "member")

	insertWorkKnowledgeBase(t, "kb_pub_owner", "ws-api-a", "owner", "public", nil, false)
	insertWorkKnowledgeBase(t, "kb_priv_owner", "ws-api-a", "owner", "private", nil, false)
	insertWorkKnowledgeBase(t, "kb_pub_member", "ws-api-a", "member", "public", nil, false)
	insertWorkKnowledgeBase(t, "kb_agent", "ws-api-a", "owner", "public", strPtr("agent"), false)
	insertWorkKnowledgeBase(t, "kb_trashed", "ws-api-a", "owner", "public", nil, true)
	insertWorkKnowledgeBase(t, "kb_other", "ws-api-b", "outsider", "public", nil, false)
	insertWorkKnowledgeBase(t, "kb_personal", "", "owner", "public", nil, false)

	ctx := workspaceTestContext(t)
	owner := startWorkServer(t, testDB, testActor(t, "owner", "ws-api-a"))
	member := startWorkServer(t, testDB, testActor(t, "member", "ws-api-a"))
	viewer := startWorkServer(t, testDB, testActor(t, "viewer", "ws-api-a"))
	outsider := startWorkServer(t, testDB, testActor(t, "outsider", "ws-api-b"))
	pmViewer := startWorkServer(t, testDB, testActor(t, "pmviewer", "ws-api-a"))
	editor := startWorkServer(t, testDB, testActor(t, "editor", "ws-api-a"))
	personal := startWorkServer(t, testDB, testActor(t, "owner", ""))

	createWork := func(server workTestServer, resourceID string, visibility workspacev1.WorkVisibility) string {
		t.Helper()
		resp, err := server.client.CreateWork(ctx, connect.NewRequest(&workspacev1.CreateWorkRequest{
			Type:           "external",
			ResourceType:   "link",
			ResourceId:     strPtr(resourceID),
			Title:          strPtr("Work " + resourceID),
			ToolName:       "createWork",
			ToolIdentifier: "lobe-work",
			Visibility:     visibility.Enum(),
		}))
		if err != nil {
			t.Fatalf("CreateWork %s: %v", resourceID, err)
		}
		return resp.Msg.GetWork().GetId()
	}
	ownerPublic := createWork(owner, "owner-public", workspacev1.WorkVisibility_WORK_VISIBILITY_PUBLIC)
	ownerPrivate := createWork(owner, "owner-private", workspacev1.WorkVisibility_WORK_VISIBILITY_PRIVATE)
	memberPrivate := createWork(member, "member-private", workspacev1.WorkVisibility_WORK_VISIBILITY_PRIVATE)
	memberPublic := createWork(member, "member-public", workspacev1.WorkVisibility_WORK_VISIBILITY_PUBLIC)
	personalWork := createWork(personal, "personal-work", workspacev1.WorkVisibility_WORK_VISIBILITY_PRIVATE)

	// ----- ProjectWork bindings -----
	addResp, err := owner.client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
		ProjectId: "prj_api_public",
		WorkId:    ownerPublic,
		SortOrder: int32Ptr(5),
	}))
	if err != nil {
		t.Fatalf("AddProjectWork: %v", err)
	}
	binding := addResp.Msg.GetBinding()
	if binding.GetId() == "" || len(binding.GetId()) != 36 ||
		binding.GetProjectId() != "prj_api_public" ||
		binding.GetWorkId() != ownerPublic ||
		binding.GetAddedByUserId() != "owner" ||
		binding.GetWorkspaceId() != "ws-api-a" ||
		binding.GetSortOrder() != 5 ||
		binding.GetWork() == nil || binding.GetWork().GetId() != ownerPublic ||
		binding.GetCreatedAt() == nil || binding.GetUpdatedAt() == nil {
		t.Fatalf("added project work = %+v", binding)
	}
	upsertResp, err := owner.client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
		ProjectId: "prj_api_public",
		WorkId:    ownerPublic,
		SortOrder: int32Ptr(9),
	}))
	if err != nil {
		t.Fatalf("re-add ProjectWork: %v", err)
	}
	if upsertResp.Msg.GetBinding().GetId() != binding.GetId() ||
		upsertResp.Msg.GetBinding().GetSortOrder() != 9 {
		t.Fatalf("upserted project work = %+v", upsertResp.Msg.GetBinding())
	}
	if _, err := owner.client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
		ProjectId: "prj_api_public", WorkId: ownerPrivate, SortOrder: int32Ptr(0),
	})); err != nil {
		t.Fatalf("owner add private work: %v", err)
	}
	if _, err := member.client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
		ProjectId: "prj_api_public", WorkId: memberPrivate, SortOrder: int32Ptr(2),
	})); err != nil {
		t.Fatalf("member add private work: %v", err)
	}
	_, err = member.client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
		ProjectId: "prj_api_public", WorkId: ownerPrivate,
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = pmViewer.client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
		ProjectId: "prj_api_public", WorkId: ownerPublic,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewer.client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
		ProjectId: "prj_api_public", WorkId: ownerPublic,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = outsider.client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
		ProjectId: "prj_api_public", WorkId: ownerPublic,
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
		ProjectId: "prj_api_missing", WorkId: ownerPublic,
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
		ProjectId: "prj_api_public", WorkId: "wk_missing",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
		ProjectId: "prj_api_public",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Private project write/read boundaries.
	if _, err := owner.client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
		ProjectId: "prj_api_private", WorkId: ownerPrivate,
	})); err != nil {
		t.Fatalf("owner add to private project: %v", err)
	}
	if _, err := member.client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
		ProjectId: "prj_api_private", WorkId: memberPublic,
	})); err != nil {
		t.Fatalf("member add to private project: %v", err)
	}
	_, err = editor.client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
		ProjectId: "prj_api_private", WorkId: memberPublic,
	}))
	requireCode(t, err, connect.CodeNotFound)

	// ListProjectWorks: visibility, order, pagination and cross-scope guards.
	ownerList, err := owner.client.ListProjectWorks(ctx, connect.NewRequest(&workspacev1.ListProjectWorksRequest{
		ProjectId: "prj_api_public",
	}))
	if err != nil || ownerList.Msg.GetTotal() != 2 || len(ownerList.Msg.GetItems()) != 2 {
		t.Fatalf("owner ListProjectWorks = %+v err=%v", ownerList, err)
	}
	if ownerList.Msg.GetItems()[0].GetWorkId() != ownerPrivate ||
		ownerList.Msg.GetItems()[1].GetWorkId() != ownerPublic ||
		ownerList.Msg.GetItems()[0].GetWork() == nil {
		t.Fatalf("owner ListProjectWorks items = %+v", ownerList.Msg.GetItems())
	}
	memberList, err := member.client.ListProjectWorks(ctx, connect.NewRequest(&workspacev1.ListProjectWorksRequest{
		ProjectId: "prj_api_public",
	}))
	if err != nil || memberList.Msg.GetTotal() != 2 || len(memberList.Msg.GetItems()) != 2 ||
		memberList.Msg.GetItems()[0].GetWorkId() != memberPrivate ||
		memberList.Msg.GetItems()[1].GetWorkId() != ownerPublic {
		t.Fatalf("member ListProjectWorks = %+v err=%v", memberList, err)
	}
	viewerList, err := viewer.client.ListProjectWorks(ctx, connect.NewRequest(&workspacev1.ListProjectWorksRequest{
		ProjectId: "prj_api_public",
	}))
	if err != nil || viewerList.Msg.GetTotal() != 1 ||
		viewerList.Msg.GetItems()[0].GetWorkId() != ownerPublic {
		t.Fatalf("viewer ListProjectWorks = %+v err=%v", viewerList, err)
	}
	paged, err := owner.client.ListProjectWorks(ctx, connect.NewRequest(&workspacev1.ListProjectWorksRequest{
		ProjectId: "prj_api_public", Limit: 1, Offset: 1,
	}))
	if err != nil || paged.Msg.GetTotal() != 2 || len(paged.Msg.GetItems()) != 1 ||
		paged.Msg.GetItems()[0].GetWorkId() != ownerPublic {
		t.Fatalf("paged ListProjectWorks = %+v err=%v", paged, err)
	}
	_, err = owner.client.ListProjectWorks(ctx, connect.NewRequest(&workspacev1.ListProjectWorksRequest{
		ProjectId: "prj_api_public", Limit: 101,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = outsider.client.ListProjectWorks(ctx, connect.NewRequest(&workspacev1.ListProjectWorksRequest{
		ProjectId: "prj_api_public",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = editor.client.ListProjectWorks(ctx, connect.NewRequest(&workspacev1.ListProjectWorksRequest{
		ProjectId: "prj_api_private",
	}))
	requireCode(t, err, connect.CodeNotFound)
	memberPrivateList, err := member.client.ListProjectWorks(ctx, connect.NewRequest(&workspacev1.ListProjectWorksRequest{
		ProjectId: "prj_api_private",
	}))
	if err != nil || memberPrivateList.Msg.GetTotal() != 1 ||
		memberPrivateList.Msg.GetItems()[0].GetWorkId() != memberPublic {
		t.Fatalf("member private project list = %+v err=%v", memberPrivateList, err)
	}

	// UpdateProjectWork and RemoveProjectWork.
	patched, err := owner.client.UpdateProjectWork(ctx, connect.NewRequest(&workspacev1.UpdateProjectWorkRequest{
		ProjectId: "prj_api_public", WorkId: ownerPublic, SortOrder: int32Ptr(3),
	}))
	if err != nil || patched.Msg.GetBinding().GetSortOrder() != 3 ||
		patched.Msg.GetBinding().GetWork().GetId() != ownerPublic {
		t.Fatalf("UpdateProjectWork = %+v err=%v", patched, err)
	}
	_, err = owner.client.UpdateProjectWork(ctx, connect.NewRequest(&workspacev1.UpdateProjectWorkRequest{
		ProjectId: "prj_api_public", WorkId: "wk_missing",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = pmViewer.client.UpdateProjectWork(ctx, connect.NewRequest(&workspacev1.UpdateProjectWorkRequest{
		ProjectId: "prj_api_public", WorkId: ownerPublic, SortOrder: int32Ptr(1),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = outsider.client.UpdateProjectWork(ctx, connect.NewRequest(&workspacev1.UpdateProjectWorkRequest{
		ProjectId: "prj_api_public", WorkId: ownerPublic, SortOrder: int32Ptr(1),
	}))
	requireCode(t, err, connect.CodeNotFound)
	removed, err := owner.client.RemoveProjectWork(ctx, connect.NewRequest(&workspacev1.RemoveProjectWorkRequest{
		ProjectId: "prj_api_public", WorkId: ownerPublic,
	}))
	if err != nil || !removed.Msg.GetRemoved() ||
		removed.Msg.GetProjectId() != "prj_api_public" ||
		removed.Msg.GetWorkId() != ownerPublic {
		t.Fatalf("RemoveProjectWork = %+v err=%v", removed, err)
	}
	_, err = owner.client.RemoveProjectWork(ctx, connect.NewRequest(&workspacev1.RemoveProjectWorkRequest{
		ProjectId: "prj_api_public", WorkId: ownerPublic,
	}))
	requireCode(t, err, connect.CodeNotFound)
	if got, err := owner.client.GetWork(ctx, connect.NewRequest(&workspacev1.GetWorkRequest{
		Id: ownerPublic,
	})); err != nil || got.Msg.GetWork().GetId() != ownerPublic {
		t.Fatalf("work must survive unbind: %+v err=%v", got, err)
	}

	// ----- ProjectKnowledgeBase bindings -----
	kbAdd, err := owner.client.AddProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.AddProjectKnowledgeBaseRequest{
			ProjectId: "prj_api_public", KnowledgeBaseId: "kb_pub_owner",
		},
	))
	if err != nil {
		t.Fatalf("AddProjectKnowledgeBase: %v", err)
	}
	kbBinding := kbAdd.Msg.GetBinding()
	if kbBinding.GetId() == "" || len(kbBinding.GetId()) != 36 ||
		kbBinding.GetProjectId() != "prj_api_public" ||
		kbBinding.GetKnowledgeBaseId() != "kb_pub_owner" ||
		kbBinding.GetAddedByUserId() != "owner" ||
		kbBinding.GetWorkspaceId() != "ws-api-a" ||
		!kbBinding.GetEnabled() || kbBinding.GetSortOrder() != 0 {
		t.Fatalf("added project kb = %+v", kbBinding)
	}
	kbUpsert, err := owner.client.AddProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.AddProjectKnowledgeBaseRequest{
			ProjectId:       "prj_api_public",
			KnowledgeBaseId: "kb_pub_owner",
			Enabled:         boolPtr(false),
			SortOrder:       int32Ptr(7),
		},
	))
	if err != nil || kbUpsert.Msg.GetBinding().GetId() != kbBinding.GetId() ||
		kbUpsert.Msg.GetBinding().GetEnabled() ||
		kbUpsert.Msg.GetBinding().GetSortOrder() != 7 {
		t.Fatalf("upserted project kb = %+v err=%v", kbUpsert, err)
	}
	_, err = owner.client.AddProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.AddProjectKnowledgeBaseRequest{
			ProjectId: "prj_api_public", KnowledgeBaseId: "kb_priv_owner",
		},
	))
	requireCode(t, err, connect.CodeInvalidArgument)
	if _, err := owner.client.AddProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.AddProjectKnowledgeBaseRequest{
			ProjectId: "prj_api_private", KnowledgeBaseId: "kb_priv_owner",
		},
	)); err != nil {
		t.Fatalf("private kb on private project: %v", err)
	}
	for _, kbID := range []string{"kb_agent", "kb_trashed", "kb_other", "kb_missing"} {
		_, err = owner.client.AddProjectKnowledgeBase(ctx, connect.NewRequest(
			&workspacev1.AddProjectKnowledgeBaseRequest{
				ProjectId: "prj_api_public", KnowledgeBaseId: kbID,
			},
		))
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := member.client.AddProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.AddProjectKnowledgeBaseRequest{
			ProjectId: "prj_api_public", KnowledgeBaseId: "kb_pub_member",
		},
	)); err != nil {
		t.Fatalf("member add kb: %v", err)
	}
	if _, err := member.client.AddProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.AddProjectKnowledgeBaseRequest{
			ProjectId: "prj_api_private", KnowledgeBaseId: "kb_pub_member",
		},
	)); err != nil {
		t.Fatalf("member add kb to private project: %v", err)
	}
	_, err = pmViewer.client.AddProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.AddProjectKnowledgeBaseRequest{
			ProjectId: "prj_api_public", KnowledgeBaseId: "kb_pub_owner",
		},
	))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewer.client.AddProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.AddProjectKnowledgeBaseRequest{
			ProjectId: "prj_api_public", KnowledgeBaseId: "kb_pub_owner",
		},
	))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = outsider.client.AddProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.AddProjectKnowledgeBaseRequest{
			ProjectId: "prj_api_public", KnowledgeBaseId: "kb_pub_owner",
		},
	))
	requireCode(t, err, connect.CodeNotFound)

	kbList, err := owner.client.ListProjectKnowledgeBases(ctx, connect.NewRequest(
		&workspacev1.ListProjectKnowledgeBasesRequest{ProjectId: "prj_api_public"},
	))
	if err != nil || kbList.Msg.GetTotal() != 2 || len(kbList.Msg.GetItems()) != 2 {
		t.Fatalf("owner ListProjectKnowledgeBases = %+v err=%v", kbList, err)
	}
	if kbList.Msg.GetItems()[0].GetKnowledgeBaseId() != "kb_pub_member" ||
		kbList.Msg.GetItems()[1].GetKnowledgeBaseId() != "kb_pub_owner" {
		t.Fatalf("owner kb list order = %+v", kbList.Msg.GetItems())
	}
	kbPaged, err := owner.client.ListProjectKnowledgeBases(ctx, connect.NewRequest(
		&workspacev1.ListProjectKnowledgeBasesRequest{
			ProjectId: "prj_api_public", Limit: 1, Offset: 1,
		},
	))
	if err != nil || kbPaged.Msg.GetTotal() != 2 || len(kbPaged.Msg.GetItems()) != 1 ||
		kbPaged.Msg.GetItems()[0].GetKnowledgeBaseId() != "kb_pub_owner" {
		t.Fatalf("paged kb list = %+v err=%v", kbPaged, err)
	}
	viewerKBList, err := viewer.client.ListProjectKnowledgeBases(ctx, connect.NewRequest(
		&workspacev1.ListProjectKnowledgeBasesRequest{ProjectId: "prj_api_public"},
	))
	if err != nil || viewerKBList.Msg.GetTotal() != 2 {
		t.Fatalf("viewer kb list = %+v err=%v", viewerKBList, err)
	}
	_, err = outsider.client.ListProjectKnowledgeBases(ctx, connect.NewRequest(
		&workspacev1.ListProjectKnowledgeBasesRequest{ProjectId: "prj_api_public"},
	))
	requireCode(t, err, connect.CodeNotFound)
	_, err = viewer.client.ListProjectKnowledgeBases(ctx, connect.NewRequest(
		&workspacev1.ListProjectKnowledgeBasesRequest{ProjectId: "prj_api_private"},
	))
	requireCode(t, err, connect.CodeNotFound)
	memberPrivateKBList, err := member.client.ListProjectKnowledgeBases(ctx, connect.NewRequest(
		&workspacev1.ListProjectKnowledgeBasesRequest{ProjectId: "prj_api_private"},
	))
	if err != nil || memberPrivateKBList.Msg.GetTotal() != 1 ||
		memberPrivateKBList.Msg.GetItems()[0].GetKnowledgeBaseId() != "kb_pub_member" {
		t.Fatalf("member private project kb list = %+v err=%v", memberPrivateKBList, err)
	}
	_, err = owner.client.ListProjectKnowledgeBases(ctx, connect.NewRequest(
		&workspacev1.ListProjectKnowledgeBasesRequest{ProjectId: "prj_api_public", Limit: 101},
	))
	requireCode(t, err, connect.CodeInvalidArgument)

	kbUpdated, err := owner.client.UpdateProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.UpdateProjectKnowledgeBaseRequest{
			ProjectId:       "prj_api_public",
			KnowledgeBaseId: "kb_pub_owner",
			Enabled:         boolPtr(true),
			SortOrder:       int32Ptr(5),
		},
	))
	if err != nil || !kbUpdated.Msg.GetBinding().GetEnabled() ||
		kbUpdated.Msg.GetBinding().GetSortOrder() != 5 {
		t.Fatalf("UpdateProjectKnowledgeBase = %+v err=%v", kbUpdated, err)
	}
	_, err = owner.client.UpdateProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.UpdateProjectKnowledgeBaseRequest{
			ProjectId: "prj_api_public", KnowledgeBaseId: "kb_missing",
		},
	))
	requireCode(t, err, connect.CodeNotFound)
	_, err = pmViewer.client.UpdateProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.UpdateProjectKnowledgeBaseRequest{
			ProjectId: "prj_api_public", KnowledgeBaseId: "kb_pub_owner",
		},
	))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = outsider.client.UpdateProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.UpdateProjectKnowledgeBaseRequest{
			ProjectId: "prj_api_public", KnowledgeBaseId: "kb_pub_owner",
		},
	))
	requireCode(t, err, connect.CodeNotFound)

	kbRemoved, err := owner.client.RemoveProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.RemoveProjectKnowledgeBaseRequest{
			ProjectId: "prj_api_public", KnowledgeBaseId: "kb_pub_member",
		},
	))
	if err != nil || !kbRemoved.Msg.GetRemoved() ||
		kbRemoved.Msg.GetKnowledgeBaseId() != "kb_pub_member" {
		t.Fatalf("RemoveProjectKnowledgeBase = %+v err=%v", kbRemoved, err)
	}
	_, err = owner.client.RemoveProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.RemoveProjectKnowledgeBaseRequest{
			ProjectId: "prj_api_public", KnowledgeBaseId: "kb_pub_member",
		},
	))
	requireCode(t, err, connect.CodeNotFound)
	if got := countRows(t, "knowledge_bases", "id = $1", "kb_pub_member"); got != 1 {
		t.Fatalf("knowledge base row after unbind = %d, want 1", got)
	}

	// ----- Personal scope isolation -----
	personalPW, err := personal.client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
		ProjectId: "prj_api_personal", WorkId: personalWork,
	}))
	if err != nil || personalPW.Msg.GetBinding().GetWorkspaceId() != "" {
		t.Fatalf("personal AddProjectWork = %+v err=%v", personalPW, err)
	}
	_, err = owner.client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
		ProjectId: "prj_api_personal", WorkId: personalWork,
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = personal.client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
		ProjectId: "prj_api_personal", WorkId: ownerPublic,
	}))
	requireCode(t, err, connect.CodeNotFound)
	personalList, err := personal.client.ListProjectWorks(ctx, connect.NewRequest(
		&workspacev1.ListProjectWorksRequest{ProjectId: "prj_api_personal"},
	))
	if err != nil || personalList.Msg.GetTotal() != 1 ||
		personalList.Msg.GetItems()[0].GetWorkId() != personalWork ||
		personalList.Msg.GetItems()[0].GetWorkspaceId() != "" {
		t.Fatalf("personal ListProjectWorks = %+v err=%v", personalList, err)
	}
	_, err = owner.client.ListProjectWorks(ctx, connect.NewRequest(
		&workspacev1.ListProjectWorksRequest{ProjectId: "prj_api_personal"},
	))
	requireCode(t, err, connect.CodeNotFound)

	if _, err := personal.client.AddProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.AddProjectKnowledgeBaseRequest{
			ProjectId: "prj_api_personal", KnowledgeBaseId: "kb_personal",
		},
	)); err != nil {
		t.Fatalf("personal AddProjectKnowledgeBase: %v", err)
	}
	_, err = owner.client.AddProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.AddProjectKnowledgeBaseRequest{
			ProjectId: "prj_api_personal", KnowledgeBaseId: "kb_personal",
		},
	))
	requireCode(t, err, connect.CodeNotFound)
	_, err = personal.client.AddProjectKnowledgeBase(ctx, connect.NewRequest(
		&workspacev1.AddProjectKnowledgeBaseRequest{
			ProjectId: "prj_api_personal", KnowledgeBaseId: "kb_pub_owner",
		},
	))
	requireCode(t, err, connect.CodeNotFound)
}
