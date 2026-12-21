package wiring

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	conversationwiring "github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	knowledgewiring "github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

// LobeMediaAnalyzer is the deferred media-understanding runtime port.
type LobeMediaAnalyzer interface {
	AnalyzeMedia(
		ctx context.Context,
		scope tools.Scope,
		input tools.LobeAnalyzeMediaInput,
	) (map[string]any, error)
}

// LobeUserQuestioner is the deferred structured user-question port.
type LobeUserQuestioner interface {
	AskUserQuestion(
		ctx context.Context,
		scope tools.Scope,
		questions []map[string]any,
	) (map[string]any, error)
}

// LobeSubAgentRuntime is the deferred sub-agent execution port.
type LobeSubAgentRuntime interface {
	CallSubAgent(
		ctx context.Context,
		scope tools.Scope,
		input tools.LobeSubAgentInput,
	) (map[string]any, error)
	CancelSubAgent(
		ctx context.Context,
		scope tools.Scope,
		subAgentID, reason string,
	) (map[string]any, error)
}

// LobeVentRecorder is the deferred friction-record persistence port.
type LobeVentRecorder interface {
	Vent(
		ctx context.Context,
		scope tools.Scope,
		input tools.LobeVentInput,
	) (map[string]any, error)
}

// LobeRuntimePorts bundles the optional runtime services used by lobe-agent.
type LobeRuntimePorts struct {
	Media      LobeMediaAnalyzer
	Questioner LobeUserQuestioner
	SubAgent   LobeSubAgentRuntime
	Vent       LobeVentRecorder
}

type lobeAgentAdapter struct {
	plans   *knowledgewiring.PlanDocumentAdapter
	topics  *conversationwiring.TopicDocumentAdapter
	runtime LobeRuntimePorts
	now     func() time.Time
}

var _ tools.LobeAgentPort = (*lobeAgentAdapter)(nil)

func newLobeAgentAdapter(
	db *sql.DB,
	runtime LobeRuntimePorts,
	now func() time.Time,
) *lobeAgentAdapter {
	if now == nil {
		now = time.Now
	}
	return &lobeAgentAdapter{
		plans:   knowledgewiring.NewPlanDocumentAdapter(db),
		topics:  conversationwiring.NewTopicDocumentAdapter(db),
		runtime: runtime,
		now:     now,
	}
}

func planMap(rec *knowledgewiring.PlanRecord) map[string]any {
	if rec == nil {
		return map[string]any{}
	}
	return map[string]any{
		"completed":   rec.Metadata["completed"],
		"context":     rec.Content,
		"content":     rec.Content,
		"createdAt":   rec.CreatedAt.UTC().Format(time.RFC3339),
		"description": rec.Description,
		"goal":        rec.Title,
		"id":          rec.ID,
		"metadata":    rec.Metadata,
		"title":       rec.Title,
		"updatedAt":   rec.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func (a *lobeAgentAdapter) AnalyzeMedia(
	ctx context.Context,
	scope tools.Scope,
	input tools.LobeAnalyzeMediaInput,
) (map[string]any, error) {
	if a.runtime.Media == nil {
		return nil, fmt.Errorf("%w: media analysis runtime is not configured", tools.ErrUnavailable)
	}
	return a.runtime.Media.AnalyzeMedia(ctx, scope, input)
}

func (a *lobeAgentAdapter) CreatePlan(
	ctx context.Context,
	scope tools.Scope,
	input tools.LobePlanCreateInput,
) (map[string]any, error) {
	topicID := strings.TrimSpace(scope.TopicID)
	if topicID == "" {
		return nil, tools.ErrFailedPrecondition
	}
	rec, err := a.plans.CreatePlan(ctx, scope, topicID, input.Goal, input.Description, input.Context)
	if err != nil {
		return nil, err
	}
	if err := a.topics.Associate(ctx, scope, rec.ID, topicID); err != nil {
		return nil, err
	}
	return planMap(rec), nil
}

func (a *lobeAgentAdapter) UpdatePlan(
	ctx context.Context,
	scope tools.Scope,
	input tools.LobePlanUpdateInput,
) (map[string]any, error) {
	current, err := a.plans.GetPlan(ctx, scope, input.PlanID)
	if err != nil {
		return nil, err
	}
	metadata := make(map[string]any, len(current.Metadata)+1)
	for key, value := range current.Metadata {
		metadata[key] = value
	}
	if input.Completed != nil {
		metadata["completed"] = *input.Completed
	}
	rec, err := a.plans.UpdatePlan(ctx, scope, current.ID, knowledgewiring.PlanUpdate{
		Title:       input.Goal,
		Description: input.Description,
		Content:     input.Context,
		Metadata:    metadata,
	})
	if err != nil {
		return nil, err
	}
	return planMap(rec), nil
}

func todoItemsFromMetadata(metadata map[string]any) ([]map[string]any, map[string]any) {
	if metadata == nil {
		return []map[string]any{}, map[string]any{}
	}
	raw, ok := metadata["todos"]
	if !ok || raw == nil {
		return []map[string]any{}, metadata
	}
	items := make([]map[string]any, 0)
	state := map[string]any{}
	switch typed := raw.(type) {
	case map[string]any:
		state = typed
		if rawItems, ok := typed["items"].([]any); ok {
			for _, rawItem := range rawItems {
				if item, ok := rawItem.(map[string]any); ok {
					items = append(items, item)
				}
			}
		}
	case []any:
		for _, rawItem := range typed {
			if item, ok := rawItem.(map[string]any); ok {
				items = append(items, item)
			}
		}
	}
	return items, state
}

func todoState(items []map[string]any, now time.Time) map[string]any {
	normalized := make([]any, 0, len(items))
	for _, item := range items {
		normalized = append(normalized, item)
	}
	return map[string]any{
		"items":     normalized,
		"updatedAt": now.UTC().Format(time.RFC3339),
	}
}

func (a *lobeAgentAdapter) loadPlanForTodos(
	ctx context.Context,
	scope tools.Scope,
) (*knowledgewiring.PlanRecord, []map[string]any, map[string]any, error) {
	topicID := strings.TrimSpace(scope.TopicID)
	if topicID == "" {
		return nil, nil, nil, tools.ErrFailedPrecondition
	}
	plan, err := a.plans.FindPlanByTopic(ctx, scope, topicID)
	if err != nil {
		return nil, nil, nil, err
	}
	if plan == nil {
		return nil, nil, nil, fmt.Errorf("%w: createPlan must run before todos are persisted", tools.ErrFailedPrecondition)
	}
	items, metadata := todoItemsFromMetadata(plan.Metadata)
	return plan, items, metadata, nil
}

func (a *lobeAgentAdapter) saveTodos(
	ctx context.Context,
	scope tools.Scope,
	plan *knowledgewiring.PlanRecord,
	metadata map[string]any,
	items []map[string]any,
) (map[string]any, error) {
	now := a.now()
	state := todoState(items, now)
	nextMetadata := make(map[string]any, len(metadata)+1)
	for key, value := range metadata {
		nextMetadata[key] = value
	}
	nextMetadata["todos"] = state
	if _, err := a.plans.UpdatePlan(ctx, scope, plan.ID, knowledgewiring.PlanUpdate{Metadata: nextMetadata}); err != nil {
		return nil, err
	}
	return state, nil
}

func todoIndex(raw any) (int, bool) {
	switch value := raw.(type) {
	case float64:
		return int(value), true
	case int:
		return value, true
	case int64:
		return int(value), true
	case json.Number:
		parsed, err := value.Int64()
		if err == nil {
			return int(parsed), true
		}
	}
	return 0, false
}

func (a *lobeAgentAdapter) CreateTodos(
	ctx context.Context,
	scope tools.Scope,
	adds []string,
) (map[string]any, error) {
	plan, items, metadata, err := a.loadPlanForTodos(ctx, scope)
	if err != nil {
		return nil, err
	}
	open := map[string]struct{}{}
	for _, item := range items {
		status, _ := item["status"].(string)
		if status == "completed" {
			continue
		}
		text, _ := item["text"].(string)
		open[strings.TrimSpace(text)] = struct{}{}
	}
	created := make([]string, 0, len(adds))
	for _, raw := range adds {
		text := strings.TrimSpace(raw)
		if text == "" {
			continue
		}
		if _, duplicated := open[text]; duplicated {
			continue
		}
		open[text] = struct{}{}
		items = append(items, map[string]any{"status": "todo", "text": text})
		created = append(created, text)
	}
	state, err := a.saveTodos(ctx, scope, plan, metadata, items)
	if err != nil {
		return nil, err
	}
	return map[string]any{"createdItems": created, "todos": state}, nil
}

func (a *lobeAgentAdapter) UpdateTodos(
	ctx context.Context,
	scope tools.Scope,
	operations []map[string]any,
) (map[string]any, error) {
	plan, items, metadata, err := a.loadPlanForTodos(ctx, scope)
	if err != nil {
		return nil, err
	}
	applied := 0
	for _, operation := range operations {
		kind, _ := operation["type"].(string)
		switch kind {
		case "add":
			text, _ := operation["text"].(string)
			text = strings.TrimSpace(text)
			if text == "" {
				continue
			}
			items = append(items, map[string]any{"status": "todo", "text": text})
			applied++
		case "update":
			index, ok := todoIndex(operation["index"])
			if !ok || index < 0 || index >= len(items) {
				return nil, tools.ErrInvalidInput
			}
			if newText, ok := operation["newText"].(string); ok {
				items[index]["text"] = strings.TrimSpace(newText)
			}
			if status, ok := operation["status"].(string); ok {
				if status != "todo" && status != "processing" && status != "completed" {
					return nil, tools.ErrInvalidInput
				}
				items[index]["status"] = status
			}
			applied++
		case "remove":
			index, ok := todoIndex(operation["index"])
			if !ok || index < 0 || index >= len(items) {
				return nil, tools.ErrInvalidInput
			}
			items = append(items[:index], items[index+1:]...)
			applied++
		case "complete", "processing":
			index, ok := todoIndex(operation["index"])
			if !ok || index < 0 || index >= len(items) {
				return nil, tools.ErrInvalidInput
			}
			status := "completed"
			if kind == "processing" {
				status = "processing"
			}
			items[index]["status"] = status
			applied++
		default:
			return nil, tools.ErrInvalidInput
		}
	}
	state, err := a.saveTodos(ctx, scope, plan, metadata, items)
	if err != nil {
		return nil, err
	}
	return map[string]any{"appliedCount": applied, "todos": state}, nil
}

func (a *lobeAgentAdapter) ClearTodos(
	ctx context.Context,
	scope tools.Scope,
	mode string,
) (map[string]any, error) {
	plan, items, metadata, err := a.loadPlanForTodos(ctx, scope)
	if err != nil {
		return nil, err
	}
	switch mode {
	case "all":
		items = []map[string]any{}
	case "completed":
		remaining := make([]map[string]any, 0, len(items))
		for _, item := range items {
			if status, _ := item["status"].(string); status != "completed" {
				remaining = append(remaining, item)
			}
		}
		items = remaining
	default:
		return nil, tools.ErrInvalidInput
	}
	state, err := a.saveTodos(ctx, scope, plan, metadata, items)
	if err != nil {
		return nil, err
	}
	return map[string]any{"todos": state}, nil
}

func (a *lobeAgentAdapter) AskUserQuestion(
	ctx context.Context,
	scope tools.Scope,
	questions []map[string]any,
) (map[string]any, error) {
	if a.runtime.Questioner == nil {
		return nil, fmt.Errorf("%w: structured user question runtime is not configured", tools.ErrUnavailable)
	}
	return a.runtime.Questioner.AskUserQuestion(ctx, scope, questions)
}

func (a *lobeAgentAdapter) CallSubAgent(
	ctx context.Context,
	scope tools.Scope,
	input tools.LobeSubAgentInput,
) (map[string]any, error) {
	if a.runtime.SubAgent == nil {
		return nil, fmt.Errorf("%w: sub-agent runtime is not configured", tools.ErrUnavailable)
	}
	return a.runtime.SubAgent.CallSubAgent(ctx, scope, input)
}

func (a *lobeAgentAdapter) CancelSubAgent(
	ctx context.Context,
	scope tools.Scope,
	subAgentID, reason string,
) (map[string]any, error) {
	if a.runtime.SubAgent == nil {
		return nil, fmt.Errorf("%w: sub-agent runtime is not configured", tools.ErrUnavailable)
	}
	return a.runtime.SubAgent.CancelSubAgent(ctx, scope, subAgentID, reason)
}

func (a *lobeAgentAdapter) Vent(
	ctx context.Context,
	scope tools.Scope,
	input tools.LobeVentInput,
) (map[string]any, error) {
	if a.runtime.Vent == nil {
		return nil, fmt.Errorf("%w: friction recorder is not configured", tools.ErrUnavailable)
	}
	return a.runtime.Vent.Vent(ctx, scope, input)
}
