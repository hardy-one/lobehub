package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

const personalConnector = "22222222-2222-2222-2222-222222222222"

func seedWebhookReferences(t *testing.T) {
	t.Helper()
	insertAgent(t, "agt_personal", "alice", nil, "public")
	insertAgent(t, "agt_ws_pub", "alice", strPtr(wsOne), "public")
	insertAgent(t, "agt_bob_priv", "bob", strPtr(wsOne), "private")
	insertTopic(t, "tpc_personal", "alice", "agt_personal", nil)
	insertTopic(t, "tpc_ws", "alice", "agt_ws_pub", strPtr(wsOne))
	insertTopic(t, "tpc_bob_ws", "bob", "agt_ws_pub", strPtr(wsOne))
	insertConnectorRow(t, connector, "alice", strPtr(wsOne), "public")
	insertConnectorRow(t, personalConnector, "alice", nil, "private")
}

func TestInboundWebhookStorePersonalLifecycleAndSecrets(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	seedWebhookReferences(t)

	ctx := context.Background()
	alice := store.NewInboundWebhookStore(pgtest.DB, store.InboundWebhookStoreOptions{UserID: "alice"})
	bob := store.NewInboundWebhookStore(pgtest.DB, store.InboundWebhookStoreOptions{UserID: "bob"})

	created, err := alice.Create(ctx, store.CreateInboundWebhookInput{
		Kind:             "generic",
		AgentID:          "agt_personal",
		Name:             strPtr("My Hook"),
		Status:           "active",
		Instructions:     strPtr("Summarize"),
		SecretCiphertext: strPtr("cipher-secret-1"),
		Verification:     map[string]any{"scheme": "bearer_token"},
		Config:           map[string]any{"autoApprove": false, "topicMode": "new"},
		DedupeKey:        strPtr("dk-1"),
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.UserID != "alice" || created.WorkspaceID != nil ||
		created.Kind != "generic" || created.Status != "active" ||
		created.AgentID != "agt_personal" || !created.HasSecret ||
		created.Verification["scheme"] != "bearer_token" ||
		created.Config["topicMode"] != "new" {
		t.Fatalf("created webhook = %#v", created)
	}
	if created.Name == nil || *created.Name != "My Hook" ||
		created.Instructions == nil || *created.Instructions != "Summarize" {
		t.Fatalf("created text fields = %#v", created)
	}
	ciphertext, ok, err := alice.GetSecretCiphertext(ctx, created.ID)
	if err != nil || !ok || ciphertext != "cipher-secret-1" {
		t.Fatalf("GetSecretCiphertext = %q/%v, %v", ciphertext, ok, err)
	}
	var rawSecret string
	if err := pgtest.DB.QueryRowContext(ctx,
		`SELECT secret FROM inbound_webhooks WHERE id = $1::uuid`, created.ID,
	).Scan(&rawSecret); err != nil {
		t.Fatalf("read raw secret: %v", err)
	}
	if rawSecret != "cipher-secret-1" {
		t.Fatalf("raw secret = %q, want stored ciphertext", rawSecret)
	}

	fetched, err := alice.FindByID(ctx, created.ID)
	if err != nil || fetched.ID != created.ID || !fetched.HasSecret {
		t.Fatalf("FindByID = %#v, %v", fetched, err)
	}
	defaultItems, err := alice.Query(ctx, store.QueryInboundWebhooksParams{})
	if err != nil || len(defaultItems) != 1 || defaultItems[0].ID != created.ID {
		t.Fatalf("Query visible = %v, %v", defaultItems, err)
	}

	pending, err := alice.Create(ctx, store.CreateInboundWebhookInput{
		Kind:             "mcp_events",
		AgentID:          "agt_personal",
		Status:           "pending",
		SecretCiphertext: strPtr("cipher-secret-2"),
		Verification:     map[string]any{"scheme": "standard_webhooks"},
		Config:           map[string]any{"arguments": map[string]any{}, "eventName": "issue.created"},
	})
	if err != nil {
		t.Fatalf("Create pending: %v", err)
	}
	if items, err := alice.Query(ctx, store.QueryInboundWebhooksParams{}); err != nil || len(items) != 1 {
		t.Fatalf("pending row not hidden: %v, %v", items, err)
	}
	allItems, err := alice.Query(ctx, store.QueryInboundWebhooksParams{IncludeHidden: true})
	if err != nil || len(allItems) != 2 || allItems[0].ID != pending.ID {
		t.Fatalf("Query IncludeHidden = %v, %v", allItems, err)
	}
	if items, err := alice.Query(ctx, store.QueryInboundWebhooksParams{Kind: "generic"}); err != nil || len(items) != 1 {
		t.Fatalf("Query kind filter = %v, %v", items, err)
	}
	if items, err := alice.Query(ctx, store.QueryInboundWebhooksParams{AgentID: strPtr("agt_other")}); err != nil || len(items) != 0 {
		t.Fatalf("Query agent filter = %v, %v", items, err)
	}

	withRefs, err := alice.Create(ctx, store.CreateInboundWebhookInput{
		Kind: "generic", AgentID: "agt_personal", Status: "active",
		TopicID: strPtr("tpc_personal"), ConnectorID: strPtr(personalConnector),
		SecretCiphertext: strPtr("cipher-secret-3"),
		Verification:     map[string]any{"scheme": "bearer_token"},
		Config:           map[string]any{"autoApprove": false, "topicMode": "new"},
	})
	if err != nil {
		t.Fatalf("Create with refs: %v", err)
	}
	if withRefs.TopicID == nil || *withRefs.TopicID != "tpc_personal" ||
		withRefs.ConnectorID == nil || *withRefs.ConnectorID != personalConnector {
		t.Fatalf("refs = %#v", withRefs)
	}
	if items, err := alice.Query(ctx, store.QueryInboundWebhooksParams{
		ConnectorID: strPtr(personalConnector),
	}); err != nil || len(items) != 1 || items[0].ID != withRefs.ID {
		t.Fatalf("Query connector filter = %v, %v", items, err)
	}
	if items, err := alice.Query(ctx, store.QueryInboundWebhooksParams{
		TopicID: strPtr("tpc_personal"),
	}); err != nil || len(items) != 1 || items[0].ID != withRefs.ID {
		t.Fatalf("Query topic filter = %v, %v", items, err)
	}

	updated, err := alice.Update(ctx, withRefs.ID, store.InboundWebhookUpdate{
		Name:         store.SetOptional(strPtr("Renamed")),
		Instructions: store.ClearOptional[*string](),
		Status:       store.SetOptional("paused"),
		Config:       store.SetOptional(map[string]any{"autoApprove": false, "topicMode": "reuse"}),
		TopicID:      store.ClearOptional[*string](),
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Name == nil || *updated.Name != "Renamed" || updated.Instructions != nil ||
		updated.Status != "paused" || updated.Config["topicMode"] != "reuse" || updated.TopicID != nil {
		t.Fatalf("updated webhook = %#v", updated)
	}
	if _, err := alice.Update(ctx, withRefs.ID, store.InboundWebhookUpdate{
		TopicID: store.SetOptional(strPtr("tpc_missing")),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("Update missing topic err = %v, want ErrReferenceViolation", err)
	}

	rotated, err := alice.RotateSecret(ctx, withRefs.ID, "cipher-secret-4")
	if err != nil || !rotated.HasSecret {
		t.Fatalf("RotateSecret = %#v, %v", rotated, err)
	}
	if ciphertext, ok, err := alice.GetSecretCiphertext(ctx, withRefs.ID); err != nil || !ok || ciphertext != "cipher-secret-4" {
		t.Fatalf("rotated ciphertext = %q/%v, %v", ciphertext, ok, err)
	}

	// Scope isolation: Bob's personal store sees none of Alice's rows.
	if items, err := bob.Query(ctx, store.QueryInboundWebhooksParams{IncludeHidden: true}); err != nil || len(items) != 0 {
		t.Fatalf("bob personal query = %v, %v", items, err)
	}
	for _, id := range []string{created.ID, pending.ID, withRefs.ID} {
		if _, err := bob.FindByID(ctx, id); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("bob FindByID err = %v", err)
		}
		if _, err := bob.Update(ctx, id, store.InboundWebhookUpdate{
			Status: store.SetOptional("paused"),
		}); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("bob Update err = %v", err)
		}
		if _, _, err := bob.GetSecretCiphertext(ctx, id); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("bob GetSecretCiphertext err = %v", err)
		}
		if _, err := bob.RotateSecret(ctx, id, "cipher-stolen"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("bob RotateSecret err = %v", err)
		}
		if err := bob.Delete(ctx, id); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("bob Delete err = %v", err)
		}
	}

	// Dedupe unique constraint maps to the typed conflict sentinel.
	if _, err := alice.Create(ctx, store.CreateInboundWebhookInput{
		Kind: "generic", AgentID: "agt_personal", Status: "pending",
		DedupeKey: strPtr("dk-1"), SecretCiphertext: strPtr("x"),
		Verification: map[string]any{"scheme": "bearer_token"},
		Config:       map[string]any{"autoApprove": false, "topicMode": "new"},
	}); !errors.Is(err, store.ErrWebhookDedupeConflict) {
		t.Fatalf("dedupe conflict err = %v, want ErrWebhookDedupeConflict", err)
	}

	// Cross-scope and missing references fail closed.
	cases := []store.CreateInboundWebhookInput{
		{Kind: "generic", AgentID: "agt_ws_pub", Status: "active"},
		{Kind: "generic", AgentID: "agt_personal", Status: "active", TopicID: strPtr("tpc_ws")},
		{Kind: "generic", AgentID: "agt_personal", Status: "active", ConnectorID: strPtr(connector)},
		{Kind: "generic", AgentID: "agt_missing", Status: "active"},
	}
	for i, input := range cases {
		input.SecretCiphertext = strPtr("cipher-ref")
		input.Verification = map[string]any{"scheme": "bearer_token"}
		input.Config = map[string]any{"autoApprove": false, "topicMode": "new"}
		if _, err := alice.Create(ctx, input); !errors.Is(err, store.ErrReferenceViolation) {
			t.Fatalf("reference case %d err = %v, want ErrReferenceViolation", i, err)
		}
	}

	if _, err := alice.FindByID(ctx, "not-a-uuid"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid uuid err = %v, want ErrInvalidInput", err)
	}
	if _, err := alice.FindByID(ctx, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing uuid err = %v, want ErrNotFound", err)
	}
	if err := alice.Delete(ctx, withRefs.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := alice.Delete(ctx, withRefs.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second Delete err = %v", err)
	}
	if _, err := store.NewInboundWebhookStore(nil, store.InboundWebhookStoreOptions{UserID: "alice"}).
		Query(ctx, store.QueryInboundWebhooksParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db err = %v, want ErrNilDB", err)
	}
}

func TestInboundWebhookStoreWorkspaceLifecycleAndIsolation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	seedWebhookReferences(t)

	ctx := context.Background()
	alice := store.NewInboundWebhookStore(pgtest.DB, store.InboundWebhookStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne),
	})
	bob := store.NewInboundWebhookStore(pgtest.DB, store.InboundWebhookStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne),
	})
	aliceOther := store.NewInboundWebhookStore(pgtest.DB, store.InboundWebhookStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsTwo),
	})
	alicePersonal := store.NewInboundWebhookStore(pgtest.DB, store.InboundWebhookStoreOptions{
		UserID: "alice",
	})

	created, err := alice.Create(ctx, store.CreateInboundWebhookInput{
		Kind: "generic", AgentID: "agt_ws_pub", Status: "active",
		SecretCiphertext: strPtr("ws-cipher-1"),
		Verification:     map[string]any{"scheme": "bearer_token"},
		Config:           map[string]any{"autoApprove": false, "topicMode": "new"},
		DedupeKey:        strPtr("ws-dk"),
	})
	if err != nil {
		t.Fatalf("workspace Create: %v", err)
	}
	if created.WorkspaceID == nil || *created.WorkspaceID != wsOne || created.UserID != "alice" {
		t.Fatalf("workspace created row = %#v", created)
	}

	if fetched, err := bob.FindByID(ctx, created.ID); err != nil || fetched.ID != created.ID {
		t.Fatalf("bob workspace FindByID = %#v, %v", fetched, err)
	}
	if items, err := bob.Query(ctx, store.QueryInboundWebhooksParams{}); err != nil || len(items) != 1 {
		t.Fatalf("bob workspace Query = %v, %v", items, err)
	}
	if items, err := aliceOther.Query(ctx, store.QueryInboundWebhooksParams{IncludeHidden: true}); err != nil || len(items) != 0 {
		t.Fatalf("other workspace Query = %v, %v", items, err)
	}
	if items, err := alicePersonal.Query(ctx, store.QueryInboundWebhooksParams{IncludeHidden: true}); err != nil || len(items) != 0 {
		t.Fatalf("personal Query leaked workspace row = %v, %v", items, err)
	}
	if _, err := aliceOther.FindByID(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other workspace FindByID err = %v", err)
	}
	if _, _, err := aliceOther.GetSecretCiphertext(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other workspace secret read err = %v", err)
	}
	if _, err := aliceOther.RotateSecret(ctx, created.ID, "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other workspace RotateSecret err = %v", err)
	}

	withRefs, err := bob.Create(ctx, store.CreateInboundWebhookInput{
		Kind: "generic", AgentID: "agt_ws_pub", Status: "active",
		TopicID: strPtr("tpc_bob_ws"), ConnectorID: strPtr(connector),
		SecretCiphertext: strPtr("ws-cipher-2"),
		Verification:     map[string]any{"scheme": "bearer_token"},
		Config:           map[string]any{"autoApprove": false, "topicMode": "new"},
	})
	if err != nil {
		t.Fatalf("bob workspace Create with refs: %v", err)
	}
	if withRefs.UserID != "bob" || withRefs.TopicID == nil || *withRefs.TopicID != "tpc_bob_ws" ||
		withRefs.ConnectorID == nil || *withRefs.ConnectorID != connector {
		t.Fatalf("bob workspace row = %#v", withRefs)
	}
	if _, err := bob.Create(ctx, store.CreateInboundWebhookInput{
		Kind: "generic", AgentID: "agt_bob_priv", Status: "active",
		SecretCiphertext: strPtr("ws-cipher-3"),
		Verification:     map[string]any{"scheme": "bearer_token"},
		Config:           map[string]any{"autoApprove": false, "topicMode": "new"},
	}); err != nil {
		t.Fatalf("bob private agent webhook: %v", err)
	}
	if _, err := bob.Create(ctx, store.CreateInboundWebhookInput{
		Kind: "generic", AgentID: "agt_personal", Status: "active",
		SecretCiphertext: strPtr("x"),
		Verification:     map[string]any{"scheme": "bearer_token"},
		Config:           map[string]any{"autoApprove": false, "topicMode": "new"},
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("alice personal agent from workspace err = %v", err)
	}
	if _, err := aliceOther.Create(ctx, store.CreateInboundWebhookInput{
		Kind: "generic", AgentID: "agt_ws_pub", Status: "active",
		SecretCiphertext: strPtr("x"),
		Verification:     map[string]any{"scheme": "bearer_token"},
		Config:           map[string]any{"autoApprove": false, "topicMode": "new"},
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-workspace agent err = %v", err)
	}

	// Topic updates validate the same workspace scope.
	if _, err := bob.Update(ctx, withRefs.ID, store.InboundWebhookUpdate{
		TopicID: store.SetOptional(strPtr("tpc_personal")),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-scope topic update err = %v", err)
	}
	updated, err := bob.Update(ctx, withRefs.ID, store.InboundWebhookUpdate{
		TopicID: store.ClearOptional[*string](),
		Name:    store.SetOptional(strPtr("Bob Hook")),
	})
	if err != nil || updated.TopicID != nil || updated.Name == nil || *updated.Name != "Bob Hook" {
		t.Fatalf("bob Update = %#v, %v", updated, err)
	}

	// Deleting rows are excluded from secret rotation.
	execSQL(t, `UPDATE inbound_webhooks SET status = 'deleting' WHERE id = $1::uuid`, created.ID)
	if _, err := alice.RotateSecret(ctx, created.ID, "new-cipher"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("RotateSecret on deleting row err = %v", err)
	}
	// Dedupe unique index is global per (user_id, kind, dedupe_key).
	if _, err := aliceOther.Create(ctx, store.CreateInboundWebhookInput{
		Kind: "generic", AgentID: "agt_ws_pub", Status: "active",
		DedupeKey: strPtr("ws-dk"), SecretCiphertext: strPtr("x"),
		Verification: map[string]any{"scheme": "bearer_token"},
		Config:       map[string]any{"autoApprove": false, "topicMode": "new"},
	}); !errors.Is(err, store.ErrReferenceViolation) {
		// Reference validation runs before the insert in the other workspace.
		t.Fatalf("other workspace same dedupe err = %v", err)
	}
	if err := alice.Delete(ctx, created.ID); err != nil {
		t.Fatalf("workspace Delete: %v", err)
	}
	if err := alice.Delete(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second workspace Delete err = %v", err)
	}
}
