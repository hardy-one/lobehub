package wiring_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

func memoryScope(userID string) tools.Scope {
	return tools.Scope{
		UserID: userID,
		Permissions: []string{
			tools.PermissionMemoryRead,
			tools.PermissionMemoryWrite,
		},
	}
}

func hasTaxonomyOption(options []tools.MemoryTaxonomyOption, value string) bool {
	for _, option := range options {
		if option.Value == value && option.Count > 0 {
			return true
		}
	}
	return false
}

func TestMemoryPortRealPG(t *testing.T) {
	resetTables(t)
	seedUser(t, aliceID)
	seedUser(t, bobID)
	ctx := context.Background()
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	deps, err := toolswiring.NewBuiltinDependencies(
		pgtest.DB,
		toolswiring.WithClock(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("NewBuiltinDependencies: %v", err)
	}
	port := deps.Memory
	alice := memoryScope(aliceID)
	bob := memoryScope(bobID)
	if _, err := port.SearchUserMemory(ctx, memoryScope(""), tools.MemorySearchParams{}); !errors.Is(err, tools.ErrPermissionDenied) {
		t.Fatalf("SearchUserMemory(missing actor) err = %v, want ErrPermissionDenied", err)
	} else if code := tools.ErrorCategory(err).Code; code != tools.ErrorCodePermissionDenied {
		t.Fatalf("SearchUserMemory(missing actor) code = %s", code)
	}

	contextResult, err := port.AddContextMemory(ctx, alice, tools.MemoryContextInput{
		Title:          "Office location",
		Summary:        "Works in Singapore",
		Details:        "The user works from the Singapore office.",
		MemoryCategory: "professional",
		MemoryType:     "fact",
		Tags:           []string{"work", "location"},
		SourceIDs:      []string{"msg_1"},
		WithContext: tools.MemoryContextDetail{
			Title:              "Office",
			Description:        "Singapore HQ",
			Type:               "business",
			CurrentStatus:      "active",
			ScoreImpact:        0.8,
			ScoreUrgency:       0.4,
			Labels:             []string{"core"},
			AssociatedObjects:  []map[string]any{{"name": "LobeHub"}},
			AssociatedSubjects: []map[string]any{{"name": "User"}},
		},
	})
	if err != nil || contextResult.MemoryID == "" || contextResult.ChildID == "" {
		t.Fatalf("AddContextMemory = %#v, %v", contextResult, err)
	}

	activityResult, err := port.AddActivityMemory(ctx, alice, tools.MemoryActivityInput{
		Title:          "Architecture review",
		Summary:        "Reviewed the rollout plan",
		Details:        "Meeting notes for the rollout plan review.",
		MemoryCategory: "professional",
		MemoryType:     "activity",
		Tags:           []string{"work", "meeting"},
		WithActivity: tools.MemoryActivityDetail{
			Narrative:           "Discussed the Kubernetes rollout.",
			Type:                "meeting",
			Status:              "done",
			Timezone:            "Asia/Singapore",
			StartsAt:            "2026-12-20T09:00:00Z",
			EndsAt:              "2026-12-20T10:00:00Z",
			Feedback:            "positive",
			Notes:               "Follow up next week",
			Tags:                []string{"review"},
			Metadata:            map[string]any{"room": "A"},
			AssociatedLocations: []map[string]any{{"name": "HQ"}},
		},
	})
	if err != nil || activityResult.MemoryID == "" || activityResult.ChildID == "" {
		t.Fatalf("AddActivityMemory = %#v, %v", activityResult, err)
	}

	identityResult, err := port.AddIdentityMemory(ctx, alice, tools.MemoryIdentityInput{
		Title:          "Staff Engineer",
		Summary:        "Works as a staff engineer",
		Details:        "Identity entry for the user's role.",
		MemoryCategory: "professional",
		MemoryType:     "identity",
		Tags:           []string{"work", "role"},
		WithIdentity: tools.MemoryIdentityDetail{
			Description:     "Engineer focused on infrastructure",
			Role:            "Staff Engineer",
			Relationship:    "self",
			Type:            "professional",
			EpisodicDate:    "2026-01-01",
			SourceEvidence:  "profile",
			ExtractedLabels: []string{"role", "infra"},
			ScoreConfidence: 0.9,
		},
	})
	if err != nil || identityResult.MemoryID == "" || identityResult.ChildID == "" {
		t.Fatalf("AddIdentityMemory = %#v, %v", identityResult, err)
	}

	preferenceResult, err := port.AddPreferenceMemory(ctx, alice, tools.MemoryPreferenceInput{
		Title:          "Answer style",
		Summary:        "Prefers concise answers",
		Details:        "Communication preference.",
		MemoryCategory: "personal",
		MemoryType:     "communication",
		Tags:           []string{"style"},
		WithPreference: tools.MemoryPreferenceDetail{
			ConclusionDirectives: "Prefer concise answers",
			Type:                 "communication",
			ScorePriority:        0.7,
			ExtractedLabels:      []string{"style"},
			ExtractedScopes:      []string{"chat"},
			Suggestions:          []string{"Use bullets", "Be direct"},
			AppContext:           map[string]any{"surface": "chat"},
			OriginContext:        map[string]any{"source": "conversation"},
		},
	})
	if err != nil || preferenceResult.MemoryID == "" || preferenceResult.ChildID == "" {
		t.Fatalf("AddPreferenceMemory = %#v, %v", preferenceResult, err)
	}

	search, err := port.SearchUserMemory(ctx, alice, tools.MemorySearchParams{
		Queries: []string{"Singapore"},
		Layers:  []string{"context"},
		TopK:    map[string]int{"contexts": 5},
	})
	if err != nil {
		t.Fatalf("SearchUserMemory(context): %v", err)
	}
	if len(search.Contexts) != 1 || search.Contexts[0]["title"] != "Office location" {
		t.Fatalf("SearchUserMemory(context) = %#v", search)
	}
	if search.Meta == nil {
		t.Fatal("SearchUserMemory meta is nil")
	}

	identitySearch, err := port.SearchUserMemory(ctx, alice, tools.MemorySearchParams{
		Queries: []string{"Staff Engineer"},
		Layers:  []string{"identity"},
	})
	if err != nil || len(identitySearch.Identities) != 1 {
		t.Fatalf("SearchUserMemory(identity) = %#v, %v", identitySearch, err)
	}

	taxonomy, err := port.QueryTaxonomyOptions(ctx, alice, tools.MemoryTaxonomyParams{Limit: 20})
	if err != nil {
		t.Fatalf("QueryTaxonomyOptions: %v", err)
	}
	if !hasTaxonomyOption(taxonomy.Categories, "professional") ||
		!hasTaxonomyOption(taxonomy.Tags, "work") ||
		!hasTaxonomyOption(taxonomy.Labels, "core") ||
		!hasTaxonomyOption(taxonomy.Relationships, "self") ||
		!hasTaxonomyOption(taxonomy.Roles, "Staff Engineer") {
		t.Fatalf("QueryTaxonomyOptions = %#v", taxonomy)
	}

	updatedID, err := port.UpdateIdentityMemory(ctx, alice, tools.MemoryUpdateIdentityInput{
		ID:            identityResult.ChildID,
		MergeStrategy: "merge",
		Set: map[string]any{
			"title": "Principal Engineer",
			"withIdentity": map[string]any{
				"description":     "Updated engineering profile",
				"role":            "Principal Engineer",
				"relationship":    "self",
				"type":            "professional",
				"episodicDate":    "2026-02-01",
				"scoreConfidence": 0.95,
				"sourceEvidence":  "updated profile",
				"extractedLabels": []any{"role", "updated"},
			},
		},
	})
	if err != nil || updatedID != identityResult.ChildID {
		t.Fatalf("UpdateIdentityMemory = %q, %v", updatedID, err)
	}
	var title, role, confidence, evidence string
	if err := pgtest.DB.QueryRowContext(ctx, `
		SELECT m.title, i.role, COALESCE(i.metadata->>'scoreConfidence', ''), COALESCE(i.metadata->>'sourceEvidence', '')
		FROM user_memories_identities i
		INNER JOIN user_memories m ON m.id = i.user_memory_id
		WHERE i.id = $1`, identityResult.ChildID,
	).Scan(&title, &role, &confidence, &evidence); err != nil {
		t.Fatalf("query updated identity: %v", err)
	}
	if title != "Principal Engineer" || role != "Principal Engineer" ||
		confidence != "0.95" || evidence != "updated profile" {
		t.Fatalf("updated identity = title:%q role:%q confidence:%q evidence:%q",
			title, role, confidence, evidence)
	}

	// Other users cannot see or mutate the memory.
	bobSearch, err := port.SearchUserMemory(ctx, bob, tools.MemorySearchParams{
		Queries: []string{"Principal Engineer"},
	})
	if err != nil {
		t.Fatalf("SearchUserMemory(bob): %v", err)
	}
	if len(bobSearch.Contexts)+len(bobSearch.Activities)+
		len(bobSearch.Identities)+len(bobSearch.Preferences) != 0 {
		t.Fatalf("bob saw alice memories: %#v", bobSearch)
	}
	if _, err := port.UpdateIdentityMemory(ctx, bob, tools.MemoryUpdateIdentityInput{
		ID:            identityResult.ChildID,
		MergeStrategy: "merge",
		Set:           map[string]any{"title": "Hacked"},
	}); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("bob UpdateIdentityMemory err = %v, want ErrNotFound", err)
	}
	if _, err := port.RemoveIdentityMemory(ctx, bob, identityResult.ChildID, "not mine"); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("bob RemoveIdentityMemory err = %v, want ErrNotFound", err)
	}

	// Validation and error classification.
	if _, err := port.AddContextMemory(ctx, alice, tools.MemoryContextInput{}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("AddContextMemory(empty) err = %v, want ErrInvalidInput", err)
	}
	if _, err := port.AddActivityMemory(ctx, alice, tools.MemoryActivityInput{
		Title:          "Bad date",
		Summary:        "Bad date",
		Details:        "Bad date",
		MemoryCategory: "personal",
		MemoryType:     "activity",
		WithActivity:   tools.MemoryActivityDetail{StartsAt: "not-a-date"},
	}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("AddActivityMemory(bad date) err = %v, want ErrInvalidInput", err)
	}
	if _, err := port.UpdateIdentityMemory(ctx, alice, tools.MemoryUpdateIdentityInput{
		ID:            identityResult.ChildID,
		MergeStrategy: "invalid",
		Set:           map[string]any{"title": "x"},
	}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("UpdateIdentityMemory(invalid merge) err = %v, want ErrInvalidInput", err)
	}
	if _, err := port.QueryTaxonomyOptions(ctx, alice, tools.MemoryTaxonomyParams{
		Include: []string{"not-a-field"},
	}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("QueryTaxonomyOptions(bad include) err = %v, want ErrInvalidInput", err)
	}
	if _, err := port.QueryTaxonomyOptions(ctx, alice, tools.MemoryTaxonomyParams{
		Limit: 101,
	}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("QueryTaxonomyOptions(limit=101) err = %v, want ErrInvalidInput", err)
	}
	if _, err := port.SearchUserMemory(ctx, alice, tools.MemorySearchParams{
		Layers: []string{"bad-layer"},
	}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("SearchUserMemory(bad layer) err = %v, want ErrInvalidInput", err)
	}

	if _, err := port.RemoveIdentityMemory(ctx, alice, identityResult.ChildID, "obsolete"); err != nil {
		t.Fatalf("RemoveIdentityMemory: %v", err)
	}
	if _, err := port.RemoveIdentityMemory(ctx, alice, identityResult.ChildID, "again"); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("second RemoveIdentityMemory err = %v, want ErrNotFound", err)
	} else if code := tools.ErrorCategory(err).Code; code != tools.ErrorCodeNotFound {
		t.Fatalf("RemoveIdentityMemory error code = %s, want %s", code, tools.ErrorCodeNotFound)
	}
	if count := queryCount(t, `SELECT count(*) FROM user_memories_identities WHERE id = $1`, identityResult.ChildID); count != 0 {
		t.Fatalf("identity rows after remove = %d, want 0", count)
	}
}
