package app

import (
	"context"
	"database/sql"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/core"
	"github.com/hardy-one/lobehub-native/internal/domain/model/store"
)

// UsageOption customizes UsageService.
type UsageOption func(*UsageService)

// WithUsageClock injects a deterministic clock (used for the default month).
func WithUsageClock(now func() time.Time) UsageOption {
	return func(s *UsageService) {
		if now != nil {
			s.now = now
		}
	}
}

// UsageService implements the baseline usageRouter record queries derived from
// assistant messages.
type UsageService struct {
	db  *sql.DB
	now func() time.Time
}

// NewUsageService builds the usage service over db.
func NewUsageService(db *sql.DB, opts ...UsageOption) *UsageService {
	service := &UsageService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(service)
		}
	}
	return service
}

func (s *UsageService) store(actor Actor) *store.UsageStore {
	return store.NewUsageStore(s.db, actor.Scope(), store.WithClock(s.now))
}

// FindUsageRecordsByDateRange returns assistant usage records in the range,
// newest first.
func (s *UsageService) FindUsageRecordsByDateRange(
	ctx context.Context,
	actor Actor,
	startAt, endAt, agentID string,
) ([]core.UsageRecord, error) {
	records, err := s.store(actor).ListRecords(ctx, core.BuildUsageRange(startAt, endAt), agentID)
	if err != nil {
		return nil, mapStoreError("find usage records by date range", err)
	}
	return records, nil
}

// FindByMonth returns assistant usage records for one month (baseline
// usage.findByMonth).
func (s *UsageService) FindByMonth(
	ctx context.Context,
	actor Actor,
	month, agentID string,
) ([]core.UsageRecord, error) {
	start, end := core.MonthRange(month, s.now())
	records, err := s.store(actor).ListRecords(ctx, core.UsageRange{Start: &start, End: &end}, agentID)
	if err != nil {
		return nil, mapStoreError("find usage records by month", err)
	}
	return records, nil
}

// FindAndGroupByDateRange returns usage records grouped by day without
// padding (baseline usage.findAndGroupByDateRange).
func (s *UsageService) FindAndGroupByDateRange(
	ctx context.Context,
	actor Actor,
	startAt, endAt, agentID string,
) ([]core.UsageLog, error) {
	records, err := s.FindUsageRecordsByDateRange(ctx, actor, startAt, endAt, agentID)
	if err != nil {
		return nil, err
	}
	return core.GroupUsageByDay(records, time.Time{}, time.Time{}, false), nil
}

// FindAndGroupByDay returns usage records grouped by day, padded to every day
// of the month (baseline usage.findAndGroupByDay).
func (s *UsageService) FindAndGroupByDay(
	ctx context.Context,
	actor Actor,
	month, agentID string,
) ([]core.UsageLog, error) {
	start, end := core.MonthRange(month, s.now())
	records, err := s.store(actor).ListRecords(ctx, core.UsageRange{Start: &start, End: &end}, agentID)
	if err != nil {
		return nil, mapStoreError("find and group usage by day", err)
	}
	return core.GroupUsageByDay(records, start, end, true), nil
}
