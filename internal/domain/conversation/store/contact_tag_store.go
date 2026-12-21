package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

func (s *ContactStore) contactTagByID(ctx context.Context, q dbTX, op, tagID string) (*ContactTagRecord, error) {
	if strings.TrimSpace(tagID) == "" {
		return nil, nil
	}
	b := &queryBuilder{}
	idExpr := b.add(tagID)
	userExpr := b.add(s.userID)
	query := fmt.Sprintf(
		`SELECT %s FROM user_contact_tags WHERE user_contact_tags.id::text = %s AND user_contact_tags.user_id = %s LIMIT 1`,
		contactTagColumns, idExpr, userExpr,
	)
	rec, err := scanContactTag(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// CreateContactTag inserts one personal tag owned by the caller. Names are
// unique per user.
func (s *ContactStore) CreateContactTag(ctx context.Context, input CreateContactTagInput) (*ContactTagRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("create contact tag", ctx); err != nil {
		return nil, err
	}
	name, ok := core.NormalizeContactTagName(input.Name)
	if !ok {
		return nil, invalidInputError("create contact tag", "tag name is required and must not exceed maximum length")
	}
	color, ok := core.NormalizeContactTagColor(input.Color)
	if !ok {
		return nil, invalidInputError("create contact tag", "tag color exceeds maximum length")
	}
	sortOrder := 0
	if input.SortOrder != nil {
		sortOrder = *input.SortOrder
	}
	now := s.now()
	row := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO user_contact_tags (
			user_id, name, color, sort_order, accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $5, $5)
		RETURNING %s`, contactTagColumns),
		s.userID, name, nullableStringArg(color), sortOrder, now,
	)
	rec, err := scanContactTag(row)
	if err != nil {
		return nil, mapDBError("create contact tag", ctx, err)
	}
	return rec, nil
}

// FindContactTag returns one caller-owned tag or (nil, nil).
func (s *ContactStore) FindContactTag(ctx context.Context, tagID string) (*ContactTagRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("find contact tag", ctx); err != nil {
		return nil, err
	}
	return s.contactTagByID(ctx, s.db, "find contact tag", strings.TrimSpace(tagID))
}

// QueryContactTags lists caller-owned tags ordered by sort_order, created_at
// and id with pagination.
func (s *ContactStore) QueryContactTags(ctx context.Context, current, pageSize int) ([]*ContactTagRecord, int64, error) {
	if err := s.requireUser(); err != nil {
		return nil, 0, err
	}
	if err := contextError("query contact tags", ctx); err != nil {
		return nil, 0, err
	}
	limit, offset, err := s.normalizePagination("query contact tags", current, pageSize)
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM user_contact_tags WHERE user_id = $1`, s.userID,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError("count contact tags", ctx, err)
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM user_contact_tags WHERE user_id = $1
		ORDER BY sort_order ASC, created_at ASC, id ASC
		LIMIT $2 OFFSET $3`, contactTagColumns), s.userID, limit, offset)
	if err != nil {
		return nil, 0, mapDBError("query contact tags", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ContactTagRecord, 0)
	for rows.Next() {
		rec, scanErr := scanContactTag(rows)
		if scanErr != nil {
			return nil, 0, mapDBError("scan contact tag row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError("iterate contact tag rows", ctx, err)
	}
	return items, total, nil
}

// UpdateContactTag applies a partial update to one caller-owned tag.
func (s *ContactStore) UpdateContactTag(ctx context.Context, tagID string, patch ContactTagUpdate) (*ContactTagRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("update contact tag", ctx); err != nil {
		return nil, err
	}
	tagID = strings.TrimSpace(tagID)
	if tagID == "" {
		return nil, invalidInputError("update contact tag", "tag id is required")
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 4)
	if patch.Name.Set {
		name, ok := core.NormalizeContactTagName(patch.Name.Value)
		if !ok {
			return nil, invalidInputError("update contact tag", "tag name is required and must not exceed maximum length")
		}
		sets = append(sets, "name = "+b.add(name))
	}
	if patch.Color.Set {
		color, ok := core.NormalizeContactTagColor(patch.Color.Value)
		if !ok {
			return nil, invalidInputError("update contact tag", "tag color exceeds maximum length")
		}
		sets = append(sets, "color = "+b.add(nullableStringArg(color)))
	}
	if patch.SortOrder.Set {
		sets = append(sets, "sort_order = "+b.add(patch.SortOrder.Value))
	}
	sets = append(sets, "updated_at = "+b.add(s.now()))
	idExpr := b.add(tagID)
	userExpr := b.add(s.userID)
	query := fmt.Sprintf(
		`UPDATE user_contact_tags SET %s WHERE id::text = %s AND user_id = %s RETURNING %s`,
		strings.Join(sets, ", "), idExpr, userExpr, contactTagColumns,
	)
	rec, err := scanContactTag(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("update contact tag", ctx, err)
	}
	return rec, nil
}

// DeleteContactTag removes one caller-owned tag; assignments cascade.
func (s *ContactStore) DeleteContactTag(ctx context.Context, tagID string) (int64, error) {
	if err := s.requireUser(); err != nil {
		return 0, err
	}
	if err := contextError("delete contact tag", ctx); err != nil {
		return 0, err
	}
	tagID = strings.TrimSpace(tagID)
	if tagID == "" {
		return 0, invalidInputError("delete contact tag", "tag id is required")
	}
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM user_contact_tags WHERE id::text = $1 AND user_id = $2`, tagID, s.userID)
	if err != nil {
		return 0, mapDBError("delete contact tag", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete contact tag rows affected", ctx, err)
	}
	return affected, nil
}

// AssignContactTag assigns one caller-owned tag to one caller-owned contact in
// caller scope. Cross-scope contacts or foreign tags surface as NotFound.
func (s *ContactStore) AssignContactTag(ctx context.Context, tagID, contactID string) (*ContactTagAssignmentRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("assign contact tag", ctx); err != nil {
		return nil, err
	}
	tagID = strings.TrimSpace(tagID)
	contactID = strings.TrimSpace(contactID)
	if tagID == "" || contactID == "" {
		return nil, invalidInputError("assign contact tag", "tag id and contact id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin assign contact tag transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	tag, err := s.contactTagByID(ctx, tx, "assign contact tag", tagID)
	if err != nil {
		return nil, err
	}
	if tag == nil {
		return nil, contactNotFoundError("assign contact tag", ErrContactTagNotFound, "contact tag not found")
	}
	contact, err := s.contactByID(ctx, tx, "assign contact tag", contactID)
	if err != nil {
		return nil, err
	}
	if contact == nil {
		return nil, contactNotFoundError("assign contact tag", ErrContactNotFound, "contact not found")
	}
	now := s.now()
	row := tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO user_contact_tag_assignments (
			tag_id, contact_id, user_id, accessed_at, created_at, updated_at
		) VALUES ($1::uuid, $2::uuid, $3, $4, $4, $4)
		RETURNING %s`, contactTagAssignmentColumns),
		tag.ID, contact.ID, s.userID, now,
	)
	rec, err := scanContactTagAssignment(row)
	if err != nil {
		return nil, mapDBError("assign contact tag", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit assign contact tag", ctx, err)
	}
	return rec, nil
}

// UnassignContactTag removes one tag assignment from a caller-owned contact in
// caller scope.
func (s *ContactStore) UnassignContactTag(ctx context.Context, tagID, contactID string) (int64, error) {
	if err := s.requireUser(); err != nil {
		return 0, err
	}
	if err := contextError("unassign contact tag", ctx); err != nil {
		return 0, err
	}
	tagID = strings.TrimSpace(tagID)
	contactID = strings.TrimSpace(contactID)
	if tagID == "" || contactID == "" {
		return 0, invalidInputError("unassign contact tag", "tag id and contact id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin unassign contact tag transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	tag, err := s.contactTagByID(ctx, tx, "unassign contact tag", tagID)
	if err != nil {
		return 0, err
	}
	if tag == nil {
		return 0, contactNotFoundError("unassign contact tag", ErrContactTagNotFound, "contact tag not found")
	}
	contact, err := s.contactByID(ctx, tx, "unassign contact tag", contactID)
	if err != nil {
		return 0, err
	}
	if contact == nil {
		return 0, contactNotFoundError("unassign contact tag", ErrContactNotFound, "contact not found")
	}
	result, err := tx.ExecContext(ctx, `
		DELETE FROM user_contact_tag_assignments
		WHERE tag_id::text = $1 AND contact_id::text = $2 AND user_id = $3`,
		tag.ID, contact.ID, s.userID)
	if err != nil {
		return 0, mapDBError("unassign contact tag", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("unassign contact tag rows affected", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit unassign contact tag", ctx, err)
	}
	return affected, nil
}

// ListTagsForContact returns the caller-owned tags assigned to one visible
// contact.
func (s *ContactStore) ListTagsForContact(ctx context.Context, contactID string) ([]*ContactTagRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("list tags for contact", ctx); err != nil {
		return nil, err
	}
	contactID = strings.TrimSpace(contactID)
	if contactID == "" {
		return nil, invalidInputError("list tags for contact", "contact id is required")
	}
	contact, err := s.contactByID(ctx, s.db, "list tags for contact", contactID)
	if err != nil {
		return nil, err
	}
	if contact == nil {
		return nil, contactNotFoundError("list tags for contact", ErrContactNotFound, "contact not found")
	}
	b := &queryBuilder{}
	contactExpr := b.add(contact.ID)
	assignUser := b.add(s.userID)
	tagUser := b.add(s.userID)
	query := fmt.Sprintf(`
		SELECT user_contact_tags.id::text, user_contact_tags.user_id, user_contact_tags.name,
			user_contact_tags.color, user_contact_tags.sort_order,
			user_contact_tags.accessed_at, user_contact_tags.created_at, user_contact_tags.updated_at
		FROM user_contact_tags
		INNER JOIN user_contact_tag_assignments cta ON cta.tag_id = user_contact_tags.id
		WHERE cta.contact_id::text = %s AND cta.user_id = %s AND user_contact_tags.user_id = %s
		ORDER BY user_contact_tags.sort_order ASC, user_contact_tags.created_at ASC, user_contact_tags.id ASC`,
		contactExpr, assignUser, tagUser)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("list tags for contact", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ContactTagRecord, 0)
	for rows.Next() {
		rec, scanErr := scanContactTag(rows)
		if scanErr != nil {
			return nil, mapDBError("scan contact tag row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate contact tag rows", ctx, err)
	}
	return items, nil
}

// ListTagContacts lists contacts carrying one caller-owned tag in caller
// contact scope, newest-created first with pagination.
func (s *ContactStore) ListTagContacts(ctx context.Context, tagID string, current, pageSize int) (QueryContactsResult, error) {
	if err := s.requireUser(); err != nil {
		return QueryContactsResult{}, err
	}
	if err := contextError("list tag contacts", ctx); err != nil {
		return QueryContactsResult{}, err
	}
	tagID = strings.TrimSpace(tagID)
	if tagID == "" {
		return QueryContactsResult{}, invalidInputError("list tag contacts", "tag id is required")
	}
	tag, err := s.contactTagByID(ctx, s.db, "list tag contacts", tagID)
	if err != nil {
		return QueryContactsResult{}, err
	}
	if tag == nil {
		return QueryContactsResult{}, contactNotFoundError("list tag contacts", ErrContactTagNotFound, "contact tag not found")
	}
	limit, offset, err := s.normalizePagination("list tag contacts", current, pageSize)
	if err != nil {
		return QueryContactsResult{}, err
	}
	b := &queryBuilder{}
	conditions := []string{s.contactOwnerScopeSQL(b, "user_contacts")}
	tagExpr := b.add(tag.ID)
	assignUser := b.add(s.userID)
	conditions = append(conditions, fmt.Sprintf(
		`EXISTS (SELECT 1 FROM user_contact_tag_assignments cta
			WHERE cta.contact_id = user_contacts.id AND cta.tag_id::text = %s AND cta.user_id = %s)`,
		tagExpr, assignUser,
	))
	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT count(*) FROM user_contacts WHERE %s`, where,
	), b.args...).Scan(&total); err != nil {
		return QueryContactsResult{}, mapDBError("count tag contacts", ctx, err)
	}
	args := append([]any(nil), b.args...)
	limitExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, limit)
	offsetExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, offset)
	query := fmt.Sprintf(
		`SELECT %s FROM user_contacts WHERE %s
		 ORDER BY user_contacts.created_at DESC, user_contacts.id ASC
		 LIMIT %s OFFSET %s`, contactColumns, where, limitExpr, offsetExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return QueryContactsResult{}, mapDBError("list tag contacts", ctx, err)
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
