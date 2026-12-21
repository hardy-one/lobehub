package wiring_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

func messageScope(userID, workspaceID string) tools.Scope {
	return tools.Scope{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Permissions: []string{
			tools.PermissionMessageRead,
			tools.PermissionMessageWrite,
		},
	}
}

func TestMessagePortRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	addWorkspaceMember(t, wsOne, bobID, "member")
	seedWorkspace(t, wsTwo, daveID)
	seedChannel(t, channelOneID, "General", aliceID, ptrString(wsOne), "slack", bobID)
	seedChannel(t, channelPrivateID, "Private", aliceID, ptrString(wsOne), "slack")

	ctx := context.Background()
	deps, err := toolswiring.NewBuiltinDependencies(pgtest.DB)
	if err != nil {
		t.Fatalf("NewBuiltinDependencies: %v", err)
	}
	port := deps.Message
	alice := messageScope(aliceID, wsOne)
	bob := messageScope(bobID, wsOne)

	first, err := port.SendMessage(ctx, alice, tools.MessageSendInput{
		Platform:  "slack",
		ChannelID: channelOneID,
		Content:   "hello world",
		Attachments: []tools.MessageSendAttachment{{
			Type: "file", Name: "notes.txt", MimeType: "text/plain", Data: "aGVsbG8=",
		}},
		Embeds: []map[string]any{{"title": "Card"}},
	})
	if err != nil || first.MessageID == "" {
		t.Fatalf("SendMessage = %#v, %v", first, err)
	}
	second, err := port.SendMessage(ctx, alice, tools.MessageSendInput{
		Platform:  "slack",
		ChannelID: channelOneID,
		Content:   "alice owns this message",
	})
	if err != nil || second.MessageID == "" {
		t.Fatalf("second SendMessage = %#v, %v", second, err)
	}

	read, err := port.ReadMessages(ctx, alice, tools.MessageReadInput{
		Platform:  "slack",
		ChannelID: channelOneID,
	})
	if err != nil {
		t.Fatalf("ReadMessages: %v", err)
	}
	if len(read.Messages) != 2 ||
		read.Messages[0].Content != "hello world" ||
		read.Messages[1].Content != "alice owns this message" {
		t.Fatalf("ReadMessages = %#v", read)
	}
	if len(read.Messages[0].Attachments) != 1 ||
		read.Messages[0].Attachments[0]["name"] != "notes.txt" {
		t.Fatalf("ReadMessages attachments = %#v", read.Messages[0].Attachments)
	}

	search, err := port.SearchMessages(ctx, alice, tools.MessageSearchInput{
		Platform:  "slack",
		ChannelID: channelOneID,
		Query:     "HELLO",
		Limit:     10,
	})
	if err != nil || search.Total != 1 || len(search.Messages) != 1 {
		t.Fatalf("SearchMessages = %#v, %v", search, err)
	}
	byAuthor, err := port.SearchMessages(ctx, alice, tools.MessageSearchInput{
		Platform:  "slack",
		ChannelID: channelOneID,
		Query:     "alice",
		AuthorID:  aliceID,
		Limit:     10,
	})
	if err != nil || byAuthor.Total != 1 {
		t.Fatalf("SearchMessages(author) = %#v, %v", byAuthor, err)
	}

	edited, err := port.EditMessage(ctx, alice, tools.MessageEditInput{
		Platform:  "slack",
		ChannelID: channelOneID,
		MessageID: first.MessageID,
		Content:   "hello edited",
	})
	if err != nil || edited.MessageID != first.MessageID || !edited.Success {
		t.Fatalf("EditMessage = %#v, %v", edited, err)
	}

	if _, err := port.ReactToMessage(ctx, alice, tools.MessageReactionInput{
		Platform:  "slack",
		ChannelID: channelOneID,
		MessageID: first.MessageID,
		Emoji:     "thumbsup",
	}); err != nil {
		t.Fatalf("ReactToMessage: %v", err)
	}
	reactions, err := port.GetReactions(ctx, alice, tools.MessageTarget{
		Platform:  "slack",
		ChannelID: channelOneID,
		MessageID: first.MessageID,
	})
	if err != nil || len(reactions) != 1 || reactions[0].Count != 1 || reactions[0].Emoji != "thumbsup" {
		t.Fatalf("GetReactions = %#v, %v", reactions, err)
	}
	if _, err := port.ReactToMessage(ctx, alice, tools.MessageReactionInput{
		Platform:  "slack",
		ChannelID: channelOneID,
		MessageID: first.MessageID,
		Emoji:     "thumbsup",
	}); !errors.Is(err, tools.ErrConflict) {
		t.Fatalf("duplicate reaction err = %v, want ErrConflict", err)
	} else if code := tools.ErrorCategory(err).Code; code != tools.ErrorCodeConflict {
		t.Fatalf("duplicate reaction code = %s", code)
	}

	target := tools.MessageTarget{
		Platform:  "slack",
		ChannelID: channelOneID,
		MessageID: first.MessageID,
	}
	if _, err := port.PinMessage(ctx, alice, target); err != nil {
		t.Fatalf("PinMessage: %v", err)
	}
	if _, err := port.PinMessage(ctx, alice, target); !errors.Is(err, tools.ErrConflict) {
		t.Fatalf("duplicate pin err = %v, want ErrConflict", err)
	}
	pins, err := port.ListPins(ctx, alice, target)
	if err != nil || len(pins) != 1 || pins[0].ID != first.MessageID {
		t.Fatalf("ListPins = %#v, %v", pins, err)
	}
	if _, err := port.UnpinMessage(ctx, alice, target); err != nil {
		t.Fatalf("UnpinMessage: %v", err)
	}
	pins, err = port.ListPins(ctx, alice, target)
	if err != nil || len(pins) != 0 {
		t.Fatalf("ListPins after unpin = %#v, %v", pins, err)
	}

	thread, err := port.CreateThread(ctx, alice, tools.MessageCreateThreadInput{
		Platform:  "slack",
		ChannelID: channelOneID,
		MessageID: first.MessageID,
		Name:      "follow-up",
		Content:   "thread reply",
	})
	if err != nil || thread.ID == "" || thread.ParentMessageID != first.MessageID {
		t.Fatalf("CreateThread = %#v, %v", thread, err)
	}
	threads, err := port.ListThreads(ctx, alice, tools.MessageTarget{
		Platform:  "slack",
		ChannelID: channelOneID,
	})
	if err != nil || len(threads) != 1 || threads[0].ID != thread.ID || threads[0].Name != "follow-up" {
		t.Fatalf("ListThreads = %#v, %v", threads, err)
	}
	reply, err := port.ReplyToThread(ctx, alice, tools.MessageReplyInput{
		Platform: "slack",
		ThreadID: thread.ID,
		Content:  "another reply",
	})
	if err != nil || reply.MessageID == "" {
		t.Fatalf("ReplyToThread = %#v, %v", reply, err)
	}
	if count := queryCount(t,
		`SELECT count(*) FROM channel_messages WHERE channel_id = $1 AND thread_id = $2`,
		channelOneID, thread.ID,
	); count != 2 {
		t.Fatalf("thread messages count = %d, want 2", count)
	}

	// Scope, membership, platform and author permissions.
	if _, err := port.ReadMessages(ctx, bob, tools.MessageReadInput{
		Platform:  "slack",
		ChannelID: channelPrivateID,
	}); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("ReadMessages(non-member) err = %v, want ErrNotFound", err)
	} else if code := tools.ErrorCategory(err).Code; code != tools.ErrorCodeNotFound {
		t.Fatalf("ReadMessages(non-member) code = %s", code)
	}
	if _, err := port.EditMessage(ctx, bob, tools.MessageEditInput{
		Platform:  "slack",
		ChannelID: channelOneID,
		MessageID: second.MessageID,
		Content:   "bob should not edit",
	}); !errors.Is(err, tools.ErrPermissionDenied) {
		t.Fatalf("EditMessage(non-author) err = %v, want ErrPermissionDenied", err)
	} else if code := tools.ErrorCategory(err).Code; code != tools.ErrorCodePermissionDenied {
		t.Fatalf("EditMessage(non-author) code = %s", code)
	}
	if _, err := port.SendMessage(ctx, alice, tools.MessageSendInput{
		Platform:  "discord",
		ChannelID: channelOneID,
		Content:   "wrong platform",
	}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("SendMessage(platform mismatch) err = %v, want ErrInvalidInput", err)
	}
	if _, err := port.SendMessage(ctx, alice, tools.MessageSendInput{
		Platform:  "slack",
		ChannelID: channelOneID,
		Content:   " ",
	}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("SendMessage(blank) err = %v, want ErrInvalidInput", err)
	}
	if _, err := port.ReadMessages(ctx, alice, tools.MessageReadInput{
		Platform:  "slack",
		ChannelID: channelOneID,
		StartTime: "not-a-time",
	}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("ReadMessages(bad time) err = %v, want ErrInvalidInput", err)
	}
	if _, err := port.ReadMessages(ctx, messageScope(daveID, wsTwo), tools.MessageReadInput{
		Platform:  "slack",
		ChannelID: channelOneID,
	}); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("ReadMessages(other workspace) err = %v, want ErrNotFound", err)
	}
	if _, err := port.EditMessage(ctx, alice, tools.MessageEditInput{
		Platform:  "slack",
		ChannelID: channelOneID,
		MessageID: "missing",
		Content:   "x",
	}); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("EditMessage(missing) err = %v, want ErrNotFound", err)
	}

	// Delete the root and verify thread/message cascade; then use the registry
	// entry point for one tool-level call.
	if _, err := port.DeleteMessage(ctx, alice, target); err != nil {
		t.Fatalf("DeleteMessage: %v", err)
	}
	if _, err := port.DeleteMessage(ctx, alice, tools.MessageTarget{
		Platform:  "slack",
		ChannelID: channelOneID,
		MessageID: second.MessageID,
	}); err != nil {
		t.Fatalf("DeleteMessage(second): %v", err)
	}
	threads, err = port.ListThreads(ctx, alice, tools.MessageTarget{
		Platform:  "slack",
		ChannelID: channelOneID,
	})
	if err != nil || len(threads) != 0 {
		t.Fatalf("ListThreads after root delete = %#v, %v", threads, err)
	}
	if count := queryCount(t,
		`SELECT count(*) FROM channel_messages WHERE channel_id = $1`,
		channelOneID,
	); count != 0 {
		t.Fatalf("channel messages after root delete = %d, want 0", count)
	}

	registry, err := toolswiring.NewRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	result := executeToolOK(t, registry, tools.Call{
		Identifier: tools.MessageIdentifier,
		Action:     "sendMessage",
		Arguments: mustJSONArgs(t, map[string]any{
			"platform":  "slack",
			"channelId": channelOneID,
			"content":   "sent through registry",
		}),
		Scope: alice,
	})
	if result.Output == nil {
		t.Fatal("registry sendMessage output is nil")
	}
}
