package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

func toolStoreFor(
	userID string,
	workspaceID *string,
	agentRun bool,
	clock *time.Time,
) *store.ConnectorToolStore {
	var now func() time.Time
	if clock != nil {
		now = func() time.Time { return *clock }
	}
	return store.NewConnectorToolStore(pgtest.DB, store.ConnectorToolStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		AgentRun:    agentRun,
		Clock:       now,
	})
}

func toolInput(name string, overrides ...func(*store.ConnectorToolInput)) store.ConnectorToolInput {
	input := store.ConnectorToolInput{
		ToolName: name,
		CRUDType: core.ToolCRUDTypeRead,
	}
	for _, override := range overrides {
		if override != nil {
			override(&input)
		}
	}
	return input
}

func toolNames(records []*store.ConnectorToolRecord) []string {
	names := make([]string, 0, len(records))
	for _, record := range records {
		names = append(names, record.ToolName)
	}
	return names
}

func TestConnectorToolStoreSyncCatalogAndPermissions(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := context.Background()
	connector := createOAuthConnector(t, "alice", nil, "linear", "public")
	clock := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	tools := toolStoreFor("alice", nil, false, &clock)

	if err := tools.UpsertMany(ctx, connector.ID, nil); err != nil {
		t.Fatalf("empty upsert: %v", err)
	}
	if items, err := tools.ListByConnector(ctx, connector.ID, false); err != nil || len(items) != 0 {
		t.Fatalf("empty list = %v, %v", items, err)
	}

	needsApproval := core.ConnectorToolPermissionNeedsApproval
	if err := tools.UpsertMany(ctx, connector.ID, []store.ConnectorToolInput{
		toolInput("search"),
		toolInput("create_issue", func(input *store.ConnectorToolInput) {
			input.CRUDType = core.ToolCRUDTypeWrite
			input.DefaultPermission = &needsApproval
			input.DisplayName = strPtr("Create Issue")
			input.Description = strPtr("Create an issue")
			input.InputSchema = map[string]any{"type": "object"}
			input.OutputSchema = map[string]any{"type": "string"}
			input.RenderConfig = map[string]any{"streaming": true}
			input.Metadata = map[string]any{"visibility": []any{"app"}}
		}),
	}); err != nil {
		t.Fatalf("UpsertMany: %v", err)
	}
	items, err := tools.ListByConnector(ctx, connector.ID, false)
	if err != nil || len(items) != 2 {
		t.Fatalf("ListByConnector = %v, %v", items, err)
	}
	if items[0].ToolName != "create_issue" || items[0].CRUDType != core.ToolCRUDTypeWrite ||
		items[0].Permission != core.ConnectorToolPermissionNeedsApproval ||
		items[0].DisplayName == nil || *items[0].DisplayName != "Create Issue" ||
		items[0].Description == nil || *items[0].Description != "Create an issue" ||
		items[0].InputSchema["type"] != "object" ||
		items[0].OutputSchema["type"] != "string" ||
		items[0].RenderConfig["streaming"] != true ||
		items[0].IsWorkArtifact || items[0].UserID != "alice" ||
		items[0].WorkspaceID != nil || items[0].UserConnectorID != connector.ID {
		t.Fatalf("create_issue row = %#v", items[0])
	}
	if items[1].ToolName != "search" ||
		items[1].Permission != core.ConnectorToolPermissionAuto {
		t.Fatalf("search row = %#v", items[1])
	}

	found, err := tools.FindByID(ctx, items[0].ID)
	if err != nil || found.ToolName != "create_issue" {
		t.Fatalf("FindByID = %#v, %v", found, err)
	}
	byName, err := tools.FindByToolName(ctx, "search", &connector.ID)
	if err != nil || byName.ToolName != "search" {
		t.Fatalf("FindByToolName = %#v, %v", byName, err)
	}
	if _, err := tools.FindByToolName(ctx, "missing", nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing tool name err = %v", err)
	}
	if other := toolStoreFor("bob", nil, false, &clock); other != nil {
		if _, err := other.FindByID(ctx, items[0].ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("bob FindByID err = %v", err)
		}
		if list, err := other.ListByConnector(ctx, connector.ID, false); err != nil || len(list) != 0 {
			t.Fatalf("bob list = %v, %v", list, err)
		}
	}

	// User-controlled columns survive a manifest re-sync.
	if _, err := pgtest.DB.Exec(`
		UPDATE user_connector_tools
		SET permission = 'disabled', is_work_artifact = true,
			work_artifact_config = '{"type":"document"}'::jsonb,
			limit_config = '{"inputLimit":{"maxLength":10}}'::jsonb
		WHERE id = $1::uuid`, items[1].ID); err != nil {
		t.Fatalf("seed user-controlled tool columns: %v", err)
	}
	clock = clock.Add(time.Hour)
	if err := tools.UpsertMany(ctx, connector.ID, []store.ConnectorToolInput{
		toolInput("search", func(input *store.ConnectorToolInput) {
			input.Description = strPtr("new description")
			input.DisplayName = strPtr("Search v2")
			input.Metadata = map[string]any{"visibility": []any{"model"}}
		}),
	}); err != nil {
		t.Fatalf("re-sync: %v", err)
	}
	resynced, err := tools.FindByID(ctx, items[1].ID)
	if err != nil {
		t.Fatalf("find resynced: %v", err)
	}
	if resynced.Permission != core.ConnectorToolPermissionDisabled ||
		!resynced.IsWorkArtifact ||
		resynced.WorkArtifactConfig["type"] != "document" ||
		resynced.LimitConfig["inputLimit"] == nil ||
		resynced.Description == nil || *resynced.Description != "new description" ||
		resynced.DisplayName == nil || *resynced.DisplayName != "Search v2" ||
		resynced.Metadata["visibility"] == nil ||
		!resynced.UpdatedAt.Equal(clock) {
		t.Fatalf("resynced row = %#v", resynced)
	}

	// Publish a complete catalog: plain auto rows are deleted; rows carrying
	// user settings, mandatory approval or non-auto permissions are tombstoned.
	if _, err := pgtest.DB.Exec(
		`DELETE FROM user_connector_tools WHERE user_connector_id = $1::uuid`,
		connector.ID,
	); err != nil {
		t.Fatalf("reset tools before catalog phase: %v", err)
	}
	clock = clock.Add(time.Hour)
	mandatory := toolInput("mandatory", func(input *store.ConnectorToolInput) {
		input.Metadata = map[string]any{core.MandatoryApprovalMetadataKey: true}
	})
	missingApproval := core.ConnectorToolPermissionNeedsApproval
	missingDisabled := core.ConnectorToolPermissionDisabled
	if err := tools.ReplaceCatalog(ctx, connector.ID, []store.ConnectorToolInput{
		toolInput("alpha"),
		toolInput("beta"),
		toolInput("approved", func(input *store.ConnectorToolInput) {
			input.DefaultPermission = &missingApproval
		}),
		toolInput("disabled", func(input *store.ConnectorToolInput) {
			input.DefaultPermission = &missingDisabled
		}),
		mandatory,
	}); err != nil {
		t.Fatalf("initial catalog: %v", err)
	}
	clock = clock.Add(time.Hour)
	if err := tools.ReplaceCatalog(ctx, connector.ID, []store.ConnectorToolInput{
		toolInput("beta"),
		toolInput("gamma"),
	}); err != nil {
		t.Fatalf("replace catalog: %v", err)
	}
	visible, err := tools.ListByConnector(ctx, connector.ID, false)
	if err != nil || strings.Join(toolNames(visible), ",") != "beta,gamma" {
		t.Fatalf("visible after replace = %v, %v", toolNames(visible), err)
	}
	retained, err := tools.ListByConnector(ctx, connector.ID, true)
	if err != nil || len(retained) != 5 {
		t.Fatalf("retained after replace = %v, %v", toolNames(retained), err)
	}
	retainedNames := strings.Join(toolNames(retained), ",")
	if retainedNames != "approved,beta,disabled,gamma,mandatory" {
		t.Fatalf("retained names = %q", retainedNames)
	}
	if _, err := tools.FindByToolName(ctx, "approved", nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("tombstoned approved tool found: %v", err)
	}
	if err := tools.ReplaceCatalog(ctx, connector.ID, nil); err != nil {
		t.Fatalf("empty replace: %v", err)
	}
	if visible, err := tools.ListByConnector(ctx, connector.ID, false); err != nil || len(visible) != 0 {
		t.Fatalf("visible after empty replace = %v, %v", visible, err)
	}
	if err := tools.ReplaceCatalog(ctx, connector.ID, []store.ConnectorToolInput{
		toolInput("disabled"),
	}); err != nil {
		t.Fatalf("restore tombstone: %v", err)
	}
	restored, err := tools.ListByConnector(ctx, connector.ID, false)
	if err != nil || len(restored) != 1 || restored[0].ToolName != "disabled" ||
		restored[0].Permission != core.ConnectorToolPermissionDisabled {
		t.Fatalf("restored disabled tool = %#v, %v", restored, err)
	}

	// Query by ids excludes disabled tools unless asked; unavailable tombstones
	// stay hidden unless include_unavailable is set.
	tombstone := toolInput("tombstone")
	if err := tools.UpsertMany(ctx, connector.ID, []store.ConnectorToolInput{tombstone}); err != nil {
		t.Fatalf("upsert tombstone: %v", err)
	}
	if _, err := pgtest.DB.Exec(`
		UPDATE user_connector_tools
		SET metadata = '{"unavailable":true}'::jsonb
		WHERE user_connector_id = $1::uuid AND tool_name = 'tombstone'`,
		connector.ID); err != nil {
		t.Fatalf("mark tombstone unavailable: %v", err)
	}
	enabled, err := tools.QueryByConnectorIDs(ctx, []string{connector.ID}, false, false)
	if err != nil || len(enabled) != 0 {
		t.Fatalf("enabled query = %v, %v", toolNames(enabled), err)
	}
	withDisabled, err := tools.QueryByConnectorIDs(ctx, []string{connector.ID}, true, false)
	if err != nil || strings.Join(toolNames(withDisabled), ",") != "disabled" {
		t.Fatalf("with disabled query = %v, %v", toolNames(withDisabled), err)
	}
	withUnavailable, err := tools.QueryByConnectorIDs(ctx, []string{connector.ID}, true, true)
	if err != nil || strings.Join(toolNames(withUnavailable), ",") != "approved,disabled,mandatory,tombstone" {
		t.Fatalf("with unavailable query = %v, %v", toolNames(withUnavailable), err)
	}

	// Permission updates and reset.
	clock = clock.Add(time.Hour)
	affected, err := tools.UpdatePermission(ctx, restored[0].ID, core.ConnectorToolPermissionNeedsApproval)
	if err != nil || affected != 1 {
		t.Fatalf("UpdatePermission = %d, %v", affected, err)
	}
	updated, _ := tools.FindByID(ctx, restored[0].ID)
	if updated.Permission != core.ConnectorToolPermissionNeedsApproval ||
		!updated.UpdatedAt.Equal(clock) {
		t.Fatalf("updated permission row = %#v", updated)
	}
	clock = clock.Add(time.Hour)
	resetCount, err := tools.ResetPermissions(ctx, connector.ID)
	if err != nil || resetCount != 1 {
		t.Fatalf("ResetPermissions = %d, %v", resetCount, err)
	}
	afterReset, _ := tools.FindByID(ctx, restored[0].ID)
	if afterReset.Permission != core.ConnectorToolPermissionAuto {
		t.Fatalf("permission after reset = %q", afterReset.Permission)
	}
	tombstoned, _ := tools.FindByToolName(ctx, "tombstone", nil)
	if tombstoned != nil {
		t.Fatal("unavailable tombstone should not be visible")
	}

	// deleteToolsNotIn prunes by names within the caller's scope.
	if err := tools.UpsertMany(ctx, connector.ID, []store.ConnectorToolInput{
		toolInput("keep"), toolInput("drop"),
	}); err != nil {
		t.Fatalf("seed deleteToolsNotIn: %v", err)
	}
	deleted, err := tools.DeleteToolsNotIn(ctx, connector.ID, []string{"keep"})
	if err != nil || deleted == 0 {
		t.Fatalf("DeleteToolsNotIn = %d, %v", deleted, err)
	}
	remaining, _ := tools.ListByConnector(ctx, connector.ID, true)
	if strings.Join(toolNames(remaining), ",") != "keep" {
		t.Fatalf("remaining after DeleteToolsNotIn = %v", toolNames(remaining))
	}
	if deleted, err := tools.DeleteToolsNotIn(ctx, connector.ID, nil); err != nil || deleted != 1 {
		t.Fatalf("DeleteToolsNotIn empty = %d, %v", deleted, err)
	}
}

func TestConnectorToolStoreRollbackAndValidation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := context.Background()
	connector := createOAuthConnector(t, "alice", nil, "linear", "public")
	tools := toolStoreFor("alice", nil, false, nil)

	if err := tools.ReplaceCatalog(ctx, connector.ID, []store.ConnectorToolInput{
		toolInput("old"),
	}); err != nil {
		t.Fatalf("seed catalog: %v", err)
	}
	if err := tools.ReplaceCatalog(ctx, connector.ID, []store.ConnectorToolInput{
		toolInput("new"),
		toolInput(strings.Repeat("x", 256)),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid replace err = %v", err)
	}
	remaining, err := tools.ListByConnector(ctx, connector.ID, true)
	if err != nil || strings.Join(toolNames(remaining), ",") != "old" {
		t.Fatalf("catalog after failed replace = %v, %v", toolNames(remaining), err)
	}

	for _, invalid := range []store.ConnectorToolInput{
		toolInput("bad-crud", func(input *store.ConnectorToolInput) {
			input.CRUDType = "execute"
		}),
		toolInput("bad-permission", func(input *store.ConnectorToolInput) {
			permission := "always"
			input.DefaultPermission = &permission
		}),
		toolInput("", nil),
	} {
		if err := tools.UpsertMany(ctx, connector.ID, []store.ConnectorToolInput{invalid}); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("invalid tool %#v err = %v", invalid, err)
		}
	}
	if _, err := tools.UpdatePermission(ctx, "not-a-uuid", core.ConnectorToolPermissionAuto); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid uuid err = %v", err)
	}
	if _, err := tools.UpdatePermission(ctx, "00000000-0000-0000-0000-000000000000", "always"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid permission err = %v", err)
	}
	if err := tools.UpsertMany(ctx, "00000000-0000-0000-0000-000000000000", []store.ConnectorToolInput{
		toolInput("orphan"),
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing connector upsert err = %v", err)
	}
	if _, err := store.NewConnectorToolStore(nil, store.ConnectorToolStoreOptions{
		UserID: "alice",
	}).ListByConnector(ctx, connector.ID, false); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db err = %v", err)
	}
}

func TestConnectorToolStoreScopeAndAgentRunReads(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	ctx := context.Background()

	personalConnector := createOAuthConnector(t, "alice", nil, "personal", "public")
	publicConnector := createOAuthConnector(t, "alice", strPtr(wsOne), "shared", "public")
	alicePrivate := createOAuthConnector(t, "alice", strPtr(wsOne), "alice-private", "private")
	bobPrivate := createOAuthConnector(t, "bob", strPtr(wsOne), "bob-private", "public")

	alicePersonalTools := toolStoreFor("alice", nil, false, nil)
	if err := alicePersonalTools.UpsertMany(ctx, personalConnector.ID, []store.ConnectorToolInput{
		toolInput("personal-tool"),
	}); err != nil {
		t.Fatalf("seed personal tools: %v", err)
	}
	aliceWorkspaceTools := toolStoreFor("alice", strPtr(wsOne), false, nil)
	for id, name := range map[string]string{
		publicConnector.ID: "public-tool",
		alicePrivate.ID:    "alice-private-tool",
		bobPrivate.ID:      "bob-private-tool",
	} {
		if err := aliceWorkspaceTools.UpsertMany(ctx, id, []store.ConnectorToolInput{
			toolInput(name),
		}); err != nil {
			t.Fatalf("seed workspace tools %s: %v", name, err)
		}
	}

	bobWorkspaceTools := toolStoreFor("bob", strPtr(wsOne), false, nil)
	if items, err := bobWorkspaceTools.ListByConnector(ctx, alicePrivate.ID, false); err != nil || len(items) != 0 {
		t.Fatalf("bob sees alice private tools = %v, %v", items, err)
	}
	if items, err := bobWorkspaceTools.ListByConnector(ctx, publicConnector.ID, false); err != nil ||
		strings.Join(toolNames(items), ",") != "public-tool" {
		t.Fatalf("bob public tools = %v, %v", toolNames(items), err)
	}
	queried, err := bobWorkspaceTools.QueryByConnectorIDs(
		ctx, []string{publicConnector.ID, alicePrivate.ID}, false, false,
	)
	if err != nil || strings.Join(toolNames(queried), ",") != "public-tool" {
		t.Fatalf("bob mixed query = %v, %v", toolNames(queried), err)
	}
	if _, err := bobWorkspaceTools.FindByID(ctx, mustToolID(t, aliceWorkspaceTools, alicePrivate.ID)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob find alice private tool err = %v", err)
	}
	if items, err := bobWorkspaceTools.ListByConnector(ctx, personalConnector.ID, false); err != nil || len(items) != 0 {
		t.Fatalf("personal tool leaks into bob workspace = %v, %v", items, err)
	}

	// Workspace reads do not reach personal connectors unless AgentRun is set.
	if items, err := aliceWorkspaceTools.ListByConnector(ctx, personalConnector.ID, false); err != nil || len(items) != 0 {
		t.Fatalf("alice workspace personal tools = %v, %v", items, err)
	}
	agentRunTools := toolStoreFor("alice", strPtr(wsOne), true, nil)
	if items, err := agentRunTools.ListByConnector(ctx, personalConnector.ID, false); err != nil ||
		strings.Join(toolNames(items), ",") != "personal-tool" {
		t.Fatalf("agent run personal read = %v, %v", toolNames(items), err)
	}
	if items, err := agentRunTools.QueryByConnectorIDs(
		ctx, []string{personalConnector.ID, publicConnector.ID}, false, false,
	); err != nil || len(items) != 2 {
		t.Fatalf("agent run query = %v, %v", toolNames(items), err)
	}
	// Writes and by-id reads stay in the strict workspace scope.
	personalToolID := mustToolID(t, alicePersonalTools, personalConnector.ID)
	if _, err := agentRunTools.FindByID(ctx, personalToolID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("agent run FindByID personal err = %v", err)
	}
	if affected, err := agentRunTools.UpdatePermission(
		ctx, personalToolID, core.ConnectorToolPermissionDisabled,
	); err != nil || affected != 0 {
		t.Fatalf("agent run UpdatePermission personal = %d, %v", affected, err)
	}

	// Another workspace is isolated.
	otherWorkspace := toolStoreFor("alice", strPtr(wsTwo), false, nil)
	if items, err := otherWorkspace.ListByConnector(ctx, publicConnector.ID, false); err != nil || len(items) != 0 {
		t.Fatalf("other workspace tools = %v, %v", items, err)
	}
}

func mustToolID(
	t *testing.T,
	tools *store.ConnectorToolStore,
	connectorID string,
) string {
	t.Helper()
	items, err := tools.ListByConnector(context.Background(), connectorID, false)
	if err != nil || len(items) != 1 {
		t.Fatalf("list tools for %s = %v, %v", connectorID, items, err)
	}
	return items[0].ID
}
