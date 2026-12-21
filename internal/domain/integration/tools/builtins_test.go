package tools

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"testing"
)

// minimal ports only used to satisfy NewBuiltinTools registration tests; all
// tool tests use richer fakes in their own files.

type stubKnowledgeBasePort struct{ KnowledgeBasePort }
type stubMemoryPort struct{ MemoryPort }
type stubMessagePort struct{ MessagePort }
type stubTaskPort struct{ TaskPort }
type stubGoalPort struct{ GoalPort }
type stubWorkPort struct{ WorkPort }
type stubAgentBuilderPort struct{ AgentBuilderPort }
type stubAgentDocumentsPort struct{ AgentDocumentsPort }
type stubAgentManagementPort struct{ AgentManagementPort }
type stubAgentSignalPort struct{ AgentSignalPort }
type stubGroupAgentBuilderPort struct{ GroupAgentBuilderPort }
type stubGroupManagementPort struct{ GroupManagementPort }
type stubLobeAgentPort struct{ LobeAgentPort }
type stubSkillsPort struct{ SkillsPort }
type stubSkillStorePort struct{ SkillStorePort }
type stubSkillMaintainerPort struct{ SkillMaintainerPort }
type stubProjectPort struct{ ProjectPort }
type stubNotebookPort struct{ NotebookPort }
type stubPageAgentPort struct{ PageAgentPort }
type stubBriefPort struct{ BriefPort }
type stubVerifyPort struct{ VerifyPort }
type stubAcceptanceEvidencePort struct{ AcceptanceEvidencePort }
type stubSelfIterationPort struct{ SelfIterationPort }
type stubActivatorPort struct{ ActivatorPort }
type stubCredsPort struct{ CredsPort }
type stubUserInteractionPort struct{ UserInteractionPort }

func stubBuiltinDeps() BuiltinDependencies {
	return BuiltinDependencies{
		KnowledgeBase:     &stubKnowledgeBasePort{},
		Memory:            &stubMemoryPort{},
		Message:           &stubMessagePort{},
		Task:              &stubTaskPort{},
		Goal:              &stubGoalPort{},
		Work:              &stubWorkPort{},
		AgentBuilder:      &stubAgentBuilderPort{},
		AgentDocuments:    &stubAgentDocumentsPort{},
		AgentManagement:   &stubAgentManagementPort{},
		AgentSignal:       &stubAgentSignalPort{},
		GroupAgentBuilder: &stubGroupAgentBuilderPort{},
		GroupManagement:   &stubGroupManagementPort{},
		LobeAgent:         &stubLobeAgentPort{},
		Skills:            &stubSkillsPort{},
		SkillStore:        &stubSkillStorePort{},
		SkillMaintainer:   &stubSkillMaintainerPort{},
		Project:           &stubProjectPort{},
		ContentInteraction: ContentInteractionDependencies{
			Notebook:           &stubNotebookPort{},
			PageAgent:          &stubPageAgentPort{},
			Brief:              &stubBriefPort{},
			Verify:             &stubVerifyPort{},
			AcceptanceEvidence: &stubAcceptanceEvidencePort{},
			SelfIteration:      &stubSelfIterationPort{},
			Activator:          &stubActivatorPort{},
			Creds:              &stubCredsPort{},
			UserInteraction:    &stubUserInteractionPort{},
		},
	}
}

func TestNewBuiltinToolsRequiresAllPorts(t *testing.T) {
	base := stubBuiltinDeps()
	if tools, err := NewBuiltinTools(base); err != nil || len(tools) != 30 {
		t.Fatalf("NewBuiltinTools base = %d tools, %v", len(tools), err)
	}
	for name, mutate := range map[string]func(*BuiltinDependencies){
		"KnowledgeBase":     func(d *BuiltinDependencies) { d.KnowledgeBase = nil },
		"Memory":            func(d *BuiltinDependencies) { d.Memory = nil },
		"Message":           func(d *BuiltinDependencies) { d.Message = nil },
		"Task":              func(d *BuiltinDependencies) { d.Task = nil },
		"Goal":              func(d *BuiltinDependencies) { d.Goal = nil },
		"Work":              func(d *BuiltinDependencies) { d.Work = nil },
		"AgentBuilder":      func(d *BuiltinDependencies) { d.AgentBuilder = nil },
		"AgentDocuments":    func(d *BuiltinDependencies) { d.AgentDocuments = nil },
		"AgentManagement":   func(d *BuiltinDependencies) { d.AgentManagement = nil },
		"AgentSignal":       func(d *BuiltinDependencies) { d.AgentSignal = nil },
		"GroupAgentBuilder": func(d *BuiltinDependencies) { d.GroupAgentBuilder = nil },
		"GroupManagement":   func(d *BuiltinDependencies) { d.GroupManagement = nil },
		"LobeAgent":         func(d *BuiltinDependencies) { d.LobeAgent = nil },
		"Skills":            func(d *BuiltinDependencies) { d.Skills = nil },
		"SkillStore":        func(d *BuiltinDependencies) { d.SkillStore = nil },
		"SkillMaintainer":   func(d *BuiltinDependencies) { d.SkillMaintainer = nil },
		"Project":           func(d *BuiltinDependencies) { d.Project = nil },
	} {
		deps := base
		mutate(&deps)
		if _, err := NewBuiltinTools(deps); err == nil {
			t.Fatalf("missing %s port accepted", name)
		}
	}
	contentPorts := map[string]func(*ContentInteractionDependencies){
		"Notebook":           func(d *ContentInteractionDependencies) { d.Notebook = nil },
		"PageAgent":          func(d *ContentInteractionDependencies) { d.PageAgent = nil },
		"Brief":              func(d *ContentInteractionDependencies) { d.Brief = nil },
		"Verify":             func(d *ContentInteractionDependencies) { d.Verify = nil },
		"AcceptanceEvidence": func(d *ContentInteractionDependencies) { d.AcceptanceEvidence = nil },
		"SelfIteration":      func(d *ContentInteractionDependencies) { d.SelfIteration = nil },
		"Activator":          func(d *ContentInteractionDependencies) { d.Activator = nil },
		"Creds":              func(d *ContentInteractionDependencies) { d.Creds = nil },
		"UserInteraction":    func(d *ContentInteractionDependencies) { d.UserInteraction = nil },
	}
	for name, mutate := range contentPorts {
		deps := base
		mutate(&deps.ContentInteraction)
		if _, err := NewBuiltinTools(deps); err == nil {
			t.Fatalf("missing content %s port accepted", name)
		}
	}
}

func TestBuiltinRegistryManifests(t *testing.T) {
	registry, err := NewBuiltinRegistry(stubBuiltinDeps())
	if err != nil {
		t.Fatalf("NewBuiltinRegistry: %v", err)
	}
	identifiers := registry.Identifiers()
	want := append([]string(nil), BuiltinIdentifiers()...)
	sort.Strings(want)
	if len(identifiers) != len(want) {
		t.Fatalf("identifiers = %#v, want %#v", identifiers, want)
	}
	for i := range want {
		if identifiers[i] != want[i] {
			t.Fatalf("identifiers = %#v, want %#v", identifiers, want)
		}
	}
	if !registry.Has(LegacyGoalIdentifier) {
		t.Fatal("legacy goal alias not registered")
	}
	manifests := registry.List()
	if len(manifests) != 30 {
		t.Fatalf("manifests = %d", len(manifests))
	}
	byID := map[string]Manifest{}
	for _, manifest := range manifests {
		byID[manifest.Identifier] = manifest
		if manifest.Type != "builtin" {
			t.Fatalf("%s type = %q", manifest.Identifier, manifest.Type)
		}
		if len(manifest.Actions) == 0 {
			t.Fatalf("%s has no actions", manifest.Identifier)
		}
		if _, err := json.Marshal(manifest); err != nil {
			t.Fatalf("%s manifest not JSON serializable: %v", manifest.Identifier, err)
		}
		for _, action := range manifest.Actions {
			if action.Intervention.Normalized().Mode == "" {
				t.Fatalf("%s.%s missing intervention mode", manifest.Identifier, action.Name)
			}
			if _, ok := action.Parameters["type"]; !ok {
				t.Fatalf("%s.%s parameters schema has no type", manifest.Identifier, action.Name)
			}
			if len(action.Permissions) == 0 {
				t.Fatalf("%s.%s has no permission declaration", manifest.Identifier, action.Name)
			}
		}
	}
	for _, id := range []string{
		KnowledgeBaseIdentifier, MemoryIdentifier, MessageIdentifier, TaskIdentifier, GoalIdentifier,
		NotebookIdentifier, PageAgentIdentifier, BriefIdentifier, VerifyIdentifier,
		AcceptanceEvidenceIdentifier, SelfIterationIdentifier, ActivatorIdentifier,
		CredsIdentifier, UserInteractionIdentifier,
	} {
		if !byID[id].RequiresActor {
			t.Fatalf("%s should require an actor", id)
		}
	}
	if byID[CalculatorIdentifier].RequiresActor {
		t.Fatal("calculator should not require an actor")
	}
	goalAction, ok := byID[GoalIdentifier].Action("createGoal")
	if !ok {
		t.Fatal("goal createGoal missing")
	}
	if goalAction.Intervention.Mode != InterventionAlways ||
		goalAction.Intervention.Type != "goal_creation" {
		t.Fatalf("goal intervention = %#v", goalAction.Intervention)
	}
	memorySearch, ok := byID[MemoryIdentifier].Action("searchUserMemory")
	if !ok || memorySearch.MaxCallsPerOperation != 20 {
		t.Fatalf("memory search manifest = %#v", memorySearch)
	}
	for _, id := range []string{
		WorkIdentifier, AgentBuilderIdentifier, AgentDocumentsIdentifier, AgentManagementIdentifier,
		AgentSignalReviewIdentifier, AgentSignalReflectionIdentifier, AgentSignalFeedbackIdentifier,
		AgentSignalSkillMgrIdentifier, GroupAgentBuilderIdentifier, GroupManagementIdentifier,
		LobeAgentIdentifier, SkillsIdentifier, SkillStoreIdentifier, SkillMaintainerIdentifier, ProjectIdentifier,
	} {
		if _, ok := byID[id]; !ok {
			t.Fatalf("missing second-batch manifest %s", id)
		}
		if !byID[id].RequiresActor {
			t.Fatalf("%s should require an actor", id)
		}
	}
}

func TestBuiltinRegistryIncludesAllBatches(t *testing.T) {
	deps := stubBuiltinDeps()
	deps.UI = uiBuiltinDependencies()
	tier2, _, _, _, _ := tier2TestDeps()
	deps.Tier2 = &tier2

	registry, err := NewBuiltinRegistry(deps)
	if err != nil {
		t.Fatalf("NewBuiltinRegistry: %v", err)
	}
	want := append([]string{}, BuiltinIdentifiers()...)
	want = append(want, UIBuiltinIdentifiers()...)
	want = append(want, Tier2Identifiers()...)
	sort.Strings(want)
	got := registry.Identifiers()
	if len(got) != 47 || len(want) != 47 {
		t.Fatalf("identifiers = %d (%v), want 47 (%v)", len(got), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("identifiers = %v, want %v", got, want)
		}
	}
	for _, alias := range []string{
		LegacyGoalIdentifier,
		LegacySkillsIdentifier,
		LegacyDashboardIdentifier,
	} {
		if !registry.Has(alias) {
			t.Fatalf("legacy alias %s is not registered", alias)
		}
	}
}

func TestBuiltinRegistryExecuteCalculatorThroughRegistry(t *testing.T) {
	registry, err := NewBuiltinRegistry(stubBuiltinDeps())
	if err != nil {
		t.Fatalf("NewBuiltinRegistry: %v", err)
	}
	result, err := registry.Execute(context.Background(), Call{
		Identifier: CalculatorIdentifier,
		Action:     "calculate",
		Arguments:  json.RawMessage(`{"expression":"2 + 3 * 4"}`),
		Scope:      Scope{Permissions: []string{PermissionCalculatorUse}},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !result.Success || result.Content != "14" {
		t.Fatalf("result = %#v", result)
	}

	_, err = registry.Execute(context.Background(), Call{
		Identifier: CalculatorIdentifier,
		Action:     "calculate",
		Arguments:  json.RawMessage(`{"expression":"2 + 2"}`),
		Scope:      Scope{Permissions: []string{PermissionKnowledgeBaseRead}},
	})
	var toolErr *Error
	if !errors.As(err, &toolErr) || toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("permission error = %v", err)
	}
}
