package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestTaskLabelStoreRegistryGroupsConflictsAndAssignment(t *testing.T) {
	resetTaskTestTables(t)
	for _, id := range []string{"owner", "member", "viewer", "other"} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 4, 4, 10, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-label-a", "owner", "Label A", "label-a", t0)
	seedWorkspace(t, "ws-label-b", "other", "Label B", "label-b", t0)
	seedMember(t, "ws-label-a", "member", "member", t0)
	seedMember(t, "ws-label-a", "viewer", "viewer", t0)

	ownerLabels := store.NewTaskLabelStore(testDB, store.TaskLabelStoreOptions{
		UserID: "owner", WorkspaceID: stringPtr("ws-label-a"), Clock: fixedClock(t0),
	})
	memberLabels := store.NewTaskLabelStore(testDB, store.TaskLabelStoreOptions{
		UserID: "member", WorkspaceID: stringPtr("ws-label-a"), Clock: fixedClock(t0),
	})
	viewerLabels := store.NewTaskLabelStore(testDB, store.TaskLabelStoreOptions{
		UserID: "viewer", WorkspaceID: stringPtr("ws-label-a"), Clock: fixedClock(t0),
	})
	otherLabels := store.NewTaskLabelStore(testDB, store.TaskLabelStoreOptions{
		UserID: "other", WorkspaceID: stringPtr("ws-label-b"), Clock: fixedClock(t0),
	})
	ownerTasks := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "owner", WorkspaceID: stringPtr("ws-label-a"), Clock: fixedClock(t0),
	})
	memberTasks := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "member", WorkspaceID: stringPtr("ws-label-a"), Clock: fixedClock(t0),
	})
	ctx := context.Background()

	group, err := ownerLabels.Create(ctx, store.CreateTaskLabelInput{
		Name: "Type", IsGroup: true, SortOrder: 1,
	})
	if err != nil || group.ID == "" || !group.IsGroup || group.WorkspaceID == nil ||
		*group.WorkspaceID != "ws-label-a" || group.UserID == nil || *group.UserID != "owner" {
		t.Fatalf("create group label = %+v err=%v", group, err)
	}
	bug, err := ownerLabels.Create(ctx, store.CreateTaskLabelInput{
		Name: " Bug ", ParentID: &group.ID, SortOrder: 2,
	})
	if err != nil || bug.Name != "Bug" || bug.ParentID == nil || *bug.ParentID != group.ID ||
		bug.IsGroup {
		t.Fatalf("create child label = %+v err=%v", bug, err)
	}
	feature, err := ownerLabels.Create(ctx, store.CreateTaskLabelInput{
		Name: "Feature", ParentID: &group.ID, SortOrder: 3,
	})
	if err != nil {
		t.Fatalf("create second child label: %v", err)
	}
	urgent, err := ownerLabels.Create(ctx, store.CreateTaskLabelInput{
		Name: "Urgent", Color: stringPtr("#EB5757"), SortOrder: 4,
	})
	if err != nil || urgent.Color == nil || *urgent.Color != "#EB5757" {
		t.Fatalf("create top-level label = %+v err=%v", urgent, err)
	}

	if _, err := ownerLabels.Create(ctx, store.CreateTaskLabelInput{Name: "bug"}); !errors.Is(err, store.ErrTaskLabelConflict) {
		t.Fatalf("duplicate label name err = %v, want ErrTaskLabelConflict", err)
	}
	if _, err := ownerLabels.Create(ctx, store.CreateTaskLabelInput{
		Name: "Nested group", IsGroup: true, ParentID: &group.ID,
	}); !errors.Is(err, store.ErrTaskLabelInvalid) {
		t.Fatalf("nested group err = %v, want ErrTaskLabelInvalid", err)
	}
	if _, err := ownerLabels.Create(ctx, store.CreateTaskLabelInput{
		Name: "Child of label", ParentID: &urgent.ID,
	}); !errors.Is(err, store.ErrTaskLabelInvalid) {
		t.Fatalf("child under non-group err = %v, want ErrTaskLabelInvalid", err)
	}
	if _, err := ownerLabels.Create(ctx, store.CreateTaskLabelInput{
		Name: "Bad color", Color: stringPtr("red"),
	}); !errors.Is(err, store.ErrTaskLabelInvalid) {
		t.Fatalf("bad color err = %v, want ErrTaskLabelInvalid", err)
	}

	task := mustCreateTask(t, ownerTasks, store.CreateTaskInput{Instruction: "labelled task"})
	labels, err := ownerLabels.Attach(ctx, task.ID, []string{bug.ID, urgent.ID})
	if err != nil || len(labels) != 2 {
		t.Fatalf("attach labels = %+v err=%v", labels, err)
	}
	labels, err = ownerLabels.Attach(ctx, task.ID, []string{feature.ID})
	if err != nil || len(labels) != 2 {
		t.Fatalf("attach replacement = %+v err=%v", labels, err)
	}
	ids := map[string]bool{}
	for _, label := range labels {
		ids[label.ID] = true
	}
	if ids[bug.ID] || !ids[feature.ID] || !ids[urgent.ID] {
		t.Fatalf("group replacement labels = %+v", labels)
	}
	if _, err := ownerLabels.Attach(ctx, task.ID, []string{group.ID}); !errors.Is(err, store.ErrTaskLabelInvalid) {
		t.Fatalf("attach group err = %v, want ErrTaskLabelInvalid", err)
	}
	if _, err := ownerLabels.Attach(ctx, task.ID, []string{bug.ID, feature.ID}); !errors.Is(err, store.ErrTaskLabelGroupConflict) {
		t.Fatalf("attach two siblings err = %v, want ErrTaskLabelGroupConflict", err)
	}
	labels, err = ownerLabels.Set(ctx, task.ID, []string{bug.ID})
	if err != nil || len(labels) != 1 || labels[0].ID != bug.ID {
		t.Fatalf("set labels = %+v err=%v", labels, err)
	}
	labels, err = ownerLabels.Detach(ctx, task.ID, []string{bug.ID})
	if err != nil || len(labels) != 0 {
		t.Fatalf("detach labels = %+v err=%v", labels, err)
	}
	if labels, err = ownerLabels.Attach(ctx, task.ID, []string{feature.ID, urgent.ID}); err != nil || len(labels) != 2 {
		t.Fatalf("reattach labels = %+v err=%v", labels, err)
	}

	// Viewer can read the registry/labels, cannot write.
	if _, err := viewerLabels.List(ctx); err != nil {
		t.Fatalf("viewer list labels: %v", err)
	}
	if _, err := viewerLabels.Attach(ctx, task.ID, []string{bug.ID}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer attach err = %v, want ErrPermissionDenied", err)
	}
	if _, err := otherLabels.List(ctx); err != nil {
		t.Fatalf("other list labels: %v", err)
	} else if other, _ := otherLabels.List(ctx); len(other) != 0 {
		t.Fatalf("cross-workspace labels leaked: %+v", other)
	}
	otherTasks := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "other", WorkspaceID: stringPtr("ws-label-b"), Clock: fixedClock(t0),
	})
	if _, err := otherLabels.Attach(ctx, task.ID, []string{bug.ID}); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("cross-workspace attach err = %v, want ErrTaskNotFound", err)
	}
	if _, err := otherLabels.Attach(ctx, mustCreateTask(t, otherTasks, store.CreateTaskInput{
		Instruction: "other task",
	}).ID, []string{bug.ID}); !errors.Is(err, store.ErrTaskLabelNotFound) {
		t.Fatalf("cross-workspace label attach err = %v, want ErrTaskLabelNotFound", err)
	}

	// Usage counts cover visible, non-archived tasks only.
	secondTask := mustCreateTask(t, ownerTasks, store.CreateTaskInput{Instruction: "second task"})
	if _, err := ownerLabels.Attach(ctx, secondTask.ID, []string{feature.ID}); err != nil {
		t.Fatalf("attach second task: %v", err)
	}
	if _, err := ownerTasks.Update(ctx, secondTask.ID, store.TaskUpdate{Status: store.SetOptional("completed")}); err != nil {
		t.Fatalf("complete second task: %v", err)
	}
	if _, err := ownerTasks.Archive(ctx, secondTask.ID); err != nil {
		t.Fatalf("archive second task: %v", err)
	}
	memberPrivate := mustCreateTask(t, memberTasks, store.CreateTaskInput{
		Instruction: "member private", Visibility: "private",
	})
	if _, err := memberLabels.Attach(ctx, memberPrivate.ID, []string{feature.ID}); err != nil {
		t.Fatalf("attach member private task: %v", err)
	}
	registry, err := ownerLabels.List(ctx)
	if err != nil {
		t.Fatalf("list registry: %v", err)
	}
	usage := map[string]int64{}
	for _, label := range registry {
		usage[label.ID] = label.UsageCount
	}
	if usage[feature.ID] != 1 || usage[urgent.ID] != 1 || usage[group.ID] != 0 {
		t.Fatalf("label usage counts = %+v, want Feature=1 Urgent=1 Group=0", usage)
	}

	// Duplicate rename and group move conflict.
	hot, err := ownerLabels.Create(ctx, store.CreateTaskLabelInput{Name: "Hot"})
	if err != nil {
		t.Fatalf("create Hot label: %v", err)
	}
	cold, err := ownerLabels.Create(ctx, store.CreateTaskLabelInput{Name: "Cold"})
	if err != nil {
		t.Fatalf("create Cold label: %v", err)
	}
	if _, err := ownerLabels.Update(ctx, cold.ID, store.TaskLabelUpdate{
		Name: store.SetOptional("hot"),
	}); !errors.Is(err, store.ErrTaskLabelConflict) {
		t.Fatalf("rename conflict err = %v, want ErrTaskLabelConflict", err)
	}
	if _, err := ownerLabels.Update(ctx, urgent.ID, store.TaskLabelUpdate{
		ParentID: store.SetOptional(&group.ID),
	}); !errors.Is(err, store.ErrTaskLabelGroupConflict) {
		t.Fatalf("group move conflict err = %v, want ErrTaskLabelGroupConflict", err)
	}
	updated, err := ownerLabels.Update(ctx, hot.ID, store.TaskLabelUpdate{
		Description: store.SetOptional(stringPtr("priority")),
		Color:       store.SetOptional(stringPtr("#F2994A")),
	})
	if err != nil || updated.Description == nil || *updated.Description != "priority" ||
		updated.Color == nil || *updated.Color != "#F2994A" {
		t.Fatalf("update label = %+v err=%v", updated, err)
	}

	// Deleting a label cascades links; deleting a group cascades children.
	if deleted, err := ownerLabels.Delete(ctx, feature.ID); err != nil || !deleted {
		t.Fatalf("delete label = %v err=%v", deleted, err)
	}
	remaining, err := ownerLabels.GetTaskLabels(ctx, task.ID)
	if err != nil || len(remaining) != 1 || remaining[0].ID != urgent.ID {
		t.Fatalf("labels after delete = %+v err=%v", remaining, err)
	}
	if deleted, err := ownerLabels.Delete(ctx, group.ID); err != nil || !deleted {
		t.Fatalf("delete group = %v err=%v", deleted, err)
	}
	if _, err := ownerLabels.FindByID(ctx, bug.ID); err != nil {
		t.Fatalf("find cascaded child: %v", err)
	} else if child, _ := ownerLabels.FindByID(ctx, bug.ID); child != nil {
		t.Fatalf("cascaded child still exists: %+v", child)
	}
}
