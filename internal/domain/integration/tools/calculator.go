package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
)

// CalculatorTool implements the in-process Tier 1 lobe-calculator tool using a
// safe expression evaluator (no eval, no arbitrary code execution). Baseline
// actions integrate/defintegrate/limit/solve/execute are intentionally not
// registered (see README) because they rely on nerdamer symbolic execution.
type CalculatorTool struct{}

// NewCalculatorTool builds the calculator tool.
func NewCalculatorTool() *CalculatorTool { return &CalculatorTool{} }

// Manifest returns the calculator manifest aligned with
// packages/builtin-tool-calculator for the implemented actions.
func (*CalculatorTool) Manifest() Manifest {
	noApproval := InterventionPolicy{Mode: InterventionNever}
	precisionSchema := map[string]any{
		"type":        "integer",
		"minimum":     0,
		"maximum":     20,
		"description": "Number of decimal places for the result (optional, defaults to unrounded).",
	}
	expressionProperty := map[string]any{
		"type":        "string",
		"description": "Mathematical expression to evaluate, e.g. \"2 + 3 * 4\", \"sqrt(16)\", \"sin(pi / 2)\".",
	}
	return Manifest{
		Identifier:  CalculatorIdentifier,
		Name:        "Calculator",
		Description: "Perform mathematical calculations and work with symbolic expressions.",
		Avatar:      "🧮",
		SystemRole:  "You are a precise calculator. Use the calculator tool for arithmetic and symbolic math instead of computing mentally.",
		Type:        "builtin",
		Actions: []ActionManifest{
			{
				Name:         "calculate",
				Description:  "Calculate the result of a mathematical expression.",
				Permissions:  []string{PermissionCalculatorUse},
				Intervention: noApproval,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"expression": expressionProperty,
						"precision":  precisionSchema,
					},
					"required": []string{"expression"},
				},
			},
			{
				Name:         "evaluate",
				Description:  "Evaluate a mathematical expression with variable substitution.",
				Permissions:  []string{PermissionCalculatorUse},
				Intervention: noApproval,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"expression": expressionProperty,
						"precision":  precisionSchema,
						"variables": map[string]any{
							"type":        "object",
							"description": "Key-value pairs of numeric variables to substitute, e.g. {\"x\": 5}.",
						},
					},
					"required": []string{"expression"},
				},
			},
			{
				Name:         "sort",
				Description:  "Sort multiple numbers, optionally returning only the largest or smallest value.",
				Permissions:  []string{PermissionCalculatorUse},
				Intervention: noApproval,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"numbers": map[string]any{
							"type":        "array",
							"minItems":    2,
							"items":       map[string]any{"type": []string{"string", "number"}},
							"description": "Numbers to compare, as numbers or numeric strings.",
						},
						"mode": map[string]any{
							"type":        "string",
							"enum":        []string{"largest", "smallest"},
							"description": "Return only the largest or smallest value instead of the sorted array.",
						},
						"precision": precisionSchema,
						"reverse": map[string]any{
							"type":        "boolean",
							"description": "Sort descending when true (default ascending).",
						},
					},
					"required": []string{"numbers"},
				},
			},
			{
				Name:         "base",
				Description:  "Convert a number between bases 2 and 36.",
				Permissions:  []string{PermissionCalculatorUse},
				Intervention: noApproval,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"number": map[string]any{
							"type":        []string{"string", "number"},
							"description": "The number to convert, e.g. \"1010\", 1010, \"FF\".",
						},
						"fromBase": map[string]any{
							"type":        "integer",
							"minimum":     2,
							"maximum":     36,
							"description": "Source base (2-36).",
						},
						"toBase": map[string]any{
							"type":        "integer",
							"minimum":     2,
							"maximum":     36,
							"description": "Target base (2-36).",
						},
					},
					"required": []string{"number", "fromBase", "toBase"},
				},
			},
			{
				Name:         "differentiate",
				Description:  "Differentiate a mathematical expression with respect to a variable.",
				Permissions:  []string{PermissionCalculatorUse},
				Intervention: noApproval,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"expression": map[string]any{
							"type":        "string",
							"description": "Mathematical expression to differentiate, e.g. \"x^3 + 2*x\".",
						},
						"variable": map[string]any{
							"type":        "string",
							"description": "Variable to differentiate with respect to.",
						},
					},
					"required": []string{"expression", "variable"},
				},
			},
		},
	}
}

// Execute dispatches one calculator action.
func (t *CalculatorTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	switch inv.Action {
	case "calculate":
		return t.calculate(inv.Arguments)
	case "evaluate":
		return t.evaluate(inv.Arguments)
	case "sort":
		return t.sortNumbers(inv.Arguments)
	case "base":
		return t.base(inv.Arguments)
	case "differentiate":
		return t.differentiate(inv.Arguments)
	default:
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown calculator action %q", inv.Action))
	}
}

func (t *CalculatorTool) calculate(args map[string]any) (ToolOutput, error) {
	expression := stringArg(args, "expression")
	node, err := parseExpression(expression)
	if err != nil {
		return ToolOutput{}, actionError("calculate", "expression", err.Error())
	}
	value, err := node.eval(map[string]float64{})
	if err != nil {
		return ToolOutput{}, actionError("calculate", "expression", err.Error())
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return ToolOutput{}, actionError("calculate", "expression", "result is not a finite number")
	}
	precision := optionalPrecision(args, "precision")
	formatted := formatResult(value, precision)
	output := map[string]any{
		"expression": expression,
		"result":     formatted,
	}
	if precision != nil {
		output["precision"] = *precision
	}
	return ToolOutput{Content: formatted, Output: output}, nil
}

func (t *CalculatorTool) evaluate(args map[string]any) (ToolOutput, error) {
	expression := stringArg(args, "expression")
	node, err := parseExpression(expression)
	if err != nil {
		return ToolOutput{}, actionError("evaluate", "expression", err.Error())
	}
	variables := map[string]float64{}
	rawVars := objectMapArg(args, "variables")
	resolved := map[string]any{}
	for name, raw := range rawVars {
		value, ok := asFloat(raw)
		if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
			return ToolOutput{}, actionError("evaluate", "variables."+name, "must be a finite number")
		}
		variables[name] = value
		resolved[name] = value
	}
	value, err := node.eval(variables)
	if err != nil {
		return ToolOutput{}, actionError("evaluate", "expression", err.Error())
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return ToolOutput{}, actionError("evaluate", "expression", "result is not a finite number")
	}
	precision := optionalPrecision(args, "precision")
	formatted := formatResult(value, precision)
	output := map[string]any{
		"expression": expression,
		"result":     formatted,
		"variables":  resolved,
	}
	if precision != nil {
		output["precision"] = *precision
	}
	return ToolOutput{Content: formatted, Output: output}, nil
}

func (t *CalculatorTool) sortNumbers(args map[string]any) (ToolOutput, error) {
	rawNumbers, ok := args["numbers"].([]any)
	if !ok || len(rawNumbers) < 2 {
		return ToolOutput{}, actionError("sort", "numbers", "requires at least 2 numbers")
	}
	values := make([]float64, 0, len(rawNumbers))
	originals := make([]any, 0, len(rawNumbers))
	for index, raw := range rawNumbers {
		value, ok := parseNumberish(raw)
		if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
			return ToolOutput{}, actionError("sort", fmt.Sprintf("numbers[%d]", index), "must be a finite number")
		}
		values = append(values, value)
		originals = append(originals, raw)
	}
	precision := optionalPrecision(args, "precision")
	reverse := boolArg(args, "reverse")
	sortedValues := append([]float64(nil), values...)
	sort.SliceStable(sortedValues, func(i, j int) bool {
		if reverse {
			return sortedValues[i] > sortedValues[j]
		}
		return sortedValues[i] < sortedValues[j]
	})
	sortedStrings := make([]string, len(sortedValues))
	for i, value := range sortedValues {
		sortedStrings[i] = formatResult(value, precision)
	}
	largest := formatResult(maxFloat(values), precision)
	smallest := formatResult(minFloat(values), precision)
	mode := stringArg(args, "mode")
	var result any = sortedStrings
	content := ""
	switch mode {
	case "largest":
		result = largest
		content = largest
	case "smallest":
		result = smallest
		content = smallest
	default:
		encoded, err := json.Marshal(sortedStrings)
		if err != nil {
			return ToolOutput{}, newCodedError(ErrorCodeInternal, "tool execution failed", err)
		}
		content = string(encoded)
	}
	output := map[string]any{
		"largest":         largest,
		"mode":            mode,
		"originalNumbers": originals,
		"result":          result,
		"reverse":         reverse,
		"smallest":        smallest,
		"sorted":          sortedStrings,
	}
	if precision != nil {
		output["precision"] = *precision
	}
	return ToolOutput{Content: content, Output: output}, nil
}

func (t *CalculatorTool) base(args map[string]any) (ToolOutput, error) {
	fromBase := intArg(args, "fromBase", 0)
	toBase := intArg(args, "toBase", 0)
	if fromBase < 2 || fromBase > 36 {
		return ToolOutput{}, actionError("base", "fromBase", "must be between 2 and 36")
	}
	if toBase < 2 || toBase > 36 {
		return ToolOutput{}, actionError("base", "toBase", "must be between 2 and 36")
	}
	rawNumber := args["number"]
	numberText := ""
	switch v := rawNumber.(type) {
	case string:
		numberText = v
	case json.Number:
		numberText = v.String()
	case float64:
		numberText = strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return ToolOutput{}, actionError("base", "number", "must be a string or number")
	}
	normalized := strings.ToUpper(strings.TrimSpace(numberText))
	if dot := strings.IndexByte(normalized, '.'); dot >= 0 {
		normalized = normalized[:dot]
	}
	negative := strings.HasPrefix(normalized, "-")
	if negative {
		normalized = normalized[1:]
	}
	if normalized == "" {
		return ToolOutput{}, actionError("base", "number", "is required")
	}
	for _, r := range normalized {
		if !isBaseDigit(r, fromBase) {
			return ToolOutput{}, actionError("base", "number", "contains a digit invalid for the source base")
		}
	}
	decimal := new(big.Int)
	if _, ok := decimal.SetString(normalized, fromBase); !ok {
		return ToolOutput{}, actionError("base", "number", "could not be parsed in the source base")
	}
	if negative {
		decimal.Neg(decimal)
	}
	converted := strings.ToUpper(decimal.Text(toBase))
	output := map[string]any{
		"convertedNumber": converted,
		"decimalValue":    decimal.String(),
		"originalBase":    fromBase,
		"originalNumber":  rawNumber,
		"targetBase":      toBase,
	}
	return ToolOutput{Content: converted, Output: output}, nil
}

func (t *CalculatorTool) differentiate(args map[string]any) (ToolOutput, error) {
	expression := stringArg(args, "expression")
	variable := strings.TrimSpace(stringArg(args, "variable"))
	if variable == "" || !isValidVariableName(variable) {
		return ToolOutput{}, actionError("differentiate", "variable", "must be a valid variable name")
	}
	node, err := parseExpression(expression)
	if err != nil {
		return ToolOutput{}, actionError("differentiate", "expression", err.Error())
	}
	derived, err := differentiate(node, variable)
	if err != nil {
		return ToolOutput{}, actionError("differentiate", "expression", err.Error())
	}
	result := simplify(derived).String()
	output := map[string]any{
		"expression": expression,
		"result":     result,
		"variable":   variable,
	}
	return ToolOutput{Content: result, Output: output}, nil
}

func optionalPrecision(args map[string]any, key string) *int {
	value := optionalIntArg(args, key)
	if value == nil {
		return nil
	}
	return value
}

func formatResult(value float64, precision *int) string {
	if precision != nil {
		return strconv.FormatFloat(value, 'f', *precision, 64)
	}
	if value == 0 {
		return "0"
	}
	if math.Trunc(value) == value && math.Abs(value) < 1e15 {
		return strconv.FormatFloat(value, 'f', 0, 64)
	}
	return strconv.FormatFloat(value, 'g', -1, 64)
}

func parseNumberish(raw any) (float64, bool) {
	switch v := raw.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(trimmed, 64)
		return f, err == nil
	default:
		return asFloat(raw)
	}
}

func maxFloat(values []float64) float64 {
	result := values[0]
	for _, value := range values[1:] {
		if value > result {
			result = value
		}
	}
	return result
}

func minFloat(values []float64) float64 {
	result := values[0]
	for _, value := range values[1:] {
		if value < result {
			result = value
		}
	}
	return result
}

func isBaseDigit(r rune, base int) bool {
	switch {
	case r >= '0' && r <= '9':
		return int(r-'0') < base
	case r >= 'A' && r <= 'Z':
		return int(r-'A')+10 < base
	default:
		return false
	}
}

func isValidVariableName(name string) bool {
	if name == "" || !isIdentStart(name[0]) {
		return false
	}
	for i := 1; i < len(name); i++ {
		if !isIdentPart(name[i]) {
			return false
		}
	}
	return true
}
