package store_test

import (
	"testing"

	"errors"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func newEmojiPackStoreFor(userID string, workspaceID *string) *store.EmojiPackStore {
	return store.NewEmojiPackStore(testDB, store.EmojiPackStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
	})
}

func insertGlobalFileRow(t *testing.T, hash string) {
	t.Helper()
	execSQL(t, `INSERT INTO global_files (hash_id, file_type, size, url)
		VALUES ($1, 'image/png', 32, $2) ON CONFLICT (hash_id) DO NOTHING`,
		hash, "https://files.example.test/"+hash)
}

func insertEmojiPackRow(
	t *testing.T,
	id, scope string,
	userID, workspaceID *string,
	kind, title, visibility string,
	removedAt *time.Time,
) {
	t.Helper()
	execSQL(t, `INSERT INTO emoji_packs (
		id, scope, user_id, workspace_id, kind, title, removed_at, visibility,
		accessed_at, created_at, updated_at
	) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9, $9)`,
		id, scope, nullableFixtureString(userID), nullableFixtureString(workspaceID),
		kind, title, nullableFixtureTime(removedAt), visibility, time_now())
}

func time_now() time.Time { return time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC) }

func isStoreError(err, target error) bool { return errors.Is(err, target) }

func insertCustomEmojiRow(
	t *testing.T,
	id, packID string,
	userID *string,
	fileHash, name string,
	keywords, boundEmojis string,
	animated bool,
	width, height *int,
	sortOrder int,
	removedAt *time.Time,
) {
	t.Helper()
	var widthArg, heightArg any
	if width != nil {
		widthArg = *width
	}
	if height != nil {
		heightArg = *height
	}
	execSQL(t, `INSERT INTO custom_emojis (
		id, pack_id, user_id, file_hash, name, keywords, bound_emojis, animated,
		width, height, sort_order, removed_at, accessed_at, created_at, updated_at
	) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8, $9, $10, $11, $12, $13, $13, $13)`,
		id, packID, nullableFixtureString(userID), fileHash, name, keywords, boundEmojis,
		animated, widthArg, heightArg, sortOrder, nullableFixtureTime(removedAt), time_now())
}

func TestEmojiPackStoreListGetMetadataAccessAndCascade(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "alice")

	removedAt := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	for _, hash := range []string{"emoji-hash-1", "emoji-hash-2", "emoji-hash-3", "emoji-hash-4"} {
		insertGlobalFileRow(t, hash)
	}
	insertEmojiPackRow(t, "epk_own", "user", ptr("alice"), nil, "pack", "Mine", "private", nil)
	insertEmojiPackRow(t, "epk_fav", "user", ptr("alice"), nil, "favorites", "Favorites", "private", nil)
	insertEmojiPackRow(t, "epk_ws1", "workspace", nil, ptr("ws1"), "pack", "Team", "private", nil)
	insertEmojiPackRow(t, "epk_ws2", "workspace", nil, ptr("ws2"), "pack", "Other", "private", nil)
	insertEmojiPackRow(t, "epk_wspub", "workspace", nil, ptr("ws2"), "pack", "Public Team", "public", nil)
	insertEmojiPackRow(t, "epk_pub", "user", ptr("bob"), nil, "pack", "Public", "public", nil)
	insertEmojiPackRow(t, "epk_bobpriv", "user", ptr("bob"), nil, "pack", "Secret", "private", nil)
	insertEmojiPackRow(t, "epk_removed", "user", ptr("alice"), nil, "pack", "Removed", "private", &removedAt)

	width := 64
	insertCustomEmojiRow(t, "emj_cat", "epk_own", ptr("alice"), "emoji-hash-1", "cat",
		`["meow","pet"]`, `["🐱"]`, true, &width, nil, 1, nil)
	insertCustomEmojiRow(t, "emj_doge", "epk_own", ptr("alice"), "emoji-hash-2", "doge",
		`[]`, `[]`, false, nil, nil, 2, nil)
	insertCustomEmojiRow(t, "emj_gone", "epk_own", ptr("alice"), "emoji-hash-1", "gone",
		`[]`, `[]`, false, nil, nil, 0, &removedAt)
	insertCustomEmojiRow(t, "emj_ws", "epk_ws1", ptr("alice"), "emoji-hash-3", "team",
		`["work"]`, `[]`, false, nil, nil, 0, nil)
	insertCustomEmojiRow(t, "emj_pub", "epk_pub", ptr("bob"), "emoji-hash-4", "pub",
		`[]`, `[]`, false, nil, nil, 0, nil)

	ctx := testContext(t)
	alice := newEmojiPackStoreFor("alice", nil)
	aliceWS1 := newEmojiPackStoreFor("alice", strRef("ws1"))
	aliceWS2 := newEmojiPackStoreFor("alice", strRef("ws2"))
	bob := newEmojiPackStoreFor("bob", nil)

	empty, err := alice.ListEmojiPacks(ctx, store.ListEmojiPacksParams{})
	if err != nil || empty.Total != 0 || len(empty.Items) != 0 {
		t.Fatalf("initial list = %#v, err=%v", empty, err)
	}

	addedOwn, err := alice.AddUserEmojiPack(ctx, store.AddUserEmojiPackInput{PackID: "epk_own", SortOrder: intPtr(2)})
	if err != nil {
		t.Fatalf("AddUserEmojiPack own: %v", err)
	}
	if addedOwn.ID == "" || addedOwn.UserID != "alice" || addedOwn.PackID != "epk_own" ||
		addedOwn.SortOrder != 2 || addedOwn.Pack == nil || addedOwn.Pack.Title != "Mine" ||
		addedOwn.Pack.Scope != "user" || addedOwn.Pack.Kind != "pack" ||
		addedOwn.Pack.Visibility != "private" || addedOwn.Pack.UserID == nil || *addedOwn.Pack.UserID != "alice" {
		t.Fatalf("unexpected added entry: %#v (pack=%#v)", addedOwn, addedOwn.Pack)
	}
	if _, err := alice.AddUserEmojiPack(ctx, store.AddUserEmojiPackInput{PackID: "epk_own"}); err == nil {
		t.Fatalf("duplicate add unexpectedly succeeded")
	} else if !isStoreError(err, store.ErrEmojiPackConflict) {
		t.Fatalf("duplicate add error = %v", err)
	}
	if _, err := alice.AddUserEmojiPack(ctx, store.AddUserEmojiPackInput{PackID: "epk_pub", SortOrder: intPtr(1)}); err != nil {
		t.Fatalf("AddUserEmojiPack public: %v", err)
	}
	if _, err := alice.AddUserEmojiPack(ctx, store.AddUserEmojiPackInput{PackID: "epk_fav", SortOrder: intPtr(0)}); err != nil {
		t.Fatalf("AddUserEmojiPack fav: %v", err)
	}
	if _, err := alice.AddUserEmojiPack(ctx, store.AddUserEmojiPackInput{PackID: "epk_wspub", SortOrder: intPtr(3)}); err != nil {
		t.Fatalf("AddUserEmojiPack public workspace: %v", err)
	}

	for _, packID := range []string{"epk_bobpriv", "epk_ws1", "epk_ws2", "epk_removed", "missing"} {
		_, addErr := alice.AddUserEmojiPack(ctx, store.AddUserEmojiPackInput{PackID: packID})
		if addErr == nil || !isStoreError(addErr, store.ErrEmojiPackNotFound) {
			t.Fatalf("add %s error = %v, want ErrEmojiPackNotFound", packID, addErr)
		}
	}
	if _, err := alice.AddUserEmojiPack(ctx, store.AddUserEmojiPackInput{PackID: " "}); err == nil || !isStoreError(err, store.ErrInvalidInput) {
		t.Fatalf("empty pack id error = %v", err)
	}

	list, err := alice.ListEmojiPacks(ctx, store.ListEmojiPacksParams{})
	if err != nil || list.Total != 4 || len(list.Items) != 4 {
		t.Fatalf("list all = %#v, err=%v", list, err)
	}
	wantOrder := []string{"epk_fav", "epk_pub", "epk_own", "epk_wspub"}
	for i, want := range wantOrder {
		if list.Items[i].PackID != want || list.Items[i].Pack == nil {
			t.Fatalf("list order[%d] = %#v, want %s", i, list.Items[i], want)
		}
	}
	scopeUser := "user"
	userScope, err := alice.ListEmojiPacks(ctx, store.ListEmojiPacksParams{Scope: &scopeUser})
	if err != nil || userScope.Total != 3 {
		t.Fatalf("list user scope = %#v, err=%v", userScope, err)
	}
	scopeWS := "workspace"
	wsScope, err := alice.ListEmojiPacks(ctx, store.ListEmojiPacksParams{Scope: &scopeWS})
	if err != nil || wsScope.Total != 1 || wsScope.Items[0].PackID != "epk_wspub" {
		t.Fatalf("list workspace scope = %#v, err=%v", wsScope, err)
	}
	kindFav := "favorites"
	favList, err := alice.ListEmojiPacks(ctx, store.ListEmojiPacksParams{Kind: &kindFav})
	if err != nil || favList.Total != 1 || favList.Items[0].PackID != "epk_fav" {
		t.Fatalf("list favorites = %#v, err=%v", favList, err)
	}
	kindPack := "pack"
	packList, err := alice.ListEmojiPacks(ctx, store.ListEmojiPacksParams{Kind: &kindPack})
	if err != nil || packList.Total != 3 || len(packList.Items) != 3 {
		t.Fatalf("list packs = %#v, err=%v", packList, err)
	}
	page, err := alice.ListEmojiPacks(ctx, store.ListEmojiPacksParams{Current: 0, PageSize: 1})
	if err != nil || page.Total != 4 || len(page.Items) != 1 || page.Items[0].PackID != "epk_fav" {
		t.Fatalf("list page = %#v, err=%v", page, err)
	}
	badScope := "team"
	if _, err := alice.ListEmojiPacks(ctx, store.ListEmojiPacksParams{Scope: &badScope}); err == nil || !isStoreError(err, store.ErrInvalidInput) {
		t.Fatalf("invalid scope error = %v", err)
	}
	badKind := "other"
	if _, err := alice.ListEmojiPacks(ctx, store.ListEmojiPacksParams{Kind: &badKind}); err == nil || !isStoreError(err, store.ErrInvalidInput) {
		t.Fatalf("invalid kind error = %v", err)
	}
	if _, err := alice.ListEmojiPacks(ctx, store.ListEmojiPacksParams{Current: -1}); err == nil || !isStoreError(err, store.ErrInvalidInput) {
		t.Fatalf("negative current error = %v", err)
	}

	// Workspace visibility: ws1 can see the private workspace pack; ws2 cannot.
	preAddDetail, err := aliceWS1.GetEmojiPack(ctx, "epk_ws1")
	if err != nil {
		t.Fatalf("ws1 GetEmojiPack before add: %v", err)
	}
	if preAddDetail.Pack.Title != "Team" || preAddDetail.InUserPacks || preAddDetail.SortOrder != nil ||
		preAddDetail.TotalEmojis != 1 || len(preAddDetail.Emojis) != 1 || preAddDetail.Emojis[0].Name != "team" {
		t.Fatalf("unexpected pre-add detail: %#v", preAddDetail)
	}
	if _, err := aliceWS2.GetEmojiPack(ctx, "epk_ws1"); err == nil || !isStoreError(err, store.ErrEmojiPackNotFound) {
		t.Fatalf("ws2 GetEmojiPack ws1 error = %v", err)
	}
	if _, err := aliceWS2.AddUserEmojiPack(ctx, store.AddUserEmojiPackInput{PackID: "epk_ws1"}); err == nil || !isStoreError(err, store.ErrEmojiPackNotFound) {
		t.Fatalf("ws2 add ws1 error = %v", err)
	}
	if _, err := aliceWS1.AddUserEmojiPack(ctx, store.AddUserEmojiPackInput{PackID: "epk_ws1"}); err != nil {
		t.Fatalf("ws1 add ws1 pack: %v", err)
	}
	if _, err := aliceWS1.AddUserEmojiPack(ctx, store.AddUserEmojiPackInput{PackID: "epk_ws2"}); err == nil || !isStoreError(err, store.ErrEmojiPackNotFound) {
		t.Fatalf("ws1 add ws2 error = %v", err)
	}
	ws1List, err := aliceWS1.ListEmojiPacks(ctx, store.ListEmojiPacksParams{Scope: &scopeWS})
	if err != nil || ws1List.Total != 2 {
		t.Fatalf("ws1 list workspace packs = %#v, err=%v", ws1List, err)
	}
	ws1Packs := map[string]bool{}
	for _, item := range ws1List.Items {
		ws1Packs[item.PackID] = true
	}
	if !ws1Packs["epk_ws1"] || !ws1Packs["epk_wspub"] {
		t.Fatalf("ws1 workspace pack list missing expected ids: %#v", ws1Packs)
	}
	// Same user in another workspace must not see the private ws1 pack through the shared picker row.
	ws2List, err := aliceWS2.ListEmojiPacks(ctx, store.ListEmojiPacksParams{})
	if err != nil || ws2List.Total != 4 {
		t.Fatalf("ws2 list accessible = %#v, err=%v", ws2List, err)
	}
	for _, item := range ws2List.Items {
		if item.PackID == "epk_ws1" {
			t.Fatalf("ws2 list leaked private ws1 pack: %#v", item)
		}
	}

	// Metadata details for own pack, excluding removed emojis.
	detail, err := alice.GetEmojiPack(ctx, "epk_own")
	if err != nil {
		t.Fatalf("GetEmojiPack own: %v", err)
	}
	if detail.Pack.Title != "Mine" || detail.TotalEmojis != 2 || len(detail.Emojis) != 2 ||
		!detail.InUserPacks || detail.SortOrder == nil || *detail.SortOrder != 2 {
		t.Fatalf("unexpected own detail: %#v", detail)
	}
	cat := detail.Emojis[0]
	doge := detail.Emojis[1]
	if cat.ID != "emj_cat" || cat.Name != "cat" || cat.FileHash != "emoji-hash-1" ||
		!cat.Animated || cat.Width == nil || *cat.Width != 64 || cat.Height != nil ||
		len(cat.Keywords) != 2 || cat.Keywords[0] != "meow" || len(cat.BoundEmojis) != 1 || cat.BoundEmojis[0] != "🐱" {
		t.Fatalf("unexpected cat emoji: %#v", cat)
	}
	if doge.ID != "emj_doge" || doge.Name != "doge" || doge.Animated || doge.Width != nil ||
		len(doge.Keywords) != 0 || len(doge.BoundEmojis) != 0 {
		t.Fatalf("unexpected doge emoji: %#v", doge)
	}
	if _, err := alice.GetEmojiPack(ctx, "epk_bobpriv"); err == nil || !isStoreError(err, store.ErrEmojiPackNotFound) {
		t.Fatalf("cross user private get error = %v", err)
	}
	if _, err := alice.GetEmojiPack(ctx, "epk_removed"); err == nil || !isStoreError(err, store.ErrEmojiPackNotFound) {
		t.Fatalf("removed pack get error = %v", err)
	}
	if _, err := alice.GetEmojiPack(ctx, "missing"); err == nil || !isStoreError(err, store.ErrEmojiPackNotFound) {
		t.Fatalf("missing pack get error = %v", err)
	}
	if _, err := alice.GetEmojiPack(ctx, " "); err == nil || !isStoreError(err, store.ErrInvalidInput) {
		t.Fatalf("empty pack get error = %v", err)
	}

	// Update and remove picker entries with ownership isolation.
	updated, err := alice.UpdateUserEmojiPack(ctx, "epk_own", -1)
	if err != nil || updated.SortOrder != -1 || updated.Pack == nil || updated.Pack.ID != "epk_own" {
		t.Fatalf("UpdateUserEmojiPack = %#v, err=%v", updated, err)
	}
	reordered, err := alice.ListEmojiPacks(ctx, store.ListEmojiPacksParams{})
	if err != nil || reordered.Items[0].PackID != "epk_own" {
		t.Fatalf("reordered list = %#v, err=%v", reordered, err)
	}
	if _, err := alice.UpdateUserEmojiPack(ctx, "epk_bobpriv", 1); err == nil || !isStoreError(err, store.ErrEmojiPackEntryNotFound) {
		t.Fatalf("update missing entry error = %v", err)
	}
	if _, err := bob.UpdateUserEmojiPack(ctx, "epk_own", 1); err == nil || !isStoreError(err, store.ErrEmojiPackEntryNotFound) {
		t.Fatalf("cross user update error = %v", err)
	}
	if deleted, err := alice.RemoveUserEmojiPack(ctx, "epk_pub"); err != nil || deleted != 1 {
		t.Fatalf("RemoveUserEmojiPack = %d, err=%v", deleted, err)
	}
	if deleted, err := alice.RemoveUserEmojiPack(ctx, "epk_pub"); err != nil || deleted != 0 {
		t.Fatalf("repeat RemoveUserEmojiPack = %d, err=%v", deleted, err)
	}
	if deleted, err := bob.RemoveUserEmojiPack(ctx, "epk_own"); err != nil || deleted != 0 {
		t.Fatalf("cross user remove = %d, err=%v", deleted, err)
	}

	// include_removed toggles hidden picker rows.
	execSQL(t, `INSERT INTO user_emoji_packs (user_id, pack_id, sort_order, created_at) VALUES ('alice', 'epk_removed', 9, now())`)
	hiddenList, err := alice.ListEmojiPacks(ctx, store.ListEmojiPacksParams{})
	if err != nil {
		t.Fatalf("list hidden: %v", err)
	}
	for _, item := range hiddenList.Items {
		if item.PackID == "epk_removed" {
			t.Fatalf("removed pack appeared without include_removed: %#v", item)
		}
	}
	withRemoved, err := alice.ListEmojiPacks(ctx, store.ListEmojiPacksParams{IncludeRemoved: true})
	if err != nil || withRemoved.Total != hiddenList.Total+1 {
		t.Fatalf("include_removed list = %#v, err=%v", withRemoved, err)
	}

	// Cascades: pack deletion removes custom emojis and picker entries; workspace deletion removes its packs.
	if _, err := testDB.ExecContext(ctx, `DELETE FROM emoji_packs WHERE id = 'epk_own'`); err != nil {
		t.Fatalf("delete emoji pack: %v", err)
	}
	var count int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM custom_emojis WHERE pack_id = 'epk_own'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("custom emojis after pack delete = %d, err=%v", count, err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM user_emoji_packs WHERE pack_id = 'epk_own'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("user emoji packs after pack delete = %d, err=%v", count, err)
	}
	if _, err := testDB.ExecContext(ctx, `DELETE FROM workspaces WHERE id = 'ws1'`); err != nil {
		t.Fatalf("delete workspace: %v", err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM emoji_packs WHERE id = 'epk_ws1'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("workspace pack after workspace delete = %d, err=%v", count, err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM custom_emojis WHERE pack_id = 'epk_ws1'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("workspace custom emojis after delete = %d, err=%v", count, err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM user_emoji_packs WHERE pack_id = 'epk_ws1'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("workspace picker entries after delete = %d, err=%v", count, err)
	}
	if _, err := testDB.ExecContext(ctx, `DELETE FROM users WHERE id = 'bob'`); err != nil {
		t.Fatalf("delete bob: %v", err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM emoji_packs WHERE user_id = 'bob'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("bob packs after user delete = %d, err=%v", count, err)
	}
}
