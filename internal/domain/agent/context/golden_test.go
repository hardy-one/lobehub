package context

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

type contextGoldenCase struct {
	Name     string          `json:"name"`
	Input    Input           `json:"input"`
	Expected json.RawMessage `json:"expected"`
}

func TestGoldenContextPipeline(t *testing.T) {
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
			var tc contextGoldenCase
			if err := json.Unmarshal(raw, &tc); err != nil {
				t.Fatalf("unmarshal %s: %v", path, err)
			}
			if tc.Input.Tokenizer == nil {
				tc.Input.Tokenizer = DefaultTokenCounter{}
			}
			inputBefore := mustMarshal(t, tc.Input)

			engine := NewDefaultEngine()
			output, err := engine.Process(tc.Input)
			if err != nil {
				t.Fatalf("Process: %v", err)
			}
			actual := mustMarshal(t, output)

			replay, err := engine.Process(tc.Input)
			if err != nil {
				t.Fatalf("replay Process: %v", err)
			}
			if !bytes.Equal(actual, mustMarshal(t, replay)) {
				t.Fatalf("non-deterministic replay:\nfirst:  %s\nsecond: %s", actual, mustMarshal(t, replay))
			}
			if after := mustMarshal(t, tc.Input); !bytes.Equal(inputBefore, after) {
				t.Fatal("Process mutated the input")
			}

			if *updateGolden {
				tc.Expected = actual
				encoded, err := json.MarshalIndent(tc, "", "  ")
				if err != nil {
					t.Fatalf("marshal golden: %v", err)
				}
				encoded = append(encoded, '\n')
				if err := os.WriteFile(path, encoded, 0o644); err != nil {
					t.Fatalf("write %s: %v", path, err)
				}
				return
			}

			if len(tc.Expected) == 0 {
				t.Fatalf("golden %s has no expected output; run go test -update", path)
			}
			if !jsonEqual(t, tc.Expected, actual) {
				t.Fatalf("golden mismatch for %s\nexpected: %s\nactual:   %s",
					path, compactJSONBytes(t, tc.Expected), compactJSONBytes(t, actual))
			}
		})
	}
}

func jsonEqual(t *testing.T, expected, actual []byte) bool {
	t.Helper()
	return bytes.Equal(compactJSONBytes(t, expected), compactJSONBytes(t, actual))
}

func compactJSONBytes(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	if err := json.Compact(&buffer, raw); err != nil {
		t.Fatalf("compact JSON: %v", err)
	}
	return buffer.Bytes()
}
