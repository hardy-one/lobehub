package tools

import (
	"context"
	"errors"
	"testing"
)

type fakeSkillStorePort struct {
	SkillStorePort
	scope     Scope
	searchIn  SkillStoreSearchInput
	imported  string
	importURL string
	err       error
}

func (f *fakeSkillStorePort) SearchSkills(_ context.Context, scope Scope, input SkillStoreSearchInput) (SkillStoreSearchResult, error) {
	f.scope, f.searchIn = scope, input
	return SkillStoreSearchResult{
		Items: []SkillMarketItem{{Identifier: "market.skill", Name: "Market Skill"}},
		Page:  input.Page, PageSize: input.PageSize, Total: 1,
	}, f.err
}

func (f *fakeSkillStorePort) ImportFromMarket(_ context.Context, scope Scope, identifier string) (SkillImportResult, error) {
	f.scope, f.imported = scope, identifier
	return SkillImportResult{Name: identifier, SkillID: "skill-1", Status: "created", Success: true}, f.err
}

func (f *fakeSkillStorePort) ImportSkill(_ context.Context, scope Scope, _, rawURL string) (SkillImportResult, error) {
	f.scope, f.importURL = scope, rawURL
	return SkillImportResult{Name: "Imported", SkillID: "skill-2", Status: "created", Success: true}, f.err
}

func TestSkillStoreToolManifestAndExecution(t *testing.T) {
	port := &fakeSkillStorePort{}
	tool, err := NewSkillStoreTool(port)
	if err != nil {
		t.Fatalf("NewSkillStoreTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	if len(tool.Manifest().Actions) != 3 {
		t.Fatalf("actions = %d", len(tool.Manifest().Actions))
	}
	importAction, _ := tool.Manifest().Action("importFromMarket")
	if importAction.Intervention.Mode != InterventionRequired || importAction.Intervention.Type != "skill_install" {
		t.Fatalf("import policy = %#v", importAction.Intervention)
	}
	scope := Scope{
		UserID: "user-1", WorkspaceID: "ws-1",
		Permissions: []string{PermissionSkillStoreRead, PermissionSkillStoreWrite},
	}
	searchCall := Call{
		Identifier: SkillStoreIdentifier, Action: "searchSkill",
		Arguments: mustArgs(t, map[string]any{"query": "report"}), Scope: scope,
	}
	result := executeOK(t, registry, searchCall)
	if port.scope.UserID != "user-1" || port.searchIn.Page != 1 || port.searchIn.PageSize != 10 {
		t.Fatalf("search forwarded = %#v / %#v", port.scope, port.searchIn)
	}
	if outputMap(t, result)["total"] != 1 {
		t.Fatalf("search output = %#v", result.Output)
	}
	assertBatchInvalidArguments(t, registry, Call{
		Identifier: SkillStoreIdentifier, Action: "searchSkill",
		Arguments: mustArgs(t, map[string]any{"page": 0}), Scope: scope,
	})

	importCall := Call{
		Identifier: SkillStoreIdentifier, Action: "importFromMarket",
		Arguments: mustArgs(t, map[string]any{"identifier": "market.skill"}), Scope: scope,
	}
	if errCode := executeErr(t, registry, importCall).Code; errCode != ErrorCodeInterventionRequired {
		t.Fatalf("import approval code = %q", errCode)
	}
	importCall.Approved = true
	executeOK(t, registry, importCall)
	if port.imported != "market.skill" {
		t.Fatalf("import identifier = %q", port.imported)
	}
	assertBatchInvalidArguments(t, registry, Call{
		Identifier: SkillStoreIdentifier, Action: "importSkill",
		Arguments: mustArgs(t, map[string]any{"type": "url", "url": "file:///tmp/skill"}),
		Scope:     scope, Approved: true,
	})
	assertBatchPermissionDenied(t, registry, searchCall)
	assertBatchUnknownAction(t, registry, SkillStoreIdentifier, scope)

	port.err = ErrUnavailable
	if errCode := executeErr(t, registry, searchCall).Code; errCode != ErrorCodeUnavailable {
		t.Fatalf("port unavailable code = %q", errCode)
	}
	port.err = errors.New("market secret")
	assertBatchInternalSanitized(t, registry, searchCall)
}
