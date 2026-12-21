package wiring

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	agentwiring "github.com/hardy-one/lobehub-native/internal/domain/agent/wiring"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	integrationwiring "github.com/hardy-one/lobehub-native/internal/domain/integration/wiring"
	knowledgewiring "github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

type agentSignalSkillPort interface {
	ListSkills(ctx context.Context, scope tools.Scope) ([]tools.AgentSkillSummary, error)
	GetSkill(ctx context.Context, scope tools.Scope, id, name string) (tools.AgentSkillDetail, error)
	CreateSkill(ctx context.Context, scope tools.Scope, input tools.AgentSkillCreateInput) (tools.AgentSkillWriteResult, error)
	UpdateSkill(ctx context.Context, scope tools.Scope, input tools.AgentSkillUpdateInput) (tools.AgentSkillWriteResult, error)
}

type agentSignalMemoryPort interface {
	AddContextMemory(ctx context.Context, scope tools.Scope, input tools.MemoryContextInput) (tools.MemoryCreateResult, error)
}

type agentSignalProposalPort interface {
	ListSelfReviewProposals(ctx context.Context, scope tools.Scope) (map[string]any, error)
	ReadSelfReviewProposal(ctx context.Context, scope tools.Scope, input map[string]any) (map[string]any, error)
	CreateSelfReviewProposal(ctx context.Context, scope tools.Scope, input map[string]any) (map[string]any, error)
	RefreshSelfReviewProposal(ctx context.Context, scope tools.Scope, input map[string]any) (map[string]any, error)
	SupersedeSelfReviewProposal(ctx context.Context, scope tools.Scope, input map[string]any) (map[string]any, error)
	CloseSelfReviewProposal(ctx context.Context, scope tools.Scope, input map[string]any) (map[string]any, error)
}

type agentSignalAdapter struct {
	skills    agentSignalSkillPort
	memory    agentSignalMemoryPort
	proposals agentSignalProposalPort
}

var _ tools.AgentSignalPort = (*agentSignalAdapter)(nil)

func newAgentSignalAdapter(
	skills agentSignalSkillPort,
	memory agentSignalMemoryPort,
	proposals agentSignalProposalPort,
) *agentSignalAdapter {
	return &agentSignalAdapter{skills: skills, memory: memory, proposals: proposals}
}

func signalString(input map[string]any, key string) string {
	if input == nil {
		return ""
	}
	value, _ := input[key].(string)
	return strings.TrimSpace(value)
}

func truncateRunes(value string, limit int) string {
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return string(runes[:limit])
}

func (a *agentSignalAdapter) ListManagedSkills(
	ctx context.Context,
	scope tools.Scope,
) (map[string]any, error) {
	skills, err := a.skills.ListSkills(ctx, scope)
	if err != nil {
		return nil, err
	}
	return map[string]any{"skills": skills}, nil
}

func skillDetailMap(detail tools.AgentSkillDetail) map[string]any {
	return map[string]any{
		"body":        detail.Body,
		"content":     detail.Body,
		"description": detail.Description,
		"files":       detail.Files,
		"id":          detail.ID,
		"name":        detail.Name,
		"success":     true,
		"title":       detail.Name,
		"version":     detail.Version,
		"versions":    detail.Versions,
	}
}

func (a *agentSignalAdapter) GetManagedSkill(
	ctx context.Context,
	scope tools.Scope,
	skillDocumentID string,
) (map[string]any, error) {
	detail, err := a.skills.GetSkill(ctx, scope, skillDocumentID, "")
	if err != nil {
		return nil, err
	}
	return skillDetailMap(detail), nil
}

func (a *agentSignalAdapter) WriteMemory(
	ctx context.Context,
	scope tools.Scope,
	input map[string]any,
) (map[string]any, error) {
	content := signalString(input, "content")
	if content == "" {
		return nil, tools.ErrInvalidInput
	}
	summary := signalString(input, "summary")
	if summary == "" {
		summary = truncateRunes(content, 200)
	}
	title := summary
	if utf8.RuneCountInString(title) > 80 {
		title = truncateRunes(title, 80)
	}
	sourceIDs := make([]string, 0)
	if refs, ok := input["evidenceRefs"].([]any); ok {
		for _, raw := range refs {
			switch ref := raw.(type) {
			case string:
				if strings.TrimSpace(ref) != "" {
					sourceIDs = append(sourceIDs, ref)
				}
			case map[string]any:
				if id, ok := ref["id"].(string); ok && strings.TrimSpace(id) != "" {
					sourceIDs = append(sourceIDs, id)
				}
			}
		}
	}
	result, err := a.memory.AddContextMemory(ctx, scope, tools.MemoryContextInput{
		Title:          title,
		Summary:        summary,
		Details:        content,
		MemoryCategory: "agent-signal",
		MemoryType:     "context",
		Tags:           []string{"agent-signal"},
		SourceIDs:      sourceIDs,
		WithContext: tools.MemoryContextDetail{
			Title:         title,
			Description:   summary,
			Type:          "context",
			CurrentStatus: "active",
			Labels:        []string{"agent-signal"},
		},
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"childId":        result.ChildID,
		"idempotencyKey": signalString(input, "idempotencyKey"),
		"memoryId":       result.MemoryID,
		"status":         "created",
		"summary":        summary,
	}, nil
}

func (a *agentSignalAdapter) CreateSkillIfAbsent(
	ctx context.Context,
	scope tools.Scope,
	input map[string]any,
) (map[string]any, error) {
	name := signalString(input, "name")
	body := signalString(input, "bodyMarkdown")
	if name == "" || body == "" {
		return nil, tools.ErrInvalidInput
	}
	skills, err := a.skills.ListSkills(ctx, scope)
	if err != nil {
		return nil, err
	}
	for _, skill := range skills {
		if skill.Name == name {
			return map[string]any{
				"resourceId":      skill.ID,
				"skillDocumentId": skill.ID,
				"status":          "exists",
				"summary":         fmt.Sprintf("Managed skill %s already exists.", name),
				"skillVersion":    skill.Version,
			}, nil
		}
	}
	description := signalString(input, "description")
	if description == "" {
		description = "Agent Signal managed skill."
	}
	result, err := a.skills.CreateSkill(ctx, scope, tools.AgentSkillCreateInput{
		Name:        name,
		Description: description,
		Body:        body,
		Note:        "Created by Agent Signal self-iteration.",
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"resourceId":      result.ID,
		"skillDocumentId": result.ID,
		"status":          "created",
		"summary":         fmt.Sprintf("Created managed skill %s.", result.Name),
		"skillVersion":    result.Version,
	}, nil
}

func (a *agentSignalAdapter) ReplaceSkillContentCAS(
	ctx context.Context,
	scope tools.Scope,
	input map[string]any,
) (map[string]any, error) {
	skillID := signalString(input, "skillDocumentId")
	body := signalString(input, "bodyMarkdown")
	if skillID == "" || body == "" {
		return nil, tools.ErrInvalidInput
	}
	snapshot, _ := input["baseSnapshot"].(map[string]any)
	if snapshot == nil {
		return map[string]any{
			"resourceId": skillID,
			"status":     "skipped_unsupported",
			"summary":    "Skill replacement requires a complete base snapshot.",
		}, nil
	}
	current, err := a.skills.GetSkill(ctx, scope, skillID, "")
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256([]byte(current.Body))
	contentHash := "sha256:" + hex.EncodeToString(hash[:])
	if rawHash, ok := snapshot["contentHash"].(string); ok && rawHash != "" {
		expected := rawHash
		if !strings.HasPrefix(expected, "sha256:") {
			expected = "sha256:" + expected
		}
		if expected != contentHash {
			return map[string]any{
				"resourceId": skillID,
				"status":     "skipped_stale",
				"summary":    "Skill content changed; refresh the proposal before applying it.",
			}, nil
		}
	}
	if rawVersion, ok := snapshot["version"]; ok {
		version := -1
		switch typed := rawVersion.(type) {
		case float64:
			version = int(typed)
		case int:
			version = typed
		case int64:
			version = int(typed)
		case json.Number:
			parsed, parseErr := typed.Int64()
			if parseErr == nil {
				version = int(parsed)
			}
		}
		if version >= 0 && version != current.Version {
			return map[string]any{
				"resourceId": skillID,
				"status":     "skipped_stale",
				"summary":    "Skill version changed; refresh the proposal before applying it.",
			}, nil
		}
	}
	summary := signalString(input, "summary")
	if summary == "" {
		summary = "Refined managed skill."
	}
	var descriptionPtr *string
	if description := signalString(input, "description"); description != "" {
		descriptionPtr = &description
	}
	result, err := a.skills.UpdateSkill(ctx, scope, tools.AgentSkillUpdateInput{
		ID:          skillID,
		BaseVersion: &current.Version,
		Body:        &body,
		Description: descriptionPtr,
		ChangeType:  "correct",
		Note:        summary,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"resourceId":   result.ID,
		"skillId":      result.ID,
		"skillVersion": result.Version,
		"status":       "updated",
		"summary":      summary,
	}, nil
}

func (a *agentSignalAdapter) ListSelfReviewProposals(
	ctx context.Context,
	scope tools.Scope,
) (map[string]any, error) {
	return a.proposals.ListSelfReviewProposals(ctx, scope)
}

func (a *agentSignalAdapter) ReadSelfReviewProposal(
	ctx context.Context,
	scope tools.Scope,
	input map[string]any,
) (map[string]any, error) {
	return a.proposals.ReadSelfReviewProposal(ctx, scope, input)
}

func (a *agentSignalAdapter) CreateSelfReviewProposal(
	ctx context.Context,
	scope tools.Scope,
	input map[string]any,
) (map[string]any, error) {
	return a.proposals.CreateSelfReviewProposal(ctx, scope, input)
}

func (a *agentSignalAdapter) RefreshSelfReviewProposal(
	ctx context.Context,
	scope tools.Scope,
	input map[string]any,
) (map[string]any, error) {
	return a.proposals.RefreshSelfReviewProposal(ctx, scope, input)
}

func (a *agentSignalAdapter) SupersedeSelfReviewProposal(
	ctx context.Context,
	scope tools.Scope,
	input map[string]any,
) (map[string]any, error) {
	return a.proposals.SupersedeSelfReviewProposal(ctx, scope, input)
}

func (a *agentSignalAdapter) CloseSelfReviewProposal(
	ctx context.Context,
	scope tools.Scope,
	input map[string]any,
) (map[string]any, error) {
	return a.proposals.CloseSelfReviewProposal(ctx, scope, input)
}

var (
	_ agentSignalSkillPort    = (*integrationwiring.SkillsAdapter)(nil)
	_ agentSignalMemoryPort   = (*knowledgewiring.MemoryAdapter)(nil)
	_ agentSignalProposalPort = (*agentwiring.AgentSignalProposalAdapter)(nil)
)
