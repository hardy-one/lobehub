package wiring

import (
	agentwiring "github.com/hardy-one/lobehub-native/internal/domain/agent/wiring"
	integrationwiring "github.com/hardy-one/lobehub-native/internal/domain/integration/wiring"
)

// WithAgentMarketToolSearcher injects the deferred marketplace tool search port.
func WithAgentMarketToolSearcher(searcher agentwiring.MarketToolSearcher) Option {
	return func(config *options) {
		config.agentMarket = searcher
	}
}

// WithAgentCallRuntime injects the deferred AgentRuntime callAgent port.
func WithAgentCallRuntime(runtime agentwiring.AgentCallRuntime) Option {
	return func(config *options) {
		config.agentRuntime = runtime
	}
}

// WithGroupDispatchRuntime injects the deferred AgentRuntime group dispatch port.
func WithGroupDispatchRuntime(runtime agentwiring.GroupDispatchRuntime) Option {
	return func(config *options) {
		config.groupRuntime = runtime
	}
}

// WithSkillRunner injects the sandbox command/script/export runner.
func WithSkillRunner(runner integrationwiring.SkillRunner) Option {
	return func(config *options) {
		config.skillRunner = runner
	}
}

// WithSkillMarket injects the deferred marketplace/import client.
func WithSkillMarket(market integrationwiring.SkillMarket) Option {
	return func(config *options) {
		config.skillMarket = market
	}
}

// WithLobeAgentRuntime injects the deferred lobe-agent runtime ports
// (media analysis, user questions, sub-agents and vent recording).
func WithLobeAgentRuntime(ports LobeRuntimePorts) Option {
	return func(config *options) {
		config.lobeRuntime = ports
	}
}

// WithLiteXMLNodeEditor injects the deferred headless-editor node operation
// worker used by agent-documents modifyNodes.
func WithLiteXMLNodeEditor(editor agentwiring.LiteXMLNodeEditor) Option {
	return func(config *options) {
		config.liteXMLEditor = editor
	}
}
