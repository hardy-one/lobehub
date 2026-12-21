package app

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// PushTokenActor is the verified caller derived from kernel.ActorContext.
type PushTokenActor struct {
	UserID        string
	WorkspaceID   string
	PrincipalType kernel.AuthPrincipalType
}

// PushTokenServiceOption configures a PushTokenService.
type PushTokenServiceOption func(*PushTokenService)

// WithPushTokenClock overrides the service clock.
func WithPushTokenClock(now func() time.Time) PushTokenServiceOption {
	return func(s *PushTokenService) {
		if now != nil {
			s.now = now
		}
	}
}

// PushTokenService owns push registration validation and safe metadata reads.
type PushTokenService struct {
	db  *sql.DB
	now func() time.Time
}

// NewPushTokenService creates the service over db.
func NewPushTokenService(db *sql.DB, opts ...PushTokenServiceOption) *PushTokenService {
	s := &PushTokenService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *PushTokenService) storeFor(userID string) *store.PushTokenStore {
	now := time.Now
	if s != nil && s.now != nil {
		now = s.now
	}
	return store.NewPushTokenStore(s.db, store.PushTokenStoreOptions{UserID: userID, Clock: now})
}

func normalizePushTokenActor(actor PushTokenActor) (string, error) {
	userID, _, err := normalizeDataActor(actor.UserID, actor.WorkspaceID, actor.PrincipalType)
	return userID, err
}

// RegisterPushTokenInput mirrors the baseline pushToken.register fields.
type RegisterPushTokenInput struct {
	DeviceID                     string
	ExpoToken                    string
	Platform                     string
	App                          *string
	AppVersion                   *string
	Locale                       *string
	APNSEnvironment              *string
	LiveActivityPushToStartToken *string
}

// RegisterPushToken validates and upserts the caller's device registration.
func (s *PushTokenService) RegisterPushToken(
	ctx context.Context,
	actor PushTokenActor,
	input RegisterPushTokenInput,
) (*store.PushTokenRecord, error) {
	userID, err := normalizePushTokenActor(actor)
	if err != nil {
		return nil, err
	}
	app := core.PushAppLobeHub
	if input.App != nil {
		app = *input.App
		if app == "" {
			return nil, badRequest("app must be lobehub or lobot")
		}
	}
	if err := core.ValidatePushTokenRegister(core.PushTokenRegisterInput{
		DeviceID:                     input.DeviceID,
		ExpoToken:                    input.ExpoToken,
		Platform:                     input.Platform,
		App:                          app,
		AppVersion:                   input.AppVersion,
		Locale:                       input.Locale,
		APNSEnvironment:              input.APNSEnvironment,
		LiveActivityPushToStartToken: input.LiveActivityPushToStartToken,
	}); err != nil {
		return nil, badRequest(err.Error())
	}
	rec, err := s.storeFor(userID).Register(ctx, store.PushTokenRegisterParams{
		ExpoToken:                    input.ExpoToken,
		DeviceID:                     input.DeviceID,
		Platform:                     input.Platform,
		App:                          app,
		AppVersion:                   input.AppVersion,
		Locale:                       input.Locale,
		APNSEnvironment:              input.APNSEnvironment,
		LiveActivityPushToStartToken: input.LiveActivityPushToStartToken,
	})
	if err != nil {
		return nil, mapIdentityDataStoreError("register push token", err)
	}
	return rec, nil
}

// UnregisterPushToken deletes the caller's device registration. It is
// idempotent and reports success even when no matching row exists.
func (s *PushTokenService) UnregisterPushToken(
	ctx context.Context,
	actor PushTokenActor,
	deviceID string,
	expoToken *string,
) error {
	userID, err := normalizePushTokenActor(actor)
	if err != nil {
		return err
	}
	if strings.TrimSpace(deviceID) == "" {
		return badRequest(core.ErrPushDeviceIDRequired.Error())
	}
	if expoToken != nil && strings.TrimSpace(*expoToken) == "" {
		return badRequest("expoToken must not be empty")
	}
	if _, err := s.storeFor(userID).Unregister(ctx, deviceID, expoToken); err != nil {
		return mapIdentityDataStoreError("unregister push token", err)
	}
	return nil
}
