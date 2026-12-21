package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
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
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
	authnstore "github.com/hardy-one/lobehub-native/internal/edge/authn/store"
	"github.com/hardy-one/lobehub-native/internal/platform/postgres/migrate"
)

const (
	defaultAdminDSN = "postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable"
	testDBPrefix    = "lobe_native_edge_cmdcore_"
	testKeyRaw      = "0123456789abcdef0123456789abcdef"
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
		fmt.Fprintf(os.Stderr, "[lobe-core test] %v\n", err)
		return 1
	}
	defer func() { _ = conn.Close(context.Background()) }()
	adminConn, adminDSN = conn, dsn

	var version string
	var versionNum int
	if err := conn.QueryRow(ctx, "SELECT version(), current_setting('server_version_num')::int").Scan(&version, &versionNum); err != nil {
		fmt.Fprintf(os.Stderr, "[lobe-core test] query server version: %v\n", err)
		return 1
	}
	if versionNum < 170000 {
		fmt.Fprintf(os.Stderr, "[lobe-core test] PostgreSQL 17+ required, got %s (server_version_num=%d)\n", version, versionNum)
		return 1
	}

	var token [4]byte
	if _, err := rand.Read(token[:]); err != nil {
		fmt.Fprintf(os.Stderr, "[lobe-core test] generate run token: %v\n", err)
		return 1
	}
	testRunPrefix = fmt.Sprintf("%s%d_%s_", testDBPrefix, os.Getpid(), hex.EncodeToString(token[:]))
	testDBName = testRunPrefix + "main"

	createCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	err = createDatabaseWithRetry(createCtx, conn, testDBName)
	cancel()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[lobe-core test] create temporary database %s: %v\n", testDBName, err)
		return 1
	}
	fmt.Printf("[lobe-core test] created temporary database %s on %s\n", testDBName, version)

	defer func() {
		dropCtx, dropCancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer dropCancel()
		if _, err := conn.Exec(dropCtx, "DROP DATABASE IF EXISTS "+pgx.Identifier{testDBName}.Sanitize()+" WITH (FORCE)"); err != nil {
			fmt.Fprintf(os.Stderr, "[lobe-core test] drop temporary database %s: %v\n", testDBName, err)
			if exitCode == 0 {
				exitCode = 1
			}
			return
		}
		fmt.Printf("[lobe-core test] dropped temporary database %s\n", testDBName)

		rows, err := conn.Query(context.Background(),
			"SELECT datname FROM pg_database WHERE left(datname, length($1)) = $1 ORDER BY 1", testRunPrefix)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[lobe-core test] check temporary databases: %v\n", err)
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
			fmt.Fprintf(os.Stderr, "[lobe-core test] temporary databases left behind: %s\n", strings.Join(leftovers, ", "))
			if exitCode == 0 {
				exitCode = 1
			}
		}
	}()

	testDSN, err = replaceDatabaseName(adminDSN, testDBName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[lobe-core test] build test DSN: %v\n", err)
		return 1
	}

	testDB, err = sql.Open("pgx", testDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[lobe-core test] open database/sql: %v\n", err)
		return 1
	}
	testDB.SetMaxOpenConns(8)
	testDB.SetMaxIdleConns(2)

	migrateCtx, migrateCancel := context.WithTimeout(ctx, 5*time.Minute)
	err = migrate.Up(migrateCtx, testDB)
	migrateCancel()
	if err != nil {
		_ = testDB.Close()
		fmt.Fprintf(os.Stderr, "[lobe-core test] apply Goose migrations: %v\n", err)
		return 1
	}

	exitCode = m.Run()
	if closeErr := testDB.Close(); closeErr != nil {
		fmt.Fprintf(os.Stderr, "[lobe-core test] close database: %v\n", closeErr)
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

// syncBuffer is a goroutine-safe writer for slog output.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func configureRunEnv(t *testing.T) {
	t.Helper()
	for _, name := range configEnvNames {
		t.Setenv(name, "")
	}
	t.Setenv("DATABASE_URL", testDSN)
	t.Setenv("KEY_VAULTS_SECRET", base64.StdEncoding.EncodeToString([]byte(testKeyRaw)))
	t.Setenv("LOBE_CORE_ADDR", "127.0.0.1:0")
	t.Setenv("LOBE_CORE_SHUTDOWN_TIMEOUT", "5s")
	t.Setenv("LOBE_CORE_TRACING_DIR", t.TempDir())
}

var listeningAddrPattern = regexp.MustCompile(`msg="lobe-core listening" addr=([^\s]+)`)

func waitForListeningAddr(t *testing.T, output *syncBuffer, done <-chan error) string {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		if matches := listeningAddrPattern.FindStringSubmatch(output.String()); len(matches) == 2 {
			return matches[1]
		}
		select {
		case err := <-done:
			t.Fatalf("run exited before listening: %v; output=%s", err, output.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("run did not log a listening address; output=%s", output.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func waitForHealth(t *testing.T, client *http.Client, baseURL string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := client.Get(baseURL + "/healthz")
		if err == nil {
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				if string(body) != "{\"status\":\"ok\"}\n" {
					t.Fatalf("health body = %q", body)
				}
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("health endpoint did not become ready: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func assertToolRegistryLogged(t *testing.T, output string) {
	t.Helper()
	if !strings.Contains(output, "tier1_tools=36") {
		t.Fatalf("lobe-core startup output missing tier1_tools=36:\n%s", output)
	}
}

func postConnectJSON(
	t *testing.T,
	client *http.Client,
	target string,
	headers map[string]string,
) (*http.Response, []byte) {
	t.Helper()
	return postConnectJSONBody(t, client, target, []byte("{}"), headers)
}

func postConnectJSONBody(
	t *testing.T,
	client *http.Client,
	target string,
	body []byte,
	headers map[string]string,
) (*http.Response, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequest %s: %v", target, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", target, err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s response: %v", target, err)
	}
	return resp, respBody
}

func TestRunServesHealthNewServicesAndGracefulShutdown(t *testing.T) {
	ctx := context.Background()
	const (
		userID = "user_edge_cmdcore"
		keyID  = "ak_edge_cmdcore"
	)
	key := "sk-lh-" + strings.Repeat("a", 58)
	keyHash := authnstore.HashAPIKeyWithSecret(key, base64.StdEncoding.EncodeToString([]byte(testKeyRaw)))

	if _, err := testDB.ExecContext(ctx, "DELETE FROM api_keys WHERE id = $1", keyID); err != nil {
		t.Fatalf("delete stale api key: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, "INSERT INTO users (id) VALUES ($1) ON CONFLICT (id) DO NOTHING", userID); err != nil {
		t.Fatalf("insert test user: %v", err)
	}
	if _, err := testDB.ExecContext(
		ctx,
		`INSERT INTO api_keys (id, name, key, key_hash, user_id, enabled)
		 VALUES ($1, $2, $3, $4, $5, true)`,
		keyID,
		"lobe-core e2e test key",
		"encrypted-placeholder",
		keyHash,
		userID,
	); err != nil {
		t.Fatalf("insert test api key: %v", err)
	}
	const connectorID = "00000000-0000-0000-0000-000000007631"
	if _, err := testDB.ExecContext(ctx, "DELETE FROM user_connectors WHERE id = $1::uuid", connectorID); err != nil {
		t.Fatalf("delete stale test connector: %v", err)
	}
	if _, err := testDB.ExecContext(
		ctx,
		`INSERT INTO user_connectors (id, user_id, identifier, name, source_type, status, visibility)
		 VALUES ($1::uuid, $2, $3, $4, 'custom', 'disconnected', 'public')`,
		connectorID,
		userID,
		"lobe-core-e2e-connector",
		"Lobe Core E2E Connector",
	); err != nil {
		t.Fatalf("insert test connector: %v", err)
	}

	configureRunEnv(t)

	runCtx, cancel := context.WithCancel(context.Background())
	output := &syncBuffer{}
	runDone := make(chan error, 1)
	go func() {
		runDone <- run(runCtx, output)
	}()

	addr := waitForListeningAddr(t, output, runDone)
	baseURL := "http://" + addr
	client := &http.Client{Timeout: 5 * time.Second}
	waitForHealth(t, client, baseURL)
	assertToolRegistryLogged(t, output.String())

	t.Run("healthz", func(t *testing.T) {
		resp, err := client.Get(baseURL + "/healthz")
		if err != nil {
			t.Fatalf("GET /healthz: %v", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK || string(body) != "{\"status\":\"ok\"}\n" {
			t.Fatalf("GET /healthz = %d %q", resp.StatusCode, body)
		}
	})

	newServiceProcedures := []struct {
		name      string
		procedure string
	}{
		{"identity.AuthService", identityv1connect.AuthServiceGetUserProfileProcedure},
		{"agent.AgentService", agentv1connect.AgentServiceListAgentsProcedure},
		{"integration.AgentBotProviderService", integrationv1connect.AgentBotProviderServiceListBotProvidersProcedure},
		{"integration.SystemBotProviderService", integrationv1connect.SystemBotProviderServiceListSystemBotProvidersProcedure},
		{"integration.MessengerInstallationService", integrationv1connect.MessengerInstallationServiceListInstallationsProcedure},
		{"integration.MessengerAccountLinkService", integrationv1connect.MessengerAccountLinkServiceListMessengerLinksProcedure},
		{"integration.AgentInboxService", integrationv1connect.AgentInboxServiceListInboxMessagesProcedure},
		{"identity.NotificationService", identityv1connect.NotificationServiceListNotificationsProcedure},
		{"identity.OauthAppService", identityv1connect.OauthAppServiceListOauthAppsProcedure},
		{"identity.OauthServerService", identityv1connect.OauthServerServiceListGrantsProcedure},
		{"identity.PushTokenService", identityv1connect.PushTokenServiceUnregisterPushTokenProcedure},
		{"identity.FavoriteService", identityv1connect.FavoriteServiceListFavoritesProcedure},
		{"identity.ResourceTransferRequestService", identityv1connect.ResourceTransferRequestServiceListTransferRequestsProcedure},
		{"integration.PluginService", integrationv1connect.PluginServiceListInstalledPluginsProcedure},
		{"integration.SkillService", integrationv1connect.SkillServiceListSkillsProcedure},
		{"knowledge.FileService", knowledgev1connect.FileServiceListFilesProcedure},
		{"integration.ConnectorOAuthService", integrationv1connect.ConnectorOAuthServiceListConnectorLinksProcedure},
		{"integration.ConnectorToolService", integrationv1connect.ConnectorToolServiceListConnectorToolsProcedure},
		{"integration.ConnectorScopeService", integrationv1connect.ConnectorScopeServiceListConfigurableConnectorsProcedure},
		{"workspace.ProjectService", workspacev1connect.ProjectServiceListProjectsProcedure},
		{"workspace.ProjectWorkingDirectoryService", workspacev1connect.ProjectWorkingDirectoryServiceListProjectWorkingDirectoriesProcedure},
		{"workspace.ProjectReviewService", workspacev1connect.ProjectReviewServiceListProjectCompletionReviewsProcedure},
		{"workspace.ProjectSiteService", workspacev1connect.ProjectSiteServiceListProjectSitesProcedure},
		{"workspace.ProjectAgentService", workspacev1connect.ProjectAgentServiceListProjectAgentsProcedure},
		{"workspace.ProjectChatGroupService", workspacev1connect.ProjectChatGroupServiceListProjectChatGroupsProcedure},
		{"workspace.WorkspaceAuditService", workspacev1connect.WorkspaceAuditServiceListAuditLogsProcedure},
		{"workspace.TaskService", workspacev1connect.TaskServiceListTasksProcedure},
		{"agent.AgentDocumentService", agentv1connect.AgentDocumentServiceListAgentDocumentsProcedure},
		{"agent.AgentShareService", agentv1connect.AgentShareServiceListAgentShareGrantsProcedure},
		{"agent.AgentLabelService", agentv1connect.AgentLabelServiceListAgentLabelsProcedure},
		{"knowledge.UploadService", knowledgev1connect.UploadServiceListUploadsProcedure},
		{"conversation.TrashService", conversationv1connect.TrashServiceListTrashItemsProcedure},
		{"conversation.ChannelService", conversationv1connect.ChannelServiceListChannelsProcedure},
		{"conversation.ChannelOpsService", conversationv1connect.ChannelOpsServiceListChannelSectionsProcedure},
		{"workspace.GoalService", workspacev1connect.GoalServiceListGoalsProcedure},
		{"workspace.WorkService", workspacev1connect.WorkServiceListWorksProcedure},
		{"agent.AgentQuotaService", agentv1connect.AgentQuotaServiceListQuotaWindowsProcedure},
		{"agent.AgentCronJobService", agentv1connect.AgentCronJobServiceListAgentCronJobsProcedure},
		{"agent.AgentHistoryJobService", agentv1connect.AgentHistoryJobServiceListAgentHistoryJobsProcedure},
		{"agent.OperationService", agentv1connect.OperationServiceListOperationsProcedure},
		{"agent.InterventionService", agentv1connect.InterventionServiceListInterventionsProcedure},
		{"agent.AgentEvalService", agentv1connect.AgentEvalServiceListBenchmarksProcedure},
		{"knowledge.KnowledgeBaseOpsService", knowledgev1connect.KnowledgeBaseOpsServiceGetKnowledgeTreeHealthProcedure},
		{"knowledge.DocumentCommentService", knowledgev1connect.DocumentCommentServiceSummaryProcedure},
		{"knowledge.DocumentLikeService", knowledgev1connect.DocumentLikeServiceSummaryProcedure},
		{"knowledge.DocumentShareService", knowledgev1connect.DocumentShareServiceGetDocumentShareProcedure},
		{"knowledge.FileShareService", knowledgev1connect.FileShareServiceGetShareSettingsProcedure},
	}

	for _, service := range newServiceProcedures {
		t.Run(service.name, func(t *testing.T) {
			resp, body := postConnectJSON(t, client, baseURL+service.procedure, nil)
			if resp.StatusCode == http.StatusNotFound {
				t.Fatalf("%s returned 404 for %s; service is not mounted", service.name, service.procedure)
			}
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("%s status = %d, want 401; body=%s", service.name, resp.StatusCode, body)
			}
			var payload struct {
				Code string `json:"code"`
			}
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatalf("%s response is not Connect JSON: %v; body=%s", service.name, err, body)
			}
			if payload.Code != "unauthenticated" {
				t.Fatalf("%s Connect code = %q, want unauthenticated; body=%s", service.name, payload.Code, body)
			}
		})
	}

	t.Run("public OauthHandoffService is mounted without authentication", func(t *testing.T) {
		resp, body := postConnectJSONBody(
			t,
			client,
			baseURL+identityv1connect.OauthHandoffServiceOauthHandoffExistsProcedure,
			[]byte(`{"id":"lobe_edge_public_handoff","client":"desktop"}`),
			nil,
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

	t.Run("api key authenticated AgentService", func(t *testing.T) {
		resp, body := postConnectJSON(
			t,
			client,
			baseURL+agentv1connect.AgentServiceListAgentsProcedure,
			map[string]string{"X-API-Key": key},
		)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("authenticated AgentService.ListAgents status = %d, want 200; body=%s", resp.StatusCode, body)
		}
		if !json.Valid(body) {
			t.Fatalf("authenticated AgentService.ListAgents response is not JSON: %s", body)
		}
	})

	t.Run("api key authenticated NotificationService", func(t *testing.T) {
		resp, body := postConnectJSON(
			t,
			client,
			baseURL+identityv1connect.NotificationServiceListNotificationsProcedure,
			map[string]string{"X-API-Key": key},
		)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("authenticated NotificationService.ListNotifications status = %d, want 200; body=%s", resp.StatusCode, body)
		}
		if !json.Valid(body) {
			t.Fatalf("authenticated NotificationService.ListNotifications response is not JSON: %s", body)
		}
	})
	t.Run("api key authenticated new knowledge and connector services", func(t *testing.T) {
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
			resp, body := postConnectJSONBody(
				t,
				client,
				baseURL+request.procedure,
				[]byte(request.body),
				map[string]string{"X-API-Key": key},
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
			{"KnowledgeBaseOpsService.GetKnowledgeTreeHealth", knowledgev1connect.KnowledgeBaseOpsServiceGetKnowledgeTreeHealthProcedure},
			{"DocumentCommentService.Summary", knowledgev1connect.DocumentCommentServiceSummaryProcedure},
			{"DocumentLikeService.Summary", knowledgev1connect.DocumentLikeServiceSummaryProcedure},
			{"DocumentShareService.GetDocumentShare", knowledgev1connect.DocumentShareServiceGetDocumentShareProcedure},
			{"FileShareService.GetShareSettings", knowledgev1connect.FileShareServiceGetShareSettingsProcedure},
			{"ProjectReviewService.ListProjectCompletionReviews", workspacev1connect.ProjectReviewServiceListProjectCompletionReviewsProcedure},
			{"ProjectSiteService.ListProjectSites", workspacev1connect.ProjectSiteServiceListProjectSitesProcedure},
			{"ProjectAgentService.ListProjectAgents", workspacev1connect.ProjectAgentServiceListProjectAgentsProcedure},
			{"ProjectChatGroupService.ListProjectChatGroups", workspacev1connect.ProjectChatGroupServiceListProjectChatGroupsProcedure},
			{"ResourceTransferRequestService.ListTransferRequests", identityv1connect.ResourceTransferRequestServiceListTransferRequestsProcedure},
		} {
			resp, body := postConnectJSON(
				t,
				client,
				baseURL+request.procedure,
				map[string]string{"X-API-Key": key},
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
		resp, body := postConnectJSON(
			t,
			client,
			baseURL+workspacev1connect.WorkspaceAuditServiceListAuditLogsProcedure,
			map[string]string{"X-API-Key": key},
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
	})

	t.Run("placeholder and internal services stay 404", func(t *testing.T) {
		for _, procedure := range []string{
			"/lobehub.v1.integration.IntegrationService/Ping",
			"/lobehub.v1.model.ModelService/Ping",
			"/lobehub.internal.v1.WorkerService/Ping",
		} {
			resp, _ := postConnectJSON(t, client, baseURL+procedure, nil)
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("%s status = %d, want 404", procedure, resp.StatusCode)
			}
		}
	})

	t.Run("unknown path stays 404", func(t *testing.T) {
		resp, _ := postConnectJSON(t, client, baseURL+"/lobehub.v1.unknown.UnknownService/Ping", nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("unknown service status = %d, want 404", resp.StatusCode)
		}
	})

	cancel()
	select {
	case err := <-runDone:
		if err != nil {
			t.Fatalf("run returned %v, want nil after graceful shutdown", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("run did not return after graceful shutdown")
	}

	if _, err := client.Get(baseURL + "/healthz"); err == nil {
		t.Fatal("listener still accepted requests after graceful shutdown")
	}
	if !strings.Contains(output.String(), "lobe-core stopped") {
		t.Fatalf("output does not record shutdown; output=%s", output.String())
	}
}

func TestBinarySmokeNewServices(t *testing.T) {
	ctx := context.Background()
	const (
		userID = "user_edge_cmdcore_bin"
		keyID  = "ak_edge_cmdcore_bin"
	)
	key := "sk-lh-" + strings.Repeat("c", 58)
	keyHash := authnstore.HashAPIKeyWithSecret(key, base64.StdEncoding.EncodeToString([]byte(testKeyRaw)))

	if _, err := testDB.ExecContext(ctx, "DELETE FROM api_keys WHERE id = $1", keyID); err != nil {
		t.Fatalf("delete stale api key: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, "INSERT INTO users (id) VALUES ($1) ON CONFLICT (id) DO NOTHING", userID); err != nil {
		t.Fatalf("insert test user: %v", err)
	}
	if _, err := testDB.ExecContext(
		ctx,
		`INSERT INTO api_keys (id, name, key, key_hash, user_id, enabled)
		 VALUES ($1, $2, $3, $4, $5, true)`,
		keyID,
		"lobe-core binary smoke test key",
		"encrypted-placeholder-binary",
		keyHash,
		userID,
	); err != nil {
		t.Fatalf("insert test api key: %v", err)
	}
	const connectorID = "00000000-0000-0000-0000-000000007632"
	if _, err := testDB.ExecContext(ctx, "DELETE FROM user_connectors WHERE id = $1::uuid", connectorID); err != nil {
		t.Fatalf("delete stale test connector: %v", err)
	}
	if _, err := testDB.ExecContext(
		ctx,
		`INSERT INTO user_connectors (id, user_id, identifier, name, source_type, status, visibility)
		 VALUES ($1::uuid, $2, $3, $4, 'custom', 'disconnected', 'public')`,
		connectorID,
		userID,
		"lobe-core-binary-connector",
		"Lobe Core Binary Connector",
	); err != nil {
		t.Fatalf("insert test connector: %v", err)
	}

	binPath := t.TempDir() + "/lobe-core"
	build := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build lobe-core: %v\n%s", err, out)
	}

	secret := base64.StdEncoding.EncodeToString([]byte(testKeyRaw))
	cmd := exec.Command(binPath)
	cmd.Env = []string{
		"DATABASE_URL=" + testDSN,
		"KEY_VAULTS_SECRET=" + secret,
		"LOBE_CORE_ADDR=127.0.0.1:0",
		"LOBE_CORE_SHUTDOWN_TIMEOUT=5s",
		"LOBE_CORE_TRACING_DIR=" + t.TempDir(),
	}
	output := &syncBuffer{}
	cmd.Stderr = output
	if err := cmd.Start(); err != nil {
		t.Fatalf("start lobe-core binary: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()
	addr := waitForListeningAddr(t, output, waitDone)
	baseURL := "http://" + addr
	client := &http.Client{Timeout: 5 * time.Second}
	waitForHealth(t, client, baseURL)
	assertToolRegistryLogged(t, output.String())

	newServiceProcedures := []struct {
		name      string
		procedure string
	}{
		{"knowledge.FileService", knowledgev1connect.FileServiceListFilesProcedure},
		{"integration.ConnectorOAuthService", integrationv1connect.ConnectorOAuthServiceListConnectorLinksProcedure},
		{"integration.ConnectorToolService", integrationv1connect.ConnectorToolServiceListConnectorToolsProcedure},
		{"integration.ConnectorScopeService", integrationv1connect.ConnectorScopeServiceListConfigurableConnectorsProcedure},
		{"workspace.ProjectService", workspacev1connect.ProjectServiceListProjectsProcedure},
		{"workspace.ProjectWorkingDirectoryService", workspacev1connect.ProjectWorkingDirectoryServiceListProjectWorkingDirectoriesProcedure},
		{"workspace.ProjectReviewService", workspacev1connect.ProjectReviewServiceListProjectCompletionReviewsProcedure},
		{"workspace.ProjectSiteService", workspacev1connect.ProjectSiteServiceListProjectSitesProcedure},
		{"workspace.ProjectAgentService", workspacev1connect.ProjectAgentServiceListProjectAgentsProcedure},
		{"workspace.ProjectChatGroupService", workspacev1connect.ProjectChatGroupServiceListProjectChatGroupsProcedure},
		{"workspace.TaskService", workspacev1connect.TaskServiceListTasksProcedure},
		{"agent.AgentDocumentService", agentv1connect.AgentDocumentServiceListAgentDocumentsProcedure},
		{"agent.AgentShareService", agentv1connect.AgentShareServiceListAgentShareGrantsProcedure},
		{"agent.AgentLabelService", agentv1connect.AgentLabelServiceListAgentLabelsProcedure},
		{"knowledge.UploadService", knowledgev1connect.UploadServiceListUploadsProcedure},
		{"conversation.TrashService", conversationv1connect.TrashServiceListTrashItemsProcedure},
		{"conversation.ChannelService", conversationv1connect.ChannelServiceListChannelsProcedure},
		{"conversation.ChannelOpsService", conversationv1connect.ChannelOpsServiceListChannelSectionsProcedure},
		{"workspace.GoalService", workspacev1connect.GoalServiceListGoalsProcedure},
		{"workspace.WorkService", workspacev1connect.WorkServiceListWorksProcedure},
		{"agent.AgentQuotaService", agentv1connect.AgentQuotaServiceListQuotaWindowsProcedure},
		{"agent.AgentCronJobService", agentv1connect.AgentCronJobServiceListAgentCronJobsProcedure},
		{"agent.AgentHistoryJobService", agentv1connect.AgentHistoryJobServiceListAgentHistoryJobsProcedure},
		{"agent.OperationService", agentv1connect.OperationServiceListOperationsProcedure},
		{"agent.InterventionService", agentv1connect.InterventionServiceListInterventionsProcedure},
		{"agent.AgentEvalService", agentv1connect.AgentEvalServiceListBenchmarksProcedure},
		{"identity.OauthServerService", identityv1connect.OauthServerServiceListGrantsProcedure},
		{"identity.FavoriteService", identityv1connect.FavoriteServiceListFavoritesProcedure},
		{"identity.ResourceTransferRequestService", identityv1connect.ResourceTransferRequestServiceListTransferRequestsProcedure},
		{"workspace.WorkspaceAuditService", workspacev1connect.WorkspaceAuditServiceListAuditLogsProcedure},
		{"knowledge.KnowledgeBaseOpsService", knowledgev1connect.KnowledgeBaseOpsServiceGetKnowledgeTreeHealthProcedure},
		{"knowledge.DocumentCommentService", knowledgev1connect.DocumentCommentServiceSummaryProcedure},
		{"knowledge.DocumentLikeService", knowledgev1connect.DocumentLikeServiceSummaryProcedure},
		{"knowledge.DocumentShareService", knowledgev1connect.DocumentShareServiceGetDocumentShareProcedure},
		{"knowledge.FileShareService", knowledgev1connect.FileShareServiceGetShareSettingsProcedure},
	}
	for _, service := range newServiceProcedures {
		t.Run(service.name, func(t *testing.T) {
			resp, body := postConnectJSON(t, client, baseURL+service.procedure, nil)
			if resp.StatusCode == http.StatusNotFound {
				t.Fatalf("%s returned 404 for %s; service is not mounted", service.name, service.procedure)
			}
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("%s status = %d, want 401; body=%s", service.name, resp.StatusCode, body)
			}
			var payload struct {
				Code string `json:"code"`
			}
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatalf("%s response is not Connect JSON: %v; body=%s", service.name, err, body)
			}
			if payload.Code != "unauthenticated" {
				t.Fatalf("%s Connect code = %q, want unauthenticated; body=%s", service.name, payload.Code, body)
			}
		})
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
		t.Run("api key "+request.name, func(t *testing.T) {
			resp, body := postConnectJSONBody(
				t,
				client,
				baseURL+request.procedure,
				[]byte(request.body),
				map[string]string{"X-API-Key": key},
			)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("authenticated %s status = %d, want 200; body=%s", request.name, resp.StatusCode, body)
			}
			if !json.Valid(body) {
				t.Fatalf("authenticated %s response is not JSON: %s", request.name, body)
			}
		})
	}
	for _, request := range []struct {
		name      string
		procedure string
	}{
		{"ProjectWorkingDirectoryService.ListProjectWorkingDirectories", workspacev1connect.ProjectWorkingDirectoryServiceListProjectWorkingDirectoriesProcedure},
		{"AgentShareService.ListAgentShareGrants", agentv1connect.AgentShareServiceListAgentShareGrantsProcedure},
		{"AgentQuotaService.ListQuotaWindows", agentv1connect.AgentQuotaServiceListQuotaWindowsProcedure},
		{"KnowledgeBaseOpsService.GetKnowledgeTreeHealth", knowledgev1connect.KnowledgeBaseOpsServiceGetKnowledgeTreeHealthProcedure},
		{"DocumentCommentService.Summary", knowledgev1connect.DocumentCommentServiceSummaryProcedure},
		{"DocumentLikeService.Summary", knowledgev1connect.DocumentLikeServiceSummaryProcedure},
		{"DocumentShareService.GetDocumentShare", knowledgev1connect.DocumentShareServiceGetDocumentShareProcedure},
		{"FileShareService.GetShareSettings", knowledgev1connect.FileShareServiceGetShareSettingsProcedure},
		{"ProjectReviewService.ListProjectCompletionReviews", workspacev1connect.ProjectReviewServiceListProjectCompletionReviewsProcedure},
		{"ProjectSiteService.ListProjectSites", workspacev1connect.ProjectSiteServiceListProjectSitesProcedure},
		{"ProjectAgentService.ListProjectAgents", workspacev1connect.ProjectAgentServiceListProjectAgentsProcedure},
		{"ProjectChatGroupService.ListProjectChatGroups", workspacev1connect.ProjectChatGroupServiceListProjectChatGroupsProcedure},
		{"ResourceTransferRequestService.ListTransferRequests", identityv1connect.ResourceTransferRequestServiceListTransferRequestsProcedure},
	} {
		t.Run("api key validation "+request.name, func(t *testing.T) {
			resp, body := postConnectJSONBody(
				t,
				client,
				baseURL+request.procedure,
				[]byte("{}"),
				map[string]string{"X-API-Key": key},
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
		})
	}
	resp, body := postConnectJSON(
		t,
		client,
		baseURL+workspacev1connect.WorkspaceAuditServiceListAuditLogsProcedure,
		map[string]string{"X-API-Key": key},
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

	t.Run("placeholder and internal services stay 404", func(t *testing.T) {
		for _, procedure := range []string{
			"/lobehub.v1.integration.IntegrationService/Ping",
			"/lobehub.v1.model.ModelService/Ping",
			"/lobehub.internal.v1.WorkerService/Ping",
		} {
			resp, _ := postConnectJSON(t, client, baseURL+procedure, nil)
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("%s status = %d, want 404", procedure, resp.StatusCode)
			}
		}
	})

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("send SIGTERM: %v", err)
	}
	select {
	case err := <-waitDone:
		if err != nil {
			t.Fatalf("lobe-core binary exited with %v; output=%s", err, output.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatal("lobe-core binary did not exit after SIGTERM")
	}
	if !strings.Contains(output.String(), "lobe-core stopped") {
		t.Fatalf("binary output does not record shutdown; output=%s", output.String())
	}
	if strings.Contains(output.String(), secret) {
		t.Fatal("binary output leaked KEY_VAULTS_SECRET")
	}
}
