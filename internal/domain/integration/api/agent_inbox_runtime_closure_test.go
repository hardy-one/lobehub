package api_test

import (
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/messengerlink"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestAgentInboxRuntimeJoinWakeDigestQuotaAndLinkToken(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertAgent(t, "agt_inbox", "alice", nil, "public")
	insertAgent(t, "agt_bob", "bob", nil, "public")
	insertTopic(t, "tpc_inbox", "alice", "agt_inbox", nil)
	now := time.Now().UTC().Truncate(time.Microsecond)
	future := now.Add(time.Minute)
	clockNow := now
	clock := func() time.Time { return clockNow }
	ctx := testContext(t)
	env := redistest.NewEnv(t)
	linkStore := messengerlink.New(env.Manager, messengerlink.WithClock(clock))
	opts := []api.HandlerOption{
		api.WithSecretCipher(testCipher(t)),
		api.WithClock(clock),
		api.WithMessengerLinkTokenStore(linkStore),
	}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)

	const (
		accountID = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
		inboxOne  = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
		inboxTwo  = "cccccccc-cccc-cccc-cccc-cccccccccccc"
		mailOne   = "dddddddd-dddd-dddd-dddd-dddddddddddd"
		mailTwo   = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee"
	)
	insertAgentAccount(t, accountID, "agt_inbox", "alice", nil)
	// Mail row joined into the inbox entry.
	execSQL(t, `INSERT INTO agent_mails (
			id, agent_id, user_id, account_id, direction, provider, provider_message_id,
			message_id, thread_key, from_address, "to", reply_to, subject, text,
			attachments, codes, delivered_at, accessed_at, created_at, updated_at
		) VALUES (
			$1::uuid, 'agt_inbox', 'alice', $2::uuid, 'inbound', 'lobe-mail', 'prov-1',
			'<msg-1>', 'thr-1', 'sender@example.com',
			'[{"address":"agent@example.com"}]'::jsonb,
			'[{"address":"reply@example.com","name":"Reply"}]'::jsonb,
			'Hello', 'Body text',
			'[{"index":0,"filename":"a.txt","contentType":"text/plain","size":12}]'::jsonb,
			'["123456"]'::jsonb, $3, $3, $3, $3)`,
		mailOne, accountID, now)
	execSQL(t, `INSERT INTO agent_inbox_messages (
			id, agent_id, user_id, account_id, source_type, source_id, sender,
			title, preview, thread_key, received_at, accessed_at, created_at, updated_at
		) VALUES ($1::uuid, 'agt_inbox', 'alice', $2::uuid, 'mail', $3::uuid,
			'sender@example.com', 'Hello', 'Body', 'thr-1', $4, $4, $4, $4)`,
		inboxOne, accountID, mailOne, now)
	execSQL(t, `INSERT INTO agent_mails (
			id, agent_id, user_id, account_id, direction, provider, provider_message_id,
			from_address, "to", subject, text, delivered_at, accessed_at, created_at, updated_at
		) VALUES ($1::uuid, 'agt_inbox', 'alice', $2::uuid, 'inbound', 'lobe-mail', 'prov-2',
			'second@example.com', '[]'::jsonb, 'Second', 'Second body', $3, $3, $3, $3)`,
		mailTwo, accountID, future)
	execSQL(t, `INSERT INTO agent_inbox_messages (
			id, agent_id, user_id, account_id, source_type, source_id, sender,
			title, preview, received_at, accessed_at, created_at, updated_at
		) VALUES ($1::uuid, 'agt_inbox', 'alice', $2::uuid, 'mail', $3::uuid,
			'second@example.com', 'Second', 'Second body', $4, $4, $4, $4)`,
		inboxTwo, accountID, mailTwo, future)

	entry, err := alice.agentInbox.GetInboxEntry(ctx, connect.NewRequest(
		&integrationv1.GetInboxEntryRequest{Id: inboxOne}))
	if err != nil {
		t.Fatalf("GetInboxEntry: %v", err)
	}
	got := entry.Msg.GetEntry()
	if got.GetId() != inboxOne || got.GetFrom() != "sender@example.com" ||
		got.GetSubject() != "Hello" || got.GetText() != "Body text" ||
		got.GetTo() != "agent@example.com" || got.GetMessageId() != "<msg-1>" ||
		got.GetProviderMessageId() != "prov-1" || len(got.GetReplyTo()) != 1 ||
		got.GetReplyTo()[0].GetAddress() != "reply@example.com" ||
		got.GetReplyTo()[0].GetName() != "Reply" ||
		len(got.GetAttachments()) != 1 || got.GetAttachments()[0].GetFilename() != "a.txt" ||
		len(got.GetCodes()) != 1 || got.GetCodes()[0] != "123456" {
		t.Fatalf("joined entry = %#v", got)
	}
	_, err = bob.agentInbox.GetInboxEntry(ctx, connect.NewRequest(
		&integrationv1.GetInboxEntryRequest{Id: inboxOne}))
	requireCode(t, err, connect.CodeNotFound)

	// Joined list page respects cursor and newest-first ordering.
	listOne, err := alice.agentInbox.ListInboxEntries(ctx, connect.NewRequest(
		&integrationv1.ListInboxEntriesRequest{Limit: int32Ptr(1)}))
	if err != nil || len(listOne.Msg.GetItems()) != 1 || listOne.Msg.GetNextCursor() == nil ||
		listOne.Msg.GetItems()[0].GetId() != inboxTwo ||
		listOne.Msg.GetItems()[0].GetText() != "Second body" {
		t.Fatalf("ListInboxEntries page1 = (%v, %v)", listOne, err)
	}
	listTwo, err := alice.agentInbox.ListInboxEntries(ctx, connect.NewRequest(
		&integrationv1.ListInboxEntriesRequest{
			Limit: int32Ptr(1),
			Before: &integrationv1.InboxCursor{
				Id:         listOne.Msg.GetNextCursor().GetId(),
				ReceivedAt: listOne.Msg.GetNextCursor().GetReceivedAt(),
			},
		}))
	if err != nil || len(listTwo.Msg.GetItems()) != 1 ||
		listTwo.Msg.GetItems()[0].GetId() != inboxOne || listTwo.Msg.GetNextCursor() != nil {
		t.Fatalf("ListInboxEntries page2 = (%v, %v)", listTwo, err)
	}

	// Wake claim lease, release, mark woken + wait consumed.
	claimed, err := alice.agentInbox.ClaimInboxWake(ctx, connect.NewRequest(
		&integrationv1.ClaimInboxWakeRequest{Id: inboxOne}))
	if err != nil || !claimed.Msg.GetClaimed() {
		t.Fatalf("first ClaimInboxWake = (%v, %v)", claimed, err)
	}
	again, err := alice.agentInbox.ClaimInboxWake(ctx, connect.NewRequest(
		&integrationv1.ClaimInboxWakeRequest{Id: inboxOne}))
	if err != nil || again.Msg.GetClaimed() {
		t.Fatalf("second live ClaimInboxWake = (%v, %v)", again, err)
	}
	released, err := alice.agentInbox.ReleaseInboxWake(ctx, connect.NewRequest(
		&integrationv1.ReleaseInboxWakeRequest{Id: inboxOne}))
	if err != nil || !released.Msg.GetReleased() {
		t.Fatalf("ReleaseInboxWake = (%v, %v)", released, err)
	}
	reclaimed, err := alice.agentInbox.ClaimInboxWake(ctx, connect.NewRequest(
		&integrationv1.ClaimInboxWakeRequest{Id: inboxOne}))
	if err != nil || !reclaimed.Msg.GetClaimed() {
		t.Fatalf("re-ClaimInboxWake = (%v, %v)", reclaimed, err)
	}
	// An expired lease (10 min) can be taken over by another wake.
	execSQL(t, `UPDATE agent_inbox_messages SET wake_claimed_at = $1 WHERE id = $2::uuid`,
		now.Add(-11*time.Minute), inboxTwo)
	expiredClaim, err := alice.agentInbox.ClaimInboxWake(ctx, connect.NewRequest(
		&integrationv1.ClaimInboxWakeRequest{Id: inboxTwo}))
	if err != nil || !expiredClaim.Msg.GetClaimed() {
		t.Fatalf("expired lease ClaimInboxWake = (%v, %v)", expiredClaim, err)
	}
	woken, err := alice.agentInbox.MarkInboxWoken(ctx, connect.NewRequest(
		&integrationv1.MarkInboxWokenRequest{Id: inboxOne, TopicId: strPtr("tpc_inbox")}))
	if err != nil || woken.Msg.GetMessage().GetReadAt() == nil ||
		woken.Msg.GetMessage().GetTopicId() != "tpc_inbox" {
		t.Fatalf("MarkInboxWoken = (%v, %v)", woken, err)
	}
	readClaim, err := alice.agentInbox.ClaimInboxWake(ctx, connect.NewRequest(
		&integrationv1.ClaimInboxWakeRequest{Id: inboxOne}))
	if err != nil || readClaim.Msg.GetClaimed() {
		t.Fatalf("ClaimInboxWake on read item = (%v, %v)", readClaim, err)
	}
	waitConsumed, err := alice.agentInbox.MarkInboxWaitConsumed(ctx, connect.NewRequest(
		&integrationv1.MarkInboxWaitConsumedRequest{Id: inboxOne, OperationId: "op-1"}))
	if err != nil || !waitConsumed.Msg.GetUpdated() {
		t.Fatalf("MarkInboxWaitConsumed = (%v, %v)", waitConsumed, err)
	}
	rawWait := queryString(t, `SELECT wait_consumed_by::text FROM agent_inbox_messages WHERE id = $1::uuid`, inboxOne)
	if !strings.Contains(rawWait, `"op-1"`) {
		t.Fatalf("wait_consumed_by = %s", rawWait)
	}

	// Digest claims only unread deferred mail items of the account oldest-first.
	const (
		accountDigest = "11111111-1111-1111-1111-111111111111"
		mailDigest1   = "12121212-1212-1212-1212-121212121212"
		mailDigest2   = "13131313-1313-1313-1313-131313131313"
		mailDigest3   = "14141414-1414-1414-1414-141414141414"
		inboxDigest1  = "15151515-1515-1515-1515-151515151515"
		inboxDigest2  = "16161616-1616-1616-1616-161616161616"
		inboxDigest3  = "17171717-1717-1717-1717-171717171717"
		signalDefer1  = "18181818-1818-1818-1818-181818181818"
		signalDefer2  = "19191919-1919-1919-1919-191919191919"
		signalWake    = "20202020-2020-2020-2020-202020202020"
	)
	insertAgentAccount(t, accountDigest, "agt_inbox", "alice", nil)
	for _, item := range []struct {
		mailID, signalID, outcome string
	}{
		{mailDigest1, signalDefer1, "defer"},
		{mailDigest2, signalDefer2, "defer"},
		{mailDigest3, signalWake, "wake"},
	} {
		insertSignal(t, item.signalID, "alice", nil, strPtr("agt_inbox"), strPtr(accountDigest))
		execSQL(t, `INSERT INTO signal_decisions (
				signal_id, agent_id, user_id, scope_key, pipeline_version, outcome, verdicts
			) VALUES ($1::uuid, 'agt_inbox', 'alice', $2, 'v1', $3, '[]'::jsonb)`,
			item.signalID, "agent-mail:"+accountDigest, item.outcome)
		execSQL(t, `INSERT INTO agent_mails (
				id, agent_id, user_id, account_id, signal_id, direction, provider,
				provider_message_id, from_address, subject, text, delivered_at,
				accessed_at, created_at, updated_at
			) VALUES ($1::uuid, 'agt_inbox', 'alice', $2::uuid, $3::uuid, 'inbound',
				'lobe-mail', $4, 'digest@example.com', $5, 'Digest body', $6, $6, $6, $6)`,
			item.mailID, accountDigest, item.signalID, "prov-"+item.mailID,
			"Subject "+item.mailID[:4], now.Add(time.Duration(len(item.mailID))*time.Second))
	}
	for index, pair := range [][2]string{
		{inboxDigest1, mailDigest1},
		{inboxDigest2, mailDigest2},
		{inboxDigest3, mailDigest3},
	} {
		execSQL(t, `INSERT INTO agent_inbox_messages (
				id, agent_id, user_id, account_id, source_type, source_id, sender,
				title, preview, received_at, accessed_at, created_at, updated_at
			) VALUES ($1::uuid, 'agt_inbox', 'alice', $2::uuid, 'mail', $3::uuid,
				'04digest@example.com', $4, 'Digest body', $5, $5, $5, $5)`,
			pair[0], accountDigest, pair[1], "Subject "+pair[1][:4],
			now.Add(time.Duration(index+1)*time.Second))
	}
	digestPage, err := alice.agentInbox.ClaimInboxDigest(ctx, connect.NewRequest(
		&integrationv1.ClaimInboxDigestRequest{AccountId: accountDigest, Limit: int32Ptr(1)}))
	if err != nil || len(digestPage.Msg.GetItems()) != 1 ||
		digestPage.Msg.GetItems()[0].GetId() != inboxDigest1 ||
		digestPage.Msg.GetItems()[0].GetText() != "Digest body" {
		t.Fatalf("ClaimInboxDigest page1 = (%v, %v)", digestPage, err)
	}
	digestAll, err := alice.agentInbox.ClaimInboxDigest(ctx, connect.NewRequest(
		&integrationv1.ClaimInboxDigestRequest{AccountId: accountDigest}))
	if err != nil || len(digestAll.Msg.GetItems()) != 1 ||
		digestAll.Msg.GetItems()[0].GetId() != inboxDigest2 {
		t.Fatalf("ClaimInboxDigest page2 = (%v, %v)", digestAll, err)
	}
	digestEmpty, err := alice.agentInbox.ClaimInboxDigest(ctx, connect.NewRequest(
		&integrationv1.ClaimInboxDigestRequest{AccountId: accountDigest}))
	if err != nil || len(digestEmpty.Msg.GetItems()) != 0 {
		t.Fatalf("ClaimInboxDigest empty = (%v, %v)", digestEmpty, err)
	}

	// Quota: 5 per sender per hour and 30 per account per hour.
	const accountQuota = "21212121-2121-2121-2121-212121212121"
	insertAgentAccount(t, accountQuota, "agt_inbox", "alice", nil)
	for index := 0; index < 6; index++ {
		execSQL(t, `INSERT INTO agent_inbox_messages (
				agent_id, user_id, account_id, source_type, source_id, sender, received_at,
				accessed_at, created_at, updated_at
			) VALUES ('agt_inbox', 'alice', $1::uuid, 'mail', gen_random_uuid(),
				'quota@example.com', $2, $2, $2, $2)`, accountQuota, now.Add(time.Duration(index)*time.Second))
	}
	quota, err := alice.agentInbox.CheckInboxWakeQuota(ctx, connect.NewRequest(
		&integrationv1.CheckInboxWakeQuotaRequest{AccountId: accountQuota, From: strPtr("quota@example.com")}))
	if err != nil || !quota.Msg.GetOverBudget() || quota.Msg.GetSenderCount() != 6 ||
		quota.Msg.GetAccountCount() != 6 || quota.Msg.GetPerSenderLimit() != 5 ||
		quota.Msg.GetPerAccountLimit() != 30 || quota.Msg.GetWindowMs() != 3600000 {
		t.Fatalf("sender quota = (%v, %v)", quota, err)
	}
	underQuota, err := alice.agentInbox.CheckInboxWakeQuota(ctx, connect.NewRequest(
		&integrationv1.CheckInboxWakeQuotaRequest{AccountId: accountQuota, From: strPtr("other@example.com")}))
	if err != nil || underQuota.Msg.GetOverBudget() || underQuota.Msg.GetSenderCount() != 0 ||
		underQuota.Msg.GetAccountCount() != 6 {
		t.Fatalf("other sender quota = (%v, %v)", underQuota, err)
	}
	for index := 0; index < 25; index++ {
		execSQL(t, `INSERT INTO agent_inbox_messages (
				agent_id, user_id, account_id, source_type, source_id, sender, received_at,
				accessed_at, created_at, updated_at
			) VALUES ('agt_inbox', 'alice', $1::uuid, 'mail', gen_random_uuid(),
				'bulk@example.com', $2, $2, $2, $2)`, accountQuota, now.Add(time.Duration(index)*time.Second))
	}
	accountOver, err := alice.agentInbox.CheckInboxWakeQuota(ctx, connect.NewRequest(
		&integrationv1.CheckInboxWakeQuotaRequest{AccountId: accountQuota}))
	if err != nil || !accountOver.Msg.GetOverBudget() || accountOver.Msg.GetAccountCount() != 31 {
		t.Fatalf("account quota = (%v, %v)", accountOver, err)
	}

	// Messenger link token Redis flow (issue/reuse/peek/consume/marker).
	issueInput := &integrationv1.IssueMessengerLinkTokenRequest{
		Platform:         "telegram",
		PlatformUserId:   "tg-user-1",
		PlatformUsername: strPtr("alice"),
		TenantId:         strPtr("tenant-1"),
		TenantName:       strPtr("Acme"),
	}
	issued, err := alice.messengerLink.IssueMessengerLinkToken(ctx, connect.NewRequest(issueInput))
	if err != nil || len(issued.Msg.GetToken()) != 32 ||
		issued.Msg.GetPayload().GetPlatformUserId() != "tg-user-1" ||
		issued.Msg.GetPayload().GetPlatformUsername() != "alice" ||
		issued.Msg.GetPayload().GetTenantId() != "tenant-1" ||
		issued.Msg.GetPayload().GetTenantName() != "Acme" ||
		issued.Msg.GetPayload().GetCreatedAt() != clockNow.UnixMilli() {
		t.Fatalf("IssueMessengerLinkToken = (%v, %v)", issued, err)
	}
	token := issued.Msg.GetToken()
	reused, err := alice.messengerLink.IssueMessengerLinkToken(ctx, connect.NewRequest(issueInput))
	if err != nil || reused.Msg.GetToken() != token {
		t.Fatalf("reused link token = (%v, %v)", reused, err)
	}
	peeked, err := alice.messengerLink.PeekMessengerLinkToken(ctx, connect.NewRequest(
		&integrationv1.PeekMessengerLinkTokenRequest{Token: token}))
	if err != nil || peeked.Msg.GetPayload().GetPlatformUserId() != "tg-user-1" {
		t.Fatalf("PeekMessengerLinkToken = (%v, %v)", peeked, err)
	}
	consumed, err := alice.messengerLink.ConsumeMessengerLinkToken(ctx, connect.NewRequest(
		&integrationv1.ConsumeMessengerLinkTokenRequest{Token: token}))
	if err != nil || consumed.Msg.GetPayload().GetPlatformUserId() != "tg-user-1" ||
		consumed.Msg.GetConsumed().GetPlatform() != "telegram" ||
		consumed.Msg.GetConsumed().GetTenantId() != "tenant-1" ||
		consumed.Msg.GetConsumed().GetConsumedAt() != clockNow.UnixMilli() {
		t.Fatalf("ConsumeMessengerLinkToken = (%v, %v)", consumed, err)
	}
	secondConsume, err := alice.messengerLink.ConsumeMessengerLinkToken(ctx, connect.NewRequest(
		&integrationv1.ConsumeMessengerLinkTokenRequest{Token: token}))
	if err != nil || secondConsume.Msg.GetPayload() != nil || secondConsume.Msg.GetConsumed() != nil {
		t.Fatalf("second ConsumeMessengerLinkToken = (%v, %v)", secondConsume, err)
	}
	marker, err := alice.messengerLink.PeekConsumedMessengerLinkToken(ctx, connect.NewRequest(
		&integrationv1.PeekConsumedMessengerLinkTokenRequest{Token: token}))
	if err != nil || marker.Msg.GetConsumed().GetPlatform() != "telegram" ||
		marker.Msg.GetConsumed().GetTenantId() != "tenant-1" {
		t.Fatalf("PeekConsumedMessengerLinkToken = (%v, %v)", marker, err)
	}
	_, err = alice.messengerLink.IssueMessengerLinkToken(ctx, connect.NewRequest(
		&integrationv1.IssueMessengerLinkTokenRequest{Platform: "", PlatformUserId: "u"}))
	requireCode(t, err, connect.CodeInvalidArgument)
	noStore := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), api.WithSecretCipher(testCipher(t)))
	_, err = noStore.messengerLink.IssueMessengerLinkToken(ctx, connect.NewRequest(issueInput))
	requireCode(t, err, connect.CodeFailedPrecondition)

}
