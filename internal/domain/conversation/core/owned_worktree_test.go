package core_test

import (
	"reflect"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

func TestOwnedWorktreeClaimResolveAndPaths(t *testing.T) {
	now := "2026-06-01T12:00:00.000Z"
	config := map[string]any{
		"path":        "/code/repo",
		"sessionPath": "/work/session",
		"git": map[string]any{
			"activeWorktree": "/work/feature/",
			"autoCreated":    true,
			"autoCreatedAt":  "2026-05-01T00:00:00.000Z",
			"branch":         "lobehub/feature",
			"ownerNonce":     "nonce_1",
			"ownerToken":     "token_1",
		},
	}
	metadata := map[string]any{
		"workingDirectoryConfig": config,
		"boundDeviceId":          "dev_1",
	}

	claimed := core.ClaimAutoCreatedWorktree(metadata, now)
	owned := core.DecodeOwnedWorktrees(claimed)
	if len(owned) != 1 {
		t.Fatalf("claimed owned worktrees = %+v", owned)
	}
	entry := owned[0]
	if entry.Path != "/work/feature/" || entry.SourcePath != "/code/repo" ||
		entry.Branch == nil || *entry.Branch != "lobehub/feature" ||
		entry.CreatedAt != "2026-05-01T00:00:00.000Z" ||
		entry.DeviceID == nil || *entry.DeviceID != "dev_1" ||
		entry.OwnerNonce == nil || *entry.OwnerNonce != "nonce_1" ||
		entry.OwnerToken == nil || *entry.OwnerToken != "token_1" {
		t.Fatalf("claimed entry = %+v", entry)
	}

	// Idempotent when already recorded with a device; same path ignoring a
	// trailing slash.
	if again := core.ClaimAutoCreatedWorktree(claimed, now); !reflect.DeepEqual(again, claimed) {
		t.Fatalf("claim not idempotent: %#v vs %#v", again, claimed)
	}
	withoutDevice := map[string]any{"workingDirectoryConfig": config}
	recorded := core.ClaimAutoCreatedWorktree(withoutDevice, now)
	filled := core.ClaimAutoCreatedWorktree(map[string]any{
		"boundDeviceId":          "dev_2",
		"workingDirectoryConfig": config,
		"ownedWorktrees":         recorded["ownedWorktrees"],
	}, now)
	if got := core.DecodeOwnedWorktrees(filled); len(got) != 1 || got[0].DeviceID == nil ||
		*got[0].DeviceID != "dev_2" {
		t.Fatalf("device backfill = %+v", got)
	}

	// A legacy sessionPath different from the source and not the active
	// worktree is backfilled with no branch or token.
	resolved := core.ResolveOwnedWorktrees(map[string]any{
		"workingDirectoryConfig": map[string]any{
			"path":        "/code/repo",
			"sessionPath": "/work/legacy",
		},
	}, now)
	if len(resolved) != 1 || resolved[0].Path != "/work/legacy" ||
		resolved[0].SourcePath != "/code/repo" || resolved[0].CreatedAt != now ||
		resolved[0].Branch != nil {
		t.Fatalf("legacy backfill = %+v", resolved)
	}
	if paths := core.GetTopicWorktreePaths(map[string]any{
		"workingDirectoryConfig": config,
	}); !reflect.DeepEqual(paths, []string{"/work/feature/", "/work/session"}) {
		t.Fatalf("paths = %v", paths)
	}
	if resolved := core.ResolveOwnedWorktrees(nil, now); len(resolved) != 0 {
		t.Fatalf("nil metadata resolved = %+v", resolved)
	}
}

func TestOwnedWorktreeStatusAndInboxNormalization(t *testing.T) {
	if !core.IsRetiredTopicStatus("completed") || !core.IsRetiredTopicStatus("archived") ||
		core.IsRetiredTopicStatus("active") {
		t.Fatal("retired status mismatch")
	}
	if !core.IsOwnedWorktreeHoldStatus("running") ||
		!core.IsOwnedWorktreeHoldStatus("waitingForHuman") ||
		core.IsOwnedWorktreeHoldStatus("archived") {
		t.Fatal("hold status mismatch")
	}
	if !core.SameWorktreePath("/work/a/", "/work/a") ||
		core.SameWorktreePath("/work/a", "/work/b") || core.SameWorktreePath("", "") {
		t.Fatal("same path mismatch")
	}
	title := core.NormalizeInboxAgentTitle(nil, core.InboxSessionID)
	if title == nil || *title != core.DefaultInboxTitle {
		t.Fatalf("inbox title = %v", title)
	}
	existing := "Custom"
	if got := core.NormalizeInboxAgentTitle(&existing, core.InboxSessionID); got == nil || *got != existing {
		t.Fatalf("existing title = %v", got)
	}
	if got := core.NormalizeInboxAgentTitle(nil, "other"); got != nil {
		t.Fatalf("non-inbox title = %v", got)
	}
	avatar := core.NormalizeInboxAgentAvatar(nil, core.InboxSessionID)
	if avatar == nil || *avatar != core.DefaultInboxAvatar {
		t.Fatalf("inbox avatar = %v", avatar)
	}
	avatarValue := "/custom.png"
	if got := core.NormalizeInboxAgentAvatar(&avatarValue, core.InboxSessionID); got == nil || *got != avatarValue {
		t.Fatalf("existing avatar = %v", got)
	}
}
