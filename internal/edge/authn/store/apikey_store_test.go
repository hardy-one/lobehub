package store_test

import (
	"context"
	"database/sql/driver"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/edge/authn/store"
)

func requireNewStore(t *testing.T, state *fakeDBState, options ...store.Option) *store.APIKeyStore {
	t.Helper()
	s, err := store.NewAPIKeyStore(newFakeDB(t, state), options...)
	if err != nil {
		t.Fatalf("NewAPIKeyStore: %v", err)
	}
	return s
}

func checkRecordEqual(t *testing.T, got, want *authn.APIKeyRecord) {
	t.Helper()
	if (got == nil) != (want == nil) {
		t.Fatalf("record = %+v, want %+v", got, want)
	}
	if got == nil {
		return
	}
	if got.ID != want.ID || got.Name != want.Name || got.UserID != want.UserID ||
		got.Enabled != want.Enabled {
		t.Fatalf("record = %+v, want %+v", got, want)
	}
	if (got.WorkspaceID == nil) != (want.WorkspaceID == nil) {
		t.Fatalf("WorkspaceID = %v, want %v", got.WorkspaceID, want.WorkspaceID)
	}
	if got.WorkspaceID != nil && *got.WorkspaceID != *want.WorkspaceID {
		t.Fatalf("WorkspaceID = %q, want %q", *got.WorkspaceID, *want.WorkspaceID)
	}
	if (got.ExpiresAt == nil) != (want.ExpiresAt == nil) {
		t.Fatalf("ExpiresAt = %v, want %v", got.ExpiresAt, want.ExpiresAt)
	}
	if got.ExpiresAt != nil {
		if !got.ExpiresAt.Equal(*want.ExpiresAt) {
			t.Fatalf("ExpiresAt = %v, want %v", got.ExpiresAt, want.ExpiresAt)
		}
		if got.ExpiresAt.Location() != time.UTC {
			t.Fatalf("ExpiresAt location = %v, want UTC", got.ExpiresAt.Location())
		}
	}
	if (got.Scopes == nil) != (want.Scopes == nil) {
		t.Fatalf("Scopes = %#v, want %#v", got.Scopes, want.Scopes)
	}
	if got.Scopes != nil && !reflect.DeepEqual(*got.Scopes, *want.Scopes) {
		t.Fatalf("Scopes = %#v, want %#v", *got.Scopes, *want.Scopes)
	}
}

func TestFindByKeyRecordMappingTable(t *testing.T) {
	expires := time.Date(2030, 1, 2, 3, 4, 5, 123456000, time.FixedZone("UTC+8", 8*3600))
	scopesRestricted := []string{"file:read", "chat:write"}
	scopesFull := []string{"*"}
	scopesEmpty := []string{}
	workspace := "ws_1"
	emptyWorkspace := ""

	tests := []struct {
		name string
		row  []driver.Value
		want *authn.APIKeyRecord
	}{
		{
			name: "full row",
			row: fakeRecordRow(
				"key_full", "Full key", "user_1", workspace, true, expires, []byte(`["file:read","chat:write"]`),
			),
			want: &authn.APIKeyRecord{
				ID: "key_full", Name: "Full key", UserID: "user_1",
				WorkspaceID: &workspace, Enabled: true,
				ExpiresAt: &expires, Scopes: &scopesRestricted,
			},
		},
		{
			name: "null optional fields and disabled",
			row: fakeRecordRow(
				"key_null", "Legacy key", "user_2", nil, false, nil, nil,
			),
			want: &authn.APIKeyRecord{
				ID: "key_null", Name: "Legacy key", UserID: "user_2",
				WorkspaceID: nil, Enabled: false, ExpiresAt: nil, Scopes: nil,
			},
		},
		{
			name: "empty scopes array is non-nil restricted",
			row: fakeRecordRow(
				"key_empty_scopes", "Empty scopes", "user_3", "", true, nil, []byte(`[]`),
			),
			want: &authn.APIKeyRecord{
				ID: "key_empty_scopes", Name: "Empty scopes", UserID: "user_3",
				WorkspaceID: &emptyWorkspace, Enabled: true, ExpiresAt: nil, Scopes: &scopesEmpty,
			},
		},
		{
			name: "explicit wildcard scope",
			row: fakeRecordRow(
				"key_star", "Star key", "user_4", nil, true, nil, []byte(`["*"]`),
			),
			want: &authn.APIKeyRecord{
				ID: "key_star", Name: "Star key", UserID: "user_4",
				WorkspaceID: nil, Enabled: true, ExpiresAt: nil, Scopes: &scopesFull,
			},
		},
		{
			name: "json null scopes is nil full access",
			row: fakeRecordRow(
				"key_json_null", "JSON null", "user_5", nil, true, nil, []byte(`null`),
			),
			want: &authn.APIKeyRecord{
				ID: "key_json_null", Name: "JSON null", UserID: "user_5",
				Enabled: true,
			},
		},
		{
			name: "null enabled maps to false",
			row: fakeRecordRow(
				"key_null_enabled", "Null enabled", "user_6", nil, nil, nil, nil,
			),
			want: &authn.APIKeyRecord{
				ID: "key_null_enabled", Name: "Null enabled", UserID: "user_6",
				Enabled: false,
			},
		},
		{
			name: "string encoded scopes accepted",
			row: fakeRecordRow(
				"key_string_scopes", "String scopes", "user_7", nil, true, nil, `["read"]`,
			),
			want: &authn.APIKeyRecord{
				ID: "key_string_scopes", Name: "String scopes", UserID: "user_7",
				Enabled: true, Scopes: &[]string{"read"},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			state := &fakeDBState{queryFn: rowsResult(tc.row)}
			s := requireNewStore(t, state, store.WithHashSecrets(testActiveSecret, ""))

			got, err := s.FindByKey(context.Background(), currentKey)
			if err != nil {
				t.Fatalf("FindByKey: %v", err)
			}
			checkRecordEqual(t, got, tc.want)

			queries := state.recordedQueries()
			if len(queries) != 1 {
				t.Fatalf("queries = %d, want 1", len(queries))
			}
			wantQuery := "SELECT id, name, user_id, workspace_id, enabled, expires_at, scopes " +
				"FROM api_keys WHERE key_hash IN ($1) LIMIT 1"
			if queries[0].query != wantQuery {
				t.Fatalf("query = %q, want %q", queries[0].query, wantQuery)
			}
			if gotArg, _ := queries[0].args[0].(string); gotArg != expectedHMAC(currentKey, testActiveSecret) {
				t.Fatalf("bound hash = %q", gotArg)
			}
		})
	}
}

func TestFindByKeyScopesDecodeError(t *testing.T) {
	secretKey := currentKey
	invalidScopes := []string{`{"not":"array"}`, `[1]`, `"read"`, `[`}
	for _, raw := range invalidScopes {
		t.Run(raw, func(t *testing.T) {
			state := &fakeDBState{queryFn: rowsResult(fakeRecordRow(
				"key_bad", "Bad scopes", "user_1", nil, true, nil, []byte(raw),
			))}
			s := requireNewStore(t, state, store.WithHashSecrets(testActiveSecret, ""))
			rec, err := s.FindByKey(context.Background(), secretKey)
			if err == nil {
				t.Fatalf("FindByKey(%q) = (%+v, nil), want decode error", raw, rec)
			}
			if rec != nil {
				t.Fatalf("record = %+v, want nil", rec)
			}
			if !strings.Contains(err.Error(), "decode api key scopes") {
				t.Fatalf("error = %v, want decode context", err)
			}
			if strings.Contains(err.Error(), secretKey) || strings.Contains(err.Error(), testActiveSecret) {
				t.Fatalf("error leaked key or secret: %v", err)
			}
		})
	}
}

func TestFindByKeyFormatMatrixSkipsQuery(t *testing.T) {
	type keyCase struct {
		name  string
		key   string
		valid bool
	}
	currentSuffix := strings.Repeat("b", 58)
	cases := []keyCase{
		{name: "empty", key: "", valid: false},
		{name: "whitespace only", key: "   ", valid: false},
		{name: "valid current", key: currentKey, valid: true},
		{name: "valid legacy 16", key: legacyKey, valid: true},
		{name: "uppercase", key: "sk-lh-" + strings.ToUpper(currentSuffix), valid: false},
		{name: "mixed uppercase", key: "sk-lh-" + strings.Repeat("A", 58), valid: false},
		{name: "wrong prefix", key: "sk-xx-" + currentSuffix, valid: false},
		{name: "prefix only", key: "sk-lh-", valid: false},
		{name: "too short suffix", key: "sk-lh-" + strings.Repeat("a", 15), valid: false},
		{name: "between legacy and current", key: "sk-lh-" + strings.Repeat("a", 17), valid: false},
		{name: "just below current", key: "sk-lh-" + strings.Repeat("a", 57), valid: false},
		{name: "just above current", key: "sk-lh-" + strings.Repeat("a", 59), valid: false},
		{name: "leading space", key: " " + currentKey, valid: false},
		{name: "trailing space", key: currentKey + " ", valid: false},
		{name: "newline suffix", key: "sk-lh-" + strings.Repeat("a", 57) + "\n", valid: false},
		{name: "dash in suffix", key: "sk-lh-" + strings.Repeat("a", 57) + "-", valid: false},
		{name: "underscore in suffix", key: "sk-lh-" + strings.Repeat("a", 57) + "_", valid: false},
		{name: "sql injection quote", key: "sk-lh-' OR '1'='1", valid: false},
		{name: "sql injection comment", key: "sk-lh-" + strings.Repeat("a", 58) + "'--", valid: false},
		{name: "sql injection semicolon", key: "sk-lh-" + strings.Repeat("a", 58) + ";DROP TABLE api_keys", valid: false},
		{name: "null byte suffix", key: "sk-lh-" + strings.Repeat("a", 57) + "\x00", valid: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := authn.ValidateAPIKeyFormat(tc.key, authn.DefaultAPIKeyPrefix); got != tc.valid {
				t.Fatalf("authn.ValidateAPIKeyFormat(%q) = %v, want %v", tc.key, got, tc.valid)
			}
			state := &fakeDBState{queryFn: rowsResult()}
			s := requireNewStore(t, state, store.WithHashSecrets(testActiveSecret, ""))

			rec, err := s.FindByKey(context.Background(), tc.key)
			if err != nil {
				t.Fatalf("FindByKey(%q): %v", tc.key, err)
			}
			if rec != nil {
				t.Fatalf("FindByKey(%q) = %+v, want nil", tc.key, rec)
			}
			queries := state.recordedQueries()
			if tc.valid {
				if len(queries) != 1 {
					t.Fatalf("queries = %d, want 1", len(queries))
				}
				if strings.Contains(queries[0].query, tc.key) || strings.Contains(queries[0].query, "sk-lh-") {
					t.Fatalf("query interpolated key material: %q", queries[0].query)
				}
				if got, _ := queries[0].args[0].(string); got != expectedHMAC(tc.key, testActiveSecret) {
					t.Fatalf("bound arg = %q, want active hash", got)
				}
			} else if len(queries) != 0 {
				t.Fatalf("invalid key must not query, got %+v", queries)
			}
		})
	}
}

func TestFindByKeyParameterizedInjectionShapedKey(t *testing.T) {
	// Even though valid format constrains the suffix to lowercase alnum, check
	// that the rendered SQL contains placeholders only and the key/hash are
	// sent solely as bind args.
	state := &fakeDBState{queryFn: rowsResult()}
	s := requireNewStore(t, state, store.WithHashSecrets(testActiveSecret, testFallbackSecret))
	if _, err := s.FindByKey(context.Background(), currentKey); err != nil {
		t.Fatalf("FindByKey: %v", err)
	}
	queries := state.recordedQueries()
	if len(queries) != 1 {
		t.Fatalf("queries = %d", len(queries))
	}
	q := queries[0]
	if !strings.Contains(q.query, "key_hash IN ($1, $2) LIMIT 1") {
		t.Fatalf("query = %q, want placeholders", q.query)
	}
	if strings.Contains(q.query, currentKey) || strings.Contains(q.query, testActiveSecret) {
		t.Fatalf("query leaked raw key/secret: %q", q.query)
	}
	if len(q.args) != 2 {
		t.Fatalf("args = %v", q.args)
	}
	for _, arg := range q.args {
		hash, ok := arg.(string)
		if !ok || len(hash) != 64 {
			t.Fatalf("arg = %#v, want 64-char hash", arg)
		}
		if strings.Contains(q.query, hash) {
			t.Fatalf("query interpolated hash %q", hash)
		}
	}
}

func TestFindByKeyNoRowsAndDatabaseErrors(t *testing.T) {
	t.Run("no rows", func(t *testing.T) {
		state := &fakeDBState{queryFn: rowsResult()}
		s := requireNewStore(t, state, store.WithHashSecrets(testActiveSecret, ""))
		rec, err := s.FindByKey(context.Background(), currentKey)
		if err != nil || rec != nil {
			t.Fatalf("FindByKey = (%+v, %v), want (nil, nil)", rec, err)
		}
	})

	t.Run("driver error", func(t *testing.T) {
		boom := errors.New("connection refused")
		state := &fakeDBState{queryFn: func(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
			return nil, boom
		}}
		s := requireNewStore(t, state, store.WithHashSecrets(testActiveSecret, ""))
		rec, err := s.FindByKey(context.Background(), currentKey)
		if rec != nil || !errors.Is(err, boom) {
			t.Fatalf("FindByKey = (%+v, %v), want wrapped driver error", rec, err)
		}
		if strings.Contains(err.Error(), currentKey) || strings.Contains(err.Error(), testActiveSecret) {
			t.Fatalf("error leaked key or secret: %v", err)
		}
	})

	t.Run("canceled context propagates", func(t *testing.T) {
		state := &fakeDBState{queryFn: func(ctx context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}
		s := requireNewStore(t, state, store.WithHashSecrets(testActiveSecret, ""))
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
		defer cancel()
		rec, err := s.FindByKey(ctx, currentKey)
		if rec != nil || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("FindByKey = (%+v, %v), want DeadlineExceeded", rec, err)
		}
		if strings.Contains(err.Error(), currentKey) || strings.Contains(err.Error(), testActiveSecret) {
			t.Fatalf("error leaked key or secret: %v", err)
		}
	})

	t.Run("nil receiver", func(t *testing.T) {
		var s *store.APIKeyStore
		if rec, err := s.FindByKey(context.Background(), currentKey); rec != nil || !errors.Is(err, store.ErrNilStore) {
			t.Fatalf("FindByKey = (%+v, %v), want ErrNilStore", rec, err)
		}
		if err := s.UpdateLastUsed(context.Background(), "key_1"); !errors.Is(err, store.ErrNilStore) {
			t.Fatalf("UpdateLastUsed error = %v, want ErrNilStore", err)
		}
	})
}

func TestUpdateLastUsedUnit(t *testing.T) {
	fixed := time.Date(2031, 5, 6, 7, 8, 9, 123456000, time.FixedZone("UTC+8", 8*3600))

	t.Run("uses injected clock and parameterized query", func(t *testing.T) {
		state := &fakeDBState{}
		s := requireNewStore(t, state,
			store.WithHashSecrets(testActiveSecret, ""),
			store.WithClock(func() time.Time { return fixed }),
		)
		if err := s.UpdateLastUsed(context.Background(), "key_target"); err != nil {
			t.Fatalf("UpdateLastUsed: %v", err)
		}
		execs := state.recordedExecs()
		if len(execs) != 1 {
			t.Fatalf("execs = %d, want 1", len(execs))
		}
		wantQuery := "UPDATE api_keys SET last_used_at = $2 WHERE id = $1"
		if execs[0].query != wantQuery {
			t.Fatalf("query = %q, want %q", execs[0].query, wantQuery)
		}
		if len(execs[0].args) != 2 {
			t.Fatalf("args = %v", execs[0].args)
		}
		if id, _ := execs[0].args[0].(string); id != "key_target" {
			t.Fatalf("arg[0] = %#v, want key_target", execs[0].args[0])
		}
		gotTime, ok := execs[0].args[1].(time.Time)
		if !ok {
			t.Fatalf("arg[1] = %#v, want time.Time", execs[0].args[1])
		}
		if !gotTime.Equal(fixed) || gotTime.Location() != time.UTC {
			t.Fatalf("arg[1] = %v (loc %v), want %v UTC", gotTime, gotTime.Location(), fixed)
		}
	})

	t.Run("zero affected rows is not an error", func(t *testing.T) {
		state := &fakeDBState{execFn: func(context.Context, string, []driver.NamedValue) (driver.Result, error) {
			return driver.RowsAffected(0), nil
		}}
		s := requireNewStore(t, state, store.WithHashSecrets(testActiveSecret, ""))
		if err := s.UpdateLastUsed(context.Background(), "missing_id"); err != nil {
			t.Fatalf("UpdateLastUsed missing id: %v", err)
		}
	})

	t.Run("driver error propagates without secrets", func(t *testing.T) {
		boom := errors.New("deadlock detected")
		state := &fakeDBState{execFn: func(context.Context, string, []driver.NamedValue) (driver.Result, error) {
			return nil, boom
		}}
		s := requireNewStore(t, state, store.WithHashSecrets(testActiveSecret, ""))
		err := s.UpdateLastUsed(context.Background(), "key_1")
		if !errors.Is(err, boom) {
			t.Fatalf("error = %v, want wrapped driver error", err)
		}
		if strings.Contains(err.Error(), testActiveSecret) || strings.Contains(err.Error(), currentKey) {
			t.Fatalf("error leaked secret or key: %v", err)
		}
	})

	t.Run("context cancellation propagates", func(t *testing.T) {
		state := &fakeDBState{execFn: func(ctx context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}
		s := requireNewStore(t, state, store.WithHashSecrets(testActiveSecret, ""))
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
		defer cancel()
		err := s.UpdateLastUsed(ctx, "key_1")
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want DeadlineExceeded", err)
		}
	})
}
