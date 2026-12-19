package store_test

import (
	"context"
	"testing"
	"time"
)

func resetAuthTables(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		two_factor,
		passkey,
		auth_sessions,
		accounts,
		verifications,
		users
		RESTART IDENTITY CASCADE`)
}

func authTestContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func stringPtr(value string) *string {
	return &value
}

func flagPtr(value bool) *bool {
	return &value
}

func int32Ptr(value int32) *int32 {
	return &value
}

func timePtr(value time.Time) *time.Time {
	return &value
}
