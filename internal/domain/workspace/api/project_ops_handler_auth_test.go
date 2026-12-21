package api_test

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func projectOpsRPCCalls(
	ctx context.Context,
	server projectOpsTestServer,
) map[string]func() error {
	const (
		projectID   = "prj_Auth12345678"
		siteID      = "psite_Auth12345678"
		agentID     = "agt_Auth12345678"
		chatGroupID = "cg_Auth12345678"
	)
	return map[string]func() error{
		"RequestProjectCompletion": func() error {
			_, err := server.review.RequestProjectCompletion(ctx,
				connect.NewRequest(&workspacev1.RequestProjectCompletionRequest{
					ProjectId: projectID,
				}))
			return err
		},
		"AcceptProjectCompletion": func() error {
			_, err := server.review.AcceptProjectCompletion(ctx,
				connect.NewRequest(&workspacev1.AcceptProjectCompletionRequest{
					ProjectId: projectID,
				}))
			return err
		},
		"RejectProjectCompletion": func() error {
			_, err := server.review.RejectProjectCompletion(ctx,
				connect.NewRequest(&workspacev1.RejectProjectCompletionRequest{
					ProjectId: projectID, Comment: "Needs work",
				}))
			return err
		},
		"ReopenProject": func() error {
			_, err := server.review.ReopenProject(ctx,
				connect.NewRequest(&workspacev1.ReopenProjectRequest{ProjectId: projectID}))
			return err
		},
		"GetProjectCompletionReview": func() error {
			_, err := server.review.GetProjectCompletionReview(ctx,
				connect.NewRequest(&workspacev1.GetProjectCompletionReviewRequest{
					ProjectId: projectID, Round: int32Ptr(1),
				}))
			return err
		},
		"ListProjectCompletionReviews": func() error {
			_, err := server.review.ListProjectCompletionReviews(ctx,
				connect.NewRequest(&workspacev1.ListProjectCompletionReviewsRequest{
					ProjectId: projectID,
				}))
			return err
		},
		"ListProjectSites": func() error {
			_, err := server.site.ListProjectSites(ctx,
				connect.NewRequest(&workspacev1.ListProjectSitesRequest{ProjectId: projectID}))
			return err
		},
		"GetProjectSite": func() error {
			_, err := server.site.GetProjectSite(ctx,
				connect.NewRequest(&workspacev1.GetProjectSiteRequest{
					ProjectId: projectID, Id: siteID,
				}))
			return err
		},
		"CreateProjectSite": func() error {
			_, err := server.site.CreateProjectSite(ctx,
				connect.NewRequest(&workspacev1.CreateProjectSiteRequest{
					ProjectId: projectID,
					Name:      "Site",
					Origins:   []string{"https://fieldnotes.app"},
				}))
			return err
		},
		"UpdateProjectSite": func() error {
			_, err := server.site.UpdateProjectSite(ctx,
				connect.NewRequest(&workspacev1.UpdateProjectSiteRequest{
					ProjectId: projectID, Id: siteID, Name: strPtr("Site"),
				}))
			return err
		},
		"TouchProjectSite": func() error {
			_, err := server.site.TouchProjectSite(ctx,
				connect.NewRequest(&workspacev1.TouchProjectSiteRequest{
					ProjectId: projectID, Id: siteID,
				}))
			return err
		},
		"DeleteProjectSite": func() error {
			_, err := server.site.DeleteProjectSite(ctx,
				connect.NewRequest(&workspacev1.DeleteProjectSiteRequest{
					ProjectId: projectID, Id: siteID,
				}))
			return err
		},
		"ListProjectAgents": func() error {
			_, err := server.agent.ListProjectAgents(ctx,
				connect.NewRequest(&workspacev1.ListProjectAgentsRequest{ProjectId: projectID}))
			return err
		},
		"GetProjectAgent": func() error {
			_, err := server.agent.GetProjectAgent(ctx,
				connect.NewRequest(&workspacev1.GetProjectAgentRequest{
					ProjectId: projectID, AgentId: agentID,
				}))
			return err
		},
		"AddProjectAgent": func() error {
			_, err := server.agent.AddProjectAgent(ctx,
				connect.NewRequest(&workspacev1.AddProjectAgentRequest{
					ProjectId: projectID, AgentId: agentID,
				}))
			return err
		},
		"UpdateProjectAgent": func() error {
			_, err := server.agent.UpdateProjectAgent(ctx,
				connect.NewRequest(&workspacev1.UpdateProjectAgentRequest{
					ProjectId: projectID, AgentId: agentID,
				}))
			return err
		},
		"RemoveProjectAgent": func() error {
			_, err := server.agent.RemoveProjectAgent(ctx,
				connect.NewRequest(&workspacev1.RemoveProjectAgentRequest{
					ProjectId: projectID, AgentId: agentID,
				}))
			return err
		},
		"ListProjectChatGroups": func() error {
			_, err := server.chatGroup.ListProjectChatGroups(ctx,
				connect.NewRequest(&workspacev1.ListProjectChatGroupsRequest{
					ProjectId: projectID,
				}))
			return err
		},
		"GetProjectChatGroup": func() error {
			_, err := server.chatGroup.GetProjectChatGroup(ctx,
				connect.NewRequest(&workspacev1.GetProjectChatGroupRequest{
					ProjectId: projectID, ChatGroupId: chatGroupID,
				}))
			return err
		},
		"AddProjectChatGroup": func() error {
			_, err := server.chatGroup.AddProjectChatGroup(ctx,
				connect.NewRequest(&workspacev1.AddProjectChatGroupRequest{
					ProjectId: projectID, ChatGroupId: chatGroupID,
				}))
			return err
		},
		"UpdateProjectChatGroup": func() error {
			_, err := server.chatGroup.UpdateProjectChatGroup(ctx,
				connect.NewRequest(&workspacev1.UpdateProjectChatGroupRequest{
					ProjectId: projectID, ChatGroupId: chatGroupID,
				}))
			return err
		},
		"RemoveProjectChatGroup": func() error {
			_, err := server.chatGroup.RemoveProjectChatGroup(ctx,
				connect.NewRequest(&workspacev1.RemoveProjectChatGroupRequest{
					ProjectId: projectID, ChatGroupId: chatGroupID,
				}))
			return err
		},
	}
}

func TestProjectOpsHandlersRequireActor(t *testing.T) {
	ctx := context.Background()
	server := startProjectOpsServer(t, nil, nil)
	calls := projectOpsRPCCalls(ctx, server)
	if len(calls) != 22 {
		t.Fatalf("covered %d RPCs, want 22", len(calls))
	}
	for name, call := range calls {
		if code := requireCode(t, call(), connect.CodeUnauthenticated); code.Message() == "" {
			t.Fatalf("%s unauthenticated message empty", name)
		}
	}

	principal, err := kernel.NewAnonymousPrincipal()
	if err != nil {
		t.Fatalf("NewAnonymousPrincipal: %v", err)
	}
	anonymousActor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("NewActorContext(anonymous): %v", err)
	}
	anonymous := startProjectOpsServer(t, nil, anonymousActor)
	for _, call := range projectOpsRPCCalls(ctx, anonymous) {
		requireCode(t, call(), connect.CodeUnauthenticated)
	}
}

func TestProjectOpsHandlersNilDBReturnsGenericInternal(t *testing.T) {
	ctx := context.Background()
	server := startProjectOpsServer(t, nil, testActor(t, "owner", "ws1"))
	calls := projectOpsRPCCalls(ctx, server)
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			requireGenericInternal(t, call())
		})
	}
}
