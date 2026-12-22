package wiring

import (
	"database/sql"
	"fmt"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	knowledgewiring "github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	workspacewiring "github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring"
)

func validateUIOverrides(deps tools.BuiltinUIDependencies) error {
	switch {
	case deps.A2UI == nil:
		return fmt.Errorf("builtin UI tools: A2UIPort is required")
	case deps.Artboard == nil:
		return fmt.Errorf("builtin UI tools: ArtboardPort is required")
	case deps.Canvas == nil:
		return fmt.Errorf("builtin UI tools: CanvasPort is required")
	case deps.Dashboard == nil:
		return fmt.Errorf("builtin UI tools: DashboardPort is required")
	case deps.Attachments == nil:
		return fmt.Errorf("builtin UI tools: AttachmentsPort is required")
	case deps.AUV == nil:
		return fmt.Errorf("builtin UI tools: AUVPort is required")
	default:
		return nil
	}
}

func buildUIDependencies(
	db *sql.DB,
	config options,
) (tools.BuiltinUIDependencies, error) {
	if db == nil {
		return tools.BuiltinUIDependencies{}, fmt.Errorf(
			"builtin UI tools wiring: database is required",
		)
	}
	if config.uiPorts != nil {
		if err := validateUIOverrides(*config.uiPorts); err != nil {
			return tools.BuiltinUIDependencies{}, err
		}
		return *config.uiPorts, nil
	}
	ui := tools.BuiltinUIDependencies{
		A2UI:        config.ui.a2ui,
		Artboard:    config.ui.artboard,
		Canvas:      config.ui.canvas,
		Dashboard:   config.ui.dashboard,
		Attachments: config.ui.attachments,
		AUV:         config.ui.auv,
	}
	if ui.Attachments == nil {
		ui.Attachments = knowledgewiring.NewAttachmentsAdapter(
			db,
			knowledgewiring.WithAttachmentsClock(config.now),
		)
	}
	if ui.Artboard == nil {
		artboardOptions := []workspacewiring.ArtboardAdapterOption{
			workspacewiring.WithArtboardClock(config.now),
		}
		if config.ui.artboardBlobs != nil {
			artboardOptions = append(
				artboardOptions,
				workspacewiring.WithArtboardBlobStore(config.ui.artboardBlobs),
			)
		}
		if config.ui.artboardFileRefs != nil {
			artboardOptions = append(
				artboardOptions,
				workspacewiring.WithArtboardFileRefResolver(config.ui.artboardFileRefs),
			)
		}
		if config.ui.artboardCanvasImporter != nil {
			artboardOptions = append(
				artboardOptions,
				workspacewiring.WithArtboardCanvasImporter(config.ui.artboardCanvasImporter),
			)
		}
		ui.Artboard = workspacewiring.NewArtboardAdapter(db, artboardOptions...)
	}
	if ui.Canvas == nil {
		canvasOptions := []workspacewiring.CanvasAdapterOption{
			workspacewiring.WithCanvasClock(config.now),
		}
		if config.ui.canvasBlobs != nil {
			canvasOptions = append(
				canvasOptions, workspacewiring.WithCanvasBlobStore(config.ui.canvasBlobs),
			)
		}
		if config.ui.canvasValidator != nil {
			canvasOptions = append(
				canvasOptions,
				workspacewiring.WithCanvasProjectValidator(config.ui.canvasValidator),
			)
		}
		if config.ui.canvasFileRefs != nil {
			canvasOptions = append(
				canvasOptions,
				workspacewiring.WithCanvasFileRefResolver(config.ui.canvasFileRefs),
			)
		}
		if config.ui.canvasGuideSource != nil {
			canvasOptions = append(
				canvasOptions, workspacewiring.WithCanvasGuideSource(config.ui.canvasGuideSource),
			)
		}
		ui.Canvas = workspacewiring.NewCanvasAdapter(db, canvasOptions...)
	}
	if ui.Dashboard == nil {
		dashboardOptions := []workspacewiring.DashboardAdapterOption{
			workspacewiring.WithDashboardClock(config.now),
		}
		if config.ui.widgetRunner != nil {
			dashboardOptions = append(
				dashboardOptions,
				workspacewiring.WithWidgetRunExecutor(config.ui.widgetRunner),
			)
		}
		if config.ui.widgetPresets != nil {
			dashboardOptions = append(
				dashboardOptions,
				workspacewiring.WithWidgetPresetCatalog(config.ui.widgetPresets),
			)
		}
		ui.Dashboard = workspacewiring.NewDashboardAdapter(db, dashboardOptions...)
	}
	if ui.A2UI == nil {
		if config.ui.a2uiReason != "" {
			ui.A2UI = NewDeferredA2UIPort(config.ui.a2uiReason)
		} else {
			ui.A2UI = NewLocalA2UIPort(config.ui.a2uiSandbox)
		}
	}
	if ui.AUV == nil {
		if config.ui.auvDispatcher != nil {
			ui.AUV = NewDeviceAUVPort(config.ui.auvDispatcher)
		} else {
			ui.AUV = NewDeferredAUVPort(config.ui.auvReason)
		}
	}
	if err := validateUIOverrides(ui); err != nil {
		return tools.BuiltinUIDependencies{}, err
	}
	return ui, nil
}

// NewUIBuiltinDependencies builds the six fourth-batch UI/artifact tool ports
// over db. Artboards, canvases, dashboards and attachments are real PostgreSQL
// adapters; A2UI and Computer Use default to fail-closed deferred ports unless
// injected through WithA2UIPort / WithAUVPort.
func NewUIBuiltinDependencies(
	db *sql.DB,
	opts ...Option,
) (tools.BuiltinUIDependencies, error) {
	config := defaultOptions()
	for _, opt := range opts {
		if opt != nil {
			opt(&config)
		}
	}
	return buildUIDependencies(db, config)
}

// NewUIBuiltinTools builds the six UI/artifact tools over db.
func NewUIBuiltinTools(db *sql.DB, opts ...Option) ([]tools.Tool, error) {
	deps, err := NewUIBuiltinDependencies(db, opts...)
	if err != nil {
		return nil, err
	}
	return tools.NewUIBuiltinTools(deps)
}

// NewUIRegistry registers only the six UI/artifact tools.
func NewUIRegistry(db *sql.DB, opts ...Option) (*tools.Registry, error) {
	uiTools, err := NewUIBuiltinTools(db, opts...)
	if err != nil {
		return nil, err
	}
	return tools.NewRegistry(uiTools...)
}
