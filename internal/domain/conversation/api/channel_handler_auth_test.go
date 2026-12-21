package api_test

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func validChannelRPCCalls(t *testing.T, ctx context.Context, client conversationv1connect.ChannelServiceClient) map[string]func() error {
	t.Helper()
	return map[string]func() error{
		"CreateChannel": func() error {
			_, err := client.CreateChannel(ctx, connect.NewRequest(&conversationv1.CreateChannelRequest{
				Input: &conversationv1.ChannelCreateInput{Title: "General"},
			}))
			return err
		},
		"GetChannel": func() error {
			_, err := client.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: "chn_x"}))
			return err
		},
		"ListChannels": func() error {
			_, err := client.ListChannels(ctx, connect.NewRequest(&conversationv1.ListChannelsRequest{}))
			return err
		},
		"UpdateChannel": func() error {
			_, err := client.UpdateChannel(ctx, connect.NewRequest(&conversationv1.UpdateChannelRequest{
				Id: "chn_x", Value: &conversationv1.ChannelUpdateValue{},
			}))
			return err
		},
		"DeleteChannel": func() error {
			_, err := client.DeleteChannel(ctx, connect.NewRequest(&conversationv1.DeleteChannelRequest{Id: "chn_x"}))
			return err
		},
		"RestoreChannel": func() error {
			_, err := client.RestoreChannel(ctx, connect.NewRequest(&conversationv1.RestoreChannelRequest{Id: "chn_x"}))
			return err
		},
		"PurgeChannel": func() error {
			_, err := client.PurgeChannel(ctx, connect.NewRequest(&conversationv1.PurgeChannelRequest{Id: "chn_x"}))
			return err
		},
		"AddChannelMember": func() error {
			_, err := client.AddChannelMember(ctx, connect.NewRequest(&conversationv1.AddChannelMemberRequest{
				ChannelId: "chn_x",
				ActorType: conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_USER,
				UserId:    strPtr("bob"),
				Role:      rolePtr(conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER),
			}))
			return err
		},
		"GetChannelMember": func() error {
			_, err := client.GetChannelMember(ctx, connect.NewRequest(&conversationv1.GetChannelMemberRequest{
				ChannelId: "chn_x", MemberId: "00000000-0000-0000-0000-000000000001",
			}))
			return err
		},
		"ListChannelMembers": func() error {
			_, err := client.ListChannelMembers(ctx, connect.NewRequest(&conversationv1.ListChannelMembersRequest{ChannelId: "chn_x"}))
			return err
		},
		"UpdateChannelMember": func() error {
			_, err := client.UpdateChannelMember(ctx, connect.NewRequest(&conversationv1.UpdateChannelMemberRequest{
				ChannelId: "chn_x", MemberId: "00000000-0000-0000-0000-000000000001",
				Value: &conversationv1.ChannelMemberUpdateValue{},
			}))
			return err
		},
		"RemoveChannelMember": func() error {
			_, err := client.RemoveChannelMember(ctx, connect.NewRequest(&conversationv1.RemoveChannelMemberRequest{
				ChannelId: "chn_x", MemberId: "00000000-0000-0000-0000-000000000001",
			}))
			return err
		},
		"CreateChannelMessage": func() error {
			_, err := client.CreateChannelMessage(ctx, connect.NewRequest(&conversationv1.CreateChannelMessageRequest{
				ChannelId: "chn_x",
				Input:     &conversationv1.ChannelMessageCreateInput{Content: "hello"},
			}))
			return err
		},
		"GetChannelMessage": func() error {
			_, err := client.GetChannelMessage(ctx, connect.NewRequest(&conversationv1.GetChannelMessageRequest{
				ChannelId: "chn_x", MessageId: "00000000-0000-0000-0000-000000000001",
			}))
			return err
		},
		"ListChannelMessages": func() error {
			_, err := client.ListChannelMessages(ctx, connect.NewRequest(&conversationv1.ListChannelMessagesRequest{ChannelId: "chn_x"}))
			return err
		},
		"UpdateChannelMessage": func() error {
			_, err := client.UpdateChannelMessage(ctx, connect.NewRequest(&conversationv1.UpdateChannelMessageRequest{
				ChannelId: "chn_x", MessageId: "00000000-0000-0000-0000-000000000001",
				Value: &conversationv1.ChannelMessageUpdateValue{},
			}))
			return err
		},
		"DeleteChannelMessage": func() error {
			_, err := client.DeleteChannelMessage(ctx, connect.NewRequest(&conversationv1.DeleteChannelMessageRequest{
				ChannelId: "chn_x", MessageId: "00000000-0000-0000-0000-000000000001",
			}))
			return err
		},
		"CreateChannelThread": func() error {
			_, err := client.CreateChannelThread(ctx, connect.NewRequest(&conversationv1.CreateChannelThreadRequest{
				ChannelId: "chn_x",
				Input:     &conversationv1.ChannelThreadCreateInput{RootMessageId: "00000000-0000-0000-0000-000000000001"},
			}))
			return err
		},
		"GetChannelThread": func() error {
			_, err := client.GetChannelThread(ctx, connect.NewRequest(&conversationv1.GetChannelThreadRequest{
				ChannelId: "chn_x", ThreadId: "cht_x",
			}))
			return err
		},
		"ListChannelThreads": func() error {
			_, err := client.ListChannelThreads(ctx, connect.NewRequest(&conversationv1.ListChannelThreadsRequest{ChannelId: "chn_x"}))
			return err
		},
		"UpdateChannelThread": func() error {
			_, err := client.UpdateChannelThread(ctx, connect.NewRequest(&conversationv1.UpdateChannelThreadRequest{
				ChannelId: "chn_x", ThreadId: "cht_x", Value: &conversationv1.ChannelThreadUpdateValue{},
			}))
			return err
		},
		"DeleteChannelThread": func() error {
			_, err := client.DeleteChannelThread(ctx, connect.NewRequest(&conversationv1.DeleteChannelThreadRequest{
				ChannelId: "chn_x", ThreadId: "cht_x",
			}))
			return err
		},
		"AddChannelMessageReaction": func() error {
			_, err := client.AddChannelMessageReaction(ctx, connect.NewRequest(&conversationv1.AddChannelMessageReactionRequest{
				ChannelId: "chn_x", MessageId: "00000000-0000-0000-0000-000000000001", Emoji: "👍",
			}))
			return err
		},
		"RemoveChannelMessageReaction": func() error {
			_, err := client.RemoveChannelMessageReaction(ctx, connect.NewRequest(&conversationv1.RemoveChannelMessageReactionRequest{
				ChannelId: "chn_x", MessageId: "00000000-0000-0000-0000-000000000001", Emoji: "👍",
			}))
			return err
		},
		"ListChannelMessageReactions": func() error {
			_, err := client.ListChannelMessageReactions(ctx, connect.NewRequest(&conversationv1.ListChannelMessageReactionsRequest{
				ChannelId: "chn_x", MessageId: "00000000-0000-0000-0000-000000000001",
			}))
			return err
		},
		"PinChannelMessage": func() error {
			_, err := client.PinChannelMessage(ctx, connect.NewRequest(&conversationv1.PinChannelMessageRequest{
				ChannelId: "chn_x", MessageId: "00000000-0000-0000-0000-000000000001",
			}))
			return err
		},
		"UnpinChannelMessage": func() error {
			_, err := client.UnpinChannelMessage(ctx, connect.NewRequest(&conversationv1.UnpinChannelMessageRequest{
				ChannelId: "chn_x", MessageId: "00000000-0000-0000-0000-000000000001",
			}))
			return err
		},
		"ListChannelMessagePins": func() error {
			_, err := client.ListChannelMessagePins(ctx, connect.NewRequest(&conversationv1.ListChannelMessagePinsRequest{ChannelId: "chn_x"}))
			return err
		},
		"FavoriteChannelMessage": func() error {
			_, err := client.FavoriteChannelMessage(ctx, connect.NewRequest(&conversationv1.FavoriteChannelMessageRequest{
				ChannelId: "chn_x", MessageId: "00000000-0000-0000-0000-000000000001",
			}))
			return err
		},
		"DeleteChannelMessageFavorite": func() error {
			_, err := client.DeleteChannelMessageFavorite(ctx, connect.NewRequest(&conversationv1.DeleteChannelMessageFavoriteRequest{
				Id: "00000000-0000-0000-0000-000000000001",
			}))
			return err
		},
		"ListChannelMessageFavorites": func() error {
			_, err := client.ListChannelMessageFavorites(ctx, connect.NewRequest(&conversationv1.ListChannelMessageFavoritesRequest{}))
			return err
		},
	}
}

func rolePtr(value conversationv1.ChannelMemberRole) *conversationv1.ChannelMemberRole {
	return &value
}

func TestChannelHandlerUnauthenticatedAndAnonymous(t *testing.T) {
	ctx := channelTestContext(t)
	t.Run("missing actor context", func(t *testing.T) {
		server := startChannelServer(t, testDB, nil)
		for name, call := range validChannelRPCCalls(t, ctx, server.client) {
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
		server := startChannelServer(t, testDB, anonymous)
		for name, call := range validChannelRPCCalls(t, ctx, server.client) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
}

func TestChannelHandlerNilDBReturnsGenericInternal(t *testing.T) {
	ctx := channelTestContext(t)
	server := startChannelServer(t, nil, testActor(t, "alice", ""))
	for name, call := range validChannelRPCCalls(t, ctx, server.client) {
		t.Run(name, func(t *testing.T) {
			requireGenericInternal(t, call())
		})
	}
}

func TestChannelHandlerInvalidArguments(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := channelTestContext(t)
	client := startChannelServerForUser(t, testDB, "alice", "")

	cases := map[string]func() error{
		"CreateChannel nil input": func() error {
			_, err := client.CreateChannel(ctx, connect.NewRequest(&conversationv1.CreateChannelRequest{}))
			return err
		},
		"CreateChannel empty title": func() error {
			_, err := client.CreateChannel(ctx, connect.NewRequest(&conversationv1.CreateChannelRequest{
				Input: &conversationv1.ChannelCreateInput{Title: " "},
			}))
			return err
		},
		"CreateChannel invalid visibility": func() error {
			v := conversationv1.ChannelVisibility(99)
			_, err := client.CreateChannel(ctx, connect.NewRequest(&conversationv1.CreateChannelRequest{
				Input: &conversationv1.ChannelCreateInput{Title: "x", Visibility: &v},
			}))
			return err
		},
		"GetChannel missing id": func() error {
			_, err := client.GetChannel(ctx, connect.NewRequest(&conversationv1.GetChannelRequest{Id: " "}))
			return err
		},
		"ListChannels negative current": func() error {
			neg := int32(-1)
			_, err := client.ListChannels(ctx, connect.NewRequest(&conversationv1.ListChannelsRequest{Current: &neg}))
			return err
		},
		"ListChannels oversized page": func() error {
			size := int32(101)
			_, err := client.ListChannels(ctx, connect.NewRequest(&conversationv1.ListChannelsRequest{PageSize: &size}))
			return err
		},
		"ListChannels invalid visibility": func() error {
			v := conversationv1.ChannelVisibility(99)
			_, err := client.ListChannels(ctx, connect.NewRequest(&conversationv1.ListChannelsRequest{Visibility: &v}))
			return err
		},
		"UpdateChannel nil value": func() error {
			_, err := client.UpdateChannel(ctx, connect.NewRequest(&conversationv1.UpdateChannelRequest{Id: "chn_x"}))
			return err
		},
		"DeleteChannel missing id": func() error {
			_, err := client.DeleteChannel(ctx, connect.NewRequest(&conversationv1.DeleteChannelRequest{}))
			return err
		},
		"RestoreChannel missing id": func() error {
			_, err := client.RestoreChannel(ctx, connect.NewRequest(&conversationv1.RestoreChannelRequest{}))
			return err
		},
		"PurgeChannel missing id": func() error {
			_, err := client.PurgeChannel(ctx, connect.NewRequest(&conversationv1.PurgeChannelRequest{}))
			return err
		},
		"AddChannelMember missing channel": func() error {
			_, err := client.AddChannelMember(ctx, connect.NewRequest(&conversationv1.AddChannelMemberRequest{
				ActorType: conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_USER,
				UserId:    strPtr("bob"), Role: rolePtr(conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER),
			}))
			return err
		},
		"AddChannelMember invalid actor": func() error {
			_, err := client.AddChannelMember(ctx, connect.NewRequest(&conversationv1.AddChannelMemberRequest{
				ChannelId: "chn_x", ActorType: conversationv1.ChannelMemberActorType(99),
			}))
			return err
		},
		"GetChannelMember missing member": func() error {
			_, err := client.GetChannelMember(ctx, connect.NewRequest(&conversationv1.GetChannelMemberRequest{ChannelId: "chn_x"}))
			return err
		},
		"ListChannelMembers missing channel": func() error {
			_, err := client.ListChannelMembers(ctx, connect.NewRequest(&conversationv1.ListChannelMembersRequest{}))
			return err
		},
		"UpdateChannelMember nil value": func() error {
			_, err := client.UpdateChannelMember(ctx, connect.NewRequest(&conversationv1.UpdateChannelMemberRequest{
				ChannelId: "chn_x", MemberId: "m1",
			}))
			return err
		},
		"UpdateChannelMember clear description": func() error {
			_, err := client.UpdateChannelMember(ctx, connect.NewRequest(&conversationv1.UpdateChannelMemberRequest{
				ChannelId: "chn_x", MemberId: "m1",
				Value: &conversationv1.ChannelMemberUpdateValue{
					Description: &conversationv1.NullableString{},
				},
			}))
			return err
		},
		"UpdateChannelMember clear pinned": func() error {
			_, err := client.UpdateChannelMember(ctx, connect.NewRequest(&conversationv1.UpdateChannelMemberRequest{
				ChannelId: "chn_x", MemberId: "m1",
				Value: &conversationv1.ChannelMemberUpdateValue{
					Pinned: &conversationv1.NullableBool{},
				},
			}))
			return err
		},
		"UpdateChannelMember invalid role": func() error {
			r := conversationv1.ChannelMemberRole(99)
			_, err := client.UpdateChannelMember(ctx, connect.NewRequest(&conversationv1.UpdateChannelMemberRequest{
				ChannelId: "chn_x", MemberId: "m1",
				Value: &conversationv1.ChannelMemberUpdateValue{
					Role: &conversationv1.NullableChannelMemberRole{Value: &r},
				},
			}))
			return err
		},
		"RemoveChannelMember missing member": func() error {
			_, err := client.RemoveChannelMember(ctx, connect.NewRequest(&conversationv1.RemoveChannelMemberRequest{ChannelId: "chn_x"}))
			return err
		},
		"CreateChannelMessage empty content": func() error {
			_, err := client.CreateChannelMessage(ctx, connect.NewRequest(&conversationv1.CreateChannelMessageRequest{
				ChannelId: "chn_x",
				Input:     &conversationv1.ChannelMessageCreateInput{Content: " "},
			}))
			return err
		},
		"CreateChannelMessage nil input": func() error {
			_, err := client.CreateChannelMessage(ctx, connect.NewRequest(&conversationv1.CreateChannelMessageRequest{ChannelId: "chn_x"}))
			return err
		},
		"CreateChannelMessage invalid kind": func() error {
			k := conversationv1.ChannelMessageKind(99)
			_, err := client.CreateChannelMessage(ctx, connect.NewRequest(&conversationv1.CreateChannelMessageRequest{
				ChannelId: "chn_x",
				Input:     &conversationv1.ChannelMessageCreateInput{Content: "x", Kind: &k},
			}))
			return err
		},
		"GetChannelMessage missing message": func() error {
			_, err := client.GetChannelMessage(ctx, connect.NewRequest(&conversationv1.GetChannelMessageRequest{ChannelId: "chn_x"}))
			return err
		},
		"ListChannelMessages missing channel": func() error {
			_, err := client.ListChannelMessages(ctx, connect.NewRequest(&conversationv1.ListChannelMessagesRequest{}))
			return err
		},
		"ListChannelMessages zero limit": func() error {
			limit := int32(0)
			_, err := client.ListChannelMessages(ctx, connect.NewRequest(&conversationv1.ListChannelMessagesRequest{
				ChannelId: "chn_x", Limit: &limit,
			}))
			return err
		},
		"ListChannelMessages oversized limit": func() error {
			limit := int32(201)
			_, err := client.ListChannelMessages(ctx, connect.NewRequest(&conversationv1.ListChannelMessagesRequest{
				ChannelId: "chn_x", Limit: &limit,
			}))
			return err
		},
		"UpdateChannelMessage nil value": func() error {
			_, err := client.UpdateChannelMessage(ctx, connect.NewRequest(&conversationv1.UpdateChannelMessageRequest{
				ChannelId: "chn_x", MessageId: "m1",
			}))
			return err
		},
		"UpdateChannelMessage invalid kind": func() error {
			k := conversationv1.ChannelMessageKind(99)
			_, err := client.UpdateChannelMessage(ctx, connect.NewRequest(&conversationv1.UpdateChannelMessageRequest{
				ChannelId: "chn_x", MessageId: "m1",
				Value: &conversationv1.ChannelMessageUpdateValue{
					Kind: &conversationv1.NullableChannelMessageKind{Value: &k},
				},
			}))
			return err
		},
		"DeleteChannelMessage missing message": func() error {
			_, err := client.DeleteChannelMessage(ctx, connect.NewRequest(&conversationv1.DeleteChannelMessageRequest{ChannelId: "chn_x"}))
			return err
		},
		"CreateChannelThread missing root": func() error {
			_, err := client.CreateChannelThread(ctx, connect.NewRequest(&conversationv1.CreateChannelThreadRequest{
				ChannelId: "chn_x", Input: &conversationv1.ChannelThreadCreateInput{},
			}))
			return err
		},
		"GetChannelThread missing thread": func() error {
			_, err := client.GetChannelThread(ctx, connect.NewRequest(&conversationv1.GetChannelThreadRequest{ChannelId: "chn_x"}))
			return err
		},
		"ListChannelThreads missing channel": func() error {
			_, err := client.ListChannelThreads(ctx, connect.NewRequest(&conversationv1.ListChannelThreadsRequest{}))
			return err
		},
		"UpdateChannelThread clear status": func() error {
			_, err := client.UpdateChannelThread(ctx, connect.NewRequest(&conversationv1.UpdateChannelThreadRequest{
				ChannelId: "chn_x", ThreadId: "cht_x",
				Value: &conversationv1.ChannelThreadUpdateValue{
					Status: &conversationv1.NullableChannelThreadStatus{},
				},
			}))
			return err
		},
		"DeleteChannelThread missing thread": func() error {
			_, err := client.DeleteChannelThread(ctx, connect.NewRequest(&conversationv1.DeleteChannelThreadRequest{ChannelId: "chn_x"}))
			return err
		},
		"AddChannelMessageReaction missing emoji": func() error {
			_, err := client.AddChannelMessageReaction(ctx, connect.NewRequest(&conversationv1.AddChannelMessageReactionRequest{
				ChannelId: "chn_x", MessageId: "m1",
			}))
			return err
		},
		"RemoveChannelMessageReaction missing emoji": func() error {
			_, err := client.RemoveChannelMessageReaction(ctx, connect.NewRequest(&conversationv1.RemoveChannelMessageReactionRequest{
				ChannelId: "chn_x", MessageId: "m1",
			}))
			return err
		},
		"ListChannelMessageReactions missing message": func() error {
			_, err := client.ListChannelMessageReactions(ctx, connect.NewRequest(&conversationv1.ListChannelMessageReactionsRequest{ChannelId: "chn_x"}))
			return err
		},
		"PinChannelMessage missing message": func() error {
			_, err := client.PinChannelMessage(ctx, connect.NewRequest(&conversationv1.PinChannelMessageRequest{ChannelId: "chn_x"}))
			return err
		},
		"UnpinChannelMessage missing message": func() error {
			_, err := client.UnpinChannelMessage(ctx, connect.NewRequest(&conversationv1.UnpinChannelMessageRequest{ChannelId: "chn_x"}))
			return err
		},
		"ListChannelMessagePins missing channel": func() error {
			_, err := client.ListChannelMessagePins(ctx, connect.NewRequest(&conversationv1.ListChannelMessagePinsRequest{}))
			return err
		},
		"FavoriteChannelMessage missing message": func() error {
			_, err := client.FavoriteChannelMessage(ctx, connect.NewRequest(&conversationv1.FavoriteChannelMessageRequest{ChannelId: "chn_x"}))
			return err
		},
		"DeleteChannelMessageFavorite missing id": func() error {
			_, err := client.DeleteChannelMessageFavorite(ctx, connect.NewRequest(&conversationv1.DeleteChannelMessageFavoriteRequest{}))
			return err
		},
		"ListChannelMessageFavorites negative current": func() error {
			neg := int32(-1)
			_, err := client.ListChannelMessageFavorites(ctx, connect.NewRequest(&conversationv1.ListChannelMessageFavoritesRequest{Current: &neg}))
			return err
		},
		"ListChannelMessageFavorites zero page size": func() error {
			size := int32(0)
			_, err := client.ListChannelMessageFavorites(ctx, connect.NewRequest(&conversationv1.ListChannelMessageFavoritesRequest{PageSize: &size}))
			return err
		},
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			connectErr := requireCode(t, call(), connect.CodeInvalidArgument)
			if strings.Contains(connectErr.Message(), "SQL") || strings.Contains(connectErr.Message(), "conversation/store") {
				t.Fatalf("invalid argument message leaks internals: %q", connectErr.Message())
			}
		})
	}
}
