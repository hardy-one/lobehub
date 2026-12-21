package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

func scopeStoreFor(
	userID string,
	workspaceID *string,
) *store.ConnectorScopeStore {
	return store.NewConnectorScopeStore(pgtest.DB, store.ConnectorStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
	})
}

type rawConnectorRow struct {
	ID             string
	UserID         string
	WorkspaceID    *string
	AgentID        *string
	Identifier     string
	Visibility     string
	MCPServerURL   *string
	ConnectionType string
	Metadata       map[string]any
	Status         string
	IsEnabled      bool
}

func insertRawConnector(t *testing.T, row rawConnectorRow) string {
	t.Helper()
	if row.Visibility == "" {
		row.Visibility = core.ConnectorVisibilityPublic
	}
	if row.Status == "" {
		row.Status = core.ConnectorStatusConnected
	}
	if row.ConnectionType == "" {
		row.ConnectionType = core.ConnectorMCPConnectionTypeHTTP
	}
	if row.MCPServerURL == nil {
		row.MCPServerURL = strPtr("https://" + row.Identifier + ".example/mcp")
	}
	var metadata any
	if row.Metadata != nil {
		raw, err := json.Marshal(row.Metadata)
		if err != nil {
			t.Fatalf("encode metadata: %v", err)
		}
		metadata = string(raw)
	}
	var id string
	err := pgtest.DB.QueryRow(`
		INSERT INTO user_connectors (
			user_id, workspace_id, agent_id, identifier, name, source_type,
			mcp_server_url, mcp_connection_type, status, is_enabled, metadata, visibility
		) VALUES ($1, $2, $3, $4, $5, 'custom', $6, $7, $8, $9, $10::jsonb, $11)
		RETURNING id::text`,
		row.UserID, row.WorkspaceID, row.AgentID, row.Identifier, "Connector "+row.Identifier,
		row.MCPServerURL, row.ConnectionType, row.Status, row.IsEnabled, metadata, row.Visibility,
	).Scan(&id)
	if err != nil {
		t.Fatalf("insert connector %s: %v", row.Identifier, err)
	}
	return id
}

func insertRawConnectorWithID(t *testing.T, id string, row rawConnectorRow) {
	t.Helper()
	if row.Visibility == "" {
		row.Visibility = core.ConnectorVisibilityPublic
	}
	if row.Status == "" {
		row.Status = core.ConnectorStatusConnected
	}
	if row.ConnectionType == "" {
		row.ConnectionType = core.ConnectorMCPConnectionTypeHTTP
	}
	if row.MCPServerURL == nil {
		row.MCPServerURL = strPtr("https://" + row.Identifier + ".example/mcp")
	}
	var metadata any
	if row.Metadata != nil {
		raw, err := json.Marshal(row.Metadata)
		if err != nil {
			t.Fatalf("encode metadata: %v", err)
		}
		metadata = string(raw)
	}
	if _, err := pgtest.DB.Exec(`
		INSERT INTO user_connectors (
			id, user_id, workspace_id, agent_id, identifier, name, source_type,
			mcp_server_url, mcp_connection_type, status, is_enabled, metadata, visibility
		) VALUES ($1::uuid, $2, $3, $4, $5, $6, 'custom', $7, $8, $9, $10, $11::jsonb, $12)`,
		id, row.UserID, row.WorkspaceID, row.AgentID, row.Identifier, "Connector "+row.Identifier,
		row.MCPServerURL, row.ConnectionType, row.Status, row.IsEnabled, metadata, row.Visibility,
	); err != nil {
		t.Fatalf("insert connector %s: %v", id, err)
	}
}

func insertRawAgent(
	t *testing.T,
	id, userID, workspaceID, visibility string,
) {
	t.Helper()
	if _, err := pgtest.DB.Exec(`
		INSERT INTO agents (id, user_id, workspace_id, visibility)
		VALUES ($1, $2, $3, $4)`, id, userID, workspaceID, visibility); err != nil {
		t.Fatalf("insert agent %s: %v", id, err)
	}
}

func insertRawTopic(
	t *testing.T,
	id, userID, workspaceID, agentID string,
	trigger, groupID, senderID *string,
) {
	t.Helper()
	if _, err := pgtest.DB.Exec(`
		INSERT INTO topics (
			id, user_id, workspace_id, agent_id, title, trigger, group_id, sender_id
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, userID, workspaceID, agentID, "Topic "+id, trigger, groupID, senderID,
	); err != nil {
		t.Fatalf("insert topic %s: %v", id, err)
	}
}

func baseHolderIDs(records []*store.ConnectorRecord) []string {
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.ID)
	}
	return ids
}

func TestConnectorScopePrivateBindingsAndBaseHolders(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertRawAgent(t, "agent-private", "alice", wsOne, "private")
	insertRawAgent(t, "agent-public", "alice", wsOne, "public")
	insertRawAgent(t, "agent-other", "alice", wsOne, "private")
	ctx := context.Background()

	// Public and other-agent rows do not count as private bindings.
	insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: strPtr(wsOne), AgentID: strPtr("agent-private"),
		Identifier: "public-owned", Visibility: "public", IsEnabled: true,
	})
	insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Identifier: "public-mounted",
		Visibility: "public", Metadata: map[string]any{"mountedByAgentId": "agent-private"},
		IsEnabled: true,
	})
	insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: strPtr(wsOne), AgentID: strPtr("agent-other"),
		Identifier: "other-owned", Visibility: "private", IsEnabled: true,
	})
	owned := insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: strPtr(wsOne), AgentID: strPtr("agent-private"),
		Identifier: "owned-private", Visibility: "private", IsEnabled: true,
	})
	mounted := insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Identifier: "mounted-private",
		Visibility: "private", Metadata: map[string]any{"mountedByAgentId": "agent-private"},
		IsEnabled: true,
	})
	personalPrivate := insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: nil, Identifier: "personal-private",
		Visibility: "private", IsEnabled: true,
	})
	if owned == "" || mounted == "" || personalPrivate == "" {
		t.Fatal("missing ids")
	}

	aliceWorkspace := scopeStoreFor("alice", strPtr(wsOne))
	count, err := aliceWorkspace.CountPrivateConnectorBindings(ctx, "agent-private")
	if err != nil || count != 2 {
		t.Fatalf("CountPrivateConnectorBindings = %d, %v; want 2", count, err)
	}
	if count, err := scopeStoreFor("alice", nil).CountPrivateConnectorBindings(ctx, "agent-private"); err != nil || count != 0 {
		t.Fatalf("personal count = %d, %v; want 0", count, err)
	}
	if _, err := aliceWorkspace.CountPrivateConnectorBindings(ctx, "  "); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank agent id err = %v", err)
	}

	// Base holders filter by visibility and caller ownership.
	shared := insertRawConnector(t, rawConnectorRow{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Identifier: "notion", IsEnabled: true,
	})
	alicePrivate := insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Identifier: "notion",
		Visibility: "private", IsEnabled: true,
	})
	bobPrivate := insertRawConnector(t, rawConnectorRow{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Identifier: "notion",
		Visibility: "private", IsEnabled: true,
	})
	alicePersonal := insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: nil, Identifier: "notion", IsEnabled: true,
	})
	insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: strPtr(wsTwo), Identifier: "notion", IsEnabled: true,
	})

	holders, err := aliceWorkspace.QueryBaseHolders(ctx, "notion", nil)
	if err != nil || len(holders) != 1 || holders[0].ID != shared {
		t.Fatalf("default holders = %v, %v", baseHolderIDs(holders), err)
	}
	holders, err = aliceWorkspace.QueryBaseHolders(ctx, "notion", strPtr("private"))
	if err != nil || len(holders) != 1 || holders[0].ID != alicePrivate {
		t.Fatalf("private holders = %v, %v", baseHolderIDs(holders), err)
	}
	bobHolders, err := scopeStoreFor("bob", strPtr(wsOne)).QueryBaseHolders(
		ctx, "notion", strPtr("private"),
	)
	if err != nil || len(bobHolders) != 1 || bobHolders[0].ID != bobPrivate {
		t.Fatalf("bob private holders = %v, %v", baseHolderIDs(bobHolders), err)
	}
	personalHolders, err := scopeStoreFor("alice", nil).QueryBaseHolders(ctx, "notion", nil)
	if err != nil || len(personalHolders) != 1 || personalHolders[0].ID != alicePersonal {
		t.Fatalf("personal holders = %v, %v", baseHolderIDs(personalHolders), err)
	}
	otherHolders, err := scopeStoreFor("alice", strPtr(wsTwo)).QueryBaseHolders(ctx, "notion", nil)
	if err != nil || len(otherHolders) != 1 {
		t.Fatalf("other workspace holders = %v, %v", baseHolderIDs(otherHolders), err)
	}

	// Claim honours canReplace and only deletes rows it may replace.
	kept, err := aliceWorkspace.ClaimBaseIdentifier(ctx, "notion", strPtr("public"), func(*store.ConnectorRecord) bool {
		return false
	})
	if err != nil || kept == nil || kept.ID != shared {
		t.Fatalf("kept holder = %#v, %v", kept, err)
	}
	released, err := aliceWorkspace.ClaimBaseIdentifier(ctx, "notion", strPtr("public"), func(*store.ConnectorRecord) bool {
		return true
	})
	if err != nil || released != nil {
		t.Fatalf("released holder = %#v, %v", released, err)
	}
	if holders, err := aliceWorkspace.QueryBaseHolders(ctx, "notion", strPtr("public")); err != nil || len(holders) != 0 {
		t.Fatalf("holders after release = %v, %v", baseHolderIDs(holders), err)
	}
	// A teammate's private holder never blocks the caller's private slot.
	if kept, err := aliceWorkspace.ClaimBaseIdentifier(ctx, "notion", strPtr("private"), nil); err != nil ||
		kept == nil || kept.ID != alicePrivate {
		t.Fatalf("private claim holder = %#v, %v", kept, err)
	}
}

func TestConnectorScopeMoveVisibilityAndConcurrency(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertRawAgent(t, "agent-a", "alice", wsOne, "private")
	ctx := context.Background()
	alice := scopeStoreFor("alice", strPtr(wsOne))
	bob := scopeStoreFor("bob", strPtr(wsOne))

	// Move an agent-owned row into the free base slot.
	agentRow := insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: strPtr(wsOne), AgentID: strPtr("agent-a"),
		Identifier: "slack", IsEnabled: true,
	})
	result, err := alice.MoveToBaseUnlessIdentifierHeld(ctx, agentRow, "slack")
	if err != nil || !result.Moved || result.Holder != nil {
		t.Fatalf("move free = %#v, %v", result, err)
	}
	if rows, err := alice.QueryBaseHolders(ctx, "slack", strPtr("public")); err != nil ||
		len(rows) != 1 || rows[0].ID != agentRow || rows[0].AgentID != nil {
		t.Fatalf("moved base holders = %v, %v", baseHolderIDs(rows), err)
	}
	// Already base: reports moved.
	result, err = alice.MoveToBaseUnlessIdentifierHeld(ctx, agentRow, "slack")
	if err != nil || !result.Moved {
		t.Fatalf("move already base = %#v, %v", result, err)
	}

	// A base holder blocks moving another agent row into the identifier.
	shared := insertRawConnector(t, rawConnectorRow{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Identifier: "notion", IsEnabled: true,
	})
	blockedAgent := insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: strPtr(wsOne), AgentID: strPtr("agent-a"),
		Identifier: "notion", IsEnabled: true,
	})
	result, err = alice.MoveToBaseUnlessIdentifierHeld(ctx, blockedAgent, "notion")
	if err != nil || result.Moved || result.Holder == nil || result.Holder.ID != shared {
		t.Fatalf("move blocked = %#v, %v", result, err)
	}
	if _, err := alice.MoveToBaseUnlessIdentifierHeld(
		ctx, "00000000-0000-0000-0000-000000000000", "notion",
	); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("move missing err = %v", err)
	}

	// Visibility change is blocked by a holder in the destination slot.
	alicePrivate := insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Identifier: "notion",
		Visibility: "private", IsEnabled: true,
	})
	changed, err := alice.ChangeBaseVisibilityUnlessHeld(ctx, alicePrivate, "notion", "public")
	if err != nil || changed.Moved || changed.Holder == nil || changed.Holder.ID != shared {
		t.Fatalf("blocked visibility change = %#v, %v", changed, err)
	}
	if rows, err := alice.QueryBaseHolders(ctx, "notion", strPtr("private")); err != nil ||
		len(rows) != 1 || rows[0].Visibility != "private" {
		t.Fatalf("visibility changed despite holder: %v, %v", baseHolderIDs(rows), err)
	}
	if _, err := alice.ChangeBaseVisibilityUnlessHeld(
		ctx, "00000000-0000-0000-0000-000000000000", "notion", "bad",
	); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid visibility err = %v", err)
	}

	// Two members sharing private rows of one identifier: the advisory lock lets
	// exactly one of two concurrent shares take the public slot.
	aliceLinear := insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Identifier: "linear",
		Visibility: "private", IsEnabled: true,
	})
	bobLinear := insertRawConnector(t, rawConnectorRow{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Identifier: "linear",
		Visibility: "private", IsEnabled: true,
	})
	var wg sync.WaitGroup
	results := make([]*store.IdentifierClaimResult, 2)
	errs := make([]error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		results[0], errs[0] = alice.ChangeBaseVisibilityUnlessHeld(ctx, aliceLinear, "linear", "public")
	}()
	go func() {
		defer wg.Done()
		results[1], errs[1] = bob.ChangeBaseVisibilityUnlessHeld(ctx, bobLinear, "linear", "public")
	}()
	wg.Wait()
	movedCount := 0
	blockedCount := 0
	for i := range results {
		if errs[i] != nil {
			t.Fatalf("concurrent visibility change %d: %v", i, errs[i])
		}
		if results[i].Moved {
			movedCount++
		} else if results[i].Holder != nil {
			blockedCount++
		}
	}
	if movedCount != 1 || blockedCount != 1 {
		t.Fatalf("concurrent visibility results = moved %d blocked %d", movedCount, blockedCount)
	}
	var publicLinear int
	if err := pgtest.DB.QueryRow(`
		SELECT count(*) FROM user_connectors
		WHERE workspace_id = $1 AND identifier = 'linear' AND visibility = 'public' AND agent_id IS NULL`,
		wsOne).Scan(&publicLinear); err != nil {
		t.Fatalf("count public linear: %v", err)
	}
	if publicLinear != 1 {
		t.Fatalf("public linear rows = %d, want 1", publicLinear)
	}
}

func TestConnectorScopeMetadataGuard(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	ctx := context.Background()
	alice := scopeStoreFor("alice", strPtr(wsOne))
	bob := scopeStoreFor("bob", strPtr(wsOne))

	id := insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Identifier: "guarded",
		Visibility: "private",
		Metadata:   map[string]any{"source": "legacy", "keep": float64(1)}, IsEnabled: true,
	})
	if deleted, err := alice.DeleteIfMetadataContains(ctx, id, map[string]any{"source": "other"}); err != nil || deleted {
		t.Fatalf("mismatch delete = %v, %v", deleted, err)
	}
	if updated, err := bob.UpdateMetadataIfContains(
		ctx, id, map[string]any{"source": "legacy"}, map[string]any{"source": "hacked"},
	); err != nil || updated {
		t.Fatalf("cross-scope update = %v, %v", updated, err)
	}
	if updated, err := alice.UpdateMetadataIfContains(
		ctx, id,
		map[string]any{"source": "legacy"},
		map[string]any{"source": "guarded", "keep": float64(2), "agentEval": map[string]any{"dataset": "d"}},
	); err != nil || !updated {
		t.Fatalf("matching update = %v, %v", updated, err)
	}
	var metadata map[string]any
	var raw []byte
	if err := pgtest.DB.QueryRow(`SELECT metadata FROM user_connectors WHERE id = $1::uuid`, id).Scan(&raw); err != nil {
		t.Fatalf("read metadata: %v", err)
	}
	if err := json.Unmarshal(raw, &metadata); err != nil {
		t.Fatalf("decode metadata: %v", err)
	}
	if metadata["source"] != "guarded" || metadata["keep"] != float64(2) || metadata["agentEval"] != nil {
		t.Fatalf("updated metadata = %#v", metadata)
	}

	// Evaluation-marked rows are never rewritten by the metadata guard.
	evalID := insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Identifier: "eval-guarded",
		Metadata:  map[string]any{"source": "legacy", "agentEval": map[string]any{"datasetId": "d"}},
		IsEnabled: true,
	})
	if updated, err := alice.UpdateMetadataIfContains(
		ctx, evalID, map[string]any{"source": "legacy"}, map[string]any{"source": "x"},
	); err != nil || updated {
		t.Fatalf("eval update = %v, %v", updated, err)
	}
	if deleted, err := alice.DeleteIfMetadataContains(ctx, evalID, map[string]any{"source": "legacy"}); err != nil || deleted {
		t.Fatalf("eval delete = %v, %v", deleted, err)
	}
	if deleted, err := alice.DeleteIfMetadataContains(ctx, id, map[string]any{"source": "guarded"}); err != nil || !deleted {
		t.Fatalf("matching delete = %v, %v", deleted, err)
	}
	if deleted, err := alice.DeleteIfMetadataContains(ctx, id, map[string]any{"source": "guarded"}); err != nil || deleted {
		t.Fatalf("second delete = %v, %v", deleted, err)
	}
	if _, err := alice.DeleteIfMetadataContains(ctx, id, nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("nil match err = %v", err)
	}
}

type connectorScopeFixture struct {
	shared         string
	alicePrivate   string
	alicePersonal  string
	bobPrivate     string
	bobPersonal    string
	privateAgent   string
	workspaceAgent string
	otherAgent     string
	privateTopic   string
	agentTopic     string
}

func seedConnectorScopeFixture(t *testing.T) connectorScopeFixture {
	t.Helper()
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	f := connectorScopeFixture{
		privateAgent:   "agent-private-a",
		workspaceAgent: "agent-workspace-a",
		otherAgent:     "agent-private-b",
	}
	insertRawAgent(t, f.privateAgent, "alice", wsOne, "private")
	insertRawAgent(t, f.workspaceAgent, "alice", wsOne, "public")
	insertRawAgent(t, f.otherAgent, "bob", wsOne, "private")
	f.shared = insertRawConnector(t, rawConnectorRow{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Identifier: "notion", IsEnabled: true,
	})
	f.alicePrivate = insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Identifier: "notion",
		Visibility: "private", IsEnabled: true,
		Metadata: map[string]any{"migratedFromCustomPlugin": true},
	})
	f.alicePersonal = insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: nil, Identifier: "notion", IsEnabled: true,
	})
	f.bobPrivate = insertRawConnector(t, rawConnectorRow{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Identifier: "slack",
		Visibility: "private", IsEnabled: true,
	})
	f.bobPersonal = insertRawConnector(t, rawConnectorRow{
		UserID: "bob", WorkspaceID: nil, Identifier: "github", IsEnabled: true,
	})
	f.privateTopic = "topic-private-a"
	f.agentTopic = "topic-workspace-a"
	insertRawTopic(t, f.privateTopic, "alice", wsOne, f.privateAgent, nil, nil, nil)
	insertRawTopic(t, f.agentTopic, "alice", wsOne, f.workspaceAgent, nil, nil, nil)
	return f
}

func toolSetIDsAndPrefixes(records []*store.ConnectorToolSetRecord) [][2]string {
	out := make([][2]string, 0, len(records))
	for _, record := range records {
		out = append(out, [2]string{record.Connector.ID, record.ToolIdentifier})
	}
	return out
}

func TestConnectorScopeResolveToolSets(t *testing.T) {
	resetDatabase(t)
	f := seedConnectorScopeFixture(t)
	ctx := context.Background()
	alice := scopeStoreFor("alice", strPtr(wsOne))

	// Private agent in its own direct topic sees shared + owner's private + personal.
	records, err := alice.ResolveToolSets(ctx, store.ConnectorRunTarget{
		AgentID: f.privateAgent, TopicID: f.privateTopic,
	}, nil, nil)
	if err != nil {
		t.Fatalf("ResolveToolSets: %v", err)
	}
	got := toolSetIDsAndPrefixes(records)
	alicePrivateSuffix := core.ConnectorRowSuffix(f.alicePrivate)
	alicePersonalSuffix := core.ConnectorRowSuffix(f.alicePersonal)
	want := [][2]string{
		{f.alicePrivate, "notion-" + alicePrivateSuffix},
		{f.alicePersonal, "notion-" + alicePersonalSuffix},
		{f.shared, "notion"},
	}
	if len(got) != len(want) {
		t.Fatalf("tool sets = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tool set[%d] = %v, want %v (all %v)", i, got[i], want[i], got)
		}
	}

	// Workspace agent (and any run without a topic) sees only shared rows.
	records, err = alice.ResolveToolSets(ctx, store.ConnectorRunTarget{
		AgentID: f.workspaceAgent, TopicID: f.agentTopic,
	}, nil, nil)
	if err != nil || len(records) != 1 || records[0].Connector.ID != f.shared ||
		records[0].ToolIdentifier != "notion" {
		t.Fatalf("workspace agent tool sets = %v, %v", toolSetIDsAndPrefixes(records), err)
	}
	records, err = alice.ResolveToolSets(ctx, store.ConnectorRunTarget{
		AgentID: f.privateAgent,
	}, nil, nil)
	if err != nil || len(records) != 1 || records[0].Connector.ID != f.shared {
		t.Fatalf("no-topic tool sets = %v, %v", toolSetIDsAndPrefixes(records), err)
	}

	// A teammate naming the owner's private agent/topic gets only shared rows.
	bob := scopeStoreFor("bob", strPtr(wsOne))
	records, err = bob.ResolveToolSets(ctx, store.ConnectorRunTarget{
		AgentID: f.privateAgent, TopicID: f.privateTopic,
	}, nil, nil)
	if err != nil || len(records) != 1 || records[0].Connector.ID != f.shared {
		t.Fatalf("teammate tool sets = %v, %v", toolSetIDsAndPrefixes(records), err)
	}

	// The teammate's own private agent sees shared + their own private/personal.
	bobTopic := "topic-private-b"
	insertRawTopic(t, bobTopic, "bob", wsOne, f.otherAgent, nil, nil, nil)
	records, err = bob.ResolveToolSets(ctx, store.ConnectorRunTarget{
		AgentID: f.otherAgent, TopicID: bobTopic,
	}, nil, nil)
	if err != nil || len(records) != 3 {
		t.Fatalf("bob private agent tool sets = %v, %v", toolSetIDsAndPrefixes(records), err)
	}
	foundIDs := map[string]bool{}
	for _, record := range records {
		foundIDs[record.Connector.ID] = true
	}
	if !foundIDs[f.shared] || !foundIDs[f.bobPrivate] || !foundIDs[f.bobPersonal] ||
		foundIDs[f.alicePrivate] || foundIDs[f.alicePersonal] {
		t.Fatalf("bob private agent resolved ids = %v", foundIDs)
	}

	// Excluded identifiers and explicit identifier filters.
	records, err = alice.ResolveToolSets(ctx, store.ConnectorRunTarget{
		AgentID: f.privateAgent, TopicID: f.privateTopic,
	}, []string{"notion"}, nil)
	if err != nil || len(records) != 3 {
		t.Fatalf("filtered notion tool sets = %v, %v", toolSetIDsAndPrefixes(records), err)
	}
	records, err = alice.ResolveToolSets(ctx, store.ConnectorRunTarget{
		AgentID: f.privateAgent, TopicID: f.privateTopic,
	}, nil, []string{"notion"})
	if err != nil || len(records) != 0 {
		t.Fatalf("excluded notion tool sets = %v, %v", toolSetIDsAndPrefixes(records), err)
	}

	// Link-shared topics, group topics, channel/bot/share triggers and visitor
	// senders all keep the owner's private rows out.
	if _, err := pgtest.DB.Exec(`
		INSERT INTO topic_shares (id, topic_id, user_id, visibility, workspace_id)
		VALUES ('share-1', $1, 'alice', 'link', $2)`, f.privateTopic, wsOne); err != nil {
		t.Fatalf("insert topic share: %v", err)
	}
	records, err = alice.ResolveToolSets(ctx, store.ConnectorRunTarget{
		AgentID: f.privateAgent, TopicID: f.privateTopic,
	}, nil, nil)
	if err != nil || len(records) != 1 || records[0].Connector.ID != f.shared {
		t.Fatalf("link-shared tool sets = %v, %v", toolSetIDsAndPrefixes(records), err)
	}
	if _, err := pgtest.DB.Exec(`UPDATE topic_shares SET visibility = 'private' WHERE id = 'share-1'`); err != nil {
		t.Fatalf("make share private: %v", err)
	}
	if records, err := alice.ResolveToolSets(ctx, store.ConnectorRunTarget{
		AgentID: f.privateAgent, TopicID: f.privateTopic,
	}, nil, nil); err != nil || len(records) != 3 {
		t.Fatalf("private-share tool sets = %v, %v", toolSetIDsAndPrefixes(records), err)
	}

	groupID := "group-1"
	if _, err := pgtest.DB.Exec(`
		INSERT INTO chat_groups (id, title, user_id, workspace_id)
		VALUES ($1, 'Group', 'alice', $2)`, groupID, wsOne); err != nil {
		t.Fatalf("insert group: %v", err)
	}
	caseTopics := []struct {
		id       string
		agentID  string
		trigger  *string
		groupID  *string
		senderID *string
	}{
		{id: "topic-group", agentID: f.privateAgent, groupID: strPtr(groupID)},
		{id: "topic-channel", agentID: f.privateAgent, trigger: strPtr("channel")},
		{id: "topic-bot", agentID: f.privateAgent, trigger: strPtr("bot")},
		{id: "topic-share", agentID: f.privateAgent, trigger: strPtr("agent_share")},
		{id: "topic-visitor", agentID: f.privateAgent, senderID: strPtr("visitor-1")},
		{id: "topic-other-agent", agentID: f.workspaceAgent},
	}
	for _, topic := range caseTopics {
		insertRawTopic(t, topic.id, "alice", wsOne, topic.agentID,
			topic.trigger, topic.groupID, topic.senderID)
		records, err := alice.ResolveToolSets(ctx, store.ConnectorRunTarget{
			AgentID: f.privateAgent, TopicID: topic.id,
		}, nil, nil)
		if err != nil || len(records) != 1 || records[0].Connector.ID != f.shared {
			t.Fatalf("%s tool sets = %v, %v", topic.id, toolSetIDsAndPrefixes(records), err)
		}
	}
}

func TestConnectorScopeToolSetCollisionsAndPriority(t *testing.T) {
	resetDatabase(t)
	f := seedConnectorScopeFixture(t)
	ctx := context.Background()
	alice := scopeStoreFor("alice", strPtr(wsOne))

	// A literal identifier sharing a private row's short prefix forces the
	// private row to take its whole id so no two tool sets collide.
	fullID := "notion-" + strings.ReplaceAll(f.alicePrivate, "-", "")
	literalIdentifier := "notion-" + core.ConnectorRowSuffix(f.alicePrivate)
	literalNotion := insertRawConnector(t, rawConnectorRow{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Identifier: literalIdentifier,
		IsEnabled: true,
	})
	records, err := alice.ResolveToolSets(ctx, store.ConnectorRunTarget{
		AgentID: f.privateAgent, TopicID: f.privateTopic,
	}, []string{"notion", literalIdentifier}, nil)
	if err != nil {
		t.Fatalf("notion collision ResolveToolSets: %v", err)
	}
	var privatePrefix, literalPrefix string
	for _, record := range records {
		if record.Connector.ID == f.alicePrivate {
			privatePrefix = record.ToolIdentifier
		}
		if record.Connector.ID == literalNotion {
			literalPrefix = record.ToolIdentifier
		}
	}
	if privatePrefix != fullID {
		t.Fatalf("colliding private tool prefix = %q, want %q", privatePrefix, fullID)
	}
	if literalPrefix != literalIdentifier {
		t.Fatalf("literal tool prefix = %q", literalPrefix)
	}

	// Duplicate shared rows keep the lowest id for their identifier.
	dupLow := "10000000-0000-0000-0000-000000000001"
	dupHigh := "10000000-0000-0000-0000-000000000002"
	insertRawConnectorWithID(t, dupLow, rawConnectorRow{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Identifier: "duplicate", IsEnabled: true,
	})
	insertRawConnectorWithID(t, dupHigh, rawConnectorRow{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Identifier: "duplicate", IsEnabled: true,
	})
	records, err = alice.ResolveToolSets(ctx, store.ConnectorRunTarget{
		AgentID: f.privateAgent, TopicID: f.privateTopic,
	}, []string{"duplicate"}, nil)
	if err != nil || len(records) != 1 || records[0].Connector.ID != dupLow {
		t.Fatalf("duplicate shared tool sets = %v, %v", toolSetIDsAndPrefixes(records), err)
	}

	// ResolveByIdentifiers priority: agent-owned > mounted > base; owner's
	// private > personal > shared; equal ranks break by lowest id.
	agentOwned := insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: strPtr(wsOne), AgentID: strPtr(f.privateAgent),
		Identifier: "notion", IsEnabled: true,
	})
	picked, err := alice.ResolveByIdentifiers(ctx, store.ConnectorRunTarget{
		AgentID: f.privateAgent, TopicID: f.privateTopic,
	}, []string{"notion"})
	if err != nil || len(picked) != 1 || picked[0].ID != agentOwned {
		t.Fatalf("agent-owned priority = %v, %v", baseHolderIDs(picked), err)
	}
	// Without the agent binding, the owner's private row wins.
	if _, err := pgtest.DB.Exec(`DELETE FROM user_connectors WHERE id = $1::uuid`, agentOwned); err != nil {
		t.Fatalf("delete agent-owned: %v", err)
	}
	picked, err = alice.ResolveByIdentifiers(ctx, store.ConnectorRunTarget{
		AgentID: f.privateAgent, TopicID: f.privateTopic,
	}, []string{"notion"})
	if err != nil || len(picked) != 1 || picked[0].ID != f.alicePrivate {
		t.Fatalf("private priority = %v, %v", baseHolderIDs(picked), err)
	}
	if _, err := pgtest.DB.Exec(`DELETE FROM user_connectors WHERE id = $1::uuid`, f.alicePrivate); err != nil {
		t.Fatalf("delete private: %v", err)
	}
	picked, err = alice.ResolveByIdentifiers(ctx, store.ConnectorRunTarget{
		AgentID: f.privateAgent, TopicID: f.privateTopic,
	}, []string{"notion"})
	if err != nil || len(picked) != 1 || picked[0].ID != f.alicePersonal {
		t.Fatalf("personal priority = %v, %v", baseHolderIDs(picked), err)
	}
	if _, err := pgtest.DB.Exec(`DELETE FROM user_connectors WHERE id = $1::uuid`, f.alicePersonal); err != nil {
		t.Fatalf("delete personal: %v", err)
	}
	picked, err = alice.ResolveByIdentifiers(ctx, store.ConnectorRunTarget{
		AgentID: f.privateAgent, TopicID: f.privateTopic,
	}, []string{"notion"})
	if err != nil || len(picked) != 1 || picked[0].ID != f.shared {
		t.Fatalf("shared fallback = %v, %v", baseHolderIDs(picked), err)
	}
	if picked, err := alice.ResolveByIdentifiers(ctx, store.ConnectorRunTarget{}, nil); err != nil || len(picked) != 0 {
		t.Fatalf("empty identifiers = %v, %v", baseHolderIDs(picked), err)
	}

	// A mounted row serves only its mounting agent and ranks above a free base.
	mounted := insertRawConnector(t, rawConnectorRow{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Identifier: "mounted-only",
		Metadata: map[string]any{"mountedByAgentId": f.privateAgent}, IsEnabled: true,
	})
	picked, err = alice.ResolveByIdentifiers(ctx, store.ConnectorRunTarget{
		AgentID: f.privateAgent, TopicID: f.privateTopic,
	}, []string{"mounted-only"})
	if err != nil || len(picked) != 1 || picked[0].ID != mounted {
		t.Fatalf("mounted resolution = %v, %v", baseHolderIDs(picked), err)
	}
	picked, err = alice.ResolveByIdentifiers(ctx, store.ConnectorRunTarget{
		AgentID: f.workspaceAgent, TopicID: f.agentTopic,
	}, []string{"mounted-only"})
	if err != nil || len(picked) != 0 {
		t.Fatalf("mounted row leaked to another agent = %v, %v", baseHolderIDs(picked), err)
	}
	picked, err = alice.ResolveByIdentifiers(ctx, store.ConnectorRunTarget{}, []string{"mounted-only"})
	if err != nil || len(picked) != 0 {
		t.Fatalf("mounted row leaked to agentless run = %v, %v", baseHolderIDs(picked), err)
	}
}

func TestConnectorScopeQueryAvailableForAgent(t *testing.T) {
	resetDatabase(t)
	f := seedConnectorScopeFixture(t)
	ctx := context.Background()
	alice := scopeStoreFor("alice", strPtr(wsOne))

	records, err := alice.QueryAvailableForAgent(ctx, f.privateAgent)
	if err != nil {
		t.Fatalf("QueryAvailableForAgent: %v", err)
	}
	byID := make(map[string]*store.ConfigurableConnectorRecord, len(records))
	for _, record := range records {
		byID[record.ID] = record
	}
	if len(records) != 3 || byID[f.shared] == nil ||
		byID[f.alicePrivate] == nil || byID[f.alicePersonal] == nil {
		t.Fatalf("private agent configurable = %#v", records)
	}
	if !byID[f.alicePrivate].MigratedFromCustomPlugin ||
		byID[f.shared].MigratedFromCustomPlugin {
		t.Fatalf("migrated flags = %#v / %#v", byID[f.alicePrivate], byID[f.shared])
	}
	if _, leaked := byID[f.bobPrivate]; leaked {
		t.Fatal("teammate's private connector offered")
	}

	// Workspace agent, teammate naming the private agent, and agentless query
	// only offer shared rows.
	for name, target := range map[string]struct {
		store *store.ConnectorScopeStore
		agent string
	}{
		"workspace agent": {store: alice, agent: f.workspaceAgent},
		"teammate":        {store: scopeStoreFor("bob", strPtr(wsOne)), agent: f.privateAgent},
		"agentless":       {store: alice, agent: ""},
	} {
		records, err := target.store.QueryAvailableForAgent(ctx, target.agent)
		if err != nil || len(records) != 1 || records[0].ID != f.shared {
			t.Fatalf("%s configurable = %#v, %v", name, records, err)
		}
	}
}
