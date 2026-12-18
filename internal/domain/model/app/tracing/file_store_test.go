package tracing_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
)

func TestFileTracingStoreSaveLayoutAndJSON(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	store, err := tracing.NewFileTracingStore(base)
	if err != nil {
		t.Fatalf("NewFileTracingStore: %v", err)
	}
	createdAt := time.Date(2026, 5, 22, 11, 22, 33, 444_000_000, time.UTC)
	payload := tracing.TracingPayload{
		CreatedAt:     createdAt.UnixMilli(),
		Input:         map[string]any{"messages": []any{map[string]any{"role": "user", "content": "hi"}}},
		Output:        map[string]any{"topic": "greeting"},
		PromptHash:    "abcdef",
		PromptVersion: "v1.0",
		Scenario:      "home_brief",
		TracingID:     "00000000-0000-0000-0000-000000000001",
		Version:       tracing.PayloadVersion,
	}

	key, err := store.Save(context.Background(), payload)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if key != nil {
		t.Fatalf("Save key = %q, want nil for local-only storage", *key)
	}

	expectedDir := filepath.Join(base, ".llm-generation-tracing", "home_brief", "v1.0-abcdef")
	expectedFile := filepath.Join(expectedDir, "2026-05-22T11-22-33.444Z_00000000-000.json")
	data, err := os.ReadFile(expectedFile)
	if err != nil {
		t.Fatalf("read saved payload %s: %v", expectedFile, err)
	}
	if !bytes.Contains(data, []byte("\n  \"created_at\"")) {
		t.Fatalf("payload is not two-space-indented JSON: %s", data)
	}
	var stored templatePayload
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatalf("decode saved payload: %v", err)
	}
	if stored.PromptHash != payload.PromptHash ||
		stored.PromptVersion != payload.PromptVersion ||
		stored.Scenario != payload.Scenario ||
		stored.TracingID != payload.TracingID ||
		stored.Version != payload.Version ||
		stored.CreatedAt != payload.CreatedAt {
		t.Fatalf("stored payload = %+v, want %+v", stored, payload)
	}

	entries, err := os.ReadDir(expectedDir)
	if err != nil {
		t.Fatalf("read payload dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(expectedFile) {
		t.Fatalf("payload dir entries = %v, want only %s", entries, filepath.Base(expectedFile))
	}
}

func TestFileTracingStoreLatestSymlink(t *testing.T) {
	t.Parallel()

	store, err := tracing.NewFileTracingStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewFileTracingStore: %v", err)
	}
	firstAt := time.Date(2026, 5, 22, 11, 22, 33, 444_000_000, time.UTC)
	secondAt := time.Date(2026, 5, 22, 11, 30, 0, 0, time.UTC)

	if _, err := store.Save(context.Background(), simplePayload(firstAt, "home_brief", "aaaa-1")); err != nil {
		t.Fatalf("save first: %v", err)
	}
	if _, err := store.Save(context.Background(), simplePayload(secondAt, "topic_title", "bbbb-2")); err != nil {
		t.Fatalf("save second: %v", err)
	}

	latestPath := filepath.Join(store.Root(), "latest.json")
	info, err := os.Lstat(latestPath)
	if err != nil {
		t.Fatalf("lstat latest.json: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("latest.json mode = %v, want symlink", info.Mode())
	}
	target, err := os.Readlink(latestPath)
	if err != nil {
		t.Fatalf("readlink latest.json: %v", err)
	}
	wantTarget := filepath.Join(
		"topic_title",
		"v1.0-abcdef",
		"2026-05-22T11-30-00.000Z_bbbb-2.json",
	)
	if target != wantTarget {
		t.Fatalf("latest.json target = %q, want %q", target, wantTarget)
	}

	data, err := os.ReadFile(latestPath)
	if err != nil {
		t.Fatalf("read latest.json: %v", err)
	}
	var latest templatePayload
	if err := json.Unmarshal(data, &latest); err != nil {
		t.Fatalf("decode latest.json: %v", err)
	}
	if latest.TracingID != "bbbb-2" || latest.Scenario != "topic_title" {
		t.Fatalf("latest payload = %+v, want bbbb-2/topic_title", latest)
	}
}

func TestFileTracingStoreSanitizesSegmentsAndPreventsEscape(t *testing.T) {
	t.Parallel()

	cases := []struct {
		scenario string
		want     string
	}{
		{scenario: "home_brief", want: "home_brief"},
		{scenario: "a/b c", want: "a_b_c"},
		{scenario: "", want: "unknown"},
		{scenario: ".", want: "unknown"},
		{scenario: "..", want: "unknown"},
		{scenario: "../../etc/passwd", want: ".._.._etc_passwd"},
		{scenario: "中文 场景", want: "_"},
		{scenario: "a__b", want: "a__b"},
	}

	for _, tc := range cases {
		t.Run(tc.scenario, func(t *testing.T) {
			t.Parallel()

			base := t.TempDir()
			store, err := tracing.NewFileTracingStore(base)
			if err != nil {
				t.Fatalf("NewFileTracingStore: %v", err)
			}
			createdAt := time.Date(2026, 5, 22, 11, 22, 33, 444_000_000, time.UTC)
			payload := simplePayload(createdAt, tc.scenario, "id-1")
			if _, err := store.Save(context.Background(), payload); err != nil {
				t.Fatalf("Save: %v", err)
			}

			wantFile := filepath.Join(
				store.Root(),
				tc.want,
				"v1.0-abcdef",
				"2026-05-22T11-22-33.444Z_id-1.json",
			)
			if _, statErr := os.Stat(wantFile); statErr != nil {
				t.Fatalf("expected sanitized file %s: %v", wantFile, statErr)
			}
			assertWithinRoot(t, store.Root(), wantFile)
			if _, statErr := os.Stat(filepath.Join(base, "escape")); !os.IsNotExist(statErr) {
				t.Fatalf("unexpected escaped file outside tracing root: %v", statErr)
			}
		})
	}

	t.Run("malicious prompt version and hash", func(t *testing.T) {
		t.Parallel()

		base := t.TempDir()
		store, err := tracing.NewFileTracingStore(base)
		if err != nil {
			t.Fatalf("NewFileTracingStore: %v", err)
		}
		createdAt := time.Date(2026, 5, 22, 11, 22, 33, 444_000_000, time.UTC)
		payload := simplePayload(createdAt, "../../escape", "id/1")
		payload.PromptVersion = "../../v1"
		payload.PromptHash = "a/b"
		if _, err := store.Save(context.Background(), payload); err != nil {
			t.Fatalf("Save: %v", err)
		}

		var savedPath string
		err = filepath.WalkDir(store.Root(), func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || entry.Name() == "latest.json" || !strings.HasSuffix(entry.Name(), ".json") {
				return nil
			}
			if savedPath != "" {
				return fmt.Errorf("unexpected extra saved file %s", path)
			}
			savedPath = path
			assertWithinRoot(t, store.Root(), path)
			return nil
		})
		if err != nil {
			t.Fatalf("walk store root: %v", err)
		}
		if savedPath == "" {
			t.Fatal("expected one saved file under the store root")
		}
		rel, relErr := filepath.Rel(store.Root(), savedPath)
		if relErr != nil {
			t.Fatalf("relative path: %v", relErr)
		}
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			if part == "." || part == ".." {
				t.Fatalf("saved path %q contains a traversal segment", rel)
			}
		}
	})
}

func TestFileTracingStoreConcurrentSaves(t *testing.T) {
	t.Parallel()

	store, err := tracing.NewFileTracingStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewFileTracingStore: %v", err)
	}
	baseTime := time.Date(2026, 5, 22, 11, 0, 0, 0, time.UTC)

	const count = 24
	var wg sync.WaitGroup
	errs := make(chan error, count)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			createdAt := baseTime.Add(time.Duration(index) * time.Millisecond)
			payload := tracing.TracingPayload{
				CreatedAt:     createdAt.UnixMilli(),
				PromptHash:    "abcdef",
				PromptVersion: "v1.0",
				Scenario:      "concurrent",
				TracingID:     fmt.Sprintf("trace-%02d", index),
				Version:       tracing.PayloadVersion,
			}
			key, saveErr := store.Save(context.Background(), payload)
			if saveErr != nil {
				errs <- saveErr
				return
			}
			if key != nil {
				errs <- fmt.Errorf("unexpected non-nil key %q", *key)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Save: %v", err)
	}

	jsonFiles := 0
	tmpFiles := 0
	err = filepath.WalkDir(store.Root(), func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if strings.HasPrefix(entry.Name(), ".trace-") || strings.HasPrefix(entry.Name(), ".latest-") {
			tmpFiles++
			return nil
		}
		if entry.Name() == "latest.json" {
			return nil
		}
		if strings.HasSuffix(entry.Name(), ".json") {
			jsonFiles++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk store root: %v", err)
	}
	if jsonFiles != count {
		t.Fatalf("saved JSON files = %d, want %d", jsonFiles, count)
	}
	if tmpFiles != 0 {
		t.Fatalf("temporary files left behind: %d", tmpFiles)
	}

	latestData, err := os.ReadFile(filepath.Join(store.Root(), "latest.json"))
	if err != nil {
		t.Fatalf("read latest.json: %v", err)
	}
	var latest templatePayload
	if err := json.Unmarshal(latestData, &latest); err != nil {
		t.Fatalf("decode concurrent latest.json: %v", err)
	}
	if !strings.HasPrefix(latest.TracingID, "trace-") {
		t.Fatalf("latest.json tracing_id = %q, want a concurrent trace", latest.TracingID)
	}
}

func TestFileTracingStoreCanceledContextAndWriteFailure(t *testing.T) {
	t.Parallel()

	store, err := tracing.NewFileTracingStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewFileTracingStore: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	payload := simplePayload(time.Now(), "home_brief", "id-1")
	if _, err := store.Save(ctx, payload); !errors.Is(err, context.Canceled) {
		t.Fatalf("Save canceled error = %v, want context.Canceled", err)
	}

	baseFile := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(baseFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("write base file: %v", err)
	}
	broken, err := tracing.NewFileTracingStore(baseFile)
	if err != nil {
		t.Fatalf("NewFileTracingStore over file base: %v", err)
	}
	if _, err := broken.Save(context.Background(), payload); err == nil {
		t.Fatal("expected Save to fail when the root cannot be created")
	}
}

type templatePayload struct {
	CreatedAt     int64  `json:"created_at"`
	PromptHash    string `json:"prompt_hash"`
	PromptVersion string `json:"prompt_version"`
	Scenario      string `json:"scenario"`
	TracingID     string `json:"tracing_id"`
	Version       string `json:"version"`
}

func simplePayload(createdAt time.Time, scenario, tracingID string) tracing.TracingPayload {
	return tracing.TracingPayload{
		CreatedAt:     createdAt.UnixMilli(),
		PromptHash:    "abcdef",
		PromptVersion: "v1.0",
		Scenario:      scenario,
		TracingID:     tracingID,
		Version:       tracing.PayloadVersion,
	}
}

func assertWithinRoot(t *testing.T, root, target string) {
	t.Helper()
	rel, err := filepath.Rel(root, target)
	if err != nil {
		t.Fatalf("filepath.Rel(%s, %s): %v", root, target, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		t.Fatalf("path %s escapes root %s (rel=%s)", target, root, rel)
	}
}
