package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestFileUploadStoreStateMachineScopeAndExpiry(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "alice")

	now := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	alice := store.NewFileUploadStore(testDB, store.FileUploadStoreOptions{
		UserID: "alice", Clock: clock,
	})
	bob := store.NewFileUploadStore(testDB, store.FileUploadStoreOptions{
		UserID: "bob", Clock: clock,
	})
	aliceWS1 := store.NewFileUploadStore(testDB, store.FileUploadStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"), Clock: clock,
	})
	aliceWS2 := store.NewFileUploadStore(testDB, store.FileUploadStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_2"), Clock: clock,
	})
	bobWS1 := store.NewFileUploadStore(testDB, store.FileUploadStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"), Clock: clock,
	})
	ctx := testContext(t)

	created, err := alice.Initiate(ctx, store.InitiateUploadInput{
		Pathname: "files/alice/report.pdf",
		Size:     1234,
	})
	if err != nil {
		t.Fatalf("Initiate personal: %v", err)
	}
	if created.ID == "" || created.Status != store.FileUploadStatusActive ||
		created.UserID != "alice" || created.WorkspaceID != "" ||
		created.Pathname != "files/alice/report.pdf" || created.Size != 1234 ||
		created.MultipartUploadID != "" || created.MultipartPartSize != nil ||
		created.FileID != "" || created.CompletedAt != nil {
		t.Fatalf("created upload = %+v", created)
	}
	if !created.ExpiresAt.Equal(now.Add(store.DefaultFileUploadSessionTTL)) ||
		!created.CreatedAt.Equal(now) || !created.UpdatedAt.Equal(now) {
		t.Fatalf("created timestamps = expires %v created %v updated %v",
			created.ExpiresAt, created.CreatedAt, created.UpdatedAt)
	}

	now = now.Add(10 * time.Minute)
	resumed, err := alice.Initiate(ctx, store.InitiateUploadInput{
		Pathname: "files/alice/report.pdf",
		Size:     1234,
	})
	if err != nil {
		t.Fatalf("idempotent Initiate: %v", err)
	}
	if resumed.ID != created.ID ||
		!resumed.ExpiresAt.Equal(now.Add(store.DefaultFileUploadSessionTTL)) ||
		!resumed.UpdatedAt.Equal(now) || !resumed.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("resumed upload = %+v, want same id %s with refreshed expiry", resumed, created.ID)
	}

	if _, err := alice.Initiate(ctx, store.InitiateUploadInput{
		Pathname: "files/alice/report.pdf", Size: 999,
	}); !errors.Is(err, store.ErrUploadConflict) {
		t.Fatalf("mismatched size Initiate error = %v, want ErrUploadConflict", err)
	}
	if _, err := alice.Initiate(ctx, store.InitiateUploadInput{
		Pathname: "files/alice/report.pdf", Size: 1234, MultipartPartSize: intPtr(1024),
	}); !errors.Is(err, store.ErrUploadConflict) {
		t.Fatalf("mismatched multipart Initiate error = %v, want ErrUploadConflict", err)
	}
	if _, err := bob.Initiate(ctx, store.InitiateUploadInput{
		Pathname: "files/alice/report.pdf", Size: 1234,
	}); !errors.Is(err, store.ErrUploadConflict) {
		t.Fatalf("cross-user pathname Initiate error = %v, want ErrUploadConflict", err)
	}

	attached, err := alice.AttachMultipartUpload(ctx, created.ID, "multipart-1")
	if err != nil || attached.MultipartUploadID != "multipart-1" {
		t.Fatalf("AttachMultipartUpload = (%+v, %v)", attached, err)
	}
	attachedAgain, err := alice.AttachMultipartUpload(ctx, created.ID, "multipart-1")
	if err != nil || attachedAgain.MultipartUploadID != "multipart-1" {
		t.Fatalf("idempotent AttachMultipartUpload = (%+v, %v)", attachedAgain, err)
	}
	if _, err := alice.AttachMultipartUpload(ctx, created.ID, "multipart-2"); !errors.Is(
		err, store.ErrUploadConflict,
	) {
		t.Fatalf("different multipart id error = %v, want ErrUploadConflict", err)
	}
	if _, err := bob.AttachMultipartUpload(ctx, created.ID, "multipart-1"); !errors.Is(
		err, store.ErrUploadNotFound,
	) {
		t.Fatalf("cross-user AttachMultipartUpload error = %v, want ErrUploadNotFound", err)
	}

	workspaceUpload, err := aliceWS1.Initiate(ctx, store.InitiateUploadInput{
		Pathname:          "files/ws/one.bin",
		Size:              10_000,
		MultipartPartSize: intPtr(4096),
	})
	if err != nil {
		t.Fatalf("Initiate workspace multipart: %v", err)
	}
	if workspaceUpload.WorkspaceID != "ws_1" ||
		workspaceUpload.MultipartPartSize == nil ||
		*workspaceUpload.MultipartPartSize != 4096 {
		t.Fatalf("workspace upload = %+v", workspaceUpload)
	}
	for name, scoped := range map[string]*store.FileUploadStore{
		"personal alice":  alice,
		"workspace ws_2":  aliceWS2,
		"other user ws_1": bobWS1,
	} {
		got, err := scoped.FindByID(ctx, workspaceUpload.ID)
		if err != nil || got != nil {
			t.Fatalf("%s FindByID = (%+v, %v), want hidden", name, got, err)
		}
		if got, err := scoped.FindLatestByPathname(ctx, workspaceUpload.Pathname); err != nil || got != nil {
			t.Fatalf("%s FindLatestByPathname = (%+v, %v), want hidden", name, got, err)
		}
	}
	if _, err := bobWS1.Initiate(ctx, store.InitiateUploadInput{
		Pathname: workspaceUpload.Pathname, Size: 10_000,
	}); !errors.Is(err, store.ErrUploadConflict) {
		t.Fatalf("other workspace user reservation conflict = %v", err)
	}

	if _, err := alice.MarkReleased(ctx, created.ID); !errors.Is(
		err, store.ErrUploadInvalidTransition,
	) {
		t.Fatalf("MarkReleased(active) error = %v, want ErrUploadInvalidTransition", err)
	}
	if _, err := alice.MarkExpired(ctx, created.ID); !errors.Is(
		err, store.ErrUploadInvalidTransition,
	) {
		t.Fatalf("MarkExpired(active) error = %v, want ErrUploadInvalidTransition", err)
	}

	cleaning, err := alice.Fail(ctx, created.ID)
	if err != nil || cleaning.Status != store.FileUploadStatusCleaning {
		t.Fatalf("Fail(active) = (%+v, %v)", cleaning, err)
	}
	cleaningAgain, err := alice.Abort(ctx, created.ID)
	if err != nil || cleaningAgain.Status != store.FileUploadStatusCleaning {
		t.Fatalf("Abort(cleaning) = (%+v, %v)", cleaningAgain, err)
	}
	released, err := alice.MarkReleased(ctx, created.ID)
	if err != nil || released.Status != store.FileUploadStatusReleased {
		t.Fatalf("MarkReleased(cleaning) = (%+v, %v)", released, err)
	}
	releasedAgain, err := alice.MarkReleased(ctx, created.ID)
	if err != nil || releasedAgain.Status != store.FileUploadStatusReleased {
		t.Fatalf("idempotent MarkReleased = (%+v, %v)", releasedAgain, err)
	}
	abortTerminal, err := alice.Abort(ctx, created.ID)
	if err != nil || abortTerminal.Status != store.FileUploadStatusReleased {
		t.Fatalf("Abort(released) = (%+v, %v)", abortTerminal, err)
	}

	settledUpload, err := alice.Initiate(ctx, store.InitiateUploadInput{
		Pathname: "files/alice/settled.pdf", Size: 64,
	})
	if err != nil {
		t.Fatalf("Initiate settled upload: %v", err)
	}
	settled, settledFile, err := alice.Complete(ctx, settledUpload.ID, store.CreateFileInput{
		FileType: "application/pdf",
		Name:     "settled.pdf",
	})
	if err != nil || settled == nil || settledFile == nil {
		t.Fatalf("Complete = (%+v, %+v, %v)", settled, settledFile, err)
	}
	if settled.Status != store.FileUploadStatusSettled ||
		settled.FileID != settledFile.ID ||
		settled.CompletedAt == nil || !settled.CompletedAt.Equal(now) {
		t.Fatalf("settled upload = %+v", settled)
	}
	if _, err := alice.Fail(ctx, settledUpload.ID); !errors.Is(
		err, store.ErrUploadInvalidTransition,
	) {
		t.Fatalf("Fail(settled) error = %v, want ErrUploadInvalidTransition", err)
	}
	if _, err := alice.Abort(ctx, settledUpload.ID); !errors.Is(
		err, store.ErrUploadInvalidTransition,
	) {
		t.Fatalf("Abort(settled) error = %v, want ErrUploadInvalidTransition", err)
	}

	// Expiry is enforced on resume, attachment, touch and completion.
	expiring, err := aliceWS1.Initiate(ctx, store.InitiateUploadInput{
		Pathname: "files/ws/expiring.bin", Size: 128,
	})
	if err != nil {
		t.Fatalf("Initiate expiring upload: %v", err)
	}
	now = expiring.ExpiresAt.Add(time.Second)
	if _, err := aliceWS1.TouchActive(ctx, expiring.ID); !errors.Is(
		err, store.ErrUploadExpired,
	) {
		t.Fatalf("TouchActive(expired) error = %v, want ErrUploadExpired", err)
	}
	if _, err := aliceWS1.AttachMultipartUpload(ctx, expiring.ID, "late"); !errors.Is(
		err, store.ErrUploadExpired,
	) {
		t.Fatalf("AttachMultipartUpload(expired) error = %v, want ErrUploadExpired", err)
	}
	if _, _, err := aliceWS1.Complete(ctx, expiring.ID, store.CreateFileInput{
		FileType: "application/octet-stream", Name: "expiring.bin",
	}); !errors.Is(err, store.ErrUploadExpired) {
		t.Fatalf("Complete(expired) error = %v, want ErrUploadExpired", err)
	}
	if _, err := aliceWS1.Initiate(ctx, store.InitiateUploadInput{
		Pathname: expiring.Pathname, Size: 128,
	}); !errors.Is(err, store.ErrUploadExpired) {
		t.Fatalf("Initiate(expired pathname) error = %v, want ErrUploadExpired", err)
	}

	// ClaimExpired is scoped and moves expired active rows to cleaning.
	claimed, err := aliceWS1.ClaimExpired(ctx, 10)
	if err != nil {
		t.Fatalf("ClaimExpired: %v", err)
	}
	claimedIDs := make(map[string]store.FileUploadStatus, len(claimed))
	for _, item := range claimed {
		claimedIDs[item.ID] = item.Status
	}
	if len(claimed) != 2 ||
		claimedIDs[expiring.ID] != store.FileUploadStatusCleaning ||
		claimedIDs[workspaceUpload.ID] != store.FileUploadStatusCleaning {
		t.Fatalf("claimed expired = %+v", claimed)
	}
	expired, err := aliceWS1.MarkExpired(ctx, expiring.ID)
	if err != nil || expired.Status != store.FileUploadStatusExpired {
		t.Fatalf("MarkExpired = (%+v, %v)", expired, err)
	}
	if again, err := aliceWS1.MarkExpired(ctx, expiring.ID); err != nil ||
		again.Status != store.FileUploadStatusExpired {
		t.Fatalf("idempotent MarkExpired = (%+v, %v)", again, err)
	}

	// Scoped list filters, prefix matching and pagination.
	list, err := aliceWS1.List(ctx, store.FileUploadListParams{})
	if err != nil {
		t.Fatalf("List workspace: %v", err)
	}
	if list.Total != 2 || len(list.Items) != 2 {
		t.Fatalf("workspace list = %+v", list)
	}
	filtered, err := aliceWS1.List(ctx, store.FileUploadListParams{
		Statuses:       []store.FileUploadStatus{store.FileUploadStatusExpired},
		PathnamePrefix: "files/ws/expiring",
	})
	if err != nil || filtered.Total != 1 || len(filtered.Items) != 1 ||
		filtered.Items[0].ID != expiring.ID {
		t.Fatalf("filtered list = (%+v, %v)", filtered, err)
	}
	if _, err := aliceWS1.List(ctx, store.FileUploadListParams{
		Statuses: []store.FileUploadStatus{"unknown"},
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid status List error = %v, want ErrInvalidInput", err)
	}
	zero := 0
	page, err := aliceWS1.List(ctx, store.FileUploadListParams{
		Limit: &zero, Offset: 1,
	})
	if err != nil || page.Total != 2 || len(page.Items) != 0 {
		t.Fatalf("zero-limit page = (%+v, %v)", page, err)
	}

	now = now.Add(store.DefaultFileUploadTerminalRetention + time.Hour)
	deleted, err := aliceWS1.DeleteTerminal(ctx, 10)
	if err != nil || deleted != 1 {
		t.Fatalf("DeleteTerminal = (%d, %v), want 1", deleted, err)
	}
	remaining, err := aliceWS1.List(ctx, store.FileUploadListParams{})
	if err != nil || remaining.Total != 1 ||
		remaining.Items[0].ID != workspaceUpload.ID ||
		remaining.Items[0].Status != store.FileUploadStatusCleaning {
		t.Fatalf("remaining after DeleteTerminal = (%+v, %v)", remaining, err)
	}
}

func TestFileUploadStoreCompleteCreatesFileAndRollsBack(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	insertKnowledgeBase(t, "kb_1", "alice", ptr("ws_1"))
	insertGlobalFile(t, "hash-1", "alice")

	now := time.Date(2026, 6, 2, 11, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	uploads := store.NewFileUploadStore(testDB, store.FileUploadStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"), Clock: clock,
	})
	ctx := testContext(t)

	upload, err := uploads.Initiate(ctx, store.InitiateUploadInput{
		Pathname: "files/ws/report.pdf",
		Size:     2048,
	})
	if err != nil {
		t.Fatalf("Initiate: %v", err)
	}
	hash := "hash-1"
	source := "upload"
	clientID := "client-1"
	input := store.CreateFileInput{
		FileType:        "application/pdf",
		Name:            "Report.pdf",
		FileHash:        &hash,
		Source:          &source,
		ClientID:        &clientID,
		Metadata:        map[string]any{"mimeType": "application/pdf"},
		KnowledgeBaseID: ptr("kb_1"),
	}
	settled, file, err := uploads.Complete(ctx, upload.ID, input)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if settled == nil || file == nil {
		t.Fatalf("Complete returned (%+v, %+v)", settled, file)
	}
	if settled.Status != store.FileUploadStatusSettled ||
		settled.FileID != file.ID ||
		settled.CompletedAt == nil || !settled.CompletedAt.Equal(now) ||
		!settled.UpdatedAt.Equal(now) {
		t.Fatalf("settled upload = %+v", settled)
	}
	if file.UserID != "alice" || file.WorkspaceID != "ws_1" ||
		file.FileType != "application/pdf" || file.Name != "Report.pdf" ||
		file.Size != 2048 || file.URL != "files/ws/report.pdf" ||
		file.FileHash != hash || file.Source != source || file.ClientID != clientID ||
		file.Metadata["mimeType"] != "application/pdf" {
		t.Fatalf("created file = %+v", file)
	}
	if got := countRows(t, "files", "id = $1", file.ID); got != 1 {
		t.Fatalf("files row count = %d, want 1", got)
	}
	if got := countRows(t, "knowledge_base_files",
		"knowledge_base_id = 'kb_1' AND file_id = $1", file.ID); got != 1 {
		t.Fatalf("knowledge_base_files link count = %d, want 1", got)
	}

	// Replaying Complete returns the settled file and never inserts a duplicate.
	replayedUpload, replayedFile, err := uploads.Complete(ctx, upload.ID, input)
	if err != nil {
		t.Fatalf("replay Complete: %v", err)
	}
	if replayedUpload.ID != settled.ID || replayedFile.ID != file.ID ||
		replayedUpload.Status != store.FileUploadStatusSettled {
		t.Fatalf("replayed Complete = (%+v, %+v)", replayedUpload, replayedFile)
	}
	if _, _, err := uploads.Complete(ctx, upload.ID, store.CreateFileInput{
		FileType:        "application/pdf",
		Name:            "Different.pdf",
		FileHash:        &hash,
		Source:          &source,
		ClientID:        &clientID,
		Metadata:        map[string]any{"mimeType": "application/pdf"},
		KnowledgeBaseID: ptr("kb_1"),
	}); !errors.Is(err, store.ErrUploadConflict) {
		t.Fatalf("conflicting Complete replay error = %v, want ErrUploadConflict", err)
	}
	if got := countRows(t, "files", "url = $1", "files/ws/report.pdf"); got != 1 {
		t.Fatalf("file rows after replay = %d, want 1", got)
	}
	if got := countRows(t, "knowledge_base_files", "file_id = $1", file.ID); got != 1 {
		t.Fatalf("KB link rows after replay = %d, want 1", got)
	}

	// A missing knowledge base fails after the files insert and rolls back both
	// the file row and the upload transition.
	rollbackUpload, err := uploads.Initiate(ctx, store.InitiateUploadInput{
		Pathname: "files/ws/rollback.pdf",
		Size:     512,
	})
	if err != nil {
		t.Fatalf("Initiate rollback upload: %v", err)
	}
	_, _, err = uploads.Complete(ctx, rollbackUpload.ID, store.CreateFileInput{
		FileType:        "application/pdf",
		Name:            "rollback.pdf",
		KnowledgeBaseID: ptr("missing_kb"),
	})
	if !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("Complete missing KB error = %v, want ErrReferenceViolation", err)
	}
	after, err := uploads.FindByID(ctx, rollbackUpload.ID)
	if err != nil {
		t.Fatalf("FindByID after rollback: %v", err)
	}
	if after == nil || after.Status != store.FileUploadStatusActive ||
		after.FileID != "" || after.CompletedAt != nil {
		t.Fatalf("upload after rollback = %+v", after)
	}
	if got := countRows(t, "files", "url = $1", "files/ws/rollback.pdf"); got != 0 {
		t.Fatalf("rolled-back file rows = %d, want 0", got)
	}
	if got := countRows(t, "knowledge_base_files", "file_id IN (SELECT id FROM files WHERE url = $1)",
		"files/ws/rollback.pdf"); got != 0 {
		t.Fatalf("rolled-back KB links = %d, want 0", got)
	}

	// The same reservation can still settle once the metadata is valid.
	retriedUpload, retriedFile, err := uploads.Complete(ctx, rollbackUpload.ID, store.CreateFileInput{
		FileType: "application/pdf",
		Name:     "rollback.pdf",
	})
	if err != nil || retriedFile == nil {
		t.Fatalf("Complete retry = (%+v, %+v, %v)", retriedUpload, retriedFile, err)
	}
	if retriedUpload.Status != store.FileUploadStatusSettled ||
		retriedUpload.FileID != retriedFile.ID {
		t.Fatalf("retried upload = %+v", retriedUpload)
	}
}

func TestFileUploadStoreValidationAndNilDB(t *testing.T) {
	ctx := testContext(t)
	nilDB := store.NewFileUploadStore(nil, store.FileUploadStoreOptions{UserID: "alice"})
	if _, err := nilDB.Initiate(ctx, store.InitiateUploadInput{Pathname: "files/a", Size: 1}); !errors.Is(
		err, store.ErrNilDB,
	) {
		t.Fatalf("nil db Initiate error = %v, want ErrNilDB", err)
	}
	missingUser := store.NewFileUploadStore(testDB, store.FileUploadStoreOptions{})
	if _, err := missingUser.Initiate(ctx, store.InitiateUploadInput{Pathname: "files/a", Size: 1}); !errors.Is(
		err, store.ErrInvalidInput,
	) {
		t.Fatalf("missing user Initiate error = %v, want ErrInvalidInput", err)
	}
	valid := store.NewFileUploadStore(testDB, store.FileUploadStoreOptions{UserID: "alice"})
	for _, tc := range []struct {
		name  string
		input store.InitiateUploadInput
	}{
		{name: "blank pathname", input: store.InitiateUploadInput{Size: 1}},
		{name: "negative size", input: store.InitiateUploadInput{Pathname: "files/x", Size: -1}},
		{
			name: "zero multipart size",
			input: store.InitiateUploadInput{
				Pathname: "files/x", Size: 0, MultipartPartSize: intPtr(1),
			},
		},
		{
			name: "too many parts",
			input: store.InitiateUploadInput{
				Pathname: "files/x", Size: 100_001, MultipartPartSize: intPtr(1),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := valid.Initiate(ctx, tc.input); !errors.Is(err, store.ErrInvalidInput) {
				t.Fatalf("Initiate error = %v, want ErrInvalidInput", err)
			}
		})
	}
	if got, err := valid.FindByID(ctx, strings.Repeat(" ", 3)); err != nil || got != nil {
		t.Fatalf("blank FindByID = (%+v, %v), want nil", got, err)
	}
}
