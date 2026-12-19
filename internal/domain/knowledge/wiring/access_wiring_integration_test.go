package wiring_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

func insertFileFixture(t *testing.T, id, userID, workspaceID string) {
	t.Helper()
	execSQL(t, `INSERT INTO files (id, user_id, file_type, name, size, url, workspace_id)
		VALUES ($1, $2, 'application/pdf', $1, 1, $3, $4)`,
		id,
		userID,
		"https://files.example.invalid/"+id,
		nullableStringArg(workspaceID),
	)
}

func insertKnowledgeBaseFileFixture(
	t *testing.T,
	workspaceID string,
	knowledgeBaseID string,
	fileID string,
	userID string,
) {
	t.Helper()
	execSQL(t, `INSERT INTO knowledge_base_files
		(knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ($1, $2, $3, $4)`,
		knowledgeBaseID,
		fileID,
		userID,
		nullableStringArg(workspaceID),
	)
}

func loadResourceMetaForTest(t *testing.T, table string, id string) app.ResourceMeta {
	t.Helper()
	var meta app.ResourceMeta
	query := `SELECT user_id, visibility, COALESCE(workspace_id, '')
		FROM ` + table + ` WHERE id = $1`
	if err := testDB.QueryRowContext(context.Background(), query, id).Scan(
		&meta.UserID,
		&meta.Visibility,
		&meta.WorkspaceID,
	); err != nil {
		t.Fatalf("load resource meta %s %q: %v", table, id, err)
	}
	return meta
}

func requireNilError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestKnowledgeBaseAccessBrowsableWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "admin")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertUser(t, "dave")
	insertUser(t, "removed")
	insertUser(t, "outsider")
	insertUser(t, "zoe")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "zoe")

	insertWorkspaceMemberForTest(t, "ws_1", "alice", "owner", false)
	insertWorkspaceMemberForTest(t, "ws_1", "admin", "admin", false)
	insertWorkspaceMemberForTest(t, "ws_1", "bob", "member", false)
	insertWorkspaceMemberForTest(t, "ws_1", "carol", "member", false)
	insertWorkspaceMemberForTest(t, "ws_1", "dave", "member", false)
	insertWorkspaceMemberForTest(t, "ws_1", "removed", "member", true)
	insertWorkspaceMemberForTest(t, "ws_2", "zoe", "owner", false)

	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_open", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_use", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_private", UserID: "alice", WorkspaceID: "ws_1", Visibility: "private",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_deleted", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		IsDeleted: boolPtr(true),
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_other_ws", UserID: "zoe", WorkspaceID: "ws_2", Visibility: "public",
	})

	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_use", "use", "", "alice")
	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_use", "edit", "dave", "alice")
	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_use", "use", "carol", "alice")

	ctx := testContext(t)
	access := wiring.NewKnowledgeBaseAccess(testDB)
	memberActor := app.Actor{UserID: "bob", WorkspaceID: "ws_1"}

	t.Run("workspace member browse matrix", func(t *testing.T) {
		requireNilError(t, access.AssertKnowledgeBaseBrowsable(ctx, memberActor, "kb_open"))
		requireAppErrorKind(
			t,
			access.AssertKnowledgeBaseBrowsable(ctx, memberActor, "kb_use"),
			app.ErrorKindForbidden,
			"You do not have permission to view this resource",
		)
		requireAppErrorKind(
			t,
			access.AssertKnowledgeBaseBrowsable(ctx, memberActor, "kb_private"),
			app.ErrorKindForbidden,
			"You do not have permission to view this resource",
		)
	})

	t.Run("creator admin and collaborator edit exemptions", func(t *testing.T) {
		aliceActor := app.Actor{UserID: "alice", WorkspaceID: "ws_1"}
		requireNilError(t, access.AssertKnowledgeBaseBrowsable(ctx, aliceActor, "kb_use"))
		requireNilError(t, access.AssertKnowledgeBaseBrowsable(ctx, aliceActor, "kb_private"))

		adminActor := app.Actor{UserID: "admin", WorkspaceID: "ws_1"}
		requireNilError(t, access.AssertKnowledgeBaseBrowsable(ctx, adminActor, "kb_use"))

		daveActor := app.Actor{UserID: "dave", WorkspaceID: "ws_1"}
		requireNilError(t, access.AssertKnowledgeBaseBrowsable(ctx, daveActor, "kb_use"))

		carolActor := app.Actor{UserID: "carol", WorkspaceID: "ws_1"}
		requireAppErrorKind(
			t,
			access.AssertKnowledgeBaseBrowsable(ctx, carolActor, "kb_use"),
			app.ErrorKindForbidden,
			"You do not have permission to view this resource",
		)
	})

	t.Run("cross workspace missing deleted and non members", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			actor app.Actor
			id    string
			kind  app.ErrorKind
			msg   string
		}{
			{
				name: "other workspace", actor: memberActor, id: "kb_other_ws",
				kind: app.ErrorKindNotFound, msg: "Resource not found",
			},
			{
				name: "missing", actor: memberActor, id: "kb_missing",
				kind: app.ErrorKindNotFound, msg: "Resource not found",
			},
			{
				name: "deleted", actor: memberActor, id: "kb_deleted",
				kind: app.ErrorKindNotFound, msg: "Resource not found",
			},
			{
				name: "empty id", actor: memberActor, id: "",
				kind: app.ErrorKindNotFound, msg: "Resource not found",
			},
			{
				name: "outsider", actor: app.Actor{UserID: "outsider", WorkspaceID: "ws_1"},
				id: "kb_open", kind: app.ErrorKindForbidden,
				msg: "You do not have permission to view this resource",
			},
			{
				name: "removed member", actor: app.Actor{UserID: "removed", WorkspaceID: "ws_1"},
				id: "kb_open", kind: app.ErrorKindForbidden,
				msg: "You do not have permission to view this resource",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				requireAppErrorKind(
					t,
					access.AssertKnowledgeBaseBrowsable(ctx, tc.actor, tc.id),
					tc.kind,
					tc.msg,
				)
			})
		}
	})

	t.Run("personal scope passes through", func(t *testing.T) {
		personal := app.Actor{UserID: "bob"}
		requireNilError(t, access.AssertKnowledgeBaseBrowsable(ctx, personal, "kb_use"))
		requireNilError(t, access.AssertKnowledgeBaseBrowsable(ctx, personal, "kb_missing"))
	})

	t.Run("nil db receiver and canceled context", func(t *testing.T) {
		if err := wiring.NewKnowledgeBaseAccess(nil).
			AssertKnowledgeBaseBrowsable(ctx, memberActor, "kb_open"); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil db error = %v, want ErrNilDB", err)
		}
		var nilAccess *wiring.KnowledgeBaseAccess
		if err := nilAccess.AssertKnowledgeBaseBrowsable(
			ctx, memberActor, "kb_open",
		); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil receiver error = %v, want ErrNilDB", err)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if err := access.AssertKnowledgeBaseBrowsable(
			canceled, memberActor, "kb_open",
		); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled context error = %v, want context.Canceled", err)
		}
	})

	t.Run("document write flow refuses restricted knowledge base", func(t *testing.T) {
		before := countDocuments(t)
		wctx := newWriteContext(
			memberActor,
			wiring.NewKnowledgeBaseAccess(testDB),
			&fakeResourcePermissionWriter{},
		)
		content := "restricted body"
		_, err := app.CreateDocumentFromInput(ctx, wctx, app.CreateDocumentInput{
			Content:         &content,
			EditorData:      ptr(validEditorJSON),
			KnowledgeBaseID: "kb_use",
			Title:           "Restricted",
		})
		requireAppErrorKind(
			t,
			err,
			app.ErrorKindForbidden,
			"You do not have permission to view this resource",
		)
		if after := countDocuments(t); after != before {
			t.Fatalf("document count = %d, want unchanged %d", after, before)
		}

		allowedContent := "open body"
		created, err := app.CreateDocumentFromInput(ctx, wctx, app.CreateDocumentInput{
			Content:         &allowedContent,
			EditorData:      ptr(validEditorJSON),
			KnowledgeBaseID: "kb_open",
			Title:           "Open",
		})
		requireNilError(t, err)
		if created.ID == "" || created.KnowledgeBaseID != "kb_open" {
			t.Fatalf("created = %+v, want kb_open document", created)
		}
	})
}

func TestKnowledgeBaseAccessRestrictedContentsWithRealPG(t *testing.T) {
	resetDatabase(t)
	for _, userID := range []string{
		"alice", "admin", "bob", "carol", "dave", "erin", "removed", "outsider", "zoe",
	} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "zoe")

	insertWorkspaceMemberForTest(t, "ws_1", "alice", "owner", false)
	insertWorkspaceMemberForTest(t, "ws_1", "admin", "admin", false)
	insertWorkspaceMemberForTest(t, "ws_1", "bob", "member", false)
	insertWorkspaceMemberForTest(t, "ws_1", "carol", "member", false)
	insertWorkspaceMemberForTest(t, "ws_1", "dave", "member", false)
	insertWorkspaceMemberForTest(t, "ws_1", "erin", "member", false)
	insertWorkspaceMemberForTest(t, "ws_1", "removed", "member", true)
	insertWorkspaceMemberForTest(t, "ws_2", "zoe", "owner", false)

	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_restricted_a", UserID: "carol", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_restricted_b", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_open", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_private_use", UserID: "carol", WorkspaceID: "ws_1", Visibility: "private",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_ws2_row", UserID: "carol", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_collab_use", UserID: "carol", WorkspaceID: "ws_1", Visibility: "public",
	})

	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_restricted_a", "use", "", "alice")
	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_restricted_b", "use", "", "alice")
	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_private_use", "use", "", "alice")
	insertResourcePermissionFixture(t, "ws_2", "knowledgeBase", "kb_ws2_row", "use", "", "zoe")
	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_collab_use", "use", "bob", "alice")
	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_restricted_a", "edit", "dave", "alice")
	// A collaborator grant in another workspace must not exempt dave.
	insertResourcePermissionFixture(t, "ws_2", "knowledgeBase", "kb_restricted_b", "edit", "dave", "zoe")

	fixedNow := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	insertRBACRoleForTest(t, "role_kb_update", true, "")
	insertRBACPermissionForTest(t, "perm_kb_update", "knowledge_base:update:all", true)
	linkRolePermissionForTest(t, "role_kb_update", "perm_kb_update")
	assignUserRoleForTest(t, "erin", "role_kb_update", "", &fixedNow)

	for _, fileID := range []string{
		"file_restricted_a", "file_restricted_b", "file_open",
		"file_open_and_restricted", "file_private_use", "file_ws2_row",
		"file_collab_use", "file_unlinked",
	} {
		insertFileFixture(t, fileID, "alice", "ws_1")
	}
	insertKnowledgeBaseFileFixture(t, "ws_1", "kb_restricted_a", "file_restricted_a", "alice")
	insertKnowledgeBaseFileFixture(t, "ws_1", "kb_restricted_b", "file_restricted_b", "alice")
	insertKnowledgeBaseFileFixture(t, "ws_1", "kb_open", "file_open", "alice")
	insertKnowledgeBaseFileFixture(t, "ws_1", "kb_open", "file_open_and_restricted", "alice")
	insertKnowledgeBaseFileFixture(
		t, "ws_1", "kb_restricted_a", "file_open_and_restricted", "alice",
	)
	insertKnowledgeBaseFileFixture(t, "ws_1", "kb_private_use", "file_private_use", "alice")
	insertKnowledgeBaseFileFixture(t, "ws_1", "kb_ws2_row", "file_ws2_row", "alice")
	insertKnowledgeBaseFileFixture(t, "ws_1", "kb_collab_use", "file_collab_use", "alice")

	insertDocument(t, documentFixture{
		ID: "docs_direct_restricted_a", UserID: "alice", WorkspaceID: "ws_1",
		KnowledgeBaseID: "kb_restricted_a", FileType: core.CustomDocumentFileType,
		Title: "Direct Restricted", Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_via_file_restricted_b", UserID: "alice", WorkspaceID: "ws_1",
		FileID: "file_restricted_b", FileType: core.CustomDocumentFileType,
		Title: "File Restricted", Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_open_and_file_restricted", UserID: "alice", WorkspaceID: "ws_1",
		KnowledgeBaseID: "kb_open", FileID: "file_restricted_b",
		FileType: core.CustomDocumentFileType, Title: "Open KB Restricted File",
		Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_open", UserID: "alice", WorkspaceID: "ws_1",
		KnowledgeBaseID: "kb_open", FileID: "file_open",
		FileType: core.CustomDocumentFileType, Title: "Open", Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_file_open_only", UserID: "alice", WorkspaceID: "ws_1",
		FileID: "file_open", FileType: core.CustomDocumentFileType,
		Title: "Open File", Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_private_use_file", UserID: "alice", WorkspaceID: "ws_1",
		FileID: "file_private_use", FileType: core.CustomDocumentFileType,
		Title: "Private Use", Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_ws2_row_file", UserID: "alice", WorkspaceID: "ws_1",
		FileID: "file_ws2_row", FileType: core.CustomDocumentFileType,
		Title: "WS2 Row", Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_collab_use_file", UserID: "alice", WorkspaceID: "ws_1",
		FileID: "file_collab_use", FileType: core.CustomDocumentFileType,
		Title: "Collab Use", Visibility: "public",
	})

	ctx := testContext(t)
	access := wiring.NewKnowledgeBaseAccess(testDB)
	bobActor := app.Actor{UserID: "bob", WorkspaceID: "ws_1"}

	assertForbiddenFile := func(t *testing.T, err error) {
		t.Helper()
		requireAppErrorKind(
			t, err, app.ErrorKindForbidden,
			"Only knowledge base managers can view this file",
		)
	}
	assertForbiddenDocument := func(t *testing.T, err error) {
		t.Helper()
		requireAppErrorKind(
			t, err, app.ErrorKindForbidden,
			"Only knowledge base managers can view this document",
		)
	}

	t.Run("restricted set files and documents", func(t *testing.T) {
		assertForbiddenFile(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"file_restricted_a"},
		))
		assertForbiddenFile(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"file_restricted_b"},
		))
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"file_open"},
		))
		assertForbiddenFile(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"file_open_and_restricted"},
		))
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"file_private_use"},
		))
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"file_ws2_row"},
		))
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"file_collab_use"},
		))
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"file_unlinked"},
		))

		assertForbiddenDocument(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"docs_direct_restricted_a"},
		))
		assertForbiddenDocument(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"docs_via_file_restricted_b"},
		))
		assertForbiddenDocument(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"docs_open_and_file_restricted"},
		))
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"docs_open"},
		))
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"docs_file_open_only"},
		))
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"docs_private_use_file"},
		))
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"docs_ws2_row_file"},
		))
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"docs_collab_use_file"},
		))
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"docs_missing"},
		))
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, nil,
		))
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"unrecognized-id"},
		))
	})

	t.Run("mixed id classification preserves baseline order", func(t *testing.T) {
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"file_open", "docs_open"},
		))
		assertForbiddenFile(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"docs_open", "file_restricted_a"},
		))
		assertForbiddenDocument(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"file_open", "docs_direct_restricted_a"},
		))
	})

	t.Run("creator admin and collaborator exemptions", func(t *testing.T) {
		carolActor := app.Actor{UserID: "carol", WorkspaceID: "ws_1"}
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, carolActor, []string{"file_restricted_a"},
		))
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, carolActor, []string{"docs_direct_restricted_a"},
		))
		assertForbiddenFile(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, carolActor, []string{"file_restricted_b"},
		))
		assertForbiddenDocument(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, carolActor, []string{"docs_via_file_restricted_b"},
		))

		aliceActor := app.Actor{UserID: "alice", WorkspaceID: "ws_1"}
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, aliceActor, []string{
				"file_restricted_a", "file_restricted_b", "docs_direct_restricted_a",
			},
		))
		adminActor := app.Actor{UserID: "admin", WorkspaceID: "ws_1"}
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, adminActor, []string{"file_restricted_a", "docs_direct_restricted_a"},
		))

		daveActor := app.Actor{UserID: "dave", WorkspaceID: "ws_1"}
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, daveActor, []string{"file_restricted_a"},
		))
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, daveActor, []string{"docs_direct_restricted_a"},
		))
		assertForbiddenFile(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, daveActor, []string{"file_restricted_b"},
		))
	})

	t.Run("injected clock gates global RBAC admin exemption", func(t *testing.T) {
		erinActor := app.Actor{UserID: "erin", WorkspaceID: "ws_1"}
		beforeClock := fixedNow.Add(-time.Hour)
		beforeAccess := wiring.NewKnowledgeBaseAccess(
			testDB,
			wiring.WithKnowledgeBaseAccessClock(func() time.Time { return beforeClock }),
		)
		requireNilError(t, beforeAccess.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, erinActor, []string{"file_restricted_a", "file_restricted_b"},
		))

		atExpiryAccess := wiring.NewKnowledgeBaseAccess(
			testDB,
			wiring.WithKnowledgeBaseAccessClock(func() time.Time { return fixedNow }),
		)
		assertForbiddenFile(t, atExpiryAccess.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, erinActor, []string{"file_restricted_a"},
		))
	})

	t.Run("non members personal scope nil guards and cancellation", func(t *testing.T) {
		outsiderActor := app.Actor{UserID: "outsider", WorkspaceID: "ws_1"}
		assertForbiddenFile(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, outsiderActor, []string{"file_restricted_a"},
		))
		removedActor := app.Actor{UserID: "removed", WorkspaceID: "ws_1"}
		assertForbiddenFile(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, removedActor, []string{"file_restricted_a"},
		))

		personalActor := app.Actor{UserID: "bob"}
		requireNilError(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, personalActor, []string{"file_restricted_a", "docs_direct_restricted_a"},
		))
		// A nil context is treated as context.Background().
		assertForbiddenFile(t, access.AssertContentsNotInRestrictedKnowledgeBase(
			nil, bobActor, []string{"file_restricted_a"},
		))

		if err := wiring.NewKnowledgeBaseAccess(nil).
			AssertContentsNotInRestrictedKnowledgeBase(
				ctx, bobActor, []string{"file_restricted_a"},
			); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil db error = %v, want ErrNilDB", err)
		}
		var nilAccess *wiring.KnowledgeBaseAccess
		if err := nilAccess.AssertContentsNotInRestrictedKnowledgeBase(
			ctx, bobActor, []string{"file_restricted_a"},
		); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil receiver error = %v, want ErrNilDB", err)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if err := access.AssertContentsNotInRestrictedKnowledgeBase(
			canceled, bobActor, []string{"file_restricted_a"},
		); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled context error = %v, want context.Canceled", err)
		}
	})
}

func TestDocumentContentAccessCheckerWithRealPG(t *testing.T) {
	resetDatabase(t)
	for _, userID := range []string{
		"alice", "admin", "bob", "carol", "dave", "outsider", "zoe",
	} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "zoe")

	insertWorkspaceMemberForTest(t, "ws_1", "alice", "owner", false)
	insertWorkspaceMemberForTest(t, "ws_1", "admin", "admin", false)
	insertWorkspaceMemberForTest(t, "ws_1", "bob", "member", false)
	insertWorkspaceMemberForTest(t, "ws_1", "carol", "member", false)
	insertWorkspaceMemberForTest(t, "ws_1", "dave", "member", false)
	insertWorkspaceMemberForTest(t, "ws_2", "zoe", "owner", false)

	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_restricted", UserID: "carol", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_open", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_restricted_bob", UserID: "bob", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_restricted", "use", "", "alice")
	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_restricted_bob", "use", "", "alice")
	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_restricted", "edit", "dave", "alice")

	insertFileFixture(t, "file_restricted", "alice", "ws_1")
	insertFileFixture(t, "file_open", "alice", "ws_1")
	insertKnowledgeBaseFileFixture(t, "ws_1", "kb_restricted", "file_restricted", "alice")
	insertKnowledgeBaseFileFixture(t, "ws_1", "kb_open", "file_open", "alice")

	insertDocument(t, documentFixture{
		ID: "docs_public", UserID: "alice", WorkspaceID: "ws_1",
		KnowledgeBaseID: "kb_open", FileID: "file_open",
		FileType: core.CustomDocumentFileType, Title: "Public", Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_private", UserID: "alice", WorkspaceID: "ws_1",
		KnowledgeBaseID: "kb_open", FileID: "file_open",
		FileType: core.CustomDocumentFileType, Title: "Private", Visibility: "private",
	})
	insertDocument(t, documentFixture{
		ID: "docs_restricted", UserID: "alice", WorkspaceID: "ws_1",
		KnowledgeBaseID: "kb_restricted", FileID: "file_open",
		FileType: core.CustomDocumentFileType, Title: "Restricted", Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_restricted_via_file", UserID: "alice", WorkspaceID: "ws_1",
		FileID: "file_restricted", FileType: core.CustomDocumentFileType,
		Title: "Restricted File", Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_restricted_open_and_file", UserID: "alice", WorkspaceID: "ws_1",
		KnowledgeBaseID: "kb_open", FileID: "file_restricted",
		FileType: core.CustomDocumentFileType, Title: "Open and Restricted File",
		Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_restricted_bob_kb", UserID: "alice", WorkspaceID: "ws_1",
		KnowledgeBaseID: "kb_restricted_bob", FileID: "file_open",
		FileType: core.CustomDocumentFileType, Title: "Bob KB", Visibility: "public",
	})

	ctx := testContext(t)
	checker := wiring.NewDocumentContentAccessChecker(testDB)
	readAll := []string{"document:read:all"}
	metaOf := func(id string) app.ResourceMeta {
		return loadResourceMetaForTest(t, "documents", id)
	}
	paramsFor := func(userID string, id string, grants []string) app.CanViewDocumentContentParams {
		return app.CanViewDocumentContentParams{
			GrantedPermissions: grants,
			Meta:               metaOf(id),
			ResourceID:         id,
			UserID:             userID,
			WorkspaceID:        "ws_1",
		}
	}

	t.Run("allowed and denied permission decisions", func(t *testing.T) {
		canView, err := checker.CanViewDocumentContent(
			ctx, paramsFor("bob", "docs_public", readAll),
		)
		requireNilError(t, err)
		if !canView {
			t.Fatal("member with document:read:all should view public document")
		}

		canView, err = checker.CanViewDocumentContent(
			ctx, paramsFor("bob", "docs_public", []string{}),
		)
		requireNilError(t, err)
		if canView {
			t.Fatal("empty granted permissions should deny")
		}

		canView, err = checker.CanViewDocumentContent(
			ctx, paramsFor("bob", "docs_public", []string{"document:update:all"}),
		)
		requireNilError(t, err)
		if canView {
			t.Fatal("document:update:all without document:read capability should deny")
		}

		canView, err = checker.CanViewDocumentContent(
			ctx, paramsFor(
				"bob", "docs_public", []string{"document:read:all", "document:update:all"},
			),
		)
		requireNilError(t, err)
		if !canView {
			t.Fatal("member with read and update capabilities should view public document")
		}

		canView, err = checker.CanViewDocumentContent(
			ctx, paramsFor("bob", "docs_private", readAll),
		)
		requireNilError(t, err)
		if canView {
			t.Fatal("non-creator should not view private document")
		}

		canView, err = checker.CanViewDocumentContent(
			ctx, paramsFor("alice", "docs_private", readAll),
		)
		requireNilError(t, err)
		if !canView {
			t.Fatal("creator should view own private document")
		}
	})

	t.Run("workspace mismatch and empty workspace deny", func(t *testing.T) {
		params := paramsFor("bob", "docs_public", readAll)
		params.WorkspaceID = "ws_2"
		canView, err := checker.CanViewDocumentContent(ctx, params)
		requireNilError(t, err)
		if canView {
			t.Fatal("cross-workspace meta should deny")
		}

		params = paramsFor("bob", "docs_public", readAll)
		params.WorkspaceID = ""
		canView, err = checker.CanViewDocumentContent(ctx, params)
		requireNilError(t, err)
		if canView {
			t.Fatal("empty workspace should deny")
		}
	})

	t.Run("restricted knowledge base content returns false", func(t *testing.T) {
		for _, docID := range []string{
			"docs_restricted", "docs_restricted_via_file", "docs_restricted_open_and_file",
		} {
			canView, err := checker.CanViewDocumentContent(
				ctx, paramsFor("bob", docID, readAll),
			)
			requireNilError(t, err)
			if canView {
				t.Fatalf("%s in restricted knowledge base should not be viewable", docID)
			}
		}
	})

	t.Run("creator collaborator and admin exempt restricted set", func(t *testing.T) {
		cases := []struct {
			userID string
			docID  string
		}{
			{userID: "carol", docID: "docs_restricted"},      // KB creator
			{userID: "dave", docID: "docs_restricted"},       // collaborator edit
			{userID: "admin", docID: "docs_restricted"},      // update:all role
			{userID: "bob", docID: "docs_restricted_bob_kb"}, // KB creator
		}
		for _, tc := range cases {
			canView, err := checker.CanViewDocumentContent(
				ctx, paramsFor(tc.userID, tc.docID, readAll),
			)
			requireNilError(t, err)
			if !canView {
				t.Fatalf("%s should view %s through restricted exemption", tc.userID, tc.docID)
			}
		}
	})

	t.Run("nil granted permissions resolves active membership and codes", func(t *testing.T) {
		canView, err := checker.CanViewDocumentContent(
			ctx, paramsFor("bob", "docs_public", nil),
		)
		requireNilError(t, err)
		if !canView {
			t.Fatal("active member bob with nil grants should resolve role codes and view")
		}

		canView, err = checker.CanViewDocumentContent(
			ctx, paramsFor("bob", "docs_restricted", nil),
		)
		requireNilError(t, err)
		if canView {
			t.Fatal("active member bob with nil grants should still be blocked by restricted KB")
		}

		canView, err = checker.CanViewDocumentContent(
			ctx, paramsFor("outsider", "docs_public", nil),
		)
		requireNilError(t, err)
		if canView {
			t.Fatal("non-member with nil grants should be denied")
		}
	})

	t.Run("nil guards cancellation and non permission error propagation", func(t *testing.T) {
		params := paramsFor("bob", "docs_public", readAll)
		if _, err := wiring.NewDocumentContentAccessChecker(nil).
			CanViewDocumentContent(ctx, params); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil db error = %v, want ErrNilDB", err)
		}
		var nilChecker *wiring.DocumentContentAccessChecker
		if _, err := nilChecker.CanViewDocumentContent(
			ctx, params,
		); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil receiver error = %v, want ErrNilDB", err)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := checker.CanViewDocumentContent(
			canceled, params,
		); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled context error = %v, want context.Canceled", err)
		}

		// A nil context is treated as context.Background().
		canView, err := checker.CanViewDocumentContent(nil, params)
		requireNilError(t, err)
		if !canView {
			t.Fatal("nil context should behave like background and allow")
		}

		closedDB, err := sql.Open("pgx", testDSN)
		requireNilError(t, err)
		requireNilError(t, closedDB.Close())
		closedChecker := wiring.NewDocumentContentAccessChecker(closedDB)
		canView, err = closedChecker.CanViewDocumentContent(ctx, params)
		if canView {
			t.Fatal("closed database should not report allowed")
		}
		if err == nil {
			t.Fatal("closed database restricted check error = nil, want propagated error")
		}
		if app.IsForbidden(err) {
			t.Fatalf("closed database error = %v, want non-permission error", err)
		}
		for _, secret := range []string{"postgres://", "SELECT", "FROM knowledge_base_files"} {
			if strings.Contains(err.Error(), secret) {
				t.Fatalf("propagated error leaked %q: %v", secret, err)
			}
		}
		if pw := os.Getenv("POSTGRES_PASSWORD"); pw != "" &&
			strings.Contains(err.Error(), pw) {
			t.Fatalf("propagated error leaked POSTGRES_PASSWORD: %v", err)
		}
	})
}
