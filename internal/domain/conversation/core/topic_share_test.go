package core_test

import (
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

func TestTopicShareVisibilityValidation(t *testing.T) {
	for _, value := range []string{"private", "link"} {
		if !core.IsValidTopicShareVisibility(value) {
			t.Fatalf("IsValidTopicShareVisibility(%q) = false, want true", value)
		}
	}
	for _, value := range []string{"", "public", "owner"} {
		if core.IsValidTopicShareVisibility(value) {
			t.Fatalf("IsValidTopicShareVisibility(%q) = true, want false", value)
		}
	}

	visibility, ok := core.ResolveTopicShareVisibility(nil)
	if !ok || visibility != "private" {
		t.Fatalf("ResolveTopicShareVisibility(nil) = (%q, %v), want (private, true)", visibility, ok)
	}
	link := "link"
	visibility, ok = core.ResolveTopicShareVisibility(&link)
	if !ok || visibility != "link" {
		t.Fatalf("ResolveTopicShareVisibility(link) = (%q, %v)", visibility, ok)
	}
	blank := "  "
	visibility, ok = core.ResolveTopicShareVisibility(&blank)
	if !ok || visibility != "private" {
		t.Fatalf("ResolveTopicShareVisibility(blank) = (%q, %v), want private", visibility, ok)
	}
	bad := "public"
	if _, ok := core.ResolveTopicShareVisibility(&bad); ok {
		t.Fatal("ResolveTopicShareVisibility accepted unknown visibility")
	}
}

func TestCanAccessTopicShare(t *testing.T) {
	if !core.CanAccessTopicShare("private", "owner", "owner") {
		t.Fatal("owner should access private share")
	}
	if core.CanAccessTopicShare("private", "owner", "other") {
		t.Fatal("non-owner must not access private share")
	}
	if core.CanAccessTopicShare("private", "owner", "") {
		t.Fatal("anonymous caller must not access private share")
	}
	if !core.CanAccessTopicShare("link", "owner", "other") {
		t.Fatal("any caller should access link share")
	}
	if !core.CanAccessTopicShare("link", "owner", "") {
		t.Fatal("anonymous caller should access link share")
	}
}
