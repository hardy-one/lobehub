package comfyui

import (
	"encoding/json"
	"fmt"
	"strings"
)

// NodeMeta mirrors the `_meta` object emitted by @saintno/comfyui-sdk
// PromptBuilder workflows.
type NodeMeta struct {
	Title string `json:"title"`
}

// Node is one ComfyUI prompt graph node: `_meta`, `class_type` and `inputs`.
// Input values are primitives or links ([]any{"<node-id>", <output-index>}).
type Node struct {
	Meta      NodeMeta       `json:"_meta"`
	ClassType string         `json:"class_type"`
	Inputs    map[string]any `json:"inputs"`
}

// Graph is the ComfyUI prompt graph keyed by node ID, matching the object
// accepted by POST /prompt (`prompt` field).
type Graph map[string]*Node

// Clone returns a deep copy of the graph.
func (g Graph) Clone() Graph {
	if g == nil {
		return nil
	}
	cloned := make(Graph, len(g))
	for id, node := range g {
		if node == nil {
			cloned[id] = nil
			continue
		}
		inputs := make(map[string]any, len(node.Inputs))
		for key, value := range node.Inputs {
			inputs[key] = cloneAny(value)
		}
		cloned[id] = &Node{
			Meta:      node.Meta,
			ClassType: node.ClassType,
			Inputs:    inputs,
		}
	}
	return cloned
}

// MarshalGraph serializes a ComfyUI prompt graph to JSON.
func MarshalGraph(graph Graph) ([]byte, error) {
	return json.Marshal(graph)
}

// ParseGraph decodes a ComfyUI prompt graph JSON document.
func ParseGraph(data []byte) (Graph, error) {
	var graph Graph
	if err := json.Unmarshal(data, &graph); err != nil {
		return nil, err
	}
	return graph, nil
}

func cloneAny(value any) any {
	switch typed := value.(type) {
	case []any:
		copied := make([]any, len(typed))
		for i, item := range typed {
			copied[i] = cloneAny(item)
		}
		return copied
	case map[string]any:
		copied := make(map[string]any, len(typed))
		for key, item := range typed {
			copied[key] = cloneAny(item)
		}
		return copied
	default:
		return value
	}
}

// PromptBuilder is a Go port of @saintno/comfyui-sdk's PromptBuilder
// (build/index.esm.js class v). It wraps a workflow graph, maps logical
// input keys to node input paths, and allows those inputs to be overwritten
// without touching the rest of the graph.
type PromptBuilder struct {
	prompt        Graph
	mapInputKeys  map[string][]string
	mapOutputKeys map[string]string
	bypassNodes   []string
	err           error
}

// NewPromptBuilder mirrors `new PromptBuilder(prompt, inputKeys, outputKeys)`.
// The graph is deep-cloned, matching structuredClone in the SDK.
func NewPromptBuilder(graph Graph, inputKeys, outputKeys []string) *PromptBuilder {
	builder := &PromptBuilder{
		prompt:        graph.Clone(),
		mapInputKeys:  make(map[string][]string, len(inputKeys)),
		mapOutputKeys: make(map[string]string, len(outputKeys)),
	}
	for _, key := range inputKeys {
		builder.mapInputKeys[key] = nil
	}
	for _, key := range outputKeys {
		builder.mapOutputKeys[key] = ""
	}
	return builder
}

// Clone mirrors PromptBuilder.clone: the prompt, mappings and bypass list are
// copied; the prompt graph is deep-cloned.
func (b *PromptBuilder) Clone() *PromptBuilder {
	cloned := &PromptBuilder{
		prompt:        b.prompt.Clone(),
		mapInputKeys:  make(map[string][]string, len(b.mapInputKeys)),
		mapOutputKeys: make(map[string]string, len(b.mapOutputKeys)),
		bypassNodes:   append([]string(nil), b.bypassNodes...),
	}
	for key, paths := range b.mapInputKeys {
		cloned.mapInputKeys[key] = append([]string(nil), paths...)
	}
	for key, path := range b.mapOutputKeys {
		cloned.mapOutputKeys[key] = path
	}
	return cloned
}

// Bypass marks node IDs to be bypassed at generation time.
func (b *PromptBuilder) Bypass(nodeIDs ...string) *PromptBuilder {
	b.bypassNodes = append(b.bypassNodes, nodeIDs...)
	return b
}

// Reinstate removes the first occurrence of each node ID from the bypass list,
// matching the SDK's splice(indexOf(...), 1) behavior.
func (b *PromptBuilder) Reinstate(nodeIDs ...string) *PromptBuilder {
	for _, nodeID := range nodeIDs {
		for i, existing := range b.bypassNodes {
			if existing == nodeID {
				b.bypassNodes = append(b.bypassNodes[:i], b.bypassNodes[i+1:]...)
				break
			}
		}
	}
	return b
}

// SetInputNode associates an input key with a node input path such as
// "2.inputs.text".
func (b *PromptBuilder) SetInputNode(inputKey, path string) *PromptBuilder {
	b.mapInputKeys[inputKey] = []string{path}
	return b
}

// AppendInputNode appends one or more paths to an input key, matching
// appendRawInputNode.
func (b *PromptBuilder) AppendInputNode(inputKey string, paths ...string) *PromptBuilder {
	b.mapInputKeys[inputKey] = append(b.mapInputKeys[inputKey], paths...)
	return b
}

// SetOutputNode associates an output key with a node ID.
func (b *PromptBuilder) SetOutputNode(outputKey, nodeID string) *PromptBuilder {
	b.mapOutputKeys[outputKey] = nodeID
	return b
}

// OutputNode returns the node ID mapped to an output key (for example
// "images" -> "12"), mirroring PromptBuilder.mapOutputKeys.
func (b *PromptBuilder) OutputNode(outputKey string) (string, bool) {
	nodeID, ok := b.mapOutputKeys[outputKey]
	if !ok || nodeID == "" {
		return "", false
	}
	return nodeID, true
}

// OutputNodes returns a copy of the output key -> node ID mapping.
func (b *PromptBuilder) OutputNodes() map[string]string {
	nodes := make(map[string]string, len(b.mapOutputKeys))
	for key, nodeID := range b.mapOutputKeys {
		nodes[key] = nodeID
	}
	return nodes
}

// InputPaths returns a copy of the node input paths mapped to an input key.
func (b *PromptBuilder) InputPaths(inputKey string) ([]string, bool) {
	paths, ok := b.mapInputKeys[inputKey]
	if !ok || len(paths) == 0 {
		return nil, false
	}
	return append([]string(nil), paths...), true
}

// BypassNodes returns a copy of the node IDs marked for bypass.
func (b *PromptBuilder) BypassNodes() []string {
	return append([]string(nil), b.bypassNodes...)
}

// Input sets an input key to a value. A nil value is a no-op, matching the
// SDK's `if (value !== undefined)` guard. An unmapped key records an error
// (`Key <key> not found`) that Build reports.
func (b *PromptBuilder) Input(key string, value any) *PromptBuilder {
	if value == nil {
		return b
	}
	paths, ok := b.mapInputKeys[key]
	if !ok || len(paths) == 0 {
		b.err = fmt.Errorf("Key %s not found", key)
		return b
	}
	for _, path := range paths {
		b.InputRaw(path, value)
	}
	return b
}

// InputRaw sets a value at an explicit `<node>.inputs.<field>` path.
func (b *PromptBuilder) InputRaw(path string, value any) *PromptBuilder {
	if value == nil || b.err != nil {
		return b
	}

	parts := strings.Split(path, ".")
	if len(parts) != 3 || parts[1] != "inputs" {
		b.err = fmt.Errorf("unsupported prompt path %q", path)
		return b
	}
	nodeID, field := parts[0], parts[2]
	if isReservedPromptKey(nodeID) || isReservedPromptKey(field) {
		b.err = fmt.Errorf("Invalid key: %s", path)
		return b
	}

	node, ok := b.prompt[nodeID]
	if !ok || node == nil {
		b.err = fmt.Errorf("Node %s not found", nodeID)
		return b
	}
	if node.Inputs == nil {
		node.Inputs = make(map[string]any)
	}
	node.Inputs[field] = cloneAny(value)
	return b
}

func isReservedPromptKey(key string) bool {
	return key == "__proto__" || key == "constructor" || key == "prototype"
}

// Workflow returns the internal graph, mirroring the SDK's `workflow` getter.
func (b *PromptBuilder) Workflow() Graph {
	return b.prompt
}

// Err returns the first error recorded by Input or InputRaw.
func (b *PromptBuilder) Err() error {
	return b.err
}

// Build returns a deep copy of the graph, or the first recorded error.
// The copy prevents callers from mutating builder state after serialization.
func (b *PromptBuilder) Build() (Graph, error) {
	if b.err != nil {
		return nil, b.err
	}
	return b.prompt.Clone(), nil
}

// MustBuild is Build with a panic on error.
func (b *PromptBuilder) MustBuild() Graph {
	graph, err := b.Build()
	if err != nil {
		panic(err)
	}
	return graph
}

// MarshalJSON serializes the built prompt graph, so json.Marshal(builder)
// produces the same JSON object shape as JSON.stringify(builder.workflow).
func (b *PromptBuilder) MarshalJSON() ([]byte, error) {
	graph, err := b.Build()
	if err != nil {
		return nil, err
	}
	return json.Marshal(graph)
}

func newNode(title, classType string, inputs map[string]any) *Node {
	if inputs == nil {
		inputs = make(map[string]any)
	}
	return &Node{
		Meta:      NodeMeta{Title: title},
		ClassType: classType,
		Inputs:    inputs,
	}
}

// link builds a ComfyUI connection reference: [nodeID, outputIndex].
func link(nodeID string, outputIndex int) []any {
	return []any{nodeID, outputIndex}
}

func putNonEmpty(inputs map[string]any, key, value string) {
	if value != "" {
		inputs[key] = value
	}
}

func putOptional[T any](inputs map[string]any, key string, value *T) {
	if value != nil {
		inputs[key] = *value
	}
}

func ptrValue[T any](value *T) any {
	if value == nil {
		return nil
	}
	return *value
}

func resolveSeed(params *WorkflowBuildParams, ctx *WorkflowContext) int64 {
	if params != nil && params.Seed != nil {
		return *params.Seed
	}
	if ctx != nil && ctx.SeedGenerator != nil {
		return ctx.SeedGenerator()
	}
	return GenerateUniqueSeeds(1)[0]
}
