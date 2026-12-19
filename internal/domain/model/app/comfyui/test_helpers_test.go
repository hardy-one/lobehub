package comfyui

import (
	"encoding/json"
	"reflect"
	"testing"
)

func ptrFloat(value float64) *float64 { return &value }
func ptrInt(value int) *int           { return &value }
func ptrInt64(value int64) *int64     { return &value }

type fakeResolver struct {
	components   map[string]string
	componentErr error
	vaeFiles     []string
	vaeErr       error
	calls        []string
}

func (r *fakeResolver) GetOptimalComponent(componentType, modelFamily string) (string, error) {
	r.calls = append(r.calls, componentType+":"+modelFamily)
	if r.componentErr != nil {
		return "", r.componentErr
	}
	return r.components[componentType+"|"+modelFamily], nil
}

func (r *fakeResolver) GetAvailableVAEFiles() ([]string, error) {
	r.calls = append(r.calls, "available_vae")
	if r.vaeErr != nil {
		return nil, r.vaeErr
	}
	return r.vaeFiles, nil
}

func fluxResolver() *fakeResolver {
	return &fakeResolver{
		components: map[string]string{
			"t5|FLUX":   "t5xxl_fp16.safetensors",
			"vae|FLUX":  "ae.safetensors",
			"clip|FLUX": "clip_l.safetensors",
		},
	}
}

func fixedSeedContext(resolver ModelResolver, seed int64) *WorkflowContext {
	return &WorkflowContext{
		ModelResolver: resolver,
		SeedGenerator: func() int64 { return seed },
	}
}

func mustGraph(t *testing.T, builder *PromptBuilder, err error) Graph {
	t.Helper()
	if err != nil {
		t.Fatalf("workflow build failed: %v", err)
	}
	if builder == nil {
		t.Fatal("expected non-nil builder")
	}
	graph, err := builder.Build()
	if err != nil {
		t.Fatalf("prompt build failed: %v", err)
	}
	return graph
}

func assertNodeCount(t *testing.T, graph Graph, want int) {
	t.Helper()
	if len(graph) != want {
		t.Fatalf("node count = %d, want %d (nodes: %v)", len(graph), want, graphIDs(graph))
	}
}

func graphIDs(graph Graph) []string {
	ids := make([]string, 0, len(graph))
	for id := range graph {
		ids = append(ids, id)
	}
	return ids
}

func assertNode(t *testing.T, graph Graph, id, title, classType string) *Node {
	t.Helper()
	node, ok := graph[id]
	if !ok || node == nil {
		t.Fatalf("node %q missing", id)
	}
	if node.Meta.Title != title {
		t.Errorf("node %q title = %q, want %q", id, node.Meta.Title, title)
	}
	if node.ClassType != classType {
		t.Errorf("node %q class_type = %q, want %q", id, node.ClassType, classType)
	}
	return node
}

func assertInput(t *testing.T, graph Graph, id, field string, want any) {
	t.Helper()
	node, ok := graph[id]
	if !ok || node == nil {
		t.Fatalf("node %q missing", id)
	}
	got, exists := node.Inputs[field]
	if !exists {
		t.Fatalf("node %q has no input %q (inputs: %v)", id, field, node.Inputs)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("node %q input %q = %#v, want %#v", id, field, got, want)
	}
}

func assertNoInput(t *testing.T, graph Graph, id, field string) {
	t.Helper()
	node, ok := graph[id]
	if !ok || node == nil {
		t.Fatalf("node %q missing", id)
	}
	if _, exists := node.Inputs[field]; exists {
		t.Errorf("node %q unexpectedly has input %q", id, field)
	}
}

func assertLink(t *testing.T, graph Graph, id, field, target string, output int) {
	t.Helper()
	assertInput(t, graph, id, field, []any{target, output})
}

func marshalToAny(t *testing.T, value any) any {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	return out
}
