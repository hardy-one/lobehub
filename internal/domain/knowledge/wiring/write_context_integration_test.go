package wiring_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

func TestMarkdownSnapshotBuilderStructuresBlocks(t *testing.T) {
	builder := wiring.NewMarkdownSnapshotBuilder()
	ctx := testContext(t)

	empty, err := builder.CreateMarkdownSnapshot(ctx, "  \n\t")
	requireNoError(t, err)
	editorData, ok := empty.EditorData.(map[string]any)
	if !ok {
		t.Fatalf("empty editorData = %T, want object", empty.EditorData)
	}
	root := editorData["root"].(map[string]any)
	if children, ok := root["children"].([]any); !ok || len(children) != 0 {
		t.Fatalf("empty root children = %#v, want empty array", root["children"])
	}

	content := "# Heading\nfirst line\nsecond line\n\n> quoted\n\n- one\n- two\n\n```go\nfmt.Println()\n```"
	snapshot, err := builder.CreateMarkdownSnapshot(ctx, content)
	requireNoError(t, err)
	if snapshot.Content != content {
		t.Fatalf("snapshot.Content = %q, want input", snapshot.Content)
	}
	editorData, ok = snapshot.EditorData.(map[string]any)
	if !ok {
		t.Fatalf("editorData = %T, want object", snapshot.EditorData)
	}
	root = editorData["root"].(map[string]any)
	if root["type"] != "root" || root["direction"] != "ltr" || root["version"] != 1 {
		t.Fatalf("root = %#v", root)
	}
	children, ok := root["children"].([]any)
	if !ok || len(children) != 5 {
		t.Fatalf("root children len = %d, want 5", len(children))
	}
	heading, _ := children[0].(map[string]any)
	if heading["type"] != "heading" || heading["tag"] != "h1" {
		t.Fatalf("heading block = %#v", heading)
	}
	paragraph, _ := children[1].(map[string]any)
	if paragraph["type"] != "paragraph" {
		t.Fatalf("paragraph block = %#v", paragraph)
	}
	paragraphChildren, _ := paragraph["children"].([]any)
	if len(paragraphChildren) != 3 {
		t.Fatalf("paragraph children = %#v, want 2 text nodes + linebreak", paragraphChildren)
	}
	quote, _ := children[2].(map[string]any)
	if quote["type"] != "quote" {
		t.Fatalf("quote block = %#v", quote)
	}
	list, _ := children[3].(map[string]any)
	if list["type"] != "list" || list["listType"] != "bullet" || list["tag"] != "ul" {
		t.Fatalf("list block = %#v", list)
	}
	code, _ := children[4].(map[string]any)
	if code["type"] != "code" || code["language"] != "go" {
		t.Fatalf("code block = %#v", code)
	}
}

func TestNewDocumentWriteContextDefaults(t *testing.T) {
	wctx := wiring.NewDocumentWriteContext(testDB, app.Actor{UserID: "alice"})
	if wctx.Actor.UserID != "alice" {
		t.Fatalf("actor = %+v", wctx.Actor)
	}
	checks := []struct {
		name  string
		value any
	}{
		{"Documents", wctx.Documents},
		{"DocumentWriter", wctx.DocumentWriter},
		{"RoomWriter", wctx.RoomWriter},
		{"DocumentDeleter", wctx.DocumentDeleter},
		{"KnowledgeBaseAccess", wctx.KnowledgeBaseAccess},
		{"ResourceMeta", wctx.ResourceMeta},
		{"ResourcePermissions", wctx.ResourcePermissions},
		{"ResourcePermissionRemove", wctx.ResourcePermissionRemove},
		{"WorkspacePermissions", wctx.WorkspacePermissions},
		{"DocumentContentAccess", wctx.DocumentContentAccess},
		{"AfterResponse", wctx.AfterResponse},
		{"SnapshotBuilder", wctx.SnapshotBuilder},
		{"CharLimitChecker", wctx.CharLimitChecker},
	}
	for _, check := range checks {
		if check.value == nil {
			t.Fatalf("%s is nil", check.name)
		}
		value := reflect.ValueOf(check.value)
		switch value.Kind() {
		case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
			if value.IsNil() {
				t.Fatalf("%s is nil", check.name)
			}
		}
	}
	if wctx.MentionNotifier != nil {
		t.Fatalf("MentionNotifier = %#v, want nil by default", wctx.MentionNotifier)
	}

	executed := 0
	wctx.AfterResponse.ScheduleAfterResponse(func() { executed++ })
	if executed != 1 {
		t.Fatalf("default AfterResponse executed %d times, want 1", executed)
	}
}

func countResourcePermissionRows(t *testing.T, workspaceID, resourceType, resourceID string) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(
		context.Background(),
		`SELECT count(*) FROM resource_permissions
		 WHERE workspace_id = $1 AND resource_type = $2 AND resource_id = $3`,
		workspaceID, resourceType, resourceID,
	).Scan(&count); err != nil {
		t.Fatalf("count resource_permissions: %v", err)
	}
	return count
}

func TestDocumentWriteContextProductionPersonal(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")

	ctx := testContext(t)
	actor := app.Actor{UserID: "alice"}
	wctx := wiring.NewDocumentWriteContext(testDB, actor)

	folder, err := app.CreateDocumentFromInput(ctx, wctx, app.CreateDocumentInput{
		FileType: ptr(core.CustomFolderFileType),
		Slug:     ptr("projects"),
		Title:    "Projects",
	})
	requireNoError(t, err)
	if folder.ParentID != "" {
		t.Fatalf("folder parent = %q, want empty", folder.ParentID)
	}

	content := "# Note Title\nbody line"
	created, err := app.CreateDocumentFromInput(ctx, wctx, app.CreateDocumentInput{
		Content:  &content,
		ParentID: "projects",
		Slug:     ptr("note-one"),
		Title:    "Note Title",
	})
	requireNoError(t, err)
	if created.ParentID != folder.ID {
		t.Fatalf("created.ParentID = %q, want %q", created.ParentID, folder.ID)
	}
	if created.Content == nil || *created.Content != "body line" {
		t.Fatalf("created.Content = %v, want stripped body", created.Content)
	}
	if created.FileType != core.CustomDocumentFileType {
		t.Fatalf("created.FileType = %q, want %q", created.FileType, core.CustomDocumentFileType)
	}

	row := loadDocumentRow(t, created.ID)
	if row == nil {
		t.Fatalf("created document %q is missing", created.ID)
	}
	requireStringValue(t, row.Content, "body line")
	requireStringValue(t, row.ParentID, folder.ID)
	requireStringValue(t, row.Slug, "note-one")
	if row.TotalCharCount != 9 || row.TotalLineCount != 1 {
		t.Fatalf("counts = %d/%d, want 9/1", row.TotalCharCount, row.TotalLineCount)
	}
	editorData := decodeJSONObject(t, row.EditorData)
	root, ok := editorData["root"].(map[string]any)
	if !ok || root["type"] != "root" {
		t.Fatalf("editor_data = %#v, want Lexical root", editorData)
	}
	children, ok := root["children"].([]any)
	if !ok || len(children) == 0 {
		t.Fatalf("editor_data root children = %#v, want non-empty", root["children"])
	}
	if _, ok := root["format"]; !ok {
		t.Fatalf("editor_data root = %#v, want format field", root)
	}

	limited := wiring.NewDocumentWriteContext(
		testDB,
		actor,
		wiring.WithCharLimitChecker(core.DocumentCharLimitCheckerFunc(
			func(_ context.Context, params core.CheckDocumentCharLimitParams) (core.CheckDocumentCharLimitResult, error) {
				if params.CharCount > 8 {
					return core.CheckDocumentCharLimitResult{Allowed: false, Limit: 8, Plan: "free"}, nil
				}
				return core.CheckDocumentCharLimitResult{Allowed: true}, nil
			},
		)),
	)

	tooLong := "a much longer update body"
	_, err = app.UpdateDocumentFromInput(ctx, limited, app.UpdateDocumentInput{
		ID:      created.ID,
		Content: &tooLong,
	})
	appErr := requireAppErrorKind(t, err, app.ErrorKindBadRequest, "")
	if data, ok := appErr.Data().(core.DocumentCharLimitErrorData); !ok || data.Limit != 8 {
		t.Fatalf("limit error data = %#v", appErr.Data())
	}
	if after := loadDocumentRow(t, created.ID); after == nil {
		t.Fatalf("document disappeared after refused update")
	} else if after.Content.String != "body line" {
		t.Fatalf("content after refused update = %q, want unchanged", after.Content.String)
	}

	newTitle := "Missing"
	_, err = app.UpdateDocumentFromInput(ctx, wctx, app.UpdateDocumentInput{
		ID:    "docs_missing",
		Title: &newTitle,
	})
	requireAppErrorKind(t, err, app.ErrorKindNotFound, "Document not found")

	short := "ok"
	updated, err := app.UpdateDocumentFromInput(ctx, limited, app.UpdateDocumentInput{
		ID:      created.ID,
		Content: &short,
	})
	requireNoError(t, err)
	if updated.ID != created.ID || updated.SavedAt == nil || updated.UpdatedAt.IsZero() {
		t.Fatalf("update result = %+v", updated)
	}
	row = loadDocumentRow(t, created.ID)
	if row == nil {
		t.Fatalf("updated document %q is missing", created.ID)
	}
	requireStringValue(t, row.Content, "ok")
	if row.TotalCharCount != 2 || row.TotalLineCount != 1 {
		t.Fatalf("updated counts = %d/%d, want 2/1", row.TotalCharCount, row.TotalLineCount)
	}

	deleted, err := app.DeleteDocumentFromInput(ctx, wctx, folder.ID)
	requireNoError(t, err)
	if deleted != 2 {
		t.Fatalf("folder subtree delete = %d, want 2", deleted)
	}
	if countDocuments(t) != 0 {
		t.Fatalf("documents remaining after subtree delete = %d, want 0", countDocuments(t))
	}
}

func TestDocumentWriteContextProductionWorkspace(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspaceMemberForTest(t, "ws_1", "alice", "owner", false)
	insertWorkspaceMemberForTest(t, "ws_1", "bob", "member", false)
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_1", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
	})

	ctx := testContext(t)
	aliceActor := app.Actor{UserID: "alice", WorkspaceID: "ws_1"}
	bobActor := app.Actor{UserID: "bob", WorkspaceID: "ws_1"}
	aliceCtx := wiring.NewDocumentWriteContext(testDB, aliceActor)
	bobCtx := wiring.NewDocumentWriteContext(testDB, bobActor)

	content := "hello workspace"
	created, err := app.CreateDocumentFromInput(ctx, aliceCtx, app.CreateDocumentInput{
		Content:         &content,
		KnowledgeBaseID: "kb_1",
		Title:           "Shared",
		Visibility:      ptr("private"),
	})
	requireNoError(t, err)
	if created.Visibility != "public" {
		t.Fatalf("created visibility = %q, want KB inherited public", created.Visibility)
	}
	if count := countResourcePermissionRows(t, "ws_1", "document", created.ID); count != 1 {
		t.Fatalf("seeded permission rows = %d, want 1", count)
	}
	insertResourcePermissionFixture(t, "ws_1", "document", created.ID, "view", "bob", "alice")
	insertResourcePermissionFixture(t, "ws_1", "document", "docs_other", "edit", "", "alice")
	if count := countResourcePermissionRows(t, "ws_1", "document", created.ID); count != 2 {
		t.Fatalf("permission rows before delete = %d, want 2", count)
	}

	bobContent := "bob private"
	bobDoc, err := app.CreateDocumentFromInput(ctx, bobCtx, app.CreateDocumentInput{
		Content:    &bobContent,
		Title:      "Bob Private",
		Visibility: ptr("private"),
	})
	requireNoError(t, err)
	if bobDoc.Visibility != "private" {
		t.Fatalf("bob visibility = %q, want private", bobDoc.Visibility)
	}
	if count := countResourcePermissionRows(t, "ws_1", "document", bobDoc.ID); count != 0 {
		t.Fatalf("private document seeded %d permission rows, want 0", count)
	}

	hijack := "Hijack"
	_, err = app.UpdateDocumentFromInput(ctx, aliceCtx, app.UpdateDocumentInput{
		ID:    bobDoc.ID,
		Title: &hijack,
	})
	requireAppErrorKind(t, err, app.ErrorKindNotFound, "Document not found")
	_, err = app.DeleteDocumentFromInput(ctx, aliceCtx, bobDoc.ID)
	requireAppErrorKind(t, err, app.ErrorKindNotFound, "Document not found")

	bobTitle := "Renamed By Bob"
	updated, err := app.UpdateDocumentFromInput(ctx, bobCtx, app.UpdateDocumentInput{
		ID:    bobDoc.ID,
		Title: &bobTitle,
	})
	requireNoError(t, err)
	if updated.ID != bobDoc.ID {
		t.Fatalf("updated id = %q, want %q", updated.ID, bobDoc.ID)
	}

	deleted, err := app.DeleteDocumentFromInput(ctx, aliceCtx, created.ID)
	requireNoError(t, err)
	if deleted != 1 {
		t.Fatalf("deleted = %d, want 1", deleted)
	}
	if loadDocumentRow(t, created.ID) != nil {
		t.Fatalf("document %q still present after delete", created.ID)
	}
	if count := countResourcePermissionRows(t, "ws_1", "document", created.ID); count != 0 {
		t.Fatalf("permission rows after delete = %d, want 0", count)
	}
	if count := countResourcePermissionRows(t, "ws_1", "document", "docs_other"); count != 1 {
		t.Fatalf("unrelated permission rows = %d, want 1", count)
	}

	if _, err := app.DeleteDocumentFromInput(ctx, bobCtx, bobDoc.ID); err != nil {
		t.Fatalf("bob delete own private document: %v", err)
	}
	if loadDocumentRow(t, bobDoc.ID) != nil {
		t.Fatalf("bob's document still present after self delete")
	}
}
