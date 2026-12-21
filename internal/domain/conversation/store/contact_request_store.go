package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

// requestScopeSQL renders the personal/workspace boundary for
// user_contact_requests.
func (s *ContactStore) requestScopeSQL(b *queryBuilder, table string) string {
	prefix := ""
	if table != "" {
		prefix = table + "."
	}
	if s.workspaceID == "" {
		return "(" + prefix + "workspace_id IS NULL)"
	}
	return "(" + prefix + "workspace_id = " + b.add(s.workspaceID) + ")"
}

// requestPartyScopeSQL requires caller is requester or addressee plus scope.
func (s *ContactStore) requestPartyScopeSQL(b *queryBuilder, table string) string {
	prefix := ""
	if table != "" {
		prefix = table + "."
	}
	user := b.add(s.userID)
	scope := s.requestScopeSQL(b, table)
	return fmt.Sprintf("((%srequester_id = %s OR %saddressee_id = %s) AND %s)",
		prefix, user, prefix, user, scope)
}

func (s *ContactStore) contactRequestByID(
	ctx context.Context,
	q dbTX,
	op, requestID string,
	forUpdate bool,
) (*ContactRequestRecord, error) {
	if strings.TrimSpace(requestID) == "" {
		return nil, nil
	}
	b := &queryBuilder{}
	idExpr := b.add(requestID)
	scope := s.requestScopeSQL(b, "user_contact_requests")
	query := fmt.Sprintf(
		`SELECT %s FROM user_contact_requests WHERE user_contact_requests.id::text = %s AND %s LIMIT 1`,
		contactRequestColumns, idExpr, scope,
	)
	if forUpdate {
		query += " FOR UPDATE"
	}
	rec, err := scanContactRequest(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *ContactStore) lockContactPair(ctx context.Context, q dbTX, op, otherUserID string) error {
	return s.lockContactPairFor(ctx, q, op, otherUserID, s.workspaceID)
}

func (s *ContactStore) lockContactPairFor(
	ctx context.Context,
	q dbTX,
	op, otherUserID, workspaceID string,
) error {
	a, b := s.userID, otherUserID
	if a > b {
		a, b = b, a
	}
	scope := "personal"
	if workspaceID != "" {
		scope = "workspace:" + workspaceID
	}
	key := fmt.Sprintf("contact:%s:%s:%s", scope, a, b)
	if _, err := q.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, key); err != nil {
		return mapDBError(op+" lock contact pair", ctx, err)
	}
	return nil
}

func (s *ContactStore) acceptRequestTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	request *ContactRequestRecord,
) (*ContactRequestRecord, error) {
	now := s.now()
	updated, err := scanContactRequest(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE user_contact_requests
		SET status = 'accepted', responded_at = $1, updated_at = $1
		WHERE id = $2::uuid AND status = 'pending'
		RETURNING %s`, contactRequestColumns), now, request.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, contactStateError(op, ErrContactRequestNotPending, "contact request is not pending")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	workspaceID := request.WorkspaceID
	for _, pair := range [][2]string{
		{request.AddresseeID, request.RequesterID},
		{request.RequesterID, request.AddresseeID},
	} {
		_, insertErr := tx.ExecContext(ctx, `
			INSERT INTO user_contacts (
				user_id, workspace_id, type, contact_user_id, accessed_at, created_at, updated_at
			) VALUES ($1, $2, 'user', $3, $4, $4, $4)
			ON CONFLICT DO NOTHING`,
			pair[0], nullableStringArg(workspaceID), pair[1], now)
		if insertErr != nil {
			return nil, mapDBError(op+" create mutual contact", ctx, insertErr)
		}
	}
	return updated, nil
}

// SendContactRequest sends a friend request from the caller to addressee in
// caller scope. A repeated pending outgoing request returns the existing row;
// an incoming pending request from the addressee is accepted instead.
func (s *ContactStore) SendContactRequest(ctx context.Context, input SendContactRequestInput) (*ContactRequestRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("send contact request", ctx); err != nil {
		return nil, err
	}
	addresseeID := strings.TrimSpace(input.AddresseeID)
	if addresseeID == "" {
		return nil, invalidInputError("send contact request", "addressee id is required")
	}
	if addresseeID == s.userID {
		return nil, invalidInputError("send contact request", "cannot send a request to yourself")
	}
	message, ok := core.NormalizeContactRequestMessage(input.Message)
	if !ok {
		return nil, invalidInputError("send contact request", "message exceeds maximum length")
	}
	sourceArg, err := encodeJSONObjectArg(input.Source)
	if err != nil {
		return nil, invalidInputError("send contact request", err.Error())
	}
	role, memberRole, roleErr := s.scopeRole(ctx)
	if roleErr != nil {
		return nil, roleErr
	}
	if role == ContactScopeRoleExternal {
		return nil, contactForbiddenError("send contact request", "only members add contacts here")
	}
	if role == ContactScopeRoleMember &&
		workspaceRoleRank(memberRole) < workspaceRoleRank("member") {
		return nil, contactForbiddenError("send contact request", "workspace member role is insufficient")
	}
	if role == ContactScopeRoleMember {
		isMember, memberErr := s.isActiveMember(ctx, s.db, s.workspaceID, addresseeID)
		if memberErr != nil {
			return nil, memberErr
		}
		if isMember {
			return nil, contactMemberConflictError("send contact request", "already a member of this workspace")
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin send contact request transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.validateUserReference(ctx, tx, "send contact request", addresseeID); err != nil {
		return nil, err
	}
	if err := s.lockContactPair(ctx, tx, "send contact request", addresseeID); err != nil {
		return nil, err
	}

	// Already a contact of the caller in this scope?
	contactCheck := &queryBuilder{}
	contactUser := contactCheck.add(addresseeID)
	contactScope := s.contactOwnerScopeSQL(contactCheck, "user_contacts")
	var found int
	err = tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT 1 FROM user_contacts WHERE user_contacts.contact_user_id = %s AND %s LIMIT 1`,
		contactUser, contactScope,
	), contactCheck.args...).Scan(&found)
	if err == nil {
		return nil, contactConflictError("send contact request", []error{ErrContactAlreadyExists}, "already a contact in scope")
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, mapDBError("send contact request check existing contact", ctx, err)
	}

	pendingBuilder := &queryBuilder{}
	requesterExpr := pendingBuilder.add(s.userID)
	addresseeExpr := pendingBuilder.add(addresseeID)
	reqPair := fmt.Sprintf(`(user_contact_requests.requester_id = %s AND user_contact_requests.addressee_id = %s)`,
		requesterExpr, addresseeExpr)
	reqUser := pendingBuilder.add(addresseeID)
	addUser := pendingBuilder.add(s.userID)
	addPair := fmt.Sprintf(`(user_contact_requests.requester_id = %s AND user_contact_requests.addressee_id = %s)`,
		reqUser, addUser)
	scope := s.requestScopeSQL(pendingBuilder, "user_contact_requests")
	pendingQuery := fmt.Sprintf(`
		SELECT %s FROM user_contact_requests
		WHERE user_contact_requests.status = 'pending' AND %s AND (%s OR %s)
		ORDER BY user_contact_requests.created_at ASC LIMIT 1 FOR UPDATE`,
		contactRequestColumns, scope, reqPair, addPair)
	pending, err := scanContactRequest(tx.QueryRowContext(ctx, pendingQuery, pendingBuilder.args...))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, mapDBError("send contact request find pending", ctx, err)
	}
	if err == nil {
		if pending.RequesterID == s.userID {
			if commitErr := tx.Commit(); commitErr != nil {
				return nil, mapDBError("commit send contact request", ctx, commitErr)
			}
			return pending, nil
		}
		accepted, acceptErr := s.acceptRequestTx(ctx, tx, "send contact request", pending)
		if acceptErr != nil {
			return nil, acceptErr
		}
		if commitErr := tx.Commit(); commitErr != nil {
			return nil, mapDBError("commit send contact request", ctx, commitErr)
		}
		return accepted, nil
	}

	now := s.now()
	row := tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO user_contact_requests (
			requester_id, addressee_id, workspace_id, message, source, status,
			accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5::jsonb, 'pending', $6, $6, $6)
		RETURNING %s`, contactRequestColumns),
		s.userID, addresseeID, nullableStringArg(s.workspaceIDOrNil()),
		nullableStringArg(message), sourceArg, now,
	)
	created, err := scanContactRequest(row)
	if err != nil {
		return nil, mapDBError("send contact request", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit send contact request", ctx, err)
	}
	return created, nil
}

// FindContactRequest returns one request the caller sent or received in
// caller scope, or (nil, nil).
func (s *ContactStore) FindContactRequest(ctx context.Context, requestID string) (*ContactRequestRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("find contact request", ctx); err != nil {
		return nil, err
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return nil, nil
	}
	rec, err := scanContactRequest(s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM user_contact_requests WHERE user_contact_requests.id::text = $1 LIMIT 1`,
		contactRequestColumns), requestID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find contact request", ctx, err)
	}
	if rec.RequesterID != s.userID && rec.AddresseeID != s.userID {
		return nil, nil
	}
	scopeMatches := false
	if s.workspaceID == "" {
		scopeMatches = rec.WorkspaceID == nil
	} else {
		scopeMatches = rec.WorkspaceID != nil && *rec.WorkspaceID == s.workspaceID
	}
	// A workspace invitation is addressed to an outside person who answers it
	// from their personal space before they can enter the workspace.
	if !scopeMatches && !(rec.WorkspaceID != nil && rec.AddresseeID == s.userID) {
		return nil, nil
	}
	return rec, nil
}

// QueryContactRequests lists requests the caller sent or received in caller
// scope with optional direction/status filters and pagination.
func (s *ContactStore) QueryContactRequests(ctx context.Context, params QueryContactRequestsParams) (QueryContactRequestsResult, error) {
	role, _, err := s.requireScopeRole(ctx, "query contact requests")
	if err != nil {
		return QueryContactRequestsResult{}, err
	}
	direction := strings.TrimSpace(params.Direction)
	switch direction {
	case "", "incoming", "outgoing":
	default:
		return QueryContactRequestsResult{}, invalidInputError("query contact requests", "direction must be incoming or outgoing")
	}
	if params.Status != nil && !core.IsValidContactRequestStatus(*params.Status) {
		return QueryContactRequestsResult{}, invalidInputError("query contact requests", "status is not known")
	}
	pageSize, offset, err := s.normalizePagination("query contact requests", params.Current, params.PageSize)
	if err != nil {
		return QueryContactRequestsResult{}, err
	}
	if role == ContactScopeRoleExternal {
		return QueryContactRequestsResult{Items: []*ContactRequestRecord{}, Total: 0}, nil
	}
	b := &queryBuilder{}
	conditions := make([]string, 0, 3)
	switch {
	case s.workspaceID == "":
		callerExpr := b.add(s.userID)
		conditions = append(conditions, fmt.Sprintf(`(
			(user_contact_requests.workspace_id IS NULL AND (
				user_contact_requests.requester_id = %s
				OR user_contact_requests.addressee_id = %s
			))
			OR (user_contact_requests.workspace_id IS NOT NULL
				AND user_contact_requests.addressee_id = %s)
		)`, callerExpr, callerExpr, callerExpr))
	case role == ContactScopeRoleMember:
		conditions = append(conditions,
			"user_contact_requests.workspace_id = "+b.add(s.workspaceID),
			"user_contact_requests.requester_id = "+b.add(s.userID))
	}
	switch direction {
	case "incoming":
		conditions = append(conditions, "user_contact_requests.addressee_id = "+b.add(s.userID))
	case "outgoing":
		conditions = append(conditions, "user_contact_requests.requester_id = "+b.add(s.userID))
	}
	if params.Status != nil {
		conditions = append(conditions, "user_contact_requests.status = "+b.add(*params.Status))
	}
	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT count(*) FROM user_contact_requests WHERE %s`, where,
	), b.args...).Scan(&total); err != nil {
		return QueryContactRequestsResult{}, mapDBError("count contact requests", ctx, err)
	}
	args := append([]any(nil), b.args...)
	limitExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, pageSize)
	offsetExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, offset)
	query := fmt.Sprintf(
		`SELECT %s FROM user_contact_requests WHERE %s
		 ORDER BY user_contact_requests.created_at DESC, user_contact_requests.id ASC
		 LIMIT %s OFFSET %s`, contactRequestColumns, where, limitExpr, offsetExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return QueryContactRequestsResult{}, mapDBError("query contact requests", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ContactRequestRecord, 0)
	for rows.Next() {
		rec, scanErr := scanContactRequest(rows)
		if scanErr != nil {
			return QueryContactRequestsResult{}, mapDBError("scan contact request row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryContactRequestsResult{}, mapDBError("iterate contact request rows", ctx, err)
	}
	return QueryContactRequestsResult{Items: items, Total: total}, nil
}

func (s *ContactStore) requirePendingRequestByParty(
	ctx context.Context,
	tx *sql.Tx,
	op, requestID, partyField string,
) (*ContactRequestRecord, error) {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return nil, invalidInputError(op, "request id is required")
	}
	request, err := scanContactRequest(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM user_contact_requests
		WHERE user_contact_requests.id::text = $1
		FOR UPDATE`, contactRequestColumns), requestID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, contactNotFoundError(op, ErrContactRequestNotFound, "contact request not found")
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if partyField == "addressee" && request.AddresseeID != s.userID {
		return nil, contactNotFoundError(op, ErrContactRequestNotFound, "contact request not found")
	}
	if partyField == "requester" && request.RequesterID != s.userID {
		return nil, contactNotFoundError(op, ErrContactRequestNotFound, "contact request not found")
	}
	if request.Status != string(core.ContactRequestStatusPending) {
		return nil, contactStateError(op, ErrContactRequestNotPending, "contact request is not pending")
	}
	return request, nil
}

// AcceptContactRequest accepts a pending incoming request and creates mutual
// contact entries in the request's workspace scope (or personal when nil). A
// workspace invitation is answered by its addressee from the personal space.
func (s *ContactStore) AcceptContactRequest(ctx context.Context, requestID string) (*ContactRequestRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("accept contact request", ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin accept contact request transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	request, err := s.requirePendingRequestByParty(ctx, tx, "accept contact request", requestID, "addressee")
	if err != nil {
		return nil, err
	}
	workspaceID := ""
	if request.WorkspaceID != nil {
		workspaceID = *request.WorkspaceID
		requesterMember, memberErr := s.isActiveMember(ctx, tx, workspaceID, request.RequesterID)
		if memberErr != nil {
			return nil, memberErr
		}
		if !requesterMember {
			return nil, contactNotFoundError(
				"accept contact request", ErrContactRequestNotFound, "contact request not found")
		}
		addresseeMember, memberErr := s.isActiveMember(ctx, tx, workspaceID, s.userID)
		if memberErr != nil {
			return nil, memberErr
		}
		if addresseeMember {
			return nil, contactMemberConflictError(
				"accept contact request", "already a member of this workspace")
		}
	}
	if err := s.lockContactPairFor(
		ctx, tx, "accept contact request", request.RequesterID, workspaceID); err != nil {
		return nil, err
	}
	updated, err := s.acceptRequestTx(ctx, tx, "accept contact request", request)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit accept contact request", ctx, err)
	}
	return updated, nil
}

// DeclineContactRequest declines a pending incoming request. A workspace
// invitation may be declined from the personal space.
func (s *ContactStore) DeclineContactRequest(ctx context.Context, requestID string) (*ContactRequestRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("decline contact request", ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin decline contact request transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	request, err := s.requirePendingRequestByParty(ctx, tx, "decline contact request", requestID, "addressee")
	if err != nil {
		return nil, err
	}
	now := s.now()
	updated, err := scanContactRequest(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE user_contact_requests
		SET status = 'declined', responded_at = $1, updated_at = $1
		WHERE id = $2::uuid AND status = 'pending'
		RETURNING %s`, contactRequestColumns), now, request.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, contactStateError("decline contact request", ErrContactRequestNotPending, "contact request is not pending")
	}
	if err != nil {
		return nil, mapDBError("decline contact request", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit decline contact request", ctx, err)
	}
	return updated, nil
}

// CancelContactRequest cancels a pending outgoing request.
func (s *ContactStore) CancelContactRequest(ctx context.Context, requestID string) (*ContactRequestRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("cancel contact request", ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin cancel contact request transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	request, err := s.requirePendingRequestByParty(ctx, tx, "cancel contact request", requestID, "requester")
	if err != nil {
		return nil, err
	}
	now := s.now()
	updated, err := scanContactRequest(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE user_contact_requests
		SET status = 'cancelled', responded_at = $1, updated_at = $1
		WHERE id = $2::uuid AND status = 'pending'
		RETURNING %s`, contactRequestColumns), now, request.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, contactStateError("cancel contact request", ErrContactRequestNotPending, "contact request is not pending")
	}
	if err != nil {
		return nil, mapDBError("cancel contact request", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit cancel contact request", ctx, err)
	}
	return updated, nil
}
