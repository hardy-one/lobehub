package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const (
	JSONRPCVersion = "2.0"

	ProtocolVersion2024_10_07 = "2024-10-07"
	ProtocolVersion2024_11_05 = "2024-11-05"
	ProtocolVersion2025_03_26 = "2025-03-26"
	ProtocolVersion2025_06_18 = "2025-06-18"
	ProtocolVersion2025_11_25 = "2025-11-25"
	ProtocolVersion2026_07_28 = "2026-07-28"

	FirstModernProtocolVersion  = ProtocolVersion2026_07_28
	LatestLegacyProtocolVersion = ProtocolVersion2025_11_25
	LatestProtocolVersion       = ProtocolVersion2026_07_28

	ProtocolVersionMetaKey    = "io.modelcontextprotocol/protocolVersion"
	ClientInfoMetaKey         = "io.modelcontextprotocol/clientInfo"
	ClientCapabilitiesMetaKey = "io.modelcontextprotocol/clientCapabilities"
	ServerInfoMetaKey         = "io.modelcontextprotocol/serverInfo"
)

// LegacyProtocolVersions lists the pre-2026 revisions supported by the
// initialize handshake, in preference order.
var LegacyProtocolVersions = []string{
	ProtocolVersion2025_11_25,
	ProtocolVersion2025_06_18,
	ProtocolVersion2025_03_26,
	ProtocolVersion2024_11_05,
	ProtocolVersion2024_10_07,
}

// ModernProtocolVersions lists the 2026-07-28+ revisions negotiated through
// server/discover, in preference order.
var ModernProtocolVersions = []string{
	ProtocolVersion2026_07_28,
}

// IsModernProtocolVersion reports whether version belongs to the 2026-07-28+
// protocol era. Revision identifiers are ISO dates.
func IsModernProtocolVersion(version string) bool {
	if version == "" {
		return false
	}
	parsed, err := time.Parse("2006-01-02", version)
	if err != nil {
		return false
	}
	first, _ := time.Parse("2006-01-02", FirstModernProtocolVersion)
	return !parsed.Before(first)
}

// IsSupportedLegacyVersion reports whether version is a supported pre-2026
// revision.
func IsSupportedLegacyVersion(version string) bool {
	for _, candidate := range LegacyProtocolVersions {
		if candidate == version {
			return true
		}
	}
	return false
}

// NegotiateLegacyVersion picks the server's version when the client supports
// it. The server chooses from the versions the client offers.
func NegotiateLegacyVersion(serverVersion string) (string, bool) {
	if !IsSupportedLegacyVersion(serverVersion) {
		return "", false
	}
	return serverVersion, true
}

// NegotiateModernVersion returns the highest mutually supported modern
// revision.
func NegotiateModernVersion(serverSupported []string) (string, bool) {
	offered := make(map[string]struct{}, len(serverSupported))
	for _, version := range serverSupported {
		offered[version] = struct{}{}
	}
	for _, candidate := range ModernProtocolVersions {
		if _, ok := offered[candidate]; ok {
			return candidate, true
		}
	}
	return "", false
}

// Implementation identifies an MCP client or server.
type Implementation struct {
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Version     string `json:"version"`
	WebsiteURL  string `json:"websiteUrl,omitempty"`
	Description string `json:"description,omitempty"`
}

// ListChangedCapability is the common {listChanged} capability object.
type ListChangedCapability struct {
	ListChanged bool `json:"listChanged,omitempty"`
}

// FormCapability declares form elicitation support.
type FormCapability struct {
	ApplyDefaults *bool `json:"applyDefaults,omitempty"`
}

// URLCapability declares URL elicitation support.
type URLCapability struct{}

// ElicitationCapability declares the client's elicitation modes.
type ElicitationCapability struct {
	Form *FormCapability `json:"form,omitempty"`
	URL  *URLCapability  `json:"url,omitempty"`
}

// ClientCapabilities is the capabilities object sent by the client.
type ClientCapabilities struct {
	Roots        *ListChangedCapability     `json:"roots,omitempty"`
	Sampling     json.RawMessage            `json:"sampling,omitempty"`
	Elicitation  *ElicitationCapability     `json:"elicitation,omitempty"`
	Experimental map[string]json.RawMessage `json:"experimental,omitempty"`
	Extensions   map[string]json.RawMessage `json:"extensions,omitempty"`
}

// ServerCapabilities is the capabilities object returned by the server.
type ServerCapabilities struct {
	Experimental map[string]json.RawMessage `json:"experimental,omitempty"`
	Logging      json.RawMessage            `json:"logging,omitempty"`
	Completions  json.RawMessage            `json:"completions,omitempty"`
	Prompts      *ListChangedCapability     `json:"prompts,omitempty"`
	Resources    *ListChangedCapability     `json:"resources,omitempty"`
	Tools        *ListChangedCapability     `json:"tools,omitempty"`
	Elicitation  json.RawMessage            `json:"elicitation,omitempty"`
	Extensions   map[string]json.RawMessage `json:"extensions,omitempty"`
}

// InitializeParams is the legacy initialize request payload.
type InitializeParams struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    ClientCapabilities `json:"capabilities"`
	ClientInfo      Implementation     `json:"clientInfo"`
}

// InitializeResult is the legacy initialize response payload.
type InitializeResult struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    ServerCapabilities `json:"capabilities"`
	ServerInfo      Implementation     `json:"serverInfo"`
	Instructions    string             `json:"instructions,omitempty"`
}

// DiscoverResult is the modern server/discover response payload.
type DiscoverResult struct {
	TTLMs             *int64             `json:"ttlMs,omitempty"`
	CacheScope        string             `json:"cacheScope,omitempty"`
	SupportedVersions []string           `json:"supportedVersions"`
	Capabilities      ServerCapabilities `json:"capabilities"`
	Instructions      string             `json:"instructions,omitempty"`
}

// ToolAnnotations carries optional MCP tool hints.
type ToolAnnotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    *bool  `json:"readOnlyHint,omitempty"`
	DestructiveHint *bool  `json:"destructiveHint,omitempty"`
	IdempotentHint  *bool  `json:"idempotentHint,omitempty"`
	OpenWorldHint   *bool  `json:"openWorldHint,omitempty"`
}

// Tool describes one MCP tool.
type Tool struct {
	Name         string                     `json:"name"`
	Title        string                     `json:"title,omitempty"`
	Description  string                     `json:"description,omitempty"`
	InputSchema  json.RawMessage            `json:"inputSchema"`
	OutputSchema json.RawMessage            `json:"outputSchema,omitempty"`
	Annotations  *ToolAnnotations           `json:"annotations,omitempty"`
	Meta         map[string]json.RawMessage `json:"_meta,omitempty"`
}

// ListToolsParams is the tools/list request payload.
type ListToolsParams struct {
	Cursor string `json:"cursor,omitempty"`
}

// ListToolsResult is the tools/list response payload.
type ListToolsResult struct {
	Tools      []Tool `json:"tools"`
	NextCursor string `json:"nextCursor,omitempty"`
	ResultType string `json:"resultType,omitempty"`
}

// CallToolParams is the tools/call request payload. Continuation fields are
// deliberately absent: resume state stays private to the MCP client.
type CallToolParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// ValidateCallToolParams checks the public tools/call input.
func ValidateCallToolParams(params CallToolParams) error {
	if params.Name == "" {
		return errors.New("MCP tool name is required")
	}
	if len(params.Arguments) == 0 {
		return nil
	}
	if IsNullRaw(params.Arguments) {
		return nil
	}
	if _, err := decodeObject(params.Arguments); err != nil {
		return errors.New("MCP tool arguments must be a JSON object")
	}
	return nil
}

// DecodeDiscoverResult validates a server/discover result.
func DecodeDiscoverResult(raw json.RawMessage) (*DiscoverResult, error) {
	obj, err := decodeObject(raw)
	if err != nil {
		return nil, errors.New("invalid MCP discover result")
	}
	supportedRaw, ok := obj["supportedVersions"]
	if !ok || IsNullRaw(supportedRaw) {
		return nil, errors.New("invalid MCP discover result: missing supportedVersions")
	}
	var supported []string
	if err := json.Unmarshal(supportedRaw, &supported); err != nil || len(supported) == 0 {
		return nil, errors.New("invalid MCP discover result: invalid supportedVersions")
	}
	for _, version := range supported {
		if version == "" {
			return nil, errors.New("invalid MCP discover result: invalid supportedVersions")
		}
	}
	var result DiscoverResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, errors.New("invalid MCP discover result")
	}
	if result.TTLMs != nil && *result.TTLMs < 0 {
		return nil, errors.New("invalid MCP discover result: negative ttlMs")
	}
	return &result, nil
}

// DecodeInitializeResult validates a legacy initialize result.
func DecodeInitializeResult(raw json.RawMessage) (*InitializeResult, error) {
	obj, err := decodeObject(raw)
	if err != nil {
		return nil, errors.New("invalid MCP initialize result")
	}
	versionRaw, ok := obj["protocolVersion"]
	if !ok || IsNullRaw(versionRaw) {
		return nil, errors.New("invalid MCP initialize result: missing protocolVersion")
	}
	var version string
	if err := json.Unmarshal(versionRaw, &version); err != nil || version == "" {
		return nil, errors.New("invalid MCP initialize result: invalid protocolVersion")
	}
	serverInfoRaw, ok := obj["serverInfo"]
	if !ok || IsNullRaw(serverInfoRaw) {
		return nil, errors.New("invalid MCP initialize result: missing serverInfo")
	}
	infoObj, err := decodeObject(serverInfoRaw)
	if err != nil {
		return nil, errors.New("invalid MCP initialize result: invalid serverInfo")
	}
	nameRaw, ok := infoObj["name"]
	if !ok || IsNullRaw(nameRaw) {
		return nil, errors.New("invalid MCP initialize result: invalid serverInfo")
	}
	var name string
	if err := json.Unmarshal(nameRaw, &name); err != nil || name == "" {
		return nil, errors.New("invalid MCP initialize result: invalid serverInfo")
	}
	var result InitializeResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, errors.New("invalid MCP initialize result")
	}
	return &result, nil
}

// DecodeListToolsResult validates and maps a tools/list result. The caller
// must handle input_required results before calling this function.
func DecodeListToolsResult(raw json.RawMessage) (*ListToolsResult, error) {
	resultType, err := ParseResultType(raw)
	if err != nil {
		return nil, err
	}
	if resultType == "input_required" {
		return nil, ErrInputRequiredResult
	}
	if resultType != "" && resultType != "complete" {
		return nil, errors.New("unsupported MCP resultType")
	}

	obj, err := decodeObject(raw)
	if err != nil {
		return nil, errors.New("invalid MCP tools/list result")
	}
	toolsRaw, ok := obj["tools"]
	if !ok || IsNullRaw(toolsRaw) {
		return nil, errors.New("invalid MCP tools/list result: missing tools")
	}
	var tools []Tool
	if err := json.Unmarshal(toolsRaw, &tools); err != nil {
		return nil, errors.New("invalid MCP tools/list result: invalid tools")
	}
	for index := range tools {
		if err := ValidateTool(tools[index]); err != nil {
			return nil, err
		}
	}
	result := &ListToolsResult{
		Tools:      tools,
		ResultType: "complete",
	}
	if cursorRaw, ok := obj["nextCursor"]; ok && !IsNullRaw(cursorRaw) {
		if err := json.Unmarshal(cursorRaw, &result.NextCursor); err != nil {
			return nil, errors.New("invalid MCP tools/list result: invalid nextCursor")
		}
	}
	return result, nil
}

// ValidateTool checks the structural fields required for a usable tool.
func ValidateTool(tool Tool) error {
	if tool.Name == "" {
		return errors.New("invalid MCP tool: missing name")
	}
	if len(tool.InputSchema) == 0 || IsNullRaw(tool.InputSchema) {
		return fmt.Errorf("invalid MCP tool %q: missing inputSchema", tool.Name)
	}
	schema, err := decodeObject(tool.InputSchema)
	if err != nil {
		return fmt.Errorf("invalid MCP tool %q: inputSchema must be an object", tool.Name)
	}
	typeRaw, ok := schema["type"]
	if !ok || IsNullRaw(typeRaw) {
		return fmt.Errorf("invalid MCP tool %q: inputSchema.type is required", tool.Name)
	}
	var schemaType string
	if err := json.Unmarshal(typeRaw, &schemaType); err != nil || schemaType != "object" {
		return fmt.Errorf("invalid MCP tool %q: inputSchema.type must be object", tool.Name)
	}
	return nil
}
