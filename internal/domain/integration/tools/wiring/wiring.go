// Package wiring composes the builtin tools with their real domain/PostgreSQL
// adapters. The composition root fails closed when no database handle is
// supplied instead of registering unavailable tools.
package wiring

import (
	"database/sql"
	"fmt"
	"time"

	agentwiring "github.com/hardy-one/lobehub-native/internal/domain/agent/wiring"
	conversationwiring "github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	integrationwiring "github.com/hardy-one/lobehub-native/internal/domain/integration/wiring"
	knowledgewiring "github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	workspacewiring "github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring"
)

type uiOptions struct {
	attachments            tools.AttachmentsPort
	artboard               tools.ArtboardPort
	canvas                 tools.CanvasPort
	dashboard              tools.DashboardPort
	a2ui                   tools.A2UIPort
	auv                    tools.AUVPort
	artboardBlobs          workspacewiring.ArtboardBlobStore
	artboardFileRefs       workspacewiring.ArtboardFileRefResolver
	artboardCanvasImporter workspacewiring.ArtboardCanvasImporter
	canvasBlobs            workspacewiring.CanvasBlobStore
	canvasValidator        workspacewiring.CanvasProjectValidator
	canvasFileRefs         workspacewiring.CanvasFileRefResolver
	canvasGuideSource      workspacewiring.CanvasGuideSource
	widgetRunner           workspacewiring.WidgetRunExecutor
	widgetPresets          workspacewiring.WidgetPresetCatalog
	a2uiReason             string
	auvReason              string
	a2uiSandbox            A2UISandbox
	auvDispatcher          AUVDeviceDispatcher
}

type options struct {
	knowledgeEmbedding knowledgewiring.EmbeddingProvider
	now                func() time.Time

	agentMarket   agentwiring.MarketToolSearcher
	agentRuntime  agentwiring.AgentCallRuntime
	groupRuntime  agentwiring.GroupDispatchRuntime
	skillRunner   integrationwiring.SkillRunner
	skillMarket   integrationwiring.SkillMarket
	lobeRuntime   LobeRuntimePorts
	liteXMLEditor agentwiring.LiteXMLNodeEditor
	credsOAuth    agentwiring.CredsOAuthConnector

	includeUI bool
	uiPorts   *tools.BuiltinUIDependencies
	ui        uiOptions
}

// Option customizes the builtin tools composition root.
type Option func(*options)

func defaultOptions() options {
	return options{now: time.Now}
}

// WithKnowledgeEmbedding injects the embedding provider used by the
// knowledge-base search vector path. Nil leaves the vector path unconfigured;
// BM25 document search still runs.
func WithKnowledgeEmbedding(provider knowledgewiring.EmbeddingProvider) Option {
	return func(config *options) {
		config.knowledgeEmbedding = provider
	}
}

// WithClock overrides the clock used by all real domain adapters.
func WithClock(now func() time.Time) Option {
	return func(config *options) {
		if now != nil {
			config.now = now
		}
	}
}

func buildConfig(opts []Option) options {
	config := defaultOptions()
	for _, opt := range opts {
		if opt != nil {
			opt(&config)
		}
	}
	return config
}

// WithUI enables the six fourth-batch UI/artifact tools in
// NewBuiltinDependencies / NewBuiltinTools / NewRegistry.
func WithUI() Option {
	return func(config *options) {
		config.includeUI = true
	}
}

// WithUIPorts supplies an explicit complete set of UI tool ports.
func WithUIPorts(ports tools.BuiltinUIDependencies) Option {
	return func(config *options) {
		copied := ports
		config.uiPorts = &copied
		config.includeUI = true
	}
}

// WithAttachmentsPort overrides the attachments port.
func WithAttachmentsPort(port tools.AttachmentsPort) Option {
	return func(config *options) {
		config.ui.attachments = port
		config.includeUI = true
	}
}

// WithArtboardPort overrides the artboard port.
func WithArtboardPort(port tools.ArtboardPort) Option {
	return func(config *options) {
		config.ui.artboard = port
		config.includeUI = true
	}
}

// WithCanvasPort overrides the canvas port.
func WithCanvasPort(port tools.CanvasPort) Option {
	return func(config *options) {
		config.ui.canvas = port
		config.includeUI = true
	}
}

// WithDashboardPort overrides the dashboard port.
func WithDashboardPort(port tools.DashboardPort) Option {
	return func(config *options) {
		config.ui.dashboard = port
		config.includeUI = true
	}
}

// WithA2UIPort overrides the A2UI port.
func WithA2UIPort(port tools.A2UIPort) Option {
	return func(config *options) {
		config.ui.a2ui = port
		config.includeUI = true
	}
}

// WithAUVPort overrides the Computer Use port.
func WithAUVPort(port tools.AUVPort) Option {
	return func(config *options) {
		config.ui.auv = port
		config.includeUI = true
	}
}

// WithArtboardBlobStore injects artboard file byte storage.
func WithArtboardBlobStore(blobs workspacewiring.ArtboardBlobStore) Option {
	return func(config *options) {
		config.ui.artboardBlobs = blobs
		config.includeUI = true
	}
}

// WithArtboardFileRefResolver injects artboard image reference resolution.
func WithArtboardFileRefResolver(
	resolver workspacewiring.ArtboardFileRefResolver,
) Option {
	return func(config *options) {
		config.ui.artboardFileRefs = resolver
		config.includeUI = true
	}
}

// WithArtboardCanvasImporter injects artboard Canvas page import.
func WithArtboardCanvasImporter(
	importer workspacewiring.ArtboardCanvasImporter,
) Option {
	return func(config *options) {
		config.ui.artboardCanvasImporter = importer
		config.includeUI = true
	}
}

// WithCanvasBlobStore injects canvas object storage.
func WithCanvasBlobStore(blobs workspacewiring.CanvasBlobStore) Option {
	return func(config *options) {
		config.ui.canvasBlobs = blobs
		config.includeUI = true
	}
}

// WithCanvasProjectValidator injects the front-end canvas project validator.
func WithCanvasProjectValidator(
	validator workspacewiring.CanvasProjectValidator,
) Option {
	return func(config *options) {
		config.ui.canvasValidator = validator
		config.includeUI = true
	}
}

// WithCanvasFileRefResolver injects canvas fileRef resolution.
func WithCanvasFileRefResolver(
	resolver workspacewiring.CanvasFileRefResolver,
) Option {
	return func(config *options) {
		config.ui.canvasFileRefs = resolver
		config.includeUI = true
	}
}

// WithCanvasGuideSource injects the canvas guide and guide-read state.
func WithCanvasGuideSource(source workspacewiring.CanvasGuideSource) Option {
	return func(config *options) {
		config.ui.canvasGuideSource = source
		config.includeUI = true
	}
}

// WithWidgetRunExecutor injects the widget sandbox runner.
func WithWidgetRunExecutor(
	executor workspacewiring.WidgetRunExecutor,
) Option {
	return func(config *options) {
		config.ui.widgetRunner = executor
		config.includeUI = true
	}
}

// WithWidgetPresetCatalog injects the widget preset catalog.
func WithWidgetPresetCatalog(
	catalog workspacewiring.WidgetPresetCatalog,
) Option {
	return func(config *options) {
		config.ui.widgetPresets = catalog
		config.includeUI = true
	}
}

// WithA2UIDeferredReason customizes the fail-closed reason used by the
// default deferred A2UI port.
func WithA2UIDeferredReason(reason string) Option {
	return func(config *options) {
		config.ui.a2uiReason = reason
	}
}

// WithAUVDeferredReason customizes the fail-closed reason used by the
// default deferred Computer Use port.
func WithAUVDeferredReason(reason string) Option {
	return func(config *options) {
		config.ui.auvReason = reason
	}
}

// WithA2UISandbox injects the live-surface sandbox used by the local A2UI
// port. Static card render and docs work without it.
func WithA2UISandbox(sandbox A2UISandbox) Option {
	return func(config *options) {
		config.ui.a2uiSandbox = sandbox
		config.includeUI = true
	}
}

// WithAUVDispatcher injects the device dispatcher used by Computer Use.
func WithAUVDispatcher(dispatcher AUVDeviceDispatcher) Option {
	return func(config *options) {
		config.ui.auvDispatcher = dispatcher
		config.includeUI = true
	}
}

// WithCredsOAuthConnector injects the provider OAuth connector used by Creds.
func WithCredsOAuthConnector(connector agentwiring.CredsOAuthConnector) Option {
	return func(config *options) {
		config.credsOAuth = connector
	}
}

// NewBuiltinDependencies builds real domain adapters over db. It returns an
// error when db is nil so callers never receive partially wired tools.
//
// The first-batch dependencies and the content/interaction/verification
// dependencies are both populated. NewRegistry/NewBuiltinTools keep their
// original six-tool behavior; use NewCombinedRegistry to register the first
// batch together with the content batch.
func NewBuiltinDependencies(
	db *sql.DB,
	opts ...Option,
) (tools.BuiltinDependencies, error) {
	if db == nil {
		return tools.BuiltinDependencies{}, fmt.Errorf(
			"builtin tools wiring: database is required",
		)
	}
	config := buildConfig(opts)
	deps := tools.BuiltinDependencies{
		KnowledgeBase: knowledgewiring.NewKnowledgeBaseAdapter(
			db,
			knowledgewiring.WithKnowledgeBaseEmbedding(config.knowledgeEmbedding),
			knowledgewiring.WithKnowledgeBaseClock(config.now),
		),
		Memory: knowledgewiring.NewMemoryAdapter(
			db,
			knowledgewiring.WithMemoryClock(config.now),
		),
		Message: conversationwiring.NewMessageAdapter(
			db,
			conversationwiring.WithMessageClock(config.now),
		),
		Task: workspacewiring.NewTaskAdapter(
			db,
			workspacewiring.WithTaskClock(config.now),
		),
		Goal: workspacewiring.NewGoalAdapter(
			db,
			workspacewiring.WithGoalClock(config.now),
		),
	}
	if config.includeUI || config.uiPorts != nil {
		uiPorts, err := buildUIDependencies(db, config)
		if err != nil {
			return tools.BuiltinDependencies{}, err
		}
		deps.UI = &uiPorts
	}
	if deps.KnowledgeBase == nil || deps.Memory == nil || deps.Message == nil ||
		deps.Task == nil || deps.Goal == nil {
		return tools.BuiltinDependencies{}, fmt.Errorf(
			"builtin tools wiring: one or more domain adapters are unavailable",
		)
	}
	contentDeps, activator, err := buildContentInteractionDependencies(db, config)
	if err != nil {
		return tools.BuiltinDependencies{}, err
	}
	firstBatchTools, err := newFirstBatchBuiltinTools(deps)
	if err != nil {
		return tools.BuiltinDependencies{}, err
	}
	extraManifests := make([]tools.Manifest, 0, len(firstBatchTools))
	for _, tool := range firstBatchTools {
		extraManifests = append(extraManifests, tool.Manifest())
	}
	if err := setContentInteractionManifests(activator, contentDeps, extraManifests...); err != nil {
		return tools.BuiltinDependencies{}, err
	}
	deps.ContentInteraction = contentDeps
	return deps, nil
}

func buildContentInteractionDependencies(
	db *sql.DB,
	config options,
) (tools.ContentInteractionDependencies, *agentwiring.ActivatorAdapter, error) {
	if db == nil {
		return tools.ContentInteractionDependencies{}, nil, fmt.Errorf(
			"builtin tools wiring: database is required",
		)
	}
	activator := agentwiring.NewActivatorAdapter(db)
	deps := tools.ContentInteractionDependencies{
		Notebook: knowledgewiring.NewNotebookAdapter(
			db,
			knowledgewiring.WithNotebookClock(config.now),
		),
		PageAgent: knowledgewiring.NewPageAgentAdapter(
			db,
			knowledgewiring.WithPageAgentClock(config.now),
		),
		Brief: workspacewiring.NewBriefAdapter(
			db,
			workspacewiring.WithBriefClock(config.now),
		),
		Verify: agentwiring.NewVerifyAdapter(
			db,
			agentwiring.WithVerifyClock(config.now),
		),
		AcceptanceEvidence: agentwiring.NewAcceptanceEvidenceAdapter(
			db,
			agentwiring.WithAcceptanceEvidenceClock(config.now),
		),
		SelfIteration: agentwiring.NewSelfIterationAdapter(
			db,
			agentwiring.WithSelfIterationClock(config.now),
		),
		Activator: activator,
		Creds: agentwiring.NewCredsAdapter(
			db,
			agentwiring.WithCredsOAuthConnector(config.credsOAuth),
		),
		UserInteraction: agentwiring.NewUserInteractionAdapter(
			db,
			agentwiring.WithUserInteractionClock(config.now),
		),
	}
	if deps.Notebook == nil || deps.PageAgent == nil || deps.Brief == nil ||
		deps.Verify == nil || deps.AcceptanceEvidence == nil ||
		deps.SelfIteration == nil || deps.Activator == nil ||
		deps.Creds == nil || deps.UserInteraction == nil {
		return tools.ContentInteractionDependencies{}, nil, fmt.Errorf(
			"builtin tools wiring: one or more content interaction adapters are unavailable",
		)
	}
	return deps, activator, nil
}

func contentInteractionManifests(
	deps tools.ContentInteractionDependencies,
) ([]tools.Manifest, error) {
	contentTools, err := tools.NewContentInteractionTools(deps)
	if err != nil {
		return nil, err
	}
	manifests := make([]tools.Manifest, 0, len(contentTools))
	for _, tool := range contentTools {
		manifests = append(manifests, tool.Manifest())
	}
	return manifests, nil
}

func setContentInteractionManifests(
	activator *agentwiring.ActivatorAdapter,
	deps tools.ContentInteractionDependencies,
	extra ...tools.Manifest,
) error {
	manifests, err := contentInteractionManifests(deps)
	if err != nil {
		return err
	}
	manifests = append(manifests, extra...)
	activator.SetManifests(manifests)
	return nil
}

// NewContentInteractionDependencies builds the nine content/interaction/
// verification real adapters and validates their tool wiring.
func NewContentInteractionDependencies(
	db *sql.DB,
	opts ...Option,
) (tools.ContentInteractionDependencies, error) {
	if db == nil {
		return tools.ContentInteractionDependencies{}, fmt.Errorf(
			"builtin tools wiring: database is required",
		)
	}
	config := buildConfig(opts)
	deps, activator, err := buildContentInteractionDependencies(db, config)
	if err != nil {
		return tools.ContentInteractionDependencies{}, err
	}
	if err := setContentInteractionManifests(activator, deps); err != nil {
		return tools.ContentInteractionDependencies{}, err
	}
	return deps, nil
}

// NewBuiltinTools creates the six first-batch builtin tools over real domain
// adapters.
func NewBuiltinTools(db *sql.DB, opts ...Option) ([]tools.Tool, error) {
	deps, err := NewBuiltinDependencies(db, opts...)
	if err != nil {
		return nil, err
	}
	builtins, err := newFirstBatchBuiltinTools(deps)
	if err != nil {
		return nil, err
	}
	if deps.UI != nil {
		uiTools, err := tools.NewUIBuiltinTools(*deps.UI)
		if err != nil {
			return nil, err
		}
		builtins = append(builtins, uiTools...)
	}
	return builtins, nil
}

// NewRegistry creates the ToolRegistry with the six first-batch builtin tools
// over real domain adapters.
func NewRegistry(db *sql.DB, opts ...Option) (*tools.Registry, error) {
	builtinTools, err := NewBuiltinTools(db, opts...)
	if err != nil {
		return nil, err
	}
	return tools.NewRegistry(builtinTools...)
}

// NewContentInteractionTools creates the nine content/interaction/
// verification builtin tools over real domain adapters.
func NewContentInteractionTools(db *sql.DB, opts ...Option) ([]tools.Tool, error) {
	if db == nil {
		return nil, fmt.Errorf("builtin tools wiring: database is required")
	}
	config := buildConfig(opts)
	deps, activator, err := buildContentInteractionDependencies(db, config)
	if err != nil {
		return nil, err
	}
	builtins, err := tools.NewContentInteractionTools(deps)
	if err != nil {
		return nil, err
	}
	manifests := make([]tools.Manifest, 0, len(builtins))
	for _, tool := range builtins {
		manifests = append(manifests, tool.Manifest())
	}
	activator.SetManifests(manifests)
	return builtins, nil
}

// NewContentInteractionRegistry creates a registry containing the nine
// content/interaction/verification tools over real domain adapters.
func NewContentInteractionRegistry(db *sql.DB, opts ...Option) (*tools.Registry, error) {
	builtinTools, err := NewContentInteractionTools(db, opts...)
	if err != nil {
		return nil, err
	}
	return tools.NewRegistry(builtinTools...)
}

// NewCombinedRegistry creates a registry containing the first-batch six tools
// plus the nine content/interaction/verification tools over real adapters.
func NewCombinedRegistry(db *sql.DB, opts ...Option) (*tools.Registry, error) {
	if db == nil {
		return nil, fmt.Errorf("builtin tools wiring: database is required")
	}
	deps, err := NewBuiltinDependencies(db, opts...)
	if err != nil {
		return nil, err
	}
	firstBatch, err := newFirstBatchBuiltinTools(deps)
	if err != nil {
		return nil, err
	}
	contentTools, err := tools.NewContentInteractionTools(deps.ContentInteraction)
	if err != nil {
		return nil, err
	}
	if activator, ok := deps.ContentInteraction.Activator.(*agentwiring.ActivatorAdapter); ok {
		manifests := make([]tools.Manifest, 0, len(firstBatch)+len(contentTools))
		for _, tool := range firstBatch {
			manifests = append(manifests, tool.Manifest())
		}
		for _, tool := range contentTools {
			manifests = append(manifests, tool.Manifest())
		}
		activator.SetManifests(manifests)
	}
	combined := make([]tools.Tool, 0, len(firstBatch)+len(contentTools))
	combined = append(combined, firstBatch...)
	combined = append(combined, contentTools...)
	return tools.NewRegistry(combined...)
}

func newFirstBatchBuiltinTools(deps tools.BuiltinDependencies) ([]tools.Tool, error) {
	knowledgeBaseTool, err := tools.NewKnowledgeBaseTool(deps.KnowledgeBase)
	if err != nil {
		return nil, err
	}
	memoryTool, err := tools.NewMemoryTool(deps.Memory)
	if err != nil {
		return nil, err
	}
	messageTool, err := tools.NewMessageTool(deps.Message)
	if err != nil {
		return nil, err
	}
	taskTool, err := tools.NewTaskTool(deps.Task)
	if err != nil {
		return nil, err
	}
	goalTool, err := tools.NewGoalTool(deps.Goal)
	if err != nil {
		return nil, err
	}
	return []tools.Tool{
		tools.NewCalculatorTool(),
		knowledgeBaseTool,
		memoryTool,
		messageTool,
		taskTool,
		goalTool,
	}, nil
}
