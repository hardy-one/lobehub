package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// AgentSignalPort is the domain port consumed by the four Agent Signal modes.
// Proposal lifecycle, managed-skill CAS and memory writes live behind it.
type AgentSignalPort interface {
	ListManagedSkills(ctx context.Context, scope Scope) (map[string]any, error)
	GetManagedSkill(ctx context.Context, scope Scope, skillDocumentID string) (map[string]any, error)
	WriteMemory(ctx context.Context, scope Scope, input map[string]any) (map[string]any, error)
	CreateSkillIfAbsent(ctx context.Context, scope Scope, input map[string]any) (map[string]any, error)
	ReplaceSkillContentCAS(ctx context.Context, scope Scope, input map[string]any) (map[string]any, error)
	ListSelfReviewProposals(ctx context.Context, scope Scope) (map[string]any, error)
	ReadSelfReviewProposal(ctx context.Context, scope Scope, input map[string]any) (map[string]any, error)
	CreateSelfReviewProposal(ctx context.Context, scope Scope, input map[string]any) (map[string]any, error)
	RefreshSelfReviewProposal(ctx context.Context, scope Scope, input map[string]any) (map[string]any, error)
	SupersedeSelfReviewProposal(ctx context.Context, scope Scope, input map[string]any) (map[string]any, error)
	CloseSelfReviewProposal(ctx context.Context, scope Scope, input map[string]any) (map[string]any, error)
}

type agentSignalActionSpec struct {
	kind        string
	permission  string
	parameters  map[string]any
	description string
}

var agentSignalIdeaParameters = batchObject(map[string]any{
	"evidenceRefs":   agentSignalEvidenceRefsSchema(),
	"idempotencyKey": map[string]any{"type": "string"},
	"rationale":      map[string]any{"type": "string"},
	"risk":           batchEnum("low", "medium", "high"),
	"target":         map[string]any{"additionalProperties": true, "type": "object"},
	"title":          map[string]any{"type": "string"},
}, "idempotencyKey", "rationale", "risk", "evidenceRefs")

var agentSignalIntentParameters = batchObject(map[string]any{
	"confidence":      map[string]any{"type": "number"},
	"downgradeReason": batchEnum("approval_required", "low_confidence", "unsupported_in_reflection"),
	"evidenceRefs":    agentSignalEvidenceRefsSchema(),
	"idempotencyKey":  map[string]any{"type": "string"},
	"intentType":      batchEnum("memory", "skill", "tooling", "workflow"),
	"operation":       map[string]any{"additionalProperties": true, "type": "object"},
	"rationale":       map[string]any{"type": "string"},
	"risk":            batchEnum("low", "medium", "high"),
	"target":          map[string]any{"additionalProperties": true, "type": "object"},
	"title":           map[string]any{"type": "string"},
	"urgency":         batchEnum("immediate", "soon", "later"),
}, "idempotencyKey", "intentType", "confidence", "urgency", "rationale", "evidenceRefs")

// AgentSignalTool implements one Agent Signal builtin mode.
type AgentSignalTool struct {
	port     AgentSignalPort
	mode     string
	manifest Manifest
	actions  map[string]agentSignalActionSpec
}

// NewAgentSignalTools builds all four baseline Agent Signal mode tools.
func NewAgentSignalTools(port AgentSignalPort) ([]Tool, error) {
	if port == nil {
		return nil, fmt.Errorf("agent signal tools require an AgentSignalPort")
	}
	return []Tool{
		newAgentSignalTool(port, "review"),
		newAgentSignalTool(port, "reflection"),
		newAgentSignalTool(port, "feedback-intent"),
		newAgentSignalTool(port, "skill-management"),
	}, nil
}

// NewAgentSignalReviewTool builds the nightly-review mode.
func NewAgentSignalReviewTool(port AgentSignalPort) (*AgentSignalTool, error) {
	if port == nil {
		return nil, fmt.Errorf("agent signal review tool requires an AgentSignalPort")
	}
	return newAgentSignalTool(port, "review"), nil
}

// NewAgentSignalReflectionTool builds the post-turn reflection mode.
func NewAgentSignalReflectionTool(port AgentSignalPort) (*AgentSignalTool, error) {
	if port == nil {
		return nil, fmt.Errorf("agent signal reflection tool requires an AgentSignalPort")
	}
	return newAgentSignalTool(port, "reflection"), nil
}

// NewAgentSignalFeedbackTool builds the self-feedback-intent mode.
func NewAgentSignalFeedbackTool(port AgentSignalPort) (*AgentSignalTool, error) {
	if port == nil {
		return nil, fmt.Errorf("agent signal feedback tool requires an AgentSignalPort")
	}
	return newAgentSignalTool(port, "feedback-intent"), nil
}

// NewAgentSignalSkillManagementTool builds the skill-management mode.
func NewAgentSignalSkillManagementTool(port AgentSignalPort) (*AgentSignalTool, error) {
	if port == nil {
		return nil, fmt.Errorf("agent signal skill-management tool requires an AgentSignalPort")
	}
	return newAgentSignalTool(port, "skill-management"), nil
}

func newAgentSignalTool(port AgentSignalPort, mode string) *AgentSignalTool {
	identifier, name := agentSignalIdentity(mode)
	actions := agentSignalActionsForMode(mode)
	manifests := make([]ActionManifest, 0, len(actions))
	for _, action := range agentSignalActionOrder(mode) {
		spec := actions[action]
		manifests = append(manifests, batchAction(action, spec.description, []string{spec.permission},
			InterventionPolicy{Mode: InterventionNever}, spec.parameters))
	}
	tool := &AgentSignalTool{
		port:    port,
		mode:    mode,
		actions: actions,
		manifest: Manifest{
			Identifier:    identifier,
			Name:          name,
			Description:   "Read agent-signal resources and apply safe self-iteration operations.",
			Type:          "builtin",
			RequiresActor: true,
			Actions:       manifests,
		},
	}
	return tool
}

// Manifest returns the mode manifest.
func (t *AgentSignalTool) Manifest() Manifest {
	return t.manifest
}

// Execute dispatches one mode action.
func (t *AgentSignalTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	ctx, err := batchScopeContext(ctx)
	if err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "agent signal service is not configured")
	}
	spec, ok := t.actions[inv.Action]
	if !ok {
		return ToolOutput{}, NewError(ErrorCodeUnknownAction,
			fmt.Sprintf("unsupported action %q for %s", inv.Action, t.manifest.Identifier))
	}
	if err := requireAgentScope(inv.Scope, "run agent signal tools"); err != nil {
		return ToolOutput{}, err
	}
	if t.mode == "review" && strings.TrimSpace(inv.Scope.OperationID) == "" {
		return ToolOutput{}, NewError(ErrorCodeFailedPrecondition, "agent-signal-review requires the current operation")
	}
	if err := validateAgentSignalAction(inv.Action, inv.Arguments); err != nil {
		return ToolOutput{}, err
	}

	var result map[string]any
	if spec.kind == "artifact" {
		result = copyMap(inv.Arguments)
	} else {
		result, err = t.invoke(ctx, inv)
		if err != nil {
			return ToolOutput{}, err
		}
		if result == nil {
			result = map[string]any{}
		}
	}
	state := copyMap(result)
	state["apiName"] = inv.Action
	state["kind"] = spec.kind
	content, err := jsonMarshal(state)
	if err != nil {
		content = inv.Action
	}
	return ToolOutput{Content: content, Output: state}, nil
}

func (t *AgentSignalTool) invoke(ctx context.Context, inv Invocation) (map[string]any, error) {
	switch inv.Action {
	case "listManagedSkills":
		return t.port.ListManagedSkills(ctx, inv.Scope)
	case "getManagedSkill":
		return t.port.GetManagedSkill(ctx, inv.Scope, stringArg(inv.Arguments, "skillDocumentId"))
	case "writeMemory":
		return t.port.WriteMemory(ctx, inv.Scope, inv.Arguments)
	case "createSkillIfAbsent":
		return t.port.CreateSkillIfAbsent(ctx, inv.Scope, inv.Arguments)
	case "replaceSkillContentCAS":
		return t.port.ReplaceSkillContentCAS(ctx, inv.Scope, inv.Arguments)
	case "listSelfReviewProposals":
		return t.port.ListSelfReviewProposals(ctx, inv.Scope)
	case "readSelfReviewProposal":
		return t.port.ReadSelfReviewProposal(ctx, inv.Scope, inv.Arguments)
	case "createSelfReviewProposal":
		return t.port.CreateSelfReviewProposal(ctx, inv.Scope, inv.Arguments)
	case "refreshSelfReviewProposal":
		return t.port.RefreshSelfReviewProposal(ctx, inv.Scope, inv.Arguments)
	case "supersedeSelfReviewProposal":
		return t.port.SupersedeSelfReviewProposal(ctx, inv.Scope, inv.Arguments)
	case "closeSelfReviewProposal":
		return t.port.CloseSelfReviewProposal(ctx, inv.Scope, inv.Arguments)
	default:
		return nil, batchUnknownAction("agent-signal", inv.Action)
	}
}

func validateAgentSignalAction(action string, args map[string]any) error {
	switch action {
	case "getManagedSkill":
		if _, err := batchRequireString(action, args, "skillDocumentId"); err != nil {
			return err
		}
	case "writeMemory":
		if _, err := batchRequireString(action, args, "idempotencyKey"); err != nil {
			return err
		}
		if _, err := batchRequireString(action, args, "content"); err != nil {
			return err
		}
	case "createSkillIfAbsent":
		if _, err := batchRequireString(action, args, "idempotencyKey"); err != nil {
			return err
		}
		if _, err := batchRequireString(action, args, "name"); err != nil {
			return err
		}
		if _, err := batchRequireString(action, args, "bodyMarkdown"); err != nil {
			return err
		}
	case "replaceSkillContentCAS":
		if _, err := batchRequireString(action, args, "idempotencyKey"); err != nil {
			return err
		}
		if _, err := batchRequireString(action, args, "skillDocumentId"); err != nil {
			return err
		}
		if _, err := batchRequireString(action, args, "bodyMarkdown"); err != nil {
			return err
		}
	case "readSelfReviewProposal":
		if strings.TrimSpace(stringArg(args, "proposalId")) == "" && strings.TrimSpace(stringArg(args, "proposalKey")) == "" {
			return actionError(action, "proposalId", "or proposalKey is required")
		}
	case "createSelfReviewProposal":
		if _, err := batchRequireString(action, args, "idempotencyKey"); err != nil {
			return err
		}
		if _, err := batchRequireString(action, args, "proposalKey"); err != nil {
			return err
		}
		if _, err := batchRequireString(action, args, "summary"); err != nil {
			return err
		}
	case "refreshSelfReviewProposal", "closeSelfReviewProposal":
		if _, err := batchRequireString(action, args, "idempotencyKey"); err != nil {
			return err
		}
		if _, err := batchRequireString(action, args, "proposalId"); err != nil {
			return err
		}
	case "supersedeSelfReviewProposal":
		if _, err := batchRequireString(action, args, "idempotencyKey"); err != nil {
			return err
		}
		if _, err := batchRequireString(action, args, "proposalId"); err != nil {
			return err
		}
		if _, err := batchRequireString(action, args, "supersededBy"); err != nil {
			return err
		}
	}
	return nil
}

func agentSignalIdentity(mode string) (identifier, name string) {
	switch mode {
	case "review":
		return AgentSignalReviewIdentifier, "Agent Signal Nightly Review"
	case "reflection":
		return AgentSignalReflectionIdentifier, "Agent Signal Self-Reflection"
	case "feedback-intent":
		return AgentSignalFeedbackIdentifier, "Agent Signal Self-Feedback Intent"
	default:
		return AgentSignalSkillMgrIdentifier, "Agent Signal Skill Management"
	}
}

func agentSignalActionsForMode(mode string) map[string]agentSignalActionSpec {
	resource := agentSignalResourceActions()
	review := agentSignalReviewActions()
	reflection := agentSignalReflectionActions()
	switch mode {
	case "review":
		return mergeAgentSignalActions(resource, review)
	case "reflection":
		return mergeAgentSignalActions(resource, reflection)
	case "feedback-intent":
		return mergeAgentSignalActions(resource, reflection)
	default:
		return map[string]agentSignalActionSpec{
			"listManagedSkills":      resource["listManagedSkills"],
			"getManagedSkill":        resource["getManagedSkill"],
			"createSkillIfAbsent":    resource["createSkillIfAbsent"],
			"replaceSkillContentCAS": resource["replaceSkillContentCAS"],
		}
	}
}

func agentSignalActionOrder(mode string) []string {
	switch mode {
	case "skill-management":
		return []string{"listManagedSkills", "getManagedSkill", "createSkillIfAbsent", "replaceSkillContentCAS"}
	case "review":
		return []string{
			"listManagedSkills", "getManagedSkill", "writeMemory", "createSkillIfAbsent", "replaceSkillContentCAS",
			"listSelfReviewProposals", "readSelfReviewProposal", "createSelfReviewProposal",
			"refreshSelfReviewProposal", "supersedeSelfReviewProposal", "closeSelfReviewProposal", "recordSelfReviewIdea",
		}
	default:
		return []string{
			"listManagedSkills", "getManagedSkill", "writeMemory", "createSkillIfAbsent", "replaceSkillContentCAS",
			"recordReflectionIdea", "recordSelfFeedbackIntent",
		}
	}
}

func agentSignalResourceActions() map[string]agentSignalActionSpec {
	freeObject := map[string]any{"additionalProperties": true, "type": "object"}
	freeArray := batchArray(freeObject, 0, 0)
	return map[string]agentSignalActionSpec{
		"listManagedSkills": {
			kind: "read", permission: PermissionAgentSignalRead, description: "List managed skills in the reviewed agent scope.",
			parameters: batchObject(map[string]any{}),
		},
		"getManagedSkill": {
			kind: "read", permission: PermissionAgentSignalRead, description: "Read one managed skill by document id.",
			parameters: batchObject(map[string]any{"skillDocumentId": map[string]any{"type": "string"}}, "skillDocumentId"),
		},
		"writeMemory": {
			kind: "mutation", permission: PermissionAgentSignalWrite, description: "Write one durable user memory.",
			parameters: batchObject(map[string]any{
				"content":        map[string]any{"type": "string"},
				"evidenceRefs":   freeArray,
				"idempotencyKey": map[string]any{"type": "string"},
				"proposalKey":    map[string]any{"type": "string"},
				"summary":        map[string]any{"type": "string"},
			}, "idempotencyKey", "content", "evidenceRefs"),
		},
		"createSkillIfAbsent": {
			kind: "mutation", permission: PermissionAgentSignalWrite, description: "Create one managed skill when no existing skill is selected.",
			parameters: batchObject(map[string]any{
				"bodyMarkdown":   map[string]any{"type": "string"},
				"description":    map[string]any{"type": "string"},
				"idempotencyKey": map[string]any{"type": "string"},
				"name":           map[string]any{"type": "string"},
				"proposalKey":    map[string]any{"type": "string"},
				"summary":        map[string]any{"type": "string"},
				"title":          map[string]any{"type": "string"},
			}, "idempotencyKey", "name", "bodyMarkdown"),
		},
		"replaceSkillContentCAS": {
			kind: "mutation", permission: PermissionAgentSignalWrite, description: "Replace one managed skill using compare-and-swap.",
			parameters: batchObject(map[string]any{
				"baseSnapshot":    freeObject,
				"bodyMarkdown":    map[string]any{"type": "string"},
				"description":     map[string]any{"type": "string"},
				"idempotencyKey":  map[string]any{"type": "string"},
				"proposalKey":     map[string]any{"type": "string"},
				"skillDocumentId": map[string]any{"type": "string"},
				"summary":         map[string]any{"type": "string"},
			}, "idempotencyKey", "skillDocumentId", "bodyMarkdown"),
		},
	}
}

func agentSignalReviewActions() map[string]agentSignalActionSpec {
	freeObject := map[string]any{"additionalProperties": true, "type": "object"}
	actionItem := batchObject(map[string]any{
		"actionType": batchEnum("create_skill", "refine_skill", "consolidate_skill", "refine_prompt", "write_memory", "proposal_only"),
		"operation":  freeObject,
		"rationale":  map[string]any{"type": "string"},
		"target":     freeObject,
	}, "actionType")
	return map[string]agentSignalActionSpec{
		"listSelfReviewProposals": {
			kind: "read", permission: PermissionAgentSignalRead, description: "List active and historical self-review proposals.",
			parameters: batchObject(map[string]any{}),
		},
		"readSelfReviewProposal": {
			kind: "read", permission: PermissionAgentSignalRead, description: "Read one self-review proposal.",
			parameters: batchObject(map[string]any{
				"proposalId":  map[string]any{"type": "string"},
				"proposalKey": map[string]any{"type": "string"},
			}),
		},
		"createSelfReviewProposal": {
			kind: "mutation", permission: PermissionAgentSignalWrite, description: "Create one user-visible self-review proposal.",
			parameters: batchObject(map[string]any{
				"actions":        batchArray(actionItem, 1, 0),
				"idempotencyKey": map[string]any{"type": "string"},
				"metadata":       freeObject,
				"proposalKey":    map[string]any{"type": "string"},
				"summary":        map[string]any{"type": "string"},
			}, "idempotencyKey", "proposalKey", "summary", "actions"),
		},
		"refreshSelfReviewProposal": {
			kind: "mutation", permission: PermissionAgentSignalWrite, description: "Refresh an existing self-review proposal.",
			parameters: batchObject(map[string]any{
				"idempotencyKey": map[string]any{"type": "string"},
				"proposalId":     map[string]any{"type": "string"},
				"proposalKey":    map[string]any{"type": "string"},
				"summary":        map[string]any{"type": "string"},
			}, "idempotencyKey", "proposalId"),
		},
		"supersedeSelfReviewProposal": {
			kind: "mutation", permission: PermissionAgentSignalWrite, description: "Supersede a proposal with a replacement proposal key.",
			parameters: batchObject(map[string]any{
				"idempotencyKey": map[string]any{"type": "string"},
				"proposalId":     map[string]any{"type": "string"},
				"proposalKey":    map[string]any{"type": "string"},
				"summary":        map[string]any{"type": "string"},
				"supersededBy":   map[string]any{"type": "string"},
			}, "idempotencyKey", "proposalId", "supersededBy"),
		},
		"closeSelfReviewProposal": {
			kind: "mutation", permission: PermissionAgentSignalWrite, description: "Close a self-review proposal.",
			parameters: batchObject(map[string]any{
				"idempotencyKey": map[string]any{"type": "string"},
				"proposalId":     map[string]any{"type": "string"},
				"proposalKey":    map[string]any{"type": "string"},
				"reason":         map[string]any{"type": "string"},
				"summary":        map[string]any{"type": "string"},
			}, "idempotencyKey", "proposalId"),
		},
		"recordSelfReviewIdea": {
			kind: "artifact", permission: PermissionAgentSignalWrite, description: "Record a non-actionable self-review idea.",
			parameters: agentSignalIdeaParameters,
		},
	}
}

func agentSignalReflectionActions() map[string]agentSignalActionSpec {
	return map[string]agentSignalActionSpec{
		"recordReflectionIdea": {
			kind: "artifact", permission: PermissionAgentSignalWrite, description: "Record a reflection idea into receipt metadata.",
			parameters: agentSignalIdeaParameters,
		},
		"recordSelfFeedbackIntent": {
			kind: "artifact", permission: PermissionAgentSignalWrite, description: "Record an approval-gated self-feedback intent.",
			parameters: agentSignalIntentParameters,
		},
	}
}

func agentSignalEvidenceRefsSchema() map[string]any {
	return batchArray(batchObject(map[string]any{
		"id":      map[string]any{"type": "string"},
		"summary": map[string]any{"type": "string"},
		"type":    batchEnum("topic", "message", "operation", "source", "receipt", "tool_call", "task", "agent_document", "memory"),
	}, "id", "type"), 0, 0)
}

func mergeAgentSignalActions(base, extra map[string]agentSignalActionSpec) map[string]agentSignalActionSpec {
	out := make(map[string]agentSignalActionSpec, len(base)+len(extra))
	for key, value := range base {
		out[key] = value
	}
	for key, value := range extra {
		out[key] = value
	}
	return out
}

func jsonMarshal(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
