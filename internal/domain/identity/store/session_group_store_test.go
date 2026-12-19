package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func TestSessionGroupStorePersonalScopeCRUDAndOrdering(t *testing.T) {
	resetSessionFixtures(t)
	insertUser(t, "u1")
	insertUser(t, "u2")

	base := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	now := base
	clock := func() time.Time { return now }
	s1 := store.NewSessionGroupStore(testDB, store.SessionGroupStoreOptions{UserID: "u1", Clock: clock})
	s2 := store.NewSessionGroupStore(testDB, store.SessionGroupStoreOptions{UserID: "u2", Clock: clock})
	ctx := context.Background()

	g1, err := s1.Create(ctx, store.SessionGroupCreateInput{Name: "A"})
	if err != nil {
		t.Fatalf("create g1: %v", err)
	}
	if !strings.HasPrefix(g1.ID, "sg_") || len(g1.ID) != 15 {
		t.Fatalf("expected sg_<12> generated id, got %q", g1.ID)
	}
	if g1.WorkspaceID != nil || g1.Sort != nil || g1.Visibility != "public" || g1.IsDeleted != nil {
		t.Fatalf("unexpected g1 defaults: %+v", g1)
	}
	if !g1.CreatedAt.Equal(base) || !g1.UpdatedAt.Equal(base) || !g1.AccessedAt.Equal(base) {
		t.Fatalf("expected clock timestamps, got %+v", g1)
	}

	now = base.Add(time.Minute)
	private := "private"
	g2, err := s1.Create(ctx, store.SessionGroupCreateInput{Name: "B", Sort: intPtr(10), Visibility: &private})
	if err != nil {
		t.Fatalf("create g2: %v", err)
	}
	if g2.Sort == nil || *g2.Sort != 10 || g2.Visibility != "private" {
		t.Fatalf("unexpected g2 fields: %+v", g2)
	}

	now = base.Add(2 * time.Minute)
	g3, err := s1.Create(ctx, store.SessionGroupCreateInput{Name: "C", Sort: intPtr(5)})
	if err != nil {
		t.Fatalf("create g3: %v", err)
	}
	now = base.Add(3 * time.Minute)
	g4, err := s1.Create(ctx, store.SessionGroupCreateInput{Name: "D", Sort: intPtr(5)})
	if err != nil {
		t.Fatalf("create g4: %v", err)
	}

	// sort ASC NULLS LAST, then created_at DESC for equal sort values.
	rows, err := s1.Query(ctx)
	if err != nil {
		t.Fatalf("query groups: %v", err)
	}
	wantOrder := []string{g4.ID, g3.ID, g2.ID, g1.ID}
	if len(rows) != len(wantOrder) {
		t.Fatalf("query returned %d groups, want %d: %+v", len(rows), len(wantOrder), rows)
	}
	for i, want := range wantOrder {
		if rows[i].ID != want {
			t.Fatalf("query order[%d] = %s, want %s (full=%+v)", i, rows[i].ID, want, rows)
		}
	}

	found, err := s1.FindByID(ctx, g2.ID)
	if err != nil || found == nil || found.Name != "B" || found.Sort == nil || *found.Sort != 10 {
		t.Fatalf("find g2: %+v err=%v", found, err)
	}
	if missing, err := s1.FindByID(ctx, "missing"); err != nil || missing != nil {
		t.Fatalf("missing find should be nil: %+v err=%v", missing, err)
	}

	// Cross-user personal isolation.
	if g, err := s2.FindByID(ctx, g2.ID); err != nil || g != nil {
		t.Fatalf("cross-user find should be nil: %+v err=%v", g, err)
	}
	if rows, err := s2.Query(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("cross-user query should be empty: %+v err=%v", rows, err)
	}
	if affected, err := s2.Update(ctx, g2.ID, store.SessionGroupUpdate{
		Name: store.SetOptional("hijack"),
	}); err != nil || affected != 0 {
		t.Fatalf("cross-user update should affect 0: %d err=%v", affected, err)
	}
	if affected, err := s2.Delete(ctx, g2.ID); err != nil || affected != 0 {
		t.Fatalf("cross-user delete should affect 0: %d err=%v", affected, err)
	}
	if affected, err := s2.PublishToWorkspace(ctx, g2.ID); err != nil || affected != 0 {
		t.Fatalf("cross-user publish should affect 0: %d err=%v", affected, err)
	}

	// Update name/sort and explicit NULL sort.
	now = base.Add(4 * time.Minute)
	affected, err := s1.Update(ctx, g1.ID, store.SessionGroupUpdate{
		Name: store.SetOptional("A2"),
		Sort: store.SetOptional(intPtr(1)),
	})
	if err != nil || affected != 1 {
		t.Fatalf("update g1: affected=%d err=%v", affected, err)
	}
	found, err = s1.FindByID(ctx, g1.ID)
	if err != nil || found == nil || found.Name != "A2" || found.Sort == nil || *found.Sort != 1 {
		t.Fatalf("updated g1: %+v err=%v", found, err)
	}
	if !found.UpdatedAt.Equal(now) {
		t.Fatalf("updated_at = %s, want %s", found.UpdatedAt, now)
	}
	affected, err = s1.Update(ctx, g1.ID, store.SessionGroupUpdate{
		Sort: store.SetOptional[*int](nil),
	})
	if err != nil || affected != 1 {
		t.Fatalf("clear sort: affected=%d err=%v", affected, err)
	}
	found, err = s1.FindByID(ctx, g1.ID)
	if err != nil || found == nil || found.Sort != nil {
		t.Fatalf("cleared sort should be NULL: %+v err=%v", found, err)
	}
	if affected, err := s1.Update(ctx, "missing", store.SessionGroupUpdate{
		Name: store.SetOptional("x"),
	}); err != nil || affected != 0 {
		t.Fatalf("missing update should affect 0: %d err=%v", affected, err)
	}

	// UpdateOrder applies owned rows and silently ignores out-of-scope rows.
	now = base.Add(5 * time.Minute)
	otherGroup, err := s2.Create(ctx, store.SessionGroupCreateInput{Name: "Other", Sort: intPtr(99)})
	if err != nil {
		t.Fatalf("create other group: %v", err)
	}
	if err := s1.UpdateOrder(ctx, []store.SessionGroupSort{
		{ID: g3.ID, Sort: 1},
		{ID: g4.ID, Sort: 2},
		{ID: g2.ID, Sort: 0},
		{ID: otherGroup.ID, Sort: 1},
	}); err != nil {
		t.Fatalf("update order: %v", err)
	}
	rows, err = s1.Query(ctx)
	if err != nil {
		t.Fatalf("query after reorder: %v", err)
	}
	wantOrder = []string{g2.ID, g3.ID, g4.ID, g1.ID}
	for i, want := range wantOrder {
		if rows[i].ID != want {
			t.Fatalf("reordered[%d] = %s, want %s", i, rows[i].ID, want)
		}
	}
	otherFound, err := s2.FindByID(ctx, otherGroup.ID)
	if err != nil || otherFound == nil || otherFound.Sort == nil || *otherFound.Sort != 99 {
		t.Fatalf("out-of-scope order update must be ignored: %+v err=%v", otherFound, err)
	}

	// Soft-deleted rows are hidden from reads/writes and survive DeleteAll.
	execSQL(t, `INSERT INTO session_groups (id, name, user_id, is_deleted, deleted_at)
		VALUES ('sg_soft', 'Soft', 'u1', true, now())`)
	if g, err := s1.FindByID(ctx, "sg_soft"); err != nil || g != nil {
		t.Fatalf("soft-deleted group should be hidden: %+v err=%v", g, err)
	}
	if affected, err := s1.Update(ctx, "sg_soft", store.SessionGroupUpdate{
		Name: store.SetOptional("x"),
	}); err != nil || affected != 0 {
		t.Fatalf("soft-deleted group update should affect 0: %d err=%v", affected, err)
	}
	if affected, err := s1.Delete(ctx, "sg_soft"); err != nil || affected != 0 {
		t.Fatalf("soft-deleted row delete should affect 0: %v err=%v", affected, err)
	}
	affected, err = s1.DeleteAll(ctx)
	if err != nil || affected != 4 {
		t.Fatalf("delete all live groups: affected=%d err=%v", affected, err)
	}
	if countRows(t, `SELECT count(*) FROM session_groups WHERE id = 'sg_soft'`) != 1 {
		t.Fatalf("soft-deleted row must survive DeleteAll")
	}
	if countRows(t, `SELECT count(*) FROM session_groups WHERE id = $1`, otherGroup.ID) != 1 {
		t.Fatalf("other user's group must survive DeleteAll")
	}
	affected, err = s2.DeleteAll(ctx)
	if err != nil || affected != 1 {
		t.Fatalf("delete all u2 groups: affected=%d err=%v", affected, err)
	}
}

func TestSessionGroupStoreWorkspaceScopeAndPublish(t *testing.T) {
	resetSessionFixtures(t)
	for _, id := range []string{"owner", "member", "outsider"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "owner")
	insertWorkspace(t, "ws2", "outsider")
	insertWorkspaceMember(t, "ws1", "owner", "owner", false)
	insertWorkspaceMember(t, "ws1", "member", "member", false)

	ctx := context.Background()
	now := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	ws1 := "ws1"
	ws2 := "ws2"
	blank := "  "
	wsOwner := store.NewSessionGroupStore(testDB, store.SessionGroupStoreOptions{UserID: "owner", WorkspaceID: &ws1, Clock: clock})
	wsMember := store.NewSessionGroupStore(testDB, store.SessionGroupStoreOptions{UserID: "member", WorkspaceID: &ws1, Clock: clock})
	wsOutsider := store.NewSessionGroupStore(testDB, store.SessionGroupStoreOptions{UserID: "outsider", WorkspaceID: &ws2, Clock: clock})
	personalOwner := store.NewSessionGroupStore(testDB, store.SessionGroupStoreOptions{UserID: "owner", Clock: clock})
	blankOwner := store.NewSessionGroupStore(testDB, store.SessionGroupStoreOptions{UserID: "owner", WorkspaceID: &blank, Clock: clock})

	pub, err := wsOwner.Create(ctx, store.SessionGroupCreateInput{Name: "Public"})
	if err != nil {
		t.Fatalf("create public: %v", err)
	}
	if pub.WorkspaceID == nil || *pub.WorkspaceID != "ws1" || pub.UserID != "owner" || pub.Visibility != "public" {
		t.Fatalf("unexpected workspace public group: %+v", pub)
	}
	private := "private"
	priv, err := wsOwner.Create(ctx, store.SessionGroupCreateInput{Name: "Private", Visibility: &private})
	if err != nil {
		t.Fatalf("create private: %v", err)
	}
	ownerVis := "owner"
	legacyOwner, err := wsOwner.Create(ctx, store.SessionGroupCreateInput{Name: "Legacy owner", Visibility: &ownerVis})
	if err != nil {
		t.Fatalf("create legacy owner group: %v", err)
	}

	// Same creator sees all three; another workspace member only sees public.
	rows, err := wsOwner.Query(ctx)
	if err != nil || len(rows) != 3 {
		t.Fatalf("owner workspace query = %+v err=%v", rows, err)
	}
	rows, err = wsMember.Query(ctx)
	if err != nil || len(rows) != 1 || rows[0].ID != pub.ID {
		t.Fatalf("member workspace query = %+v err=%v", rows, err)
	}
	if g, err := wsMember.FindByID(ctx, priv.ID); err != nil || g != nil {
		t.Fatalf("member must not see another's private group: %+v err=%v", g, err)
	}
	if g, err := wsMember.FindByID(ctx, legacyOwner.ID); err != nil || g != nil {
		t.Fatalf("member must not see another's owner-visibility group: %+v err=%v", g, err)
	}
	if g, err := wsMember.FindByID(ctx, pub.ID); err != nil || g == nil {
		t.Fatalf("member should see public group: %+v err=%v", g, err)
	}
	// Shared public folders can be renamed by any member; private ones cannot.
	if affected, err := wsMember.Update(ctx, pub.ID, store.SessionGroupUpdate{
		Name: store.SetOptional("Public renamed"),
	}); err != nil || affected != 1 {
		t.Fatalf("member update public: affected=%d err=%v", affected, err)
	}
	if affected, err := wsMember.Update(ctx, priv.ID, store.SessionGroupUpdate{
		Name: store.SetOptional("hijack"),
	}); err != nil || affected != 0 {
		t.Fatalf("member update private: affected=%d err=%v", affected, err)
	}
	if affected, err := wsMember.PublishToWorkspace(ctx, priv.ID); err != nil || affected != 0 {
		t.Fatalf("member publish private: affected=%d err=%v", affected, err)
	}
	if affected, err := wsMember.Delete(ctx, priv.ID); err != nil || affected != 0 {
		t.Fatalf("member delete private: affected=%d err=%v", affected, err)
	}

	// Other workspace and personal/blank scopes are isolated.
	if rows, err := wsOutsider.Query(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("cross-workspace query should be empty: %+v err=%v", rows, err)
	}
	if g, err := wsOutsider.FindByID(ctx, pub.ID); err != nil || g != nil {
		t.Fatalf("cross-workspace find should be nil: %+v err=%v", g, err)
	}
	if affected, err := wsOutsider.Update(ctx, pub.ID, store.SessionGroupUpdate{
		Name: store.SetOptional("hijack"),
	}); err != nil || affected != 0 {
		t.Fatalf("cross-workspace update: %d err=%v", affected, err)
	}
	if affected, err := wsOutsider.Delete(ctx, pub.ID); err != nil || affected != 0 {
		t.Fatalf("cross-workspace delete: %d err=%v", affected, err)
	}
	if affected, err := wsOutsider.PublishToWorkspace(ctx, pub.ID); err != nil || affected != 0 {
		t.Fatalf("cross-workspace publish: %d err=%v", affected, err)
	}
	if rows, err := personalOwner.Query(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("personal scope must not see workspace groups: %+v err=%v", rows, err)
	}
	personalGroup, err := personalOwner.Create(ctx, store.SessionGroupCreateInput{Name: "Personal"})
	if err != nil {
		t.Fatalf("create personal group: %v", err)
	}
	if personalGroup.WorkspaceID != nil {
		t.Fatalf("personal group workspace must be NULL, got %v", *personalGroup.WorkspaceID)
	}
	if rows, err := wsOwner.Query(ctx); err != nil || len(rows) != 3 {
		t.Fatalf("workspace scope must not see personal group: %+v err=%v", rows, err)
	}
	if g, err := blankOwner.FindByID(ctx, personalGroup.ID); err != nil || g == nil {
		t.Fatalf("blank workspace should normalize to personal and see personal group: %+v err=%v", g, err)
	}
	if g, err := blankOwner.FindByID(ctx, pub.ID); err != nil || g != nil {
		t.Fatalf("blank workspace must not see workspace group: %+v err=%v", g, err)
	}

	// PublishToWorkspace: one-way promotion and private-child refusal.
	if affected, err := wsOwner.PublishToWorkspace(ctx, priv.ID); err != nil || affected != 1 {
		t.Fatalf("publish empty private group: affected=%d err=%v", affected, err)
	}
	published, err := wsOwner.FindByID(ctx, priv.ID)
	if err != nil || published == nil || published.Visibility != "public" {
		t.Fatalf("published group: %+v err=%v", published, err)
	}
	if affected, err := wsOwner.PublishToWorkspace(ctx, priv.ID); err != nil || affected != 0 {
		t.Fatalf("republish public group should affect 0: %d err=%v", affected, err)
	}

	now = now.Add(time.Minute)
	guarded, err := wsOwner.Create(ctx, store.SessionGroupCreateInput{Name: "Guarded", Visibility: &private})
	if err != nil {
		t.Fatalf("create guarded group: %v", err)
	}
	insertSessionAgentFixture(t, "agt_private_child", "owner", &ws1, "private", false, &guarded.ID)
	affected, err := wsOwner.PublishToWorkspace(ctx, guarded.ID)
	if affected != 0 || !errors.Is(err, store.ErrSessionGroupHasPrivateChildren) {
		t.Fatalf("publish with private agent should be refused: affected=%d err=%v", affected, err)
	}
	var publishErr *store.SessionGroupPublishError
	if !errors.As(err, &publishErr) || publishErr.PrivateAgents != 1 || publishErr.PrivateChatGroups != 0 {
		t.Fatalf("unexpected publish error detail: %+v", publishErr)
	}
	stillPrivate, err := wsOwner.FindByID(ctx, guarded.ID)
	if err != nil || stillPrivate == nil || stillPrivate.Visibility != "private" {
		t.Fatalf("refused publish must leave group private: %+v err=%v", stillPrivate, err)
	}
	execSQL(t, `UPDATE agents SET visibility = 'public' WHERE id = 'agt_private_child'`)

	insertChatGroupFixture(t, "cg_private_child", "owner", &ws1, &guarded.ID, "private")
	affected, err = wsOwner.PublishToWorkspace(ctx, guarded.ID)
	if affected != 0 || !errors.Is(err, store.ErrSessionGroupHasPrivateChildren) {
		t.Fatalf("publish with private chat group should be refused: affected=%d err=%v", affected, err)
	}
	publishErr = nil
	if !errors.As(err, &publishErr) || publishErr.PrivateAgents != 0 || publishErr.PrivateChatGroups != 1 {
		t.Fatalf("unexpected chat-group publish error detail: %+v", publishErr)
	}
	execSQL(t, `UPDATE chat_groups SET visibility = 'public' WHERE id = 'cg_private_child'`)
	if affected, err := wsOwner.PublishToWorkspace(ctx, guarded.ID); err != nil || affected != 1 {
		t.Fatalf("publish after children made public: affected=%d err=%v", affected, err)
	}
}

func TestSessionGroupStoreDeleteCascadeAndScope(t *testing.T) {
	resetSessionFixtures(t)
	insertUser(t, "u1")
	insertUser(t, "u2")
	ctx := context.Background()
	s1 := store.NewSessionGroupStore(testDB, store.SessionGroupStoreOptions{UserID: "u1"})
	s2 := store.NewSessionGroupStore(testDB, store.SessionGroupStoreOptions{UserID: "u2"})

	g1, err := s1.Create(ctx, store.SessionGroupCreateInput{Name: "G1"})
	if err != nil {
		t.Fatalf("create g1: %v", err)
	}
	g2, err := s1.Create(ctx, store.SessionGroupCreateInput{Name: "G2"})
	if err != nil {
		t.Fatalf("create g2: %v", err)
	}
	other, err := s2.Create(ctx, store.SessionGroupCreateInput{Name: "Other"})
	if err != nil {
		t.Fatalf("create other: %v", err)
	}

	insertSessionRow(t, "ssn_g1", "g1", "u1", nil, &g1.ID, "agent", time.Now().UTC())
	insertSessionRow(t, "ssn_g2", "g2", "u1", nil, &g2.ID, "agent", time.Now().UTC())
	insertSessionAgentFixture(t, "agt_g1", "u1", nil, "public", false, &g1.ID)
	insertChatGroupFixture(t, "cg_g1", "u1", nil, &g1.ID, "public")

	affected, err := s1.Delete(ctx, g1.ID)
	if err != nil || affected != 1 {
		t.Fatalf("delete g1: affected=%d err=%v", affected, err)
	}
	if countRows(t, `SELECT count(*) FROM session_groups WHERE id = $1`, g1.ID) != 0 {
		t.Fatalf("deleted group row must be gone")
	}
	if countRows(t, `SELECT count(*) FROM sessions WHERE id = 'ssn_g1' AND group_id IS NULL`) != 1 {
		t.Fatalf("session group_id must be set NULL by FK cascade")
	}
	if countRows(t, `SELECT count(*) FROM agents WHERE id = 'agt_g1' AND session_group_id IS NULL`) != 1 {
		t.Fatalf("agent session_group_id must be set NULL by FK cascade")
	}
	if countRows(t, `SELECT count(*) FROM chat_groups WHERE id = 'cg_g1' AND group_id IS NULL`) != 1 {
		t.Fatalf("chat_group group_id must be set NULL by FK cascade")
	}
	if g, err := s2.Delete(ctx, g2.ID); err != nil || g != 0 {
		t.Fatalf("cross-user delete should affect 0: %d err=%v", g, err)
	}
	if found, err := s1.FindByID(ctx, g2.ID); err != nil || found == nil {
		t.Fatalf("g2 must survive cross-user delete: %+v err=%v", found, err)
	}
	if affected, err := s1.DeleteAll(ctx); err != nil || affected != 1 {
		t.Fatalf("delete all u1 groups: affected=%d err=%v", affected, err)
	}
	if found, err := s2.FindByID(ctx, other.ID); err != nil || found == nil {
		t.Fatalf("other user's group must survive: %+v err=%v", found, err)
	}
	if countRows(t, `SELECT count(*) FROM session_groups WHERE user_id = 'u1'`) != 0 {
		t.Fatalf("u1 groups must be gone after DeleteAll")
	}
}
