package wiring

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// MemoryAdapterOption customizes MemoryAdapter.
type MemoryAdapterOption func(*MemoryAdapter)

// WithMemoryClock overrides the clock used by the scoped user-memory store.
func WithMemoryClock(now func() time.Time) MemoryAdapterOption {
	return func(a *MemoryAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// MemoryAdapter implements tools.MemoryPort over UserMemoryStore.
type MemoryAdapter struct {
	db  *sql.DB
	now func() time.Time
}

var _ tools.MemoryPort = (*MemoryAdapter)(nil)

// NewMemoryAdapter builds the real user-memory tool port over db.
func NewMemoryAdapter(db *sql.DB, opts ...MemoryAdapterOption) *MemoryAdapter {
	adapter := &MemoryAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *MemoryAdapter) ready() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("%w: memory database is not configured", tools.ErrUnavailable)
	}
	return nil
}

func (a *MemoryAdapter) storeFor(scope tools.Scope) (*store.UserMemoryStore, error) {
	if strings.TrimSpace(scope.UserID) == "" {
		return nil, tools.ErrPermissionDenied
	}
	return store.NewUserMemoryStore(a.db, store.UserMemoryStoreOptions{
		UserID: strings.TrimSpace(scope.UserID),
		Clock:  a.now,
	}), nil
}

func memoryStringPtr(value string) *string {
	if value == "" {
		return nil
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		valueCopy := value
		return &valueCopy
	}
	return &trimmed
}

func memoryStringPtrValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func memoryStringPtrJSON(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func memoryTimeJSON(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.UTC().Format(time.RFC3339)
}

func memoryArrayAny(values []string) []any {
	out := make([]any, len(values))
	for i, value := range values {
		out[i] = value
	}
	return out
}

func memoryBaseMap(memory *store.UserMemoryRecord) map[string]any {
	if memory == nil {
		return map[string]any{}
	}
	return map[string]any{
		"memoryId":       memory.ID,
		"userMemoryId":   memory.ID,
		"title":          memoryStringPtrJSON(memory.Title),
		"summary":        memoryStringPtrJSON(memory.Summary),
		"details":        memoryStringPtrJSON(memory.Details),
		"memoryCategory": memoryStringPtrJSON(memory.MemoryCategory),
		"memoryType":     memoryStringPtrJSON(memory.MemoryType),
		"memoryLayer":    memoryStringPtrJSON(memory.MemoryLayer),
		"status":         memoryStringPtrJSON(memory.Status),
		"state":          memoryStringPtrJSON(memory.State),
		"tags":           memory.Tags,
		"capturedAt":     memory.CapturedAt.UTC().Format(time.RFC3339),
		"createdAt":      memory.CreatedAt.UTC().Format(time.RFC3339),
		"updatedAt":      memory.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func memoryChildID(layer string, detail store.UserMemoryDetailRecord) string {
	switch layer {
	case core.UserMemoryLayerActivity:
		if detail.Activity != nil {
			return detail.Activity.ID
		}
	case core.UserMemoryLayerContext:
		if detail.Context != nil {
			return detail.Context.ID
		}
	case core.UserMemoryLayerIdentity:
		if detail.Identity != nil {
			return detail.Identity.ID
		}
	case core.UserMemoryLayerPreference:
		if detail.Preference != nil {
			return detail.Preference.ID
		}
	}
	return ""
}

func memoryDetailMap(layer string, detail store.UserMemoryDetailRecord) map[string]any {
	out := memoryBaseMap(detail.Memory)
	out["id"] = memoryChildID(layer, detail)
	switch layer {
	case core.UserMemoryLayerActivity:
		if detail.Activity != nil {
			item := detail.Activity
			out["narrative"] = memoryStringPtrJSON(item.Narrative)
			out["type"] = item.Type
			out["activityStatus"] = item.Status
			out["timezone"] = memoryStringPtrJSON(item.Timezone)
			out["startsAt"] = memoryTimeJSON(item.StartsAt)
			out["endsAt"] = memoryTimeJSON(item.EndsAt)
			out["notes"] = memoryStringPtrJSON(item.Notes)
			out["feedback"] = memoryStringPtrJSON(item.Feedback)
			out["activityTags"] = item.Tags
			out["metadata"] = item.Metadata
			out["associatedLocations"] = item.AssociatedLocations
			out["associatedObjects"] = item.AssociatedObjects
			out["associatedSubjects"] = item.AssociatedSubjects
		}
	case core.UserMemoryLayerContext:
		if detail.Context != nil {
			item := detail.Context
			out["description"] = memoryStringPtrJSON(item.Description)
			out["type"] = memoryStringPtrJSON(item.Type)
			out["currentStatus"] = memoryStringPtrJSON(item.CurrentStatus)
			out["scoreImpact"] = item.ScoreImpact
			out["scoreUrgency"] = item.ScoreUrgency
			out["contextTags"] = item.Tags
			out["metadata"] = item.Metadata
			out["associatedObjects"] = item.AssociatedObjects
			out["associatedSubjects"] = item.AssociatedSubjects
		}
	case core.UserMemoryLayerIdentity:
		if detail.Identity != nil {
			item := detail.Identity
			out["description"] = memoryStringPtrJSON(item.Description)
			out["role"] = memoryStringPtrJSON(item.Role)
			out["relationship"] = memoryStringPtrJSON(item.Relationship)
			out["type"] = memoryStringPtrJSON(item.Type)
			out["episodicDate"] = memoryTimeJSON(item.EpisodicDate)
			out["identityTags"] = item.Tags
			out["metadata"] = item.Metadata
		}
	case core.UserMemoryLayerPreference:
		if detail.Preference != nil {
			item := detail.Preference
			out["conclusionDirectives"] = memoryStringPtrJSON(item.ConclusionDirectives)
			out["type"] = memoryStringPtrJSON(item.Type)
			out["suggestions"] = memoryStringPtrJSON(item.Suggestions)
			out["scorePriority"] = item.ScorePriority
			out["preferenceTags"] = item.Tags
			out["metadata"] = item.Metadata
		}
	}
	return out
}

func normalizeMemoryLayers(values []string) ([]string, error) {
	if len(values) == 0 {
		return []string{
			core.UserMemoryLayerActivity,
			core.UserMemoryLayerContext,
			core.UserMemoryLayerIdentity,
			core.UserMemoryLayerPreference,
		}, nil
	}
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, raw := range values {
		layer, ok := core.NormalizeUserMemoryLayer(raw)
		if !ok || layer == "" {
			return nil, tools.ErrInvalidInput
		}
		if layer == core.UserMemoryLayerExperience {
			continue
		}
		if _, ok := seen[layer]; ok {
			continue
		}
		seen[layer] = struct{}{}
		out = append(out, layer)
	}
	return out, nil
}

func memoryTopK(layer string, limits map[string]int) (int, bool, error) {
	if len(limits) == 0 {
		return 20, true, nil
	}
	key := map[string]string{
		core.UserMemoryLayerActivity:   "activities",
		core.UserMemoryLayerContext:    "contexts",
		core.UserMemoryLayerIdentity:   "identities",
		core.UserMemoryLayerPreference: "preferences",
	}[layer]
	limit, ok := limits[key]
	if !ok {
		return 20, true, nil
	}
	if limit < 0 || limit > 100 {
		return 0, false, tools.ErrInvalidInput
	}
	return limit, limit > 0, nil
}

func memoryUnionStrings(groups ...[]string) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, group := range groups {
		for _, raw := range group {
			value := strings.TrimSpace(raw)
			if value == "" {
				continue
			}
			if _, ok := seen[value]; ok {
				continue
			}
			seen[value] = struct{}{}
			out = append(out, value)
		}
	}
	return out
}

type memoryTimeWindow struct {
	start *time.Time
	end   *time.Time
	field string
}

func parseMemoryAnyTime(value any) (*time.Time, error) {
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case time.Time:
		valueCopy := typed
		return &valueCopy, nil
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return nil, nil
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
			if parsed, err := time.Parse(layout, trimmed); err == nil {
				return &parsed, nil
			}
		}
		return nil, tools.ErrInvalidInput
	default:
		return nil, tools.ErrInvalidInput
	}
}

func memoryTimeWindowFromParams(
	timeRange map[string]any,
	timeIntent map[string]any,
) (memoryTimeWindow, error) {
	var window memoryTimeWindow
	if timeRange != nil {
		start, err := parseMemoryAnyTime(timeRange["start"])
		if err != nil {
			return window, err
		}
		end, err := parseMemoryAnyTime(timeRange["end"])
		if err != nil {
			return window, err
		}
		window.start = start
		window.end = end
		if field, ok := timeRange["field"].(string); ok {
			window.field = strings.TrimSpace(field)
		}
	}
	if timeIntent != nil && window.start == nil && window.end == nil {
		if selector, ok := timeIntent["selector"].(string); ok {
			start, end, handled, err := memoryIntentWindow(selector, timeIntent, time.Now().UTC())
			if err != nil {
				return window, err
			}
			if handled {
				window.start = start
				window.end = end
			}
		}
	}
	return window, nil
}

func memoryIntentWindow(
	selector string,
	params map[string]any,
	now time.Time,
) (*time.Time, *time.Time, bool, error) {
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	nextDay := startOfDay.AddDate(0, 0, 1)
	switch selector {
	case "today":
		return &startOfDay, &nextDay, true, nil
	case "yesterday":
		start := startOfDay.AddDate(0, 0, -1)
		return &start, &startOfDay, true, nil
	case "currentWeek":
		offset := (int(now.Weekday()) + 6) % 7
		start := startOfDay.AddDate(0, 0, -offset)
		end := start.AddDate(0, 0, 7)
		return &start, &end, true, nil
	case "lastWeek":
		offset := (int(now.Weekday()) + 6) % 7
		start := startOfDay.AddDate(0, 0, -offset-7)
		end := start.AddDate(0, 0, 7)
		return &start, &end, true, nil
	case "currentMonth":
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		end := start.AddDate(0, 1, 0)
		return &start, &end, true, nil
	case "lastMonth":
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0)
		end := start.AddDate(0, 1, 0)
		return &start, &end, true, nil
	case "currentYear":
		start := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
		end := start.AddDate(1, 0, 0)
		return &start, &end, true, nil
	case "lastYear":
		start := time.Date(now.Year()-1, 1, 1, 0, 0, 0, 0, time.UTC)
		end := start.AddDate(1, 0, 0)
		return &start, &end, true, nil
	case "year":
		year, ok := memoryIntValue(params["year"])
		if !ok {
			return nil, nil, false, tools.ErrInvalidInput
		}
		start := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
		end := start.AddDate(1, 0, 0)
		return &start, &end, true, nil
	case "day":
		date, err := parseMemoryAnyTime(params["date"])
		if err != nil || date == nil {
			return nil, nil, false, tools.ErrInvalidInput
		}
		start := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
		end := start.AddDate(0, 0, 1)
		return &start, &end, true, nil
	case "month":
		year, okYear := memoryIntValue(params["year"])
		month, okMonth := memoryIntValue(params["month"])
		if !okYear || !okMonth || month < 1 || month > 12 {
			return nil, nil, false, tools.ErrInvalidInput
		}
		start := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
		end := start.AddDate(0, 1, 0)
		return &start, &end, true, nil
	case "range":
		start, err := parseMemoryAnyTime(params["start"])
		if err != nil {
			return nil, nil, false, err
		}
		end, err := parseMemoryAnyTime(params["end"])
		if err != nil {
			return nil, nil, false, err
		}
		return start, end, true, nil
	default:
		return nil, nil, false, nil
	}
}

func memoryIntValue(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int32:
		return int(typed), true
	case int64:
		return int(typed), true
	case float64:
		if math.Trunc(typed) != typed {
			return 0, false
		}
		return int(typed), true
	default:
		return 0, false
	}
}

func memoryDetailTime(layer, field string, detail store.UserMemoryDetailRecord) time.Time {
	if field != "" {
		switch layer {
		case core.UserMemoryLayerActivity:
			if detail.Activity != nil {
				switch field {
				case "capturedAt":
					return detail.Activity.CapturedAt
				case "createdAt":
					return detail.Activity.CreatedAt
				case "updatedAt":
					return detail.Activity.UpdatedAt
				case "startsAt":
					if detail.Activity.StartsAt != nil {
						return *detail.Activity.StartsAt
					}
				case "endsAt":
					if detail.Activity.EndsAt != nil {
						return *detail.Activity.EndsAt
					}
				}
			}
		case core.UserMemoryLayerContext:
			if detail.Context != nil {
				switch field {
				case "capturedAt":
					return detail.Context.CapturedAt
				case "createdAt":
					return detail.Context.CreatedAt
				case "updatedAt":
					return detail.Context.UpdatedAt
				}
			}
		case core.UserMemoryLayerIdentity:
			if detail.Identity != nil {
				switch field {
				case "capturedAt":
					return detail.Identity.CapturedAt
				case "createdAt":
					return detail.Identity.CreatedAt
				case "updatedAt":
					return detail.Identity.UpdatedAt
				case "episodicDate":
					if detail.Identity.EpisodicDate != nil {
						return *detail.Identity.EpisodicDate
					}
				}
			}
		case core.UserMemoryLayerPreference:
			if detail.Preference != nil {
				switch field {
				case "capturedAt":
					return detail.Preference.CapturedAt
				case "createdAt":
					return detail.Preference.CreatedAt
				case "updatedAt":
					return detail.Preference.UpdatedAt
				}
			}
		}
	}
	switch layer {
	case core.UserMemoryLayerActivity:
		if detail.Activity != nil {
			return detail.Activity.CapturedAt
		}
	case core.UserMemoryLayerContext:
		if detail.Context != nil {
			return detail.Context.CapturedAt
		}
	case core.UserMemoryLayerIdentity:
		if detail.Identity != nil {
			return detail.Identity.CapturedAt
		}
	case core.UserMemoryLayerPreference:
		if detail.Preference != nil {
			return detail.Preference.CapturedAt
		}
	}
	return time.Time{}
}

func memoryMatchesWindow(
	layer string,
	detail store.UserMemoryDetailRecord,
	window memoryTimeWindow,
) bool {
	if window.start == nil && window.end == nil {
		return true
	}
	value := memoryDetailTime(layer, window.field, detail)
	if value.IsZero() {
		return false
	}
	if window.start != nil && value.Before(*window.start) {
		return false
	}
	if window.end != nil && !value.Before(*window.end) {
		return false
	}
	return true
}

// SearchUserMemory performs a scoped lexical/filter search over user memory
// layers. Semantic ranking is left to an injected domain/vector extension;
// the store's filters and scope rules are enforced here.
func (a *MemoryAdapter) SearchUserMemory(
	ctx context.Context,
	scope tools.Scope,
	params tools.MemorySearchParams,
) (tools.MemorySearchResult, error) {
	if err := a.ready(); err != nil {
		return tools.MemorySearchResult{}, err
	}
	memoryStore, err := a.storeFor(scope)
	if err != nil {
		return tools.MemorySearchResult{}, err
	}
	layers, err := normalizeMemoryLayers(params.Layers)
	if err != nil {
		return tools.MemorySearchResult{}, err
	}
	window, err := memoryTimeWindowFromParams(params.TimeRange, params.TimeIntent)
	if err != nil {
		return tools.MemorySearchResult{}, err
	}
	queries := normalizeMemoryQueries(params.Queries)
	tags := memoryUnionStrings(params.Tags, params.Labels)
	result := tools.MemorySearchResult{
		Activities:  []map[string]any{},
		Contexts:    []map[string]any{},
		Identities:  []map[string]any{},
		Preferences: []map[string]any{},
	}
	metaLayers := map[string]any{}

	for _, layer := range layers {
		limit, enabled, limitErr := memoryTopK(layer, params.TopK)
		if limitErr != nil {
			return tools.MemorySearchResult{}, limitErr
		}
		items := make([]map[string]any, 0)
		seen := make(map[string]struct{})
		var totalReturned int
		if enabled {
			for _, queryText := range queries {
				page, queryErr := memoryStore.QueryMemories(ctx, store.UserMemoryQuery{
					Layer:         layer,
					Categories:    memoryUnionStrings(params.Categories),
					Types:         memoryUnionStrings(params.Types),
					Statuses:      memoryUnionStrings(params.Status),
					Tags:          tags,
					Query:         queryText,
					Relationships: memoryUnionStrings(params.Relationships),
					Page:          1,
					PageSize:      limit,
				})
				if queryErr != nil {
					return tools.MemorySearchResult{}, mapKnowledgeToolError(queryErr)
				}
				totalReturned += len(page.Items)
				for _, detail := range page.Items {
					id := memoryChildID(layer, detail)
					if id == "" {
						continue
					}
					if _, exists := seen[id]; exists {
						continue
					}
					if !memoryMatchesWindow(layer, detail, window) {
						continue
					}
					seen[id] = struct{}{}
					items = append(items, memoryDetailMap(layer, detail))
					if len(items) >= limit {
						break
					}
				}
				if len(items) >= limit {
					break
				}
			}
		}
		switch layer {
		case core.UserMemoryLayerActivity:
			result.Activities = items
			metaLayers["activities"] = map[string]any{
				"hasMore":  len(items) >= limit && totalReturned > len(items),
				"returned": len(items),
				"total":    totalReturned,
			}
		case core.UserMemoryLayerContext:
			result.Contexts = items
			metaLayers["contexts"] = map[string]any{
				"hasMore":  len(items) >= limit && totalReturned > len(items),
				"returned": len(items),
				"total":    totalReturned,
			}
		case core.UserMemoryLayerIdentity:
			result.Identities = items
			metaLayers["identities"] = map[string]any{
				"hasMore":  len(items) >= limit && totalReturned > len(items),
				"returned": len(items),
				"total":    totalReturned,
			}
		case core.UserMemoryLayerPreference:
			result.Preferences = items
			metaLayers["preferences"] = map[string]any{
				"hasMore":  len(items) >= limit && totalReturned > len(items),
				"returned": len(items),
				"total":    totalReturned,
			}
		}
	}
	result.Meta = map[string]any{
		"appliedQueries": queries,
		"layers":         metaLayers,
	}
	return result, nil
}

func normalizeMemoryQueries(values []string) []string {
	out := make([]string, 0, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		out = append(out, value)
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

type taxonomyBucket struct {
	count  int
	layers map[string]struct{}
}

type taxonomyAccumulator struct {
	buckets map[string]map[string]*taxonomyBucket
}

func newTaxonomyAccumulator() *taxonomyAccumulator {
	return &taxonomyAccumulator{buckets: map[string]map[string]*taxonomyBucket{
		"categories":    {},
		"labels":        {},
		"relationships": {},
		"roles":         {},
		"statuses":      {},
		"tags":          {},
		"types":         {},
	}}
}

func (t *taxonomyAccumulator) add(field, value, layer string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	bucket := t.buckets[field][value]
	if bucket == nil {
		bucket = &taxonomyBucket{layers: map[string]struct{}{}}
		t.buckets[field][value] = bucket
	}
	bucket.count++
	if layer != "" {
		bucket.layers[layer] = struct{}{}
	}
}

func (t *taxonomyAccumulator) addAll(field string, values []string, layer string) {
	for _, value := range values {
		t.add(field, value, layer)
	}
}

func (t *taxonomyAccumulator) options(field string, limit int) ([]tools.MemoryTaxonomyOption, bool) {
	values := make([]tools.MemoryTaxonomyOption, 0, len(t.buckets[field]))
	for value, bucket := range t.buckets[field] {
		layers := make([]string, 0, len(bucket.layers))
		for layer := range bucket.layers {
			layers = append(layers, layer)
		}
		sort.Strings(layers)
		values = append(values, tools.MemoryTaxonomyOption{
			Count:  bucket.count,
			Layers: layers,
			Value:  value,
		})
	}
	sort.Slice(values, func(i, j int) bool {
		if values[i].Count == values[j].Count {
			return values[i].Value < values[j].Value
		}
		return values[i].Count > values[j].Count
	})
	hasMore := len(values) > limit
	if len(values) > limit {
		values = values[:limit]
	}
	return values, hasMore
}

func memoryTaxonomyInclude(values []string) (map[string]bool, error) {
	allowed := []string{
		"categories", "labels", "relationships", "roles", "statuses", "tags", "types",
	}
	if len(values) == 0 {
		include := make(map[string]bool, len(allowed))
		for _, value := range allowed {
			include[value] = true
		}
		return include, nil
	}
	include := make(map[string]bool, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		valid := false
		for _, candidate := range allowed {
			if value == candidate {
				valid = true
				break
			}
		}
		if !valid {
			return nil, tools.ErrInvalidInput
		}
		include[value] = true
	}
	return include, nil
}

// QueryTaxonomyOptions aggregates current taxonomy values from visible memory
// rows through the scoped UserMemoryStore.
func (a *MemoryAdapter) QueryTaxonomyOptions(
	ctx context.Context,
	scope tools.Scope,
	params tools.MemoryTaxonomyParams,
) (tools.MemoryTaxonomyResult, error) {
	if err := a.ready(); err != nil {
		return tools.MemoryTaxonomyResult{}, err
	}
	memoryStore, err := a.storeFor(scope)
	if err != nil {
		return tools.MemoryTaxonomyResult{}, err
	}
	layers, err := normalizeMemoryLayers(params.Layers)
	if err != nil {
		return tools.MemoryTaxonomyResult{}, err
	}
	include, err := memoryTaxonomyInclude(params.Include)
	if err != nil {
		return tools.MemoryTaxonomyResult{}, err
	}
	limit := params.Limit
	if limit == 0 {
		limit = 20
	}
	if limit < 1 || limit > 100 {
		return tools.MemoryTaxonomyResult{}, tools.ErrInvalidInput
	}

	accumulator := newTaxonomyAccumulator()
	for _, layer := range layers {
		for page := 1; ; page++ {
			result, queryErr := memoryStore.QueryMemories(ctx, store.UserMemoryQuery{
				Layer:    layer,
				Query:    strings.TrimSpace(params.Query),
				Page:     page,
				PageSize: 100,
			})
			if queryErr != nil {
				return tools.MemoryTaxonomyResult{}, mapKnowledgeToolError(queryErr)
			}
			for _, detail := range result.Items {
				if detail.Memory != nil {
					accumulator.add("categories", memoryStringPtrValue(detail.Memory.MemoryCategory), layer)
					accumulator.addAll("tags", detail.Memory.Tags, layer)
					accumulator.add("types", memoryStringPtrValue(detail.Memory.MemoryType), layer)
					accumulator.add("statuses", memoryStringPtrValue(detail.Memory.Status), layer)
				}
				switch layer {
				case core.UserMemoryLayerActivity:
					if detail.Activity != nil {
						accumulator.addAll("labels", detail.Activity.Tags, layer)
						accumulator.add("types", detail.Activity.Type, layer)
						accumulator.add("statuses", detail.Activity.Status, layer)
					}
				case core.UserMemoryLayerContext:
					if detail.Context != nil {
						accumulator.addAll("labels", detail.Context.Tags, layer)
						accumulator.add("types", memoryStringPtrValue(detail.Context.Type), layer)
						accumulator.add("statuses", memoryStringPtrValue(detail.Context.CurrentStatus), layer)
					}
				case core.UserMemoryLayerIdentity:
					if detail.Identity != nil {
						accumulator.addAll("labels", detail.Identity.Tags, layer)
						accumulator.add("types", memoryStringPtrValue(detail.Identity.Type), layer)
						accumulator.add("relationships", memoryStringPtrValue(detail.Identity.Relationship), layer)
						accumulator.add("roles", memoryStringPtrValue(detail.Identity.Role), layer)
					}
				case core.UserMemoryLayerPreference:
					if detail.Preference != nil {
						accumulator.addAll("labels", detail.Preference.Tags, layer)
						accumulator.add("types", memoryStringPtrValue(detail.Preference.Type), layer)
					}
				}
			}
			if len(result.Items) == 0 || int64(page*100) >= result.Total {
				break
			}
		}
	}

	out := tools.MemoryTaxonomyResult{HasMore: map[string]bool{}}
	for field := range include {
		options, hasMore := accumulator.options(field, limit)
		out.HasMore[field] = hasMore
		switch field {
		case "categories":
			out.Categories = options
		case "labels":
			out.Labels = options
		case "relationships":
			out.Relationships = options
		case "roles":
			out.Roles = options
		case "statuses":
			out.Statuses = options
		case "tags":
			out.Tags = options
		case "types":
			out.Types = options
		}
	}
	return out, nil
}
