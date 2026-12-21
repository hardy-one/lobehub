package store_test

import (
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func TestChannelStoreSectionsCRUDScopeReorderAndUnique(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertChannelTestWorkspaceMember(t, "ws1", "alice", "owner")
	insertChannelTestWorkspaceMember(t, "ws1", "bob", "member")
	ctx := testContext(t)

	alice := newChannelStoreFor("alice", nil)
	bob := newChannelStoreFor("bob", nil)
	wsAlice := newChannelStoreFor("alice", strRef("ws1"))
	wsBob := newChannelStoreFor("bob", strRef("ws1"))

	s1, err := alice.CreateSection(ctx, store.CreateChannelSectionInput{
		Name: "  Work  ", Sort: intRef(10), Collapsed: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("CreateSection s1: %v", err)
	}
	if s1.ID == "" || s1.UserID != "alice" || s1.WorkspaceID != nil || s1.Name != "Work" ||
		s1.Sort == nil || *s1.Sort != 10 || !s1.Collapsed || s1.CreatedAt.IsZero() {
		t.Fatalf("unexpected s1: %#v", s1)
	}
	s2, err := alice.CreateSection(ctx, store.CreateChannelSectionInput{Name: "Personal", Sort: intRef(5)})
	if err != nil {
		t.Fatalf("CreateSection s2: %v", err)
	}
	s3, err := alice.CreateSection(ctx, store.CreateChannelSectionInput{Name: "Unsorted"})
	if err != nil {
		t.Fatalf("CreateSection s3: %v", err)
	}
	if s3.Sort != nil || s3.Collapsed {
		t.Fatalf("unexpected s3: %#v", s3)
	}
	if _, err := alice.CreateSection(ctx, store.CreateChannelSectionInput{Name: "Work"}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate name error = %v", err)
	}
	if _, err := alice.CreateSection(ctx, store.CreateChannelSectionInput{Name: "   "}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty name error = %v", err)
	}
	// Same name in another user scope is allowed.
	if _, err := bob.CreateSection(ctx, store.CreateChannelSectionInput{Name: "Work"}); err != nil {
		t.Fatalf("bob CreateSection: %v", err)
	}
	// Workspace scope is isolated from personal and other workspace users.
	wsS, err := wsAlice.CreateSection(ctx, store.CreateChannelSectionInput{Name: "Work"})
	if err != nil {
		t.Fatalf("wsAlice CreateSection: %v", err)
	}
	if wsS.WorkspaceID == nil || *wsS.WorkspaceID != "ws1" || wsS.UserID != "alice" {
		t.Fatalf("unexpected workspace section: %#v", wsS)
	}
	if _, err := wsAlice.CreateSection(ctx, store.CreateChannelSectionInput{Name: "Work"}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("workspace duplicate name error = %v", err)
	}

	list, err := alice.QuerySections(ctx)
	if err != nil || len(list) != 3 {
		t.Fatalf("QuerySections = %#v, %v", list, err)
	}
	if list[0].ID != s2.ID || list[1].ID != s1.ID || list[2].ID != s3.ID {
		t.Fatalf("unexpected section order: %s,%s,%s", list[0].ID, list[1].ID, list[2].ID)
	}
	if wsList, err := wsAlice.QuerySections(ctx); err != nil || len(wsList) != 1 || wsList[0].ID != wsS.ID {
		t.Fatalf("wsAlice QuerySections = %#v, %v", wsList, err)
	}
	if bobFind, err := bob.FindSection(ctx, s1.ID); err != nil || bobFind != nil {
		t.Fatalf("bob FindSection alice = %#v, %v", bobFind, err)
	}
	if wsFind, err := wsBob.FindSection(ctx, wsS.ID); err != nil || wsFind != nil {
		t.Fatalf("wsBob FindSection wsAlice = %#v, %v", wsFind, err)
	}
	if own, err := alice.FindSection(ctx, s1.ID); err != nil || own == nil || own.ID != s1.ID {
		t.Fatalf("alice FindSection = %#v, %v", own, err)
	}

	// Duplicate rename conflicts; valid rename/collapse/sort persists.
	if _, err := alice.UpdateSection(ctx, s1.ID, store.ChannelSectionUpdate{
		Name: store.SetOptional("Personal"),
	}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("rename duplicate error = %v", err)
	}
	updated, err := alice.UpdateSection(ctx, s1.ID, store.ChannelSectionUpdate{
		Name:      store.SetOptional("Work Updated"),
		Sort:      store.SetOptional(1),
		Collapsed: store.SetOptional(false),
	})
	if err != nil || updated == nil || updated.Name != "Work Updated" || updated.Sort == nil ||
		*updated.Sort != 1 || updated.Collapsed {
		t.Fatalf("UpdateSection = %#v, %v", updated, err)
	}
	if missing, err := alice.UpdateSection(ctx, "00000000-0000-0000-0000-000000000099", store.ChannelSectionUpdate{
		Name: store.SetOptional("x"),
	}); err != nil || missing != nil {
		t.Fatalf("UpdateSection missing = %#v, %v", missing, err)
	}
	if bobUpdated, err := bob.UpdateSection(ctx, s1.ID, store.ChannelSectionUpdate{
		Name: store.SetOptional("hacked"),
	}); err != nil || bobUpdated != nil {
		t.Fatalf("bob UpdateSection = %#v, %v", bobUpdated, err)
	}

	// Reorder requires the complete unique set of caller-owned sections.
	if _, err := alice.ReorderSections(ctx, []string{s1.ID, s1.ID}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("duplicate reorder error = %v", err)
	}
	if _, err := alice.ReorderSections(ctx, []string{s1.ID, s2.ID}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("incomplete reorder error = %v", err)
	}
	if _, err := alice.ReorderSections(ctx, []string{s1.ID, s2.ID, wsS.ID}); !errors.Is(err, store.ErrInvalidInput) && !errors.Is(err, store.ErrChannelSectionNotFound) {
		t.Fatalf("foreign reorder error = %v", err)
	}
	reordered, err := alice.ReorderSections(ctx, []string{s1.ID, s2.ID, s3.ID})
	if err != nil {
		t.Fatalf("ReorderSections: %v", err)
	}
	wantOrder := []string{s1.ID, s2.ID, s3.ID}
	for i, item := range reordered {
		if item.ID != wantOrder[i] || item.Sort == nil || *item.Sort != i {
			t.Fatalf("reorder[%d] = %#v", i, item)
		}
	}

	// Deleting a section clears channel_members.section_id via FK.
	ch := mustCreateChannel(t, alice, "Section channel")
	ownerMember, err := alice.QueryMembers(ctx, store.QueryChannelMembersParams{ChannelID: ch.ID})
	if err != nil || len(ownerMember.Items) != 1 {
		t.Fatalf("owner member = %#v, %v", ownerMember, err)
	}
	ownerID := ownerMember.Items[0].ID
	if _, err := alice.UpdateMember(ctx, ch.ID, ownerID, store.ChannelMemberUpdate{
		SectionID: store.SetOptional(strRef(s2.ID)),
	}); err != nil {
		t.Fatalf("bind section to member: %v", err)
	}
	if n, err := alice.DeleteSection(ctx, s2.ID); err != nil || n != 1 {
		t.Fatalf("DeleteSection s2 = %d, %v", n, err)
	}
	if n, err := alice.DeleteSection(ctx, s2.ID); err != nil || n != 0 {
		t.Fatalf("DeleteSection s2 twice = %d, %v", n, err)
	}
	if n, err := bob.DeleteSection(ctx, s1.ID); err != nil || n != 0 {
		t.Fatalf("bob DeleteSection alice = %d, %v", n, err)
	}
	cleared, err := alice.FindMember(ctx, ch.ID, ownerID)
	if err != nil || cleared == nil || cleared.SectionID != nil {
		t.Fatalf("member section after delete = %#v, %v", cleared, err)
	}
}

func TestChannelStoreMessageFilesAttachPermissionMetadataCascade(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertOpsFile(t, "file_alice_1", "alice", nil, "spec.pdf")
	insertOpsFile(t, "file_alice_2", "alice", nil, "diagram.png")
	insertOpsFile(t, "file_bob", "bob", nil, "bob.txt")
	insertOpsFile(t, "file_deleted", "alice", nil, "deleted.pdf")
	execSQL(t, `UPDATE files SET is_deleted = true WHERE id = 'file_deleted'`)
	ctx := testContext(t)

	alice := newChannelStoreFor("alice", nil)
	bob := newChannelStoreFor("bob", nil)
	carol := newChannelStoreFor("carol", nil)
	ch := mustCreateChannel(t, alice, "Files")
	addOpsUserMember(t, alice, ch.ID, "bob", "member")
	aliceMessage := mustOpsMessage(t, alice, ch.ID, "alice message")
	bobMessage := mustOpsMessage(t, bob, ch.ID, "bob message")

	attached, err := alice.AttachMessageFile(ctx, ch.ID, store.AttachChannelMessageFileInput{
		MessageID: aliceMessage.ID, FileID: "file_alice_1",
	})
	if err != nil {
		t.Fatalf("AttachMessageFile first: %v", err)
	}
	if attached.ID == "" || attached.MessageID != aliceMessage.ID || attached.FileID != "file_alice_1" ||
		attached.SortOrder != 0 || attached.FileName != "spec.pdf" ||
		attached.FileType != "application/pdf" || attached.FileSize != 1234 ||
		attached.FileURL != "https://files.example.test/file_alice_1" ||
		attached.FileMetadata["pages"] != float64(3) {
		t.Fatalf("unexpected attachment: %#v", attached)
	}
	second, err := alice.AttachMessageFile(ctx, ch.ID, store.AttachChannelMessageFileInput{
		MessageID: aliceMessage.ID, FileID: "file_alice_2",
	})
	if err != nil || second.SortOrder != 1 {
		t.Fatalf("AttachMessageFile second = %#v, %v", second, err)
	}
	explicit, err := alice.AttachMessageFile(ctx, ch.ID, store.AttachChannelMessageFileInput{
		MessageID: aliceMessage.ID, FileID: "file_bob", SortOrder: intRef(5),
	})
	if err == nil || !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("attach foreign file error = %v, %v", explicit, err)
	}
	if _, err := bob.AttachMessageFile(ctx, ch.ID, store.AttachChannelMessageFileInput{
		MessageID: bobMessage.ID, FileID: "file_bob",
	}); err != nil {
		t.Fatalf("bob attach own file: %v", err)
	}
	if _, err := bob.AttachMessageFile(ctx, ch.ID, store.AttachChannelMessageFileInput{
		MessageID: bobMessage.ID, FileID: "file_bob",
	}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate attach error = %v", err)
	}
	if _, err := alice.AttachMessageFile(ctx, ch.ID, store.AttachChannelMessageFileInput{
		MessageID: aliceMessage.ID, FileID: "file_alice_1",
	}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate attach alice error = %v", err)
	}
	if _, err := alice.AttachMessageFile(ctx, ch.ID, store.AttachChannelMessageFileInput{
		MessageID: aliceMessage.ID, FileID: "file_deleted",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("attach deleted file error = %v", err)
	}
	if _, err := alice.AttachMessageFile(ctx, ch.ID, store.AttachChannelMessageFileInput{
		MessageID: "00000000-0000-0000-0000-000000000099", FileID: "file_alice_1",
	}); !errors.Is(err, store.ErrChannelMessageNotFound) {
		t.Fatalf("attach missing message error = %v", err)
	}
	// Bob is a plain member and cannot attach to Alice's message.
	if _, err := bob.AttachMessageFile(ctx, ch.ID, store.AttachChannelMessageFileInput{
		MessageID: aliceMessage.ID, FileID: "file_bob",
	}); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("member attach to other message error = %v", err)
	}
	// Non-member is isolated as channel not found.
	if list, err := carol.QueryMessageFiles(ctx, ch.ID, aliceMessage.ID); !errors.Is(err, store.ErrChannelNotFound) {
		t.Fatalf("carol QueryMessageFiles = %#v, %v", list, err)
	}
	if _, err := carol.AttachMessageFile(ctx, ch.ID, store.AttachChannelMessageFileInput{
		MessageID: aliceMessage.ID, FileID: "file_bob",
	}); !errors.Is(err, store.ErrChannelNotFound) {
		t.Fatalf("carol AttachMessageFile error = %v", err)
	}

	files, err := bob.QueryMessageFiles(ctx, ch.ID, aliceMessage.ID)
	if err != nil || len(files) != 2 || files[0].FileID != "file_alice_1" || files[1].FileID != "file_alice_2" {
		t.Fatalf("QueryMessageFiles = %#v, %v", files, err)
	}
	// Owner can detach from another member's message.
	if n, err := alice.DetachMessageFile(ctx, ch.ID, bobMessage.ID, "file_bob"); err != nil || n != 1 {
		t.Fatalf("owner detach bob file = %d, %v", n, err)
	}
	if n, err := alice.DetachMessageFile(ctx, ch.ID, bobMessage.ID, "file_bob"); err != nil || n != 0 {
		t.Fatalf("detach missing attachment = %d, %v", n, err)
	}
	if n, err := bob.DetachMessageFile(ctx, ch.ID, aliceMessage.ID, "file_alice_1"); !errors.Is(err, store.ErrChannelForbidden) || n != 0 {
		t.Fatalf("member detach other message = %d, %v", n, err)
	}
	if n, err := alice.DetachMessageFile(ctx, ch.ID, aliceMessage.ID, "file_alice_1"); err != nil || n != 1 {
		t.Fatalf("detach alice file = %d, %v", n, err)
	}
	// Message deletion cascades attachments via FK.
	remaining, err := alice.QueryMessageFiles(ctx, ch.ID, aliceMessage.ID)
	if err != nil || len(remaining) != 1 || remaining[0].FileID != "file_alice_2" {
		t.Fatalf("remaining files = %#v, %v", remaining, err)
	}
	if _, err := alice.DeleteMessage(ctx, ch.ID, aliceMessage.ID); err != nil {
		t.Fatalf("DeleteMessage: %v", err)
	}
	var count int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM channel_message_files WHERE message_id = $1::uuid`, aliceMessage.ID).Scan(&count); err != nil {
		t.Fatalf("count attachments: %v", err)
	}
	if count != 0 {
		t.Fatalf("attachments after message delete = %d", count)
	}
}
