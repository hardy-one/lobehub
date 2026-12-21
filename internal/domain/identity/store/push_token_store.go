package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const pushTokenSelectColumns = `id, user_id, device_id, platform, app,
	apns_environment, app_version, locale, created_at, last_seen_at`

// PushTokenStoreOptions configures a per-request push token store. Every
// operation is pinned to UserID; push_tokens has no workspace column.
type PushTokenStoreOptions struct {
	UserID string
	Clock  func() time.Time
}

// PushTokenRecord mirrors public.push_tokens without the two token columns.
// Token values are credentials and are deliberately absent from reads and
// errors.
type PushTokenRecord struct {
	ID              string
	UserID          string
	DeviceID        string
	Platform        string
	App             string
	APNSEnvironment *string
	AppVersion      *string
	Locale          *string
	CreatedAt       time.Time
	LastSeenAt      time.Time
}

// PushTokenRegisterParams is a validated upsert payload.
type PushTokenRegisterParams struct {
	ExpoToken                    string
	DeviceID                     string
	Platform                     string
	App                          string
	AppVersion                   *string
	Locale                       *string
	APNSEnvironment              *string
	LiveActivityPushToStartToken *string
}

// PushTokenStore is the PostgreSQL store for public.push_tokens.
type PushTokenStore struct {
	db     *sql.DB
	userID string
	now    func() time.Time
}

// NewPushTokenStore creates a per-request push token store. A nil db is
// accepted; every operation then returns ErrNilDB.
func NewPushTokenStore(db *sql.DB, opts PushTokenStoreOptions) *PushTokenStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &PushTokenStore{db: db, userID: strings.TrimSpace(opts.UserID), now: now}
}

func (s *PushTokenStore) ready() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if _, err := requireStoreDataUserID(s.userID); err != nil {
		return err
	}
	return nil
}

func (s *PushTokenStore) utcNow() time.Time {
	return s.now().UTC()
}

func scanPushToken(scanner rowScanner) (*PushTokenRecord, error) {
	var (
		rec             PushTokenRecord
		apnsEnvironment sql.NullString
		appVersion      sql.NullString
		locale          sql.NullString
	)
	if err := scanner.Scan(
		&rec.ID, &rec.UserID, &rec.DeviceID, &rec.Platform, &rec.App,
		&apnsEnvironment, &appVersion, &locale, &rec.CreatedAt, &rec.LastSeenAt,
	); err != nil {
		return nil, err
	}
	rec.APNSEnvironment = nullableStringValue(apnsEnvironment)
	rec.AppVersion = nullableStringValue(appVersion)
	rec.Locale = nullableStringValue(locale)
	rec.CreatedAt = rec.CreatedAt.UTC()
	rec.LastSeenAt = rec.LastSeenAt.UTC()
	return &rec, nil
}

// Register upserts one caller device by (user_id, device_id), refreshing the
// token and last_seen_at while preserving the row id and created_at. The
// returned record omits both token columns.
func (s *PushTokenStore) Register(
	ctx context.Context,
	params PushTokenRegisterParams,
) (*PushTokenRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("register push token", ctx); err != nil {
		return nil, err
	}
	expoToken, err := requireStoreDataText(params.ExpoToken, "expo_token")
	if err != nil {
		return nil, err
	}
	deviceID, err := requireStoreDataText(params.DeviceID, "device_id")
	if err != nil {
		return nil, err
	}
	platform, err := requireStoreDataText(params.Platform, "platform")
	if err != nil {
		return nil, err
	}
	app, err := requireStoreDataText(params.App, "app")
	if err != nil {
		return nil, err
	}
	now := s.utcNow()
	rec, err := scanPushToken(s.db.QueryRowContext(ctx, `INSERT INTO push_tokens (
			id, user_id, expo_token, device_id, platform, app, app_version,
			locale, apns_environment, live_activity_push_to_start_token,
			created_at, last_seen_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $11
		)
		ON CONFLICT (user_id, device_id) DO UPDATE SET
			expo_token = EXCLUDED.expo_token,
			platform = EXCLUDED.platform,
			app = EXCLUDED.app,
			app_version = EXCLUDED.app_version,
			locale = EXCLUDED.locale,
			apns_environment = EXCLUDED.apns_environment,
			live_activity_push_to_start_token = EXCLUDED.live_activity_push_to_start_token,
			last_seen_at = EXCLUDED.last_seen_at
		RETURNING `+pushTokenSelectColumns,
		uuid.NewString(), s.userID, expoToken, deviceID, platform, app,
		ptrValue(params.AppVersion), ptrValue(params.Locale),
		ptrValue(params.APNSEnvironment), ptrValue(params.LiveActivityPushToStartToken), now))
	if err != nil {
		return nil, mapStoreDataError("register push token", ctx, err)
	}
	return rec, nil
}

// Unregister removes the caller's device registration. When expoToken is
// supplied it must also match, so a stale token cannot delete a newer row.
func (s *PushTokenStore) Unregister(
	ctx context.Context,
	deviceID string,
	expoToken *string,
) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := dataContextError("unregister push token", ctx); err != nil {
		return false, err
	}
	deviceID, err := requireStoreDataText(deviceID, "device_id")
	if err != nil {
		return false, err
	}
	query := `DELETE FROM push_tokens WHERE user_id = $1 AND device_id = $2`
	args := []any{s.userID, deviceID}
	if expoToken != nil {
		if strings.TrimSpace(*expoToken) == "" {
			return false, fmt.Errorf("%w: expo_token must not be empty", ErrDataInvalidArgument)
		}
		args = append(args, *expoToken)
		query += " AND expo_token = $3"
	}
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, mapStoreDataError("unregister push token", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapStoreDataError("unregister push token", ctx, err)
	}
	return affected > 0, nil
}
