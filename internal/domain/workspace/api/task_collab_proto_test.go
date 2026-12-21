package api_test

import (
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

func protoMethodNames(service protoreflect.ServiceDescriptor) []string {
	methods := service.Methods()
	names := make([]string, 0, methods.Len())
	for i := 0; i < methods.Len(); i++ {
		names = append(names, string(methods.Get(i).Name()))
	}
	return names
}

func protoFieldNames(message protoreflect.MessageDescriptor) []string {
	fields := message.Fields()
	names := make([]string, 0, fields.Len())
	for i := 0; i < fields.Len(); i++ {
		names = append(names, string(fields.Get(i).Name()))
	}
	return names
}

func TestTaskCollabProtoServicesAndFrozenSchemaFields(t *testing.T) {
	services := workspacev1.File_lobehub_v1_workspace_task_collab_proto.Services()
	commentService := services.ByName("TaskCommentService")
	if commentService == nil {
		t.Fatal("TaskCommentService not found")
	}
	wantCommentMethods := []string{
		"CreateTaskComment", "GetTaskComment", "ListTaskComments",
		"UpdateTaskComment", "DeleteTaskComment",
	}
	if got := protoMethodNames(commentService); !slices.Equal(got, wantCommentMethods) {
		t.Fatalf("TaskCommentService methods = %v, want %v", got, wantCommentMethods)
	}

	activityService := services.ByName("TaskActivityService")
	if activityService == nil {
		t.Fatal("TaskActivityService not found")
	}
	wantActivityMethods := []string{"AppendTaskActivity", "GetTaskActivity", "ListTaskActivities"}
	if got := protoMethodNames(activityService); !slices.Equal(got, wantActivityMethods) {
		t.Fatalf("TaskActivityService methods = %v, want %v", got, wantActivityMethods)
	}
	for _, method := range protoMethodNames(activityService) {
		lower := strings.ToLower(method)
		if strings.Contains(lower, "update") || strings.Contains(lower, "delete") ||
			strings.Contains(lower, "remove") || strings.Contains(lower, "patch") {
			t.Fatalf("TaskActivityService must be append-only, found method %q", method)
		}
	}

	wantCommentFields := []string{
		"id", "task_id", "user_id", "author_user_id", "author_agent_id", "content",
		"editor_data", "brief_id", "topic_id", "accessed_at", "created_at", "updated_at",
		"workspace_id", "visibility",
	}
	if got := protoFieldNames(workspacev1.File_lobehub_v1_workspace_task_collab_proto.Messages().ByName("TaskComment")); !slices.Equal(got, wantCommentFields) {
		t.Fatalf("TaskComment fields = %v, want %v", got, wantCommentFields)
	}
	wantActivityFields := []string{
		"id", "task_id", "user_id", "workspace_id", "actor_user_id", "actor_agent_id",
		"type", "payload", "visibility", "created_at",
	}
	if got := protoFieldNames(workspacev1.File_lobehub_v1_workspace_task_collab_proto.Messages().ByName("TaskActivity")); !slices.Equal(got, wantActivityFields) {
		t.Fatalf("TaskActivity fields = %v, want %v", got, wantActivityFields)
	}
}
