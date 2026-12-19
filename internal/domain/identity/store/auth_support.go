package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	// AuthDefaultPageSize is used when an auth list limit is zero.
	AuthDefaultPageSize = 50
	// AuthMaxPageSize bounds a single auth list request.
	AuthMaxPageSize = 200
)

// AuthStoreOptions configures a per-request authentication store. UserID is
// the authenticated caller. The six Better Auth tables have no workspace_id
// column, so all operations are pinned to UserID and never widened by a
// workspace selection.
type AuthStoreOptions struct {
	UserID string
	// Clock supplies created_at/updated_at/accessed_at and expiry comparisons.
	// Nil means time.Now.
	Clock func() time.Time
	// IDGenerator supplies ids for accounts/auth_sessions/verifications/passkeys
	// and two_factor rows. Nil uses a 12-character Better Auth nanoid.
	IDGenerator func() (string, error)
}

// AuthPageOptions describes offset pagination for auth list queries.
type AuthPageOptions struct {
	Limit  int
	Offset int
}

type authRuntime struct {
	now         func() time.Time
	idGenerator func() (string, error)
}

func newAuthRuntime(opts AuthStoreOptions) authRuntime {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	idGenerator := opts.IDGenerator
	if idGenerator == nil {
		idGenerator = defaultAuthID
	}
	return authRuntime{now: now, idGenerator: idGenerator}
}

func defaultAuthID() (string, error) {
	return kernel.NewNanoID(kernel.DefaultNanoIDSize)
}

func (r authRuntime) newID(op string) (string, error) {
	id, err := r.idGenerator()
	if err != nil {
		return "", fmt.Errorf("identity/store: generate %s id: %w", op, err)
	}
	if strings.TrimSpace(id) == "" {
		return "", fmt.Errorf("identity/store: generate %s id: empty id", op)
	}
	return id, nil
}

func (r authRuntime) utcNow() time.Time {
	return r.now().UTC()
}

func normalizeAuthPage(page AuthPageOptions) (offset, limit int, err error) {
	if page.Offset < 0 {
		return 0, 0, fmt.Errorf("%w: offset must be non-negative", ErrAuthInvalidArgument)
	}
	limit = page.Limit
	if limit == 0 {
		limit = AuthDefaultPageSize
	}
	if limit < 0 || limit > AuthMaxPageSize {
		return 0, 0, fmt.Errorf("%w: limit must be between 1 and %d", ErrAuthInvalidArgument, AuthMaxPageSize)
	}
	return page.Offset, limit, nil
}

func requireAuthUserID(userID string) (string, error) {
	if strings.TrimSpace(userID) == "" {
		return "", fmt.Errorf("%w: user id is required", ErrAuthInvalidArgument)
	}
	return userID, nil
}

func requireAuthText(value, field string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("%w: %s is required", ErrAuthInvalidArgument, field)
	}
	return value, nil
}

func requireAuthTime(value time.Time, field string) (time.Time, error) {
	if value.IsZero() {
		return time.Time{}, fmt.Errorf("%w: %s is required", ErrAuthInvalidArgument, field)
	}
	return value.UTC(), nil
}

func encodeNullableJSONObject(value map[string]any) (any, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode json object: %w", err)
	}
	return string(encoded), nil
}

func encodeNullableJSONObjectPtr(value *map[string]any) (any, error) {
	if value == nil || *value == nil {
		return nil, nil
	}
	return encodeNullableJSONObject(*value)
}

func ptrValue[T any](value *T) any {
	if value == nil {
		return nil
	}
	return *value
}
