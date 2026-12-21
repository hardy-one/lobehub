package core

import "testing"

func TestValidateCronPatternAndTimezone(t *testing.T) {
	for _, pattern := range []string{"0 * * * *", "*/30 * * * *", "0 9 * * 1,3,5"} {
		if err := ValidateCronPattern(pattern); err != nil {
			t.Fatalf("pattern %q rejected: %v", pattern, err)
		}
	}
	for _, pattern := range []string{"", "not a cron", "*/30 * * *", "61 * * * *"} {
		if err := ValidateCronPattern(pattern); err == nil {
			t.Fatalf("pattern %q accepted", pattern)
		}
	}
	for _, timezone := range []string{"UTC", "Asia/Tokyo", "America/New_York"} {
		if err := ValidateCronTimezone(timezone); err != nil {
			t.Fatalf("timezone %q rejected: %v", timezone, err)
		}
	}
	for _, timezone := range []string{"", "Mars/Olympus"} {
		if err := ValidateCronTimezone(timezone); err == nil {
			t.Fatalf("timezone %q accepted", timezone)
		}
	}
	negative := -1
	zero := 0
	if err := ValidateCronMaxExecutions(&negative); err == nil {
		t.Fatal("negative max executions accepted")
	}
	if err := ValidateCronMaxExecutions(&zero); err != nil {
		t.Fatalf("zero max executions rejected: %v", err)
	}
}

func TestValidateExecutionConditions(t *testing.T) {
	valid := map[string]any{
		"activeDays":          []any{float64(1), float64(5)},
		"activeHours":         map[string]any{"start": float64(9), "end": float64(17)},
		"maxExecutionsPerDay": float64(3),
	}
	if err := ValidateExecutionConditions(valid); err != nil {
		t.Fatalf("valid conditions rejected: %v", err)
	}
	if err := ValidateExecutionConditions(map[string]any{"activeDays": []any{float64(7)}}); err == nil {
		t.Fatal("weekday 7 accepted")
	}
	if err := ValidateExecutionConditions(map[string]any{"activeHours": map[string]any{"start": float64(1)}}); err == nil {
		t.Fatal("missing activeHours.end accepted")
	}
	if err := ValidateExecutionConditions(map[string]any{"maxExecutionsPerDay": float64(-1)}); err == nil {
		t.Fatal("negative maxExecutionsPerDay accepted")
	}
	if err := ValidateExecutionConditions(map[string]any{"activeDays": "weekdays"}); err == nil {
		t.Fatal("non-array activeDays accepted")
	}
}

func TestValidateHistoryJobRules(t *testing.T) {
	if err := ValidateHistoryJobType(HistoryJobTypeCopy); err != nil {
		t.Fatalf("copy type rejected: %v", err)
	}
	if err := ValidateHistoryJobType("move"); err == nil {
		t.Fatal("invalid type accepted")
	}
	if err := ValidateHistoryJobStatus(HistoryJobStatusCompleted); err != nil {
		t.Fatalf("completed status rejected: %v", err)
	}
	if err := ValidateHistoryJobStatus("failed"); err == nil {
		t.Fatal("invalid status accepted")
	}
	if err := ValidateHistoryJobPayload(HistoryJobTypeCopy, map[string]any{
		"agents": []any{map[string]any{"sourceAgentId": "a", "newAgentId": "b"}},
	}); err != nil {
		t.Fatalf("valid copy payload rejected: %v", err)
	}
	if err := ValidateHistoryJobPayload(HistoryJobTypeCopy, map[string]any{
		"agents": []any{},
	}); err == nil {
		t.Fatal("empty copy agents accepted")
	}
	if err := ValidateHistoryJobPayload(HistoryJobTypeTransfer, map[string]any{
		"taxonomy": map[string]any{"agentIdRemap": []any{}},
	}); err != nil {
		t.Fatalf("unknown transfer keys rejected: %v", err)
	}
	if err := ValidateHistoryJobPayload(HistoryJobTypeTransfer, map[string]any{
		"detachSessionIds": []any{"", "ssn_1"},
	}); err == nil {
		t.Fatal("blank detach session id accepted")
	}
	if err := ValidateHistoryJobProgress(2, 2); err != nil {
		t.Fatalf("complete progress rejected: %v", err)
	}
	if err := ValidateHistoryJobProgress(3, 2); err == nil {
		t.Fatal("completed beyond total accepted")
	}
}
