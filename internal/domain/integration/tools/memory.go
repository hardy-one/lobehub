package tools

import (
	"context"
	"fmt"
)

// MemoryPort is the domain port consumed by the memory tool. Implementations
// are bound to the authenticated user/workspace scope and own persistence,
// embeddings, taxonomy and extraction concerns.
type MemoryPort interface {
	SearchUserMemory(ctx context.Context, scope Scope, params MemorySearchParams) (MemorySearchResult, error)
	QueryTaxonomyOptions(ctx context.Context, scope Scope, params MemoryTaxonomyParams) (MemoryTaxonomyResult, error)
	AddContextMemory(ctx context.Context, scope Scope, input MemoryContextInput) (MemoryCreateResult, error)
	AddActivityMemory(ctx context.Context, scope Scope, input MemoryActivityInput) (MemoryCreateResult, error)
	AddIdentityMemory(ctx context.Context, scope Scope, input MemoryIdentityInput) (MemoryCreateResult, error)
	AddPreferenceMemory(ctx context.Context, scope Scope, input MemoryPreferenceInput) (MemoryCreateResult, error)
	UpdateIdentityMemory(ctx context.Context, scope Scope, input MemoryUpdateIdentityInput) (string, error)
	RemoveIdentityMemory(ctx context.Context, scope Scope, id, reason string) (string, error)
}

// MemorySearchParams mirrors the searchUserMemory filters.
type MemorySearchParams struct {
	Queries       []string
	Categories    []string
	Tags          []string
	Labels        []string
	Types         []string
	Status        []string
	Relationships []string
	Layers        []string
	TimeIntent    map[string]any
	TimeRange     map[string]any
	TopK          map[string]int
}

// MemorySearchResult is the per-layer search projection.
type MemorySearchResult struct {
	Activities  []map[string]any `json:"activities"`
	Contexts    []map[string]any `json:"contexts"`
	Identities  []map[string]any `json:"identities,omitempty"`
	Preferences []map[string]any `json:"preferences"`
	Meta        map[string]any   `json:"meta,omitempty"`
}

// MemoryTaxonomyParams mirrors queryTaxonomyOptions filters.
type MemoryTaxonomyParams struct {
	Include []string
	Layers  []string
	Limit   int
	Query   string
}

// MemoryTaxonomyOption is one taxonomy value and its count.
type MemoryTaxonomyOption struct {
	Count  int      `json:"count"`
	Layers []string `json:"layers,omitempty"`
	Value  string   `json:"value"`
}

// MemoryTaxonomyResult mirrors QueryTaxonomyOptionsResult.
type MemoryTaxonomyResult struct {
	Categories    []MemoryTaxonomyOption `json:"categories"`
	HasMore       map[string]bool        `json:"hasMore"`
	Labels        []MemoryTaxonomyOption `json:"labels"`
	Relationships []MemoryTaxonomyOption `json:"relationships"`
	Roles         []MemoryTaxonomyOption `json:"roles"`
	Statuses      []MemoryTaxonomyOption `json:"statuses"`
	Tags          []MemoryTaxonomyOption `json:"tags"`
	Types         []MemoryTaxonomyOption `json:"types"`
}

// MemoryCreateResult identifies the created parent memory and child row.
type MemoryCreateResult struct {
	MemoryID string
	ChildID  string
}

// MemoryContextDetail is the withContext payload.
type MemoryContextDetail struct {
	Title              string
	Description        string
	Type               string
	CurrentStatus      string
	ScoreImpact        float64
	ScoreUrgency       float64
	Labels             []string
	AssociatedObjects  []map[string]any
	AssociatedSubjects []map[string]any
}

// MemoryContextInput is the addContextMemory payload.
type MemoryContextInput struct {
	Title          string
	Summary        string
	Details        string
	MemoryCategory string
	MemoryType     string
	Tags           []string
	SourceIDs      []string
	WithContext    MemoryContextDetail
}

// MemoryActivityDetail is the withActivity payload.
type MemoryActivityDetail struct {
	Narrative           string
	Type                string
	Status              string
	Timezone            string
	StartsAt            string
	EndsAt              string
	Feedback            string
	Notes               string
	Tags                []string
	Metadata            map[string]any
	AssociatedLocations []map[string]any
	AssociatedObjects   []map[string]any
	AssociatedSubjects  []map[string]any
}

// MemoryActivityInput is the addActivityMemory payload.
type MemoryActivityInput struct {
	Title          string
	Summary        string
	Details        string
	MemoryCategory string
	MemoryType     string
	Tags           []string
	SourceIDs      []string
	WithActivity   MemoryActivityDetail
}

// MemoryIdentityDetail is the withIdentity payload.
type MemoryIdentityDetail struct {
	Description     string
	Role            string
	Relationship    string
	Type            string
	EpisodicDate    string
	SourceEvidence  string
	ExtractedLabels []string
	SourceIDs       []string
	ScoreConfidence float64
}

// MemoryIdentityInput is the addIdentityMemory payload.
type MemoryIdentityInput struct {
	Title          string
	Summary        string
	Details        string
	MemoryCategory string
	MemoryType     string
	Tags           []string
	WithIdentity   MemoryIdentityDetail
}

// MemoryPreferenceDetail is the withPreference payload.
type MemoryPreferenceDetail struct {
	ConclusionDirectives string
	Type                 string
	ScorePriority        float64
	ExtractedLabels      []string
	ExtractedScopes      []string
	Suggestions          []string
	AppContext           map[string]any
	OriginContext        map[string]any
}

// MemoryPreferenceInput is the addPreferenceMemory payload.
type MemoryPreferenceInput struct {
	Title          string
	Summary        string
	Details        string
	MemoryCategory string
	MemoryType     string
	Tags           []string
	SourceIDs      []string
	WithPreference MemoryPreferenceDetail
}

// MemoryUpdateIdentityInput is the updateIdentityMemory payload.
type MemoryUpdateIdentityInput struct {
	ID            string
	MergeStrategy string
	Set           map[string]any
}

// MemoryTool implements the in-process Tier 1 lobe-user-memory tool.
type MemoryTool struct {
	port MemoryPort
}

// NewMemoryTool builds the tool over port.
func NewMemoryTool(port MemoryPort) (*MemoryTool, error) {
	if port == nil {
		return nil, fmt.Errorf("memory tool requires a MemoryPort")
	}
	return &MemoryTool{port: port}, nil
}

// Manifest returns the memory manifest aligned with
// packages/builtin-tool-memory.
func (*MemoryTool) Manifest() Manifest { return memoryManifest() }

// Execute dispatches one memory action.
func (t *MemoryTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "memory service is not configured")
	}
	switch inv.Action {
	case "searchUserMemory":
		return t.search(ctx, inv)
	case "queryTaxonomyOptions":
		return t.taxonomy(ctx, inv)
	case "addContextMemory":
		return t.addContext(ctx, inv)
	case "addActivityMemory":
		return t.addActivity(ctx, inv)
	case "addIdentityMemory":
		return t.addIdentity(ctx, inv)
	case "addPreferenceMemory":
		return t.addPreference(ctx, inv)
	case "updateIdentityMemory":
		return t.updateIdentity(ctx, inv)
	case "removeIdentityMemory":
		return t.removeIdentity(ctx, inv)
	default:
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown memory action %q", inv.Action))
	}
}

func (t *MemoryTool) search(ctx context.Context, inv Invocation) (ToolOutput, error) {
	topK := map[string]int{}
	for key, raw := range objectMapArg(inv.Arguments, "topK") {
		if value, ok := asInt(raw); ok {
			topK[key] = value
		}
	}
	params := MemorySearchParams{
		Queries:       normalizeQueryList(stringSliceArg(inv.Arguments, "queries")),
		Categories:    stringSliceArg(inv.Arguments, "categories"),
		Tags:          stringSliceArg(inv.Arguments, "tags"),
		Labels:        stringSliceArg(inv.Arguments, "labels"),
		Types:         stringSliceArg(inv.Arguments, "types"),
		Status:        stringSliceArg(inv.Arguments, "status"),
		Relationships: stringSliceArg(inv.Arguments, "relationships"),
		Layers:        stringSliceArg(inv.Arguments, "layers"),
		TimeIntent:    objectMapArg(inv.Arguments, "timeIntent"),
		TimeRange:     objectMapArg(inv.Arguments, "timeRange"),
		TopK:          topK,
	}
	result, err := t.port.SearchUserMemory(ctx, inv.Scope, params)
	if err != nil {
		return ToolOutput{}, err
	}
	normalizeSearchResult(&result)
	total := len(result.Activities) + len(result.Contexts) + len(result.Identities) + len(result.Preferences)
	return ToolOutput{Content: fmt.Sprintf("found %d memories", total), Output: result}, nil
}

func (t *MemoryTool) taxonomy(ctx context.Context, inv Invocation) (ToolOutput, error) {
	limit := intArg(inv.Arguments, "limit", 20)
	params := MemoryTaxonomyParams{
		Include: stringSliceArg(inv.Arguments, "include"),
		Layers:  stringSliceArg(inv.Arguments, "layers"),
		Limit:   limit,
		Query:   stringArg(inv.Arguments, "q"),
	}
	result, err := t.port.QueryTaxonomyOptions(ctx, inv.Scope, params)
	if err != nil {
		return ToolOutput{}, err
	}
	normalizeTaxonomyResult(&result)
	return ToolOutput{Content: "memory taxonomy options", Output: result}, nil
}

func (t *MemoryTool) addContext(ctx context.Context, inv Invocation) (ToolOutput, error) {
	detail := objectMapArg(inv.Arguments, "withContext")
	scoreImpact, _ := numberArg(detail, "scoreImpact")
	scoreUrgency, _ := numberArg(detail, "scoreUrgency")
	input := MemoryContextInput{
		Title:          stringArg(inv.Arguments, "title"),
		Summary:        stringArg(inv.Arguments, "summary"),
		Details:        stringArg(inv.Arguments, "details"),
		MemoryCategory: stringArg(inv.Arguments, "memoryCategory"),
		MemoryType:     stringArg(inv.Arguments, "memoryType"),
		Tags:           stringSliceArg(inv.Arguments, "tags"),
		SourceIDs:      stringSliceArg(inv.Arguments, "sourceIds"),
		WithContext: MemoryContextDetail{
			Title:              stringArg(detail, "title"),
			Description:        stringArg(detail, "description"),
			Type:               stringArg(detail, "type"),
			CurrentStatus:      stringArg(detail, "currentStatus"),
			ScoreImpact:        scoreImpact,
			ScoreUrgency:       scoreUrgency,
			Labels:             stringSliceArg(detail, "labels"),
			AssociatedObjects:  objectSliceArg(detail, "associatedObjects"),
			AssociatedSubjects: objectSliceArg(detail, "associatedSubjects"),
		},
	}
	if err := requireFields("addContextMemory", inv.Arguments, "title", "summary", "details", "memoryCategory", "memoryType"); err != nil {
		return ToolOutput{}, err
	}
	result, err := t.port.AddContextMemory(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	return memoryCreatedOutput("Context memory added", "contextId", result), nil
}

func (t *MemoryTool) addActivity(ctx context.Context, inv Invocation) (ToolOutput, error) {
	detail := objectMapArg(inv.Arguments, "withActivity")
	input := MemoryActivityInput{
		Title:          stringArg(inv.Arguments, "title"),
		Summary:        stringArg(inv.Arguments, "summary"),
		Details:        stringArg(inv.Arguments, "details"),
		MemoryCategory: stringArg(inv.Arguments, "memoryCategory"),
		MemoryType:     stringArg(inv.Arguments, "memoryType"),
		Tags:           stringSliceArg(inv.Arguments, "tags"),
		SourceIDs:      stringSliceArg(inv.Arguments, "sourceIds"),
		WithActivity: MemoryActivityDetail{
			Narrative:           stringArg(detail, "narrative"),
			Type:                stringArg(detail, "type"),
			Status:              stringArg(detail, "status"),
			Timezone:            stringArg(detail, "timezone"),
			StartsAt:            stringArg(detail, "startsAt"),
			EndsAt:              stringArg(detail, "endsAt"),
			Feedback:            stringArg(detail, "feedback"),
			Notes:               stringArg(detail, "notes"),
			Tags:                stringSliceArg(detail, "tags"),
			Metadata:            objectMapArg(detail, "metadata"),
			AssociatedLocations: objectSliceArg(detail, "associatedLocations"),
			AssociatedObjects:   objectSliceArg(detail, "associatedObjects"),
			AssociatedSubjects:  objectSliceArg(detail, "associatedSubjects"),
		},
	}
	if err := requireFields("addActivityMemory", inv.Arguments, "title", "summary", "details", "memoryCategory"); err != nil {
		return ToolOutput{}, err
	}
	if input.MemoryType != "activity" {
		return ToolOutput{}, actionError("addActivityMemory", "memoryType", "must be activity")
	}
	result, err := t.port.AddActivityMemory(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	return memoryCreatedOutput("Activity memory added", "activityId", result), nil
}

func (t *MemoryTool) addIdentity(ctx context.Context, inv Invocation) (ToolOutput, error) {
	detail := objectMapArg(inv.Arguments, "withIdentity")
	confidence, _ := numberArg(detail, "scoreConfidence")
	input := MemoryIdentityInput{
		Title:          stringArg(inv.Arguments, "title"),
		Summary:        stringArg(inv.Arguments, "summary"),
		Details:        stringArg(inv.Arguments, "details"),
		MemoryCategory: stringArg(inv.Arguments, "memoryCategory"),
		MemoryType:     stringArg(inv.Arguments, "memoryType"),
		Tags:           stringSliceArg(inv.Arguments, "tags"),
		WithIdentity: MemoryIdentityDetail{
			Description:     stringArg(detail, "description"),
			Role:            stringArg(detail, "role"),
			Relationship:    stringArg(detail, "relationship"),
			Type:            stringArg(detail, "type"),
			EpisodicDate:    stringArg(detail, "episodicDate"),
			SourceEvidence:  stringArg(detail, "sourceEvidence"),
			ExtractedLabels: stringSliceArg(detail, "extractedLabels"),
			SourceIDs:       stringSliceArg(detail, "sourceIds"),
			ScoreConfidence: confidence,
		},
	}
	if err := requireFields("addIdentityMemory", inv.Arguments, "title", "summary", "details", "memoryCategory", "memoryType"); err != nil {
		return ToolOutput{}, err
	}
	result, err := t.port.AddIdentityMemory(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	return memoryCreatedOutput("Identity memory added", "identityId", result), nil
}

func (t *MemoryTool) addPreference(ctx context.Context, inv Invocation) (ToolOutput, error) {
	detail := objectMapArg(inv.Arguments, "withPreference")
	priority, _ := numberArg(detail, "scorePriority")
	input := MemoryPreferenceInput{
		Title:          stringArg(inv.Arguments, "title"),
		Summary:        stringArg(inv.Arguments, "summary"),
		Details:        stringArg(inv.Arguments, "details"),
		MemoryCategory: stringArg(inv.Arguments, "memoryCategory"),
		MemoryType:     stringArg(inv.Arguments, "memoryType"),
		Tags:           stringSliceArg(inv.Arguments, "tags"),
		SourceIDs:      stringSliceArg(inv.Arguments, "sourceIds"),
		WithPreference: MemoryPreferenceDetail{
			ConclusionDirectives: stringArg(detail, "conclusionDirectives"),
			Type:                 stringArg(detail, "type"),
			ScorePriority:        priority,
			ExtractedLabels:      stringSliceArg(detail, "extractedLabels"),
			ExtractedScopes:      stringSliceArg(detail, "extractedScopes"),
			Suggestions:          stringSliceArg(detail, "suggestions"),
			AppContext:           objectMapArg(detail, "appContext"),
			OriginContext:        objectMapArg(detail, "originContext"),
		},
	}
	if err := requireFields("addPreferenceMemory", inv.Arguments, "title", "summary", "details", "memoryCategory", "memoryType"); err != nil {
		return ToolOutput{}, err
	}
	result, err := t.port.AddPreferenceMemory(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	return memoryCreatedOutput("Preference memory added", "preferenceId", result), nil
}

func (t *MemoryTool) updateIdentity(ctx context.Context, inv Invocation) (ToolOutput, error) {
	input := MemoryUpdateIdentityInput{
		ID:            stringArg(inv.Arguments, "id"),
		MergeStrategy: stringArg(inv.Arguments, "mergeStrategy"),
		Set:           objectMapArg(inv.Arguments, "set"),
	}
	if err := requireFields("updateIdentityMemory", inv.Arguments, "id", "mergeStrategy"); err != nil {
		return ToolOutput{}, err
	}
	if input.Set == nil {
		return ToolOutput{}, actionError("updateIdentityMemory", "set", "is required")
	}
	identityID, err := t.port.UpdateIdentityMemory(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	if identityID == "" {
		identityID = input.ID
	}
	return ToolOutput{
		Content: "Identity memory updated",
		Output:  map[string]any{"identityId": identityID},
	}, nil
}

func (t *MemoryTool) removeIdentity(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := requiredStringArg(inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, actionError("removeIdentityMemory", "id", "is required")
	}
	reason, err := requiredStringArg(inv.Arguments, "reason")
	if err != nil {
		return ToolOutput{}, actionError("removeIdentityMemory", "reason", "is required")
	}
	identityID, err := t.port.RemoveIdentityMemory(ctx, inv.Scope, id, reason)
	if err != nil {
		return ToolOutput{}, err
	}
	if identityID == "" {
		identityID = id
	}
	return ToolOutput{
		Content: "Identity memory removed",
		Output:  map[string]any{"identityId": identityID, "reason": reason},
	}, nil
}

func memoryCreatedOutput(content, idKey string, result MemoryCreateResult) ToolOutput {
	output := map[string]any{}
	if result.MemoryID != "" {
		output["memoryId"] = result.MemoryID
	}
	if result.ChildID != "" {
		output[idKey] = result.ChildID
	}
	return ToolOutput{Content: content, Output: output}
}

func requireFields(action string, args map[string]any, fields ...string) error {
	for _, field := range fields {
		if _, ok := args[field]; !ok {
			return actionError(action, field, "is required")
		}
	}
	return nil
}

func normalizeQueryList(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		out = append(out, value)
	}
	return out
}

func normalizeSearchResult(result *MemorySearchResult) {
	if result.Activities == nil {
		result.Activities = []map[string]any{}
	}
	if result.Contexts == nil {
		result.Contexts = []map[string]any{}
	}
	if result.Preferences == nil {
		result.Preferences = []map[string]any{}
	}
}

func normalizeTaxonomyResult(result *MemoryTaxonomyResult) {
	if result.Categories == nil {
		result.Categories = []MemoryTaxonomyOption{}
	}
	if result.Labels == nil {
		result.Labels = []MemoryTaxonomyOption{}
	}
	if result.Relationships == nil {
		result.Relationships = []MemoryTaxonomyOption{}
	}
	if result.Roles == nil {
		result.Roles = []MemoryTaxonomyOption{}
	}
	if result.Statuses == nil {
		result.Statuses = []MemoryTaxonomyOption{}
	}
	if result.Tags == nil {
		result.Tags = []MemoryTaxonomyOption{}
	}
	if result.Types == nil {
		result.Types = []MemoryTaxonomyOption{}
	}
	if result.HasMore == nil {
		result.HasMore = map[string]bool{}
	}
}
