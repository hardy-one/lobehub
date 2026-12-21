package api_test

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/api"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type auditLogTestServer struct {
	client workspacev1connect.WorkspaceAuditServiceClient
}

func startAuditLogServer(
	t *testing.T,
	db *sql.DB,
	actor *kernel.ActorContext,
	opts ...connect.ClientOption,
) auditLogTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewAuditLogHandler(db).Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	httpClient := newWorkspaceH2CClient(t)
	return auditLogTestServer{
		client: workspacev1connect.NewWorkspaceAuditServiceClient(httpClient, server.URL, opts...),
	}
}

func insertAuditLogForAPI(
	t *testing.T,
	workspaceID string,
	userID string,
	at time.Time,
	input store.AuditLogAppendInput,
) *store.AuditLogRecord {
	t.Helper()
	record, err := store.NewAuditLogStore(testDB, store.AuditLogStoreOptions{
		UserID:      userID,
		WorkspaceID: &workspaceID,
		Clock:       func() time.Time { return at },
	}).Append(t.Context(), input)
	if err != nil {
		t.Fatalf("append audit log via store: %v", err)
	}
	return record
}

func auditProtoIDs(items []*workspacev1.WorkspaceAuditLog) []string {
	ids := make([]string, len(items))
	for index, item := range items {
		ids[index] = item.GetId()
	}
	return ids
}

func assertSafeProtoMetadata(t *testing.T, metadata *structpb.Struct) {
	t.Helper()
	if metadata == nil {
		return
	}
	encoded, err := json.Marshal(metadata.AsMap())
	if err != nil {
		t.Fatalf("marshal proto metadata: %v", err)
	}
	text := string(encoded)
	for _, forbidden := range []string{
		`"token"`, `"secret"`, `"authorization"`, `"apiKey"`, `"cookie"`, `"password"`,
		"top-secret-token", "Bearer", "sk-live-secret", "nested-secret", "raw-secret",
	} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("proto metadata leaked %q through %s", forbidden, text)
		}
	}
}

func TestAuditLogHandlerPGListFiltersPaginationPermissionsAndMetadata(t *testing.T) {
	resetDatabase(t)
	const (
		workspace1 = "ws_api_audit_1"
		workspace2 = "ws_api_audit_2"
		owner1     = "api_audit_owner_1"
		admin1     = "api_audit_admin_1"
		member1    = "api_audit_member_1"
		viewer1    = "api_audit_viewer_1"
		owner2     = "api_audit_owner_2"
		outsider   = "api_audit_outsider"
	)
	for _, userID := range []string{owner1, admin1, member1, viewer1, owner2, outsider} {
		insertUser(t, userID)
	}
	insertWorkspace(t, workspace1, "api-audit-1", "API Audit 1", owner1)
	insertWorkspaceMember(t, workspace1, owner1, "owner")
	insertWorkspaceMember(t, workspace1, admin1, "admin")
	insertWorkspaceMember(t, workspace1, member1, "member")
	insertWorkspaceMember(t, workspace1, viewer1, "viewer")
	insertWorkspace(t, workspace2, "api-audit-2", "API Audit 2", owner2)
	insertWorkspaceMember(t, workspace2, owner2, "owner")

	base := time.Date(2026, 7, 8, 9, 10, 11, 0, time.UTC)
	type seed struct {
		id           string
		userID       string
		offset       time.Duration
		action       string
		resourceType string
		resourceID   string
		ipAddress    string
	}
	seeds := []seed{
		{"api_log_1", owner1, 0, "workspace.created", "workspace", workspace1, "198.51.100.1"},
		{"api_log_2", admin1, time.Minute, "member.invited", "invitation", "inv_api_1", "198.51.100.2"},
		{"api_log_3", admin1, 2 * time.Minute, "member.role_updated", "member", "member_api_1", "198.51.100.3"},
		{"api_log_4", owner1, 3 * time.Minute, "api_key.created", "api_key", "key_api_1", "198.51.100.4"},
		{"api_log_5", member1, 4 * time.Minute, "webhook.updated", "webhook", "hook_api_1", "198.51.100.5"},
		{"api_log_6", owner1, 5 * time.Minute, "workspace.updated", "workspace", workspace1, "198.51.100.6"},
	}
	for _, item := range seeds {
		resourceType := item.resourceType
		resourceID := item.resourceID
		ipAddress := item.ipAddress
		metadata := map[string]any{"safe": item.id}
		if item.id == "api_log_1" {
			metadata = map[string]any{
				"safe":          "visible",
				"token":         "top-secret-token",
				"authorization": "Bearer abc.def",
				"apiKey":        "sk-live-secret",
				"password":      "password-value",
				"nested": map[string]any{
					"secret": "nested-secret",
					"cookie": "session=secret",
					"keep":   true,
				},
			}
		}
		insertAuditLogForAPI(t, workspace1, item.userID, base.Add(item.offset), store.AuditLogAppendInput{
			ID:           item.id,
			Action:       item.action,
			ResourceType: &resourceType,
			ResourceID:   &resourceID,
			IPAddress:    &ipAddress,
			Metadata:     metadata,
		})
	}
	insertAuditLogForAPI(t, workspace2, owner2, base, store.AuditLogAppendInput{
		ID:     "api_other_workspace",
		Action: "workspace.created",
	})
	// Legacy/directly written metadata must be sanitized on read too.
	execSQL(t, `
		INSERT INTO workspace_audit_logs (
			id, workspace_id, user_id, action, resource_type, resource_id,
			metadata, created_at
		) VALUES (
			'api_legacy_log', $1, $2, 'workspace.updated', 'workspace', $1,
			'{"safe":"legacy","token":"raw-secret","authorization":"Bearer raw"}'::jsonb, $3
		)`, workspace1, owner1, base.Add(6*time.Minute))

	ctx := workspaceTestContext(t)
	owner := startAuditLogServer(t, testDB, testActor(t, owner1, workspace1))
	admin := startAuditLogServer(t, testDB, testActor(t, admin1, workspace1))
	member := startAuditLogServer(t, testDB, testActor(t, member1, workspace1))
	viewer := startAuditLogServer(t, testDB, testActor(t, viewer1, workspace1))
	ownerTwo := startAuditLogServer(t, testDB, testActor(t, owner2, workspace2))
	unrelated := startAuditLogServer(t, testDB, testActor(t, outsider, workspace1))
	unscoped := startAuditLogServer(t, testDB, testActor(t, owner1, ""))
	anonymous := startAuditLogServer(t, testDB, nil)

	unfiltered, err := owner.client.ListAuditLogs(ctx, connect.NewRequest(&workspacev1.ListAuditLogsRequest{}))
	if err != nil {
		t.Fatalf("ListAuditLogs unfiltered: %v", err)
	}
	wantUnfiltered := []string{
		"api_legacy_log", "api_log_6", "api_log_5", "api_log_4",
		"api_log_3", "api_log_2", "api_log_1",
	}
	if got := auditProtoIDs(unfiltered.Msg.GetItems()); !slices.Equal(got, wantUnfiltered) {
		t.Fatalf("unfiltered ids = %v, want %v", got, wantUnfiltered)
	}
	for _, item := range unfiltered.Msg.GetItems() {
		assertSafeProtoMetadata(t, item.GetMetadata())
	}

	start := timestamppb.New(base.Add(time.Minute))
	end := timestamppb.New(base.Add(3 * time.Minute))
	timePage, err := owner.client.ListAuditLogs(ctx, connect.NewRequest(&workspacev1.ListAuditLogsRequest{
		StartTime: start,
		EndTime:   end,
	}))
	if err != nil || !slices.Equal(auditProtoIDs(timePage.Msg.GetItems()),
		[]string{"api_log_4", "api_log_3", "api_log_2"}) {
		t.Fatalf("time filtered ids = %v err=%v", auditProtoIDs(timePage.Msg.GetItems()), err)
	}
	actorPage, err := owner.client.ListAuditLogs(ctx, connect.NewRequest(&workspacev1.ListAuditLogsRequest{
		UserIds: []string{" ", admin1, member1, admin1},
	}))
	if err != nil || !slices.Equal(auditProtoIDs(actorPage.Msg.GetItems()),
		[]string{"api_log_5", "api_log_3", "api_log_2"}) {
		t.Fatalf("actor filtered ids = %v err=%v", auditProtoIDs(actorPage.Msg.GetItems()), err)
	}
	resourceType := "api_key"
	resourceID := "key_api_1"
	resourcePage, err := owner.client.ListAuditLogs(ctx, connect.NewRequest(&workspacev1.ListAuditLogsRequest{
		ResourceType: &resourceType,
		ResourceId:   &resourceID,
	}))
	if err != nil || !slices.Equal(auditProtoIDs(resourcePage.Msg.GetItems()), []string{"api_log_4"}) {
		t.Fatalf("resource filtered ids = %v err=%v", auditProtoIDs(resourcePage.Msg.GetItems()), err)
	}
	action := "member.invited"
	actionPage, err := owner.client.ListAuditLogs(ctx, connect.NewRequest(&workspacev1.ListAuditLogsRequest{
		Action: &action,
	}))
	if err != nil || !slices.Equal(auditProtoIDs(actionPage.Msg.GetItems()), []string{"api_log_2"}) {
		t.Fatalf("action filtered ids = %v err=%v", auditProtoIDs(actionPage.Msg.GetItems()), err)
	}
	combined, err := owner.client.ListAuditLogs(ctx, connect.NewRequest(&workspacev1.ListAuditLogsRequest{
		Action:       &action,
		ResourceType: strPtr("invitation"),
		ResourceId:   strPtr("inv_api_1"),
		UserIds:      []string{admin1},
		StartTime:    timestamppb.New(base.Add(time.Minute)),
		EndTime:      timestamppb.New(base.Add(time.Minute)),
	}))
	if err != nil || !slices.Equal(auditProtoIDs(combined.Msg.GetItems()), []string{"api_log_2"}) {
		t.Fatalf("combined filtered ids = %v err=%v", auditProtoIDs(combined.Msg.GetItems()), err)
	}
	missingAction := "does.not.exist"
	empty, err := owner.client.ListAuditLogs(ctx, connect.NewRequest(&workspacev1.ListAuditLogsRequest{
		Action: &missingAction,
	}))
	if err != nil || len(empty.Msg.GetItems()) != 0 || empty.Msg.NextCursor != nil {
		t.Fatalf("empty list = %+v err=%v", empty, err)
	}

	page1, err := owner.client.ListAuditLogs(ctx, connect.NewRequest(&workspacev1.ListAuditLogsRequest{Limit: 2}))
	if err != nil || !slices.Equal(auditProtoIDs(page1.Msg.GetItems()),
		[]string{"api_legacy_log", "api_log_6"}) || page1.Msg.GetNextCursor() == "" {
		t.Fatalf("page 1 = %+v err=%v", page1.Msg, err)
	}
	page2, err := owner.client.ListAuditLogs(ctx, connect.NewRequest(&workspacev1.ListAuditLogsRequest{
		Limit:  2,
		Cursor: page1.Msg.GetNextCursor(),
	}))
	if err != nil || !slices.Equal(auditProtoIDs(page2.Msg.GetItems()),
		[]string{"api_log_5", "api_log_4"}) || page2.Msg.GetNextCursor() == "" {
		t.Fatalf("page 2 = %+v err=%v", page2.Msg, err)
	}
	page3, err := owner.client.ListAuditLogs(ctx, connect.NewRequest(&workspacev1.ListAuditLogsRequest{
		Limit:  2,
		Cursor: page2.Msg.GetNextCursor(),
	}))
	if err != nil || !slices.Equal(auditProtoIDs(page3.Msg.GetItems()),
		[]string{"api_log_3", "api_log_2"}) || page3.Msg.GetNextCursor() == "" {
		t.Fatalf("page 3 = %+v err=%v", page3.Msg, err)
	}
	page4, err := owner.client.ListAuditLogs(ctx, connect.NewRequest(&workspacev1.ListAuditLogsRequest{
		Limit:  2,
		Cursor: page3.Msg.GetNextCursor(),
	}))
	if err != nil || !slices.Equal(auditProtoIDs(page4.Msg.GetItems()),
		[]string{"api_log_1"}) || page4.Msg.NextCursor != nil {
		t.Fatalf("page 4 = %+v err=%v", page4.Msg, err)
	}
	zeroLimit, err := owner.client.ListAuditLogs(ctx, connect.NewRequest(&workspacev1.ListAuditLogsRequest{Limit: 0}))
	if err != nil || len(zeroLimit.Msg.GetItems()) != 7 {
		t.Fatalf("zero limit list = %+v err=%v", zeroLimit.Msg, err)
	}
	for _, invalid := range []*workspacev1.ListAuditLogsRequest{
		{Limit: -1},
		{Limit: 201},
		{Cursor: "not-a-valid-cursor"},
		{
			StartTime: timestamppb.New(base.Add(time.Hour)),
			EndTime:   timestamppb.New(base),
		},
	} {
		_, err := owner.client.ListAuditLogs(ctx, connect.NewRequest(invalid))
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	// Admin reads succeed; member/viewer/unrelated users are denied.
	if _, err := admin.client.ListAuditLogs(ctx, connect.NewRequest(&workspacev1.ListAuditLogsRequest{})); err != nil {
		t.Fatalf("admin list: %v", err)
	}
	if _, err := admin.client.GetAuditLog(ctx, connect.NewRequest(&workspacev1.GetAuditLogRequest{Id: "api_log_1"})); err != nil {
		t.Fatalf("admin get: %v", err)
	}
	for _, denied := range []auditLogTestServer{member, viewer, unrelated} {
		_, err := denied.client.ListAuditLogs(ctx, connect.NewRequest(&workspacev1.ListAuditLogsRequest{}))
		requireCode(t, err, connect.CodePermissionDenied)
		_, err = denied.client.GetAuditLog(ctx, connect.NewRequest(&workspacev1.GetAuditLogRequest{Id: "api_log_1"}))
		requireCode(t, err, connect.CodePermissionDenied)
	}

	// Cross-workspace access is confined to the session's workspace.
	otherList, err := ownerTwo.client.ListAuditLogs(ctx, connect.NewRequest(&workspacev1.ListAuditLogsRequest{}))
	if err != nil || !slices.Equal(auditProtoIDs(otherList.Msg.GetItems()), []string{"api_other_workspace"}) {
		t.Fatalf("workspace 2 list = %v err=%v", auditProtoIDs(otherList.Msg.GetItems()), err)
	}
	_, err = ownerTwo.client.GetAuditLog(ctx, connect.NewRequest(&workspacev1.GetAuditLogRequest{Id: "api_log_1"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.GetAuditLog(ctx, connect.NewRequest(&workspacev1.GetAuditLogRequest{Id: "api_other_workspace"}))
	requireCode(t, err, connect.CodeNotFound)

	legacyResp, err := owner.client.GetAuditLog(ctx, connect.NewRequest(&workspacev1.GetAuditLogRequest{Id: "api_legacy_log"}))
	if err != nil || legacyResp.Msg.GetAuditLog().GetMetadata().AsMap()["safe"] != "legacy" {
		t.Fatalf("legacy get = %+v err=%v", legacyResp, err)
	}
	assertSafeProtoMetadata(t, legacyResp.Msg.GetAuditLog().GetMetadata())
	legacyJSON, err := protojson.Marshal(legacyResp.Msg)
	if err != nil {
		t.Fatalf("marshal legacy response: %v", err)
	}
	if strings.Contains(string(legacyJSON), "raw-secret") ||
		strings.Contains(string(legacyJSON), "Bearer raw") {
		t.Fatalf("legacy response leaked raw secret: %s", legacyJSON)
	}

	_, err = owner.client.GetAuditLog(ctx, connect.NewRequest(&workspacev1.GetAuditLogRequest{Id: "missing"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = owner.client.GetAuditLog(ctx, connect.NewRequest(&workspacev1.GetAuditLogRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = unscoped.client.ListAuditLogs(ctx, connect.NewRequest(&workspacev1.ListAuditLogsRequest{}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	_, err = anonymous.client.ListAuditLogs(ctx, connect.NewRequest(&workspacev1.ListAuditLogsRequest{}))
	requireCode(t, err, connect.CodeUnauthenticated)
}

func TestAuditLogProtoServiceIsReadOnly(t *testing.T) {
	service := workspacev1.File_lobehub_v1_workspace_workspace_audit_proto.
		Services().ByName("WorkspaceAuditService")
	if service == nil {
		t.Fatal("WorkspaceAuditService descriptor not found")
	}
	methods := service.Methods()
	var names []string
	for index := 0; index < methods.Len(); index++ {
		names = append(names, string(methods.Get(index).Name()))
	}
	if !slices.Equal(names, []string{"ListAuditLogs", "GetAuditLog"}) {
		t.Fatalf("WorkspaceAuditService methods = %v, want read-only [ListAuditLogs GetAuditLog]", names)
	}
}
