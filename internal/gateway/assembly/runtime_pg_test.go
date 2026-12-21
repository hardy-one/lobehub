package assembly

import (
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	goredis "github.com/redis/go-redis/v9"

	authnstore "github.com/hardy-one/lobehub-native/internal/edge/authn/store"
	"github.com/hardy-one/lobehub-native/internal/gateway/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestMain(m *testing.M) {
	os.Exit(pgtest.Run(m, "lobe_native_gateway_assembly_", "gateway-assembly"))
}

func runtimeTestEnv(t *testing.T) (map[string]string, string) {
	t.Helper()
	prefix := fmt.Sprintf("lobe-gateway-assembly-%d", time.Now().UnixNano())
	secret := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	env := map[string]string{
		EnvDatabaseURL:     pgtest.DSN,
		EnvKeyVaultsSecret: secret,
		"REDIS_URL":        redistest.RedisURL(),
		"REDIS_PREFIX":     prefix,
		EnvAddr:            "127.0.0.1:0",
		EnvGRPCAddr:        "127.0.0.1:0",
		EnvShutdownTimeout: "2s",
		EnvHeartbeat:       "50ms",
		EnvSubscriberQueue: "8",
	}
	t.Cleanup(func() {
		opts, err := goredis.ParseURL(redistest.RedisURL())
		if err != nil {
			return
		}
		raw := goredis.NewClient(opts)
		defer raw.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		var cursor uint64
		for {
			keys, next, scanErr := raw.Scan(ctx, cursor, prefix+":*", 100).Result()
			if scanErr != nil {
				return
			}
			if len(keys) > 0 {
				_ = raw.Del(ctx, keys...).Err()
			}
			if next == 0 {
				return
			}
			cursor = next
		}
	})
	return env, secret
}

func seedAPIKey(t *testing.T, db *sql.DB, secret, key, userID string) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(),
		`INSERT INTO users (id) VALUES ($1) ON CONFLICT (id) DO NOTHING`, userID,
	); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	hashes, err := authnstore.APIKeyHashCandidates(
		key,
		authnstore.HashSecrets{Active: secret},
	)
	if err != nil {
		t.Fatalf("APIKeyHashCandidates: %v", err)
	}
	if _, err := db.ExecContext(context.Background(),
		`INSERT INTO api_keys (id, name, key, key_hash, user_id, enabled)
		 VALUES ('key_gateway', 'gateway test', 'encrypted', $1, $2, true)`,
		hashes[0], userID,
	); err != nil {
		t.Fatalf("seed api key: %v", err)
	}
}

func gatewayTestAPIKey() string {
	return "sk-" + "lh-" + "0453035342pltfoy"
}

func TestRuntimeHealthAPIKeyAndGracefulShutdown(t *testing.T) {
	env, secret := runtimeTestEnv(t)
	apiKey := gatewayTestAPIKey()
	seedAPIKey(t, pgtest.DB, secret, apiKey, "gateway_user")
	cfg, err := LoadConfig(func(name string) string { return env[name] })
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	ctx := context.Background()
	runtime, err := New(ctx, cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	handlerServer := httptest.NewServer(runtime.Handler())
	for _, path := range []string{"/healthz", "/readyz"} {
		resp, getErr := http.Get(handlerServer.URL + path)
		if getErr != nil {
			t.Fatalf("GET %s: %v", path, getErr)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s = %d %s", path, resp.StatusCode, body)
		}
	}
	req, _ := http.NewRequest(http.MethodGet, handlerServer.URL+"/api/device/status", nil)
	req.Header.Set("X-API-Key", apiKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("API key request: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("API-key device status = %d", resp.StatusCode)
	}
	handlerServer.Close()

	httpLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen HTTP: %v", err)
	}
	grpcLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = httpLn.Close()
		t.Fatalf("listen gRPC: %v", err)
	}
	serveCtx, cancel := context.WithCancel(context.Background())
	serveDone := make(chan error, 1)
	go func() { serveDone <- runtime.Serve(serveCtx, httpLn, grpcLn) }()

	healthURL := "http://" + httpLn.Addr().String() + "/healthz"
	deadline := time.Now().Add(2 * time.Second)
	for {
		check, checkErr := http.Get(healthURL)
		if checkErr == nil {
			_ = check.Body.Close()
			if check.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("HTTP listener did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	wsURL := "ws://" + httpLn.Addr().String() +
		"/ws?deviceId=dev_graceful&connectionId=conn_graceful&userId=gateway_user"
	wsConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial graceful-shutdown device: %v", err)
	}
	if err := wsConn.WriteJSON(map[string]any{
		"type":      "auth",
		"token":     apiKey,
		"tokenType": "apiKey",
	}); err != nil {
		t.Fatalf("write device auth: %v", err)
	}
	_ = wsConn.SetReadDeadline(time.Now().Add(time.Second))
	var authReply map[string]any
	if err := wsConn.ReadJSON(&authReply); err != nil || authReply["type"] != "auth_success" {
		t.Fatalf("device auth reply = %+v, %v", authReply, err)
	}
	cancel()
	select {
	case err := <-serveDone:
		if err != nil {
			t.Fatalf("Serve shutdown: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("Serve did not shut down within the deadline")
	}
	_ = wsConn.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err := wsConn.ReadMessage(); err == nil {
		t.Fatal("active device tunnel stayed open after graceful shutdown")
	}
	_ = wsConn.Close()
	if err := runtime.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
