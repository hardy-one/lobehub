package api_test

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func validWorkRPCCalls(
	ctx context.Context,
	client workspacev1connect.WorkServiceClient,
) map[string]func() error {
	const (
		workID    = "wk_Test12345678"
		projectID = "prj_Test12345678"
		kbID      = "kb_Test12345678"
		versionID = "11111111-1111-1111-1111-111111111111"
	)
	return map[string]func() error{
		"CreateWork": func() error {
			_, err := client.CreateWork(ctx, connect.NewRequest(&workspacev1.CreateWorkRequest{
				Type: "external", ResourceType: "link", ToolName: "t", ToolIdentifier: "p",
			}))
			return err
		},
		"GetWork": func() error {
			_, err := client.GetWork(ctx, connect.NewRequest(&workspacev1.GetWorkRequest{Id: workID}))
			return err
		},
		"ListWorks": func() error {
			_, err := client.ListWorks(ctx, connect.NewRequest(&workspacev1.ListWorksRequest{}))
			return err
		},
		"UpdateWork": func() error {
			_, err := client.UpdateWork(ctx, connect.NewRequest(&workspacev1.UpdateWorkRequest{Id: workID}))
			return err
		},
		"UpdateWorkStatus": func() error {
			_, err := client.UpdateWorkStatus(ctx, connect.NewRequest(&workspacev1.UpdateWorkStatusRequest{
				Id: workID, Status: &workspacev1.NullableString{Value: strPtr("published")},
			}))
			return err
		},
		"DeleteWork": func() error {
			_, err := client.DeleteWork(ctx, connect.NewRequest(&workspacev1.DeleteWorkRequest{Id: workID}))
			return err
		},
		"RestoreWork": func() error {
			_, err := client.RestoreWork(ctx, connect.NewRequest(&workspacev1.RestoreWorkRequest{Id: workID}))
			return err
		},
		"PurgeWork": func() error {
			_, err := client.PurgeWork(ctx, connect.NewRequest(&workspacev1.PurgeWorkRequest{Id: workID}))
			return err
		},
		"CreateWorkVersion": func() error {
			_, err := client.CreateWorkVersion(ctx, connect.NewRequest(&workspacev1.CreateWorkVersionRequest{
				WorkId: workID, ToolName: "t", ToolIdentifier: "p",
			}))
			return err
		},
		"GetWorkVersion": func() error {
			_, err := client.GetWorkVersion(ctx, connect.NewRequest(&workspacev1.GetWorkVersionRequest{
				WorkId: workID, Id: strPtr(versionID),
			}))
			return err
		},
		"ListWorkVersions": func() error {
			_, err := client.ListWorkVersions(ctx, connect.NewRequest(&workspacev1.ListWorkVersionsRequest{
				WorkId: workID,
			}))
			return err
		},
		"PublishWorkVersion": func() error {
			_, err := client.PublishWorkVersion(ctx, connect.NewRequest(&workspacev1.PublishWorkVersionRequest{
				WorkId: workID, Version: 1,
			}))
			return err
		},
		"DeleteWorkVersion": func() error {
			_, err := client.DeleteWorkVersion(ctx, connect.NewRequest(&workspacev1.DeleteWorkVersionRequest{
				WorkId: workID, Version: 1,
			}))
			return err
		},
		"ListProjectWorks": func() error {
			_, err := client.ListProjectWorks(ctx, connect.NewRequest(&workspacev1.ListProjectWorksRequest{
				ProjectId: projectID,
			}))
			return err
		},
		"AddProjectWork": func() error {
			_, err := client.AddProjectWork(ctx, connect.NewRequest(&workspacev1.AddProjectWorkRequest{
				ProjectId: projectID, WorkId: workID,
			}))
			return err
		},
		"UpdateProjectWork": func() error {
			_, err := client.UpdateProjectWork(ctx, connect.NewRequest(&workspacev1.UpdateProjectWorkRequest{
				ProjectId: projectID, WorkId: workID,
			}))
			return err
		},
		"RemoveProjectWork": func() error {
			_, err := client.RemoveProjectWork(ctx, connect.NewRequest(&workspacev1.RemoveProjectWorkRequest{
				ProjectId: projectID, WorkId: workID,
			}))
			return err
		},
		"ListProjectKnowledgeBases": func() error {
			_, err := client.ListProjectKnowledgeBases(ctx, connect.NewRequest(
				&workspacev1.ListProjectKnowledgeBasesRequest{ProjectId: projectID},
			))
			return err
		},
		"AddProjectKnowledgeBase": func() error {
			_, err := client.AddProjectKnowledgeBase(ctx, connect.NewRequest(
				&workspacev1.AddProjectKnowledgeBaseRequest{
					ProjectId: projectID, KnowledgeBaseId: kbID,
				},
			))
			return err
		},
		"UpdateProjectKnowledgeBase": func() error {
			_, err := client.UpdateProjectKnowledgeBase(ctx, connect.NewRequest(
				&workspacev1.UpdateProjectKnowledgeBaseRequest{
					ProjectId: projectID, KnowledgeBaseId: kbID,
				},
			))
			return err
		},
		"RemoveProjectKnowledgeBase": func() error {
			_, err := client.RemoveProjectKnowledgeBase(ctx, connect.NewRequest(
				&workspacev1.RemoveProjectKnowledgeBaseRequest{
					ProjectId: projectID, KnowledgeBaseId: kbID,
				},
			))
			return err
		},
	}
}

func TestWorkHandlerRequiresActor(t *testing.T) {
	ctx := context.Background()
	server := startWorkServer(t, nil, nil)
	calls := validWorkRPCCalls(ctx, server.client)
	if len(calls) != 21 {
		t.Fatalf("covered %d RPCs, want 21", len(calls))
	}
	for name, call := range calls {
		requireCode(t, call(), connect.CodeUnauthenticated)
		_ = name
	}

	principal, err := kernel.NewAnonymousPrincipal()
	if err != nil {
		t.Fatalf("NewAnonymousPrincipal: %v", err)
	}
	anonymousActor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("NewActorContext(anonymous): %v", err)
	}
	anonymous := startWorkServer(t, nil, anonymousActor)
	for _, call := range validWorkRPCCalls(ctx, anonymous.client) {
		requireCode(t, call(), connect.CodeUnauthenticated)
	}
}

func TestWorkHandlerNilDBReturnsGenericInternal(t *testing.T) {
	ctx := context.Background()
	actor := testActor(t, "user", "ws")
	server := startWorkServer(t, nil, actor)
	for name, call := range validWorkRPCCalls(ctx, server.client) {
		t.Run(name, func(t *testing.T) {
			requireGenericInternal(t, call())
		})
	}
}
