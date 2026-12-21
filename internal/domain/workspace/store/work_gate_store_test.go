package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestWorkStoreOptInReadGatesLiveFilterAndPurgeReferenceGuard(t *testing.T) {
	resetWorkTestTables(t)
	for _, id := range []string{"owner", "member"} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 6, 2, 9, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-work-gate", "owner", "Gate Workspace", "work-gate", t0)
	seedMember(t, "ws-work-gate", "member", "member", t0)
	seedWorkDocument(t, "doc_gate", "ws-work-gate", "owner")
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO tasks (id, identifier, seq, created_by_user_id, instruction, status,
			workspace_id, visibility, created_at, updated_at)
		VALUES ('task_gate', 'T-1', 1, 'owner', 'gate', 'backlog', 'ws-work-gate', 'public', $1, $1)`,
		t0); err != nil {
		t.Fatalf("insert gate task: %v", err)
	}

	wsID := stringPtr("ws-work-gate")
	owner := store.NewWorkStore(testDB, store.WorkStoreOptions{
		UserID: "owner", WorkspaceID: wsID, Clock: fixedClock(t0),
	})
	ctx := context.Background()

	external := mustCreateWork(t, owner, store.CreateWorkInput{
		Type: "external", ResourceType: "link", ResourceID: stringPtr("https://example.com/gate"),
		ToolName: "createWork", ToolIdentifier: "lobe-work", Visibility: "public",
	})
	document := mustCreateWork(t, owner, store.CreateWorkInput{
		Type: "document", ResourceType: "document", ResourceID: stringPtr("doc_gate"),
		ToolName: "registerDocument", ToolIdentifier: "lobe-document", Visibility: "public",
	})
	file := mustCreateWork(t, owner, store.CreateWorkInput{
		Type: "file", ResourceType: "file", ResourceID: stringPtr("file_gate"),
		ToolName: "registerFile", ToolIdentifier: "lobe-file", Visibility: "public",
	})
	artboard := mustCreateWork(t, owner, store.CreateWorkInput{
		Type: "artboard", ResourceType: "artboard", ResourceID: stringPtr("art_gate"),
		ToolName: "registerArtboard", ToolIdentifier: "lobe-artboard", Visibility: "public",
	})
	live := mustCreateWork(t, owner, store.CreateWorkInput{
		Type: "live_report", ResourceType: "live_report", ResourceID: stringPtr("live_gate"),
		ToolName: "registerLiveReport", ToolIdentifier: "lobe-live", Visibility: "public",
	})
	_ = document
	_ = artboard
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO artboards (id, user_id, workspace_id, title)
		VALUES ('art_gate', 'owner', 'ws-work-gate', 'Art')`); err != nil {
		t.Fatalf("insert artboard: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO live_surfaces (id, user_id, workspace_id, title, operations, output_schema, sandbox)
		VALUES ('live_gate', 'owner', 'ws-work-gate', 'Live', '{}'::jsonb, '{}'::jsonb, '{}'::jsonb)`); err != nil {
		t.Fatalf("insert live surface: %v", err)
	}

	page, err := owner.List(ctx, store.WorkListParams{Limit: 20})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("legacy list = %+v err=%v", page, err)
	}
	for _, item := range page.Items {
		if item.Type != "external" && item.Type != "document" {
			t.Fatalf("unexpected opt-in type in legacy list: %s", item.Type)
		}
	}
	withFile, err := owner.List(ctx, store.WorkListParams{Limit: 20, IncludeFileWorks: true})
	if err != nil || len(withFile.Items) != 3 {
		t.Fatalf("include file list = %+v err=%v", withFile, err)
	}
	artboardType := "artboard"
	withoutGate, err := owner.List(ctx, store.WorkListParams{Limit: 20, Type: &artboardType})
	if err != nil || len(withoutGate.Items) != 0 {
		t.Fatalf("artboard without opt-in = %+v err=%v", withoutGate, err)
	}
	withArtboard, err := owner.List(ctx, store.WorkListParams{
		Limit: 20, IncludeArtboardWorks: true, IncludeFileWorks: true,
	})
	if err != nil || len(withArtboard.Items) != 4 {
		t.Fatalf("include artboard list = %+v err=%v", withArtboard, err)
	}
	withLive, err := owner.List(ctx, store.WorkListParams{Limit: 20, IncludeLiveReportWorks: true})
	if err != nil || len(withLive.Items) != 3 {
		t.Fatalf("include live list = %+v err=%v", withLive, err)
	}

	// Orphaned document/task Works disappear once the backing row is gone.
	if _, err := testDB.ExecContext(ctx, `
		UPDATE documents SET is_deleted = true WHERE id = 'doc_gate'`); err != nil {
		t.Fatalf("trash document: %v", err)
	}
	afterDocTrash, err := owner.List(ctx, store.WorkListParams{Limit: 20})
	if err != nil || len(afterDocTrash.Items) != 1 || afterDocTrash.Items[0].ID != external.ID {
		t.Fatalf("list after document trash = %+v err=%v", afterDocTrash, err)
	}
	if _, err := testDB.ExecContext(ctx, `
		UPDATE tasks SET is_deleted = true WHERE id = 'task_gate'`); err != nil {
		t.Fatalf("trash task: %v", err)
	}
	taskWork := mustCreateWork(t, owner, store.CreateWorkInput{
		Type: "task", ResourceType: "task", ResourceID: stringPtr("task_gate"),
		ToolName: "registerTask", ToolIdentifier: "lobe-task", Visibility: "public",
	})
	_ = taskWork
	afterTaskTrash, err := owner.List(ctx, store.WorkListParams{Limit: 20})
	if err != nil || len(afterTaskTrash.Items) != 1 {
		t.Fatalf("list after task trash = %+v err=%v", afterTaskTrash, err)
	}

	// File Work whose current version names a missing/trashed file is hidden.
	version, err := owner.CreateVersion(ctx, store.CreateWorkVersionInput{
		WorkID: file.ID, Title: stringPtr("file"), ToolName: "registerFile",
		ToolIdentifier: "lobe-file", Metadata: map[string]any{"fileId": "file_gate"},
	})
	if err != nil {
		t.Fatalf("CreateVersion file: %v", err)
	}
	_ = version
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO files (id, user_id, workspace_id, file_type, name, size, url, metadata)
		VALUES ('file_gate', 'owner', 'ws-work-gate', 'txt', 'gate', 1, 'https://x', '{}'::jsonb)`); err != nil {
		t.Fatalf("insert file: %v", err)
	}
	withLiveFile, err := owner.List(ctx, store.WorkListParams{Limit: 20, IncludeFileWorks: true})
	if err != nil || len(withLiveFile.Items) != 2 {
		t.Fatalf("include live file list = %+v err=%v", withLiveFile, err)
	}
	if _, err := testDB.ExecContext(ctx, `
		UPDATE files SET is_deleted = true WHERE id = 'file_gate'`); err != nil {
		t.Fatalf("trash file: %v", err)
	}
	withoutTrashedFile, err := owner.List(ctx, store.WorkListParams{Limit: 20, IncludeFileWorks: true})
	if err != nil || len(withoutTrashedFile.Items) != 1 {
		t.Fatalf("list without trashed file = %+v err=%v", withoutTrashedFile, err)
	}

	// Purging a Work referenced by a goal node work version is refused.
	purgeWork := mustCreateWork(t, owner, store.CreateWorkInput{
		Type: "external", ResourceType: "link", ResourceID: stringPtr("https://example.com/purge"),
		ToolName: "createWork", ToolIdentifier: "lobe-work", Visibility: "public",
	})
	purgeVersion, err := owner.CreateVersion(ctx, store.CreateWorkVersionInput{
		WorkID: purgeWork.ID, Title: stringPtr("referenced"), ToolName: "createWork",
		ToolIdentifier: "lobe-work",
	})
	if err != nil {
		t.Fatalf("CreateVersion purge work: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO goals (id, user_id, workspace_id, title, visibility)
		VALUES ('goal_ref', 'owner', 'ws-work-gate', 'Ref', 'public')`); err != nil {
		t.Fatalf("insert goal: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO goal_nodes (id, goal_id, kind, status, title)
		VALUES ('33333333-3333-3333-3333-333333333333', 'goal_ref', 'task', 'active', 'Node')`); err != nil {
		t.Fatalf("insert goal node: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		INSERT INTO goal_node_work_versions (node_id, work_version_id, relation)
		VALUES ('33333333-3333-3333-3333-333333333333', $1, 'produced')`,
		purgeVersion.Version.ID); err != nil {
		t.Fatalf("insert goal work link: %v", err)
	}
	if _, err := owner.Purge(ctx, purgeWork.ID); !errors.Is(err, store.ErrWorkReferenced) {
		t.Fatalf("Purge referenced work err = %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		DELETE FROM goal_node_work_versions WHERE work_version_id = $1`, purgeVersion.Version.ID); err != nil {
		t.Fatalf("remove goal work link: %v", err)
	}
	if purged, err := owner.Purge(ctx, purgeWork.ID); err != nil || !purged {
		t.Fatalf("Purge unreferenced work = %v err=%v", purged, err)
	}
	_ = live
}
