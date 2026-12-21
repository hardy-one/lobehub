package api_test

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func countRowsForTest(t *testing.T, table, where string, args ...any) int {
	t.Helper()
	query := "SELECT count(*) FROM " + table
	if where != "" {
		query += " WHERE " + where
	}
	var count int
	if err := testDB.QueryRowContext(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return count
}

func insertAPISourceFile(t *testing.T, id, userID, name, fileType, hash, url string, size int) {
	t.Helper()
	if hash != "" {
		execSQL(t, `INSERT INTO global_files (hash_id, file_type, size, url, metadata, creator)
			VALUES ($1, $2, $3, $4, $5::jsonb, $6) ON CONFLICT (hash_id) DO NOTHING`,
			hash, fileType, size, url, `{"w":64,"h":48}`, userID)
	}
	var hashArg any
	if hash != "" {
		hashArg = hash
	}
	execSQL(t, `INSERT INTO files (id, user_id, file_type, name, size, url, file_hash, metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb)`,
		id, userID, fileType, name, size, url, hashArg, `{"w":64,"h":48}`)
}

func TestEmojiPackHandlersPGCrudFavoritesDiscoveryAndGlobalFiles(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertAPISourceFile(t, "api_file_cat", "alice", "cat.png", "image/png", "api-hash-cat", "https://files.example.test/cat.png", 111)
	insertAPISourceFile(t, "api_file_doge", "alice", "doge.gif", "image/gif", "api-hash-doge", "https://files.example.test/doge.gif", 222)
	insertAPISourceFile(t, "api_file_bob", "bob", "bob.png", "image/png", "api-hash-bob", "https://files.example.test/bob.png", 333)
	ctx := contactAPIContext(t)
	alice := startContactServerForUser(t, testDB, "alice", "")
	bob := startContactServerForUser(t, testDB, "bob", "")

	packResp, err := alice.emoji.CreateEmojiPack(ctx, connect.NewRequest(&conversationv1.CreateEmojiPackRequest{Title: "  My Pack  "}))
	if err != nil {
		t.Fatalf("CreateEmojiPack: %v", err)
	}
	pack := packResp.Msg.GetPack()
	if pack.GetId() == "" || pack.GetTitle() != "My Pack" ||
		pack.GetScope() != conversationv1.EmojiPackScope_EMOJI_PACK_SCOPE_USER ||
		pack.GetKind() != conversationv1.EmojiPackKind_EMOJI_PACK_KIND_PACK ||
		pack.GetVisibility() != conversationv1.EmojiPackVisibility_EMOJI_PACK_VISIBILITY_PRIVATE ||
		pack.GetUserId() != "alice" || pack.GetWorkspaceId() != "" {
		t.Fatalf("unexpected pack: %v", pack)
	}
	_, err = alice.emoji.CreateEmojiPack(ctx, connect.NewRequest(&conversationv1.CreateEmojiPackRequest{Title: " "}))
	requireCode(t, err, connect.CodeInvalidArgument)

	renameResp, err := alice.emoji.RenameEmojiPack(ctx, connect.NewRequest(&conversationv1.RenameEmojiPackRequest{
		PackId: pack.GetId(), Title: "Renamed",
	}))
	if err != nil || renameResp.Msg.GetPack().GetTitle() != "Renamed" {
		t.Fatalf("RenameEmojiPack = %v, %v", renameResp, err)
	}
	requireCode(t, func() error {
		_, err := bob.emoji.RenameEmojiPack(ctx, connect.NewRequest(&conversationv1.RenameEmojiPackRequest{
			PackId: pack.GetId(), Title: "Hacked",
		}))
		return err
	}(), connect.CodeNotFound)
	visibility := conversationv1.EmojiPackVisibility_EMOJI_PACK_VISIBILITY_PUBLIC
	visResp, err := alice.emoji.UpdateEmojiPackVisibility(ctx, connect.NewRequest(&conversationv1.UpdateEmojiPackVisibilityRequest{
		PackId: pack.GetId(), Visibility: visibility,
	}))
	if err != nil || visResp.Msg.GetPack().GetVisibility() != visibility {
		t.Fatalf("UpdateEmojiPackVisibility = %v, %v", visResp, err)
	}

	// Create from file_id; derived name + global_files row.
	createResp, err := alice.emoji.CreateCustomEmoji(ctx, connect.NewRequest(&conversationv1.CreateCustomEmojiRequest{
		PackId:      strPtr(pack.GetId()),
		FileId:      strPtr("api_file_cat"),
		Keywords:    []string{"meow", "pet"},
		BoundEmojis: []string{"🐱"},
		Animated:    boolPtr(true),
		Width:       int32Ptr(64),
		Height:      int32Ptr(48),
	}))
	if err != nil {
		t.Fatalf("CreateCustomEmoji: %v", err)
	}
	cat := createResp.Msg.GetEmoji()
	if !createResp.Msg.GetCreated() || cat.GetId() == "" || cat.GetPackId() != pack.GetId() ||
		cat.GetName() != "cat" || cat.GetFileHash() != "api-hash-cat" || !cat.GetAnimated() ||
		cat.GetWidth() != 64 || cat.GetHeight() != 48 ||
		len(cat.GetKeywords()) != 2 || len(cat.GetBoundEmojis()) != 1 ||
		cat.GetUrl() != "https://files.example.test/cat.png" || cat.GetFileType() != "image/png" {
		t.Fatalf("unexpected custom emoji: %v", cat)
	}
	if got := countRowsForTest(t, "global_files", "hash_id = 'api-hash-cat' AND creator = 'alice' AND file_type = 'image/png' AND size = 111 AND url = 'https://files.example.test/cat.png'"); got != 1 {
		t.Fatalf("global_files row = %d", got)
	}
	dupResp, err := alice.emoji.CreateCustomEmoji(ctx, connect.NewRequest(&conversationv1.CreateCustomEmojiRequest{
		PackId: strPtr(pack.GetId()), FileId: strPtr("api_file_cat"), Name: strPtr("other"),
	}))
	if err != nil || dupResp.Msg.GetCreated() || dupResp.Msg.GetEmoji().GetId() != cat.GetId() {
		t.Fatalf("duplicate create = %v, %v", dupResp, err)
	}
	requireCode(t, func() error {
		_, err := alice.emoji.CreateCustomEmoji(ctx, connect.NewRequest(&conversationv1.CreateCustomEmojiRequest{
			PackId: strPtr(pack.GetId()), FileId: strPtr("api_file_doge"), Name: strPtr("cat"),
		}))
		return err
	}(), connect.CodeAlreadyExists)
	requireCode(t, func() error {
		_, err := alice.emoji.CreateCustomEmoji(ctx, connect.NewRequest(&conversationv1.CreateCustomEmojiRequest{
			PackId: strPtr(pack.GetId()), FileId: strPtr("api_file_missing"), Name: strPtr("x"),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.emoji.CreateCustomEmoji(ctx, connect.NewRequest(&conversationv1.CreateCustomEmojiRequest{
			PackId: strPtr(pack.GetId()), FileId: strPtr("api_file_doge"), Name: strPtr("bad:name"),
		}))
		return err
	}(), connect.CodeInvalidArgument)

	// Batch create: valid, duplicate-hash, missing file => per-item outcomes.
	batchResp, err := alice.emoji.CreateCustomEmojiBatch(ctx, connect.NewRequest(&conversationv1.CreateCustomEmojiBatchRequest{
		PackId: strPtr(pack.GetId()),
		Items: []*conversationv1.CreateCustomEmojiRequest{
			{FileHash: strPtr("api-hash-meta1"), FileType: strPtr("image/webp"), Size: int32Ptr(10), Url: strPtr("https://files.example.test/meta1.webp"), Name: strPtr("meta1")},
			{FileId: strPtr("api_file_cat")},
			{FileId: strPtr("api_file_missing"), Name: strPtr("missing")},
		},
	}))
	if err != nil {
		t.Fatalf("CreateCustomEmojiBatch: %v", err)
	}
	results := batchResp.Msg.GetResults()
	if len(results) != 3 {
		t.Fatalf("batch results = %d", len(results))
	}
	if !results[0].GetCreated() || results[0].GetEmoji().GetName() != "meta1" || results[0].GetEmoji().GetPackId() != pack.GetId() {
		t.Fatalf("batch result 0 = %v", results[0])
	}
	if results[1].GetCreated() || results[1].GetEmoji().GetId() != cat.GetId() {
		t.Fatalf("batch result 1 = %v", results[1])
	}
	if results[2].GetErrorCode() == "" || results[2].GetEmoji() != nil {
		t.Fatalf("batch result 2 = %v", results[2])
	}
	if got := countRowsForTest(t, "global_files", "hash_id = 'api-hash-meta1' AND creator = 'alice' AND file_type = 'image/webp' AND size = 10"); got != 1 {
		t.Fatalf("meta global_files row = %d", got)
	}
	// Empty batch invalid.
	_, err = alice.emoji.CreateCustomEmojiBatch(ctx, connect.NewRequest(&conversationv1.CreateCustomEmojiBatchRequest{PackId: strPtr(pack.GetId())}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Batch item can also write into implicit favorites when pack_id is absent.
	favCreate, err := alice.emoji.CreateCustomEmoji(ctx, connect.NewRequest(&conversationv1.CreateCustomEmojiRequest{
		FileHash: strPtr("api-hash-fav"), FileType: strPtr("image/png"), Size: int32Ptr(5),
		Url: strPtr("https://files.example.test/fav.png"), Name: strPtr("fav1"),
	}))
	if err != nil || !favCreate.Msg.GetCreated() {
		t.Fatalf("favorites create = %v, %v", favCreate, err)
	}
	favs, err := alice.emoji.ListFavoriteEmojis(ctx, connect.NewRequest(&conversationv1.ListFavoriteEmojisRequest{}))
	if err != nil || favs.Msg.GetTotal() != 1 || len(favs.Msg.GetItems()) != 1 || favs.Msg.GetItems()[0].GetName() != "fav1" {
		t.Fatalf("ListFavoriteEmojis = %v, %v", favs, err)
	}

	// Update custom emoji (replace/clear lists) + conflict + unauthorized.
	updated, err := alice.emoji.UpdateCustomEmoji(ctx, connect.NewRequest(&conversationv1.UpdateCustomEmojiRequest{
		EmojiId:     cat.GetId(),
		Name:        strPtr("kitty"),
		Keywords:    &conversationv1.EmojiStringList{Values: []string{"cute"}},
		BoundEmojis: &conversationv1.EmojiStringList{},
		SortOrder:   int32Ptr(3),
	}))
	if err != nil || updated.Msg.GetEmoji().GetName() != "kitty" ||
		len(updated.Msg.GetEmoji().GetKeywords()) != 1 ||
		len(updated.Msg.GetEmoji().GetBoundEmojis()) != 0 ||
		updated.Msg.GetEmoji().GetSortOrder() != 3 {
		t.Fatalf("UpdateCustomEmoji = %v, %v", updated, err)
	}
	requireCode(t, func() error {
		_, err := bob.emoji.UpdateCustomEmoji(ctx, connect.NewRequest(&conversationv1.UpdateCustomEmojiRequest{
			EmojiId: cat.GetId(), Name: strPtr("hacked"),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.emoji.UpdateCustomEmoji(ctx, connect.NewRequest(&conversationv1.UpdateCustomEmojiRequest{
			EmojiId: cat.GetId(), Name: strPtr("meta1"),
		}))
		return err
	}(), connect.CodeAlreadyExists)

	// GetEmojiPack pagination after deleting cat leaves meta1 only; create
	// another emoji so pages have two entries.
	_, err = alice.emoji.CreateCustomEmoji(ctx, connect.NewRequest(&conversationv1.CreateCustomEmojiRequest{
		PackId: strPtr(pack.GetId()), FileId: strPtr("api_file_doge"), Name: strPtr("doge"),
	}))
	if err != nil {
		t.Fatalf("create doge: %v", err)
	}
	pageResp, err := alice.emoji.GetEmojiPack(ctx, connect.NewRequest(&conversationv1.GetEmojiPackRequest{
		PackId: pack.GetId(), Current: int32Ptr(0), PageSize: int32Ptr(1),
	}))
	if err != nil || pageResp.Msg.GetTotalEmojis() != 3 || len(pageResp.Msg.GetEmojis()) != 1 {
		t.Fatalf("GetEmojiPack page 0 = %v, %v", pageResp, err)
	}
	page1, err := alice.emoji.GetEmojiPack(ctx, connect.NewRequest(&conversationv1.GetEmojiPackRequest{
		PackId: pack.GetId(), Current: int32Ptr(1), PageSize: int32Ptr(1),
	}))
	if err != nil || page1.Msg.GetTotalEmojis() != 3 || len(page1.Msg.GetEmojis()) != 1 ||
		page1.Msg.GetEmojis()[0].GetId() == pageResp.Msg.GetEmojis()[0].GetId() {
		t.Fatalf("GetEmojiPack page 1 = %v, %v", page1, err)
	}
	requireCode(t, func() error {
		_, err := alice.emoji.GetEmojiPack(ctx, connect.NewRequest(&conversationv1.GetEmojiPackRequest{
			PackId: pack.GetId(), PageSize: int32Ptr(0),
		}))
		return err
	}(), connect.CodeInvalidArgument)

	// Discovery/list filters and pagination.
	ownedOnly := true
	kindPack := conversationv1.EmojiPackKind_EMOJI_PACK_KIND_PACK
	accessible, err := alice.emoji.ListAccessibleEmojiPacks(ctx, connect.NewRequest(&conversationv1.ListAccessibleEmojiPacksRequest{
		OwnedOnly: &ownedOnly,
		Kind:      &kindPack,
	}))
	if err != nil || accessible.Msg.GetTotal() != 1 || len(accessible.Msg.GetItems()) != 1 ||
		!accessible.Msg.GetItems()[0].GetOwned() || accessible.Msg.GetItems()[0].GetPack().GetId() != pack.GetId() {
		t.Fatalf("ListAccessibleEmojiPacks owned = %v, %v", accessible, err)
	}
	query := "renamed"
	filtered, err := alice.emoji.ListAccessibleEmojiPacks(ctx, connect.NewRequest(&conversationv1.ListAccessibleEmojiPacksRequest{
		Query: &query, PageSize: int32Ptr(1),
	}))
	if err != nil || filtered.Msg.GetTotal() != 1 || len(filtered.Msg.GetItems()) != 1 {
		t.Fatalf("ListAccessibleEmojiPacks query = %v, %v", filtered, err)
	}
	requireCode(t, func() error {
		_, err := alice.emoji.ListAccessibleEmojiPacks(ctx, connect.NewRequest(&conversationv1.ListAccessibleEmojiPacksRequest{
			Visibility: conversationv1.EmojiPackVisibility_EMOJI_PACK_VISIBILITY_UNSPECIFIED.Enum(),
		}))
		return err
	}(), connect.CodeInvalidArgument)

	// Bob creates public pack + emoji; alice saves to favorites, resolves, deletes.
	bobPackResp, err := bob.emoji.CreateEmojiPack(ctx, connect.NewRequest(&conversationv1.CreateEmojiPackRequest{Title: "Bob Public"}))
	if err != nil {
		t.Fatalf("bob create pack: %v", err)
	}
	bobPack := bobPackResp.Msg.GetPack()
	_, err = bob.emoji.UpdateEmojiPackVisibility(ctx, connect.NewRequest(&conversationv1.UpdateEmojiPackVisibilityRequest{
		PackId: bobPack.GetId(), Visibility: visibility,
	}))
	if err != nil {
		t.Fatalf("bob public: %v", err)
	}
	bobEmojiResp, err := bob.emoji.CreateCustomEmoji(ctx, connect.NewRequest(&conversationv1.CreateCustomEmojiRequest{
		PackId: strPtr(bobPack.GetId()), FileId: strPtr("api_file_bob"), Name: strPtr("bobcat"),
	}))
	if err != nil {
		t.Fatalf("bob emoji: %v", err)
	}
	bobEmoji := bobEmojiResp.Msg.GetEmoji()
	saveResp, err := alice.emoji.SaveCustomEmoji(ctx, connect.NewRequest(&conversationv1.SaveCustomEmojiRequest{EmojiId: bobEmoji.GetId()}))
	if err != nil || !saveResp.Msg.GetCreated() || saveResp.Msg.GetEmoji().GetPackId() == bobPack.GetId() {
		t.Fatalf("SaveCustomEmoji = %v, %v", saveResp, err)
	}
	saveAgain, err := alice.emoji.SaveCustomEmoji(ctx, connect.NewRequest(&conversationv1.SaveCustomEmojiRequest{EmojiId: bobEmoji.GetId()}))
	if err != nil || saveAgain.Msg.GetCreated() || saveAgain.Msg.GetEmoji().GetId() != saveResp.Msg.GetEmoji().GetId() {
		t.Fatalf("SaveCustomEmoji dedupe = %v, %v", saveAgain, err)
	}
	resolveResp, err := alice.emoji.ResolveCustomEmojis(ctx, connect.NewRequest(&conversationv1.ResolveCustomEmojisRequest{
		Ids: []string{bobEmoji.GetId(), cat.GetId(), "emj_missing", bobEmoji.GetId()},
	}))
	if err != nil || len(resolveResp.Msg.GetItems()) != 2 || resolveResp.Msg.GetItems()[0].GetId() != bobEmoji.GetId() ||
		resolveResp.Msg.GetItems()[1].GetId() != cat.GetId() || resolveResp.Msg.GetItems()[1].GetUrl() == "" {
		t.Fatalf("ResolveCustomEmojis = %v, %v", resolveResp, err)
	}
	delEmoji, err := alice.emoji.DeleteCustomEmoji(ctx, connect.NewRequest(&conversationv1.DeleteCustomEmojiRequest{EmojiId: cat.GetId()}))
	if err != nil || delEmoji.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteCustomEmoji = %v, %v", delEmoji, err)
	}
	delEmojiAgain, err := alice.emoji.DeleteCustomEmoji(ctx, connect.NewRequest(&conversationv1.DeleteCustomEmojiRequest{EmojiId: cat.GetId()}))
	if err != nil || delEmojiAgain.Msg.GetDeleted() != 0 {
		t.Fatalf("DeleteCustomEmoji idempotent = %v, %v", delEmojiAgain, err)
	}

	// Delete pack: favorites protection + soft delete hides discovery.
	favPackID := favs.Msg.GetItems()[0].GetPackId()
	requireCode(t, func() error {
		_, err := alice.emoji.DeleteEmojiPack(ctx, connect.NewRequest(&conversationv1.DeleteEmojiPackRequest{PackId: favPackID}))
		return err
	}(), connect.CodeFailedPrecondition)
	delPack, err := alice.emoji.DeleteEmojiPack(ctx, connect.NewRequest(&conversationv1.DeleteEmojiPackRequest{PackId: pack.GetId()}))
	if err != nil || delPack.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteEmojiPack = %v, %v", delPack, err)
	}
	delPack2, err := alice.emoji.DeleteEmojiPack(ctx, connect.NewRequest(&conversationv1.DeleteEmojiPackRequest{PackId: pack.GetId()}))
	if err != nil || delPack2.Msg.GetDeleted() != 0 {
		t.Fatalf("DeleteEmojiPack second = %v, %v", delPack2, err)
	}
	requireCode(t, func() error {
		_, err := alice.emoji.GetEmojiPack(ctx, connect.NewRequest(&conversationv1.GetEmojiPackRequest{PackId: pack.GetId()}))
		return err
	}(), connect.CodeNotFound)
	// Historical emoji still resolves after its pack was hidden.
	resolveRemoved, err := alice.emoji.ResolveCustomEmojis(ctx, connect.NewRequest(&conversationv1.ResolveCustomEmojisRequest{
		Ids: []string{cat.GetId()},
	}))
	if err != nil || len(resolveRemoved.Msg.GetItems()) != 1 || resolveRemoved.Msg.GetItems()[0].GetRemovedAt() == nil {
		t.Fatalf("Resolve removed emoji = %v, %v", resolveRemoved, err)
	}
}

func TestEmojiPackHandlersNewRPCsAuthAndNilDB(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := contactAPIContext(t)
	anon := startContactServer(t, testDB, nil)
	_, err := anon.emoji.CreateEmojiPack(ctx, connect.NewRequest(&conversationv1.CreateEmojiPackRequest{Title: "x"}))
	requireCode(t, err, connect.CodeUnauthenticated)
	_, err = anon.emoji.ListFavoriteEmojis(ctx, connect.NewRequest(&conversationv1.ListFavoriteEmojisRequest{}))
	requireCode(t, err, connect.CodeUnauthenticated)
	_, err = anon.emoji.CreateCustomEmoji(ctx, connect.NewRequest(&conversationv1.CreateCustomEmojiRequest{Name: strPtr("x")}))
	requireCode(t, err, connect.CodeUnauthenticated)

	nilDB := startContactServer(t, nil, testActor(t, "alice", ""))
	_, err = nilDB.emoji.CreateEmojiPack(ctx, connect.NewRequest(&conversationv1.CreateEmojiPackRequest{Title: "x"}))
	requireGenericInternal(t, err)
	_, err = nilDB.emoji.CreateCustomEmoji(ctx, connect.NewRequest(&conversationv1.CreateCustomEmojiRequest{Name: strPtr("x")}))
	requireGenericInternal(t, err)
	_, err = nilDB.emoji.ListAccessibleEmojiPacks(ctx, connect.NewRequest(&conversationv1.ListAccessibleEmojiPacksRequest{}))
	requireGenericInternal(t, err)
	_, err = nilDB.emoji.GetEmojiPack(ctx, connect.NewRequest(&conversationv1.GetEmojiPackRequest{PackId: "epk_x"}))
	requireGenericInternal(t, err)
}
