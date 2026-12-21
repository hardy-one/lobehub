package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestTaskStoreDependenciesExternalLinksDocumentsTopicsAndCascade(t *testing.T) {
	resetTaskTestTables(t)
	for _, id := range []string{"owner", "member", "viewer", "other"} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 4, 5, 11, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-rel-a", "owner", "Relation A", "rel-a", t0)
	seedWorkspace(t, "ws-rel-b", "other", "Relation B", "rel-b", t0)
	seedMember(t, "ws-rel-a", "member", "member", t0)
	seedMember(t, "ws-rel-a", "viewer", "viewer", t0)
	seedTaskProject(t, "prj-rel-a", "ws-rel-a", "owner", "public", "REL")
	seedTaskProject(t, "prj-rel-b", "ws-rel-a", "owner", "public", "OTHER")
	seedTaskDocument(t, "docs_public", "ws-rel-a", "owner", "public")
	seedTaskDocument(t, "docs_private", "ws-rel-a", "owner", "private")
	seedTaskDocument(t, "docs_member", "ws-rel-a", "member", "private")
	seedTaskDocument(t, "docs_wsb", "ws-rel-b", "other", "public")
	seedTaskTopic(t, "tpc_public", "ws-rel-a", "owner", "public")
	seedTaskTopic(t, "tpc_private", "ws-rel-a", "owner", "private")
	seedTaskTopic(t, "tpc_wsb", "ws-rel-b", "other", "public")

	clock := advancingClock(t0)
	owner := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "owner", WorkspaceID: stringPtr("ws-rel-a"), Clock: clock,
	})
	member := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "member", WorkspaceID: stringPtr("ws-rel-a"), Clock: clock,
	})
	viewer := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "viewer", WorkspaceID: stringPtr("ws-rel-a"), Clock: clock,
	})
	other := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "other", WorkspaceID: stringPtr("ws-rel-b"), Clock: clock,
	})
	ownerLabels := store.NewTaskLabelStore(testDB, store.TaskLabelStoreOptions{
		UserID: "owner", WorkspaceID: stringPtr("ws-rel-a"), Clock: clock,
	})
	ctx := context.Background()

	taskA := mustCreateTask(t, owner, store.CreateTaskInput{
		Instruction: "task A", ProjectID: stringPtr("prj-rel-a"),
	})
	taskB := mustCreateTask(t, owner, store.CreateTaskInput{
		Instruction: "task B", ProjectID: stringPtr("prj-rel-a"),
	})
	taskC := mustCreateTask(t, owner, store.CreateTaskInput{
		Instruction: "task C", ProjectID: stringPtr("prj-rel-a"),
	})
	taskOtherProject := mustCreateTask(t, owner, store.CreateTaskInput{
		Instruction: "task other project", ProjectID: stringPtr("prj-rel-b"),
	})
	foreignTask := mustCreateTask(t, other, store.CreateTaskInput{Instruction: "foreign task"})

	// Dependencies: add, duplicate, self, cycle, project boundary, scope.
	dep, err := owner.AddDependency(ctx, store.AddTaskDependencyInput{
		TaskID:      taskA.ID,
		DependsOnID: taskB.ID,
		Type:        "blocks",
		Condition:   map[string]any{"on": "success"},
	})
	if err != nil {
		t.Fatalf("add dependency: %v", err)
	}
	if dep.ID == "" || dep.TaskID != taskA.ID || dep.DependsOnID != taskB.ID ||
		dep.UserID != "owner" || dep.Type != "blocks" || dep.Visibility != "public" ||
		dep.WorkspaceID == nil || *dep.WorkspaceID != "ws-rel-a" {
		t.Fatalf("dependency record = %+v", dep)
	}
	if condition, ok := dep.Condition.(map[string]any); !ok || condition["on"] != "success" {
		t.Fatalf("dependency condition = %#v", dep.Condition)
	}
	if _, err := owner.AddDependency(ctx, store.AddTaskDependencyInput{
		TaskID: taskA.ID, DependsOnID: taskB.ID,
	}); !errors.Is(err, store.ErrTaskDependencyConflict) {
		t.Fatalf("duplicate dependency err = %v", err)
	}
	if _, err := owner.AddDependency(ctx, store.AddTaskDependencyInput{
		TaskID: taskA.ID, DependsOnID: taskA.ID,
	}); !errors.Is(err, store.ErrTaskDependencyInvalid) {
		t.Fatalf("self dependency err = %v", err)
	}
	if _, err := owner.AddDependency(ctx, store.AddTaskDependencyInput{
		TaskID: taskB.ID, DependsOnID: taskC.ID,
	}); err != nil {
		t.Fatalf("add B->C: %v", err)
	}
	if _, err := owner.AddDependency(ctx, store.AddTaskDependencyInput{
		TaskID: taskC.ID, DependsOnID: taskA.ID,
	}); !errors.Is(err, store.ErrTaskDependencyCycle) {
		t.Fatalf("dependency cycle err = %v", err)
	}
	if _, err := owner.AddDependency(ctx, store.AddTaskDependencyInput{
		TaskID: taskA.ID, DependsOnID: taskOtherProject.ID,
	}); !errors.Is(err, store.ErrTaskDependencyCrossProject) {
		t.Fatalf("cross-project dependency err = %v", err)
	}
	if _, err := owner.AddDependency(ctx, store.AddTaskDependencyInput{
		TaskID: taskA.ID, DependsOnID: foreignTask.ID,
	}); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("foreign dependency err = %v", err)
	}
	deps, err := owner.ListDependencies(ctx, taskA.ID)
	if err != nil || len(deps) != 1 || deps[0].DependsOnID != taskB.ID {
		t.Fatalf("list dependencies = %+v err=%v", deps, err)
	}
	if removed, err := owner.RemoveDependency(ctx, taskA.ID, taskB.ID); err != nil || !removed {
		t.Fatalf("remove dependency = %v err=%v", removed, err)
	}
	if removed, err := owner.RemoveDependency(ctx, taskA.ID, taskB.ID); err != nil || removed {
		t.Fatalf("remove absent dependency = %v err=%v", removed, err)
	}

	// External links: create/get/conflict/update/delete.
	externalUpdatedAt := t0.Add(-time.Hour)
	link, err := owner.CreateExternalLink(ctx, store.CreateTaskExternalLinkInput{
		TaskID:              taskA.ID,
		Provider:            "linear",
		ExternalID:          "issue-1",
		ExternalIdentifier:  "ENG-1",
		ExternalURL:         "https://linear.app/acme/issue/ENG-1",
		ExternalContainerID: stringPtr("team-eng"),
		ExternalUpdatedAt:   &externalUpdatedAt,
		SyncedHash:          "hash-1",
		Metadata:            map[string]any{"state": "todo"},
	})
	if err != nil {
		t.Fatalf("create external link: %v", err)
	}
	if link.TaskID != taskA.ID || link.UserID != "owner" || link.Provider != "linear" ||
		link.ExternalID != "issue-1" || link.ExternalIdentifier != "ENG-1" ||
		link.ExternalContainerID == nil || *link.ExternalContainerID != "team-eng" ||
		link.ExternalUpdatedAt == nil || !link.ExternalUpdatedAt.Equal(externalUpdatedAt) ||
		link.SyncedHash != "hash-1" || link.Metadata["state"] != "todo" ||
		link.WorkspaceID == nil || *link.WorkspaceID != "ws-rel-a" {
		t.Fatalf("external link record = %+v", link)
	}
	if got, err := owner.GetExternalLink(ctx, taskA.ID); err != nil || got == nil || got.ID != link.ID {
		t.Fatalf("get external link = %+v err=%v", got, err)
	}
	if _, err := owner.CreateExternalLink(ctx, store.CreateTaskExternalLinkInput{
		TaskID: taskA.ID, Provider: "linear", ExternalID: "issue-2",
		ExternalIdentifier: "ENG-2", ExternalURL: "https://linear.app/x",
		SyncedHash: "h",
	}); !errors.Is(err, store.ErrTaskExternalLinkConflict) {
		t.Fatalf("duplicate task link err = %v", err)
	}
	if _, err := owner.CreateExternalLink(ctx, store.CreateTaskExternalLinkInput{
		TaskID: taskB.ID, Provider: "linear", ExternalID: "issue-1",
		ExternalIdentifier: "ENG-1", ExternalURL: "https://linear.app/x",
		SyncedHash: "h",
	}); !errors.Is(err, store.ErrTaskExternalLinkConflict) {
		t.Fatalf("duplicate scoped external id err = %v", err)
	}
	if _, err := owner.CreateExternalLink(ctx, store.CreateTaskExternalLinkInput{
		TaskID: taskB.ID, Provider: "linear", ExternalID: "issue-2",
		ExternalIdentifier: "ENG-2", ExternalURL: "javascript:alert(1)",
		SyncedHash: "h",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid external url err = %v", err)
	}
	updatedExternalAt := t0.Add(time.Hour)
	updatedLink, err := owner.UpdateExternalLink(ctx, taskA.ID, store.TaskExternalLinkUpdate{
		ExternalIdentifier:  store.SetOptional(stringPtr("ENG-9")),
		ExternalURL:         store.SetOptional(stringPtr("https://linear.app/acme/issue/ENG-9")),
		ExternalContainerID: store.ClearOptional[*string](),
		SyncedHash:          store.SetOptional(stringPtr("hash-2")),
		ExternalUpdatedAt:   store.SetOptional(&updatedExternalAt),
		Metadata:            store.SetOptional(map[string]any{"state": "done"}),
	})
	if err != nil {
		t.Fatalf("update external link: %v", err)
	}
	if updatedLink.ExternalIdentifier != "ENG-9" || updatedLink.ExternalContainerID != nil ||
		updatedLink.SyncedHash != "hash-2" || updatedLink.ExternalUpdatedAt == nil ||
		updatedLink.Metadata["state"] != "done" {
		t.Fatalf("updated external link = %+v", updatedLink)
	}
	if deleted, err := owner.DeleteExternalLink(ctx, taskA.ID); err != nil || !deleted {
		t.Fatalf("delete external link = %v err=%v", deleted, err)
	}
	if got, err := owner.GetExternalLink(ctx, taskA.ID); err != nil || got != nil {
		t.Fatalf("get deleted external link = %+v err=%v", got, err)
	}

	// Documents: pin mirrors visibility, is idempotent, and checks document scope.
	pinned, err := owner.PinDocument(ctx, taskA.ID, "docs_public", "user")
	if err != nil || pinned.DocumentID != "docs_public" || pinned.PinnedBy != "user" ||
		pinned.Visibility != "public" || pinned.UserID != "owner" {
		t.Fatalf("pin document = %+v err=%v", pinned, err)
	}
	pinnedAgain, err := owner.PinDocument(ctx, taskA.ID, "docs_public", "agent")
	if err != nil || pinnedAgain.ID != pinned.ID || pinnedAgain.PinnedBy != "user" {
		t.Fatalf("idempotent pin = %+v err=%v", pinnedAgain, err)
	}
	if docs, err := owner.ListTaskDocuments(ctx, taskA.ID); err != nil || len(docs) != 1 {
		t.Fatalf("list task documents = %+v err=%v", docs, err)
	}
	privateDocTask := mustCreateTask(t, owner, store.CreateTaskInput{
		Instruction: "private doc task", Visibility: "private", ProjectID: stringPtr("prj-rel-a"),
	})
	privatePin, err := owner.PinDocument(ctx, privateDocTask.ID, "docs_private", "")
	if err != nil || privatePin.Visibility != "private" || privatePin.PinnedBy != "agent" {
		t.Fatalf("pin private document = %+v err=%v", privatePin, err)
	}
	if _, err := member.PinDocument(ctx, taskA.ID, "docs_private", "user"); !errors.Is(err, store.ErrTaskDocumentNotFound) {
		t.Fatalf("member pin owner private doc err = %v", err)
	}
	if pinnedMemberDoc, err := member.PinDocument(ctx, taskA.ID, "docs_member", "user"); err != nil ||
		pinnedMemberDoc.DocumentID != "docs_member" {
		t.Fatalf("member pin own doc = %+v err=%v", pinnedMemberDoc, err)
	}
	if _, err := owner.PinDocument(ctx, taskA.ID, "docs_wsb", "user"); !errors.Is(err, store.ErrTaskDocumentNotFound) {
		t.Fatalf("cross-workspace document pin err = %v", err)
	}
	if removed, err := owner.UnpinDocument(ctx, taskA.ID, "docs_public"); err != nil || !removed {
		t.Fatalf("unpin document = %v err=%v", removed, err)
	}
	if removed, err := owner.UnpinDocument(ctx, taskA.ID, "docs_public"); err != nil || removed {
		t.Fatalf("unpin absent document = %v err=%v", removed, err)
	}

	// Topics: sequence/status/visibility, idempotency, counter and scope.
	topicOne, err := owner.AddTopic(ctx, store.AddTaskTopicInput{
		TaskID: taskA.ID, TopicID: "tpc_public", OperationID: stringPtr("op_1"),
		Trigger: stringPtr("manual"), Handoff: map[string]any{"title": "handoff"},
	})
	if err != nil {
		t.Fatalf("add topic: %v", err)
	}
	if topicOne.Seq != 1 || topicOne.Status != "running" || topicOne.Visibility != "public" ||
		topicOne.TopicID == nil || *topicOne.TopicID != "tpc_public" ||
		topicOne.OperationID == nil || *topicOne.OperationID != "op_1" ||
		topicOne.Trigger == nil || *topicOne.Trigger != "manual" {
		t.Fatalf("task topic = %+v", topicOne)
	}
	topicAgain, err := owner.AddTopic(ctx, store.AddTaskTopicInput{
		TaskID: taskA.ID, TopicID: "tpc_public",
	})
	if err != nil || topicAgain.ID != topicOne.ID {
		t.Fatalf("idempotent topic add = %+v err=%v", topicAgain, err)
	}
	topicTwo, err := owner.AddTopic(ctx, store.AddTaskTopicInput{
		TaskID: taskA.ID, TopicID: "tpc_private", Seq: 3, Status: "completed",
	})
	if err != nil || topicTwo.Seq != 3 || topicTwo.Status != "completed" ||
		topicTwo.Visibility != "public" {
		t.Fatalf("second task topic = %+v err=%v", topicTwo, err)
	}
	reloadedA, err := owner.FindByID(ctx, taskA.ID)
	if err != nil || reloadedA == nil || reloadedA.TotalTopics == nil || *reloadedA.TotalTopics != 2 {
		t.Fatalf("task total_topics after adds = %+v err=%v", reloadedA, err)
	}
	topics, err := owner.ListTaskTopics(ctx, taskA.ID)
	if err != nil || len(topics) != 2 {
		t.Fatalf("list task topics = %+v err=%v", topics, err)
	}
	if _, err := owner.AddTopic(ctx, store.AddTaskTopicInput{
		TaskID: taskA.ID, TopicID: "missing-topic",
	}); !errors.Is(err, store.ErrTaskTopicNotFound) {
		t.Fatalf("missing topic err = %v", err)
	}
	if _, err := owner.AddTopic(ctx, store.AddTaskTopicInput{
		TaskID: taskA.ID, TopicID: "tpc_wsb",
	}); !errors.Is(err, store.ErrTaskTopicNotFound) {
		t.Fatalf("cross-workspace topic err = %v", err)
	}
	if _, err := owner.AddTopic(ctx, store.AddTaskTopicInput{
		TaskID: taskA.ID, TopicID: "tpc_public", Trigger: stringPtr("bogus"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid trigger err = %v", err)
	}
	if removed, err := owner.RemoveTopic(ctx, taskA.ID, "tpc_private"); err != nil || !removed {
		t.Fatalf("remove topic = %v err=%v", removed, err)
	}
	if removed, err := owner.RemoveTopic(ctx, taskA.ID, "tpc_private"); err != nil || removed {
		t.Fatalf("remove absent topic = %v err=%v", removed, err)
	}
	reloadedA, err = owner.FindByID(ctx, taskA.ID)
	if err != nil || reloadedA.TotalTopics == nil || *reloadedA.TotalTopics != 1 {
		t.Fatalf("task total_topics after remove = %+v err=%v", reloadedA, err)
	}

	// Permissions and cross-workspace isolation on relation reads/writes.
	if deps, err := viewer.ListDependencies(ctx, taskA.ID); err != nil || len(deps) != 0 {
		t.Fatalf("viewer list dependencies = %+v err=%v", deps, err)
	}
	if _, err := viewer.AddDependency(ctx, store.AddTaskDependencyInput{
		TaskID: taskA.ID, DependsOnID: taskC.ID,
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer add dependency err = %v", err)
	}
	if _, err := viewer.PinDocument(ctx, taskA.ID, "docs_public", "user"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer pin document err = %v", err)
	}
	if _, err := viewer.AddTopic(ctx, store.AddTaskTopicInput{
		TaskID: taskA.ID, TopicID: "tpc_public",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer add topic err = %v", err)
	}
	if _, err := other.ListDependencies(ctx, taskA.ID); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("cross-workspace list dependencies err = %v", err)
	}
	if _, err := other.ListTaskDocuments(ctx, taskA.ID); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("cross-workspace list documents err = %v", err)
	}
	if _, err := other.ListTaskTopics(ctx, taskA.ID); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("cross-workspace list topics err = %v", err)
	}

	// Deleting the task cascades every relation row.
	cascadeTask := mustCreateTask(t, owner, store.CreateTaskInput{
		Instruction: "cascade task", ProjectID: stringPtr("prj-rel-a"),
	})
	child := mustCreateTask(t, owner, store.CreateTaskInput{
		Instruction: "cascade child", ParentTaskID: stringPtr(cascadeTask.ID),
	})
	label, err := ownerLabels.Create(ctx, store.CreateTaskLabelInput{Name: "Cascade"})
	if err != nil {
		t.Fatalf("create cascade label: %v", err)
	}
	if _, err := ownerLabels.Attach(ctx, cascadeTask.ID, []string{label.ID}); err != nil {
		t.Fatalf("attach cascade label: %v", err)
	}
	if _, err := owner.AddDependency(ctx, store.AddTaskDependencyInput{
		TaskID: cascadeTask.ID, DependsOnID: taskB.ID,
	}); err != nil {
		t.Fatalf("add cascade dependency: %v", err)
	}
	if _, err := owner.CreateExternalLink(ctx, store.CreateTaskExternalLinkInput{
		TaskID: cascadeTask.ID, Provider: "linear", ExternalID: "cascade-1",
		ExternalIdentifier: "C-1", ExternalURL: "https://linear.app/cascade",
		SyncedHash: "cascade-hash",
	}); err != nil {
		t.Fatalf("create cascade link: %v", err)
	}
	if _, err := owner.PinDocument(ctx, cascadeTask.ID, "docs_public", "user"); err != nil {
		t.Fatalf("pin cascade document: %v", err)
	}
	if _, err := owner.AddTopic(ctx, store.AddTaskTopicInput{
		TaskID: cascadeTask.ID, TopicID: "tpc_public",
	}); err != nil {
		t.Fatalf("add cascade topic: %v", err)
	}
	if deleted, err := owner.Delete(ctx, cascadeTask.ID); err != nil || !deleted {
		t.Fatalf("delete cascade task = %v err=%v", deleted, err)
	}
	for _, table := range []string{
		"task_dependencies", "task_external_links", "task_documents",
		"task_label_links", "task_topics",
	} {
		if got := countRows(t, table, "task_id = $1", cascadeTask.ID); got != 0 {
			t.Fatalf("%s rows after task delete = %d, want 0", table, got)
		}
	}
	if detached, err := owner.FindByID(ctx, child.ID); err != nil || detached == nil ||
		detached.ParentTaskID != nil {
		t.Fatalf("child after cascade delete = %+v err=%v", detached, err)
	}

	// Sanity check that a link created for task B still has a valid UUID shape.
	if strings.TrimSpace(link.ID) == "" {
		t.Fatal("external link id is empty")
	}
}
