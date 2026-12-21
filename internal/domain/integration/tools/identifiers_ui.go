package tools

import "fmt"

// Builtin tool identifiers for the fourth Tier 1 batch (UI and artifact
// protocols). They mirror packages/builtin-tool-* /src/types.ts.
const (
	A2UIIdentifier            = "lobe-a2ui"
	ArtboardIdentifier        = "builtin-artboard"
	CanvasIdentifier          = "lobe-canvas"
	DashboardIdentifier       = "builtin-dashboard"
	LegacyDashboardIdentifier = "lobe-dashboard"
	AttachmentsIdentifier     = "lobe-attachments"
	AUVIdentifier             = "lobe-computer-use"
)

// Permission names declared by the UI/artifact action manifests and granted
// through Scope.
const (
	PermissionA2UIRead           = "a2ui:read"
	PermissionA2UIWrite          = "a2ui:write"
	PermissionArtboardRead       = "artboard:read"
	PermissionArtboardWrite      = "artboard:write"
	PermissionCanvasRead         = "canvas:read"
	PermissionCanvasWrite        = "canvas:write"
	PermissionDashboardRead      = "dashboard:read"
	PermissionDashboardWrite     = "dashboard:write"
	PermissionAttachmentsRead    = "attachments:read"
	PermissionComputerUseExecute = "computer-use:execute"
)

// BuiltinUIDependencies bundles the domain ports required by the UI/artifact
// protocol tools. Every field is required when UI tools are registered: there
// are no no-op fallbacks, because an absent capability must never look like a
// successful execution.
type BuiltinUIDependencies struct {
	A2UI        A2UIPort
	Artboard    ArtboardPort
	Canvas      CanvasPort
	Dashboard   DashboardPort
	Attachments AttachmentsPort
	AUV         AUVPort
}

// NewUIBuiltinTools builds the six UI/artifact protocol tools over deps. It
// fails loudly when a required port is missing instead of registering a shell.
func NewUIBuiltinTools(deps BuiltinUIDependencies) ([]Tool, error) {
	if deps.A2UI == nil {
		return nil, fmt.Errorf("builtin UI tools: A2UIPort is required")
	}
	if deps.Artboard == nil {
		return nil, fmt.Errorf("builtin UI tools: ArtboardPort is required")
	}
	if deps.Canvas == nil {
		return nil, fmt.Errorf("builtin UI tools: CanvasPort is required")
	}
	if deps.Dashboard == nil {
		return nil, fmt.Errorf("builtin UI tools: DashboardPort is required")
	}
	if deps.Attachments == nil {
		return nil, fmt.Errorf("builtin UI tools: AttachmentsPort is required")
	}
	if deps.AUV == nil {
		return nil, fmt.Errorf("builtin UI tools: AUVPort is required")
	}

	a2uiTool, err := NewA2UITool(deps.A2UI)
	if err != nil {
		return nil, err
	}
	artboardTool, err := NewArtboardTool(deps.Artboard)
	if err != nil {
		return nil, err
	}
	canvasTool, err := NewCanvasTool(deps.Canvas)
	if err != nil {
		return nil, err
	}
	dashboardTool, err := NewDashboardTool(deps.Dashboard)
	if err != nil {
		return nil, err
	}
	attachmentsTool, err := NewAttachmentsTool(deps.Attachments)
	if err != nil {
		return nil, err
	}
	auvTool, err := NewAUVTool(deps.AUV)
	if err != nil {
		return nil, err
	}
	return []Tool{
		a2uiTool,
		artboardTool,
		canvasTool,
		dashboardTool,
		attachmentsTool,
		auvTool,
	}, nil
}

// UIBuiltinIdentifiers lists the canonical identifiers of the UI/artifact
// tools in sorted order.
func UIBuiltinIdentifiers() []string {
	return []string{
		ArtboardIdentifier,
		DashboardIdentifier,
		A2UIIdentifier,
		AttachmentsIdentifier,
		CanvasIdentifier,
		AUVIdentifier,
	}
}
