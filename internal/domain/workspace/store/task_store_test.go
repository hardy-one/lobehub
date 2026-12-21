package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestTaskStoreCRUDListFiltersArchiveAndScope(t *testing.T) {
	resetTaskTestTables(t)
	for _, id := range []string{"owner", "member", "viewer", "outsider", "owner2"} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 4, 2, 8, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-task-a", "owner", "Task Workspace A", "task-ws-a", t0)
	seedWorkspace(t, "ws-task-b", "owner2", "Task Workspace B", "task-ws-b", t0)
	seedMember(t, "ws-task-a", "member", "member", t0)
	seedMember(t, "ws-task-a", "viewer", "viewer", t0)
	seedTaskProject(t, "prj-task-a", "ws-task-a", "owner", "public", "LOBE")

	clock := advancingClock(t0)
	owner := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID:      "owner",
		WorkspaceID: stringPtr("ws-task-a"),
		Clock:       clock,
	})
	member := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID:      "member",
		WorkspaceID: stringPtr("ws-task-a"),
		Clock:       clock,
	})
	viewer := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID:      "viewer",
		WorkspaceID: stringPtr("ws-task-a"),
		Clock:       clock,
	})
	outsider := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID:      "owner2",
		WorkspaceID: stringPtr("ws-task-b"),
		Clock:       clock,
	})
	ctx := context.Background()

	description := "first task description"
	created := mustCreateTask(t, owner, store.CreateTaskInput{
		Name:        stringPtr("Alpha"),
		Description: &description,
		Instruction: "ship alpha",
		Priority:    int32Ptr(3),
		ProjectID:   stringPtr("prj-task-a"),
	})
	if !strings.HasPrefix(created.ID, "task_") || created.Identifier != "LOBE-1" || created.Seq != 1 {
		t.Fatalf("created task identity = %+v", created)
	}
	if created.CreatedByUserID != "owner" || created.WorkspaceID == nil ||
		*created.WorkspaceID != "ws-task-a" || created.Status != "backlog" ||
		created.Visibility != "public" || created.Priority == nil || *created.Priority != 3 ||
		created.SortOrder == nil || *created.SortOrder != 0 || created.TotalTopics == nil ||
		*created.TotalTopics != 0 || created.ScheduleTimezone == nil ||
		*created.ScheduleTimezone != "UTC" || created.ArchivedAt != nil ||
		created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() || created.AccessedAt.IsZero() {
		t.Fatalf("created task fields = %+v", created)
	}
	if created.Description == nil || *created.Description != description ||
		created.Name == nil || *created.Name != "Alpha" || created.Context == nil ||
		created.Config == nil {
		t.Fatalf("created task nullable/json fields = %+v", created)
	}

	// Identifier/seq allocation is workspace-wide, regardless of visibility.
	beta := mustCreateTask(t, owner, store.CreateTaskInput{
		Name:        stringPtr("Beta"),
		Instruction: "ship beta",
		Priority:    int32Ptr(1),
	})
	if beta.Identifier != "T-2" || beta.Seq != 2 {
		t.Fatalf("beta identity = %+v", beta)
	}
	privateTask := mustCreateTask(t, member, store.CreateTaskInput{
		Name:        stringPtr("Secret"),
		Instruction: "private work",
		Visibility:  "private",
	})
	if privateTask.Identifier != "T-3" || privateTask.Seq != 3 {
		t.Fatalf("private task identity = %+v", privateTask)
	}
	if ownerPrivate, err := owner.FindByID(ctx, privateTask.ID); err != nil || ownerPrivate != nil {
		t.Fatalf("owner saw member private task = %+v err=%v", ownerPrivate, err)
	}
	if memberPrivate, err := member.FindByID(ctx, privateTask.ID); err != nil ||
		memberPrivate == nil || memberPrivate.ID != privateTask.ID {
		t.Fatalf("member private task = %+v err=%v", memberPrivate, err)
	}
	if _, err := owner.Update(ctx, privateTask.ID, store.TaskUpdate{
		Name: store.SetOptional(stringPtr("Hijacked")),
	}); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("owner update private task err = %v, want ErrTaskNotFound", err)
	}
	if _, err := owner.Delete(ctx, privateTask.ID); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("owner delete private task err = %v, want ErrTaskNotFound", err)
	}

	// Reads allow viewers, writes reject them.
	if got, err := viewer.FindByID(ctx, created.ID); err != nil || got == nil || got.ID != created.ID {
		t.Fatalf("viewer read public task = %+v err=%v", got, err)
	}
	if _, err := viewer.Create(ctx, store.CreateTaskInput{Instruction: "viewer write"}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer create err = %v, want ErrPermissionDenied", err)
	}
	if _, err := viewer.Update(ctx, created.ID, store.TaskUpdate{
		Name: store.SetOptional(stringPtr("viewer edit")),
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer update err = %v, want ErrPermissionDenied", err)
	}

	// Cross-workspace isolation hides tasks on every path.
	if got, err := outsider.FindByID(ctx, created.ID); err != nil || got != nil {
		t.Fatalf("outsider find task = %+v err=%v", got, err)
	}
	if list, err := outsider.List(ctx, store.TaskListParams{}); err != nil || list.Total != 0 || len(list.Items) != 0 {
		t.Fatalf("outsider list = %+v err=%v", list, err)
	}
	if _, err := outsider.Update(ctx, created.ID, store.TaskUpdate{
		Name: store.SetOptional(stringPtr("outsider edit")),
	}); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("outsider update err = %v, want ErrTaskNotFound", err)
	}

	// Status transitions stamp started/completed timestamps and update fields.
	baselineUpdatedAt := created.UpdatedAt
	updated, err := owner.Update(ctx, created.ID, store.TaskUpdate{
		Name:        store.SetOptional(stringPtr("Alpha v2")),
		Description: store.ClearOptional[*string](),
		Status:      store.SetOptional("running"),
		Priority:    store.SetOptional(int32Ptr(2)),
	})
	if err != nil {
		t.Fatalf("update task: %v", err)
	}
	if updated.Description != nil || updated.Name == nil || *updated.Name != "Alpha v2" ||
		updated.Status != "running" || updated.StartedAt == nil ||
		updated.CompletedAt != nil || !updated.UpdatedAt.After(baselineUpdatedAt) ||
		updated.Priority == nil || *updated.Priority != 2 {
		t.Fatalf("updated task = %+v", updated)
	}
	completedTask, err := owner.Update(ctx, created.ID, store.TaskUpdate{
		Status: store.SetOptional("completed"),
	})
	if err != nil || completedTask.Status != "completed" || completedTask.CompletedAt == nil {
		t.Fatalf("completed task update = %+v err=%v", completedTask, err)
	}

	// Archive/restore and live-work archive guard.
	archived, err := owner.Archive(ctx, created.ID)
	if err != nil || archived.ArchivedAt == nil {
		t.Fatalf("archive completed task = %+v err=%v", archived, err)
	}
	defaultList, err := owner.List(ctx, store.TaskListParams{})
	if err != nil {
		t.Fatalf("list default: %v", err)
	}
	for _, item := range defaultList.Items {
		if item.ID == created.ID {
			t.Fatalf("archived task leaked into default list: %+v", item)
		}
	}
	archivedList, err := owner.List(ctx, store.TaskListParams{IncludeArchived: true})
	if err != nil {
		t.Fatalf("list include archived: %v", err)
	}
	foundArchived := false
	for _, item := range archivedList.Items {
		if item.ID == created.ID && item.ArchivedAt != nil {
			foundArchived = true
		}
	}
	if !foundArchived {
		t.Fatal("archived task missing from include-archived list")
	}
	restored, err := owner.Restore(ctx, created.ID)
	if err != nil || restored.ArchivedAt != nil {
		t.Fatalf("restore task = %+v err=%v", restored, err)
	}

	heartbeatInterval := int32(5)
	heartbeatTask := mustCreateTask(t, owner, store.CreateTaskInput{
		Name:              stringPtr("Heartbeat"),
		Instruction:       "beat",
		Status:            "paused",
		AutomationMode:    stringPtr("heartbeat"),
		HeartbeatInterval: &heartbeatInterval,
	})
	automatedList, err := owner.List(ctx, store.TaskListParams{Automated: new(bool)})
	if err != nil {
		t.Fatalf("list automated=false: %v", err)
	}
	for _, item := range automatedList.Items {
		if item.ID == heartbeatTask.ID {
			t.Fatalf("automated filter false included heartbeat task: %+v", item)
		}
	}
	automatedTrue := true
	automatedList, err = owner.List(ctx, store.TaskListParams{Automated: &automatedTrue})
	if err != nil {
		t.Fatalf("list automated=true: %v", err)
	}
	foundAutomated := false
	for _, item := range automatedList.Items {
		if item.ID == heartbeatTask.ID {
			foundAutomated = true
		}
	}
	if !foundAutomated {
		t.Fatal("automated=true list missed paused heartbeat task")
	}
	if _, err := owner.Archive(ctx, heartbeatTask.ID); !errors.Is(err, store.ErrTaskArchiveBlocked) {
		t.Fatalf("archive live heartbeat err = %v, want ErrTaskArchiveBlocked", err)
	}
	if _, err := owner.Archive(ctx, beta.ID); err != nil {
		t.Fatalf("archive idle task: %v", err)
	}
	if _, err := owner.Update(ctx, beta.ID, store.TaskUpdate{Status: store.SetOptional("running")}); err != nil {
		t.Fatalf("set beta running: %v", err)
	}
	if _, err := owner.Archive(ctx, beta.ID); !errors.Is(err, store.ErrTaskArchiveBlocked) {
		t.Fatalf("archive running err = %v, want ErrTaskArchiveBlocked", err)
	}

	// Additional rows for filters/pagination.
	gamma := mustCreateTask(t, owner, store.CreateTaskInput{
		Name:        stringPtr("Gamma research"),
		Instruction: "gamma work",
		Priority:    int32Ptr(3),
		ProjectID:   stringPtr("prj-task-a"),
	})
	delta := mustCreateTask(t, owner, store.CreateTaskInput{
		Name:        stringPtr("Delta"),
		Instruction: "delta work",
		Priority:    int32Ptr(1),
		Status:      "scheduled",
	})
	child := mustCreateTask(t, owner, store.CreateTaskInput{
		Name:         stringPtr("Gamma child"),
		Instruction:  "child work",
		ParentTaskID: stringPtr(gamma.ID),
	})
	if child.ProjectID == nil || *child.ProjectID != "prj-task-a" ||
		!strings.HasPrefix(child.Identifier, "LOBE-") {
		t.Fatalf("child task inherited project/prefix incorrectly: %+v", child)
	}
	if _, err := owner.Create(ctx, store.CreateTaskInput{
		Instruction:  "wrong project",
		ParentTaskID: stringPtr(delta.ID),
		ProjectID:    stringPtr("prj-task-a"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("create child cross-project err = %v, want ErrInvalidInput", err)
	}

	all, err := owner.List(ctx, store.TaskListParams{})
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	// owner sees created, heartbeat, gamma, delta, child; beta is archived and
	// the member's private task is hidden.
	if all.Total != 5 || len(all.Items) != 5 {
		t.Fatalf("owner list total/len = %d/%d, want 5/5: %+v", all.Total, len(all.Items), all.Items)
	}
	if all.Items[0].ID != child.ID || all.Items[1].ID != delta.ID || all.Items[2].ID != gamma.ID {
		t.Fatalf("list order = [%s %s %s], want child/delta/gamma first",
			all.Items[0].ID, all.Items[1].ID, all.Items[2].ID)
	}

	byStatus, err := owner.List(ctx, store.TaskListParams{Statuses: []string{"backlog"}})
	if err != nil || byStatus.Total != 2 {
		t.Fatalf("status filter = total %d err=%v", byStatus.Total, err)
	}
	byPriority, err := owner.List(ctx, store.TaskListParams{Priorities: []int32{3}})
	if err != nil || byPriority.Total != 1 || byPriority.Items[0].ID != gamma.ID {
		t.Fatalf("priority filter = %+v err=%v", byPriority, err)
	}
	byProject, err := owner.List(ctx, store.TaskListParams{ProjectID: stringPtr("prj-task-a")})
	if err != nil || byProject.Total != 3 {
		t.Fatalf("project filter = total %d err=%v", byProject.Total, err)
	}
	bySearch, err := owner.List(ctx, store.TaskListParams{Search: "gamma"})
	if err != nil || bySearch.Total != 2 {
		t.Fatalf("search filter = total %d err=%v", bySearch.Total, err)
	}
	byParent, err := owner.List(ctx, store.TaskListParams{ParentTaskID: store.SetOptional(&gamma.ID)})
	if err != nil || byParent.Total != 1 || byParent.Items[0].ID != child.ID {
		t.Fatalf("parent filter = %+v err=%v", byParent, err)
	}
	roots, err := owner.List(ctx, store.TaskListParams{ParentTaskID: store.ClearOptional[*string]()})
	if err != nil || roots.Total != 4 {
		t.Fatalf("root filter = total %d err=%v", roots.Total, err)
	}
	memberPrivateList, err := member.List(ctx, store.TaskListParams{Visibility: stringPtr("private")})
	if err != nil || memberPrivateList.Total != 1 || memberPrivateList.Items[0].ID != privateTask.ID {
		t.Fatalf("member private list = %+v err=%v", memberPrivateList, err)
	}
	ownerPrivateList, err := owner.List(ctx, store.TaskListParams{Visibility: stringPtr("private")})
	if err != nil || ownerPrivateList.Total != 0 {
		t.Fatalf("owner private list = %+v err=%v", ownerPrivateList, err)
	}
	page, err := owner.List(ctx, store.TaskListParams{Limit: 2, Offset: 1})
	if err != nil || len(page.Items) != 2 || page.Total != 5 ||
		page.Items[0].ID != delta.ID || page.Items[1].ID != gamma.ID {
		t.Fatalf("pagination page = %+v err=%v", page, err)
	}
	if _, err := owner.List(ctx, store.TaskListParams{Limit: 101}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("limit above max err = %v, want ErrInvalidInput", err)
	}

	byIdentifier, err := owner.FindByReference(ctx, strings.ToLower(delta.Identifier))
	if err != nil || byIdentifier == nil || byIdentifier.ID != delta.ID {
		t.Fatalf("find by identifier = %+v err=%v", byIdentifier, err)
	}
	if missing, err := owner.FindByReference(ctx, "NOPE-99"); err != nil || missing != nil {
		t.Fatalf("find missing reference = %+v err=%v", missing, err)
	}

	// Delete cascades relation tables and detaches direct subtasks.
	if deleted, err := owner.Delete(ctx, gamma.ID); err != nil || !deleted {
		t.Fatalf("delete gamma = %v err=%v", deleted, err)
	}
	detached, err := owner.FindByID(ctx, child.ID)
	if err != nil || detached == nil || detached.ParentTaskID != nil {
		t.Fatalf("child after parent delete = %+v err=%v", detached, err)
	}
	if _, err := owner.Delete(ctx, gamma.ID); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("second delete err = %v, want ErrTaskNotFound", err)
	}

	// Validation failures stay typed.
	if _, err := owner.Create(ctx, store.CreateTaskInput{Instruction: " "}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty instruction err = %v", err)
	}
	if _, err := owner.Create(ctx, store.CreateTaskInput{
		Instruction: "bad priority", Priority: int32Ptr(9),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad priority err = %v", err)
	}
	if _, err := owner.Create(ctx, store.CreateTaskInput{
		Instruction: "bad automation", AutomationMode: stringPtr("schedule"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("schedule without pattern err = %v", err)
	}
}

func TestTaskStoreProjectMemberGuardsAndPersonalScope(t *testing.T) {
	resetTaskTestTables(t)
	for _, id := range []string{"owner", "member", "viewer", "outsider", "alice", "bob"} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 4, 3, 9, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-guard-a", "owner", "Guard Workspace", "guard-ws", t0)
	seedWorkspace(t, "ws-guard-b", "outsider", "Other Workspace", "guard-other", t0)
	seedMember(t, "ws-guard-a", "member", "member", t0)
	seedMember(t, "ws-guard-a", "viewer", "viewer", t0)
	seedTaskProject(t, "prj-private", "ws-guard-a", "owner", "private", "PRIV")
	seedTaskProject(t, "prj-public", "ws-guard-a", "owner", "public", "PUB")
	seedTaskProject(t, "prj-solo", "", "alice", "private", "SOLO")

	owner := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "owner", WorkspaceID: stringPtr("ws-guard-a"), Clock: fixedClock(t0),
	})
	member := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "member", WorkspaceID: stringPtr("ws-guard-a"), Clock: fixedClock(t0),
	})
	viewer := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "viewer", WorkspaceID: stringPtr("ws-guard-a"), Clock: fixedClock(t0),
	})
	outsider := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "outsider", WorkspaceID: stringPtr("ws-guard-b"), Clock: fixedClock(t0),
	})
	alice := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "alice", Clock: fixedClock(t0),
	})
	bob := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: "bob", Clock: fixedClock(t0),
	})
	ctx := context.Background()

	// Private project is hidden from non-members; project membership opens it.
	if _, err := member.Create(ctx, store.CreateTaskInput{
		Instruction: "private project task",
		ProjectID:   stringPtr("prj-private"),
	}); !errors.Is(err, store.ErrTaskProjectNotFound) {
		t.Fatalf("member create in hidden private project err = %v", err)
	}
	if _, err := outsider.Create(ctx, store.CreateTaskInput{
		Instruction: "foreign project task",
		ProjectID:   stringPtr("prj-private"),
	}); !errors.Is(err, store.ErrTaskProjectNotFound) {
		t.Fatalf("outsider create in foreign project err = %v", err)
	}
	addTaskProjectMember(t, "prj-private", "ws-guard-a", "member", "viewer")
	if _, err := member.Create(ctx, store.CreateTaskInput{
		Instruction: "project viewer write",
		ProjectID:   stringPtr("prj-private"),
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("project viewer write err = %v, want ErrPermissionDenied", err)
	}
	privateTask := mustCreateTask(t, owner, store.CreateTaskInput{
		Instruction: "owner private project task",
		ProjectID:   stringPtr("prj-private"),
	})
	if got, err := member.FindByID(ctx, privateTask.ID); err != nil || got == nil {
		t.Fatalf("project viewer read public task = %+v err=%v", got, err)
	}
	if _, err := member.Update(ctx, privateTask.ID, store.TaskUpdate{
		Name: store.SetOptional(stringPtr("blocked")),
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("project viewer update err = %v, want ErrPermissionDenied", err)
	}
	if _, err := testDB.ExecContext(ctx, `
		UPDATE project_members SET role = 'member'
		WHERE project_id = 'prj-private' AND user_id = 'member'`); err != nil {
		t.Fatalf("promote project member: %v", err)
	}
	if _, err := member.Update(ctx, privateTask.ID, store.TaskUpdate{
		Name: store.SetOptional(stringPtr("allowed")),
	}); err != nil {
		t.Fatalf("project member update: %v", err)
	}

	publicTask := mustCreateTask(t, owner, store.CreateTaskInput{
		Instruction: "public project task",
		ProjectID:   stringPtr("prj-public"),
	})
	if _, err := viewer.Update(ctx, publicTask.ID, store.TaskUpdate{
		Name: store.SetOptional(stringPtr("viewer blocked")),
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("workspace viewer update err = %v, want ErrPermissionDenied", err)
	}
	if _, err := member.Update(ctx, publicTask.ID, store.TaskUpdate{
		Name: store.SetOptional(stringPtr("workspace member allowed")),
	}); err != nil {
		t.Fatalf("workspace member update public project: %v", err)
	}

	// Personal scope is user-owned: no workspace membership needed, no leaks.
	personalTask := mustCreateTask(t, alice, store.CreateTaskInput{
		Instruction: "personal task",
		ProjectID:   stringPtr("prj-solo"),
	})
	if personalTask.WorkspaceID != nil || personalTask.Identifier != "SOLO-1" {
		t.Fatalf("personal task = %+v", personalTask)
	}
	if got, err := bob.FindByID(ctx, personalTask.ID); err != nil || got != nil {
		t.Fatalf("bob saw alice personal task = %+v err=%v", got, err)
	}
	if _, err := bob.Create(ctx, store.CreateTaskInput{
		Instruction: "steal personal project",
		ProjectID:   stringPtr("prj-solo"),
	}); !errors.Is(err, store.ErrTaskProjectNotFound) {
		t.Fatalf("bob personal project err = %v, want ErrTaskProjectNotFound", err)
	}
	if bobList, err := bob.List(ctx, store.TaskListParams{}); err != nil || bobList.Total != 0 {
		t.Fatalf("bob list = %+v err=%v", bobList, err)
	}
	if got, err := outsider.FindByID(ctx, personalTask.ID); err != nil || got != nil {
		t.Fatalf("workspace store read personal task = %+v err=%v", got, err)
	}
}
