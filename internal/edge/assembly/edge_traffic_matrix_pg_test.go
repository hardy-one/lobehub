package assembly_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	agentv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent/agentv1connect"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	integrationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration/integrationv1connect"
	knowledgev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge/knowledgev1connect"
	modelv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model/modelv1connect"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"

	"github.com/hardy-one/lobehub-native/internal/edge/assembly"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	authnstore "github.com/hardy-one/lobehub-native/internal/edge/authn/store"
	"github.com/hardy-one/lobehub-native/internal/edge/middleware"
	edgeserver "github.com/hardy-one/lobehub-native/internal/edge/server"
)

const (
	matrixTraceparent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	matrixTraceID     = "4bf92f3577b34da6a3ce929d0e0e4736"
	matrixRequestID   = "req-edge-matrix-001"
	matrixPanicPath   = "/lobehub.v1.test.PanicService/"
)

var matrixRequestIDPattern = regexp.MustCompile(
	`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`,
)

type matrixKey struct {
	id  string
	key string
}

type matrixObserver struct {
	mu      sync.Mutex
	records []middleware.AccessRecord
}

func (o *matrixObserver) ObserveRequest(record middleware.AccessRecord) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.records = append(o.records, record)
}

func (o *matrixObserver) snapshot() []middleware.AccessRecord {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]middleware.AccessRecord(nil), o.records...)
}

type matrixClock struct {
	mu  sync.Mutex
	now time.Time
}

func newMatrixClock() *matrixClock {
	return &matrixClock{now: time.Unix(1_800_000_000, 0)}
}

func (c *matrixClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *matrixClock) Advance(delta time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(delta)
}

type matrixSessionStore struct {
	record *authn.SessionRecord
}

func (s matrixSessionStore) GetSession(_ context.Context, cookieValue string) (*authn.SessionRecord, error) {
	if cookieValue != "matrix-session-token" {
		return nil, authn.ErrUnauthenticated
	}
	return s.record, nil
}

func newMatrixRuntime(
	t *testing.T,
	cfg assembly.Config,
	logger *slog.Logger,
	opts ...assembly.Option,
) *assembly.Runtime {
	t.Helper()
	allOpts := make([]assembly.Option, 0, len(opts)+1)
	if logger != nil {
		allOpts = append(allOpts, assembly.WithLogger(logger))
	}
	allOpts = append(allOpts, opts...)
	runtime, err := assembly.New(context.Background(), cfg, allOpts...)
	if err != nil {
		t.Fatalf("assembly.New: %v", err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("Runtime.Close: %v", err)
		}
	})
	return runtime
}

func seedMatrixKey(t *testing.T, id string, scopes []string) matrixKey {
	t.Helper()
	ctx := context.Background()
	sum := sha256.Sum256([]byte(id))
	key := "sk-lh-" + hex.EncodeToString(sum[:])[:58]
	keyHash := authnstore.HashAPIKeyWithSecret(key, edgeTestSecret())
	userID := "user_" + id

	if _, err := testDB.ExecContext(ctx, "DELETE FROM api_keys WHERE id = $1 OR key_hash = $2", id, keyHash); err != nil {
		t.Fatalf("delete stale matrix api key %s: %v", id, err)
	}
	if _, err := testDB.ExecContext(
		ctx,
		"INSERT INTO users (id) VALUES ($1) ON CONFLICT (id) DO NOTHING",
		userID,
	); err != nil {
		t.Fatalf("insert matrix user %s: %v", userID, err)
	}

	var scopesArg any
	if scopes != nil {
		encoded, err := json.Marshal(scopes)
		if err != nil {
			t.Fatalf("marshal scopes for %s: %v", id, err)
		}
		scopesArg = string(encoded)
	}
	if _, err := testDB.ExecContext(
		ctx,
		`INSERT INTO api_keys (id, name, key, key_hash, user_id, enabled, scopes)
		 VALUES ($1, $2, $3, $4, $5, true, $6::jsonb)`,
		id,
		"edge traffic matrix key "+id,
		"encrypted-placeholder-"+id,
		keyHash,
		userID,
		scopesArg,
	); err != nil {
		t.Fatalf("insert matrix api key %s: %v", id, err)
	}
	return matrixKey{id: id, key: key}
}

func matrixPost(
	t *testing.T,
	client *http.Client,
	baseURL string,
	procedure string,
	apiKey string,
	headers map[string]string,
) (*http.Response, []byte) {
	t.Helper()
	allHeaders := connectJSONHeaders(nil)
	if apiKey != "" {
		allHeaders["X-API-Key"] = apiKey
	}
	for key, value := range headers {
		allHeaders[key] = value
	}
	return doRequest(t, client, http.MethodPost, baseURL+procedure, []byte("{}"), allHeaders)
}

func requireMatrixScopePassed(t *testing.T, label string, resp *http.Response, body []byte) {
	t.Helper()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusTooManyRequests {
		t.Fatalf("%s: status = %d, want scope to pass; body=%s", label, resp.StatusCode, body)
	}
	if resp.StatusCode == http.StatusForbidden {
		var payload struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(body, &payload); err == nil &&
			payload.Message == "API key is missing required scope" {
			t.Fatalf("%s: scope unexpectedly denied (403 %s); body=%s", label, payload.Code, body)
		}
	}
}

func requireMatrixScopeDenied(t *testing.T, label string, resp *http.Response, body []byte) {
	t.Helper()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("%s: status = %d, want 403; body=%s", label, resp.StatusCode, body)
	}
	var payload struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("%s: response is not Connect JSON: %v; body=%s", label, err, body)
	}
	if payload.Code != "permission_denied" || payload.Message != "API key is missing required scope" {
		t.Fatalf("%s: code/message = %q/%q, want permission_denied/scope message; body=%s",
			label, payload.Code, payload.Message, body)
	}
}

func requireMatrixConnectCode(t *testing.T, label string, body []byte, wantCode, wantMessage string) {
	t.Helper()
	var payload struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("%s: response is not Connect JSON: %v; body=%s", label, err, body)
	}
	if payload.Code != wantCode || (wantMessage != "" && payload.Message != wantMessage) {
		t.Fatalf("%s: code/message = %q/%q, want %q/%q; body=%s",
			label, payload.Code, payload.Message, wantCode, wantMessage, body)
	}
}

func decodeMatrixLogLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	trimmed := strings.TrimSpace(buf.String())
	if trimmed == "" {
		return nil
	}
	lines := strings.Split(trimmed, "\n")
	records := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("decode log line %q: %v", line, err)
		}
		records = append(records, record)
	}
	return records
}

func findMatrixLogRecord(records []map[string]any, msg string) map[string]any {
	for _, record := range records {
		if record["msg"] == msg {
			return record
		}
	}
	return nil
}

type matrixScopeCase struct {
	name      string
	procedure string
	allow     []string
	deny      []string
}

func TestEdgeTrafficMatrixScopeRules(t *testing.T) {
	cfg := loadTestConfig(t, nil)
	runtime := newMatrixRuntime(t, cfg, nil)
	server := httptest.NewServer(runtime.Handler())
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 10 * time.Second}

	restrictedAll := append([]string(nil), authn.APIKeyScopeCatalog...)
	keys := map[string]matrixKey{
		"full_null":            seedMatrixKey(t, "matrix_full_null", nil),
		"full_star":            seedMatrixKey(t, "matrix_full_star", []string{"*"}),
		"restricted_all":       seedMatrixKey(t, "matrix_restricted_all", restrictedAll),
		"only_device_operate":  seedMatrixKey(t, "matrix_only_device_operate", []string{"device:operate"}),
		"only_device_read":     seedMatrixKey(t, "matrix_only_device_read", []string{"device:read"}),
		"only_agent_read":      seedMatrixKey(t, "matrix_only_agent_read", []string{"agent:read"}),
		"only_agent_write":     seedMatrixKey(t, "matrix_only_agent_write", []string{"agent:write"}),
		"only_agent_transfer":  seedMatrixKey(t, "matrix_only_agent_transfer", []string{"agent:transfer"}),
		"only_agent_secret":    seedMatrixKey(t, "matrix_only_agent_secret", []string{"agent:credential:write"}),
		"agent_transfer":       seedMatrixKey(t, "matrix_agent_transfer", []string{"agent:write", "agent:transfer"}),
		"agent_secret":         seedMatrixKey(t, "matrix_agent_secret", []string{"agent:write", "agent:credential:write"}),
		"only_knowledge_read":  seedMatrixKey(t, "matrix_only_knowledge_read", []string{"knowledge:read"}),
		"only_knowledge_write": seedMatrixKey(t, "matrix_only_knowledge_write", []string{"knowledge:write"}),
		"only_file_read":       seedMatrixKey(t, "matrix_only_file_read", []string{"file:read"}),
		"only_chat_read":       seedMatrixKey(t, "matrix_only_chat_read", []string{"chat:read"}),
		"only_chat_write":      seedMatrixKey(t, "matrix_only_chat_write", []string{"chat:write"}),
		"only_workspace_read":  seedMatrixKey(t, "matrix_only_workspace_read", []string{"workspace:read"}),
		"only_workspace_write": seedMatrixKey(t, "matrix_only_workspace_write", []string{"workspace:write"}),
		"only_user_read":       seedMatrixKey(t, "matrix_only_user_read", []string{"user:read"}),
		"only_user_write":      seedMatrixKey(t, "matrix_only_user_write", []string{"user:write"}),
		"only_model_invoke":    seedMatrixKey(t, "matrix_only_model_invoke", []string{"model:invoke"}),
		"only_model_read":      seedMatrixKey(t, "matrix_only_model_read", []string{"model:read"}),
		"only_model_write":     seedMatrixKey(t, "matrix_only_model_write", []string{"model:write"}),
		"only_usage_read":      seedMatrixKey(t, "matrix_only_usage_read", []string{"usage:read"}),
		"only_file_write":      seedMatrixKey(t, "matrix_only_file_write", []string{"file:write"}),
		"model_file":           seedMatrixKey(t, "matrix_model_file", []string{"model:invoke", "file:write"}),
		"user_model":           seedMatrixKey(t, "matrix_user_model", []string{"user:write", "model:invoke"}),
		"model_agent":          seedMatrixKey(t, "matrix_model_agent", []string{"model:invoke", "agent:write"}),
	}

	scoped := func(name, procedure string, allow, deny []string) matrixScopeCase {
		return matrixScopeCase{
			name:      name,
			procedure: procedure,
			allow:     append([]string{"full_null", "full_star", "restricted_all"}, allow...),
			deny:      append([]string{"only_device_operate"}, deny...),
		}
	}
	blocked := func(name, procedure string) matrixScopeCase {
		return matrixScopeCase{
			name:      name,
			procedure: procedure,
			allow:     []string{"full_null", "full_star"},
			deny:      []string{"restricted_all", "only_device_operate"},
		}
	}
	open := func(name, procedure string) matrixScopeCase {
		return matrixScopeCase{
			name:      name,
			procedure: procedure,
			allow:     []string{"full_null", "full_star", "restricted_all", "only_device_operate", "only_agent_read"},
		}
	}

	cases := []matrixScopeCase{
		// identity
		scoped("notification read uses user:read", identityv1connect.NotificationServiceListNotificationsProcedure,
			[]string{"only_user_read", "only_user_write"}, []string{"only_agent_read", "only_chat_read"}),
		scoped("identity sessions use chat:read", identityv1connect.IdentityServiceListSessionsProcedure,
			[]string{"only_chat_read", "only_chat_write"}, []string{"only_user_read", "only_agent_read"}),
		scoped("favorites use user:read", identityv1connect.FavoriteServiceListFavoritesProcedure,
			[]string{"only_user_read"}, []string{"only_agent_read", "only_chat_read"}),
		blocked("api key management is blocked", identityv1connect.ApiKeyServiceGetApiKeysProcedure),
		blocked("resource permissions are blocked", identityv1connect.ResourcePermissionServiceGetGeneralAccessProcedure),
		scoped("auth profile read uses user:read", identityv1connect.AuthServiceGetUserProfileProcedure,
			[]string{"only_user_read", "only_user_write"}, []string{"only_agent_read", "only_chat_read"}),
		scoped("auth profile write uses user:write", identityv1connect.AuthServiceUpdateUserProfileProcedure,
			[]string{"only_user_write"}, []string{"only_user_read", "only_agent_write"}),
		blocked("auth session management is blocked", identityv1connect.AuthServiceCreateAuthSessionProcedure),
		open("public oauth handoff is open", identityv1connect.OauthHandoffServiceOauthHandoffExistsProcedure),
		blocked("oauth server is blocked", identityv1connect.OauthServerServiceListGrantsProcedure),
		blocked("push token is blocked", identityv1connect.PushTokenServiceUnregisterPushTokenProcedure),
		blocked("resource transfer is blocked", identityv1connect.ResourceTransferRequestServiceListTransferRequestsProcedure),

		// knowledge
		scoped("knowledge read", knowledgev1connect.KnowledgeServiceGetKnowledgeBaseProcedure,
			[]string{"only_knowledge_read", "only_knowledge_write"}, []string{"only_file_read", "only_agent_read"}),
		scoped("knowledge write", knowledgev1connect.KnowledgeServiceCreateKnowledgeBaseProcedure,
			[]string{"only_knowledge_write"}, []string{"only_knowledge_read", "only_file_read"}),
		scoped("file list uses file:read", knowledgev1connect.FileServiceListFilesProcedure,
			[]string{"only_file_read"}, []string{"only_knowledge_read", "only_agent_read"}),
		scoped("upload list uses file:read", knowledgev1connect.UploadServiceListUploadsProcedure,
			[]string{"only_file_read"}, []string{"only_knowledge_read", "only_chat_read"}),
		scoped("memory extraction needs user:write + model:invoke",
			knowledgev1connect.UserMemoryServiceRequestMemoryFromChatTopicProcedure,
			[]string{"user_model"}, []string{"only_user_write", "only_model_invoke", "only_user_read"}),
		scoped("document comment summary uses knowledge:read", knowledgev1connect.DocumentCommentServiceSummaryProcedure,
			[]string{"only_knowledge_read"}, []string{"only_chat_read", "only_agent_read"}),
		scoped("document share read uses baseline pageShare chat:read",
			knowledgev1connect.DocumentShareServiceGetDocumentShareProcedure,
			[]string{"only_chat_read", "only_chat_write"}, []string{"only_knowledge_read", "only_agent_read"}),
		scoped("document share create uses baseline pageShare chat:write",
			knowledgev1connect.DocumentShareServiceCreateDocumentShareProcedure,
			[]string{"only_chat_write"}, []string{"only_chat_read", "only_knowledge_write"}),
		scoped("file share read uses file:read", knowledgev1connect.FileShareServiceGetShareSettingsProcedure,
			[]string{"only_file_read"}, []string{"only_chat_read", "only_knowledge_read"}),
		scoped("expertise uses agent:read", knowledgev1connect.ExpertiseServiceGetDomainProcedure,
			[]string{"only_agent_read"}, []string{"only_knowledge_read", "only_user_read"}),

		// conversation
		scoped("topic list uses chat:read", conversationv1connect.ConversationServiceGetTopicsProcedure,
			[]string{"only_chat_read", "only_chat_write"}, []string{"only_agent_read", "only_user_read"}),
		scoped("topic create uses chat:write", conversationv1connect.ConversationServiceCreateTopicProcedure,
			[]string{"only_chat_write"}, []string{"only_chat_read", "only_agent_read"}),
		scoped("meeting list uses chat:read", conversationv1connect.MeetingServiceListMeetingsProcedure,
			[]string{"only_chat_read"}, []string{"only_agent_read", "only_workspace_read"}),
		scoped("meeting create uses chat:write", conversationv1connect.MeetingServiceCreateMeetingProcedure,
			[]string{"only_chat_write"}, []string{"only_chat_read", "only_workspace_write"}),
		blocked("contacts are blocked", conversationv1connect.ContactServiceListContactsProcedure),
		blocked("trash is blocked", conversationv1connect.TrashServiceListTrashItemsProcedure),
		blocked("channels are blocked", conversationv1connect.ChannelServiceListChannelsProcedure),
		blocked("emoji packs are blocked", conversationv1connect.EmojiPackServiceListEmojiPacksProcedure),

		// workspace
		scoped("workspace list uses workspace:read", workspacev1connect.WorkspaceServiceListWorkspacesProcedure,
			[]string{"only_workspace_read", "only_workspace_write"}, []string{"only_agent_read", "only_user_read"}),
		scoped("workspace create uses workspace:write", workspacev1connect.WorkspaceServiceCreateWorkspaceProcedure,
			[]string{"only_workspace_write"}, []string{"only_workspace_read", "only_agent_write"}),
		scoped("workspace member list uses workspace:read", workspacev1connect.WorkspaceServiceListWorkspaceMembersProcedure,
			[]string{"only_workspace_read"}, []string{"only_agent_read", "only_chat_read"}),
		blocked("workspace member write is blocked", workspacev1connect.WorkspaceServiceAddWorkspaceMemberProcedure),
		scoped("workspace member profile keeps baseline grant",
			workspacev1connect.WorkspaceServiceUpdateWorkspaceMemberProfileProcedure,
			[]string{"only_workspace_write"}, []string{"only_workspace_read", "only_agent_write"}),
		blocked("workspace team is blocked", workspacev1connect.WorkspaceServiceListWorkspaceTeamsProcedure),
		blocked("workspace invitation write is blocked",
			workspacev1connect.WorkspaceServiceCreateWorkspaceInvitationProcedure),
		scoped("workspace invitation list uses workspace:read",
			workspacev1connect.WorkspaceServiceListWorkspacePendingInvitationsProcedure,
			[]string{"only_workspace_read", "only_workspace_write"}, []string{"only_agent_read", "only_chat_read"}),
		scoped("workspace preference read", workspacev1connect.WorkspaceServiceGetWorkspaceUserPreferenceProcedure,
			[]string{"only_workspace_read"}, []string{"only_agent_read", "only_user_read"}),
		scoped("workspace preference write", workspacev1connect.WorkspaceServiceUpsertWorkspaceUserPreferenceProcedure,
			[]string{"only_workspace_write"}, []string{"only_workspace_read", "only_agent_write"}),
		scoped("workspace audit is read only", workspacev1connect.WorkspaceAuditServiceListAuditLogsProcedure,
			[]string{"only_workspace_read"}, []string{"only_agent_read", "only_chat_read"}),
		scoped("task list uses agent:read", workspacev1connect.TaskServiceListTasksProcedure,
			[]string{"only_agent_read"}, []string{"only_workspace_read", "only_chat_read"}),
		scoped("task comment list uses agent:read", workspacev1connect.TaskCommentServiceListTaskCommentsProcedure,
			[]string{"only_agent_read"}, []string{"only_chat_read", "only_workspace_read"}),
		scoped("task comment create uses agent:write", workspacev1connect.TaskCommentServiceCreateTaskCommentProcedure,
			[]string{"only_agent_write"}, []string{"only_agent_read", "only_chat_write"}),
		scoped("goal list uses agent:read", workspacev1connect.GoalServiceListGoalsProcedure,
			[]string{"only_agent_read"}, []string{"only_workspace_read", "only_chat_read"}),
		blocked("goal share create is blocked", workspacev1connect.GoalServiceCreateGoalShareProcedure),
		blocked("goal share read is blocked", workspacev1connect.GoalServiceGetGoalShareProcedure),
		blocked("public shared goal is blocked for restricted keys",
			workspacev1connect.GoalServiceGetSharedGoalProcedure),
		scoped("project list uses agent:read", workspacev1connect.ProjectServiceListProjectsProcedure,
			[]string{"only_agent_read"}, []string{"only_workspace_read", "only_chat_read"}),
		blocked("project review is blocked",
			workspacev1connect.ProjectReviewServiceListProjectCompletionReviewsProcedure),
		blocked("project site is blocked", workspacev1connect.ProjectSiteServiceListProjectSitesProcedure),
		scoped("work list uses agent:read", workspacev1connect.WorkServiceListWorksProcedure,
			[]string{"only_agent_read"}, []string{"only_workspace_read", "only_chat_read"}),

		// integration
		scoped("plugin list uses agent:read", integrationv1connect.PluginServiceListInstalledPluginsProcedure,
			[]string{"only_agent_read"}, []string{"only_workspace_read", "only_user_read"}),
		scoped("skill list uses agent:read", integrationv1connect.SkillServiceListSkillsProcedure,
			[]string{"only_agent_read"}, []string{"only_workspace_read", "only_chat_read"}),
		blocked("connector catalog is blocked", integrationv1connect.ConnectorServiceListConnectorsProcedure),
		blocked("connector tool catalog is blocked",
			integrationv1connect.ConnectorToolServiceListConnectorToolsProcedure),
		scoped("connector tool call uses mcp.callTool scopes",
			integrationv1connect.ConnectorToolServiceCallConnectorToolProcedure,
			[]string{"model_agent"}, []string{"only_model_invoke", "only_agent_write"}),
		scoped("device list uses device:read", integrationv1connect.DeviceServiceListDevicesProcedure,
			[]string{"only_device_read"}, []string{"only_device_operate", "only_agent_read"}),
		blocked("other device procedures are blocked",
			integrationv1connect.DeviceServiceListDeviceExecGrantsProcedure),
		scoped("agent mail read inherits agentAccount email",
			integrationv1connect.AgentMailServiceListAgentMailsProcedure,
			[]string{"only_agent_read", "only_agent_write"}, []string{"only_chat_read", "only_user_read"}),
		scoped("agent mail write inherits agentAccount email",
			integrationv1connect.AgentMailServiceRecordAgentMailProcedure,
			[]string{"only_agent_write"}, []string{"only_agent_read", "only_chat_write"}),
		blocked("agent inbox is blocked", integrationv1connect.AgentInboxServiceListInboxMessagesProcedure),
		blocked("agent bot provider is blocked", integrationv1connect.AgentBotProviderServiceListBotProvidersProcedure),
		blocked("messenger installation is blocked",
			integrationv1connect.MessengerInstallationServiceListInstallationsProcedure),

		// agent
		scoped("agent list uses agent:read", agentv1connect.AgentServiceListAgentsProcedure,
			[]string{"only_agent_read", "only_agent_write"}, []string{"only_chat_read", "only_user_read"}),
		scoped("agent create uses agent:write", agentv1connect.AgentServiceCreateAgentProcedure,
			[]string{"only_agent_write"}, []string{"only_agent_read", "only_chat_write"}),
		scoped("agent transfer needs agent:write + agent:transfer",
			agentv1connect.AgentServiceTransferAgentProcedure,
			[]string{"agent_transfer"}, []string{"only_agent_write", "only_agent_transfer"}),
		scoped("agent account credential needs dedicated scope",
			agentv1connect.AgentServiceSetAgentAccountCredentialProcedure,
			[]string{"agent_secret"}, []string{"only_agent_write", "only_agent_secret"}),
		scoped("agent documents use knowledge:read",
			agentv1connect.AgentDocumentServiceListAgentDocumentsProcedure,
			[]string{"only_knowledge_read"}, []string{"only_agent_read", "only_user_read"}),
		scoped("agent quota list uses agent:read",
			agentv1connect.AgentQuotaServiceListQuotaWindowsProcedure,
			[]string{"only_agent_read"}, []string{"only_chat_read", "only_workspace_read"}),
		blocked("agent eval is blocked", agentv1connect.AgentEvalServiceListBenchmarksProcedure),
		blocked("agent share is blocked", agentv1connect.AgentShareServiceListAgentShareGrantsProcedure),
		scoped("agent cron list uses agent:read",
			agentv1connect.AgentCronJobServiceListAgentCronJobsProcedure,
			[]string{"only_agent_read"}, []string{"only_chat_read", "only_user_read"}),
		scoped("operation list uses agent:read",
			agentv1connect.OperationServiceListOperationsProcedure,
			[]string{"only_agent_read"}, []string{"only_chat_read", "only_user_read"}),
		scoped("intervention list uses agent:read",
			agentv1connect.InterventionServiceListInterventionsProcedure,
			[]string{"only_agent_read"}, []string{"only_chat_read", "only_user_read"}),

		// model / edge
		scoped("model provider list uses model:read", modelv1connect.ModelServiceListProvidersProcedure,
			[]string{"only_model_read", "only_model_write"}, []string{"only_model_invoke", "only_agent_read"}),
		scoped("model provider create uses model:write", modelv1connect.ModelServiceCreateProviderProcedure,
			[]string{"only_model_write"}, []string{"only_model_read", "only_model_invoke"}),
		scoped("generation topic list uses model:invoke",
			modelv1connect.GenerationServiceListGenerationTopicsProcedure,
			[]string{"only_model_invoke"}, []string{"only_model_read", "only_model_write"}),
		scoped("generation topic update stacks model:invoke and file:write",
			modelv1connect.GenerationServiceUpdateGenerationTopicProcedure,
			[]string{"model_file"}, []string{"only_model_invoke", "only_file_write"}),
		scoped("usage read uses usage:read", modelv1connect.UsageServiceFindByMonthProcedure,
			[]string{"only_usage_read"}, []string{"only_model_read", "only_user_read"}),
		blocked("generation tracing is blocked", modelv1connect.LLMGenerationTracingServiceListRecentTracingsProcedure),
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, keyName := range tc.allow {
				key := keys[keyName]
				resp, body := matrixPost(t, client, server.URL, tc.procedure, key.key, nil)
				requireMatrixScopePassed(t, tc.name+"/allow/"+keyName, resp, body)
			}
			for _, keyName := range tc.deny {
				key := keys[keyName]
				resp, body := matrixPost(t, client, server.URL, tc.procedure, key.key, nil)
				requireMatrixScopeDenied(t, tc.name+"/deny/"+keyName, resp, body)
			}
		})
	}

	t.Run("account deletion is blocked for restricted keys", func(t *testing.T) {
		restricted := seedMatrixKey(t, "matrix_delete_user_restricted", []string{"user:write"})
		resp, body := matrixPost(
			t,
			client,
			server.URL,
			identityv1connect.AuthServiceDeleteUserProfileProcedure,
			restricted.key,
			nil,
		)
		requireMatrixScopeDenied(t, "restricted account deletion", resp, body)

		// Full access reaches the handler, which deletes this disposable user
		// (and cascades to its API key). No shared fixture key is affected.
		full := seedMatrixKey(t, "matrix_delete_user_full", nil)
		resp, body = matrixPost(
			t,
			client,
			server.URL,
			identityv1connect.AuthServiceDeleteUserProfileProcedure,
			full.key,
			nil,
		)
		requireMatrixScopePassed(t, "full-access account deletion", resp, body)
	})
}

func TestEdgeTrafficMatrixSessionUserBypassesScopes(t *testing.T) {
	cfg := loadTestConfig(t, nil)
	apiKeyStore, err := authnstore.NewAPIKeyStore(
		testDB,
		authnstore.WithClock(time.Now),
		authnstore.WithHashSecrets(edgeTestSecret(), ""),
	)
	if err != nil {
		t.Fatalf("NewAPIKeyStore: %v", err)
	}
	workspaceAccess, err := authnstore.NewWorkspaceAccess(testDB)
	if err != nil {
		t.Fatalf("NewWorkspaceAccess: %v", err)
	}
	const sessionUserID = "user_matrix_session"
	authenticator := &authn.Authenticator{
		APIKeys: &authn.APIKeyVerifier{
			Store:     apiKeyStore,
			LastUsed:  apiKeyStore,
			Workspace: workspaceAccess,
			Clock:     time.Now,
		},
		Sessions: &authn.SessionVerifier{
			Store: matrixSessionStore{record: &authn.SessionRecord{
				ID:        "sess_matrix",
				UserID:    sessionUserID,
				ExpiresAt: time.Now().Add(time.Hour),
				User:      authn.UserStatus{Exists: true},
			}},
			Clock: time.Now,
		},
	}
	runtime := newMatrixRuntime(t, cfg, nil, assembly.WithAuthenticator(authenticator))
	server := httptest.NewServer(runtime.Handler())
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 10 * time.Second}

	sessionHeaders := map[string]string{
		"Cookie": "better-auth.session_token=matrix-session-token",
	}
	for _, procedure := range []string{
		identityv1connect.ApiKeyServiceGetApiKeysProcedure,
		identityv1connect.ResourcePermissionServiceGetGeneralAccessProcedure,
		workspacev1connect.WorkspaceServiceAddWorkspaceMemberProcedure,
		knowledgev1connect.KnowledgeServiceCreateKnowledgeBaseProcedure,
	} {
		resp, body := matrixPost(t, client, server.URL, procedure, "", sessionHeaders)
		requireMatrixScopePassed(t, "session/"+procedure, resp, body)
	}

	restricted := seedMatrixKey(t, "matrix_session_restricted", []string{"agent:read"})
	resp, body := matrixPost(
		t,
		client,
		server.URL,
		identityv1connect.ApiKeyServiceGetApiKeysProcedure,
		restricted.key,
		sessionHeaders,
	)
	requireMatrixScopeDenied(t, "api key takes precedence over session cookie", resp, body)

	// Anonymous callers are not subject to API key scope rules, including on
	// procedures whose namespace is blocked for restricted keys.
	for _, procedure := range []string{
		workspacev1connect.GoalServiceGetSharedGoalProcedure,
		identityv1connect.OauthHandoffServiceOauthHandoffExistsProcedure,
	} {
		resp, body := matrixPost(t, client, server.URL, procedure, "", nil)
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			t.Fatalf("anonymous %s status = %d, want handler response; body=%s", procedure, resp.StatusCode, body)
		}
	}
}

func TestEdgeTrafficMatrixRateLimit429(t *testing.T) {
	cfg := loadTestConfig(t, nil)
	clock := newMatrixClock()
	runtime := newMatrixRuntime(t, cfg, nil, assembly.WithRateLimit(edgeserver.RateLimitOptions{
		RatePerSecond: 1,
		Burst:         1,
		Clock:         clock.Now,
	}))
	server := httptest.NewServer(runtime.Handler())
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 10 * time.Second}

	first := seedMatrixKey(t, "matrix_rl_first", nil)
	second := seedMatrixKey(t, "matrix_rl_second", nil)
	procedure := identityv1connect.NotificationServiceListNotificationsProcedure

	resp, body := matrixPost(t, client, server.URL, procedure, first.key, nil)
	requireMatrixScopePassed(t, "first request before burst", resp, body)

	resp, body = matrixPost(t, client, server.URL, procedure, first.key, nil)
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second request status = %d, want 429; body=%s", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Retry-After"); got != "1" {
		t.Fatalf("Retry-After = %q, want 1", got)
	}
	requireMatrixConnectCode(t, "rate limited response", body, "resource_exhausted", "rate limit exceeded")

	// A different verified API key has an independent bucket.
	resp, body = matrixPost(t, client, server.URL, procedure, second.key, nil)
	requireMatrixScopePassed(t, "second key has independent bucket", resp, body)

	clock.Advance(1100 * time.Millisecond)
	resp, body = matrixPost(t, client, server.URL, procedure, first.key, nil)
	requireMatrixScopePassed(t, "first key recovers after clock advance", resp, body)
}

func TestEdgeTrafficMatrixRequestIDTraceAndAccessLog(t *testing.T) {
	cfg := loadTestConfig(t, nil)
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	observer := &matrixObserver{}
	runtime := newMatrixRuntime(
		t,
		cfg,
		logger,
		assembly.WithObserver(observer),
	)
	server := httptest.NewServer(runtime.Handler())
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 10 * time.Second}

	key := seedMatrixKey(t, "matrix_trace_key", nil)
	procedure := identityv1connect.NotificationServiceListNotificationsProcedure
	resp, body := matrixPost(t, client, server.URL, procedure, key.key, map[string]string{
		middleware.HeaderRequestID:   matrixRequestID,
		middleware.HeaderTraceparent: matrixTraceparent,
		middleware.HeaderTracestate:  "vendor=matrix",
	})
	requireMatrixScopePassed(t, "traced request", resp, body)
	if got := resp.Header.Get(middleware.HeaderRequestID); got != matrixRequestID {
		t.Fatalf("response X-Request-Id = %q, want %q", got, matrixRequestID)
	}
	if got := resp.Header.Get(middleware.HeaderTraceparent); got != matrixTraceparent {
		t.Fatalf("response traceparent = %q, want %q", got, matrixTraceparent)
	}
	if got := resp.Header.Get(middleware.HeaderTracestate); got != "vendor=matrix" {
		t.Fatalf("response tracestate = %q, want vendor=matrix", got)
	}

	// Missing correlation headers are generated and echoed.
	resp, body = matrixPost(t, client, server.URL, procedure, key.key, nil)
	requireMatrixScopePassed(t, "generated correlation request", resp, body)
	generatedID := resp.Header.Get(middleware.HeaderRequestID)
	if !matrixRequestIDPattern.MatchString(generatedID) {
		t.Fatalf("generated X-Request-Id = %q, want UUID v4", generatedID)
	}
	generatedTraceparent := resp.Header.Get(middleware.HeaderTraceparent)
	parts := strings.Split(generatedTraceparent, "-")
	if len(parts) != 4 || parts[0] != "00" || len(parts[1]) != 32 || len(parts[2]) != 16 || parts[3] != "01" {
		t.Fatalf("generated traceparent = %q, want W3C 00-<32hex>-<16hex>-01", generatedTraceparent)
	}

	// A scope denial is still a completed request and must be observed/logged.
	restricted := seedMatrixKey(t, "matrix_trace_restricted", []string{"agent:read"})
	resp, body = matrixPost(
		t,
		client,
		server.URL,
		identityv1connect.ApiKeyServiceGetApiKeysProcedure,
		restricted.key,
		map[string]string{middleware.HeaderRequestID: "req-edge-matrix-denied"},
	)
	requireMatrixScopeDenied(t, "denied traced request", resp, body)

	records := observer.snapshot()
	var traced, generated, denied *middleware.AccessRecord
	for i := range records {
		record := records[i]
		switch record.RequestID {
		case matrixRequestID:
			traced = &record
		case generatedID:
			generated = &record
		case "req-edge-matrix-denied":
			denied = &record
		}
	}
	if traced == nil || generated == nil || denied == nil {
		t.Fatalf("observer records = %+v, want traced/generated/denied records", records)
	}
	if traced.TraceID != matrixTraceID || traced.Traceparent != matrixTraceparent {
		t.Fatalf("traced record trace = %q/%q, want %q/%q",
			traced.TraceID, traced.Traceparent, matrixTraceID, matrixTraceparent)
	}
	if traced.Method != http.MethodPost || traced.Path != procedure || traced.Status != http.StatusOK {
		t.Fatalf("traced record = %+v", *traced)
	}
	if traced.BytesWritten <= 0 {
		t.Fatalf("traced record bytes = %d, want > 0", traced.BytesWritten)
	}
	if generated.TraceID != parts[1] {
		t.Fatalf("generated record trace id = %q, want %q", generated.TraceID, parts[1])
	}
	if denied.Status != http.StatusForbidden {
		t.Fatalf("denied record status = %d, want 403", denied.Status)
	}

	logRecords := decodeMatrixLogLines(t, &logBuf)
	tracedLog := findMatrixLogRecord(logRecords, "edge request")
	if tracedLog == nil {
		t.Fatalf("no edge request log record in %v", logRecords)
	}
	if tracedLog["request_id"] != matrixRequestID || tracedLog["trace_id"] != matrixTraceID ||
		tracedLog["method"] != http.MethodPost || tracedLog["path"] != procedure ||
		tracedLog["status"] != float64(http.StatusOK) {
		t.Fatalf("edge request log = %v", tracedLog)
	}
	if _, ok := tracedLog["bytes"]; !ok {
		t.Fatalf("edge request log missing bytes: %v", tracedLog)
	}
	rendered := logBuf.String()
	for _, forbidden := range []string{key.key, edgeTestSecret()} {
		if strings.Contains(rendered, forbidden) {
			t.Fatal("access log leaked an API key or secret")
		}
	}
}

func TestEdgeTrafficMatrixPanicRecover(t *testing.T) {
	cfg := loadTestConfig(t, nil)
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	observer := &matrixObserver{}
	panicService := func(...connect.HandlerOption) (string, http.Handler) {
		return matrixPanicPath, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic("matrix boom: secret-marker")
		})
	}
	runtime := newMatrixRuntime(
		t,
		cfg,
		logger,
		assembly.WithObserver(observer),
		assembly.WithServices(panicService),
	)
	server := httptest.NewServer(runtime.Handler())
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 10 * time.Second}

	key := seedMatrixKey(t, "matrix_panic_key", nil)
	resp, body := matrixPost(t, client, server.URL, matrixPanicPath+"Boom", key.key, map[string]string{
		middleware.HeaderRequestID:   "req-edge-matrix-panic",
		middleware.HeaderTraceparent: matrixTraceparent,
	})
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("panic status = %d, want 500; body=%s", resp.StatusCode, body)
	}
	requireMatrixConnectCode(t, "panic response", body, "internal", "internal error")
	if strings.Contains(string(body), "matrix boom") || strings.Contains(string(body), "secret-marker") {
		t.Fatalf("panic response leaked panic details: %s", body)
	}
	if got := resp.Header.Get(middleware.HeaderRequestID); got != "req-edge-matrix-panic" {
		t.Fatalf("panic response X-Request-Id = %q", got)
	}
	if got := resp.Header.Get(middleware.HeaderTraceparent); got != matrixTraceparent {
		t.Fatalf("panic response traceparent = %q", got)
	}

	// The recovered server keeps serving real Connect services.
	resp, body = matrixPost(
		t,
		client,
		server.URL,
		identityv1connect.NotificationServiceListNotificationsProcedure,
		key.key,
		nil,
	)
	requireMatrixScopePassed(t, "request after panic", resp, body)

	records := observer.snapshot()
	foundPanicRecord := false
	for _, record := range records {
		if record.RequestID == "req-edge-matrix-panic" && record.Status == http.StatusInternalServerError {
			foundPanicRecord = true
		}
	}
	if !foundPanicRecord {
		t.Fatalf("observer records = %+v, want panic request status 500", records)
	}
	logRecords := decodeMatrixLogLines(t, &logBuf)
	panicLog := findMatrixLogRecord(logRecords, "edge panic recovered")
	if panicLog == nil {
		t.Fatalf("no panic log record in %v", logRecords)
	}
	if panicLog["request_id"] != "req-edge-matrix-panic" || panicLog["trace_id"] != matrixTraceID {
		t.Fatalf("panic log correlation = %v", panicLog)
	}
	if panicValue, _ := panicLog["panic"].(string); !strings.Contains(panicValue, "matrix boom") {
		t.Fatalf("panic log value = %q, want panic details", panicValue)
	}
}

func TestEdgeTrafficMatrixScopeCoverageAudit(t *testing.T) {
	cfg := loadTestConfig(t, nil)
	runtime := newMatrixRuntime(t, cfg, nil)
	paths := runtime.ServicePaths()
	if len(paths) != 71 {
		t.Fatalf("mounted service count = %d, want 71", len(paths))
	}
	rules := middleware.DefaultScopeRules()
	mounted := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		if !strings.HasPrefix(path, "/") {
			t.Fatalf("mounted path %q must start with /", path)
		}
		servicePath := strings.TrimSuffix(path, "/")
		service := strings.TrimPrefix(servicePath, "/")
		if _, duplicate := mounted[service]; duplicate {
			t.Fatalf("duplicate mounted service %q", service)
		}
		mounted[service] = struct{}{}
		rule, ok := rules.Services[service]
		if !ok {
			t.Fatalf("mounted service %q has no explicit DefaultScopeRules entry", service)
		}
		explicit := rule.Open || rule.Blocked || len(rule.Scopes) > 0 ||
			len(rule.ReadScopes) > 0 || len(rule.WriteScopes) > 0
		if !explicit {
			t.Fatalf("mounted service %q has an empty (non-explicit) rule", service)
		}
		requirement := rules.Resolve(servicePath + "/Probe")
		if !requirement.Open && !requirement.Blocked && len(requirement.Scopes) == 0 {
			t.Fatalf("mounted service %q resolves to an empty requirement", service)
		}
	}

	// Every procedure override must target a mounted service; a typo would
	// otherwise silently leave the intended path on the service rule.
	for procedure := range rules.Procedures {
		if !strings.HasPrefix(procedure, "/") {
			t.Fatalf("procedure override %q must start with /", procedure)
		}
		parts := strings.Split(strings.TrimPrefix(procedure, "/"), "/")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			t.Fatalf("procedure override %q must be /<service>/<method>", procedure)
		}
		if _, ok := mounted[parts[0]]; !ok {
			t.Fatalf("procedure override %q targets an unmounted service %q", procedure, parts[0])
		}
	}

	unknown := rules.Resolve("/lobehub.v1.unknown.FutureService/GetThing")
	if !unknown.Blocked || unknown.Open || len(unknown.Scopes) > 0 {
		t.Fatalf("unknown service resolution = %+v, want blocked fail-closed", unknown)
	}
	t.Logf("mounted services=%d explicit procedure overrides=%d", len(paths), len(rules.Procedures))
}

func TestEdgeTrafficMatrixPanicServiceIsMounted(t *testing.T) {
	cfg := loadTestConfig(t, nil)
	panicService := func(...connect.HandlerOption) (string, http.Handler) {
		return matrixPanicPath, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	}
	runtime := newMatrixRuntime(t, cfg, nil, assembly.WithServices(panicService))
	found := false
	for _, path := range runtime.ServicePaths() {
		if path == matrixPanicPath {
			found = true
		}
	}
	if !found {
		t.Fatalf("WithServices path %q not reported by Runtime.ServicePaths(): %v", matrixPanicPath, runtime.ServicePaths())
	}
}
