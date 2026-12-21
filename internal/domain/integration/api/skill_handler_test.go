package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration/integrationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

func skillRPCCalls(
	t *testing.T,
	ctx context.Context,
	client integrationv1connect.SkillServiceClient,
) map[string]func() error {
	return map[string]func() error{
		"CreateSkill": func() error {
			_, err := client.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
				Name: "skill", Description: "Skill description",
			}))
			return err
		},
		"GetSkill": func() error {
			_, err := client.GetSkill(ctx, connect.NewRequest(&integrationv1.GetSkillRequest{
				Id: strPtr("skl_missing"),
			}))
			return err
		},
		"ListSkills": func() error {
			_, err := client.ListSkills(ctx, connect.NewRequest(&integrationv1.ListSkillsRequest{}))
			return err
		},
		"UpdateSkill": func() error {
			_, err := client.UpdateSkill(ctx, connect.NewRequest(&integrationv1.UpdateSkillRequest{
				Id:       "skl_missing",
				Manifest: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"name": "x"})},
			}))
			return err
		},
		"DeleteSkill": func() error {
			_, err := client.DeleteSkill(ctx, connect.NewRequest(&integrationv1.DeleteSkillRequest{
				Id: "skl_missing",
			}))
			return err
		},
		"PublishSkillVersion": func() error {
			_, err := client.PublishSkillVersion(ctx, connect.NewRequest(
				&integrationv1.PublishSkillVersionRequest{SkillId: "skl_missing", Content: "body"}))
			return err
		},
		"ListSkillVersions": func() error {
			_, err := client.ListSkillVersions(ctx, connect.NewRequest(
				&integrationv1.ListSkillVersionsRequest{SkillId: "skl_missing"}))
			return err
		},
		"GetSkillVersion": func() error {
			_, err := client.GetSkillVersion(ctx, connect.NewRequest(
				&integrationv1.GetSkillVersionRequest{SkillId: "skl_missing", Version: 1}))
			return err
		},
		"BindAgentSkill": func() error {
			_, err := client.BindAgentSkill(ctx, connect.NewRequest(
				&integrationv1.BindAgentSkillRequest{AgentId: "agt_missing", SkillId: "skl_missing"}))
			return err
		},
		"UnbindAgentSkill": func() error {
			_, err := client.UnbindAgentSkill(ctx, connect.NewRequest(
				&integrationv1.UnbindAgentSkillRequest{AgentId: "agt_missing", SkillId: "skl_missing"}))
			return err
		},
		"ListAgentSkillBindings": func() error {
			_, err := client.ListAgentSkillBindings(ctx, connect.NewRequest(
				&integrationv1.ListAgentSkillBindingsRequest{AgentId: "agt_missing"}))
			return err
		},
	}
}

func TestSkillHandlerAuthAndNilDB(t *testing.T) {
	ctx := testContext(t)
	t.Run("missing actor", func(t *testing.T) {
		server := startIntegrationServer(t, pgtest.DB, nil)
		for name, call := range skillRPCCalls(t, ctx, server.skill) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
	t.Run("anonymous", func(t *testing.T) {
		server := startIntegrationServer(t, pgtest.DB, testAnonymousActor(t))
		for name, call := range skillRPCCalls(t, ctx, server.skill) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
	t.Run("nil db", func(t *testing.T) {
		server := startIntegrationServer(t, nil, testActor(t, "alice", ""))
		for name, call := range skillRPCCalls(t, ctx, server.skill) {
			t.Run(name, func(t *testing.T) {
				requireGenericInternal(t, call())
			})
		}
	})
}

func TestSkillHandlerLibraryAndAgentOwnedLifecycle(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertAgent(t, "agt_a_personal", "alice", nil, "private")
	insertAgent(t, "agt_b_personal", "bob", nil, "private")
	insertAgent(t, "agt_ws_pub", "alice", strPtr(wsOne), "public")
	insertAgent(t, "agt_ws_priv", "alice", strPtr(wsOne), "private")
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "viewer")
	ctx := testContext(t)
	clockNow := time.Date(2026, 12, 20, 16, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clockNow })}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)
	aliceWS := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bobWS := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	carolWS := startIntegrationServer(t, pgtest.DB, testActor(t, "carol", wsOne), opts...)

	created, err := alice.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		Name:        "review",
		Description: "Review pull requests",
		Manifest:    mustStruct(t, map[string]any{"name": "review", "description": "Review PRs"}),
		Content:     strPtr("# Review\n\nCheck tests."),
		EditorData:  mustStruct(t, map[string]any{"theme": "light"}),
		Resources:   mustStruct(t, map[string]any{"scripts/check.sh": map[string]any{"fileHash": "h1", "size": 1}}),
	}))
	if err != nil {
		t.Fatalf("CreateSkill: %v", err)
	}
	skill := created.Msg.GetSkill()
	if !strings.HasPrefix(skill.GetId(), "skl_") || len(skill.GetId()) != 16 ||
		skill.GetUserId() != "alice" || skill.GetName() != "review" ||
		skill.GetDescription() != "Review pull requests" ||
		!strings.HasPrefix(skill.GetIdentifier(), "user.") ||
		skill.GetSource() != integrationv1.SkillSource_SKILL_SOURCE_USER ||
		skill.GetVisibility() != integrationv1.SkillVisibility_SKILL_VISIBILITY_PUBLIC ||
		skill.GetContent() != "# Review\n\nCheck tests." || skill.OwnerAgentId != nil ||
		skill.WorkspaceId != nil || skill.LatestVersion != nil ||
		created.Msg.GetVersion() != nil || skill.GetManifest().AsMap()["name"] != "review" ||
		skill.GetResources().AsMap()["scripts/check.sh"] == nil {
		t.Fatalf("created skill = %#v", skill)
	}
	libID := skill.GetId()
	libIdentifier := skill.GetIdentifier()

	if _, err := alice.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		Name: "review", Description: "Duplicate name",
	})); err == nil {
		t.Fatal("duplicate skill name accepted")
	} else {
		requireCode(t, err, connect.CodeAlreadyExists)
	}
	if _, err := alice.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		Id: strPtr(libID), Name: "other", Description: "Duplicate id",
	})); err == nil {
		t.Fatal("duplicate skill id accepted")
	} else {
		requireCode(t, err, connect.CodeAlreadyExists)
	}
	if _, err := alice.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		Name: "", Description: "Missing name",
	})); err == nil {
		t.Fatal("missing name accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := alice.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		Name: "desc", Description: "",
	})); err == nil {
		t.Fatal("missing description accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	if _, err := bob.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		Name: "review", Description: "Bob personal review",
	})); err != nil {
		t.Fatalf("bob CreateSkill same name: %v", err)
	}

	byID, err := alice.skill.GetSkill(ctx, connect.NewRequest(&integrationv1.GetSkillRequest{
		Id: strPtr(libID),
	}))
	if err != nil || byID.Msg.GetSkill().GetId() != libID {
		t.Fatalf("GetSkill by id = %#v, %v", byID, err)
	}
	byIdentifier, err := alice.skill.GetSkill(ctx, connect.NewRequest(&integrationv1.GetSkillRequest{
		Identifier: strPtr(libIdentifier),
	}))
	if err != nil || byIdentifier.Msg.GetSkill().GetId() != libID {
		t.Fatalf("GetSkill by identifier = %#v, %v", byIdentifier, err)
	}
	byName, err := alice.skill.GetSkill(ctx, connect.NewRequest(&integrationv1.GetSkillRequest{
		Name: strPtr("REVIEW"),
	}))
	if err != nil || byName.Msg.GetSkill().GetId() != libID {
		t.Fatalf("GetSkill by name = %#v, %v", byName, err)
	}
	if _, err := alice.skill.GetSkill(ctx, connect.NewRequest(&integrationv1.GetSkillRequest{})); err == nil {
		t.Fatal("empty GetSkill selector accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := alice.skill.GetSkill(ctx, connect.NewRequest(&integrationv1.GetSkillRequest{
		Id: strPtr(libID), Name: strPtr("review"),
	})); err == nil {
		t.Fatal("ambiguous GetSkill selector accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := bob.skill.GetSkill(ctx, connect.NewRequest(&integrationv1.GetSkillRequest{
		Id: strPtr(libID),
	})); err == nil {
		t.Fatal("bob read alice's personal skill")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Patch metadata and clear nullable columns.
	clockNow = clockNow.Add(time.Minute)
	updated, err := alice.skill.UpdateSkill(ctx, connect.NewRequest(&integrationv1.UpdateSkillRequest{
		Id:          libID,
		Name:        strPtr("review-updated"),
		Description: strPtr("Updated description"),
		Identifier:  strPtr("user.review-updated"),
		Source:      0,
		Manifest:    &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"name": "review-updated"})},
		Content:     &integrationv1.NullableString{},
		EditorData:  &integrationv1.NullableStruct{},
		Resources:   &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{})},
		Upstream:    &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"repo": "lobehub/skills"})},
		Visibility:  integrationv1.SkillVisibility_SKILL_VISIBILITY_PRIVATE,
	}))
	if err != nil {
		t.Fatalf("UpdateSkill: %v", err)
	}
	patched := updated.Msg.GetSkill()
	if patched.GetName() != "review-updated" || patched.GetDescription() != "Updated description" ||
		patched.GetIdentifier() != "user.review-updated" || patched.Content != nil ||
		patched.EditorData != nil || patched.GetUpstream().AsMap()["repo"] != "lobehub/skills" ||
		patched.GetVisibility() != integrationv1.SkillVisibility_SKILL_VISIBILITY_PRIVATE ||
		patched.GetUpdatedAt().AsTime().After(clockNow.Add(time.Second)) {
		t.Fatalf("patched skill = %#v", patched)
	}
	if _, err := alice.skill.UpdateSkill(ctx, connect.NewRequest(&integrationv1.UpdateSkillRequest{
		Id: libID,
	})); err == nil {
		t.Fatal("empty UpdateSkill accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := alice.skill.UpdateSkill(ctx, connect.NewRequest(&integrationv1.UpdateSkillRequest{
		Id:       libID,
		Manifest: &integrationv1.NullableStruct{},
	})); err == nil {
		t.Fatal("clearing manifest accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := bob.skill.UpdateSkill(ctx, connect.NewRequest(&integrationv1.UpdateSkillRequest{
		Id:       libID,
		Manifest: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"x": "y"})},
	})); err == nil {
		t.Fatal("bob updated alice's personal skill")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Agent-owned skill creates version 1 atomically and mirrors agent visibility.
	clockNow = clockNow.Add(time.Minute)
	ownedResp, err := alice.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		AgentId:     strPtr("agt_a_personal"),
		Name:        "bom",
		Description: "BOM skill",
		Content:     strPtr("# BOM"),
		Note:        strPtr("first version"),
		Origin:      mustStruct(t, map[string]any{"kind": "editor"}),
	}))
	if err != nil {
		t.Fatalf("CreateSkill agent-owned: %v", err)
	}
	owned := ownedResp.Msg.GetSkill()
	ownedVersion := ownedResp.Msg.GetVersion()
	if owned.GetOwnerAgentId() != "agt_a_personal" ||
		owned.GetIdentifier() != "agent-skills:bom" ||
		owned.GetVisibility() != integrationv1.SkillVisibility_SKILL_VISIBILITY_PRIVATE ||
		owned.LatestVersion == nil || owned.GetLatestVersion() != 1 ||
		ownedVersion == nil || ownedVersion.GetVersion() != 1 ||
		ownedVersion.GetContent() != "# BOM" || ownedVersion.GetNote() != "first version" ||
		ownedVersion.GetOrigin().AsMap()["kind"] != "editor" {
		t.Fatalf("owned skill = %#v, version = %#v", owned, ownedVersion)
	}
	if _, err := alice.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		AgentId: strPtr("agt_a_personal"), Name: "BadName", Description: "Bad",
	})); err == nil {
		t.Fatal("invalid agent skill name accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := alice.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		AgentId: strPtr("agt_a_personal"), Name: "bom", Description: "Duplicate",
	})); err == nil {
		t.Fatal("duplicate agent-owned name accepted")
	} else {
		requireCode(t, err, connect.CodeAlreadyExists)
	}
	if _, err := bob.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		AgentId: strPtr("agt_a_personal"), Name: "foreign", Description: "Foreign",
	})); err == nil {
		t.Fatal("foreign owner agent accepted")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := alice.skill.UpdateSkill(ctx, connect.NewRequest(&integrationv1.UpdateSkillRequest{
		Id:         owned.GetId(),
		Visibility: integrationv1.SkillVisibility_SKILL_VISIBILITY_PUBLIC,
	})); err == nil {
		t.Fatal("agent-owned visibility patch accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	// Create a shared name so agent context preference is visible.
	if _, err := alice.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		AgentId: strPtr("agt_a_personal"), Name: "review-updated", Description: "Agent copy",
	})); err != nil {
		t.Fatalf("create shared-name owned skill: %v", err)
	}
	libShared, err := alice.skill.GetSkill(ctx, connect.NewRequest(&integrationv1.GetSkillRequest{
		Name: strPtr("review-updated"),
	}))
	if err != nil || libShared.Msg.GetSkill().GetOwnerAgentId() != "" {
		t.Fatalf("library-preferring GetSkill = %#v, %v", libShared, err)
	}
	ownedShared, err := alice.skill.GetSkill(ctx, connect.NewRequest(&integrationv1.GetSkillRequest{
		Name: strPtr("review-updated"), AgentId: strPtr("agt_a_personal"),
	}))
	if err != nil || ownedShared.Msg.GetSkill().GetOwnerAgentId() != "agt_a_personal" {
		t.Fatalf("agent-preferring GetSkill = %#v, %v", ownedShared, err)
	}

	// Lists exclude agent-owned rows without agent context and include them with it.
	clockNow = clockNow.Add(time.Minute)
	if _, err := alice.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		Name: "summarize", Description: "Summarize text",
	})); err != nil {
		t.Fatalf("create summarize: %v", err)
	}
	libraryList, err := alice.skill.ListSkills(ctx, connect.NewRequest(
		&integrationv1.ListSkillsRequest{},
	))
	if err != nil || libraryList.Msg.GetTotal() != 2 || len(libraryList.Msg.GetItems()) != 2 ||
		libraryList.Msg.GetLimit() != 50 {
		t.Fatalf("library ListSkills = %#v, %v", libraryList, err)
	}
	for _, item := range libraryList.Msg.GetItems() {
		if item.OwnerAgentId != nil {
			t.Fatalf("agent-owned skill leaked into library list: %#v", item)
		}
	}
	agentList, err := alice.skill.ListSkills(ctx, connect.NewRequest(
		&integrationv1.ListSkillsRequest{AgentId: strPtr("agt_a_personal")},
	))
	if err != nil || agentList.Msg.GetTotal() != 4 || len(agentList.Msg.GetItems()) != 4 {
		t.Fatalf("agent ListSkills = %#v, %v", agentList, err)
	}
	ownedOnly, err := alice.skill.ListSkills(ctx, connect.NewRequest(
		&integrationv1.ListSkillsRequest{
			AgentId: strPtr("agt_a_personal"), OwnedOnly: true,
		},
	))
	if err != nil || ownedOnly.Msg.GetTotal() != 2 {
		t.Fatalf("owned-only ListSkills = %#v, %v", ownedOnly, err)
	}
	filtered, err := alice.skill.ListSkills(ctx, connect.NewRequest(
		&integrationv1.ListSkillsRequest{Source: integrationv1.SkillSource_SKILL_SOURCE_USER, Query: strPtr("UPDATED")},
	))
	if err != nil || filtered.Msg.GetTotal() != 1 ||
		filtered.Msg.GetItems()[0].GetId() != libID {
		t.Fatalf("filtered ListSkills = %#v, %v", filtered, err)
	}
	page, err := alice.skill.ListSkills(ctx, connect.NewRequest(
		&integrationv1.ListSkillsRequest{Limit: 1, Offset: 1},
	))
	if err != nil || page.Msg.GetTotal() != 2 || len(page.Msg.GetItems()) != 1 ||
		page.Msg.GetItems()[0].GetId() != libID {
		t.Fatalf("paged ListSkills = %#v, %v", page, err)
	}
	for _, req := range []*integrationv1.ListSkillsRequest{
		{Limit: 201},
		{Limit: -1},
		{Offset: -1},
		{OwnedOnly: true},
		{Source: integrationv1.SkillSource(99)},
	} {
		_, err := alice.skill.ListSkills(ctx, connect.NewRequest(req))
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := alice.skill.ListSkills(ctx, connect.NewRequest(
		&integrationv1.ListSkillsRequest{AgentId: strPtr("agt_missing")},
	)); err == nil {
		t.Fatal("missing agent ListSkills accepted")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.skill.ListSkills(ctx, connect.NewRequest(
		&integrationv1.ListSkillsRequest{AgentId: strPtr("agt_a_personal")},
	)); err == nil {
		t.Fatal("bob listed foreign agent's skills")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Workspace visibility and row manageability.
	publicSkill, err := aliceWS.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		Name: "ws-public", Description: "Workspace public",
	}))
	if err != nil || publicSkill.Msg.GetSkill().WorkspaceId == nil {
		t.Fatalf("workspace public create = %#v, %v", publicSkill, err)
	}
	publicID := publicSkill.Msg.GetSkill().GetId()
	if _, err := aliceWS.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		Name: "ws-private", Description: "Workspace private",
		Visibility: integrationv1.SkillVisibility_SKILL_VISIBILITY_PRIVATE,
	})); err != nil {
		t.Fatalf("workspace private create: %v", err)
	}
	if _, err := bobWS.skill.GetSkill(ctx, connect.NewRequest(&integrationv1.GetSkillRequest{
		Identifier: strPtr("user.ws-private"),
	})); err == nil {
		t.Fatal("bob read alice's private workspace skill")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	bobList, err := bobWS.skill.ListSkills(ctx, connect.NewRequest(&integrationv1.ListSkillsRequest{}))
	if err != nil || bobList.Msg.GetTotal() != 1 ||
		bobList.Msg.GetItems()[0].GetId() != publicID {
		t.Fatalf("bobWS ListSkills = %#v, %v", bobList, err)
	}
	aliceList, err := aliceWS.skill.ListSkills(ctx, connect.NewRequest(&integrationv1.ListSkillsRequest{}))
	if err != nil || aliceList.Msg.GetTotal() != 2 {
		t.Fatalf("aliceWS ListSkills = %#v, %v", aliceList, err)
	}
	if _, err := bobWS.skill.UpdateSkill(ctx, connect.NewRequest(&integrationv1.UpdateSkillRequest{
		Id:       publicID,
		Manifest: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"x": "y"})},
	})); err == nil {
		t.Fatal("bob modified alice's workspace skill")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}
	if _, err := bobWS.skill.DeleteSkill(ctx, connect.NewRequest(&integrationv1.DeleteSkillRequest{
		Id: publicID,
	})); err == nil {
		t.Fatal("bob deleted alice's workspace skill")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}
	if _, err := bobWS.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		Name: "bob-ws", Description: "Bob workspace skill",
	})); err != nil {
		t.Fatalf("bobWS create own skill: %v", err)
	}
	bobSkill, err := bobWS.skill.ListSkills(ctx, connect.NewRequest(&integrationv1.ListSkillsRequest{
		Query: strPtr("bob workspace"),
	}))
	if err != nil || bobSkill.Msg.GetTotal() != 1 {
		t.Fatalf("bobWS own skill list = %#v, %v", bobSkill, err)
	}
	bobSkillID := bobSkill.Msg.GetItems()[0].GetId()
	ownerPatch, err := aliceWS.skill.UpdateSkill(ctx, connect.NewRequest(&integrationv1.UpdateSkillRequest{
		Id:          bobSkillID,
		Description: strPtr("Owner patched description"),
	}))
	if err != nil || ownerPatch.Msg.GetSkill().GetUserId() != "bob" ||
		ownerPatch.Msg.GetSkill().GetDescription() != "Owner patched description" {
		t.Fatalf("owner patch bob skill = %#v, %v", ownerPatch, err)
	}

	// Agent-owned workspace skills mirror public/private agents.
	wsOwned, err := aliceWS.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		AgentId: strPtr("agt_ws_pub"), Name: "ws-agent-skill", Description: "Public agent skill",
	}))
	if err != nil || wsOwned.Msg.GetSkill().GetVisibility() != integrationv1.SkillVisibility_SKILL_VISIBILITY_PUBLIC {
		t.Fatalf("workspace agent-owned create = %#v, %v", wsOwned, err)
	}
	if _, err := bobWS.skill.GetSkill(ctx, connect.NewRequest(&integrationv1.GetSkillRequest{
		Id: strPtr(wsOwned.Msg.GetSkill().GetId()),
	})); err != nil {
		t.Fatalf("bob read public agent skill: %v", err)
	}
	wsPrivateOwned, err := aliceWS.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		AgentId: strPtr("agt_ws_priv"), Name: "ws-private-agent-skill", Description: "Private agent skill",
	}))
	if err != nil || wsPrivateOwned.Msg.GetSkill().GetVisibility() != integrationv1.SkillVisibility_SKILL_VISIBILITY_PRIVATE {
		t.Fatalf("workspace private agent-owned create = %#v, %v", wsPrivateOwned, err)
	}
	if _, err := bobWS.skill.GetSkill(ctx, connect.NewRequest(&integrationv1.GetSkillRequest{
		Id: strPtr(wsPrivateOwned.Msg.GetSkill().GetId()),
	})); err == nil {
		t.Fatal("bob read private agent skill")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bobWS.skill.CreateSkill(ctx, connect.NewRequest(&integrationv1.CreateSkillRequest{
		AgentId: strPtr("agt_ws_priv"), Name: "bob-private-agent", Description: "No access",
	})); err == nil {
		t.Fatal("bob created skill on alice's private agent")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Versions: publish, staleness, listing, reads, scope and validation.
	clockNow = clockNow.Add(time.Minute)
	published, err := alice.skill.PublishSkillVersion(ctx, connect.NewRequest(
		&integrationv1.PublishSkillVersionRequest{
			SkillId:     libID,
			BaseVersion: int32Ptr(0),
			Content:     "v1 body",
			Manifest:    mustStruct(t, map[string]any{"name": "review-updated"}),
			Resources:   mustStruct(t, map[string]any{}),
			Note:        strPtr("published v1"),
			Origin:      mustStruct(t, map[string]any{"kind": "editor"}),
		},
	))
	if err != nil {
		t.Fatalf("PublishSkillVersion v1: %v", err)
	}
	if published.Msg.GetSkill().GetLatestVersion() != 1 ||
		published.Msg.GetSkill().GetContent() != "v1 body" ||
		published.Msg.GetVersion().GetVersion() != 1 ||
		published.Msg.GetVersion().GetNote() != "published v1" {
		t.Fatalf("published v1 = %#v", published.Msg)
	}
	clockNow = clockNow.Add(time.Minute)
	published2, err := alice.skill.PublishSkillVersion(ctx, connect.NewRequest(
		&integrationv1.PublishSkillVersionRequest{
			SkillId:     libID,
			BaseVersion: int32Ptr(1),
			Content:     "v2 body",
			Description: strPtr("Second description"),
			Manifest:    mustStruct(t, map[string]any{"name": "review-updated", "version": "2"}),
			Resources:   mustStruct(t, map[string]any{}),
			Note:        strPtr("published v2"),
		},
	))
	if err != nil || published2.Msg.GetSkill().GetLatestVersion() != 2 ||
		published2.Msg.GetSkill().GetDescription() != "Second description" ||
		published2.Msg.GetVersion().GetVersion() != 2 {
		t.Fatalf("published v2 = %#v, %v", published2, err)
	}
	if _, err := alice.skill.PublishSkillVersion(ctx, connect.NewRequest(
		&integrationv1.PublishSkillVersionRequest{
			SkillId:     libID,
			BaseVersion: int32Ptr(1),
			Content:     "stale",
		},
	)); err == nil {
		t.Fatal("stale publish accepted")
	} else {
		requireCode(t, err, connect.CodeFailedPrecondition)
	}
	for _, req := range []*integrationv1.PublishSkillVersionRequest{
		{SkillId: libID, Content: " "},
		{SkillId: libID, Content: "body", Description: strPtr(" ")},
		{SkillId: libID, Content: "body", BaseVersion: int32Ptr(-1)},
	} {
		_, err := alice.skill.PublishSkillVersion(ctx, connect.NewRequest(req))
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := alice.skill.PublishSkillVersion(ctx, connect.NewRequest(
		&integrationv1.PublishSkillVersionRequest{SkillId: "skl_missing", Content: "body"},
	)); err == nil {
		t.Fatal("publish to missing skill accepted")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.skill.PublishSkillVersion(ctx, connect.NewRequest(
		&integrationv1.PublishSkillVersionRequest{SkillId: libID, Content: "body"},
	)); err == nil {
		t.Fatal("bob published to alice's skill")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	versions, err := alice.skill.ListSkillVersions(ctx, connect.NewRequest(
		&integrationv1.ListSkillVersionsRequest{SkillId: libID},
	))
	if err != nil || len(versions.Msg.GetItems()) != 2 ||
		versions.Msg.GetItems()[0].GetVersion() != 2 ||
		versions.Msg.GetItems()[1].GetVersion() != 1 {
		t.Fatalf("ListSkillVersions = %#v, %v", versions, err)
	}
	version1, err := alice.skill.GetSkillVersion(ctx, connect.NewRequest(
		&integrationv1.GetSkillVersionRequest{SkillId: libID, Version: 1},
	))
	if err != nil || version1.Msg.GetVersion().GetContent() != "v1 body" ||
		version1.Msg.GetVersion().GetNote() != "published v1" {
		t.Fatalf("GetSkillVersion 1 = %#v, %v", version1, err)
	}
	for _, req := range []*integrationv1.GetSkillVersionRequest{
		{SkillId: libID, Version: 99},
		{SkillId: "skl_missing", Version: 1},
	} {
		_, err := alice.skill.GetSkillVersion(ctx, connect.NewRequest(req))
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := alice.skill.GetSkillVersion(ctx, connect.NewRequest(
		&integrationv1.GetSkillVersionRequest{SkillId: libID, Version: 0},
	)); err == nil {
		t.Fatal("version 0 accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := bob.skill.ListSkillVersions(ctx, connect.NewRequest(
		&integrationv1.ListSkillVersionsRequest{SkillId: libID},
	)); err == nil {
		t.Fatal("bob listed alice's skill versions")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.skill.GetSkillVersion(ctx, connect.NewRequest(
		&integrationv1.GetSkillVersionRequest{SkillId: libID, Version: 1},
	)); err == nil {
		t.Fatal("bob read alice's skill version")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Bindings: latest, pinned, conflicts, scoping, unbind and cascade.
	bound, err := alice.skill.BindAgentSkill(ctx, connect.NewRequest(
		&integrationv1.BindAgentSkillRequest{AgentId: "agt_a_personal", SkillId: libID},
	))
	if err != nil {
		t.Fatalf("BindAgentSkill latest: %v", err)
	}
	binding := bound.Msg.GetBinding()
	if binding.GetAgentId() != "agt_a_personal" || binding.GetSkillId() != libID ||
		binding.GetUserId() != "alice" || binding.WorkspaceId != nil ||
		binding.GetVersionPolicy() != integrationv1.SkillBindingVersionPolicy_SKILL_BINDING_VERSION_POLICY_LATEST ||
		binding.PinnedVersion != nil {
		t.Fatalf("latest binding = %#v", binding)
	}
	clockNow = clockNow.Add(time.Minute)
	pinned, err := alice.skill.BindAgentSkill(ctx, connect.NewRequest(
		&integrationv1.BindAgentSkillRequest{
			AgentId:       "agt_a_personal",
			SkillId:       libID,
			VersionPolicy: integrationv1.SkillBindingVersionPolicy_SKILL_BINDING_VERSION_POLICY_PINNED,
			PinnedVersion: int32Ptr(1),
		},
	))
	if err != nil {
		t.Fatalf("BindAgentSkill pinned: %v", err)
	}
	if pinned.Msg.GetBinding().GetId() != binding.GetId() ||
		pinned.Msg.GetBinding().GetVersionPolicy() != integrationv1.SkillBindingVersionPolicy_SKILL_BINDING_VERSION_POLICY_PINNED ||
		pinned.Msg.GetBinding().GetPinnedVersion() != 1 {
		t.Fatalf("pinned binding = %#v", pinned.Msg.GetBinding())
	}
	if _, err := alice.skill.BindAgentSkill(ctx, connect.NewRequest(
		&integrationv1.BindAgentSkillRequest{
			AgentId:       "agt_a_personal",
			SkillId:       libID,
			VersionPolicy: integrationv1.SkillBindingVersionPolicy_SKILL_BINDING_VERSION_POLICY_PINNED,
			PinnedVersion: int32Ptr(99),
		},
	)); err == nil {
		t.Fatal("binding missing version accepted")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	for _, req := range []*integrationv1.BindAgentSkillRequest{
		{AgentId: "agt_a_personal", SkillId: libID,
			VersionPolicy: integrationv1.SkillBindingVersionPolicy_SKILL_BINDING_VERSION_POLICY_PINNED},
		{AgentId: "agt_a_personal", SkillId: libID,
			VersionPolicy: integrationv1.SkillBindingVersionPolicy(99)},
		{AgentId: "", SkillId: libID},
	} {
		_, err := alice.skill.BindAgentSkill(ctx, connect.NewRequest(req))
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := alice.skill.BindAgentSkill(ctx, connect.NewRequest(
		&integrationv1.BindAgentSkillRequest{AgentId: "agt_a_personal", SkillId: owned.GetId()},
	)); err == nil {
		t.Fatal("binding agent-owned skill accepted")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.skill.BindAgentSkill(ctx, connect.NewRequest(
		&integrationv1.BindAgentSkillRequest{AgentId: "agt_b_personal", SkillId: libID},
	)); err == nil {
		t.Fatal("bob bound alice's skill")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	bindings, err := alice.skill.ListAgentSkillBindings(ctx, connect.NewRequest(
		&integrationv1.ListAgentSkillBindingsRequest{AgentId: "agt_a_personal"},
	))
	if err != nil || len(bindings.Msg.GetItems()) != 1 ||
		bindings.Msg.GetItems()[0].GetId() != binding.GetId() {
		t.Fatalf("ListAgentSkillBindings = %#v, %v", bindings, err)
	}
	if _, err := bob.skill.ListAgentSkillBindings(ctx, connect.NewRequest(
		&integrationv1.ListAgentSkillBindingsRequest{AgentId: "agt_a_personal"},
	)); err == nil {
		t.Fatal("bob listed foreign agent bindings")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.skill.UnbindAgentSkill(ctx, connect.NewRequest(
		&integrationv1.UnbindAgentSkillRequest{AgentId: "agt_a_personal", SkillId: libID},
	)); err == nil {
		t.Fatal("bob unbound foreign agent binding")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	unbound, err := alice.skill.UnbindAgentSkill(ctx, connect.NewRequest(
		&integrationv1.UnbindAgentSkillRequest{AgentId: "agt_a_personal", SkillId: libID},
	))
	if err != nil || !unbound.Msg.GetRemoved() {
		t.Fatalf("UnbindAgentSkill = %#v, %v", unbound, err)
	}
	unboundAgain, err := alice.skill.UnbindAgentSkill(ctx, connect.NewRequest(
		&integrationv1.UnbindAgentSkillRequest{AgentId: "agt_a_personal", SkillId: libID},
	))
	if err != nil || unboundAgain.Msg.GetRemoved() {
		t.Fatalf("second UnbindAgentSkill = %#v, %v", unboundAgain, err)
	}

	// Workspace bindings, cascade delete and viewer denial.
	wsBound, err := bobWS.skill.BindAgentSkill(ctx, connect.NewRequest(
		&integrationv1.BindAgentSkillRequest{AgentId: "agt_ws_pub", SkillId: publicID},
	))
	if err != nil || wsBound.Msg.GetBinding().GetUserId() != "bob" ||
		wsBound.Msg.GetBinding().WorkspaceId == nil {
		t.Fatalf("bobWS BindAgentSkill = %#v, %v", wsBound, err)
	}
	ownerList, err := aliceWS.skill.ListAgentSkillBindings(ctx, connect.NewRequest(
		&integrationv1.ListAgentSkillBindingsRequest{AgentId: "agt_ws_pub"},
	))
	if err != nil || len(ownerList.Msg.GetItems()) != 1 ||
		ownerList.Msg.GetItems()[0].GetId() != wsBound.Msg.GetBinding().GetId() {
		t.Fatalf("owner ListAgentSkillBindings = %#v, %v", ownerList, err)
	}
	if _, err := carolWS.skill.ListSkills(ctx, connect.NewRequest(
		&integrationv1.ListSkillsRequest{},
	)); err != nil {
		t.Fatalf("viewer ListSkills: %v", err)
	}
	for name, err := range map[string]error{
		"CreateSkill": func() error {
			_, err := carolWS.skill.CreateSkill(ctx, connect.NewRequest(
				&integrationv1.CreateSkillRequest{Name: "viewer", Description: "Viewer"}))
			return err
		}(),
		"UpdateSkill": func() error {
			_, err := carolWS.skill.UpdateSkill(ctx, connect.NewRequest(
				&integrationv1.UpdateSkillRequest{
					Id:       publicID,
					Manifest: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"x": "y"})},
				}))
			return err
		}(),
		"DeleteSkill": func() error {
			_, err := carolWS.skill.DeleteSkill(ctx, connect.NewRequest(
				&integrationv1.DeleteSkillRequest{Id: publicID}))
			return err
		}(),
		"PublishSkillVersion": func() error {
			_, err := carolWS.skill.PublishSkillVersion(ctx, connect.NewRequest(
				&integrationv1.PublishSkillVersionRequest{SkillId: publicID, Content: "body"}))
			return err
		}(),
		"BindAgentSkill": func() error {
			_, err := carolWS.skill.BindAgentSkill(ctx, connect.NewRequest(
				&integrationv1.BindAgentSkillRequest{AgentId: "agt_ws_pub", SkillId: publicID}))
			return err
		}(),
		"UnbindAgentSkill": func() error {
			_, err := carolWS.skill.UnbindAgentSkill(ctx, connect.NewRequest(
				&integrationv1.UnbindAgentSkillRequest{AgentId: "agt_ws_pub", SkillId: publicID}))
			return err
		}(),
	} {
		t.Run("viewer "+name, func(t *testing.T) {
			requireCode(t, err, connect.CodePermissionDenied)
		})
	}
	if _, err := aliceWS.skill.UnbindAgentSkill(ctx, connect.NewRequest(
		&integrationv1.UnbindAgentSkillRequest{AgentId: "agt_ws_pub", SkillId: publicID},
	)); err != nil {
		t.Fatalf("owner UnbindAgentSkill: %v", err)
	}
	if _, err := bobWS.skill.BindAgentSkill(ctx, connect.NewRequest(
		&integrationv1.BindAgentSkillRequest{AgentId: "agt_ws_pub", SkillId: publicID},
	)); err != nil {
		t.Fatalf("rebind before cascade: %v", err)
	}
	deleted, err := aliceWS.skill.DeleteSkill(ctx, connect.NewRequest(
		&integrationv1.DeleteSkillRequest{Id: publicID},
	))
	if err != nil || !deleted.Msg.GetSuccess() {
		t.Fatalf("DeleteSkill public = %#v, %v", deleted, err)
	}
	if count := countRows(t,
		`SELECT count(*) FROM agent_skill_bindings WHERE skill_id = $1`, publicID); count != 0 {
		t.Fatalf("cascade bindings after DeleteSkill = %d", count)
	}
	if list, err := aliceWS.skill.ListAgentSkillBindings(ctx, connect.NewRequest(
		&integrationv1.ListAgentSkillBindingsRequest{AgentId: "agt_ws_pub"},
	)); err != nil || len(list.Msg.GetItems()) != 0 {
		t.Fatalf("bindings after cascade = %#v, %v", list, err)
	}
	if miss, err := alice.skill.DeleteSkill(ctx, connect.NewRequest(
		&integrationv1.DeleteSkillRequest{Id: "skl_missing"},
	)); err != nil || miss.Msg.GetSuccess() {
		t.Fatalf("missing DeleteSkill = %#v, %v", miss, err)
	}
}
