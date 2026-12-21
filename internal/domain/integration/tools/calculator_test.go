package tools

import (
	"testing"
)

func calculatorScope() Scope {
	return Scope{Permissions: []string{PermissionCalculatorUse}}
}

func TestCalculatorCalculateAndEvaluate(t *testing.T) {
	registry := newToolRegistry(t, NewCalculatorTool())

	cases := []struct {
		name   string
		action string
		args   map[string]any
		want   string
	}{
		{"precedence", "calculate", map[string]any{"expression": "2 + 3 * 4"}, "14"},
		{"parentheses", "calculate", map[string]any{"expression": "(2 + 3) * 4"}, "20"},
		{"unary and power", "calculate", map[string]any{"expression": "-2^2"}, "-4"},
		{"sqrt", "calculate", map[string]any{"expression": "sqrt(16)"}, "4"},
		{"trig and constant", "calculate", map[string]any{"expression": "sin(pi / 2)"}, "1"},
		{"log base", "calculate", map[string]any{"expression": "log(8, 2)"}, "3"},
		{"modulo", "calculate", map[string]any{"expression": "7 % 4"}, "3"},
		{"precision", "calculate", map[string]any{"expression": "1 / 3", "precision": 4}, "0.3333"},
		{"precision zero", "calculate", map[string]any{"expression": "2 / 3", "precision": 0}, "1"},
		{"evaluate variables", "evaluate", map[string]any{"expression": "x^2 + 2*x + 1", "variables": map[string]any{"x": 3}}, "16"},
		{"evaluate multiple variables", "evaluate", map[string]any{
			"expression": "sqrt(a^2 + b^2)", "variables": map[string]any{"a": 3, "b": 4},
		}, "5"},
		{"evaluate precision", "evaluate", map[string]any{"expression": "x / 3", "variables": map[string]any{"x": 1}, "precision": 2}, "0.33"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := executeOK(t, registry, Call{
				Identifier: CalculatorIdentifier,
				Action:     tc.action,
				Arguments:  mustArgs(t, tc.args),
				Scope:      calculatorScope(),
			})
			if result.Content != tc.want {
				t.Fatalf("content = %q, want %q", result.Content, tc.want)
			}
			output := outputMap(t, result)
			if output["result"] != tc.want {
				t.Fatalf("output.result = %#v, want %q", output["result"], tc.want)
			}
		})
	}
}

func TestCalculatorSortAndBase(t *testing.T) {
	registry := newToolRegistry(t, NewCalculatorTool())

	sorted := executeOK(t, registry, Call{
		Identifier: CalculatorIdentifier,
		Action:     "sort",
		Arguments:  mustArgs(t, map[string]any{"numbers": []any{"3.14", "2.718", "1.618"}}),
		Scope:      calculatorScope(),
	})
	if sorted.Content != `["1.618","2.718","3.14"]` {
		t.Fatalf("sorted content = %q", sorted.Content)
	}
	sortedOut := outputMap(t, sorted)
	if got := sortedOut["sorted"].([]string); len(got) != 3 || got[0] != "1.618" || got[2] != "3.14" {
		t.Fatalf("sorted output = %#v", sortedOut["sorted"])
	}
	largest := executeOK(t, registry, Call{
		Identifier: CalculatorIdentifier,
		Action:     "sort",
		Arguments:  mustArgs(t, map[string]any{"numbers": []any{3, 9, 1}, "mode": "largest", "precision": 1}),
		Scope:      calculatorScope(),
	})
	if largest.Content != "9.0" {
		t.Fatalf("largest content = %q", largest.Content)
	}
	smallest := executeOK(t, registry, Call{
		Identifier: CalculatorIdentifier,
		Action:     "sort",
		Arguments:  mustArgs(t, map[string]any{"numbers": []any{3, 9, 1}, "mode": "smallest", "reverse": true}),
		Scope:      calculatorScope(),
	})
	if smallest.Content != "1" {
		t.Fatalf("smallest content = %q", smallest.Content)
	}

	base := executeOK(t, registry, Call{
		Identifier: CalculatorIdentifier,
		Action:     "base",
		Arguments:  mustArgs(t, map[string]any{"number": "1010", "fromBase": 2, "toBase": 16}),
		Scope:      calculatorScope(),
	})
	if base.Content != "A" {
		t.Fatalf("base content = %q", base.Content)
	}
	baseOut := outputMap(t, base)
	if baseOut["decimalValue"] != "10" || baseOut["convertedNumber"] != "A" {
		t.Fatalf("base output = %#v", baseOut)
	}
	base36 := executeOK(t, registry, Call{
		Identifier: CalculatorIdentifier,
		Action:     "base",
		Arguments:  mustArgs(t, map[string]any{"number": "Z", "fromBase": 36, "toBase": 10}),
		Scope:      calculatorScope(),
	})
	if base36.Content != "35" {
		t.Fatalf("base36 content = %q", base36.Content)
	}
}

func TestCalculatorDifferentiate(t *testing.T) {
	registry := newToolRegistry(t, NewCalculatorTool())
	cases := []struct {
		expression string
		variable   string
		want       string
	}{
		{"x^3", "x", "3*x^2"},
		{"x^2 + 3*x + 2", "x", "2*x + 3"},
		{"y^2 + 2*y", "y", "2*y + 2"},
		{"sin(x)", "x", "cos(x)"},
		{"exp(2*x)", "x", "2*exp(2*x)"},
	}
	for _, tc := range cases {
		result := executeOK(t, registry, Call{
			Identifier: CalculatorIdentifier,
			Action:     "differentiate",
			Arguments:  mustArgs(t, map[string]any{"expression": tc.expression, "variable": tc.variable}),
			Scope:      calculatorScope(),
		})
		if result.Content != tc.want {
			t.Fatalf("differentiate(%q) = %q, want %q", tc.expression, result.Content, tc.want)
		}
		output := outputMap(t, result)
		if output["variable"] != tc.variable || output["result"] != tc.want {
			t.Fatalf("differentiate output = %#v", output)
		}
	}
}

func TestCalculatorRejectsUnsafeAndInvalidExpressions(t *testing.T) {
	registry := newToolRegistry(t, NewCalculatorTool())
	badExpressions := []string{
		"process.exit(1)",
		"eval(1)",
		"__import__('os')",
		"sqrt(16); 1",
		"1 / 0",
		"sqrt(-1)",
		"unknown_symbol + 1",
		"10^10000",
		"",
		"1 +",
	}
	for _, expression := range badExpressions {
		t.Run(expression, func(t *testing.T) {
			toolErr := executeErr(t, registry, Call{
				Identifier: CalculatorIdentifier,
				Action:     "calculate",
				Arguments:  mustArgs(t, map[string]any{"expression": expression}),
				Scope:      calculatorScope(),
			})
			if toolErr.Code != ErrorCodeInvalidArguments {
				t.Fatalf("error code = %q (%s)", toolErr.Code, toolErr.Message)
			}
		})
	}

	invalidArgs := []struct {
		name   string
		action string
		args   map[string]any
	}{
		{"missing expression", "calculate", map[string]any{}},
		{"precision too large", "calculate", map[string]any{"expression": "1", "precision": 21}},
		{"precision non-integer", "calculate", map[string]any{"expression": "1", "precision": 1.5}},
		{"extra property", "calculate", map[string]any{"expression": "1", "extra": true}},
		{"non-numeric variable", "evaluate", map[string]any{"expression": "x", "variables": map[string]any{"x": "nope"}}},
		{"sort too few numbers", "sort", map[string]any{"numbers": []any{1}}},
		{"sort invalid number", "sort", map[string]any{"numbers": []any{1, "abc"}}},
		{"sort invalid mode", "sort", map[string]any{"numbers": []any{1, 2}, "mode": "middle"}},
		{"base out of range", "base", map[string]any{"number": "10", "fromBase": 1, "toBase": 10}},
		{"base invalid digit", "base", map[string]any{"number": "2", "fromBase": 2, "toBase": 10}},
		{"base non-integer", "base", map[string]any{"number": "10", "fromBase": 2.5, "toBase": 10}},
		{"differentiate variable invalid", "differentiate", map[string]any{"expression": "x^2", "variable": "1x"}},
		{"differentiate unsupported", "differentiate", map[string]any{"expression": "x^x", "variable": "x"}},
	}
	for _, tc := range invalidArgs {
		t.Run(tc.name, func(t *testing.T) {
			toolErr := executeErr(t, registry, Call{
				Identifier: CalculatorIdentifier,
				Action:     tc.action,
				Arguments:  mustArgs(t, tc.args),
				Scope:      calculatorScope(),
			})
			if toolErr.Code != ErrorCodeInvalidArguments {
				t.Fatalf("error code = %q (%s)", toolErr.Code, toolErr.Message)
			}
		})
	}

	toolErr := executeErr(t, registry, Call{
		Identifier: CalculatorIdentifier,
		Action:     "calculate",
		Arguments:  mustArgs(t, map[string]any{"expression": "1"}),
		Scope:      Scope{},
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("missing permission code = %q", toolErr.Code)
	}
	toolErr = executeErr(t, registry, Call{
		Identifier: CalculatorIdentifier,
		Action:     "unknown",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope:      calculatorScope(),
	})
	if toolErr.Code != ErrorCodeUnknownAction {
		t.Fatalf("unknown action code = %q", toolErr.Code)
	}
}
