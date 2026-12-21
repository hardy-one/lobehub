package core

import (
	"strings"
	"testing"
)

func strPointer(value string) *string { return &value }

func TestBaseIdentifierLockKey(t *testing.T) {
	key := BaseIdentifierLockKey("u1", "ws-1", "notion")
	if got := BaseIdentifierLockKey("u2", " ws-1 ", "notion"); got != key {
		t.Fatalf("padded workspace key = %q, want %q", got, key)
	}
	if got := BaseIdentifierLockKey("u2", "ws-1\n", "notion"); got != key {
		t.Fatalf("trailing newline workspace key = %q, want %q", got, key)
	}
	personal := BaseIdentifierLockKey("u1", "", "notion")
	if got := BaseIdentifierLockKey("u1", "   ", "notion"); got != personal {
		t.Fatalf("blank workspace key = %q, want %q", got, personal)
	}
	if BaseIdentifierLockKey("u2", "", "notion") == personal {
		t.Fatal("different user personal scopes share a lock")
	}
	if BaseIdentifierLockKey("u1", "ws-1", "linear") == key ||
		BaseIdentifierLockKey("u1", "ws-2", "notion") == key {
		t.Fatal("different identifiers or workspaces share a lock")
	}
}

func TestAllocateConnectorLinkName(t *testing.T) {
	cases := []struct {
		name      string
		existing  []string
		preferred string
		want      string
	}{
		{name: "free preferred", preferred: "Work", want: "Work"},
		{name: "suffixed", existing: []string{"Work"}, preferred: "Work", want: "Work (2)"},
		{
			name:     "fallback default",
			existing: []string{"Default", "Account 2"},
			want:     "Account 3",
		},
		{
			name:      "truncates preferred",
			existing:  []string{strings.Repeat("x", 64)},
			preferred: strings.Repeat("x", 64),
			want:      strings.Repeat("x", 60) + " (2)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := AllocateConnectorLinkName(tc.existing, tc.preferred); got != tc.want {
				t.Fatalf("AllocateConnectorLinkName = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDeriveConnectorLinkDisplayName(t *testing.T) {
	if got := DeriveConnectorLinkDisplayName(map[string]any{
		"email": "a@example.com", "username": "alice", "name": "Alice",
	}); got != "a@example.com" {
		t.Fatalf("email display name = %q", got)
	}
	if got := DeriveConnectorLinkDisplayName(map[string]any{
		"email": "", "username": "alice", "name": "Alice",
	}); got != "alice" {
		t.Fatalf("username display name = %q", got)
	}
	if got := DeriveConnectorLinkDisplayName(map[string]any{"name": "Alice"}); got != "Alice" {
		t.Fatalf("name display name = %q", got)
	}
	if got := DeriveConnectorLinkDisplayName(nil); got != "" {
		t.Fatalf("nil profile display name = %q", got)
	}
}

func TestConnectorToolIdentifierReservedCollision(t *testing.T) {
	id := "11111111-2222-3333-4444-555555555555"
	row := ConnectorRankRow{
		ID:         id,
		Identifier: "gmail",
		Visibility: ConnectorVisibilityPrivate,
	}
	short := ConnectorShortToolIdentifier(row)
	if short != "gmail-11111111" {
		t.Fatalf("short identifier = %q", short)
	}
	if got := ConnectorToolIdentifier(row, "ws", nil); got != short {
		t.Fatalf("tool identifier = %q, want %q", got, short)
	}
	reserved := map[string]struct{}{short: {}}
	want := "gmail-" + strings.ReplaceAll(id, "-", "")
	if got := ConnectorToolIdentifier(row, "ws", reserved); got != want {
		t.Fatalf("colliding tool identifier = %q, want %q", got, want)
	}
	ws := "ws"
	shared := ConnectorRankRow{
		ID: id, Identifier: "gmail", WorkspaceID: &ws, Visibility: ConnectorVisibilityPublic,
	}
	if got := ConnectorToolIdentifier(shared, "ws", reserved); got != "gmail" {
		t.Fatalf("shared tool identifier = %q", got)
	}
}

func TestPickConnectorByPriorityAndToolSets(t *testing.T) {
	ws := "ws"
	private := ConnectorRankRow{
		ID: "b", Identifier: "gmail", WorkspaceID: &ws, Visibility: ConnectorVisibilityPrivate,
	}
	personal := ConnectorRankRow{ID: "c", Identifier: "gmail", Visibility: ConnectorVisibilityPrivate}
	shared := ConnectorRankRow{
		ID: "a", Identifier: "gmail", WorkspaceID: &ws, Visibility: ConnectorVisibilityPublic,
	}
	mounted := ConnectorRankRow{
		ID: "d", Identifier: "gmail", WorkspaceID: &ws, Visibility: ConnectorVisibilityPublic,
		MountedByAgentID: "agent",
	}
	owned := ConnectorRankRow{
		ID: "e", Identifier: "gmail", WorkspaceID: &ws, Visibility: ConnectorVisibilityPrivate,
		AgentID: strPointer("agent"),
	}
	rows := []ConnectorRankRow{private, personal, shared, mounted, owned}

	priority := PickConnectorByPriority(rows, "agent", ws)
	if len(priority) != 1 || rows[priority[0]].ID != "e" {
		t.Fatalf("priority = %v, want agent-owned row", priority)
	}

	selections := PickConnectorToolSets(rows[:3], "", ws, nil)
	if len(selections) != 3 {
		t.Fatalf("tool sets = %#v, want 3", selections)
	}
	wantIDs := []string{"b", "c", "a"}
	wantPrefixes := []string{"gmail-b", "gmail-c", "gmail"}
	for i, selection := range selections {
		if rows[selection.Index].ID != wantIDs[i] ||
			selection.ToolIdentifier != wantPrefixes[i] {
			t.Fatalf("selection[%d] = %#v, want id=%s prefix=%s",
				i, selection, wantIDs[i], wantPrefixes[i])
		}
	}

	// A row bound to the agent stands alone for its identifier.
	bound := PickConnectorToolSets(rows, "agent", ws, nil)
	if len(bound) != 1 || rows[bound[0].Index].ID != "e" {
		t.Fatalf("bound tool sets = %#v, want agent-owned row", bound)
	}
}

func TestPickConfigurableConnectorIndices(t *testing.T) {
	ws := "ws"
	callable := ConnectorRankRow{
		ID: "a", Identifier: "linear", WorkspaceID: &ws, Visibility: ConnectorVisibilityPublic,
		HasCallableEndpoint: true,
	}
	callableWorse := ConnectorRankRow{
		ID: "b", Identifier: "linear", WorkspaceID: &ws, Visibility: ConnectorVisibilityPublic,
		HasCallableEndpoint: true,
	}
	nonCallable := ConnectorRankRow{
		ID: "c", Identifier: "composio", WorkspaceID: &ws, Visibility: ConnectorVisibilityPublic,
	}
	got := PickConfigurableConnectorIndices(
		[]ConnectorRankRow{callable, callableWorse, nonCallable}, "", ws,
	)
	if len(got) != 2 || got[0] != 0 || got[1] != 2 {
		t.Fatalf("configurable indices = %v, want [0 2]", got)
	}
}

func TestConnectorOAuthAndToolValidation(t *testing.T) {
	if err := ValidateConnectorOAuthCredentials(
		map[string]any{"type": "oauth2", "accessToken": "tok", "expiresAt": float64(123)},
	); err != nil {
		t.Fatalf("valid credentials: %v", err)
	}
	for _, credentials := range []map[string]any{
		nil,
		{"type": "bearer", "token": "tok"},
		{"type": "oauth2"},
		{"type": "oauth2", "accessToken": "tok", "expiresAt": "soon"},
	} {
		if err := ValidateConnectorOAuthCredentials(credentials); err == nil {
			t.Fatalf("invalid credentials accepted: %#v", credentials)
		}
	}
	for _, crud := range []string{ToolCRUDTypeRead, ToolCRUDTypeWrite, ToolCRUDTypeUpdate, ToolCRUDTypeDelete} {
		if err := ValidateConnectorToolCRUDType(crud); err != nil {
			t.Fatalf("crud %q: %v", crud, err)
		}
	}
	if err := ValidateConnectorToolCRUDType("execute"); err == nil {
		t.Fatal("invalid crud type accepted")
	}
	if err := ValidateConnectorToolPermission(ConnectorToolPermissionNeedsApproval); err != nil {
		t.Fatalf("permission: %v", err)
	}
	if err := ValidateConnectorToolPermission("always"); err == nil {
		t.Fatal("invalid tool permission accepted")
	}
	if err := ValidateConnectorLinkName(strings.Repeat("a", 65)); err == nil {
		t.Fatal("over-long link name accepted")
	}
	if err := ValidateConnectorLinkName("  "); err == nil {
		t.Fatal("blank link name accepted")
	}
}

func TestInferConnectorToolCRUDType(t *testing.T) {
	cases := map[string]string{
		"deleteIssue":             ToolCRUDTypeDelete,
		"remove_member":           ToolCRUDTypeDelete,
		"updateIssue":             ToolCRUDTypeUpdate,
		"patchDocument":           ToolCRUDTypeUpdate,
		"getReactions":            ToolCRUDTypeRead,
		"listPins":                ToolCRUDTypeRead,
		"searchMessages":          ToolCRUDTypeRead,
		"createIssue":             ToolCRUDTypeWrite,
		"sendMessage":             ToolCRUDTypeWrite,
		"":                        ToolCRUDTypeWrite,
		"  LIST_REMOTE_RESOURCES": ToolCRUDTypeWrite,
	}
	for name, want := range cases {
		if got := InferConnectorToolCRUDType(name); got != want {
			t.Fatalf("InferConnectorToolCRUDType(%q) = %q, want %q", name, got, want)
		}
	}
	if got := InferConnectorToolCRUDType("list_remote_resources"); got != ToolCRUDTypeRead {
		t.Fatalf("lowercase tool inferred as %q", got)
	}
}
