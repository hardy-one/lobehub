package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestFileWriteStoreQueryFilesScopeFiltersAndPagination(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertDocument(t, documentFixture{
		ID: "folder_a", UserID: "alice", FileType: store.DocumentFolderFileType,
	})
	insertDocument(t, documentFixture{
		ID: "ws_folder", UserID: "alice", WorkspaceID: ptr("ws_1"),
		FileType: store.DocumentFolderFileType,
	})

	base := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	at := func(minutes int) *time.Time {
		value := base.Add(time.Duration(minutes) * time.Minute)
		return &value
	}
	deletedAt := base.Add(24 * time.Hour)
	wsOne := "ws_1"

	personal := []fileFixture{
		{ID: "f_pdf", UserID: "alice", Name: "alpha report.pdf", FileType: "application/pdf",
			Size: 300, ParentID: "folder_a", Visibility: "public",
			CreatedAt: at(1), UpdatedAt: at(9), AccessedAt: at(1)},
		{ID: "f_image", UserID: "alice", Name: "beta photo.png", FileType: "image/png",
			Size: 100, ParentID: "folder_a", Visibility: "public",
			CreatedAt: at(2), UpdatedAt: at(8), AccessedAt: at(2)},
		{ID: "f_text", UserID: "alice", Name: "gamma notes.txt", FileType: "text/plain",
			Size: 200, Visibility: "private",
			CreatedAt: at(3), UpdatedAt: at(7), AccessedAt: at(3)},
		{ID: "f_raw", UserID: "alice", Name: "delta data.json", FileType: "application/json",
			Size: 50, Visibility: "public",
			CreatedAt: at(4), UpdatedAt: at(6), AccessedAt: at(4)},
		{ID: "f_audio", UserID: "alice", Name: "epsilon audio.mp3", FileType: "audio/mpeg",
			Size: 400, Visibility: "public",
			CreatedAt: at(5), UpdatedAt: at(5), AccessedAt: at(5)},
		{ID: "f_video", UserID: "alice", Name: "zeta video.mp4", FileType: "video/mp4",
			Size: 500, Visibility: "public",
			CreatedAt: at(6), UpdatedAt: at(4), AccessedAt: at(6)},
		{ID: "f_html", UserID: "alice", Name: "eta page.html", FileType: "text/html",
			Size: 60, Visibility: "public",
			CreatedAt: at(7), UpdatedAt: at(3), AccessedAt: at(7)},
		{ID: "f_chat_own", UserID: "alice", Name: "theta chat.png", FileType: "image/png",
			Size: 70, Visibility: "public", Source: "chat-attachment",
			CreatedAt: at(8), UpdatedAt: at(2), AccessedAt: at(8)},
		{ID: "f_acceptance", UserID: "alice", Name: "hidden acceptance.png", FileType: "image/png",
			Size: 80, Source: "acceptance", CreatedAt: at(9)},
		{ID: "f_tool", UserID: "alice", Name: "hidden tool.png", FileType: "image/png",
			Size: 80, Source: "tool-result", CreatedAt: at(10)},
		{ID: "f_agent_share", UserID: "alice", Name: "hidden share.png", FileType: "image/png",
			Size: 80, Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s1"}},
			CreatedAt: at(11)},
		{ID: "f_deleted", UserID: "alice", Name: "hidden deleted.png", FileType: "image/png",
			Size: 80, IsDeleted: boolPtr(true), DeletedAt: &deletedAt, CreatedAt: at(12)},
		{ID: "f_agent_doc", UserID: "alice", Name: "hidden agentdoc.pdf",
			FileType: "application/pdf", Size: 80, Source: "agent-document", CreatedAt: at(13)},
		{ID: "f_skill", UserID: "alice", Name: "hidden skill.zip", FileType: "application/zip",
			Size: 80, Source: "skill", CreatedAt: at(14)},
	}
	for _, fixture := range personal {
		insertFileRow(t, fixture)
	}
	insertFileRow(t, fileFixture{ID: "f_bob", UserID: "bob", Name: "bob personal.png",
		FileType: "image/png", CreatedAt: at(15)})

	workspaceFiles := []fileFixture{
		{ID: "ws_alice_public", UserID: "alice", WorkspaceID: &wsOne, Visibility: "public",
			Name: "team public.pdf", FileType: "application/pdf",
			CreatedAt: at(1), UpdatedAt: at(5), AccessedAt: at(1)},
		{ID: "ws_alice_private", UserID: "alice", WorkspaceID: &wsOne, Visibility: "private",
			Name: "team private.txt", FileType: "text/plain",
			CreatedAt: at(2), UpdatedAt: at(4), AccessedAt: at(2)},
		{ID: "ws_alice_owner", UserID: "alice", WorkspaceID: &wsOne, Visibility: "owner",
			Name: "team owner.txt", FileType: "text/plain",
			CreatedAt: at(3), UpdatedAt: at(3), AccessedAt: at(3)},
		{ID: "ws_bob_public", UserID: "bob", WorkspaceID: &wsOne, Visibility: "public",
			Name: "bob public.pdf", FileType: "application/pdf",
			CreatedAt: at(4), UpdatedAt: at(2), AccessedAt: at(4)},
		{ID: "ws_bob_private", UserID: "bob", WorkspaceID: &wsOne, Visibility: "private",
			Name: "bob private.txt", FileType: "text/plain",
			CreatedAt: at(5), UpdatedAt: at(1), AccessedAt: at(5)},
		{ID: "ws_alice_chat", UserID: "alice", WorkspaceID: &wsOne, Visibility: "private",
			Name: "alice chat.png", FileType: "image/png", Source: "chat-attachment",
			CreatedAt: at(6), UpdatedAt: at(6), AccessedAt: at(6)},
		{ID: "ws_bob_chat", UserID: "bob", WorkspaceID: &wsOne, Visibility: "public",
			Name: "bob chat.png", FileType: "image/png", Source: "chat-attachment",
			CreatedAt: at(7), UpdatedAt: at(7), AccessedAt: at(7)},
		{ID: "ws_alice_acceptance", UserID: "alice", WorkspaceID: &wsOne, Visibility: "public",
			Name: "ws acceptance.png", FileType: "image/png", Source: "acceptance",
			CreatedAt: at(8)},
		{ID: "ws_alice_agent_share", UserID: "alice", WorkspaceID: &wsOne, Visibility: "public",
			Name: "ws share.png", FileType: "image/png",
			Metadata:  map[string]any{"agentShare": map[string]any{"shareId": "s1"}},
			CreatedAt: at(9)},
		{ID: "ws_bob_agent_share", UserID: "bob", WorkspaceID: &wsOne, Visibility: "public",
			Name: "bob ws share.png", FileType: "image/png",
			Metadata:  map[string]any{"agentShare": map[string]any{"shareId": "s1"}},
			CreatedAt: at(10)},
		{ID: "ws_deleted", UserID: "alice", WorkspaceID: &wsOne, Visibility: "public",
			Name: "ws deleted.png", FileType: "image/png", IsDeleted: boolPtr(true),
			DeletedAt: &deletedAt, CreatedAt: at(11)},
		{ID: "ws2_carol", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public",
			Name: "carol.pdf", FileType: "application/pdf", CreatedAt: at(12)},
	}
	for _, fixture := range workspaceFiles {
		insertFileRow(t, fixture)
	}

	ctx := testContext(t)
	clock := func() time.Time { return base }
	alice := newFileWriteStore("alice", nil, clock)

	ids := func(result store.QueryFilesResult) []string {
		out := make([]string, 0, len(result.Items))
		for _, item := range result.Items {
			out = append(out, item.ID)
		}
		return out
	}
	requireIDs := func(name string, result store.QueryFilesResult, want ...string) {
		t.Helper()
		got := ids(result)
		if len(got) != len(want) {
			t.Fatalf("%s ids = %v, want %v (total=%d)", name, got, want, result.Total)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s ids = %v, want %v", name, got, want)
			}
		}
	}

	defaultResult, err := alice.QueryFiles(ctx, store.QueryFilesParams{})
	if err != nil {
		t.Fatalf("QueryFiles default: %v", err)
	}
	requireIDs("personal default", defaultResult,
		"f_chat_own", "f_html", "f_video", "f_audio", "f_raw", "f_text", "f_image", "f_pdf")
	if defaultResult.Total != 8 {
		t.Fatalf("personal default total = %d, want 8", defaultResult.Total)
	}

	byType, err := alice.QueryFiles(ctx, store.QueryFilesParams{FileType: ptr("image/png")})
	if err != nil {
		t.Fatalf("QueryFiles by fileType: %v", err)
	}
	requireIDs("fileType image/png", byType, "f_chat_own", "f_image")

	rootResult, err := alice.QueryFiles(ctx, store.QueryFilesParams{
		ParentID: store.SetOptional[*string](nil),
	})
	if err != nil {
		t.Fatalf("QueryFiles roots: %v", err)
	}
	requireIDs("roots", rootResult, "f_chat_own", "f_html", "f_video", "f_audio", "f_raw", "f_text")

	childResult, err := alice.QueryFiles(ctx, store.QueryFilesParams{
		ParentID: store.SetOptional(ptr("folder_a")),
	})
	if err != nil {
		t.Fatalf("QueryFiles children: %v", err)
	}
	requireIDs("children", childResult, "f_image", "f_pdf")

	emptyParentResult, err := alice.QueryFiles(ctx, store.QueryFilesParams{
		ParentID: store.SetOptional(ptr("")),
	})
	if err != nil {
		t.Fatalf("QueryFiles empty parent: %v", err)
	}
	if emptyParentResult.Total != 8 {
		t.Fatalf("empty parent total = %d, want 8", emptyParentResult.Total)
	}

	keywordResult, err := alice.QueryFiles(ctx, store.QueryFilesParams{Keyword: "ALPHA"})
	if err != nil {
		t.Fatalf("QueryFiles keyword: %v", err)
	}
	requireIDs("keyword ALPHA", keywordResult, "f_pdf")

	wildcardResult, err := alice.QueryFiles(ctx, store.QueryFilesParams{Keyword: "%"})
	if err != nil {
		t.Fatalf("QueryFiles wildcard keyword: %v", err)
	}
	if wildcardResult.Total != 8 {
		t.Fatalf("wildcard keyword total = %d, want 8 (baseline raw ILIKE)", wildcardResult.Total)
	}

	privateResult, err := alice.QueryFiles(ctx, store.QueryFilesParams{Visibility: ptr("private")})
	if err != nil {
		t.Fatalf("QueryFiles visibility private: %v", err)
	}
	requireIDs("visibility private", privateResult, "f_text")

	publicResult, err := alice.QueryFiles(ctx, store.QueryFilesParams{Visibility: ptr("public")})
	if err != nil {
		t.Fatalf("QueryFiles visibility public: %v", err)
	}
	if publicResult.Total != 7 {
		t.Fatalf("visibility public total = %d, want 7", publicResult.Total)
	}

	categoryCases := []struct {
		category string
		want     []string
	}{
		{"images", []string{"f_chat_own", "f_image"}},
		{"documents", []string{"f_html", "f_text", "f_pdf"}},
		{"files", []string{"f_raw"}},
		{"audios", []string{"f_audio"}},
		{"videos", []string{"f_video"}},
		{"websites", []string{"f_html"}},
		{"pages", nil},
		{"all", []string{"f_chat_own", "f_html", "f_video", "f_audio", "f_raw", "f_text", "f_image", "f_pdf"}},
		{"unknown-category", []string{"f_chat_own", "f_html", "f_video", "f_audio", "f_raw", "f_text", "f_image", "f_pdf"}},
	}
	for _, tc := range categoryCases {
		t.Run("category-"+tc.category, func(t *testing.T) {
			result, err := alice.QueryFiles(ctx, store.QueryFilesParams{Category: tc.category})
			if err != nil {
				t.Fatalf("QueryFiles category %q: %v", tc.category, err)
			}
			requireIDs("category "+tc.category, result, tc.want...)
		})
	}

	nameAsc, err := alice.QueryFiles(ctx, store.QueryFilesParams{Sorter: "name", SortType: "ASC"})
	if err != nil {
		t.Fatalf("QueryFiles name asc: %v", err)
	}
	requireIDs("name asc", nameAsc,
		"f_pdf", "f_image", "f_raw", "f_audio", "f_html", "f_text", "f_chat_own", "f_video")

	sizeDesc, err := alice.QueryFiles(ctx, store.QueryFilesParams{Sorter: "size", SortType: "desc"})
	if err != nil {
		t.Fatalf("QueryFiles size desc: %v", err)
	}
	requireIDs("size desc", sizeDesc,
		"f_video", "f_audio", "f_pdf", "f_text", "f_image", "f_chat_own", "f_html", "f_raw")

	updatedAsc, err := alice.QueryFiles(ctx, store.QueryFilesParams{
		Sorter: "updatedAt", SortType: "asc",
	})
	if err != nil {
		t.Fatalf("QueryFiles updatedAt asc: %v", err)
	}
	requireIDs("updatedAt asc", updatedAsc,
		"f_chat_own", "f_html", "f_video", "f_audio", "f_raw", "f_text", "f_image", "f_pdf")

	fallbackSort, err := alice.QueryFiles(ctx, store.QueryFilesParams{
		Sorter: "custom", SortType: "asc",
	})
	if err != nil {
		t.Fatalf("QueryFiles unknown sorter: %v", err)
	}
	requireIDs("unknown sorter fallback", fallbackSort,
		"f_chat_own", "f_html", "f_video", "f_audio", "f_raw", "f_text", "f_image", "f_pdf")

	missingSortType, err := alice.QueryFiles(ctx, store.QueryFilesParams{Sorter: "name"})
	if err != nil {
		t.Fatalf("QueryFiles missing sortType: %v", err)
	}
	requireIDs("missing sortType fallback", missingSortType,
		"f_chat_own", "f_html", "f_video", "f_audio", "f_raw", "f_text", "f_image", "f_pdf")

	limitThree, err := alice.QueryFiles(ctx, store.QueryFilesParams{Limit: intValuePtr(3)})
	if err != nil {
		t.Fatalf("QueryFiles limit 3: %v", err)
	}
	requireIDs("limit 3", limitThree, "f_chat_own", "f_html", "f_video")
	if limitThree.Total != 8 {
		t.Fatalf("limit 3 total = %d, want 8", limitThree.Total)
	}

	pageTwo, err := alice.QueryFiles(ctx, store.QueryFilesParams{
		Limit: intValuePtr(3), Offset: intValuePtr(3),
	})
	if err != nil {
		t.Fatalf("QueryFiles page 2: %v", err)
	}
	requireIDs("page 2", pageTwo, "f_audio", "f_raw", "f_text")
	if pageTwo.Total != 8 {
		t.Fatalf("page 2 total = %d, want 8", pageTwo.Total)
	}

	limitZero, err := alice.QueryFiles(ctx, store.QueryFilesParams{Limit: intValuePtr(0)})
	if err != nil {
		t.Fatalf("QueryFiles limit 0: %v", err)
	}
	if limitZero.Items == nil || len(limitZero.Items) != 0 || limitZero.Total != 8 {
		t.Fatalf("limit 0 = %+v, want empty non-nil items and total 8", limitZero)
	}

	lastPage, err := alice.QueryFiles(ctx, store.QueryFilesParams{
		Limit: intValuePtr(5), Offset: intValuePtr(7),
	})
	if err != nil {
		t.Fatalf("QueryFiles last page: %v", err)
	}
	requireIDs("last page", lastPage, "f_pdf")

	negativeLimit := -1
	if _, err := alice.QueryFiles(ctx, store.QueryFilesParams{Limit: &negativeLimit}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative limit error = %v, want ErrInvalidInput", err)
	}
	negativeOffset := -1
	if _, err := alice.QueryFiles(ctx, store.QueryFilesParams{Offset: &negativeOffset}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative offset error = %v, want ErrInvalidInput", err)
	}

	// Workspace listing: public rows + caller's own private/owner rows,
	// hidden sources excluded except the caller's own chat attachments.
	aliceWS1 := newFileWriteStore("alice", &wsOne, clock)
	wsResult, err := aliceWS1.QueryFiles(ctx, store.QueryFilesParams{})
	if err != nil {
		t.Fatalf("QueryFiles workspace: %v", err)
	}
	requireIDs("workspace alice", wsResult,
		"ws_alice_chat", "ws_bob_public", "ws_alice_owner", "ws_alice_private", "ws_alice_public")
	if wsResult.Total != 5 {
		t.Fatalf("workspace alice total = %d, want 5", wsResult.Total)
	}

	wsPublic, err := aliceWS1.QueryFiles(ctx, store.QueryFilesParams{Visibility: ptr("public")})
	if err != nil {
		t.Fatalf("QueryFiles workspace public: %v", err)
	}
	requireIDs("workspace public", wsPublic, "ws_bob_public", "ws_alice_public")

	wsPrivate, err := aliceWS1.QueryFiles(ctx, store.QueryFilesParams{Visibility: ptr("private")})
	if err != nil {
		t.Fatalf("QueryFiles workspace private: %v", err)
	}
	requireIDs("workspace private", wsPrivate, "ws_alice_chat", "ws_alice_private")

	bobWS1 := newFileWriteStore("bob", &wsOne, clock)
	bobResult, err := bobWS1.QueryFiles(ctx, store.QueryFilesParams{})
	if err != nil {
		t.Fatalf("QueryFiles workspace bob: %v", err)
	}
	requireIDs("workspace bob", bobResult,
		"ws_bob_chat", "ws_bob_private", "ws_bob_public", "ws_alice_public")
	if bobResult.Total != 4 {
		t.Fatalf("workspace bob total = %d, want 4", bobResult.Total)
	}

	ws2 := "ws_2"
	carolWS2 := newFileWriteStore("carol", &ws2, clock)
	carolResult, err := carolWS2.QueryFiles(ctx, store.QueryFilesParams{})
	if err != nil {
		t.Fatalf("QueryFiles workspace carol: %v", err)
	}
	requireIDs("workspace carol", carolResult, "ws2_carol")

	nobody := newFileWriteStore("nobody", nil, clock)
	empty, err := nobody.QueryFiles(ctx, store.QueryFilesParams{})
	if err != nil {
		t.Fatalf("QueryFiles nobody: %v", err)
	}
	if empty.Items == nil || len(empty.Items) != 0 || empty.Total != 0 {
		t.Fatalf("empty query result = %+v, want non-nil empty items", empty)
	}
}
