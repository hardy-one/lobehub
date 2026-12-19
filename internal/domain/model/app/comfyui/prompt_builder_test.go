package comfyui

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestPromptBuilderGraphShapeMatchesSDK(t *testing.T) {
	source := Graph{
		"1": newNode("Load Checkpoint", "CheckpointLoaderSimple", map[string]any{
			"ckpt_name": "model.safetensors",
		}),
		"2": newNode("Positive Prompt", "CLIPTextEncode", map[string]any{
			"clip": link("1", 1),
			"text": "old",
		}),
		"3": newNode("Save Image", "SaveImage", map[string]any{
			"images": link("2", 0),
		}),
	}

	builder := NewPromptBuilder(source, []string{"prompt"}, []string{"images"})
	builder.
		SetOutputNode("images", "3").
		SetInputNode("prompt", "2.inputs.text").
		Input("prompt", "new")
	if err := builder.Err(); err != nil {
		t.Fatalf("unexpected builder error: %v", err)
	}

	built := builder.MustBuild()
	if got := built["2"].Inputs["text"]; got != "new" {
		t.Errorf("mapped input = %v, want new", got)
	}
	if got := source["2"].Inputs["text"]; got != "old" {
		t.Errorf("source graph was mutated: %v", got)
	}

	gotJSON := marshalToAny(t, built)
	wantJSON := map[string]any{
		"1": map[string]any{
			"_meta":      map[string]any{"title": "Load Checkpoint"},
			"class_type": "CheckpointLoaderSimple",
			"inputs":     map[string]any{"ckpt_name": "model.safetensors"},
		},
		"2": map[string]any{
			"_meta":      map[string]any{"title": "Positive Prompt"},
			"class_type": "CLIPTextEncode",
			"inputs": map[string]any{
				"clip": []any{"1", float64(1)},
				"text": "new",
			},
		},
		"3": map[string]any{
			"_meta":      map[string]any{"title": "Save Image"},
			"class_type": "SaveImage",
			"inputs":     map[string]any{"images": []any{"2", float64(0)}},
		},
	}
	if !reflect.DeepEqual(gotJSON, wantJSON) {
		t.Errorf("serialized graph = %#v, want %#v", gotJSON, wantJSON)
	}

	data, err := json.Marshal(built)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	decoded, err := ParseGraph(data)
	if err != nil {
		t.Fatalf("ParseGraph: %v", err)
	}
	if decoded["1"].ClassType != "CheckpointLoaderSimple" || decoded["1"].Meta.Title != "Load Checkpoint" {
		t.Errorf("decoded node = %+v", decoded["1"])
	}
	if got := decoded["2"].Inputs["clip"]; !reflect.DeepEqual(got, []any{"1", float64(1)}) {
		t.Errorf("decoded link = %#v", got)
	}

	roundTrip, err := MarshalGraph(decoded)
	if err != nil {
		t.Fatalf("MarshalGraph: %v", err)
	}
	if !reflect.DeepEqual(marshalToAny(t, data), marshalToAny(t, roundTrip)) {
		t.Error("MarshalGraph round trip changed the graph")
	}
	if _, err := ParseGraph([]byte("{")); err == nil {
		t.Error("ParseGraph should reject invalid JSON")
	}
}

func TestPromptBuilderMarshalJSONUsesBuilderGraph(t *testing.T) {
	builder := NewPromptBuilder(Graph{
		"1": newNode("Save", "SaveImage", map[string]any{"images": []any{"2", 0}}),
	}, []string{"out"}, []string{"images"})
	builder.SetInputNode("out", "1.inputs.images").Input("out", []any{"3", 1})

	data, err := json.Marshal(builder)
	if err != nil {
		t.Fatalf("json.Marshal(builder): %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	inputs := got["1"].(map[string]any)["inputs"].(map[string]any)
	if !reflect.DeepEqual(inputs["images"], []any{"3", float64(1)}) {
		t.Errorf("marshaled links = %#v", inputs["images"])
	}
}

func TestPromptBuilderInputSemantics(t *testing.T) {
	source := Graph{
		"1": newNode("A", "NodeA", map[string]any{"field": "initial"}),
	}

	// nil is a no-op, matching `if (value !== undefined)`.
	builder := NewPromptBuilder(source, []string{"key", "multi"}, nil)
	builder.Input("key", nil)
	if err := builder.Err(); err != nil {
		t.Fatalf("nil input should be a no-op, got %v", err)
	}

	// A constructor key without setInputNode is rejected by Input.
	builder.Input("key", "value")
	if err := builder.Err(); err == nil || !strings.Contains(err.Error(), "Key key not found") {
		t.Fatalf("expected key-not-found error, got %v", err)
	}
	if _, err := builder.Build(); err == nil {
		t.Fatal("Build should surface recorded errors")
	}

	// Unknown key.
	fresh := NewPromptBuilder(source, nil, nil)
	fresh.Input("missing", "x")
	if err := fresh.Err(); err == nil || err.Error() != "Key missing not found" {
		t.Fatalf("unknown key error = %v", err)
	}

	// setInputNode can add keys not declared in the constructor (Kontext denoise).
	added := NewPromptBuilder(source, nil, nil)
	added.SetInputNode("late", "1.inputs.field").Input("late", "updated")
	if err := added.Err(); err != nil {
		t.Fatalf("late mapping error: %v", err)
	}
	if got := added.Workflow()["1"].Inputs["field"]; got != "updated" {
		t.Errorf("value = %v", got)
	}

	// Multiple paths.
	multi := NewPromptBuilder(Graph{
		"1": newNode("A", "NodeA", map[string]any{"a": "x"}),
		"2": newNode("B", "NodeB", map[string]any{"b": "y"}),
	}, []string{"both"}, nil)
	multi.SetInputNode("both", "1.inputs.a").AppendInputNode("both", "2.inputs.b").Input("both", "z")
	if multi.Workflow()["1"].Inputs["a"] != "z" || multi.Workflow()["2"].Inputs["b"] != "z" {
		t.Errorf("multi-path inputs = %v / %v", multi.Workflow()["1"].Inputs, multi.Workflow()["2"].Inputs)
	}

	// Invalid/reserved paths.
	bad := NewPromptBuilder(source, nil, nil)
	bad.InputRaw("1.inputs.__proto__", "x")
	if bad.Err() == nil {
		t.Error("expected reserved key error")
	}
	missingNode := NewPromptBuilder(source, nil, nil)
	missingNode.InputRaw("99.inputs.field", "x")
	if missingNode.Err() == nil {
		t.Error("expected missing node error")
	}
}

func TestPromptBuilderCloneBypassAndReinstate(t *testing.T) {
	builder := NewPromptBuilder(Graph{
		"1": newNode("A", "NodeA", map[string]any{"field": "v"}),
	}, []string{"key"}, []string{"out"})
	builder.SetInputNode("key", "1.inputs.field").SetOutputNode("out", "1").Input("key", "v1")

	cloned := builder.Clone()
	cloned.Input("key", "v2")
	if got := builder.Workflow()["1"].Inputs["field"]; got != "v1" {
		t.Errorf("clone mutated original: %v", got)
	}
	if got := cloned.Workflow()["1"].Inputs["field"]; got != "v2" {
		t.Errorf("clone value = %v", got)
	}

	bypassed := &PromptBuilder{prompt: builder.Workflow().Clone()}
	bypassed.Bypass("1", "2").Bypass("3")
	if !reflect.DeepEqual(bypassed.bypassNodes, []string{"1", "2", "3"}) {
		t.Errorf("bypassNodes = %v", bypassed.bypassNodes)
	}
	bypassed.Reinstate("2")
	if !reflect.DeepEqual(bypassed.bypassNodes, []string{"1", "3"}) {
		t.Errorf("after reinstate = %v", bypassed.bypassNodes)
	}
}

func TestPromptBuilderBuildReturnsIsolatedGraph(t *testing.T) {
	builder := NewPromptBuilder(Graph{
		"1": newNode("A", "NodeA", map[string]any{"field": []any{"x", 1}}),
	}, nil, nil)

	first := builder.MustBuild()
	first["1"].Inputs["field"].([]any)[0] = "mutated"
	second := builder.MustBuild()
	if got := second["1"].Inputs["field"].([]any)[0]; got != "x" {
		t.Errorf("Build did not isolate graph: %v", got)
	}

	if _, err := (&PromptBuilder{}).Build(); err != nil {
		// zero-value builder has nil graph; json encoding nil map is fine.
		var target *ComfyUIError
		if errors.As(err, &target) {
			t.Fatalf("unexpected structured error: %v", err)
		}
	}
}

func TestPromptBuilderMappingAccessors(t *testing.T) {
	builder := NewPromptBuilder(Graph{
		"1": newNode("A", "NodeA", map[string]any{"field": "v"}),
		"2": newNode("B", "NodeB", nil),
	}, []string{"key"}, []string{"images", "unmapped"})
	builder.SetInputNode("key", "1.inputs.field").SetOutputNode("images", "2").Bypass("1")

	if node, ok := builder.OutputNode("images"); !ok || node != "2" {
		t.Errorf("OutputNode(images) = %q, %v", node, ok)
	}
	if _, ok := builder.OutputNode("unmapped"); ok {
		t.Error("unmapped output should not resolve")
	}
	if _, ok := builder.OutputNode("missing"); ok {
		t.Error("missing output should not resolve")
	}
	if nodes := builder.OutputNodes(); !reflect.DeepEqual(nodes, map[string]string{"images": "2", "unmapped": ""}) {
		t.Errorf("OutputNodes = %v", nodes)
	}
	if paths, ok := builder.InputPaths("key"); !ok || !reflect.DeepEqual(paths, []string{"1.inputs.field"}) {
		t.Errorf("InputPaths(key) = %v, %v", paths, ok)
	}
	if _, ok := builder.InputPaths("missing"); ok {
		t.Error("missing input key should not resolve")
	}
	if nodes := builder.BypassNodes(); !reflect.DeepEqual(nodes, []string{"1"}) {
		t.Errorf("BypassNodes = %v", nodes)
	}
}
