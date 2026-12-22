package assembly

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/runtimebridge"
	agentwiring "github.com/hardy-one/lobehub-native/internal/domain/agent/wiring"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
	integrationwiring "github.com/hardy-one/lobehub-native/internal/domain/integration/wiring"
	workspacewiring "github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring"
)

// MarketCatalog is the local marketplace surface used for tool and skill
// search/import. LocalMarketCatalog satisfies it.
type MarketCatalog interface {
	agentwiring.MarketToolSearcher
	integrationwiring.SkillMarket
}

// WithAgentInvoker injects the runtime invoker used for callAgent and group
// dispatch. Without it those Tier 1 actions stay fail-closed.
func WithAgentInvoker(invoker runtimebridge.Invoker) Option {
	return func(o *options) {
		o.agentInvoker = invoker
	}
}

// WithSkillRunner injects the sandboxed skill command runner.
func WithSkillRunner(runner integrationwiring.SkillRunner) Option {
	return func(o *options) {
		o.skillRunner = runner
	}
}

// WithMarketCatalog injects one catalog for both agent tool search and skill
// market search/import.
func WithMarketCatalog(catalog MarketCatalog) Option {
	return func(o *options) {
		o.agentMarket = catalog
		o.skillMarket = catalog
	}
}

// WithAgentMarketToolSearcher overrides only the marketplace tool searcher.
func WithAgentMarketToolSearcher(searcher agentwiring.MarketToolSearcher) Option {
	return func(o *options) {
		o.agentMarket = searcher
	}
}

// WithSkillMarket overrides only the skill marketplace client.
func WithSkillMarket(market integrationwiring.SkillMarket) Option {
	return func(o *options) {
		o.skillMarket = market
	}
}

// WithCredsOAuthConnector injects the provider OAuth connector used by creds.
func WithCredsOAuthConnector(connector agentwiring.CredsOAuthConnector) Option {
	return func(o *options) {
		o.credsOAuth = connector
	}
}

// WithA2UISandbox injects the live-surface sandbox used by the local A2UI port.
func WithA2UISandbox(sandbox toolswiring.A2UISandbox) Option {
	return func(o *options) {
		o.a2uiSandbox = sandbox
	}
}

// WithAUVDispatcher injects the Computer Use device dispatcher.
func WithAUVDispatcher(dispatcher toolswiring.AUVDeviceDispatcher) Option {
	return func(o *options) {
		o.auvDispatcher = dispatcher
	}
}

// WithLiteXMLNodeEditor injects the headless editor used by modifyNodes.
func WithLiteXMLNodeEditor(editor agentwiring.LiteXMLNodeEditor) Option {
	return func(o *options) {
		o.liteXMLEditor = editor
	}
}

// WithLocalBlobDir stores artboard and canvas blobs on the local filesystem.
// Without it object storage actions fail closed.
func WithLocalBlobDir(dir string) Option {
	return func(o *options) {
		o.localBlobDir = dir
	}
}

// WithArtboardBlobStore injects artboard blob storage.
func WithArtboardBlobStore(blobs workspacewiring.ArtboardBlobStore) Option {
	return func(o *options) {
		o.artboardBlobs = blobs
	}
}

// WithCanvasBlobStore injects canvas blob storage.
func WithCanvasBlobStore(blobs workspacewiring.CanvasBlobStore) Option {
	return func(o *options) {
		o.canvasBlobs = blobs
	}
}

// WithCanvasGuideSource overrides the canvas guide source.
func WithCanvasGuideSource(source workspacewiring.CanvasGuideSource) Option {
	return func(o *options) {
		o.canvasGuide = source
	}
}

// WithCanvasProjectValidator overrides canvas project validation.
func WithCanvasProjectValidator(validator workspacewiring.CanvasProjectValidator) Option {
	return func(o *options) {
		o.canvasValidator = validator
	}
}

type toolRuntimeOptions struct {
	agentInvoker    runtimebridge.Invoker
	agentMarket     agentwiring.MarketToolSearcher
	skillMarket     integrationwiring.SkillMarket
	skillRunner     integrationwiring.SkillRunner
	credsOAuth      agentwiring.CredsOAuthConnector
	liteXMLEditor   agentwiring.LiteXMLNodeEditor
	a2uiSandbox     toolswiring.A2UISandbox
	auvDispatcher   toolswiring.AUVDeviceDispatcher
	artboardBlobs   workspacewiring.ArtboardBlobStore
	canvasBlobs     workspacewiring.CanvasBlobStore
	canvasGuide     workspacewiring.CanvasGuideSource
	canvasValidator workspacewiring.CanvasProjectValidator
}

func (o options) toolRuntime() toolRuntimeOptions {
	return toolRuntimeOptions{
		agentInvoker:    o.agentInvoker,
		agentMarket:     o.agentMarket,
		skillMarket:     o.skillMarket,
		skillRunner:     o.skillRunner,
		credsOAuth:      o.credsOAuth,
		liteXMLEditor:   o.liteXMLEditor,
		a2uiSandbox:     o.a2uiSandbox,
		auvDispatcher:   o.auvDispatcher,
		artboardBlobs:   o.artboardBlobs,
		canvasBlobs:     o.canvasBlobs,
		canvasGuide:     o.canvasGuide,
		canvasValidator: o.canvasValidator,
	}
}

func buildBuiltinToolOptions(
	db *sql.DB,
	now func() time.Time,
	runtimeOpts toolRuntimeOptions,
) ([]toolswiring.Option, error) {
	opts := []toolswiring.Option{
		toolswiring.WithClock(now),
		toolswiring.WithUI(),
	}
	guide := runtimeOpts.canvasGuide
	if guide == nil {
		builtinGuide, err := workspacewiring.NewBuiltinCanvasGuideSource(db, now)
		if err != nil {
			return nil, err
		}
		guide = builtinGuide
	}
	validator := runtimeOpts.canvasValidator
	if validator == nil {
		validator = workspacewiring.NewBasicCanvasProjectValidator()
	}
	opts = append(opts,
		toolswiring.WithCanvasGuideSource(guide),
		toolswiring.WithCanvasProjectValidator(validator),
		toolswiring.WithCredsOAuthConnector(runtimeOpts.credsOAuth),
		toolswiring.WithA2UISandbox(runtimeOpts.a2uiSandbox),
		toolswiring.WithAUVDispatcher(runtimeOpts.auvDispatcher),
	)
	if runtimeOpts.artboardBlobs != nil {
		opts = append(opts, toolswiring.WithArtboardBlobStore(runtimeOpts.artboardBlobs))
	}
	if runtimeOpts.canvasBlobs != nil {
		opts = append(opts, toolswiring.WithCanvasBlobStore(runtimeOpts.canvasBlobs))
	}
	return opts, nil
}

func buildSecondBatchToolOptions(
	db *sql.DB,
	now func() time.Time,
	runtimeOpts toolRuntimeOptions,
) ([]toolswiring.Option, error) {
	opts := []toolswiring.Option{
		toolswiring.WithClock(now),
		toolswiring.WithAgentMarketToolSearcher(runtimeOpts.agentMarket),
		toolswiring.WithSkillMarket(runtimeOpts.skillMarket),
		toolswiring.WithSkillRunner(runtimeOpts.skillRunner),
		toolswiring.WithLiteXMLNodeEditor(runtimeOpts.liteXMLEditor),
	}
	if runtimeOpts.agentInvoker != nil {
		dispatcher, err := runtimebridge.NewDispatcher(
			db,
			runtimeOpts.agentInvoker,
			runtimebridge.WithDispatcherClock(now),
		)
		if err != nil {
			return nil, fmt.Errorf("assembly: build runtime dispatcher: %w", err)
		}
		opts = append(opts,
			toolswiring.WithAgentCallRuntime(dispatcher),
			toolswiring.WithGroupDispatchRuntime(dispatcher),
		)
	}
	return opts, nil
}
