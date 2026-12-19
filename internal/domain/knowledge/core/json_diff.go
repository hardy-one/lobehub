package core

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// JSONDelta is a jsondiffpatch delta object. It mirrors JsonPatchDelta
// (Exclude<Delta, undefined>) in
// apps/server/src/services/document/diff/json.ts. A nil delta means the two
// documents are identical (baseline undefined).
//
// Delta shape:
//   - object change: {"key": <child delta>, ...}
//   - array change:  {"_t": "a", "<newIndex>": [<inserted>],
//     "_<oldIndex>": [<old>, 0, 0], "<index>": <child delta>}
//   - value change:  [<old>, <new>], [<new>] (added), [<old>, 0, 0] (removed)
type JSONDelta = map[string]any

const (
	jsonDiffArrayMove = 3
)

type undefinedValue struct{}
type deletedValueMarker struct{}

var (
	jsUndefined  = undefinedValue{}
	deletedValue = deletedValueMarker{}
)

// CreateJSONPatch mirrors createJsonPatch: it creates a structured JSON patch
// using a jsondiffpatch instance configured with:
//
//   - arrays.detectMove = false, arrays.includeValueOnMove = false
//   - cloneDiffValues = structuredClone
//   - objectHash = item => stableStringify(createHashComparable(item))
//
// where createHashComparable recursively sorts object keys and drops `id` and
// `text` keys, so Lexical nodes are matched semantically across rekeyed ids
// and changed text.
func CreateJSONPatch(base, current map[string]any) JSONDelta {
	left := any(base)
	right := any(current)
	if base == nil {
		left = map[string]any{}
	}
	if current == nil {
		right = map[string]any{}
	}
	delta := diffJSONValue(left, right)
	if delta == nil {
		return nil
	}
	result, ok := delta.(map[string]any)
	if !ok {
		return nil
	}
	return JSONDelta(result)
}

// ApplyJSONPatch mirrors applyJsonPatch: it applies a delta to a cloned copy
// of base (structuredClone(base)) and returns the patched document.
func ApplyJSONPatch(base map[string]any, patch JSONDelta) (map[string]any, error) {
	var baseValue any
	if base == nil {
		baseValue = map[string]any{}
	} else {
		baseValue = cloneJSONValue(base)
	}
	if patch == nil {
		result, _ := baseValue.(map[string]any)
		return result, nil
	}
	result, err := patchJSONValue(baseValue, map[string]any(patch))
	if err != nil {
		return nil, err
	}
	if isDeletedOrUndefined(result) {
		return nil, fmt.Errorf("knowledge: json patch removed the document root")
	}
	object, ok := result.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("knowledge: json patch root result is %T, want object", result)
	}
	return object, nil
}

// IsOversizedJSONPatch mirrors isOversizedJsonPatch:
// JSON.stringify(patch).length > JSON.stringify(snapshot).length * threshold.
// Lengths are UTF-16 code units, matching JavaScript String#length.
func IsOversizedJSONPatch(patch JSONDelta, snapshot map[string]any, threshold float64) bool {
	patchLength := utf16Len(jsJSONStringify(map[string]any(patch)))
	snapshotLength := utf16Len(jsJSONStringify(snapshot))
	return float64(patchLength) > float64(snapshotLength)*threshold
}

// -----------------------------------------------------------------------------
// Diff
// -----------------------------------------------------------------------------

func diffJSONValue(left, right any) any {
	if isUndefined(left) && isUndefined(right) {
		return nil
	}
	if isUndefined(left) {
		return []any{cloneJSONValue(right)}
	}
	if isUndefined(right) {
		return []any{cloneJSONValue(left), 0, 0}
	}
	if strictJSONEqual(left, right) {
		return nil
	}

	leftType := jsJSONType(left)
	rightType := jsJSONType(right)
	if leftType != rightType {
		return []any{cloneJSONValue(left), cloneJSONValue(right)}
	}
	if leftType == "boolean" || leftType == "number" || leftType == "string" {
		return []any{cloneJSONValue(left), cloneJSONValue(right)}
	}
	if leftType != "object" {
		return []any{cloneJSONValue(left), cloneJSONValue(right)}
	}

	leftArray, leftIsArray := left.([]any)
	rightArray, rightIsArray := right.([]any)
	if leftIsArray != rightIsArray {
		return []any{cloneJSONValue(left), cloneJSONValue(right)}
	}
	if !leftIsArray {
		leftObject, leftOK := left.(map[string]any)
		rightObject, rightOK := right.(map[string]any)
		if !leftOK || !rightOK {
			return []any{cloneJSONValue(left), cloneJSONValue(right)}
		}
		return diffJSONObject(leftObject, rightObject)
	}
	return diffJSONArray(leftArray, rightArray)
}

func diffJSONObject(left, right map[string]any) any {
	result := map[string]any{}
	hasResult := false

	for _, name := range sortedMapKeys(left) {
		leftValue := left[name]
		rightValue, ok := right[name]
		if !ok {
			rightValue = jsUndefined
		}
		child := diffJSONValue(leftValue, rightValue)
		if child != nil {
			result[name] = child
			hasResult = true
		}
	}
	for _, name := range sortedMapKeys(right) {
		leftValue, exists := left[name]
		if !exists || isUndefined(leftValue) {
			child := diffJSONValue(jsUndefined, right[name])
			if child != nil {
				result[name] = child
				hasResult = true
			}
		}
	}
	if !hasResult {
		return nil
	}
	return result
}

type arrayHashMatcher struct {
	hash1 map[int]string
	hash2 map[int]string
}

func newArrayHashMatcher() *arrayHashMatcher {
	return &arrayHashMatcher{hash1: map[int]string{}, hash2: map[int]string{}}
}

func (m *arrayHashMatcher) match(array1, array2 []any, index1, index2 int) bool {
	value1 := array1[index1]
	value2 := array2[index2]
	if strictJSONEqual(value1, value2) {
		return true
	}
	if !isJSObject(value1) || !isJSObject(value2) {
		return false
	}
	hash1, ok := m.hash1[index1]
	if !ok {
		hash1 = stableJSONStringify(createHashComparable(value1))
		m.hash1[index1] = hash1
	}
	hash2, ok := m.hash2[index2]
	if !ok {
		hash2 = stableJSONStringify(createHashComparable(value2))
		m.hash2[index2] = hash2
	}
	return hash1 == hash2
}

func diffJSONArray(array1, array2 []any) any {
	len1, len2 := len(array1), len(array2)
	matcher := newArrayHashMatcher()
	matchedPairs := make([][2]int, 0)

	commonHead := 0
	for commonHead < len1 && commonHead < len2 &&
		matcher.match(array1, array2, commonHead, commonHead) {
		matchedPairs = append(matchedPairs, [2]int{commonHead, commonHead})
		commonHead++
	}
	commonTail := 0
	for commonTail+commonHead < len1 && commonTail+commonHead < len2 &&
		matcher.match(array1, array2, len1-1-commonTail, len2-1-commonTail) {
		index1 := len1 - 1 - commonTail
		index2 := len2 - 1 - commonTail
		matchedPairs = append(matchedPairs, [2]int{index1, index2})
		commonTail++
	}

	result := map[string]any{}

	addMatchedChildren := func() {
		for _, pair := range matchedPairs {
			child := diffJSONValue(array1[pair[0]], array2[pair[1]])
			if child != nil {
				result[strconv.Itoa(pair[1])] = child
			}
		}
	}

	if commonHead+commonTail == len1 {
		if len1 == len2 {
			// Arrays are structurally identical; only inner diffs of matched
			// items can produce a delta (matching collectChildrenDiffFilter).
			addMatchedChildren()
			if len(result) == 0 {
				return nil
			}
			result["_t"] = "a"
			return result
		}
		// Trivial insertion block.
		result["_t"] = "a"
		for index := commonHead; index < len2-commonTail; index++ {
			result[strconv.Itoa(index)] = []any{cloneJSONValue(array2[index])}
		}
		addMatchedChildren()
		return result
	}
	if commonHead+commonTail == len2 {
		// Trivial deletion block.
		result["_t"] = "a"
		for index := commonHead; index < len1-commonTail; index++ {
			result["_"+strconv.Itoa(index)] = []any{cloneJSONValue(array1[index]), 0, 0}
		}
		addMatchedChildren()
		return result
	}

	// Not trivial: find the LCS of the trimmed middle slices.
	trimmed1 := array1[commonHead : len1-commonTail]
	trimmed2 := array2[commonHead : len2-commonTail]
	seqMatcher := newArrayHashMatcher()
	seq := computeLCS(trimmed1, trimmed2, seqMatcher)

	inSeq1 := make(map[int]int, len(seq.indices1))
	for pos, value := range seq.indices1 {
		inSeq1[value] = pos
	}
	seqPos2 := make(map[int]int, len(seq.indices2))
	for pos, value := range seq.indices2 {
		seqPos2[value] = pos
	}

	result["_t"] = "a"
	for index := commonHead; index < len1-commonTail; index++ {
		if _, ok := inSeq1[index-commonHead]; !ok {
			result["_"+strconv.Itoa(index)] = []any{cloneJSONValue(array1[index]), 0, 0}
		}
	}

	for index := commonHead; index < len2-commonTail; index++ {
		if pos, ok := seqPos2[index-commonHead]; ok {
			index1 := seq.indices1[pos] + commonHead
			matchedPairs = append(matchedPairs, [2]int{index1, index})
			continue
		}
		// Added (detectMove is disabled, so a removed+added item is never
		// recorded as a move).
		result[strconv.Itoa(index)] = []any{cloneJSONValue(array2[index])}
	}
	addMatchedChildren()
	return result
}

type lcsSequence struct {
	indices1 []int
	indices2 []int
}

func computeLCS(array1, array2 []any, matcher *arrayHashMatcher) lcsSequence {
	len1, len2 := len(array1), len(array2)
	matrix := make([][]int, len1+1)
	for x := range matrix {
		matrix[x] = make([]int, len2+1)
	}
	for x := 1; x <= len1; x++ {
		for y := 1; y <= len2; y++ {
			if matcher.match(array1, array2, x-1, y-1) {
				matrix[x][y] = matrix[x-1][y-1] + 1
			} else if matrix[x-1][y] > matrix[x][y-1] {
				matrix[x][y] = matrix[x-1][y]
			} else {
				matrix[x][y] = matrix[x][y-1]
			}
		}
	}

	index1, index2 := len1, len2
	var reversed1, reversed2 []int
	for index1 != 0 && index2 != 0 {
		if matcher.match(array1, array2, index1-1, index2-1) {
			reversed1 = append(reversed1, index1-1)
			reversed2 = append(reversed2, index2-1)
			index1--
			index2--
		} else if matrix[index1][index2-1] > matrix[index1-1][index2] {
			index2--
		} else {
			index1--
		}
	}
	sequence := lcsSequence{
		indices1: make([]int, len(reversed1)),
		indices2: make([]int, len(reversed2)),
	}
	for i := range reversed1 {
		sequence.indices1[len(reversed1)-1-i] = reversed1[i]
		sequence.indices2[len(reversed2)-1-i] = reversed2[i]
	}
	return sequence
}

// -----------------------------------------------------------------------------
// Hash comparable / stable stringify (jsondiffpatch objectHash)
// -----------------------------------------------------------------------------

func createHashComparable(value any) any {
	switch typed := value.(type) {
	case []any:
		comparable := make([]any, len(typed))
		for i := range typed {
			comparable[i] = createHashComparable(typed[i])
		}
		return comparable
	case map[string]any:
		comparable := make(map[string]any, len(typed))
		for _, key := range sortedMapKeys(typed) {
			if key == "id" || key == "text" {
				continue
			}
			comparable[key] = createHashComparable(typed[key])
		}
		return comparable
	default:
		return value
	}
}

func stableJSONStringify(value any) string {
	switch typed := value.(type) {
	case []any:
		parts := make([]string, len(typed))
		for i := range typed {
			parts[i] = stableJSONStringify(typed[i])
		}
		return "[" + strings.Join(parts, ",") + "]"
	case map[string]any:
		keys := sortedMapKeys(typed)
		parts := make([]string, len(keys))
		for i, key := range keys {
			parts[i] = jsQuoteJSONString(key) + ":" + stableJSONStringify(typed[key])
		}
		return "{" + strings.Join(parts, ",") + "}"
	default:
		return jsJSONStringify(value)
	}
}

func jsJSONStringify(value any) string {
	switch typed := value.(type) {
	case undefinedValue, deletedValueMarker:
		return "null"
	case nil:
		return "null"
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case string:
		return jsQuoteJSONString(typed)
	case []any:
		parts := make([]string, len(typed))
		for i := range typed {
			if isUndefined(typed[i]) {
				parts[i] = "null"
			} else {
				parts[i] = jsJSONStringify(typed[i])
			}
		}
		return "[" + strings.Join(parts, ",") + "]"
	case map[string]any:
		keys := sortedMapKeys(typed)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			if isUndefined(typed[key]) {
				continue
			}
			parts = append(parts, jsQuoteJSONString(key)+":"+jsJSONStringify(typed[key]))
		}
		return "{" + strings.Join(parts, ",") + "}"
	default:
		if number, ok := numericJSONValue(value); ok {
			return jsNumberString(number)
		}
		return "null"
	}
}

func jsQuoteJSONString(value string) string {
	var builder strings.Builder
	builder.WriteByte('"')
	for _, r := range value {
		switch r {
		case '"':
			builder.WriteString(`\"`)
		case '\\':
			builder.WriteString(`\\`)
		case '\b':
			builder.WriteString(`\b`)
		case '\f':
			builder.WriteString(`\f`)
		case '\n':
			builder.WriteString(`\n`)
		case '\r':
			builder.WriteString(`\r`)
		case '\t':
			builder.WriteString(`\t`)
		default:
			if r < 0x20 {
				builder.WriteString(fmt.Sprintf(`\u%04x`, r))
			} else {
				builder.WriteRune(r)
			}
		}
	}
	builder.WriteByte('"')
	return builder.String()
}

// jsNumberString formats a float like JavaScript's Number#toString (the form
// JSON.stringify emits).
func jsNumberString(value float64) string {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return "null"
	}
	if value == 0 {
		return "0"
	}
	abs := math.Abs(value)
	if abs >= 1e-6 && abs < 1e21 {
		return strconv.FormatFloat(value, 'f', -1, 64)
	}
	formatted := strconv.FormatFloat(value, 'e', -1, 64)
	// Go: 1e-07 / 1e+21; JS: 1e-7 / 1e+21.
	if idx := strings.IndexByte(formatted, 'e'); idx >= 0 {
		mantissa := formatted[:idx]
		exponent := formatted[idx+1:]
		sign := ""
		if len(exponent) > 0 && (exponent[0] == '+' || exponent[0] == '-') {
			sign = exponent[:1]
			exponent = exponent[1:]
		}
		exponent = strings.TrimLeft(exponent, "0")
		if exponent == "" {
			exponent = "0"
		}
		formatted = mantissa + "e" + sign + exponent
	}
	return formatted
}

// -----------------------------------------------------------------------------
// Patch
// -----------------------------------------------------------------------------

func patchJSONValue(left, delta any) (any, error) {
	if delta == nil {
		return cloneJSONValue(left), nil
	}
	switch typed := delta.(type) {
	case []any:
		return patchJSONLeaf(typed)
	case map[string]any:
		if marker, hasMarker := typed["_t"]; hasMarker {
			markerString, ok := marker.(string)
			if !ok || markerString != "a" {
				return nil, fmt.Errorf("knowledge: invalid json patch type marker %v", marker)
			}
			return patchJSONArray(left, typed)
		}
		return patchJSONObject(left, typed)
	default:
		return nil, fmt.Errorf("knowledge: invalid json patch delta %T", delta)
	}
}

func patchJSONLeaf(delta []any) (any, error) {
	switch len(delta) {
	case 1:
		return cloneJSONValue(delta[0]), nil
	case 2:
		return cloneJSONValue(delta[1]), nil
	case 3:
		if operation, ok := numericJSONValue(delta[2]); ok && operation == 0 {
			return deletedValue, nil
		}
		return nil, fmt.Errorf("knowledge: unsupported json patch delta %v", delta)
	default:
		return nil, fmt.Errorf("knowledge: invalid json patch leaf of length %d", len(delta))
	}
}

func patchJSONObject(left any, delta map[string]any) (any, error) {
	object, ok := left.(map[string]any)
	if !ok {
		// Baseline returns non-object left unchanged (collectChildrenPatchFilter).
		return left, nil
	}
	if object == nil {
		object = map[string]any{}
	}
	for _, key := range sortedMapKeys(delta) {
		if key == "__proto__" {
			continue
		}
		leftValue, exists := object[key]
		if !exists {
			leftValue = jsUndefined
		}
		child, err := patchJSONValue(leftValue, delta[key])
		if err != nil {
			return nil, err
		}
		if isDeletedOrUndefined(child) {
			if exists {
				delete(object, key)
			}
			continue
		}
		object[key] = child
	}
	return object, nil
}

type arrayInsertion struct {
	index int
	value any
}

type arrayModification struct {
	index int
	delta any
}

func patchJSONArray(left any, delta map[string]any) (any, error) {
	array, ok := left.([]any)
	if !ok {
		return nil, fmt.Errorf("knowledge: json patch array delta applied to %T", left)
	}
	if array == nil {
		array = []any{}
	}

	var toRemove []int
	var toInsert []arrayInsertion
	var toModify []arrayModification

	for _, key := range sortedMapKeys(delta) {
		if key == "_t" {
			continue
		}
		value := delta[key]
		if strings.HasPrefix(key, "_") {
			index, err := strconv.Atoi(key[1:])
			if err != nil {
				return nil, fmt.Errorf("knowledge: invalid array patch index %q", key)
			}
			entry, ok := value.([]any)
			if !ok || len(entry) < 3 {
				return nil, fmt.Errorf(
					"knowledge: only removal or move can be applied at original array indices, invalid diff type: %v",
					value,
				)
			}
			operation, ok := numericJSONValue(entry[2])
			if !ok || (operation != 0 && operation != jsonDiffArrayMove) {
				return nil, fmt.Errorf(
					"knowledge: only removal or move can be applied at original array indices, invalid diff type: %v",
					entry[2],
				)
			}
			toRemove = append(toRemove, index)
			continue
		}
		index, err := strconv.Atoi(key)
		if err != nil {
			return nil, fmt.Errorf("knowledge: invalid array patch index %q", key)
		}
		if entry, ok := value.([]any); ok && len(entry) == 1 {
			toInsert = append(toInsert, arrayInsertion{index: index, value: cloneJSONValue(entry[0])})
			continue
		}
		toModify = append(toModify, arrayModification{index: index, delta: value})
	}

	sort.Ints(toRemove)
	for i := len(toRemove) - 1; i >= 0; i-- {
		index := toRemove[i]
		if index < 0 || index >= len(array) {
			continue
		}
		removedValue := array[index]
		array = append(array[:index], array[index+1:]...)
		entry, _ := delta["_"+strconv.Itoa(index)].([]any)
		if len(entry) >= 3 {
			if operation, ok := numericJSONValue(entry[2]); ok && operation == jsonDiffArrayMove {
				newIndexFloat, _ := numericJSONValue(entry[1])
				toInsert = append(toInsert, arrayInsertion{index: int(newIndexFloat), value: removedValue})
			}
		}
	}

	sort.SliceStable(toInsert, func(i, j int) bool {
		return toInsert[i].index < toInsert[j].index
	})
	for _, insertion := range toInsert {
		index := insertion.index
		if index < 0 {
			index = len(array) + index
			if index < 0 {
				index = 0
			}
		}
		if index > len(array) {
			index = len(array)
		}
		array = append(array, nil)
		copy(array[index+1:], array[index:])
		array[index] = insertion.value
	}

	for _, modification := range toModify {
		if modification.index < 0 || modification.index >= len(array) {
			return nil, fmt.Errorf("knowledge: array patch index %d out of range", modification.index)
		}
		child, err := patchJSONValue(array[modification.index], modification.delta)
		if err != nil {
			return nil, err
		}
		if isDeletedOrUndefined(child) {
			array[modification.index] = nil
		} else {
			array[modification.index] = child
		}
	}
	return array, nil
}

// -----------------------------------------------------------------------------
// JSON value helpers
// -----------------------------------------------------------------------------

func isUndefined(value any) bool {
	_, ok := value.(undefinedValue)
	return ok
}

func isDeletedOrUndefined(value any) bool {
	switch value.(type) {
	case deletedValueMarker, undefinedValue:
		return true
	default:
		return false
	}
}

func isJSObject(value any) bool {
	switch value.(type) {
	case nil, map[string]any, []any:
		return true
	default:
		return false
	}
}

func jsJSONType(value any) string {
	if isUndefined(value) {
		return "undefined"
	}
	if value == nil {
		return "null"
	}
	switch value.(type) {
	case bool:
		return "boolean"
	case string:
		return "string"
	case map[string]any, []any:
		return "object"
	default:
		if _, ok := numericJSONValue(value); ok {
			return "number"
		}
		return "object"
	}
}

func strictJSONEqual(left, right any) bool {
	if isUndefined(left) || isUndefined(right) {
		return isUndefined(left) && isUndefined(right)
	}
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	if leftNumber, ok := numericJSONValue(left); ok {
		rightNumber, ok := numericJSONValue(right)
		return ok && leftNumber == rightNumber
	}
	switch typed := left.(type) {
	case bool:
		other, ok := right.(bool)
		return ok && typed == other
	case string:
		other, ok := right.(string)
		return ok && typed == other
	default:
		return false
	}
}

func numericJSONValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case int:
		return float64(typed), true
	case int8:
		return float64(typed), true
	case int16:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case uint:
		return float64(typed), true
	case uint8:
		return float64(typed), true
	case uint16:
		return float64(typed), true
	case uint32:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	case float32:
		return float64(typed), true
	case float64:
		return typed, true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func cloneJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		if typed == nil {
			return map[string]any{}
		}
		cloned := make(map[string]any, len(typed))
		for key, item := range typed {
			cloned[key] = cloneJSONValue(item)
		}
		return cloned
	case []any:
		if typed == nil {
			return []any{}
		}
		cloned := make([]any, len(typed))
		for i := range typed {
			cloned[i] = cloneJSONValue(typed[i])
		}
		return cloned
	default:
		return value
	}
}

func sortedMapKeys(object map[string]any) []string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
