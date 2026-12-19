package tracing_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
)

func filePayload(createdAt time.Time, scenario, tracingID string) tracing.TracingPayload {
	return tracing.TracingPayload{
		CreatedAt:     createdAt.UnixMilli(),
		PromptHash:    "abcdef",
		PromptVersion: "v1.0",
		Scenario:      scenario,
		TracingID:     tracingID,
		Version:       tracing.PayloadVersion,
	}
}

func savedTraceFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, os.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || entry.Name() == "latest.json" ||
			!strings.HasSuffix(entry.Name(), ".json") {
			return nil
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		t.Fatalf("walk store root: %v", err)
	}
	return files
}

func writeTextFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestFileTracingStoreGetHelpers(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	store, err := tracing.NewFileTracingStore(base)
	if err != nil {
		t.Fatalf("NewFileTracingStore: %v", err)
	}
	createdAt := time.Date(2026, 5, 22, 11, 22, 33, 444_000_000, time.UTC)
	payload := filePayload(createdAt, "home_brief", "id-1")
	payload.Input = map[string]any{"messages": []any{map[string]any{"role": "user", "content": "hi"}}}
	payload.Output = map[string]any{"topic": "greeting"}

	if _, err := store.Save(context.Background(), payload); err != nil {
		t.Fatalf("Save: %v", err)
	}
	files := savedTraceFiles(t, store.Root())
	if len(files) != 1 {
		t.Fatalf("saved files = %v, want one", files)
	}
	fullPath := files[0]
	relPath, err := filepath.Rel(store.Root(), fullPath)
	if err != nil {
		t.Fatalf("relative path: %v", err)
	}

	for _, key := range []string{relPath, fullPath} {
		loaded := store.Get(key)
		if loaded == nil {
			t.Fatalf("Get(%q) = nil", key)
		}
		if loaded.TracingID != payload.TracingID || loaded.Scenario != payload.Scenario ||
			loaded.CreatedAt != payload.CreatedAt || loaded.PromptHash != payload.PromptHash {
			t.Fatalf("Get(%q) = %+v, want %+v", key, loaded, payload)
		}
	}

	if got := store.Get("does/not/exist.json"); got != nil {
		t.Fatalf("Get(missing) = %+v, want nil", got)
	}
	if got := store.Get(""); got != nil {
		t.Fatalf("Get(empty) = %+v, want nil", got)
	}
	if got := store.Get("home_brief"); got != nil {
		t.Fatalf("Get(directory) = %+v, want nil", got)
	}

	corruptDir := filepath.Join(store.Root(), "corrupt", "v1.0-abcdef")
	cases := map[string]string{
		"malformed.json": "{not json",
		"null.json":      "null",
		"array.json":     "[]",
		"string.json":    `"value"`,
		"empty.json":     "",
	}
	for name, content := range cases {
		writeTextFile(t, filepath.Join(corruptDir, name), content)
		if got := store.Get(filepath.Join("corrupt", "v1.0-abcdef", name)); got != nil {
			t.Fatalf("Get(corrupt %s) = %+v, want nil", name, got)
		}
	}
	writeTextFile(t, filepath.Join(corruptDir, "object.json"), "{}")
	if got := store.Get(filepath.Join("corrupt", "v1.0-abcdef", "object.json")); got == nil {
		t.Fatal("Get(valid empty object) = nil, want non-nil payload")
	}
}

func TestFileTracingStoreGetEnforcesRootContainment(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	store, err := tracing.NewFileTracingStore(base)
	if err != nil {
		t.Fatalf("NewFileTracingStore: %v", err)
	}
	if _, err := store.Save(context.Background(),
		filePayload(time.Date(2026, 5, 22, 11, 0, 0, 0, time.UTC), "home_brief", "id-1")); err != nil {
		t.Fatalf("Save: %v", err)
	}

	secretPayload := filePayload(time.Date(2026, 5, 22, 12, 0, 0, 0, time.UTC), "secret", "secret-id")
	secretBytes, err := json.Marshal(secretPayload)
	if err != nil {
		t.Fatalf("marshal secret payload: %v", err)
	}
	secretPath := filepath.Join(base, "secret.json")
	if err := os.WriteFile(secretPath, secretBytes, 0o644); err != nil {
		t.Fatalf("write secret: %v", err)
	}

	// Symlink inside the root pointing at a file outside it.
	if err := os.Symlink(secretPath, filepath.Join(store.Root(), "escape.json")); err != nil {
		t.Fatalf("symlink escape: %v", err)
	}

	for _, key := range []string{
		"../secret.json",
		"home_brief/../../secret.json",
		secretPath,
		filepath.Join(base, "sub", "..", "secret.json"),
		"escape.json",
	} {
		if got := store.Get(key); got != nil {
			t.Fatalf("Get(%q) = %+v, want nil (outside store root)", key, got)
		}
	}

	// Symlink resolving inside the root remains readable.
	files := savedTraceFiles(t, store.Root())
	if len(files) != 1 {
		t.Fatalf("saved files = %v, want one", files)
	}
	insideLink := filepath.Join(store.Root(), "inside-link.json")
	if err := os.Symlink(files[0], insideLink); err != nil {
		t.Fatalf("symlink inside: %v", err)
	}
	if got := store.Get("inside-link.json"); got == nil || got.TracingID != "id-1" {
		t.Fatalf("Get(inside symlink) = %+v, want payload id-1", got)
	}
}

func TestFileTracingStoreListHelpers(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	store, err := tracing.NewFileTracingStore(base)
	if err != nil {
		t.Fatalf("NewFileTracingStore: %v", err)
	}

	first := filePayload(time.Date(2026, 5, 22, 11, 0, 0, 0, time.UTC), "home_brief", "aaaa")
	if _, err := store.Save(context.Background(), first); err != nil {
		t.Fatalf("Save first: %v", err)
	}
	second := filePayload(time.Date(2026, 5, 22, 12, 0, 0, 0, time.UTC), "memory_extract", "bbbb")
	second.Error = &tracing.ErrorPayload{Code: strPtr("validation_failed")}
	second.ValidationFailed = boolPtr(true)
	model := "gpt-4o"
	second.ModelMetadata = &tracing.ModelMetadata{Model: &model}
	if _, err := store.Save(context.Background(), second); err != nil {
		t.Fatalf("Save second: %v", err)
	}
	third := filePayload(time.Date(2026, 5, 22, 13, 0, 0, 0, time.UTC), "home_brief", "cccc")
	if _, err := store.Save(context.Background(), third); err != nil {
		t.Fatalf("Save third: %v", err)
	}

	// Newest corrupt file must be skipped by list/find/latest-fallback.
	writeTextFile(t,
		filepath.Join(store.Root(), "home_brief", "v1.0-abcdef", "2026-05-22T14-00-00.000Z_corrupt.json"),
		"{broken")

	all := store.List(nil)
	if all == nil {
		t.Fatal("List(nil) = nil slice, want non-nil")
	}
	gotIDs := make([]string, 0, len(all))
	for _, summary := range all {
		gotIDs = append(gotIDs, summary.TracingID)
	}
	if strings.Join(gotIDs, ",") != "cccc,bbbb,aaaa" {
		t.Fatalf("List order = %v, want [cccc bbbb aaaa]", gotIDs)
	}
	if all[0].Scenario != "home_brief" || !all[0].Success || all[0].Model != nil ||
		all[0].ValidationFailed != nil || all[0].CreatedAt != third.CreatedAt ||
		all[0].PromptVersion != "v1.0" {
		t.Fatalf("first summary = %+v", all[0])
	}
	if all[1].Scenario != "memory_extract" || all[1].Success || all[1].Model == nil ||
		*all[1].Model != "gpt-4o" || all[1].ValidationFailed == nil || !*all[1].ValidationFailed {
		t.Fatalf("second summary = %+v", all[1])
	}

	limited := store.List(&tracing.ListOptions{Limit: 2})
	if len(limited) != 2 || limited[0].TracingID != "cccc" || limited[1].TracingID != "bbbb" {
		t.Fatalf("List(limit=2) = %+v", limited)
	}
	scoped := store.List(&tracing.ListOptions{Scenario: "home_brief"})
	if len(scoped) != 2 || scoped[0].TracingID != "cccc" || scoped[1].TracingID != "aaaa" {
		t.Fatalf("List(scenario=home_brief) = %+v", scoped)
	}
	scopedLimited := store.List(&tracing.ListOptions{Limit: 1, Scenario: "home_brief"})
	if len(scopedLimited) != 1 || scopedLimited[0].TracingID != "cccc" {
		t.Fatalf("List(limit=1, scenario=home_brief) = %+v", scopedLimited)
	}
	if none := store.List(&tracing.ListOptions{Scenario: "nope"}); none == nil || len(none) != 0 {
		t.Fatalf("List(no scenario match) = %#v, want non-nil empty", none)
	}

	missing, err := tracing.NewFileTracingStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewFileTracingStore: %v", err)
	}
	if none := missing.List(nil); none == nil || len(none) != 0 {
		t.Fatalf("List(missing root) = %#v, want non-nil empty", none)
	}

	// Symlink escaping the root is skipped by list.
	secretPath := filepath.Join(base, "secret.json")
	writeTextFile(t, secretPath, `{"tracing_id":"secret","scenario":"home_brief"}`)
	if err := os.Symlink(secretPath, filepath.Join(store.Root(), "escape.json")); err != nil {
		t.Fatalf("symlink escape: %v", err)
	}
	for _, summary := range store.List(nil) {
		if summary.TracingID == "secret" {
			t.Fatal("List included a payload outside the store root")
		}
	}
}

func TestFileTracingStoreFindByTracingID(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	store, err := tracing.NewFileTracingStore(base)
	if err != nil {
		t.Fatalf("NewFileTracingStore: %v", err)
	}
	if _, err := store.Save(context.Background(),
		filePayload(time.Date(2026, 5, 22, 11, 0, 0, 0, time.UTC), "home_brief", "prefix-1111")); err != nil {
		t.Fatalf("Save first: %v", err)
	}
	if _, err := store.Save(context.Background(),
		filePayload(time.Date(2026, 5, 22, 12, 0, 0, 0, time.UTC), "home_brief", "prefix-2222")); err != nil {
		t.Fatalf("Save second: %v", err)
	}
	writeTextFile(t,
		filepath.Join(store.Root(), "home_brief", "v1.0-abcdef", "2026-05-22T13-00-00.000Z_corrupt.json"),
		"{broken")

	if got := store.FindByTracingID("prefix-"); got == nil || got.TracingID != "prefix-2222" {
		t.Fatalf("FindByTracingID(prefix-) = %+v, want newest prefix-2222", got)
	}
	if got := store.FindByTracingID("prefix-1111"); got == nil || got.TracingID != "prefix-1111" {
		t.Fatalf("FindByTracingID(prefix-1111) = %+v", got)
	}
	if got := store.FindByTracingID(""); got == nil || got.TracingID != "prefix-2222" {
		t.Fatalf("FindByTracingID(empty) = %+v, want newest valid", got)
	}
	if got := store.FindByTracingID("zzz"); got != nil {
		t.Fatalf("FindByTracingID(no match) = %+v, want nil", got)
	}

	empty, err := tracing.NewFileTracingStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewFileTracingStore: %v", err)
	}
	if got := empty.FindByTracingID("prefix-"); got != nil {
		t.Fatalf("FindByTracingID(empty root) = %+v, want nil", got)
	}
}

func TestFileTracingStoreGetLatest(t *testing.T) {
	t.Parallel()

	t.Run("follows latest symlink", func(t *testing.T) {
		t.Parallel()
		store, err := tracing.NewFileTracingStore(t.TempDir())
		if err != nil {
			t.Fatalf("NewFileTracingStore: %v", err)
		}
		if got := store.GetLatest(); got != nil {
			t.Fatalf("GetLatest(empty root) = %+v, want nil", got)
		}
		if _, err := store.Save(context.Background(),
			filePayload(time.Date(2026, 5, 22, 11, 0, 0, 0, time.UTC), "home_brief", "old")); err != nil {
			t.Fatalf("Save old: %v", err)
		}
		if _, err := store.Save(context.Background(),
			filePayload(time.Date(2026, 5, 22, 12, 0, 0, 0, time.UTC), "topic_title", "new")); err != nil {
			t.Fatalf("Save new: %v", err)
		}
		got := store.GetLatest()
		if got == nil || got.TracingID != "new" || got.Scenario != "topic_title" {
			t.Fatalf("GetLatest = %+v, want new", got)
		}
	})

	t.Run("missing latest falls back to newest file", func(t *testing.T) {
		t.Parallel()
		store, err := tracing.NewFileTracingStore(t.TempDir())
		if err != nil {
			t.Fatalf("NewFileTracingStore: %v", err)
		}
		if _, err := store.Save(context.Background(),
			filePayload(time.Date(2026, 5, 22, 11, 0, 0, 0, time.UTC), "home_brief", "old")); err != nil {
			t.Fatalf("Save old: %v", err)
		}
		if _, err := store.Save(context.Background(),
			filePayload(time.Date(2026, 5, 22, 12, 0, 0, 0, time.UTC), "home_brief", "new")); err != nil {
			t.Fatalf("Save new: %v", err)
		}
		if err := os.Remove(filepath.Join(store.Root(), "latest.json")); err != nil {
			t.Fatalf("remove latest symlink: %v", err)
		}
		got := store.GetLatest()
		if got == nil || got.TracingID != "new" {
			t.Fatalf("GetLatest(no symlink) = %+v, want new", got)
		}
	})

	t.Run("corrupt latest falls back to newest valid file", func(t *testing.T) {
		t.Parallel()
		store, err := tracing.NewFileTracingStore(t.TempDir())
		if err != nil {
			t.Fatalf("NewFileTracingStore: %v", err)
		}
		if _, err := store.Save(context.Background(),
			filePayload(time.Date(2026, 5, 22, 11, 0, 0, 0, time.UTC), "home_brief", "valid")); err != nil {
			t.Fatalf("Save valid: %v", err)
		}
		corrupt := filepath.Join(store.Root(), "home_brief", "v1.0-abcdef", "2026-05-22T09-00-00.000Z_corrupt.json")
		writeTextFile(t, corrupt, "{broken")
		latestPath := filepath.Join(store.Root(), "latest.json")
		_ = os.Remove(latestPath)
		if err := os.Symlink(corrupt, latestPath); err != nil {
			t.Fatalf("symlink corrupt latest: %v", err)
		}
		got := store.GetLatest()
		if got == nil || got.TracingID != "valid" {
			t.Fatalf("GetLatest(corrupt latest) = %+v, want valid fallback", got)
		}
	})

	t.Run("fallback stops at corrupt newest file", func(t *testing.T) {
		t.Parallel()
		store, err := tracing.NewFileTracingStore(t.TempDir())
		if err != nil {
			t.Fatalf("NewFileTracingStore: %v", err)
		}
		if _, err := store.Save(context.Background(),
			filePayload(time.Date(2026, 5, 22, 11, 0, 0, 0, time.UTC), "home_brief", "valid")); err != nil {
			t.Fatalf("Save valid: %v", err)
		}
		corrupt := filepath.Join(store.Root(), "home_brief", "v1.0-abcdef", "2026-05-22T12-00-00.000Z_corrupt.json")
		writeTextFile(t, corrupt, "{broken")
		latestPath := filepath.Join(store.Root(), "latest.json")
		_ = os.Remove(latestPath)
		if got := store.GetLatest(); got != nil {
			t.Fatalf("GetLatest(newest corrupt fallback) = %+v, want nil", got)
		}
	})

	t.Run("escaping latest symlink falls back to root file", func(t *testing.T) {
		t.Parallel()
		base := t.TempDir()
		store, err := tracing.NewFileTracingStore(base)
		if err != nil {
			t.Fatalf("NewFileTracingStore: %v", err)
		}
		if _, err := store.Save(context.Background(),
			filePayload(time.Date(2026, 5, 22, 11, 0, 0, 0, time.UTC), "home_brief", "inside")); err != nil {
			t.Fatalf("Save inside: %v", err)
		}
		secret := filepath.Join(base, "secret.json")
		secretBytes, err := json.Marshal(
			filePayload(time.Date(2026, 5, 22, 12, 0, 0, 0, time.UTC), "secret", "outside"),
		)
		if err != nil {
			t.Fatalf("marshal secret: %v", err)
		}
		if err := os.WriteFile(secret, secretBytes, 0o644); err != nil {
			t.Fatalf("write secret: %v", err)
		}
		latestPath := filepath.Join(store.Root(), "latest.json")
		_ = os.Remove(latestPath)
		if err := os.Symlink(secret, latestPath); err != nil {
			t.Fatalf("symlink escaping latest: %v", err)
		}
		got := store.GetLatest()
		if got == nil || got.TracingID != "inside" {
			t.Fatalf("GetLatest(escaping latest) = %+v, want inside fallback", got)
		}
	})
}
