package wiring

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

// VerifyAdapterOption customizes VerifyAdapter.
type VerifyAdapterOption func(*VerifyAdapter)

// WithVerifyClock overrides the clock used for completion timestamps.
func WithVerifyClock(now func() time.Time) VerifyAdapterOption {
	return func(a *VerifyAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// VerifyAdapter implements tools.VerifyPort over agent_operations and the
// verify_runs / verify_check_results tables.
type VerifyAdapter struct {
	db  *sql.DB
	now func() time.Time
}

var _ tools.VerifyPort = (*VerifyAdapter)(nil)

// NewVerifyAdapter builds the real verify tool port over db.
func NewVerifyAdapter(db *sql.DB, opts ...VerifyAdapterOption) *VerifyAdapter {
	adapter := &VerifyAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *VerifyAdapter) ready() error {
	if a == nil || a.db == nil {
		return tools.ErrUnavailable
	}
	return nil
}

type verifyRunRow struct {
	ID              string
	OperationID     string
	UserID          string
	WorkspaceID     *string
	PlanRaw         []byte
	Plan            []verifyPlanItem
	Status          *string
	AcceptanceID    *string
	PlanConfirmedAt *time.Time
	UserDecision    *string
}

type verifyPlanItem struct {
	ID             string         `json:"id"`
	Index          int            `json:"index"`
	Required       bool           `json:"required"`
	Title          string         `json:"title"`
	VerifierType   string         `json:"verifierType"`
	VerifierConfig map[string]any `json:"verifierConfig"`
	Raw            map[string]any `json:"-"`
}

func parseVerifyPlan(raw []byte) []verifyPlanItem {
	if len(raw) == 0 {
		return nil
	}
	var generic []map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil
	}
	items := make([]verifyPlanItem, 0, len(generic))
	for _, entry := range generic {
		var item verifyPlanItem
		encoded, err := json.Marshal(entry)
		if err != nil {
			continue
		}
		if err := json.Unmarshal(encoded, &item); err != nil {
			continue
		}
		item.Raw = entry
		items = append(items, item)
	}
	return items
}

func (a *VerifyAdapter) loadRunByOperation(
	ctx context.Context,
	db queryer,
	scope tools.Scope,
	operationID string,
) (*verifyRunRow, error) {
	userID, workspaceID, err := agentScopeReady(scope)
	if err != nil {
		return nil, err
	}
	var workspaceArg any
	if workspaceID != "" {
		workspaceArg = workspaceID
	}
	var (
		row             verifyRunRow
		workspace       sql.NullString
		status          sql.NullString
		acceptanceID    sql.NullString
		planConfirmedAt sql.NullTime
		userDecision    sql.NullString
		operation       sql.NullString
		planRaw         []byte
	)
	err = db.QueryRowContext(ctx, `
		SELECT id::text, COALESCE(operation_id, ''), user_id, workspace_id,
			plan, status, acceptance_id::text, plan_confirmed_at, user_decision
		FROM verify_runs
		WHERE operation_id = $1 AND user_id = $2
			AND workspace_id IS NOT DISTINCT FROM $3
		ORDER BY created_at DESC
		LIMIT 1`, operationID, userID, workspaceArg).Scan(
		&row.ID, &operation, &row.UserID, &workspace, &planRaw, &status,
		&acceptanceID, &planConfirmedAt, &userDecision,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("load verify run", ctx, err)
	}
	row.OperationID = operation.String
	row.WorkspaceID = nullableString(workspace)
	row.PlanRaw = planRaw
	row.Plan = parseVerifyPlan(planRaw)
	row.Status = nullableString(status)
	row.AcceptanceID = nullableString(acceptanceID)
	row.PlanConfirmedAt = nullableTime(planConfirmedAt)
	row.UserDecision = nullableString(userDecision)
	return &row, nil
}

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func nullableTime(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	copied := value.Time
	return &copied
}

func (a *VerifyAdapter) resolveRunOperationID(
	ctx context.Context,
	scope tools.Scope,
	operationID string,
) (*operationRow, string, error) {
	operation, err := loadOperation(ctx, a.db, scope, operationID)
	if err != nil {
		return nil, "", err
	}
	target := operation.ID
	if operation.ParentOperationID != nil && strings.TrimSpace(*operation.ParentOperationID) != "" {
		parent := strings.TrimSpace(*operation.ParentOperationID)
		parentScope := scope
		parentScope.WorkspaceID = stringPtrValue(operation.WorkspaceID)
		parentScope.UserID = operation.UserID
		ownRun, runErr := a.loadRunByOperation(ctx, a.db, parentScope, operation.ID)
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

func verifyToulminJSON(input tools.VerifySubmitInput) (string, error) {
	toulmin := map[string]any{}
	if input.CounterEvidence != "" {
		toulmin["counterEvidence"] = input.CounterEvidence
	}
	if input.Evidence != "" {
		toulmin["evidence"] = input.Evidence
	}
	if input.Limitation != "" {
		toulmin["limitation"] = input.Limitation
	}
	if input.Reasoning != "" {
		toulmin["reasoning"] = input.Reasoning
	}
	encoded, err := json.Marshal(toulmin)
	if err != nil {
		return "", tools.ErrInvalidInput
	}
	return string(encoded), nil
}

func isDisputeWaived(metadataRaw []byte) bool {
	if len(metadataRaw) == 0 {
		return false
	}
	var metadata map[string]any
	if err := json.Unmarshal(metadataRaw, &metadata); err != nil {
		return false
	}
	dispute, ok := metadata["dispute"].(map[string]any)
	if !ok {
		return false
	}
	if kind, _ := dispute["kind"].(string); kind != "invalid_criterion" {
		return false
	}
	arbitration, ok := dispute["arbitration"].(map[string]any)
	if !ok {
		return false
	}
	outcome, _ := arbitration["outcome"].(string)
	return outcome == "upheld"
}

func recomputeVerifyRunStatus(
	ctx context.Context,
	tx queryer,
	run *verifyRunRow,
) (*string, error) {
	if run == nil || len(run.Plan) == 0 {
		return run.Status, nil
	}
	if run.PlanConfirmedAt == nil {
		status := "planned"
		return &status, nil
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT check_item_id, status, COALESCE(verdict, ''), metadata
		FROM verify_check_results
		WHERE verify_run_id = $1::uuid AND user_id = $2
			AND workspace_id IS NOT DISTINCT FROM $3`, run.ID, run.UserID, workspaceArgValue(run.WorkspaceID))
	if err != nil {
		return nil, mapDBError("list verify results", ctx, err)
	}
	defer rows.Close()
	type resultRow struct {
		status  string
		verdict string
		waived  bool
	}
	results := map[string]resultRow{}
	for rows.Next() {
		var (
			checkItemID string
			status      sql.NullString
			verdict     string
			metadataRaw []byte
		)
		if scanErr := rows.Scan(&checkItemID, &status, &verdict, &metadataRaw); scanErr != nil {
			return nil, mapDBError("scan verify result", ctx, scanErr)
		}
		results[checkItemID] = resultRow{
			status:  status.String,
			verdict: verdict,
			waived:  isDisputeWaived(metadataRaw),
		}
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate verify results", ctx, err)
	}
	anyPending := false
	anyFailed := false
	anyErrored := false
	for _, item := range run.Plan {
		if !item.Required {
			continue
		}
		result, ok := results[item.ID]
		if ok && result.waived {
			continue
		}
		if !ok || result.status == "" || result.status == "pending" || result.status == "running" {
			anyPending = true
			continue
		}
		switch {
		case result.status == "failed" || result.verdict == "failed":
			anyFailed = true
		case result.status == "errored" || result.status == "skipped":
			anyErrored = true
		}
	}
	status := "passed"
	switch {
	case anyPending:
		status = "verifying"
	case anyFailed:
		status = "failed"
	case anyErrored:
		status = "errored"
	}
	if run.Status == nil || *run.Status != status {
		if _, err := tx.ExecContext(ctx, `
			UPDATE verify_runs SET status = $4, updated_at = $5
			WHERE id = $1::uuid AND user_id = $2
				AND workspace_id IS NOT DISTINCT FROM $3`,
			run.ID, run.UserID, workspaceArgValue(run.WorkspaceID), status, time.Now().UTC(),
		); err != nil {
			return nil, mapDBError("update verify run status", ctx, err)
		}
	}
	if run.OperationID != "" {
		if _, err := tx.ExecContext(ctx, `
			UPDATE agent_operations SET verify_status = $3, updated_at = $4
			WHERE id = $1 AND user_id = $2`,
			run.OperationID, run.UserID, status, time.Now().UTC(),
		); err != nil {
			return nil, mapDBError("update operation verify status", ctx, err)
		}
	}
	return &status, nil
}

func workspaceArgValue(workspaceID *string) any {
	if workspaceID == nil || strings.TrimSpace(*workspaceID) == "" {
		return nil
	}
	return *workspaceID
}

// SubmitVerifyResult records the verifier's verdict on the parent run's check
// result and recomputes the run rollup.
func (a *VerifyAdapter) SubmitVerifyResult(
	ctx context.Context,
	scope tools.Scope,
	input tools.VerifySubmitInput,
) (tools.VerifySubmitResult, error) {
	if err := a.ready(); err != nil {
		return tools.VerifySubmitResult{}, err
	}
	ctx = normalizeContext(ctx)
	checkItemID := strings.TrimSpace(input.CheckItemID)
	verdict := strings.TrimSpace(input.Verdict)
	if checkItemID == "" || (verdict != "passed" && verdict != "failed" && verdict != "uncertain") {
		return tools.VerifySubmitResult{}, tools.ErrInvalidInput
	}
	operation, targetOperationID, err := a.resolveRunOperationID(ctx, scope, scope.OperationID)
	if err != nil {
		return tools.VerifySubmitResult{}, err
	}
	runScope := scope
	runScope.UserID = operation.UserID
	if operation.WorkspaceID != nil {
		runScope.WorkspaceID = *operation.WorkspaceID
	} else {
		runScope.WorkspaceID = ""
	}
	run, err := a.loadRunByOperation(ctx, a.db, runScope, targetOperationID)
	if err != nil {
		return tools.VerifySubmitResult{}, err
	}
	if run == nil {
		return tools.VerifySubmitResult{}, tools.ErrNotFound
	}
	toulmin, err := verifyToulminJSON(input)
	if err != nil {
		return tools.VerifySubmitResult{}, err
	}
	status := "failed"
	if verdict == "passed" {
		status = "passed"
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return tools.VerifySubmitResult{}, mapDBError("begin verify submit", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	var suggestionArg any
	if strings.TrimSpace(input.Suggestion) != "" {
		suggestionArg = input.Suggestion
	}
	var resultID string
	err = tx.QueryRowContext(ctx, `
		UPDATE verify_check_results
		SET status = $4, verdict = $5, toulmin = $6::jsonb, suggestion = $7,
			completed_at = $8
		WHERE verify_run_id = $1::uuid AND check_item_id = $2
			AND user_id = $3
		RETURNING id::text`,
		run.ID, checkItemID, run.UserID, status, verdict, toulmin,
		suggestionArg, a.now().UTC(),
	).Scan(&resultID)
	if errors.Is(err, sql.ErrNoRows) {
		return tools.VerifySubmitResult{}, tools.ErrNotFound
	}
	if err != nil {
		return tools.VerifySubmitResult{}, mapDBError("update verify result", ctx, err)
	}
	if _, err := recomputeVerifyRunStatus(ctx, tx, run); err != nil {
		return tools.VerifySubmitResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return tools.VerifySubmitResult{}, mapDBError("commit verify submit", ctx, err)
	}
	return tools.VerifySubmitResult{Status: status}, nil
}
