package comfyui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestPromptSplitterMatchesBaseline compares SplitPromptForDualCLIP with
// output captured from the baseline TypeScript splitPromptForDualCLIP.
func TestPromptSplitterMatchesBaseline(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "baseline_prompt_split.json"))
	if err != nil {
		t.Fatalf("read prompt splitter fixture: %v", err)
	}
	var baseline map[string]struct {
		ClipLPrompt string `json:"clipLPrompt"`
		T5XXLPrompt string `json:"t5xxlPrompt"`
	}
	if err := json.Unmarshal(raw, &baseline); err != nil {
		t.Fatalf("decode prompt splitter fixture: %v", err)
	}

	for prompt, want := range baseline {
		got := SplitPromptForDualCLIP(prompt)
		if got.ClipLPrompt != want.ClipLPrompt {
			t.Errorf("prompt %q: ClipLPrompt = %q, want %q", prompt, got.ClipLPrompt, want.ClipLPrompt)
		}
		if got.T5XXLPrompt != want.T5XXLPrompt {
			t.Errorf("prompt %q: T5XXLPrompt = %q, want %q", prompt, got.T5XXLPrompt, want.T5XXLPrompt)
		}
	}
}
