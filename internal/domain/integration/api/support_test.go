package api_test

import (
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	integrationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration/integrationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

type integrationTestServer struct {
	device            integrationv1connect.DeviceServiceClient
	connector         integrationv1connect.ConnectorServiceClient
	connectorOAuth    integrationv1connect.ConnectorOAuthServiceClient
	connectorTool     integrationv1connect.ConnectorToolServiceClient
	connectorScope    integrationv1connect.ConnectorScopeServiceClient
	webhook           integrationv1connect.InboundWebhookServiceClient
	agentBotProvider  integrationv1connect.AgentBotProviderServiceClient
	systemBotProvider integrationv1connect.SystemBotProviderServiceClient
	installation      integrationv1connect.MessengerInstallationServiceClient
	messengerLink     integrationv1connect.MessengerAccountLinkServiceClient
	agentInbox        integrationv1connect.AgentInboxServiceClient
	agentMail         integrationv1connect.AgentMailServiceClient
	plugin            integrationv1connect.PluginServiceClient
	skill             integrationv1connect.SkillServiceClient
}

func newTestH2CClient(t *testing.T) *http.Client {
	t.Helper()
	transport := &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, addr)
		},
	}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport}
}

func startIntegrationServer(
	t *testing.T,
	db *sql.DB,
	actor *kernel.ActorContext,
	opts ...api.HandlerOption,
) integrationTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewDeviceHandler(db, opts...).Mount(mux)
	api.NewConnectorHandler(db, opts...).Mount(mux)
	api.NewConnectorOAuthHandler(db, opts...).Mount(mux)
	api.NewConnectorToolHandler(db, opts...).Mount(mux)
	api.NewConnectorScopeHandler(db, opts...).Mount(mux)
	api.NewInboundWebhookHandler(db, opts...).Mount(mux)
	api.NewAgentBotProviderHandler(db, opts...).Mount(mux)
	api.NewSystemBotProviderHandler(db, opts...).Mount(mux)
	api.NewMessengerInstallationHandler(db, opts...).Mount(mux)
	api.NewMessengerAccountLinkHandler(db, opts...).Mount(mux)
	api.NewAgentInboxHandler(db, opts...).Mount(mux)
	api.NewAgentMailHandler(db, opts...).Mount(mux)
	api.NewPluginHandler(db, opts...).Mount(mux)
	api.NewSkillHandler(db, opts...).Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	httpClient := newTestH2CClient(t)
	return integrationTestServer{
		device:            integrationv1connect.NewDeviceServiceClient(httpClient, server.URL),
		connector:         integrationv1connect.NewConnectorServiceClient(httpClient, server.URL),
		connectorOAuth:    integrationv1connect.NewConnectorOAuthServiceClient(httpClient, server.URL),
		connectorTool:     integrationv1connect.NewConnectorToolServiceClient(httpClient, server.URL),
		connectorScope:    integrationv1connect.NewConnectorScopeServiceClient(httpClient, server.URL),
		webhook:           integrationv1connect.NewInboundWebhookServiceClient(httpClient, server.URL),
		agentBotProvider:  integrationv1connect.NewAgentBotProviderServiceClient(httpClient, server.URL),
		systemBotProvider: integrationv1connect.NewSystemBotProviderServiceClient(httpClient, server.URL),
		installation:      integrationv1connect.NewMessengerInstallationServiceClient(httpClient, server.URL),
		messengerLink:     integrationv1connect.NewMessengerAccountLinkServiceClient(httpClient, server.URL),
		agentInbox:        integrationv1connect.NewAgentInboxServiceClient(httpClient, server.URL),
		agentMail:         integrationv1connect.NewAgentMailServiceClient(httpClient, server.URL),
		plugin:            integrationv1connect.NewPluginServiceClient(httpClient, server.URL),
		skill:             integrationv1connect.NewSkillServiceClient(httpClient, server.URL),
	}
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func testActor(t *testing.T, userID, workspaceID string) *kernel.ActorContext {
	t.Helper()
	principal, err := kernel.NewBrowserSessionPrincipal(userID, workspaceID)
	if err != nil {
		t.Fatalf("NewBrowserSessionPrincipal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("NewActorContext: %v", err)
	}
	return actor
}

func testAnonymousActor(t *testing.T) *kernel.ActorContext {
	t.Helper()
	principal, err := kernel.NewAnonymousPrincipal()
	if err != nil {
		t.Fatalf("NewAnonymousPrincipal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("NewActorContext: %v", err)
	}
	return actor
}

func requireCode(t *testing.T, err error, want connect.Code) *connect.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("expected Connect error %s, got nil", want)
	}
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) {
		t.Fatalf("expected *connect.Error, got %T: %v", err, err)
	}
	if connectErr.Code() != want {
		t.Fatalf("code = %s, want %s (message: %q)", connectErr.Code(), want, connectErr.Message())
	}
	return connectErr
}

func requireGenericInternal(t *testing.T, err error) {
	t.Helper()
	connectErr := requireCode(t, err, connect.CodeInternal)
	if connectErr.Message() != "internal error" {
		t.Fatalf("internal message = %q, want generic message", connectErr.Message())
	}
}

func testCipher(t *testing.T) *app.KeyVaultCipher {
	t.Helper()
	secret := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
	gateKeeper, err := crypto.NewKeyVaultsGateKeeper(secret, "")
	if err != nil {
		t.Fatalf("NewKeyVaultsGateKeeper: %v", err)
	}
	cipher, err := app.NewKeyVaultCipher(gateKeeper)
	if err != nil {
		t.Fatalf("NewKeyVaultCipher: %v", err)
	}
	return cipher
}

func deterministicTokens(prefix string) integration.TokenGenerator {
	var mu sync.Mutex
	next := 0
	return func() (string, error) {
		mu.Lock()
		defer mu.Unlock()
		next++
		return prefix + "-" + strconv.Itoa(next), nil
	}
}

func marshalProtoString(t *testing.T, message proto.Message) string {
	t.Helper()
	encoded, err := protojson.Marshal(message)
	if err != nil {
		t.Fatalf("protojson.Marshal: %v", err)
	}
	return string(encoded)
}

func fixedClock(value time.Time) func() time.Time {
	return func() time.Time { return value }
}

func mustStruct(t *testing.T, value map[string]any) *structpb.Struct {
	t.Helper()
	converted, err := structpb.NewStruct(value)
	if err != nil {
		t.Fatalf("structpb.NewStruct: %v", err)
	}
	return converted
}

func mustValue(t *testing.T, value any) *structpb.Value {
	t.Helper()
	converted, err := structpb.NewValue(value)
	if err != nil {
		t.Fatalf("structpb.NewValue: %v", err)
	}
	return converted
}
