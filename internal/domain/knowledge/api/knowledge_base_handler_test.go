package api_test

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	knowledgev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge/knowledgev1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type testServer struct {
	client knowledgev1connect.KnowledgeServiceClient
}

func newH2CClient(t *testing.T) *http.Client {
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

func startServer(t *testing.T, handler *api.KnowledgeBaseHandler, actor *kernel.ActorContext, opts ...connect.ClientOption) testServer {
	t.Helper()
	mux := http.NewServeMux()
	handler.Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	client := knowledgev1connect.NewKnowledgeServiceClient(newH2CClient(t), server.URL, opts...)
	return testServer{client: client}
}

func browserActor(t *testing.T, userID, workspaceID string) *kernel.ActorContext {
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

func anonymousActor(t *testing.T) *kernel.ActorContext {
	t.Helper()
	principal, err := kernel.NewAnonymousPrincipal()
	if err != nil {
		t.Fatalf("NewAnonymousPrincipal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("NewActorContext anonymous: %v", err)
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
		t.Fatalf("code = %s, want %s (message %q)", connectErr.Code(), want, connectErr.Message())
	}
	return connectErr
}

func withRequestHeaders(headers map[string]string) connect.ClientOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(
		func(next connect.UnaryFunc) connect.UnaryFunc {
			return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
				for key, value := range headers {
					req.Header().Set(key, value)
				}
				return next(ctx, req)
			}
		},
	))
}

func TestKnowledgeBaseHandlerRequiresActor(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for _, tc := range []struct {
		name  string
		actor *kernel.ActorContext
	}{
		{name: "missing actor", actor: nil},
		{name: "anonymous actor", actor: anonymousActor(t)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := startServer(t, api.NewKnowledgeBaseHandler(nil), tc.actor)

			calls := map[string]func() error{
				"CreateKnowledgeBase": func() error {
					_, err := server.client.CreateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.CreateKnowledgeBaseRequest{Name: "Docs"}))
					return err
				},
				"GetKnowledgeBase": func() error {
					_, err := server.client.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: "kb_1"}))
					return err
				},
				"ListKnowledgeBases": func() error {
					_, err := server.client.ListKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.ListKnowledgeBasesRequest{}))
					return err
				},
				"UpdateKnowledgeBase": func() error {
					_, err := server.client.UpdateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.UpdateKnowledgeBaseRequest{
						Id:    "kb_1",
						Value: &knowledgev1.UpdateKnowledgeBaseValue{Name: stringPointer("Renamed")},
					}))
					return err
				},
				"DeleteKnowledgeBase": func() error {
					_, err := server.client.DeleteKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.DeleteKnowledgeBaseRequest{Id: "kb_1"}))
					return err
				},
				"DeleteAllKnowledgeBases": func() error {
					_, err := server.client.DeleteAllKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.DeleteAllKnowledgeBasesRequest{}))
					return err
				},
				"AddFilesToKnowledgeBase": func() error {
					_, err := server.client.AddFilesToKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.AddFilesToKnowledgeBaseRequest{
						KnowledgeBaseId: "kb_1",
						Ids:             []string{"file_1"},
					}))
					return err
				},
				"RemoveFilesFromKnowledgeBase": func() error {
					_, err := server.client.RemoveFilesFromKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.RemoveFilesFromKnowledgeBaseRequest{
						KnowledgeBaseId: "kb_1",
						Ids:             []string{"file_1"},
					}))
					return err
				},
			}
			for name, call := range calls {
				t.Run(name, func(t *testing.T) {
					requireCode(t, call(), connect.CodeUnauthenticated)
				})
			}
		})
	}
}

func TestKnowledgeBaseHandlerRequestValidation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	server := startServer(t, api.NewKnowledgeBaseHandler(nil), browserActor(t, "user_1", "ws_1"))

	visibilityUnspecified := knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_UNSPECIFIED

	cases := []struct {
		name string
		call func() error
	}{
		{
			name: "create missing name",
			call: func() error {
				_, err := server.client.CreateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.CreateKnowledgeBaseRequest{}))
				return err
			},
		},
		{
			name: "create unspecified visibility",
			call: func() error {
				_, err := server.client.CreateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.CreateKnowledgeBaseRequest{
					Name:       "Docs",
					Visibility: &visibilityUnspecified,
				}))
				return err
			},
		},
		{
			name: "get missing id",
			call: func() error {
				_, err := server.client.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{}))
				return err
			},
		},
		{
			name: "list unspecified visibility",
			call: func() error {
				_, err := server.client.ListKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.ListKnowledgeBasesRequest{
					Visibility: &visibilityUnspecified,
				}))
				return err
			},
		},
		{
			name: "update missing id",
			call: func() error {
				_, err := server.client.UpdateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.UpdateKnowledgeBaseRequest{
					Value: &knowledgev1.UpdateKnowledgeBaseValue{Name: stringPointer("x")},
				}))
				return err
			},
		},
		{
			name: "update missing value",
			call: func() error {
				_, err := server.client.UpdateKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.UpdateKnowledgeBaseRequest{Id: "kb_1"}))
				return err
			},
		},
		{
			name: "delete missing id",
			call: func() error {
				_, err := server.client.DeleteKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.DeleteKnowledgeBaseRequest{}))
				return err
			},
		},
		{
			name: "add files missing knowledge base id",
			call: func() error {
				_, err := server.client.AddFilesToKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.AddFilesToKnowledgeBaseRequest{}))
				return err
			},
		},
		{
			name: "remove files missing knowledge base id",
			call: func() error {
				_, err := server.client.RemoveFilesFromKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.RemoveFilesFromKnowledgeBaseRequest{}))
				return err
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireCode(t, tc.call(), connect.CodeInvalidArgument)
		})
	}
}

func TestKnowledgeBaseHandlerNilDBAndHeaders(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Spoofed identity headers neither replace the actor nor bypass the
	// missing DB: the handler reaches the nil-db store and returns a generic
	// internal error with no SQL detail.
	headerServer := startServer(
		t,
		api.NewKnowledgeBaseHandler(nil),
		browserActor(t, "user_1", "ws_1"),
		withRequestHeaders(map[string]string{
			"X-User-Id":      "attacker",
			"X-Workspace-Id": "ws_attacker",
		}),
	)
	_, err := headerServer.client.GetKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeBaseRequest{Id: "kb_1"}))
	connectErr := requireCode(t, err, connect.CodeInternal)
	if connectErr.Message() != "internal error" {
		t.Fatalf("message = %q, want generic internal error", connectErr.Message())
	}

	_, err = headerServer.client.DeleteAllKnowledgeBases(ctx, connect.NewRequest(&knowledgev1.DeleteAllKnowledgeBasesRequest{}))
	connectErr = requireCode(t, err, connect.CodeInternal)
	if connectErr.Message() != "internal error" {
		t.Fatalf("message = %q, want generic internal error", connectErr.Message())
	}
}

func stringPointer(value string) *string { return &value }
