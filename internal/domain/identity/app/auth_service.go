package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// AuthActor is the verified caller facts consumed by AuthService. It is
// derived exclusively from kernel.ActorContext by the API adapter. WorkspaceID
// is carried for observability only: the six authentication tables have no
// workspace_id column, so all operations stay pinned to UserID.
type AuthActor struct {
	UserID        string
	WorkspaceID   string
	PrincipalType kernel.AuthPrincipalType
}

// AuthService is the app layer for the coarse-grained identity authentication
// tables. It owns actor validation, profile field normalization/validation,
// uniqueness pre-checks, ownership checks for verifications and typed error
// mapping.
type AuthService struct {
	now          func() time.Time
	idGenerator  func() (string, error)
	storeFactory func(actor AuthActor) AuthStores
}

// AuthServiceOption configures an AuthService.
type AuthServiceOption func(*AuthService)

// WithAuthClock overrides the service/store clock.
func WithAuthClock(now func() time.Time) AuthServiceOption {
	return func(s *AuthService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithAuthIDGenerator overrides store id generation (tests).
func WithAuthIDGenerator(fn func() (string, error)) AuthServiceOption {
	return func(s *AuthService) {
		if fn != nil {
			s.idGenerator = fn
		}
	}
}

// WithAuthStoreFactory injects custom persistence ports (tests).
func WithAuthStoreFactory(factory func(actor AuthActor) AuthStores) AuthServiceOption {
	return func(s *AuthService) {
		if factory != nil {
			s.storeFactory = factory
		}
	}
}

// NewAuthService creates the service over db.
func NewAuthService(db *sql.DB, opts ...AuthServiceOption) *AuthService {
	s := &AuthService{now: time.Now}
	s.storeFactory = func(actor AuthActor) AuthStores {
		storeOpts := store.AuthStoreOptions{
			UserID:      actor.UserID,
			Clock:       s.now,
			IDGenerator: s.idGenerator,
		}
		return AuthStores{
			Profiles:      store.NewUserProfileStore(db, storeOpts),
			Accounts:      store.NewAccountStore(db, storeOpts),
			Sessions:      store.NewAuthSessionStore(db, storeOpts),
			Verifications: store.NewVerificationStore(db, storeOpts),
			Passkeys:      store.NewPasskeyStore(db, storeOpts),
			TwoFactors:    store.NewTwoFactorStore(db, storeOpts),
		}
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *AuthService) clock() func() time.Time {
	if s != nil && s.now != nil {
		return s.now
	}
	return time.Now
}

func (s *AuthService) nowUTC() time.Time {
	return s.clock()().UTC()
}

func authorizeAuthActor(actor AuthActor) error {
	if strings.TrimSpace(actor.UserID) == "" {
		return unauthenticated("authentication required")
	}
	switch actor.PrincipalType {
	case kernel.PrincipalBrowserSession, kernel.PrincipalOIDC, kernel.PrincipalAPIKey,
		kernel.PrincipalInternal:
		return nil
	default:
		return unauthenticated("authentication required")
	}
}

func (s *AuthService) storesFor(actor AuthActor) (AuthStores, error) {
	if err := authorizeAuthActor(actor); err != nil {
		return AuthStores{}, err
	}
	if s == nil || s.storeFactory == nil {
		return AuthStores{}, internalError("auth service", errors.New("nil auth service"))
	}
	stores := s.storeFactory(actor)
	if stores.Profiles == nil || stores.Accounts == nil || stores.Sessions == nil ||
		stores.Verifications == nil || stores.Passkeys == nil || stores.TwoFactors == nil {
		return AuthStores{}, internalError("auth service", errors.New("incomplete auth store factory"))
	}
	return stores, nil
}

func mapAuthStoreError(operation string, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, store.ErrAuthInvalidArgument):
		return badRequest("invalid request")
	case errors.Is(err, store.ErrAuthEmptyUpdate):
		return badRequest("value must contain at least one field")
	case errors.Is(err, store.ErrAuthEmailTaken):
		return alreadyExists("email already exists")
	case errors.Is(err, store.ErrAuthUsernameTaken):
		return alreadyExists("username already exists")
	case errors.Is(err, store.ErrAuthPhoneTaken):
		return alreadyExists("phone already exists")
	case errors.Is(err, store.ErrAuthNormalizedEmailTaken):
		return alreadyExists("normalized email already exists")
	case errors.Is(err, store.ErrAuthUserIDTaken):
		return alreadyExists("user profile already exists")
	case errors.Is(err, store.ErrAuthAccountIDTaken):
		return alreadyExists("account already exists")
	case errors.Is(err, store.ErrAuthAuthSessionIDTaken):
		return alreadyExists("auth session already exists")
	case errors.Is(err, store.ErrAuthAuthSessionTokenTaken):
		return alreadyExists("auth session token already exists")
	case errors.Is(err, store.ErrAuthVerificationIDTaken):
		return alreadyExists("verification already exists")
	case errors.Is(err, store.ErrAuthPasskeyIDTaken):
		return alreadyExists("passkey already exists")
	case errors.Is(err, store.ErrAuthPasskeyCredentialTaken):
		return alreadyExists("credential id already registered")
	case errors.Is(err, store.ErrAuthTwoFactorIDTaken):
		return alreadyExists("two factor already exists")
	case errors.Is(err, store.ErrAuthConflict):
		return alreadyExists("resource already exists")
	case errors.Is(err, store.ErrAuthPendingTransfer):
		return failedPrecondition("account deletion is blocked by a pending transfer")
	case errors.Is(err, store.ErrAuthReferenceViolation):
		return failedPrecondition("referenced user does not exist")
	case errors.Is(err, store.ErrAuthInvalidInput):
		return badRequest("invalid auth input")
	default:
		return internalError(operation, err)
	}
}

func profileValidationError(err error) error {
	switch {
	case errors.Is(err, core.ErrUsernameRequired):
		return badRequest("username must not be empty")
	case errors.Is(err, core.ErrUsernameTooLong):
		return badRequest("username must be at most 64 characters")
	case errors.Is(err, core.ErrUsernameInvalid):
		return badRequest("username may contain only letters, numbers and underscores")
	case errors.Is(err, core.ErrFullNameTooLong):
		return badRequest("fullName must be at most 64 characters")
	case errors.Is(err, core.ErrInterestTooLong):
		return badRequest("each interest must be at most 64 characters")
	default:
		return badRequest("invalid profile value")
	}
}

func cloneJSONMap(value map[string]any) map[string]any {
	if value == nil {
		return nil
	}
	copied := make(map[string]any, len(value))
	for key, item := range value {
		copied[key] = item
	}
	return copied
}

func cloneStringSlice(values []string) []string {
	if values == nil {
		return nil
	}
	copied := make([]string, len(values))
	copy(copied, values)
	return copied
}

func copyStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

// CreateUserProfileInput creates the caller's users row.
type CreateUserProfileInput struct {
	Username        *string
	Email           *string
	Phone           *string
	Avatar          *string
	FirstName       *string
	LastName        *string
	FullName        *string
	IsOnboarded     *bool
	Preference      map[string]any
	Onboarding      map[string]any
	AgentOnboarding map[string]any
	Interests       []string
}

// UpdateUserProfileInput patches user-editable profile fields.
type UpdateUserProfileInput struct {
	Username        store.Optional[*string]
	Email           store.Optional[*string]
	Phone           store.Optional[*string]
	Avatar          store.Optional[*string]
	FirstName       store.Optional[*string]
	LastName        store.Optional[*string]
	FullName        store.Optional[*string]
	IsOnboarded     store.Optional[*bool]
	Preference      store.Optional[*map[string]any]
	Onboarding      store.Optional[*map[string]any]
	AgentOnboarding store.Optional[*map[string]any]
	Interests       store.Optional[*[]string]
}

// GetUserProfile returns the caller's profile.
func (s *AuthService) GetUserProfile(ctx context.Context, actor AuthActor) (*store.UserProfileRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	rec, err := stores.Profiles.Get(ctx)
	if err != nil {
		return nil, mapAuthStoreError("get user profile", err)
	}
	if rec == nil {
		return nil, notFoundMessage("user profile not found")
	}
	return rec, nil
}

// EnsureUserProfile creates the caller's profile row when absent and returns
// the current row.
func (s *AuthService) EnsureUserProfile(ctx context.Context, actor AuthActor) (*store.UserProfileRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	rec, err := stores.Profiles.Ensure(ctx)
	if err != nil {
		return nil, mapAuthStoreError("ensure user profile", err)
	}
	if rec == nil {
		return nil, internalError("ensure user profile", errors.New("store returned nil profile"))
	}
	return rec, nil
}

// CreateUserProfile inserts the caller's profile row.
func (s *AuthService) CreateUserProfile(ctx context.Context, actor AuthActor, input CreateUserProfileInput) (*store.UserProfileRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	params := store.UserProfileCreateParams{}
	if input.Username != nil {
		if strings.TrimSpace(*input.Username) != "" {
			normalized, normalizeErr := core.NormalizeUsername(*input.Username)
			if normalizeErr != nil {
				return nil, profileValidationError(normalizeErr)
			}
			params.Username = &normalized
		}
	}
	if input.Email != nil {
		params.Email = core.NormalizeUniqueIdentityValue(*input.Email)
	}
	if input.Phone != nil {
		params.Phone = core.NormalizeUniqueIdentityValue(*input.Phone)
	}
	params.Avatar = copyStringPtr(input.Avatar)
	params.FirstName = copyStringPtr(input.FirstName)
	params.LastName = copyStringPtr(input.LastName)
	if input.FullName != nil {
		normalized, normalizeErr := core.NormalizeFullName(*input.FullName)
		if normalizeErr != nil {
			return nil, profileValidationError(normalizeErr)
		}
		params.FullName = &normalized
	}
	if input.IsOnboarded != nil {
		copied := *input.IsOnboarded
		params.IsOnboarded = &copied
	}
	params.Preference = cloneJSONMap(input.Preference)
	params.Onboarding = cloneJSONMap(input.Onboarding)
	params.AgentOnboarding = cloneJSONMap(input.AgentOnboarding)
	if input.Interests != nil {
		if validateErr := core.ValidateInterests(input.Interests); validateErr != nil {
			return nil, profileValidationError(validateErr)
		}
		copied := cloneStringSlice(input.Interests)
		params.Interests = &copied
	}
	if err := checkProfileUniqueFields(ctx, stores.Profiles, actor.UserID, params.Username, params.Email, params.Phone); err != nil {
		return nil, err
	}
	rec, err := stores.Profiles.Create(ctx, params)
	if err != nil {
		return nil, mapAuthStoreError("create user profile", err)
	}
	if rec == nil {
		return nil, internalError("create user profile", errors.New("store returned nil profile"))
	}
	return rec, nil
}

func checkProfileUniqueFields(ctx context.Context, profiles AuthUserProfilePort, actorUserID string, username, email, phone *string) error {
	if username != nil {
		existing, err := profiles.FindByUsername(ctx, *username)
		if err != nil {
			return mapAuthStoreError("find user profile by username", err)
		}
		if existing != nil && existing.ID != actorUserID {
			return alreadyExists("username already exists")
		}
	}
	if email != nil {
		existing, err := profiles.FindByEmail(ctx, *email)
		if err != nil {
			return mapAuthStoreError("find user profile by email", err)
		}
		if existing != nil && existing.ID != actorUserID {
			return alreadyExists("email already exists")
		}
	}
	if phone != nil {
		existing, err := profiles.FindByPhone(ctx, *phone)
		if err != nil {
			return mapAuthStoreError("find user profile by phone", err)
		}
		if existing != nil && existing.ID != actorUserID {
			return alreadyExists("phone already exists")
		}
	}
	return nil
}

// UpdateUserProfile patches the caller's profile row.
func (s *AuthService) UpdateUserProfile(ctx context.Context, actor AuthActor, input UpdateUserProfileInput) (*store.UserProfileRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	update := store.UserProfileUpdateParams{}
	hasField := false
	if input.Username.Set {
		hasField = true
		if input.Username.Value == nil {
			update.Username = store.SetOptional[*string](nil)
		} else {
			normalized, normalizeErr := core.NormalizeUsername(*input.Username.Value)
			if normalizeErr != nil {
				return nil, profileValidationError(normalizeErr)
			}
			update.Username = store.SetOptional(&normalized)
		}
	}
	if input.Email.Set {
		hasField = true
		if input.Email.Value == nil {
			update.Email = store.SetOptional[*string](nil)
		} else {
			update.Email = store.SetOptional(core.NormalizeUniqueIdentityValue(*input.Email.Value))
		}
	}
	if input.Phone.Set {
		hasField = true
		if input.Phone.Value == nil {
			update.Phone = store.SetOptional[*string](nil)
		} else {
			update.Phone = store.SetOptional(core.NormalizeUniqueIdentityValue(*input.Phone.Value))
		}
	}
	if input.Avatar.Set {
		hasField = true
		update.Avatar = store.SetOptional(copyStringPtr(input.Avatar.Value))
	}
	if input.FirstName.Set {
		hasField = true
		update.FirstName = store.SetOptional(copyStringPtr(input.FirstName.Value))
	}
	if input.LastName.Set {
		hasField = true
		update.LastName = store.SetOptional(copyStringPtr(input.LastName.Value))
	}
	if input.FullName.Set {
		hasField = true
		if input.FullName.Value == nil {
			update.FullName = store.SetOptional[*string](nil)
		} else {
			normalized, normalizeErr := core.NormalizeFullName(*input.FullName.Value)
			if normalizeErr != nil {
				return nil, profileValidationError(normalizeErr)
			}
			update.FullName = store.SetOptional(&normalized)
		}
	}
	if input.IsOnboarded.Set {
		hasField = true
		if input.IsOnboarded.Value == nil {
			update.IsOnboarded = store.SetOptional[*bool](nil)
		} else {
			copied := *input.IsOnboarded.Value
			update.IsOnboarded = store.SetOptional(&copied)
		}
	}
	applyJSONPatch := func(patch store.Optional[*map[string]any]) store.Optional[*map[string]any] {
		if patch.Value == nil || *patch.Value == nil {
			return store.SetOptional[*map[string]any](nil)
		}
		copied := cloneJSONMap(*patch.Value)
		return store.SetOptional(&copied)
	}
	if input.Preference.Set {
		hasField = true
		update.Preference = applyJSONPatch(input.Preference)
	}
	if input.Onboarding.Set {
		hasField = true
		update.Onboarding = applyJSONPatch(input.Onboarding)
	}
	if input.AgentOnboarding.Set {
		hasField = true
		update.AgentOnboarding = applyJSONPatch(input.AgentOnboarding)
	}
	if input.Interests.Set {
		hasField = true
		if input.Interests.Value == nil {
			update.Interests = store.SetOptional[*[]string](nil)
		} else {
			if validateErr := core.ValidateInterests(*input.Interests.Value); validateErr != nil {
				return nil, profileValidationError(validateErr)
			}
			copied := cloneStringSlice(*input.Interests.Value)
			update.Interests = store.SetOptional(&copied)
		}
	}
	if !hasField {
		return nil, badRequest("value must contain at least one field")
	}

	var username, email, phone *string
	if update.Username.Set {
		username = update.Username.Value
	}
	if update.Email.Set {
		email = update.Email.Value
	}
	if update.Phone.Set {
		phone = update.Phone.Value
	}
	if err := checkProfileUniqueFields(ctx, stores.Profiles, actor.UserID, username, email, phone); err != nil {
		return nil, err
	}
	rec, err := stores.Profiles.Update(ctx, update)
	if err != nil {
		return nil, mapAuthStoreError("update user profile", err)
	}
	if rec == nil {
		return nil, notFoundMessage("user profile not found")
	}
	return rec, nil
}

// DeleteUserProfile deletes the caller's profile row.
func (s *AuthService) DeleteUserProfile(ctx context.Context, actor AuthActor) (bool, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return false, err
	}
	deleted, err := stores.Profiles.Delete(ctx)
	if err != nil {
		return false, mapAuthStoreError("delete user profile", err)
	}
	return deleted, nil
}

// CreateUserAccountInput creates one linked provider account.
type CreateUserAccountInput struct {
	ID                    string
	AccountID             string
	ProviderID            string
	Scope                 *string
	AccessToken           *string
	RefreshToken          *string
	IDToken               *string
	PasswordHash          *string
	AccessTokenExpiresAt  *time.Time
	RefreshTokenExpiresAt *time.Time
}

// UpdateUserAccountInput patches nullable account columns.
type UpdateUserAccountInput struct {
	Scope                 store.Optional[*string]
	AccessToken           store.Optional[*string]
	RefreshToken          store.Optional[*string]
	IDToken               store.Optional[*string]
	PasswordHash          store.Optional[*string]
	AccessTokenExpiresAt  store.Optional[*time.Time]
	RefreshTokenExpiresAt store.Optional[*time.Time]
}

// ListUserAccounts lists the caller's provider accounts.
func (s *AuthService) ListUserAccounts(ctx context.Context, actor AuthActor, page store.AuthPageOptions) ([]store.UserAccountRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	records, err := stores.Accounts.List(ctx, page)
	if err != nil {
		return nil, mapAuthStoreError("list user accounts", err)
	}
	return records, nil
}

// GetUserAccount returns one owned provider account.
func (s *AuthService) GetUserAccount(ctx context.Context, actor AuthActor, id string) (*store.UserAccountRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	rec, err := stores.Accounts.Get(ctx, id)
	if err != nil {
		return nil, mapAuthStoreError("get user account", err)
	}
	if rec == nil {
		return nil, notFoundMessage("account not found")
	}
	return rec, nil
}

// CreateUserAccount inserts one provider account for the caller.
func (s *AuthService) CreateUserAccount(ctx context.Context, actor AuthActor, input CreateUserAccountInput) (*store.UserAccountRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.AccountID) == "" {
		return nil, badRequest("accountId is required")
	}
	if strings.TrimSpace(input.ProviderID) == "" {
		return nil, badRequest("providerId is required")
	}
	rec, err := stores.Accounts.Create(ctx, store.CreateUserAccountParams{
		ID:                    input.ID,
		AccountID:             input.AccountID,
		ProviderID:            input.ProviderID,
		Scope:                 copyStringPtr(input.Scope),
		AccessToken:           copyStringPtr(input.AccessToken),
		RefreshToken:          copyStringPtr(input.RefreshToken),
		IDToken:               copyStringPtr(input.IDToken),
		PasswordHash:          copyStringPtr(input.PasswordHash),
		AccessTokenExpiresAt:  input.AccessTokenExpiresAt,
		RefreshTokenExpiresAt: input.RefreshTokenExpiresAt,
	})
	if err != nil {
		return nil, mapAuthStoreError("create user account", err)
	}
	return rec, nil
}

// UpdateUserAccount patches one owned provider account.
func (s *AuthService) UpdateUserAccount(ctx context.Context, actor AuthActor, id string, input UpdateUserAccountInput) (*store.UserAccountRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	if !input.Scope.Set && !input.AccessToken.Set && !input.RefreshToken.Set && !input.IDToken.Set &&
		!input.PasswordHash.Set && !input.AccessTokenExpiresAt.Set && !input.RefreshTokenExpiresAt.Set {
		return nil, badRequest("value must contain at least one field")
	}
	rec, err := stores.Accounts.Update(ctx, id, store.UpdateUserAccountParams{
		Scope:                 input.Scope,
		AccessToken:           input.AccessToken,
		RefreshToken:          input.RefreshToken,
		IDToken:               input.IDToken,
		PasswordHash:          input.PasswordHash,
		AccessTokenExpiresAt:  input.AccessTokenExpiresAt,
		RefreshTokenExpiresAt: input.RefreshTokenExpiresAt,
	})
	if err != nil {
		return nil, mapAuthStoreError("update user account", err)
	}
	if rec == nil {
		return nil, notFoundMessage("account not found")
	}
	return rec, nil
}

// DeleteUserAccount removes one owned provider account.
func (s *AuthService) DeleteUserAccount(ctx context.Context, actor AuthActor, id string) (bool, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(id) == "" {
		return false, badRequest("id is required")
	}
	deleted, err := stores.Accounts.Delete(ctx, id)
	if err != nil {
		return false, mapAuthStoreError("delete user account", err)
	}
	return deleted, nil
}

// AuthSessionView is a session record with expiry evaluated at call time.
type AuthSessionView struct {
	Record  store.AuthSessionRecord
	Expired bool
}

func (s *AuthService) sessionView(rec store.AuthSessionRecord) AuthSessionView {
	return AuthSessionView{
		Record:  rec,
		Expired: core.IsAuthSessionExpired(rec.ExpiresAt, s.nowUTC()),
	}
}

// CreateAuthSessionInput creates one login session for the caller.
type CreateAuthSessionInput struct {
	ID             string
	Token          string
	ExpiresAt      time.Time
	IPAddress      *string
	UserAgent      *string
	ImpersonatedBy *string
}

// UpdateAuthSessionInput patches one owned login session.
type UpdateAuthSessionInput struct {
	Token          *string
	ExpiresAt      *time.Time
	IPAddress      store.Optional[*string]
	UserAgent      store.Optional[*string]
	ImpersonatedBy store.Optional[*string]
}

// ListAuthSessions lists the caller's login sessions.
func (s *AuthService) ListAuthSessions(ctx context.Context, actor AuthActor, page store.AuthPageOptions) ([]AuthSessionView, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	records, err := stores.Sessions.List(ctx, page)
	if err != nil {
		return nil, mapAuthStoreError("list auth sessions", err)
	}
	views := make([]AuthSessionView, len(records))
	for i, rec := range records {
		views[i] = s.sessionView(rec)
	}
	return views, nil
}

// GetAuthSession returns one owned login session.
func (s *AuthService) GetAuthSession(ctx context.Context, actor AuthActor, id string) (*AuthSessionView, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	rec, err := stores.Sessions.Get(ctx, id)
	if err != nil {
		return nil, mapAuthStoreError("get auth session", err)
	}
	if rec == nil {
		return nil, notFoundMessage("auth session not found")
	}
	view := s.sessionView(*rec)
	return &view, nil
}

// CreateAuthSession inserts one login session for the caller.
func (s *AuthService) CreateAuthSession(ctx context.Context, actor AuthActor, input CreateAuthSessionInput) (*AuthSessionView, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.Token) == "" {
		return nil, badRequest("token is required")
	}
	if input.ExpiresAt.IsZero() {
		return nil, badRequest("expiresAt is required")
	}
	rec, err := stores.Sessions.Create(ctx, store.CreateAuthSessionParams{
		ID:             input.ID,
		Token:          input.Token,
		ExpiresAt:      input.ExpiresAt,
		IPAddress:      copyStringPtr(input.IPAddress),
		UserAgent:      copyStringPtr(input.UserAgent),
		ImpersonatedBy: copyStringPtr(input.ImpersonatedBy),
	})
	if err != nil {
		return nil, mapAuthStoreError("create auth session", err)
	}
	if rec == nil {
		return nil, internalError("create auth session", errors.New("store returned nil session"))
	}
	view := s.sessionView(*rec)
	return &view, nil
}

// UpdateAuthSession patches one owned login session.
func (s *AuthService) UpdateAuthSession(ctx context.Context, actor AuthActor, id string, input UpdateAuthSessionInput) (*AuthSessionView, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	if input.Token == nil && input.ExpiresAt == nil && !input.IPAddress.Set &&
		!input.UserAgent.Set && !input.ImpersonatedBy.Set {
		return nil, badRequest("value must contain at least one field")
	}
	if input.Token != nil && strings.TrimSpace(*input.Token) == "" {
		return nil, badRequest("token must not be empty")
	}
	if input.ExpiresAt != nil && input.ExpiresAt.IsZero() {
		return nil, badRequest("expiresAt must be a valid timestamp")
	}
	rec, err := stores.Sessions.Update(ctx, id, store.UpdateAuthSessionParams{
		Token:          input.Token,
		ExpiresAt:      input.ExpiresAt,
		IPAddress:      input.IPAddress,
		UserAgent:      input.UserAgent,
		ImpersonatedBy: input.ImpersonatedBy,
	})
	if err != nil {
		return nil, mapAuthStoreError("update auth session", err)
	}
	if rec == nil {
		return nil, notFoundMessage("auth session not found")
	}
	view := s.sessionView(*rec)
	return &view, nil
}

// RevokeAuthSession removes one owned login session.
func (s *AuthService) RevokeAuthSession(ctx context.Context, actor AuthActor, id string) (bool, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(id) == "" {
		return false, badRequest("id is required")
	}
	deleted, err := stores.Sessions.Delete(ctx, id)
	if err != nil {
		return false, mapAuthStoreError("revoke auth session", err)
	}
	return deleted, nil
}

// RevokeAllAuthSessions removes every session owned by the caller.
func (s *AuthService) RevokeAllAuthSessions(ctx context.Context, actor AuthActor) (int64, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return 0, err
	}
	deleted, err := stores.Sessions.DeleteAll(ctx)
	if err != nil {
		return 0, mapAuthStoreError("revoke all auth sessions", err)
	}
	return deleted, nil
}

// PurgeExpiredAuthSessions removes the caller's expired sessions.
func (s *AuthService) PurgeExpiredAuthSessions(ctx context.Context, actor AuthActor) (int64, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return 0, err
	}
	deleted, err := stores.Sessions.DeleteExpired(ctx)
	if err != nil {
		return 0, mapAuthStoreError("purge expired auth sessions", err)
	}
	return deleted, nil
}
