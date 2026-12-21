package store_test

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

var shareTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

func TestTopicShareStoreEnableGetUpdateDisable(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	ws1 := ptr("ws1")
	ws2 := ptr("ws2")
	topics := []topicFixture{
		{ID: "tpc_alice_personal", UserID: "alice", Favorite: boolPtr(false)},
		{ID: "tpc_alice_personal_priv", UserID: "alice", Favorite: boolPtr(false), Visibility: ptr("private")},
		{ID: "tpc_bob_personal", UserID: "bob", Favorite: boolPtr(false)},
		{ID: "tpc_bob_ws1_pub", UserID: "bob", WorkspaceID: ws1, Favorite: boolPtr(false), Visibility: ptr("public")},
		{ID: "tpc_bob_ws1_pub2", UserID: "bob", WorkspaceID: ws1, Favorite: boolPtr(false), Visibility: ptr("public")},
		{ID: "tpc_alice_ws1_priv", UserID: "alice", WorkspaceID: ws1, Favorite: boolPtr(false), Visibility: ptr("private")},
		{ID: "tpc_carol_ws2_pub", UserID: "carol", WorkspaceID: ws2, Favorite: boolPtr(false), Visibility: ptr("public")},
		{ID: "tpc_visitor", UserID: "alice", Favorite: boolPtr(false), SenderID: ptr("visitor-1")},
		{ID: "tpc_trashed", UserID: "alice", Favorite: boolPtr(false), IsDeleted: boolPtr(true),
			DeletedAt: timePtr(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))},
	}
	for _, topic := range topics {
		insertTopicRow(t, topic)
	}

	t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	clock := t0
	ctx := testContext(t)
	alicePersonal := store.NewTopicShareStore(testDB, store.TopicShareStoreOptions{
		UserID: "alice",
		Clock:  func() time.Time { return clock },
	})

	created, err := alicePersonal.Enable(ctx, "tpc_alice_personal", nil)
	if err != nil {
		t.Fatalf("Enable default: %v", err)
	}
	if !shareTokenPattern.MatchString(created.ID) {
		t.Fatalf("share id = %q, want 22-char base64url token", created.ID)
	}
	if created.TopicID != "tpc_alice_personal" || created.UserID != "alice" ||
		created.Visibility != "private" || created.PageViewCount != 0 || created.WorkspaceID != nil {
		t.Fatalf("default share = %#v", created)
	}
	if !created.CreatedAt.Equal(t0) || !created.UpdatedAt.Equal(t0) || !created.AccessedAt.Equal(t0) {
		t.Fatalf("share timestamps = %v/%v/%v, want %v",
			created.CreatedAt, created.UpdatedAt, created.AccessedAt, t0)
	}

	// Enabling again returns the existing row unchanged, even with another visibility.
	existing, err := alicePersonal.Enable(ctx, "tpc_alice_personal", ptr("link"))
	if err != nil {
		t.Fatalf("Enable existing: %v", err)
	}
	if existing == nil || existing.ID != created.ID || existing.Visibility != "private" {
		t.Fatalf("existing share = %#v, want same private share %q", existing, created.ID)
	}

	// Explicit visibility and opt-in visitor topic.
	linkShare, err := alicePersonal.Enable(ctx, "tpc_alice_personal_priv", ptr("link"))
	if err != nil || linkShare == nil || linkShare.Visibility != "link" {
		t.Fatalf("Enable link = %#v, %v", linkShare, err)
	}
	if _, err := alicePersonal.Enable(ctx, "tpc_alice_personal", ptr("public")); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid enable visibility = %v", err)
	}
	requireMissingTopic := func(label string, err error) {
		t.Helper()
		if !errors.Is(err, store.ErrTopicNotFound) || !errors.Is(err, store.ErrReferenceViolation) {
			t.Fatalf("%s = %v, want ErrTopicNotFound + ErrReferenceViolation", label, err)
		}
		var typed *store.Error
		if !errors.As(err, &typed) || typed.Kind != store.ErrorKindReference {
			t.Fatalf("%s typed error = %#v", label, typed)
		}
		if strings.Contains(err.Error(), "SELECT") || strings.Contains(err.Error(), "INSERT") {
			t.Fatalf("%s leaked SQL: %v", label, err)
		}
	}
	_, err = alicePersonal.Enable(ctx, "tpc_missing", nil)
	requireMissingTopic("enable missing topic", err)
	_, err = alicePersonal.Enable(ctx, "tpc_bob_personal", nil)
	requireMissingTopic("enable cross-user topic", err)
	_, err = alicePersonal.Enable(ctx, "tpc_trashed", nil)
	requireMissingTopic("enable trashed topic", err)
	_, err = alicePersonal.Enable(ctx, "tpc_visitor", nil)
	requireMissingTopic("enable visitor topic default", err)
	alicePersonalVisitor := store.NewTopicShareStore(testDB, store.TopicShareStoreOptions{
		UserID: "alice", IncludeShareVisitor: true, Clock: func() time.Time { return clock },
	})
	if visitorShare, err := alicePersonalVisitor.Enable(ctx, "tpc_visitor", nil); err != nil ||
		visitorShare == nil || visitorShare.UserID != "alice" {
		t.Fatalf("Enable visitor opt-in = %#v, %v", visitorShare, err)
	}

	// Reads and updates stay scoped.
	got, err := alicePersonal.GetByTopicID(ctx, "tpc_alice_personal")
	if err != nil || got == nil || got.ID != created.ID || got.Visibility != "private" {
		t.Fatalf("GetByTopicID = %#v, %v", got, err)
	}
	for _, id := range []string{"", "tpc_missing", "tpc_bob_personal", "tpc_alice_ws1_priv"} {
		if rec, err := alicePersonal.GetByTopicID(ctx, id); err != nil || rec != nil {
			t.Fatalf("GetByTopicID(%q) = %#v, %v", id, rec, err)
		}
	}
	if rec, err := store.NewTopicShareStore(testDB, store.TopicShareStoreOptions{UserID: "bob"}).
		GetByTopicID(ctx, "tpc_alice_personal"); err != nil || rec != nil {
		t.Fatalf("cross-user GetByTopicID = %#v, %v", rec, err)
	}

	t1 := t0.Add(time.Hour)
	clock = t1
	updated, err := alicePersonal.UpdateVisibility(ctx, "tpc_alice_personal", ptr("link"))
	if err != nil || updated == nil || updated.Visibility != "link" ||
		!updated.UpdatedAt.Equal(t1) || !updated.CreatedAt.Equal(t0) || updated.PageViewCount != 0 {
		t.Fatalf("UpdateVisibility = %#v, %v", updated, err)
	}
	for _, bad := range []*string{nil, ptr("public"), ptr("")} {
		if _, err := alicePersonal.UpdateVisibility(ctx, "tpc_alice_personal", bad); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("UpdateVisibility invalid %v = %v", bad, err)
		}
	}
	if rec, err := alicePersonal.UpdateVisibility(ctx, "tpc_missing", ptr("private")); err != nil || rec != nil {
		t.Fatalf("UpdateVisibility missing = %#v, %v", rec, err)
	}
	if rec, err := alicePersonal.UpdateVisibility(ctx, "", ptr("private")); err != nil || rec != nil {
		t.Fatalf("UpdateVisibility empty = %#v, %v", rec, err)
	}
	if rec, err := store.NewTopicShareStore(testDB, store.TopicShareStoreOptions{UserID: "bob"}).
		UpdateVisibility(ctx, "tpc_alice_personal", ptr("private")); err != nil || rec != nil {
		t.Fatalf("cross-user UpdateVisibility = %#v, %v", rec, err)
	}

	// Workspace mode: share owner stays the topic creator, while workspace
	// visibility gates management.
	aliceWS1 := store.NewTopicShareStore(testDB, store.TopicShareStoreOptions{
		UserID: "alice", WorkspaceID: ws1, Clock: func() time.Time { return clock },
	})
	bobWS1 := store.NewTopicShareStore(testDB, store.TopicShareStoreOptions{UserID: "bob", WorkspaceID: ws1})
	bobPersonal := store.NewTopicShareStore(testDB, store.TopicShareStoreOptions{UserID: "bob"})
	carolWS2 := store.NewTopicShareStore(testDB, store.TopicShareStoreOptions{UserID: "carol", WorkspaceID: ws2})

	wsShare, err := aliceWS1.Enable(ctx, "tpc_bob_ws1_pub", ptr("link"))
	if err != nil {
		t.Fatalf("workspace Enable teammate public topic: %v", err)
	}
	if wsShare == nil || wsShare.UserID != "bob" || wsShare.WorkspaceID == nil ||
		*wsShare.WorkspaceID != "ws1" || wsShare.Visibility != "link" {
		t.Fatalf("workspace share = %#v, want owner bob in ws1", wsShare)
	}
	if rec, err := bobWS1.GetByTopicID(ctx, "tpc_bob_ws1_pub"); err != nil || rec == nil || rec.ID != wsShare.ID {
		t.Fatalf("bob workspace GetByTopicID = %#v, %v", rec, err)
	}
	if rec, err := bobPersonal.GetByTopicID(ctx, "tpc_bob_ws1_pub"); err != nil || rec != nil {
		t.Fatalf("bob personal GetByTopicID = %#v, %v", rec, err)
	}
	if rec, err := alicePersonal.GetByTopicID(ctx, "tpc_bob_ws1_pub"); err != nil || rec != nil {
		t.Fatalf("alice personal GetByTopicID = %#v, %v", rec, err)
	}
	if rec, err := carolWS2.GetByTopicID(ctx, "tpc_bob_ws1_pub"); err != nil || rec != nil {
		t.Fatalf("cross-workspace GetByTopicID = %#v, %v", rec, err)
	}
	if rec, err := bobWS1.UpdateVisibility(ctx, "tpc_bob_ws1_pub", ptr("private")); err != nil ||
		rec == nil || rec.Visibility != "private" {
		t.Fatalf("workspace UpdateVisibility = %#v, %v", rec, err)
	}

	// Another workspace admin can enable a teammate topic; owner remains bob.
	wsShare2, err := aliceWS1.Enable(ctx, "tpc_bob_ws1_pub2", nil)
	if err != nil || wsShare2 == nil || wsShare2.UserID != "bob" || wsShare2.Visibility != "private" {
		t.Fatalf("enable second teammate topic = %#v, %v", wsShare2, err)
	}
	if _, err := aliceWS1.Enable(ctx, "tpc_carol_ws2_pub", nil); !errors.Is(err, store.ErrTopicNotFound) {
		t.Fatalf("cross-workspace Enable = %v, want ErrTopicNotFound", err)
	}

	// Private topic in workspace is only visible to its creator/scope owner.
	privShare, err := aliceWS1.Enable(ctx, "tpc_alice_ws1_priv", nil)
	if err != nil || privShare == nil || privShare.UserID != "alice" {
		t.Fatalf("Enable private topic = %#v, %v", privShare, err)
	}
	if rec, err := bobWS1.GetByTopicID(ctx, "tpc_alice_ws1_priv"); err != nil || rec != nil {
		t.Fatalf("bob GetByTopicID private = %#v, %v", rec, err)
	}
	if rec, err := bobWS1.UpdateVisibility(ctx, "tpc_alice_ws1_priv", ptr("link")); err != nil || rec != nil {
		t.Fatalf("bob UpdateVisibility private = %#v, %v", rec, err)
	}
	if _, err := bobWS1.DeleteByTopicID(ctx, "tpc_alice_ws1_priv"); !errors.Is(err, store.ErrTopicNotFound) {
		t.Fatalf("bob DeleteByTopicID private = %v, want ErrTopicNotFound", err)
	}

	// Disable removes the share row; missing/invisible topics are NotFound.
	if deleted, err := alicePersonal.DeleteByTopicID(ctx, "tpc_alice_personal"); err != nil || deleted != 1 {
		t.Fatalf("DeleteByTopicID = %d, %v", deleted, err)
	}
	if rec, err := alicePersonal.GetByTopicID(ctx, "tpc_alice_personal"); err != nil || rec != nil {
		t.Fatalf("Get after disable = %#v, %v", rec, err)
	}
	if deleted, err := alicePersonal.DeleteByTopicID(ctx, "tpc_alice_personal"); err != nil || deleted != 0 {
		t.Fatalf("DeleteByTopicID already disabled = %d, %v", deleted, err)
	}
	if deleted, err := alicePersonal.DeleteByTopicID(ctx, ""); err != nil || deleted != 0 {
		t.Fatalf("DeleteByTopicID empty = %d, %v", deleted, err)
	}
	for _, id := range []string{"tpc_missing", "tpc_bob_personal", "tpc_trashed", "tpc_visitor"} {
		_, err := alicePersonal.DeleteByTopicID(ctx, id)
		requireMissingTopic("disable "+id, err)
	}
}

func TestTopicShareStoreAccessMetadataAndPageView(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertChatGroup(t, "grp_a", "alice", nil, "public")
	ws1 := ptr("ws1")
	at := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	deletedAt := at.Add(time.Hour)
	topics := []topicFixture{
		{ID: "tpc_shared", UserID: "alice", Favorite: boolPtr(false), Title: ptr("Shared title"),
			AgentID: ptr("agt_a"), GroupID: ptr("grp_a")},
		{ID: "tpc_ws", UserID: "alice", WorkspaceID: ws1, Favorite: boolPtr(false),
			Title: ptr("Workspace title"), Visibility: ptr("public")},
		{ID: "tpc_trashed", UserID: "alice", Favorite: boolPtr(false), Title: ptr("Trashed"),
			IsDeleted: boolPtr(true), DeletedAt: &deletedAt},
		{ID: "tpc_deleted_at_only", UserID: "alice", Favorite: boolPtr(false),
			Title: ptr("Deleted at only"), DeletedAt: &deletedAt},
		{ID: "tpc_no_share", UserID: "alice", Favorite: boolPtr(false), Title: ptr("No share")},
	}
	for _, topic := range topics {
		insertTopicRow(t, topic)
	}
	shares := []topicShareFixture{
		{ID: "share_private", TopicID: "tpc_shared", UserID: "alice", Visibility: "private",
			PageViewCount: 3, AccessedAt: at, CreatedAt: at, UpdatedAt: at},
		{ID: "share_link", TopicID: "tpc_ws", UserID: "alice", Visibility: "link",
			PageViewCount: 1, AccessedAt: at, CreatedAt: at, UpdatedAt: at, WorkspaceID: ws1},
		{ID: "share_trashed", TopicID: "tpc_trashed", UserID: "alice", Visibility: "link",
			AccessedAt: at, CreatedAt: at, UpdatedAt: at},
		{ID: "share_deleted_at_only", TopicID: "tpc_deleted_at_only", UserID: "alice",
			Visibility: "link", AccessedAt: at, CreatedAt: at, UpdatedAt: at},
	}
	for _, share := range shares {
		insertTopicShareRow(t, share)
	}

	ctx := testContext(t)
	alice := store.NewTopicShareStore(testDB, store.TopicShareStoreOptions{UserID: "alice"})
	private, err := alice.FindByShareID(ctx, "share_private")
	if err != nil {
		t.Fatalf("FindByShareID private: %v", err)
	}
	if private == nil || private.ShareID != "share_private" || private.TopicID != "tpc_shared" ||
		private.OwnerID != "alice" || private.Visibility != "private" || private.PageViewCount != 3 ||
		private.WorkspaceID != nil || private.Title == nil || *private.Title != "Shared title" ||
		private.AgentID == nil || *private.AgentID != "agt_a" ||
		private.GroupID == nil || *private.GroupID != "grp_a" {
		t.Fatalf("private access metadata = %#v", private)
	}
	link, err := alice.FindByShareID(ctx, "share_link")
	if err != nil || link == nil || link.Visibility != "link" || link.PageViewCount != 1 ||
		link.WorkspaceID == nil || *link.WorkspaceID != "ws1" ||
		link.Title == nil || *link.Title != "Workspace title" ||
		link.AgentID != nil || link.GroupID != nil {
		t.Fatalf("link access metadata = %#v, %v", link, err)
	}

	// Public-link lookup is unscoped and only hides trashed topics.
	for _, s := range []*store.TopicShareStore{
		alice,
		store.NewTopicShareStore(testDB, store.TopicShareStoreOptions{UserID: "bob"}),
		store.NewTopicShareStore(testDB, store.TopicShareStoreOptions{}),
	} {
		if rec, err := s.FindByShareID(ctx, "share_private"); err != nil || rec == nil || rec.ShareID != "share_private" {
			t.Fatalf("unscoped FindByShareID = %#v, %v", rec, err)
		}
	}
	if rec, err := alice.FindByShareID(ctx, "share_trashed"); err != nil || rec != nil {
		t.Fatalf("trashed topic share = %#v, %v", rec, err)
	}
	if rec, err := alice.FindByShareID(ctx, "share_deleted_at_only"); err != nil ||
		rec == nil || rec.ShareID != "share_deleted_at_only" {
		t.Fatalf("deleted_at-only topic share = %#v, %v", rec, err)
	}
	for _, id := range []string{"", "missing"} {
		if rec, err := alice.FindByShareID(ctx, id); err != nil || rec != nil {
			t.Fatalf("FindByShareID(%q) = %#v, %v", id, rec, err)
		}
	}

	// Page view increment returns the updated row and leaves timestamps alone.
	incremented, err := alice.IncrementPageView(ctx, "share_private")
	if err != nil || incremented == nil || incremented.ID != "share_private" ||
		incremented.PageViewCount != 4 {
		t.Fatalf("IncrementPageView = %#v, %v", incremented, err)
	}
	var (
		pageViewCount int
		updatedAt     time.Time
		accessedAt    time.Time
	)
	if err := testDB.QueryRowContext(ctx,
		`SELECT page_view_count, updated_at, accessed_at FROM topic_shares WHERE id = $1`,
		"share_private").Scan(&pageViewCount, &updatedAt, &accessedAt); err != nil {
		t.Fatalf("query topic share after increment: %v", err)
	}
	if pageViewCount != 4 || !updatedAt.Equal(at) || !accessedAt.Equal(at) {
		t.Fatalf("increment persisted = count %d updated %v accessed %v, want 4/at/at",
			pageViewCount, updatedAt, accessedAt)
	}
	for _, id := range []string{"", "missing"} {
		if rec, err := alice.IncrementPageView(ctx, id); err != nil || rec != nil {
			t.Fatalf("IncrementPageView(%q) = %#v, %v", id, rec, err)
		}
	}
}

func TestTopicShareStoreNilDatabaseCanceledAndErrors(t *testing.T) {
	ctx := context.Background()
	var nilStore *store.TopicShareStore
	if _, err := nilStore.FindByShareID(ctx, "share_x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil receiver FindByShareID = %v", err)
	}
	noDB := store.NewTopicShareStore(nil, store.TopicShareStoreOptions{UserID: "alice"})
	ops := []struct {
		name string
		run  func() error
	}{
		{"Enable", func() error { _, err := noDB.Enable(ctx, "tpc_x", nil); return err }},
		{"GetByTopicID", func() error { _, err := noDB.GetByTopicID(ctx, "tpc_x"); return err }},
		{"UpdateVisibility", func() error {
			_, err := noDB.UpdateVisibility(ctx, "tpc_x", ptr("link"))
			return err
		}},
		{"DeleteByTopicID", func() error { _, err := noDB.DeleteByTopicID(ctx, "tpc_x"); return err }},
		{"FindByShareID", func() error { _, err := noDB.FindByShareID(ctx, "share_x"); return err }},
		{"IncrementPageView", func() error { _, err := noDB.IncrementPageView(ctx, "share_x"); return err }},
	}
	for _, op := range ops {
		if err := op.run(); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil db %s = %v, want ErrNilDB", op.name, err)
		}
	}

	resetDatabase(t)
	insertUser(t, "alice")
	insertTopicRow(t, topicFixture{ID: "tpc_a", UserID: "alice", Favorite: boolPtr(false)})
	noUser := store.NewTopicShareStore(testDB, store.TopicShareStoreOptions{})
	if _, err := noUser.Enable(ctx, "tpc_a", nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Enable without user id = %v, want ErrInvalidInput", err)
	}
	withDB := store.NewTopicShareStore(testDB, store.TopicShareStoreOptions{UserID: "alice"})
	if _, err := withDB.Enable(ctx, "", nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Enable blank topic id = %v, want ErrInvalidInput", err)
	}
	if _, err := withDB.Enable(ctx, "tpc_missing", nil); !errors.Is(err, store.ErrTopicNotFound) {
		t.Fatalf("Enable missing topic = %v, want ErrTopicNotFound", err)
	} else if strings.Contains(err.Error(), "SELECT") || strings.Contains(err.Error(), "INSERT") {
		t.Fatalf("ErrTopicNotFound leaked SQL: %v", err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := withDB.Enable(canceled, "tpc_a", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Enable = %v", err)
	}
	if _, err := withDB.GetByTopicID(canceled, "tpc_a"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled GetByTopicID = %v", err)
	}
	if _, err := withDB.UpdateVisibility(canceled, "tpc_a", ptr("link")); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled UpdateVisibility = %v", err)
	}
	if _, err := withDB.DeleteByTopicID(canceled, "tpc_a"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled DeleteByTopicID = %v", err)
	}
	if _, err := withDB.FindByShareID(canceled, "share_x"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled FindByShareID = %v", err)
	}
	if _, err := withDB.IncrementPageView(canceled, "share_x"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled IncrementPageView = %v", err)
	}
}
