package core_test

import (
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

func TestThreadTypeAndStatusValidation(t *testing.T) {
	for _, value := range []string{"continuation", "standalone", "isolation", "eval"} {
		if !core.IsValidThreadType(value) {
			t.Fatalf("IsValidThreadType(%q) = false, want true", value)
		}
	}
	for _, value := range []string{"", "unknown", "Continuation"} {
		if core.IsValidThreadType(value) {
			t.Fatalf("IsValidThreadType(%q) = true, want false", value)
		}
	}
	for _, value := range []string{
		"active", "processing", "pending", "inReview",
		"todo", "cancel", "completed", "failed",
	} {
		if !core.IsValidThreadStatus(value) {
			t.Fatalf("IsValidThreadStatus(%q) = false, want true", value)
		}
	}
	for _, value := range []string{"", "running", "ACTIVE"} {
		if core.IsValidThreadStatus(value) {
			t.Fatalf("IsValidThreadStatus(%q) = true, want false", value)
		}
	}
}

func TestDefaultThreadStatus(t *testing.T) {
	status, ok := core.DefaultThreadStatus(nil)
	if !ok || status != "active" {
		t.Fatalf("DefaultThreadStatus(nil) = (%q, %v), want (active, true)", status, ok)
	}
	explicit := "completed"
	status, ok = core.DefaultThreadStatus(&explicit)
	if !ok || status != "completed" {
		t.Fatalf("DefaultThreadStatus(completed) = (%q, %v)", status, ok)
	}
	bad := "bogus"
	if _, ok := core.DefaultThreadStatus(&bad); ok {
		t.Fatal("DefaultThreadStatus accepted unknown status")
	}
}
