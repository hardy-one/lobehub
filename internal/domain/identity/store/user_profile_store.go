package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const userProfileColumns = `id, username, email, avatar, phone, first_name, last_name,
	full_name, is_onboarded, clerk_created_at, preference, created_at, updated_at,
	email_verified_at, accessed_at, email_verified, role, banned, ban_reason,
	ban_expires, two_factor_enabled, phone_number_verified, normalized_email,
	last_active_at, array_to_json(interests)::text AS interests, onboarding,
	agent_onboarding`

// UserProfileStore is the PostgreSQL store for public.users. Every operation
// is pinned to the authenticated user id supplied in AuthStoreOptions.
type UserProfileStore struct {
	db     *sql.DB
	userID string
	authRuntime
}

// NewUserProfileStore creates a per-request user profile store. A nil db is
// accepted; every operation then returns ErrNilDB.
func NewUserProfileStore(db *sql.DB, opts AuthStoreOptions) *UserProfileStore {
	return &UserProfileStore{
		db:          db,
		userID:      opts.UserID,
		authRuntime: newAuthRuntime(opts),
	}
}

func (s *UserProfileStore) scopedUserID() (string, error) {
	if s == nil || s.db == nil {
		return "", ErrNilDB
	}
	return requireAuthUserID(s.userID)
}

func scanUserProfile(scanner rowScanner) (*UserProfileRecord, error) {
	var (
		rec                 UserProfileRecord
		username            sql.NullString
		email               sql.NullString
		avatar              sql.NullString
		phone               sql.NullString
		firstName           sql.NullString
		lastName            sql.NullString
		fullName            sql.NullString
		isOnboarded         sql.NullBool
		clerkCreatedAt      sql.NullTime
		preferenceRaw       []byte
		emailVerifiedAt     sql.NullTime
		role                sql.NullString
		banned              sql.NullBool
		banReason           sql.NullString
		banExpires          sql.NullTime
		twoFactorEnabled    sql.NullBool
		phoneNumberVerified sql.NullBool
		normalizedEmail     sql.NullString
		interestsRaw        sql.NullString
		onboardingRaw       []byte
		agentOnboardingRaw  []byte
	)
	if err := scanner.Scan(
		&rec.ID, &username, &email, &avatar, &phone, &firstName, &lastName,
		&fullName, &isOnboarded, &clerkCreatedAt, &preferenceRaw, &rec.CreatedAt,
		&rec.UpdatedAt, &emailVerifiedAt, &rec.AccessedAt, &rec.EmailVerified,
		&role, &banned, &banReason, &banExpires, &twoFactorEnabled,
		&phoneNumberVerified, &normalizedEmail, &rec.LastActiveAt, &interestsRaw,
		&onboardingRaw, &agentOnboardingRaw,
	); err != nil {
		return nil, err
	}
	rec.Username = nullableStringValue(username)
	rec.Email = nullableStringValue(email)
	rec.Avatar = nullableStringValue(avatar)
	rec.Phone = nullableStringValue(phone)
	rec.FirstName = nullableStringValue(firstName)
	rec.LastName = nullableStringValue(lastName)
	rec.FullName = nullableStringValue(fullName)
	rec.IsOnboarded = nullableBoolValue(isOnboarded)
	rec.ClerkCreatedAt = nullableTimeValue(clerkCreatedAt)
	rec.Preference = decodeJSONObject(preferenceRaw)
	rec.EmailVerifiedAt = nullableTimeValue(emailVerifiedAt)
	rec.Role = nullableStringValue(role)
	rec.Banned = nullableBoolValue(banned)
	rec.BanReason = nullableStringValue(banReason)
	rec.BanExpires = nullableTimeValue(banExpires)
	rec.TwoFactorEnabled = nullableBoolValue(twoFactorEnabled)
	rec.PhoneNumberVerified = nullableBoolValue(phoneNumberVerified)
	rec.NormalizedEmail = nullableStringValue(normalizedEmail)
	rec.CreatedAt = rec.CreatedAt.UTC()
	rec.UpdatedAt = rec.UpdatedAt.UTC()
	rec.AccessedAt = rec.AccessedAt.UTC()
	rec.LastActiveAt = rec.LastActiveAt.UTC()
	rec.Onboarding = decodeJSONObject(onboardingRaw)
	rec.AgentOnboarding = decodeJSONObject(agentOnboardingRaw)
	if interestsRaw.Valid {
		rec.Interests = decodeJSONStringSlice([]byte(interestsRaw.String))
	}
	return &rec, nil
}

func nullableStringValue(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	copied := value.String
	return &copied
}

func nullableBoolValue(value sql.NullBool) *bool {
	if !value.Valid {
		return nil
	}
	copied := value.Bool
	return &copied
}

func nullableInt32Value(value sql.NullInt32) *int32 {
	if !value.Valid {
		return nil
	}
	copied := value.Int32
	return &copied
}

func nullableTimeValue(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	utc := value.Time.UTC()
	return &utc
}

// Get returns the caller's profile row, or (nil, nil) when it does not exist.
func (s *UserProfileStore) Get(ctx context.Context) (*UserProfileRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("get user profile", ctx); err != nil {
		return nil, err
	}
	rec, err := scanUserProfile(s.db.QueryRowContext(ctx,
		`SELECT `+userProfileColumns+` FROM users WHERE id = $1`, userID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapAuthDBError("get user profile", ctx, err)
	}
	return rec, nil
}

// Ensure creates the caller's users row with schema defaults when absent and
// returns the current row (baseline UserModel.makeSureUserExist).
func (s *UserProfileStore) Ensure(ctx context.Context) (*UserProfileRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("ensure user profile", ctx); err != nil {
		return nil, err
	}
	now := s.utcNow()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO users
		(id, created_at, updated_at, accessed_at, last_active_at)
		VALUES ($1, $2, $2, $2, $2)
		ON CONFLICT (id) DO NOTHING`, userID, now); err != nil {
		return nil, mapAuthDBError("ensure user profile", ctx, err)
	}
	return s.Get(ctx)
}

// Create inserts the caller's users row with explicit fields.
func (s *UserProfileStore) Create(ctx context.Context, params UserProfileCreateParams) (*UserProfileRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("create user profile", ctx); err != nil {
		return nil, err
	}
	now := s.utcNow()
	lastActiveAt := now
	if params.LastActiveAt != nil {
		lastActiveAt = params.LastActiveAt.UTC()
	}
	columns := []string{"id", "created_at", "updated_at", "accessed_at", "last_active_at"}
	placeholders := []string{"$1", "$2", "$2", "$2", "$3"}
	args := []any{userID, now, lastActiveAt}
	addArg := func(column string, value any, cast string) {
		args = append(args, value)
		placeholder := fmt.Sprintf("$%d", len(args))
		if cast != "" {
			placeholder += cast
		}
		columns = append(columns, column)
		placeholders = append(placeholders, placeholder)
	}
	addNullableString := func(column string, value *string) {
		if value != nil {
			addArg(column, *value, "")
		}
	}
	addNullableBool := func(column string, value *bool) {
		if value != nil {
			addArg(column, *value, "")
		}
	}
	addNullableTime := func(column string, value *time.Time) {
		if value != nil {
			addArg(column, value.UTC(), "")
		}
	}
	addJSON := func(column string, value map[string]any) error {
		if value != nil {
			encoded, encodeErr := encodeNullableJSONObject(value)
			if encodeErr != nil {
				return fmt.Errorf("identity/store: create user profile: %w", encodeErr)
			}
			addArg(column, encoded, "::jsonb")
		}
		return nil
	}

	addNullableString("username", params.Username)
	addNullableString("email", params.Email)
	addNullableString("avatar", params.Avatar)
	addNullableString("phone", params.Phone)
	addNullableString("first_name", params.FirstName)
	addNullableString("last_name", params.LastName)
	addNullableString("full_name", params.FullName)
	addNullableBool("is_onboarded", params.IsOnboarded)
	addNullableTime("clerk_created_at", params.ClerkCreatedAt)
	if err := addJSON("preference", params.Preference); err != nil {
		return nil, err
	}
	addNullableTime("email_verified_at", params.EmailVerifiedAt)
	addNullableBool("email_verified", params.EmailVerified)
	addNullableString("role", params.Role)
	addNullableBool("banned", params.Banned)
	addNullableString("ban_reason", params.BanReason)
	addNullableTime("ban_expires", params.BanExpires)
	addNullableBool("two_factor_enabled", params.TwoFactorEnabled)
	addNullableBool("phone_number_verified", params.PhoneNumberVerified)
	addNullableString("normalized_email", params.NormalizedEmail)
	if params.Interests != nil {
		addArg("interests", *params.Interests, "::varchar(64)[]")
	}
	if err := addJSON("onboarding", params.Onboarding); err != nil {
		return nil, err
	}
	if err := addJSON("agent_onboarding", params.AgentOnboarding); err != nil {
		return nil, err
	}

	query := `INSERT INTO users (` + strings.Join(columns, ", ") + `) VALUES (` +
		strings.Join(placeholders, ", ") + `) RETURNING ` + userProfileColumns
	rec, err := scanUserProfile(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		return nil, mapAuthDBError("create user profile", ctx, err)
	}
	return rec, nil
}

// Update applies a partial update to the caller's users row and returns the
// updated row, or (nil, nil) when no row exists.
func (s *UserProfileStore) Update(ctx context.Context, params UserProfileUpdateParams) (*UserProfileRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("update user profile", ctx); err != nil {
		return nil, err
	}
	args := []any{userID}
	sets := make([]string, 0, 24)
	addValue := func(column string, value any, cast string) {
		args = append(args, value)
		placeholder := fmt.Sprintf("$%d", len(args))
		if cast != "" {
			placeholder += cast
		}
		sets = append(sets, column+" = "+placeholder)
	}
	addStringPatch := func(column string, patch Optional[*string]) {
		if !patch.Set {
			return
		}
		addValue(column, ptrValue(patch.Value), "")
	}
	addBoolPatch := func(column string, patch Optional[*bool]) {
		if !patch.Set {
			return
		}
		addValue(column, ptrValue(patch.Value), "")
	}
	addTimePatch := func(column string, patch Optional[*time.Time]) {
		if !patch.Set {
			return
		}
		if patch.Value == nil {
			addValue(column, nil, "")
			return
		}
		addValue(column, patch.Value.UTC(), "")
	}
	addJSONPatch := func(column string, patch Optional[*map[string]any]) error {
		if !patch.Set {
			return nil
		}
		encoded, encodeErr := encodeNullableJSONObjectPtr(patch.Value)
		if encodeErr != nil {
			return fmt.Errorf("identity/store: update user profile: %w", encodeErr)
		}
		addValue(column, encoded, "::jsonb")
		return nil
	}

	addStringPatch("username", params.Username)
	addStringPatch("email", params.Email)
	addStringPatch("avatar", params.Avatar)
	addStringPatch("phone", params.Phone)
	addStringPatch("first_name", params.FirstName)
	addStringPatch("last_name", params.LastName)
	addStringPatch("full_name", params.FullName)
	addBoolPatch("is_onboarded", params.IsOnboarded)
	addTimePatch("clerk_created_at", params.ClerkCreatedAt)
	if err := addJSONPatch("preference", params.Preference); err != nil {
		return nil, err
	}
	addTimePatch("email_verified_at", params.EmailVerifiedAt)
	if params.EmailVerified != nil {
		addValue("email_verified", *params.EmailVerified, "")
	}
	addStringPatch("role", params.Role)
	addBoolPatch("banned", params.Banned)
	addStringPatch("ban_reason", params.BanReason)
	addTimePatch("ban_expires", params.BanExpires)
	addBoolPatch("two_factor_enabled", params.TwoFactorEnabled)
	addBoolPatch("phone_number_verified", params.PhoneNumberVerified)
	addStringPatch("normalized_email", params.NormalizedEmail)
	if params.LastActiveAt != nil {
		addValue("last_active_at", params.LastActiveAt.UTC(), "")
	}
	if params.Interests.Set {
		if params.Interests.Value == nil {
			addValue("interests", nil, "::varchar(64)[]")
		} else {
			addValue("interests", *params.Interests.Value, "::varchar(64)[]")
		}
	}
	if err := addJSONPatch("onboarding", params.Onboarding); err != nil {
		return nil, err
	}
	if err := addJSONPatch("agent_onboarding", params.AgentOnboarding); err != nil {
		return nil, err
	}
	if len(sets) == 0 {
		return nil, ErrAuthEmptyUpdate
	}
	addValue("updated_at", s.utcNow(), "")
	query := `UPDATE users SET ` + strings.Join(sets, ", ") +
		` WHERE id = $1 RETURNING ` + userProfileColumns
	rec, err := scanUserProfile(s.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapAuthDBError("update user profile", ctx, err)
	}
	return rec, nil
}

// Delete removes the caller's users row. Schema foreign keys cascade to
// accounts, auth_sessions, passkey and two_factor.
func (s *UserProfileStore) Delete(ctx context.Context) (bool, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return false, err
	}
	if err := authContextError("delete user profile", ctx); err != nil {
		return false, err
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id = $1`, userID)
	if err != nil {
		return false, mapAuthDBError("delete user profile", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapAuthDBError("delete user profile", ctx, err)
	}
	return affected > 0, nil
}

// FindByEmail returns the user row matching an exact email, or (nil, nil).
// It is a global identity lookup used for uniqueness checks.
func (s *UserProfileStore) FindByEmail(ctx context.Context, email string) (*UserProfileRecord, error) {
	return s.findByColumn(ctx, "find user profile by email", "email", strings.TrimSpace(email))
}

// FindByUsername returns the user row matching a trimmed username.
func (s *UserProfileStore) FindByUsername(ctx context.Context, username string) (*UserProfileRecord, error) {
	return s.findByColumn(ctx, "find user profile by username", "username", strings.TrimSpace(username))
}

// FindByPhone returns the user row matching an exact phone number.
func (s *UserProfileStore) FindByPhone(ctx context.Context, phone string) (*UserProfileRecord, error) {
	return s.findByColumn(ctx, "find user profile by phone", "phone", strings.TrimSpace(phone))
}

// FindByNormalizedEmail returns the user row matching normalized_email.
func (s *UserProfileStore) FindByNormalizedEmail(ctx context.Context, email string) (*UserProfileRecord, error) {
	return s.findByColumn(ctx, "find user profile by normalized email", "normalized_email", strings.TrimSpace(email))
}

func (s *UserProfileStore) findByColumn(ctx context.Context, op, column, value string) (*UserProfileRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := authContextError(op, ctx); err != nil {
		return nil, err
	}
	if value == "" {
		return nil, nil
	}
	rec, err := scanUserProfile(s.db.QueryRowContext(ctx,
		`SELECT `+userProfileColumns+` FROM users WHERE `+column+` = $1 LIMIT 1`, value))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapAuthDBError(op, ctx, err)
	}
	return rec, nil
}
