package core

import (
	"testing"
	"time"
)

func TestAgentMailRules(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	if err := ValidateAgentMailRecordFields(
		"agt_1", "acc_1", AgentMailDirectionInbound, "agent-mail", "pm-1", "a@example.com", now,
	); err != nil {
		t.Fatalf("valid record fields: %v", err)
	}
	if err := ValidateAgentMailRecordFields(
		"", "acc_1", AgentMailDirectionInbound, "agent-mail", "pm-1", "a@example.com", now,
	); err == nil {
		t.Fatal("missing agent id should fail")
	}
	if err := ValidateAgentMailRecordFields(
		"agt_1", "acc_1", "sideways", "agent-mail", "pm-1", "a@example.com", now,
	); err == nil {
		t.Fatal("invalid direction should fail")
	}
	if err := ValidateAgentMailRecordFields(
		"agt_1", "acc_1", AgentMailDirectionOutbound, "agent-mail", "pm-1", "a@example.com", time.Time{},
	); err == nil {
		t.Fatal("missing delivered at should fail")
	}
	if err := ValidateAgentMailOptionalDirection(nil); err != nil {
		t.Fatalf("nil direction filter: %v", err)
	}
	empty := ""
	if err := ValidateAgentMailOptionalDirection(&empty); err != nil {
		t.Fatalf("empty direction filter: %v", err)
	}
	if err := ValidateAgentMailOptionalDirection(&empty); err != nil || empty != "" {
		t.Fatalf("empty direction filter: %v", err)
	}
	bad := "bad"
	if err := ValidateAgentMailOptionalDirection(&bad); err == nil {
		t.Fatal("bad direction filter should fail")
	}
	for _, tc := range []struct {
		in      int
		want    int
		wantErr bool
	}{
		{0, DefaultAgentMailListLimit, false},
		{1, 1, false},
		{MaxAgentMailListLimit, MaxAgentMailListLimit, false},
		{-1, 0, true},
		{MaxAgentMailListLimit + 1, 0, true},
	} {
		got, err := ValidateAgentMailListLimit(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("limit %d: expected error", tc.in)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("limit %d = %d, %v; want %d", tc.in, got, err, tc.want)
		}
	}
	if err := ValidateAgentMailThreadKey("acc_1", "thread-a"); err != nil {
		t.Fatalf("valid thread key: %v", err)
	}
	if err := ValidateAgentMailThreadKey("", "thread-a"); err == nil {
		t.Fatal("missing account id should fail")
	}
	if err := ValidateAgentMailThreadKey("acc_1", " "); err == nil {
		t.Fatal("blank thread key should fail")
	}
}
