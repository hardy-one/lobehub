package tools

import (
	"context"
	"fmt"
	"sort"
)

// Tier2Dependencies bundles the injectable runner/device/network contracts
// required by the Tier 2/3 and network builtin tool batch. Composition roots
// supply real adapters; tests inject fakes.
type Tier2Dependencies struct {
	Runner      RunnerPort
	DeviceRelay DeviceRelayPort
	HTTP        HTTPPort
	SSRF        SSRFGuard
}

// NewTier2BuiltinTools builds the 11 Tier 2/3 and network tools. It fails
// loudly when a required port is missing instead of registering an unusable
// shell.
func NewTier2BuiltinTools(deps Tier2Dependencies) ([]Tool, error) {
	if deps.Runner == nil {
		return nil, fmt.Errorf("tier2 tools: RunnerPort is required")
	}
	if deps.DeviceRelay == nil {
		return nil, fmt.Errorf("tier2 tools: DeviceRelayPort is required")
	}
	if deps.HTTP == nil {
		return nil, fmt.Errorf("tier2 tools: HTTPPort is required")
	}
	if deps.SSRF == nil {
		return nil, fmt.Errorf("tier2 tools: SSRFGuard is required")
	}

	remoteDevice, err := NewRemoteDeviceTool(deps.DeviceRelay)
	if err != nil {
		return nil, err
	}
	localSystem, err := NewLocalSystemTool(deps.DeviceRelay)
	if err != nil {
		return nil, err
	}
	claudeCode, err := NewClaudeCodeTool(deps.Runner, deps.SSRF)
	if err != nil {
		return nil, err
	}
	agentEmail, err := NewAgentEmailTool(deps.Runner)
	if err != nil {
		return nil, err
	}
	mcpEvents, err := NewMcpEventsTool(deps.Runner)
	if err != nil {
		return nil, err
	}
	cloudSandbox, err := NewCloudSandboxTool(deps.Runner)
	if err != nil {
		return nil, err
	}
	browser, err := NewBrowserTool(deps.DeviceRelay)
	if err != nil {
		return nil, err
	}
	imageGeneration, err := NewImageGenerationTool(deps.Runner)
	if err != nil {
		return nil, err
	}
	videoGeneration, err := NewVideoGenerationTool(deps.Runner)
	if err != nil {
		return nil, err
	}
	webBrowsing, err := NewWebBrowsingTool(deps.Runner, deps.HTTP, deps.SSRF)
	if err != nil {
		return nil, err
	}
	webhook, err := NewWebhookTool(deps.Runner)
	if err != nil {
		return nil, err
	}

	return []Tool{
		remoteDevice,
		localSystem,
		claudeCode,
		agentEmail,
		mcpEvents,
		cloudSandbox,
		browser,
		imageGeneration,
		videoGeneration,
		webBrowsing,
		webhook,
	}, nil
}

// NewTier2BuiltinRegistry creates a registry containing the 11 Tier 2/3 and
// network tools wired to deps.
func NewTier2BuiltinRegistry(deps Tier2Dependencies) (*Registry, error) {
	tools, err := NewTier2BuiltinTools(deps)
	if err != nil {
		return nil, err
	}
	return NewRegistry(tools...)
}

// Tier2Identifiers lists the canonical identifiers of the 11 tools in this
// batch, sorted.
func Tier2Identifiers() []string {
	identifiers := []string{
		RemoteDeviceIdentifier,
		LocalSystemIdentifier,
		ClaudeCodeIdentifier,
		AgentEmailIdentifier,
		McpEventsIdentifier,
		CloudSandboxIdentifier,
		BrowserIdentifier,
		ImageGenerationIdentifier,
		VideoGenerationIdentifier,
		WebBrowsingIdentifier,
		WebhookIdentifier,
	}
	sort.Strings(identifiers)
	return identifiers
}

// NewRemoteDeviceTool builds lobe-remote-device over DeviceRelayPort.
func NewRemoteDeviceTool(port DeviceRelayPort) (*RelayTool, error) {
	return newRelayTool(remoteDeviceManifest(), port, remoteDevicePlan)
}

// NewLocalSystemTool builds lobe-local-system over DeviceRelayPort.
func NewLocalSystemTool(port DeviceRelayPort) (*RelayTool, error) {
	return newRelayTool(localSystemManifest(), port, localSystemPlan)
}

// NewClaudeCodeTool builds claude-code over RunnerPort with SSRF validation
// for WebFetch.
func NewClaudeCodeTool(runner RunnerPort, guard SSRFGuard) (*RunnerTool, error) {
	if guard == nil {
		return nil, fmt.Errorf("tool %s requires an SSRFGuard", ClaudeCodeIdentifier)
	}
	plan := func(ctx context.Context, inv Invocation) (toolCallPlan, error) {
		return claudeCodePlan(ctx, inv, guard)
	}
	return newRunnerTool(claudeCodeManifest(), runner, plan)
}

// NewAgentEmailTool builds builtin-agent-mail over RunnerPort.
func NewAgentEmailTool(runner RunnerPort) (*RunnerTool, error) {
	return newRunnerTool(agentEmailManifest(), runner, agentEmailPlan)
}

// NewMcpEventsTool builds lobe-mcp-events over RunnerPort.
func NewMcpEventsTool(runner RunnerPort) (*RunnerTool, error) {
	return newRunnerTool(mcpEventsManifest(), runner, mcpEventsPlan)
}

// NewCloudSandboxTool builds lobe-cloud-sandbox over RunnerPort.
func NewCloudSandboxTool(runner RunnerPort) (*RunnerTool, error) {
	return newRunnerTool(cloudSandboxManifest(), runner, cloudSandboxPlan)
}

// NewBrowserTool builds lobe-browser over DeviceRelayPort.
func NewBrowserTool(port DeviceRelayPort) (*RelayTool, error) {
	return newRelayTool(browserManifest(), port, browserPlan)
}

// NewImageGenerationTool builds lobe-image-generation over RunnerPort.
func NewImageGenerationTool(runner RunnerPort) (*RunnerTool, error) {
	return newRunnerTool(imageGenerationManifest(), runner, imageGenerationPlan)
}

// NewVideoGenerationTool builds lobe-video-generation over RunnerPort.
func NewVideoGenerationTool(runner RunnerPort) (*RunnerTool, error) {
	return newRunnerTool(videoGenerationManifest(), runner, videoGenerationPlan)
}

// NewWebBrowsingTool builds lobe-web-browsing over RunnerPort (search) and
// HTTPPort/SSRFGuard (crawl).
func NewWebBrowsingTool(
	runner RunnerPort,
	httpPort HTTPPort,
	guard SSRFGuard,
) (*WebBrowsingTool, error) {
	return newWebBrowsingTool(runner, httpPort, guard)
}

// NewWebhookTool builds lobe-webhook over RunnerPort.
func NewWebhookTool(runner RunnerPort) (*RunnerTool, error) {
	return newRunnerTool(webhookManifest(), runner, webhookPlan)
}
