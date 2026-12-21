package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// BindGoalSubscriptionInput is the payload accepted by BindSubscription.
type BindGoalSubscriptionInput struct {
	GoalID             string
	WidgetID           string
	MetricID           *string
	ConfirmedVersionID string
	Binding            map[string]any
	WakeCondition      map[string]any
	FreshnessPolicy    map[string]any
}

// UpdateGoalSubscriptionInput is the payload accepted by UpdateSubscription.
type UpdateGoalSubscriptionInput struct {
	ID              string
	BindingRevision int32
	Enabled         bool
	WakeCondition   map[string]any
	FreshnessPolicy map[string]any
}

type goalSubscriptionSource struct {
	WidgetID    string
	WidgetUser  string
	VersionID   string
	ContentHash string
	MetricID    *string
}

func numberFromJSON(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func validateSubscriptionWakeCondition(condition map[string]any, hasMetric bool) error {
	if condition == nil {
		return fmt.Errorf("%w: wake_condition is required", ErrInvalidInput)
	}
	kind, _ := condition["type"].(string)
	if minInterval, ok := condition["minimumPlanningIntervalMs"]; ok {
		v, valid := numberFromJSON(minInterval)
		if !valid || v <= 0 {
			return fmt.Errorf("%w: minimumPlanningIntervalMs must be positive", ErrInvalidInput)
		}
	}
	switch kind {
	case "each_valid_run":
		return nil
	case "observation_window":
		v, ok := numberFromJSON(condition["intervalMs"])
		if !ok || v <= 0 {
			return fmt.Errorf("%w: observation_window requires a positive intervalMs", ErrInvalidInput)
		}
		return nil
	case "threshold":
		if !hasMetric {
			return fmt.Errorf("%w: threshold wake condition requires a metric binding", ErrInvalidInput)
		}
		op, _ := condition["op"].(string)
		switch op {
		case "gte", "lte", "gt", "lt", "eq":
		default:
			return fmt.Errorf("%w: unsupported threshold op %q", ErrInvalidInput, op)
		}
		if _, ok := numberFromJSON(condition["target"]); !ok {
			return fmt.Errorf("%w: threshold target must be a number", ErrInvalidInput)
		}
		return nil
	case "change":
		if !hasMetric {
			return fmt.Errorf("%w: change wake condition requires a metric binding", ErrInvalidInput)
		}
		v, ok := numberFromJSON(condition["minimumAbsoluteChange"])
		if !ok || v < 0 {
			return fmt.Errorf("%w: minimumAbsoluteChange must be non-negative", ErrInvalidInput)
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported wake condition type %q", ErrInvalidInput, kind)
	}
}

func validateSubscriptionFreshness(policy map[string]any) error {
	if policy == nil {
		return fmt.Errorf("%w: freshness_policy is required", ErrInvalidInput)
	}
	maxAge, ok := numberFromJSON(policy["maxAgeMs"])
	if !ok || maxAge <= 0 {
		return fmt.Errorf("%w: maxAgeMs must be positive", ErrInvalidInput)
	}
	skew, ok := numberFromJSON(policy["maxFutureSkewMs"])
	if !ok || skew < 0 {
		return fmt.Errorf("%w: maxFutureSkewMs must be non-negative", ErrInvalidInput)
	}
	return nil
}

func validateSubscriptionBinding(binding map[string]any, metricID *string, criterionKey string) (string, error) {
	if binding == nil {
		return "", fmt.Errorf("%w: binding is required", ErrInvalidInput)
	}
	semanticsHash, _ := binding["semanticsHash"].(string)
	if strings.TrimSpace(semanticsHash) == "" {
		return "", fmt.Errorf("%w: binding.semanticsHash is required", ErrInvalidInput)
	}
	if criterionKey != "" && metricID == nil {
		return "", fmt.Errorf("%w: criterionKey requires a metric", ErrInvalidInput)
	}
	if metricID != nil {
		metric, ok := binding["metric"].(map[string]any)
		if !ok {
			return "", fmt.Errorf("%w: metric binding requires binding.metric", ErrInvalidInput)
		}
		if key, _ := metric["key"].(string); strings.TrimSpace(key) == "" {
			return "", fmt.Errorf("%w: binding.metric.key is required", ErrInvalidInput)
		}
	}
	return semanticsHash, nil
}

func (s *GoalStore) validateSubscriptionSource(
	ctx context.Context,
	tx *sql.Tx,
	goal *GoalRecord,
	source goalSubscriptionSource,
	binding map[string]any,
) error {
	if !isUUID(source.WidgetID) || !isUUID(source.VersionID) {
		return fmt.Errorf("%w: widget_id and confirmed_version_id must be UUIDs", ErrInvalidInput)
	}
	var (
		widgetUser   string
		widgetWS     sql.NullString
		widgetDelete sql.NullBool
		publishedID  sql.NullString
		versionHash  string
		versionUser  string
		versionWS    sql.NullString
		versionWgt   string
	)
	err := tx.QueryRowContext(ctx, `
		SELECT user_id, workspace_id, is_deleted, published_version_id::text
		FROM widgets
		WHERE id = $1
		LIMIT 1`, source.WidgetID).Scan(&widgetUser, &widgetWS, &widgetDelete, &publishedID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrGoalSubscriptionSourceNotFound
	}
	if err != nil {
		return err
	}
	if widgetDelete.Valid && widgetDelete.Bool {
		return ErrGoalSubscriptionSourceNotFound
	}
	if widgetUser != goal.UserID || !sameOptionalString(nullableString(widgetWS), goal.WorkspaceID) {
		return ErrGoalSubscriptionSourceNotFound
	}
	if !publishedID.Valid || publishedID.String != source.VersionID {
		return ErrGoalSubscriptionSourceNotFound
	}
	err = tx.QueryRowContext(ctx, `
		SELECT user_id, workspace_id, widget_id::text, content_hash
		FROM widget_versions
		WHERE id = $1 AND widget_id = $2
		LIMIT 1`, source.VersionID, source.WidgetID).Scan(&versionUser, &versionWS, &versionWgt, &versionHash)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrGoalSubscriptionSourceNotFound
	}
	if err != nil {
		return err
	}
	if versionUser != widgetUser || !sameOptionalString(nullableString(versionWS), nullableString(widgetWS)) ||
		versionWgt != source.WidgetID {
		return ErrGoalSubscriptionSourceNotFound
	}
	if versionHash != strings.TrimSpace(binding["semanticsHash"].(string)) {
		return ErrGoalSubscriptionSourceNotFound
	}
	if source.MetricID == nil {
		return nil
	}
	var (
		metricUser  string
		metricWS    sql.NullString
		subjectType string
		subjectID   string
		metricKey   string
		metricKind  string
		metricUnit  sql.NullString
		metadataRaw []byte
	)
	err = tx.QueryRowContext(ctx, `
		SELECT user_id, workspace_id, subject_type, subject_id, key, kind, unit, metadata
		FROM metrics
		WHERE id = $1 AND is_deleted IS NOT TRUE
		LIMIT 1`, *source.MetricID).Scan(
		&metricUser, &metricWS, &subjectType, &subjectID, &metricKey,
		&metricKind, &metricUnit, &metadataRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrGoalSubscriptionSourceNotFound
	}
	if err != nil {
		return err
	}
	if metricUser != widgetUser || !sameOptionalString(nullableString(metricWS), nullableString(widgetWS)) ||
		subjectType != "widget" || subjectID != source.WidgetID {
		return ErrGoalSubscriptionSourceNotFound
	}
	metricBinding, _ := binding["metric"].(map[string]any)
	if key, _ := metricBinding["key"].(string); key != metricKey {
		return ErrGoalSubscriptionSourceNotFound
	}
	if kind, _ := metricBinding["kind"].(string); kind != metricKind {
		return ErrGoalSubscriptionSourceNotFound
	}
	unitValue, _ := metricBinding["unit"].(string)
	if metricBinding["unit"] == nil {
		if metricUnit.Valid {
			return ErrGoalSubscriptionSourceNotFound
		}
	} else if !metricUnit.Valid || metricUnit.String != unitValue {
		return ErrGoalSubscriptionSourceNotFound
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil || metadata == nil {
		return ErrGoalSubscriptionSourceNotFound
	}
	if hash, _ := metadata["widgetContentHash"].(string); hash != versionHash {
		return ErrGoalSubscriptionSourceNotFound
	}
	return nil
}

func (s *GoalStore) baselineSubscriptionCursor(ctx context.Context, tx *sql.Tx, widgetID string) (map[string]any, error) {
	now := s.now().UTC()
	cursor := map[string]any{
		"lastWakeAt": now.Format("2006-01-02T15:04:05.000000Z"),
	}
	var (
		runID     string
		createdAt time.Time
	)
	err := tx.QueryRowContext(ctx, `
		SELECT id::text, created_at FROM widget_runs
		WHERE widget_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT 1`, widgetID).Scan(&runID, &createdAt)
	if err == nil {
		cursor["run"] = map[string]any{
			"createdAt": createdAt.UTC().Format("2006-01-02T15:04:05.000000Z"),
			"runId":     runID,
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		// widget_runs may not exist in a minimal schema; keep the simple cursor.
		return cursor, nil
	}
	return cursor, nil
}

func (s *GoalStore) requireShareGoal(ctx context.Context, tx *sql.Tx, goalID string, manage bool) (*GoalRecord, error) {
	goal, err := s.findGoalInScope(ctx, tx, goalID)
	if err != nil {
		return nil, err
	}
	if goal == nil {
		return nil, ErrGoalNotFound
	}
	if manage {
		if err := s.requireGoalManageable(ctx, tx, goal); err != nil {
			return nil, err
		}
	}
	return goal, nil
}

// ListSubscriptions lists one visible goal's subscriptions ordered by id.
func (s *GoalStore) ListSubscriptions(ctx context.Context, goalID string) ([]*GoalSubscriptionRecord, error) {
	if err := s.ready("list goal subscriptions"); err != nil {
		return nil, err
	}
	if err := contextError("list goal subscriptions", ctx); err != nil {
		return nil, err
	}
	if err := mapKnownGoalError("authorize list goal subscriptions", ctx, s.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	goal, err := s.findGoalInScope(ctx, s.db, goalID)
	if err != nil {
		return nil, mapKnownGoalError("find goal for subscriptions", ctx, err)
	}
	if goal == nil {
		return nil, ErrGoalNotFound
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM goal_subscriptions
		WHERE goal_id = $1
		ORDER BY id ASC`, goalSubscriptionColumns), goal.ID)
	if err != nil {
		return nil, mapKnownGoalError("list goal subscriptions", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*GoalSubscriptionRecord, 0)
	for rows.Next() {
		rec, scanErr := scanGoalSubscription(rows)
		if scanErr != nil {
			return nil, mapKnownGoalError("scan goal subscription", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapKnownGoalError("iterate goal subscriptions", ctx, err)
	}
	return items, nil
}

// BindSubscription creates one goal subscription after validating the goal
// ownership, widget/version/metric source and binding policies.
func (s *GoalStore) BindSubscription(
	ctx context.Context,
	input BindGoalSubscriptionInput,
) (*GoalSubscriptionRecord, error) {
	if err := s.ready("bind goal subscription"); err != nil {
		return nil, err
	}
	if err := contextError("bind goal subscription", ctx); err != nil {
		return nil, err
	}
	metricID := trimOptionalString(input.MetricID)
	criterionKey := ""
	if input.Binding != nil {
		criterionKey, _ = input.Binding["criterionKey"].(string)
	}
	_, err := validateSubscriptionBinding(input.Binding, metricID, criterionKey)
	if err != nil {
		return nil, err
	}
	if err := validateSubscriptionWakeCondition(input.WakeCondition, metricID != nil); err != nil {
		return nil, err
	}
	if err := validateSubscriptionFreshness(input.FreshnessPolicy); err != nil {
		return nil, err
	}
	if !isUUID(strings.TrimSpace(input.WidgetID)) || !isUUID(strings.TrimSpace(input.ConfirmedVersionID)) {
		return nil, fmt.Errorf("%w: widget_id and confirmed_version_id must be UUIDs", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin bind goal subscription transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize bind goal subscription", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	goal, err := s.lockGoalInScope(ctx, tx, input.GoalID)
	if err != nil {
		return nil, mapKnownGoalError("lock goal for subscription bind", ctx, err)
	}
	if err := mapKnownGoalError("authorize manage goal subscription", ctx,
		s.requireGoalManageable(ctx, tx, goal)); err != nil {
		return nil, err
	}
	source := goalSubscriptionSource{
		WidgetID:   strings.TrimSpace(input.WidgetID),
		WidgetUser: goal.UserID,
		VersionID:  strings.TrimSpace(input.ConfirmedVersionID),
		MetricID:   metricID,
	}
	if err := s.validateSubscriptionSource(ctx, tx, goal, source, input.Binding); err != nil {
		return nil, mapKnownGoalError("validate subscription source", ctx, err)
	}
	if criterionKey != "" {
		rows, err := tx.QueryContext(ctx, `
			SELECT COALESCE(binding->>'criterionKey', '')
			FROM goal_subscriptions
			WHERE goal_id = $1`, goal.ID)
		if err != nil {
			return nil, mapKnownGoalError("check criterion binding", ctx, err)
		}
		for rows.Next() {
			var existingKey string
			if err := rows.Scan(&existingKey); err != nil {
				rows.Close()
				return nil, mapKnownGoalError("scan criterion binding", ctx, err)
			}
			if existingKey == criterionKey {
				rows.Close()
				return nil, fmt.Errorf("%w: criterion already bound", ErrGoalSubscriptionConflict)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, mapKnownGoalError("iterate criterion bindings", ctx, err)
		}
		rows.Close()
	}
	cursor, err := s.baselineSubscriptionCursor(ctx, tx, source.WidgetID)
	if err != nil {
		return nil, mapKnownGoalError("baseline subscription cursor", ctx, err)
	}
	bindingJSON, err := encodeJSONObject(input.Binding)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	wakeJSON, err := encodeJSONObject(input.WakeCondition)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	freshnessJSON, err := encodeJSONObject(input.FreshnessPolicy)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	cursorJSON, err := encodeJSONObject(cursor)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	now := s.now()
	rec, err := scanGoalSubscription(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO goal_subscriptions (
			goal_id, widget_id, metric_id, user_id, workspace_id, enabled,
			confirmed_version_id, binding_revision, binding, wake_condition,
			freshness_policy, cursor, accessed_at, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, false, $6, 1, $7::jsonb, $8::jsonb,
			$9::jsonb, $10::jsonb, $11, $11, $11
		)
		RETURNING %s`, goalSubscriptionColumns),
		goal.ID,
		source.WidgetID,
		nullableStringArg(metricID),
		goal.UserID,
		nullableStringArg(goal.WorkspaceID),
		source.VersionID,
		bindingJSON,
		wakeJSON,
		freshnessJSON,
		cursorJSON,
		now,
	))
	if err != nil {
		return nil, mapKnownGoalError("bind goal subscription", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit bind goal subscription", ctx, err)
	}
	return rec, nil
}

// UpdateSubscription updates a subscription under a binding_revision CAS fence.
func (s *GoalStore) UpdateSubscription(
	ctx context.Context,
	input UpdateGoalSubscriptionInput,
) (*GoalSubscriptionRecord, error) {
	if err := s.ready("update goal subscription"); err != nil {
		return nil, err
	}
	if err := contextError("update goal subscription", ctx); err != nil {
		return nil, err
	}
	if !isUUID(strings.TrimSpace(input.ID)) {
		return nil, fmt.Errorf("%w: subscription id must be a UUID", ErrInvalidInput)
	}
	if input.BindingRevision <= 0 {
		return nil, fmt.Errorf("%w: binding_revision must be positive", ErrInvalidInput)
	}
	if err := validateSubscriptionFreshness(input.FreshnessPolicy); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update goal subscription transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mapKnownGoalError("authorize update goal subscription", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	var goalID string
	err = tx.QueryRowContext(ctx, `
		SELECT goal_id FROM goal_subscriptions WHERE id = $1`, input.ID).Scan(&goalID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrGoalSubscriptionNotFound
	}
	if err != nil {
		return nil, mapKnownGoalError("load goal subscription", ctx, err)
	}
	goal, err := s.lockGoalInScope(ctx, tx, goalID)
	if err != nil {
		return nil, mapKnownGoalError("lock goal for subscription update", ctx, err)
	}
	if err := mapKnownGoalError("authorize manage goal subscription", ctx,
		s.requireGoalManageable(ctx, tx, goal)); err != nil {
		return nil, err
	}
	current, err := scanGoalSubscription(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM goal_subscriptions
		WHERE id = $1
		LIMIT 1
		FOR UPDATE`, goalSubscriptionColumns), input.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrGoalSubscriptionNotFound
	}
	if err != nil {
		return nil, mapKnownGoalError("lock goal subscription", ctx, err)
	}
	if current.BindingRevision != input.BindingRevision {
		return nil, ErrGoalSubscriptionRevision
	}
	if err := validateSubscriptionWakeCondition(input.WakeCondition, current.MetricID != nil); err != nil {
		return nil, err
	}
	if input.Enabled {
		source := goalSubscriptionSource{
			WidgetID: current.WidgetID, WidgetUser: goal.UserID,
			VersionID: current.ConfirmedVersionID, MetricID: current.MetricID,
		}
		if err := s.validateSubscriptionSource(ctx, tx, goal, source, current.Binding); err != nil {
			return nil, mapKnownGoalError("validate subscription source", ctx, err)
		}
	}
	cursor := current.Cursor
	if input.Enabled && !current.Enabled {
		baseline, err := s.baselineSubscriptionCursor(ctx, tx, current.WidgetID)
		if err != nil {
			return nil, mapKnownGoalError("baseline subscription cursor", ctx, err)
		}
		cursor = baseline
	}
	wakeJSON, err := encodeJSONObject(input.WakeCondition)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	freshnessJSON, err := encodeJSONObject(input.FreshnessPolicy)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	cursorJSON, err := encodeJSONObject(cursor)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	rec, err := scanGoalSubscription(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE goal_subscriptions
		SET enabled = $1, cursor = $2::jsonb, wake_condition = $3::jsonb,
			freshness_policy = $4::jsonb, binding_revision = $5, updated_at = $6
		WHERE id = $7 AND binding_revision = $8
		RETURNING %s`, goalSubscriptionColumns),
		input.Enabled,
		cursorJSON,
		wakeJSON,
		freshnessJSON,
		input.BindingRevision+1,
		s.now(),
		current.ID,
		input.BindingRevision,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrGoalSubscriptionRevision
	}
	if err != nil {
		return nil, mapKnownGoalError("update goal subscription", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update goal subscription", ctx, err)
	}
	return rec, nil
}
