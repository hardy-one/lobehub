package eval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// EvalMemorySnapshot is the attempt memory evidence stored on the run topic.
type EvalMemorySnapshot struct {
	AttemptID   string               `json:"attemptId"`
	FixtureHash string               `json:"fixtureHash,omitempty"`
	Entries     []EvalMemoryEvidence `json:"entries"`
}

// EvalMemoryEvidence is one memory entry projection stored in evalResult.
type EvalMemoryEvidence struct {
	ID            string   `json:"id"`
	Layer         string   `json:"layer"`
	Source        string   `json:"source"`
	Title         string   `json:"title,omitempty"`
	Summary       string   `json:"summary,omitempty"`
	Details       string   `json:"details,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	RemovedReason string   `json:"removedReason,omitempty"`
	CapturedAt    string   `json:"capturedAt"`
}

type memoryDraft struct {
	Layer          string
	Source         string
	Title          string
	Summary        string
	Details        string
	MemoryCategory string
	MemoryType     string
	Tags           []string
	Payload        map[string]any
	RemovedReason  string
	CapturedAt     time.Time
}

func fixtureHash(fixture map[string]any) string {
	if len(fixture) == 0 {
		return ""
	}
	encoded, err := json.Marshal(fixture)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func memoryDraftID(runID, attemptID, source, layer string, index int) string {
	name := fmt.Sprintf("lobehub:eval-memory:%s:%s:%s:%s:%d", runID, attemptID, source, layer, index)
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(name)).String()
}

func fixtureMemoryDrafts(
	fixture map[string]any,
	capturedAt time.Time,
) []memoryDraft {
	if len(fixture) == 0 {
		return nil
	}
	if seededAt := stringFromMap(fixture, "seededAt", ""); seededAt != "" {
		if parsed, err := time.Parse(time.RFC3339, seededAt); err == nil {
			capturedAt = parsed.UTC()
		}
	}
	drafts := make([]memoryDraft, 0)
	collections := []struct {
		Key   string
		Layer string
	}{
		{Key: "activities", Layer: "activity"},
		{Key: "contexts", Layer: "context"},
		{Key: "identities", Layer: "identity"},
		{Key: "preferences", Layer: "preference"},
	}
	for _, collection := range collections {
		for _, item := range toMapSlice(fixture[collection.Key]) {
			drafts = append(drafts, draftFromPayload(collection.Layer, item, capturedAt))
		}
	}
	if persona := mapFromAny(fixture["persona"]); len(persona) > 0 {
		draft := draftFromPayload("persona", persona, capturedAt)
		if draft.Summary == "" {
			draft.Summary = stringFromMap(persona, "narrative", "")
		}
		if draft.Details == "" {
			draft.Details = stringFromMap(persona, "tagline", "")
		}
		drafts = append(drafts, draft)
	}
	return drafts
}

func draftFromPayload(layer string, payload map[string]any, capturedAt time.Time) memoryDraft {
	return memoryDraft{
		Layer:          layer,
		Source:         "fixture",
		Title:          stringFromMap(payload, "title", ""),
		Summary:        firstString(payload, "summary", "narrative", "description", "content"),
		Details:        firstString(payload, "details", "tagline", "text"),
		MemoryCategory: stringFromMap(payload, "memoryCategory", stringFromMap(payload, "category", "")),
		MemoryType:     stringFromMap(payload, "memoryType", stringFromMap(payload, "type", "")),
		Tags:           cleanStringSlice(payload["tags"]),
		Payload:        cloneMap(payload),
		CapturedAt:     capturedAt,
	}
}

func firstString(values map[string]any, keys ...string) string {
	for _, key := range keys {
		if text := stringFromMap(values, key, ""); text != "" {
			return text
		}
	}
	return ""
}

// ExtractAttemptMemories persists the fixture plus agent-written memories for
// one attempt and returns the snapshot stored on the run topic. It is
// idempotent: deterministic UUIDs make retries conflict-free.
func ExtractAttemptMemories(
	ctx context.Context,
	evalStore Store,
	runID, topicID, attemptID string,
	fixture map[string]any,
	agentMemories []MemoryDraft,
	now time.Time,
) (*EvalMemorySnapshot, error) {
	if evalStore == nil {
		return nil, fmt.Errorf("eval: memory store is not configured")
	}
	existingItems, _, err := evalStore.ListMemories(ctx, store.ListAgentEvalMemoriesParams{
		RunID: &runID, AttemptID: &attemptID, IncludeRemoved: true, Limit: 200,
	})
	if err != nil {
		return nil, err
	}
	existing := make(map[string]*store.AgentEvalMemoryRecord, len(existingItems))
	for _, item := range existingItems {
		existing[item.ID] = item
	}

	snapshot := &EvalMemorySnapshot{
		AttemptID:   attemptID,
		FixtureHash: fixtureHash(fixture),
		Entries:     make([]EvalMemoryEvidence, 0),
	}
	drafts := fixtureMemoryDrafts(fixture, now.UTC())
	for _, draft := range agentMemories {
		if strings.TrimSpace(draft.Layer) == "" {
			continue
		}
		payload := cloneMap(draft.Payload)
		if payload == nil {
			payload = map[string]any{}
		}
		drafts = append(drafts, memoryDraft{
			Layer:          strings.TrimSpace(draft.Layer),
			Source:         "agent",
			Title:          draft.Title,
			Summary:        draft.Summary,
			Details:        draft.Details,
			MemoryCategory: draft.MemoryCategory,
			MemoryType:     draft.MemoryType,
			Tags:           draft.Tags,
			Payload:        payload,
			RemovedReason:  draft.RemovedReason,
			CapturedAt:     now.UTC(),
		})
	}

	counters := map[string]int{}
	for _, draft := range drafts {
		key := draft.Source + ":" + draft.Layer
		index := counters[key]
		counters[key] = index + 1
		id := memoryDraftID(runID, attemptID, draft.Source, draft.Layer, index)
		record := existing[id]
		if record == nil {
			input := store.CreateAgentEvalMemoryInput{
				ID:             id,
				RunID:          runID,
				AttemptID:      attemptID,
				Layer:          draft.Layer,
				Source:         draft.Source,
				Title:          optionalString(draft.Title),
				Summary:        optionalString(draft.Summary),
				Details:        optionalString(draft.Details),
				MemoryCategory: optionalString(draft.MemoryCategory),
				MemoryType:     optionalString(draft.MemoryType),
				Tags:           draft.Tags,
				Payload:        draft.Payload,
				CapturedAt:     draft.CapturedAt,
				RemovedReason:  optionalString(draft.RemovedReason),
				Metadata: map[string]any{
					"evalAttemptId": attemptID,
					"fixtureHash":   snapshot.FixtureHash,
				},
			}
			if topicID != "" {
				input.TopicID = &topicID
			}
			if hash := snapshot.FixtureHash; hash != "" && draft.Source == "fixture" {
				input.FixtureHash = &hash
			}
			created, createErr := evalStore.CreateMemory(ctx, input)
			if createErr != nil {
				if !strings.Contains(createErr.Error(), "conflict") &&
					!strings.Contains(createErr.Error(), "already exists") {
					return nil, createErr
				}
				continue
			}
			record = created
		}
		snapshot.Entries = append(snapshot.Entries, EvalMemoryEvidence{
			ID:            record.ID,
			Layer:         record.Layer,
			Source:        record.Source,
			Title:         stringValue(record.Title),
			Summary:       stringValue(record.Summary),
			Details:       stringValue(record.Details),
			Tags:          append([]string(nil), record.Tags...),
			RemovedReason: stringValue(record.RemovedReason),
			CapturedAt:    draft.CapturedAt.UTC().Format(time.RFC3339),
		})
	}
	sortMemoryEvidence(snapshot.Entries)
	return snapshot, nil
}

func sortMemoryEvidence(entries []EvalMemoryEvidence) {
	for left := 0; left < len(entries); left++ {
		for right := left + 1; right < len(entries); right++ {
			if entries[right].Layer < entries[left].Layer {
				entries[left], entries[right] = entries[right], entries[left]
			}
		}
	}
}

func optionalString(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return &value
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
