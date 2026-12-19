package api_test

import (
	"context"
	"math"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func validAPIKeyRPCCalls(ctx context.Context, client identityv1connect.ApiKeyServiceClient) map[string]func() error {
	enabled := true
	name := "Valid"
	calls := map[string]func() error{
		"CreateApiKey": func() error {
			_, err := client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{Name: "Valid"}))
			return err
		},
		"CreateAgentInboxKey": func() error {
			_, err := client.CreateAgentInboxKey(ctx, connect.NewRequest(&identityv1.CreateAgentInboxKeyRequest{AgentId: "agt_x"}))
			return err
		},
		"GetApiKeys": func() error {
			_, err := client.GetApiKeys(ctx, connect.NewRequest(&identityv1.GetApiKeysRequest{}))
			return err
		},
		"GetApiKey": func() error {
			_, err := client.GetApiKey(ctx, connect.NewRequest(&identityv1.GetApiKeyRequest{Key: "sk-lh-x"}))
			return err
		},
		"GetApiKeyById": func() error {
			_, err := client.GetApiKeyById(ctx, connect.NewRequest(&identityv1.GetApiKeyByIdRequest{Id: "id_x"}))
			return err
		},
		"UpdateApiKey": func() error {
			_, err := client.UpdateApiKey(ctx, connect.NewRequest(&identityv1.UpdateApiKeyRequest{
				Id:    "id_x",
				Value: &identityv1.UpdateApiKeyValue{Name: &name, Enabled: &enabled},
			}))
			return err
		},
		"DeleteApiKey": func() error {
			_, err := client.DeleteApiKey(ctx, connect.NewRequest(&identityv1.DeleteApiKeyRequest{Id: "id_x"}))
			return err
		},
		"DeleteAllApiKeys": func() error {
			_, err := client.DeleteAllApiKeys(ctx, connect.NewRequest(&identityv1.DeleteAllApiKeysRequest{}))
			return err
		},
		"ValidateApiKey": func() error {
			_, err := client.ValidateApiKey(ctx, connect.NewRequest(&identityv1.ValidateApiKeyRequest{Key: "sk-lh-x"}))
			return err
		},
	}
	return calls
}

func TestAPIKeyHandlerUnauthenticatedAndAnonymous(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	t.Run("missing actor context", func(t *testing.T) {
		server := startApiKeyServer(t, app.NewAPIKeyService(nil), nil)
		for name, call := range validAPIKeyRPCCalls(ctx, server.client) {
			t.Run(name, func(t *testing.T) {
				connectErr := requireCode(t, call(), connect.CodeUnauthenticated)
				if connectErr.Message() != "authentication required" {
					t.Fatalf("message = %q", connectErr.Message())
				}
			})
		}
	})

	t.Run("anonymous actor", func(t *testing.T) {
		principal, err := kernel.NewAnonymousPrincipal()
		if err != nil {
			t.Fatalf("NewAnonymousPrincipal: %v", err)
		}
		anonymous, err := kernel.NewActorContext(principal)
		if err != nil {
			t.Fatalf("NewActorContext: %v", err)
		}
		server := startApiKeyServer(t, app.NewAPIKeyService(nil), anonymous)
		for name, call := range validAPIKeyRPCCalls(ctx, server.client) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
}

func TestAPIKeyHandlerValidationAndNilDB(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	server := startApiKeyServer(t, app.NewAPIKeyService(nil), testActor(t, "user_validation", ""))

	invalidCases := []struct {
		name string
		call func() error
	}{
		{
			name: "CreateApiKey empty name",
			call: func() error {
				_, err := server.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{}))
				return err
			},
		},
		{
			name: "CreateApiKey unknown scope",
			call: func() error {
				_, err := server.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{
					Name: "Key", Scopes: []string{"billing:read"},
				}))
				return err
			},
		},
		{
			name: "CreateApiKey invalid timestamp",
			call: func() error {
				_, err := server.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{
					Name: "Key", ExpiresAt: &timestamppb.Timestamp{Seconds: math.MaxInt64},
				}))
				return err
			},
		},
		{
			name: "CreateAgentInboxKey empty agent id",
			call: func() error {
				_, err := server.client.CreateAgentInboxKey(ctx, connect.NewRequest(&identityv1.CreateAgentInboxKeyRequest{}))
				return err
			},
		},
		{
			name: "GetApiKey empty key",
			call: func() error {
				_, err := server.client.GetApiKey(ctx, connect.NewRequest(&identityv1.GetApiKeyRequest{}))
				return err
			},
		},
		{
			name: "GetApiKeyById empty id",
			call: func() error {
				_, err := server.client.GetApiKeyById(ctx, connect.NewRequest(&identityv1.GetApiKeyByIdRequest{}))
				return err
			},
		},
		{
			name: "UpdateApiKey empty id",
			call: func() error {
				name := "New"
				_, err := server.client.UpdateApiKey(ctx, connect.NewRequest(&identityv1.UpdateApiKeyRequest{
					Value: &identityv1.UpdateApiKeyValue{Name: &name},
				}))
				return err
			},
		},
		{
			name: "UpdateApiKey missing value",
			call: func() error {
				_, err := server.client.UpdateApiKey(ctx, connect.NewRequest(&identityv1.UpdateApiKeyRequest{Id: "id_x"}))
				return err
			},
		},
		{
			name: "UpdateApiKey empty value",
			call: func() error {
				_, err := server.client.UpdateApiKey(ctx, connect.NewRequest(&identityv1.UpdateApiKeyRequest{
					Id: "id_x", Value: &identityv1.UpdateApiKeyValue{},
				}))
				return err
			},
		},
		{
			name: "UpdateApiKey invalid timestamp",
			call: func() error {
				_, err := server.client.UpdateApiKey(ctx, connect.NewRequest(&identityv1.UpdateApiKeyRequest{
					Id: "id_x",
					Value: &identityv1.UpdateApiKeyValue{
						ExpiresAt: &identityv1.ApiKeyTimestampPatch{
							Value: &timestamppb.Timestamp{Seconds: math.MaxInt64},
						},
					},
				}))
				return err
			},
		},
		{
			name: "DeleteApiKey empty id",
			call: func() error {
				_, err := server.client.DeleteApiKey(ctx, connect.NewRequest(&identityv1.DeleteApiKeyRequest{}))
				return err
			},
		},
		{
			name: "ValidateApiKey empty key",
			call: func() error {
				_, err := server.client.ValidateApiKey(ctx, connect.NewRequest(&identityv1.ValidateApiKeyRequest{}))
				return err
			},
		},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			requireCode(t, tc.call(), connect.CodeInvalidArgument)
		})
	}

	// Calls reaching the store with a nil DB return the fixed generic Internal.
	nilDBCases := []struct {
		name string
		call func() error
	}{
		{
			name: "CreateApiKey",
			call: func() error {
				_, err := server.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{Name: "Valid"}))
				return err
			},
		},
		{
			name: "CreateAgentInboxKey",
			call: func() error {
				_, err := server.client.CreateAgentInboxKey(ctx, connect.NewRequest(&identityv1.CreateAgentInboxKeyRequest{AgentId: "agt_x"}))
				return err
			},
		},
		{
			name: "GetApiKeys",
			call: func() error {
				_, err := server.client.GetApiKeys(ctx, connect.NewRequest(&identityv1.GetApiKeysRequest{}))
				return err
			},
		},
		{
			name: "GetApiKey",
			call: func() error {
				_, err := server.client.GetApiKey(ctx, connect.NewRequest(&identityv1.GetApiKeyRequest{Key: "sk-lh-x"}))
				return err
			},
		},
		{
			name: "GetApiKeyById",
			call: func() error {
				_, err := server.client.GetApiKeyById(ctx, connect.NewRequest(&identityv1.GetApiKeyByIdRequest{Id: "id_x"}))
				return err
			},
		},
		{
			name: "UpdateApiKey",
			call: func() error {
				name := "New"
				_, err := server.client.UpdateApiKey(ctx, connect.NewRequest(&identityv1.UpdateApiKeyRequest{
					Id: "id_x", Value: &identityv1.UpdateApiKeyValue{Name: &name},
				}))
				return err
			},
		},
		{
			name: "DeleteApiKey",
			call: func() error {
				_, err := server.client.DeleteApiKey(ctx, connect.NewRequest(&identityv1.DeleteApiKeyRequest{Id: "id_x"}))
				return err
			},
		},
		{
			name: "DeleteAllApiKeys",
			call: func() error {
				_, err := server.client.DeleteAllApiKeys(ctx, connect.NewRequest(&identityv1.DeleteAllApiKeysRequest{}))
				return err
			},
		},
		{
			name: "ValidateApiKey",
			call: func() error {
				_, err := server.client.ValidateApiKey(ctx, connect.NewRequest(&identityv1.ValidateApiKeyRequest{Key: "sk-lh-x"}))
				return err
			},
		},
	}
	for _, tc := range nilDBCases {
		t.Run(tc.name, func(t *testing.T) {
			requireGenericInternal(t, tc.call())
		})
	}

	// Restricted API keys and full-access API keys without the explicit scope
	// cannot manage keys even before any database access.
	t.Run("restricted API key actor forbidden", func(t *testing.T) {
		restricted := startApiKeyServer(t, app.NewAPIKeyService(nil),
			testAPIKeyActor(t, "user_validation", "", []string{"file:read"}))
		content := requireCode(t, func() error {
			_, err := restricted.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{Name: "Key"}))
			return err
		}(), connect.CodePermissionDenied)
		if content.Message() != "API keys cannot manage API keys" {
			t.Fatalf("message = %q", content.Message())
		}
	})
	t.Run("full access API key explicit scope escalation forbidden", func(t *testing.T) {
		full := startApiKeyServer(t, app.NewAPIKeyService(nil),
			testAPIKeyActor(t, "user_validation", "", nil))
		requireCode(t, func() error {
			_, err := full.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{
				Name: "Key", Scopes: []string{"device:operate"},
			}))
			return err
		}(), connect.CodePermissionDenied)
	})
}
