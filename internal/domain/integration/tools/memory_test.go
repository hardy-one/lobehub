package tools

import (
	"context"
	"errors"
	"testing"
)

type fakeMemoryPort struct {
	scope           Scope
	lastAction      string
	searchParams    MemorySearchParams
	taxonomyParams  MemoryTaxonomyParams
	contextInput    MemoryContextInput
	activityInput   MemoryActivityInput
	identityInput   MemoryIdentityInput
	preferenceInput MemoryPreferenceInput
	updateInput     MemoryUpdateIdentityInput
	removeID        string
	removeReason    string

	searchResult   MemorySearchResult
	taxonomyResult MemoryTaxonomyResult
	createResult   MemoryCreateResult
	updateResult   string
	removeResult   string
	err            error
}

func (f *fakeMemoryPort) record(action string, scope Scope) error {
	f.scope = scope
	f.lastAction = action
	return f.err
}

func (f *fakeMemoryPort) SearchUserMemory(ctx context.Context, scope Scope, params MemorySearchParams) (MemorySearchResult, error) {
	f.searchParams = params
	if err := f.record("searchUserMemory", scope); err != nil {
		return MemorySearchResult{}, err
	}
	return f.searchResult, nil
}

func (f *fakeMemoryPort) QueryTaxonomyOptions(ctx context.Context, scope Scope, params MemoryTaxonomyParams) (MemoryTaxonomyResult, error) {
	f.taxonomyParams = params
	if err := f.record("queryTaxonomyOptions", scope); err != nil {
		return MemoryTaxonomyResult{}, err
	}
	return f.taxonomyResult, nil
}

func (f *fakeMemoryPort) AddContextMemory(ctx context.Context, scope Scope, input MemoryContextInput) (MemoryCreateResult, error) {
	f.contextInput = input
	if err := f.record("addContextMemory", scope); err != nil {
		return MemoryCreateResult{}, err
	}
	return f.createResult, nil
}

func (f *fakeMemoryPort) AddActivityMemory(ctx context.Context, scope Scope, input MemoryActivityInput) (MemoryCreateResult, error) {
	f.activityInput = input
	if err := f.record("addActivityMemory", scope); err != nil {
		return MemoryCreateResult{}, err
	}
	return f.createResult, nil
}

func (f *fakeMemoryPort) AddIdentityMemory(ctx context.Context, scope Scope, input MemoryIdentityInput) (MemoryCreateResult, error) {
	f.identityInput = input
	if err := f.record("addIdentityMemory", scope); err != nil {
		return MemoryCreateResult{}, err
	}
	return f.createResult, nil
}

func (f *fakeMemoryPort) AddPreferenceMemory(ctx context.Context, scope Scope, input MemoryPreferenceInput) (MemoryCreateResult, error) {
	f.preferenceInput = input
	if err := f.record("addPreferenceMemory", scope); err != nil {
		return MemoryCreateResult{}, err
	}
	return f.createResult, nil
}

func (f *fakeMemoryPort) UpdateIdentityMemory(ctx context.Context, scope Scope, input MemoryUpdateIdentityInput) (string, error) {
	f.updateInput = input
	if err := f.record("updateIdentityMemory", scope); err != nil {
		return "", err
	}
	return f.updateResult, nil
}

func (f *fakeMemoryPort) RemoveIdentityMemory(ctx context.Context, scope Scope, id, reason string) (string, error) {
	f.removeID = id
	f.removeReason = reason
	if err := f.record("removeIdentityMemory", scope); err != nil {
		return "", err
	}
	return f.removeResult, nil
}

func memoryScope() Scope {
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		Permissions: []string{PermissionMemoryRead, PermissionMemoryWrite},
	}
}

func validContextArgs() map[string]any {
	return map[string]any{
		"title":          "Project launch",
		"summary":        "Ship the new release",
		"details":        "Release train details",
		"memoryCategory": "work",
		"memoryType":     "context",
		"tags":           []string{"launch"},
		"sourceIds":      []string{"msg_1"},
		"withContext": map[string]any{
			"title":              "Launch context",
			"description":        "Ongoing release",
			"type":               "project",
			"currentStatus":      "ongoing",
			"scoreImpact":        0.8,
			"scoreUrgency":       0.5,
			"labels":             []string{"release"},
			"associatedObjects":  []any{},
			"associatedSubjects": []any{},
		},
	}
}

func validActivityArgs() map[string]any {
	return map[string]any{
		"title":          "Team meeting",
		"summary":        "Reviewed roadmap",
		"details":        "Weekly sync",
		"memoryCategory": "work",
		"memoryType":     "activity",
		"tags":           []string{"meeting"},
		"sourceIds":      []string{"msg_2"},
		"withActivity": map[string]any{
			"narrative":           "We reviewed the roadmap.",
			"type":                "meeting",
			"status":              "completed",
			"timezone":            "Asia/Singapore",
			"startsAt":            "2026-12-21T10:00:00Z",
			"endsAt":              "2026-12-21T11:00:00Z",
			"feedback":            "productive",
			"notes":               "notes",
			"tags":                []string{"roadmap"},
			"metadata":            map[string]any{"room": "A"},
			"associatedLocations": []any{},
			"associatedObjects":   []any{},
			"associatedSubjects":  []any{},
		},
	}
}

func validIdentityArgs() map[string]any {
	return map[string]any{
		"title":          "Maintainer",
		"summary":        "Open source maintainer",
		"details":        "Maintains infra",
		"memoryCategory": "identity",
		"memoryType":     "fact",
		"tags":           []string{"oss"},
		"withIdentity": map[string]any{
			"description":     "Trusted open-source maintainer",
			"role":            "maintainer",
			"relationship":    "friend",
			"type":            "professional",
			"episodicDate":    "2026-01-01",
			"sourceEvidence":  "said so",
			"extractedLabels": []string{"oss"},
			"sourceIds":       []string{"msg_3"},
			"scoreConfidence": 0.9,
		},
	}
}

func validPreferenceArgs() map[string]any {
	return map[string]any{
		"title":          "Concise replies",
		"summary":        "Prefers short answers",
		"details":        "No long preambles",
		"memoryCategory": "communication",
		"memoryType":     "preference",
		"tags":           []string{"style"},
		"withPreference": map[string]any{
			"conclusionDirectives": "Answer concisely.",
			"type":                 "communication",
			"scorePriority":        0.7,
			"extractedLabels":      []string{"style"},
			"extractedScopes":      []string{"chat"},
			"suggestions":          []string{"avoid filler"},
			"appContext": map[string]any{
				"app": "lobehub", "feature": "chat", "route": "/", "surface": "chat",
			},
			"originContext": map[string]any{
				"actor": "User", "applicableWhen": "always", "notApplicableWhen": nil,
				"scenario": "chat", "trigger": "asked",
			},
		},
	}
}

func TestMemoryToolReadActions(t *testing.T) {
	port := &fakeMemoryPort{
		searchResult: MemorySearchResult{
			Contexts: []map[string]any{{"id": "ctx_1"}},
		},
		taxonomyResult: MemoryTaxonomyResult{
			Categories: []MemoryTaxonomyOption{{Value: "work", Count: 2}},
		},
	}
	tool, err := NewMemoryTool(port)
	if err != nil {
		t.Fatalf("NewMemoryTool: %v", err)
	}
	registry := newToolRegistry(t, tool)

	search := executeOK(t, registry, Call{
		Identifier: MemoryIdentifier,
		Action:     "searchUserMemory",
		Arguments: mustArgs(t, map[string]any{
			"queries":       []string{"release", ""},
			"categories":    []string{"work"},
			"tags":          []string{"launch"},
			"labels":        []string{"urgent"},
			"types":         []string{"context"},
			"status":        []string{"ongoing"},
			"relationships": []string{"friend"},
			"layers":        []string{"context"},
			"timeIntent":    map[string]any{"selector": "today"},
			"timeRange":     map[string]any{"field": "createdAt", "start": "2026-01-01T00:00:00Z"},
			"topK":          map[string]any{"contexts": 3},
		}),
		Scope: memoryScope(),
	})
	if port.lastAction != "searchUserMemory" {
		t.Fatalf("last action = %q", port.lastAction)
	}
	if len(port.searchParams.Queries) != 1 || port.searchParams.Queries[0] != "release" {
		t.Fatalf("queries = %#v", port.searchParams.Queries)
	}
	if port.searchParams.TopK["contexts"] != 3 || port.searchParams.Layers[0] != "context" ||
		port.searchParams.TimeIntent["selector"] != "today" || port.searchParams.Relationships[0] != "friend" {
		t.Fatalf("search params = %#v", port.searchParams)
	}
	if port.scope.UserID != "user-1" || port.scope.WorkspaceID != "ws-1" {
		t.Fatalf("scope not forwarded: %#v", port.scope)
	}
	if search.Content != "found 1 memories" {
		t.Fatalf("search content = %q", search.Content)
	}

	taxonomy := executeOK(t, registry, Call{
		Identifier: MemoryIdentifier,
		Action:     "queryTaxonomyOptions",
		Arguments: mustArgs(t, map[string]any{
			"include": []string{"categories"}, "layers": []string{"context"}, "limit": 5, "q": "work",
		}),
		Scope: memoryScope(),
	})
	if port.taxonomyParams.Limit != 5 || port.taxonomyParams.Query != "work" ||
		port.taxonomyParams.Include[0] != "categories" {
		t.Fatalf("taxonomy params = %#v", port.taxonomyParams)
	}
	// Output is typed on the Execution; verify it normalized empty buckets.
	taxResult, ok := taxonomy.Output.(MemoryTaxonomyResult)
	if !ok {
		t.Fatalf("taxonomy output type = %T", taxonomy.Output)
	}
	if len(taxResult.Categories) != 1 || taxResult.Categories[0].Value != "work" ||
		taxResult.Tags == nil || taxResult.HasMore == nil {
		t.Fatalf("taxonomy output = %#v", taxResult)
	}

	// Defaults apply when filters are omitted.
	executeOK(t, registry, Call{
		Identifier: MemoryIdentifier,
		Action:     "queryTaxonomyOptions",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope:      memoryScope(),
	})
	if port.taxonomyParams.Limit != 20 {
		t.Fatalf("taxonomy default limit = %d", port.taxonomyParams.Limit)
	}
}

func TestMemoryToolWriteActions(t *testing.T) {
	port := &fakeMemoryPort{createResult: MemoryCreateResult{MemoryID: "mem_1", ChildID: "child_1"}}
	tool, err := NewMemoryTool(port)
	if err != nil {
		t.Fatalf("NewMemoryTool: %v", err)
	}
	registry := newToolRegistry(t, tool)

	ctxResult := executeOK(t, registry, Call{
		Identifier: MemoryIdentifier,
		Action:     "addContextMemory",
		Arguments:  mustArgs(t, validContextArgs()),
		Scope:      memoryScope(),
	})
	if port.contextInput.MemoryType != "context" || port.contextInput.WithContext.CurrentStatus != "ongoing" ||
		port.contextInput.WithContext.ScoreImpact != 0.8 ||
		len(port.contextInput.Tags) != 1 || port.contextInput.SourceIDs[0] != "msg_1" {
		t.Fatalf("context input = %#v", port.contextInput)
	}
	ctxOut := outputMap(t, ctxResult)
	if ctxOut["memoryId"] != "mem_1" || ctxOut["contextId"] != "child_1" {
		t.Fatalf("context output = %#v", ctxOut)
	}

	activityArgs := validActivityArgs()
	activityArgs["withActivity"].(map[string]any)["status"] = "completed"
	activityResult := executeOK(t, registry, Call{
		Identifier: MemoryIdentifier,
		Action:     "addActivityMemory",
		Arguments:  mustArgs(t, activityArgs),
		Scope:      memoryScope(),
	})
	if port.activityInput.WithActivity.Narrative != "We reviewed the roadmap." ||
		port.activityInput.WithActivity.Type != "meeting" ||
		port.activityInput.WithActivity.Metadata["room"] != "A" {
		t.Fatalf("activity input = %#v", port.activityInput)
	}
	if outputMap(t, activityResult)["activityId"] != "child_1" {
		t.Fatalf("activity output = %#v", activityResult)
	}

	identityResult := executeOK(t, registry, Call{
		Identifier: MemoryIdentifier,
		Action:     "addIdentityMemory",
		Arguments:  mustArgs(t, validIdentityArgs()),
		Scope:      memoryScope(),
	})
	if port.identityInput.WithIdentity.Relationship != "friend" ||
		port.identityInput.WithIdentity.ScoreConfidence != 0.9 ||
		port.identityInput.WithIdentity.SourceEvidence != "said so" {
		t.Fatalf("identity input = %#v", port.identityInput)
	}
	if outputMap(t, identityResult)["identityId"] != "child_1" {
		t.Fatalf("identity output = %#v", identityResult)
	}

	preferenceResult := executeOK(t, registry, Call{
		Identifier: MemoryIdentifier,
		Action:     "addPreferenceMemory",
		Arguments:  mustArgs(t, validPreferenceArgs()),
		Scope:      memoryScope(),
	})
	if port.preferenceInput.WithPreference.ConclusionDirectives != "Answer concisely." ||
		port.preferenceInput.WithPreference.ScorePriority != 0.7 ||
		port.preferenceInput.WithPreference.AppContext["app"] != "lobehub" ||
		port.preferenceInput.WithPreference.OriginContext["actor"] != "User" {
		t.Fatalf("preference input = %#v", port.preferenceInput)
	}
	if outputMap(t, preferenceResult)["preferenceId"] != "child_1" {
		t.Fatalf("preference output = %#v", preferenceResult)
	}

	port.updateResult = "ident_updated"
	updated := executeOK(t, registry, Call{
		Identifier: MemoryIdentifier,
		Action:     "updateIdentityMemory",
		Arguments: mustArgs(t, map[string]any{
			"id":            "ident_1",
			"mergeStrategy": "merge",
			"set": map[string]any{
				"title": "Updated title",
				"withIdentity": map[string]any{
					"description":     "Updated",
					"extractedLabels": []string{"new"},
					"role":            "lead",
				},
			},
		}),
		Scope: memoryScope(),
	})
	if port.updateInput.ID != "ident_1" || port.updateInput.MergeStrategy != "merge" ||
		port.updateInput.Set["title"] != "Updated title" {
		t.Fatalf("update input = %#v", port.updateInput)
	}
	if outputMap(t, updated)["identityId"] != "ident_updated" {
		t.Fatalf("update output = %#v", updated)
	}

	port.removeResult = "ident_1"
	removed := executeOK(t, registry, Call{
		Identifier: MemoryIdentifier,
		Action:     "removeIdentityMemory",
		Arguments:  mustArgs(t, map[string]any{"id": "ident_1", "reason": "obsolete"}),
		Scope:      memoryScope(),
	})
	if port.removeID != "ident_1" || port.removeReason != "obsolete" {
		t.Fatalf("remove args = %q %q", port.removeID, port.removeReason)
	}
	if outputMap(t, removed)["identityId"] != "ident_1" || outputMap(t, removed)["reason"] != "obsolete" {
		t.Fatalf("remove output = %#v", removed)
	}
}

func TestMemoryToolErrorsAndPermissions(t *testing.T) {
	port := &fakeMemoryPort{}
	tool, err := NewMemoryTool(port)
	if err != nil {
		t.Fatalf("NewMemoryTool: %v", err)
	}
	registry := newToolRegistry(t, tool)

	// Unauthenticated and permission boundaries.
	toolErr := executeErr(t, registry, Call{
		Identifier: MemoryIdentifier,
		Action:     "searchUserMemory",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope:      Scope{Permissions: []string{PermissionMemoryRead}},
	})
	if toolErr.Code != ErrorCodeUnauthenticated {
		t.Fatalf("unauthenticated = %#v", toolErr)
	}
	toolErr = executeErr(t, registry, Call{
		Identifier: MemoryIdentifier,
		Action:     "searchUserMemory",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope:      Scope{UserID: "u", Permissions: []string{PermissionMemoryWrite}},
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("read permission = %#v", toolErr)
	}
	toolErr = executeErr(t, registry, Call{
		Identifier: MemoryIdentifier,
		Action:     "addContextMemory",
		Arguments:  mustArgs(t, validContextArgs()),
		Scope:      Scope{UserID: "u", Permissions: []string{PermissionMemoryRead}},
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("write permission = %#v", toolErr)
	}

	// Schema/required validation failures.
	badContext := validContextArgs()
	delete(badContext, "summary")
	badActivity := validActivityArgs()
	badActivity["memoryType"] = "fact"
	badNested := validContextArgs()
	nested := badNested["withContext"].(map[string]any)
	delete(nested, "title")
	badEnum := validContextArgs()
	badEnum["memoryType"] = "not-a-type"
	invalidCases := []struct {
		action string
		args   map[string]any
	}{
		{"addContextMemory", badContext},
		{"addContextMemory", badNested},
		{"addContextMemory", badEnum},
		{"addActivityMemory", badActivity},
		{"updateIdentityMemory", map[string]any{"id": "ident_1"}},
		{"updateIdentityMemory", map[string]any{"id": "ident_1", "mergeStrategy": "merge", "set": map[string]any{}}},
		{"removeIdentityMemory", map[string]any{"id": "ident_1"}},
		{"searchUserMemory", map[string]any{"layers": []string{"invalid"}}},
		{"queryTaxonomyOptions", map[string]any{"limit": 0}},
	}
	for _, tc := range invalidCases {
		call := Call{
			Identifier: MemoryIdentifier,
			Action:     tc.action,
			Arguments:  mustArgs(t, tc.args),
			Scope:      memoryScope(),
		}
		toolErr := executeErr(t, registry, call)
		if toolErr.Code != ErrorCodeInvalidArguments {
			t.Fatalf("%s invalid args code = %q (%s)", tc.action, toolErr.Code, toolErr.Message)
		}
	}

	// Port error classification and sanitization.
	port.err = ErrNotFound
	toolErr = executeErr(t, registry, Call{
		Identifier: MemoryIdentifier,
		Action:     "removeIdentityMemory",
		Arguments:  mustArgs(t, map[string]any{"id": "missing", "reason": "cleanup"}),
		Scope:      memoryScope(),
	})
	if toolErr.Code != ErrorCodeNotFound {
		t.Fatalf("port not found = %#v", toolErr)
	}
	port.err = errors.New("embedding provider secret token leaked")
	toolErr = executeErr(t, registry, Call{
		Identifier: MemoryIdentifier,
		Action:     "searchUserMemory",
		Arguments:  mustArgs(t, map[string]any{"queries": []string{"x"}}),
		Scope:      memoryScope(),
	})
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("port internal = %#v", toolErr)
	}
}
