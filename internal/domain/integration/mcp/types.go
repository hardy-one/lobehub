package mcp

import "github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"

type (
	// Implementation identifies an MCP client or server.
	Implementation = core.Implementation
	// ClientCapabilities declares client MCP capabilities.
	ClientCapabilities = core.ClientCapabilities
	// ElicitationCapability declares client elicitation modes.
	ElicitationCapability = core.ElicitationCapability
	// ServerCapabilities declares server MCP capabilities.
	ServerCapabilities = core.ServerCapabilities
	// InitializeResult is the legacy initialize result.
	InitializeResult = core.InitializeResult
	// DiscoverResult is the modern server/discover result.
	DiscoverResult = core.DiscoverResult
	// Tool describes one MCP tool.
	Tool = core.Tool
	// ListToolsParams are tools/list parameters.
	ListToolsParams = core.ListToolsParams
	// ListToolsResult is the tools/list result.
	ListToolsResult = core.ListToolsResult
	// CallToolParams are public tools/call parameters.
	CallToolParams = core.CallToolParams
	// ToolCallResult is the normalized complete tools/call result.
	ToolCallResult = core.ToolCallResult
	// ContentBlock is one normalized MCP result content block.
	ContentBlock = core.ContentBlock
	// ResourceContents is an embedded resource.
	ResourceContents = core.ResourceContents
	// ElicitRequest is a normalized elicitation/create request.
	ElicitRequest = core.ElicitRequest
	// ElicitResult is a user elicitation answer.
	ElicitResult = core.ElicitResult
	// ElicitAction is the elicitation decision.
	ElicitAction = core.ElicitAction
	// ElicitRequestMode is form or url.
	ElicitRequestMode = core.ElicitRequestMode
	// FormSchema is an elicitation form schema.
	FormSchema = core.FormSchema
)
