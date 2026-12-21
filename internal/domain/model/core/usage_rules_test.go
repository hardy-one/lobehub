package core

import (
	"testing"
	"time"
)

func TestParseUsageTimeAndRange(t *testing.T) {
	if parsed, ok := ParseUsageTime("2026-05-01"); !ok || !parsed.Equal(time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("date parse = (%v, %v)", parsed, ok)
	}
	if parsed, ok := ParseUsageTime("2026-05-01T10:00:00Z"); !ok || parsed.Hour() != 10 {
		t.Fatalf("rfc3339 parse = (%v, %v)", parsed, ok)
	}
	if _, ok := ParseUsageTime("not-a-date"); ok {
		t.Fatal("invalid date must not parse")
	}
	if !IsDateOnly("2026-05-01") || IsDateOnly("2026-05-01T00:00:00Z") {
		t.Fatal("IsDateOnly misclassified")
	}

	rangeValue := BuildUsageRange("2026-05-01", "2026-05-31")
	if rangeValue.Start == nil || !rangeValue.Start.Equal(time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("start = %v", rangeValue.Start)
	}
	if rangeValue.End == nil || !rangeValue.End.Equal(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("date-only end should advance one day: %v", rangeValue.End)
	}

	precise := BuildUsageRange("2026-05-01", "2026-05-31T12:00:00Z")
	if precise.End == nil || !precise.End.Equal(time.Date(2026, 5, 31, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("precise end = %v", precise.End)
	}

	empty := BuildUsageRange("bad", "also-bad")
	if empty.Start != nil || empty.End != nil {
		t.Fatalf("invalid range must have no bounds: %+v", empty)
	}
}

func TestMonthRange(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	start, end := MonthRange("2026-02", now)
	if !start.Equal(time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("start = %v", start)
	}
	if !end.Equal(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("end = %v", end)
	}
	fallbackStart, _ := MonthRange("garbage", now)
	if !fallbackStart.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("fallback start = %v", fallbackStart)
	}
}

func TestGroupUsageByDay(t *testing.T) {
	tokens := int64(100)
	records := []UsageRecord{
		{
			ID:          "r2",
			Spend:       0.5,
			TotalTokens: &tokens,
			CreatedAt:   time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC),
		},
		{
			ID:          "r1",
			Spend:       0.25,
			TotalTokens: &tokens,
			CreatedAt:   time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC),
		},
	}

	unpadded := GroupUsageByDay(records, time.Time{}, time.Time{}, false)
	if len(unpadded) != 2 {
		t.Fatalf("unpadded buckets = %d, want 2", len(unpadded))
	}
	if unpadded[0].Day != "2026-05-02" || unpadded[1].Day != "2026-05-01" {
		t.Fatalf("unpadded order = %q, %q", unpadded[0].Day, unpadded[1].Day)
	}
	if unpadded[0].TotalRequests != 1 || unpadded[0].TotalSpend != 0.5 || unpadded[0].TotalTokens != 100 {
		t.Fatalf("bucket totals = %+v", unpadded[0])
	}
	if unpadded[0].Date != time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC).UnixMilli() {
		t.Fatalf("bucket date = %d", unpadded[0].Date)
	}

	padded := GroupUsageByDay(
		records,
		time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC),
		true,
	)
	if len(padded) != 3 {
		t.Fatalf("padded buckets = %d, want 3", len(padded))
	}
	wantDays := []string{"2026-05-01", "2026-05-02", "2026-05-03"}
	for index, want := range wantDays {
		if padded[index].Day != want {
			t.Fatalf("padded[%d].Day = %q, want %q", index, padded[index].Day, want)
		}
	}
	if padded[2].TotalRequests != 0 || len(padded[2].Records) != 0 {
		t.Fatalf("empty padded bucket = %+v", padded[2])
	}
}
