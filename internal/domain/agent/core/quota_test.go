package core

import (
	"math"
	"testing"
	"time"
)

func TestCanonicalizeQuotaResetAtRoundsToMinute(t *testing.T) {
	base := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	if got := CanonicalizeQuotaResetAt(base.Add(29 * time.Second)); !got.Equal(base) {
		t.Fatalf("29s rounded to %v, want %v", got, base)
	}
	if got := CanonicalizeQuotaResetAt(base.Add(31 * time.Second)); !got.Equal(base.Add(time.Minute)) {
		t.Fatalf("31s rounded to %v, want %v", got, base.Add(time.Minute))
	}
	if !CanonicalizeQuotaResetAt(time.Time{}).IsZero() {
		t.Fatal("zero time must stay zero")
	}
}

func TestQuotaWindowSecondsForLimitType(t *testing.T) {
	if got := QuotaWindowSecondsForLimitType("weekly_all"); got != QuotaWeeklyWindowSeconds {
		t.Fatalf("weekly seconds = %d", got)
	}
	if got := QuotaWindowSecondsForLimitType("weekly_scoped"); got != QuotaWeeklyWindowSeconds {
		t.Fatalf("scoped weekly seconds = %d", got)
	}
	if got := QuotaWindowSecondsForLimitType("session"); got != QuotaSessionWindowSeconds {
		t.Fatalf("session seconds = %d", got)
	}
}

func TestValidateQuotaWindowAndSnapshot(t *testing.T) {
	resetsAt := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	start := resetsAt.Add(-time.Duration(QuotaSessionWindowSeconds) * time.Second)
	last := 50
	if err := ValidateQuotaWindow("session", start, resetsAt, QuotaSessionWindowSeconds, 60, &last); err != nil {
		t.Fatalf("valid window rejected: %v", err)
	}
	if err := ValidateQuotaWindow("session", start.Add(time.Second), resetsAt, QuotaSessionWindowSeconds, 60, nil); err == nil {
		t.Fatal("mismatched window start accepted")
	}
	if err := ValidateQuotaWindow("", start, resetsAt, QuotaSessionWindowSeconds, 60, nil); err == nil {
		t.Fatal("blank limit type accepted")
	}
	if err := ValidateQuotaWindow("session", start, resetsAt, 0, 60, nil); err == nil {
		t.Fatal("zero window seconds accepted")
	}
	if err := ValidateQuotaWindow("session", start, resetsAt, QuotaSessionWindowSeconds, 101, nil); err == nil {
		t.Fatal("utilization over 100 accepted")
	}
	if err := ValidateQuotaSnapshot("session", 0, resetsAt); err != nil {
		t.Fatalf("valid snapshot rejected: %v", err)
	}
	if err := ValidateQuotaSnapshot("session", -1, resetsAt); err == nil {
		t.Fatal("negative snapshot utilization accepted")
	}
	if err := ValidateQuotaSnapshot("session", 10, time.Time{}); err == nil {
		t.Fatal("zero captured_at accepted")
	}
}

func TestQuotaWindowAccumulatorProjectsMonotonicWindow(t *testing.T) {
	resetsAt := time.Date(2026, 12, 21, 15, 0, 30, 0, time.UTC)
	acc, err := NewQuotaWindowAccumulator("session", "", resetsAt, QuotaSessionWindowSeconds)
	if err != nil {
		t.Fatalf("NewQuotaWindowAccumulator: %v", err)
	}
	if !acc.ResetsAt.Equal(CanonicalizeQuotaResetAt(resetsAt)) {
		t.Fatalf("resets_at = %v, want canonical minute", acc.ResetsAt)
	}
	if !acc.WindowStartAt.Equal(acc.ResetsAt.Add(-time.Duration(QuotaSessionWindowSeconds) * time.Second)) {
		t.Fatalf("window_start_at = %v", acc.WindowStartAt)
	}
	t1 := time.Date(2026, 12, 21, 10, 5, 0, 0, time.UTC)
	t2 := t1.Add(10 * time.Minute)
	t3 := t1.Add(20 * time.Minute)
	if err := acc.Add(QuotaWindowSample{Utilization: 25, CapturedAt: t2}); err != nil {
		t.Fatalf("Add t2: %v", err)
	}
	if err := acc.Add(QuotaWindowSample{Utilization: 60, CapturedAt: t1, RateLimited: true}); err != nil {
		t.Fatalf("Add t1: %v", err)
	}
	if err := acc.Add(QuotaWindowSample{Utilization: 40, CapturedAt: t3, RateLimited: true}); err != nil {
		t.Fatalf("Add t3: %v", err)
	}
	if acc.PeakUtilization != 60 {
		t.Fatalf("peak = %d, want 60", acc.PeakUtilization)
	}
	if acc.LastUtilization != 40 || !acc.LastSeenAt.Equal(t3) {
		t.Fatalf("last = %d at %v", acc.LastUtilization, acc.LastSeenAt)
	}
	if !acc.FirstSeenAt.Equal(t1) {
		t.Fatalf("first = %v", acc.FirstSeenAt)
	}
	if acc.RateLimitedAt == nil || !acc.RateLimitedAt.Equal(t1) {
		t.Fatalf("rate limited at = %v, want earliest %v", acc.RateLimitedAt, t1)
	}
}

func TestQuotaContaminationAndBudget(t *testing.T) {
	if !IsQuotaWindowContaminated(3, 0.49) {
		t.Fatal("expected contaminated window")
	}
	if IsQuotaWindowContaminated(2, 0) || IsQuotaWindowContaminated(10, 0.5) {
		t.Fatal("unexpected contamination")
	}
	resetsAt := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	capturedAt := resetsAt.Add(-time.Hour)
	now := resetsAt.Add(time.Second)
	if !HasQuotaWindowRolledOver(&resetsAt, capturedAt, 3600, now) {
		t.Fatal("past reset should be rolled over")
	}
	if HasQuotaWindowRolledOver(nil, capturedAt, 3600, capturedAt.Add(time.Hour)) {
		t.Fatal("equal window age must not roll over")
	}
	if !HasQuotaWindowRolledOver(nil, capturedAt, 3600, capturedAt.Add(time.Hour+time.Second)) {
		t.Fatal("older-than-window reading should roll over")
	}
	if got := CurrentQuotaUtilization(150, false); got != 100 {
		t.Fatalf("clamped utilization = %d", got)
	}
	if got := CurrentQuotaUtilization(80, true); got != 0 {
		t.Fatalf("rolled-over utilization = %d", got)
	}
	budget, err := CalculateQuotaBudget(500, 125)
	if err != nil {
		t.Fatalf("CalculateQuotaBudget: %v", err)
	}
	if budget.RemainingUSD != 375 || budget.UtilizationPercent != 25 || budget.Exhausted {
		t.Fatalf("budget = %#v", budget)
	}
	exhausted, err := CalculateQuotaBudget(10, 12)
	if err != nil {
		t.Fatalf("CalculateQuotaBudget exhausted: %v", err)
	}
	if exhausted.RemainingUSD != 0 || exhausted.UtilizationPercent != 100 || !exhausted.Exhausted {
		t.Fatalf("exhausted budget = %#v", exhausted)
	}
	if _, err := CalculateQuotaBudget(math.NaN(), 0); err == nil {
		t.Fatal("NaN capacity accepted")
	}
}
