package app_test

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func TestTopicWorktreeServiceNilRepoAndReceipt(t *testing.T) {
	ctx := context.Background()
	serviceWithoutRepo := app.NewTopicWorktreeService(nil, app.TopicWorktreeServiceOptions{
		UserID: "alice", ReceiptSecret: "s", ReceiptSecretSet: true,
	})
	if _, err := serviceWithoutRepo.Discard(ctx, "tpc", "/work", true); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("Discard nil repo err = %v", err)
	}
	if _, err := serviceWithoutRepo.Keep(ctx, "tpc", "/work"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("Keep nil repo err = %v", err)
	}
	if _, err := serviceWithoutRepo.ClaimLocalCleanups(ctx, nil, nil); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("Claim nil repo err = %v", err)
	}
	if _, err := serviceWithoutRepo.Restore(ctx, "tpc", "/work", false, nil); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("Restore nil repo err = %v", err)
	}

	service := app.NewTopicWorktreeService(nil, app.TopicWorktreeServiceOptions{
		UserID: "alice", ReceiptSecret: "secret", ReceiptSecretSet: true,
	})
	receipt := service.IssueReceipt()
	if receipt == nil {
		t.Fatal("IssueReceipt returned nil with a secret")
	}
	uuidPattern := regexp.MustCompile(
		`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	if !uuidPattern.MatchString(receipt.Nonce) {
		t.Fatalf("receipt nonce = %q, want uuid v4", receipt.Nonce)
	}
	if len(receipt.Token) != 43 {
		t.Fatalf("receipt token length = %d, want 43 (base64url HMAC-SHA256)", len(receipt.Token))
	}
	// Nonces are fresh per call.
	second := service.IssueReceipt()
	if second == nil || second.Nonce == receipt.Nonce {
		t.Fatalf("second receipt = %+v", second)
	}

	var nilService *app.TopicWorktreeService
	if receipt := nilService.IssueReceipt(); receipt != nil {
		t.Fatalf("nil service receipt = %+v", receipt)
	}
}
