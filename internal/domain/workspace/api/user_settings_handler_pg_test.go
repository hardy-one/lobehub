package api_test

import (
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
)

func mustWorkspaceStruct(t *testing.T, value map[string]any) *structpb.Struct {
	t.Helper()
	converted, err := structpb.NewStruct(value)
	if err != nil {
		t.Fatalf("structpb.NewStruct: %v", err)
	}
	return converted
}

func TestWorkspaceHandlerPGUserSettingsReadMergeReplacePermissionsAndIsolation(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "member", "outsider"} {
		insertUser(t, id)
	}
	ctx := workspaceTestContext(t)
	owner := startWorkspaceServer(t, testDB, testActor(t, "owner", ""))
	member := startWorkspaceServer(t, testDB, testActor(t, "member", ""))
	outsider := startWorkspaceServer(t, testDB, testActor(t, "outsider", ""))

	ws1Resp, err := owner.client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name: "Settings One",
		Slug: "settings-one",
	}))
	if err != nil {
		t.Fatalf("create ws1: %v", err)
	}
	ws1 := ws1Resp.Msg.GetWorkspace().GetId()
	ws2Resp, err := outsider.client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name: "Settings Two",
		Slug: "settings-two",
	}))
	if err != nil {
		t.Fatalf("create ws2: %v", err)
	}
	ws2 := ws2Resp.Msg.GetWorkspace().GetId()
	if _, err := owner.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
		WorkspaceId: ws1,
		UserId:      "member",
		Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER,
	})); err != nil {
		t.Fatalf("add member to ws1: %v", err)
	}
	if _, err := outsider.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
		WorkspaceId: ws2,
		UserId:      "member",
		Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER,
	})); err != nil {
		t.Fatalf("add member to ws2: %v", err)
	}
	memberWS1 := startWorkspaceServer(t, testDB, testActor(t, "member", ws1))
	outsiderWS2 := startWorkspaceServer(t, testDB, testActor(t, "outsider", ws2))

	initial, err := member.client.GetWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.GetWorkspaceUserPreferenceRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || initial.Msg.GetPreference() == nil || len(initial.Msg.GetPreference().AsMap()) != 0 {
		t.Fatalf("initial GetWorkspaceUserPreference = %+v err=%v", initial, err)
	}

	update1, err := member.client.UpdateWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceUserPreferenceRequest{
		WorkspaceId: ws1,
		Patch: mustWorkspaceStruct(t, map[string]any{
			"sidebarGroupAssignments": map[string]any{"g1": []any{"a"}},
			"agentModelOverrides":     map[string]any{"agent1": "model1"},
			"notification": map[string]any{
				"content": map[string]any{"snippet": false},
				"email": map[string]any{
					"enabled": false,
					"items":   map[string]any{"digest": map[string]any{"daily": true}},
				},
				"im": map[string]any{
					"enabled": true,
					"platforms": map[string]any{
						"slack": map[string]any{"channel": "im", "enabled": true},
					},
				},
			},
		}),
	}))
	if err != nil {
		t.Fatalf("UpdateWorkspaceUserPreference first: %v", err)
	}
	settings := update1.Msg.GetSettings()
	if settings.GetId() == "" || settings.GetWorkspaceId() != ws1 ||
		settings.GetUserId() != "member" || settings.GetCreatedAt() == nil ||
		settings.GetUpdatedAt() == nil {
		t.Fatalf("first updated settings = %+v", settings)
	}
	rowID := settings.GetId()
	if got := settings.GetPreference().AsMap()["agentModelOverrides"].(map[string]any)["agent1"]; got != "model1" {
		t.Fatalf("first preference agentModelOverrides = %#v", settings.GetPreference().AsMap())
	}

	update2, err := member.client.UpdateWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceUserPreferenceRequest{
		WorkspaceId: ws1,
		Patch: mustWorkspaceStruct(t, map[string]any{
			"sidebarGroupAssignments": map[string]any{"g2": []any{"b"}},
			"agentModelOverrides":     map[string]any{"agent2": "model2"},
			"topLevel":                []any{"new"},
			"notification": map[string]any{
				"content": map[string]any{"preview": true},
				"email": map[string]any{
					"items": map[string]any{"digest": map[string]any{"weekly": true}},
				},
				"im": map[string]any{
					"platforms": map[string]any{
						"slack": map[string]any{"enabled": false},
					},
				},
			},
		}),
	}))
	if err != nil {
		t.Fatalf("UpdateWorkspaceUserPreference second: %v", err)
	}
	merged := update2.Msg.GetSettings().GetPreference().AsMap()
	assignments := merged["sidebarGroupAssignments"].(map[string]any)
	if _, ok := assignments["g1"]; !ok {
		t.Fatalf("merge lost g1: %#v", assignments)
	}
	if _, ok := assignments["g2"]; !ok {
		t.Fatalf("merge lost g2: %#v", assignments)
	}
	overrides := merged["agentModelOverrides"].(map[string]any)
	if overrides["agent1"] != "model1" || overrides["agent2"] != "model2" {
		t.Fatalf("agent override merge = %#v", overrides)
	}
	content := merged["notification"].(map[string]any)["content"].(map[string]any)
	if content["snippet"] != false || content["preview"] != true {
		t.Fatalf("content notification merge = %#v", content)
	}
	emailDigest := merged["notification"].(map[string]any)["email"].(map[string]any)["items"].(map[string]any)["digest"].(map[string]any)
	if emailDigest["daily"] != true || emailDigest["weekly"] != true {
		t.Fatalf("email notification merge = %#v", emailDigest)
	}
	imSlack := merged["notification"].(map[string]any)["im"].(map[string]any)["platforms"].(map[string]any)["slack"].(map[string]any)
	if imSlack["channel"] != "im" || imSlack["enabled"] != false {
		t.Fatalf("im notification merge = %#v", imSlack)
	}

	fetched, err := member.client.GetWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.GetWorkspaceUserPreferenceRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || fetched.Msg.GetPreference().AsMap()["topLevel"].([]any)[0] != "new" {
		t.Fatalf("GetWorkspaceUserPreference after merge = %+v err=%v", fetched, err)
	}

	upserted, err := member.client.UpsertWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.UpsertWorkspaceUserPreferenceRequest{
		WorkspaceId: ws1,
		Preference: mustWorkspaceStruct(t, map[string]any{
			"only":   "new",
			"nested": map[string]any{"x": 1},
		}),
	}))
	if err != nil {
		t.Fatalf("UpsertWorkspaceUserPreference: %v", err)
	}
	replaced := upserted.Msg.GetSettings()
	if replaced.GetId() != rowID || replaced.GetWorkspaceId() != ws1 ||
		replaced.GetUserId() != "member" || len(replaced.GetPreference().AsMap()) != 2 ||
		replaced.GetPreference().AsMap()["only"] != "new" {
		t.Fatalf("upserted settings = %+v", replaced)
	}
	if _, exists := replaced.GetPreference().AsMap()["agentModelOverrides"]; exists {
		t.Fatalf("upsert failed to replace old keys: %#v", replaced.GetPreference().AsMap())
	}

	ownerBefore, err := owner.client.GetWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.GetWorkspaceUserPreferenceRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || len(ownerBefore.Msg.GetPreference().AsMap()) != 0 {
		t.Fatalf("owner initial preference = %+v err=%v", ownerBefore, err)
	}
	if _, err := owner.client.UpdateWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceUserPreferenceRequest{
		WorkspaceId: ws1,
		Patch:       mustWorkspaceStruct(t, map[string]any{"ownerOnly": true}),
	})); err != nil {
		t.Fatalf("owner UpdateWorkspaceUserPreference: %v", err)
	}
	ownerAfter, err := owner.client.GetWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.GetWorkspaceUserPreferenceRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || ownerAfter.Msg.GetPreference().AsMap()["ownerOnly"] != true {
		t.Fatalf("owner preference = %+v err=%v", ownerAfter, err)
	}
	memberStill, err := member.client.GetWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.GetWorkspaceUserPreferenceRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || memberStill.Msg.GetPreference().AsMap()["only"] != "new" {
		t.Fatalf("member preference leaked owner write = %+v err=%v", memberStill, err)
	}

	ws2Initial, err := member.client.GetWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.GetWorkspaceUserPreferenceRequest{
		WorkspaceId: ws2,
	}))
	if err != nil || len(ws2Initial.Msg.GetPreference().AsMap()) != 0 {
		t.Fatalf("member ws2 initial preference = %+v err=%v", ws2Initial, err)
	}
	if _, err := member.client.UpdateWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceUserPreferenceRequest{
		WorkspaceId: ws2,
		Patch:       mustWorkspaceStruct(t, map[string]any{"workspace": "two"}),
	})); err != nil {
		t.Fatalf("member ws2 UpdateWorkspaceUserPreference: %v", err)
	}
	ws2Pref, err := member.client.GetWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.GetWorkspaceUserPreferenceRequest{
		WorkspaceId: ws2,
	}))
	if err != nil || ws2Pref.Msg.GetPreference().AsMap()["workspace"] != "two" {
		t.Fatalf("member ws2 preference = %+v err=%v", ws2Pref, err)
	}

	requireCode(t, func() error {
		_, err := outsider.client.GetWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.GetWorkspaceUserPreferenceRequest{
			WorkspaceId: ws1,
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := outsider.client.UpdateWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.UpdateWorkspaceUserPreferenceRequest{
			WorkspaceId: ws1,
			Patch:       mustWorkspaceStruct(t, map[string]any{"bad": true}),
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := outsider.client.UpsertWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.UpsertWorkspaceUserPreferenceRequest{
			WorkspaceId: ws1,
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := outsider.client.DeleteWorkspaceUserSettings(ctx, connect.NewRequest(&workspacev1.DeleteWorkspaceUserSettingsRequest{
			WorkspaceId: ws1,
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := outsiderWS2.client.GetWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.GetWorkspaceUserPreferenceRequest{
			WorkspaceId: ws1,
		}))
		return err
	}(), connect.CodeNotFound)

	scopedFallback, err := memberWS1.client.GetWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.GetWorkspaceUserPreferenceRequest{}))
	if err != nil || scopedFallback.Msg.GetPreference().AsMap()["only"] != "new" {
		t.Fatalf("scoped GetWorkspaceUserPreference = %+v err=%v", scopedFallback, err)
	}
	requireCode(t, func() error {
		_, err := memberWS1.client.GetWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.GetWorkspaceUserPreferenceRequest{
			WorkspaceId: ws2,
		}))
		return err
	}(), connect.CodeNotFound)

	forged := workspacev1connect.NewWorkspaceServiceClient(memberWS1.h2c, memberWS1.url, withRequestHeaders(map[string]string{
		"X-User-Id":      "owner",
		"X-Workspace-Id": ws2,
	}))
	forgedPref, err := forged.GetWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.GetWorkspaceUserPreferenceRequest{}))
	if err != nil || forgedPref.Msg.GetPreference().AsMap()["only"] != "new" ||
		forgedPref.Msg.GetPreference().AsMap()["workspace"] != nil {
		t.Fatalf("forged header GetWorkspaceUserPreference = %+v err=%v", forgedPref, err)
	}

	deleted, err := member.client.DeleteWorkspaceUserSettings(ctx, connect.NewRequest(&workspacev1.DeleteWorkspaceUserSettingsRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("DeleteWorkspaceUserSettings = %+v err=%v", deleted, err)
	}
	deletedAgain, err := member.client.DeleteWorkspaceUserSettings(ctx, connect.NewRequest(&workspacev1.DeleteWorkspaceUserSettingsRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || deletedAgain.Msg.GetDeleted() {
		t.Fatalf("second DeleteWorkspaceUserSettings = %+v err=%v", deletedAgain, err)
	}
	afterDelete, err := member.client.GetWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.GetWorkspaceUserPreferenceRequest{
		WorkspaceId: ws1,
	}))
	if err != nil || len(afterDelete.Msg.GetPreference().AsMap()) != 0 {
		t.Fatalf("preference after delete = %+v err=%v", afterDelete, err)
	}
	ws2AfterDelete, err := member.client.GetWorkspaceUserPreference(ctx, connect.NewRequest(&workspacev1.GetWorkspaceUserPreferenceRequest{
		WorkspaceId: ws2,
	}))
	if err != nil || ws2AfterDelete.Msg.GetPreference().AsMap()["workspace"] != "two" {
		t.Fatalf("ws2 preference affected by ws1 delete = %+v err=%v", ws2AfterDelete, err)
	}
}
