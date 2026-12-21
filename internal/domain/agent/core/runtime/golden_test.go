package runtime

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateGolden = flag.Bool("update", false, "update golden files")

type runtimeGoldenScenario struct {
	Name         string              `json:"name"`
	InitialState AgentState          `json:"initialState"`
	Steps        []runtimeGoldenStep `json:"steps"`
}

type runtimeGoldenStep struct {
	Input    StepInput                `json:"input"`
	Expected runtimeGoldenExpectation `json:"expected"`
}

type runtimeGoldenExpectation struct {
	State        json.RawMessage   `json:"state"`
	Instructions []json.RawMessage `json:"instructions"`
	Events       []json.RawMessage `json:"events"`
}

func TestGoldenRuntimeReplay(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "golden", "*.json"))
	if err != nil {
		t.Fatalf("glob golden files: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("no golden fixtures found")
	}
	for _, path := range files {
		path := path
		t.Run(strings.TrimSuffix(filepath.Base(path), ".json"), func(t *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", path, err)
			}
			var scenario runtimeGoldenScenario
			if err := json.Unmarshal(raw, &scenario); err != nil {
				t.Fatalf("unmarshal %s: %v", path, err)
			}
			state := scenario.InitialState
			for index := range scenario.Steps {
				step := &scenario.Steps[index]
				stateBefore := mustMarshalGolden(t, state)
				inputBefore := mustMarshalGolden(t, step.Input)

				nextState, instructions, events := Step(state, step.Input)
				stateJSON := mustMarshalGolden(t, nextState)
				instructionsJSON := marshalInstructions(t, instructions)
				eventsJSON := marshalEvents(t, events)

				// Pure-function checks: input is untouched and replay is byte-identical.
				if !bytes.Equal(stateBefore, mustMarshalGolden(t, state)) {
					t.Fatalf("step %d mutated input state", index)
				}
				if !bytes.Equal(inputBefore, mustMarshalGolden(t, step.Input)) {
					t.Fatalf("step %d mutated input", index)
				}
				replayState, replayInstructions, replayEvents := Step(state, step.Input)
				if !bytes.Equal(stateJSON, mustMarshalGolden(t, replayState)) ||
					!equalRawSlices(instructionsJSON, marshalInstructions(t, replayInstructions)) ||
					!equalRawSlices(eventsJSON, marshalEvents(t, replayEvents)) {
					t.Fatalf("step %d is not deterministic", index)
				}

				if *updateGolden {
					step.Expected = runtimeGoldenExpectation{
						State:        json.RawMessage(stateJSON),
						Instructions: instructionsJSON,
						Events:       eventsJSON,
					}
				} else {
					assertGoldenEqual(t, index, "state", step.Expected.State, stateJSON)
					assertEntitySliceEqual(t, index, "instruction", step.Expected.Instructions, instructionsJSON)
					assertEntitySliceEqual(t, index, "event", step.Expected.Events, eventsJSON)
				}
				state = nextState
			}
			if *updateGolden {
				encoded, err := json.MarshalIndent(scenario, "", "  ")
				if err != nil {
					t.Fatalf("marshal golden: %v", err)
				}
				encoded = append(encoded, '\n')
				if err := os.WriteFile(path, encoded, 0o644); err != nil {
					t.Fatalf("write %s: %v", path, err)
				}
			}
		})
	}
}

func marshalInstructions(t *testing.T, instructions []Instruction) []json.RawMessage {
	t.Helper()
	encoded := make([]json.RawMessage, 0, len(instructions))
	for _, instruction := range instructions {
		encoded = append(encoded, json.RawMessage(mustMarshalGolden(t, instruction)))
	}
	return encoded
}

func marshalEvents(t *testing.T, events []DomainEvent) []json.RawMessage {
	t.Helper()
	encoded := make([]json.RawMessage, 0, len(events))
	for _, event := range events {
		encoded = append(encoded, json.RawMessage(mustMarshalGolden(t, event)))
	}
	return encoded
}

func equalRawSlices(left, right []json.RawMessage) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if !bytes.Equal(compactGolden(left[index]), compactGolden(right[index])) {
			return false
		}
	}
	return true
}

func assertGoldenEqual(t *testing.T, step int, label string, expected, actual []byte) {
	t.Helper()
	if len(expected) == 0 || string(expected) == "null" {
		t.Fatalf("step %d %s has no expected value; run go test -update", step, label)
	}
	if !bytes.Equal(compactGolden(expected), compactGolden(actual)) {
		t.Fatalf("step %d %s mismatch\nexpected: %s\nactual:   %s",
			step, label, compactGolden(expected), compactGolden(actual))
	}
}

func assertEntitySliceEqual(
	t *testing.T,
	step int,
	label string,
	expected []json.RawMessage,
	actual []json.RawMessage,
) {
	t.Helper()
	if len(expected) != len(actual) {
		t.Fatalf("step %d %s count = %d, want %d\nactual: %s",
			step, label, len(actual), len(expected), joinRaw(actual))
	}
	for index := range expected {
		assertGoldenEqual(t, step, label, expected[index], actual[index])
	}
}

func compactGolden(raw []byte) []byte {
	var buffer bytes.Buffer
	if err := json.Compact(&buffer, raw); err != nil {
		return raw
	}
	return buffer.Bytes()
}

func joinRaw(values []json.RawMessage) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		parts = append(parts, string(compactGolden(value)))
	}
	return strings.Join(parts, ", ")
}

func mustMarshalGolden(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return encoded
}
