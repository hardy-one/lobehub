package assembly_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"

	agentv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent/agentv1connect"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	integrationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration/integrationv1connect"
	knowledgev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge/knowledgev1connect"
	modelv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model/modelv1connect"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"

	edgeapp "github.com/hardy-one/lobehub-native/internal/edge/app"
	"github.com/hardy-one/lobehub-native/internal/edge/assembly"
	authnstore "github.com/hardy-one/lobehub-native/internal/edge/authn/store"
	"github.com/hardy-one/lobehub-native/internal/platform/postgres/migrate"
)

const (
	defaultAdminDSN = "postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable"
	testDBPrefix    = "lobe_native_edge_assembly_"
	edgeTestKeyRaw  = "0123456789abcdef0123456789abcdef"
)

var (
	adminConn     *pgx.Conn
	adminDSN      string
	testRunPrefix string
	testDBName    string
	testDSN       string
	testDB        *sql.DB
	dbnamePattern = regexp.MustCompile(`(?i)(\bdbname\s*=\s*)\S+`)
)

func TestMain(m *testing.M) {
	os.Exit(runTestMain(m))
}

func runTestMain(m *testing.M) (exitCode int) {
	ctx := context.Background()
	conn, dsn, err := connectAdmin(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[edge assembly test] %v\n", err)
		return 1
	}
	defer func() { _ = conn.Close(context.Background()) }()
	adminConn, adminDSN = conn, dsn

	var version string
	var versionNum int
	if err := conn.QueryRow(ctx, "SELECT version(), current_setting('server_version_num')::int").Scan(&version, &versionNum); err != nil {
		fmt.Fprintf(os.Stderr, "[edge assembly test] query server version: %v\n", err)
		return 1
	}
	if versionNum < 170000 {
		fmt.Fprintf(os.Stderr, "[edge assembly test] PostgreSQL 17+ required, got %s (server_version_num=%d)\n", version, versionNum)
		return 1
	}

	var token [4]byte
	if _, err := rand.Read(token[:]); err != nil {
		fmt.Fprintf(os.Stderr, "[edge assembly test] generate run token: %v\n", err)
		return 1
	}
	testRunPrefix = fmt.Sprintf("%s%d_%s_", testDBPrefix, os.Getpid(), hex.EncodeToString(token[:]))
	testDBName = testRunPrefix + "main"

	createCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	err = createDatabaseWithRetry(createCtx, conn, testDBName)
	cancel()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[edge assembly test] create temporary database %s: %v\n", testDBName, err)
		return 1
	}
	fmt.Printf("[edge assembly test] created temporary database %s on %s\n", testDBName, version)

	defer func() {
		dropCtx, dropCancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer dropCancel()
		if _, err := conn.Exec(dropCtx, "DROP DATABASE IF EXISTS "+pgx.Identifier{testDBName}.Sanitize()+" WITH (FORCE)"); err != nil {
			fmt.Fprintf(os.Stderr, "[edge assembly test] drop temporary database %s: %v\n", testDBName, err)
			if exitCode == 0 {
				exitCode = 1
			}
			return
		}
		fmt.Printf("[edge assembly test] dropped temporary database %s\n", testDBName)

		rows, err := conn.Query(context.Background(),
			"SELECT datname FROM pg_database WHERE left(datname, length($1)) = $1 ORDER BY 1", testRunPrefix)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[edge assembly test] check temporary databases: %v\n", err)
			if exitCode == 0 {
				exitCode = 1
			}
			return
		}
		defer rows.Close()

		var leftovers []string
		for rows.Next() {
			var name string
			if scanErr := rows.Scan(&name); scanErr == nil {
				leftovers = append(leftovers, name)
			}
		}
		if len(leftovers) > 0 {
			fmt.Fprintf(os.Stderr, "[edge assembly test] temporary databases left behind: %s\n", strings.Join(leftovers, ", "))
			if exitCode == 0 {
				exitCode = 1
			}
		}
	}()

	testDSN, err = replaceDatabaseName(adminDSN, testDBName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[edge assembly test] build test DSN: %v\n", err)
		return 1
	}

	testDB, err = sql.Open("pgx", testDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[edge assembly test] open database/sql: %v\n", err)
		return 1
	}
	testDB.SetMaxOpenConns(8)
	testDB.SetMaxIdleConns(2)

	migrateCtx, migrateCancel := context.WithTimeout(ctx, 5*time.Minute)
	err = migrate.Up(migrateCtx, testDB)
	migrateCancel()
	if err != nil {
		_ = testDB.Close()
		fmt.Fprintf(os.Stderr, "[edge assembly test] apply Goose migrations: %v\n", err)
		return 1
	}

	exitCode = m.Run()
	if closeErr := testDB.Close(); closeErr != nil {
		fmt.Fprintf(os.Stderr, "[edge assembly test] close database: %v\n", closeErr)
		if exitCode == 0 {
			exitCode = 1
		}
	}
	return exitCode
}

func createDatabaseWithRetry(ctx context.Context, conn *pgx.Conn, name string) error {
	statement := "CREATE DATABASE " + pgx.Identifier{name}.Sanitize() + " TEMPLATE template0 ENCODING 'UTF8'"
	var lastErr error
	for attempt := 0; attempt < 30; attempt++ {
		_, err := conn.Exec(ctx, statement)
		if err == nil {
			return nil
		}
		lastErr = err
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "53200" {
			return err
		}
		wait := time.Duration(attempt+1) * 200 * time.Millisecond
		if wait > 2*time.Second {
			wait = 2 * time.Second
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return errors.Join(ctx.Err(), lastErr)
		case <-timer.C:
		}
	}
	return lastErr
}

func connectAdmin(ctx context.Context) (*pgx.Conn, string, error) {
	if explicit := strings.TrimSpace(os.Getenv("LOBE_NATIVE_TEST_POSTGRES_DSN")); explicit != "" {
		conn, err := pgx.Connect(ctx, explicit)
		if err != nil {
			return nil, "", fmt.Errorf("connect to PostgreSQL via LOBE_NATIVE_TEST_POSTGRES_DSN: %w", err)
		}
		return conn, explicit, nil
	}

	conn, err := pgx.Connect(ctx, defaultAdminDSN)
	if err == nil {
		return conn, defaultAdminDSN, nil
	}
	firstErr := err

	if pw := os.Getenv("POSTGRES_PASSWORD"); pw != "" {
		dsn := withPassword(defaultAdminDSN, "postgres", pw)
		if retry, retryErr := pgx.Connect(ctx, dsn); retryErr == nil {
			return retry, dsn, nil
		}
	}

	if pw := dockerPostgresPassword(ctx); pw != "" {
		dsn := withPassword(defaultAdminDSN, "postgres", pw)
		if retry, retryErr := pgx.Connect(ctx, dsn); retryErr == nil {
			return retry, dsn, nil
		}
	}

	return nil, "", fmt.Errorf("connect to PostgreSQL at 127.0.0.1:5432: %w", firstErr)
}

func withPassword(base, user, pw string) string {
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	u.User = url.UserPassword(user, pw)
	return u.String()
}

func dockerPostgresPassword(ctx context.Context) string {
	inspectCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(inspectCtx, "docker", "inspect", "lobe-postgres",
		"--format", "{{range .Config.Env}}{{println .}}{{end}}")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if value, ok := strings.CutPrefix(line, "POSTGRES_PASSWORD="); ok && value != "" {
			return value
		}
	}
	return ""
}

func replaceDatabaseName(dsn, dbName string) (string, error) {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return "", errors.New("empty DSN")
	}
	u, err := url.Parse(dsn)
	if err == nil && (u.Scheme == "postgres" || u.Scheme == "postgresql") {
		u.Path = "/" + dbName
		u.RawPath = ""
		return u.String(), nil
	}
	if dbnamePattern.MatchString(dsn) {
		return dbnamePattern.ReplaceAllString(dsn, "${1}"+dbName), nil
	}
	return dsn + " dbname=" + dbName, nil
}

func edgeTestSecret() string {
	return base64.StdEncoding.EncodeToString([]byte(edgeTestKeyRaw))
}

func loadTestConfig(t *testing.T, extra map[string]string) assembly.Config {
	t.Helper()
	env := map[string]string{
		assembly.EnvDatabaseURL:     testDSN,
		assembly.EnvKeyVaultsSecret: edgeTestSecret(),
		assembly.EnvAddr:            "127.0.0.1:0",
		assembly.EnvShutdownTimeout: "5s",
		assembly.EnvTracingDir:      t.TempDir(),
	}
	for key, value := range extra {
		if value == "" {
			delete(env, key)
			continue
		}
		env[key] = value
	}
	cfg, err := assembly.LoadConfig(func(name string) string { return env[name] })
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	return cfg
}

func newTestRuntime(
	t *testing.T,
	cfg assembly.Config,
	opts ...assembly.Option,
) (*assembly.Runtime, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	allOpts := append([]assembly.Option{assembly.WithLogger(logger)}, opts...)
	runtime, err := assembly.New(context.Background(), cfg, allOpts...)
	if err != nil {
		t.Fatalf("assembly.New: %v", err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("Runtime.Close: %v", err)
		}
	})
	return runtime, &logs
}

func doRequest(
	t *testing.T,
	client *http.Client,
	method string,
	target string,
	body []byte,
	headers map[string]string,
) (*http.Response, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		t.Fatalf("NewRequest %s %s: %v", method, target, err)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s %s response: %v", method, target, err)
	}
	return resp, data
}

func connectJSONHeaders(extra map[string]string) map[string]string {
	headers := map[string]string{
		"Content-Type":             "application/json",
		"Connect-Protocol-Version": "1",
	}
	for key, value := range extra {
		headers[key] = value
	}
	return headers
}

func assertConnectUnauthenticated(
	t *testing.T,
	name string,
	procedure string,
	resp *http.Response,
	body []byte,
) {
	t.Helper()
	if resp.StatusCode == http.StatusNotFound {
		t.Fatalf("%s returned 404 for %s; service is not mounted", name, procedure)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("%s status = %d, want 401; body=%s", name, resp.StatusCode, body)
	}
	var payload struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("%s response is not Connect JSON: %v; body=%s", name, err, body)
	}
	if payload.Code != "unauthenticated" {
		t.Fatalf("%s Connect code = %q, want unauthenticated; body=%s", name, payload.Code, body)
	}
}

func TestRuntimeRegistersAllDeliveredServices(t *testing.T) {
	cfg := loadTestConfig(t, nil)
	runtime, logs := newTestRuntime(t, cfg)
	if runtime.TracingStoreMode() != assembly.TracingStoreFile {
		t.Fatalf("TracingStoreMode = %q, want file", runtime.TracingStoreMode())
	}

	server := httptest.NewServer(runtime.Handler())
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 10 * time.Second}

	t.Run("healthz", func(t *testing.T) {
		resp, body := doRequest(t, client, http.MethodGet, server.URL+"/healthz", nil, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /healthz status = %d, want 200; body=%s", resp.StatusCode, body)
		}
		if got := resp.Header.Get("Content-Type"); got != "application/json" {
			t.Fatalf("Content-Type = %q, want application/json", got)
		}
		if string(body) != "{\"status\":\"ok\"}\n" {
			t.Fatalf("health body = %q", body)
		}
	})

	services := []struct {
		name      string
		procedure string
	}{
		{"identity.ResourcePermissionService", identityv1connect.ResourcePermissionServiceGetGeneralAccessProcedure},
		{"identity.IdentityService", identityv1connect.IdentityServiceListSessionsProcedure},
		{"identity.ApiKeyService", identityv1connect.ApiKeyServiceGetApiKeysProcedure},
		{"identity.AuthService", identityv1connect.AuthServiceGetUserProfileProcedure},
		{"identity.NotificationService", identityv1connect.NotificationServiceListNotificationsProcedure},
		{"identity.OauthAppService", identityv1connect.OauthAppServiceListOauthAppsProcedure},
		{"identity.OauthServerService", identityv1connect.OauthServerServiceListGrantsProcedure},
		{"identity.PushTokenService", identityv1connect.PushTokenServiceUnregisterPushTokenProcedure},
		{"identity.FavoriteService", identityv1connect.FavoriteServiceListFavoritesProcedure},
		{"identity.ResourceTransferRequestService", identityv1connect.ResourceTransferRequestServiceListTransferRequestsProcedure},
		{"model.ModelService", modelv1connect.ModelServiceListProvidersProcedure},
		{"model.GenerationService", modelv1connect.GenerationServiceListGenerationTopicsProcedure},
		{"model.UsageService", modelv1connect.UsageServiceFindByMonthProcedure},
		{"model.LLMGenerationTracingService", modelv1connect.LLMGenerationTracingServiceListRecentTracingsProcedure},
		{"agent.AgentService", agentv1connect.AgentServiceListAgentsProcedure},
		{"agent.AgentDocumentService", agentv1connect.AgentDocumentServiceListAgentDocumentsProcedure},
		{"agent.AgentShareService", agentv1connect.AgentShareServiceListAgentShareGrantsProcedure},
		{"agent.AgentLabelService", agentv1connect.AgentLabelServiceListAgentLabelsProcedure},
		{"conversation.ConversationService", conversationv1connect.ConversationServiceGetTopicsProcedure},
		{"conversation.TrashService", conversationv1connect.TrashServiceListTrashItemsProcedure},
		{"conversation.ChannelService", conversationv1connect.ChannelServiceListChannelsProcedure},
		{"conversation.ChannelOpsService", conversationv1connect.ChannelOpsServiceListChannelSectionsProcedure},
		{"conversation.MeetingService", conversationv1connect.MeetingServiceListMeetingsProcedure},
		{"conversation.ContactService", conversationv1connect.ContactServiceListContactsProcedure},
		{"conversation.ContactRequestService", conversationv1connect.ContactRequestServiceListContactRequestsProcedure},
		{"conversation.ContactTagService", conversationv1connect.ContactTagServiceListContactTagsProcedure},
		{"conversation.EmojiPackService", conversationv1connect.EmojiPackServiceListEmojiPacksProcedure},
		{"workspace.WorkspaceService", workspacev1connect.WorkspaceServiceGetWorkspaceProcedure},
		{"workspace.WorkspaceAuditService", workspacev1connect.WorkspaceAuditServiceListAuditLogsProcedure},
		{"workspace.ProjectService", workspacev1connect.ProjectServiceListProjectsProcedure},
		{"workspace.ProjectWorkingDirectoryService", workspacev1connect.ProjectWorkingDirectoryServiceListProjectWorkingDirectoriesProcedure},
		{"workspace.ProjectReviewService", workspacev1connect.ProjectReviewServiceListProjectCompletionReviewsProcedure},
		{"workspace.ProjectSiteService", workspacev1connect.ProjectSiteServiceListProjectSitesProcedure},
		{"workspace.ProjectAgentService", workspacev1connect.ProjectAgentServiceListProjectAgentsProcedure},
		{"workspace.ProjectChatGroupService", workspacev1connect.ProjectChatGroupServiceListProjectChatGroupsProcedure},
		{"workspace.TaskService", workspacev1connect.TaskServiceListTasksProcedure},
		{"workspace.TaskCommentService", workspacev1connect.TaskCommentServiceListTaskCommentsProcedure},
		{"workspace.TaskActivityService", workspacev1connect.TaskActivityServiceListTaskActivitiesProcedure},
		{"workspace.GoalService", workspacev1connect.GoalServiceListGoalsProcedure},
		{"workspace.WorkService", workspacev1connect.WorkServiceListWorksProcedure},
		{"agent.AgentQuotaService", agentv1connect.AgentQuotaServiceListQuotaWindowsProcedure},
		{"agent.AgentCronJobService", agentv1connect.AgentCronJobServiceListAgentCronJobsProcedure},
		{"agent.AgentHistoryJobService", agentv1connect.AgentHistoryJobServiceListAgentHistoryJobsProcedure},
		{"agent.OperationService", agentv1connect.OperationServiceListOperationsProcedure},
		{"agent.InterventionService", agentv1connect.InterventionServiceListInterventionsProcedure},
		{"agent.AgentEvalService", agentv1connect.AgentEvalServiceListBenchmarksProcedure},
		{"knowledge.KnowledgeService", knowledgev1connect.KnowledgeServiceGetKnowledgeBaseProcedure},
		{"knowledge.KnowledgeBaseOpsService", knowledgev1connect.KnowledgeBaseOpsServiceGetKnowledgeTreeHealthProcedure},
		{"knowledge.DocumentCommentService", knowledgev1connect.DocumentCommentServiceSummaryProcedure},
		{"knowledge.DocumentLikeService", knowledgev1connect.DocumentLikeServiceSummaryProcedure},
		{"knowledge.DocumentShareService", knowledgev1connect.DocumentShareServiceGetDocumentShareProcedure},
		{"knowledge.FileShareService", knowledgev1connect.FileShareServiceGetShareSettingsProcedure},
		{"knowledge.UserMemoryService", knowledgev1connect.UserMemoryServiceGetMemoryProcedure},
		{"knowledge.ExpertiseService", knowledgev1connect.ExpertiseServiceGetDomainProcedure},
		{"knowledge.FileService", knowledgev1connect.FileServiceListFilesProcedure},
		{"knowledge.UploadService", knowledgev1connect.UploadServiceListUploadsProcedure},
		{"integration.DeviceService", integrationv1connect.DeviceServiceListDevicesProcedure},
		{"integration.ConnectorService", integrationv1connect.ConnectorServiceGetConnectorProcedure},
		{"integration.ConnectorOAuthService", integrationv1connect.ConnectorOAuthServiceListConnectorLinksProcedure},
		{"integration.ConnectorToolService", integrationv1connect.ConnectorToolServiceListConnectorToolsProcedure},
		{"integration.ConnectorScopeService", integrationv1connect.ConnectorScopeServiceListConfigurableConnectorsProcedure},
		{"integration.InboundWebhookService", integrationv1connect.InboundWebhookServiceGetInboundWebhookProcedure},
		{"integration.AgentBotProviderService", integrationv1connect.AgentBotProviderServiceListBotProvidersProcedure},
		{"integration.SystemBotProviderService", integrationv1connect.SystemBotProviderServiceListSystemBotProvidersProcedure},
		{"integration.MessengerInstallationService", integrationv1connect.MessengerInstallationServiceListInstallationsProcedure},
		{"integration.MessengerAccountLinkService", integrationv1connect.MessengerAccountLinkServiceListMessengerLinksProcedure},
		{"integration.AgentInboxService", integrationv1connect.AgentInboxServiceListInboxMessagesProcedure},
		{"integration.PluginService", integrationv1connect.PluginServiceListInstalledPluginsProcedure},
		{"integration.SkillService", integrationv1connect.SkillServiceListSkillsProcedure},
		{"integration.AgentMailService", integrationv1connect.AgentMailServiceListAgentMailsProcedure},
	}

	for _, service := range services {
		t.Run(service.name, func(t *testing.T) {
			resp, body := doRequest(
				t,
				client,
				http.MethodPost,
				server.URL+service.procedure,
				[]byte("{}"),
				connectJSONHeaders(nil),
			)
			assertConnectUnauthenticated(t, service.name, service.procedure, resp, body)
		})
	}

	t.Run("public OauthHandoffService is mounted without authentication", func(t *testing.T) {
		resp, body := doRequest(
			t,
			client,
			http.MethodPost,
			server.URL+identityv1connect.OauthHandoffServiceOauthHandoffExistsProcedure,
			[]byte(`{"id":"lobe_edge_public_handoff","client":"desktop"}`),
			connectJSONHeaders(nil),
		)
		if resp.StatusCode == http.StatusNotFound {
			t.Fatal("OauthHandoffService returned 404; service is not mounted")
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("public OauthHandoffService status = %d, want 200; body=%s", resp.StatusCode, body)
		}
		var payload struct {
			Exists bool `json:"exists"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("public OauthHandoffService response is not JSON: %v; body=%s", err, body)
		}
		if payload.Exists {
			t.Fatal("OauthHandoffExists unexpectedly found a handoff")
		}
	})

	t.Run("unknown path stays 404", func(t *testing.T) {
		resp, _ := doRequest(
			t,
			client,
			http.MethodPost,
			server.URL+"/lobehub.v1.unknown.UnknownService/Ping",
			[]byte("{}"),
			connectJSONHeaders(nil),
		)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("unknown service status = %d, want 404", resp.StatusCode)
		}
	})

	t.Run("placeholder and internal services stay unmounted", func(t *testing.T) {
		for _, procedure := range []string{
			"/lobehub.v1.integration.IntegrationService/Ping",
			"/lobehub.internal.v1.WorkerService/Ping",
		} {
			resp, _ := doRequest(
				t,
				client,
				http.MethodPost,
				server.URL+procedure,
				[]byte("{}"),
				connectJSONHeaders(nil),
			)
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("%s status = %d, want 404", procedure, resp.StatusCode)
			}
		}
	})

	t.Run("comfyui webapi is mounted with 401 shape", func(t *testing.T) {
		resp, body := doRequest(
			t,
			client,
			http.MethodPost,
			server.URL+"/webapi/create-image/comfyui",
			[]byte("{}"),
			map[string]string{"Content-Type": "application/json"},
		)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("ComfyUI status = %d, want 401; body=%s", resp.StatusCode, body)
		}
		if got := resp.Header.Get("X-Auth-Required"); got != "true" {
			t.Fatalf("X-Auth-Required = %q, want true", got)
		}
	})

	t.Run("startup logs redact secrets", func(t *testing.T) {
		rendered := logs.String()
		forbidden := []string{edgeTestSecret()}
		if parsed, err := url.Parse(testDSN); err == nil && parsed.User != nil {
			if pw, ok := parsed.User.Password(); ok && pw != "" {
				forbidden = append(forbidden, pw)
			}
		}
		for _, value := range forbidden {
			if strings.Contains(rendered, value) {
				t.Fatal("startup logs leaked a secret")
			}
		}
	})
}

func TestRuntimeAuthenticatedAPIKeyRequest(t *testing.T) {
	ctx := context.Background()
	const (
		userID = "user_edge_assembly"
		keyID  = "ak_edge_assembly"
	)
	key := "sk-lh-" + strings.Repeat("a", 58)
	keyHash := authnstore.HashAPIKeyWithSecret(key, edgeTestSecret())

	if _, err := testDB.ExecContext(ctx, "DELETE FROM api_keys WHERE id = $1", keyID); err != nil {
		t.Fatalf("delete stale api key: %v", err)
	}
	if _, err := testDB.ExecContext(
		ctx,
		"INSERT INTO users (id) VALUES ($1) ON CONFLICT (id) DO NOTHING",
		userID,
	); err != nil {
		t.Fatalf("insert test user: %v", err)
	}
	if _, err := testDB.ExecContext(
		ctx,
		`INSERT INTO api_keys (id, name, key, key_hash, user_id, enabled)
		 VALUES ($1, $2, $3, $4, $5, true)`,
		keyID,
		"edge assembly test key",
		"encrypted-placeholder",
		keyHash,
		userID,
	); err != nil {
		t.Fatalf("insert test api key: %v", err)
	}
	const connectorID = "00000000-0000-0000-0000-000000007630"
	if _, err := testDB.ExecContext(ctx, "DELETE FROM user_connectors WHERE id = $1::uuid", connectorID); err != nil {
		t.Fatalf("delete stale test connector: %v", err)
	}
	if _, err := testDB.ExecContext(
		ctx,
		`INSERT INTO user_connectors (id, user_id, identifier, name, source_type, status, visibility)
		 VALUES ($1::uuid, $2, $3, $4, 'custom', 'disconnected', 'public')`,
		connectorID,
		userID,
		"edge-assembly-connector",
		"Edge Assembly Connector",
	); err != nil {
		t.Fatalf("insert test connector: %v", err)
	}
	cfg := loadTestConfig(t, nil)
	runtime, _ := newTestRuntime(t, cfg)
	server := httptest.NewServer(runtime.Handler())
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 10 * time.Second}

	resp, body := doRequest(
		t,
		client,
		http.MethodPost,
		server.URL+modelv1connect.LLMGenerationTracingServiceListRecentTracingsProcedure,
		[]byte("{}"),
		connectJSONHeaders(map[string]string{"X-API-Key": key}),
	)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("authenticated ListRecentTracings status = %d, want 200; body=%s", resp.StatusCode, body)
	}
	if !json.Valid(body) {
		t.Fatalf("authenticated response is not JSON: %s", body)
	}

	resp, body = doRequest(
		t,
		client,
		http.MethodPost,
		server.URL+agentv1connect.AgentServiceListAgentsProcedure,
		[]byte("{}"),
		connectJSONHeaders(map[string]string{"X-API-Key": key}),
	)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("authenticated AgentService.ListAgents status = %d, want 200; body=%s", resp.StatusCode, body)
	}
	if !json.Valid(body) {
		t.Fatalf("authenticated AgentService.ListAgents response is not JSON: %s", body)
	}

	resp, body = doRequest(
		t,
		client,
		http.MethodPost,
		server.URL+identityv1connect.NotificationServiceListNotificationsProcedure,
		[]byte("{}"),
		connectJSONHeaders(map[string]string{"X-API-Key": key}),
	)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("authenticated NotificationService.ListNotifications status = %d, want 200; body=%s", resp.StatusCode, body)
	}
	if !json.Valid(body) {
		t.Fatalf("authenticated NotificationService.ListNotifications response is not JSON: %s", body)
	}

	resp, body = doRequest(
		t,
		client,
		http.MethodPost,
		server.URL+integrationv1connect.PluginServiceListInstalledPluginsProcedure,
		[]byte("{}"),
		connectJSONHeaders(map[string]string{"X-API-Key": key}),
	)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("authenticated PluginService.ListInstalledPlugins status = %d, want 200; body=%s", resp.StatusCode, body)
	}
	if !json.Valid(body) {
		t.Fatalf("authenticated PluginService.ListInstalledPlugins response is not JSON: %s", body)
	}
	for _, request := range []struct {
		name      string
		procedure string
		body      string
	}{
		{"FileService.ListFiles", knowledgev1connect.FileServiceListFilesProcedure, "{}"},
		{"ConnectorOAuthService.ListConnectorLinks", integrationv1connect.ConnectorOAuthServiceListConnectorLinksProcedure, fmt.Sprintf(`{"connectorId":%q}`, connectorID)},
		{"ConnectorToolService.QueryConnectorTools", integrationv1connect.ConnectorToolServiceQueryConnectorToolsProcedure, "{}"},
		{"ConnectorScopeService.ListConfigurableConnectors", integrationv1connect.ConnectorScopeServiceListConfigurableConnectorsProcedure, "{}"},
		{"ProjectService.ListProjects", workspacev1connect.ProjectServiceListProjectsProcedure, "{}"},
		{"TaskService.ListTasks", workspacev1connect.TaskServiceListTasksProcedure, "{}"},
		{"AgentDocumentService.ListAgentDocuments", agentv1connect.AgentDocumentServiceListAgentDocumentsProcedure, "{}"},
		{"AgentLabelService.ListAgentLabels", agentv1connect.AgentLabelServiceListAgentLabelsProcedure, "{}"},
		{"UploadService.ListUploads", knowledgev1connect.UploadServiceListUploadsProcedure, "{}"},
		{"TrashService.ListTrashItems", conversationv1connect.TrashServiceListTrashItemsProcedure, "{}"},
		{"GoalService.ListGoals", workspacev1connect.GoalServiceListGoalsProcedure, "{}"},
		{"WorkService.ListWorks", workspacev1connect.WorkServiceListWorksProcedure, "{}"},
		{"AgentCronJobService.ListAgentCronJobs", agentv1connect.AgentCronJobServiceListAgentCronJobsProcedure, "{}"},
		{"AgentHistoryJobService.ListAgentHistoryJobs", agentv1connect.AgentHistoryJobServiceListAgentHistoryJobsProcedure, "{}"},
		{"OperationService.ListOperations", agentv1connect.OperationServiceListOperationsProcedure, "{}"},
		{"InterventionService.ListInterventions", agentv1connect.InterventionServiceListInterventionsProcedure, "{}"},
		{"ChannelService.ListChannels", conversationv1connect.ChannelServiceListChannelsProcedure, "{}"},
		{"OauthServerService.ListGrants", identityv1connect.OauthServerServiceListGrantsProcedure, "{}"},
		{"FavoriteService.ListFavorites", identityv1connect.FavoriteServiceListFavoritesProcedure, "{}"},
		{"AgentEvalService.ListBenchmarks", agentv1connect.AgentEvalServiceListBenchmarksProcedure, "{}"},
		{"ChannelOpsService.ListChannelSections", conversationv1connect.ChannelOpsServiceListChannelSectionsProcedure, "{}"},
	} {
		resp, body = doRequest(
			t,
			client,
			http.MethodPost,
			server.URL+request.procedure,
			[]byte(request.body),
			connectJSONHeaders(map[string]string{"X-API-Key": key}),
		)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("authenticated %s status = %d, want 200; body=%s", request.name, resp.StatusCode, body)
		}
		if !json.Valid(body) {
			t.Fatalf("authenticated %s response is not JSON: %s", request.name, body)
		}
	}
	for _, request := range []struct {
		name      string
		procedure string
	}{
		{"ProjectWorkingDirectoryService.ListProjectWorkingDirectories", workspacev1connect.ProjectWorkingDirectoryServiceListProjectWorkingDirectoriesProcedure},
		{"AgentShareService.ListAgentShareGrants", agentv1connect.AgentShareServiceListAgentShareGrantsProcedure},
		{"AgentQuotaService.ListQuotaWindows", agentv1connect.AgentQuotaServiceListQuotaWindowsProcedure},
		{"DocumentCommentService.Summary", knowledgev1connect.DocumentCommentServiceSummaryProcedure},
		{"DocumentLikeService.Summary", knowledgev1connect.DocumentLikeServiceSummaryProcedure},
		{"DocumentShareService.GetDocumentShare", knowledgev1connect.DocumentShareServiceGetDocumentShareProcedure},
		{"FileShareService.GetShareSettings", knowledgev1connect.FileShareServiceGetShareSettingsProcedure},
		{"KnowledgeBaseOpsService.GetKnowledgeTreeHealth", knowledgev1connect.KnowledgeBaseOpsServiceGetKnowledgeTreeHealthProcedure},
		{"ProjectReviewService.ListProjectCompletionReviews", workspacev1connect.ProjectReviewServiceListProjectCompletionReviewsProcedure},
		{"ProjectSiteService.ListProjectSites", workspacev1connect.ProjectSiteServiceListProjectSitesProcedure},
		{"ProjectAgentService.ListProjectAgents", workspacev1connect.ProjectAgentServiceListProjectAgentsProcedure},
		{"ProjectChatGroupService.ListProjectChatGroups", workspacev1connect.ProjectChatGroupServiceListProjectChatGroupsProcedure},
		{"ResourceTransferRequestService.ListTransferRequests", identityv1connect.ResourceTransferRequestServiceListTransferRequestsProcedure},
	} {
		resp, body = doRequest(
			t,
			client,
			http.MethodPost,
			server.URL+request.procedure,
			[]byte("{}"),
			connectJSONHeaders(map[string]string{"X-API-Key": key}),
		)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("authenticated %s status = %d, want 400 (handler validation, not authentication); body=%s", request.name, resp.StatusCode, body)
		}
		var payload struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("authenticated %s response is not Connect JSON: %v; body=%s", request.name, err, body)
		}
		if payload.Code != "invalid_argument" {
			t.Fatalf("authenticated %s Connect code = %q, want invalid_argument; body=%s", request.name, payload.Code, body)
		}
	}
	resp, body = doRequest(
		t,
		client,
		http.MethodPost,
		server.URL+workspacev1connect.WorkspaceAuditServiceListAuditLogsProcedure,
		[]byte("{}"),
		connectJSONHeaders(map[string]string{"X-API-Key": key}),
	)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("authenticated WorkspaceAuditService.ListAuditLogs status = %d, want 400 (failed_precondition, not authentication); body=%s", resp.StatusCode, body)
	}
	var auditPayload struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &auditPayload); err != nil {
		t.Fatalf("authenticated WorkspaceAuditService.ListAuditLogs response is not Connect JSON: %v; body=%s", err, body)
	}
	if auditPayload.Code != "failed_precondition" {
		t.Fatalf("authenticated WorkspaceAuditService.ListAuditLogs Connect code = %q, want failed_precondition; body=%s", auditPayload.Code, body)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		var lastUsed sql.NullTime
		err := testDB.QueryRowContext(ctx, "SELECT last_used_at FROM api_keys WHERE id = $1", keyID).Scan(&lastUsed)
		if err != nil {
			t.Fatalf("query last_used_at: %v", err)
		}
		if lastUsed.Valid {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("last_used_at was not updated after API key authentication")
		}
		time.Sleep(25 * time.Millisecond)
	}

	invalidKey := "sk-lh-" + strings.Repeat("b", 58)
	resp, body = doRequest(
		t,
		client,
		http.MethodPost,
		server.URL+modelv1connect.LLMGenerationTracingServiceListRecentTracingsProcedure,
		[]byte("{}"),
		connectJSONHeaders(map[string]string{"X-API-Key": invalidKey}),
	)
	assertConnectUnauthenticated(t, "invalid api key", "ListRecentTracings", resp, body)
}

func TestRuntimeServeGracefulShutdown(t *testing.T) {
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

	client := &http.Client{Timeout: time.Second}
	healthURL := "http://" + listener.Addr().String() + "/healthz"
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, getErr := client.Get(healthURL)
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

	cancel()
	select {
	case err := <-serveDone:
		if err != nil {
			t.Fatalf("Serve returned %v, want nil after graceful shutdown", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not return after graceful shutdown")
	}

	if _, err := client.Get(healthURL); err == nil {
		t.Fatal("listener still accepted requests after graceful shutdown")
	}
	if err := runtime.Close(); err != nil {
		t.Fatalf("idempotent Runtime.Close: %v", err)
	}
}

func TestRuntimeMountsExtraRoute(t *testing.T) {
	cfg := loadTestConfig(t, nil)
	runtime, _ := newTestRuntime(t, cfg, assembly.WithExtraRoutes(edgeapp.Route{
		Pattern: "/internal/edge-ping",
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}),
	}))

	server := httptest.NewServer(runtime.Handler())
	t.Cleanup(server.Close)
	client := &http.Client{Timeout: 10 * time.Second}
	resp, _ := doRequest(t, client, http.MethodGet, server.URL+"/internal/edge-ping", nil, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("extra route status = %d, want 204", resp.StatusCode)
	}
}

func TestNewRejectsUnreachableDatabaseWithoutLeaking(t *testing.T) {
	const dbMarker = "edge-unreachable-test-marker"
	u := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword("postgres", dbMarker),
		Host:     "127.0.0.1:1",
		Path:     "/postgres",
		RawQuery: "sslmode=disable&connect_timeout=1",
	}
	cfg, err := assembly.LoadConfig(func(name string) string {
		switch name {
		case assembly.EnvDatabaseURL:
			return u.String()
		case assembly.EnvKeyVaultsSecret:
			return edgeTestSecret()
		case assembly.EnvAddr:
			return "127.0.0.1:0"
		default:
			return ""
		}
	})
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}

	start := time.Now()
	runtime, err := assembly.New(context.Background(), cfg)
	if err == nil {
		_ = runtime.Close()
		t.Fatal("New succeeded against an unreachable PostgreSQL port")
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("New took %s to fail; connect_timeout was not honored", elapsed)
	}
	if strings.Contains(err.Error(), dbMarker) {
		t.Fatal("PostgreSQL connection error leaked the database marker")
	}
}

func TestNewFailsWhenS3TracingIsEnabledButUnconfigured(t *testing.T) {
	for _, name := range []string{
		"S3_ACCESS_KEY_ID",
		"S3_SECRET_ACCESS_KEY",
		"S3_ENDPOINT",
		"S3_INTERNAL_ENDPOINT",
		"S3_REGION",
		"S3_BUCKET",
		"S3_ENABLE_PATH_STYLE",
		"S3_SET_ACL",
		"S3_PREVIEW_URL_EXPIRE_IN",
		"S3_PUBLIC_DOMAIN",
		"NEXT_PUBLIC_S3_DOMAIN",
	} {
		t.Setenv(name, "")
	}

	cfg := loadTestConfig(t, map[string]string{
		assembly.EnvEnableTracingS3: "1",
		assembly.EnvTracingDir:      "",
	})
	runtime, err := assembly.New(context.Background(), cfg)
	if err == nil {
		_ = runtime.Close()
		t.Fatal("New succeeded with S3 tracing enabled but unconfigured")
	}
	if !strings.Contains(err.Error(), "S3 tracing payload store") {
		t.Fatalf("error = %v, want explicit S3 tracing store failure", err)
	}
	if strings.Contains(err.Error(), edgeTestSecret()) {
		t.Fatal("S3 tracing configuration error leaked a secret")
	}
}

func TestRuntimeTracingDisabledWhenNotConfigured(t *testing.T) {
	cfg := loadTestConfig(t, map[string]string{
		assembly.EnvTracingDir: "",
		assembly.EnvNodeEnv:    "",
	})
	runtime, _ := newTestRuntime(t, cfg)
	if runtime.TracingStoreMode() != assembly.TracingStoreDisabled {
		t.Fatalf("TracingStoreMode = %q, want disabled", runtime.TracingStoreMode())
	}
}

func TestRuntimeInternalOperationAuthAssembly(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey: %v", err)
	}
	n := base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes())
	e := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes())
	jwks := fmt.Sprintf(`{"keys":[{"kty":"RSA","alg":"RS256","kid":"edge-internal-kid","n":%q,"e":%q}]}`, n, e)
	cfg := loadTestConfig(t, map[string]string{assembly.EnvInternalJWKS: jwks})
	runtime, _ := newTestRuntime(t, cfg)
	if runtime.InternalVerifier() == nil {
		t.Fatal("Runtime.InternalVerifier() is nil with LOBE_INTERNAL_JWKS configured")
	}
	if runtime.OperationLiveness() == nil {
		t.Fatal("Runtime.OperationLiveness() is nil")
	}
}
