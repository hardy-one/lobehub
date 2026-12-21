package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func TestAgentLabelStoreCRUDArchiveUniqueAndScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertRawAgent(t, "agt_label_1", "alice", nil, "public", "label-agent", false)
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)

	clock := time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC)
	alice := store.NewAgentLabelStore(pgtest.DB, store.AgentLabelStoreOptions{
		UserID: "alice", Clock: func() time.Time { return clock },
	})
	bob := store.NewAgentLabelStore(pgtest.DB, store.AgentLabelStoreOptions{
		UserID: "bob", Clock: func() time.Time { return clock },
	})
	ctx := context.Background()

	label, err := alice.CreateLabel(ctx, store.CreateAgentLabelInput{
		Name: "Bug", Description: strPtr("desc"), Color: strPtr("#ff0000"),
	})
	if err != nil {
		t.Fatalf("CreateLabel: %v", err)
	}
	if label.ID == "" || label.Name != "Bug" || label.Description == nil || *label.Description != "desc" ||
		label.Color == nil || *label.Color != "#ff0000" || label.Archived || label.UserID != "alice" ||
		label.WorkspaceID != nil || !label.CreatedAt.Equal(clock) || !label.AccessedAt.Equal(clock) ||
		!label.UpdatedAt.Equal(clock) {
		t.Fatalf("created label = %#v", label)
	}
	if _, err := alice.CreateLabel(ctx, store.CreateAgentLabelInput{Name: "Bug"}); !errors.Is(err, store.ErrLabelNameConflict) {
		t.Fatalf("duplicate name err = %v", err)
	}
	if _, err := alice.CreateLabel(ctx, store.CreateAgentLabelInput{Name: "BadColor", Color: strPtr("red")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad color err = %v", err)
	}
	if _, err := alice.CreateLabel(ctx, store.CreateAgentLabelInput{Name: "  "}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank name err = %v", err)
	}
	feature, err := alice.CreateLabel(ctx, store.CreateAgentLabelInput{Name: "Feature"})
	if err != nil {
		t.Fatalf("create Feature: %v", err)
	}
	// Cross-user scope isolation.
	if _, err := bob.GetLabel(ctx, label.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetLabel err = %v", err)
	}
	if _, err := bob.UpdateLabel(ctx, label.ID, store.AgentLabelUpdate{Name: store.SetOptional("Hacked")}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob UpdateLabel err = %v", err)
	}
	if deleted, err := bob.DeleteLabel(ctx, label.ID); err != nil || deleted {
		t.Fatalf("bob DeleteLabel = %v, %v", deleted, err)
	}
	if items, total, err := bob.ListLabels(ctx, store.ListAgentLabelsParams{}); err != nil || total != 0 || len(items) != 0 {
		t.Fatalf("bob ListLabels = %#v total=%d err=%v", items, total, err)
	}

	// Update, tri-state clear, archive and name reuse.
	clock = clock.Add(time.Minute)
	updated, err := alice.UpdateLabel(ctx, label.ID, store.AgentLabelUpdate{
		Description: store.ClearOptional[*string](),
		Color:       store.SetOptional(strPtr("#00ff00")),
		Archived:    store.SetOptional(true),
	})
	if err != nil {
		t.Fatalf("UpdateLabel archive: %v", err)
	}
	if updated.Description != nil || updated.Color == nil || *updated.Color != "#00ff00" ||
		!updated.Archived || !updated.UpdatedAt.Equal(clock) {
		t.Fatalf("updated label = %#v", updated)
	}
	if _, err := alice.UpdateLabel(ctx, label.ID, store.AgentLabelUpdate{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty update err = %v", err)
	}
	if _, err := alice.UpdateLabel(ctx, label.ID, store.AgentLabelUpdate{Name: store.SetOptional(" ")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank rename err = %v", err)
	}
	reused, err := alice.CreateLabel(ctx, store.CreateAgentLabelInput{Name: "Bug"})
	if err != nil {
		t.Fatalf("create archived name reuse: %v", err)
	}
	if _, err := alice.UpdateLabel(ctx, label.ID, store.AgentLabelUpdate{Archived: store.SetOptional(false)}); !errors.Is(err, store.ErrLabelNameConflict) {
		t.Fatalf("unarchive conflict err = %v", err)
	}
	// List filters/pagination/order.
	all, total, err := alice.ListLabels(ctx, store.ListAgentLabelsParams{})
	if err != nil || total != 3 || len(all) != 3 {
		t.Fatalf("ListLabels all = %#v total=%d err=%v", all, total, err)
	}
	if all[0].Name != "Bug" || all[1].Name != "Bug" || all[2].Name != "Feature" {
		t.Fatalf("ListLabels order = %#v", all)
	}
	page, total, err := alice.ListLabels(ctx, store.ListAgentLabelsParams{Limit: 1, Offset: 1})
	if err != nil || total != 3 || len(page) != 1 || page[0].Name != "Bug" {
		t.Fatalf("ListLabels page = %#v total=%d err=%v", page, total, err)
	}
	query, total, err := alice.ListLabels(ctx, store.ListAgentLabelsParams{Query: strPtr("feat")})
	if err != nil || total != 1 || len(query) != 1 || query[0].ID != feature.ID {
		t.Fatalf("ListLabels query = %#v total=%d err=%v", query, total, err)
	}
	archivedFalse := false
	archivedTrue := true
	if live, total, err := alice.ListLabels(ctx, store.ListAgentLabelsParams{Archived: &archivedFalse}); err != nil || total != 2 || len(live) != 2 {
		t.Fatalf("ListLabels archived=false = %#v total=%d err=%v", live, total, err)
	}
	if archived, total, err := alice.ListLabels(ctx, store.ListAgentLabelsParams{Archived: &archivedTrue}); err != nil || total != 1 || len(archived) != 1 || archived[0].ID != label.ID {
		t.Fatalf("ListLabels archived=true = %#v total=%d err=%v", archived, total, err)
	}
	// Delete active reused label, then unarchive old one succeeds.
	if deleted, err := alice.DeleteLabel(ctx, reused.ID); err != nil || !deleted {
		t.Fatalf("delete reused = %v, %v", deleted, err)
	}
	if _, err := alice.UpdateLabel(ctx, label.ID, store.AgentLabelUpdate{Archived: store.SetOptional(false)}); err != nil {
		t.Fatalf("unarchive after delete: %v", err)
	}
	if got, err := alice.GetLabel(ctx, label.ID); err != nil || got.Archived {
		t.Fatalf("GetLabel unarchived = %#v, %v", got, err)
	}

	// Delete cascades assignments.
	assigned, err := alice.SetAgentLabels(ctx, "agt_label_1", []string{label.ID})
	if err != nil || len(assigned) != 1 {
		t.Fatalf("SetAgentLabels = %#v, %v", assigned, err)
	}
	if count := countRows(t, `SELECT count(*) FROM agent_label_assignments WHERE label_id = $1::uuid`, label.ID); count != 1 {
		t.Fatalf("assignment count before delete = %d", count)
	}
	if deleted, err := alice.DeleteLabel(ctx, label.ID); err != nil || !deleted {
		t.Fatalf("DeleteLabel = %v, %v", deleted, err)
	}
	if deleted, err := alice.DeleteLabel(ctx, label.ID); err != nil || deleted {
		t.Fatalf("second DeleteLabel = %v, %v", deleted, err)
	}
	if count := countRows(t, `SELECT count(*) FROM agent_label_assignments WHERE label_id = $1::uuid`, label.ID); count != 0 {
		t.Fatalf("cascade assignment count = %d", count)
	}

	// Workspace-shared labels with cross-scope isolation.
	aliceWS := store.NewAgentLabelStore(pgtest.DB, store.AgentLabelStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: func() time.Time { return clock },
	})
	bobWS := store.NewAgentLabelStore(pgtest.DB, store.AgentLabelStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Clock: func() time.Time { return clock },
	})
	bobWS2 := store.NewAgentLabelStore(pgtest.DB, store.AgentLabelStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsTwo), Clock: func() time.Time { return clock },
	})
	team, err := aliceWS.CreateLabel(ctx, store.CreateAgentLabelInput{Name: "Team"})
	if err != nil || team.WorkspaceID == nil || *team.WorkspaceID != wsOne {
		t.Fatalf("ws CreateLabel = %#v, %v", team, err)
	}
	if got, err := bobWS.GetLabel(ctx, team.ID); err != nil || got.ID != team.ID {
		t.Fatalf("member GetLabel = %#v, %v", got, err)
	}
	if _, err := bobWS.CreateLabel(ctx, store.CreateAgentLabelInput{Name: "Team"}); !errors.Is(err, store.ErrLabelNameConflict) {
		t.Fatalf("ws duplicate name err = %v", err)
	}
	if items, total, err := alice.ListLabels(ctx, store.ListAgentLabelsParams{}); err != nil || total != 1 || len(items) != 1 || items[0].ID != feature.ID {
		t.Fatalf("personal list after ws label = %#v total=%d err=%v", items, total, err)
	}
	if _, err := bobWS2.GetLabel(ctx, team.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other ws GetLabel err = %v", err)
	}
	if _, err := bobWS2.UpdateLabel(ctx, team.ID, store.AgentLabelUpdate{Name: store.SetOptional("X")}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other ws UpdateLabel err = %v", err)
	}
	if deleted, err := bobWS2.DeleteLabel(ctx, team.ID); err != nil || deleted {
		t.Fatalf("other ws DeleteLabel = %v, %v", deleted, err)
	}
}

func TestAgentLabelStoreAssignmentsAndVisibility(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertRawAgent(t, "agt_a1", "alice", nil, "public", "a1", false)
	insertRawAgent(t, "agt_a2", "alice", nil, "public", "a2", false)
	insertRawAgent(t, "agt_virtual", "alice", nil, "public", "virtual", true)
	insertRawAgent(t, "agt_inbox", "alice", nil, "public", "inbox", true)
	insertRawAgent(t, "agt_b1", "bob", nil, "public", "b1", false)
	insertRawAgent(t, "agt_ws_pub", "alice", strPtr(wsOne), "public", "ws-pub", false)
	insertRawAgent(t, "agt_ws_priv", "bob", strPtr(wsOne), "private", "ws-priv", false)

	clock := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	alice := store.NewAgentLabelStore(pgtest.DB, store.AgentLabelStoreOptions{
		UserID: "alice", Clock: func() time.Time { return clock },
	})
	bob := store.NewAgentLabelStore(pgtest.DB, store.AgentLabelStoreOptions{
		UserID: "bob", Clock: func() time.Time { return clock },
	})
	ctx := context.Background()

	a, _ := alice.CreateLabel(ctx, store.CreateAgentLabelInput{Name: "A"})
	b, _ := alice.CreateLabel(ctx, store.CreateAgentLabelInput{Name: "B"})
	c, _ := alice.CreateLabel(ctx, store.CreateAgentLabelInput{Name: "C"})
	bobLabel, _ := bob.CreateLabel(ctx, store.CreateAgentLabelInput{Name: "Bob"})

	// Foreign-scope id fails loudly without wiping existing assignments.
	if _, err := alice.SetAgentLabels(ctx, "agt_a1", []string{a.ID, bobLabel.ID}); !errors.Is(err, store.ErrLabelNotFound) {
		t.Fatalf("foreign label err = %v", err)
	}
	if items, total, err := alice.ListAssignments(ctx, store.ListAgentLabelAssignmentsParams{AgentID: strPtr("agt_a1")}); err != nil || total != 0 || len(items) != 0 {
		t.Fatalf("foreign set wiped assignments: %#v total=%d err=%v", items, total, err)
	}
	missing := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	if _, err := alice.SetAgentLabels(ctx, "agt_a1", []string{missing}); !errors.Is(err, store.ErrLabelNotFound) {
		t.Fatalf("missing label err = %v", err)
	}
	if _, err := alice.SetAgentLabels(ctx, "agt_a1", []string{"bad-uuid"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid label uuid err = %v", err)
	}

	ids, err := alice.SetAgentLabels(ctx, "agt_a1", []string{a.ID, b.ID, a.ID})
	if err != nil || len(ids) != 2 || ids[0] != a.ID || ids[1] != b.ID {
		t.Fatalf("SetAgentLabels = %#v, %v", ids, err)
	}
	if items, total, err := alice.ListAssignments(ctx, store.ListAgentLabelAssignmentsParams{AgentID: strPtr("agt_a1")}); err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("assignments after set = %#v total=%d err=%v", items, total, err)
	}
	if page, total, err := alice.ListAssignments(ctx, store.ListAgentLabelAssignmentsParams{AgentID: strPtr("agt_a1"), Limit: 1, Offset: 1}); err != nil || total != 2 || len(page) != 1 {
		t.Fatalf("assignments page = %#v total=%d err=%v", page, total, err)
	}
	byLabel, total, err := alice.ListAssignments(ctx, store.ListAgentLabelAssignmentsParams{LabelID: &a.ID})
	if err != nil || total != 1 || len(byLabel) != 1 || byLabel[0].AgentID != "agt_a1" {
		t.Fatalf("assignments by label = %#v total=%d err=%v", byLabel, total, err)
	}
	if _, total, err := bob.ListAssignments(ctx, store.ListAgentLabelAssignmentsParams{AgentID: strPtr("agt_a1")}); err != nil || total != 0 {
		t.Fatalf("bob personal list assignments total=%d err=%v", total, err)
	}
	usage, total, err := alice.ListLabels(ctx, store.ListAgentLabelsParams{})
	if err != nil || total != 3 {
		t.Fatalf("ListLabels usage = %#v total=%d err=%v", usage, total, err)
	}
	if usage[0].Name != "A" || usage[0].UsageCount != 1 || usage[1].Name != "B" || usage[1].UsageCount != 1 || usage[2].UsageCount != 0 {
		t.Fatalf("usage counts = %#v", usage)
	}

	// Replace and clear.
	ids, err = alice.SetAgentLabels(ctx, "agt_a1", []string{b.ID, c.ID})
	if err != nil || len(ids) != 2 || ids[0] != b.ID || ids[1] != c.ID {
		t.Fatalf("replace labels = %#v, %v", ids, err)
	}
	if items, total, err := alice.ListAssignments(ctx, store.ListAgentLabelAssignmentsParams{AgentID: strPtr("agt_a1")}); err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("assignments after replace = %#v total=%d err=%v", items, total, err)
	}
	if ids, err := alice.SetAgentLabels(ctx, "agt_a1", []string{}); err != nil || len(ids) != 0 {
		t.Fatalf("clear labels = %#v, %v", ids, err)
	}
	if _, total, err := alice.ListAssignments(ctx, store.ListAgentLabelAssignmentsParams{AgentID: strPtr("agt_a1")}); err != nil || total != 0 {
		t.Fatalf("assignments after clear total=%d err=%v", total, err)
	}

	// Toggle single labels.
	if ids, err := alice.ToggleAgentLabel(ctx, "agt_a1", a.ID, true); err != nil || len(ids) != 1 || ids[0] != a.ID {
		t.Fatalf("toggle A on = %#v, %v", ids, err)
	}
	if ids, err := alice.ToggleAgentLabel(ctx, "agt_a1", a.ID, true); err != nil || len(ids) != 1 || ids[0] != a.ID {
		t.Fatalf("toggle A idempotent = %#v, %v", ids, err)
	}
	if ids, err := alice.ToggleAgentLabel(ctx, "agt_a1", b.ID, true); err != nil || len(ids) != 2 {
		t.Fatalf("toggle B on = %#v, %v", ids, err)
	}
	if ids, err := alice.ToggleAgentLabel(ctx, "agt_a1", a.ID, false); err != nil || len(ids) != 1 || ids[0] != b.ID {
		t.Fatalf("toggle A off = %#v, %v", ids, err)
	}
	if ids, err := alice.ToggleAgentLabel(ctx, "agt_a1", a.ID, false); err != nil || len(ids) != 1 || ids[0] != b.ID {
		t.Fatalf("toggle A off idempotent = %#v, %v", ids, err)
	}

	// Virtual agents are rejected except the inbox.
	if _, err := alice.SetAgentLabels(ctx, "agt_virtual", []string{a.ID}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("virtual agent set err = %v", err)
	}
	if _, err := alice.ToggleAgentLabel(ctx, "agt_virtual", a.ID, true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("virtual agent toggle err = %v", err)
	}
	if ids, err := alice.SetAgentLabels(ctx, "agt_inbox", []string{a.ID}); err != nil || len(ids) != 1 {
		t.Fatalf("inbox agent set = %#v, %v", ids, err)
	}
	usage, _, err = alice.ListLabels(ctx, store.ListAgentLabelsParams{})
	if err != nil || usage[0].Name != "A" || usage[0].UsageCount != 1 || usage[1].Name != "B" || usage[1].UsageCount != 1 || usage[2].UsageCount != 0 {
		t.Fatalf("usage after inbox = %#v err=%v", usage, err)
	}
	// Cross-user agent isolation.
	if _, err := bob.SetAgentLabels(ctx, "agt_a1", []string{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob cross-agent set err = %v", err)
	}
	if _, err := bob.ToggleAgentLabel(ctx, "agt_a1", a.ID, false); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob cross-agent toggle err = %v", err)
	}

	// Archived labels cannot be newly assigned but existing assignments stay.
	if ids, err := alice.SetAgentLabels(ctx, "agt_a1", []string{b.ID, c.ID}); err != nil || len(ids) != 2 {
		t.Fatalf("assign C before archive = %#v, %v", ids, err)
	}
	if _, err := alice.UpdateLabel(ctx, c.ID, store.AgentLabelUpdate{Archived: store.SetOptional(true)}); err != nil {
		t.Fatalf("archive C: %v", err)
	}
	if ids, err := alice.SetAgentLabels(ctx, "agt_a2", []string{c.ID}); err != nil || len(ids) != 0 {
		t.Fatalf("new archived assign should be filtered = %#v, %v", ids, err)
	}
	if _, err := alice.ToggleAgentLabel(ctx, "agt_a2", c.ID, true); !errors.Is(err, store.ErrLabelArchived) {
		t.Fatalf("toggle archived new err = %v", err)
	}
	if ids, err := alice.SetAgentLabels(ctx, "agt_a1", []string{c.ID}); err != nil || len(ids) != 1 || ids[0] != c.ID {
		t.Fatalf("existing archived assignment kept = %#v, %v", ids, err)
	}
	if _, err := alice.ToggleAgentLabel(ctx, "agt_a1", c.ID, true); !errors.Is(err, store.ErrLabelArchived) {
		t.Fatalf("toggle archived existing err = %v", err)
	}
	if _, err := alice.ToggleAgentLabel(ctx, "agt_a1", bobLabel.ID, true); !errors.Is(err, store.ErrLabelNotFound) {
		t.Fatalf("toggle foreign label err = %v", err)
	}

	// Workspace label visibility, shared assignment scope and usage counts.
	aliceWS := store.NewAgentLabelStore(pgtest.DB, store.AgentLabelStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: func() time.Time { return clock },
	})
	bobWS := store.NewAgentLabelStore(pgtest.DB, store.AgentLabelStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Clock: func() time.Time { return clock },
	})
	wsLabel, err := aliceWS.CreateLabel(ctx, store.CreateAgentLabelInput{Name: "Shared"})
	if err != nil {
		t.Fatalf("ws label create: %v", err)
	}
	if ids, err := aliceWS.SetAgentLabels(ctx, "agt_ws_pub", []string{wsLabel.ID}); err != nil || len(ids) != 1 {
		t.Fatalf("ws public assign = %#v, %v", ids, err)
	}
	if ids, err := bobWS.SetAgentLabels(ctx, "agt_ws_priv", []string{wsLabel.ID}); err != nil || len(ids) != 1 {
		t.Fatalf("ws private assign = %#v, %v", ids, err)
	}
	// Bob (member) may label alice's visible public workspace agent too.
	if ids, err := bobWS.ToggleAgentLabel(ctx, "agt_ws_pub", wsLabel.ID, true); err != nil || len(ids) != 1 {
		t.Fatalf("bob label public agent = %#v, %v", ids, err)
	}
	if _, err := aliceWS.SetAgentLabels(ctx, "agt_ws_priv", []string{wsLabel.ID}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("alice hidden private agent err = %v", err)
	}
	aliceUsage, _, err := aliceWS.ListLabels(ctx, store.ListAgentLabelsParams{})
	if err != nil || len(aliceUsage) != 1 || aliceUsage[0].UsageCount != 1 {
		t.Fatalf("alice ws usage = %#v err=%v", aliceUsage, err)
	}
	bobUsage, _, err := bobWS.ListLabels(ctx, store.ListAgentLabelsParams{})
	if err != nil || len(bobUsage) != 1 || bobUsage[0].UsageCount != 2 {
		t.Fatalf("bob ws usage = %#v err=%v", bobUsage, err)
	}
	if items, total, err := aliceWS.ListAssignments(ctx, store.ListAgentLabelAssignmentsParams{LabelID: &wsLabel.ID}); err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("ws assignments = %#v total=%d err=%v", items, total, err)
	}
	if _, total, err := alice.ListAssignments(ctx, store.ListAgentLabelAssignmentsParams{LabelID: &wsLabel.ID}); err != nil || total != 0 {
		t.Fatalf("personal list saw ws assignments total=%d err=%v", total, err)
	}

	// Hard deleting an agent cascades its assignments.
	execSQL(t, `DELETE FROM agents WHERE id = $1`, "agt_inbox")
	if count := countRows(t, `SELECT count(*) FROM agent_label_assignments WHERE agent_id = $1`, "agt_inbox"); count != 0 {
		t.Fatalf("agent delete cascade count = %d", count)
	}
}
