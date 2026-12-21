package core

import "testing"

func TestWorkVisibilityAndChangeTypeRules(t *testing.T) {
	if !IsWorkVisibility("private") || !IsWorkVisibility("public") {
		t.Fatal("expected private and public to be valid work visibility values")
	}
	if IsWorkVisibility("") || IsWorkVisibility("shared") {
		t.Fatal("expected empty/shared work visibility to be rejected")
	}
	if got := NormalizeWorkVisibility("  "); got != WorkDefaultVisibility {
		t.Fatalf("NormalizeWorkVisibility(blank) = %q, want %q", got, WorkDefaultVisibility)
	}
	if got := NormalizeWorkVisibility(" public "); got != "public" {
		t.Fatalf("NormalizeWorkVisibility(public) = %q", got)
	}

	if !IsWorkVersionChangeType("created") || !IsWorkVersionChangeType("updated") {
		t.Fatal("expected created/updated change types")
	}
	if IsWorkVersionChangeType("") || IsWorkVersionChangeType("deleted") {
		t.Fatal("expected empty/deleted change type to be rejected")
	}
	if got := NormalizeWorkVersionChangeType(" "); got != WorkDefaultChangeType {
		t.Fatalf("NormalizeWorkVersionChangeType(blank) = %q, want %q", got, WorkDefaultChangeType)
	}
	if got := NormalizeWorkVersionChangeType(" updated "); got != "updated" {
		t.Fatalf("NormalizeWorkVersionChangeType(updated) = %q", got)
	}
}

func TestIsUserKnowledgeBaseType(t *testing.T) {
	if !IsUserKnowledgeBaseType(nil) {
		t.Fatal("NULL type is an ordinary user knowledge base")
	}
	ordinary := "custom"
	if !IsUserKnowledgeBaseType(&ordinary) {
		t.Fatal("custom type is a user knowledge base")
	}
	agent := "agent"
	if IsUserKnowledgeBaseType(&agent) {
		t.Fatal("agent type is a dedicated knowledge base")
	}
	project := "project"
	if IsUserKnowledgeBaseType(&project) {
		t.Fatal("project type is a dedicated knowledge base")
	}
}

func TestWorkWithinRuneLimit(t *testing.T) {
	if !WithinRuneLimit("abc", 3) {
		t.Fatal("3 runes should fit limit 3")
	}
	if WithinRuneLimit("abcd", 3) {
		t.Fatal("4 runes must not fit limit 3")
	}
	if !WithinRuneLimit("中文", 2) {
		t.Fatal("multibyte runes must be counted as code points")
	}
}
