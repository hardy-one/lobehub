package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const workspaceUserSettingsColumns = `id, workspace_id, user_id, preference,
	created_at, updated_at`

// WorkspaceUserSettingsStoreOptions configures a per-request
// WorkspaceUserSettingsStore.
type WorkspaceUserSettingsStoreOptions struct {
	// UserID is the authenticated caller whose preference row is read and
	// written. It must be an active member of the workspace.
	UserID string
	// WorkspaceID optionally pins every operation to one workspace. nil or a
	// blank value allows an explicit workspace ID per call.
	WorkspaceID *string
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// WorkspaceUserSettingsRecord mirrors one row of
// public.workspace_user_settings. Preference is decoded when the JSONB value
// is an object; SQL NULL, JSON null, and non-object JSON yield nil.
type WorkspaceUserSettingsRecord struct {
	ID          string
	WorkspaceID string
	UserID      string
	Preference  map[string]any
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// WorkspaceUserSettingsStore is the PostgreSQL store for
// public.workspace_user_settings. Every operation is scoped to the store's
// (WorkspaceID, UserID) pair; it is immutable after construction and safe for
// concurrent use.
type WorkspaceUserSettingsStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewWorkspaceUserSettingsStore creates a per-request settings store. A nil
// db is accepted; every operation then returns ErrNilDB.
func NewWorkspaceUserSettingsStore(
	db *sql.DB,
	opts WorkspaceUserSettingsStoreOptions,
) *WorkspaceUserSettingsStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &WorkspaceUserSettingsStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *WorkspaceUserSettingsStore) scopedWorkspaceID(workspaceID string) (string, error) {
	return resolveScopedWorkspace(s.workspaceID, workspaceID)
}

func scanWorkspaceUserSettings(row rowScanner) (*WorkspaceUserSettingsRecord, error) {
	var (
		rec        WorkspaceUserSettingsRecord
		preference []byte
	)
	if err := row.Scan(
		&rec.ID,
		&rec.WorkspaceID,
		&rec.UserID,
		&preference,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	decoded, err := decodeJSONObject(preference)
	if err != nil {
		return nil, err
	}
	rec.Preference = decoded
	return &rec, nil
}

// Get returns the caller's preference row for the workspace, or (nil, nil)
// when no row has been saved yet. The caller must be an active member of the
// workspace (the schema documents orphan rows after leave as read-blocked).
func (s *WorkspaceUserSettingsStore) Get(
	ctx context.Context,
	workspaceID string,
) (*WorkspaceUserSettingsRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get workspace user settings", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if err := authorizeError("authorize get workspace user settings", ctx,
		requireActiveMember(ctx, s.db, targetWorkspaceID, s.userID)); err != nil {
		return nil, err
	}

	record, err := scanWorkspaceUserSettings(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM workspace_user_settings
		WHERE workspace_id = $1 AND user_id = $2
		LIMIT 1`, workspaceUserSettingsColumns),
		targetWorkspaceID,
		s.userID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("get workspace user settings", ctx, err)
	}
	return record, nil
}

// GetPreference returns the caller's effective preference bag. A missing row
// or a nil/non-object stored value yields an empty object, matching the
// baseline `row?.preference ?? {}` fallback for absent rows.
func (s *WorkspaceUserSettingsStore) GetPreference(
	ctx context.Context,
	workspaceID string,
) (map[string]any, error) {
	record, err := s.Get(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if record == nil || record.Preference == nil {
		return map[string]any{}, nil
	}
	return record.Preference, nil
}

// Upsert replaces the caller's preference bag for the workspace, creating the
// row lazily when absent. A nil bag stores the schema default '{}'.
func (s *WorkspaceUserSettingsStore) Upsert(
	ctx context.Context,
	workspaceID string,
	preference map[string]any,
) (*WorkspaceUserSettingsRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("upsert workspace user settings", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	encoded, err := encodeJSONObject(preference)
	if err != nil {
		return nil, fmt.Errorf("workspace/store: encode workspace user preference: %w", err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin upsert workspace user settings transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := authorizeError("authorize upsert workspace user settings", ctx,
		requireActiveMember(ctx, tx, targetWorkspaceID, s.userID)); err != nil {
		return nil, err
	}

	now := s.now()
	record, err := scanWorkspaceUserSettings(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO workspace_user_settings (
			workspace_id, user_id, preference, created_at, updated_at
		) VALUES ($1, $2, $3::jsonb, $4, $4)
		ON CONFLICT (workspace_id, user_id) DO UPDATE
		SET preference = EXCLUDED.preference, updated_at = EXCLUDED.updated_at
		RETURNING %s`, workspaceUserSettingsColumns),
		targetWorkspaceID,
		s.userID,
		encoded,
		now,
	))
	if err != nil {
		return nil, mapDBError("upsert workspace user settings", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit upsert workspace user settings", ctx, err)
	}
	return record, nil
}

// UpdatePreference merges patch over the caller's stored preference under a
// row lock, creating the row lazily on first write. Top-level keys replace;
// the per-agent/per-item override maps merge one level deeper and
// notification settings merge channel/category/platform levels, matching
// WorkspaceUserSettingsModel.updatePreference.
func (s *WorkspaceUserSettingsStore) UpdatePreference(
	ctx context.Context,
	workspaceID string,
	patch map[string]any,
) (*WorkspaceUserSettingsRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update workspace user preference", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update workspace user preference transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := authorizeError("authorize update workspace user preference", ctx,
		requireActiveMember(ctx, tx, targetWorkspaceID, s.userID)); err != nil {
		return nil, err
	}

	now := s.now()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO workspace_user_settings (
			workspace_id, user_id, preference, created_at, updated_at
		) VALUES ($1, $2, '{}'::jsonb, $3, $3)
		ON CONFLICT (workspace_id, user_id) DO NOTHING`,
		targetWorkspaceID,
		s.userID,
		now,
	); err != nil {
		return nil, mapDBError("ensure workspace user settings row", ctx, err)
	}

	current, err := scanWorkspaceUserSettings(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM workspace_user_settings
		WHERE workspace_id = $1 AND user_id = $2
		FOR UPDATE`, workspaceUserSettingsColumns),
		targetWorkspaceID,
		s.userID,
	))
	if err != nil {
		return nil, mapDBError("lock workspace user settings", ctx, err)
	}

	next := mergePreferencePatch(current.Preference, patch)
	encoded, err := encodeJSONObject(next)
	if err != nil {
		return nil, fmt.Errorf("workspace/store: encode merged workspace user preference: %w", err)
	}
	updated, err := scanWorkspaceUserSettings(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE workspace_user_settings
		SET preference = $3::jsonb, updated_at = $4
		WHERE workspace_id = $1 AND user_id = $2
		RETURNING %s`, workspaceUserSettingsColumns),
		targetWorkspaceID,
		s.userID,
		encoded,
		now,
	))
	if err != nil {
		return nil, mapDBError("update workspace user preference", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update workspace user preference", ctx, err)
	}
	return updated, nil
}

// Delete removes the caller's preference row for the workspace and reports
// whether a row existed. Other users and other workspaces are untouched.
func (s *WorkspaceUserSettingsStore) Delete(
	ctx context.Context,
	workspaceID string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError("delete workspace user settings", ctx); err != nil {
		return false, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return false, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapDBError("begin delete workspace user settings transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := authorizeError("authorize delete workspace user settings", ctx,
		requireActiveMember(ctx, tx, targetWorkspaceID, s.userID)); err != nil {
		return false, err
	}

	result, err := tx.ExecContext(ctx, `
		DELETE FROM workspace_user_settings
		WHERE workspace_id = $1 AND user_id = $2`,
		targetWorkspaceID,
		s.userID,
	)
	if err != nil {
		return false, mapDBError("delete workspace user settings", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("read deleted workspace user settings count", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapDBError("commit delete workspace user settings", ctx, err)
	}
	return affected > 0, nil
}

// GetJoinedAt returns when the caller joined the workspace as an active
// member, or (nil, nil) when they have no active membership.
func (s *WorkspaceUserSettingsStore) GetJoinedAt(
	ctx context.Context,
	workspaceID string,
) (*time.Time, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get workspace member joined at", ctx); err != nil {
		return nil, err
	}
	targetWorkspaceID, err := s.scopedWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	if s.userID == "" {
		return nil, nil
	}

	var joinedAt sql.NullTime
	if err := s.db.QueryRowContext(ctx, `
		SELECT joined_at FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2 AND deleted_at IS NULL
		LIMIT 1`,
		targetWorkspaceID,
		s.userID,
	).Scan(&joinedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapDBError("get workspace member joined at", ctx, err)
	}
	return nullableTime(joinedAt), nil
}

// mergePreferencePatch mirrors mergePreferencePatch in
// packages/database/src/models/workspaceUserSettings.ts.
func mergePreferencePatch(current, patch map[string]any) map[string]any {
	next := copyObject(current)
	for key, value := range patch {
		switch key {
		case "agentDeviceOverrides",
			"agentModelOverrides",
			"agentModeOverrides",
			"sidebarAgentVisibilityOverrides",
			"sidebarGroupAssignments",
			"sidebarPinnedOverrides":
			if patchMap, ok := value.(map[string]any); ok {
				currentMap, _ := current[key].(map[string]any)
				next[key] = mergeOneLevelMap(currentMap, patchMap)
			} else {
				next[key] = value
			}
		case "notification":
			if patchMap, ok := value.(map[string]any); ok {
				currentMap, _ := current[key].(map[string]any)
				next[key] = mergeNotificationSettings(currentMap, patchMap)
			} else {
				next[key] = value
			}
		default:
			next[key] = value
		}
	}
	return next
}

func copyObject(source map[string]any) map[string]any {
	if len(source) == 0 {
		return map[string]any{}
	}
	clone := make(map[string]any, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}

func mergeOneLevelMap(current, patch map[string]any) map[string]any {
	merged := copyObject(current)
	for key, value := range patch {
		merged[key] = value
	}
	return merged
}

// mergeNotificationSettings mirrors mergeNotificationSettings in
// packages/utils/src/mergeNotificationSettings.ts.
func mergeNotificationSettings(current, patch map[string]any) map[string]any {
	next := copyObject(current)
	for channel, rawChannelPatch := range patch {
		channelPatch, ok := rawChannelPatch.(map[string]any)
		if !ok {
			if rawChannelPatch == nil {
				continue
			}
			next[channel] = rawChannelPatch
			continue
		}
		switch channel {
		case "content":
			currentContent, _ := next[channel].(map[string]any)
			next[channel] = mergeOneLevelMap(currentContent, channelPatch)
		case "im":
			currentIM, _ := next[channel].(map[string]any)
			next[channel] = mergeIMSettings(currentIM, channelPatch)
		default:
			currentChannel, _ := next[channel].(map[string]any)
			next[channel] = mergeChannelSettings(currentChannel, channelPatch)
		}
	}
	return next
}

func mergeChannelSettings(current, patch map[string]any) map[string]any {
	merged := copyObject(current)

	var items map[string]any
	if rawPatchItems, hasPatchItems := patch["items"]; hasPatchItems && rawPatchItems != nil {
		if patchItems, ok := rawPatchItems.(map[string]any); ok {
			currentItems, _ := current["items"].(map[string]any)
			mergedItems := copyObject(currentItems)
			for category, value := range patchItems {
				mergedItems[category] = value
			}
			items = make(map[string]any, len(mergedItems))
			for category, mergedValue := range mergedItems {
				currentLeaf, _ := currentItems[category].(map[string]any)
				patchLeaf, _ := mergedValue.(map[string]any)
				items[category] = mergeOneLevelMap(currentLeaf, patchLeaf)
			}
		}
	} else if currentItems, ok := current["items"].(map[string]any); ok {
		items = currentItems
	}

	for key, value := range patch {
		if key == "items" {
			continue
		}
		merged[key] = value
	}
	if items != nil {
		merged["items"] = items
	}
	return merged
}

func mergeIMSettings(current, patch map[string]any) map[string]any {
	merged := copyObject(current)
	if rawPlatforms, hasPlatforms := patch["platforms"]; hasPlatforms && rawPlatforms != nil {
		if patchPlatforms, ok := rawPlatforms.(map[string]any); ok {
			currentPlatforms, _ := current["platforms"].(map[string]any)
			platforms := copyObject(currentPlatforms)
			for platform, rawPlatformPatch := range patchPlatforms {
				switch platformPatch := rawPlatformPatch.(type) {
				case map[string]any:
					currentPlatform, _ := currentPlatforms[platform].(map[string]any)
					platforms[platform] = mergeChannelSettings(currentPlatform, platformPatch)
				case nil:
					// A falsy patch leaves the current platform entry alone.
				default:
					platforms[platform] = platformPatch
				}
			}
			for key, value := range patch {
				if key == "platforms" {
					continue
				}
				merged[key] = value
			}
			merged["platforms"] = platforms
			return merged
		}
	}
	for key, value := range patch {
		merged[key] = value
	}
	return merged
}
