package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

func mustStructRaw(value map[string]any) *structpb.Struct {
	converted, err := structpb.NewStruct(value)
	if err != nil {
		panic(err)
	}
	return converted
}

func validAgentBotProviderRPCCalls(
	ctx context.Context,
	client interface {
		CreateBotProvider(context.Context, *connect.Request[integrationv1.CreateBotProviderRequest]) (*connect.Response[integrationv1.CreateBotProviderResponse], error)
		GetBotProvider(context.Context, *connect.Request[integrationv1.GetBotProviderRequest]) (*connect.Response[integrationv1.GetBotProviderResponse], error)
		ListBotProviders(context.Context, *connect.Request[integrationv1.ListBotProvidersRequest]) (*connect.Response[integrationv1.ListBotProvidersResponse], error)
		UpdateBotProvider(context.Context, *connect.Request[integrationv1.UpdateBotProviderRequest]) (*connect.Response[integrationv1.UpdateBotProviderResponse], error)
		DeleteBotProvider(context.Context, *connect.Request[integrationv1.DeleteBotProviderRequest]) (*connect.Response[integrationv1.DeleteBotProviderResponse], error)
		MarkBotProviderActive(context.Context, *connect.Request[integrationv1.MarkBotProviderActiveRequest]) (*connect.Response[integrationv1.MarkBotProviderActiveResponse], error)
	},
) map[string]func() error {
	return map[string]func() error{
		"CreateBotProvider": func() error {
			_, err := client.CreateBotProvider(ctx, connect.NewRequest(&integrationv1.CreateBotProviderRequest{
				AgentId: "agt_missing", Platform: "discord", ApplicationId: "app-1",
				Credentials: mustStructRaw(map[string]any{"botToken": "token"}),
			}))
			return err
		},
		"GetBotProvider": func() error {
			_, err := client.GetBotProvider(ctx, connect.NewRequest(
				&integrationv1.GetBotProviderRequest{Id: missingUUID}))
			return err
		},
		"ListBotProviders": func() error {
			_, err := client.ListBotProviders(ctx, connect.NewRequest(
				&integrationv1.ListBotProvidersRequest{}))
			return err
		},
		"UpdateBotProvider": func() error {
			_, err := client.UpdateBotProvider(ctx, connect.NewRequest(
				&integrationv1.UpdateBotProviderRequest{
					Id:       missingUUID,
					Settings: &integrationv1.NullableStruct{Value: mustStructRaw(map[string]any{"x": "y"})},
				}))
			return err
		},
		"DeleteBotProvider": func() error {
			_, err := client.DeleteBotProvider(ctx, connect.NewRequest(
				&integrationv1.DeleteBotProviderRequest{Id: missingUUID}))
			return err
		},
		"MarkBotProviderActive": func() error {
			_, err := client.MarkBotProviderActive(ctx, connect.NewRequest(
				&integrationv1.MarkBotProviderActiveRequest{Id: missingUUID}))
			return err
		},
	}
}

func validSystemBotProviderRPCCalls(
	ctx context.Context,
	client interface {
		UpsertSystemBotProvider(context.Context, *connect.Request[integrationv1.UpsertSystemBotProviderRequest]) (*connect.Response[integrationv1.UpsertSystemBotProviderResponse], error)
		GetSystemBotProvider(context.Context, *connect.Request[integrationv1.GetSystemBotProviderRequest]) (*connect.Response[integrationv1.GetSystemBotProviderResponse], error)
		ListSystemBotProviders(context.Context, *connect.Request[integrationv1.ListSystemBotProvidersRequest]) (*connect.Response[integrationv1.ListSystemBotProvidersResponse], error)
		UpdateSystemBotProvider(context.Context, *connect.Request[integrationv1.UpdateSystemBotProviderRequest]) (*connect.Response[integrationv1.UpdateSystemBotProviderResponse], error)
		SetSystemBotProviderEnabled(context.Context, *connect.Request[integrationv1.SetSystemBotProviderEnabledRequest]) (*connect.Response[integrationv1.SetSystemBotProviderEnabledResponse], error)
		DeleteSystemBotProvider(context.Context, *connect.Request[integrationv1.DeleteSystemBotProviderRequest]) (*connect.Response[integrationv1.DeleteSystemBotProviderResponse], error)
	},
) map[string]func() error {
	return map[string]func() error{
		"UpsertSystemBotProvider": func() error {
			_, err := client.UpsertSystemBotProvider(ctx, connect.NewRequest(
				&integrationv1.UpsertSystemBotProviderRequest{
					Platform:    "discord",
					Credentials: mustStructRaw(map[string]any{"botToken": "token"}),
				}))
			return err
		},
		"GetSystemBotProvider": func() error {
			_, err := client.GetSystemBotProvider(ctx, connect.NewRequest(
				&integrationv1.GetSystemBotProviderRequest{Id: missingUUID}))
			return err
		},
		"ListSystemBotProviders": func() error {
			_, err := client.ListSystemBotProviders(ctx, connect.NewRequest(
				&integrationv1.ListSystemBotProvidersRequest{}))
			return err
		},
		"UpdateSystemBotProvider": func() error {
			_, err := client.UpdateSystemBotProvider(ctx, connect.NewRequest(
				&integrationv1.UpdateSystemBotProviderRequest{
					Id:       missingUUID,
					Settings: &integrationv1.NullableStruct{Value: mustStructRaw(map[string]any{"x": "y"})},
				}))
			return err
		},
		"SetSystemBotProviderEnabled": func() error {
			_, err := client.SetSystemBotProviderEnabled(ctx, connect.NewRequest(
				&integrationv1.SetSystemBotProviderEnabledRequest{Id: missingUUID, Enabled: true}))
			return err
		},
		"DeleteSystemBotProvider": func() error {
			_, err := client.DeleteSystemBotProvider(ctx, connect.NewRequest(
				&integrationv1.DeleteSystemBotProviderRequest{Id: missingUUID}))
			return err
		},
	}
}

func validInstallationRPCCalls(
	ctx context.Context,
	client interface {
		UpsertInstallation(context.Context, *connect.Request[integrationv1.UpsertInstallationRequest]) (*connect.Response[integrationv1.UpsertInstallationResponse], error)
		GetInstallation(context.Context, *connect.Request[integrationv1.GetInstallationRequest]) (*connect.Response[integrationv1.GetInstallationResponse], error)
		ListInstallations(context.Context, *connect.Request[integrationv1.ListInstallationsRequest]) (*connect.Response[integrationv1.ListInstallationsResponse], error)
		RevokeInstallation(context.Context, *connect.Request[integrationv1.RevokeInstallationRequest]) (*connect.Response[integrationv1.RevokeInstallationResponse], error)
		RotateInstallationCredentials(context.Context, *connect.Request[integrationv1.RotateInstallationCredentialsRequest]) (*connect.Response[integrationv1.RotateInstallationCredentialsResponse], error)
	},
) map[string]func() error {
	return map[string]func() error{
		"UpsertInstallation": func() error {
			_, err := client.UpsertInstallation(ctx, connect.NewRequest(
				&integrationv1.UpsertInstallationRequest{
					Platform:      "slack",
					TenantId:      "team-1",
					ApplicationId: "app-1",
					Credentials:   mustStructRaw(map[string]any{"botToken": "token"}),
				}))
			return err
		},
		"GetInstallation": func() error {
			_, err := client.GetInstallation(ctx, connect.NewRequest(
				&integrationv1.GetInstallationRequest{Id: missingUUID}))
			return err
		},
		"ListInstallations": func() error {
			_, err := client.ListInstallations(ctx, connect.NewRequest(
				&integrationv1.ListInstallationsRequest{}))
			return err
		},
		"RevokeInstallation": func() error {
			_, err := client.RevokeInstallation(ctx, connect.NewRequest(
				&integrationv1.RevokeInstallationRequest{Id: missingUUID}))
			return err
		},
		"RotateInstallationCredentials": func() error {
			_, err := client.RotateInstallationCredentials(ctx, connect.NewRequest(
				&integrationv1.RotateInstallationCredentialsRequest{
					Id:          missingUUID,
					Credentials: mustStructRaw(map[string]any{"botToken": "token"}),
				}))
			return err
		},
	}
}

func validMessengerLinkRPCCalls(
	ctx context.Context,
	client interface {
		UpsertMessengerLink(context.Context, *connect.Request[integrationv1.UpsertMessengerLinkRequest]) (*connect.Response[integrationv1.UpsertMessengerLinkResponse], error)
		GetMessengerLink(context.Context, *connect.Request[integrationv1.GetMessengerLinkRequest]) (*connect.Response[integrationv1.GetMessengerLinkResponse], error)
		ListMessengerLinks(context.Context, *connect.Request[integrationv1.ListMessengerLinksRequest]) (*connect.Response[integrationv1.ListMessengerLinksResponse], error)
		SetMessengerLinkActiveAgent(context.Context, *connect.Request[integrationv1.SetMessengerLinkActiveAgentRequest]) (*connect.Response[integrationv1.SetMessengerLinkActiveAgentResponse], error)
		UnlinkMessenger(context.Context, *connect.Request[integrationv1.UnlinkMessengerRequest]) (*connect.Response[integrationv1.UnlinkMessengerResponse], error)
	},
) map[string]func() error {
	return map[string]func() error{
		"UpsertMessengerLink": func() error {
			_, err := client.UpsertMessengerLink(ctx, connect.NewRequest(
				&integrationv1.UpsertMessengerLinkRequest{
					Platform: "telegram", PlatformUserId: "tg-user",
				}))
			return err
		},
		"GetMessengerLink": func() error {
			_, err := client.GetMessengerLink(ctx, connect.NewRequest(
				&integrationv1.GetMessengerLinkRequest{Platform: "telegram"}))
			return err
		},
		"ListMessengerLinks": func() error {
			_, err := client.ListMessengerLinks(ctx, connect.NewRequest(
				&integrationv1.ListMessengerLinksRequest{}))
			return err
		},
		"SetMessengerLinkActiveAgent": func() error {
			_, err := client.SetMessengerLinkActiveAgent(ctx, connect.NewRequest(
				&integrationv1.SetMessengerLinkActiveAgentRequest{
					Platform:      "telegram",
					ActiveAgentId: &integrationv1.NullableString{Value: strPtr("agt_missing")},
				}))
			return err
		},
		"UnlinkMessenger": func() error {
			_, err := client.UnlinkMessenger(ctx, connect.NewRequest(
				&integrationv1.UnlinkMessengerRequest{Platform: "telegram"}))
			return err
		},
	}
}

func validAgentInboxRPCCalls(
	ctx context.Context,
	client interface {
		DeliverInboxMessage(context.Context, *connect.Request[integrationv1.DeliverInboxMessageRequest]) (*connect.Response[integrationv1.DeliverInboxMessageResponse], error)
		GetInboxMessage(context.Context, *connect.Request[integrationv1.GetInboxMessageRequest]) (*connect.Response[integrationv1.GetInboxMessageResponse], error)
		ListInboxMessages(context.Context, *connect.Request[integrationv1.ListInboxMessagesRequest]) (*connect.Response[integrationv1.ListInboxMessagesResponse], error)
		UpdateInboxMessage(context.Context, *connect.Request[integrationv1.UpdateInboxMessageRequest]) (*connect.Response[integrationv1.UpdateInboxMessageResponse], error)
		DeleteInboxMessage(context.Context, *connect.Request[integrationv1.DeleteInboxMessageRequest]) (*connect.Response[integrationv1.DeleteInboxMessageResponse], error)
		MarkInboxMessagesRead(context.Context, *connect.Request[integrationv1.MarkInboxMessagesReadRequest]) (*connect.Response[integrationv1.MarkInboxMessagesReadResponse], error)
		MarkAgentInboxRead(context.Context, *connect.Request[integrationv1.MarkAgentInboxReadRequest]) (*connect.Response[integrationv1.MarkAgentInboxReadResponse], error)
		CountUnreadInboxMessages(context.Context, *connect.Request[integrationv1.CountUnreadInboxMessagesRequest]) (*connect.Response[integrationv1.CountUnreadInboxMessagesResponse], error)
	},
) map[string]func() error {
	now := timestamppb.New(time.Date(2026, 12, 20, 18, 0, 0, 0, time.UTC))
	return map[string]func() error{
		"DeliverInboxMessage": func() error {
			_, err := client.DeliverInboxMessage(ctx, connect.NewRequest(
				&integrationv1.DeliverInboxMessageRequest{
					AgentId: "agt_missing", SourceType: "mail",
					SourceId: "55555555-5555-5555-5555-555555555555",
					Sender:   "sender@example.com", ReceivedAt: now,
				}))
			return err
		},
		"GetInboxMessage": func() error {
			_, err := client.GetInboxMessage(ctx, connect.NewRequest(
				&integrationv1.GetInboxMessageRequest{Id: missingUUID}))
			return err
		},
		"ListInboxMessages": func() error {
			_, err := client.ListInboxMessages(ctx, connect.NewRequest(
				&integrationv1.ListInboxMessagesRequest{}))
			return err
		},
		"UpdateInboxMessage": func() error {
			_, err := client.UpdateInboxMessage(ctx, connect.NewRequest(
				&integrationv1.UpdateInboxMessageRequest{
					Id:    missingUUID,
					Title: &integrationv1.NullableString{Value: strPtr("Updated")},
				}))
			return err
		},
		"DeleteInboxMessage": func() error {
			_, err := client.DeleteInboxMessage(ctx, connect.NewRequest(
				&integrationv1.DeleteInboxMessageRequest{Id: missingUUID}))
			return err
		},
		"MarkInboxMessagesRead": func() error {
			_, err := client.MarkInboxMessagesRead(ctx, connect.NewRequest(
				&integrationv1.MarkInboxMessagesReadRequest{Ids: []string{missingUUID}}))
			return err
		},
		"MarkAgentInboxRead": func() error {
			_, err := client.MarkAgentInboxRead(ctx, connect.NewRequest(
				&integrationv1.MarkAgentInboxReadRequest{AgentId: "agt_missing"}))
			return err
		},
		"CountUnreadInboxMessages": func() error {
			_, err := client.CountUnreadInboxMessages(ctx, connect.NewRequest(
				&integrationv1.CountUnreadInboxMessagesRequest{AgentId: "agt_missing"}))
			return err
		},
	}
}

func allNewServiceCalls(ctx context.Context, server integrationTestServer) map[string]map[string]func() error {
	return map[string]map[string]func() error{
		"agentBotProvider":  validAgentBotProviderRPCCalls(ctx, server.agentBotProvider),
		"systemBotProvider": validSystemBotProviderRPCCalls(ctx, server.systemBotProvider),
		"installation":      validInstallationRPCCalls(ctx, server.installation),
		"messengerLink":     validMessengerLinkRPCCalls(ctx, server.messengerLink),
		"agentInbox":        validAgentInboxRPCCalls(ctx, server.agentInbox),
	}
}

func TestNewHandlersUnauthenticatedAnonymousAndNilDB(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	cipher := testCipher(t)

	t.Run("missing actor", func(t *testing.T) {
		server := startIntegrationServer(t, pgtest.DB, nil, api.WithSecretCipher(cipher))
		for service, calls := range allNewServiceCalls(ctx, server) {
			for name, call := range calls {
				t.Run(service+"/"+name, func(t *testing.T) {
					connectErr := requireCode(t, call(), connect.CodeUnauthenticated)
					if connectErr.Message() != "authentication required" {
						t.Fatalf("message = %q", connectErr.Message())
					}
				})
			}
		}
	})
	t.Run("anonymous actor", func(t *testing.T) {
		server := startIntegrationServer(t, pgtest.DB, testAnonymousActor(t), api.WithSecretCipher(cipher))
		for service, calls := range allNewServiceCalls(ctx, server) {
			for name, call := range calls {
				t.Run(service+"/"+name, func(t *testing.T) {
					requireCode(t, call(), connect.CodeUnauthenticated)
				})
			}
		}
	})
	t.Run("nil db", func(t *testing.T) {
		server := startIntegrationServer(
			t, nil, testActor(t, "alice", ""), api.WithSecretCipher(cipher),
		)
		for service, calls := range allNewServiceCalls(ctx, server) {
			for name, call := range calls {
				t.Run(service+"/"+name, func(t *testing.T) {
					requireGenericInternal(t, call())
				})
			}
		}
	})
}
