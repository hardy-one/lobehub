package api

import (
	"google.golang.org/protobuf/types/known/timestamppb"

	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/core"
)

func copyFloat64(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func copyInt64(value *int64) *int64 {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func mapUsageRecord(record core.UsageRecord) *modelv1.UsageRecordItem {
	return &modelv1.UsageRecordItem{
		Id:                record.ID,
		UserId:            record.UserID,
		Provider:          copyString(record.Provider),
		Model:             copyString(record.Model),
		Type:              record.Type,
		Spend:             record.Spend,
		Credits:           copyFloat64(record.Credits),
		TotalInputTokens:  copyInt64(record.TotalInputTokens),
		TotalOutputTokens: copyInt64(record.TotalOutputTokens),
		TotalTokens:       copyInt64(record.TotalTokens),
		Tps:               copyFloat64(record.TPS),
		Ttft:              copyFloat64(record.TTFT),
		CreatedAt:         timestamppb.New(record.CreatedAt),
		UpdatedAt:         timestamppb.New(record.UpdatedAt),
	}
}

func mapUsageLog(log core.UsageLog) *modelv1.UsageLog {
	records := make([]*modelv1.UsageRecordItem, 0, len(log.Records))
	for _, record := range log.Records {
		records = append(records, mapUsageRecord(record))
	}
	return &modelv1.UsageLog{
		Date:          log.Date,
		Day:           log.Day,
		Records:       records,
		TotalRequests: log.TotalRequests,
		TotalSpend:    log.TotalSpend,
		TotalTokens:   log.TotalTokens,
	}
}
