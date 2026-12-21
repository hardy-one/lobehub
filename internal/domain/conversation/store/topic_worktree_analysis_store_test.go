package store_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func jsonString(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal fixture json: %v", err)
	}
	return string(encoded)
}

func seedWorktreeTopic(
	t *testing.T,
	id, userID string,
	workspaceID *string,
	status string,
	deleted bool,
	metadata map[string]any,
) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO topics (id, user_id, workspace_id, title, status, is_deleted, metadata)
		VALUES ($1, $2, $3, $1, $4, $5, $6::jsonb)`,
		id, userID, ws, status, deleted, jsonString(t, metadata))
}

func worktreeEntry(path, sourcePath string, extra map[string]any) map[string]any {
	entry := map[string]any{
		"createdAt":  "2026-01-01T00:00:00.000Z",
		"path":       path,
		"sourcePath": sourcePath,
	}
	for key, value := range extra {
		entry[key] = value
	}
	return entry
}

func TestTopicOwnedWorktreeReceiptDiscardKeepAndClaim(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	ctx := testContext(t)

	aliceStore := store.NewTopicStore(testDB, store.TopicStoreOptions{
		UserID: "alice", Clock: fixedClock(now),
	})
	service := app.NewTopicWorktreeService(aliceStore, app.TopicWorktreeServiceOptions{
		UserID: "alice", Now: fixedClock(now),
		ReceiptSecret: "test-secret", ReceiptSecretSet: true,
	})

	receipt := service.IssueReceipt()
	if receipt == nil || receipt.Nonce == "" || receipt.Token == "" {
		t.Fatalf("IssueReceipt = %+v", receipt)
	}
	mac := hmac.New(sha256.New, []byte("test-secret"))
	_, _ = mac.Write([]byte("lobehub:owned-worktree:v1:alice:" + receipt.Nonce))
	wantToken := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if receipt.Token != wantToken {
		t.Fatalf("receipt token = %q, want %q", receipt.Token, wantToken)
	}
	if noSecret := app.NewTopicWorktreeService(aliceStore, app.TopicWorktreeServiceOptions{
		UserID: "alice", ReceiptSecret: "", ReceiptSecretSet: true,
	}).IssueReceipt(); noSecret != nil {
		t.Fatalf("receipt without secret = %+v", noSecret)
	}

	path := "/work/feature-a"
	entryWithReceipt := worktreeEntry(path, "/code/repo", map[string]any{
		"branch":     "lobehub/feature-a",
		"ownerNonce": receipt.Nonce,
		"ownerToken": receipt.Token,
		"cleanup":    map[string]any{"at": now.Add(-time.Hour).Format(time.RFC3339), "state": "kept", "trigger": "archived"},
		"deviceId":   "dev_1",
	})
	seedWorktreeTopic(t, "tpc_wt_1", "alice", nil, "active", false, map[string]any{
		"ownedWorktrees": []any{entryWithReceipt},
	})

	// A live running topic holds its worktree.
	seedWorktreeTopic(t, "tpc_wt_running", "alice", nil, "running", false, map[string]any{
		"ownedWorktrees": []any{worktreeEntry("/work/running", "/code/repo", map[string]any{
			"cleanup": map[string]any{"at": now.Format(time.RFC3339), "state": "kept"},
		})},
	})
	if discarded, err := service.Discard(ctx, "tpc_wt_running", "/work/running", true); err != nil || discarded != nil {
		t.Fatalf("discard held running topic = %+v, %v", discarded, err)
	}

	// Local discard claims the kept worktree and returns the attested token for
	// the creator only.
	claimed, err := service.Discard(ctx, "tpc_wt_1", path, true)
	if err != nil || claimed == nil {
		t.Fatalf("Discard(local) = %+v, %v", claimed, err)
	}
	if claimed.Cleanup == nil || claimed.Cleanup.State != "running" ||
		claimed.Cleanup.Trigger == nil || *claimed.Cleanup.Trigger != "discarded" {
		t.Fatalf("discard claim = %+v", claimed.Cleanup)
	}
	if claimed.OwnerNonce != nil || claimed.OwnerToken == nil || *claimed.OwnerToken != receipt.Token {
		t.Fatalf("attested entry = %+v", claimed)
	}
	if again, err := service.Discard(ctx, "tpc_wt_1", path, true); err != nil || again != nil {
		t.Fatalf("second discard while running = %+v, %v", again, err)
	}

	// A receipt minted for another user does not verify on alice's topic.
	seedWorktreeTopic(t, "tpc_wt_other_token", "alice", nil, "active", false, map[string]any{
		"ownedWorktrees": []any{worktreeEntry("/work/other", "/code/repo", map[string]any{
			"ownerNonce": receipt.Nonce,
			"ownerToken": "forged",
			"cleanup":    map[string]any{"at": now.Format(time.RFC3339), "state": "kept"},
		})},
	})
	unattested, err := service.Discard(ctx, "tpc_wt_other_token", "/work/other", true)
	if err != nil || unattested == nil || unattested.OwnerToken != nil || unattested.OwnerNonce != nil {
		t.Fatalf("unattested discard = %+v, %v", unattested, err)
	}

	// Keep marks the entry kept and preserves its trigger.
	kept, err := service.Keep(ctx, "tpc_wt_1", path)
	if err != nil || kept == nil || kept.Cleanup == nil || kept.Cleanup.State != "kept" ||
		kept.Cleanup.Trigger == nil || *kept.Cleanup.Trigger != "discarded" {
		t.Fatalf("Keep = %+v, %v", kept, err)
	}

	// Pending cleanup without a device is claimed by ClaimLocalCleanups.
	pendingMeta := map[string]any{
		"ownedWorktrees": []any{worktreeEntry("/work/pending", "/code/repo", map[string]any{
			"cleanup": map[string]any{
				"at":    now.Add(-time.Hour).Format("2006-01-02T15:04:05.000Z"),
				"state": "pending", "trigger": "trashed",
			},
		})},
	}
	seedWorktreeTopic(t, "tpc_wt_pending", "alice", nil, "active", true, pendingMeta)
	claimList, err := service.ClaimLocalCleanups(ctx, nil, nil)
	if err != nil || len(claimList) != 1 || claimList[0].TopicID != "tpc_wt_pending" ||
		claimList[0].Discard || claimList[0].Entry.Cleanup == nil ||
		claimList[0].Entry.Cleanup.State != "running" {
		t.Fatalf("ClaimLocalCleanups = %+v, %v", claimList, err)
	}
	if claimList[0].Entry.Path != "/work/pending" {
		t.Fatalf("claimed entry = %+v", claimList[0].Entry)
	}
	// Device-bound pending cleanup is only claimed for that device.
	seedWorktreeTopic(t, "tpc_wt_device", "alice", nil, "completed", false, map[string]any{
		"ownedWorktrees": []any{worktreeEntry("/work/device", "/code/repo", map[string]any{
			"deviceId": "dev_9",
			"cleanup": map[string]any{
				"at":    now.Add(-time.Hour).Format("2006-01-02T15:04:05.000Z"),
				"state": "pending",
			},
		})},
	})
	if claimList, err := service.ClaimLocalCleanups(ctx, nil, nil); err != nil || len(claimList) != 0 {
		t.Fatalf("nil-device claim included device-bound cleanup: %+v, %v", claimList, err)
	}
	claimList, err = service.ClaimLocalCleanups(ctx, ptr("dev_9"), nil)
	if err != nil || len(claimList) != 1 || claimList[0].TopicID != "tpc_wt_device" ||
		claimList[0].Entry.Cleanup == nil || claimList[0].Entry.Cleanup.Trigger == nil ||
		*claimList[0].Entry.Cleanup.Trigger != "archived" {
		t.Fatalf("device claim = %+v, %v", claimList, err)
	}

	// A pending archived cleanup on a live topic is cleared and skipped; a
	// pending discarded cleanup is claimed even while the topic is live.
	seedWorktreeTopic(t, "tpc_wt_live_archived", "alice", nil, "active", false, map[string]any{
		"ownedWorktrees": []any{worktreeEntry("/work/live-archived", "/code/repo", map[string]any{
			"cleanup": map[string]any{"at": now.Format(time.RFC3339), "state": "pending", "trigger": "archived"},
		})},
	})
	seedWorktreeTopic(t, "tpc_wt_live_discard", "alice", nil, "active", false, map[string]any{
		"ownedWorktrees": []any{worktreeEntry("/work/live-discard", "/code/repo", map[string]any{
			"cleanup": map[string]any{"at": now.Format(time.RFC3339), "state": "pending", "trigger": "discarded"},
		})},
	})
	claimList, err = service.ClaimLocalCleanups(ctx, nil, nil)
	if err != nil || len(claimList) != 1 || claimList[0].TopicID != "tpc_wt_live_discard" ||
		!claimList[0].Discard {
		t.Fatalf("live claim = %+v, %v", claimList, err)
	}
	clearedRow, err := aliceStore.FindOwnedWorktreeTopics(ctx, []string{"tpc_wt_live_archived"})
	if err != nil || len(clearedRow) != 1 {
		t.Fatalf("load cleared row: %+v, %v", clearedRow, err)
	}
	cleared := core.ResolveOwnedWorktrees(clearedRow[0].Metadata, now.Format(time.RFC3339))
	if len(cleared) != 1 || cleared[0].Cleanup != nil {
		t.Fatalf("live archived cleanup not cleared: %+v", cleared)
	}

	// Another live topic working in the same folder blocks count-based cleanup.
	seedWorktreeTopic(t, "tpc_wt_blocker", "alice", nil, "running", false, map[string]any{
		"workingDirectory": "/work/blocked",
		"ownedWorktrees": []any{worktreeEntry("/work/blocked", "/code/repo", map[string]any{
			"cleanup": map[string]any{"at": now.Format(time.RFC3339), "state": "kept"},
		})},
	})
	seedWorktreeTopic(t, "tpc_wt_user", "alice", nil, "active", false, map[string]any{
		"workingDirectoryConfig": map[string]any{"path": "/code/repo", "sessionPath": "/work/blocked/sub"},
	})
	if discarded, err := service.Discard(ctx, "tpc_wt_blocker", "/work/blocked", true); err != nil || discarded != nil {
		t.Fatalf("discard while another topic uses folder = %+v, %v", discarded, err)
	}
}

func TestTopicOwnedWorktreeRecordResultAndRestore(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	ctx := testContext(t)
	clock := now
	aliceStore := store.NewTopicStore(testDB, store.TopicStoreOptions{
		UserID: "alice", Clock: func() time.Time { return clock },
	})
	service := app.NewTopicWorktreeService(aliceStore, app.TopicWorktreeServiceOptions{
		UserID: "alice", Now: func() time.Time { return clock },
		ReceiptSecret: "", ReceiptSecretSet: true,
	})

	seed := func(id string, status string, cleanup map[string]any, extra map[string]any) {
		entry := map[string]any{
			"createdAt":  "2026-01-01T00:00:00.000Z",
			"path":       "/work/" + id,
			"sourcePath": "/code/repo",
			"branch":     "lobehub/" + id,
		}
		for key, value := range extra {
			entry[key] = value
		}
		if cleanup != nil {
			entry["cleanup"] = cleanup
		}
		seedWorktreeTopic(t, id, "alice", nil, status, false, map[string]any{
			"ownedWorktrees": []any{entry},
		})
	}

	// Record cleanup outcomes.
	dirty := 7
	unpushed := 2
	seed("tpc_wt_dirty", "completed", map[string]any{"at": now.Format(time.RFC3339), "state": "running"}, nil)
	recorded, err := service.RecordCleanupResult(ctx, "tpc_wt_dirty", "/work/tpc_wt_dirty", "archived",
		store.WorktreeCleanupResultInput{
			Outcome: "dirty", Branch: ptr("lobehub/renamed"), DirtyFiles: &dirty,
			UnpushedSubmodules: &unpushed,
		})
	if err != nil || recorded == nil || recorded.Cleanup == nil ||
		recorded.Cleanup.State != "keptDirty" || recorded.Cleanup.DirtyFiles == nil ||
		*recorded.Cleanup.DirtyFiles != 7 || recorded.Cleanup.Reason == nil ||
		*recorded.Cleanup.Reason != core.SubmoduleCommitsReason ||
		recorded.Branch == nil || *recorded.Branch != "lobehub/renamed" {
		t.Fatalf("record dirty = %+v, %v", recorded, err)
	}

	seed("tpc_wt_locked", "completed", map[string]any{"at": now.Format(time.RFC3339), "state": "running"}, nil)
	locked, err := service.RecordCleanupResult(ctx, "tpc_wt_locked", "/work/tpc_wt_locked", "archived",
		store.WorktreeCleanupResultInput{Outcome: "locked"})
	if err != nil || locked == nil || locked.Cleanup != nil {
		t.Fatalf("record locked = %+v, %v", locked, err)
	}

	seed("tpc_wt_unreachable", "completed", map[string]any{"at": now.Format(time.RFC3339), "state": "running"}, nil)
	unreachable, err := service.RecordCleanupResult(ctx, "tpc_wt_unreachable", "/work/tpc_wt_unreachable", "archived",
		store.WorktreeCleanupResultInput{Outcome: "unreachable", Outdated: true})
	if err != nil || unreachable == nil || unreachable.Cleanup == nil ||
		unreachable.Cleanup.State != "pending" || unreachable.Cleanup.Reason == nil ||
		*unreachable.Cleanup.Reason != "deviceOutdated" {
		t.Fatalf("record unreachable = %+v, %v", unreachable, err)
	}

	seed("tpc_wt_failed", "completed", map[string]any{"at": now.Format(time.RFC3339), "state": "running"}, nil)
	failedMsg := "git refused"
	failed, err := service.RecordCleanupResult(ctx, "tpc_wt_failed", "/work/tpc_wt_failed", "archived",
		store.WorktreeCleanupResultInput{Outcome: "error", Error: &failedMsg})
	if err != nil || failed == nil || failed.Cleanup == nil || failed.Cleanup.State != "failed" ||
		failed.Cleanup.Reason == nil || *failed.Cleanup.Reason != failedMsg {
		t.Fatalf("record failed = %+v, %v", failed, err)
	}

	// Restore: pending cleanup is cancelled; keptDirty clears.
	seed("tpc_wt_pending", "completed", map[string]any{"at": now.Format(time.RFC3339), "state": "pending"}, nil)
	restored, err := service.Restore(ctx, "tpc_wt_pending", "/work/tpc_wt_pending", false, nil)
	if err != nil || restored.Outcome != "restored" {
		t.Fatalf("restore pending = %+v, %v", restored, err)
	}
	row, _ := aliceStore.FindOwnedWorktreeTopics(ctx, []string{"tpc_wt_pending"})
	entries := core.ResolveOwnedWorktrees(row[0].Metadata, now.Format(time.RFC3339))
	if entries[0].Cleanup != nil {
		t.Fatalf("restored cleanup not cleared: %+v", entries[0].Cleanup)
	}

	seed("tpc_wt_busy", "completed", map[string]any{"at": now.Add(-time.Minute).Format(time.RFC3339), "state": "running"}, nil)
	if result, err := service.Restore(ctx, "tpc_wt_busy", "/work/tpc_wt_busy", false, nil); err != nil ||
		result.Outcome != "busy" {
		t.Fatalf("restore fresh running = %+v, %v", result, err)
	}
	seed("tpc_wt_stale", "completed", map[string]any{
		"at": now.Add(-core.StaleOwnedWorktreeClaim - time.Minute).Format(time.RFC3339), "state": "running",
	}, nil)
	if result, err := service.Restore(ctx, "tpc_wt_stale", "/work/tpc_wt_stale", false, nil); err != nil ||
		result.Outcome != "restored" {
		t.Fatalf("restore stale running = %+v, %v", result, err)
	}

	seed("tpc_wt_keptdirty", "completed", nil, map[string]any{
		"cleanup": map[string]any{"at": now.Format(time.RFC3339), "state": "keptDirty", "trigger": "archived"},
	})
	if result, err := service.Restore(ctx, "tpc_wt_keptdirty", "/work/tpc_wt_keptdirty", false, nil); err != nil ||
		result.Outcome != "restored" {
		t.Fatalf("restore keptDirty = %+v, %v", result, err)
	}
	row, _ = aliceStore.FindOwnedWorktreeTopics(ctx, []string{"tpc_wt_keptdirty"})
	if core.ResolveOwnedWorktrees(row[0].Metadata, now.Format(time.RFC3339))[0].Cleanup != nil {
		t.Fatal("keptDirty cleanup not cleared after restore")
	}

	// Removed: local returns needsLocal; without a device it is unreachable.
	seed("tpc_wt_removed", "completed", map[string]any{"at": now.Format(time.RFC3339), "state": "removed"}, nil)
	localRestore, err := service.Restore(ctx, "tpc_wt_removed", "/work/tpc_wt_removed", true, nil)
	if err != nil || localRestore.Outcome != "needsLocal" || localRestore.Branch == nil ||
		*localRestore.Branch != "lobehub/tpc_wt_removed" {
		t.Fatalf("restore local = %+v, %v", localRestore, err)
	}
	remoteRestore, err := service.Restore(ctx, "tpc_wt_removed", "/work/tpc_wt_removed", false, nil)
	if err != nil || remoteRestore.Outcome != "unreachable" || remoteRestore.Error == nil {
		t.Fatalf("restore remote = %+v, %v", remoteRestore, err)
	}

	// A removed entry without a branch falls back to the source repository.
	seedWorktreeTopic(t, "tpc_wt_branchless", "alice", nil, "completed", false, map[string]any{
		"ownedWorktrees": []any{worktreeEntry("/work/tpc_wt_branchless", "/code/repo", map[string]any{
			"branch":  nil,
			"cleanup": map[string]any{"at": now.Format(time.RFC3339), "state": "removed", "trigger": "archived"},
		})},
		"workingDirectoryConfig": map[string]any{
			"path": "/code/repo", "environmentId": "env_1", "repoType": "git",
		},
	})
	fallback, err := service.Restore(ctx, "tpc_wt_branchless", "/work/tpc_wt_branchless", false, nil)
	if err != nil || fallback.Outcome != "branchMissing" {
		t.Fatalf("restore branchless = %+v, %v", fallback, err)
	}
	row, _ = aliceStore.FindOwnedWorktreeTopics(ctx, []string{"tpc_wt_branchless"})
	if row[0].Metadata["workingDirectory"] != "/code/repo" {
		t.Fatalf("fallback metadata = %+v", row[0].Metadata)
	}
	cfg, ok := row[0].Metadata["workingDirectoryConfig"].(map[string]any)
	if !ok || cfg["path"] != "/code/repo" || cfg["environmentId"] != "env_1" || cfg["repoType"] != "git" {
		t.Fatalf("fallback config = %+v", row[0].Metadata["workingDirectoryConfig"])
	}
	entries = core.ResolveOwnedWorktrees(row[0].Metadata, now.Format(time.RFC3339))
	if entries[0].Cleanup == nil || entries[0].Cleanup.State != "removed" ||
		entries[0].Cleanup.Reason == nil || *entries[0].Cleanup.Reason != "branchMissing" {
		t.Fatalf("fallback cleanup = %+v", entries[0].Cleanup)
	}

	// Unknown topic or path is refused. A provided device restored result clears
	// the cleanup.
	if unknown, err := service.Restore(ctx, "tpc_missing", "/work/x", false, nil); err != nil ||
		unknown.Outcome != "refused" {
		t.Fatalf("restore unknown = %+v, %v", unknown, err)
	}
	if unknown, err := service.Restore(ctx, "tpc_wt_removed", "/work/nope", false, nil); err != nil ||
		unknown.Outcome != "refused" {
		t.Fatalf("restore unknown path = %+v, %v", unknown, err)
	}
	if result, err := service.Restore(ctx, "tpc_wt_removed", "/work/tpc_wt_removed", false,
		&store.WorktreeRestoreResult{Outcome: "restored"}); err != nil || result.Outcome != "restored" {
		t.Fatalf("restore provided = %+v, %v", result, err)
	}
	row, _ = aliceStore.FindOwnedWorktreeTopics(ctx, []string{"tpc_wt_removed"})
	if core.ResolveOwnedWorktrees(row[0].Metadata, now.Format(time.RFC3339))[0].Cleanup != nil {
		t.Fatal("provided restored result did not clear cleanup")
	}
}

func TestTopicAnalysisStoreSaveReviewListAndCascade(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	ctx := testContext(t)
	t1 := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 3, 1, 11, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	topicID := "tpc_analysis_1"
	wsTopicID := "tpc_analysis_ws"
	execSQL(t, `INSERT INTO topics (id, user_id, title) VALUES ($1, 'alice', 'personal')`, topicID)
	execSQL(t, `INSERT INTO topics (id, user_id, workspace_id, title) VALUES ($1, 'alice', 'ws_1', 'workspace')`, wsTopicID)
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, updated_at)
		VALUES ('m1', 'user', 'first', 'alice', $1, $2)`, topicID, t1)

	personal := store.NewTopicAnalysisStore(testDB, store.TopicAnalysisStoreOptions{
		UserID: "alice", Clock: fixedClock(t2),
	})
	ws := store.NewTopicAnalysisStore(testDB, store.TopicAnalysisStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"), Clock: fixedClock(t2),
	})
	otherUser := store.NewTopicAnalysisStore(testDB, store.TopicAnalysisStoreOptions{UserID: "bob"})

	result := store.TopicAnalysisResult{
		TaxonomyVersion: "v1", Category: "coding", Intent: ptr("doing"),
		Outcome: ptr("success"), Labels: map[string]any{"collab": "directive"},
		Metadata: map[string]any{"promptVersion": "p1"}, Model: ptr("model-a"),
		Provider: ptr("provider-a"),
	}
	saved, err := personal.Save(ctx, store.SaveTopicAnalysisParams{
		TopicID: topicID, LastMessageID: "m1", LastMessageUpdatedAt: t1, Result: result,
	})
	if err != nil || saved == nil {
		t.Fatalf("Save: %+v, %v", saved, err)
	}
	if saved.Category != "coding" || saved.SecondaryCategory != nil ||
		saved.Labels["collab"] != "directive" || saved.WorkspaceID != nil ||
		saved.LastMessageID == nil || *saved.LastMessageID != "m1" {
		t.Fatalf("saved row = %+v", saved)
	}

	// Scoped reads: owner + workspace isolation.
	found, err := personal.FindByTopic(ctx, topicID, "v1")
	if err != nil || found == nil || found.ID != saved.ID {
		t.Fatalf("FindByTopic = %+v, %v", found, err)
	}
	if missing, err := otherUser.FindByTopic(ctx, topicID, "v1"); err != nil || missing != nil {
		t.Fatalf("cross-user FindByTopic = %+v, %v", missing, err)
	}
	if missing, err := ws.FindByTopic(ctx, topicID, "v1"); err != nil || missing != nil {
		t.Fatalf("workspace FindByTopic personal topic = %+v, %v", missing, err)
	}

	// Save is scoped to the caller's topic ownership (native hardening).
	if rejected, err := otherUser.Save(ctx, store.SaveTopicAnalysisParams{
		TopicID: topicID, LastMessageID: "m1", LastMessageUpdatedAt: t1, Result: result,
	}); err != nil || rejected != nil {
		t.Fatalf("cross-user Save = %+v, %v", rejected, err)
	}

	// Upsert replaces the same (topic, taxonomy version) and keeps one row.
	updated, err := personal.Save(ctx, store.SaveTopicAnalysisParams{
		TopicID: topicID, LastMessageID: "m1", LastMessageUpdatedAt: t1,
		Result: store.TopicAnalysisResult{
			TaxonomyVersion: "v1", Category: "research", Model: ptr("model-b"),
			Provider: ptr("provider-b"),
		},
	})
	if err != nil || updated == nil || updated.Category != "research" ||
		updated.SecondaryCategory != nil || updated.Intent != nil || updated.Labels != nil {
		t.Fatalf("upsert = %+v, %v", updated, err)
	}
	var rowCount int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM topic_analyses WHERE topic_id = $1`, topicID).Scan(&rowCount); err != nil ||
		rowCount != 1 {
		t.Fatalf("analysis row count = %d, %v", rowCount, err)
	}

	// A newer eligible message makes the analyzed snapshot stale.
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, updated_at)
		VALUES ('m2', 'assistant', 'second', 'alice', $1, $2)`, topicID, t2)
	if stale, err := personal.Save(ctx, store.SaveTopicAnalysisParams{
		TopicID: topicID, LastMessageID: "m1", LastMessageUpdatedAt: t1, Result: result,
	}); err != nil || stale != nil {
		t.Fatalf("stale Save = %+v, %v", stale, err)
	}
	current, err := personal.Save(ctx, store.SaveTopicAnalysisParams{
		TopicID: topicID, LastMessageID: "m2", LastMessageUpdatedAt: t2,
		Result: store.TopicAnalysisResult{TaxonomyVersion: "v1", Category: "coding"},
	})
	if err != nil || current == nil || current.Category != "coding" {
		t.Fatalf("fresh Save after new message = %+v, %v", current, err)
	}

	// Trashing the newest message makes the older snapshot current again.
	execSQL(t, `UPDATE messages SET is_deleted = true WHERE id = 'm2'`)
	afterTrash, err := personal.Save(ctx, store.SaveTopicAnalysisParams{
		TopicID: topicID, LastMessageID: "m1", LastMessageUpdatedAt: t1,
		Result: store.TopicAnalysisResult{TaxonomyVersion: "v1", Category: "coding"},
	})
	if err != nil || afterTrash == nil {
		t.Fatalf("Save after newest message trashed = %+v, %v", afterTrash, err)
	}

	// A different taxonomy version adds a row; workspace scope is isolated.
	if _, err := personal.Save(ctx, store.SaveTopicAnalysisParams{
		TopicID: topicID, LastMessageID: "m1", LastMessageUpdatedAt: t1,
		Result: store.TopicAnalysisResult{TaxonomyVersion: "v2", Category: "coding"},
	}); err != nil {
		t.Fatalf("save v2: %v", err)
	}
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, workspace_id, updated_at)
		VALUES ('mws', 'user', 'ws', 'alice', $1, 'ws_1', $2)`, wsTopicID, t1)
	if _, err := ws.Save(ctx, store.SaveTopicAnalysisParams{
		TopicID: wsTopicID, LastMessageID: "mws", LastMessageUpdatedAt: t1,
		Result: store.TopicAnalysisResult{TaxonomyVersion: "v1", Category: "coding"},
	}); err != nil {
		t.Fatalf("save workspace analysis: %v", err)
	}
	if row, err := ws.FindByTopic(ctx, wsTopicID, "v1"); err != nil || row == nil ||
		row.WorkspaceID == nil || *row.WorkspaceID != "ws_1" {
		t.Fatalf("workspace FindByTopic = %+v, %v", row, err)
	}
	if row, err := personal.FindByTopic(ctx, wsTopicID, "v1"); err != nil || row != nil {
		t.Fatalf("personal read of workspace analysis = %+v, %v", row, err)
	}
	if row, err := personal.FindByTopicVersion(ctx, topicID, "v1"); err != nil || row == nil {
		t.Fatalf("FindByTopicVersion = %+v, %v", row, err)
	}

	// Snapshot usage.
	execSQL(t, `UPDATE topics SET model = 'gpt-x', provider = 'openai', total_cost = 1.25,
		total_input_tokens = 80, total_output_tokens = 20, total_tokens = 100,
		usage = '{"llm":{"apiCalls":3}}'::jsonb WHERE id = $1`, topicID)
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, is_deleted)
		VALUES ('m3', 'tool', 'run', 'alice', $1, false),
		       ('m4', 'tool', 'run2', 'alice', $1, false),
		       ('m5', 'assistant', 'reply', 'alice', $1, false),
		       ('m6', 'assistant', 'gone', 'alice', $1, true)`, topicID)
	execSQL(t, `UPDATE messages SET updated_at = $1 WHERE id IN ('m3', 'm4', 'm5', 'm6')`, t3)
	snapshot, err := personal.SnapshotTopicUsage(ctx, topicID)
	if err != nil || snapshot == nil || snapshot.AssistantMessages != 1 ||
		snapshot.ToolCalls != 2 || snapshot.UserMessages != 1 ||
		snapshot.LLMCalls == nil || *snapshot.LLMCalls != 3 ||
		snapshot.TotalCost == nil || *snapshot.TotalCost != 1.25 ||
		snapshot.TotalTokens == nil || *snapshot.TotalTokens != 100 {
		t.Fatalf("SnapshotTopicUsage = %+v, %v", snapshot, err)
	}
	if missing, err := personal.SnapshotTopicUsage(ctx, "tpc_missing"); err != nil || missing != nil {
		t.Fatalf("SnapshotTopicUsage missing = %+v, %v", missing, err)
	}
	unmeasuredTopic := "tpc_analysis_unmeasured"
	execSQL(t, `INSERT INTO topics (id, user_id) VALUES ($1, 'alice')`, unmeasuredTopic)
	if snapshot, err := personal.SnapshotTopicUsage(ctx, unmeasuredTopic); err != nil ||
		snapshot == nil || snapshot.LLMCalls != nil || snapshot.TotalCost != nil {
		t.Fatalf("unmeasured snapshot = %+v, %v", snapshot, err)
	}

	// Reviews: per-source merge, clear, updated_at preserved.
	rowBefore, _ := personal.FindByTopicVersion(ctx, topicID, "v1")
	human := map[string]any{"reviewedAt": "2026-04-01T00:00:00.000Z", "verdict": "correct"}
	judge := map[string]any{"reviewedAt": "2026-04-02T00:00:00.000Z", "verdict": "corrected"}
	reviewed, err := personal.SetReview(ctx, topicID, "v1", store.TopicAnalysisReviewSourceHuman, human)
	if err != nil || reviewed == nil || reviewed.Review["human"] == nil ||
		reviewed.UpdatedAt.Sub(rowBefore.UpdatedAt) != 0 {
		t.Fatalf("SetReview human = %+v, %v", reviewed, err)
	}
	reviewed, err = personal.SetReview(ctx, topicID, "v1", store.TopicAnalysisReviewSourceJudge, judge)
	if err != nil || reviewed == nil || reviewed.Review["human"] == nil || reviewed.Review["judge"] == nil {
		t.Fatalf("SetReview judge = %+v, %v", reviewed, err)
	}
	reviewed, err = personal.SetReview(ctx, topicID, "v1", store.TopicAnalysisReviewSourceHuman, nil)
	if err != nil || reviewed == nil || reviewed.Review["human"] != nil || reviewed.Review["judge"] == nil {
		t.Fatalf("clear human review = %+v, %v", reviewed, err)
	}
	reviewed, err = personal.SetReview(ctx, topicID, "v1", store.TopicAnalysisReviewSourceJudge, nil)
	if err != nil || reviewed == nil || reviewed.Review != nil {
		t.Fatalf("clear last review = %+v, %v", reviewed, err)
	}
	if missing, err := personal.SetReview(ctx, topicID, "v9", store.TopicAnalysisReviewSourceHuman, human); err != nil ||
		missing != nil {
		t.Fatalf("SetReview missing analysis = %+v, %v", missing, err)
	}
	if _, err := personal.SetReview(ctx, topicID, "v1", "other", human); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid review source err = %v", err)
	}

	// Re-analysis keeps the review column.
	if _, err := personal.SetReview(ctx, topicID, "v1", store.TopicAnalysisReviewSourceHuman, human); err != nil {
		t.Fatalf("set review before reanalysis: %v", err)
	}
	reanalyzed, err := personal.Save(ctx, store.SaveTopicAnalysisParams{
		TopicID: topicID, LastMessageID: "m5", LastMessageUpdatedAt: t3,
		Result: store.TopicAnalysisResult{TaxonomyVersion: "v1", Category: "research"},
	})
	if err != nil || reanalyzed == nil || reanalyzed.Category != "research" ||
		reanalyzed.Review["human"] == nil {
		t.Fatalf("reanalysis review retention = %+v, %v", reanalyzed, err)
	}

	// listReviewed: scoped, source filter, ordering, tie-break and cursor.
	execSQL(t, `INSERT INTO topics (id, user_id) VALUES
		('tpc_list_a', 'alice'), ('tpc_list_b', 'alice'), ('tpc_list_c', 'alice')`)
	execSQL(t, `INSERT INTO topic_analyses (topic_id, user_id, taxonomy_version, category)
		VALUES ('tpc_list_a', 'alice', 'v3', 'coding'),
		       ('tpc_list_b', 'alice', 'v3', 'coding'),
		       ('tpc_list_c', 'alice', 'v3', 'coding')`)
	writeReview := func(topic, source, at string) {
		t.Helper()
		if _, err := personal.SetReview(ctx, topic, "v3", store.TopicAnalysisReviewSource(source),
			map[string]any{"reviewedAt": at, "verdict": "correct"}); err != nil {
			t.Fatalf("write review %s/%s: %v", topic, source, err)
		}
	}
	writeReview("tpc_list_a", "human", "2026-05-01T00:00:00.000Z")
	writeReview("tpc_list_a", "judge", "2026-05-05T00:00:00.000Z")
	writeReview("tpc_list_b", "human", "2026-05-03T00:00:00.000Z")
	writeReview("tpc_list_c", "judge", "2026-05-04T00:00:00.000Z")

	all, err := personal.ListReviewed(ctx, store.ListReviewedTopicAnalysesParams{
		TaxonomyVersion: "v3", Limit: 10,
	})
	if err != nil || len(all.Items) != 3 ||
		all.Items[0].TopicID != "tpc_list_a" || all.Items[1].TopicID != "tpc_list_c" ||
		all.Items[2].TopicID != "tpc_list_b" || all.NextCursor != nil {
		t.Fatalf("ListReviewed all = %+v, %v", all, err)
	}
	humanList, err := personal.ListReviewed(ctx, store.ListReviewedTopicAnalysesParams{
		TaxonomyVersion: "v3", Source: ptr("human"), Limit: 10,
	})
	if err != nil || len(humanList.Items) != 2 ||
		humanList.Items[0].TopicID != "tpc_list_b" || humanList.Items[1].TopicID != "tpc_list_a" {
		t.Fatalf("ListReviewed human = %+v, %v", humanList, err)
	}
	page1, err := personal.ListReviewed(ctx, store.ListReviewedTopicAnalysesParams{
		TaxonomyVersion: "v3", Limit: 2,
	})
	if err != nil || len(page1.Items) != 2 || page1.NextCursor == nil {
		t.Fatalf("ListReviewed page1 = %+v, %v", page1, err)
	}
	reviewedAt, id, ok := store.DecodeReviewedTopicAnalysisCursor(*page1.NextCursor)
	if !ok || id != page1.Items[1].ID || reviewedAt != "2026-05-04T00:00:00.000Z" {
		t.Fatalf("decoded cursor = %q %q %v", reviewedAt, id, ok)
	}
	page2, err := personal.ListReviewed(ctx, store.ListReviewedTopicAnalysesParams{
		TaxonomyVersion: "v3", Limit: 2, Cursor: page1.NextCursor,
	})
	if err != nil || len(page2.Items) != 1 || page2.Items[0].TopicID != "tpc_list_b" ||
		page2.NextCursor != nil {
		t.Fatalf("ListReviewed page2 = %+v, %v", page2, err)
	}
	if _, err := personal.ListReviewed(ctx, store.ListReviewedTopicAnalysesParams{
		TaxonomyVersion: "v3", Limit: 2, Cursor: ptr("not-a-cursor"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid cursor err = %v", err)
	}
	if _, _, ok := store.DecodeReviewedTopicAnalysisCursor("2026-05-01T00:00:00.000Z_nope"); ok {
		t.Fatal("malformed cursor decoded")
	}
	// Scoped list excludes other users and workspace analyses.
	otherList, err := otherUser.ListReviewed(ctx, store.ListReviewedTopicAnalysesParams{
		TaxonomyVersion: "v3", Limit: 10,
	})
	if err != nil || len(otherList.Items) != 0 {
		t.Fatalf("other user ListReviewed = %+v, %v", otherList, err)
	}
	// Unscoped static list sees every user/workspace.
	unscoped, err := store.ListReviewedTopicAnalyses(ctx, testDB, store.ListReviewedTopicAnalysesParams{
		TaxonomyVersion: "v1", Source: ptr("human"), Limit: 10,
	})
	if err != nil || len(unscoped.Items) != 1 {
		t.Fatalf("unscoped ListReviewed = %+v, %v", unscoped, err)
	}

	// Cascade: deleting the topic, user or workspace removes analyses.
	execSQL(t, `DELETE FROM topics WHERE id = $1`, "tpc_list_a")
	var afterDelete int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM topic_analyses WHERE topic_id = 'tpc_list_a'`).Scan(&afterDelete); err != nil ||
		afterDelete != 0 {
		t.Fatalf("cascade topic delete = %d, %v", afterDelete, err)
	}
	execSQL(t, `DELETE FROM workspaces WHERE id = 'ws_1'`)
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM topic_analyses WHERE workspace_id = 'ws_1'`).Scan(&afterDelete); err != nil ||
		afterDelete != 0 {
		t.Fatalf("cascade workspace delete = %d, %v", afterDelete, err)
	}
	execSQL(t, `DELETE FROM users WHERE id = 'alice'`)
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM topic_analyses`).Scan(&afterDelete); err != nil || afterDelete != 0 {
		t.Fatalf("cascade user delete = %d, %v", afterDelete, err)
	}
}
