package core

import "testing"

func TestTaskStatusVisibilityPriorityAndArchiveRules(t *testing.T) {
	for _, status := range []string{"backlog", "running", "paused", "completed", "failed", "canceled", "scheduled"} {
		if !IsTaskStatus(status) {
			t.Fatalf("IsTaskStatus(%q) = false", status)
		}
	}
	if IsTaskStatus("unknown") {
		t.Fatal("IsTaskStatus(unknown) = true")
	}
	if !IsTaskTerminalStatus("completed") || !IsTaskTerminalStatus("failed") ||
		!IsTaskTerminalStatus("canceled") || IsTaskTerminalStatus("paused") {
		t.Fatal("terminal status classification is wrong")
	}
	if !IsTaskVisibility("private") || !IsTaskVisibility("public") || IsTaskVisibility("shared") {
		t.Fatal("visibility classification is wrong")
	}
	if !IsTaskPriority(0) || !IsTaskPriority(4) || IsTaskPriority(-1) || IsTaskPriority(5) {
		t.Fatal("priority bounds are wrong")
	}
	if !IsTaskAutomationMode("heartbeat") || !IsTaskAutomationMode("schedule") ||
		IsTaskAutomationMode("manual") {
		t.Fatal("automation mode classification is wrong")
	}
	if !IsTaskDependencyType("blocks") || !IsTaskDependencyType("relates") ||
		IsTaskDependencyType("requires") {
		t.Fatal("dependency type classification is wrong")
	}
	if !IsTaskLabelColorValid("#abc") || !IsTaskLabelColorValid("#A1B2C3") ||
		!IsTaskLabelColorValid("#A1B2C3D4") || IsTaskLabelColorValid("red") ||
		IsTaskLabelColorValid("#abcd") {
		t.Fatal("label color validation is wrong")
	}
	if !IsTaskLabelNameValid("Bug") || IsTaskLabelNameValid("  ") ||
		IsTaskLabelNameValid(string(make([]byte, TaskLabelNameMaxLength+1))) {
		t.Fatal("label name validation is wrong")
	}

	if got := TaskIdentifier("lobe", 42); got != "lobe-42" {
		t.Fatalf("TaskIdentifier = %q", got)
	}
	if got := TaskIdentifier("", 1); got != "T-1" {
		t.Fatalf("TaskIdentifier default = %q", got)
	}
	if got := TaskIdentifierPrefix(" "); got != "T" {
		t.Fatalf("TaskIdentifierPrefix blank = %q", got)
	}

	interval := int32(5)
	pattern := "*/5 * * * *"
	if IsTaskArchiveBlocked("running", "", nil, nil) != true {
		t.Fatal("running task must be archive-blocked")
	}
	if IsTaskArchiveBlocked("backlog", "heartbeat", &interval, nil) != true {
		t.Fatal("live heartbeat must be archive-blocked")
	}
	if IsTaskArchiveBlocked("backlog", "schedule", nil, &pattern) != true {
		t.Fatal("live schedule must be archive-blocked")
	}
	if IsTaskArchiveBlocked("paused", "schedule", nil, &pattern) != false {
		t.Fatal("paused schedule must be archivable")
	}
	if IsTaskArchiveBlocked("completed", "heartbeat", &interval, nil) != false {
		t.Fatal("terminal task must be archivable")
	}

	limit, offset, err := NormalizeTaskPage(0, 3)
	if err != nil || limit != TaskDefaultPageLimit || offset != 3 {
		t.Fatalf("NormalizeTaskPage defaults = %d/%d err=%v", limit, offset, err)
	}
	if _, _, err := NormalizeTaskPage(TaskMaxPageLimit+1, 0); err == nil {
		t.Fatal("NormalizeTaskPage accepted limit above max")
	}
	if _, _, err := NormalizeTaskPage(1, -1); err == nil {
		t.Fatal("NormalizeTaskPage accepted negative offset")
	}
}
