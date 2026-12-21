package core

import (
	"math"
	"strings"
	"time"
)

// Quota window defaults and contamination thresholds mirror
// packages/heterogeneous-agents/src/quota/types.ts and windows.ts.
const (
	QuotaSessionWindowSeconds        = 5 * 60 * 60
	QuotaWeeklyWindowSeconds         = 7 * 24 * 60 * 60
	QuotaContaminationMinUtilization = 3
	QuotaContaminationMaxCostUSD     = 0.5
)

// CanonicalizeQuotaResetAt rounds a provider reset boundary to the nearest
// minute, mirroring canonicalizeWindowResetAt: sub-second jitter must not
// split one real reset window into two natural keys.
func CanonicalizeQuotaResetAt(value time.Time) time.Time {
	if value.IsZero() {
		return time.Time{}
	}
	millis := value.UnixMilli()
	rounded := int64(math.Round(float64(millis)/60000.0)) * 60000
	return time.UnixMilli(rounded).UTC()
}

// QuotaWindowSecondsForLimitType mirrors windowSecondsForKind: weekly limits
// use a seven-day window and every other kind uses the five-hour session
// window.
func QuotaWindowSecondsForLimitType(limitType string) int {
	if strings.HasPrefix(strings.TrimSpace(limitType), "weekly") {
		return QuotaWeeklyWindowSeconds
	}
	return QuotaSessionWindowSeconds
}

// ValidateQuotaLimitType rejects a blank limit kind.
func ValidateQuotaLimitType(value string) error {
	if strings.TrimSpace(value) == "" {
		return validationErr("limitType", "is required")
	}
	return nil
}

// ValidateQuotaUtilization validates the 0..100 integer percent column.
func ValidateQuotaUtilization(field string, value int) error {
	if value < 0 || value > 100 {
		return validationErr(field, "must be between 0 and 100")
	}
	return nil
}

// ValidateQuotaWindow validates the time-window invariant: the window start
// must be exactly resets_at minus window_seconds, and the utilization bounds
// must fit the frozen integer percent columns.
func ValidateQuotaWindow(
	limitType string,
	windowStartAt, resetsAt time.Time,
	windowSeconds int,
	peakUtilization int,
	lastUtilization *int,
) error {
	if err := ValidateQuotaLimitType(limitType); err != nil {
		return err
	}
	if windowSeconds <= 0 {
		return validationErr("windowSeconds", "must be positive")
	}
	if windowStartAt.IsZero() {
		return validationErr("windowStartAt", "is required")
	}
	if resetsAt.IsZero() {
		return validationErr("resetsAt", "is required")
	}
	if !resetsAt.After(windowStartAt) {
		return validationErr("resetsAt", "must be after windowStartAt")
	}
	expectedStart := resetsAt.Add(-time.Duration(windowSeconds) * time.Second)
	if !windowStartAt.Equal(expectedStart) {
		return validationErr("windowStartAt", "must equal resetsAt minus windowSeconds")
	}
	if err := ValidateQuotaUtilization("peakUtilization", peakUtilization); err != nil {
		return err
	}
	if lastUtilization != nil {
		if err := ValidateQuotaUtilization("lastUtilization", *lastUtilization); err != nil {
			return err
		}
	}
	return nil
}

// ValidateQuotaSnapshot validates a utilization reading before persistence.
func ValidateQuotaSnapshot(
	limitType string,
	utilization int,
	capturedAt time.Time,
) error {
	if err := ValidateQuotaLimitType(limitType); err != nil {
		return err
	}
	if err := ValidateQuotaUtilization("utilization", utilization); err != nil {
		return err
	}
	if capturedAt.IsZero() {
		return validationErr("capturedAt", "is required")
	}
	return nil
}

// ValidateQuotaCalibration validates learned capacity bounds. Model pricing
// and provider calls are deliberately outside this boundary.
func ValidateQuotaCalibration(
	limitType string,
	capacityUSD float64,
	sampleCount int,
	capacityTokens *int64,
	confidence *float64,
	windowSeconds *int,
	modelMix map[string]float64,
) error {
	if err := ValidateQuotaLimitType(limitType); err != nil {
		return err
	}
	if math.IsNaN(capacityUSD) || math.IsInf(capacityUSD, 0) || capacityUSD < 0 {
		return validationErr("capacityUsd", "must be a non-negative finite number")
	}
	if sampleCount < 0 {
		return validationErr("sampleCount", "must not be negative")
	}
	if capacityTokens != nil && *capacityTokens < 0 {
		return validationErr("capacityTokensEquivalent", "must not be negative")
	}
	if confidence != nil {
		if math.IsNaN(*confidence) || math.IsInf(*confidence, 0) || *confidence < 0 || *confidence > 1 {
			return validationErr("confidence", "must be between 0 and 1")
		}
	}
	if windowSeconds != nil && *windowSeconds <= 0 {
		return validationErr("windowSeconds", "must be positive")
	}
	for key, share := range modelMix {
		if strings.TrimSpace(key) == "" {
			return validationErr("modelMix", "keys must not be blank")
		}
		if math.IsNaN(share) || math.IsInf(share, 0) || share < 0 {
			return validationErr("modelMix", "values must be non-negative finite numbers")
		}
	}
	return nil
}

// ValidateQuotaUsageLedger validates explicitly reported usage. No model
// pricing or balance debit is performed.
func ValidateQuotaUsageLedger(
	provider string,
	occurredAt time.Time,
	inputTokens, outputTokens, cacheReadTokens, cacheWriteTokens, reasoningTokens *int,
	costUSD *float64,
) error {
	if strings.TrimSpace(provider) == "" {
		return validationErr("provider", "is required")
	}
	if occurredAt.IsZero() {
		return validationErr("occurredAt", "is required")
	}
	for _, token := range []struct {
		field string
		value *int
	}{
		{"inputTokens", inputTokens},
		{"outputTokens", outputTokens},
		{"cacheReadTokens", cacheReadTokens},
		{"cacheWriteTokens", cacheWriteTokens},
		{"reasoningTokens", reasoningTokens},
	} {
		if token.value != nil && *token.value < 0 {
			return validationErr(token.field, "must not be negative")
		}
	}
	if costUSD != nil {
		if math.IsNaN(*costUSD) || math.IsInf(*costUSD, 0) || *costUSD < 0 {
			return validationErr("costUsd", "must be a non-negative finite number")
		}
	}
	return nil
}

// QuotaWindowSample is one sampled utilization observation folded into a
// projected window.
type QuotaWindowSample struct {
	Utilization int
	CapturedAt  time.Time
	RateLimited bool
}

// QuotaWindowAccumulator mirrors projectWindows: peak utilization is monotonic
// within a window, first/last seen follow sample order, and rate_limited_at
// keeps the earliest real 429 observation.
type QuotaWindowAccumulator struct {
	LimitType       string
	ScopeKey        string
	ResetsAt        time.Time
	WindowSeconds   int
	WindowStartAt   time.Time
	PeakUtilization int
	LastUtilization int
	FirstSeenAt     time.Time
	LastSeenAt      time.Time
	RateLimitedAt   *time.Time
}

// NewQuotaWindowAccumulator starts a projected window for the canonicalized
// reset boundary.
func NewQuotaWindowAccumulator(
	limitType, scopeKey string,
	resetsAt time.Time,
	windowSeconds int,
) (*QuotaWindowAccumulator, error) {
	if err := ValidateQuotaLimitType(limitType); err != nil {
		return nil, err
	}
	if resetsAt.IsZero() {
		return nil, validationErr("resetsAt", "is required")
	}
	if windowSeconds <= 0 {
		return nil, validationErr("windowSeconds", "must be positive")
	}
	canonicalResetsAt := CanonicalizeQuotaResetAt(resetsAt)
	return &QuotaWindowAccumulator{
		LimitType:     strings.TrimSpace(limitType),
		ScopeKey:      strings.TrimSpace(scopeKey),
		ResetsAt:      canonicalResetsAt,
		WindowSeconds: windowSeconds,
		WindowStartAt: canonicalResetsAt.Add(-time.Duration(windowSeconds) * time.Second),
	}, nil
}

// Add folds one observation into the window.
func (a *QuotaWindowAccumulator) Add(sample QuotaWindowSample) error {
	if a == nil {
		return validationErr("window", "is required")
	}
	if err := ValidateQuotaUtilization("utilization", sample.Utilization); err != nil {
		return err
	}
	if sample.CapturedAt.IsZero() {
		return validationErr("capturedAt", "is required")
	}
	if a.FirstSeenAt.IsZero() {
		a.FirstSeenAt = sample.CapturedAt
		a.LastSeenAt = sample.CapturedAt
		a.PeakUtilization = sample.Utilization
		a.LastUtilization = sample.Utilization
		if sample.RateLimited {
			rateLimitedAt := sample.CapturedAt
			a.RateLimitedAt = &rateLimitedAt
		}
		return nil
	}
	if sample.Utilization > a.PeakUtilization {
		a.PeakUtilization = sample.Utilization
	}
	if sample.CapturedAt.Before(a.FirstSeenAt) {
		a.FirstSeenAt = sample.CapturedAt
	}
	if !sample.CapturedAt.Before(a.LastSeenAt) {
		a.LastSeenAt = sample.CapturedAt
		a.LastUtilization = sample.Utilization
	}
	if sample.RateLimited && (a.RateLimitedAt == nil || sample.CapturedAt.Before(*a.RateLimitedAt)) {
		rateLimitedAt := sample.CapturedAt
		a.RateLimitedAt = &rateLimitedAt
	}
	return nil
}

// IsQuotaWindowContaminated mirrors isWindowContaminated: a utilization move
// with effectively no ledger spend came from an external consumer and must be
// excluded from calibration.
func IsQuotaWindowContaminated(peakUtilization int, ledgerCostUSD float64) bool {
	return peakUtilization >= QuotaContaminationMinUtilization &&
		ledgerCostUSD < QuotaContaminationMaxCostUSD
}

// HasQuotaWindowRolledOver reports whether a reading's window has refilled by
// now. A missing reset boundary can only speak for one full window.
func HasQuotaWindowRolledOver(
	resetsAt *time.Time,
	capturedAt time.Time,
	windowSeconds int,
	now time.Time,
) bool {
	if resetsAt != nil {
		return !resetsAt.After(now)
	}
	if windowSeconds <= 0 {
		windowSeconds = QuotaWindowSecondsForLimitType("")
	}
	return now.Sub(capturedAt) > time.Duration(windowSeconds)*time.Second
}

// CurrentQuotaUtilization returns the live utilization for a reading: a
// rolled-over window reads as refilled (0) rather than replaying the spent
// value.
func CurrentQuotaUtilization(utilization int, rolledOver bool) int {
	if rolledOver {
		return 0
	}
	if utilization < 0 {
		return 0
	}
	if utilization > 100 {
		return 100
	}
	return utilization
}

// QuotaBudget is a pure boundary calculation over a capacity and an observed
// ledger cost. It never calls a model or debits an account.
type QuotaBudget struct {
	CapacityUSD        float64
	ObservedCostUSD    float64
	RemainingUSD       float64
	UtilizationPercent int
	Exhausted          bool
}

// CalculateQuotaBudget computes the remaining fraction of a learned capacity
// from observed ledger spend.
func CalculateQuotaBudget(capacityUSD, observedCostUSD float64) (QuotaBudget, error) {
	if math.IsNaN(capacityUSD) || math.IsInf(capacityUSD, 0) || capacityUSD < 0 {
		return QuotaBudget{}, validationErr("capacityUsd", "must be a non-negative finite number")
	}
	if math.IsNaN(observedCostUSD) || math.IsInf(observedCostUSD, 0) || observedCostUSD < 0 {
		return QuotaBudget{}, validationErr("observedCostUsd", "must be a non-negative finite number")
	}
	budget := QuotaBudget{
		CapacityUSD:     capacityUSD,
		ObservedCostUSD: observedCostUSD,
	}
	if capacityUSD == 0 {
		if observedCostUSD > 0 {
			budget.UtilizationPercent = 100
			budget.Exhausted = true
		}
		return budget, nil
	}
	utilization := int(math.Round(observedCostUSD / capacityUSD * 100))
	budget.UtilizationPercent = CurrentQuotaUtilization(utilization, false)
	budget.RemainingUSD = math.Max(capacityUSD-observedCostUSD, 0)
	budget.Exhausted = observedCostUSD >= capacityUSD
	return budget, nil
}
