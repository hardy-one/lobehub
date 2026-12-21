package api_test

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func validProjectRPCCalls(
	ctx context.Context,
	client workspacev1connect.ProjectServiceClient,
) map[string]func() error {
	const (
		projectID   = "prj_Test12345678"
		uuidValue   = "11111111-1111-1111-1111-111111111111"
		memberUser  = "u2"
		environment = "22222222-2222-2222-2222-222222222222"
	)
	return map[string]func() error{
		"CheckProjectIdentifierAvailable": func() error {
			_, err := client.CheckProjectIdentifierAvailable(ctx, connect.NewRequest(
				&workspacev1.CheckProjectIdentifierAvailableRequest{Identifier: "LOBE"},
			))
			return err
		},
		"CreateProject": func() error {
			_, err := client.CreateProject(ctx, connect.NewRequest(&workspacev1.CreateProjectRequest{
				Name: "Project",
			}))
			return err
		},
		"GetProject": func() error {
			_, err := client.GetProject(ctx, connect.NewRequest(&workspacev1.GetProjectRequest{Id: projectID}))
			return err
		},
		"ListProjects": func() error {
			_, err := client.ListProjects(ctx, connect.NewRequest(&workspacev1.ListProjectsRequest{}))
			return err
		},
		"UpdateProject": func() error {
			_, err := client.UpdateProject(ctx, connect.NewRequest(&workspacev1.UpdateProjectRequest{
				Id: projectID, Name: strPtr("Project"),
			}))
			return err
		},
		"UpdateProjectStatus": func() error {
			_, err := client.UpdateProjectStatus(ctx, connect.NewRequest(&workspacev1.UpdateProjectStatusRequest{
				Id: projectID, Status: workspacev1.ProjectStatus_PROJECT_STATUS_ACTIVE,
			}))
			return err
		},
		"DeleteProject": func() error {
			_, err := client.DeleteProject(ctx, connect.NewRequest(&workspacev1.DeleteProjectRequest{Id: projectID}))
			return err
		},
		"GetProjectMember": func() error {
			_, err := client.GetProjectMember(ctx, connect.NewRequest(&workspacev1.GetProjectMemberRequest{
				ProjectId: projectID, UserId: memberUser,
			}))
			return err
		},
		"ListProjectMembers": func() error {
			_, err := client.ListProjectMembers(ctx, connect.NewRequest(&workspacev1.ListProjectMembersRequest{
				ProjectId: projectID,
			}))
			return err
		},
		"AddProjectMember": func() error {
			_, err := client.AddProjectMember(ctx, connect.NewRequest(&workspacev1.AddProjectMemberRequest{
				ProjectId: projectID, UserId: memberUser,
			}))
			return err
		},
		"UpdateProjectMemberRole": func() error {
			_, err := client.UpdateProjectMemberRole(ctx, connect.NewRequest(&workspacev1.UpdateProjectMemberRoleRequest{
				ProjectId: projectID, UserId: memberUser,
				Role: workspacev1.ProjectMemberRole_PROJECT_MEMBER_ROLE_MEMBER,
			}))
			return err
		},
		"RemoveProjectMember": func() error {
			_, err := client.RemoveProjectMember(ctx, connect.NewRequest(&workspacev1.RemoveProjectMemberRequest{
				ProjectId: projectID, UserId: memberUser,
			}))
			return err
		},
		"GetProjectEnvironment": func() error {
			_, err := client.GetProjectEnvironment(ctx, connect.NewRequest(&workspacev1.GetProjectEnvironmentRequest{
				ProjectId: projectID, Id: uuidValue,
			}))
			return err
		},
		"ListProjectEnvironments": func() error {
			_, err := client.ListProjectEnvironments(ctx, connect.NewRequest(&workspacev1.ListProjectEnvironmentsRequest{
				ProjectId: projectID,
			}))
			return err
		},
		"AddProjectEnvironment": func() error {
			_, err := client.AddProjectEnvironment(ctx, connect.NewRequest(&workspacev1.AddProjectEnvironmentRequest{
				ProjectId: projectID, EnvironmentId: environment,
			}))
			return err
		},
		"UpdateProjectEnvironment": func() error {
			_, err := client.UpdateProjectEnvironment(ctx, connect.NewRequest(&workspacev1.UpdateProjectEnvironmentRequest{
				ProjectId: projectID, Id: uuidValue,
			}))
			return err
		},
		"RemoveProjectEnvironment": func() error {
			_, err := client.RemoveProjectEnvironment(ctx, connect.NewRequest(&workspacev1.RemoveProjectEnvironmentRequest{
				ProjectId: projectID, Id: uuidValue,
			}))
			return err
		},
	}
}

func validProjectDirectoryRPCCalls(
	ctx context.Context,
	client workspacev1connect.ProjectWorkingDirectoryServiceClient,
) map[string]func() error {
	const (
		projectID = "prj_Test12345678"
		uuidValue = "11111111-1111-1111-1111-111111111111"
	)
	return map[string]func() error{
		"ListProjectWorkingDirectories": func() error {
			_, err := client.ListProjectWorkingDirectories(ctx, connect.NewRequest(
				&workspacev1.ListProjectWorkingDirectoriesRequest{ProjectId: projectID},
			))
			return err
		},
		"GetProjectWorkingDirectory": func() error {
			_, err := client.GetProjectWorkingDirectory(ctx, connect.NewRequest(
				&workspacev1.GetProjectWorkingDirectoryRequest{ProjectId: projectID, Id: uuidValue},
			))
			return err
		},
		"CreateProjectWorkingDirectory": func() error {
			_, err := client.CreateProjectWorkingDirectory(ctx, connect.NewRequest(
				&workspacev1.CreateProjectWorkingDirectoryRequest{
					ProjectId: projectID, Path: "/code/x", Name: "x",
				},
			))
			return err
		},
		"UpdateProjectWorkingDirectory": func() error {
			_, err := client.UpdateProjectWorkingDirectory(ctx, connect.NewRequest(
				&workspacev1.UpdateProjectWorkingDirectoryRequest{ProjectId: projectID, Id: uuidValue},
			))
			return err
		},
		"DeleteProjectWorkingDirectory": func() error {
			_, err := client.DeleteProjectWorkingDirectory(ctx, connect.NewRequest(
				&workspacev1.DeleteProjectWorkingDirectoryRequest{ProjectId: projectID, Id: uuidValue},
			))
			return err
		},
	}
}

func TestProjectHandlerRequiresActor(t *testing.T) {
	ctx := context.Background()
	server := startProjectServer(t, nil, nil)
	for name, call := range validProjectRPCCalls(ctx, server.project) {
		requireCode(t, call(), connect.CodeUnauthenticated)
		_ = name
	}
	for name, call := range validProjectDirectoryRPCCalls(ctx, server.directory) {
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
	anonymous := startProjectServer(t, nil, anonymousActor)
	for _, call := range validProjectRPCCalls(ctx, anonymous.project) {
		requireCode(t, call(), connect.CodeUnauthenticated)
	}
	for _, call := range validProjectDirectoryRPCCalls(ctx, anonymous.directory) {
		requireCode(t, call(), connect.CodeUnauthenticated)
	}
}

func TestProjectHandlerNilDBReturnsGenericInternal(t *testing.T) {
	ctx := context.Background()
	actor := testActor(t, "user", "ws")
	server := startProjectServer(t, nil, actor)
	for name, call := range validProjectRPCCalls(ctx, server.project) {
		t.Run("project/"+name, func(t *testing.T) {
			requireGenericInternal(t, call())
		})
	}
	for name, call := range validProjectDirectoryRPCCalls(ctx, server.directory) {
		t.Run("directory/"+name, func(t *testing.T) {
			requireGenericInternal(t, call())
		})
	}
}
