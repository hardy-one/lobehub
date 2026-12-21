package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func TestPushTokenStoreUpsertUniqueAndUnregister(t *testing.T) {
	ctx := testContext(t)
	resetDatabase(t)
	insertUser(t, "user_1")
	insertUser(t, "user_2")

	start := time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC)
	current := start
	clock := func() time.Time { return current }
	store1 := store.NewPushTokenStore(testDB, store.PushTokenStoreOptions{
		UserID: "user_1", Clock: clock,
	})
	store2 := store.NewPushTokenStore(testDB, store.PushTokenStoreOptions{
		UserID: "user_2", Clock: clock,
	})

	expo := "ExponentPushToken[first-token]"
	live := "live-activity-token-1"
	appVersion := "1.0.0"
	locale := "en-US"
	apns := "sandbox"
	registered, err := store1.Register(ctx, store.PushTokenRegisterParams{
		ExpoToken: expo, DeviceID: "device-1", Platform: "ios", App: "lobehub",
		AppVersion: &appVersion, Locale: &locale, APNSEnvironment: &apns,
		LiveActivityPushToStartToken: &live,
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if registered.ID == "" || registered.UserID != "user_1" || registered.DeviceID != "device-1" ||
		registered.Platform != "ios" || registered.App != "lobehub" ||
		registered.APNSEnvironment == nil || *registered.APNSEnvironment != apns ||
		registered.AppVersion == nil || *registered.AppVersion != appVersion ||
		registered.Locale == nil || *registered.Locale != locale ||
		!registered.CreatedAt.Equal(start) || !registered.LastSeenAt.Equal(start) {
		t.Fatalf("registered = %+v", registered)
	}

	var storedExpo, storedLive string
	if err := testDB.QueryRowContext(ctx,
		`SELECT expo_token, live_activity_push_to_start_token FROM push_tokens WHERE id = $1`,
		registered.ID).Scan(&storedExpo, &storedLive); err != nil {
		t.Fatalf("query stored push token: %v", err)
	}
	if storedExpo != expo || storedLive != live {
		t.Fatalf("stored token columns = %q/%q", storedExpo, storedLive)
	}

	// Re-registering the same device upserts in place and preserves created_at.
	current = start.Add(time.Hour)
	newExpo := "ExponentPushToken[second-token]"
	newLive := "live-activity-token-2"
	newVersion := "2.0.0"
	newLocale := "zh-CN"
	production := "production"
	updated, err := store1.Register(ctx, store.PushTokenRegisterParams{
		ExpoToken: newExpo, DeviceID: "device-1", Platform: "android", App: "lobehub",
		AppVersion: &newVersion, Locale: &newLocale, APNSEnvironment: &production,
		LiveActivityPushToStartToken: &newLive,
	})
	if err != nil {
		t.Fatalf("re-Register: %v", err)
	}
	if updated.ID != registered.ID || !updated.CreatedAt.Equal(start) ||
		!updated.LastSeenAt.Equal(current) || updated.Platform != "android" ||
		updated.AppVersion == nil || *updated.AppVersion != newVersion ||
		updated.Locale == nil || *updated.Locale != newLocale ||
		updated.APNSEnvironment == nil || *updated.APNSEnvironment != production {
		t.Fatalf("updated registration = %+v", updated)
	}
	if err := testDB.QueryRowContext(ctx,
		`SELECT expo_token, live_activity_push_to_start_token FROM push_tokens WHERE id = $1`,
		registered.ID).Scan(&storedExpo, &storedLive); err != nil {
		t.Fatalf("query refreshed push token: %v", err)
	}
	if storedExpo != newExpo || storedLive != newLive {
		t.Fatalf("refreshed token columns = %q/%q", storedExpo, storedLive)
	}
	var rowCount int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM push_tokens WHERE user_id = 'user_1' AND device_id = 'device-1'`).
		Scan(&rowCount); err != nil || rowCount != 1 {
		t.Fatalf("device row count = %d, %v", rowCount, err)
	}

	// The unique (user_id, device_id) index is enforced by PostgreSQL.
	_, err = testDB.ExecContext(ctx, `INSERT INTO push_tokens
		(id, user_id, expo_token, device_id, platform, app)
		VALUES ('20000000-0000-4000-8000-000000000001', 'user_1', 'raw', 'device-1', 'ios', 'lobehub')`)
	if err == nil {
		t.Fatal("duplicate (user_id, device_id) insert unexpectedly succeeded")
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" ||
		pgErr.ConstraintName != "idx_push_tokens_user_device" {
		t.Fatalf("duplicate insert error = %v", err)
	}

	// Same device on another user, and another device on the same user, are
	// distinct registrations.
	otherExpo := "ExponentPushToken[other]"
	other, err := store2.Register(ctx, store.PushTokenRegisterParams{
		ExpoToken: otherExpo, DeviceID: "device-1", Platform: "android", App: "lobehub",
	})
	if err != nil || other.ID == registered.ID || other.UserID != "user_2" {
		t.Fatalf("other-user Register = %+v, %v", other, err)
	}
	secondDevice, err := store1.Register(ctx, store.PushTokenRegisterParams{
		ExpoToken: "ExponentPushToken[device-2]", DeviceID: "device-2",
		Platform: "ios", App: "lobehub",
	})
	if err != nil || secondDevice.ID == registered.ID {
		t.Fatalf("second-device Register = %+v, %v", secondDevice, err)
	}

	badAPNS := "staging"
	if _, err := store1.Register(ctx, store.PushTokenRegisterParams{
		ExpoToken: "ExponentPushToken[bad-apns]", DeviceID: "device-3",
		Platform: "ios", App: "lobehub", APNSEnvironment: &badAPNS,
	}); !errors.Is(err, store.ErrDataInvalidInput) {
		t.Fatalf("invalid apns environment err = %v", err)
	}

	// Unregister requires the exact caller/device and, when supplied, the
	// matching stale token.
	wrongToken := "ExponentPushToken[stale]"
	if deleted, err := store1.Unregister(ctx, "device-1", &wrongToken); err != nil || deleted {
		t.Fatalf("wrong-token Unregister = %v, %v", deleted, err)
	}
	if deleted, err := store2.Unregister(ctx, "device-1", nil); err != nil || !deleted {
		t.Fatalf("other-user Unregister = %v, %v", deleted, err)
	}
	if deleted, err := store1.Unregister(ctx, "device-1", &newExpo); err != nil || !deleted {
		t.Fatalf("matching-token Unregister = %v, %v", deleted, err)
	}
	if deleted, err := store1.Unregister(ctx, "device-1", nil); err != nil || deleted {
		t.Fatalf("second Unregister = %v, %v", deleted, err)
	}
	emptyToken := " "
	if _, err := store1.Unregister(ctx, "device-2", &emptyToken); !errors.Is(err, store.ErrDataInvalidArgument) {
		t.Fatalf("empty expo token Unregister err = %v", err)
	}
	if deleted, err := store1.Unregister(ctx, "device-2", nil); err != nil || !deleted {
		t.Fatalf("tokenless Unregister = %v, %v", deleted, err)
	}
	if _, err := store.NewPushTokenStore(nil, store.PushTokenStoreOptions{UserID: "user_1"}).
		Register(ctx, store.PushTokenRegisterParams{
			ExpoToken: "t", DeviceID: "d", Platform: "ios", App: "lobehub",
		}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db Register err = %v", err)
	}
}
