package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

// AuthUserProfilePort is the persistence port for public.users operations
// consumed by AuthService.
type AuthUserProfilePort interface {
	Get(ctx context.Context) (*store.UserProfileRecord, error)
	Ensure(ctx context.Context) (*store.UserProfileRecord, error)
	Create(ctx context.Context, params store.UserProfileCreateParams) (*store.UserProfileRecord, error)
	Update(ctx context.Context, params store.UserProfileUpdateParams) (*store.UserProfileRecord, error)
	Delete(ctx context.Context) (bool, error)
	FindByEmail(ctx context.Context, email string) (*store.UserProfileRecord, error)
	FindByUsername(ctx context.Context, username string) (*store.UserProfileRecord, error)
	FindByPhone(ctx context.Context, phone string) (*store.UserProfileRecord, error)
}

// AuthAccountPort is the persistence port for public.accounts operations.
type AuthAccountPort interface {
	List(ctx context.Context, page store.AuthPageOptions) ([]store.UserAccountRecord, error)
	Get(ctx context.Context, id string) (*store.UserAccountRecord, error)
	Create(ctx context.Context, params store.CreateUserAccountParams) (*store.UserAccountRecord, error)
	Update(ctx context.Context, id string, params store.UpdateUserAccountParams) (*store.UserAccountRecord, error)
	Delete(ctx context.Context, id string) (bool, error)
}

// AuthSessionPort is the persistence port for public.auth_sessions operations.
type AuthSessionPort interface {
	List(ctx context.Context, page store.AuthPageOptions) ([]store.AuthSessionRecord, error)
	Get(ctx context.Context, id string) (*store.AuthSessionRecord, error)
	Create(ctx context.Context, params store.CreateAuthSessionParams) (*store.AuthSessionRecord, error)
	Update(ctx context.Context, id string, params store.UpdateAuthSessionParams) (*store.AuthSessionRecord, error)
	Delete(ctx context.Context, id string) (bool, error)
	DeleteAll(ctx context.Context) (int64, error)
	DeleteExpired(ctx context.Context) (int64, error)
}

// AuthVerificationPort is the persistence port for public.verifications
// operations.
type AuthVerificationPort interface {
	List(ctx context.Context, opts store.ListVerificationsOptions) ([]store.VerificationRecord, error)
	GetByID(ctx context.Context, id string) (*store.VerificationRecord, error)
	FindByIdentifier(ctx context.Context, identifier string) (*store.VerificationRecord, error)
	Create(ctx context.Context, params store.CreateVerificationParams) (*store.VerificationRecord, error)
	Update(ctx context.Context, id string, params store.UpdateVerificationParams) (*store.VerificationRecord, error)
	DeleteByID(ctx context.Context, id string) (bool, error)
	DeleteByIdentifier(ctx context.Context, identifier string) (int64, error)
	DeleteExpired(ctx context.Context) (int64, error)
	Consume(ctx context.Context, identifier string, guard func(identifier, value string) bool) (*store.VerificationRecord, error)
}

// AuthPasskeyPort is the persistence port for public.passkey operations.
type AuthPasskeyPort interface {
	List(ctx context.Context, page store.AuthPageOptions) ([]store.PasskeyRecord, error)
	Get(ctx context.Context, id string) (*store.PasskeyRecord, error)
	CredentialExists(ctx context.Context, credentialID string) (bool, error)
	Create(ctx context.Context, params store.CreatePasskeyParams) (*store.PasskeyRecord, error)
	Update(ctx context.Context, id string, params store.UpdatePasskeyParams) (*store.PasskeyRecord, error)
	Delete(ctx context.Context, id string) (bool, error)
}

// AuthTwoFactorPort is the persistence port for public.two_factor operations.
type AuthTwoFactorPort interface {
	Get(ctx context.Context) (*store.TwoFactorRecord, error)
	Set(ctx context.Context, params store.SetTwoFactorParams) (*store.TwoFactorRecord, error)
	Delete(ctx context.Context) (int64, error)
}

// AuthStores bundles the per-actor persistence ports used by AuthService.
type AuthStores struct {
	Profiles      AuthUserProfilePort
	Accounts      AuthAccountPort
	Sessions      AuthSessionPort
	Verifications AuthVerificationPort
	Passkeys      AuthPasskeyPort
	TwoFactors    AuthTwoFactorPort
}

var (
	_ AuthUserProfilePort  = (*store.UserProfileStore)(nil)
	_ AuthAccountPort      = (*store.AccountStore)(nil)
	_ AuthSessionPort      = (*store.AuthSessionStore)(nil)
	_ AuthVerificationPort = (*store.VerificationStore)(nil)
	_ AuthPasskeyPort      = (*store.PasskeyStore)(nil)
	_ AuthTwoFactorPort    = (*store.TwoFactorStore)(nil)
)
