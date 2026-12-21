package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func TestTransferRequestStoreLifecycleScopeAndTransitions(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	for _, id := range []string{"initiator", "recipient", "other", "viewer", "removed"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "initiator")
	insertWorkspace(t, "ws_2", "other")
	insertWorkspaceMember(t, "ws_1", "initiator", "owner", false)
	insertWorkspaceMember(t, "ws_1", "recipient", "member", false)
	insertWorkspaceMember(t, "ws_1", "other", "member", false)
	insertWorkspaceMember(t, "ws_1", "viewer", "viewer", false)
	insertWorkspaceMember(t, "ws_1", "removed", "member", true)
	insertWorkspaceMember(t, "ws_2", "other", "owner", false)
	insertAgent(t, "agent_2", "initiator", nullString("ws_1"), "public", "", false, false)

	start := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	current := start
	clock := func() time.Time { return current }
	store1 := store.NewTransferRequestStore(testDB, store.TransferStoreOptions{
		WorkspaceID: "ws_1", Clock: clock,
	})
	store2 := store.NewTransferRequestStore(testDB, store.TransferStoreOptions{
		WorkspaceID: "ws_2", Clock: clock,
	})

	created, err := store1.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agent", ResourceID: "agent_1", InitiatorID: "initiator",
		RecipientID: "recipient", PreviousOwnerID: "initiator",
		Options: map[string]any{"note": "handover"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == "" || created.ResourceType != "agent" || created.ResourceID != "agent_1" ||
		created.WorkspaceID != "ws_1" || created.InitiatorID == nil || *created.InitiatorID != "initiator" ||
		created.RecipientID == nil || *created.RecipientID != "recipient" ||
		created.PreviousOwnerID == nil || *created.PreviousOwnerID != "initiator" ||
		created.Status != "pending" || created.ResolvedAt != nil || created.Options["note"] != "handover" ||
		!created.ExpiresAt.Equal(start.Add(7*24*time.Hour)) ||
		!created.AccessedAt.Equal(start) || !created.CreatedAt.Equal(start) || !created.UpdatedAt.Equal(start) {
		t.Fatalf("created request = %+v", created)
	}

	if _, err := store1.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agent", ResourceID: "agent_1", InitiatorID: "initiator",
		RecipientID: "recipient", PreviousOwnerID: "initiator",
	}); !errors.Is(err, store.ErrTransferRequestAlreadyPending) {
		t.Fatalf("duplicate create error = %v, want ErrTransferRequestAlreadyPending", err)
	}

	current = current.Add(time.Minute)
	created2, err := store1.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agentGroup", ResourceID: "group_1", InitiatorID: "initiator",
		RecipientID: "recipient", PreviousOwnerID: "initiator",
	})
	if err != nil {
		t.Fatalf("Create second: %v", err)
	}

	// Party visibility and workspace isolation.
	if _, err := store1.GetByIDForUser(ctx, created.ID, "other"); !errors.Is(err, store.ErrTransferRequestNotFound) {
		t.Fatalf("non-party Get error = %v", err)
	}
	if _, err := store2.GetByIDForUser(ctx, created.ID, "initiator"); !errors.Is(err, store.ErrTransferRequestNotFound) {
		t.Fatalf("cross-workspace Get error = %v", err)
	}
	if _, err := store1.GetByIDForUser(ctx, "not-a-uuid", "initiator"); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("invalid uuid Get error = %v", err)
	}
	got, err := store1.GetByIDForUser(ctx, created.ID, "recipient")
	if err != nil || got.ID != created.ID || got.Status != "pending" {
		t.Fatalf("recipient Get = %+v, %v", got, err)
	}

	list, total, err := store1.ListForUser(ctx, store.TransferListOptions{UserID: "initiator"})
	if err != nil || total != 2 || len(list) != 2 {
		t.Fatalf("List initiator = %+v, total %d, %v", list, total, err)
	}
	if list[0].ID != created2.ID || list[1].ID != created.ID {
		t.Fatalf("List newest-first order = [%s, %s]", list[0].ID, list[1].ID)
	}
	if _, total, err := store1.ListForUser(ctx, store.TransferListOptions{UserID: "other"}); err != nil || total != 0 {
		t.Fatalf("List non-party total = %d, %v", total, err)
	}
	statusPending := "pending"
	agentType := "agent"
	filtered, filteredTotal, err := store1.ListForUser(ctx, store.TransferListOptions{
		UserID: "recipient", Status: &statusPending, ResourceType: &agentType,
	})
	if err != nil || filteredTotal != 1 || len(filtered) != 1 || filtered[0].ID != created.ID {
		t.Fatalf("List filtered = %+v, total %d, %v", filtered, filteredTotal, err)
	}
	page, pageTotal, err := store1.ListForUser(ctx, store.TransferListOptions{UserID: "initiator", Limit: 1, Offset: 1})
	if err != nil || pageTotal != 2 || len(page) != 1 || page[0].ID != created.ID {
		t.Fatalf("List page = %+v, total %d, %v", page, pageTotal, err)
	}
	if _, _, err := store1.ListForUser(ctx, store.TransferListOptions{UserID: "initiator", Limit: 101}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("List invalid limit error = %v", err)
	}

	// Reject: only the recipient may decline, and transitions are one-way.
	if _, err := store1.Reject(ctx, created.ID, "initiator"); !errors.Is(err, store.ErrTransferRequestNotFound) {
		t.Fatalf("initiator Reject error = %v", err)
	}
	current = current.Add(time.Minute)
	rejected, err := store1.Reject(ctx, created.ID, "recipient")
	if err != nil || rejected.Status != "declined" || rejected.ResolvedAt == nil ||
		!rejected.ResolvedAt.Equal(current) {
		t.Fatalf("Reject = %+v, %v", rejected, err)
	}
	if _, err := store1.Reject(ctx, created.ID, "recipient"); !errors.Is(err, store.ErrTransferRequestNotPending) {
		t.Fatalf("repeat Reject error = %v, want ErrTransferRequestNotPending", err)
	}
	if _, err := store1.Approve(ctx, created.ID, "recipient"); !errors.Is(err, store.ErrTransferRequestNotPending) {
		t.Fatalf("Approve declined error = %v, want ErrTransferRequestNotPending", err)
	}

	// Cancel: only the initiator may withdraw.
	if _, err := store1.Cancel(ctx, created2.ID, "recipient"); !errors.Is(err, store.ErrTransferRequestNotFound) {
		t.Fatalf("recipient Cancel error = %v", err)
	}
	current = current.Add(time.Minute)
	cancelled, err := store1.Cancel(ctx, created2.ID, "initiator")
	if err != nil || cancelled.Status != "cancelled" || cancelled.ResolvedAt == nil {
		t.Fatalf("Cancel = %+v, %v", cancelled, err)
	}
	if _, err := store1.Cancel(ctx, created2.ID, "initiator"); !errors.Is(err, store.ErrTransferRequestNotPending) {
		t.Fatalf("repeat Cancel error = %v", err)
	}

	// Approve: only the recipient; accepted is terminal.
	current = current.Add(time.Minute)
	approveReq, err := store1.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agent", ResourceID: "agent_2", InitiatorID: "initiator",
		RecipientID: "recipient", PreviousOwnerID: "initiator",
	})
	if err != nil {
		t.Fatalf("Create approveReq: %v", err)
	}
	if _, err := store1.Approve(ctx, approveReq.ID, "initiator"); !errors.Is(err, store.ErrTransferRequestNotFound) {
		t.Fatalf("initiator Approve error = %v", err)
	}
	approved, err := store1.Approve(ctx, approveReq.ID, "recipient")
	if err != nil || approved.Status != "accepted" || approved.ResolvedAt == nil {
		t.Fatalf("Approve = %+v, %v", approved, err)
	}
	var agentOwner string
	if err := testDB.QueryRowContext(ctx, `SELECT user_id FROM agents WHERE id = 'agent_2'`).Scan(&agentOwner); err != nil {
		t.Fatalf("query agent owner: %v", err)
	}
	if agentOwner != "recipient" {
		t.Fatalf("agent_2 owner after approve = %q, want recipient", agentOwner)
	}
	if _, err := store1.Approve(ctx, approveReq.ID, "recipient"); !errors.Is(err, store.ErrTransferRequestNotPending) {
		t.Fatalf("repeat Approve error = %v", err)
	}

	// Approve refuses a recipient removed after creation or downgraded to viewer.
	removedReq, err := store1.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agent", ResourceID: "agent_removed", InitiatorID: "initiator",
		RecipientID: "removed", PreviousOwnerID: "initiator",
	})
	if err != nil {
		t.Fatalf("Create removedReq: %v", err)
	}
	if _, err := store1.Approve(ctx, removedReq.ID, "removed"); !errors.Is(err, store.ErrTransferRecipientIneligible) {
		t.Fatalf("removed recipient Approve error = %v", err)
	}
	viewerReq, err := store1.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agent", ResourceID: "agent_viewer", InitiatorID: "initiator",
		RecipientID: "viewer", PreviousOwnerID: "initiator",
	})
	if err != nil {
		t.Fatalf("Create viewerReq: %v", err)
	}
	if _, err := store1.Approve(ctx, viewerReq.ID, "viewer"); !errors.Is(err, store.ErrTransferRecipientViewer) {
		t.Fatalf("viewer recipient Approve error = %v", err)
	}

	// Invalidation helpers retire only pending rows.
	current = current.Add(time.Minute)
	invA, err := store1.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agent", ResourceID: "agent_inv_a", InitiatorID: "initiator",
		RecipientID: "recipient", PreviousOwnerID: "initiator",
	})
	if err != nil {
		t.Fatalf("Create invA: %v", err)
	}
	affected, err := store1.InvalidateForResources(ctx, "agent", []string{"agent_inv_a", "missing"})
	if err != nil || affected != 1 {
		t.Fatalf("InvalidateForResources = %d, %v", affected, err)
	}
	invalidated, err := store1.GetByID(ctx, invA.ID)
	if err != nil || invalidated.Status != "cancelled" || invalidated.ResolvedAt == nil {
		t.Fatalf("invalidated request = %+v, %v", invalidated, err)
	}
	if ok, err := store1.InvalidateRequest(ctx, invA.ID); err != nil || ok {
		t.Fatalf("InvalidateRequest already cancelled = %v, %v", ok, err)
	}
	invB, err := store1.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agent", ResourceID: "agent_inv_b", InitiatorID: "initiator",
		RecipientID: "recipient", PreviousOwnerID: "initiator",
	})
	if err != nil {
		t.Fatalf("Create invB: %v", err)
	}
	if ok, err := store1.InvalidateRequest(ctx, invB.ID); err != nil || !ok {
		t.Fatalf("InvalidateRequest = %v, %v", ok, err)
	}

	// Deleting the workspace cascades its requests.
	execSQL(t, `DELETE FROM workspaces WHERE id = 'ws_1'`)
	var remaining int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM resource_transfer_requests WHERE workspace_id = 'ws_1'`).Scan(&remaining); err != nil {
		t.Fatalf("count remaining: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("requests after workspace cascade = %d, want 0", remaining)
	}
}

func TestTransferRequestStoreExpiryDuplicateAndCascade(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	for _, id := range []string{"initiator", "recipient", "replacement"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "initiator")
	insertWorkspaceMember(t, "ws_1", "initiator", "owner", false)
	insertWorkspaceMember(t, "ws_1", "recipient", "member", false)
	insertWorkspaceMember(t, "ws_1", "replacement", "member", false)

	start := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	current := start
	clock := func() time.Time { return current }
	store1 := store.NewTransferRequestStore(testDB, store.TransferStoreOptions{
		WorkspaceID: "ws_1", Clock: clock,
	})

	// Lazy expiry on read stamps overdue pending rows as expired.
	overdue, err := store1.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agent", ResourceID: "agent_1", InitiatorID: "initiator",
		RecipientID: "recipient", PreviousOwnerID: "initiator",
	})
	if err != nil {
		t.Fatalf("Create overdue: %v", err)
	}
	current = start.Add(7*24*time.Hour + time.Second)
	read, err := store1.GetByIDForUser(ctx, overdue.ID, "initiator")
	if err != nil || read.Status != "expired" || read.ResolvedAt == nil ||
		!read.ResolvedAt.Equal(current) {
		t.Fatalf("lazy-expired read = %+v, %v", read, err)
	}
	if _, err := store1.Approve(ctx, overdue.ID, "recipient"); !errors.Is(err, store.ErrTransferRequestExpired) {
		t.Fatalf("Approve expired error = %v, want ErrTransferRequestExpired", err)
	}

	// A transition on an unread overdue row stamps expiry and reports it.
	current = current.Add(time.Minute)
	overdue2, err := store1.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agent", ResourceID: "agent_2", InitiatorID: "initiator",
		RecipientID: "recipient", PreviousOwnerID: "initiator",
	})
	if err != nil {
		t.Fatalf("Create overdue2: %v", err)
	}
	current = current.Add(7*24*time.Hour + time.Second)
	if _, err := store1.Reject(ctx, overdue2.ID, "recipient"); !errors.Is(err, store.ErrTransferRequestExpired) {
		t.Fatalf("Reject overdue error = %v, want ErrTransferRequestExpired", err)
	}
	var storedStatus string
	if err := testDB.QueryRowContext(ctx,
		`SELECT status FROM resource_transfer_requests WHERE id = $1`, overdue2.ID).Scan(&storedStatus); err != nil {
		t.Fatalf("query stored status: %v", err)
	}
	if storedStatus != "expired" {
		t.Fatalf("stored status = %q, want expired", storedStatus)
	}

	// ListForUser exposes the expired status filter (lazy expiry before list).
	statusExpired := "expired"
	expiredList, expiredTotal, err := store1.ListForUser(ctx, store.TransferListOptions{
		UserID: "initiator", Status: &statusExpired,
	})
	if err != nil || expiredTotal != 2 || len(expiredList) != 2 {
		t.Fatalf("List expired = %+v, total %d, %v", expiredList, expiredTotal, err)
	}

	// A new request for the same resource succeeds after the prior one expires.
	current = current.Add(time.Minute)
	replacementReq, err := store1.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agent", ResourceID: "agent_2", InitiatorID: "initiator",
		RecipientID: "replacement", PreviousOwnerID: "initiator",
	})
	if err != nil {
		t.Fatalf("Create replacement after expiry: %v", err)
	}
	if replacementReq.Status != "pending" || replacementReq.RecipientID == nil ||
		*replacementReq.RecipientID != "replacement" {
		t.Fatalf("replacement request = %+v", replacementReq)
	}
	if _, err := store1.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agent", ResourceID: "agent_2", InitiatorID: "initiator",
		RecipientID: "recipient", PreviousOwnerID: "initiator",
	}); !errors.Is(err, store.ErrTransferRequestAlreadyPending) {
		t.Fatalf("duplicate replacement error = %v", err)
	}
	if err := testDB.QueryRowContext(ctx,
		`SELECT status FROM resource_transfer_requests WHERE id = $1`, overdue2.ID).Scan(&storedStatus); err != nil {
		t.Fatalf("query overdue2 status: %v", err)
	}
	if storedStatus != "expired" {
		t.Fatalf("overdue2 status = %q, want expired", storedStatus)
	}

	// Orphaned pending rows (recipient account deleted -> recipient_id NULL)
	// do not block a replacement request and cannot be approved.
	orphan, err := store1.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agent", ResourceID: "agent_3", InitiatorID: "initiator",
		RecipientID: "recipient", PreviousOwnerID: "initiator",
	})
	if err != nil {
		t.Fatalf("Create orphan: %v", err)
	}
	execSQL(t, `DELETE FROM users WHERE id = 'recipient'`)
	orphanRow, err := store1.GetByID(ctx, orphan.ID)
	if err != nil || orphanRow.RecipientID != nil || orphanRow.Status != "pending" {
		t.Fatalf("orphan request = %+v, %v", orphanRow, err)
	}
	if _, err := store1.Approve(ctx, orphan.ID, "recipient"); !errors.Is(err, store.ErrTransferRequestNotFound) {
		t.Fatalf("orphan Approve error = %v", err)
	}
	orphanReplacement, err := store1.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "agent", ResourceID: "agent_3", InitiatorID: "initiator",
		RecipientID: "replacement", PreviousOwnerID: "initiator",
	})
	if err != nil || orphanReplacement.Status != "pending" {
		t.Fatalf("replacement after orphan = %+v, %v", orphanReplacement, err)
	}

	if _, err := store1.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "document", ResourceID: "doc_1", InitiatorID: "initiator",
		RecipientID: "replacement", PreviousOwnerID: "initiator",
	}); err != nil {
		t.Fatalf("Create document type: %v", err)
	}
	if _, err := store1.Create(ctx, store.CreateTransferRequestParams{
		ResourceType: "bogus", ResourceID: "x", InitiatorID: "initiator",
		RecipientID: "replacement", PreviousOwnerID: "initiator",
	}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("invalid resource type error = %v", err)
	}
	emptyWorkspace := store.NewTransferRequestStore(testDB, store.TransferStoreOptions{})
	if _, _, err := emptyWorkspace.ListForUser(ctx, store.TransferListOptions{UserID: "initiator"}); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("empty workspace error = %v", err)
	}
	var nilStore *store.TransferRequestStore
	if _, err := nilStore.Create(ctx, store.CreateTransferRequestParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store error = %v", err)
	}
}
