package api_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func validTrashRPCCalls(
	t *testing.T,
	ctx context.Context,
	client conversationv1connect.TrashServiceClient,
) map[string]func() error {
	t.Helper()
	itemID := "11111111-1111-4111-8111-111111111111"
	return map[string]func() error{
		"ListTrashItems": func() error {
			_, err := client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{}))
			return err
		},
		"CountTrashByType": func() error {
			_, err := client.CountTrashByType(ctx, connect.NewRequest(&conversationv1.CountTrashByTypeRequest{}))
			return err
		},
		"RestoreTrashItems": func() error {
			_, err := client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
				Ids: []string{itemID},
			}))
			return err
		},
		"PurgeTrashItems": func() error {
			_, err := client.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
				Ids: []string{itemID},
			}))
			return err
		},
		"EmptyTrash": func() error {
			_, err := client.EmptyTrash(ctx, connect.NewRequest(&conversationv1.EmptyTrashRequest{}))
			return err
		},
		"TrashResources": func() error {
			_, err := client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
				Resources: []*conversationv1.TrashResource{{
					ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC,
					ResourceId:   "tpc_x",
				}},
			}))
			return err
		},
	}
}

func TestTrashHandlerUnauthenticatedAnonymousAndNilDB(t *testing.T) {
	ctx := topicTestContext(t)
	t.Run("missing actor context", func(t *testing.T) {
		server := startTrashServer(t, testDB, nil)
		for name, call := range validTrashRPCCalls(t, ctx, server.client) {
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
		server := startTrashServer(t, testDB, anonymous)
		for name, call := range validTrashRPCCalls(t, ctx, server.client) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
	t.Run("nil db", func(t *testing.T) {
		server := startTrashServer(t, nil, testActor(t, "user_nil_db", ""))
		for name, call := range validTrashRPCCalls(t, ctx, server.client) {
			t.Run(name, func(t *testing.T) {
				requireGenericInternal(t, call())
			})
		}
	})
}

func TestTrashHandlerInvalidArgumentsAndNotFound(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := topicTestContext(t)
	server := startTrashServer(t, testDB, testActor(t, "alice", ""))

	validCursorTime := timestamppb.New(time.Date(2026, 8, 1, 9, 0, 0, 0, time.UTC))
	tooManyIDs := make([]string, 201)
	for i := range tooManyIDs {
		tooManyIDs[i] = fmt.Sprintf("11111111-1111-4111-8111-%012d", i+1)
	}
	cases := []struct {
		name string
		call func() error
	}{
		{
			name: "List negative limit",
			call: func() error {
				_, err := server.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{
					Limit: int32Ptr(-1),
				}))
				return err
			},
		},
		{
			name: "List limit above cap",
			call: func() error {
				_, err := server.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{
					Limit: int32Ptr(201),
				}))
				return err
			},
		},
		{
			name: "List unspecified resource type",
			call: func() error {
				_, err := server.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{
					ResourceTypes: []conversationv1.TrashResourceType{
						conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_UNSPECIFIED,
					},
				}))
				return err
			},
		},
		{
			name: "List cursor missing timestamp",
			call: func() error {
				_, err := server.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{
					Before: &conversationv1.TrashCursor{Id: "11111111-1111-4111-8111-111111111111"},
				}))
				return err
			},
		},
		{
			name: "List cursor invalid id",
			call: func() error {
				_, err := server.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{
					Before: &conversationv1.TrashCursor{DeletedAt: validCursorTime, Id: "not-a-uuid"},
				}))
				return err
			},
		},
		{
			name: "Count unspecified resource type",
			call: func() error {
				_, err := server.client.CountTrashByType(ctx, connect.NewRequest(&conversationv1.CountTrashByTypeRequest{
					ResourceTypes: []conversationv1.TrashResourceType{
						conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_UNSPECIFIED,
					},
				}))
				return err
			},
		},
		{
			name: "Restore empty ids",
			call: func() error {
				_, err := server.client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{}))
				return err
			},
		},
		{
			name: "Restore blank id",
			call: func() error {
				_, err := server.client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
					Ids: []string{"  "},
				}))
				return err
			},
		},
		{
			name: "Restore invalid uuid",
			call: func() error {
				_, err := server.client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
					Ids: []string{"not-a-uuid"},
				}))
				return err
			},
		},
		{
			name: "Restore too many ids",
			call: func() error {
				_, err := server.client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
					Ids: tooManyIDs,
				}))
				return err
			},
		},
		{
			name: "Purge empty ids",
			call: func() error {
				_, err := server.client.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{}))
				return err
			},
		},
		{
			name: "Purge invalid uuid",
			call: func() error {
				_, err := server.client.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
					Ids: []string{"not-a-uuid"},
				}))
				return err
			},
		},
		{
			name: "Empty negative limit",
			call: func() error {
				_, err := server.client.EmptyTrash(ctx, connect.NewRequest(&conversationv1.EmptyTrashRequest{
					Limit: int32Ptr(-1),
				}))
				return err
			},
		},
		{
			name: "Empty limit above cap",
			call: func() error {
				_, err := server.client.EmptyTrash(ctx, connect.NewRequest(&conversationv1.EmptyTrashRequest{
					Limit: int32Ptr(1001),
				}))
				return err
			},
		},
		{
			name: "Empty unspecified resource type",
			call: func() error {
				_, err := server.client.EmptyTrash(ctx, connect.NewRequest(&conversationv1.EmptyTrashRequest{
					ResourceTypes: []conversationv1.TrashResourceType{
						conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_UNSPECIFIED,
					},
				}))
				return err
			},
		},
		{
			name: "TrashResources empty batch",
			call: func() error {
				_, err := server.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{}))
				return err
			},
		},
		{
			name: "TrashResources unspecified type",
			call: func() error {
				_, err := server.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
					Resources: []*conversationv1.TrashResource{{
						ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_UNSPECIFIED,
						ResourceId:   "tpc_x",
					}},
				}))
				return err
			},
		},
		{
			name: "TrashResources blank id",
			call: func() error {
				_, err := server.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
					Resources: []*conversationv1.TrashResource{{
						ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC,
						ResourceId:   " ",
					}},
				}))
				return err
			},
		},
		{
			name: "TrashResources malformed topic document id",
			call: func() error {
				_, err := server.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
					Resources: []*conversationv1.TrashResource{{
						ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC_DOCUMENT,
						ResourceId:   "missing-separator",
					}},
				}))
				return err
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			connectErr := requireCode(t, tc.call(), connect.CodeInvalidArgument)
			if strings.Contains(connectErr.Message(), "SQL") || strings.Contains(connectErr.Message(), "trash_items") {
				t.Fatalf("invalid-argument message leaked internals: %q", connectErr.Message())
			}
		})
	}
	requireCode(t, func() error {
		_, err := server.client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
			Ids: []string{"11111111-1111-4111-8111-111111111111"},
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := server.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
			Resources: []*conversationv1.TrashResource{{
				ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC,
				ResourceId:   "tpc_missing",
			}},
		}))
		return err
	}(), connect.CodeNotFound)
}
