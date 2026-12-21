package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	agentv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent/agentv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func mustValue(t *testing.T, value any) *structpb.Value {
	t.Helper()
	converted, err := structpb.NewValue(value)
	if err != nil {
		t.Fatalf("structpb.NewValue: %v", err)
	}
	return converted
}

func validAgentRPCCalls(
	ctx context.Context,
	client agentv1connect.AgentServiceClient,
	ids agentRPCFixtureIDs,
) map[string]func() error {
	availableNow := &agentv1.AgentAccountCapabilities{Receive: true, Send: false}
	return map[string]func() error{
		"CreateAgent": func() error {
			_, err := client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
				Title: strPtr("Agent"),
			}))
			return err
		},
		"GetAgent": func() error {
			_, err := client.GetAgent(ctx, connect.NewRequest(&agentv1.GetAgentRequest{
				AgentId: ids.agentID,
			}))
			return err
		},
		"ResolveAgentIdBySlug": func() error {
			_, err := client.ResolveAgentIdBySlug(ctx, connect.NewRequest(&agentv1.ResolveAgentIdBySlugRequest{
				Slug: "some-slug",
			}))
			return err
		},
		"ListAgents": func() error {
			_, err := client.ListAgents(ctx, connect.NewRequest(&agentv1.ListAgentsRequest{}))
			return err
		},
		"CountAgents": func() error {
			_, err := client.CountAgents(ctx, connect.NewRequest(&agentv1.CountAgentsRequest{}))
			return err
		},
		"UpdateAgent": func() error {
			_, err := client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
				AgentId: ids.agentID,
				Title:   &agentv1.NullableString{Value: strPtr("Renamed")},
			}))
			return err
		},
		"UpdateAgentSlug": func() error {
			_, err := client.UpdateAgentSlug(ctx, connect.NewRequest(&agentv1.UpdateAgentSlugRequest{
				AgentId: ids.agentID, Slug: "new-slug",
			}))
			return err
		},
		"SetAgentVisibility": func() error {
			_, err := client.SetAgentVisibility(ctx, connect.NewRequest(&agentv1.SetAgentVisibilityRequest{
				AgentId: ids.agentID, Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
			}))
			return err
		},
		"DeleteAgent": func() error {
			_, err := client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{
				AgentId: ids.agentID,
			}))
			return err
		},
		"RestoreAgent": func() error {
			_, err := client.RestoreAgent(ctx, connect.NewRequest(&agentv1.RestoreAgentRequest{
				AgentId: ids.agentID,
			}))
			return err
		},
		"TransferAgent": func() error {
			_, err := client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
				AgentId: ids.agentID,
			}))
			return err
		},
		"TransferAgents": func() error {
			_, err := client.TransferAgents(ctx, connect.NewRequest(&agentv1.TransferAgentsRequest{
				AgentIds: []string{ids.agentID},
			}))
			return err
		},
		"DuplicateAgent": func() error {
			_, err := client.DuplicateAgent(ctx, connect.NewRequest(&agentv1.DuplicateAgentRequest{
				AgentId: ids.agentID,
			}))
			return err
		},
		"DeleteAgents": func() error {
			_, err := client.DeleteAgents(ctx, connect.NewRequest(&agentv1.DeleteAgentsRequest{
				AgentIds: []string{ids.agentID},
			}))
			return err
		},
		"PurgeAgent": func() error {
			_, err := client.PurgeAgent(ctx, connect.NewRequest(&agentv1.PurgeAgentRequest{
				AgentId: ids.agentID,
			}))
			return err
		},
		"PurgeAgents": func() error {
			_, err := client.PurgeAgents(ctx, connect.NewRequest(&agentv1.PurgeAgentsRequest{
				AgentIds: []string{ids.agentID},
			}))
			return err
		},
		"EmptyAgentTrash": func() error {
			_, err := client.EmptyAgentTrash(ctx, connect.NewRequest(&agentv1.EmptyAgentTrashRequest{}))
			return err
		},
		"CreateAgentAccount": func() error {
			_, err := client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
				AgentId:      ids.agentID,
				Kind:         agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
				Provider:     "agent-mail",
				Identifier:   "probe@mail.test",
				Capabilities: availableNow,
			}))
			return err
		},
		"GetAgentAccount": func() error {
			_, err := client.GetAgentAccount(ctx, connect.NewRequest(&agentv1.GetAgentAccountRequest{
				Id: ids.accountID,
			}))
			return err
		},
		"ListAgentAccounts": func() error {
			_, err := client.ListAgentAccounts(ctx, connect.NewRequest(&agentv1.ListAgentAccountsRequest{}))
			return err
		},
		"UpdateAgentAccount": func() error {
			_, err := client.UpdateAgentAccount(ctx, connect.NewRequest(&agentv1.UpdateAgentAccountRequest{
				Id:          ids.accountID,
				DisplayName: &agentv1.NullableString{Value: strPtr("Renamed")},
			}))
			return err
		},
		"SetAgentAccountCredential": func() error {
			_, err := client.SetAgentAccountCredential(ctx, connect.NewRequest(&agentv1.SetAgentAccountCredentialRequest{
				Id: ids.accountID,
				Credentials: &structpb.Struct{Fields: map[string]*structpb.Value{
					"token": structpb.NewStringValue("probe-token"),
				}},
			}))
			return err
		},
		"RevokeAgentAccount": func() error {
			_, err := client.RevokeAgentAccount(ctx, connect.NewRequest(&agentv1.RevokeAgentAccountRequest{
				Id: ids.accountID,
			}))
			return err
		},
		"GetBuiltinAgent": func() error {
			_, err := client.GetBuiltinAgent(ctx, connect.NewRequest(&agentv1.GetBuiltinAgentRequest{
				Slug: "verify-agent",
			}))
			return err
		},
		"CreateAgentOnly": func() error {
			_, err := client.CreateAgentOnly(ctx, connect.NewRequest(&agentv1.CreateAgentOnlyRequest{
				GroupId: "grp_probe",
				Config:  &agentv1.CreateAgentRequest{Title: strPtr("Probe")},
			}))
			return err
		},
		"AddPlatformAgent": func() error {
			_, err := client.AddPlatformAgent(ctx, connect.NewRequest(&agentv1.AddPlatformAgentRequest{
				Id: "probe",
			}))
			return err
		},
		"ListPlatformAgents": func() error {
			_, err := client.ListPlatformAgents(ctx, connect.NewRequest(&agentv1.ListPlatformAgentsRequest{}))
			return err
		},
		"UpdateAgentPinned": func() error {
			_, err := client.UpdateAgentPinned(ctx, connect.NewRequest(&agentv1.UpdateAgentPinnedRequest{
				AgentId: ids.agentID,
				Pinned:  true,
			}))
			return err
		},
		"RankAgents": func() error {
			_, err := client.RankAgents(ctx, connect.NewRequest(&agentv1.RankAgentsRequest{}))
			return err
		},
		"GetAgentDeleteImpact": func() error {
			_, err := client.GetAgentDeleteImpact(ctx, connect.NewRequest(&agentv1.GetAgentDeleteImpactRequest{
				AgentId: ids.agentID,
			}))
			return err
		},
		"GetGroupMembershipImpact": func() error {
			_, err := client.GetGroupMembershipImpact(ctx, connect.NewRequest(&agentv1.GetGroupMembershipImpactRequest{
				AgentIds: []string{ids.agentID},
			}))
			return err
		},
		"QueryAgentsBoundToDevice": func() error {
			_, err := client.QueryAgentsBoundToDevice(ctx, connect.NewRequest(&agentv1.QueryAgentsBoundToDeviceRequest{
				DeviceId: "dev_probe",
			}))
			return err
		},
		"TransferAgentOwnership": func() error {
			_, err := client.TransferAgentOwnership(ctx, connect.NewRequest(&agentv1.TransferAgentOwnershipRequest{
				RequestId: missingUUID,
			}))
			return err
		},
	}
}

type agentRPCFixtureIDs struct {
	agentID   string
	accountID string
}

func TestAgentHandlerUnauthenticatedAnonymousAndNilDB(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	ids := agentRPCFixtureIDs{
		agentID:   "agt_probe",
		accountID: "11111111-1111-1111-1111-111111111111",
	}

	t.Run("missing actor", func(t *testing.T) {
		server := startAgentServer(t, pgtest.DB, nil)
		for name, call := range validAgentRPCCalls(ctx, server.client, ids) {
			t.Run(name, func(t *testing.T) {
				connectErr := requireCode(t, call(), connect.CodeUnauthenticated)
				if connectErr.Message() != "authentication required" {
					t.Fatalf("message = %q", connectErr.Message())
				}
			})
		}
	})
	t.Run("anonymous actor", func(t *testing.T) {
		server := startAgentServer(t, pgtest.DB, testAnonymousActor(t))
		for name, call := range validAgentRPCCalls(ctx, server.client, ids) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
	t.Run("nil db", func(t *testing.T) {
		server := startAgentServer(t, nil, testActor(t, "alice", wsOne),
			api.WithClock(fixedClock(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))),
			api.WithSecretCipher(testCipher(t)),
		)
		for name, call := range validAgentRPCCalls(ctx, server.client, ids) {
			t.Run(name, func(t *testing.T) {
				requireGenericInternal(t, call())
			})
		}
	})
}

func TestAgentHandlerPersonalLifecycle(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := testContext(t)
	clock := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	clockFn := func() time.Time { return clock }
	alice := startAgentServer(t, pgtest.DB, testActor(t, "alice", ""), api.WithClock(clockFn))
	bob := startAgentServer(t, pgtest.DB, testActor(t, "bob", ""), api.WithClock(clockFn))

	created, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug:             strPtr("alpha"),
		Title:            strPtr("Alpha"),
		Name:             strPtr("Alpha Name"),
		Description:      strPtr("Alpha description"),
		Tags:             []string{"work"},
		Avatar:           strPtr("emoji:robot"),
		BackgroundColor:  strPtr("#fff"),
		Plugins:          mustValue(t, []any{"tool-a"}),
		ChatConfig:       mustValue(t, map[string]any{"historyCount": 10}),
		FewShots:         mustValue(t, []any{map[string]any{"role": "user"}}),
		Model:            strPtr("gpt-test"),
		Params:           mustValue(t, map[string]any{"temperature": 0.5}),
		Provider:         strPtr("openai"),
		SystemRole:       strPtr("You are helpful"),
		Tts:              mustValue(t, map[string]any{"voice": "alloy"}),
		ClientId:         strPtr("client-1"),
		OpeningMessage:   strPtr("Hi"),
		OpeningQuestions: []string{"What can you do?"},
		MarketIdentifier: strPtr("market-1"),
		EditorData:       mustValue(t, map[string]any{"blocks": []any{}}),
		Pinned:           boolPtr(true),
		AgencyConfig:     mustValue(t, map[string]any{"executionTarget": "auto"}),
		Metadata:         mustValue(t, map[string]any{"source": "test"}),
		Profile:          mustValue(t, map[string]any{"traits": []any{"calm"}}),
		SocietyId:        strPtr("soc-1"),
	}))
	if err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}
	agent := created.Msg.GetAgent()
	if !strings.HasPrefix(agent.GetId(), "agt_") || agent.GetUserId() != "alice" ||
		agent.WorkspaceId != nil ||
		agent.GetVisibility() != agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC ||
		agent.GetSlug() != "alpha" || agent.GetTitle() != "Alpha" ||
		agent.GetName() != "Alpha Name" || agent.GetDescription() != "Alpha description" ||
		agent.GetModel() != "gpt-test" || agent.GetProvider() != "openai" ||
		agent.GetSystemRole() != "You are helpful" || agent.GetOpeningMessage() != "Hi" ||
		agent.GetClientId() != "client-1" || agent.GetMarketIdentifier() != "market-1" ||
		agent.GetSocietyId() != "soc-1" ||
		len(agent.GetTags()) != 1 || agent.GetTags()[0] != "work" ||
		len(agent.GetOpeningQuestions()) != 1 || agent.GetOpeningQuestions()[0] != "What can you do?" ||
		agent.GetVirtual() || !agent.GetPinned() ||
		agent.GetDeletedAt() != nil || agent.IsDeleted != nil {
		t.Fatalf("created agent = %#v", agent)
	}
	if agent.GetParams().AsInterface().(map[string]any)["temperature"] != 0.5 ||
		agent.GetMetadata().AsInterface().(map[string]any)["source"] != "test" ||
		agent.GetAgencyConfig().AsInterface().(map[string]any)["executionTarget"] != "auto" ||
		agent.GetProfile().AsInterface().(map[string]any)["traits"] == nil ||
		agent.GetChatConfig().AsInterface().(map[string]any)["historyCount"] != float64(10) ||
		agent.GetPlugins().AsInterface().([]any)[0] != "tool-a" {
		t.Fatalf("created json fields = %#v", agent)
	}
	if agent.GetCreatedAt() == nil || !agent.GetCreatedAt().AsTime().Equal(clock) ||
		agent.GetUpdatedAt() == nil || !agent.GetUpdatedAt().AsTime().Equal(clock) ||
		agent.GetAccessedAt() == nil || !agent.GetAccessedAt().AsTime().Equal(clock) {
		t.Fatalf("created timestamps = %#v", agent)
	}
	agentID := agent.GetId()

	// Reserved and platform slugs are stripped and replaced by a generated
	// slug, matching AgentModel.create's stripReservedSlug.
	reserved, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("inbox"), Title: strPtr("Reserved"),
	}))
	if err != nil {
		t.Fatalf("CreateAgent reserved slug: %v", err)
	}
	if slug := reserved.Msg.GetAgent().GetSlug(); slug == "" || slug == "inbox" || slug == "alpha" {
		t.Fatalf("reserved slug result = %q", slug)
	}
	platform, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("platform:demo"), Title: strPtr("Platform"),
	}))
	if err != nil {
		t.Fatalf("CreateAgent platform slug: %v", err)
	}
	if slug := platform.Msg.GetAgent().GetSlug(); slug == "" || strings.Contains(slug, ":") {
		t.Fatalf("platform slug result = %q", slug)
	}

	// Validation and scope conflicts.
	_, err = alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("alpha"), Title: strPtr("Dup"),
	}))
	conflictErr := requireCode(t, err, connect.CodeAlreadyExists)
	if conflictErr.Message() != "agent slug already exists in this scope" {
		t.Fatalf("duplicate slug message = %q", conflictErr.Message())
	}
	_, err = alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr(strings.Repeat("x", 256)),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Description: strPtr(strings.Repeat("x", 1001)),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		AgencyConfig: mustValue(t, "not-an-object"),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Visibility: agentv1.AgentVisibility(99),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Read / cross-user isolation.
	got, err := alice.client.GetAgent(ctx, connect.NewRequest(&agentv1.GetAgentRequest{AgentId: agentID}))
	if err != nil || got.Msg.GetAgent().GetId() != agentID {
		t.Fatalf("GetAgent = %v, %v", got, err)
	}
	_, err = bob.client.GetAgent(ctx, connect.NewRequest(&agentv1.GetAgentRequest{AgentId: agentID}))
	requireCode(t, err, connect.CodeNotFound)
	bobList, err := bob.client.ListAgents(ctx, connect.NewRequest(&agentv1.ListAgentsRequest{}))
	if err != nil || len(bobList.Msg.GetItems()) != 0 || bobList.Msg.GetTotal() != 0 {
		t.Fatalf("bob ListAgents = %v, %v", bobList, err)
	}
	_, err = bob.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId: agentID, Title: &agentv1.NullableString{Value: strPtr("stolen")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{AgentId: agentID}))
	requireCode(t, err, connect.CodeNotFound)
	resolved, err := alice.client.ResolveAgentIdBySlug(ctx, connect.NewRequest(&agentv1.ResolveAgentIdBySlugRequest{Slug: "alpha"}))
	if err != nil || !resolved.Msg.GetFound() || resolved.Msg.GetAgentId() != agentID {
		t.Fatalf("ResolveAgentIdBySlug = %v, %v", resolved, err)
	}
	for _, slug := range []string{"unknown", "   "} {
		missing, err := alice.client.ResolveAgentIdBySlug(ctx, connect.NewRequest(&agentv1.ResolveAgentIdBySlugRequest{Slug: slug}))
		if err != nil || missing.Msg.GetFound() || missing.Msg.GetAgentId() != "" {
			t.Fatalf("ResolveAgentIdBySlug(%q) = %v, %v", slug, missing, err)
		}
	}
	if bobResolved, err := bob.client.ResolveAgentIdBySlug(ctx, connect.NewRequest(&agentv1.ResolveAgentIdBySlugRequest{Slug: "alpha"})); err != nil || bobResolved.Msg.GetFound() {
		t.Fatalf("bob ResolveAgentIdBySlug = %v, %v", bobResolved, err)
	}

	// Lists, filters, pagination and counts.
	clock = clock.Add(time.Second)
	if _, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("beta"), Title: strPtr("Beta"), Tags: []string{"work"},
	})); err != nil {
		t.Fatalf("create beta agent: %v", err)
	}
	insertRawAgent(t, "agt_virtual", "alice", nil, "public", "virt-slug", true)
	insertRawAgent(t, "agt_inbox", "alice", nil, "public", "inbox", true)

	listIDs := func(resp *connect.Response[agentv1.ListAgentsResponse]) []string {
		ids := make([]string, 0, len(resp.Msg.GetItems()))
		for _, item := range resp.Msg.GetItems() {
			ids = append(ids, item.GetId())
		}
		return ids
	}
	defaultList, err := alice.client.ListAgents(ctx, connect.NewRequest(&agentv1.ListAgentsRequest{}))
	if err != nil || defaultList.Msg.GetTotal() != 4 || len(defaultList.Msg.GetItems()) != 4 {
		// alpha + beta + reserved + platform are real; virtual/inbox are hidden
		t.Fatalf("default ListAgents total=%d items=%v err=%v",
			defaultList.Msg.GetTotal(), listIDs(defaultList), err)
	}
	inboxList, err := alice.client.ListAgents(ctx, connect.NewRequest(&agentv1.ListAgentsRequest{IncludeInbox: true}))
	if err != nil || inboxList.Msg.GetTotal() != 5 {
		t.Fatalf("includeInbox ListAgents = %v, %v", inboxList.Msg.GetTotal(), err)
	}
	keywordList, err := alice.client.ListAgents(ctx, connect.NewRequest(&agentv1.ListAgentsRequest{Keyword: strPtr("alpha")}))
	if err != nil || keywordList.Msg.GetTotal() != 1 || len(keywordList.Msg.GetItems()) != 1 ||
		keywordList.Msg.GetItems()[0].GetId() != agentID {
		t.Fatalf("keyword ListAgents = %v, %v", keywordList.Msg, err)
	}
	tagList, err := alice.client.ListAgents(ctx, connect.NewRequest(&agentv1.ListAgentsRequest{Tag: strPtr("work")}))
	if err != nil || tagList.Msg.GetTotal() != 2 || len(tagList.Msg.GetItems()) != 2 {
		t.Fatalf("tag ListAgents = %v, %v", tagList.Msg, err)
	}
	page, err := alice.client.ListAgents(ctx, connect.NewRequest(&agentv1.ListAgentsRequest{Limit: 1, Offset: 1}))
	if err != nil || page.Msg.GetTotal() != 4 || len(page.Msg.GetItems()) != 1 {
		t.Fatalf("paged ListAgents = %v, %v", page.Msg, err)
	}
	counted, err := alice.client.CountAgents(ctx, connect.NewRequest(&agentv1.CountAgentsRequest{Tag: strPtr("work")}))
	if err != nil || counted.Msg.GetTotal() != 2 {
		t.Fatalf("CountAgents = %v, %v", counted, err)
	}
	_, err = alice.client.ListAgents(ctx, connect.NewRequest(&agentv1.ListAgentsRequest{Limit: 101}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.ListAgents(ctx, connect.NewRequest(&agentv1.ListAgentsRequest{Offset: -1}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// UpdateAgent patch, clearing and validation.
	clock = clock.Add(time.Minute)
	updated, err := alice.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId:     agentID,
		Title:       &agentv1.NullableString{Value: strPtr("Alpha v2")},
		Description: &agentv1.NullableString{},
		Tags:        &agentv1.NullableStringList{Values: []string{"new-tag"}},
		Params:      &agentv1.NullableValue{Value: mustValue(t, map[string]any{"topP": 0.9})},
		Metadata:    &agentv1.NullableValue{Value: mustValue(t, map[string]any{"replaced": true})},
		SystemRole:  &agentv1.NullableString{Value: strPtr("New role")},
	}))
	if err != nil {
		t.Fatalf("UpdateAgent: %v", err)
	}
	updatedAgent := updated.Msg.GetAgent()
	if updatedAgent.GetTitle() != "Alpha v2" || updatedAgent.Description != nil ||
		len(updatedAgent.GetTags()) != 1 || updatedAgent.GetTags()[0] != "new-tag" ||
		updatedAgent.GetParams().AsInterface().(map[string]any)["topP"] != 0.9 ||
		updatedAgent.GetMetadata().AsInterface().(map[string]any)["replaced"] != true ||
		updatedAgent.GetSystemRole() != "New role" ||
		updatedAgent.GetUpdatedAt() == nil || !updatedAgent.GetUpdatedAt().AsTime().Equal(clock) {
		t.Fatalf("updated agent = %#v", updatedAgent)
	}
	_, err = alice.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{AgentId: agentID}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId: agentID, Title: &agentv1.NullableString{Value: strPtr(strings.Repeat("x", 256))},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// UpdateAgentSlug reasons.
	invalidSlug, err := alice.client.UpdateAgentSlug(ctx, connect.NewRequest(&agentv1.UpdateAgentSlugRequest{
		AgentId: agentID, Slug: "Bad Slug",
	}))
	if err != nil || invalidSlug.Msg.GetSuccess() ||
		invalidSlug.Msg.GetReason() != agentv1.AgentSlugUpdateReason_AGENT_SLUG_UPDATE_REASON_INVALID {
		t.Fatalf("invalid slug = %v, %v", invalidSlug, err)
	}
	reservedSlug, err := alice.client.UpdateAgentSlug(ctx, connect.NewRequest(&agentv1.UpdateAgentSlugRequest{
		AgentId: agentID, Slug: "inbox",
	}))
	if err != nil || reservedSlug.Msg.GetSuccess() ||
		reservedSlug.Msg.GetReason() != agentv1.AgentSlugUpdateReason_AGENT_SLUG_UPDATE_REASON_RESERVED ||
		reservedSlug.Msg.GetSlug() != "alpha" {
		t.Fatalf("reserved slug = %v, %v", reservedSlug, err)
	}
	takenSlug, err := alice.client.UpdateAgentSlug(ctx, connect.NewRequest(&agentv1.UpdateAgentSlugRequest{
		AgentId: agentID, Slug: "beta",
	}))
	if err != nil || takenSlug.Msg.GetSuccess() ||
		takenSlug.Msg.GetReason() != agentv1.AgentSlugUpdateReason_AGENT_SLUG_UPDATE_REASON_TAKEN ||
		takenSlug.Msg.GetSlug() != "alpha" {
		t.Fatalf("taken slug = %v, %v", takenSlug, err)
	}
	renamed, err := alice.client.UpdateAgentSlug(ctx, connect.NewRequest(&agentv1.UpdateAgentSlugRequest{
		AgentId: agentID, Slug: " GAMMA ",
	}))
	if err != nil || !renamed.Msg.GetSuccess() || renamed.Msg.GetSlug() != "gamma" {
		t.Fatalf("renamed slug = %v, %v", renamed, err)
	}
	if old, err := alice.client.ResolveAgentIdBySlug(ctx, connect.NewRequest(&agentv1.ResolveAgentIdBySlugRequest{Slug: "alpha"})); err != nil || old.Msg.GetFound() {
		t.Fatalf("old slug still resolves: %v, %v", old, err)
	}
	if fresh, err := alice.client.ResolveAgentIdBySlug(ctx, connect.NewRequest(&agentv1.ResolveAgentIdBySlugRequest{Slug: "gamma"})); err != nil || !fresh.Msg.GetFound() || fresh.Msg.GetAgentId() != agentID {
		t.Fatalf("new slug resolution = %v, %v", fresh, err)
	}

	// Builtin protection and personal visibility rejection.
	builtinRenamed, err := alice.client.UpdateAgentSlug(ctx, connect.NewRequest(&agentv1.UpdateAgentSlugRequest{
		AgentId: "agt_inbox", Slug: "renamed-inbox",
	}))
	if err != nil || builtinRenamed.Msg.GetSuccess() ||
		builtinRenamed.Msg.GetReason() != agentv1.AgentSlugUpdateReason_AGENT_SLUG_UPDATE_REASON_BUILTIN ||
		builtinRenamed.Msg.GetSlug() != "inbox" {
		t.Fatalf("builtin rename = %v, %v", builtinRenamed, err)
	}
	_, err = alice.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{AgentId: "agt_inbox"}))
	builtinDeleteErr := requireCode(t, err, connect.CodePermissionDenied)
	if builtinDeleteErr.Message() != "builtin agents cannot be deleted" {
		t.Fatalf("builtin delete message = %q", builtinDeleteErr.Message())
	}
	_, err = alice.client.SetAgentVisibility(ctx, connect.NewRequest(&agentv1.SetAgentVisibilityRequest{
		AgentId: agentID, Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	personalVisErr := requireCode(t, err, connect.CodeInvalidArgument)
	if personalVisErr.Message() != "agent visibility only applies inside a workspace" {
		t.Fatalf("personal visibility message = %q", personalVisErr.Message())
	}

	// Soft delete and restore.
	clock = clock.Add(time.Minute)
	deleted, err := alice.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{AgentId: agentID}))
	if err != nil || !deleted.Msg.GetDeleted() || deleted.Msg.GetAgentId() != agentID ||
		deleted.Msg.GetDeletedAt() == nil || !deleted.Msg.GetDeletedAt().AsTime().Equal(clock) {
		t.Fatalf("DeleteAgent = %v, %v", deleted, err)
	}
	_, err = alice.client.GetAgent(ctx, connect.NewRequest(&agentv1.GetAgentRequest{AgentId: agentID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{AgentId: agentID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.client.RestoreAgent(ctx, connect.NewRequest(&agentv1.RestoreAgentRequest{AgentId: agentID}))
	requireCode(t, err, connect.CodeNotFound)
	restored, err := alice.client.RestoreAgent(ctx, connect.NewRequest(&agentv1.RestoreAgentRequest{AgentId: agentID}))
	if err != nil || restored.Msg.GetAgent().GetId() != agentID ||
		restored.Msg.GetAgent().GetDeletedAt() != nil || restored.Msg.GetAgent().IsDeleted != nil {
		t.Fatalf("RestoreAgent = %v, %v", restored, err)
	}
	_, err = alice.client.RestoreAgent(ctx, connect.NewRequest(&agentv1.RestoreAgentRequest{AgentId: agentID}))
	requireCode(t, err, connect.CodeNotFound)
	restoredLive, err := alice.client.GetAgent(ctx, connect.NewRequest(&agentv1.GetAgentRequest{AgentId: agentID}))
	if err != nil || restoredLive.Msg.GetAgent().GetId() != agentID {
		t.Fatalf("GetAgent after restore = %v, %v", restoredLive, err)
	}

	// Explicit private visibility in personal scope is stored as given.
	privateCreated, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title:      strPtr("Private Personal"),
		Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE,
	}))
	if err != nil || privateCreated.Msg.GetAgent().GetVisibility() != agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE {
		t.Fatalf("private personal create = %v, %v", privateCreated, err)
	}
	if got := countRows(t, `SELECT count(*) FROM agents WHERE user_id = 'bob'`); got != 0 {
		t.Fatalf("bob agent count = %d, want 0", got)
	}
}

func TestAgentHandlerWorkspacePermissionsAndScope(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol", "dave", "erin", "outsider"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "member")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertWorkspaceMember(t, wsOne, "erin", "admin")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")

	ctx := testContext(t)
	clock := time.Date(2026, 12, 20, 13, 0, 0, 0, time.UTC)
	clockFn := func() time.Time { return clock }
	opts := []api.HandlerOption{api.WithClock(clockFn)}
	alice := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bob := startAgentServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	carol := startAgentServer(t, pgtest.DB, testActor(t, "carol", wsOne), opts...)
	dave := startAgentServer(t, pgtest.DB, testActor(t, "dave", wsOne), opts...)
	erin := startAgentServer(t, pgtest.DB, testActor(t, "erin", wsOne), opts...)
	outsider := startAgentServer(t, pgtest.DB, testActor(t, "outsider", wsOne), opts...)
	aliceOther := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsTwo), opts...)

	_, err := outsider.client.ListAgents(ctx, connect.NewRequest(&agentv1.ListAgentsRequest{}))
	membershipErr := requireCode(t, err, connect.CodePermissionDenied)
	if membershipErr.Message() != "workspace membership required" {
		t.Fatalf("membership message = %q", membershipErr.Message())
	}
	_, err = dave.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{Title: strPtr("Viewer")}))
	viewerErr := requireCode(t, err, connect.CodePermissionDenied)
	if viewerErr.Message() != "workspace viewers cannot perform this action" {
		t.Fatalf("viewer create message = %q", viewerErr.Message())
	}
	if viewerList, err := dave.client.ListAgents(ctx, connect.NewRequest(&agentv1.ListAgentsRequest{})); err != nil || viewerList.Msg.GetTotal() != 0 {
		t.Fatalf("viewer ListAgents = %v, %v", viewerList, err)
	}

	privCreated, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("priv-agent"), Title: strPtr("Private"), Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE,
	}))
	if err != nil {
		t.Fatalf("alice create private: %v", err)
	}
	priv := privCreated.Msg.GetAgent()
	if priv.GetWorkspaceId() != wsOne || priv.GetVisibility() != agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE ||
		priv.GetUserId() != "alice" {
		t.Fatalf("private workspace agent = %#v", priv)
	}
	agencyDefaults := priv.GetAgencyConfig().AsInterface().(map[string]any)
	for _, key := range []string{"executionTargetSelectionPolicy", "modelSelectionPolicy", "topicSharePolicy"} {
		if agencyDefaults[key] != "member" {
			t.Fatalf("workspace agency default %s = %#v", key, agencyDefaults[key])
		}
	}
	publicCreated, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("public-agent"), Title: strPtr("Public"), Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil {
		t.Fatalf("alice create public: %v", err)
	}
	publicID := publicCreated.Msg.GetAgent().GetId()
	bobCreated, err := bob.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("bob-agent"), Title: strPtr("Bob"), Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil {
		t.Fatalf("bob create: %v", err)
	}
	if bobCreated.Msg.GetAgent().GetWorkspaceId() != wsOne {
		t.Fatalf("bob workspace agent = %#v", bobCreated.Msg.GetAgent())
	}
	if list, err := alice.client.ListAgents(ctx, connect.NewRequest(&agentv1.ListAgentsRequest{})); err != nil || list.Msg.GetTotal() != 3 {
		t.Fatalf("alice workspace list total = %d, err=%v", list.Msg.GetTotal(), err)
	}
	for name, server := range map[string]agentTestServer{"bob": bob, "carol": carol} {
		list, err := server.client.ListAgents(ctx, connect.NewRequest(&agentv1.ListAgentsRequest{}))
		if err != nil || list.Msg.GetTotal() != 2 || len(list.Msg.GetItems()) != 2 {
			t.Fatalf("%s workspace list = %v, %v", name, list, err)
		}
		for _, item := range list.Msg.GetItems() {
			if item.GetId() == priv.GetId() {
				t.Fatalf("%s saw alice's private agent", name)
			}
		}
		if other, err := server.client.GetAgent(ctx, connect.NewRequest(&agentv1.GetAgentRequest{AgentId: priv.GetId()})); err == nil || other != nil {
			t.Fatalf("%s read private agent: %v, %v", name, other, err)
		} else {
			requireCode(t, err, connect.CodeNotFound)
		}
	}
	if otherList, err := aliceOther.client.ListAgents(ctx, connect.NewRequest(&agentv1.ListAgentsRequest{})); err != nil || otherList.Msg.GetTotal() != 0 {
		t.Fatalf("other workspace list = %v, %v", otherList, err)
	}
	if _, err := aliceOther.client.GetAgent(ctx, connect.NewRequest(&agentv1.GetAgentRequest{AgentId: publicID})); err != nil {
		requireCode(t, err, connect.CodeNotFound)
	} else {
		t.Fatal("other workspace read public agent")
	}

	// Edit authority: creator/owner/admin only; members and viewers denied.
	_, err = bob.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId: publicID, Title: &agentv1.NullableString{Value: strPtr("Bob Edit")},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = dave.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId: publicID, Title: &agentv1.NullableString{Value: strPtr("Viewer Edit")},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	curated, err := erin.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId: publicID, Title: &agentv1.NullableString{Value: strPtr("Curated")},
	}))
	if err != nil || curated.Msg.GetAgent().GetTitle() != "Curated" {
		t.Fatalf("admin UpdateAgent = %v, %v", curated, err)
	}
	_, err = bob.client.UpdateAgent(ctx, connect.NewRequest(&agentv1.UpdateAgentRequest{
		AgentId: priv.GetId(), Title: &agentv1.NullableString{Value: strPtr("stolen")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{AgentId: priv.GetId()}))
	requireCode(t, err, connect.CodeNotFound)

	// Visibility changes: creator-only, workspace-only, builtin forbidden.
	published, err := alice.client.SetAgentVisibility(ctx, connect.NewRequest(&agentv1.SetAgentVisibilityRequest{
		AgentId: priv.GetId(), Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil || published.Msg.GetAgent().GetVisibility() != agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC {
		t.Fatalf("publish private = %v, %v", published, err)
	}
	if seen, err := bob.client.GetAgent(ctx, connect.NewRequest(&agentv1.GetAgentRequest{AgentId: priv.GetId()})); err != nil || seen.Msg.GetAgent().GetId() != priv.GetId() {
		t.Fatalf("bob GetAgent published = %v, %v", seen, err)
	}
	_, err = bob.client.SetAgentVisibility(ctx, connect.NewRequest(&agentv1.SetAgentVisibilityRequest{
		AgentId: priv.GetId(), Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	republished, err := alice.client.SetAgentVisibility(ctx, connect.NewRequest(&agentv1.SetAgentVisibilityRequest{
		AgentId: priv.GetId(), Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE,
	}))
	if err != nil || republished.Msg.GetAgent().GetVisibility() != agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE {
		t.Fatalf("privatize = %v, %v", republished, err)
	}
	if _, err := bob.client.GetAgent(ctx, connect.NewRequest(&agentv1.GetAgentRequest{AgentId: priv.GetId()})); err != nil {
		requireCode(t, err, connect.CodeNotFound)
	} else {
		t.Fatal("bob read privatized agent")
	}

	insertRawAgent(t, "agt_inbox", "alice", strPtr(wsOne), "public", "inbox", false)
	_, err = alice.client.SetAgentVisibility(ctx, connect.NewRequest(&agentv1.SetAgentVisibilityRequest{
		AgentId: "agt_inbox", Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if visErr := requireCode(t, err, connect.CodePermissionDenied); visErr.Message() != "builtin agents cannot change visibility" {
		t.Fatalf("builtin visibility message = %q", visErr.Message())
	}
	_, err = alice.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{AgentId: "agt_inbox"}))
	requireCode(t, err, connect.CodePermissionDenied)
	builtinRenamed, err := alice.client.UpdateAgentSlug(ctx, connect.NewRequest(&agentv1.UpdateAgentSlugRequest{
		AgentId: "agt_inbox", Slug: "renamed-inbox",
	}))
	if err != nil || builtinRenamed.Msg.GetSuccess() ||
		builtinRenamed.Msg.GetReason() != agentv1.AgentSlugUpdateReason_AGENT_SLUG_UPDATE_REASON_BUILTIN {
		t.Fatalf("builtin rename = %v, %v", builtinRenamed, err)
	}

	// Delete authority and soft-delete visibility.
	_, err = bob.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{AgentId: publicID}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = dave.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{AgentId: publicID}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = aliceOther.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{AgentId: publicID}))
	requireCode(t, err, connect.CodeNotFound)
	deleted, err := erin.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{AgentId: publicID}))
	if err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("admin DeleteAgent = %v, %v", deleted, err)
	}
	if _, err := bob.client.GetAgent(ctx, connect.NewRequest(&agentv1.GetAgentRequest{AgentId: publicID})); err != nil {
		requireCode(t, err, connect.CodeNotFound)
	} else {
		t.Fatal("bob read trashed agent")
	}
	_, err = bob.client.RestoreAgent(ctx, connect.NewRequest(&agentv1.RestoreAgentRequest{AgentId: publicID}))
	requireCode(t, err, connect.CodePermissionDenied)
	restored, err := alice.client.RestoreAgent(ctx, connect.NewRequest(&agentv1.RestoreAgentRequest{AgentId: publicID}))
	if err != nil || restored.Msg.GetAgent().GetId() != publicID || restored.Msg.GetAgent().GetDeletedAt() != nil {
		t.Fatalf("creator RestoreAgent = %v, %v", restored, err)
	}
	if seen, err := bob.client.GetAgent(ctx, connect.NewRequest(&agentv1.GetAgentRequest{AgentId: publicID})); err != nil || seen.Msg.GetAgent().GetId() != publicID {
		t.Fatalf("bob GetAgent after restore = %v, %v", seen, err)
	}

	// Same slug in another workspace is independent.
	otherCreated, err := aliceOther.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Slug: strPtr("public-agent"), Title: strPtr("Other Workspace"),
		Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil || otherCreated.Msg.GetAgent().GetWorkspaceId() != wsTwo {
		t.Fatalf("other workspace create = %v, %v", otherCreated, err)
	}
	// Members cannot create accounts on another member's public agent.
	_, err = bob.client.CreateAgentAccount(ctx, connect.NewRequest(&agentv1.CreateAgentAccountRequest{
		AgentId: publicID, Kind: agentv1.AgentAccountKind_AGENT_ACCOUNT_KIND_MAIL,
		Provider: "agent-mail", Identifier: "bob-mount@mail.test",
		Capabilities: &agentv1.AgentAccountCapabilities{Receive: true, Send: true},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
}
