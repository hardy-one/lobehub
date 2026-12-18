package protocol_test

import (
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
)

func TestJoinURLPreservesBasePathAndQuery(t *testing.T) {
	got, err := protocol.JoinURL(
		"https://api.example.test/openai/v1/?api-version=2025-04-01",
		"/chat/completions",
	)
	if err != nil {
		t.Fatalf("join URL: %v", err)
	}
	want := "https://api.example.test/openai/v1/chat/completions?api-version=2025-04-01"
	if got != want {
		t.Fatalf("url: got %q, want %q", got, want)
	}
}

func TestJoinURLRejectsRelativeBaseURL(t *testing.T) {
	if _, err := protocol.JoinURL("/v1", "/responses"); err == nil {
		t.Fatal("expected an error for a relative base URL")
	}
}
