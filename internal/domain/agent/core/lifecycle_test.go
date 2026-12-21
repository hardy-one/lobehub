package core

import (
	"fmt"
	"testing"
	"time"
)

func TestLifecycleCopyAndTrashRules(t *testing.T) {
	source := "Original"
	empty := ""
	spaces := "   "
	if got := CopyAgentTitle(&source, nil); got != "Original (Copy)" {
		t.Fatalf("CopyAgentTitle default = %q", got)
	}
	if got := CopyAgentTitle(&source, &[]string{"Custom"}[0]); got != "Custom" {
		t.Fatalf("CopyAgentTitle requested = %q", got)
	}
	if got := CopyAgentTitle(&source, &empty); got != "Original (Copy)" {
		t.Fatalf("CopyAgentTitle empty requested = %q", got)
	}
	if got := CopyAgentTitle(nil, nil); got != "Copy" {
		t.Fatalf("CopyAgentTitle nil = %q", got)
	}
	if got := CopyAgentTitle(nil, &spaces); got != "   " {
		t.Fatalf("CopyAgentTitle whitespace requested = %q", got)
	}

	name := "  Alice  "
	title := "Helper"
	if got := AgentTrashTitle(&name, &title); got == nil || *got != "Alice" {
		t.Fatalf("AgentTrashTitle name = %#v", got)
	}
	if got := AgentTrashTitle(&spaces, &title); got == nil || *got != "Helper" {
		t.Fatalf("AgentTrashTitle fallback = %#v", got)
	}
	if got := AgentTrashTitle(nil, &spaces); got != nil {
		t.Fatalf("AgentTrashTitle blank = %#v", got)
	}

	deletedAt := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	if got := TrashExpiresAt(deletedAt); !got.Equal(deletedAt.Add(30 * 24 * time.Hour)) {
		t.Fatalf("TrashExpiresAt = %v", got)
	}
}

func TestLifecycleTransferAndGroupRules(t *testing.T) {
	if !CanTransferAgent("alice", "alice", AgentVisibilityPrivate, false) {
		t.Fatal("creator could not transfer private agent")
	}
	if !CanTransferAgent("owner", "alice", AgentVisibilityPublic, true) {
		t.Fatal("primary owner could not transfer shared agent")
	}
	if CanTransferAgent("owner", "alice", AgentVisibilityPrivate, true) {
		t.Fatal("primary owner transferred another member's private agent")
	}
	if CanTransferAgent("admin", "alice", AgentVisibilityPublic, false) {
		t.Fatal("co-admin transferred another member's agent")
	}
	if CanTransferAgent("", "alice", AgentVisibilityPublic, true) {
		t.Fatal("blank actor transferred agent")
	}

	if !CanManageTrash(WorkspaceRoleOwner) || !CanManageTrash(WorkspaceRoleAdmin) ||
		CanManageTrash(WorkspaceRoleMember) || CanManageTrash(WorkspaceRoleViewer) {
		t.Fatal("CanManageTrash mismatch")
	}
	if !IsOwnedGroupMembership(GroupRoleSupervisor, false, "") ||
		!IsOwnedGroupMembership("participant", true, "") ||
		IsOwnedGroupMembership("participant", false, "") ||
		IsOwnedGroupMembership(GroupRoleSupervisor, true, InboxAgentSlug) {
		t.Fatal("IsOwnedGroupMembership mismatch")
	}

	ids, err := ValidateTransferIDs([]string{"a", " b ", "a"})
	if err != nil || len(ids) != 2 || ids[0] != "a" || ids[1] != "b" {
		t.Fatalf("ValidateTransferIDs = %#v, %v", ids, err)
	}
	if _, err := ValidateTransferIDs(nil); err == nil {
		t.Fatal("empty transfer ids accepted")
	}
	if _, err := ValidateTransferIDs([]string{" "}); err == nil {
		t.Fatal("blank transfer id accepted")
	}
	tooMany := make([]string, MaxTransferAgents+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("agt_%03d", i)
	}
	if _, err := ValidateTransferIDs(tooMany); err == nil {
		t.Fatal("oversized transfer batch accepted")
	}
}
