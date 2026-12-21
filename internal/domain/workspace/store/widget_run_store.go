package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

const widgetRunColumns = `id::text, widget_id::text, version_id::text, user_id,
	workspace_id, trigger, status, started_at, finished_at, duration_ms,
	exit_code, output, error, stdout, stderr, sandbox_id, operation_id, created_at`

func scanWidgetRun(row rowScanner) (*WidgetRunRecord, error) {
	var (
		rec                                    WidgetRunRecord
		workspaceID, stdout, stderr, sandboxID sql.NullString
		operationID                            sql.NullString
		finishedAt                             sql.NullTime
		durationMs, exitCode                   sql.NullInt32
		outputRaw, errorRaw                    []byte
	)
	if err := row.Scan(
		&rec.ID, &rec.WidgetID, &rec.VersionID, &rec.UserID, &workspaceID,
		&rec.Trigger, &rec.Status, &rec.StartedAt, &finishedAt, &durationMs,
		&exitCode, &outputRaw, &errorRaw, &stdout, &stderr, &sandboxID,
		&operationID, &rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.FinishedAt = nullableTime(finishedAt)
	rec.Stdout = nullableString(stdout)
	rec.Stderr = nullableString(stderr)
	rec.SandboxID = nullableString(sandboxID)
	rec.OperationID = nullableString(operationID)
	if durationMs.Valid {
		value := durationMs.Int32
		rec.DurationMs = &value
	}
	if exitCode.Valid {
		value := exitCode.Int32
		rec.ExitCode = &value
	}
	rec.Output, _ = decodeJSONObject(outputRaw)
	rec.Error, _ = decodeJSONObject(errorRaw)
	return &rec, nil
}

// StartWidgetRun inserts a running preview/manual run row.
func (s *DashboardStore) StartWidgetRun(
	ctx context.Context,
	input WidgetRunStart,
) (*WidgetRunRecord, error) {
	if err := s.authorize(ctx, true); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(strings.TrimSpace(input.WidgetID)); err != nil {
		return nil, ErrWidgetNotFound
	}
	if _, err := uuid.Parse(strings.TrimSpace(input.VersionID)); err != nil {
		return nil, ErrWidgetVersionNotFound
	}
	var rec *WidgetRunRecord
	err := s.InTx(ctx, func(tx *DashboardStore) error {
		b := &workSQLBuilder{}
		readable := tx.readableSQL(b, "w")
		widgetArg := b.bind(input.WidgetID)
		userArg := b.bind(tx.scope.userID)
		var workspaceID sql.NullString
		err := tx.q.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT w.workspace_id FROM widgets w
			WHERE w.id = %s::uuid AND w.user_id = %s AND %s
			LIMIT 1 FOR UPDATE`, widgetArg, userArg, readable), b.args...,
		).Scan(&workspaceID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrWidgetNotFound
		}
		if err != nil {
			return mapDBError("lock widget for run", ctx, err)
		}
		var owned int
		if err := tx.q.QueryRowContext(ctx, `
			SELECT 1 FROM widget_versions
			WHERE id = $1::uuid AND widget_id = $2::uuid LIMIT 1`,
			input.VersionID, input.WidgetID).Scan(&owned); errors.Is(err, sql.ErrNoRows) {
			return ErrWidgetVersionNotFound
		} else if err != nil {
			return mapDBError("check widget run version", ctx, err)
		}
		now := tx.now()
		rec, err = scanWidgetRun(tx.q.QueryRowContext(ctx, fmt.Sprintf(`
			INSERT INTO widget_runs (
				widget_id, version_id, user_id, workspace_id, trigger, status,
				started_at, operation_id, created_at
			) VALUES ($1::uuid, $2::uuid, $3, $4, $5, 'running', $6, $7, $6)
			RETURNING %s`, widgetRunColumns),
			input.WidgetID, input.VersionID, tx.scope.userID,
			nullableWorkspaceArg(tx.scope.workspaceID), input.Trigger, now,
			nullableStringArg(input.OperationID),
		))
		if err != nil {
			return mapDBError("start widget run", ctx, err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rec, nil
}

// FinishWidgetRun closes a running run and folds current non-preview runs into
// the widget snapshot.
func (s *DashboardStore) FinishWidgetRun(
	ctx context.Context,
	runID string,
	input WidgetRunFinish,
) (*WidgetRunFinishResult, error) {
	if err := s.authorize(ctx, true); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(strings.TrimSpace(runID)); err != nil {
		return nil, ErrWidgetRunNotFound
	}
	var result *WidgetRunFinishResult
	err := s.InTx(ctx, func(tx *DashboardStore) error {
		var outputRaw, errorRaw any
		if input.Output != nil {
			encoded, err := encodeJSONObject(input.Output)
			if err != nil {
				return err
			}
			outputRaw = encoded
		}
		if input.Error != nil {
			encoded, err := encodeJSONObject(input.Error)
			if err != nil {
				return err
			}
			errorRaw = encoded
		}
		now := tx.now()
		run, err := scanWidgetRun(tx.q.QueryRowContext(ctx, fmt.Sprintf(`
			UPDATE widget_runs
			SET status = $1, duration_ms = $2, exit_code = $3, output = $4::jsonb,
				error = $5::jsonb, stdout = $6, stderr = $7, sandbox_id = $8,
				finished_at = $9
			WHERE id = $10::uuid AND status = 'running'
			RETURNING %s`, widgetRunColumns),
			input.Status, input.DurationMs, input.ExitCode, outputRaw, errorRaw,
			nullableStringArg(input.Stdout), nullableStringArg(input.Stderr),
			nullableStringArg(input.SandboxID), now, runID,
		))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrWidgetRunNotFound
		}
		if err != nil {
			return mapDBError("finish widget run", ctx, err)
		}
		result = &WidgetRunFinishResult{Run: run}
		if run.Trigger == "preview" {
			return nil
		}
		var publishedID sql.NullString
		if err := tx.q.QueryRowContext(ctx, `
			SELECT published_version_id::text FROM widgets WHERE id = $1::uuid FOR UPDATE`,
			run.WidgetID).Scan(&publishedID); err != nil {
			return mapDBError("lock widget for run fold", ctx, err)
		}
		if !publishedID.Valid || publishedID.String != run.VersionID {
			return nil
		}
		usable := run.Status == "succeeded" || run.Status == "partial"
		var latestOutput any
		var latestOutputAt any
		if usable {
			latestOutput = outputRaw
			latestOutputAt = now
		}
		if _, err := tx.q.ExecContext(ctx, `
			UPDATE widgets
			SET last_run_id = $1::uuid,
				last_run_at = $2,
				last_run_status = $3,
				last_run_error = $4::jsonb,
				consecutive_failures = CASE WHEN $5::boolean THEN 0
					ELSE consecutive_failures + 1 END,
				latest_output = COALESCE($6::jsonb, latest_output),
				latest_output_at = COALESCE($7, latest_output_at),
				updated_at = $2
			WHERE id = $8::uuid`,
			run.ID, now, run.Status, errorRaw, usable, latestOutput,
			latestOutputAt, run.WidgetID,
		); err != nil {
			return mapDBError("fold widget run", ctx, err)
		}
		result.Folded = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ListWidgetRuns returns newest runs first, bounded to the requested limit.
func (s *DashboardStore) ListWidgetRuns(
	ctx context.Context,
	widgetID string,
	limit int,
) ([]WidgetRunRecord, error) {
	if err := s.authorize(ctx, false); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}
	widget, err := s.FindWidget(ctx, widgetID)
	if err != nil {
		return nil, err
	}
	if widget == nil {
		return nil, ErrWidgetNotFound
	}
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM widget_runs
		WHERE widget_id = $1::uuid
		ORDER BY created_at DESC, id DESC
		LIMIT $2`, widgetRunColumns), widgetID, limit)
	if err != nil {
		return nil, mapDBError("list widget runs", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	runs := make([]WidgetRunRecord, 0)
	for rows.Next() {
		run, scanErr := scanWidgetRun(rows)
		if scanErr != nil {
			return nil, mapDBError("scan widget run", ctx, scanErr)
		}
		runs = append(runs, *run)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate widget runs", ctx, err)
	}
	return runs, nil
}

// FindWidgetRun returns one run belonging to a readable widget.
func (s *DashboardStore) FindWidgetRun(
	ctx context.Context,
	widgetID, runID string,
) (*WidgetRunRecord, error) {
	if err := s.authorize(ctx, false); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(strings.TrimSpace(runID)); err != nil {
		return nil, nil
	}
	widget, err := s.FindWidget(ctx, widgetID)
	if err != nil {
		return nil, err
	}
	if widget == nil {
		return nil, nil
	}
	run, err := scanWidgetRun(s.q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM widget_runs
		WHERE id = $1::uuid AND widget_id = $2::uuid LIMIT 1`,
		widgetRunColumns), runID, widgetID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find widget run", ctx, err)
	}
	return run, nil
}
