package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

func (s *ContactStore) workspaceIDOrNil() *string {
	if s == nil || s.workspaceID == "" {
		return nil
	}
	ws := s.workspaceID
	return &ws
}

func (s *ContactStore) contactByID(
	ctx context.Context,
	q dbTX,
	op, contactID string,
) (*ContactRecord, error) {
	if strings.TrimSpace(contactID) == "" {
		return nil, nil
	}
	b := &queryBuilder{}
	idExpr := b.add(contactID)
	scope := s.contactOwnerScopeSQL(b, "user_contacts")
	query := fmt.Sprintf(
		`SELECT %s FROM user_contacts WHERE user_contacts.id::text = %s AND %s LIMIT 1`,
		contactColumns, idExpr, scope,
	)
	rec, err := scanContact(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *ContactStore) validateUserReference(ctx context.Context, q dbTX, op, userID string) error {
	b := &queryBuilder{}
	idExpr := b.add(userID)
	var found int
	err := q.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT 1 FROM users WHERE id = %s`, idExpr), b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "user reference is missing")
	}
	if err != nil {
		return mapDBError(op+" validate user reference", ctx, err)
	}
	return nil
}

func (s *ContactStore) validateAgentReference(ctx context.Context, q dbTX, op, agentID string) error {
	b := &queryBuilder{}
	idExpr := b.add(agentID)
	var scope string
	if s.workspaceID == "" {
		user := b.add(s.userID)
		scope = fmt.Sprintf("(agents.user_id = %s AND agents.workspace_id IS NULL)", user)
	} else {
		ws := b.add(s.workspaceID)
		user := b.add(s.userID)
		scope = fmt.Sprintf(
			`(agents.workspace_id = %s AND (agents.visibility IS NULL OR agents.visibility = 'public' OR (agents.visibility IN ('private','owner') AND agents.user_id = %s)))`,
			ws, user,
		)
	}
	scope += " AND agents.deleted_at IS NULL AND agents.is_deleted IS NOT TRUE"
	var found int
	err := q.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT 1 FROM agents WHERE agents.id = %s AND %s`, idExpr, scope), b.args...,
	).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return referenceError(op, "agent reference is missing or outside scope")
	}
	if err != nil {
		return mapDBError(op+" validate agent reference", ctx, err)
	}
	return nil
}

func normalizeOptionalText(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// CreateContact inserts one address book entry owned by the caller in caller
// scope. User entries require an existing user and never allow self; agent
// entries require an agent visible in caller scope.
func (s *ContactStore) CreateContact(ctx context.Context, input CreateContactInput) (*ContactRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("create contact", ctx); err != nil {
		return nil, err
	}
	contactType := strings.TrimSpace(input.Type)
	if !core.IsValidContactType(contactType) {
		return nil, invalidInputError("create contact", "contact type must be user or agent")
	}
	remark, ok := core.NormalizeContactRemark(input.Remark)
	if !ok {
		return nil, invalidInputError("create contact", "remark exceeds maximum length")
	}
	description := normalizeOptionalText(input.Description)
	contactUserID := trimOptionalString(input.ContactUserID)
	agentID := trimOptionalString(input.AgentID)
	switch contactType {
	case string(core.ContactTypeUser):
		if contactUserID == nil {
			return nil, invalidInputError("create contact", "contact user id is required for user contacts")
		}
		if agentID != nil {
			return nil, invalidInputError("create contact", "agent id is not allowed for user contacts")
		}
		if *contactUserID == s.userID {
			return nil, invalidInputError("create contact", "cannot add yourself as a contact")
		}
	case string(core.ContactTypeAgent):
		if agentID == nil {
			return nil, invalidInputError("create contact", "agent id is required for agent contacts")
		}
		if contactUserID != nil {
			return nil, invalidInputError("create contact", "contact user id is not allowed for agent contacts")
		}
	}
	phonesArg, err := encodePhonesArg(input.Phones)
	if err != nil {
		return nil, invalidInputError("create contact", err.Error())
	}
	metadataArg, err := encodeJSONObjectArg(input.Metadata)
	if err != nil {
		return nil, invalidInputError("create contact", err.Error())
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create contact transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if contactType == string(core.ContactTypeUser) {
		if err := s.validateUserReference(ctx, tx, "create contact", *contactUserID); err != nil {
			return nil, err
		}
	} else {
		if err := s.validateAgentReference(ctx, tx, "create contact", *agentID); err != nil {
			return nil, err
		}
	}
	now := s.now()
	row := tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO user_contacts (
			user_id, workspace_id, type, contact_user_id, agent_id, remark,
			description, phones, metadata, accessed_at, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7,
			CASE WHEN $8::text IS NULL THEN NULL::text[]
				ELSE ARRAY(SELECT jsonb_array_elements_text($8::jsonb)) END,
			$9::jsonb, $10, $10, $10
		) RETURNING %s`, contactColumns),
		s.userID, nullableStringArg(s.workspaceIDOrNil()), contactType,
		nullableStringArg(contactUserID), nullableStringArg(agentID),
		nullableStringArg(remark), nullableStringArg(description),
		phonesArg, metadataArg, now,
	)
	rec, err := scanContact(row)
	if err != nil {
		return nil, mapDBError("create contact", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create contact", ctx, err)
	}
	return rec, nil
}

// FindContact returns one caller-owned contact in caller scope or (nil, nil).
func (s *ContactStore) FindContact(ctx context.Context, contactID string) (*ContactRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("find contact", ctx); err != nil {
		return nil, err
	}
	contactID = strings.TrimSpace(contactID)
	if contactID == "" {
		return nil, nil
	}
	return s.contactByID(ctx, s.db, "find contact", contactID)
}

// UpdateContact applies a partial update to one caller-owned contact.
// An empty patch still advances updated_at.
func (s *ContactStore) UpdateContact(ctx context.Context, contactID string, patch ContactUpdate) (*ContactRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("update contact", ctx); err != nil {
		return nil, err
	}
	contactID = strings.TrimSpace(contactID)
	if contactID == "" {
		return nil, invalidInputError("update contact", "contact id is required")
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 5)
	if patch.Remark.Set {
		var value *string
		if patch.Remark.Value != nil {
			normalized, ok := core.NormalizeContactRemark(patch.Remark.Value)
			if !ok {
				return nil, invalidInputError("update contact", "remark exceeds maximum length")
			}
			value = normalized
		}
		sets = append(sets, "remark = "+b.add(nullableStringArg(value)))
	}
	if patch.Description.Set {
		sets = append(sets, "description = "+b.add(nullableStringArg(normalizeOptionalText(patch.Description.Value))))
	}
	if patch.Phones.Set {
		if patch.Phones.Value == nil {
			sets = append(sets, "phones = NULL")
		} else {
			encoded, err := encodePhonesArg(patch.Phones.Value)
			if err != nil {
				return nil, invalidInputError("update contact", err.Error())
			}
			placeholder := b.add(encoded)
			sets = append(sets, fmt.Sprintf(
				"phones = ARRAY(SELECT jsonb_array_elements_text(%s::jsonb))", placeholder,
			))
		}
	}
	if patch.Metadata.Set {
		if patch.Metadata.Value == nil {
			sets = append(sets, "metadata = NULL")
		} else {
			encoded, err := encodeJSONObjectArg(patch.Metadata.Value)
			if err != nil {
				return nil, invalidInputError("update contact", err.Error())
			}
			sets = append(sets, "metadata = "+b.add(encoded)+"::jsonb")
		}
	}
	sets = append(sets, "updated_at = "+b.add(s.now()))
	idExpr := b.add(contactID)
	scope := s.contactOwnerScopeSQL(b, "user_contacts")
	query := fmt.Sprintf(
		`UPDATE user_contacts SET %s WHERE user_contacts.id::text = %s AND %s RETURNING %s`,
		strings.Join(sets, ", "), idExpr, scope, contactColumns,
	)
	rec, err := scanContact(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("update contact", ctx, err)
	}
	return rec, nil
}

// DeleteContact removes one caller-owned contact; tag assignments cascade.
func (s *ContactStore) DeleteContact(ctx context.Context, contactID string) (int64, error) {
	if err := s.requireUser(); err != nil {
		return 0, err
	}
	if err := contextError("delete contact", ctx); err != nil {
		return 0, err
	}
	contactID = strings.TrimSpace(contactID)
	if contactID == "" {
		return 0, invalidInputError("delete contact", "contact id is required")
	}
	b := &queryBuilder{}
	idExpr := b.add(contactID)
	scope := s.contactOwnerScopeSQL(b, "user_contacts")
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM user_contacts WHERE user_contacts.id::text = %s AND %s`, idExpr, scope,
	), b.args...)
	if err != nil {
		return 0, mapDBError("delete contact", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete contact rows affected", ctx, err)
	}
	return affected, nil
}

// QueryContacts lists caller-owned contacts in caller scope with optional
// type/tag/query filters and pagination, newest-created first.
func (s *ContactStore) QueryContacts(ctx context.Context, params QueryContactsParams) (QueryContactsResult, error) {
	if err := s.requireUser(); err != nil {
		return QueryContactsResult{}, err
	}
	if err := contextError("query contacts", ctx); err != nil {
		return QueryContactsResult{}, err
	}
	if params.Type != nil && !core.IsValidContactType(*params.Type) {
		return QueryContactsResult{}, invalidInputError("query contacts", "contact type must be user or agent")
	}
	pageSize, offset, err := s.normalizePagination("query contacts", params.Current, params.PageSize)
	if err != nil {
		return QueryContactsResult{}, err
	}
	b := &queryBuilder{}
	conditions := []string{s.contactOwnerScopeSQL(b, "user_contacts")}
	if params.Type != nil {
		conditions = append(conditions, "user_contacts.type = "+b.add(*params.Type))
	}
	if params.TagID != nil && strings.TrimSpace(*params.TagID) != "" {
		tagID := strings.TrimSpace(*params.TagID)
		tagExpr := b.add(tagID)
		userExpr := b.add(s.userID)
		conditions = append(conditions, fmt.Sprintf(
			`EXISTS (SELECT 1 FROM user_contact_tag_assignments cta
				JOIN user_contact_tags t ON t.id = cta.tag_id
				WHERE cta.contact_id = user_contacts.id AND cta.tag_id::text = %s
					AND cta.user_id = %s AND t.user_id = %s)`,
			tagExpr, userExpr, userExpr,
		))
	}
	if params.Query != nil && strings.TrimSpace(*params.Query) != "" {
		pattern := "%" + strings.TrimSpace(*params.Query) + "%"
		patternExpr := b.add(pattern)
		conditions = append(conditions, fmt.Sprintf(
			`(COALESCE(user_contacts.remark, '') ILIKE %s
				OR COALESCE(user_contacts.description, '') ILIKE %s
				OR COALESCE(user_contacts.contact_user_id, '') ILIKE %s
				OR COALESCE(user_contacts.agent_id, '') ILIKE %s)`,
			patternExpr, patternExpr, patternExpr, patternExpr,
		))
	}
	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT count(*) FROM user_contacts WHERE %s`, where,
	), b.args...).Scan(&total); err != nil {
		return QueryContactsResult{}, mapDBError("count contacts", ctx, err)
	}
	args := append([]any(nil), b.args...)
	limitExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, pageSize)
	offsetExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, offset)
	query := fmt.Sprintf(
		`SELECT %s FROM user_contacts WHERE %s
		 ORDER BY user_contacts.created_at DESC, user_contacts.id ASC
		 LIMIT %s OFFSET %s`, contactColumns, where, limitExpr, offsetExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return QueryContactsResult{}, mapDBError("query contacts", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ContactRecord, 0)
	for rows.Next() {
		rec, scanErr := scanContact(rows)
		if scanErr != nil {
			return QueryContactsResult{}, mapDBError("scan contact row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryContactsResult{}, mapDBError("iterate contact rows", ctx, err)
	}
	return QueryContactsResult{Items: items, Total: total}, nil
}
