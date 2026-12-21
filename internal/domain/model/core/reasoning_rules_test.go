package core

import (
	"reflect"
	"testing"
)

func TestTranslateLegacyReasoningConfig(t *testing.T) {
	t.Run("no legacy keys returns input unchanged", func(t *testing.T) {
		input := map[string]any{"reasoningEffort": "high"}
		got := TranslateLegacyReasoningConfig(input, "gpt-5.2", "openai")
		if !reflect.DeepEqual(got, input) {
			t.Fatalf("got %v, want %v", got, input)
		}
	})

	t.Run("single legacy key moves to reasoningEffort", func(t *testing.T) {
		got := TranslateLegacyReasoningConfig(
			map[string]any{"gpt5_6ReasoningEffort": "max"}, "gpt-5.6", "openai")
		want := map[string]any{"reasoningEffort": "max"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("known card key wins over generic reasoningEffort", func(t *testing.T) {
		got := TranslateLegacyReasoningConfig(map[string]any{
			"reasoningEffort":       "low",
			"gpt5_2ReasoningEffort": "high",
		}, "gpt-5.2", "openai")
		want := map[string]any{"reasoningEffort": "high"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("single legacy key wins over generic value", func(t *testing.T) {
		got := TranslateLegacyReasoningConfig(map[string]any{
			"reasoningEffort": "low",
			"effort":          "high",
		}, "unknown-model", "unknown-provider")
		want := map[string]any{"reasoningEffort": "high"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("disagreeing legacy keys keep the generic value", func(t *testing.T) {
		got := TranslateLegacyReasoningConfig(map[string]any{
			"reasoningEffort": "low",
			"effort":          "high",
			"thinkingLevel":   "medium",
		}, "unknown-model", "unknown-provider")
		want := map[string]any{"reasoningEffort": "low"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("offered card key drops stale generic pick", func(t *testing.T) {
		// deepseekV4ReasoningEffort offers none/high/max; "low" is not offered,
		// so the stale generic reasoningEffort is removed.
		got := TranslateLegacyReasoningConfig(map[string]any{
			"reasoningEffort":           "low",
			"deepseekV4ReasoningEffort": "max",
		}, "deepseek-v4", "deepseek")
		want := map[string]any{"reasoningEffort": "max"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})
}

func TestMigrateReasoningConfigConflict(t *testing.T) {
	next, conflict := MigrateReasoningConfig(map[string]any{
		"reasoningEffort": "low",
		"effort":          "high",
	}, "")
	if !conflict || next != nil {
		t.Fatalf("expected conflict, got next=%v conflict=%v", next, conflict)
	}
}

func TestStripLegacyEffortKeys(t *testing.T) {
	input := map[string]any{
		"reasoningEffort": "high",
		"effort":          "low",
		"reasoningMode":   "pro",
	}
	got := StripLegacyEffortKeys(input)
	want := map[string]any{"reasoningEffort": "high", "reasoningMode": "pro"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if _, exists := input["effort"]; !exists {
		t.Fatal("input map must not be mutated")
	}
	unchanged := map[string]any{"effort": "low"}
	if got := StripLegacyEffortKeys(unchanged); !reflect.DeepEqual(got, unchanged) {
		t.Fatalf("without reasoningEffort the map must be unchanged: %v", got)
	}
}

func TestMigrateModelSettings(t *testing.T) {
	t.Run("card declares effort only drops the legacy key", func(t *testing.T) {
		settings := map[string]any{
			"extendParams": []any{"gpt5_2ReasoningEffort", "temperature"},
		}
		got := MigrateModelSettings(settings, true)
		want := map[string]any{"extendParams": []any{"temperature"}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("card without effort moves the key into reasoningEffort", func(t *testing.T) {
		settings := map[string]any{"extendParams": []any{"effort"}}
		got := MigrateModelSettings(settings, false)
		if _, hasExtend := got["extendParams"]; hasExtend {
			t.Fatalf("extendParams should be removed when empty: %v", got)
		}
		effort, ok := got["reasoningEffort"].(map[string]any)
		if !ok {
			t.Fatalf("reasoningEffort missing: %v", got)
		}
		wantLevels := []string{"low", "medium", "high", "max"}
		if !reflect.DeepEqual(effort["levels"], wantLevels) {
			t.Fatalf("levels = %v, want %v", effort["levels"], wantLevels)
		}
	})

	t.Run("controlsThinking legacy key sets the flag", func(t *testing.T) {
		settings := map[string]any{"extendParams": []any{"qwen38ReasoningEffort"}}
		got := MigrateModelSettings(settings, false)
		effort := got["reasoningEffort"].(map[string]any)
		if effort["controlsThinking"] != true {
			t.Fatalf("controlsThinking = %v, want true", effort["controlsThinking"])
		}
	})

	t.Run("nothing to change returns nil", func(t *testing.T) {
		if got := MigrateModelSettings(map[string]any{"extendParams": []any{"temperature"}}, false); got != nil {
			t.Fatalf("expected nil, got %v", got)
		}
		if got := MigrateModelSettings(map[string]any{}, false); got != nil {
			t.Fatalf("expected nil, got %v", got)
		}
	})
}

func TestSortReasoningEffortLevelsAndCreate(t *testing.T) {
	got := SortReasoningEffortLevels([]string{"high", "low", "high", "max"})
	want := []string{"low", "high", "max"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sorted = %v, want %v", got, want)
	}
	settings := CreateReasoningEffortSettings([]string{"high", "low"}, true)
	if settings["controlsThinking"] != true {
		t.Fatalf("controlsThinking = %v", settings["controlsThinking"])
	}
	if !reflect.DeepEqual(settings["levels"], []string{"low", "high"}) {
		t.Fatalf("levels = %v", settings["levels"])
	}
}

func TestResolveLegacyEffortKey(t *testing.T) {
	if got := ResolveLegacyEffortKey([]any{"effort"}, "gpt-5.2", "openai"); got != "effort" {
		t.Fatalf("own extend param should win, got %q", got)
	}
	if got := ResolveLegacyEffortKey(nil, "gpt-5.2", "openai"); got != "gpt5_2ReasoningEffort" {
		t.Fatalf("card key by provider/model = %q", got)
	}
	if got := ResolveLegacyEffortKey(nil, "unknown", "openai"); got != "" {
		t.Fatalf("unknown model = %q, want empty", got)
	}
}
