package store_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestWorkspaceInvitationStoreCreateAndFind(t *testing.T) {
	resetWorkspaceTables(t)

	const (
		ownerID      = "inv-owner"
		adminID      = "inv-admin"
		memberID     = "inv-member"
		outsiderID   = "inv-outsider"
		otherOwnerID = "inv-other-owner"
	)
	for _, id := range []string{ownerID, adminID, memberID, outsiderID, otherOwnerID} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 10, 1, 9, 30, 0, 0, time.UTC)
	seedWorkspace(t, "ws-inv-a", ownerID, "Invites A", "invites-a", t0)
	seedWorkspace(t, "ws-inv-b", otherOwnerID, "Invites B", "invites-b", t0)
	seedMember(t, "ws-inv-a", adminID, "admin", t0)
	seedMember(t, "ws-inv-a", memberID, "member", t0)

	inviteStore := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: ownerID,
		Clock:  fixedClock(t0),
	})
	created, err := inviteStore.CreateInvitation(context.Background(), store.CreateInvitationInput{
		WorkspaceID: "ws-inv-a",
	})
	if err != nil {
		t.Fatalf("create default invitation: %v", err)
	}
	if created.ID == "" || len(created.ID) != 16 {
		t.Fatalf("generated invitation id = %q, want 16 characters", created.ID)
	}
	if created.WorkspaceID != "ws-inv-a" || created.InviterID != ownerID {
		t.Fatalf("invitation owner fields = %+v", created)
	}
	if created.Email != nil || created.Role != "member" || created.Status != "pending" || created.Reusable {
		t.Fatalf("invitation defaults = %+v", created)
	}
	if len(created.Token) != 32 {
		t.Fatalf("generated token length = %d, want 32", len(created.Token))
	}
	if created.ExpiresAt == nil ||
		!created.ExpiresAt.Equal(t0.Add(store.InvitationExpiryDays*24*time.Hour)) {
		t.Fatalf("default expires_at = %v, want %v", created.ExpiresAt,
			t0.Add(store.InvitationExpiryDays*24*time.Hour))
	}
	if !created.CreatedAt.Equal(t0) || !created.UpdatedAt.Equal(t0) {
		t.Fatalf("invitation timestamps = %v/%v, want %v", created.CreatedAt, created.UpdatedAt, t0)
	}

	email := "invitee@example.com"
	customExpiry := t0.Add(48 * time.Hour)
	explicit, err := inviteStore.CreateInvitation(context.Background(), store.CreateInvitationInput{
		ID:          "inv-explicit",
		WorkspaceID: "ws-inv-a",
		Email:       &email,
		Role:        "admin",
		Token:       "token-explicit",
		ExpiresAt:   &customExpiry,
	})
	if err != nil {
		t.Fatalf("create explicit invitation: %v", err)
	}
	if explicit.ID != "inv-explicit" || explicit.Token != "token-explicit" ||
		explicit.Role != "admin" || explicit.Email == nil || *explicit.Email != email ||
		explicit.ExpiresAt == nil || !explicit.ExpiresAt.Equal(customExpiry) {
		t.Fatalf("explicit invitation = %+v", explicit)
	}

	second, err := inviteStore.CreateInvitation(context.Background(), store.CreateInvitationInput{
		WorkspaceID: "ws-inv-a",
	})
	if err != nil {
		t.Fatalf("create second invitation: %v", err)
	}
	if second.Token == created.Token || second.ID == created.ID {
		t.Fatalf("generated invitation values repeated: %+v vs %+v", created, second)
	}

	// Unique constraint mappings.
	_, err = inviteStore.CreateInvitation(context.Background(), store.CreateInvitationInput{
		WorkspaceID: "ws-inv-a",
		Token:       "token-explicit",
	})
	if !errors.Is(err, store.ErrInvitationTokenConflict) || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate token error = %v, want ErrInvitationTokenConflict/ErrConflict", err)
	}
	_, err = inviteStore.CreateInvitation(context.Background(), store.CreateInvitationInput{
		ID:          "inv-explicit",
		WorkspaceID: "ws-inv-a",
	})
	if !errors.Is(err, store.ErrInvitationIDConflict) || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate id error = %v, want ErrInvitationIDConflict/ErrConflict", err)
	}
	if _, err := inviteStore.CreateInvitation(context.Background(), store.CreateInvitationInput{
		WorkspaceID: "ws-inv-a", Role: "owner",
	}); !errors.Is(err, store.ErrInvalidRole) {
		t.Fatalf("owner role invitation error = %v, want ErrInvalidRole", err)
	}

	// Admin and Owner may create; regular members and outsiders may not.
	adminStore := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: adminID, Clock: fixedClock(t0),
	})
	adminInvite, err := adminStore.CreateInvitation(context.Background(), store.CreateInvitationInput{
		WorkspaceID: "ws-inv-a", Role: "viewer",
	})
	if err != nil || adminInvite.Role != "viewer" {
		t.Fatalf("admin invitation = %+v err=%v", adminInvite, err)
	}
	memberStore := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: memberID, Clock: fixedClock(t0),
	})
	if _, err := memberStore.CreateInvitation(context.Background(), store.CreateInvitationInput{
		WorkspaceID: "ws-inv-a",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member create invitation error = %v, want ErrPermissionDenied", err)
	}
	if _, err := memberStore.ListPendingInvitations(context.Background(), "ws-inv-a"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member list invitations error = %v, want ErrPermissionDenied", err)
	}
	outsiderStore := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: outsiderID, Clock: fixedClock(t0),
	})
	if _, err := outsiderStore.CreateInvitation(context.Background(), store.CreateInvitationInput{
		WorkspaceID: "ws-inv-a",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("outsider create invitation error = %v, want ErrPermissionDenied", err)
	}

	found, err := inviteStore.FindByToken(context.Background(), created.Token)
	if err != nil || found == nil || found.ID != created.ID {
		t.Fatalf("find by token = %+v err=%v", found, err)
	}
	if missing, err := inviteStore.FindByToken(context.Background(), "does-not-exist"); err != nil || missing != nil {
		t.Fatalf("unknown token = %+v err=%v", missing, err)
	}
	if empty, err := inviteStore.FindByToken(context.Background(), ""); err != nil || empty != nil {
		t.Fatalf("empty token = %+v err=%v", empty, err)
	}

	otherStore := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: otherOwnerID, Clock: fixedClock(t0),
	})
	otherInvite, err := otherStore.CreateInvitation(context.Background(),
		store.CreateInvitationInput{WorkspaceID: "ws-inv-b"})
	if err != nil {
		t.Fatalf("create other workspace invitation: %v", err)
	}
	// Unpinned token lookup is global (token is the secret), matching the
	// baseline findInvitationByToken.
	if foundOther, err := inviteStore.FindByToken(context.Background(), otherInvite.Token); err != nil ||
		foundOther == nil || foundOther.ID != otherInvite.ID {
		t.Fatalf("unpinned lookup of other workspace token = %+v err=%v", foundOther, err)
	}
	pinnedB := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: ownerID, WorkspaceID: stringPointer("ws-inv-b"), Clock: fixedClock(t0),
	})
	if leaked, err := pinnedB.FindByToken(context.Background(), created.Token); err != nil || leaked != nil {
		t.Fatalf("pinned store read other workspace token = %+v err=%v, want nil", leaked, err)
	}
	pinnedA := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: ownerID, WorkspaceID: stringPointer("ws-inv-a"), Clock: fixedClock(t0),
	})
	if pinnedFound, err := pinnedA.FindByToken(context.Background(), created.Token); err != nil ||
		pinnedFound == nil || pinnedFound.ID != created.ID {
		t.Fatalf("pinned store find own token = %+v err=%v", pinnedFound, err)
	}
}

func TestWorkspaceInvitationStoreLinkLifecycle(t *testing.T) {
	resetWorkspaceTables(t)

	const (
		ownerID      = "link-owner"
		adminID      = "link-admin"
		memberID     = "link-member"
		otherOwnerID = "link-other-owner"
	)
	for _, id := range []string{ownerID, adminID, memberID, otherOwnerID} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 10, 2, 8, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-link-a", ownerID, "Links A", "links-a", t0)
	seedWorkspace(t, "ws-link-b", otherOwnerID, "Links B", "links-b", t0)
	seedMember(t, "ws-link-a", adminID, "admin", t0)
	seedMember(t, "ws-link-a", memberID, "member", t0)

	now := t0
	clock := func() time.Time { return now }
	linkStore := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: ownerID, Clock: clock,
	})
	first, err := linkStore.CreateLinkInvitation(context.Background(), store.CreateLinkInvitationInput{
		WorkspaceID: "ws-link-a",
	})
	if err != nil {
		t.Fatalf("create never-expiring link: %v", err)
	}
	if !first.Reusable || first.Email != nil || first.ExpiresAt != nil ||
		first.Status != "pending" || first.Role != "member" || len(first.Token) != 32 {
		t.Fatalf("default link = %+v", first)
	}

	now = t0.Add(time.Second)
	expiry := now.Add(72 * time.Hour)
	second, err := linkStore.CreateLinkInvitation(context.Background(), store.CreateLinkInvitationInput{
		ID:          "link-two",
		WorkspaceID: "ws-link-a",
		Role:        "viewer",
		Token:       "link-two-token",
		ExpiresAt:   &expiry,
	})
	if err != nil {
		t.Fatalf("create expiring link: %v", err)
	}
	if second.ID != "link-two" || second.Token != "link-two-token" || second.Role != "viewer" ||
		second.ExpiresAt == nil || !second.ExpiresAt.Equal(expiry) {
		t.Fatalf("explicit link = %+v", second)
	}

	links, err := linkStore.ListLinkInvitations(context.Background(), "ws-link-a")
	if err != nil {
		t.Fatalf("list links: %v", err)
	}
	if len(links) != 2 || links[0].ID != second.ID || links[1].ID != first.ID {
		t.Fatalf("link ordering = %+v, want [%s %s]", links, second.ID, first.ID)
	}
	if count, err := linkStore.CountLinkInvitations(context.Background(), "ws-link-a"); err != nil || count != 2 {
		t.Fatalf("link count = %d err=%v, want 2", count, err)
	}

	// Expired links (including exactly at the boundary) and other workspaces
	// do not count as live.
	now = t0.Add(time.Hour)
	past := t0
	if _, err := linkStore.CreateLinkInvitation(context.Background(), store.CreateLinkInvitationInput{
		WorkspaceID: "ws-link-a", ExpiresAt: &past,
	}); err != nil {
		t.Fatalf("create expired link: %v", err)
	}
	boundary := now
	if _, err := linkStore.CreateLinkInvitation(context.Background(), store.CreateLinkInvitationInput{
		WorkspaceID: "ws-link-a", ExpiresAt: &boundary,
	}); err != nil {
		t.Fatalf("create boundary-expired link: %v", err)
	}
	single, err := linkStore.CreateInvitation(context.Background(), store.CreateInvitationInput{
		WorkspaceID: "ws-link-a",
	})
	if err != nil {
		t.Fatalf("create single-use invitation: %v", err)
	}
	otherStore := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: otherOwnerID, Clock: clock,
	})
	if _, err := otherStore.CreateLinkInvitation(context.Background(), store.CreateLinkInvitationInput{
		WorkspaceID: "ws-link-b",
	}); err != nil {
		t.Fatalf("create other workspace link: %v", err)
	}
	if links, err := linkStore.ListLinkInvitations(context.Background(), "ws-link-a"); err != nil ||
		len(links) != 2 {
		t.Fatalf("live links after exclusions = %+v err=%v, want 2", links, err)
	}
	if count, err := linkStore.CountLinkInvitations(context.Background(), "ws-link-a"); err != nil || count != 2 {
		t.Fatalf("live link count after exclusions = %d err=%v, want 2", count, err)
	}

	// Revocation is scoped to one pending reusable link of the workspace.
	if revoked, err := otherStore.RevokeLinkInvitation(context.Background(), "ws-link-b",
		first.ID); err != nil || revoked {
		t.Fatalf("revoke link from wrong workspace = %v err=%v, want false", revoked, err)
	}
	if revoked, err := linkStore.RevokeLinkInvitation(context.Background(), "ws-link-a",
		single.ID); err != nil || revoked {
		t.Fatalf("revoke single-use invitation as link = %v err=%v, want false", revoked, err)
	}
	if revoked, err := linkStore.RevokeLinkInvitation(context.Background(), "ws-link-a",
		"missing"); err != nil || revoked {
		t.Fatalf("revoke unknown link = %v err=%v, want false", revoked, err)
	}
	if revoked, err := linkStore.RevokeLinkInvitation(context.Background(), "ws-link-a",
		""); err != nil || revoked {
		t.Fatalf("revoke empty link = %v err=%v, want false", revoked, err)
	}
	revokeAt := now.Add(time.Minute)
	now = revokeAt
	revoked, err := linkStore.RevokeLinkInvitation(context.Background(), "ws-link-a", first.ID)
	if err != nil || !revoked {
		t.Fatalf("revoke live link = %v err=%v, want true", revoked, err)
	}
	if again, err := linkStore.RevokeLinkInvitation(context.Background(), "ws-link-a",
		first.ID); err != nil || again {
		t.Fatalf("revoke link again = %v err=%v, want false", again, err)
	}
	revokedRecord, err := linkStore.FindByToken(context.Background(), first.Token)
	if err != nil || revokedRecord == nil || revokedRecord.Status != "revoked" {
		t.Fatalf("revoked link record = %+v err=%v", revokedRecord, err)
	}
	if !revokedRecord.UpdatedAt.Equal(revokeAt) {
		t.Fatalf("revoked link updated_at = %v, want %v (baseline stamps it)", revokedRecord.UpdatedAt, revokeAt)
	}
	if current, err := linkStore.FindByToken(context.Background(), second.Token); err != nil ||
		current == nil || current.Status != "pending" {
		t.Fatalf("sibling link status = %+v err=%v, want pending", current, err)
	}
	if current, err := linkStore.FindByToken(context.Background(), single.Token); err != nil ||
		current == nil || current.Status != "pending" {
		t.Fatalf("single-use status = %+v err=%v, want pending", current, err)
	}
	links, err = linkStore.ListLinkInvitations(context.Background(), "ws-link-a")
	if err != nil || len(links) != 1 || links[0].ID != second.ID {
		t.Fatalf("live links after revoke = %+v err=%v, want only %s", links, err, second.ID)
	}
	if count, err := linkStore.CountLinkInvitations(context.Background(), "ws-link-a"); err != nil || count != 1 {
		t.Fatalf("live link count after revoke = %d err=%v, want 1", count, err)
	}

	// Pending single-use invitations exclude links and other workspaces.
	now = revokeAt.Add(time.Minute)
	firstPending, err := linkStore.CreateInvitation(context.Background(), store.CreateInvitationInput{
		WorkspaceID: "ws-link-a",
	})
	if err != nil {
		t.Fatalf("create first pending invitation: %v", err)
	}
	now = revokeAt.Add(2 * time.Minute)
	secondPending, err := linkStore.CreateInvitation(context.Background(), store.CreateInvitationInput{
		WorkspaceID: "ws-link-a",
	})
	if err != nil {
		t.Fatalf("create second pending invitation: %v", err)
	}
	pending, err := linkStore.ListPendingInvitations(context.Background(), "ws-link-a")
	if err != nil {
		t.Fatalf("list pending invitations: %v", err)
	}
	pendingIDs := make([]string, 0, len(pending))
	for _, invitation := range pending {
		pendingIDs = append(pendingIDs, invitation.ID)
	}
	if !reflect.DeepEqual(pendingIDs, []string{single.ID, firstPending.ID, secondPending.ID}) {
		t.Fatalf("pending invitation order = %v, want [%s %s %s]",
			pendingIDs, single.ID, firstPending.ID, secondPending.ID)
	}
	for _, invitation := range pending {
		if invitation.WorkspaceID != "ws-link-a" || invitation.Reusable {
			t.Fatalf("pending list leaked link or foreign invitation: %+v", invitation)
		}
	}

	// Non-managers cannot manage links.
	memberStore := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: memberID, Clock: clock,
	})
	if _, err := memberStore.ListLinkInvitations(context.Background(), "ws-link-a"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member list links error = %v, want ErrPermissionDenied", err)
	}
	if _, err := memberStore.CountLinkInvitations(context.Background(), "ws-link-a"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member count links error = %v, want ErrPermissionDenied", err)
	}
	if _, err := memberStore.RevokeLinkInvitation(context.Background(), "ws-link-a",
		second.ID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member revoke link error = %v, want ErrPermissionDenied", err)
	}

	// Deleting the workspace cascades only its invitations.
	if _, err := testDB.ExecContext(context.Background(),
		`DELETE FROM workspaces WHERE id = 'ws-link-a'`); err != nil {
		t.Fatalf("delete workspace: %v", err)
	}
	if got := countRows(t, "workspace_invitations", "workspace_id = $1", "ws-link-a"); got != 0 {
		t.Fatalf("invitations after workspace delete = %d, want 0", got)
	}
	if got := countRows(t, "workspace_invitations", "workspace_id = $1", "ws-link-b"); got != 1 {
		t.Fatalf("other workspace invitations after delete = %d, want 1", got)
	}
}

func TestWorkspaceInvitationStoreStatusTransitionsAndAccept(t *testing.T) {
	resetWorkspaceTables(t)

	const (
		ownerID      = "acc-owner"
		otherOwnerID = "acc-other-owner"
	)
	mustInsertUser(t, ownerID)
	mustInsertUser(t, otherOwnerID)
	t0 := time.Date(2026, 10, 3, 0, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-acc-a", ownerID, "Accept A", "accept-a", t0)
	seedWorkspace(t, "ws-acc-b", otherOwnerID, "Accept B", "accept-b", t0)

	now := t0
	clock := func() time.Time { return now }
	acceptStore := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: ownerID, Clock: clock,
	})
	otherStore := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: otherOwnerID, Clock: clock,
	})

	// UpdateInvitationStatus accepts only the baseline transition union.
	transition, err := acceptStore.CreateInvitation(context.Background(),
		store.CreateInvitationInput{WorkspaceID: "ws-acc-a"})
	if err != nil {
		t.Fatalf("create transition invitation: %v", err)
	}
	for _, invalid := range []string{"pending", "bogus", ""} {
		if _, err := acceptStore.UpdateInvitationStatus(context.Background(), "ws-acc-a",
			transition.ID, invalid); !errors.Is(err, store.ErrInvalidInvitationStatus) {
			t.Fatalf("update status %q error = %v, want ErrInvalidInvitationStatus", invalid, err)
		}
	}
	for _, status := range []string{"accepted", "expired", "revoked"} {
		updated, err := acceptStore.UpdateInvitationStatus(context.Background(), "ws-acc-a",
			transition.ID, status)
		if err != nil || updated == nil || updated.Status != status {
			t.Fatalf("update status to %s = %+v err=%v", status, updated, err)
		}
		if !updated.UpdatedAt.Equal(t0) {
			t.Fatalf("status update changed updated_at to %v, baseline leaves it at %v",
				updated.UpdatedAt, t0)
		}
	}
	if missing, err := acceptStore.UpdateInvitationStatus(context.Background(), "ws-acc-a",
		"missing", "accepted"); err != nil || missing != nil {
		t.Fatalf("update missing invitation status = %+v err=%v, want nil", missing, err)
	}
	foreignInvite, err := otherStore.CreateInvitation(context.Background(),
		store.CreateInvitationInput{WorkspaceID: "ws-acc-b"})
	if err != nil {
		t.Fatalf("create foreign invitation: %v", err)
	}
	if leaked, err := acceptStore.UpdateInvitationStatus(context.Background(), "ws-acc-a",
		foreignInvite.ID, "revoked"); err != nil || leaked != nil {
		t.Fatalf("cross-workspace status update = %+v err=%v, want nil", leaked, err)
	}
	if current, err := otherStore.FindByToken(context.Background(), foreignInvite.Token); err != nil ||
		current == nil || current.Status != "pending" {
		t.Fatalf("foreign invitation changed = %+v err=%v", current, err)
	}

	// RevokeInvitation is workspace-scoped and idempotent.
	toRevoke, err := acceptStore.CreateInvitation(context.Background(),
		store.CreateInvitationInput{WorkspaceID: "ws-acc-a"})
	if err != nil {
		t.Fatalf("create revoke invitation: %v", err)
	}
	if foreign, err := otherStore.RevokeInvitation(context.Background(), "ws-acc-b",
		toRevoke.ID); err != nil || foreign != nil {
		t.Fatalf("cross-workspace revoke = %+v err=%v, want nil", foreign, err)
	}
	now = t0.Add(10 * time.Minute)
	revoked, err := acceptStore.RevokeInvitation(context.Background(), "ws-acc-a", toRevoke.ID)
	if err != nil || revoked == nil || revoked.Status != "revoked" {
		t.Fatalf("revoke invitation = %+v err=%v", revoked, err)
	}
	if !revoked.UpdatedAt.Equal(t0) {
		t.Fatalf("revoke invitation updated_at = %v, baseline leaves it at %v", revoked.UpdatedAt, t0)
	}
	if again, err := acceptStore.RevokeInvitation(context.Background(), "ws-acc-a",
		toRevoke.ID); err != nil || again == nil || again.Status != "revoked" {
		t.Fatalf("revoke invitation again = %+v err=%v", again, err)
	}
	if missing, err := acceptStore.RevokeInvitation(context.Background(), "ws-acc-a",
		"missing"); err != nil || missing != nil {
		t.Fatalf("revoke missing invitation = %+v err=%v, want nil", missing, err)
	}

	// Single-use invitation: one accept, then repeated accept is rejected.
	now = t0.Add(time.Hour)
	single, err := acceptStore.CreateInvitation(context.Background(),
		store.CreateInvitationInput{WorkspaceID: "ws-acc-a"})
	if err != nil {
		t.Fatalf("create single-use invitation: %v", err)
	}
	now = t0.Add(2 * time.Hour)
	accepted, err := acceptStore.AcceptInvitation(context.Background(), single.Token)
	if err != nil || accepted == nil || accepted.Status != "accepted" {
		t.Fatalf("accept single-use invitation = %+v err=%v", accepted, err)
	}
	if !accepted.UpdatedAt.Equal(single.CreatedAt) {
		t.Fatalf("accept changed updated_at to %v, baseline leaves it at %v",
			accepted.UpdatedAt, single.CreatedAt)
	}
	if again, err := acceptStore.AcceptInvitation(context.Background(), single.Token); !errors.Is(err, store.ErrInvitationNotPending) {
		t.Fatalf("repeated accept = %+v err=%v, want ErrInvitationNotPending", again, err)
	}
	if current, err := acceptStore.FindByToken(context.Background(), single.Token); err != nil ||
		current == nil || current.Status != "accepted" {
		t.Fatalf("accepted invitation status = %+v err=%v", current, err)
	}
	pending, err := acceptStore.ListPendingInvitations(context.Background(), "ws-acc-a")
	if err != nil {
		t.Fatalf("list pending after accept: %v", err)
	}
	for _, invitation := range pending {
		if invitation.ID == single.ID {
			t.Fatalf("accepted invitation still listed pending: %+v", invitation)
		}
	}

	// Reusable links stay pending across repeated accepts.
	now = t0.Add(3 * time.Hour)
	link, err := acceptStore.CreateLinkInvitation(context.Background(),
		store.CreateLinkInvitationInput{WorkspaceID: "ws-acc-a"})
	if err != nil {
		t.Fatalf("create reusable link: %v", err)
	}
	now = t0.Add(4 * time.Hour)
	linkAccept, err := acceptStore.AcceptInvitation(context.Background(), link.Token)
	if err != nil || linkAccept == nil || linkAccept.Status != "pending" || !linkAccept.Reusable {
		t.Fatalf("first link accept = %+v err=%v", linkAccept, err)
	}
	now = t0.Add(5 * time.Hour)
	linkAcceptAgain, err := acceptStore.AcceptInvitation(context.Background(), link.Token)
	if err != nil || linkAcceptAgain == nil || linkAcceptAgain.Status != "pending" {
		t.Fatalf("second link accept = %+v err=%v", linkAcceptAgain, err)
	}

	// Expiry is strict: an invitation is live only while expires_at > now.
	expiringLinkExpiry := t0.Add(24 * time.Hour)
	now = t0.Add(6 * time.Hour)
	expiringLink, err := acceptStore.CreateLinkInvitation(context.Background(),
		store.CreateLinkInvitationInput{
			WorkspaceID: "ws-acc-a",
			ExpiresAt:   &expiringLinkExpiry,
		})
	if err != nil {
		t.Fatalf("create expiring link: %v", err)
	}
	now = expiringLinkExpiry.Add(-time.Second)
	if liveLink, err := acceptStore.AcceptInvitation(context.Background(), expiringLink.Token); err != nil ||
		liveLink == nil || liveLink.Status != "pending" {
		t.Fatalf("accept link before expiry = %+v err=%v", liveLink, err)
	}
	now = expiringLinkExpiry
	if expiredLink, err := acceptStore.AcceptInvitation(context.Background(), expiringLink.Token); !errors.Is(err, store.ErrInvitationExpired) {
		t.Fatalf("accept link at expiry = %+v err=%v, want ErrInvitationExpired", expiredLink, err)
	}
	if current, err := acceptStore.FindByToken(context.Background(), expiringLink.Token); err != nil ||
		current == nil || current.Status != "pending" {
		t.Fatalf("expired-but-pending link status = %+v err=%v, want pending", current, err)
	}

	now = t0.Add(30 * time.Hour)
	singleExpiry := now.Add(time.Hour)
	expiringSingle, err := acceptStore.CreateInvitation(context.Background(),
		store.CreateInvitationInput{
			WorkspaceID: "ws-acc-a",
			ExpiresAt:   &singleExpiry,
		})
	if err != nil {
		t.Fatalf("create expiring single invitation: %v", err)
	}
	now = singleExpiry
	if expiredSingle, err := acceptStore.AcceptInvitation(context.Background(), expiringSingle.Token); !errors.Is(err, store.ErrInvitationExpired) {
		t.Fatalf("accept single at expiry = %+v err=%v, want ErrInvitationExpired", expiredSingle, err)
	}
	if current, err := acceptStore.FindByToken(context.Background(), expiringSingle.Token); err != nil ||
		current == nil || current.Status != "pending" {
		t.Fatalf("expired single status after failed accept = %+v err=%v, want pending", current, err)
	}

	// Revoked and explicitly expired-status invitations are not acceptable.
	now = t0.Add(40 * time.Hour)
	acceptRevoked, err := acceptStore.CreateInvitation(context.Background(),
		store.CreateInvitationInput{WorkspaceID: "ws-acc-a"})
	if err != nil {
		t.Fatalf("create revoked invite: %v", err)
	}
	if _, err := acceptStore.RevokeInvitation(context.Background(), "ws-acc-a",
		acceptRevoked.ID); err != nil {
		t.Fatalf("revoke invite before accept: %v", err)
	}
	if _, err := acceptStore.AcceptInvitation(context.Background(), acceptRevoked.Token); !errors.Is(err, store.ErrInvitationNotPending) {
		t.Fatalf("accept revoked invitation error = %v, want ErrInvitationNotPending", err)
	}

	acceptExpired, err := acceptStore.CreateInvitation(context.Background(),
		store.CreateInvitationInput{WorkspaceID: "ws-acc-a"})
	if err != nil {
		t.Fatalf("create expired-status invite: %v", err)
	}
	if _, err := acceptStore.UpdateInvitationStatus(context.Background(), "ws-acc-a",
		acceptExpired.ID, "expired"); err != nil {
		t.Fatalf("mark invitation expired: %v", err)
	}
	if _, err := acceptStore.AcceptInvitation(context.Background(), acceptExpired.Token); !errors.Is(err, store.ErrInvitationNotPending) {
		t.Fatalf("accept expired-status invitation error = %v, want ErrInvitationNotPending", err)
	}

	// Unknown tokens and cross-workspace pins resolve to nil.
	if missing, err := acceptStore.AcceptInvitation(context.Background(), "does-not-exist"); err != nil || missing != nil {
		t.Fatalf("accept unknown token = %+v err=%v, want nil", missing, err)
	}
	if empty, err := acceptStore.AcceptInvitation(context.Background(), ""); err != nil || empty != nil {
		t.Fatalf("accept empty token = %+v err=%v, want nil", empty, err)
	}
	now = t0.Add(41 * time.Hour)
	ownPending, err := acceptStore.CreateInvitation(context.Background(),
		store.CreateInvitationInput{WorkspaceID: "ws-acc-a"})
	if err != nil {
		t.Fatalf("create pending invitation for pin test: %v", err)
	}
	pinnedB := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: ownerID, WorkspaceID: stringPointer("ws-acc-b"), Clock: clock,
	})
	if got, err := pinnedB.AcceptInvitation(context.Background(), ownPending.Token); err != nil || got != nil {
		t.Fatalf("pinned other-workspace accept = %+v err=%v, want nil", got, err)
	}
	if current, err := acceptStore.FindByToken(context.Background(), ownPending.Token); err != nil ||
		current == nil || current.Status != "pending" {
		t.Fatalf("pending invitation after rejected pinned accept = %+v err=%v", current, err)
	}
	pinnedA := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: ownerID, WorkspaceID: stringPointer("ws-acc-a"), Clock: clock,
	})
	if got, err := pinnedA.AcceptInvitation(context.Background(), foreignInvite.Token); err != nil || got != nil {
		t.Fatalf("pinned accept foreign token = %+v err=%v, want nil", got, err)
	}
	if acceptedOwn, err := pinnedA.AcceptInvitation(context.Background(), ownPending.Token); err != nil ||
		acceptedOwn == nil || acceptedOwn.Status != "accepted" {
		t.Fatalf("pinned accept own token = %+v err=%v", acceptedOwn, err)
	}
}

func TestWorkspaceInvitationStoreNilDBAndCanceledContext(t *testing.T) {
	ctx := context.Background()
	nilStores := []*store.WorkspaceInvitationStore{
		nil,
		store.NewWorkspaceInvitationStore(nil, store.WorkspaceInvitationStoreOptions{UserID: "u"}),
	}
	checkNil := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("%s error = %v, want ErrNilDB", name, err)
		}
	}
	for _, nilStore := range nilStores {
		_, err := nilStore.CreateInvitation(ctx, store.CreateInvitationInput{WorkspaceID: "ws"})
		checkNil("create invitation", err)
		_, err = nilStore.CreateLinkInvitation(ctx, store.CreateLinkInvitationInput{WorkspaceID: "ws"})
		checkNil("create link invitation", err)
		_, err = nilStore.FindByToken(ctx, "token")
		checkNil("find by token", err)
		_, err = nilStore.ListPendingInvitations(ctx, "ws")
		checkNil("list pending", err)
		_, err = nilStore.ListLinkInvitations(ctx, "ws")
		checkNil("list links", err)
		_, err = nilStore.CountLinkInvitations(ctx, "ws")
		checkNil("count links", err)
		_, err = nilStore.RevokeLinkInvitation(ctx, "ws", "id")
		checkNil("revoke link", err)
		_, err = nilStore.RevokeInvitation(ctx, "ws", "id")
		checkNil("revoke invitation", err)
		_, err = nilStore.UpdateInvitationStatus(ctx, "ws", "id", "accepted")
		checkNil("update status", err)
		_, err = nilStore.AcceptInvitation(ctx, "token")
		checkNil("accept invitation", err)
	}

	resetWorkspaceTables(t)
	const ownerID = "inv-c-owner"
	mustInsertUser(t, ownerID)
	now := time.Date(2026, 10, 4, 0, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-inv-cancel", ownerID, "Cancel", "cancel", now)
	liveStore := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: ownerID, Clock: fixedClock(now),
	})
	seeded, err := liveStore.CreateInvitation(context.Background(),
		store.CreateInvitationInput{WorkspaceID: "ws-inv-cancel"})
	if err != nil {
		t.Fatalf("seed invitation: %v", err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	checkCanceled := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("%s error = %v, want context.Canceled", name, err)
		}
	}
	_, err = liveStore.CreateInvitation(canceledCtx, store.CreateInvitationInput{
		WorkspaceID: "ws-inv-cancel",
	})
	checkCanceled("create invitation", err)
	_, err = liveStore.CreateLinkInvitation(canceledCtx, store.CreateLinkInvitationInput{
		WorkspaceID: "ws-inv-cancel",
	})
	checkCanceled("create link invitation", err)
	_, err = liveStore.FindByToken(canceledCtx, seeded.Token)
	checkCanceled("find by token", err)
	_, err = liveStore.ListPendingInvitations(canceledCtx, "ws-inv-cancel")
	checkCanceled("list pending", err)
	_, err = liveStore.ListLinkInvitations(canceledCtx, "ws-inv-cancel")
	checkCanceled("list links", err)
	_, err = liveStore.CountLinkInvitations(canceledCtx, "ws-inv-cancel")
	checkCanceled("count links", err)
	_, err = liveStore.RevokeLinkInvitation(canceledCtx, "ws-inv-cancel", seeded.ID)
	checkCanceled("revoke link", err)
	_, err = liveStore.RevokeInvitation(canceledCtx, "ws-inv-cancel", seeded.ID)
	checkCanceled("revoke invitation", err)
	_, err = liveStore.UpdateInvitationStatus(canceledCtx, "ws-inv-cancel", seeded.ID, "accepted")
	checkCanceled("update status", err)
	_, err = liveStore.AcceptInvitation(canceledCtx, seeded.Token)
	checkCanceled("accept invitation", err)

	unpinned := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: ownerID,
	})
	checkInvalid := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("%s error = %v, want ErrInvalidInput", name, err)
		}
	}
	_, err = unpinned.CreateInvitation(ctx, store.CreateInvitationInput{})
	checkInvalid("unscoped create invitation", err)
	_, err = unpinned.CreateLinkInvitation(ctx, store.CreateLinkInvitationInput{})
	checkInvalid("unscoped create link", err)
	_, err = unpinned.ListPendingInvitations(ctx, "")
	checkInvalid("unscoped list pending", err)
	_, err = unpinned.ListLinkInvitations(ctx, "")
	checkInvalid("unscoped list links", err)
	_, err = unpinned.CountLinkInvitations(ctx, "")
	checkInvalid("unscoped count links", err)
	_, err = unpinned.RevokeLinkInvitation(ctx, "", seeded.ID)
	checkInvalid("unscoped revoke link", err)
	_, err = unpinned.RevokeInvitation(ctx, "", seeded.ID)
	checkInvalid("unscoped revoke invitation", err)
	_, err = unpinned.UpdateInvitationStatus(ctx, "", seeded.ID, "accepted")
	checkInvalid("unscoped update status", err)

	pinned := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: ownerID, WorkspaceID: stringPointer("ws-inv-cancel"), Clock: fixedClock(now),
	})
	_, err = pinned.CreateInvitation(ctx, store.CreateInvitationInput{WorkspaceID: "other"})
	if !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("pinned create invitation error = %v, want ErrScopeMismatch", err)
	}
	_, err = pinned.CreateLinkInvitation(ctx, store.CreateLinkInvitationInput{WorkspaceID: "other"})
	if !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("pinned create link error = %v, want ErrScopeMismatch", err)
	}
	_, err = pinned.ListPendingInvitations(ctx, "other")
	if !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("pinned list pending error = %v, want ErrScopeMismatch", err)
	}
	_, err = pinned.ListLinkInvitations(ctx, "other")
	if !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("pinned list links error = %v, want ErrScopeMismatch", err)
	}
	_, err = pinned.CountLinkInvitations(ctx, "other")
	if !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("pinned count links error = %v, want ErrScopeMismatch", err)
	}
	_, err = pinned.RevokeLinkInvitation(ctx, "other", seeded.ID)
	if !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("pinned revoke link error = %v, want ErrScopeMismatch", err)
	}
	_, err = pinned.RevokeInvitation(ctx, "other", seeded.ID)
	if !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("pinned revoke invitation error = %v, want ErrScopeMismatch", err)
	}
	_, err = pinned.UpdateInvitationStatus(ctx, "other", seeded.ID, "accepted")
	if !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("pinned update status error = %v, want ErrScopeMismatch", err)
	}

	// Schema contract: a single-use invitation without expires_at violates
	// workspace_invitations_expiry_required (23514).
	_, rawErr := testDB.ExecContext(context.Background(), `
		INSERT INTO workspace_invitations (
			id, workspace_id, inviter_id, email, role, token, status,
			reusable, expires_at, created_at, updated_at
		) VALUES ('raw-inv', 'ws-inv-cancel', $1, NULL, 'member', 'raw-token',
			'pending', false, NULL, $2, $2)`,
		ownerID, now,
	)
	var pgErr *pgconn.PgError
	if !errors.As(rawErr, &pgErr) || pgErr.Code != "23514" ||
		pgErr.ConstraintName != "workspace_invitations_expiry_required" {
		t.Fatalf("single-use null expiry error = %v, want check violation 23514", rawErr)
	}
}
