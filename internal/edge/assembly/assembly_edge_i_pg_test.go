package assembly_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	conversationapi "github.com/hardy-one/lobehub-native/internal/domain/conversation/api"
	integrationapi "github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	workspaceapi "github.com/hardy-one/lobehub-native/internal/domain/workspace/api"
	workspaceapp "github.com/hardy-one/lobehub-native/internal/domain/workspace/app"

	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	integrationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration/integrationv1connect"
	knowledgev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge/knowledgev1connect"
	modelv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model/modelv1connect"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"

	"github.com/hardy-one/lobehub-native/internal/edge/assembly"
	authnstore "github.com/hardy-one/lobehub-native/internal/edge/authn/store"
)

const (
	edgeIAssemblyUserID    = "user_edge_assembly_i"
	edgeIAssemblyKeyID     = "ak_edge_assembly_i"
	edgeIAssemblyAgentID   = "agt_edge_assembly_i"
	edgeIAssemblyAccountID = "77777777-7777-7777-7777-777777777791"
	edgeIAssemblyForgedID  = "forged_user"
	edgeIAssemblyForgedWS  = "forged_ws"
)

type edgeIProcedure struct {
	name      string
	procedure string
}

func edgeIAssemblyProcedures() []edgeIProcedure {
	return []edgeIProcedure{
		{"conversation.MeetingService", conversationv1connect.MeetingServiceListMeetingsProcedure},
		{"conversation.ContactService", conversationv1connect.ContactServiceListContactsProcedure},
		{"conversation.ContactRequestService", conversationv1connect.ContactRequestServiceListContactRequestsProcedure},
		{"conversation.ContactTagService", conversationv1connect.ContactTagServiceListContactTagsProcedure},
		{"conversation.EmojiPackService", conversationv1connect.EmojiPackServiceListEmojiPacksProcedure},
		{"workspace.TaskCommentService", workspacev1connect.TaskCommentServiceListTaskCommentsProcedure},
		{"workspace.TaskActivityService", workspacev1connect.TaskActivityServiceListTaskActivitiesProcedure},
		{"integration.AgentMailService", integrationv1connect.AgentMailServiceListAgentMailsProcedure},
	}
}

func seedEdgeIAssemblyFixture(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	key := "sk-lh-" + strings.Repeat("i", 58)
	keyHash := authnstore.HashAPIKeyWithSecret(key, edgeTestSecret())

	for _, item := range []struct {
		statement string
		id        string
	}{
		{"DELETE FROM agent_mails WHERE agent_id = $1", edgeIAssemblyAgentID},
		{"DELETE FROM agent_accounts WHERE id = $1::uuid", edgeIAssemblyAccountID},
		{"DELETE FROM agents WHERE id = $1", edgeIAssemblyAgentID},
		{"DELETE FROM api_keys WHERE id = $1", edgeIAssemblyKeyID},
	} {
		if _, err := testDB.ExecContext(ctx, item.statement, item.id); err != nil {
			t.Fatalf("cleanup edge assembly I fixture %s: %v", item.id, err)
		}
	}
	if _, err := testDB.ExecContext(
		ctx,
		"INSERT INTO users (id) VALUES ($1) ON CONFLICT (id) DO NOTHING",
		edgeIAssemblyUserID,
	); err != nil {
		t.Fatalf("insert edge assembly I user: %v", err)
	}
	if _, err := testDB.ExecContext(
		ctx,
		`INSERT INTO api_keys (id, name, key, key_hash, user_id, enabled)
		 VALUES ($1, $2, $3, $4, $5, true)`,
		edgeIAssemblyKeyID,
		"edge assembly I test key",
		"encrypted-placeholder-edge-assembly-i",
		keyHash,
		edgeIAssemblyUserID,
	); err != nil {
		t.Fatalf("insert edge assembly I api key: %v", err)
	}
	if _, err := testDB.ExecContext(
		ctx,
		`INSERT INTO agents (id, user_id, workspace_id, visibility)
		 VALUES ($1, $2, NULL, 'private')`,
		edgeIAssemblyAgentID,
		edgeIAssemblyUserID,
	); err != nil {
		t.Fatalf("insert edge assembly I agent: %v", err)
	}
	if _, err := testDB.ExecContext(
		ctx,
		`INSERT INTO agent_accounts (
			id, agent_id, user_id, workspace_id, kind, identifier, provider, capabilities
		 ) VALUES ($1, $2, $3, NULL, 'mail', $4, 'lobe-mail', '{"receive":true}'::jsonb)`,
		edgeIAssemblyAccountID,
		edgeIAssemblyAgentID,
		edgeIAssemblyUserID,
		edgeIAssemblyAccountID+"@inbox.test",
	); err != nil {
		t.Fatalf("insert edge assembly I agent account: %v", err)
	}
	return key
}

func postConnectJSONOK(
	t *testing.T,
	client *http.Client,
	target string,
	body string,
	headers map[string]string,
) []byte {
	t.Helper()
	resp, data := doRequest(
		t,
		client,
		http.MethodPost,
		target,
		[]byte(body),
		connectJSONHeaders(headers),
	)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST %s status = %d, want 200; body=%s", target, resp.StatusCode, data)
	}
	if !json.Valid(data) {
		t.Fatalf("POST %s response is not valid JSON: %s", target, data)
	}
	return data
}

func decodeEdgeIResponse(t *testing.T, body []byte, dst any) {
	t.Helper()
	if err := json.Unmarshal(body, dst); err != nil {
		t.Fatalf("decode response %s: %v", body, err)
	}
}

func TestRuntimeEdgeAssemblyIServicePathsAreUnique(t *testing.T) {
	now := time.Now
	handlers := []struct {
		wantPath string
		build    func() (string, http.Handler)
	}{
		{
			"/" + conversationv1connect.MeetingServiceName + "/",
			func() (string, http.Handler) {
				return conversationapi.NewMeetingHandler(testDB).Handler()
			},
		},
		{
			"/" + conversationv1connect.ContactServiceName + "/",
			func() (string, http.Handler) {
				return conversationapi.NewContactHandler(testDB).Handler()
			},
		},
		{
			"/" + conversationv1connect.ContactRequestServiceName + "/",
			func() (string, http.Handler) {
				return conversationapi.NewContactRequestHandler(testDB).Handler()
			},
		},
		{
			"/" + conversationv1connect.ContactTagServiceName + "/",
			func() (string, http.Handler) {
				return conversationapi.NewContactTagHandler(testDB).Handler()
			},
		},
		{
			"/" + conversationv1connect.EmojiPackServiceName + "/",
			func() (string, http.Handler) {
				return conversationapi.NewEmojiPackHandler(testDB).Handler()
			},
		},
		{
			"/" + workspacev1connect.TaskCommentServiceName + "/",
			func() (string, http.Handler) {
				return workspaceapi.NewTaskCommentHandler(
					testDB,
					workspaceapp.WithTaskClock(now),
				).Handler()
			},
		},
		{
			"/" + workspacev1connect.TaskActivityServiceName + "/",
			func() (string, http.Handler) {
				return workspaceapi.NewTaskActivityHandler(
					testDB,
					workspaceapp.WithTaskClock(now),
				).Handler()
			},
		},
		{
			"/" + integrationv1connect.AgentMailServiceName + "/",
			func() (string, http.Handler) {
				return integrationapi.NewAgentMailHandler(testDB).Handler()
			},
		},
	}

	seen := make(map[string]bool, len(handlers))
	for _, item := range handlers {
		path, handler := item.build()
		if handler == nil {
			t.Fatalf("%s returned a nil handler", item.wantPath)
		}
		if path != item.wantPath {
			t.Fatalf("handler path = %q, want %q", path, item.wantPath)
		}
		if seen[path] {
			t.Fatalf("duplicate ConnectRPC service path %q", path)
		}
		seen[path] = true
	}
	if len(seen) != 8 {
		t.Fatalf("unique paths = %d, want 8", len(seen))
	}
}

func TestRuntimeEdgeAssemblyINewServices(t *testing.T) {
	key := seedEdgeIAssemblyFixture(t)
	runtime, _ := newTestRuntime(t, loadTestConfig(t, nil))
	server := httptest.NewServer(runtime.Handler())
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 10 * time.Second}

	authed := map[string]string{"X-API-Key": key}

	t.Run("unauthenticated forged actor and forged workspace stay unauthenticated", func(t *testing.T) {
		for _, service := range edgeIAssemblyProcedures() {
			resp, body := doRequest(
				t, client, http.MethodPost, server.URL+service.procedure,
				[]byte("{}"), connectJSONHeaders(nil),
			)
			assertConnectUnauthenticated(t, service.name+" unauthenticated", service.procedure, resp, body)

			resp, body = doRequest(
				t, client, http.MethodPost, server.URL+service.procedure,
				[]byte("{}"),
				connectJSONHeaders(map[string]string{
					"X-User-Id":      edgeIAssemblyForgedID,
					"X-Workspace-Id": edgeIAssemblyForgedWS,
				}),
			)
			assertConnectUnauthenticated(t, service.name+" forged headers without key", service.procedure, resp, body)

			resp, body = doRequest(
				t, client, http.MethodPost, server.URL+service.procedure,
				[]byte("{}"),
				connectJSONHeaders(map[string]string{
					"X-API-Key":      key,
					"X-Workspace-Id": edgeIAssemblyForgedWS,
				}),
			)
			assertConnectUnauthenticated(t, service.name+" forged workspace with personal key", service.procedure, resp, body)
		}
	})

	t.Run("authenticated new services are reachable", func(t *testing.T) {
		taskResponse := postConnectJSONOK(
			t,
			client,
			server.URL+workspacev1connect.TaskServiceCreateTaskProcedure,
			`{"name":"edge assembly I task","instruction":"probe comments and activities"}`,
			authed,
		)
		var taskPayload struct {
			Task struct {
				ID              string `json:"id"`
				CreatedByUserID string `json:"createdByUserId"`
			} `json:"task"`
		}
		decodeEdgeIResponse(t, taskResponse, &taskPayload)
		if taskPayload.Task.ID == "" {
			t.Fatalf("CreateTask returned no task id: %s", taskResponse)
		}
		if taskPayload.Task.CreatedByUserID != edgeIAssemblyUserID {
			t.Fatalf("CreateTask createdByUserId = %q, want %q", taskPayload.Task.CreatedByUserID, edgeIAssemblyUserID)
		}
		taskID := taskPayload.Task.ID

		requests := []struct {
			name      string
			procedure string
			body      string
		}{
			{"MeetingService.ListMeetings", conversationv1connect.MeetingServiceListMeetingsProcedure, "{}"},
			{"ContactService.ListContacts", conversationv1connect.ContactServiceListContactsProcedure, "{}"},
			{"ContactRequestService.ListContactRequests", conversationv1connect.ContactRequestServiceListContactRequestsProcedure, "{}"},
			{"ContactTagService.ListContactTags", conversationv1connect.ContactTagServiceListContactTagsProcedure, "{}"},
			{"EmojiPackService.ListEmojiPacks", conversationv1connect.EmojiPackServiceListEmojiPacksProcedure, "{}"},
			{"TaskCommentService.ListTaskComments", workspacev1connect.TaskCommentServiceListTaskCommentsProcedure, fmt.Sprintf(`{"taskId":%q}`, taskID)},
			{"TaskActivityService.ListTaskActivities", workspacev1connect.TaskActivityServiceListTaskActivitiesProcedure, fmt.Sprintf(`{"taskId":%q}`, taskID)},
			{"AgentMailService.ListAgentMails", integrationv1connect.AgentMailServiceListAgentMailsProcedure, "{}"},
		}
		for _, request := range requests {
			postConnectJSONOK(t, client, server.URL+request.procedure, request.body, authed)
		}
	})

	t.Run("forged actor headers cannot change ownership", func(t *testing.T) {
		spoofed := map[string]string{
			"X-API-Key": key,
			"X-User-Id": edgeIAssemblyForgedID,
		}

		tagBody := postConnectJSONOK(
			t,
			client,
			server.URL+conversationv1connect.ContactTagServiceCreateContactTagProcedure,
			`{"name":"assembly-i-forged-header-tag"}`,
			spoofed,
		)
		var tagPayload struct {
			Tag struct {
				ID     string `json:"id"`
				UserID string `json:"userId"`
			} `json:"tag"`
		}
		decodeEdgeIResponse(t, tagBody, &tagPayload)
		if tagPayload.Tag.ID == "" || tagPayload.Tag.UserID != edgeIAssemblyUserID {
			t.Fatalf("CreateContactTag result = %s, want userId %q", tagBody, edgeIAssemblyUserID)
		}
		var tagOwner string
		if err := testDB.QueryRowContext(
			context.Background(),
			"SELECT user_id FROM user_contact_tags WHERE id::text = $1",
			tagPayload.Tag.ID,
		).Scan(&tagOwner); err != nil {
			t.Fatalf("query created contact tag owner: %v", err)
		}
		if tagOwner != edgeIAssemblyUserID {
			t.Fatalf("stored contact tag owner = %q, want %q", tagOwner, edgeIAssemblyUserID)
		}

		mailBody := postConnectJSONOK(
			t,
			client,
			server.URL+integrationv1connect.AgentMailServiceRecordAgentMailProcedure,
			fmt.Sprintf(`{
				"agentId":%q,
				"accountId":%q,
				"direction":"inbound",
				"provider":"lobe-mail",
				"providerMessageId":"edge-assembly-i-pm-1",
				"fromAddress":"sender@example.com",
				"text":"forged actor probe",
				"deliveredAt":"2026-12-21T00:00:00Z"
			}`, edgeIAssemblyAgentID, edgeIAssemblyAccountID),
			spoofed,
		)
		var mailPayload struct {
			Mail struct {
				ID     string `json:"id"`
				UserID string `json:"userId"`
			} `json:"mail"`
			Created bool `json:"created"`
		}
		decodeEdgeIResponse(t, mailBody, &mailPayload)
		if !mailPayload.Created || mailPayload.Mail.ID == "" ||
			mailPayload.Mail.UserID != edgeIAssemblyUserID {
			t.Fatalf("RecordAgentMail result = %s, want userId %q", mailBody, edgeIAssemblyUserID)
		}
		var mailOwner string
		if err := testDB.QueryRowContext(
			context.Background(),
			"SELECT user_id FROM agent_mails WHERE id::text = $1",
			mailPayload.Mail.ID,
		).Scan(&mailOwner); err != nil {
			t.Fatalf("query recorded agent mail owner: %v", err)
		}
		if mailOwner != edgeIAssemblyUserID {
			t.Fatalf("stored agent mail owner = %q, want %q", mailOwner, edgeIAssemblyUserID)
		}
	})

	t.Run("task comment and activity ignore forged headers and reject forged body actor", func(t *testing.T) {
		taskResponse := postConnectJSONOK(
			t,
			client,
			server.URL+workspacev1connect.TaskServiceCreateTaskProcedure,
			`{"name":"edge assembly I actor task","instruction":"probe actor attribution"}`,
			authed,
		)
		var taskPayload struct {
			Task struct {
				ID string `json:"id"`
			} `json:"task"`
		}
		decodeEdgeIResponse(t, taskResponse, &taskPayload)
		taskID := taskPayload.Task.ID
		if taskID == "" {
			t.Fatalf("CreateTask returned no task id: %s", taskResponse)
		}

		spoofed := map[string]string{
			"X-API-Key": key,
			"X-User-Id": edgeIAssemblyForgedID,
		}
		commentBody := postConnectJSONOK(
			t,
			client,
			server.URL+workspacev1connect.TaskCommentServiceCreateTaskCommentProcedure,
			fmt.Sprintf(`{"taskId":%q,"content":"assembly-i comment"}`, taskID),
			spoofed,
		)
		var commentPayload struct {
			Comment struct {
				UserID       string `json:"userId"`
				AuthorUserID string `json:"authorUserId"`
			} `json:"comment"`
		}
		decodeEdgeIResponse(t, commentBody, &commentPayload)
		if commentPayload.Comment.UserID != edgeIAssemblyUserID ||
			commentPayload.Comment.AuthorUserID != edgeIAssemblyUserID {
			t.Fatalf("CreateTaskComment result = %s, want userId/authorUserId %q", commentBody, edgeIAssemblyUserID)
		}

		activityBody := postConnectJSONOK(
			t,
			client,
			server.URL+workspacev1connect.TaskActivityServiceAppendTaskActivityProcedure,
			fmt.Sprintf(`{"taskId":%q,"type":"status","payload":{"from":"backlog","to":"running"}}`, taskID),
			spoofed,
		)
		var activityPayload struct {
			Activity struct {
				UserID      string `json:"userId"`
				ActorUserID string `json:"actorUserId"`
			} `json:"activity"`
		}
		decodeEdgeIResponse(t, activityBody, &activityPayload)
		if activityPayload.Activity.UserID != edgeIAssemblyUserID ||
			activityPayload.Activity.ActorUserID != edgeIAssemblyUserID {
			t.Fatalf("AppendTaskActivity result = %s, want userId/actorUserId %q", activityBody, edgeIAssemblyUserID)
		}

		resp, body := doRequest(
			t,
			client,
			http.MethodPost,
			server.URL+workspacev1connect.TaskActivityServiceAppendTaskActivityProcedure,
			[]byte(fmt.Sprintf(`{"taskId":%q,"type":"status","actorUserId":%q}`, taskID, edgeIAssemblyForgedID)),
			connectJSONHeaders(spoofed),
		)
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("forged body actor status = %d, want 403; body=%s", resp.StatusCode, body)
		}
		var errorPayload struct {
			Code string `json:"code"`
		}
		decodeEdgeIResponse(t, body, &errorPayload)
		if errorPayload.Code != "permission_denied" {
			t.Fatalf("forged body actor Connect code = %q, want permission_denied; body=%s", errorPayload.Code, body)
		}
	})

	t.Run("existing domain representative services are unaffected", func(t *testing.T) {
		requests := []edgeIProcedure{
			{"identity.NotificationService", identityv1connect.NotificationServiceListNotificationsProcedure},
			{"model.ModelService", modelv1connect.ModelServiceListProvidersProcedure},
			{"model.GenerationService", modelv1connect.GenerationServiceListGenerationTopicsProcedure},
			{"model.UsageService", modelv1connect.UsageServiceFindByMonthProcedure},
			{"model.LLMGenerationTracingService", modelv1connect.LLMGenerationTracingServiceListRecentTracingsProcedure},
			{"conversation.ConversationService", conversationv1connect.ConversationServiceGetTopicsProcedure},
			{"workspace.ProjectService", workspacev1connect.ProjectServiceListProjectsProcedure},
			{"integration.PluginService", integrationv1connect.PluginServiceListInstalledPluginsProcedure},
			{"knowledge.FileService", knowledgev1connect.FileServiceListFilesProcedure},
		}
		for _, request := range requests {
			postConnectJSONOK(t, client, server.URL+request.procedure, "{}", authed)
		}
	})

	if err := runtime.Close(); err != nil {
		t.Fatalf("Runtime.Close after new service traffic: %v", err)
	}
	if err := runtime.Close(); err != nil {
		t.Fatalf("idempotent Runtime.Close: %v", err)
	}
}

func TestRuntimeEdgeAssemblyINewServiceGracefulShutdown(t *testing.T) {
	cfg := loadTestConfig(t, map[string]string{assembly.EnvShutdownTimeout: "3s"})
	runtime, _ := newTestRuntime(t, cfg)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- runtime.Serve(ctx, listener)
	}()

	baseURL := "http://" + listener.Addr().String()
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, getErr := client.Get(baseURL + "/healthz")
		if getErr == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("health endpoint did not become ready: %v", getErr)
		}
		time.Sleep(20 * time.Millisecond)
	}

	resp, body := doRequest(
		t,
		client,
		http.MethodPost,
		baseURL+conversationv1connect.ContactServiceListContactsProcedure,
		[]byte("{}"),
		connectJSONHeaders(nil),
	)
	assertConnectUnauthenticated(
		t,
		"conversation.ContactService over live listener",
		conversationv1connect.ContactServiceListContactsProcedure,
		resp,
		body,
	)

	cancel()
	select {
	case err := <-serveDone:
		if err != nil {
			t.Fatalf("Serve returned %v, want nil after graceful shutdown", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not return after graceful shutdown")
	}

	if _, err := client.Get(baseURL + "/healthz"); err == nil {
		t.Fatal("listener still accepted requests after graceful shutdown")
	}
	if err := runtime.Close(); err != nil {
		t.Fatalf("idempotent Runtime.Close after shutdown: %v", err)
	}
}
