package core

import (
	"strings"
	"time"
)

// UsageRecord mirrors one UsageRecordItem derived from an assistant message.
type UsageRecord struct {
	ID                string
	UserID            string
	Provider          *string
	Model             *string
	Type              string
	Spend             float64
	Credits           *float64
	TotalInputTokens  *int64
	TotalOutputTokens *int64
	TotalTokens       *int64
	TPS               *float64
	TTFT              *float64
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// UsageLog mirrors one baseline UsageLog day bucket.
type UsageLog struct {
	Date          int64
	Day           string
	Records       []UsageRecord
	TotalRequests int32
	TotalSpend    float64
	TotalTokens   int64
}

// UsageRange is the inclusive [Start, End] range used by the usage queries.
// A nil bound means the baseline `genRangeWhere` skipped that side.
type UsageRange struct {
	Start *time.Time
	End   *time.Time
}

const usageDateLayout = "2006-01-02"

// IsDateOnly reports whether value is a YYYY-MM-DD date.
func IsDateOnly(value string) bool {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) != 10 {
		return false
	}
	_, err := time.Parse(usageDateLayout, trimmed)
	return err == nil
}

// ParseUsageTime parses the date forms accepted by the baseline `dayjs(date)`
// call: RFC3339 timestamps and YYYY-MM-DD / "YYYY-MM-DD HH:MM:SS" forms
// (interpreted as UTC).
func ParseUsageTime(value string) (time.Time, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		usageDateLayout,
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, trimmed); err == nil {
			return parsed.UTC(), true
		}
	}
	return time.Time{}, false
}

// BuildUsageRange mirrors genRangeWhere: invalid dates are ignored; a date-only
// end means "through the end of that day" and is pushed one day forward.
func BuildUsageRange(startAt, endAt string) UsageRange {
	var out UsageRange
	if parsed, ok := ParseUsageTime(startAt); ok {
		out.Start = &parsed
	}
	if parsed, ok := ParseUsageTime(endAt); ok {
		if IsDateOnly(endAt) {
			parsed = parsed.AddDate(0, 0, 1)
		}
		out.End = &parsed
	}
	return out
}

// MonthRange mirrors the month parsing in usage.findByMonth / findAndGroupByDay:
// a valid YYYY-MM yields that month; otherwise the current month is used. The
// returned end is the first instant of the following month (inclusive bound,
// matching the baseline date-only +1 day `lte`).
func MonthRange(month string, now time.Time) (time.Time, time.Time) {
	now = now.UTC()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	trimmed := strings.TrimSpace(month)
	if len(trimmed) == 7 {
		if parsed, err := time.Parse("2006-01", trimmed); err == nil {
			start = time.Date(parsed.Year(), parsed.Month(), 1, 0, 0, 0, 0, time.UTC)
		}
	}
	return start, start.AddDate(0, 1, 0)
}

// FormatUsageDay mirrors formatDate: YYYY-MM-DD (UTC).
func FormatUsageDay(value time.Time) string {
	return value.UTC().Format(usageDateLayout)
}

// GroupUsageByDay mirrors UsageRecordService.groupByDay.
//
// Without padding, buckets keep the order their first record appeared in
// (the query returns records newest-first). With padding, every day in
// [start, end) is emitted ascending, with empty buckets for days without
// usage.
func GroupUsageByDay(records []UsageRecord, start, end time.Time, pad bool) []UsageLog {
	type bucket struct {
		first   time.Time
		records []UsageRecord
	}
	order := make([]string, 0)
	buckets := make(map[string]*bucket)
	for _, record := range records {
		day := FormatUsageDay(record.CreatedAt)
		existing, ok := buckets[day]
		if !ok {
			existing = &bucket{first: record.CreatedAt}
			buckets[day] = existing
			order = append(order, day)
		}
		existing.records = append(existing.records, record)
	}

	build := func(day string, first time.Time, dayRecords []UsageRecord) UsageLog {
		log := UsageLog{
			Day:     day,
			Records: dayRecords,
		}
		date := first
		if parsed, err := time.Parse(usageDateLayout, day); err == nil {
			date = parsed.UTC()
		}
		log.Date = date.UnixMilli()
		for _, record := range dayRecords {
			log.TotalRequests++
			log.TotalSpend += record.Spend
			if record.TotalTokens != nil {
				log.TotalTokens += *record.TotalTokens
			}
		}
		return log
	}

	if !pad {
		out := make([]UsageLog, 0, len(order))
		for _, day := range order {
			bucket := buckets[day]
			out = append(out, build(day, bucket.first, bucket.records))
		}
		return out
	}

	start = start.UTC()
	end = end.UTC()
	out := make([]UsageLog, 0)
	for day := start; day.Before(end); day = day.AddDate(0, 0, 1) {
		key := FormatUsageDay(day)
		if bucket, ok := buckets[key]; ok {
			out = append(out, build(key, bucket.first, bucket.records))
			continue
		}
		out = append(out, UsageLog{
			Date:    day.UnixMilli(),
			Day:     key,
			Records: []UsageRecord{},
		})
	}
	return out
}
