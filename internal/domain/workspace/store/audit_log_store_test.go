package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	workspacedomain "github.com/hardy-one/lobehub-native/internal/domain/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func auditLogStore(workspaceID, userID string, at time.Time) *store.AuditLogStore {
	return store.NewAuditLogStore(testDB, store.AuditLogStoreOptions{
		UserID:      userID,
		WorkspaceID: &workspaceID,
		Clock:       fixedClock(at),
	})
}

func mustAppendAuditLog(
	t *testing.T,
	workspaceID string,
	userID string,
	at time.Time,
	input store.AuditLogAppendInput,
) *store.AuditLogRecord {
	t.Helper()
	record, err := auditLogStore(workspaceID, userID, at).Append(context.Background(), input)
	if err != nil {
		t.Fatalf("append audit log: %v", err)
	}
	return record
}

func auditLogIDs(page *store.AuditLogPage) []string {
	ids := make([]string, len(page.Items))
	for index, item := range page.Items {
		ids[index] = item.ID
	}
	return ids
}

func TestAuditLogStoreAppendMetadataAndErrors(t *testing.T) {
	resetWorkspaceTables(t)
	const (
		workspaceID = "ws_audit_append"
		ownerID     = "audit_owner"
	)
	mustInsertUser(t, ownerID)
	at := time.Date(2026, 4, 5, 6, 7, 8, 123456789, time.UTC)
	seedWorkspace(t, workspaceID, ownerID, "Audit Append", "audit-append", at)

	resourceType := "api_key"
	resourceID := "key_1"
	ipAddress := "203.0.113.9"
	sensitiveKey := "pass" + "word"
	record := mustAppendAuditLog(t, workspaceID, ownerID, at, store.AuditLogAppendInput{
		ID:           "aud_append_1",
		Action:       "api_key.created",
		ResourceType: &resourceType,
		ResourceID:   &resourceID,
		IPAddress:    &ipAddress,
		Metadata: map[string]any{
			"safe":          "visible",
			"token":         "top-secret-token",
			"authorization": "Bearer abc.def",
			"apiKey":        "sk-live-secret",
			sensitiveKey:    "plain-password",
			"nested": map[string]any{
				"memberId": "member_1",
				"secret":   "nested-secret",
				"items": []any{
					map[string]any{"cookie": "session=secret", "keep": true},
				},
			},
		},
	})

	if record.ID != "aud_append_1" || record.WorkspaceID != workspaceID ||
		record.UserID == nil || *record.UserID != ownerID ||
		record.Action != "api_key.created" ||
		record.ResourceType == nil || *record.ResourceType != resourceType ||
		record.ResourceID == nil || *record.ResourceID != resourceID ||
		record.IPAddress == nil || *record.IPAddress != ipAddress {
		t.Fatalf("appended record = %+v", record)
	}
	if !record.CreatedAt.Equal(at.Truncate(time.Microsecond)) {
		t.Fatalf("created_at = %v, want %v", record.CreatedAt, at.Truncate(time.Microsecond))
	}
	if record.Metadata["safe"] != "visible" {
		t.Fatalf("safe metadata = %#v", record.Metadata)
	}
	assertAuditMetadataSafe(t, record.Metadata)

	var rawMetadata string
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT metadata::text FROM workspace_audit_logs WHERE id = $1`, record.ID,
	).Scan(&rawMetadata); err != nil {
		t.Fatalf("query raw audit metadata: %v", err)
	}
	for _, forbidden := range []string{
		"top-secret-token", "Bearer abc.def", "sk-live-secret", "plain-password",
		"nested-secret", "session=secret", `"token"`, `"authorization"`, `"apiKey"`,
		`"` + sensitiveKey + `"`, `"secret"`, `"cookie"`,
	} {
		if strings.Contains(rawMetadata, forbidden) {
			t.Fatalf("raw metadata leaked %q: %s", forbidden, rawMetadata)
		}
	}

	// Reads defensively sanitize rows written before this store existed.
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO workspace_audit_logs (
			id, workspace_id, user_id, action, resource_type, resource_id,
			metadata, created_at
		) VALUES (
			'aud_legacy', $1, $2, 'workspace.updated', 'workspace', $1,
			'{"safe":"legacy","token":"legacy-token","authorization":"Bearer legacy"}'::jsonb, $3
		)`, workspaceID, ownerID, at.Add(time.Minute)); err != nil {
		t.Fatalf("insert legacy audit row: %v", err)
	}
	legacy, err := auditLogStore(workspaceID, ownerID, at).Get(context.Background(), "aud_legacy")
	if err != nil || legacy == nil {
		t.Fatalf("get legacy audit row = %+v err=%v", legacy, err)
	}
	if legacy.Metadata["safe"] != "legacy" {
		t.Fatalf("legacy safe metadata = %#v", legacy.Metadata)
	}
	assertAuditMetadataSafe(t, legacy.Metadata)

	generated := mustAppendAuditLog(t, workspaceID, ownerID, at.Add(2*time.Minute),
		store.AuditLogAppendInput{Action: "workspace.updated"})
	if len(generated.ID) != 16 {
		t.Fatalf("generated audit id = %q (len %d), want 16", generated.ID, len(generated.ID))
	}

	// The cross-domain port binds the same actor/workspace and sanitizes too.
	var writer workspacedomain.AuditLogWriter = auditLogStore(workspaceID, ownerID, at.Add(3*time.Minute))
	portID, err := writer.AppendAuditLog(context.Background(), workspacedomain.AuditLogAppend{
		Action:   "member.invited",
		Metadata: map[string]any{"token": "port-secret", "invitationId": "inv_1"},
	})
	if err != nil || len(portID) != 16 {
		t.Fatalf("writer.AppendAuditLog = %q err=%v", portID, err)
	}

	// Validation, duplicate-id and missing-scope mappings.
	if _, err := auditLogStore(workspaceID, ownerID, at).Append(
		context.Background(), store.AuditLogAppendInput{Action: "   "},
	); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank action err = %v, want ErrInvalidInput", err)
	}
	cyclic := map[string]any{}
	cyclic["self"] = cyclic
	if _, err := auditLogStore(workspaceID, ownerID, at).Append(
		context.Background(),
		store.AuditLogAppendInput{Action: "workspace.updated", Metadata: cyclic},
	); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("cyclic metadata err = %v, want ErrInvalidInput", err)
	}
	if _, err := auditLogStore(workspaceID, ownerID, at).Append(
		context.Background(),
		store.AuditLogAppendInput{ID: record.ID, Action: "workspace.updated"},
	); !errors.Is(err, store.ErrAuditLogConflict) {
		t.Fatalf("duplicate audit id err = %v, want ErrAuditLogConflict", err)
	}
	unscoped := store.NewAuditLogStore(testDB, store.AuditLogStoreOptions{UserID: ownerID})
	if _, err := unscoped.Append(context.Background(),
		store.AuditLogAppendInput{Action: "workspace.updated"}); !errors.Is(err, store.ErrWorkspaceScopeRequired) {
		t.Fatalf("unscoped append err = %v, want ErrWorkspaceScopeRequired", err)
	}
	if _, err := unscoped.List(context.Background(), store.AuditLogFilter{}); !errors.Is(err, store.ErrWorkspaceScopeRequired) {
		t.Fatalf("unscoped list err = %v, want ErrWorkspaceScopeRequired", err)
	}
	if _, err := unscoped.Get(context.Background(), record.ID); !errors.Is(err, store.ErrWorkspaceScopeRequired) {
		t.Fatalf("unscoped get err = %v, want ErrWorkspaceScopeRequired", err)
	}
	workspaceIDCopy := workspaceID
	if _, err := store.NewAuditLogStore(nil, store.AuditLogStoreOptions{
		UserID:      ownerID,
		WorkspaceID: &workspaceIDCopy,
	}).Append(context.Background(), store.AuditLogAppendInput{Action: "workspace.updated"}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db err = %v, want ErrNilDB", err)
	}
}

func TestAuditLogStoreListFiltersPaginationAndPermissions(t *testing.T) {
	resetWorkspaceTables(t)
	const (
		workspace1 = "ws_audit_list_1"
		workspace2 = "ws_audit_list_2"
		owner1     = "audit_list_owner_1"
		admin1     = "audit_list_admin_1"
		member1    = "audit_list_member_1"
		viewer1    = "audit_list_viewer_1"
		owner2     = "audit_list_owner_2"
		outsider   = "audit_list_outsider"
	)
	for _, userID := range []string{owner1, admin1, member1, viewer1, owner2, outsider} {
		mustInsertUser(t, userID)
	}
	base := time.Date(2026, 5, 6, 7, 0, 0, 0, time.UTC)
	seedWorkspace(t, workspace1, owner1, "Audit List 1", "audit-list-1", base)
	seedMember(t, workspace1, admin1, "admin", base)
	seedMember(t, workspace1, member1, "member", base)
	seedMember(t, workspace1, viewer1, "viewer", base)
	seedWorkspace(t, workspace2, owner2, "Audit List 2", "audit-list-2", base)

	type auditSeed struct {
		id           string
		userID       string
		at           time.Time
		action       string
		resourceType string
		resourceID   string
		ipAddress    string
	}
	seeds := []auditSeed{
		{"log_1", owner1, base, "workspace.created", "workspace", workspace1, "10.0.0.1"},
		{"log_2", admin1, base.Add(time.Minute), "member.invited", "invitation", "inv_1", "10.0.0.2"},
		{"log_3", admin1, base.Add(2 * time.Minute), "member.role_updated", "member", "member_1", "10.0.0.3"},
		{"log_4", owner1, base.Add(3 * time.Minute), "api_key.created", "api_key", "key_1", "10.0.0.4"},
		{"log_5", member1, base.Add(4 * time.Minute), "webhook.updated", "webhook", "hook_1", "10.0.0.5"},
		{"log_6", owner1, base.Add(5 * time.Minute), "workspace.updated", "workspace", workspace1, "10.0.0.6"},
	}
	for _, seed := range seeds {
		resourceType := seed.resourceType
		resourceID := seed.resourceID
		ipAddress := seed.ipAddress
		mustAppendAuditLog(t, workspace1, seed.userID, seed.at, store.AuditLogAppendInput{
			ID:           seed.id,
			Action:       seed.action,
			ResourceType: &resourceType,
			ResourceID:   &resourceID,
			IPAddress:    &ipAddress,
			Metadata:     map[string]any{"safe": seed.id},
		})
	}
	mustAppendAuditLog(t, workspace2, owner2, base, store.AuditLogAppendInput{
		ID:     "other_workspace_log",
		Action: "workspace.created",
	})

	owner := auditLogStore(workspace1, owner1, base)
	admin := auditLogStore(workspace1, admin1, base)
	ctx := context.Background()

	all, err := owner.List(ctx, store.AuditLogFilter{})
	if err != nil || len(all.Items) != 6 || all.NextCursor != nil {
		t.Fatalf("unfiltered list = %+v err=%v", all, err)
	}
	if got, want := auditLogIDs(all), []string{"log_6", "log_5", "log_4", "log_3", "log_2", "log_1"}; !slices.Equal(got, want) {
		t.Fatalf("unfiltered order = %v, want %v", got, want)
	}
	if _, err := admin.List(ctx, store.AuditLogFilter{}); err != nil {
		t.Fatalf("admin list: %v", err)
	}

	start := base.Add(time.Minute)
	end := base.Add(3 * time.Minute)
	timePage, err := owner.List(ctx, store.AuditLogFilter{StartTime: &start, EndTime: &end})
	if err != nil || !slices.Equal(auditLogIDs(timePage), []string{"log_4", "log_3", "log_2"}) {
		t.Fatalf("time filter page = %v err=%v", auditLogIDs(timePage), err)
	}
	userPage, err := owner.List(ctx, store.AuditLogFilter{UserIDs: []string{" ", admin1, member1, admin1}})
	if err != nil || !slices.Equal(auditLogIDs(userPage), []string{"log_5", "log_3", "log_2"}) {
		t.Fatalf("actor filter page = %v err=%v", auditLogIDs(userPage), err)
	}
	resourceTypePage, err := owner.List(ctx, store.AuditLogFilter{ResourceType: "api_key"})
	if err != nil || !slices.Equal(auditLogIDs(resourceTypePage), []string{"log_4"}) {
		t.Fatalf("resource type filter page = %v err=%v", auditLogIDs(resourceTypePage), err)
	}
	resourceIDPage, err := owner.List(ctx, store.AuditLogFilter{ResourceID: "inv_1"})
	if err != nil || !slices.Equal(auditLogIDs(resourceIDPage), []string{"log_2"}) {
		t.Fatalf("resource id filter page = %v err=%v", auditLogIDs(resourceIDPage), err)
	}
	actionPage, err := owner.List(ctx, store.AuditLogFilter{Action: "member.invited"})
	if err != nil || !slices.Equal(auditLogIDs(actionPage), []string{"log_2"}) {
		t.Fatalf("action filter page = %v err=%v", auditLogIDs(actionPage), err)
	}
	queryPage, err := owner.List(ctx, store.AuditLogFilter{Query: "webhook"})
	if err != nil || !slices.Equal(auditLogIDs(queryPage), []string{"log_5"}) {
		t.Fatalf("keyword filter page = %v err=%v", auditLogIDs(queryPage), err)
	}
	combinedPage, err := owner.List(ctx, store.AuditLogFilter{
		StartTime:    &start,
		EndTime:      &start,
		UserIDs:      []string{admin1},
		ResourceType: "invitation",
		ResourceID:   "inv_1",
		Action:       "member.invited",
	})
	if err != nil || !slices.Equal(auditLogIDs(combinedPage), []string{"log_2"}) {
		t.Fatalf("combined filter page = %v err=%v", auditLogIDs(combinedPage), err)
	}
	emptyPage, err := owner.List(ctx, store.AuditLogFilter{Action: "does.not.exist"})
	if err != nil || emptyPage == nil || len(emptyPage.Items) != 0 || emptyPage.NextCursor != nil {
		t.Fatalf("empty filter page = %+v err=%v", emptyPage, err)
	}

	page1, err := owner.List(ctx, store.AuditLogFilter{Limit: 2})
	if err != nil || !slices.Equal(auditLogIDs(page1), []string{"log_6", "log_5"}) ||
		page1.NextCursor == nil {
		t.Fatalf("page 1 = %+v err=%v", page1, err)
	}
	page2, err := owner.List(ctx, store.AuditLogFilter{Limit: 2, Cursor: *page1.NextCursor})
	if err != nil || !slices.Equal(auditLogIDs(page2), []string{"log_4", "log_3"}) ||
		page2.NextCursor == nil {
		t.Fatalf("page 2 = %+v err=%v", page2, err)
	}
	page3, err := owner.List(ctx, store.AuditLogFilter{Limit: 2, Cursor: *page2.NextCursor})
	if err != nil || !slices.Equal(auditLogIDs(page3), []string{"log_2", "log_1"}) ||
		page3.NextCursor != nil {
		t.Fatalf("page 3 = %+v err=%v", page3, err)
	}
	defaultLimit, err := owner.List(ctx, store.AuditLogFilter{Limit: 0})
	if err != nil || len(defaultLimit.Items) != 6 {
		t.Fatalf("default limit page = %+v err=%v", defaultLimit, err)
	}
	afterEmptyStart := base.Add(6 * time.Minute)
	afterEmpty, err := owner.List(ctx, store.AuditLogFilter{
		Cursor:    *page1.NextCursor,
		StartTime: &afterEmptyStart,
		Limit:     2,
	})
	if err != nil || afterEmpty == nil || len(afterEmpty.Items) != 0 {
		t.Fatalf("page beyond cursor = %+v err=%v", afterEmpty, err)
	}

	invalidFilters := []store.AuditLogFilter{
		{Limit: -1},
		{Limit: 201},
		{StartTime: &end, EndTime: &start},
		{Cursor: "not-a-valid-cursor"},
	}
	for index := range invalidFilters {
		if _, err := owner.List(ctx, invalidFilters[index]); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("invalid filter %d err = %v, want ErrInvalidInput", index, err)
		}
	}

	// Owner/admin reads; member/viewer/unrelated users are denied.
	for _, manager := range []*store.AuditLogStore{owner, admin} {
		if record, err := manager.Get(ctx, "log_1"); err != nil || record == nil || record.ID != "log_1" {
			t.Fatalf("manager get = %+v err=%v", record, err)
		}
	}
	for _, deniedUser := range []string{member1, viewer1, outsider} {
		denied := auditLogStore(workspace1, deniedUser, base)
		if _, err := denied.List(ctx, store.AuditLogFilter{}); !errors.Is(err, store.ErrPermissionDenied) {
			t.Fatalf("%s list err = %v, want ErrPermissionDenied", deniedUser, err)
		}
		if _, err := denied.Get(ctx, "log_1"); !errors.Is(err, store.ErrPermissionDenied) {
			t.Fatalf("%s get err = %v, want ErrPermissionDenied", deniedUser, err)
		}
	}
	if missing, err := owner.Get(ctx, "missing"); err != nil || missing != nil {
		t.Fatalf("missing get = %+v err=%v", missing, err)
	}

	// Workspace scope is fixed by the store: records from another workspace
	// are never listed or returned by id.
	ownerTwo := auditLogStore(workspace2, owner2, base)
	otherList, err := ownerTwo.List(ctx, store.AuditLogFilter{})
	if err != nil || !slices.Equal(auditLogIDs(otherList), []string{"other_workspace_log"}) {
		t.Fatalf("workspace 2 list = %v err=%v", auditLogIDs(otherList), err)
	}
	if cross, err := ownerTwo.Get(ctx, "log_1"); err != nil || cross != nil {
		t.Fatalf("cross-workspace get = %+v err=%v", cross, err)
	}
	if cross, err := owner.Get(ctx, "other_workspace_log"); err != nil || cross != nil {
		t.Fatalf("reverse cross-workspace get = %+v err=%v", cross, err)
	}
}

func TestAuditLogStoreSchemaImmutabilityAndCascade(t *testing.T) {
	resetWorkspaceTables(t)
	const (
		workspaceID = "ws_audit_immutable"
		ownerID     = "audit_immutable_owner"
	)
	mustInsertUser(t, ownerID)
	at := time.Date(2026, 6, 7, 8, 9, 10, 0, time.UTC)
	seedWorkspace(t, workspaceID, ownerID, "Audit Immutable", "audit-immutable", at)
	record := mustAppendAuditLog(t, workspaceID, ownerID, at, store.AuditLogAppendInput{
		ID:       "immutable_log",
		Action:   "workspace.created",
		Metadata: map[string]any{"safe": true},
	})

	rows, err := testDB.QueryContext(context.Background(), `
		SELECT column_name
		FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'workspace_audit_logs'
		ORDER BY ordinal_position`)
	if err != nil {
		t.Fatalf("query audit columns: %v", err)
	}
	defer rows.Close()
	var columns []string
	for rows.Next() {
		var column string
		if err := rows.Scan(&column); err != nil {
			t.Fatalf("scan audit column: %v", err)
		}
		columns = append(columns, column)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate audit columns: %v", err)
	}
	wantColumns := []string{
		"id", "workspace_id", "user_id", "action", "resource_type",
		"resource_id", "metadata", "ip_address", "created_at",
	}
	if !slices.Equal(columns, wantColumns) {
		t.Fatalf("workspace_audit_logs columns = %v, want %v", columns, wantColumns)
	}

	var triggerCount int
	if err := testDB.QueryRowContext(context.Background(), `
		SELECT count(*)
		FROM pg_trigger t
		INNER JOIN pg_class c ON c.oid = t.tgrelid
		WHERE c.relname = 'workspace_audit_logs'
			AND t.tgname = 'workspace_audit_logs_append_only'
			AND NOT t.tgisinternal`).Scan(&triggerCount); err != nil {
		t.Fatalf("query append-only trigger: %v", err)
	}
	if triggerCount != 1 {
		t.Fatalf("append-only trigger count = %d, want 1", triggerCount)
	}

	storeType := reflect.TypeOf(&store.AuditLogStore{})
	for index := 0; index < storeType.NumMethod(); index++ {
		name := strings.ToLower(storeType.Method(index).Name)
		if strings.Contains(name, "update") || strings.Contains(name, "delete") {
			t.Fatalf("AuditLogStore exposes mutation method %q", storeType.Method(index).Name)
		}
	}

	_, updateErr := testDB.ExecContext(context.Background(),
		`UPDATE workspace_audit_logs SET action = 'tampered' WHERE id = $1`, record.ID)
	if updateErr == nil {
		t.Fatal("direct UPDATE unexpectedly succeeded")
	}
	var pgErr *pgconn.PgError
	if !errors.As(updateErr, &pgErr) || pgErr.Code != "55000" {
		t.Fatalf("direct UPDATE err = %v, want SQLSTATE 55000", updateErr)
	}
	_, deleteErr := testDB.ExecContext(context.Background(),
		`DELETE FROM workspace_audit_logs WHERE id = $1`, record.ID)
	if deleteErr == nil {
		t.Fatal("direct DELETE unexpectedly succeeded")
	}
	pgErr = nil
	if !errors.As(deleteErr, &pgErr) || pgErr.Code != "55000" {
		t.Fatalf("direct DELETE err = %v, want SQLSTATE 55000", deleteErr)
	}

	var action string
	var metadataJSON string
	if err := testDB.QueryRowContext(context.Background(), `
		SELECT action, metadata::text
		FROM workspace_audit_logs
		WHERE id = $1`, record.ID).Scan(&action, &metadataJSON); err != nil {
		t.Fatalf("read record after blocked mutations: %v", err)
	}
	if action != "workspace.created" || metadataJSON != `{"safe": true}` {
		t.Fatalf("record changed after blocked mutations: action=%q metadata=%s", action, metadataJSON)
	}
	if got := countRows(t, "workspace_audit_logs", "workspace_id = $1", workspaceID); got != 1 {
		t.Fatalf("audit row count after blocked mutations = %d, want 1", got)
	}

	// The baseline workspaces ON DELETE CASCADE remains the only physical
	// deletion path and removes the workspace's audit history with it.
	if _, err := testDB.ExecContext(context.Background(),
		`DELETE FROM workspaces WHERE id = $1`, workspaceID); err != nil {
		t.Fatalf("cascade workspace deletion: %v", err)
	}
	if got := countRows(t, "workspace_audit_logs", "workspace_id = $1", workspaceID); got != 0 {
		t.Fatalf("audit row count after workspace cascade = %d, want 0", got)
	}
}

func assertAuditMetadataSafe(t *testing.T, metadata map[string]any) {
	t.Helper()
	encoded, err := json.Marshal(metadata)
	if err != nil {
		t.Fatalf("marshal inspected metadata: %v", err)
	}
	text := string(encoded)
	for _, forbidden := range []string{
		`"token"`, `"secret"`, `"authorization"`, `"apiKey"`, `"cookie"`,
		`"` + "pass" + `word"`,
		"top-secret-token", "Bearer", "sk-live-secret", "nested-secret",
		"session=secret", "legacy-token",
	} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("metadata leaked %q: %s", forbidden, text)
		}
	}
}
