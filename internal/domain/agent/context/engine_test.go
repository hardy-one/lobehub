package context

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

type fixedMessageCounter struct {
	perMessage int
	textTokens int
}

func (c fixedMessageCounter) CountText(text string) int {
	if strings.TrimSpace(text) == "" {
		return 0
	}
	return c.textTokens
}

func (c fixedMessageCounter) CountMessage(model.Message) int { return c.perMessage }

func (c fixedMessageCounter) CountMessages(messages []model.Message) int {
	return c.perMessage * len(messages)
}

func boolPtr(value bool) *bool { return &value }

func intPtr(value int) *int { return &value }

func TestDefaultEngineOrder(t *testing.T) {
	engine := NewDefaultEngine()
	want := []string{
		ProcessorSystemRole,
		ProcessorAgentDocuments,
		ProcessorMemoryRecall,
		ProcessorKnowledgeRAG,
		ProcessorHistoryWindow,
		ProcessorCompressionTrigger,
		ProcessorToolManifestInject,
		ProcessorMultimodalBlobResolve,
	}
	if got := engine.ProcessorNames(); !reflect.DeepEqual(got, want) {
		t.Fatalf("ProcessorNames() = %v, want %v", got, want)
	}
}

type namedProcessor struct {
	name    string
	process func(ctx *PipelineContext) error
}

func (p namedProcessor) Name() string { return p.name }
func (p namedProcessor) Process(ctx *PipelineContext) error {
	if p.process != nil {
		return p.process(ctx)
	}
	return nil
}

func TestNewEngineValidation(t *testing.T) {
	if _, err := NewEngine(); err == nil {
		t.Fatal("NewEngine() with no processors should fail")
	}
	if _, err := NewEngine(nil); err == nil {
		t.Fatal("NewEngine(nil) should fail")
	}
	if _, err := NewEngine(namedProcessor{name: ""}); err == nil {
		t.Fatal("NewEngine with empty name should fail")
	}
	if _, err := NewEngine(namedProcessor{name: "a"}, namedProcessor{name: "a"}); err == nil {
		t.Fatal("NewEngine with duplicate name should fail")
	}
	engine, err := NewEngine(namedProcessor{name: "a"})
	if err != nil {
		t.Fatalf("NewEngine valid: %v", err)
	}
	processors := engine.Processors()
	processors[0] = namedProcessor{name: "mutated"}
	if engine.ProcessorNames()[0] != "a" {
		t.Fatal("Processors() must return a copy")
	}
}

func TestSystemRoleAndInjectionOrder(t *testing.T) {
	input := Input{
		SystemRole: "You are Lobe.",
		AgentDocuments: []DocumentBlock{{
			ID:      "doc_1",
			Title:   "Runbook",
			Path:    "/runbook.md",
			Content: "Keep deploys boring.",
			Notes:   []string{"updated today"},
		}},
		Memories: []MemoryBlock{{
			ID:      "mem_1",
			Kind:    "preference",
			Content: "Prefers concise answers.",
		}},
		Knowledge: []KnowledgeChunk{{
			ID:      "kb_1",
			Source:  "handbook",
			Content: "Blue-green deploys are required.",
			Score:   0.93,
		}},
		Messages: []model.Message{
			{ID: "m1", Role: model.RoleUser, Content: "Hello"},
			{ID: "m2", Role: model.RoleAssistant, Content: "Hi"},
		},
		Compression: CompressionConfig{MaxWindowTokens: 20_000},
	}
	inputBefore := mustMarshal(t, input)

	output, err := NewDefaultEngine().Process(input)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if len(output.Messages) != 3 {
		t.Fatalf("len(Messages) = %d, want 3", len(output.Messages))
	}
	system := output.Messages[0]
	if system.Role != model.RoleSystem {
		t.Fatalf("first message role = %q, want system", system.Role)
	}
	order := []string{"You are Lobe.", "<agent_documents>", "<user_memory>", "<knowledge_rag>"}
	last := -1
	for _, fragment := range order {
		index := strings.Index(system.Content, fragment)
		if index < 0 {
			t.Fatalf("system content missing %q: %s", fragment, system.Content)
		}
		if index <= last {
			t.Fatalf("system section %q out of order in %q", fragment, system.Content)
		}
		last = index
	}
	if !strings.Contains(system.Content, "Keep deploys boring.") ||
		!strings.Contains(system.Content, "Prefers concise answers.") ||
		!strings.Contains(system.Content, "Blue-green deploys are required.") {
		t.Fatalf("system content missing injected sections: %s", system.Content)
	}
	if output.Messages[1].Content != "Hello" || output.Messages[2].Content != "Hi" {
		t.Fatalf("history changed: %+v", output.Messages[1:])
	}
	if got := len(output.Trace); got != 8 {
		t.Fatalf("trace length = %d, want 8", got)
	}
	for index, trace := range output.Trace {
		if !trace.Processed {
			t.Fatalf("trace[%d] (%s) not processed", index, trace.Name)
		}
	}
	if after := mustMarshal(t, input); string(after) != string(inputBefore) {
		t.Fatal("Process mutated its input")
	}
}

func TestHistoryWindowTrimsOldestAndPreservesCurrentTurn(t *testing.T) {
	messages := []model.Message{
		{ID: "m0", Role: model.RoleUser, Content: "old user"},
		{ID: "m1", Role: model.RoleAssistant, Content: "old assistant"},
		{ID: "m2", Role: model.RoleUser, Content: "second user"},
		{ID: "m3", Role: model.RoleAssistant, ToolCalls: []model.ToolCall{
			{ID: "c1", Identifier: "tool"},
			{ID: "c2", Identifier: "tool"},
		}},
		{ID: "m4", Role: model.RoleTool, ToolCallID: "c1", Content: "r1"},
		{ID: "m5", Role: model.RoleTool, ToolCallID: "c2", Content: "r2"},
		{ID: "m6", Role: model.RoleUser, Content: "latest user"},
		{ID: "m7", Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "c3", Identifier: "tool"}}},
		{ID: "m8", Role: model.RoleTool, ToolCallID: "c3", Content: "r3"},
	}
	input := Input{
		SystemRole: "system",
		Messages:   messages,
		Compression: CompressionConfig{
			Enabled:         boolPtr(false),
			MaxWindowTokens: 70,
		},
		Tokenizer: fixedMessageCounter{perMessage: 10},
	}

	output, err := NewDefaultEngine().Process(input)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if len(output.Messages) != 7 {
		t.Fatalf("len(Messages) = %d, want 7 (system + 6 history)", len(output.Messages))
	}
	gotIDs := make([]string, 0, len(output.Messages))
	for _, message := range output.Messages {
		gotIDs = append(gotIDs, message.ID)
	}
	wantIDs := []string{"", "m3", "m4", "m5", "m6", "m7", "m8"}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Fatalf("message order = %v, want %v", gotIDs, wantIDs)
	}
	historyTrace := findTrace(output.Trace, ProcessorHistoryWindow)
	if historyTrace == nil || historyTrace.Trimmed != 3 || historyTrace.TokensBefore != 100 || historyTrace.TokensAfter != 70 {
		t.Fatalf("history trace = %+v", historyTrace)
	}
	if output.Metadata["historyWindowOverBudget"] != nil {
		t.Fatal("history should fit exactly")
	}
}

func TestHistoryWindowKeepsOverBudgetLatestTurn(t *testing.T) {
	messages := []model.Message{
		{ID: "m0", Role: model.RoleUser, Content: "old"},
		{ID: "m1", Role: model.RoleAssistant, Content: "old reply"},
		{ID: "m2", Role: model.RoleUser, Content: "latest user"},
		{ID: "m3", Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "c1"}}},
		{ID: "m4", Role: model.RoleTool, ToolCallID: "c1", Content: "result"},
	}
	input := Input{
		SystemRole: "system",
		Messages:   messages,
		Compression: CompressionConfig{
			Enabled:         boolPtr(false),
			MaxWindowTokens: 35,
		},
		Tokenizer: fixedMessageCounter{perMessage: 10},
	}
	output, err := NewDefaultEngine().Process(input)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if len(output.Messages) != 4 {
		t.Fatalf("len(Messages) = %d, want 4", len(output.Messages))
	}
	if output.Messages[1].ID != "m2" || output.Messages[3].ID != "m4" {
		t.Fatalf("latest turn not preserved: %+v", output.Messages)
	}
	if output.Metadata["historyWindowOverBudget"] != true {
		t.Fatalf("expected historyWindowOverBudget metadata, got %#v", output.Metadata)
	}
}

func TestCompressionTriggerDecisions(t *testing.T) {
	messages := []model.Message{
		{ID: "m0", Role: model.RoleUser, Content: "old question"},
		{ID: "m1", Role: model.RoleAssistant, Content: "old answer"},
		{ID: "m2", Role: model.RoleUser, Content: "latest question"},
	}

	run := func(config CompressionConfig) CompressionDecision {
		input := Input{
			Messages:    model.CloneMessages(messages),
			Compression: config,
			Tokenizer:   fixedMessageCounter{perMessage: 10},
		}
		engine, err := NewEngine(CompressionTriggerProcessor{})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		output, err := engine.Process(input)
		if err != nil {
			t.Fatalf("Process: %v", err)
		}
		return output.Compression
	}

	base := CompressionConfig{
		MaxWindowTokens:       100,
		ThresholdRatio:        0.25,
		DriftMultiplier:       1,
		MinCompressibleTokens: intPtr(0),
		KeepRecentTokens:      intPtr(0),
	}

	required := run(base)
	if !required.Required || required.TriggerReason != "threshold_exceeded" {
		t.Fatalf("expected threshold_exceeded, got %+v", required)
	}
	if required.Threshold != 25 || required.CurrentTokenCount != 30 || required.CompressibleTokens != 20 {
		t.Fatalf("unexpected token accounting: %+v", required)
	}

	below := base
	below.MaxWindowTokens = 200
	if decision := run(below); decision.Required || decision.TriggerReason != "below_threshold" {
		t.Fatalf("expected below_threshold, got %+v", decision)
	}

	insufficient := base
	insufficient.MinCompressibleTokens = intPtr(30)
	if decision := run(insufficient); decision.Required ||
		decision.TriggerReason != "insufficient_compressible_history" {
		t.Fatalf("expected insufficient_compressible_history, got %+v", decision)
	}

	disabled := base
	disabled.Enabled = boolPtr(false)
	if decision := run(disabled); decision.Required || decision.TriggerReason != "disabled" {
		t.Fatalf("expected disabled, got %+v", decision)
	}

	withSummary := Input{
		SystemRole: "system",
		Messages: append([]model.Message{
			{ID: "sum", Role: model.RoleCompressedGroup, Content: "summary"},
		}, model.CloneMessages(messages)...),
		Compression: CompressionConfig{
			MaxWindowTokens: 100,
			ThresholdRatio:  0.1,
			DriftMultiplier: 1,
		},
		Tokenizer: fixedMessageCounter{perMessage: 10},
	}
	engine, err := NewEngine(CompressionTriggerProcessor{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	output, err := engine.Process(withSummary)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if output.Compression.Threshold != 65 {
		t.Fatalf("recompression threshold = %d, want 65", output.Compression.Threshold)
	}
	if output.Compression.ExistingSummary == "" {
		t.Fatal("existing summary was not reported")
	}
}

func TestToolManifestInjectAndForceFinish(t *testing.T) {
	manifests := []model.ToolManifest{
		{Identifier: "lobe-web", APIName: "search", Description: "Search the web", Parameters: json.RawMessage(`{ "type": "object" }`)},
		{Identifier: "lobe-web", APIName: "crawl", Description: "Crawl a URL"},
		{Identifier: "lobe-web", APIName: "search", Description: "duplicate"},
		{Identifier: "lobe-limited", APIName: "run", Description: "Limited"},
	}
	input := Input{
		Messages:         []model.Message{{ID: "m1", Role: model.RoleUser, Content: "hi"}},
		ToolManifests:    manifests,
		AllowedToolNames: []string{"lobe-web"},
	}
	output, err := NewDefaultEngine().Process(input)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if len(output.Tools) != 2 {
		t.Fatalf("len(Tools) = %d, want 2", len(output.Tools))
	}
	if output.Tools[0].APIName != "search" || output.Tools[1].APIName != "crawl" {
		t.Fatalf("tool order = %+v", output.Tools)
	}
	system := output.Messages[0].Content
	if !strings.Contains(system, "<tool_manifests>") || !strings.Contains(system, "lobe-web____search") {
		t.Fatalf("tool manifest block missing: %s", system)
	}
	if strings.Count(system, "lobe-web____search") != 1 {
		t.Fatalf("duplicate tool not deduplicated: %s", system)
	}

	disabledInput := input
	disabledInput.AllowedToolNames = nil
	disabledInput.DisabledPluginIDs = []string{"lobe-limited"}
	disabledOutput, err := NewDefaultEngine().Process(disabledInput)
	if err != nil {
		t.Fatalf("Process disabled plugin: %v", err)
	}
	for _, tool := range disabledOutput.Tools {
		if tool.Identifier == "lobe-limited" {
			t.Fatalf("disabled plugin leaked into tools: %+v", disabledOutput.Tools)
		}
	}

	forceInput := input
	forceInput.ForceFinish = true
	forceInput.ForceFinishPrompt = "Wrap up now."
	forceOutput, err := NewDefaultEngine().Process(forceInput)
	if err != nil {
		t.Fatalf("Process force finish: %v", err)
	}
	if len(forceOutput.Tools) != 0 {
		t.Fatalf("force finish should strip tools, got %+v", forceOutput.Tools)
	}
	if !strings.Contains(forceOutput.Messages[0].Content, "<force_finish>\nWrap up now.\n</force_finish>") {
		t.Fatalf("force finish prompt missing: %s", forceOutput.Messages[0].Content)
	}
	if forceOutput.Metadata["toolsStrippedByForceFinish"] != true {
		t.Fatalf("missing strip metadata: %#v", forceOutput.Metadata)
	}
}

func TestCompressionTriggerLegacySystemSummary(t *testing.T) {
	input := Input{
		Messages: []model.Message{
			{
				ID:       "sys",
				Role:     model.RoleSystem,
				Content:  "legacy summary",
				Metadata: map[string]any{"compressionSummary": true},
			},
			{ID: "m1", Role: model.RoleUser, Content: "old question"},
			{ID: "m2", Role: model.RoleAssistant, Content: "old answer"},
			{ID: "m3", Role: model.RoleUser, Content: "latest question"},
		},
		Compression: CompressionConfig{
			MaxWindowTokens:       100,
			ThresholdRatio:        0.1,
			DriftMultiplier:       1,
			MinCompressibleTokens: intPtr(0),
			KeepRecentTokens:      intPtr(0),
		},
		Tokenizer: fixedMessageCounter{perMessage: 10},
	}
	engine, err := NewEngine(CompressionTriggerProcessor{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	output, err := engine.Process(input)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if output.Compression.ExistingSummary != "legacy summary" {
		t.Fatalf("existing summary = %q", output.Compression.ExistingSummary)
	}
	if output.Compression.Threshold != 65 {
		t.Fatalf("hysteresis threshold = %d, want 65", output.Compression.Threshold)
	}
}

func TestMultimodalBlobResolve(t *testing.T) {
	input := Input{
		Messages: []model.Message{{
			ID:   "m1",
			Role: model.RoleUser,
			ContentParts: []model.ContentPart{
				{Type: model.ContentPartImage, Blob: &model.BlobRef{FileID: "f1"}},
				{Type: model.ContentPartFile, Blob: &model.BlobRef{ID: "b2", URL: "https://inline.example/b2"}},
				{Type: model.ContentPartImage, Blob: &model.BlobRef{FileID: "f3"}},
			},
		}},
		ResolvedBlobs: map[string]model.ResolvedBlob{
			"file:f1": {Key: "file:f1", FileID: "f1", URL: "https://cdn.example/f1", Resolved: true},
		},
	}
	output, err := NewDefaultEngine().Process(input)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	parts := output.Messages[0].ContentParts
	if parts[0].ResolvedURL != "https://cdn.example/f1" {
		t.Fatalf("f1 resolved URL = %q", parts[0].ResolvedURL)
	}
	if parts[1].ResolvedURL != "https://inline.example/b2" {
		t.Fatalf("inline URL = %q", parts[1].ResolvedURL)
	}
	if parts[2].ResolvedURL != "" {
		t.Fatalf("f3 should stay unresolved, got %q", parts[2].ResolvedURL)
	}
	if input.Messages[0].ContentParts[0].ResolvedURL != "" {
		t.Fatal("Process mutated input content parts")
	}
	unresolved, ok := output.Metadata["unresolvedBlobKeys"].([]string)
	if !ok || !reflect.DeepEqual(unresolved, []string{"file:f3"}) {
		t.Fatalf("unresolvedBlobKeys = %#v", output.Metadata["unresolvedBlobKeys"])
	}
	if len(output.ResolvedBlobs) != 2 {
		t.Fatalf("len(ResolvedBlobs) = %d, want 2", len(output.ResolvedBlobs))
	}
}

func TestEngineIsDeterministicAndImmutable(t *testing.T) {
	input := Input{
		SystemRole: "You are Lobe.",
		AgentDocuments: []DocumentBlock{{
			ID: "doc", Title: "Doc", Content: "Document body",
		}},
		Memories:  []MemoryBlock{{ID: "mem", Kind: "context", Content: "User likes Go"}},
		Knowledge: []KnowledgeChunk{{ID: "kb", Content: "Facts", Score: 0.5}},
		Messages: []model.Message{
			{ID: "m1", Role: model.RoleUser, Content: "hello"},
			{ID: "m2", Role: model.RoleAssistant, Content: "hi"},
		},
		ToolManifests: []model.ToolManifest{{
			Identifier: "lobe-core", APIName: "echo", Description: "Echo",
			Parameters: json.RawMessage(`{"type":"object"}`),
		}},
		Compression: CompressionConfig{MaxWindowTokens: 10_000},
	}
	before := mustMarshal(t, input)
	engine := NewDefaultEngine()
	first, err := engine.Process(input)
	if err != nil {
		t.Fatalf("first Process: %v", err)
	}
	second, err := engine.Process(input)
	if err != nil {
		t.Fatalf("second Process: %v", err)
	}
	if string(mustMarshal(t, first)) != string(mustMarshal(t, second)) {
		t.Fatal("engine output is not deterministic")
	}
	if after := mustMarshal(t, input); string(after) != string(before) {
		t.Fatal("engine mutated input")
	}
}

func TestEngineProcessorErrorAndAbort(t *testing.T) {
	sentinel := errors.New("boom")
	engine, err := NewEngine(
		namedProcessor{name: "first", process: func(ctx *PipelineContext) error {
			ctx.AbortPipeline("stop here")
			return nil
		}},
		namedProcessor{name: "second", process: func(ctx *PipelineContext) error {
			return sentinel
		}},
	)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	output, err := engine.Process(Input{Messages: []model.Message{{Role: model.RoleUser, Content: "hi"}}})
	if err != nil {
		t.Fatalf("Process abort: %v", err)
	}
	if !output.Aborted || output.AbortReason != "stop here" {
		t.Fatalf("abort output = %+v", output)
	}
	if len(output.Trace) != 1 || output.Trace[0].Name != "first" || !output.Trace[0].Aborted {
		t.Fatalf("abort trace = %+v", output.Trace)
	}

	failing, err := NewEngine(namedProcessor{name: "failing", process: func(ctx *PipelineContext) error {
		return sentinel
	}})
	if err != nil {
		t.Fatalf("NewEngine failing: %v", err)
	}
	_, err = failing.Process(Input{})
	var pipelineErr *PipelineError
	if !errors.As(err, &pipelineErr) {
		t.Fatalf("error = %v, want *PipelineError", err)
	}
	if pipelineErr.Processor != "failing" || !errors.Is(err, sentinel) {
		t.Fatalf("pipeline error = %+v", pipelineErr)
	}
}

func TestDefaultTokenCounterDeterministic(t *testing.T) {
	counter := DefaultTokenCounter{}
	if got := counter.CountText(""); got != 0 {
		t.Fatalf("CountText empty = %d, want 0", got)
	}
	if got := counter.CountText("abcd"); got != 1 {
		t.Fatalf("CountText abcd = %d, want 1", got)
	}
	if got := counter.CountText("abcde"); got != 2 {
		t.Fatalf("CountText abcde = %d, want 2", got)
	}
	message := model.Message{
		Role:    model.RoleAssistant,
		Content: "hello world",
		ToolCalls: []model.ToolCall{{
			ID: "c1", Identifier: "tool", APIName: "run", Arguments: "{}",
		}},
	}
	if got := counter.CountMessage(message); got < 10 {
		t.Fatalf("CountMessage = %d, want at least framing overhead", got)
	}
}

func findTrace(trace []StageTrace, name string) *StageTrace {
	for index := range trace {
		if trace[index].Name == name {
			return &trace[index]
		}
	}
	return nil
}

func mustMarshal(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return encoded
}
