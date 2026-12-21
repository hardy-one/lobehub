package api_test

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func validChannelOpsRPCCalls(t *testing.T, ctx context.Context, client conversationv1connect.ChannelOpsServiceClient) map[string]func() error {
	t.Helper()
	return map[string]func() error{
		"CreateChannelSection": func() error {
			_, err := client.CreateChannelSection(ctx, connect.NewRequest(&conversationv1.CreateChannelSectionRequest{Name: "Work"}))
			return err
		},
		"GetChannelSection": func() error {
			_, err := client.GetChannelSection(ctx, connect.NewRequest(&conversationv1.GetChannelSectionRequest{Id: "sec_1"}))
			return err
		},
		"ListChannelSections": func() error {
			_, err := client.ListChannelSections(ctx, connect.NewRequest(&conversationv1.ListChannelSectionsRequest{}))
			return err
		},
		"UpdateChannelSection": func() error {
			_, err := client.UpdateChannelSection(ctx, connect.NewRequest(&conversationv1.UpdateChannelSectionRequest{Id: "sec_1"}))
			return err
		},
		"DeleteChannelSection": func() error {
			_, err := client.DeleteChannelSection(ctx, connect.NewRequest(&conversationv1.DeleteChannelSectionRequest{Id: "sec_1"}))
			return err
		},
		"ReorderChannelSections": func() error {
			_, err := client.ReorderChannelSections(ctx, connect.NewRequest(&conversationv1.ReorderChannelSectionsRequest{Ids: []string{"sec_1"}}))
			return err
		},
		"AttachChannelMessageFile": func() error {
			_, err := client.AttachChannelMessageFile(ctx, connect.NewRequest(&conversationv1.AttachChannelMessageFileRequest{
				ChannelId: "chn_x", MessageId: "msg_1", FileId: "file_1",
			}))
			return err
		},
		"DetachChannelMessageFile": func() error {
			_, err := client.DetachChannelMessageFile(ctx, connect.NewRequest(&conversationv1.DetachChannelMessageFileRequest{
				ChannelId: "chn_x", MessageId: "msg_1", FileId: "file_1",
			}))
			return err
		},
		"ListChannelMessageFiles": func() error {
			_, err := client.ListChannelMessageFiles(ctx, connect.NewRequest(&conversationv1.ListChannelMessageFilesRequest{
				ChannelId: "chn_x", MessageId: "msg_1",
			}))
			return err
		},
		"CreateChannelMemberGrant": func() error {
			_, err := client.CreateChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelMemberGrantRequest{
				ChannelId: "chn_x", MemberId: "mem_1", DeviceOwnerId: "alice", DeviceId: "dev_1", WorkingDirectory: "/repo",
			}))
			return err
		},
		"GetChannelMemberGrant": func() error {
			_, err := client.GetChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.GetChannelMemberGrantRequest{
				ChannelId: "chn_x", Id: "grant_1",
			}))
			return err
		},
		"ListChannelMemberGrants": func() error {
			_, err := client.ListChannelMemberGrants(ctx, connect.NewRequest(&conversationv1.ListChannelMemberGrantsRequest{ChannelId: "chn_x"}))
			return err
		},
		"DecideChannelMemberGrant": func() error {
			_, err := client.DecideChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.DecideChannelMemberGrantRequest{
				ChannelId: "chn_x", Id: "grant_1", Approved: true,
			}))
			return err
		},
		"RevokeChannelMemberGrant": func() error {
			_, err := client.RevokeChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.RevokeChannelMemberGrantRequest{
				ChannelId: "chn_x", Id: "grant_1",
			}))
			return err
		},
		"CreateChannelAgentGrant": func() error {
			_, err := client.CreateChannelAgentGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelAgentGrantRequest{
				ChannelId: "chn_x", MemberId: "mem_1",
			}))
			return err
		},
		"GetChannelAgentGrant": func() error {
			_, err := client.GetChannelAgentGrant(ctx, connect.NewRequest(&conversationv1.GetChannelAgentGrantRequest{
				ChannelId: "chn_x", Id: "grant_1",
			}))
			return err
		},
		"ListChannelAgentGrants": func() error {
			_, err := client.ListChannelAgentGrants(ctx, connect.NewRequest(&conversationv1.ListChannelAgentGrantsRequest{ChannelId: "chn_x"}))
			return err
		},
		"DecideChannelAgentGrant": func() error {
			_, err := client.DecideChannelAgentGrant(ctx, connect.NewRequest(&conversationv1.DecideChannelAgentGrantRequest{
				ChannelId: "chn_x", Id: "grant_1", Approved: true,
			}))
			return err
		},
		"RevokeChannelAgentGrant": func() error {
			_, err := client.RevokeChannelAgentGrant(ctx, connect.NewRequest(&conversationv1.RevokeChannelAgentGrantRequest{
				ChannelId: "chn_x", Id: "grant_1",
			}))
			return err
		},
		"CreateChannelCredentialGrant": func() error {
			_, err := client.CreateChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelCredentialGrantRequest{
				AgentId: "agt_1", Key: "KEY", CredentialId: 1, Scope: conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_CHANNEL,
				ChannelId: strPtr("chn_x"),
			}))
			return err
		},
		"GetChannelCredentialGrant": func() error {
			_, err := client.GetChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.GetChannelCredentialGrantRequest{Id: "grant_1"}))
			return err
		},
		"ListChannelCredentialGrants": func() error {
			_, err := client.ListChannelCredentialGrants(ctx, connect.NewRequest(&conversationv1.ListChannelCredentialGrantsRequest{}))
			return err
		},
		"RevokeChannelCredentialGrant": func() error {
			_, err := client.RevokeChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.RevokeChannelCredentialGrantRequest{Id: "grant_1"}))
			return err
		},
		"ResolveChannelCredentialGrant": func() error {
			_, err := client.ResolveChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.ResolveChannelCredentialGrantRequest{Id: "grant_1"}))
			return err
		},
		"CreateChannelJob": func() error {
			_, err := client.CreateChannelJob(ctx, connect.NewRequest(&conversationv1.CreateChannelJobRequest{
				ChannelId: "chn_x", MemberId: "mem_1", MessageId: "msg_1",
			}))
			return err
		},
		"GetChannelJob": func() error {
			_, err := client.GetChannelJob(ctx, connect.NewRequest(&conversationv1.GetChannelJobRequest{ChannelId: "chn_x", Id: "job_1"}))
			return err
		},
		"ListChannelJobs": func() error {
			_, err := client.ListChannelJobs(ctx, connect.NewRequest(&conversationv1.ListChannelJobsRequest{ChannelId: "chn_x"}))
			return err
		},
		"UpdateChannelJobStatus": func() error {
			_, err := client.UpdateChannelJobStatus(ctx, connect.NewRequest(&conversationv1.UpdateChannelJobStatusRequest{
				ChannelId: "chn_x", Id: "job_1", Status: conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_RUNNING,
			}))
			return err
		},
		"CancelChannelJob": func() error {
			_, err := client.CancelChannelJob(ctx, connect.NewRequest(&conversationv1.CancelChannelJobRequest{ChannelId: "chn_x", Id: "job_1"}))
			return err
		},
		"AppendChannelAudit": func() error {
			_, err := client.AppendChannelAudit(ctx, connect.NewRequest(&conversationv1.AppendChannelAuditRequest{
				ChannelId: "chn_x", Event: "routing_decided", TargetId: "msg_1",
			}))
			return err
		},
		"ListChannelAudit": func() error {
			_, err := client.ListChannelAudit(ctx, connect.NewRequest(&conversationv1.ListChannelAuditRequest{ChannelId: "chn_x"}))
			return err
		},
	}
}

func TestChannelOpsHandlerUnauthenticatedAndAnonymous(t *testing.T) {
	ctx := channelOpsTestContext(t)
	t.Run("missing actor context", func(t *testing.T) {
		server := startChannelOpsServer(t, testDB, nil)
		for name, call := range validChannelOpsRPCCalls(t, ctx, server.client) {
			t.Run(name, func(t *testing.T) {
				connectErr := requireCode(t, call(), connect.CodeUnauthenticated)
				if connectErr.Message() != "authentication required" {
					t.Fatalf("message = %q", connectErr.Message())
				}
			})
		}
	})
	t.Run("anonymous actor", func(t *testing.T) {
		principal, err := kernel.NewAnonymousPrincipal()
		if err != nil {
			t.Fatalf("NewAnonymousPrincipal: %v", err)
		}
		anonymous, err := kernel.NewActorContext(principal)
		if err != nil {
			t.Fatalf("NewActorContext: %v", err)
		}
		server := startChannelOpsServer(t, testDB, anonymous)
		for name, call := range validChannelOpsRPCCalls(t, ctx, server.client) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
}

func TestChannelOpsHandlerNilDBReturnsGenericInternal(t *testing.T) {
	ctx := channelOpsTestContext(t)
	server := startChannelOpsServer(t, nil, testActor(t, "alice", ""))
	for name, call := range validChannelOpsRPCCalls(t, ctx, server.client) {
		t.Run(name, func(t *testing.T) {
			requireGenericInternal(t, call())
		})
	}
}

func TestChannelOpsHandlerInvalidArguments(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := channelOpsTestContext(t)
	client := startChannelOpsServerForUser(t, testDB, "alice", "")

	cases := map[string]func() error{
		"CreateChannelSection empty name": func() error {
			_, err := client.CreateChannelSection(ctx, connect.NewRequest(&conversationv1.CreateChannelSectionRequest{Name: " "}))
			return err
		},
		"GetChannelSection missing id": func() error {
			_, err := client.GetChannelSection(ctx, connect.NewRequest(&conversationv1.GetChannelSectionRequest{}))
			return err
		},
		"UpdateChannelSection missing id": func() error {
			_, err := client.UpdateChannelSection(ctx, connect.NewRequest(&conversationv1.UpdateChannelSectionRequest{}))
			return err
		},
		"UpdateChannelSection empty name": func() error {
			_, err := client.UpdateChannelSection(ctx, connect.NewRequest(&conversationv1.UpdateChannelSectionRequest{
				Id: "sec_1", Name: strPtr(" "),
			}))
			return err
		},
		"DeleteChannelSection missing id": func() error {
			_, err := client.DeleteChannelSection(ctx, connect.NewRequest(&conversationv1.DeleteChannelSectionRequest{}))
			return err
		},
		"ReorderChannelSections empty ids": func() error {
			_, err := client.ReorderChannelSections(ctx, connect.NewRequest(&conversationv1.ReorderChannelSectionsRequest{}))
			return err
		},
		"AttachChannelMessageFile missing channel": func() error {
			_, err := client.AttachChannelMessageFile(ctx, connect.NewRequest(&conversationv1.AttachChannelMessageFileRequest{
				MessageId: "m1", FileId: "f1",
			}))
			return err
		},
		"AttachChannelMessageFile negative sort": func() error {
			neg := int32(-1)
			_, err := client.AttachChannelMessageFile(ctx, connect.NewRequest(&conversationv1.AttachChannelMessageFileRequest{
				ChannelId: "c1", MessageId: "m1", FileId: "f1", SortOrder: &neg,
			}))
			return err
		},
		"DetachChannelMessageFile missing file": func() error {
			_, err := client.DetachChannelMessageFile(ctx, connect.NewRequest(&conversationv1.DetachChannelMessageFileRequest{
				ChannelId: "c1", MessageId: "m1",
			}))
			return err
		},
		"ListChannelMessageFiles missing message": func() error {
			_, err := client.ListChannelMessageFiles(ctx, connect.NewRequest(&conversationv1.ListChannelMessageFilesRequest{ChannelId: "c1"}))
			return err
		},
		"CreateChannelMemberGrant missing device": func() error {
			_, err := client.CreateChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelMemberGrantRequest{
				ChannelId: "c1", MemberId: "m1", DeviceOwnerId: "alice", WorkingDirectory: "/repo",
			}))
			return err
		},
		"GetChannelMemberGrant missing id": func() error {
			_, err := client.GetChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.GetChannelMemberGrantRequest{ChannelId: "c1"}))
			return err
		},
		"ListChannelMemberGrants negative current": func() error {
			neg := int32(-1)
			_, err := client.ListChannelMemberGrants(ctx, connect.NewRequest(&conversationv1.ListChannelMemberGrantsRequest{
				ChannelId: "c1", Current: &neg,
			}))
			return err
		},
		"ListChannelMemberGrants zero page": func() error {
			zero := int32(0)
			_, err := client.ListChannelMemberGrants(ctx, connect.NewRequest(&conversationv1.ListChannelMemberGrantsRequest{
				ChannelId: "c1", PageSize: &zero,
			}))
			return err
		},
		"ListChannelMemberGrants invalid status": func() error {
			status := conversationv1.ChannelGrantStatus(99)
			_, err := client.ListChannelMemberGrants(ctx, connect.NewRequest(&conversationv1.ListChannelMemberGrantsRequest{
				ChannelId: "c1", Status: &status,
			}))
			return err
		},
		"DecideChannelMemberGrant missing id": func() error {
			_, err := client.DecideChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.DecideChannelMemberGrantRequest{ChannelId: "c1"}))
			return err
		},
		"RevokeChannelMemberGrant invalid reason": func() error {
			reason := conversationv1.ChannelMemberGrantRevokeReason(99)
			_, err := client.RevokeChannelMemberGrant(ctx, connect.NewRequest(&conversationv1.RevokeChannelMemberGrantRequest{
				ChannelId: "c1", Id: "g1", Reason: &reason,
			}))
			return err
		},
		"CreateChannelAgentGrant missing member": func() error {
			_, err := client.CreateChannelAgentGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelAgentGrantRequest{ChannelId: "c1"}))
			return err
		},
		"GetChannelAgentGrant missing channel": func() error {
			_, err := client.GetChannelAgentGrant(ctx, connect.NewRequest(&conversationv1.GetChannelAgentGrantRequest{Id: "g1"}))
			return err
		},
		"ListChannelAgentGrants oversized page": func() error {
			size := int32(101)
			_, err := client.ListChannelAgentGrants(ctx, connect.NewRequest(&conversationv1.ListChannelAgentGrantsRequest{
				ChannelId: "c1", PageSize: &size,
			}))
			return err
		},
		"DecideChannelAgentGrant missing id": func() error {
			_, err := client.DecideChannelAgentGrant(ctx, connect.NewRequest(&conversationv1.DecideChannelAgentGrantRequest{ChannelId: "c1"}))
			return err
		},
		"RevokeChannelAgentGrant invalid reason": func() error {
			reason := conversationv1.ChannelAgentGrantRevokeReason(99)
			_, err := client.RevokeChannelAgentGrant(ctx, connect.NewRequest(&conversationv1.RevokeChannelAgentGrantRequest{
				ChannelId: "c1", Id: "g1", Reason: &reason,
			}))
			return err
		},
		"CreateChannelCredentialGrant empty key": func() error {
			_, err := client.CreateChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelCredentialGrantRequest{
				AgentId: "a1", CredentialId: 1, Scope: conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_AGENT,
			}))
			return err
		},
		"CreateChannelCredentialGrant zero credential": func() error {
			_, err := client.CreateChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelCredentialGrantRequest{
				AgentId: "a1", Key: "K", Scope: conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_AGENT,
			}))
			return err
		},
		"CreateChannelCredentialGrant unspecified scope": func() error {
			_, err := client.CreateChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelCredentialGrantRequest{
				AgentId: "a1", Key: "K", CredentialId: 1,
			}))
			return err
		},
		"CreateChannelCredentialGrant invalid expiry": func() error {
			_, err := client.CreateChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.CreateChannelCredentialGrantRequest{
				AgentId: "a1", Key: "K", CredentialId: 1,
				Scope:     conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_CHANNEL,
				ChannelId: strPtr("c1"), ExpiresAt: &timestamppb.Timestamp{Seconds: 253402300800},
			}))
			return err
		},
		"ListChannelCredentialGrants invalid scope": func() error {
			scope := conversationv1.ChannelCredentialGrantScope(99)
			_, err := client.ListChannelCredentialGrants(ctx, connect.NewRequest(&conversationv1.ListChannelCredentialGrantsRequest{Scope: &scope}))
			return err
		},
		"ListChannelCredentialGrants negative current": func() error {
			neg := int32(-1)
			_, err := client.ListChannelCredentialGrants(ctx, connect.NewRequest(&conversationv1.ListChannelCredentialGrantsRequest{Current: &neg}))
			return err
		},
		"RevokeChannelCredentialGrant missing id": func() error {
			_, err := client.RevokeChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.RevokeChannelCredentialGrantRequest{}))
			return err
		},
		"ResolveChannelCredentialGrant missing id": func() error {
			_, err := client.ResolveChannelCredentialGrant(ctx, connect.NewRequest(&conversationv1.ResolveChannelCredentialGrantRequest{}))
			return err
		},
		"CreateChannelJob missing message": func() error {
			_, err := client.CreateChannelJob(ctx, connect.NewRequest(&conversationv1.CreateChannelJobRequest{
				ChannelId: "c1", MemberId: "m1",
			}))
			return err
		},
		"GetChannelJob missing id": func() error {
			_, err := client.GetChannelJob(ctx, connect.NewRequest(&conversationv1.GetChannelJobRequest{ChannelId: "c1"}))
			return err
		},
		"ListChannelJobs negative page": func() error {
			zero := int32(0)
			_, err := client.ListChannelJobs(ctx, connect.NewRequest(&conversationv1.ListChannelJobsRequest{
				ChannelId: "c1", PageSize: &zero,
			}))
			return err
		},
		"UpdateChannelJobStatus unspecified status": func() error {
			_, err := client.UpdateChannelJobStatus(ctx, connect.NewRequest(&conversationv1.UpdateChannelJobStatusRequest{
				ChannelId: "c1", Id: "j1",
			}))
			return err
		},
		"CancelChannelJob missing id": func() error {
			_, err := client.CancelChannelJob(ctx, connect.NewRequest(&conversationv1.CancelChannelJobRequest{ChannelId: "c1"}))
			return err
		},
		"AppendChannelAudit missing event": func() error {
			_, err := client.AppendChannelAudit(ctx, connect.NewRequest(&conversationv1.AppendChannelAuditRequest{
				ChannelId: "c1", TargetId: "m1",
			}))
			return err
		},
		"ListChannelAudit oversized page": func() error {
			size := int32(101)
			_, err := client.ListChannelAudit(ctx, connect.NewRequest(&conversationv1.ListChannelAuditRequest{
				ChannelId: "c1", PageSize: &size,
			}))
			return err
		},
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			connectErr := requireCode(t, call(), connect.CodeInvalidArgument)
			if strings.Contains(connectErr.Message(), "SQL") || strings.Contains(connectErr.Message(), "conversation/store") {
				t.Fatalf("invalid argument message leaks internals: %q", connectErr.Message())
			}
		})
	}
}
