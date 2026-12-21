package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

// AppendAudit appends one immutable channel audit row. Requires the caller to
// be an active owner/admin member of the channel.
func (s *ChannelStore) AppendAudit(
	ctx context.Context,
	input AppendChannelAuditInput,
) (*ChannelAuditRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("append channel audit", ctx); err != nil {
		return nil, err
	}
	if err := s.requireWorkspaceWriteAccess(ctx, s.db, "append channel audit"); err != nil {
		return nil, err
	}
	channelID := strings.TrimSpace(input.ChannelID)
	event := strings.TrimSpace(input.Event)
	targetID := strings.TrimSpace(input.TargetID)
	if channelID == "" || event == "" || targetID == "" {
		return nil, invalidInputError("append channel audit", "channel id, event and target id are required")
	}
	details := input.Details
	if details == nil {
		details = map[string]any{}
	}
	detailsArg, err := encodeJSONObjectArg(details)
	if err != nil {
		return nil, invalidInputError("append channel audit", err.Error())
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin append channel audit transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	_, callerMember, err := s.requireChannelAccess(ctx, tx, "append channel audit", channelID)
	if err != nil {
		return nil, err
	}
	role := ""
	if callerMember.Role != nil {
		role = *callerMember.Role
	}
	if !core.CanManageChannel(role) {
		return nil, channelForbiddenError("append channel audit", "channel owner or admin role required")
	}
	now := s.now()
	rec, err := scanChannelAudit(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO channel_audit (channel_id, event, target_id, details, created_at)
		VALUES ($1, $2, $3, $4::jsonb, $5)
		RETURNING %s`, channelAuditColumns),
		channelID, event, targetID, detailsArg, now,
	))
	if err != nil {
		return nil, mapDBError("append channel audit", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit append channel audit", ctx, err)
	}
	return rec, nil
}

// QueryAudit lists audit events of a visible channel newest-first with
// optional event/target filters and pagination.
func (s *ChannelStore) QueryAudit(
	ctx context.Context,
	params QueryChannelAuditParams,
) (QueryChannelAuditResult, error) {
	if s == nil || s.db == nil {
		return QueryChannelAuditResult{}, ErrNilDB
	}
	if err := contextError("query channel audit", ctx); err != nil {
		return QueryChannelAuditResult{}, err
	}
	channelID := strings.TrimSpace(params.ChannelID)
	if channelID == "" {
		return QueryChannelAuditResult{}, invalidInputError("query channel audit", "channel id is required")
	}
	current, pageSize := params.Current, params.PageSize
	if pageSize == 0 {
		pageSize = DefaultChannelOpsPageSize
	}
	if current < 0 || pageSize < 0 {
		return QueryChannelAuditResult{}, invalidInputError("query channel audit", "negative pagination values")
	}
	offset := current * pageSize
	if offset < 0 {
		return QueryChannelAuditResult{}, invalidInputError("query channel audit", "pagination offset overflow")
	}
	if _, _, err := s.requireChannelAccess(ctx, s.db, "query channel audit", channelID); err != nil {
		return QueryChannelAuditResult{}, err
	}
	b := &queryBuilder{}
	conditions := []string{"channel_id = " + b.add(channelID)}
	if params.Event != nil && strings.TrimSpace(*params.Event) != "" {
		conditions = append(conditions, "event = "+b.add(strings.TrimSpace(*params.Event)))
	}
	if params.TargetID != nil && strings.TrimSpace(*params.TargetID) != "" {
		conditions = append(conditions, "target_id = "+b.add(strings.TrimSpace(*params.TargetID)))
	}
	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) FROM channel_audit WHERE %s`, where), b.args...,
	).Scan(&total); err != nil {
		return QueryChannelAuditResult{}, mapDBError("count channel audit", ctx, err)
	}
	args := append([]any(nil), b.args...)
	limitExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, pageSize)
	offsetExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, offset)
	query := fmt.Sprintf(
		`SELECT %s FROM channel_audit WHERE %s ORDER BY created_at DESC, id ASC LIMIT %s OFFSET %s`,
		channelAuditColumns, where, limitExpr, offsetExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return QueryChannelAuditResult{}, mapDBError("query channel audit", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*ChannelAuditRecord, 0)
	for rows.Next() {
		rec, scanErr := scanChannelAudit(rows)
		if scanErr != nil {
			return QueryChannelAuditResult{}, mapDBError("scan channel audit row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryChannelAuditResult{}, mapDBError("iterate channel audit rows", ctx, err)
	}
	return QueryChannelAuditResult{Items: items, Total: total}, nil
}
