package core

import (
	"strings"
	"testing"
)

func TestContactRulesNormalizationAndEnums(t *testing.T) {
	if _, ok := NormalizeContactRemark(nil); !ok {
		t.Fatal("nil remark should be valid")
	}
	if remark, ok := NormalizeContactRemark(strPtrCore("  Buddy  ")); !ok || remark == nil || *remark != "Buddy" {
		t.Fatalf("NormalizeContactRemark = %v, %v", remark, ok)
	}
	if remark, ok := NormalizeContactRemark(strPtrCore("   ")); !ok || remark != nil {
		t.Fatalf("blank remark = %v, %v", remark, ok)
	}
	if _, ok := NormalizeContactRemark(strPtrCore(strings.Repeat("a", ContactRemarkMaxLength+1))); ok {
		t.Fatal("oversized remark should be rejected")
	}
	if _, ok := NormalizeContactRequestMessage(strPtrCore(strings.Repeat("字", ContactRequestMessageMaxLength+1))); ok {
		t.Fatal("oversized request message should be rejected")
	}
	if message, ok := NormalizeContactRequestMessage(strPtrCore("  hi  ")); !ok || message == nil || *message != "hi" {
		t.Fatalf("NormalizeContactRequestMessage = %v, %v", message, ok)
	}
	if name, ok := NormalizeContactTagName("  Work  "); !ok || name != "Work" {
		t.Fatalf("NormalizeContactTagName = %q, %v", name, ok)
	}
	if _, ok := NormalizeContactTagName("   "); ok {
		t.Fatal("blank tag name should be rejected")
	}
	if color, ok := NormalizeContactTagColor(strPtrCore("  #fff ")); !ok || color == nil || *color != "#fff" {
		t.Fatalf("NormalizeContactTagColor = %v, %v", color, ok)
	}
	if !IsValidContactType("user") || !IsValidContactType("agent") || IsValidContactType("other") {
		t.Fatal("contact type validation mismatch")
	}
	for _, status := range []string{"pending", "accepted", "declined", "cancelled"} {
		if !IsValidContactRequestStatus(status) {
			t.Fatalf("status %q should be valid", status)
		}
	}
	if IsValidContactRequestStatus("unknown") {
		t.Fatal("unknown request status should be invalid")
	}
	if !IsValidEmojiPackScope("user") || !IsValidEmojiPackScope("workspace") || IsValidEmojiPackScope("team") {
		t.Fatal("emoji pack scope validation mismatch")
	}
	if !IsValidEmojiPackKind("favorites") || !IsValidEmojiPackKind("pack") || IsValidEmojiPackKind("other") {
		t.Fatal("emoji pack kind validation mismatch")
	}
	if !IsValidEmojiPackVisibility("private") || !IsValidEmojiPackVisibility("public") || IsValidEmojiPackVisibility("shared") {
		t.Fatal("emoji pack visibility validation mismatch")
	}
}

func strPtrCore(value string) *string { return &value }
