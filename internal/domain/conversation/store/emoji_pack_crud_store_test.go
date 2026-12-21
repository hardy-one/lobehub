package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func insertEmojiSourceFile(
	t *testing.T,
	id, userID string,
	workspaceID *string,
	name, fileType, hash, url string,
	size int,
) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	if hash != "" {
		execSQL(t, `INSERT INTO global_files (hash_id, file_type, size, url, metadata, creator)
			VALUES ($1, $2, $3, $4, $5::jsonb, $6) ON CONFLICT (hash_id) DO NOTHING`,
			hash, fileType, size, url, `{"width":64,"height":48,"source":"upload"}`, userID)
	}
	var hashArg any
	if hash != "" {
		hashArg = hash
	}
	execSQL(t, `INSERT INTO files (id, user_id, workspace_id, file_type, name, size, url, file_hash, metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb)`,
		id, userID, ws, fileType, name, size, url, hashArg, `{"width":64,"height":48,"source":"upload"}`)
}

func countStoreRows(t *testing.T, table, where string, args ...any) int {
	t.Helper()
	query := "SELECT count(*) FROM " + table
	if where != "" {
		query += " WHERE " + where
	}
	var count int
	if err := testDB.QueryRowContext(testContext(t), query, args...).Scan(&count); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return count
}

func TestEmojiPackStoreCRUDFavoritesGlobalFilesAndDiscovery(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertEmojiSourceFile(t, "file_cat", "alice", nil, "cat.png", "image/png", "hash-cat", "https://files.example.test/cat.png", 123)
	insertEmojiSourceFile(t, "file_doge", "alice", nil, "doge.gif", "image/gif", "hash-doge", "https://files.example.test/doge.gif", 456)
	insertEmojiSourceFile(t, "file_nohash", "alice", nil, "nohash.png", "image/png", "", "https://files.example.test/nohash.png", 10)
	insertEmojiSourceFile(t, "file_bob", "bob", nil, "bob.png", "image/png", "hash-bob", "https://files.example.test/bob.png", 20)

	ctx := testContext(t)
	alice := newEmojiPackStoreFor("alice", nil)
	bob := newEmojiPackStoreFor("bob", nil)

	// Pack create/rename/visibility/delete.
	pack, err := alice.CreateEmojiPack(ctx, "  My Pack  ")
	if err != nil {
		t.Fatalf("CreateEmojiPack: %v", err)
	}
	if pack.ID == "" || pack.Scope != "user" || pack.Kind != "pack" || pack.Title != "My Pack" ||
		pack.Visibility != "private" || pack.UserID == nil || *pack.UserID != "alice" || pack.WorkspaceID != nil {
		t.Fatalf("unexpected pack: %#v", pack)
	}
	if _, err := alice.CreateEmojiPack(ctx, "   "); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank pack title error = %v", err)
	}
	if _, err := bob.RenameEmojiPack(ctx, pack.ID, "Hacked"); !errors.Is(err, store.ErrEmojiPackNotFound) {
		t.Fatalf("bob rename error = %v", err)
	}
	renamed, err := alice.RenameEmojiPack(ctx, pack.ID, "Renamed")
	if err != nil || renamed.Title != "Renamed" {
		t.Fatalf("RenameEmojiPack = %#v, %v", renamed, err)
	}
	if _, err := alice.UpdateEmojiPackVisibility(ctx, pack.ID, "team"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid visibility error = %v", err)
	}
	publicPack, err := alice.UpdateEmojiPackVisibility(ctx, pack.ID, "public")
	if err != nil || publicPack.Visibility != "public" {
		t.Fatalf("UpdateEmojiPackVisibility = %#v, %v", publicPack, err)
	}

	// Favorites implicit pack auto-creation is idempotent.
	favEmpty, err := alice.ListFavoriteEmojis(ctx)
	if err != nil || len(favEmpty) != 0 {
		t.Fatalf("initial favorites = %#v, %v", favEmpty, err)
	}
	if _, err := alice.ListFavoriteEmojis(ctx); err != nil {
		t.Fatalf("second ListFavoriteEmojis: %v", err)
	}
	if got := countStoreRows(t, "emoji_packs", "user_id = 'alice' AND kind = 'favorites' AND removed_at IS NULL"); got != 1 {
		t.Fatalf("favorites pack count = %d, want 1", got)
	}
	if got := countStoreRows(t, "emoji_packs", "user_id = 'bob' AND kind = 'favorites'"); got != 0 {
		t.Fatalf("bob favorites not created eagerly = %d", got)
	}

	// Create custom emoji from files row: derives name, writes global_files metadata, dedups hash.
	created, err := alice.CreateCustomEmoji(ctx, store.CreateCustomEmojiInput{
		PackID:      pack.ID,
		FileID:      strRef("file_cat"),
		Keywords:    []string{"meow", "pet", "meow"},
		BoundEmojis: []string{"🐱"},
		Animated:    boolPtr(true),
		Width:       intPtr(64),
		Height:      intPtr(48),
	})
	if err != nil {
		t.Fatalf("CreateCustomEmoji: %v", err)
	}
	if !created.Created || created.Emoji == nil ||
		created.Emoji.ID == "" || created.Emoji.PackID != pack.ID || created.Emoji.FileHash != "hash-cat" ||
		created.Emoji.Name != "cat" || created.Emoji.Animated != true ||
		created.Emoji.Width == nil || *created.Emoji.Width != 64 || created.Emoji.Height == nil || *created.Emoji.Height != 48 ||
		len(created.Emoji.Keywords) != 2 || created.Emoji.Keywords[0] != "meow" ||
		len(created.Emoji.BoundEmojis) != 1 || created.Emoji.BoundEmojis[0] != "🐱" ||
		created.Emoji.URL == nil || *created.Emoji.URL != "https://files.example.test/cat.png" ||
		created.Emoji.FileType == nil || *created.Emoji.FileType != "image/png" {
		t.Fatalf("unexpected created emoji: %#v", created.Emoji)
	}
	catID := created.Emoji.ID
	if got := countStoreRows(t, "global_files", "hash_id = 'hash-cat' AND creator = 'alice' AND file_type = 'image/png' AND size = 123 AND url = 'https://files.example.test/cat.png' AND metadata->>'width' = '64'"); got != 1 {
		t.Fatalf("global_files row for hash-cat = %d", got)
	}
	dup, err := alice.CreateCustomEmoji(ctx, store.CreateCustomEmojiInput{
		PackID: pack.ID, FileID: strRef("file_cat"), Name: strRef("other-name"),
	})
	if err != nil || dup.Created || dup.Emoji == nil || dup.Emoji.ID != catID {
		t.Fatalf("duplicate by hash = %#v, %v", dup, err)
	}

	// Name conflict within a pack and invalid inputs.
	if _, err := alice.CreateCustomEmoji(ctx, store.CreateCustomEmojiInput{
		PackID: pack.ID, FileID: strRef("file_doge"), Name: strRef("cat"),
	}); !errors.Is(err, store.ErrConflict) || !errors.Is(err, store.ErrEmojiNameConflict) {
		t.Fatalf("name conflict error = %v", err)
	}
	if _, err := alice.CreateCustomEmoji(ctx, store.CreateCustomEmojiInput{
		PackID: pack.ID, FileID: strRef("file_missing"),
	}); !errors.Is(err, store.ErrEmojiFileNotFound) {
		t.Fatalf("missing file error = %v", err)
	}
	if _, err := alice.CreateCustomEmoji(ctx, store.CreateCustomEmojiInput{
		PackID: pack.ID, FileID: strRef("file_nohash"), Name: strRef("nohash"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("file without hash error = %v", err)
	}
	if _, err := alice.CreateCustomEmoji(ctx, store.CreateCustomEmojiInput{
		PackID: pack.ID, FileID: strRef("file_doge"), Name: strRef("bad:name"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid name error = %v", err)
	}
	if _, err := alice.CreateCustomEmoji(ctx, store.CreateCustomEmojiInput{
		PackID: pack.ID,
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("missing file inputs error = %v", err)
	}

	// Explicit metadata mode into implicit favorites.
	saved, err := alice.CreateCustomEmoji(ctx, store.CreateCustomEmojiInput{
		FileHash:     strRef("hash-meta"),
		FileType:     strRef("image/webp"),
		Size:         intPtr(99),
		URL:          strRef("https://files.example.test/meta.webp"),
		FileMetadata: map[string]any{"animated": false},
		Name:         strRef("happy"),
		SortOrder:    intPtr(5),
	})
	if err != nil {
		t.Fatalf("CreateCustomEmoji metadata mode: %v", err)
	}
	if !saved.Created || saved.Emoji == nil || saved.Emoji.Name != "happy" || saved.Emoji.SortOrder != 5 {
		t.Fatalf("metadata emoji = %#v, %v", saved, err)
	}
	favID := saved.Emoji.PackID
	if got := countStoreRows(t, "global_files", "hash_id = 'hash-meta' AND creator = 'alice' AND file_type = 'image/webp' AND size = 99"); got != 1 {
		t.Fatalf("global_files row for hash-meta = %d", got)
	}
	favorites, err := alice.ListFavoriteEmojis(ctx)
	if err != nil || len(favorites) != 1 || favorites[0].ID != saved.Emoji.ID || favorites[0].URL == nil {
		t.Fatalf("ListFavoriteEmojis = %#v, %v", favorites, err)
	}

	// Update custom emoji: rename, replace/clear lists, sort order, conflicts, scope.
	updated, err := alice.UpdateCustomEmoji(ctx, store.UpdateCustomEmojiInput{
		EmojiID:     catID,
		Name:        strRef("kitty"),
		Keywords:    &[]string{"cute"},
		BoundEmojis: &[]string{},
		SortOrder:   intPtr(3),
	})
	if err != nil || updated.Name != "kitty" || len(updated.Keywords) != 1 || updated.Keywords[0] != "cute" ||
		len(updated.BoundEmojis) != 0 || updated.SortOrder != 3 || updated.Width == nil || *updated.Width != 64 {
		t.Fatalf("UpdateCustomEmoji = %#v, %v", updated, err)
	}
	if _, err := bob.UpdateCustomEmoji(ctx, store.UpdateCustomEmojiInput{EmojiID: catID, Name: strRef("x")}); !errors.Is(err, store.ErrEmojiNotFound) {
		t.Fatalf("bob update error = %v", err)
	}
	if _, err := alice.CreateCustomEmoji(ctx, store.CreateCustomEmojiInput{
		PackID: pack.ID, FileID: strRef("file_doge"), Name: strRef("doge"),
	}); err != nil {
		t.Fatalf("create doge: %v", err)
	}
	if _, err := alice.UpdateCustomEmoji(ctx, store.UpdateCustomEmojiInput{EmojiID: catID, Name: strRef("doge")}); !errors.Is(err, store.ErrEmojiNameConflict) {
		t.Fatalf("update name conflict error = %v", err)
	}

	// Bob public pack + emoji; alice saves copy into favorites, dedupes, resolves.
	bobPack, err := bob.CreateEmojiPack(ctx, "Bob Public")
	if err != nil {
		t.Fatalf("bob CreateEmojiPack: %v", err)
	}
	if _, err := bob.UpdateEmojiPackVisibility(ctx, bobPack.ID, "public"); err != nil {
		t.Fatalf("bob public: %v", err)
	}
	bobEmoji, err := bob.CreateCustomEmoji(ctx, store.CreateCustomEmojiInput{
		PackID: bobPack.ID, FileID: strRef("file_bob"), Name: strRef("bobcat"),
	})
	if err != nil {
		t.Fatalf("bob create emoji: %v", err)
	}
	if _, err := alice.SaveCustomEmoji(ctx, bobEmoji.Emoji.ID); err != nil {
		t.Fatalf("alice SaveCustomEmoji: %v", err)
	}
	savedAgain, err := alice.SaveCustomEmoji(ctx, bobEmoji.Emoji.ID)
	if err != nil || savedAgain.Created || savedAgain.Emoji == nil || savedAgain.Emoji.PackID != favID {
		t.Fatalf("save dedupe = %#v, %v", savedAgain, err)
	}
	if got := countStoreRows(t, "custom_emojis", "pack_id = $1 AND removed_at IS NULL", favID); got != 2 {
		t.Fatalf("favorites emoji count = %d, want 2", got)
	}
	if _, err := alice.SaveCustomEmoji(ctx, "emj_missing"); !errors.Is(err, store.ErrEmojiNotFound) {
		t.Fatalf("save missing error = %v", err)
	}

	// Delete custom emoji is soft and idempotent; resolve still returns it for rendering.
	deleted, err := alice.DeleteCustomEmoji(ctx, catID)
	if err != nil || deleted != 1 {
		t.Fatalf("DeleteCustomEmoji = %d, %v", deleted, err)
	}
	deletedAgain, err := alice.DeleteCustomEmoji(ctx, catID)
	if err != nil || deletedAgain != 0 {
		t.Fatalf("DeleteCustomEmoji idempotent = %d, %v", deletedAgain, err)
	}
	if _, err := alice.UpdateCustomEmoji(ctx, store.UpdateCustomEmojiInput{EmojiID: catID, Name: strRef("x")}); !errors.Is(err, store.ErrEmojiNotFound) {
		t.Fatalf("update removed error = %v", err)
	}
	resolved, err := alice.ResolveCustomEmojis(ctx, []string{bobEmoji.Emoji.ID, catID, "emj_unknown", bobEmoji.Emoji.ID})
	if err != nil || len(resolved) != 2 || resolved[0].ID != bobEmoji.Emoji.ID || resolved[1].ID != catID || resolved[1].RemovedAt == nil {
		t.Fatalf("ResolveCustomEmojis = %#v, %v", resolved, err)
	}
	// Bob cannot resolve alice's private favorites emoji.
	if _, err := bob.ResolveCustomEmojis(ctx, []string{saved.Emoji.ID}); err != nil {
		t.Fatalf("bob resolve: %v", err)
	} else if got, _ := bob.ResolveCustomEmojis(ctx, []string{saved.Emoji.ID}); len(got) != 0 {
		t.Fatalf("bob resolved private alice emoji: %#v", got)
	}

	// GetEmojiPack pagination includes total and URLs; deleted cat excluded.
	detailAll, err := alice.GetEmojiPack(ctx, pack.ID)
	if err != nil || detailAll.TotalEmojis != 1 || len(detailAll.Emojis) != 1 || detailAll.Emojis[0].Name != "doge" {
		t.Fatalf("GetEmojiPack after delete = %#v, %v", detailAll, err)
	}
	page0, err := alice.GetEmojiPackPage(ctx, pack.ID, 0, 1)
	if err != nil || page0.TotalEmojis != 1 || len(page0.Emojis) != 1 {
		t.Fatalf("GetEmojiPackPage = %#v, %v", page0, err)
	}

	// Accessible pack discovery filters/pagination/ownership.
	emptyPack, err := bob.CreateEmojiPack(ctx, "Empty Bob")
	if err != nil {
		t.Fatalf("bob empty pack: %v", err)
	}
	list, err := bob.ListAccessibleEmojiPacks(ctx, store.ListAccessibleEmojiPacksParams{})
	if err != nil || list.Total != 3 {
		t.Fatalf("bob ListAccessibleEmojiPacks = %#v, %v", list, err)
	}
	ownedOnly, err := bob.ListAccessibleEmojiPacks(ctx, store.ListAccessibleEmojiPacksParams{OwnedOnly: true})
	if err != nil || ownedOnly.Total != 2 {
		t.Fatalf("owned filter = %#v, %v", ownedOnly, err)
	}
	pubVis := "public"
	publicOnly, err := bob.ListAccessibleEmojiPacks(ctx, store.ListAccessibleEmojiPacksParams{Visibility: &pubVis})
	if err != nil || publicOnly.Total != 2 {
		t.Fatalf("visibility filter = %#v, %v", publicOnly, err)
	}
	query := "empty"
	queryList, err := bob.ListAccessibleEmojiPacks(ctx, store.ListAccessibleEmojiPacksParams{Query: &query})
	if err != nil || queryList.Total != 1 || queryList.Items[0].Pack.ID != emptyPack.ID || !queryList.Items[0].Owned {
		t.Fatalf("query filter = %#v, %v", queryList, err)
	}
	page, err := bob.ListAccessibleEmojiPacks(ctx, store.ListAccessibleEmojiPacksParams{Current: 1, PageSize: 1})
	if err != nil || page.Total != 3 || len(page.Items) != 1 {
		t.Fatalf("accessible page = %#v, %v", page, err)
	}
	if _, err := bob.ListAccessibleEmojiPacks(ctx, store.ListAccessibleEmojiPacksParams{Current: -1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative pagination error = %v", err)
	}
	// Alice adds bob's public pack to picker and filters by in_user_packs.
	if _, err := alice.AddUserEmojiPack(ctx, store.AddUserEmojiPackInput{PackID: bobPack.ID}); err != nil {
		t.Fatalf("alice add bob pack: %v", err)
	}
	inPacks, err := alice.ListAccessibleEmojiPacks(ctx, store.ListAccessibleEmojiPacksParams{InUserPacksOnly: true})
	if err != nil || inPacks.Total != 1 || inPacks.Items[0].Pack.ID != bobPack.ID || !inPacks.Items[0].InUserPacks || inPacks.Items[0].Owned {
		t.Fatalf("in_user_packs filter = %#v, %v", inPacks, err)
	}

	// Delete pack: favorites protected, own pack soft-deleted and hidden.
	if _, err := bob.DeleteEmojiPack(ctx, "missing"); !errors.Is(err, store.ErrEmojiPackNotFound) {
		t.Fatalf("delete missing pack error = %v", err)
	}
	// Discover bob's favorites pack id and attempt delete.
	if _, err := bob.ListFavoriteEmojis(ctx); err != nil {
		t.Fatalf("bob ListFavoriteEmojis: %v", err)
	}
	var bobFavID string
	if err := testDB.QueryRowContext(ctx, `SELECT id FROM emoji_packs WHERE user_id = 'bob' AND kind = 'favorites' LIMIT 1`).Scan(&bobFavID); err != nil {
		t.Fatalf("lookup bob favorites: %v", err)
	}
	if _, err := bob.DeleteEmojiPack(ctx, bobFavID); !errors.Is(err, store.ErrEmojiPackFavoritesProtected) {
		t.Fatalf("delete favorites error = %v", err)
	}
	d1, err := alice.DeleteEmojiPack(ctx, pack.ID)
	if err != nil || d1 != 1 {
		t.Fatalf("DeleteEmojiPack = %d, %v", d1, err)
	}
	d2, err := alice.DeleteEmojiPack(ctx, pack.ID)
	if err != nil || d2 != 0 {
		t.Fatalf("DeleteEmojiPack second = %d, %v", d2, err)
	}
	if _, err := alice.GetEmojiPack(ctx, pack.ID); !errors.Is(err, store.ErrEmojiPackNotFound) {
		t.Fatalf("get deleted pack error = %v", err)
	}
	if _, err := alice.RenameEmojiPack(ctx, pack.ID, "x"); !errors.Is(err, store.ErrEmojiPackNotFound) {
		t.Fatalf("rename deleted pack error = %v", err)
	}
	// Public pack emoji resolves for alice; soft-deleted packs still allow
	// resolving historical emoji tokens.
	res, err := alice.ResolveCustomEmojis(ctx, []string{bobEmoji.Emoji.ID})
	if err != nil || len(res) != 1 || res[0].ID != bobEmoji.Emoji.ID {
		t.Fatalf("alice resolve bob public emoji = %#v, %v", res, err)
	}
	// Bob's public pack remains resolvable after alice deleted her own copy only.
	res, err = bob.ResolveCustomEmojis(ctx, []string{bobEmoji.Emoji.ID})
	if err != nil || len(res) != 1 || res[0].ID != bobEmoji.Emoji.ID {
		t.Fatalf("bob resolve = %#v, %v", res, err)
	}
	if _, err := bob.DeleteEmojiPack(ctx, bobPack.ID); err != nil {
		t.Fatalf("bob delete pack: %v", err)
	}
	res, err = bob.ResolveCustomEmojis(ctx, []string{bobEmoji.Emoji.ID})
	if err != nil || len(res) != 1 || res[0].ID != bobEmoji.Emoji.ID {
		t.Fatalf("resolve after pack removed = %#v, %v", res, err)
	}
	_ = time.Now()
}
