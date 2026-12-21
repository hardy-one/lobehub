package tools

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"testing"
)

type stubA2UIPort struct{ A2UIPort }
type stubArtboardPort struct{ ArtboardPort }
type stubCanvasPort struct{ CanvasPort }
type stubDashboardPort struct{ DashboardPort }
type stubAttachmentsPort struct{ AttachmentsPort }
type stubAUVPort struct{ AUVPort }

func baseBuiltinDependencies() BuiltinDependencies {
	return BuiltinDependencies{
		KnowledgeBase: &stubKnowledgeBasePort{},
		Memory:        &stubMemoryPort{},
		Message:       &stubMessagePort{},
		Task:          &stubTaskPort{},
		Goal:          &stubGoalPort{},
	}
}

func uiBuiltinDependencies() *BuiltinUIDependencies {
	return &BuiltinUIDependencies{
		A2UI:        &stubA2UIPort{},
		Artboard:    &stubArtboardPort{},
		Canvas:      &stubCanvasPort{},
		Dashboard:   &stubDashboardPort{},
		Attachments: &stubAttachmentsPort{},
		AUV:         &stubAUVPort{},
	}
}

func TestNewUIBuiltinToolsRequiresAllPorts(t *testing.T) {
	if tools, err := NewUIBuiltinTools(*uiBuiltinDependencies()); err != nil || len(tools) != 6 {
		t.Fatalf("NewUIBuiltinTools = %d tools, %v", len(tools), err)
	}
	mutations := map[string]func(*BuiltinUIDependencies){
		"A2UI":        func(d *BuiltinUIDependencies) { d.A2UI = nil },
		"Artboard":    func(d *BuiltinUIDependencies) { d.Artboard = nil },
		"Canvas":      func(d *BuiltinUIDependencies) { d.Canvas = nil },
		"Dashboard":   func(d *BuiltinUIDependencies) { d.Dashboard = nil },
		"Attachments": func(d *BuiltinUIDependencies) { d.Attachments = nil },
		"AUV":         func(d *BuiltinUIDependencies) { d.AUV = nil },
	}
	for name, mutate := range mutations {
		deps := *uiBuiltinDependencies()
		mutate(&deps)
		if _, err := NewUIBuiltinTools(deps); err == nil {
			t.Fatalf("missing %s port accepted", name)
		}
		base := baseBuiltinDependencies()
		base.UI = &deps
		if _, err := NewBuiltinTools(base); err == nil {
			t.Fatalf("NewBuiltinTools accepted UI deps missing %s", name)
		}
	}

	// The first-batch contract stays intact when UI is nil.
	base := baseBuiltinDependencies()
	if tools, err := NewBuiltinTools(base); err != nil || len(tools) != 6 {
		t.Fatalf("base NewBuiltinTools = %d tools, %v", len(tools), err)
	}
}

func TestNewBuiltinRegistryWithUIRegistersAllTools(t *testing.T) {
	deps := baseBuiltinDependencies()
	deps.UI = uiBuiltinDependencies()
	registry, err := NewBuiltinRegistry(deps)
	if err != nil {
		t.Fatalf("NewBuiltinRegistry: %v", err)
	}
	identifiers := registry.Identifiers()
	want := append([]string(nil), BuiltinIdentifiers()...)
	want = append(want, UIBuiltinIdentifiers()...)
	sort.Strings(want)
	if len(identifiers) != len(want) {
		t.Fatalf("identifiers = %#v, want %#v", identifiers, want)
	}
	for index := range want {
		if identifiers[index] != want[index] {
			t.Fatalf("identifiers = %#v, want %#v", identifiers, want)
		}
	}
	if !registry.Has(LegacyGoalIdentifier) || !registry.Has(LegacyDashboardIdentifier) {
		t.Fatal("legacy aliases not registered")
	}

	manifests := registry.List()
	if len(manifests) != 12 {
		t.Fatalf("manifests = %d, want 12", len(manifests))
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
		}
	}
	for _, id := range UIBuiltinIdentifiers() {
		if !byID[id].RequiresActor {
			t.Fatalf("%s should require an actor", id)
		}
	}
}

func TestBuiltinRegistryExecutesUIToolsThroughRegistry(t *testing.T) {
	attachments := &fakeAttachmentsPort{
		result: []AttachmentContent{{Content: "hello", FileID: "file_1", Filename: "a.txt"}},
	}
	auv := &fakeAUVPort{result: AUVCommandResult{Argv: []string{"invoke", "display.list"}}}
	deps := baseBuiltinDependencies()
	deps.UI = &BuiltinUIDependencies{
		A2UI:        &stubA2UIPort{},
		Artboard:    &stubArtboardPort{},
		Canvas:      &stubCanvasPort{},
		Dashboard:   &stubDashboardPort{},
		Attachments: attachments,
		AUV:         auv,
	}
	registry, err := NewBuiltinRegistry(deps)
	if err != nil {
		t.Fatalf("NewBuiltinRegistry: %v", err)
	}

	result, err := registry.Execute(context.Background(), Call{
		Identifier: AttachmentsIdentifier,
		Action:     "readAttachment",
		Arguments:  json.RawMessage(`{"fileId":"file_1"}`),
		Scope: Scope{
			UserID:      "user-1",
			WorkspaceID: "ws-1",
			Permissions: []string{PermissionAttachmentsRead},
		},
	})
	if err != nil || !result.Success || attachments.calls != 1 {
		t.Fatalf("attachments execution = %#v, %v (calls=%d)", result, err, attachments.calls)
	}

	_, err = registry.Execute(context.Background(), Call{
		Identifier: AUVIdentifier,
		Action:     "runCommand",
		Arguments:  json.RawMessage(`{"argv":["invoke","display.list"]}`),
		Scope: Scope{
			UserID:      "user-1",
			Permissions: []string{PermissionComputerUseExecute},
		},
	})
	var toolErr *Error
	if !errors.As(err, &toolErr) || toolErr.Code != ErrorCodeInterventionRequired {
		t.Fatalf("unapproved AUV through registry = %v", err)
	}
	if auv.calls != 0 {
		t.Fatal("AUV port called without approval")
	}
}
