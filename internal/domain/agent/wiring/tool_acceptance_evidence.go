package wiring

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

// AcceptanceEvidenceAdapterOption customizes AcceptanceEvidenceAdapter.
type AcceptanceEvidenceAdapterOption func(*AcceptanceEvidenceAdapter)

// WithAcceptanceEvidenceClock overrides the clock used for recorded evidence.
func WithAcceptanceEvidenceClock(now func() time.Time) AcceptanceEvidenceAdapterOption {
	return func(a *AcceptanceEvidenceAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// AcceptanceEvidenceAdapter implements tools.AcceptanceEvidencePort over
// agent_operations, verify_runs, verify_check_results, verify_evidence and the
// scoped documents/files tables.
type AcceptanceEvidenceAdapter struct {
	db  *sql.DB
	now func() time.Time
}

var _ tools.AcceptanceEvidencePort = (*AcceptanceEvidenceAdapter)(nil)

// NewAcceptanceEvidenceAdapter builds the real acceptance-evidence tool port.
func NewAcceptanceEvidenceAdapter(db *sql.DB, opts ...AcceptanceEvidenceAdapterOption) *AcceptanceEvidenceAdapter {
	adapter := &AcceptanceEvidenceAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *AcceptanceEvidenceAdapter) ready() error {
	if a == nil || a.db == nil {
		return tools.ErrUnavailable
	}
	return nil
}

// verifyEvidenceAdapterHelpers reuse resolveRunOperationID and loadRunByOperation
// from VerifyAdapter.
func (a *AcceptanceEvidenceAdapter) resolveRunOperationID(
	ctx context.Context,
	scope tools.Scope,
) (*operationRow, string, error) {
	operation, err := loadOperation(ctx, a.db, scope, scope.OperationID)
	if err != nil {
		return nil, "", err
	}
	target := operation.ID
	if operation.ParentOperationID != nil && strings.TrimSpace(*operation.ParentOperationID) != "" {
		parent := strings.TrimSpace(*operation.ParentOperationID)
		ownScope := scope
		ownScope.UserID = operation.UserID
		if operation.WorkspaceID != nil {
			ownScope.WorkspaceID = *operation.WorkspaceID
		} else {
			ownScope.WorkspaceID = ""
		}
		ownRun, runErr := (&VerifyAdapter{db: a.db}).loadRunByOperation(ctx, a.db, ownScope, operation.ID)
		if runErr != nil {
			return nil, "", runErr
		}
		if ownRun != nil {
			target = operation.ID
		} else {
			target = parent
		}
	}
	return operation, target, nil
}

func acceptanceRunScope(scope tools.Scope, operation *operationRow) tools.Scope {
	runScope := scope
	if operation != nil {
		runScope.UserID = operation.UserID
		if operation.WorkspaceID != nil {
			runScope.WorkspaceID = *operation.WorkspaceID
		} else {
			runScope.WorkspaceID = ""
		}
	}
	return runScope
}

func requiredEvidenceFromConfig(config map[string]any) []tools.AcceptanceRequiredEvidence {
	raw, ok := config["requiredEvidence"]
	if !ok || raw == nil {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var items []tools.AcceptanceRequiredEvidence
	if err := json.Unmarshal(encoded, &items); err != nil {
		return nil
	}
	return items
}

func (a *AcceptanceEvidenceAdapter) documentAccessible(
	ctx context.Context,
	scope tools.Scope,
	documentID string,
) (bool, error) {
	userID, workspaceID, err := agentScopeReady(scope)
	if err != nil {
		return false, err
	}
	query := `SELECT 1 FROM documents
		WHERE id = $1 AND NOT COALESCE(metadata ? 'agentShare', false)
			AND is_deleted IS NOT TRUE`
	args := []any{documentID}
	if workspaceID == "" {
		query += ` AND user_id = $2 AND workspace_id IS NULL`
		args = append(args, userID)
	} else {
		query += ` AND workspace_id = $2 AND (visibility IS NULL OR visibility = 'public' OR (visibility IN ('private', 'owner') AND user_id = $3))`
		args = append(args, workspaceID, userID)
	}
	query += ` LIMIT 1`
	var one int
	err = a.db.QueryRowContext(ctx, query, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError("check document access", ctx, err)
	}
	return true, nil
}

func (a *AcceptanceEvidenceAdapter) fileAccessible(
	ctx context.Context,
	scope tools.Scope,
	fileID string,
) (bool, error) {
	userID, workspaceID, err := agentScopeReady(scope)
	if err != nil {
		return false, err
	}
	query := `SELECT 1 FROM files
		WHERE id = $1 AND NOT COALESCE(metadata ? 'agentShare', false)`
	args := []any{fileID}
	if workspaceID == "" {
		query += ` AND user_id = $2 AND workspace_id IS NULL`
		args = append(args, userID)
	} else {
		query += ` AND workspace_id = $2 AND (visibility IS NULL OR visibility = 'public' OR (visibility IN ('private', 'owner') AND user_id = $3))`
		args = append(args, workspaceID, userID)
	}
	query += ` LIMIT 1`
	var one int
	err = a.db.QueryRowContext(ctx, query, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError("check file access", ctx, err)
	}
	return true, nil
}

func (a *AcceptanceEvidenceAdapter) submittedEvidenceCounts(
	ctx context.Context,
	run *verifyRunRow,
) (map[string]int, error) {
	counts := map[string]int{}
	rows, err := a.db.QueryContext(ctx, `
		SELECT vcr.check_item_id, count(*)
		FROM verify_evidence ve
		INNER JOIN verify_check_results vcr ON vcr.id = ve.check_result_id
		WHERE vcr.verify_run_id = $1::uuid AND vcr.user_id = $2
			AND vcr.workspace_id IS NOT DISTINCT FROM $3
		GROUP BY vcr.check_item_id`,
		run.ID, run.UserID, workspaceArgValue(run.WorkspaceID))
	if err != nil {
		return nil, mapDBError("count submitted evidence", ctx, err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			checkItemID string
			count       int
		)
		if scanErr := rows.Scan(&checkItemID, &count); scanErr != nil {
			return nil, mapDBError("scan submitted evidence", ctx, scanErr)
		}
		counts[checkItemID] = count
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate submitted evidence", ctx, err)
	}
	return counts, nil
}

// ListCriteria lists the criteria of the current verify run with evidence counts.
func (a *AcceptanceEvidenceAdapter) ListCriteria(
	ctx context.Context,
	scope tools.Scope,
) ([]tools.AcceptanceCriterion, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	ctx = normalizeContext(ctx)
	operation, runOperationID, err := a.resolveRunOperationID(ctx, scope)
	if err != nil {
		return nil, err
	}
	runScope := acceptanceRunScope(scope, operation)
	run, err := (&VerifyAdapter{db: a.db}).loadRunByOperation(ctx, a.db, runScope, runOperationID)
	if err != nil {
		return nil, err
	}
	if run == nil || len(run.Plan) == 0 {
		return []tools.AcceptanceCriterion{}, nil
	}
	counts, err := a.submittedEvidenceCounts(ctx, run)
	if err != nil {
		return nil, err
	}
	criteria := make([]tools.AcceptanceCriterion, 0, len(run.Plan))
	for _, item := range run.Plan {
		requiredEvidence := requiredEvidenceFromConfig(item.VerifierConfig)
		criteria = append(criteria, tools.AcceptanceCriterion{
			ID:                item.ID,
			Index:             item.Index,
			Required:          item.Required,
			Title:             item.Title,
			RequiredEvidence:  requiredEvidence,
			SubmittedEvidence: counts[item.ID],
		})
	}
	return criteria, nil
}

func findPlanItem(run *verifyRunRow, checkItemID string) (*verifyPlanItem, bool) {
	for index := range run.Plan {
		if run.Plan[index].ID == checkItemID {
			return &run.Plan[index], true
		}
	}
	return nil, false
}

func (a *AcceptanceEvidenceAdapter) upsertCheckResult(
	ctx context.Context,
	run *verifyRunRow,
	item *verifyPlanItem,
	status string,
) (string, error) {
	var sourceCriterionID any
	if raw, ok := item.Raw["sourceCriterionId"].(string); ok && strings.TrimSpace(raw) != "" {
		sourceCriterionID = strings.TrimSpace(raw)
	}
	var resultID string
	err := a.db.QueryRowContext(ctx, `
		INSERT INTO verify_check_results (
			operation_id, user_id, workspace_id, check_item_id, check_item_title,
			required, check_item_index, verifier_type, status, verify_run_id,
			source_criterion_id, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::uuid, $11::uuid, $12)
		ON CONFLICT (verify_run_id, check_item_id) DO UPDATE SET
			check_item_title = EXCLUDED.check_item_title,
			required = EXCLUDED.required,
			check_item_index = EXCLUDED.check_item_index,
			verifier_type = EXCLUDED.verifier_type
		RETURNING id::text`,
		run.OperationID, run.UserID, workspaceArgValue(run.WorkspaceID),
		item.ID, item.Title, item.Required, item.Index, item.VerifierType,
		status, run.ID, sourceCriterionID, a.now().UTC(),
	).Scan(&resultID)
	if err != nil {
		return "", mapDBError("upsert verify check result", ctx, err)
	}
	return resultID, nil
}

// SubmitEvidence validates referenced documents/files and stores evidence rows
// for one criterion.
func (a *AcceptanceEvidenceAdapter) SubmitEvidence(
	ctx context.Context,
	scope tools.Scope,
	input tools.AcceptanceSubmitInput,
) (tools.AcceptanceSubmitResult, error) {
	if err := a.ready(); err != nil {
		return tools.AcceptanceSubmitResult{}, err
	}
	ctx = normalizeContext(ctx)
	checkItemID := strings.TrimSpace(input.CheckItemID)
	if checkItemID == "" || len(input.Evidence) == 0 {
		return tools.AcceptanceSubmitResult{}, tools.ErrInvalidInput
	}
	operation, runOperationID, err := a.resolveRunOperationID(ctx, scope)
	if err != nil {
		return tools.AcceptanceSubmitResult{}, err
	}
	runScope := acceptanceRunScope(scope, operation)
	run, err := (&VerifyAdapter{db: a.db}).loadRunByOperation(ctx, a.db, runScope, runOperationID)
	if err != nil {
		return tools.AcceptanceSubmitResult{}, err
	}
	if run == nil || len(run.Plan) == 0 {
		return tools.AcceptanceSubmitResult{}, tools.ErrNotFound
	}
	item, ok := findPlanItem(run, checkItemID)
	if !ok {
		return tools.AcceptanceSubmitResult{}, tools.ErrNotFound
	}
	for index, evidence := range input.Evidence {
		if evidence.Content == "" && evidence.DocumentID == "" && evidence.FileID == "" {
			return tools.AcceptanceSubmitResult{}, fmt.Errorf(
				"%w: evidence[%d] needs content, documentId or fileId", tools.ErrInvalidInput, index,
			)
		}
		if evidence.DocumentID != "" && evidence.FileID != "" {
			return tools.AcceptanceSubmitResult{}, fmt.Errorf(
				"%w: evidence[%d] references both documentId and fileId", tools.ErrInvalidInput, index,
			)
		}
		if evidence.DocumentID != "" {
			accessible, accessErr := a.documentAccessible(ctx, runScope, evidence.DocumentID)
			if accessErr != nil {
				return tools.AcceptanceSubmitResult{}, accessErr
			}
			if !accessible {
				return tools.AcceptanceSubmitResult{}, tools.ErrNotFound
			}
		}
		if evidence.FileID != "" {
			accessible, accessErr := a.fileAccessible(ctx, runScope, evidence.FileID)
			if accessErr != nil {
				return tools.AcceptanceSubmitResult{}, accessErr
			}
			if !accessible {
				return tools.AcceptanceSubmitResult{}, tools.ErrNotFound
			}
		}
	}
	checkResultID, err := a.upsertCheckResult(ctx, run, item, "pending")
	if err != nil {
		return tools.AcceptanceSubmitResult{}, err
	}
	for _, evidence := range input.Evidence {
		var descriptionArg any
		if evidence.Description != "" {
			descriptionArg = evidence.Description
		}
		var contentArg any
		if evidence.Content != "" {
			contentArg = evidence.Content
		}
		var documentArg any
		if evidence.DocumentID != "" {
			documentArg = evidence.DocumentID
		}
		var fileArg any
		if evidence.FileID != "" {
			fileArg = evidence.FileID
		}
		if _, err := a.db.ExecContext(ctx, `
			INSERT INTO verify_evidence (
				description, check_result_id, type, content, file_id, captured_by,
				captured_at, user_id, workspace_id, created_at, document_id
			) VALUES ($1, $2::uuid, $3, $4, $5, 'agent', $6, $7, $8, $9, $10)`,
			descriptionArg, checkResultID, evidence.Type, contentArg, fileArg,
			a.now().UTC(), run.UserID, workspaceArgValue(run.WorkspaceID), a.now().UTC(),
			documentArg,
		); err != nil {
			return tools.AcceptanceSubmitResult{}, mapDBError("insert verify evidence", ctx, err)
		}
	}
	return tools.AcceptanceSubmitResult{
		CheckItemTitle: item.Title,
		Recorded:       len(input.Evidence),
	}, nil
}

func disputeJSON(kind, reason string, evidenceIDs []string, filedAt time.Time) (string, error) {
	dispute := map[string]any{
		"filedAt": filedAt.UTC().Format(time.RFC3339),
		"kind":    kind,
		"reason":  reason,
	}
	if len(evidenceIDs) > 0 {
		dispute["evidenceIds"] = evidenceIDs
	}
	encoded, err := json.Marshal(dispute)
	if err != nil {
		return "", tools.ErrInvalidInput
	}
	return string(encoded), nil
}

// DisputeCriterion records a missed_evidence dispute; invalid_criterion
// arbitration requires the LLM panel and is deferred (fail closed).
func (a *AcceptanceEvidenceAdapter) DisputeCriterion(
	ctx context.Context,
	scope tools.Scope,
	input tools.AcceptanceDisputeInput,
) (tools.AcceptanceDisputeResult, error) {
	if err := a.ready(); err != nil {
		return tools.AcceptanceDisputeResult{}, err
	}
	ctx = normalizeContext(ctx)
	checkItemID := strings.TrimSpace(input.CheckItemID)
	reason := strings.TrimSpace(input.Reason)
	if checkItemID == "" || reason == "" {
		return tools.AcceptanceDisputeResult{}, tools.ErrInvalidInput
	}
	if input.Kind != "invalid_criterion" && input.Kind != "missed_evidence" {
		return tools.AcceptanceDisputeResult{}, tools.ErrInvalidInput
	}
	operation, runOperationID, err := a.resolveRunOperationID(ctx, scope)
	if err != nil {
		return tools.AcceptanceDisputeResult{}, err
	}
	runScope := acceptanceRunScope(scope, operation)
	run, err := (&VerifyAdapter{db: a.db}).loadRunByOperation(ctx, a.db, runScope, runOperationID)
	if err != nil {
		return tools.AcceptanceDisputeResult{}, err
	}
	if run == nil || len(run.Plan) == 0 {
		return tools.AcceptanceDisputeResult{}, tools.ErrNotFound
	}
	item, ok := findPlanItem(run, checkItemID)
	if !ok {
		return tools.AcceptanceDisputeResult{}, tools.ErrNotFound
	}
	if run.UserDecision != nil && strings.TrimSpace(*run.UserDecision) != "" ||
		(run.Status != nil && isSettledVerifyRunStatus(*run.Status)) {
		return tools.AcceptanceDisputeResult{
			Success: false,
			Message: "This round has already been judged, so a dispute can no longer change it.",
		}, nil
	}
	checkResultID, err := a.upsertCheckResult(ctx, run, item, "pending")
	if err != nil {
		return tools.AcceptanceDisputeResult{}, err
	}
	for _, evidenceID := range input.EvidenceIDs {
		evidenceID = strings.TrimSpace(evidenceID)
		if evidenceID == "" {
			continue
		}
		var one int
		err := a.db.QueryRowContext(ctx, `
			SELECT 1 FROM verify_evidence
			WHERE id::text = $1 AND check_result_id = $2::uuid
			LIMIT 1`, evidenceID, checkResultID).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return tools.AcceptanceDisputeResult{
				Success: false,
				Message: fmt.Sprintf(
					"Evidence %s is not attached to %q in this round. Submit it for this check first, then point at it.",
					evidenceID, item.Title,
				),
			}, nil
		}
		if err != nil {
			return tools.AcceptanceDisputeResult{}, mapDBError("lookup dispute evidence", ctx, err)
		}
	}
	if input.Kind == "invalid_criterion" {
		return tools.AcceptanceDisputeResult{
			Success: false,
			Message: "invalid_criterion disputes require the LLM arbitration panel, which is not wired in this adapter; no dispute was recorded.",
		}, nil
	}
	dispute, err := disputeJSON(input.Kind, reason, input.EvidenceIDs, a.now())
	if err != nil {
		return tools.AcceptanceDisputeResult{}, err
	}
	if _, err := a.db.ExecContext(ctx, `
		UPDATE verify_check_results
		SET metadata = jsonb_set(coalesce(metadata, '{}'::jsonb), '{dispute}', $2::jsonb)
		WHERE id = $1::uuid`, checkResultID, dispute); err != nil {
		return tools.AcceptanceDisputeResult{}, mapDBError("record criterion dispute", ctx, err)
	}
	return tools.AcceptanceDisputeResult{
		Success:   true,
		Message:   fmt.Sprintf("Recorded for %q. The Goal review of this delivery reads your note next to the check's evidence; the note alone does not pass the check.", item.Title),
		DisputeID: checkResultID,
	}, nil
}

func isSettledVerifyRunStatus(status string) bool {
	switch status {
	case "passed", "failed", "errored", "delivered", "accepted", "rejected", "canceled":
		return true
	default:
		return false
	}
}
