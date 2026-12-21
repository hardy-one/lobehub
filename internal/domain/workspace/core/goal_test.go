package core

import "testing"

func TestGoalVocabularyAndPagination(t *testing.T) {
	statuses := []string{"draft", "planning", "running", "verifying", "review", "paused", "achieved", "failed", "canceled"}
	for _, status := range statuses {
		if !IsGoalStatus(status) {
			t.Fatalf("status %q should be valid", status)
		}
	}
	if IsGoalStatus("unknown") {
		t.Fatal("unknown goal status accepted")
	}
	if !IsGoalTerminalStatus("achieved") || !IsGoalTerminalStatus("failed") || !IsGoalTerminalStatus("canceled") || IsGoalTerminalStatus("running") {
		t.Fatal("terminal status mismatch")
	}
	if !IsGoalArchivableStatus("achieved") || !IsGoalArchivableStatus("canceled") || IsGoalArchivableStatus("failed") {
		t.Fatal("archivable status mismatch")
	}
	for _, visibility := range []string{"private", "public"} {
		if !IsGoalVisibility(visibility) {
			t.Fatalf("visibility %q should be valid", visibility)
		}
	}
	for _, subject := range []string{"task", "topic", "standalone"} {
		if !IsGoalSubjectType(subject) {
			t.Fatalf("subject %q should be valid", subject)
		}
	}
	kinds := []string{"problem", "experiment", "task", "finding", "decision", "batch", "pattern", "tool", "hazard", "dead_end", "template"}
	for _, kind := range kinds {
		if !IsGoalNodeKind(kind) {
			t.Fatalf("node kind %q should be valid", kind)
		}
	}
	for _, status := range []string{"proposed", "active", "waiting", "resolved", "rejected", "retired"} {
		if !IsGoalNodeStatus(status) {
			t.Fatalf("node status %q should be valid", status)
		}
	}
	if !IsGoalNodeTerminalStatus("resolved") || !IsGoalNodeTerminalStatus("rejected") || !IsGoalNodeTerminalStatus("retired") ||
		IsGoalNodeTerminalStatus("active") {
		t.Fatal("node terminal status mismatch")
	}
	edges := []string{"contains", "answers", "decomposes", "depends_on", "derived_from", "revises", "investigates", "produces", "supports", "contradicts", "leads_to", "confirms", "refutes"}
	for _, edge := range edges {
		if !IsGoalEdgeKind(edge) {
			t.Fatalf("edge kind %q should be valid", edge)
		}
	}
	if IsWritableGoalEdgeKind("revises") || !IsWritableGoalEdgeKind("contains") {
		t.Fatal("writable edge kind mismatch")
	}
	for _, authority := range []string{"agent", "user", "project_role"} {
		if !IsGoalDecisionAuthority(authority) {
			t.Fatalf("authority %q should be valid", authority)
		}
	}
	for _, status := range []string{"pending", "resolved", "canceled"} {
		if !IsGoalDecisionStatus(status) {
			t.Fatalf("decision status %q should be valid", status)
		}
	}
	for _, relation := range []string{"input", "produced", "supports", "contradicts"} {
		if !IsGoalNodeWorkVersionRelation(relation) {
			t.Fatalf("relation %q should be valid", relation)
		}
	}
	for _, eventType := range []string{"created", "updated", "activated", "resolved", "rejected", "retired", "linked", "unlinked"} {
		if !IsGoalEventType(eventType) {
			t.Fatalf("event type %q should be valid", eventType)
		}
	}
	for _, entityType := range []string{"goal", "node", "edge", "decision", "task"} {
		if !IsGoalEventEntityType(entityType) {
			t.Fatalf("entity type %q should be valid", entityType)
		}
	}
	for _, actorType := range []string{"agent", "user", "system"} {
		if !IsGoalEventActorType(actorType) {
			t.Fatalf("actor type %q should be valid", actorType)
		}
	}
	if !IsGoalShareVisibility("private") || !IsGoalShareVisibility("link") || IsGoalShareVisibility("public") {
		t.Fatal("share visibility mismatch")
	}

	if formatted, err := FormatGoalConfidence(0.5); err != nil || formatted != "0.5" {
		t.Fatalf("FormatGoalConfidence(0.5) = %q err=%v", formatted, err)
	}
	if _, err := FormatGoalConfidence(1.5); err == nil {
		t.Fatal("confidence out of range accepted")
	}
	if normalized, err := NormalizeGoalConfidence(" 0.25 "); err != nil || normalized != "0.250" {
		t.Fatalf("NormalizeGoalConfidence = %q err=%v", normalized, err)
	}
	if _, err := NormalizeGoalConfidence("abc"); err == nil {
		t.Fatal("non-numeric confidence accepted")
	}

	if limit, offset, err := NormalizeGoalPage(0, 0); err != nil || limit != GoalDefaultPageLimit || offset != 0 {
		t.Fatalf("default page = %d %d err=%v", limit, offset, err)
	}
	if _, _, err := NormalizeGoalPage(101, 0); err == nil {
		t.Fatal("limit cap not enforced")
	}
	if _, _, err := NormalizeGoalPage(0, -1); err == nil {
		t.Fatal("negative offset accepted")
	}
	if limit, err := NormalizeGoalEventLimit(0); err != nil || limit != GoalDefaultEventLimit {
		t.Fatalf("default event limit = %d err=%v", limit, err)
	}
	if _, err := NormalizeGoalEventLimit(201); err == nil {
		t.Fatal("event limit cap not enforced")
	}
	if GoalEventTypeForStatus("planning", "running") != "activated" ||
		GoalEventTypeForStatus("running", "achieved") != "resolved" ||
		GoalEventTypeForStatus("running", "failed") != "rejected" ||
		GoalEventTypeForStatus("running", "canceled") != "rejected" ||
		GoalEventTypeForStatus("running", "paused") != "updated" {
		t.Fatal("status event type mapping mismatch")
	}
}

func TestValidateContainerEdge(t *testing.T) {
	nodes := []GoalGraphNodeRef{
		{ID: "problem", Kind: GoalNodeProblem},
		{ID: "problem2", Kind: GoalNodeProblem},
		{ID: "exp1", Kind: GoalNodeExperiment},
		{ID: "exp2", Kind: GoalNodeExperiment},
		{ID: "batch", Kind: GoalNodeBatch},
		{ID: "task", Kind: GoalNodeTask},
	}
	edges := []GoalGraphEdgeRef{
		{Kind: GoalEdgeAnswers, SourceNodeID: "exp1", TargetNodeID: "problem"},
		{Kind: GoalEdgeContains, SourceNodeID: "exp1", TargetNodeID: "task"},
	}
	if err := ValidateContainerEdge(nodes, edges, "exp1", "problem", GoalEdgeLeadsTo); err != nil {
		t.Fatalf("non-container edge should be unconstrained: %v", err)
	}
	if err := ValidateContainerEdge(nodes, edges, "batch", "problem", GoalEdgeContains); err != nil {
		t.Fatalf("batch contains should be allowed when scope matches: %v", err)
	}
	cases := []struct {
		name   string
		source string
		target string
		kind   string
	}{
		{"missing node", "missing", "problem", GoalEdgeAnswers},
		{"same node", "exp1", "exp1", GoalEdgeContains},
		{"non-container source", "task", "problem", GoalEdgeContains},
		{"batch answers", "batch", "problem", GoalEdgeAnswers},
		{"second owner", "exp2", "task", GoalEdgeContains},
		{"experiment answers only one", "exp1", "problem2", GoalEdgeAnswers},
	}
	for _, tc := range cases {
		if err := ValidateContainerEdge(nodes, edges, tc.source, tc.target, tc.kind); err == nil {
			t.Fatalf("%s: expected validation error", tc.name)
		}
	}
	// An experiment answering a non-problem node is rejected.
	if err := ValidateContainerEdge(nodes, edges, "exp2", "task", GoalEdgeAnswers); err == nil {
		t.Fatal("expected answers target problem error")
	}
}
