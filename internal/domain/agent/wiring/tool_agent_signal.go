package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

const selfReviewProposalTTL = 72 * time.Hour

// AgentSignalProposalAdapter implements the self-review proposal lifecycle
// over unresolved public.briefs rows.
type AgentSignalProposalAdapter struct {
	db  *sql.DB
	now func() time.Time
}

// NewAgentSignalProposalAdapter creates the Agent Signal proposal adapter.
func NewAgentSignalProposalAdapter(
	db *sql.DB,
	now func() time.Time,
) *AgentSignalProposalAdapter {
	if now == nil {
		now = time.Now
	}
	return &AgentSignalProposalAdapter{db: db, now: now}
}

func (a *AgentSignalProposalAdapter) storeFor(scope tools.Scope) (*store.SelfReviewProposalStore, error) {
	if a == nil || a.db == nil {
		return nil, fmt.Errorf("%w: agent database is not configured", tools.ErrUnavailable)
	}
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return nil, tools.ErrPermissionDenied
	}
	var workspaceID *string
	if ws := strings.TrimSpace(scope.WorkspaceID); ws != "" {
		workspaceID = &ws
	}
	return store.NewSelfReviewProposalStore(a.db, store.AgentStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       a.now,
	}), nil
}

func proposalString(proposal map[string]any, key string) string {
	if proposal == nil {
		return ""
	}
	value, _ := proposal[key].(string)
	return strings.TrimSpace(value)
}

func proposalTime(proposal map[string]any, key string) (time.Time, bool) {
	raw := proposalString(proposal, key)
	if raw == "" {
		return time.Time{}, false
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, false
	}
	return parsed, true
}

func proposalEvidenceCount(proposal map[string]any) int {
	seen := map[string]struct{}{}
	add := func(raw any) {
		items, ok := raw.([]any)
		if !ok {
			return
		}
		for _, item := range items {
			ref, ok := item.(map[string]any)
			if !ok {
				continue
			}
			id, _ := ref["id"].(string)
			refType, _ := ref["type"].(string)
			if id == "" {
				continue
			}
			seen[refType+":"+id] = struct{}{}
		}
	}
	add(proposal["evidenceRefs"])
	if actions, ok := proposal["actions"].([]any); ok {
		for _, action := range actions {
			if actionMap, ok := action.(map[string]any); ok {
				add(actionMap["evidenceRefs"])
			}
		}
	}
	return len(seen)
}

func proposalActionType(proposal map[string]any) string {
	if raw := proposalString(proposal, "actionType"); raw != "" {
		return raw
	}
	if actions, ok := proposal["actions"].([]any); ok && len(actions) > 0 {
		if first, ok := actions[0].(map[string]any); ok {
			if kind, ok := first["actionType"].(string); ok {
				return kind
			}
		}
	}
	return "noop"
}

func proposalIsNoop(proposal map[string]any) bool {
	actionType := proposalActionType(proposal)
	if actionType == "noop" {
		return true
	}
	actions, ok := proposal["actions"].([]any)
	if !ok || len(actions) == 0 {
		return true
	}
	for _, action := range actions {
		entry, ok := action.(map[string]any)
		if !ok {
			return false
		}
		if kind, _ := entry["actionType"].(string); kind != "noop" {
			return false
		}
	}
	return true
}

func (a *AgentSignalProposalAdapter) digest(
	ctx context.Context,
	scope tools.Scope,
) (map[string]any, error) {
	storeFor, err := a.storeFor(scope)
	if err != nil {
		return nil, err
	}
	agentID := strings.TrimSpace(scope.AgentID)
	if agentID == "" {
		return nil, tools.ErrFailedPrecondition
	}
	records, err := storeFor.ListUnresolved(ctx, agentID, 20)
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	now := a.now()
	active := make([]map[string]any, 0)
	dismissed, expired, stale, superseded := 0, 0, 0, 0
	for _, rec := range records {
		proposal := rec.Proposal
		if proposal == nil || proposalIsNoop(proposal) {
			continue
		}
		status := proposalString(proposal, "status")
		switch status {
		case "dismissed":
			dismissed++
		case "expired":
			expired++
		case "stale":
			stale++
		case "superseded":
			superseded++
		}
		if status == "pending" {
			if expiresAt, ok := proposalTime(proposal, "expiresAt"); ok && !expiresAt.After(now) {
				expired++
				continue
			}
		}
		if status != "pending" && status != "accepted" && status != "applying" {
			continue
		}
		item := map[string]any{
			"actionType":    proposalActionType(proposal),
			"createdAt":     proposalString(proposal, "createdAt"),
			"evidenceCount": proposalEvidenceCount(proposal),
			"expiresAt":     proposalString(proposal, "expiresAt"),
			"proposalId":    rec.BriefID,
			"proposalKey":   proposalString(proposal, "proposalKey"),
			"status":        status,
			"summary":       firstNonEmptyString(proposalString(proposal, "summary"), rec.Summary),
			"updatedAt":     proposalString(proposal, "updatedAt"),
		}
		if actions, ok := proposal["actions"].([]any); ok && len(actions) > 0 {
			if action, ok := actions[0].(map[string]any); ok {
				if target, ok := action["target"].(map[string]any); ok {
					for _, key := range []string{"skillDocumentId", "memoryId", "skillName"} {
						if value, ok := target[key].(string); ok && value != "" {
							item["targetId"] = value
							break
						}
					}
				}
				if snapshot, ok := action["baseSnapshot"].(map[string]any); ok {
					if title, ok := snapshot["targetTitle"].(string); ok {
						item["targetTitle"] = title
					}
				}
			}
		}
		active = append(active, item)
	}
	return map[string]any{
		"active":          active,
		"dismissedCount":  dismissed,
		"expiredCount":    expired,
		"staleCount":      stale,
		"supersededCount": superseded,
	}, nil
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// ListSelfReviewProposals returns the bounded proposal activity digest.
func (a *AgentSignalProposalAdapter) ListSelfReviewProposals(
	ctx context.Context,
	scope tools.Scope,
) (map[string]any, error) {
	return a.digest(ctx, scope)
}

// ReadSelfReviewProposal returns one active proposal summary, or nil.
func (a *AgentSignalProposalAdapter) ReadSelfReviewProposal(
	ctx context.Context,
	scope tools.Scope,
	input map[string]any,
) (map[string]any, error) {
	digest, err := a.digest(ctx, scope)
	if err != nil {
		return nil, err
	}
	proposalID := stringArg(input, "proposalId")
	proposalKey := stringArg(input, "proposalKey")
	active, _ := digest["active"].([]map[string]any)
	for _, item := range active {
		if proposalID != "" && item["proposalId"] == proposalID {
			return item, nil
		}
		if proposalKey != "" && item["proposalKey"] == proposalKey {
			return item, nil
		}
	}
	return nil, nil
}

func buildProposalMetadata(
	input map[string]any,
	now time.Time,
	existing map[string]any,
) map[string]any {
	actions, _ := input["actions"].([]any)
	proposalKey := stringArg(input, "proposalKey")
	summary := stringArg(input, "summary")
	evidenceRefs, _ := input["evidenceRefs"].([]any)
	metadata, _ := input["metadata"].(map[string]any)
	createdAt := now.UTC().Format(time.RFC3339)
	if existing != nil {
		if created := proposalString(existing, "createdAt"); created != "" {
			createdAt = created
		}
		if summary == "" {
			summary = proposalString(existing, "summary")
		}
		if len(actions) == 0 {
			actions, _ = existing["actions"].([]any)
		}
	}
	proposal := map[string]any{
		"actions":        actions,
		"actionType":     proposalActionType(map[string]any{"actions": actions}),
		"createdAt":      createdAt,
		"evidenceRefs":   evidenceRefs,
		"expiresAt":      now.Add(selfReviewProposalTTL).UTC().Format(time.RFC3339),
		"proposalKey":    proposalKey,
		"status":         "pending",
		"summary":        summary,
		"updatedAt":      now.UTC().Format(time.RFC3339),
		"version":        1,
		"idempotencyKey": stringArg(input, "idempotencyKey"),
	}
	if metadata != nil {
		proposal["metadata"] = metadata
	}
	return proposal
}

// CreateSelfReviewProposal creates or refreshes one unresolved brief proposal.
func (a *AgentSignalProposalAdapter) CreateSelfReviewProposal(
	ctx context.Context,
	scope tools.Scope,
	input map[string]any,
) (map[string]any, error) {
	storeFor, err := a.storeFor(scope)
	if err != nil {
		return nil, err
	}
	agentID := strings.TrimSpace(scope.AgentID)
	if agentID == "" {
		return nil, tools.ErrFailedPrecondition
	}
	actions, _ := input["actions"].([]any)
	if len(actions) == 0 {
		return nil, tools.ErrInvalidInput
	}
	now := a.now()
	proposalKey := stringArg(input, "proposalKey")
	summary := stringArg(input, "summary")
	if existing, findErr := storeFor.Find(ctx, agentID, "", proposalKey); findErr == nil && existing != nil {
		status := proposalString(existing.Proposal, "status")
		if status == "pending" || status == "expired" || status == "stale" {
			proposal := buildProposalMetadata(input, now, existing.Proposal)
			if _, updateErr := storeFor.Update(ctx, existing.BriefID, proposal); updateErr != nil {
				return nil, mapAgentToolError(updateErr)
			}
			return map[string]any{
				"proposalId": existing.BriefID,
				"resourceId": existing.BriefID,
				"status":     "refreshed",
				"summary":    summary,
			}, nil
		}
	} else if findErr != nil && !errors.Is(findErr, store.ErrNotFound) {
		return nil, mapAgentToolError(findErr)
	}
	proposal := buildProposalMetadata(input, now, nil)
	rec, err := storeFor.Create(ctx, agentID, "Self-review proposal", summary, proposal)
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	return map[string]any{
		"proposalId": rec.BriefID,
		"resourceId": rec.BriefID,
		"status":     "created",
		"summary":    summary,
	}, nil
}

func (a *AgentSignalProposalAdapter) findProposal(
	ctx context.Context,
	scope tools.Scope,
	input map[string]any,
) (*store.SelfReviewProposalStore, *store.SelfReviewProposalRecord, error) {
	storeFor, err := a.storeFor(scope)
	if err != nil {
		return nil, nil, err
	}
	agentID := strings.TrimSpace(scope.AgentID)
	if agentID == "" {
		return nil, nil, tools.ErrFailedPrecondition
	}
	rec, err := storeFor.Find(ctx, agentID, stringArg(input, "proposalId"), stringArg(input, "proposalKey"))
	if err != nil {
		return nil, nil, mapAgentToolError(err)
	}
	return storeFor, rec, nil
}

// RefreshSelfReviewProposal extends the pending proposal expiry window.
func (a *AgentSignalProposalAdapter) RefreshSelfReviewProposal(
	ctx context.Context,
	scope tools.Scope,
	input map[string]any,
) (map[string]any, error) {
	storeFor, rec, err := a.findProposal(ctx, scope, input)
	if err != nil {
		return nil, err
	}
	now := a.now()
	proposal := rec.Proposal
	proposal["status"] = "pending"
	proposal["updatedAt"] = now.UTC().Format(time.RFC3339)
	proposal["expiresAt"] = now.Add(selfReviewProposalTTL).UTC().Format(time.RFC3339)
	if summary := stringArg(input, "summary"); summary != "" {
		proposal["summary"] = summary
	}
	updated, err := storeFor.Update(ctx, rec.BriefID, proposal)
	if err != nil {
		return nil, mapAgentToolError(err)
	}
	return map[string]any{
		"proposalId": rec.BriefID,
		"resourceId": rec.BriefID,
		"status":     proposal["status"],
		"summary":    updated.Summary,
	}, nil
}

// SupersedeSelfReviewProposal marks a proposal superseded by another key/id.
func (a *AgentSignalProposalAdapter) SupersedeSelfReviewProposal(
	ctx context.Context,
	scope tools.Scope,
	input map[string]any,
) (map[string]any, error) {
	storeFor, rec, err := a.findProposal(ctx, scope, input)
	if err != nil {
		return nil, err
	}
	proposal := rec.Proposal
	proposal["status"] = "superseded"
	proposal["supersededBy"] = stringArg(input, "supersededBy")
	proposal["updatedAt"] = a.now().UTC().Format(time.RFC3339)
	if _, err := storeFor.Update(ctx, rec.BriefID, proposal); err != nil {
		return nil, mapAgentToolError(err)
	}
	return map[string]any{
		"proposalId":   rec.BriefID,
		"resourceId":   rec.BriefID,
		"status":       "superseded",
		"supersededBy": proposal["supersededBy"],
	}, nil
}

// CloseSelfReviewProposal dismisses one pending proposal.
func (a *AgentSignalProposalAdapter) CloseSelfReviewProposal(
	ctx context.Context,
	scope tools.Scope,
	input map[string]any,
) (map[string]any, error) {
	storeFor, rec, err := a.findProposal(ctx, scope, input)
	if err != nil {
		return nil, err
	}
	proposal := rec.Proposal
	proposal["status"] = "dismissed"
	proposal["updatedAt"] = a.now().UTC().Format(time.RFC3339)
	if reason := stringArg(input, "reason"); reason != "" {
		proposal["dismissReason"] = reason
	}
	if _, err := storeFor.Update(ctx, rec.BriefID, proposal); err != nil {
		return nil, mapAgentToolError(err)
	}
	return map[string]any{
		"proposalId": rec.BriefID,
		"resourceId": rec.BriefID,
		"status":     "dismissed",
	}, nil
}

// SkillDocumentAdapter converts an agent document into a registry skill.
type SkillDocumentAdapter struct {
	db  *sql.DB
	now func() time.Time
}

// NewSkillDocumentAdapter creates the agent-document conversion bridge.
func NewSkillDocumentAdapter(db *sql.DB, now func() time.Time) *SkillDocumentAdapter {
	if now == nil {
		now = time.Now
	}
	return &SkillDocumentAdapter{db: db, now: now}
}

// ConvertSource marks the source document converted and soft-deletes it.
func (a *SkillDocumentAdapter) ConvertSource(
	ctx context.Context,
	scope tools.Scope,
	sourceAgentDocumentID, skillID string,
) error {
	docStore, err := agentDocumentStoreFor(a.db, scope, a.now)
	if err != nil {
		return err
	}
	sourceID := strings.TrimSpace(sourceAgentDocumentID)
	if sourceID == "" {
		return tools.ErrInvalidInput
	}
	rec, err := docStore.GetByID(ctx, sourceID)
	if err != nil {
		return mapAgentToolError(err)
	}
	metadata := make(map[string]any, len(rec.Metadata)+1)
	for key, value := range rec.Metadata {
		metadata[key] = value
	}
	metadata["hintIsSkill"] = false
	agentSignal := map[string]any{}
	if existing, ok := metadata["agentSignal"].(map[string]any); ok {
		for key, value := range existing {
			agentSignal[key] = value
		}
	}
	agentSignal["convertedToSkillId"] = skillID
	metadata["agentSignal"] = agentSignal
	if _, err := docStore.Update(ctx, rec.ID, store.AgentDocumentUpdate{
		Metadata: store.SetOptional(metadata),
	}); err != nil {
		return mapAgentToolError(err)
	}
	reason := "Converted to skill " + skillID
	if _, err := docStore.SoftDelete(ctx, rec.ID, &reason); err != nil {
		return mapAgentToolError(err)
	}
	return nil
}
