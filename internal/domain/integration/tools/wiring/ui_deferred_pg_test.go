package wiring_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

func TestA2UIAndComputerUseFailClosed(t *testing.T) {
	registry := uiRegistry(t)
	if !registry.Has(tools.A2UIIdentifier) || !registry.Has(tools.AUVIdentifier) {
		t.Fatal("deferred UI tools are not registered")
	}

	a2uiScope := uiScope(
		aliceID, wsOne, agentOneID, "",
		tools.PermissionA2UIRead, tools.PermissionA2UIWrite,
	)
	validOperations := []any{
		map[string]any{
			"version":       "1.0",
			"createSurface": map[string]any{"surfaceId": "s1"},
		},
		map[string]any{
			"version": "1.0",
			"updateComponents": map[string]any{
				"surfaceId":  "s1",
				"components": []any{map[string]any{"id": "root", "component": "Text", "text": "hi"}},
			},
		},
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.A2UIIdentifier,
		Action:     "renderUI",
		Arguments: mustJSONArgs(t, map[string]any{
			"operations": []any{map[string]any{"version": "1.0"}},
		}),
		Scope: a2uiScope,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("renderUI invalid operations code = %s, want invalid_arguments", code.Code)
	}
	rendered := executeToolOK(t, registry, tools.Call{
		Identifier: tools.A2UIIdentifier,
		Action:     "renderUI",
		Arguments:  mustJSONArgs(t, map[string]any{"operations": validOperations}),
		Scope:      a2uiScope,
	})
	if !strings.Contains(rendered.Content, "Card drawn") {
		t.Fatalf("renderUI content = %q", rendered.Content)
	}
	docs := executeToolOK(t, registry, tools.Call{
		Identifier: tools.A2UIIdentifier,
		Action:     "readCardDocs",
		Arguments:  mustJSONArgs(t, map[string]any{"components": []any{"Chart"}}),
		Scope:      a2uiScope,
	})
	if !strings.Contains(docs.Content, "Chart") {
		t.Fatalf("readCardDocs content = %q", docs.Content)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.A2UIIdentifier,
		Action:     "createLiveSurface",
		Arguments: mustJSONArgs(t, map[string]any{
			"title":        "Live",
			"operations":   validOperations,
			"outputSchema": map[string]any{"type": "object"},
			"sandbox": map[string]any{
				"entryFile": "fetch.mjs",
				"command":   []any{"node", "fetch.mjs"},
				"files":     map[string]any{"fetch.mjs": "console.log('hi')"},
			},
		}),
		Scope: a2uiScope,
	}); code.Code != tools.ErrorCodeUnavailable {
		t.Fatalf("createLiveSurface without sandbox code = %s, want unavailable", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.A2UIIdentifier,
		Action:     "renderUI",
		Arguments: mustJSONArgs(t, map[string]any{
			"operations": []any{map[string]any{"version": "1.0"}},
		}),
		Scope: uiScope(aliceID, wsOne, agentOneID, "", tools.PermissionA2UIRead),
	}); code.Code != tools.ErrorCodePermissionDenied {
		t.Fatalf("renderUI without write permission code = %s", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.A2UIIdentifier,
		Action:     "renderUI",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      a2uiScope,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("renderUI missing operations code = %s", code.Code)
	}

	// Every deferred A2UI port method fails closed without fabricating a card.
	deferredA2UI := toolswiring.NewDeferredA2UIPort("test reason")
	if _, err := deferredA2UI.RenderUI(context.Background(), a2uiScope, tools.A2UIRenderInput{}); !errors.Is(err, tools.ErrUnavailable) {
		t.Fatalf("deferred RenderUI err = %v, want ErrUnavailable", err)
	}
	if _, err := deferredA2UI.ReadCardDocs(context.Background(), a2uiScope, tools.A2UICardDocsInput{}); !errors.Is(err, tools.ErrUnavailable) {
		t.Fatalf("deferred ReadCardDocs err = %v, want ErrUnavailable", err)
	}
	if _, err := deferredA2UI.CreateLiveSurface(context.Background(), a2uiScope, tools.A2UILiveSurfaceInput{}); !errors.Is(err, tools.ErrUnavailable) {
		t.Fatalf("deferred CreateLiveSurface err = %v, want ErrUnavailable", err)
	}
	if _, err := deferredA2UI.RepairLiveSurfaceScript(context.Background(), a2uiScope, tools.A2UIRepairLiveSurfaceInput{}); !errors.Is(err, tools.ErrUnavailable) {
		t.Fatalf("deferred RepairLiveSurfaceScript err = %v, want ErrUnavailable", err)
	}

	auvScope := uiScope(
		aliceID, wsOne, agentOneID, "", tools.PermissionComputerUseExecute,
	)
	auvArgs := mustJSONArgs(t, map[string]any{
		"argv": []any{"invoke", "display.list"}, "reasoning": "list displays",
	})
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.AUVIdentifier,
		Action:     "runCommand",
		Arguments:  auvArgs,
		Scope:      auvScope,
	}); code.Code != tools.ErrorCodeInterventionRequired {
		t.Fatalf("unapproved runCommand code = %s, want intervention_required", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.AUVIdentifier,
		Action:     "runCommand",
		Arguments:  auvArgs,
		Scope:      auvScope,
		Approved:   true,
	}); code.Code != tools.ErrorCodeUnavailable {
		t.Fatalf("approved deferred runCommand code = %s, want unavailable", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.AUVIdentifier,
		Action:     "runCommand",
		Arguments:  auvArgs,
		Scope:      uiScope(aliceID, wsOne, agentOneID, ""),
		Approved:   true,
	}); code.Code != tools.ErrorCodePermissionDenied {
		t.Fatalf("runCommand without permission code = %s", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.AUVIdentifier,
		Action:     "runCommand",
		Arguments: mustJSONArgs(t, map[string]any{
			"argv": []any{"invoke", "display.list"},
		}),
		Scope: uiScope(aliceID, wsOne, agentOneID, ""),
	}); code.Code != tools.ErrorCodePermissionDenied {
		t.Fatalf("runCommand missing permission code = %s", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.AUVIdentifier,
		Action:     "runCommand",
		Arguments: mustJSONArgs(t, map[string]any{
			"argv": []any{"run", "display.list"},
		}),
		Scope:    auvScope,
		Approved: true,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("runCommand bad argv code = %s, want invalid_arguments", code.Code)
	}
	if code := executeToolErrCode(t, registry, tools.Call{
		Identifier: tools.AUVIdentifier,
		Action:     "runCommand",
		Arguments:  mustJSONArgs(t, map[string]any{"argv": []any{"invoke"}}),
		Scope:      auvScope,
		Approved:   true,
	}); code.Code != tools.ErrorCodeInvalidArguments {
		t.Fatalf("runCommand short argv code = %s, want invalid_arguments", code.Code)
	}
	deferredAUV := toolswiring.NewDeferredAUVPort("test reason")
	if _, err := deferredAUV.RunCommand(
		context.Background(), auvScope, tools.AUVCommandInput{Argv: []string{"invoke", "help"}},
	); !errors.Is(err, tools.ErrUnavailable) {
		t.Fatalf("deferred RunCommand err = %v, want ErrUnavailable", err)
	}
}

func TestCompositionRootPreservesFirstBatchAndAddsUI(t *testing.T) {
	if _, err := toolswiring.NewUIBuiltinDependencies(nil); err == nil {
		t.Fatal("NewUIBuiltinDependencies(nil) succeeded, want error")
	}
	if _, err := toolswiring.NewUIBuiltinTools(nil); err == nil {
		t.Fatal("NewUIBuiltinTools(nil) succeeded, want error")
	}
	if _, err := toolswiring.NewUIRegistry(nil); err == nil {
		t.Fatal("NewUIRegistry(nil) succeeded, want error")
	}
	if _, err := toolswiring.NewUIBuiltinTools(
		pgtest.DB, toolswiring.WithUIPorts(tools.BuiltinUIDependencies{}),
	); err == nil {
		t.Fatal("NewUIBuiltinTools with empty ports succeeded, want error")
	}

	defaultDeps, err := toolswiring.NewBuiltinDependencies(pgtest.DB)
	if err != nil {
		t.Fatalf("NewBuiltinDependencies: %v", err)
	}
	if defaultDeps.UI != nil {
		t.Fatal("default NewBuiltinDependencies enabled UI without WithUI")
	}
	defaultTools, err := toolswiring.NewBuiltinTools(pgtest.DB)
	if err != nil {
		t.Fatalf("NewBuiltinTools: %v", err)
	}
	if len(defaultTools) != 6 {
		t.Fatalf("default NewBuiltinTools len = %d, want 6", len(defaultTools))
	}
	defaultRegistry, err := toolswiring.NewRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	if len(defaultRegistry.Identifiers()) != 6 {
		t.Fatalf("default NewRegistry identifiers = %v", defaultRegistry.Identifiers())
	}

	uiDeps, err := toolswiring.NewUIBuiltinDependencies(pgtest.DB)
	if err != nil {
		t.Fatalf("NewUIBuiltinDependencies: %v", err)
	}
	uiTools, err := tools.NewUIBuiltinTools(uiDeps)
	if err != nil {
		t.Fatalf("tools.NewUIBuiltinTools: %v", err)
	}
	if len(uiTools) != 6 {
		t.Fatalf("UI tools len = %d, want 6", len(uiTools))
	}
	uiRegistry, err := toolswiring.NewUIRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewUIRegistry: %v", err)
	}
	for _, identifier := range []string{
		tools.A2UIIdentifier,
		tools.ArtboardIdentifier,
		tools.CanvasIdentifier,
		tools.DashboardIdentifier,
		tools.AttachmentsIdentifier,
		tools.AUVIdentifier,
	} {
		if !uiRegistry.Has(identifier) {
			t.Fatalf("UI registry missing %s", identifier)
		}
	}
	if !uiRegistry.Has(tools.LegacyDashboardIdentifier) {
		t.Fatal("UI registry missing legacy dashboard alias")
	}

	allTools, err := toolswiring.NewBuiltinTools(pgtest.DB, toolswiring.WithUI())
	if err != nil {
		t.Fatalf("NewBuiltinTools(WithUI): %v", err)
	}
	if len(allTools) != 12 {
		t.Fatalf("WithUI tools len = %d, want 12", len(allTools))
	}
	allRegistry, err := toolswiring.NewRegistry(pgtest.DB, toolswiring.WithUI())
	if err != nil {
		t.Fatalf("NewRegistry(WithUI): %v", err)
	}
	if len(allRegistry.Identifiers()) != 12 {
		t.Fatalf("WithUI registry identifiers = %v", allRegistry.Identifiers())
	}
	firstBatch := []string{
		tools.CalculatorIdentifier,
		tools.KnowledgeBaseIdentifier,
		tools.MemoryIdentifier,
		tools.MessageIdentifier,
		tools.TaskIdentifier,
		tools.GoalIdentifier,
	}
	for _, identifier := range append(firstBatch, tools.UIBuiltinIdentifiers()...) {
		if !allRegistry.Has(identifier) {
			t.Fatalf("combined registry missing %s", identifier)
		}
	}

	// Explicit complete overrides are accepted and fail closed if any port is
	// missing.
	overrideRegistry, err := toolswiring.NewRegistry(
		pgtest.DB, toolswiring.WithUIPorts(uiDeps),
	)
	if err != nil {
		t.Fatalf("NewRegistry(WithUIPorts): %v", err)
	}
	if len(overrideRegistry.Identifiers()) != 12 {
		t.Fatalf("override registry identifiers = %v", overrideRegistry.Identifiers())
	}
	if _, err := toolswiring.NewBuiltinDependencies(
		pgtest.DB, toolswiring.WithUIPorts(tools.BuiltinUIDependencies{}),
	); err == nil {
		t.Fatal("WithUIPorts with missing ports succeeded, want error")
	}
}
