package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

func mustGenericWebhookInput(agentID, name string) store.CreateInboundWebhookInput {
	return store.CreateInboundWebhookInput{
		Kind: "generic", AgentID: agentID, Name: strPtr(name), Status: "active",
		SecretCiphertext: strPtr("cipher-generic"),
		Verification:     map[string]any{"scheme": "bearer_token"},
		Config:           map[string]any{"autoApprove": false, "topicMode": "new"},
	}
}

func mustMCPWebhookInput(agentID string) store.CreateInboundWebhookInput {
	return store.CreateInboundWebhookInput{
		Kind: "mcp_events", AgentID: agentID, Status: "pending",
		SecretCiphertext: strPtr("cipher-mcp"),
		Verification:     map[string]any{"scheme": "standard_webhooks"},
		Config:           map[string]any{"arguments": map[string]any{}, "eventName": "issue.created"},
	}
}

func insertChannelRow(t *testing.T, id, userID string, workspaceID *string, status string, isDeleted bool, agentID *string) {
	t.Helper()
	execSQL(t, `INSERT INTO channels (
			id, user_id, workspace_id, title, visibility, status, is_deleted, agent_id
		) VALUES ($1, $2, $3, $4, 'private', $5, $6, $7)`,
		id, userID, workspaceID, "Channel "+id, status, isDeleted, agentID)
}

func insertChannelUserMember(t *testing.T, channelID, userID, role, status string) {
	t.Helper()
	execSQL(t, `INSERT INTO channel_members (channel_id, actor_type, user_id, role, status)
		VALUES ($1, 'user', $2, $3, $4)`, channelID, userID, role, status)
}

func insertChannelAgentMember(t *testing.T, channelID, agentID, status string, config map[string]any) {
	t.Helper()
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatalf("encode agent member config: %v", err)
	}
	execSQL(t, `INSERT INTO channel_members (
			channel_id, actor_type, agent_id, name, config, status
		) VALUES ($1, 'agent', $2, 'Agent member', $3::jsonb, $4)`,
		channelID, agentID, string(raw), status)
}

const storeThreadMessageID = "11111111-1111-1111-1111-111111111111"

func insertChannelThreadRow(t *testing.T, id, channelID, userID, status string, isDeleted bool) {
	t.Helper()
	messageID := storeThreadMessageID
	sequence := 1
	switch id {
	case "cht_other":
		messageID = "22222222-2222-2222-2222-222222222222"
		sequence = 2
	case "cht_archived":
		messageID = "33333333-3333-3333-3333-333333333333"
		sequence = 3
	case "cht_deleted":
		messageID = "44444444-4444-4444-4444-444444444444"
		sequence = 4
	}
	execSQL(t, `INSERT INTO channel_messages (
			id, channel_id, sequence, content, request_key, routing_status, user_id
		) VALUES ($1::uuid, $2, $3, 'root', $4, 'unassigned', $5)`,
		messageID, channelID, sequence, id+"-ack", userID)
	execSQL(t, `INSERT INTO channel_threads (
			id, channel_id, root_message_id, root_sequence, status, is_deleted, created_by_user_id
		) VALUES ($1, $2, $3::uuid, $4, $5, $6, $7)`,
		id, channelID, messageID, sequence, status, isDeleted, userID)
}

func TestInboundWebhookStoreValidationAndIdentifierUniqueness(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	seedWebhookReferences(t)

	ctx := context.Background()
	alice := store.NewInboundWebhookStore(pgtest.DB, store.InboundWebhookStoreOptions{UserID: "alice"})

	first, err := alice.CreateWithLimits(ctx, mustGenericWebhookInput("agt_personal", "CI alerts"), store.DefaultInboundWebhookLimits)
	if err != nil {
		t.Fatalf("CreateWithLimits first generic: %v", err)
	}
	if first.Config["identifier"] != "ci-alerts" {
		t.Fatalf("first identifier = %#v", first.Config["identifier"])
	}
	second, err := alice.CreateWithLimits(ctx, mustGenericWebhookInput("agt_personal", "CI alerts"), store.DefaultInboundWebhookLimits)
	if err != nil || second.Config["identifier"] != "ci-alerts-2" {
		t.Fatalf("second identifier = %#v, %v", second, err)
	}
	third, err := alice.CreateWithLimits(ctx, mustGenericWebhookInput("agt_personal", "告警"), store.DefaultInboundWebhookLimits)
	if err != nil || third.Config["identifier"] != "webhook" {
		t.Fatalf("third identifier = %#v, %v", third, err)
	}
	fourth, err := alice.CreateWithLimits(ctx, mustGenericWebhookInput("agt_personal", "通知"), store.DefaultInboundWebhookLimits)
	if err != nil || fourth.Config["identifier"] != "webhook-2" {
		t.Fatalf("fourth identifier = %#v, %v", fourth, err)
	}
	explicitInput := mustGenericWebhookInput("agt_personal", "ignored")
	explicitInput.Config["identifier"] = "ci-alerts"
	explicit, err := alice.CreateWithLimits(ctx, explicitInput, store.DefaultInboundWebhookLimits)
	if err != nil || explicit.Config["identifier"] != "ci-alerts-3" {
		t.Fatalf("explicit collision identifier = %#v, %v", explicit, err)
	}
	longInput := mustGenericWebhookInput("agt_personal", strings.Repeat("a", 48))
	long, err := alice.CreateWithLimits(ctx, longInput, store.DefaultInboundWebhookLimits)
	if err != nil || len(long.Config["identifier"].(string)) > core.WebhookIdentifierMaxLength {
		t.Fatalf("long identifier = %#v, %v", long, err)
	}
	mcp, err := alice.CreateWithLimits(ctx, mustMCPWebhookInput("agt_personal"), store.DefaultInboundWebhookLimits)
	if err != nil || mcp.Config["eventName"] != "issue.created" {
		t.Fatalf("mcp create = %#v, %v", mcp, err)
	}

	before := countRows(t, `SELECT count(*) FROM inbound_webhooks`)
	invalidCases := []store.CreateInboundWebhookInput{
		func() store.CreateInboundWebhookInput {
			in := mustGenericWebhookInput("agt_personal", "x")
			in.Config = map[string]any{"topicMode": "new"}
			return in
		}(),
		func() store.CreateInboundWebhookInput {
			in := mustGenericWebhookInput("agt_personal", "x")
			in.Config["unknown"] = true
			return in
		}(),
		func() store.CreateInboundWebhookInput {
			in := mustGenericWebhookInput("agt_personal", "x")
			in.Verification = map[string]any{"scheme": "standard_webhooks"}
			return in
		}(),
		func() store.CreateInboundWebhookInput {
			in := mustGenericWebhookInput("agt_personal", "x")
			in.State = map[string]any{"cursor": "nope"}
			return in
		}(),
		func() store.CreateInboundWebhookInput {
			in := mustMCPWebhookInput("agt_personal")
			in.Config = map[string]any{"arguments": map[string]any{}}
			return in
		}(),
		func() store.CreateInboundWebhookInput {
			in := mustMCPWebhookInput("agt_personal")
			in.Verification = map[string]any{"scheme": "bearer_token"}
			return in
		}(),
	}
	for index, input := range invalidCases {
		if _, err := alice.Create(ctx, input); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("invalid case %d err = %v, want ErrInvalidInput", index, err)
		}
	}
	if after := countRows(t, `SELECT count(*) FROM inbound_webhooks`); after != before {
		t.Fatalf("invalid creates stored rows: before=%d after=%d", before, after)
	}

	// Config replacement is restricted to the row's kind.
	if _, err := alice.Update(ctx, first.ID, store.InboundWebhookUpdate{
		Config: store.SetOptional(map[string]any{
			"arguments": map[string]any{}, "eventName": "issue.created",
		}),
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-kind config update err = %v, want ErrNotFound", err)
	}
	updated, err := alice.Update(ctx, first.ID, store.InboundWebhookUpdate{
		Config: store.SetOptional(map[string]any{"autoApprove": true, "identifier": "ci-alerts", "topicMode": "reuse"}),
	})
	if err != nil || updated.Config["autoApprove"] != true || updated.Config["topicMode"] != "reuse" {
		t.Fatalf("valid config update = %#v, %v", updated, err)
	}
}

func TestInboundWebhookStoreCreateLimitsAndConcurrency(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertUser(t, "dave")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	execSQL(t, `UPDATE users SET id = 'owner_' || $1 WHERE id = $2`, wsOne, "owner_"+wsOne)
	seedWebhookReferences(t)
	insertAgent(t, "agt_carol_personal", "carol", nil, "public")
	insertAgent(t, "agt_dave_personal", "dave", nil, "public")
	insertTopic(t, "tpc_carol", "carol", "agt_carol_personal", nil)

	ctx := context.Background()
	alicePersonal := store.NewInboundWebhookStore(pgtest.DB, store.InboundWebhookStoreOptions{UserID: "alice"})
	carolPersonal := store.NewInboundWebhookStore(pgtest.DB, store.InboundWebhookStoreOptions{UserID: "carol"})
	davePersonal := store.NewInboundWebhookStore(pgtest.DB, store.InboundWebhookStoreOptions{UserID: "dave"})

	// Per-creator limit counts every status, including deleting rows.
	limits := store.InboundWebhookLimits{PerMember: 10, Topic: 10, User: 2}
	row1, err := alicePersonal.CreateWithLimits(ctx, mustGenericWebhookInput("agt_personal", "one"), limits)
	if err != nil {
		t.Fatalf("limit create 1: %v", err)
	}
	if _, err := alicePersonal.Update(ctx, row1.ID, store.InboundWebhookUpdate{
		Status: store.SetOptional("deleting"),
	}); err != nil {
		t.Fatalf("mark deleting: %v", err)
	}
	if _, err := alicePersonal.CreateWithLimits(ctx, mustGenericWebhookInput("agt_personal", "two"), limits); err != nil {
		t.Fatalf("limit create 2: %v", err)
	}
	if _, err := alicePersonal.CreateWithLimits(ctx, mustGenericWebhookInput("agt_personal", "three"), limits); !errors.Is(err, store.ErrWebhookLimitUser) {
		t.Fatalf("user limit err = %v, want ErrWebhookLimitUser", err)
	}

	// Per-topic limit counts all rows bound to the topic, across kinds.
	topicLimits := store.InboundWebhookLimits{PerMember: 10, Topic: 1, User: 10}
	topicInput := mustGenericWebhookInput("agt_carol_personal", "topic one")
	topicInput.TopicID = strPtr("tpc_carol")
	if _, err := carolPersonal.CreateWithLimits(ctx, topicInput, topicLimits); err != nil {
		t.Fatalf("topic limit create 1: %v", err)
	}
	topicInput2 := mustGenericWebhookInput("agt_carol_personal", "topic two")
	topicInput2.TopicID = strPtr("tpc_carol")
	if _, err := carolPersonal.CreateWithLimits(ctx, topicInput2, topicLimits); !errors.Is(err, store.ErrWebhookLimitTopic) {
		t.Fatalf("topic limit err = %v, want ErrWebhookLimitTopic", err)
	}
	noTopic := mustGenericWebhookInput("agt_carol_personal", "no topic")
	if _, err := carolPersonal.CreateWithLimits(ctx, noTopic, topicLimits); err != nil {
		t.Fatalf("create without topic under topic limit: %v", err)
	}

	// Workspace limit is perMember * active members (alice + bob = 2).
	aliceWorkspace := store.NewInboundWebhookStore(pgtest.DB, store.InboundWebhookStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne),
	})
	workspaceLimits := store.InboundWebhookLimits{PerMember: 1, Topic: 10, User: 10}
	if _, err := aliceWorkspace.CreateWithLimits(ctx, mustGenericWebhookInput("agt_ws_pub", "ws one"), workspaceLimits); err != nil {
		t.Fatalf("workspace create 1: %v", err)
	}
	if _, err := aliceWorkspace.CreateWithLimits(ctx, mustGenericWebhookInput("agt_ws_pub", "ws two"), workspaceLimits); err != nil {
		t.Fatalf("workspace create 2: %v", err)
	}
	if _, err := aliceWorkspace.CreateWithLimits(ctx, mustGenericWebhookInput("agt_ws_pub", "ws three"), workspaceLimits); !errors.Is(err, store.ErrWebhookLimitWorkspace) {
		t.Fatalf("workspace limit err = %v, want ErrWebhookLimitWorkspace", err)
	}
	// Removing one member halves the workspace allowance immediately.
	execSQL(t, `UPDATE workspace_members SET deleted_at = now() WHERE workspace_id = $1 AND user_id = 'bob'`, wsOne)
	if _, err := aliceWorkspace.CreateWithLimits(ctx, mustGenericWebhookInput("agt_ws_pub", "ws three"), workspaceLimits); !errors.Is(err, store.ErrWebhookLimitWorkspace) {
		t.Fatalf("workspace limit after member removal err = %v", err)
	}

	// Concurrent creates serialize under the parent locks: only the allowance succeeds
	// and identifier collision resolution produces unique identifiers.
	concurrentLimits := store.InboundWebhookLimits{PerMember: 10, Topic: 10, User: 2}
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		successes []*store.InboundWebhookRecord
		limitErr  int
	)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec, err := davePersonal.CreateWithLimits(ctx, mustGenericWebhookInput("agt_dave_personal", "concurrent"), concurrentLimits)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				successes = append(successes, rec)
			} else if errors.Is(err, store.ErrWebhookLimitUser) {
				limitErr++
			} else {
				t.Errorf("concurrent create err = %v", err)
			}
		}()
	}
	wg.Wait()
	if len(successes) != 2 || limitErr != 2 {
		t.Fatalf("concurrent create successes=%d limitErr=%d", len(successes), limitErr)
	}
	seenIdentifiers := map[string]struct{}{}
	for _, rec := range successes {
		identifier, _ := rec.Config["identifier"].(string)
		if identifier == "" {
			t.Fatalf("successful concurrent record missing identifier: %#v", rec.Config)
		}
		if _, duplicate := seenIdentifiers[identifier]; duplicate {
			t.Fatalf("duplicate identifier %q across concurrent creates", identifier)
		}
		seenIdentifiers[identifier] = struct{}{}
	}
}

func TestInboundWebhookStoreWakeQuotaAndStateMerge(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertAgent(t, "agt_personal", "alice", nil, "public")
	insertTopic(t, "tpc_personal", "alice", "agt_personal", nil)

	ctx := context.Background()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	alice := store.NewInboundWebhookStore(pgtest.DB, store.InboundWebhookStoreOptions{
		UserID: "alice", Clock: func() time.Time { return now },
	})
	bob := store.NewInboundWebhookStore(pgtest.DB, store.InboundWebhookStoreOptions{UserID: "bob"})
	generic, err := alice.Create(ctx, mustGenericWebhookInput("agt_personal", "generic"))
	if err != nil {
		t.Fatalf("create generic: %v", err)
	}
	mcp, err := alice.Create(ctx, mustMCPWebhookInput("agt_personal"))
	if err != nil {
		t.Fatalf("create mcp: %v", err)
	}

	// Wake quota: default-like limit of 2 in a 10 minute window.
	window := 10 * time.Minute
	reserved1, err := alice.ReserveWake(ctx, mcp.ID, 2, window)
	if err != nil || reserved1 == nil || reserved1.WakeCount != 1 {
		t.Fatalf("reserve 1 = %#v, %v", reserved1, err)
	}
	windowText1 := reserved1.WakeWindowStartedAt.UTC().Format(time.RFC3339Nano)
	reserved2, err := alice.ReserveWake(ctx, mcp.ID, 2, window)
	if err != nil || reserved2 == nil || reserved2.WakeCount != 2 {
		t.Fatalf("reserve 2 = %#v, %v", reserved2, err)
	}
	if reserved3, err := alice.ReserveWake(ctx, mcp.ID, 2, window); err != nil || reserved3 != nil {
		t.Fatalf("reserve 3 = %#v, %v; want exhausted", reserved3, err)
	}
	// Release is scoped and fenced by the exact window.
	if released, err := bob.ReleaseWake(ctx, mcp.ID, windowText1); err != nil || released != nil {
		t.Fatalf("cross-user release = %#v, %v", released, err)
	}
	if released, err := alice.ReleaseWake(ctx, mcp.ID, now.Add(time.Minute).Format(time.RFC3339Nano)); err != nil || released != nil {
		t.Fatalf("wrong-window release = %#v, %v", released, err)
	}
	released, err := alice.ReleaseWake(ctx, mcp.ID, windowText1)
	if err != nil || released == nil || released.WakeCount != 1 {
		t.Fatalf("release = %#v, %v", released, err)
	}
	// Repeated release clamps at zero.
	if _, err := alice.ReleaseWake(ctx, mcp.ID, windowText1); err != nil {
		t.Fatalf("release 2: %v", err)
	}
	releasedZero, err := alice.ReleaseWake(ctx, mcp.ID, windowText1)
	if err != nil || releasedZero == nil || releasedZero.WakeCount != 0 {
		t.Fatalf("release 3 = %#v, %v", releasedZero, err)
	}

	// Window expiry resets the count and moves the window fence.
	now = now.Add(11 * time.Minute)
	resetRec, err := alice.ReserveWake(ctx, mcp.ID, 1, window)
	if err != nil || resetRec == nil || resetRec.WakeCount != 1 ||
		resetRec.WakeWindowStartedAt.Equal(reserved1.WakeWindowStartedAt) {
		t.Fatalf("expired window reserve = %#v, %v", resetRec, err)
	}

	// Concurrent reserve is atomic: exactly the limit succeeds.
	concurrentRow, err := alice.Create(ctx, mustGenericWebhookInput("agt_personal", "concurrent-wake"))
	if err != nil {
		t.Fatalf("create concurrent wake row: %v", err)
	}
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		gotCount int
	)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec, err := alice.ReserveWake(ctx, concurrentRow.ID, 3, window)
			if err != nil {
				t.Errorf("concurrent reserve err = %v", err)
				return
			}
			if rec != nil {
				mu.Lock()
				gotCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if gotCount != 3 {
		t.Fatalf("concurrent reservations = %d, want 3", gotCount)
	}
	if current, err := alice.FindByID(ctx, concurrentRow.ID); err != nil || current.WakeCount != 3 {
		t.Fatalf("concurrent wake count = %#v, %v", current, err)
	}

	// Concurrent state merges preserve unrelated keys.
	var mergeWG sync.WaitGroup
	merges := []map[string]any{
		{"cursor": "cursor-2"},
		{"refreshBefore": "2027-01-01T00:00:00Z"},
		{"truncated": true},
		{"deliveryStatus": map[string]any{"active": true, "serverHint": "future"}},
	}
	errs := make(chan error, len(merges))
	for _, patch := range merges {
		mergeWG.Add(1)
		go func(patch map[string]any) {
			defer mergeWG.Done()
			_, err := alice.MergeState(ctx, mcp.ID, patch)
			if err != nil {
				errs <- err
			}
		}(patch)
	}
	mergeWG.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent merge err = %v", err)
	}
	merged, err := alice.FindByID(ctx, mcp.ID)
	if err != nil {
		t.Fatalf("find merged: %v", err)
	}
	if merged.State["cursor"] != "cursor-2" || merged.State["truncated"] != true ||
		merged.State["refreshBefore"] != "2027-01-01T00:00:00Z" {
		t.Fatalf("merged state = %#v", merged.State)
	}
	deliveryStatus, ok := merged.State["deliveryStatus"].(map[string]any)
	if !ok || deliveryStatus["active"] != true {
		t.Fatalf("merged deliveryStatus = %#v", merged.State["deliveryStatus"])
	}
	if _, hasHint := deliveryStatus["serverHint"]; hasHint {
		t.Fatalf("nested unknown state field was persisted: %#v", deliveryStatus)
	}
	if _, err := alice.MergeState(ctx, mcp.ID, map[string]any{"cursor": 7}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid state merge err = %v, want ErrInvalidInput", err)
	}
	// Generic rows only accept the strict empty state; a non-empty merge is a no-op.
	if rec, err := alice.MergeState(ctx, generic.ID, map[string]any{"truncated": true}); err != nil || rec != nil {
		t.Fatalf("generic non-empty merge = %#v, %v", rec, err)
	}
	if rec, err := alice.MergeState(ctx, generic.ID, map[string]any{}); err != nil || rec == nil || len(rec.State) != 0 {
		t.Fatalf("generic empty merge = %#v, %v", rec, err)
	}

	// CAS: only one concurrent writer with the same observed cursor wins.
	casRow, err := alice.Create(ctx, mustMCPWebhookInput("agt_personal"))
	if err != nil {
		t.Fatalf("create CAS row: %v", err)
	}
	if _, err := alice.MergeState(ctx, casRow.ID, map[string]any{"cursor": "initial"}); err != nil {
		t.Fatalf("seed cursor: %v", err)
	}
	var (
		casWG   sync.WaitGroup
		casMu   sync.Mutex
		winners []string
	)
	for _, next := range []string{"next-1", "next-2"} {
		casWG.Add(1)
		go func(next string) {
			defer casWG.Done()
			rec, err := alice.MergeStateIf(ctx, casRow.ID,
				map[string]any{"cursor": next},
				[]store.InboundWebhookStateExpectation{{Key: "cursor", Value: "initial"}})
			if err != nil {
				t.Errorf("CAS err = %v", err)
				return
			}
			if rec != nil {
				casMu.Lock()
				winners = append(winners, next)
				casMu.Unlock()
			}
		}(next)
	}
	casWG.Wait()
	if len(winners) != 1 {
		t.Fatalf("CAS winners = %v, want exactly one", winners)
	}

	// Absent and explicit JSON null are distinct comparisons.
	nullRow, err := alice.Create(ctx, mustMCPWebhookInput("agt_personal"))
	if err != nil {
		t.Fatalf("create null CAS row: %v", err)
	}
	rec, err := alice.MergeStateIf(ctx, nullRow.ID,
		map[string]any{"cursor": nil},
		[]store.InboundWebhookStateExpectation{{Key: "cursor", Absent: true}})
	if err != nil || rec == nil {
		t.Fatalf("absent -> null CAS = %#v, %v", rec, err)
	}
	if rec, err := alice.MergeStateIf(ctx, nullRow.ID,
		map[string]any{"cursor": "stale"},
		[]store.InboundWebhookStateExpectation{{Key: "cursor", Absent: true}}); err != nil || rec != nil {
		t.Fatalf("absent expectation after null = %#v, %v", rec, err)
	}
	rec, err = alice.MergeStateIf(ctx, nullRow.ID,
		map[string]any{"cursor": "accepted"},
		[]store.InboundWebhookStateExpectation{{Key: "cursor", Value: nil}})
	if err != nil || rec == nil || rec.State["cursor"] != "accepted" {
		t.Fatalf("null -> string CAS = %#v, %v", rec, err)
	}
	// Ownership still applies to state merges.
	if rec, err := bob.MergeState(ctx, nullRow.ID, map[string]any{"truncated": true}); err != nil || rec != nil {
		t.Fatalf("cross-user state merge = %#v, %v", rec, err)
	}
}

func TestInboundWebhookStoreChannelDeliveryValidation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	seedWebhookReferences(t)
	insertAgent(t, "agt_other", "alice", nil, "public")

	const (
		chnPersonal = "chn_personal"
		chnWS       = "chn_ws"
		chnArchived = "chn_archived"
		chnDeleted  = "chn_deleted"
		chnWS2      = "chn_ws2"
		chnDirect   = "chn_direct"
	)
	insertChannelRow(t, chnPersonal, "alice", nil, "active", false, nil)
	insertChannelUserMember(t, chnPersonal, "alice", "owner", "active")
	insertChannelAgentMember(t, chnPersonal, "agt_personal", "active", map[string]any{"deviceId": "dev1"})

	insertChannelRow(t, chnWS, "alice", strPtr(wsOne), "active", false, nil)
	insertChannelUserMember(t, chnWS, "alice", "owner", "active")
	insertChannelAgentMember(t, chnWS, "agt_ws_pub", "active", map[string]any{"deviceId": "dev1"})
	insertChannelThreadRow(t, "cht_active", chnWS, "alice", "active", false)
	insertChannelThreadRow(t, "cht_other", chnWS, "alice", "active", false)
	insertChannelThreadRow(t, "cht_archived", chnWS, "alice", "archived", false)

	insertChannelRow(t, chnArchived, "alice", strPtr(wsOne), "archived", false, nil)
	insertChannelUserMember(t, chnArchived, "alice", "owner", "active")
	insertChannelAgentMember(t, chnArchived, "agt_ws_pub", "active", map[string]any{"deviceId": "dev1"})

	insertChannelRow(t, chnDeleted, "alice", strPtr(wsOne), "active", true, nil)
	insertChannelUserMember(t, chnDeleted, "alice", "owner", "active")
	insertChannelAgentMember(t, chnDeleted, "agt_ws_pub", "active", map[string]any{"deviceId": "dev1"})

	insertChannelRow(t, chnWS2, "alice", strPtr(wsTwo), "active", false, nil)
	insertChannelUserMember(t, chnWS2, "alice", "owner", "active")
	insertChannelAgentMember(t, chnWS2, "agt_ws_pub", "active", map[string]any{"deviceId": "dev1"})

	insertChannelRow(t, chnDirect, "alice", nil, "active", false, strPtr("agt_other"))
	insertChannelUserMember(t, chnDirect, "alice", "owner", "active")

	ctx := context.Background()
	alicePersonal := store.NewInboundWebhookStore(pgtest.DB, store.InboundWebhookStoreOptions{UserID: "alice"})
	bobPersonal := store.NewInboundWebhookStore(pgtest.DB, store.InboundWebhookStoreOptions{UserID: "bob"})
	aliceWS := store.NewInboundWebhookStore(pgtest.DB, store.InboundWebhookStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne),
	})

	if err := alicePersonal.ValidateChannelDelivery(ctx, "agt_personal", chnPersonal, nil); err != nil {
		t.Fatalf("valid personal channel: %v", err)
	}
	if err := aliceWS.ValidateChannelDelivery(ctx, "agt_ws_pub", chnWS, strPtr("cht_active")); err != nil {
		t.Fatalf("valid workspace channel/thread: %v", err)
	}
	if err := alicePersonal.ValidateChannelDelivery(ctx, "agt_other", chnDirect, nil); err != nil {
		t.Fatalf("direct channel bound agent: %v", err)
	}

	failures := []struct {
		name    string
		store   *store.InboundWebhookStore
		agentID string
		channel string
		thread  *string
	}{
		{"missing channel", alicePersonal, "agt_personal", "chn_missing", nil},
		{"cross scope", alicePersonal, "agt_personal", chnWS, nil},
		{"cross workspace", aliceWS, "agt_ws_pub", chnWS2, nil},
		{"non-member caller", bobPersonal, "agt_personal", chnPersonal, nil},
		{"agent not member", alicePersonal, "agt_other", chnPersonal, nil},
		{"archived channel", alicePersonal, "agt_personal", chnArchived, nil},
		{"deleted channel", alicePersonal, "agt_personal", chnDeleted, nil},
		{"thread missing", aliceWS, "agt_ws_pub", chnWS, strPtr("cht_missing")},
		{"thread archived", aliceWS, "agt_ws_pub", chnWS, strPtr("cht_archived")},
		{"empty thread", aliceWS, "agt_ws_pub", chnWS, strPtr("  ")},
	}
	for _, tc := range failures {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.store.ValidateChannelDelivery(ctx, tc.agentID, tc.channel, tc.thread)
			if !errors.Is(err, store.ErrWebhookChannelUnavailable) {
				t.Fatalf("err = %v, want ErrWebhookChannelUnavailable", err)
			}
		})
	}

	// Muted and non-active agent memberships are refused.
	insertAgent(t, "agt_muted", "alice", strPtr(wsTwo), "public")
	insertChannelAgentMember(t, chnWS, "agt_muted", "active", map[string]any{"muted": true})
	if err := aliceWS.ValidateChannelDelivery(ctx, "agt_muted", chnWS, nil); !errors.Is(err, store.ErrWebhookChannelUnavailable) {
		t.Fatalf("muted agent err = %v", err)
	}
	insertAgent(t, "agt_left", "alice", strPtr(wsOne), "public")
	insertChannelAgentMember(t, chnWS, "agt_left", "left", map[string]any{})
	if err := aliceWS.ValidateChannelDelivery(ctx, "agt_left", chnWS, nil); !errors.Is(err, store.ErrWebhookChannelUnavailable) {
		t.Fatalf("left agent err = %v", err)
	}
	// Deleted / archived threads.
	insertChannelThreadRow(t, "cht_deleted", chnWS, "alice", "active", true)
	if err := aliceWS.ValidateChannelDelivery(ctx, "agt_ws_pub", chnWS, strPtr("cht_deleted")); !errors.Is(err, store.ErrWebhookChannelUnavailable) {
		t.Fatalf("deleted thread err = %v", err)
	}
	// Thread must belong to the target channel.
	if err := aliceWS.ValidateChannelDelivery(ctx, "agt_ws_pub", chnArchived, strPtr("cht_active")); !errors.Is(err, store.ErrWebhookChannelUnavailable) {
		t.Fatalf("thread on wrong channel err = %v", err)
	}
}
