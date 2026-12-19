package tracing

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const defaultFileListLimit = 20

// ListOptions controls FileTracingStore.List. A nil options or non-positive
// Limit uses the baseline default of 20; an empty Scenario disables filtering.
type ListOptions struct {
	Limit    int
	Scenario string
}

// Get reads and decodes the payload at key. Relative keys resolve under the
// store root; absolute keys are accepted only when they stay inside the root.
// Missing, corrupt, non-object or escaping paths return nil, mirroring the
// baseline get() helper's null-on-error behavior while enforcing root
// containment (including through symlinks).
func (s *FileTracingStore) Get(key string) *TracingPayload {
	resolved, ok := s.resolveReadPath(key)
	if !ok {
		return nil
	}
	return readTracingPayloadFile(resolved)
}

// List returns flat summaries for readable payload files, newest filename
// first (baseline sorts by filename descending). The top-level latest.json is
// excluded, corrupt files are skipped, and at most Limit matching summaries
// are returned. A nil options or non-positive limit defaults to 20.
func (s *FileTracingStore) List(options *ListOptions) []TracingSummary {
	limit := defaultFileListLimit
	scenario := ""
	if options != nil {
		if options.Limit > 0 {
			limit = options.Limit
		}
		scenario = options.Scenario
	}

	summaries := make([]TracingSummary, 0)
	files := s.collectFiles()
	sortTracedFilesNewestFirst(files)
	for _, file := range files {
		if len(summaries) >= limit {
			break
		}
		payload := s.Get(file.fullPath)
		if payload == nil {
			continue
		}
		if scenario != "" && payload.Scenario != scenario {
			continue
		}
		summary := TracingSummary{
			CreatedAt:        payload.CreatedAt,
			PromptVersion:    payload.PromptVersion,
			Scenario:         payload.Scenario,
			Success:          payload.Error == nil,
			TracingID:        payload.TracingID,
			ValidationFailed: payload.ValidationFailed,
		}
		if payload.ModelMetadata != nil && payload.ModelMetadata.Model != nil {
			model := *payload.ModelMetadata.Model
			summary.Model = &model
		}
		summaries = append(summaries, summary)
	}
	return summaries
}

// FindByTracingID returns the newest readable payload whose tracing_id starts
// with prefix. Corrupt files are skipped; no match returns nil.
func (s *FileTracingStore) FindByTracingID(prefix string) *TracingPayload {
	files := s.collectFiles()
	sortTracedFilesNewestFirst(files)
	for _, file := range files {
		payload := s.Get(file.fullPath)
		if payload == nil {
			continue
		}
		if strings.HasPrefix(payload.TracingID, prefix) {
			return payload
		}
	}
	return nil
}

// GetLatest resolves the latest.json symlink and returns its payload. When the
// symlink is missing, escaping or unreadable, it falls back to the newest file
// by filename; if that newest file is corrupt the result is nil (the baseline
// does not scan further on fallback).
func (s *FileTracingStore) GetLatest() *TracingPayload {
	if s == nil || strings.TrimSpace(s.root) == "" {
		return nil
	}
	if payload := s.Get("latest.json"); payload != nil {
		return payload
	}
	files := s.collectFiles()
	if len(files) == 0 {
		return nil
	}
	sortTracedFilesNewestFirst(files)
	return s.Get(files[0].fullPath)
}

type tracedFile struct {
	filename string
	fullPath string
}

func (s *FileTracingStore) collectFiles() []tracedFile {
	files := make([]tracedFile, 0)
	if s == nil || strings.TrimSpace(s.root) == "" {
		return files
	}

	var walk func(dir string)
	walk = func(dir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			full := filepath.Join(dir, entry.Name())
			if entry.IsDir() {
				walk(full)
				continue
			}
			if entry.Name() != "latest.json" && strings.HasSuffix(entry.Name(), ".json") {
				files = append(files, tracedFile{filename: entry.Name(), fullPath: full})
			}
		}
	}
	walk(s.root)
	return files
}

func sortTracedFilesNewestFirst(files []tracedFile) {
	sort.SliceStable(files, func(i, j int) bool {
		if files[i].filename != files[j].filename {
			return files[i].filename > files[j].filename
		}
		return files[i].fullPath > files[j].fullPath
	})
}

// resolveReadPath resolves key inside the store root and verifies both its
// lexical and symlink-resolved target stay strictly inside the resolved root.
func (s *FileTracingStore) resolveReadPath(key string) (string, bool) {
	if s == nil || strings.TrimSpace(s.root) == "" || key == "" {
		return "", false
	}
	candidate := key
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(s.root, candidate)
	}
	candidate = filepath.Clean(candidate)
	if err := ensureWithin(s.root, candidate); err != nil {
		return "", false
	}

	realRoot, err := filepath.EvalSymlinks(s.root)
	if err != nil {
		return "", false
	}
	realTarget, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", false
	}
	if err := ensureWithin(realRoot, realTarget); err != nil {
		return "", false
	}
	info, err := os.Stat(realTarget)
	if err != nil || info.IsDir() {
		return "", false
	}
	return realTarget, true
}

func readTracingPayloadFile(path string) *TracingPayload {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return decodeTracingPayload(data)
}

// decodeTracingPayload accepts only a JSON object. Malformed JSON, JSON null,
// arrays and primitives are treated as corrupt/missing and return nil.
func decodeTracingPayload(data []byte) *TracingPayload {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil
	}
	var payload TracingPayload
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return nil
	}
	return &payload
}
