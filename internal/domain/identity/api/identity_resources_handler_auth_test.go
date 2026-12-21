package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func anonymousActor(t *testing.T) *kernel.ActorContext {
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

func TestFavoriteHandlerAuthAndNilService(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	const sampleID = "00000000-0000-0000-0000-000000000001"

	validCalls := func(t *testing.T, client interface {
		AddFavorite(context.Context, *connect.Request[identityv1.AddFavoriteRequest]) (*connect.Response[identityv1.AddFavoriteResponse], error)
		RemoveFavorite(context.Context, *connect.Request[identityv1.RemoveFavoriteRequest]) (*connect.Response[identityv1.RemoveFavoriteResponse], error)
		RemoveFavoriteByTarget(context.Context, *connect.Request[identityv1.RemoveFavoriteByTargetRequest]) (*connect.Response[identityv1.RemoveFavoriteByTargetResponse], error)
		ListFavorites(context.Context, *connect.Request[identityv1.ListFavoritesRequest]) (*connect.Response[identityv1.ListFavoritesResponse], error)
		CheckFavorite(context.Context, *connect.Request[identityv1.CheckFavoriteRequest]) (*connect.Response[identityv1.CheckFavoriteResponse], error)
		CountFavorites(context.Context, *connect.Request[identityv1.CountFavoritesRequest]) (*connect.Response[identityv1.CountFavoritesResponse], error)
		ReorderFavorites(context.Context, *connect.Request[identityv1.ReorderFavoritesRequest]) (*connect.Response[identityv1.ReorderFavoritesResponse], error)
		UpdateFavorite(context.Context, *connect.Request[identityv1.UpdateFavoriteRequest]) (*connect.Response[identityv1.UpdateFavoriteResponse], error)
	}) map[string]func() error {
		return map[string]func() error{
			"AddFavorite": func() error {
				_, err := client.AddFavorite(ctx, connect.NewRequest(&identityv1.AddFavoriteRequest{
					Type: identityv1.FavoriteType_FAVORITE_TYPE_AGENT, TargetId: "agent_1",
					Path: "/agent/agent_1", Title: "Agent",
				}))
				return err
			},
			"RemoveFavorite": func() error {
				_, err := client.RemoveFavorite(ctx, connect.NewRequest(&identityv1.RemoveFavoriteRequest{Id: sampleID}))
				return err
			},
			"RemoveFavoriteByTarget": func() error {
				_, err := client.RemoveFavoriteByTarget(ctx, connect.NewRequest(&identityv1.RemoveFavoriteByTargetRequest{
					Type: identityv1.FavoriteType_FAVORITE_TYPE_AGENT, TargetId: "agent_1",
				}))
				return err
			},
			"ListFavorites": func() error {
				_, err := client.ListFavorites(ctx, connect.NewRequest(&identityv1.ListFavoritesRequest{}))
				return err
			},
			"CheckFavorite": func() error {
				_, err := client.CheckFavorite(ctx, connect.NewRequest(&identityv1.CheckFavoriteRequest{
					Type: identityv1.FavoriteType_FAVORITE_TYPE_AGENT, TargetId: "agent_1",
				}))
				return err
			},
			"CountFavorites": func() error {
				_, err := client.CountFavorites(ctx, connect.NewRequest(&identityv1.CountFavoritesRequest{}))
				return err
			},
			"ReorderFavorites": func() error {
				_, err := client.ReorderFavorites(ctx, connect.NewRequest(&identityv1.ReorderFavoritesRequest{
					Ids: []string{sampleID},
				}))
				return err
			},
			"UpdateFavorite": func() error {
				_, err := client.UpdateFavorite(ctx, connect.NewRequest(&identityv1.UpdateFavoriteRequest{
					Id:    sampleID,
					Value: &identityv1.UpdateFavoriteValue{Title: sptr("Title")},
				}))
				return err
			},
		}
	}

	for name, actor := range map[string]*kernel.ActorContext{
		"missing actor": nil,
		"anonymous":     anonymousActor(t),
	} {
		t.Run(name, func(t *testing.T) {
			client := startFavoriteClient(t, app.NewFavoriteService(nil), actor)
			for rpc, call := range validCalls(t, client) {
				t.Run(rpc, func(t *testing.T) {
					connectErr := requireCode(t, call(), connect.CodeUnauthenticated)
					if connectErr.Message() != "authentication required" {
						t.Fatalf("message = %q", connectErr.Message())
					}
				})
			}
		})
	}

	t.Run("nil service with valid actor is internal", func(t *testing.T) {
		client := startFavoriteClient(t, nil, testActor(t, "user_1", ""))
		for rpc, call := range validCalls(t, client) {
			t.Run(rpc, func(t *testing.T) {
				requireGenericInternal(t, call())
			})
		}
	})
}

func TestTransferRequestHandlerAuthAndNilService(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	const sampleID = "00000000-0000-0000-0000-000000000001"

	validCalls := func(t *testing.T, client interface {
		CreateTransferRequest(context.Context, *connect.Request[identityv1.CreateTransferRequestRequest]) (*connect.Response[identityv1.CreateTransferRequestResponse], error)
		GetTransferRequest(context.Context, *connect.Request[identityv1.GetTransferRequestRequest]) (*connect.Response[identityv1.GetTransferRequestResponse], error)
		ListTransferRequests(context.Context, *connect.Request[identityv1.ListTransferRequestsRequest]) (*connect.Response[identityv1.ListTransferRequestsResponse], error)
		ApproveTransferRequest(context.Context, *connect.Request[identityv1.ApproveTransferRequestRequest]) (*connect.Response[identityv1.ApproveTransferRequestResponse], error)
		RejectTransferRequest(context.Context, *connect.Request[identityv1.RejectTransferRequestRequest]) (*connect.Response[identityv1.RejectTransferRequestResponse], error)
		CancelTransferRequest(context.Context, *connect.Request[identityv1.CancelTransferRequestRequest]) (*connect.Response[identityv1.CancelTransferRequestResponse], error)
	}) map[string]func() error {
		return map[string]func() error{
			"CreateTransferRequest": func() error {
				_, err := client.CreateTransferRequest(ctx, connect.NewRequest(&identityv1.CreateTransferRequestRequest{
					ResourceType: identityv1.TransferResourceType_TRANSFER_RESOURCE_TYPE_AGENT,
					ResourceId:   "agent_1", RecipientId: "recipient_1",
				}))
				return err
			},
			"GetTransferRequest": func() error {
				_, err := client.GetTransferRequest(ctx, connect.NewRequest(&identityv1.GetTransferRequestRequest{Id: sampleID}))
				return err
			},
			"ListTransferRequests": func() error {
				_, err := client.ListTransferRequests(ctx, connect.NewRequest(&identityv1.ListTransferRequestsRequest{}))
				return err
			},
			"ApproveTransferRequest": func() error {
				_, err := client.ApproveTransferRequest(ctx, connect.NewRequest(&identityv1.ApproveTransferRequestRequest{Id: sampleID}))
				return err
			},
			"RejectTransferRequest": func() error {
				_, err := client.RejectTransferRequest(ctx, connect.NewRequest(&identityv1.RejectTransferRequestRequest{Id: sampleID}))
				return err
			},
			"CancelTransferRequest": func() error {
				_, err := client.CancelTransferRequest(ctx, connect.NewRequest(&identityv1.CancelTransferRequestRequest{Id: sampleID}))
				return err
			},
		}
	}

	for name, actor := range map[string]*kernel.ActorContext{
		"missing actor": nil,
		"anonymous":     anonymousActor(t),
	} {
		t.Run(name, func(t *testing.T) {
			client := startTransferRequestClient(t, app.NewTransferRequestService(nil), actor)
			for rpc, call := range validCalls(t, client) {
				t.Run(rpc, func(t *testing.T) {
					connectErr := requireCode(t, call(), connect.CodeUnauthenticated)
					if connectErr.Message() != "authentication required" {
						t.Fatalf("message = %q", connectErr.Message())
					}
				})
			}
		})
	}

	t.Run("nil service with valid actor is internal", func(t *testing.T) {
		client := startTransferRequestClient(t, nil, testActor(t, "user_1", "ws_1"))
		for rpc, call := range validCalls(t, client) {
			t.Run(rpc, func(t *testing.T) {
				requireGenericInternal(t, call())
			})
		}
	})

	t.Run("nil DB with active-workspace actor is internal", func(t *testing.T) {
		client := startTransferRequestClient(t, app.NewTransferRequestService(nil), testActor(t, "user_1", "ws_1"))
		for rpc, call := range validCalls(t, client) {
			t.Run(rpc, func(t *testing.T) {
				requireGenericInternal(t, call())
			})
		}
	})
}
