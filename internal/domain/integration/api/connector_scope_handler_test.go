package api_test

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	integrationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration/integrationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

func validConnectorScopeRPCCalls(
	ctx context.Context,
	client integrationv1connect.ConnectorScopeServiceClient,
) map[string]func() error {
	empty := &structpb.Struct{}
	return map[string]func() error{
		"CountPrivateConnectorBindings": func() error {
			_, err := client.CountPrivateConnectorBindings(ctx, connect.NewRequest(
				&integrationv1.CountPrivateConnectorBindingsRequest{AgentId: "agent-a"}))
			return err
		},
		"ListConnectorBaseHolders": func() error {
			_, err := client.ListConnectorBaseHolders(ctx, connect.NewRequest(
				&integrationv1.ListConnectorBaseHoldersRequest{Identifier: "notion"}))
			return err
		},
		"MoveConnectorToBase": func() error {
			_, err := client.MoveConnectorToBase(ctx, connect.NewRequest(
				&integrationv1.MoveConnectorToBaseRequest{Id: missingUUID}))
			return err
		},
		"ChangeConnectorVisibility": func() error {
			_, err := client.ChangeConnectorVisibility(ctx, connect.NewRequest(
				&integrationv1.ChangeConnectorVisibilityRequest{
					Id:         missingUUID,
					Visibility: integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PUBLIC,
				}))
			return err
		},
		"ResolveConnectors": func() error {
			_, err := client.ResolveConnectors(ctx, connect.NewRequest(
				&integrationv1.ResolveConnectorsRequest{Identifiers: []string{"notion"}}))
			return err
		},
		"ResolveConnectorToolSets": func() error {
			_, err := client.ResolveConnectorToolSets(ctx, connect.NewRequest(
				&integrationv1.ResolveConnectorToolSetsRequest{}))
			return err
		},
		"ListConfigurableConnectors": func() error {
			_, err := client.ListConfigurableConnectors(ctx, connect.NewRequest(
				&integrationv1.ListConfigurableConnectorsRequest{}))
			return err
		},
		"UpdateConnectorMetadataIfContains": func() error {
			_, err := client.UpdateConnectorMetadataIfContains(ctx, connect.NewRequest(
				&integrationv1.UpdateConnectorMetadataIfContainsRequest{
					Id: missingUUID, Match: empty, Metadata: empty,
				}))
			return err
		},
		"DeleteConnectorIfMetadataContains": func() error {
			_, err := client.DeleteConnectorIfMetadataContains(ctx, connect.NewRequest(
				&integrationv1.DeleteConnectorIfMetadataContainsRequest{
					Id: missingUUID, Match: empty,
				}))
			return err
		},
	}
}

func TestConnectorScopeHandlerUnauthenticatedAnonymousAndNilDB(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	t.Run("missing actor", func(t *testing.T) {
		server := startIntegrationServer(t, pgtest.DB, nil)
		for name, call := range validConnectorScopeRPCCalls(ctx, server.connectorScope) {
			t.Run(name, func(t *testing.T) {
				connectErr := requireCode(t, call(), connect.CodeUnauthenticated)
				if connectErr.Message() != "authentication required" {
					t.Fatalf("message = %q", connectErr.Message())
				}
			})
		}
	})
	t.Run("anonymous actor", func(t *testing.T) {
		server := startIntegrationServer(t, pgtest.DB, testAnonymousActor(t))
		for name, call := range validConnectorScopeRPCCalls(ctx, server.connectorScope) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
	t.Run("nil db", func(t *testing.T) {
		server := startIntegrationServer(t, nil, testActor(t, "alice", ""))
		for name, call := range validConnectorScopeRPCCalls(ctx, server.connectorScope) {
			t.Run(name, func(t *testing.T) {
				requireGenericInternal(t, call())
			})
		}
	})
}

func connectorIDs(items []*integrationv1.Connector) map[string]bool {
	ids := make(map[string]bool, len(items))
	for _, item := range items {
		ids[item.GetId()] = true
	}
	return ids
}

func TestConnectorScopeHandlerWorkspaceOperations(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol", "dave"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "viewer")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")
	ctx := testContext(t)

	insertAgent(t, "alice-private-agent", "alice", strPtr(wsOne), "private")
	insertAgent(t, "alice-public-agent", "alice", strPtr(wsOne), "public")
	insertAgent(t, "bob-private-agent", "bob", strPtr(wsOne), "private")
	insertAgent(t, "alice-personal-agent", "alice", nil, "public")
	insertTopic(t, "topic-alice-private", "alice", "alice-private-agent", strPtr(wsOne))
	insertTopic(t, "topic-bob-private", "bob", "bob-private-agent", strPtr(wsOne))

	sharedNotion := "10000000-0000-0000-0000-000000000001"
	alicePrivateNotion := "20000000-0000-0000-0000-000000000002"
	bobPrivateNotion := "30000000-0000-0000-0000-000000000003"
	alicePersonalNotion := "40000000-0000-0000-0000-000000000004"
	wsTwoNotion := "50000000-0000-0000-0000-000000000005"
	agentOwnedFree := "60000000-0000-0000-0000-000000000006"
	agentOwnedPrivate := "70000000-0000-0000-0000-000000000007"
	mountedPrivate := "80000000-0000-0000-0000-000000000008"
	agentOwnedBlocked := "90000000-0000-0000-0000-000000000009"
	sharedBlocked := "91000000-0000-0000-0000-000000000010"
	changeable := "92000000-0000-0000-0000-000000000011"

	insertConnectorRecord(t, sharedNotion, "alice", strPtr(wsOne), nil, "notion", "public", "connected", nil)
	insertConnectorRecord(t, alicePrivateNotion, "alice", strPtr(wsOne), nil, "notion", "private", "connected", nil)
	insertConnectorRecord(t, bobPrivateNotion, "bob", strPtr(wsOne), nil, "notion", "private", "connected", nil)
	insertConnectorRecord(t, alicePersonalNotion, "alice", nil, nil, "notion", "public", "connected", nil)
	insertConnectorRecord(t, wsTwoNotion, "alice", strPtr(wsTwo), nil, "notion", "public", "connected", nil)
	insertConnectorRecord(t, agentOwnedFree, "alice", strPtr(wsOne), strPtr("alice-private-agent"),
		"free-slack", "public", "connected", nil)
	insertConnectorRecord(t, agentOwnedPrivate, "alice", strPtr(wsOne), strPtr("alice-private-agent"),
		"bound-private", "private", "connected", nil)
	insertConnectorRecord(t, mountedPrivate, "alice", strPtr(wsOne), nil, "mounted-private",
		"private", "connected", map[string]any{"mountedByAgentId": "alice-private-agent"})
	insertConnectorRecord(t, agentOwnedBlocked, "alice", strPtr(wsOne), strPtr("alice-private-agent"),
		"blocked", "public", "connected", nil)
	insertConnectorRecord(t, sharedBlocked, "alice", strPtr(wsOne), nil, "blocked", "public", "connected", nil)
	insertConnectorRecord(t, changeable, "alice", strPtr(wsOne), nil, "changeable", "private", "connected", nil)

	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne))
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", wsOne))
	carol := startIntegrationServer(t, pgtest.DB, testActor(t, "carol", wsOne))
	dave := startIntegrationServer(t, pgtest.DB, testActor(t, "dave", wsOne))
	otherWorkspace := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsTwo))
	alicePersonal := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""))

	// Private binding counts enforce agent visibility and workspace membership.
	count, err := alice.connectorScope.CountPrivateConnectorBindings(ctx, connect.NewRequest(
		&integrationv1.CountPrivateConnectorBindingsRequest{AgentId: "alice-private-agent"}))
	if err != nil || count.Msg.GetCount() != 2 {
		t.Fatalf("private binding count = %v, %v", count, err)
	}
	if _, err := bob.connectorScope.CountPrivateConnectorBindings(ctx, connect.NewRequest(
		&integrationv1.CountPrivateConnectorBindingsRequest{AgentId: "alice-private-agent"})); err == nil {
		t.Fatal("bob counted alice's private agent connectors")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if count, err := bob.connectorScope.CountPrivateConnectorBindings(ctx, connect.NewRequest(
		&integrationv1.CountPrivateConnectorBindingsRequest{AgentId: "alice-public-agent"})); err != nil || count.Msg.GetCount() != 0 {
		t.Fatalf("bob public agent count = %v, %v", count, err)
	}
	if _, err := dave.connectorScope.CountPrivateConnectorBindings(ctx, connect.NewRequest(
		&integrationv1.CountPrivateConnectorBindingsRequest{AgentId: "alice-public-agent"})); err == nil {
		t.Fatal("non-member counted private bindings")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}
	if count, err := alicePersonal.connectorScope.CountPrivateConnectorBindings(ctx, connect.NewRequest(
		&integrationv1.CountPrivateConnectorBindingsRequest{AgentId: "alice-personal-agent"})); err != nil || count.Msg.GetCount() != 0 {
		t.Fatalf("personal binding count = %v, %v", count, err)
	}
	if _, err := alice.connectorScope.CountPrivateConnectorBindings(ctx, connect.NewRequest(
		&integrationv1.CountPrivateConnectorBindingsRequest{AgentId: "missing-agent"})); err == nil {
		t.Fatal("missing agent counted")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Base holders are visibility-aware and workspace-isolated.
	holders, err := alice.connectorScope.ListConnectorBaseHolders(ctx, connect.NewRequest(
		&integrationv1.ListConnectorBaseHoldersRequest{Identifier: "notion"}))
	if err != nil || !connectorIDs(holders.Msg.GetItems())[sharedNotion] || len(holders.Msg.GetItems()) != 1 {
		t.Fatalf("default holders = %v, %v", holders, err)
	}
	privateVisibility := integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PRIVATE
	publicVisibility := integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PUBLIC
	holders, err = alice.connectorScope.ListConnectorBaseHolders(ctx, connect.NewRequest(
		&integrationv1.ListConnectorBaseHoldersRequest{
			Identifier: "notion", Visibility: &privateVisibility,
		}))
	if err != nil || len(holders.Msg.GetItems()) != 1 ||
		holders.Msg.GetItems()[0].GetId() != alicePrivateNotion {
		t.Fatalf("private holders = %v, %v", holders, err)
	}
	holders, err = bob.connectorScope.ListConnectorBaseHolders(ctx, connect.NewRequest(
		&integrationv1.ListConnectorBaseHoldersRequest{
			Identifier: "notion", Visibility: &privateVisibility,
		}))
	if err != nil || len(holders.Msg.GetItems()) != 1 ||
		holders.Msg.GetItems()[0].GetId() != bobPrivateNotion {
		t.Fatalf("bob private holders = %v, %v", holders, err)
	}
	holders, err = otherWorkspace.connectorScope.ListConnectorBaseHolders(ctx, connect.NewRequest(
		&integrationv1.ListConnectorBaseHoldersRequest{Identifier: "notion"}))
	if err != nil || len(holders.Msg.GetItems()) != 1 ||
		holders.Msg.GetItems()[0].GetId() != wsTwoNotion {
		t.Fatalf("other workspace holders = %v, %v", holders, err)
	}
	if _, err := alice.connectorScope.ListConnectorBaseHolders(ctx, connect.NewRequest(
		&integrationv1.ListConnectorBaseHoldersRequest{Identifier: "  "})); err == nil {
		t.Fatal("blank identifier accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	unspecifiedVisibility := integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_UNSPECIFIED
	if _, err := alice.connectorScope.ListConnectorBaseHolders(ctx, connect.NewRequest(
		&integrationv1.ListConnectorBaseHoldersRequest{
			Identifier: "notion", Visibility: &unspecifiedVisibility,
		})); err == nil {
		t.Fatal("unspecified visibility accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	// Move an agent-owned row into the base scope; a holder blocks it.
	moved, err := alice.connectorScope.MoveConnectorToBase(ctx, connect.NewRequest(
		&integrationv1.MoveConnectorToBaseRequest{Id: agentOwnedFree}))
	if err != nil || !moved.Msg.GetMoved() || moved.Msg.GetConnector().AgentId != nil {
		t.Fatalf("MoveConnectorToBase = %v, %v", moved, err)
	}
	if agent := queryNullableString(t,
		`SELECT agent_id FROM user_connectors WHERE id = $1::uuid`, agentOwnedFree); agent != nil {
		t.Fatalf("agent_id after move = %v", *agent)
	}
	if _, err := alice.connectorScope.MoveConnectorToBase(ctx, connect.NewRequest(
		&integrationv1.MoveConnectorToBaseRequest{Id: agentOwnedBlocked})); err == nil {
		t.Fatal("blocked move accepted")
	} else {
		requireCode(t, err, connect.CodeAlreadyExists)
	}
	for name, server := range map[string]integrationTestServer{"viewer": carol, "non-member": dave} {
		if _, err := server.connectorScope.MoveConnectorToBase(ctx, connect.NewRequest(
			&integrationv1.MoveConnectorToBaseRequest{Id: agentOwnedFree})); err == nil {
			t.Fatalf("%s moved connector", name)
		} else {
			requireCode(t, err, connect.CodePermissionDenied)
		}
	}
	if _, err := alice.connectorScope.MoveConnectorToBase(ctx, connect.NewRequest(
		&integrationv1.MoveConnectorToBaseRequest{Id: missingUUID})); err == nil {
		t.Fatal("missing connector moved")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Visibility changes are race-safe, holder-aware and creator-only.
	if _, err := alice.connectorScope.ChangeConnectorVisibility(ctx, connect.NewRequest(
		&integrationv1.ChangeConnectorVisibilityRequest{
			Id: alicePrivateNotion, Visibility: publicVisibility,
		})); err == nil {
		t.Fatal("occupied public slot accepted")
	} else {
		requireCode(t, err, connect.CodeAlreadyExists)
	}
	same, err := alice.connectorScope.ChangeConnectorVisibility(ctx, connect.NewRequest(
		&integrationv1.ChangeConnectorVisibilityRequest{
			Id: alicePrivateNotion, Visibility: privateVisibility,
		}))
	if err != nil || same.Msg.GetConnector().GetVisibility() !=
		integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PRIVATE {
		t.Fatalf("same visibility = %v, %v", same, err)
	}
	if _, err := alice.connectorScope.ChangeConnectorVisibility(ctx, connect.NewRequest(
		&integrationv1.ChangeConnectorVisibilityRequest{
			Id: agentOwnedBlocked, Visibility: privateVisibility,
		})); err == nil {
		t.Fatal("agent-owned row visibility changed")
	} else {
		requireCode(t, err, connect.CodeFailedPrecondition)
	}
	changed, err := alice.connectorScope.ChangeConnectorVisibility(ctx, connect.NewRequest(
		&integrationv1.ChangeConnectorVisibilityRequest{Id: changeable, Visibility: publicVisibility}))
	if err != nil || changed.Msg.GetConnector().GetVisibility() !=
		integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PUBLIC {
		t.Fatalf("visibility change = %v, %v", changed, err)
	}
	if _, err := bob.connectorScope.ChangeConnectorVisibility(ctx, connect.NewRequest(
		&integrationv1.ChangeConnectorVisibilityRequest{Id: changeable, Visibility: privateVisibility})); err == nil {
		t.Fatal("non-creator changed visibility")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}
	if _, err := carol.connectorScope.ChangeConnectorVisibility(ctx, connect.NewRequest(
		&integrationv1.ChangeConnectorVisibilityRequest{Id: changeable, Visibility: privateVisibility})); err == nil {
		t.Fatal("viewer changed visibility")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}

	// Resolution APIs: private agent's own topic sees owner private + personal
	// + shared rows; teammates only shared.
	resolved, err := alice.connectorScope.ResolveConnectorToolSets(ctx, connect.NewRequest(
		&integrationv1.ResolveConnectorToolSetsRequest{
			Target: &integrationv1.ConnectorRunTarget{
				AgentId: strPtr("alice-private-agent"), TopicId: strPtr("topic-alice-private"),
			},
		}))
	if err != nil {
		t.Fatalf("ResolveConnectorToolSets: %v", err)
	}
	prefixes := make(map[string]string)
	seenPrefixes := make(map[string]bool)
	for _, item := range resolved.Msg.GetItems() {
		id := item.GetConnector().GetId()
		prefixes[id] = item.GetToolIdentifier()
		if seenPrefixes[item.GetToolIdentifier()] {
			t.Fatalf("duplicate tool identifier %q", item.GetToolIdentifier())
		}
		seenPrefixes[item.GetToolIdentifier()] = true
	}
	if prefixes[alicePrivateNotion] != "notion-"+core.ConnectorRowSuffix(alicePrivateNotion) ||
		prefixes[alicePersonalNotion] != "notion-"+core.ConnectorRowSuffix(alicePersonalNotion) ||
		prefixes[sharedNotion] != "notion" {
		t.Fatalf("notion prefixes = %v", prefixes)
	}
	if prefixes[bobPrivateNotion] != "" || prefixes[wsTwoNotion] != "" {
		t.Fatalf("out-of-scope connectors resolved: %v", prefixes)
	}
	if resolvedJSON := marshalProtoString(t, resolved.Msg); strings.Contains(resolvedJSON, "credentials") {
		t.Fatalf("resolution response carries credentials field: %s", resolvedJSON)
	}

	bobResolved, err := bob.connectorScope.ResolveConnectorToolSets(ctx, connect.NewRequest(
		&integrationv1.ResolveConnectorToolSetsRequest{
			Target: &integrationv1.ConnectorRunTarget{
				AgentId: strPtr("alice-private-agent"), TopicId: strPtr("topic-alice-private"),
			},
		}))
	if err != nil {
		t.Fatalf("bob ResolveConnectorToolSets: %v", err)
	}
	bobPrefixes := make(map[string]string)
	for _, item := range bobResolved.Msg.GetItems() {
		bobPrefixes[item.GetConnector().GetId()] = item.GetToolIdentifier()
	}
	if bobPrefixes[sharedNotion] != "notion" || bobPrefixes[alicePrivateNotion] != "" ||
		bobPrefixes[alicePersonalNotion] != "" {
		t.Fatalf("bob resolved private rows: %v", bobPrefixes)
	}

	bobOwn, err := bob.connectorScope.ResolveConnectorToolSets(ctx, connect.NewRequest(
		&integrationv1.ResolveConnectorToolSetsRequest{
			Target: &integrationv1.ConnectorRunTarget{
				AgentId: strPtr("bob-private-agent"), TopicId: strPtr("topic-bob-private"),
			},
			Identifiers: []string{"notion"},
		}))
	if err != nil {
		t.Fatalf("bob own topic resolution: %v", err)
	}
	if len(bobOwn.Msg.GetItems()) != 2 {
		t.Fatalf("bob own topic items = %v", bobOwn.Msg.GetItems())
	}

	chosen, err := alice.connectorScope.ResolveConnectors(ctx, connect.NewRequest(
		&integrationv1.ResolveConnectorsRequest{
			Target: &integrationv1.ConnectorRunTarget{
				AgentId: strPtr("alice-private-agent"), TopicId: strPtr("topic-alice-private"),
			},
			Identifiers: []string{"notion"},
		}))
	if err != nil || len(chosen.Msg.GetItems()) != 1 ||
		chosen.Msg.GetItems()[0].GetId() != alicePrivateNotion {
		t.Fatalf("alice ResolveConnectors = %v, %v", chosen, err)
	}
	bobChosen, err := bob.connectorScope.ResolveConnectors(ctx, connect.NewRequest(
		&integrationv1.ResolveConnectorsRequest{
			Target: &integrationv1.ConnectorRunTarget{
				AgentId: strPtr("alice-private-agent"), TopicId: strPtr("topic-alice-private"),
			},
			Identifiers: []string{"notion"},
		}))
	if err != nil || len(bobChosen.Msg.GetItems()) != 1 ||
		bobChosen.Msg.GetItems()[0].GetId() != sharedNotion {
		t.Fatalf("bob ResolveConnectors = %v, %v", bobChosen, err)
	}

	configurable, err := alice.connectorScope.ListConfigurableConnectors(ctx, connect.NewRequest(
		&integrationv1.ListConfigurableConnectorsRequest{
			AgentId: strPtr("alice-private-agent"),
		}))
	if err != nil {
		t.Fatalf("ListConfigurableConnectors: %v", err)
	}
	configIDs := make(map[string]bool)
	for _, item := range configurable.Msg.GetItems() {
		configIDs[item.GetId()] = true
	}
	if !configIDs[alicePrivateNotion] || !configIDs[alicePersonalNotion] ||
		!configIDs[sharedNotion] || configIDs[bobPrivateNotion] || configIDs[wsTwoNotion] {
		t.Fatalf("configurable connectors = %v", configIDs)
	}
	if configurableJSON := marshalProtoString(t, configurable.Msg); strings.Contains(configurableJSON, "credentials") {
		t.Fatalf("configurable response carries credentials field: %s", configurableJSON)
	}
	sharedOnly, err := alice.connectorScope.ListConfigurableConnectors(ctx, connect.NewRequest(
		&integrationv1.ListConfigurableConnectorsRequest{}))
	if err != nil {
		t.Fatalf("agentless configurable = %v, %v", sharedOnly, err)
	}
	foundShared := false
	for _, item := range sharedOnly.Msg.GetItems() {
		if item.GetId() == sharedNotion {
			foundShared = true
		}
		if item.GetId() == alicePrivateNotion || item.GetId() == bobPrivateNotion ||
			item.GetId() == wsTwoNotion {
			t.Fatalf("agentless configurable leaked private row: %v", item)
		}
	}
	if !foundShared {
		t.Fatalf("agentless configurable missing shared connector: %v", sharedOnly.Msg.GetItems())
	}

	// Metadata guard update/delete matches only while the metadata holds.
	guardID := "93000000-0000-0000-0000-000000000012"
	insertConnectorRecord(t, guardID, "alice", strPtr(wsOne), nil, "guarded", "private", "connected",
		map[string]any{"source": "legacy", "keep": float64(1)})
	updated, err := alice.connectorScope.UpdateConnectorMetadataIfContains(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorMetadataIfContainsRequest{
			Id:       guardID,
			Match:    mustStruct(t, map[string]any{"source": "legacy"}),
			Metadata: mustStruct(t, map[string]any{"source": "updated", "keep": float64(2)}),
		}))
	if err != nil || !updated.Msg.GetUpdated() {
		t.Fatalf("UpdateConnectorMetadataIfContains = %v, %v", updated, err)
	}
	if source := queryString(t,
		`SELECT metadata ->> 'source' FROM user_connectors WHERE id = $1::uuid`, guardID); source != "updated" {
		t.Fatalf("metadata source = %q", source)
	}
	mismatch, err := alice.connectorScope.UpdateConnectorMetadataIfContains(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorMetadataIfContainsRequest{
			Id:       guardID,
			Match:    mustStruct(t, map[string]any{"source": "legacy"}),
			Metadata: mustStruct(t, map[string]any{"source": "again"}),
		}))
	if err != nil || mismatch.Msg.GetUpdated() {
		t.Fatalf("mismatched metadata update = %v, %v", mismatch, err)
	}
	if _, err := bob.connectorScope.UpdateConnectorMetadataIfContains(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorMetadataIfContainsRequest{
			Id:       guardID,
			Match:    mustStruct(t, map[string]any{"source": "updated"}),
			Metadata: mustStruct(t, map[string]any{"source": "bob"}),
		})); err == nil {
		t.Fatal("bob updated hidden connector metadata")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := carol.connectorScope.DeleteConnectorIfMetadataContains(ctx, connect.NewRequest(
		&integrationv1.DeleteConnectorIfMetadataContainsRequest{
			Id: guardID, Match: mustStruct(t, map[string]any{"source": "updated"}),
		})); err == nil {
		t.Fatal("viewer deleted connector")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}
	if _, err := alice.connectorScope.UpdateConnectorMetadataIfContains(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorMetadataIfContainsRequest{
			Id: guardID, Metadata: mustStruct(t, map[string]any{"source": "x"}),
		})); err == nil {
		t.Fatal("missing match metadata accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	deleted, err := alice.connectorScope.DeleteConnectorIfMetadataContains(ctx, connect.NewRequest(
		&integrationv1.DeleteConnectorIfMetadataContainsRequest{
			Id: guardID, Match: mustStruct(t, map[string]any{"source": "updated"}),
		}))
	if err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("DeleteConnectorIfMetadataContains = %v, %v", deleted, err)
	}
	if count := countRows(t,
		`SELECT count(*) FROM user_connectors WHERE id = $1::uuid`, guardID); count != 0 {
		t.Fatalf("guarded connector still exists: %d", count)
	}
}
