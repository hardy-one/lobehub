package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func TestAgentLabelHandlerPersonalCRUDAndCascade(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertRawAgent(t, "agt_api_label_a", "alice", nil, "public", "label-api-agent", false)

	clock := time.Date(2026, 12, 21, 20, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	alice := startResourceServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startResourceServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)

	created, err := alice.labels.CreateAgentLabel(ctx, connect.NewRequest(&agentv1.CreateAgentLabelRequest{
		Name: "Bug", Description: strPtr("desc"), Color: strPtr("#ff0000"),
	}))
	if err != nil {
		t.Fatalf("CreateAgentLabel: %v", err)
	}
	label := created.Msg.GetLabel()
	if label.GetId() == "" || label.GetName() != "Bug" || label.GetDescription() != "desc" ||
		label.GetColor() != "#ff0000" || label.GetArchived() || label.GetUsageCount() != 0 ||
		label.GetUserId() != "alice" || label.GetWorkspaceId() != "" ||
		label.GetCreatedAt().AsTime().Unix() != clock.Unix() ||
		label.GetAccessedAt().AsTime().Unix() != clock.Unix() ||
		label.GetUpdatedAt().AsTime().Unix() != clock.Unix() {
		t.Fatalf("created label = %#v", label)
	}
	labelID := label.GetId()
	_, err = alice.labels.CreateAgentLabel(ctx, connect.NewRequest(&agentv1.CreateAgentLabelRequest{Name: "Bug"}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = alice.labels.CreateAgentLabel(ctx, connect.NewRequest(&agentv1.CreateAgentLabelRequest{Name: "Bad", Color: strPtr("red")}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.labels.CreateAgentLabel(ctx, connect.NewRequest(&agentv1.CreateAgentLabelRequest{Name: "  "}))
	requireCode(t, err, connect.CodeInvalidArgument)

	feature, err := alice.labels.CreateAgentLabel(ctx, connect.NewRequest(&agentv1.CreateAgentLabelRequest{Name: "Feature"}))
	if err != nil {
		t.Fatalf("create Feature: %v", err)
	}
	featureID := feature.Msg.GetLabel().GetId()
	// Cross-user isolation.
	_, err = bob.labels.GetAgentLabel(ctx, connect.NewRequest(&agentv1.GetAgentLabelRequest{Id: labelID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.labels.UpdateAgentLabel(ctx, connect.NewRequest(&agentv1.UpdateAgentLabelRequest{
		Id: labelID, Name: &agentv1.ResourceNullableString{Value: strPtr("Hacked")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	bobDelete, err := bob.labels.DeleteAgentLabel(ctx, connect.NewRequest(&agentv1.DeleteAgentLabelRequest{Id: labelID}))
	if err != nil || bobDelete.Msg.GetDeleted() {
		t.Fatalf("bob delete = %#v err=%v", bobDelete, err)
	}
	bobList, err := bob.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{}))
	if err != nil || bobList.Msg.GetTotal() != 0 || len(bobList.Msg.GetItems()) != 0 {
		t.Fatalf("bob list = %#v err=%v", bobList, err)
	}

	// List filters, ordering, pagination and validation.
	all, err := alice.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{}))
	if err != nil || all.Msg.GetTotal() != 2 || len(all.Msg.GetItems()) != 2 ||
		all.Msg.GetItems()[0].GetName() != "Bug" || all.Msg.GetItems()[1].GetName() != "Feature" {
		t.Fatalf("List all = %#v err=%v", all, err)
	}
	query, err := alice.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{Query: strPtr("feat")}))
	if err != nil || query.Msg.GetTotal() != 1 || len(query.Msg.GetItems()) != 1 ||
		query.Msg.GetItems()[0].GetId() != featureID {
		t.Fatalf("List query = %#v err=%v", query, err)
	}
	page, err := alice.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{Limit: 1, Offset: 1}))
	if err != nil || page.Msg.GetTotal() != 2 || len(page.Msg.GetItems()) != 1 ||
		page.Msg.GetItems()[0].GetName() != "Feature" {
		t.Fatalf("List page = %#v err=%v", page, err)
	}
	falsePtr := false
	truePtr := true
	active, err := alice.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{Archived: &falsePtr}))
	if err != nil || active.Msg.GetTotal() != 2 || len(active.Msg.GetItems()) != 2 {
		t.Fatalf("List active = %#v err=%v", active, err)
	}
	_, err = alice.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{Limit: 101}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{Offset: -1}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Update validation and archive/reuse conflict.
	_, err = alice.labels.UpdateAgentLabel(ctx, connect.NewRequest(&agentv1.UpdateAgentLabelRequest{Id: labelID}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.labels.UpdateAgentLabel(ctx, connect.NewRequest(&agentv1.UpdateAgentLabelRequest{
		Id: labelID, Name: &agentv1.ResourceNullableString{},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.labels.UpdateAgentLabel(ctx, connect.NewRequest(&agentv1.UpdateAgentLabelRequest{
		Id: labelID, Color: &agentv1.ResourceNullableString{Value: strPtr("blue")},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	clock = clock.Add(time.Minute)
	updated, err := alice.labels.UpdateAgentLabel(ctx, connect.NewRequest(&agentv1.UpdateAgentLabelRequest{
		Id:          labelID,
		Description: &agentv1.ResourceNullableString{},
		Color:       &agentv1.ResourceNullableString{Value: strPtr("#00ff00")},
		Archived:    &truePtr,
	}))
	if err != nil {
		t.Fatalf("UpdateAgentLabel: %v", err)
	}
	upLabel := updated.Msg.GetLabel()
	if upLabel.GetDescription() != "" || upLabel.GetColor() != "#00ff00" || !upLabel.GetArchived() ||
		upLabel.GetUpdatedAt().AsTime().Unix() != clock.Unix() {
		t.Fatalf("updated label = %#v", upLabel)
	}
	archivedList, err := alice.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{Archived: &truePtr}))
	if err != nil || archivedList.Msg.GetTotal() != 1 || len(archivedList.Msg.GetItems()) != 1 || archivedList.Msg.GetItems()[0].GetId() != labelID {
		t.Fatalf("archived list = %#v err=%v", archivedList, err)
	}
	reused, err := alice.labels.CreateAgentLabel(ctx, connect.NewRequest(&agentv1.CreateAgentLabelRequest{Name: "Bug"}))
	if err != nil {
		t.Fatalf("reuse archived name: %v", err)
	}
	reusedID := reused.Msg.GetLabel().GetId()
	_, err = alice.labels.UpdateAgentLabel(ctx, connect.NewRequest(&agentv1.UpdateAgentLabelRequest{
		Id: labelID, Archived: &falsePtr,
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	if del, err := alice.labels.DeleteAgentLabel(ctx, connect.NewRequest(&agentv1.DeleteAgentLabelRequest{Id: reusedID})); err != nil || !del.Msg.GetDeleted() {
		t.Fatalf("delete reused = %#v err=%v", del, err)
	}
	unarchived, err := alice.labels.UpdateAgentLabel(ctx, connect.NewRequest(&agentv1.UpdateAgentLabelRequest{
		Id: labelID, Archived: &falsePtr,
	}))
	if err != nil || unarchived.Msg.GetLabel().GetArchived() {
		t.Fatalf("unarchive = %#v err=%v", unarchived, err)
	}

	// Assignment + label delete cascade.
	setResp, err := alice.labels.SetAgentLabels(ctx, connect.NewRequest(&agentv1.SetAgentLabelsRequest{
		AgentId: "agt_api_label_a", LabelIds: []string{labelID},
	}))
	if err != nil || len(setResp.Msg.GetLabelIds()) != 1 || setResp.Msg.GetLabelIds()[0] != labelID {
		t.Fatalf("SetAgentLabels = %#v err=%v", setResp, err)
	}
	assigned, err := alice.labels.ListAgentLabelAssignments(ctx, connect.NewRequest(&agentv1.ListAgentLabelAssignmentsRequest{
		AgentId: strPtr("agt_api_label_a"),
	}))
	if err != nil || assigned.Msg.GetTotal() != 1 || len(assigned.Msg.GetItems()) != 1 {
		t.Fatalf("assignments = %#v err=%v", assigned, err)
	}
	usageList, err := alice.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{Query: strPtr("Bug")}))
	if err != nil || usageList.Msg.GetTotal() != 1 || usageList.Msg.GetItems()[0].GetUsageCount() != 1 {
		t.Fatalf("usage list = %#v err=%v", usageList, err)
	}
	deleteResp, err := alice.labels.DeleteAgentLabel(ctx, connect.NewRequest(&agentv1.DeleteAgentLabelRequest{Id: labelID}))
	if err != nil || !deleteResp.Msg.GetDeleted() || deleteResp.Msg.GetId() != labelID {
		t.Fatalf("delete label = %#v err=%v", deleteResp, err)
	}
	if count := countRowsAPI(t, `SELECT count(*) FROM agent_label_assignments WHERE label_id = $1::uuid`, labelID); count != 0 {
		t.Fatalf("cascade assignment count = %d", count)
	}
	afterDelete, err := alice.labels.ListAgentLabelAssignments(ctx, connect.NewRequest(&agentv1.ListAgentLabelAssignmentsRequest{}))
	if err != nil || afterDelete.Msg.GetTotal() != 0 {
		t.Fatalf("assignments after delete = %#v err=%v", afterDelete, err)
	}
	secondDelete, err := alice.labels.DeleteAgentLabel(ctx, connect.NewRequest(&agentv1.DeleteAgentLabelRequest{Id: labelID}))
	if err != nil || secondDelete.Msg.GetDeleted() {
		t.Fatalf("second delete = %#v err=%v", secondDelete, err)
	}
}

func TestAgentLabelHandlerAssignmentsAndWorkspacePermissions(t *testing.T) {
	resetDatabase(t)
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertUser(t, "eve")
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "viewer")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")
	insertRawAgent(t, "agt_api_lbl_a1", "alice", nil, "public", "lbl-a1", false)
	insertRawAgent(t, "agt_api_lbl_a2", "alice", nil, "public", "lbl-a2", false)
	insertRawAgent(t, "agt_api_lbl_virtual", "alice", nil, "public", "lbl-virtual", true)
	insertRawAgent(t, "agt_api_lbl_inbox", "alice", nil, "public", "inbox", true)
	insertRawAgent(t, "agt_api_lbl_ws_pub", "alice", strPtr(wsOne), "public", "lbl-ws-pub", false)
	insertRawAgent(t, "agt_api_lbl_ws_priv", "bob", strPtr(wsOne), "private", "lbl-ws-priv", false)

	clock := time.Date(2026, 12, 21, 21, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	alice := startResourceServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startResourceServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)
	aliceWS := startResourceServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bobWS := startResourceServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	carolWS := startResourceServer(t, pgtest.DB, testActor(t, "carol", wsOne), opts...)
	eveWS := startResourceServer(t, pgtest.DB, testActor(t, "eve", wsOne), opts...)
	aliceWS2 := startResourceServer(t, pgtest.DB, testActor(t, "alice", wsTwo), opts...)

	createLabel := func(server resourceTestServer, name string) string {
		t.Helper()
		resp, err := server.labels.CreateAgentLabel(ctx, connect.NewRequest(&agentv1.CreateAgentLabelRequest{Name: name}))
		if err != nil {
			t.Fatalf("create label %s: %v", name, err)
		}
		return resp.Msg.GetLabel().GetId()
	}
	aID := createLabel(alice, "A")
	bID := createLabel(alice, "B")
	cID := createLabel(alice, "C")
	bobLabelID := createLabel(bob, "BobLabel")

	// Set, replace, clear, toggle and pagination/filtering.
	setResp, err := alice.labels.SetAgentLabels(ctx, connect.NewRequest(&agentv1.SetAgentLabelsRequest{
		AgentId: "agt_api_lbl_a1", LabelIds: []string{aID, bID, aID},
	}))
	if err != nil || len(setResp.Msg.GetLabelIds()) != 2 || setResp.Msg.GetLabelIds()[0] != aID ||
		setResp.Msg.GetLabelIds()[1] != bID {
		t.Fatalf("set labels = %#v err=%v", setResp, err)
	}
	assignmentList, err := alice.labels.ListAgentLabelAssignments(ctx, connect.NewRequest(&agentv1.ListAgentLabelAssignmentsRequest{
		AgentId: strPtr("agt_api_lbl_a1"),
	}))
	if err != nil || assignmentList.Msg.GetTotal() != 2 || len(assignmentList.Msg.GetItems()) != 2 {
		t.Fatalf("ListAssignments = %#v err=%v", assignmentList, err)
	}
	pageAssignments, err := alice.labels.ListAgentLabelAssignments(ctx, connect.NewRequest(&agentv1.ListAgentLabelAssignmentsRequest{
		AgentId: strPtr("agt_api_lbl_a1"), Limit: 1, Offset: 1,
	}))
	if err != nil || pageAssignments.Msg.GetTotal() != 2 || len(pageAssignments.Msg.GetItems()) != 1 {
		t.Fatalf("ListAssignments page = %#v err=%v", pageAssignments, err)
	}
	byLabel, err := alice.labels.ListAgentLabelAssignments(ctx, connect.NewRequest(&agentv1.ListAgentLabelAssignmentsRequest{
		LabelId: strPtr(aID),
	}))
	if err != nil || byLabel.Msg.GetTotal() != 1 || len(byLabel.Msg.GetItems()) != 1 {
		t.Fatalf("ListAssignments by label = %#v err=%v", byLabel, err)
	}
	usageResp, err := alice.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{}))
	if err != nil || usageResp.Msg.GetTotal() != 3 {
		t.Fatalf("List labels usage = %#v err=%v", usageResp, err)
	}
	if usageResp.Msg.GetItems()[0].GetName() != "A" || usageResp.Msg.GetItems()[0].GetUsageCount() != 1 ||
		usageResp.Msg.GetItems()[1].GetName() != "B" || usageResp.Msg.GetItems()[1].GetUsageCount() != 1 ||
		usageResp.Msg.GetItems()[2].GetUsageCount() != 0 {
		t.Fatalf("usage counts = %#v", usageResp.Msg.GetItems())
	}

	if toggle, err := alice.labels.ToggleAgentLabel(ctx, connect.NewRequest(&agentv1.ToggleAgentLabelRequest{
		AgentId: "agt_api_lbl_a1", LabelId: aID, Assigned: false,
	})); err != nil || len(toggle.Msg.GetLabelIds()) != 1 || toggle.Msg.GetLabelIds()[0] != bID {
		t.Fatalf("toggle A off = %#v err=%v", toggle, err)
	}
	if toggle, err := alice.labels.ToggleAgentLabel(ctx, connect.NewRequest(&agentv1.ToggleAgentLabelRequest{
		AgentId: "agt_api_lbl_a1", LabelId: aID, Assigned: true,
	})); err != nil || len(toggle.Msg.GetLabelIds()) != 2 {
		t.Fatalf("toggle A on = %#v err=%v", toggle, err)
	}
	if toggle, err := alice.labels.ToggleAgentLabel(ctx, connect.NewRequest(&agentv1.ToggleAgentLabelRequest{
		AgentId: "agt_api_lbl_a1", LabelId: aID, Assigned: true,
	})); err != nil || len(toggle.Msg.GetLabelIds()) != 2 {
		t.Fatalf("toggle A idempotent = %#v err=%v", toggle, err)
	}
	if clear, err := alice.labels.SetAgentLabels(ctx, connect.NewRequest(&agentv1.SetAgentLabelsRequest{
		AgentId: "agt_api_lbl_a1", LabelIds: []string{aID},
	})); err != nil || len(clear.Msg.GetLabelIds()) != 1 {
		t.Fatalf("replace labels = %#v err=%v", clear, err)
	}
	// Validation and cross-scope isolation.
	_, err = alice.labels.SetAgentLabels(ctx, connect.NewRequest(&agentv1.SetAgentLabelsRequest{
		AgentId: "agt_api_lbl_a1", LabelIds: []string{aID, bobLabelID},
	}))
	requireCode(t, err, connect.CodeNotFound)
	if after, err := alice.labels.ListAgentLabelAssignments(ctx, connect.NewRequest(&agentv1.ListAgentLabelAssignmentsRequest{
		AgentId: strPtr("agt_api_lbl_a1"),
	})); err != nil || after.Msg.GetTotal() != 1 {
		t.Fatalf("foreign label wiped assignments: %#v err=%v", after, err)
	}
	_, err = alice.labels.SetAgentLabels(ctx, connect.NewRequest(&agentv1.SetAgentLabelsRequest{
		AgentId: "agt_api_lbl_a1", LabelIds: []string{missingUUID},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.labels.SetAgentLabels(ctx, connect.NewRequest(&agentv1.SetAgentLabelsRequest{
		AgentId: "agt_api_lbl_a1", LabelIds: []string{"bad-uuid"},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.labels.SetAgentLabels(ctx, connect.NewRequest(&agentv1.SetAgentLabelsRequest{
		AgentId: "agt_api_lbl_virtual", LabelIds: []string{aID},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.labels.ToggleAgentLabel(ctx, connect.NewRequest(&agentv1.ToggleAgentLabelRequest{
		AgentId: "agt_api_lbl_virtual", LabelId: aID, Assigned: true,
	}))
	requireCode(t, err, connect.CodeNotFound)
	if inboxSet, err := alice.labels.SetAgentLabels(ctx, connect.NewRequest(&agentv1.SetAgentLabelsRequest{
		AgentId: "agt_api_lbl_inbox", LabelIds: []string{aID},
	})); err != nil || len(inboxSet.Msg.GetLabelIds()) != 1 {
		t.Fatalf("inbox assignment = %#v err=%v", inboxSet, err)
	}
	usageResp, err = alice.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{}))
	if err != nil || usageResp.Msg.GetItems()[0].GetUsageCount() != 2 {
		t.Fatalf("usage after inbox = %#v err=%v", usageResp, err)
	}
	_, err = bob.labels.SetAgentLabels(ctx, connect.NewRequest(&agentv1.SetAgentLabelsRequest{
		AgentId: "agt_api_lbl_a1", LabelIds: []string{},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.labels.ToggleAgentLabel(ctx, connect.NewRequest(&agentv1.ToggleAgentLabelRequest{
		AgentId: "agt_api_lbl_a1", LabelId: aID, Assigned: false,
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Archived labels: new assignments filtered/refused, existing kept.
	if set, err := alice.labels.SetAgentLabels(ctx, connect.NewRequest(&agentv1.SetAgentLabelsRequest{
		AgentId: "agt_api_lbl_a2", LabelIds: []string{cID},
	})); err != nil || len(set.Msg.GetLabelIds()) != 1 {
		t.Fatalf("assign C to a2 = %#v err=%v", set, err)
	}
	truePtr := true
	if _, err := alice.labels.UpdateAgentLabel(ctx, connect.NewRequest(&agentv1.UpdateAgentLabelRequest{
		Id: cID, Archived: &truePtr,
	})); err != nil {
		t.Fatalf("archive C: %v", err)
	}
	if filtered, err := alice.labels.SetAgentLabels(ctx, connect.NewRequest(&agentv1.SetAgentLabelsRequest{
		AgentId: "agt_api_lbl_a1", LabelIds: []string{cID},
	})); err != nil || len(filtered.Msg.GetLabelIds()) != 0 {
		t.Fatalf("new archived assign filtered = %#v err=%v", filtered, err)
	}
	_, err = alice.labels.ToggleAgentLabel(ctx, connect.NewRequest(&agentv1.ToggleAgentLabelRequest{
		AgentId: "agt_api_lbl_a1", LabelId: cID, Assigned: true,
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	if kept, err := alice.labels.SetAgentLabels(ctx, connect.NewRequest(&agentv1.SetAgentLabelsRequest{
		AgentId: "agt_api_lbl_a2", LabelIds: []string{cID},
	})); err != nil || len(kept.Msg.GetLabelIds()) != 1 || kept.Msg.GetLabelIds()[0] != cID {
		t.Fatalf("existing archived assignment kept = %#v err=%v", kept, err)
	}

	// Workspace-shared labels, role gates and visibility-aware usage.
	wsLabelID := createLabel(aliceWS, "Shared")
	if list, err := bobWS.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{})); err != nil ||
		list.Msg.GetTotal() != 1 || list.Msg.GetItems()[0].GetId() != wsLabelID {
		t.Fatalf("bob ws list = %#v err=%v", list, err)
	}
	if list, err := carolWS.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{})); err != nil ||
		list.Msg.GetTotal() != 1 {
		t.Fatalf("viewer ws list = %#v err=%v", list, err)
	}
	_, err = carolWS.labels.CreateAgentLabel(ctx, connect.NewRequest(&agentv1.CreateAgentLabelRequest{Name: "Viewer"}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = carolWS.labels.UpdateAgentLabel(ctx, connect.NewRequest(&agentv1.UpdateAgentLabelRequest{
		Id: wsLabelID, Name: &agentv1.ResourceNullableString{Value: strPtr("ViewerEdit")},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = carolWS.labels.DeleteAgentLabel(ctx, connect.NewRequest(&agentv1.DeleteAgentLabelRequest{Id: wsLabelID}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = carolWS.labels.SetAgentLabels(ctx, connect.NewRequest(&agentv1.SetAgentLabelsRequest{
		AgentId: "agt_api_lbl_ws_pub", LabelIds: []string{wsLabelID},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = eveWS.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = bobWS.labels.CreateAgentLabel(ctx, connect.NewRequest(&agentv1.CreateAgentLabelRequest{Name: "Shared"}))
	requireCode(t, err, connect.CodeAlreadyExists)
	if list, err := aliceWS2.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{})); err != nil || list.Msg.GetTotal() != 0 {
		t.Fatalf("ws2 list = %#v err=%v", list, err)
	}
	// Bob (member) may label a visible public workspace agent and his own private agent.
	if set, err := bobWS.labels.SetAgentLabels(ctx, connect.NewRequest(&agentv1.SetAgentLabelsRequest{
		AgentId: "agt_api_lbl_ws_pub", LabelIds: []string{wsLabelID},
	})); err != nil || len(set.Msg.GetLabelIds()) != 1 {
		t.Fatalf("bob label public ws agent = %#v err=%v", set, err)
	}
	if set, err := bobWS.labels.SetAgentLabels(ctx, connect.NewRequest(&agentv1.SetAgentLabelsRequest{
		AgentId: "agt_api_lbl_ws_priv", LabelIds: []string{wsLabelID},
	})); err != nil || len(set.Msg.GetLabelIds()) != 1 {
		t.Fatalf("bob label private ws agent = %#v err=%v", set, err)
	}
	_, err = aliceWS.labels.SetAgentLabels(ctx, connect.NewRequest(&agentv1.SetAgentLabelsRequest{
		AgentId: "agt_api_lbl_ws_priv", LabelIds: []string{wsLabelID},
	}))
	requireCode(t, err, connect.CodeNotFound)
	aliceUsage, err := aliceWS.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{}))
	if err != nil || aliceUsage.Msg.GetTotal() != 1 || aliceUsage.Msg.GetItems()[0].GetUsageCount() != 1 {
		t.Fatalf("alice ws usage = %#v err=%v", aliceUsage, err)
	}
	bobUsage, err := bobWS.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{}))
	if err != nil || bobUsage.Msg.GetTotal() != 1 || bobUsage.Msg.GetItems()[0].GetUsageCount() != 2 {
		t.Fatalf("bob ws usage = %#v err=%v", bobUsage, err)
	}
	wsAssignments, err := aliceWS.labels.ListAgentLabelAssignments(ctx, connect.NewRequest(&agentv1.ListAgentLabelAssignmentsRequest{
		LabelId: strPtr(wsLabelID),
	}))
	if err != nil || wsAssignments.Msg.GetTotal() != 2 || len(wsAssignments.Msg.GetItems()) != 2 {
		t.Fatalf("ws assignments = %#v err=%v", wsAssignments, err)
	}
	personalAssignments, err := alice.labels.ListAgentLabelAssignments(ctx, connect.NewRequest(&agentv1.ListAgentLabelAssignmentsRequest{
		LabelId: strPtr(wsLabelID),
	}))
	if err != nil || personalAssignments.Msg.GetTotal() != 0 {
		t.Fatalf("personal saw ws assignments = %#v err=%v", personalAssignments, err)
	}
}

func TestAgentLabelHandlerAuthAndNilDB(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	missing := startResourceServer(t, pgtest.DB, nil)
	_, err := missing.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{}))
	connectErr := requireCode(t, err, connect.CodeUnauthenticated)
	if connectErr.Message() != "authentication required" {
		t.Fatalf("message = %q", connectErr.Message())
	}
	anonymous := startResourceServer(t, pgtest.DB, testAnonymousActor(t))
	_, err = anonymous.labels.CreateAgentLabel(ctx, connect.NewRequest(&agentv1.CreateAgentLabelRequest{Name: "X"}))
	requireCode(t, err, connect.CodeUnauthenticated)
	nilDB := startResourceServer(t, nil, testActor(t, "alice", ""))
	_, err = nilDB.labels.ListAgentLabels(ctx, connect.NewRequest(&agentv1.ListAgentLabelsRequest{}))
	requireGenericInternal(t, err)
}
