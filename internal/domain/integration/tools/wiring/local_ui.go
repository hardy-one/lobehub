package wiring

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

// A2UISandbox is the optional live-surface executor. Static card validation
// and component docs work without it; live sandbox-backed surfaces fail closed
// when it is nil.
type A2UISandbox interface {
	CreateLiveSurface(
		ctx context.Context,
		scope tools.Scope,
		input tools.A2UILiveSurfaceInput,
	) (tools.A2UILiveSurfaceOutcome, error)
	RepairLiveSurfaceScript(
		ctx context.Context,
		scope tools.Scope,
		input tools.A2UIRepairLiveSurfaceInput,
	) (tools.A2UILiveSurfaceOutcome, error)
}

// LocalA2UIPort validates A2UI 1.0 messages and serves built-in component
// documentation without an external sandbox or network call.
type LocalA2UIPort struct {
	sandbox A2UISandbox
}

// NewLocalA2UIPort builds the local static A2UI port. A nil sandbox keeps
// live surfaces fail-closed while renderUI/readCardDocs stay available.
func NewLocalA2UIPort(sandbox A2UISandbox) *LocalA2UIPort {
	return &LocalA2UIPort{sandbox: sandbox}
}

// RenderUI implements tools.A2UIPort by validating the message sequence
// locally: every update must target a created surface and at least one
// createSurface + updateComponents pair must exist.
func (p *LocalA2UIPort) RenderUI(
	ctx context.Context,
	_ tools.Scope,
	input tools.A2UIRenderInput,
) (tools.A2UIRenderOutcome, error) {
	if err := ctx.Err(); err != nil {
		return tools.A2UIRenderOutcome{}, err
	}
	if len(input.Operations) == 0 {
		return a2uiInvalid([]string{"operations must not be empty"}, nil), nil
	}
	surfaces := map[string]map[string]any{}
	order := make([]string, 0)
	componentUpdates := 0
	errorsList := make([]string, 0)
	for index, operation := range input.Operations {
		prefix := fmt.Sprintf("operations[%d]", index)
		if len(operation) == 0 {
			errorsList = append(errorsList, prefix+": operation must not be empty")
			continue
		}
		if version, exists := operation["version"]; exists {
			text, ok := version.(string)
			if !ok || (text != "" && text != tools.A2UIVersion) {
				errorsList = append(errorsList, prefix+": version must be "+tools.A2UIVersion)
			}
		}
		recognized := 0
		if raw, exists := operation["createSurface"]; exists {
			recognized++
			payload, ok := raw.(map[string]any)
			if !ok {
				errorsList = append(errorsList, prefix+": createSurface must be an object")
				continue
			}
			surfaceID := stringFromAny(payload["surfaceId"])
			if surfaceID == "" {
				errorsList = append(errorsList, prefix+": createSurface.surfaceId is required")
				continue
			}
			if _, duplicate := surfaces[surfaceID]; duplicate {
				errorsList = append(errorsList, prefix+": surface "+surfaceID+" is already created")
				continue
			}
			catalogID := stringFromAny(payload["catalogId"])
			if catalogID == "" {
				catalogID = tools.A2UICatalogID
			}
			surfaces[surfaceID] = map[string]any{
				"surfaceId": surfaceID,
				"catalogId": catalogID,
				"version":   tools.A2UIVersion,
			}
			order = append(order, surfaceID)
		}
		if raw, exists := operation["updateComponents"]; exists {
			recognized++
			payload, ok := raw.(map[string]any)
			if !ok {
				errorsList = append(errorsList, prefix+": updateComponents must be an object")
				continue
			}
			surfaceID := stringFromAny(payload["surfaceId"])
			if _, known := surfaces[surfaceID]; !known {
				errorsList = append(errorsList, prefix+": updateComponents targets unknown surface "+surfaceID)
				continue
			}
			components, ok := payload["components"].([]any)
			if !ok || len(components) == 0 {
				errorsList = append(errorsList, prefix+": updateComponents.components must be a non-empty array")
				continue
			}
			for componentIndex, rawComponent := range components {
				component, ok := rawComponent.(map[string]any)
				if !ok {
					errorsList = append(errorsList, fmt.Sprintf(
						"%s: components[%d] must be an object", prefix, componentIndex))
					continue
				}
				if stringFromAny(component["id"]) == "" || stringFromAny(component["component"]) == "" {
					errorsList = append(errorsList, fmt.Sprintf(
						"%s: components[%d] requires id and component", prefix, componentIndex))
				}
			}
			componentUpdates++
		}
		if raw, exists := operation["updateDataModel"]; exists {
			recognized++
			payload, ok := raw.(map[string]any)
			if !ok {
				errorsList = append(errorsList, prefix+": updateDataModel must be an object")
				continue
			}
			surfaceID := stringFromAny(payload["surfaceId"])
			if _, known := surfaces[surfaceID]; !known {
				errorsList = append(errorsList, prefix+": updateDataModel targets unknown surface "+surfaceID)
			}
			if _, hasValue := payload["value"]; !hasValue {
				errorsList = append(errorsList, prefix+": updateDataModel.value is required")
			}
		}
		if recognized == 0 {
			errorsList = append(errorsList, prefix+": no recognized A2UI message")
		}
		if recognized > 1 {
			errorsList = append(errorsList, prefix+": operation may carry only one message")
		}
	}
	if len(surfaces) == 0 {
		errorsList = append(errorsList, "at least one createSurface message is required")
	}
	if componentUpdates == 0 {
		errorsList = append(errorsList, "at least one updateComponents message is required")
	}
	if len(errorsList) > 0 {
		return a2uiInvalid(errorsList, input.Operations), nil
	}
	primary := order[0]
	return tools.A2UIRenderOutcome{
		OK:      true,
		Content: "Card drawn and shown to the user.",
		Surface: map[string]any{
			"catalogId":  tools.A2UICatalogID,
			"operations": input.Operations,
			"surfaceId":  primary,
			"title":      stringFromAny(surfaces[primary]["title"]),
			"version":    tools.A2UIVersion,
		},
	}, nil
}

func a2uiInvalid(errorsList []string, operations []map[string]any) tools.A2UIRenderOutcome {
	return tools.A2UIRenderOutcome{
		OK:      false,
		Content: "The card was not drawn. Fix these and call renderUI again:\n- " + strings.Join(errorsList, "\n- "),
		Errors:  errorsList,
		Surface: map[string]any{"catalogId": tools.A2UICatalogID, "version": tools.A2UIVersion, "operations": operations},
	}
}

var a2uiComponentDocs = map[string]string{
	"Chart":    "Chart { type: \"Chart\", series: [{ label, values: number[] }], title? }",
	"Card":     "Card { title, description?, children: Component[] }",
	"Table":    "Table { columns: [{ key, label }], rows: Record<string, unknown>[] }",
	"Markdown": "Markdown { content: string }",
	"List":     "List { items: string[] }",
	"Map":      "Map { center: { lat, lng }, markers?: [{ lat, lng, label }] }",
	"Row":      "Row { children: Component[], gap? }",
	"Column":   "Column { children: Component[], gap? }",
	"Text":     "Text { text: string, variant?: \"body\"|\"caption\"|\"heading\" }",
	"Button":   "Button { label: string, action: { name, payload? } }",
}

// ReadCardDocs implements tools.A2UIPort using the built-in component catalog.
func (p *LocalA2UIPort) ReadCardDocs(
	ctx context.Context,
	_ tools.Scope,
	input tools.A2UICardDocsInput,
) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	names := append([]string(nil), input.Components...)
	if len(names) == 0 {
		for name := range a2uiComponentDocs {
			names = append(names, name)
		}
		sort.Strings(names)
	}
	lines := make([]string, 0, len(names))
	for _, name := range names {
		if doc, ok := a2uiComponentDocs[name]; ok {
			lines = append(lines, "- "+doc)
			continue
		}
		lines = append(lines, "- "+name+": no built-in documentation for this component")
	}
	return "A2UI 1.0 catalog (" + tools.A2UICatalogID + "):\n" + strings.Join(lines, "\n"), nil
}

// CreateLiveSurface implements tools.A2UIPort through the injected sandbox.
func (p *LocalA2UIPort) CreateLiveSurface(
	ctx context.Context,
	scope tools.Scope,
	input tools.A2UILiveSurfaceInput,
) (tools.A2UILiveSurfaceOutcome, error) {
	if p == nil || p.sandbox == nil {
		return tools.A2UILiveSurfaceOutcome{}, fmt.Errorf(
			"%w: live surface sandbox is not configured", tools.ErrUnavailable)
	}
	return p.sandbox.CreateLiveSurface(ctx, scope, input)
}

// RepairLiveSurfaceScript implements tools.A2UIPort through the injected sandbox.
func (p *LocalA2UIPort) RepairLiveSurfaceScript(
	ctx context.Context,
	scope tools.Scope,
	input tools.A2UIRepairLiveSurfaceInput,
) (tools.A2UILiveSurfaceOutcome, error) {
	if p == nil || p.sandbox == nil {
		return tools.A2UILiveSurfaceOutcome{}, fmt.Errorf(
			"%w: live surface sandbox is not configured", tools.ErrUnavailable)
	}
	return p.sandbox.RepairLiveSurfaceScript(ctx, scope, input)
}

// AUVDeviceDispatcher is the device/gateway port that executes Computer Use
// invoke commands on the active device.
type AUVDeviceDispatcher interface {
	RunCommand(
		ctx context.Context,
		scope tools.Scope,
		input tools.AUVCommandInput,
	) (tools.AUVCommandResult, error)
}

// DeviceAUVPort validates the AUV envelope and forwards to the injected device
// dispatcher. Without a dispatcher every command fails closed.
type DeviceAUVPort struct {
	dispatcher AUVDeviceDispatcher
}

// NewDeviceAUVPort builds the Computer Use port over a device dispatcher.
func NewDeviceAUVPort(dispatcher AUVDeviceDispatcher) *DeviceAUVPort {
	return &DeviceAUVPort{dispatcher: dispatcher}
}

// RunCommand implements tools.AUVPort.
func (p *DeviceAUVPort) RunCommand(
	ctx context.Context,
	scope tools.Scope,
	input tools.AUVCommandInput,
) (tools.AUVCommandResult, error) {
	if err := ctx.Err(); err != nil {
		return tools.AUVCommandResult{}, err
	}
	if strings.TrimSpace(scope.UserID) == "" {
		return tools.AUVCommandResult{}, tools.ErrPermissionDenied
	}
	if len(input.Argv) < 2 || strings.TrimSpace(input.Argv[0]) != "invoke" {
		return tools.AUVCommandResult{}, tools.ErrInvalidInput
	}
	if p == nil || p.dispatcher == nil {
		return tools.AUVCommandResult{}, fmt.Errorf(
			"%w: computer use device dispatcher is not configured", tools.ErrUnavailable)
	}
	result, err := p.dispatcher.RunCommand(ctx, scope, input)
	if err != nil {
		return tools.AUVCommandResult{}, err
	}
	if result.ExitCode != 0 {
		return result, &tools.AUVCommandError{Result: result, Err: errors.New("computer use command failed")}
	}
	return result, nil
}

var (
	_ tools.A2UIPort = (*LocalA2UIPort)(nil)
	_ tools.AUVPort  = (*DeviceAUVPort)(nil)
)

func stringFromAny(raw any) string {
	text, _ := raw.(string)
	return strings.TrimSpace(text)
}
