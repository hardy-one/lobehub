package api_test

import (
	"testing"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func TestChannelOpsHandlerJobsLifecycleCancelAndAuditFlow(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertAgent(t, "agt_ops", "alice", nil, "private")
	ctx := channelOpsTestContext(t)
	chanAlice := startChannelServerForUser(t, testDB, "alice", "")
	alice := startChannelOpsServerForUser(t, testDB, "alice", "")
	bob := startChannelOpsServerForUser(t, testDB, "bob", "")
	carol := startChannelOpsServerForUser(t, testDB, "carol", "")
	ch := createChannelForTest(t, chanAlice, &conversationv1.ChannelCreateInput{Title: "Jobs"})
	bobMember := addAPIOpsUserMember(t, chanAlice, ch.GetId(), "bob", conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER)
	agentMember := addAPIOpsAgentMember(t, chanAlice, ch.GetId(), "agt_ops", "OpsBot")
	aliceMember := memberByUserForTest(t, chanAlice, ch.GetId(), "alice")
	m1 := createChannelMessageForTest(t, chanAlice, ch.GetId(), &conversationv1.ChannelMessageCreateInput{Content: "one"})
	m2 := createChannelMessageForTest(t, chanAlice, ch.GetId(), &conversationv1.ChannelMessageCreateInput{Content: "two"})
	m3 := createChannelMessageForTest(t, chanAlice, ch.GetId(), &conversationv1.ChannelMessageCreateInput{Content: "three"})

	created, err := alice.CreateChannelJob(ctx, connect.NewRequest(&conversationv1.CreateChannelJobRequest{
		ChannelId: ch.GetId(), MemberId: agentMember.GetId(), MessageId: m1.GetId(),
		DeviceId: strPtr("dev_1"), WorkingDirectory: strPtr("/work/"),
		Manifest:        mustStruct(t, map[string]any{"requestMessageIds": []any{m1.GetId()}}),
		ExecutionConfig: mustStruct(t, map[string]any{"model": "gpt"}),
		Wake:            mustStruct(t, map[string]any{"kind": "mention"}),
		Ask:             mustStruct(t, map[string]any{"question": "ok?"}),
	}))
	if err != nil {
		t.Fatalf("CreateChannelJob: %v", err)
	}
	job1 := created.Msg.GetJob()
	if job1.GetId() == "" || job1.GetChannelId() != ch.GetId() || job1.GetMemberId() != agentMember.GetId() ||
		job1.GetMessageId() != m1.GetId() || job1.GetRequesterMemberId() != aliceMember.GetId() ||
		job1.GetDeliveryKey() != "initial" ||
		job1.GetStatus() != conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_QUEUED ||
		job1.GetWorkingDirectory() != "/work" || job1.GetDeviceId() != "dev_1" ||
		job1.GetManifest().AsMap()["requestMessageIds"] == nil ||
		job1.GetExecutionConfig().AsMap()["model"] != "gpt" ||
		job1.GetWake().AsMap()["kind"] != "mention" ||
		job1.GetAsk().AsMap()["question"] != "ok?" ||
		job1.GetVersion() <= 0 || job1.GetWriterHeld() || job1.GetPublicationRevoked() {
		t.Fatalf("unexpected job1: %v", job1)
	}
	requireAlreadyExists(t, func() error {
		_, err := alice.CreateChannelJob(ctx, connect.NewRequest(&conversationv1.CreateChannelJobRequest{
			ChannelId: ch.GetId(), MemberId: agentMember.GetId(), MessageId: m1.GetId(),
		}))
		return err
	})
	requireCode(t, func() error {
		_, err := alice.CreateChannelJob(ctx, connect.NewRequest(&conversationv1.CreateChannelJobRequest{
			ChannelId: ch.GetId(), MemberId: bobMember.GetId(), MessageId: m1.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.CreateChannelJob(ctx, connect.NewRequest(&conversationv1.CreateChannelJobRequest{
			ChannelId: ch.GetId(), MemberId: agentMember.GetId(), MessageId: "00000000-0000-0000-0000-000000000099",
		}))
		return err
	}(), connect.CodeNotFound)

	job2Resp, err := bob.CreateChannelJob(ctx, connect.NewRequest(&conversationv1.CreateChannelJobRequest{
		ChannelId: ch.GetId(), MemberId: agentMember.GetId(), MessageId: m2.GetId(),
	}))
	if err != nil || job2Resp.Msg.GetJob().GetRequesterMemberId() != bobMember.GetId() {
		t.Fatalf("bob CreateChannelJob = %v, %v", job2Resp, err)
	}
	job2 := job2Resp.Msg.GetJob()
	job3Resp, err := alice.CreateChannelJob(ctx, connect.NewRequest(&conversationv1.CreateChannelJobRequest{
		ChannelId: ch.GetId(), MemberId: agentMember.GetId(), MessageId: m3.GetId(),
	}))
	if err != nil {
		t.Fatalf("alice CreateChannelJob job3: %v", err)
	}
	job3 := job3Resp.Msg.GetJob()

	if got, err := bob.GetChannelJob(ctx, connect.NewRequest(&conversationv1.GetChannelJobRequest{
		ChannelId: ch.GetId(), Id: job1.GetId(),
	})); err != nil || got.Msg.GetJob().GetId() != job1.GetId() {
		t.Fatalf("bob GetChannelJob = %v, %v", got, err)
	}
	requireCode(t, func() error {
		_, err := carol.GetChannelJob(ctx, connect.NewRequest(&conversationv1.GetChannelJobRequest{
			ChannelId: ch.GetId(), Id: job1.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := carol.ListChannelJobs(ctx, connect.NewRequest(&conversationv1.ListChannelJobsRequest{ChannelId: ch.GetId()}))
		return err
	}(), connect.CodeNotFound)
	all, err := bob.ListChannelJobs(ctx, connect.NewRequest(&conversationv1.ListChannelJobsRequest{ChannelId: ch.GetId()}))
	if err != nil || all.Msg.GetTotal() != 3 || len(all.Msg.GetItems()) != 3 {
		t.Fatalf("ListChannelJobs all = %v, %v", all, err)
	}
	statusQueued := conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_QUEUED
	filtered, err := bob.ListChannelJobs(ctx, connect.NewRequest(&conversationv1.ListChannelJobsRequest{
		ChannelId: ch.GetId(), Status: &statusQueued, MemberId: strPtr(agentMember.GetId()),
		RequesterMemberId: strPtr(bobMember.GetId()),
	}))
	if err != nil || filtered.Msg.GetTotal() != 1 || filtered.Msg.GetItems()[0].GetId() != job2.GetId() {
		t.Fatalf("ListChannelJobs filtered = %v, %v", filtered, err)
	}
	page, err := bob.ListChannelJobs(ctx, connect.NewRequest(&conversationv1.ListChannelJobsRequest{
		ChannelId: ch.GetId(), Current: int32Ptr(1), PageSize: int32Ptr(2),
	}))
	if err != nil || page.Msg.GetTotal() != 3 || len(page.Msg.GetItems()) != 1 {
		t.Fatalf("ListChannelJobs page = %v, %v", page, err)
	}

	// Permissions and terminal transitions.
	requireCode(t, func() error {
		_, err := bob.UpdateChannelJobStatus(ctx, connect.NewRequest(&conversationv1.UpdateChannelJobStatusRequest{
			ChannelId: ch.GetId(), Id: job1.GetId(), Status: conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_RUNNING,
		}))
		return err
	}(), connect.CodePermissionDenied)
	blockedCode := conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_DEVICE_OFFLINE
	running, err := alice.UpdateChannelJobStatus(ctx, connect.NewRequest(&conversationv1.UpdateChannelJobStatusRequest{
		ChannelId: ch.GetId(), Id: job1.GetId(), Status: conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_RUNNING,
		BlockedReason: strPtr("device offline"), BlockedCode: &blockedCode,
	}))
	if err != nil || running.Msg.GetJob().GetStatus() != conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_RUNNING ||
		running.Msg.GetJob().GetClaimedAt() == nil || running.Msg.GetJob().GetBlockedReason() != "device offline" ||
		running.Msg.GetJob().GetBlockedCode() != conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_DEVICE_OFFLINE ||
		running.Msg.GetJob().GetVersion() == job1.GetVersion() {
		t.Fatalf("UpdateChannelJobStatus running = %v, %v", running, err)
	}
	completed, err := alice.UpdateChannelJobStatus(ctx, connect.NewRequest(&conversationv1.UpdateChannelJobStatusRequest{
		ChannelId: ch.GetId(), Id: job1.GetId(), Status: conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_COMPLETED,
	}))
	if err != nil || completed.Msg.GetJob().GetStatus() != conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_COMPLETED ||
		completed.Msg.GetJob().GetBlockedReason() != "device offline" {
		t.Fatalf("UpdateChannelJobStatus completed = %v, %v", completed, err)
	}
	requireCode(t, func() error {
		_, err := alice.UpdateChannelJobStatus(ctx, connect.NewRequest(&conversationv1.UpdateChannelJobStatusRequest{
			ChannelId: ch.GetId(), Id: job1.GetId(), Status: conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_RUNNING,
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	requireCode(t, func() error {
		_, err := alice.CancelChannelJob(ctx, connect.NewRequest(&conversationv1.CancelChannelJobRequest{
			ChannelId: ch.GetId(), Id: job1.GetId(),
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	requireCode(t, func() error {
		_, err := alice.UpdateChannelJobStatus(ctx, connect.NewRequest(&conversationv1.UpdateChannelJobStatusRequest{
			ChannelId: ch.GetId(), Id: job3.GetId(), Status: conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_COMPLETED,
			BlockedReason: strPtr("x"),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	badCode := conversationv1.ChannelJobBlockCode(99)
	requireCode(t, func() error {
		_, err := alice.UpdateChannelJobStatus(ctx, connect.NewRequest(&conversationv1.UpdateChannelJobStatusRequest{
			ChannelId: ch.GetId(), Id: job3.GetId(), Status: conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_QUEUED,
			BlockedCode: &badCode,
		}))
		return err
	}(), connect.CodeInvalidArgument)

	// Bob cancels his own running job; Alice cancels her queued job.
	job2Running, err := bob.UpdateChannelJobStatus(ctx, connect.NewRequest(&conversationv1.UpdateChannelJobStatusRequest{
		ChannelId: ch.GetId(), Id: job2.GetId(), Status: conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_RUNNING,
	}))
	if err != nil || job2Running.Msg.GetJob().GetStatus() != conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_RUNNING {
		t.Fatalf("bob start job2 = %v, %v", job2Running, err)
	}
	cancelledBob, err := bob.CancelChannelJob(ctx, connect.NewRequest(&conversationv1.CancelChannelJobRequest{
		ChannelId: ch.GetId(), Id: job2.GetId(),
	}))
	if err != nil || cancelledBob.Msg.GetJob().GetStatus() != conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_CANCELLED ||
		!cancelledBob.Msg.GetJob().GetPublicationRevoked() {
		t.Fatalf("bob CancelChannelJob = %v, %v", cancelledBob, err)
	}
	cancelledAgain, err := bob.CancelChannelJob(ctx, connect.NewRequest(&conversationv1.CancelChannelJobRequest{
		ChannelId: ch.GetId(), Id: job2.GetId(),
	}))
	if err != nil || cancelledAgain.Msg.GetJob().GetStatus() != conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_CANCELLED ||
		cancelledAgain.Msg.GetJob().GetVersion() != cancelledBob.Msg.GetJob().GetVersion() {
		t.Fatalf("bob CancelChannelJob idempotent = %v, %v", cancelledAgain, err)
	}
	requireCode(t, func() error {
		_, err := bob.CancelChannelJob(ctx, connect.NewRequest(&conversationv1.CancelChannelJobRequest{
			ChannelId: ch.GetId(), Id: job3.GetId(),
		}))
		return err
	}(), connect.CodePermissionDenied)
	cancelledAlice, err := alice.CancelChannelJob(ctx, connect.NewRequest(&conversationv1.CancelChannelJobRequest{
		ChannelId: ch.GetId(), Id: job3.GetId(),
	}))
	if err != nil || cancelledAlice.Msg.GetJob().GetStatus() != conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_CANCELLED ||
		!cancelledAlice.Msg.GetJob().GetPublicationRevoked() {
		t.Fatalf("alice CancelChannelJob = %v, %v", cancelledAlice, err)
	}
	requireCode(t, func() error {
		_, err := alice.GetChannelJob(ctx, connect.NewRequest(&conversationv1.GetChannelJobRequest{
			ChannelId: ch.GetId(), Id: "00000000-0000-0000-0000-000000000099",
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.UpdateChannelJobStatus(ctx, connect.NewRequest(&conversationv1.UpdateChannelJobStatusRequest{
			ChannelId: ch.GetId(), Id: "00000000-0000-0000-0000-000000000099",
			Status: conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_RUNNING,
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.CancelChannelJob(ctx, connect.NewRequest(&conversationv1.CancelChannelJobRequest{
			ChannelId: ch.GetId(), Id: "00000000-0000-0000-0000-000000000099",
		}))
		return err
	}(), connect.CodeNotFound)

	// Audit append/query.
	audit1Resp, err := alice.AppendChannelAudit(ctx, connect.NewRequest(&conversationv1.AppendChannelAuditRequest{
		ChannelId: ch.GetId(), Event: "routing_decided", TargetId: m1.GetId(),
		Details: mustStruct(t, map[string]any{"rule": "mention", "score": 1.0, "flags": []any{"named"}}),
	}))
	if err != nil {
		t.Fatalf("AppendChannelAudit: %v", err)
	}
	audit1 := audit1Resp.Msg.GetAudit()
	if audit1.GetId() == "" || audit1.GetChannelId() != ch.GetId() || audit1.GetEvent() != "routing_decided" ||
		audit1.GetTargetId() != m1.GetId() || audit1.GetDetails().AsMap()["rule"] != "mention" ||
		audit1.GetCreatedAt() == nil {
		t.Fatalf("unexpected audit1: %v", audit1)
	}
	audit2Resp, err := alice.AppendChannelAudit(ctx, connect.NewRequest(&conversationv1.AppendChannelAuditRequest{
		ChannelId: ch.GetId(), Event: "run_claimed", TargetId: job1.GetId(),
	}))
	if err != nil || audit2Resp.Msg.GetAudit().GetDetails() == nil || len(audit2Resp.Msg.GetAudit().GetDetails().AsMap()) != 0 {
		t.Fatalf("AppendChannelAudit default details = %v, %v", audit2Resp, err)
	}
	audit2 := audit2Resp.Msg.GetAudit()
	requireCode(t, func() error {
		_, err := bob.AppendChannelAudit(ctx, connect.NewRequest(&conversationv1.AppendChannelAuditRequest{
			ChannelId: ch.GetId(), Event: "hack", TargetId: m1.GetId(),
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := carol.AppendChannelAudit(ctx, connect.NewRequest(&conversationv1.AppendChannelAuditRequest{
			ChannelId: ch.GetId(), Event: "hack", TargetId: m1.GetId(),
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.AppendChannelAudit(ctx, connect.NewRequest(&conversationv1.AppendChannelAuditRequest{
			ChannelId: ch.GetId(), Event: " ", TargetId: m1.GetId(),
		}))
		return err
	}(), connect.CodeInvalidArgument)
	requireCode(t, func() error {
		_, err := alice.AppendChannelAudit(ctx, connect.NewRequest(&conversationv1.AppendChannelAuditRequest{
			ChannelId: ch.GetId(), Event: "x", TargetId: " ",
		}))
		return err
	}(), connect.CodeInvalidArgument)
	auditAll, err := bob.ListChannelAudit(ctx, connect.NewRequest(&conversationv1.ListChannelAuditRequest{ChannelId: ch.GetId()}))
	if err != nil || auditAll.Msg.GetTotal() != 2 || len(auditAll.Msg.GetItems()) != 2 {
		t.Fatalf("ListChannelAudit = %v, %v", auditAll, err)
	}
	auditEvent, err := bob.ListChannelAudit(ctx, connect.NewRequest(&conversationv1.ListChannelAuditRequest{
		ChannelId: ch.GetId(), Event: strPtr("routing_decided"),
	}))
	if err != nil || auditEvent.Msg.GetTotal() != 1 || auditEvent.Msg.GetItems()[0].GetId() != audit1.GetId() {
		t.Fatalf("ListChannelAudit event = %v, %v", auditEvent, err)
	}
	auditTarget, err := bob.ListChannelAudit(ctx, connect.NewRequest(&conversationv1.ListChannelAuditRequest{
		ChannelId: ch.GetId(), TargetId: strPtr(job1.GetId()),
	}))
	if err != nil || auditTarget.Msg.GetTotal() != 1 || auditTarget.Msg.GetItems()[0].GetId() != audit2.GetId() {
		t.Fatalf("ListChannelAudit target = %v, %v", auditTarget, err)
	}
	auditPage, err := bob.ListChannelAudit(ctx, connect.NewRequest(&conversationv1.ListChannelAuditRequest{
		ChannelId: ch.GetId(), Current: int32Ptr(1), PageSize: int32Ptr(1),
	}))
	if err != nil || auditPage.Msg.GetTotal() != 2 || len(auditPage.Msg.GetItems()) != 1 {
		t.Fatalf("ListChannelAudit page = %v, %v", auditPage, err)
	}
	requireCode(t, func() error {
		_, err := carol.ListChannelAudit(ctx, connect.NewRequest(&conversationv1.ListChannelAuditRequest{ChannelId: ch.GetId()}))
		return err
	}(), connect.CodeNotFound)
}
