package tools

import (
	"context"
	"errors"
	"testing"
)

type fakeMessagePort struct {
	scope         Scope
	lastAction    string
	sendInput     MessageSendInput
	readInput     MessageReadInput
	editInput     MessageEditInput
	target        MessageTarget
	searchInput   MessageSearchInput
	reactionInput MessageReactionInput
	createInput   MessageCreateThreadInput
	replyInput    MessageReplyInput

	sendResult      MessageSendResult
	readResult      MessageReadResult
	mutationResult  MessageMutationResult
	searchResult    MessageSearchResult
	reactionsResult []MessageReaction
	pinsResult      []MessageRecord
	threadResult    MessageThread
	threadsResult   []MessageThread
	replyResult     MessageSendResult
	err             error
}

func (f *fakeMessagePort) record(action string, scope Scope) error {
	f.scope = scope
	f.lastAction = action
	return f.err
}

func (f *fakeMessagePort) SendMessage(ctx context.Context, scope Scope, input MessageSendInput) (MessageSendResult, error) {
	f.sendInput = input
	if err := f.record("sendMessage", scope); err != nil {
		return MessageSendResult{}, err
	}
	return f.sendResult, nil
}

func (f *fakeMessagePort) ReadMessages(ctx context.Context, scope Scope, input MessageReadInput) (MessageReadResult, error) {
	f.readInput = input
	if err := f.record("readMessages", scope); err != nil {
		return MessageReadResult{}, err
	}
	return f.readResult, nil
}

func (f *fakeMessagePort) EditMessage(ctx context.Context, scope Scope, input MessageEditInput) (MessageMutationResult, error) {
	f.editInput = input
	if err := f.record("editMessage", scope); err != nil {
		return MessageMutationResult{}, err
	}
	return f.mutationResult, nil
}

func (f *fakeMessagePort) DeleteMessage(ctx context.Context, scope Scope, target MessageTarget) (MessageMutationResult, error) {
	f.target = target
	if err := f.record("deleteMessage", scope); err != nil {
		return MessageMutationResult{}, err
	}
	return f.mutationResult, nil
}

func (f *fakeMessagePort) SearchMessages(ctx context.Context, scope Scope, input MessageSearchInput) (MessageSearchResult, error) {
	f.searchInput = input
	if err := f.record("searchMessages", scope); err != nil {
		return MessageSearchResult{}, err
	}
	return f.searchResult, nil
}

func (f *fakeMessagePort) ReactToMessage(ctx context.Context, scope Scope, input MessageReactionInput) (MessageMutationResult, error) {
	f.reactionInput = input
	if err := f.record("reactToMessage", scope); err != nil {
		return MessageMutationResult{}, err
	}
	return f.mutationResult, nil
}

func (f *fakeMessagePort) GetReactions(ctx context.Context, scope Scope, target MessageTarget) ([]MessageReaction, error) {
	f.target = target
	if err := f.record("getReactions", scope); err != nil {
		return nil, err
	}
	return f.reactionsResult, nil
}

func (f *fakeMessagePort) PinMessage(ctx context.Context, scope Scope, target MessageTarget) (MessageMutationResult, error) {
	f.target = target
	if err := f.record("pinMessage", scope); err != nil {
		return MessageMutationResult{}, err
	}
	return f.mutationResult, nil
}

func (f *fakeMessagePort) UnpinMessage(ctx context.Context, scope Scope, target MessageTarget) (MessageMutationResult, error) {
	f.target = target
	if err := f.record("unpinMessage", scope); err != nil {
		return MessageMutationResult{}, err
	}
	return f.mutationResult, nil
}

func (f *fakeMessagePort) ListPins(ctx context.Context, scope Scope, target MessageTarget) ([]MessageRecord, error) {
	f.target = target
	if err := f.record("listPins", scope); err != nil {
		return nil, err
	}
	return f.pinsResult, nil
}

func (f *fakeMessagePort) CreateThread(ctx context.Context, scope Scope, input MessageCreateThreadInput) (MessageThread, error) {
	f.createInput = input
	if err := f.record("createThread", scope); err != nil {
		return MessageThread{}, err
	}
	return f.threadResult, nil
}

func (f *fakeMessagePort) ListThreads(ctx context.Context, scope Scope, target MessageTarget) ([]MessageThread, error) {
	f.target = target
	if err := f.record("listThreads", scope); err != nil {
		return nil, err
	}
	return f.threadsResult, nil
}

func (f *fakeMessagePort) ReplyToThread(ctx context.Context, scope Scope, input MessageReplyInput) (MessageSendResult, error) {
	f.replyInput = input
	if err := f.record("replyToThread", scope); err != nil {
		return MessageSendResult{}, err
	}
	return f.replyResult, nil
}

func messageScope() Scope {
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		Permissions: []string{PermissionMessageRead, PermissionMessageWrite},
	}
}

func TestMessageToolActions(t *testing.T) {
	port := &fakeMessagePort{
		sendResult:      MessageSendResult{MessageID: "msg_sent", ChannelID: "chan_1"},
		readResult:      MessageReadResult{Messages: []MessageRecord{{ID: "m1", Content: "hi"}}, NextCursor: "c2"},
		mutationResult:  MessageMutationResult{MessageID: "m1"},
		searchResult:    MessageSearchResult{Messages: []MessageRecord{{ID: "m1", Content: "hello"}}, Total: 1},
		reactionsResult: []MessageReaction{{Emoji: "👍", Count: 2}},
		pinsResult:      []MessageRecord{{ID: "m1", Content: "pinned"}},
		threadResult:    MessageThread{ID: "thread_1", ChannelID: "chan_1", Name: "Planning"},
		threadsResult:   []MessageThread{{ID: "thread_1", Name: "Planning"}},
		replyResult:     MessageSendResult{MessageID: "msg_reply", ChannelID: "chan_1"},
	}
	tool, err := NewMessageTool(port)
	if err != nil {
		t.Fatalf("NewMessageTool: %v", err)
	}
	registry := newToolRegistry(t, tool)

	send := executeOK(t, registry, Call{
		Identifier: MessageIdentifier,
		Action:     "sendMessage",
		Arguments: mustArgs(t, map[string]any{
			"platform":  "discord",
			"channelId": "chan_1",
			"content":   "hello",
			"replyTo":   "m0",
			"botId":     "bot_1",
			"attachments": []any{
				map[string]any{"type": "image", "fetchUrl": "https://example.test/a.png", "name": "a.png"},
			},
			"embeds": []any{map[string]any{"title": "Report"}},
		}),
		Scope: messageScope(),
	})
	if send.Content != "Message sent" || port.sendInput.Platform != "discord" ||
		port.sendInput.ChannelID != "chan_1" || port.sendInput.Content != "hello" ||
		port.sendInput.ReplyTo != "m0" || port.sendInput.BotID != "bot_1" ||
		len(port.sendInput.Attachments) != 1 || port.sendInput.Attachments[0].FetchURL != "https://example.test/a.png" ||
		len(port.sendInput.Embeds) != 1 {
		t.Fatalf("send input = %#v", port.sendInput)
	}
	if port.scope.UserID != "user-1" || port.scope.WorkspaceID != "ws-1" {
		t.Fatalf("scope not forwarded: %#v", port.scope)
	}
	if sendOutput, ok := send.Output.(MessageSendResult); !ok || sendOutput.MessageID != "msg_sent" {
		t.Fatalf("send output = %#v", send.Output)
	}

	read := executeOK(t, registry, Call{
		Identifier: MessageIdentifier,
		Action:     "readMessages",
		Arguments: mustArgs(t, map[string]any{
			"platform": "slack", "channelId": "C1", "after": "m0", "before": "m9", "cursor": "c1",
			"startTime": "100", "endTime": "200",
		}),
		Scope: messageScope(),
	})
	if port.readInput.Platform != "slack" || port.readInput.After != "m0" ||
		port.readInput.Before != "m9" || port.readInput.Cursor != "c1" ||
		port.readInput.StartTime != "100" || port.readInput.EndTime != "200" {
		t.Fatalf("read input = %#v", port.readInput)
	}
	if read.Content != "1 messages" {
		t.Fatalf("read content = %q", read.Content)
	}

	edited := executeOK(t, registry, Call{
		Identifier: MessageIdentifier,
		Action:     "editMessage",
		Arguments:  mustArgs(t, map[string]any{"platform": "discord", "channelId": "c", "messageId": "m1", "content": "new"}),
		Scope:      messageScope(),
	})
	if port.editInput.Content != "new" {
		t.Fatalf("edit input = %#v", port.editInput)
	}
	if editOutput, ok := edited.Output.(MessageMutationResult); !ok || !editOutput.Success || editOutput.MessageID != "m1" {
		t.Fatalf("edit = %#v", edited)
	}

	deleted := executeOK(t, registry, Call{
		Identifier: MessageIdentifier,
		Action:     "deleteMessage",
		Arguments:  mustArgs(t, map[string]any{"platform": "discord", "channelId": "c", "messageId": "m1"}),
		Scope:      messageScope(),
	})
	if port.target.MessageID != "m1" {
		t.Fatalf("delete target = %#v", port.target)
	}
	if deleteOutput, ok := deleted.Output.(MessageMutationResult); !ok || !deleteOutput.Success || deleteOutput.MessageID != "m1" {
		t.Fatalf("delete = %#v", deleted)
	}

	search := executeOK(t, registry, Call{
		Identifier: MessageIdentifier,
		Action:     "searchMessages",
		Arguments:  mustArgs(t, map[string]any{"platform": "discord", "channelId": "c", "query": "hello", "authorId": "u1"}),
		Scope:      messageScope(),
	})
	if port.searchInput.Query != "hello" || port.searchInput.AuthorID != "u1" ||
		port.searchInput.Limit != 25 || search.Content != "1 messages" {
		t.Fatalf("search = %#v input=%#v", search, port.searchInput)
	}

	reacted := executeOK(t, registry, Call{
		Identifier: MessageIdentifier,
		Action:     "reactToMessage",
		Arguments:  mustArgs(t, map[string]any{"platform": "discord", "channelId": "c", "messageId": "m1", "emoji": "👍"}),
		Scope:      messageScope(),
	})
	if port.reactionInput.Emoji != "👍" {
		t.Fatalf("react input = %#v", port.reactionInput)
	}
	if reactOutput, ok := reacted.Output.(MessageMutationResult); !ok || !reactOutput.Success {
		t.Fatalf("react = %#v", reacted)
	}

	reactions := executeOK(t, registry, Call{
		Identifier: MessageIdentifier,
		Action:     "getReactions",
		Arguments:  mustArgs(t, map[string]any{"platform": "discord", "channelId": "c", "messageId": "m1"}),
		Scope:      messageScope(),
	})
	if reactions.Content != "1 reactions" {
		t.Fatalf("getReactions = %#v", reactions)
	}
	reactionOutput := outputMap(t, reactions)
	if len(reactionOutput["reactions"].([]MessageReaction)) != 1 {
		t.Fatalf("reaction output = %#v", reactionOutput)
	}

	for _, action := range []string{"pinMessage", "unpinMessage"} {
		result := executeOK(t, registry, Call{
			Identifier: MessageIdentifier,
			Action:     action,
			Arguments:  mustArgs(t, map[string]any{"platform": "discord", "channelId": "c", "messageId": "m1"}),
			Scope:      messageScope(),
		})
		if pinOutput, ok := result.Output.(MessageMutationResult); !ok || !pinOutput.Success || port.target.MessageID != "m1" {
			t.Fatalf("%s = %#v", action, result)
		}
	}

	pins := executeOK(t, registry, Call{
		Identifier: MessageIdentifier,
		Action:     "listPins",
		Arguments:  mustArgs(t, map[string]any{"platform": "discord", "channelId": "c"}),
		Scope:      messageScope(),
	})
	if pins.Content != "1 pinned messages" {
		t.Fatalf("listPins = %#v", pins)
	}

	thread := executeOK(t, registry, Call{
		Identifier: MessageIdentifier,
		Action:     "createThread",
		Arguments: mustArgs(t, map[string]any{
			"platform": "discord", "channelId": "c", "name": "Planning", "content": "start", "messageId": "m1",
		}),
		Scope: messageScope(),
	})
	if thread.Content != "thread_1" || port.createInput.Name != "Planning" ||
		port.createInput.Content != "start" || port.createInput.MessageID != "m1" {
		t.Fatalf("createThread = %#v input=%#v", thread, port.createInput)
	}

	threads := executeOK(t, registry, Call{
		Identifier: MessageIdentifier,
		Action:     "listThreads",
		Arguments:  mustArgs(t, map[string]any{"platform": "discord", "channelId": "c"}),
		Scope:      messageScope(),
	})
	if threads.Content != "1 threads" {
		t.Fatalf("listThreads = %#v", threads)
	}

	reply := executeOK(t, registry, Call{
		Identifier: MessageIdentifier,
		Action:     "replyToThread",
		Arguments: mustArgs(t, map[string]any{
			"platform": "discord", "threadId": "thread_1", "content": "reply",
			"messengerInstallationId": "inst_1",
			"attachments":             []any{map[string]any{"type": "file", "data": "YQ=="}},
		}),
		Scope: messageScope(),
	})
	if reply.Content != "Reply sent" || port.replyInput.ThreadID != "thread_1" ||
		port.replyInput.Content != "reply" || port.replyInput.MessengerInstallationID != "inst_1" ||
		len(port.replyInput.Attachments) != 1 || port.replyInput.Attachments[0].Data != "YQ==" {
		t.Fatalf("reply = %#v input=%#v", reply, port.replyInput)
	}
}

func TestMessageToolErrorsAndPermissions(t *testing.T) {
	port := &fakeMessagePort{}
	tool, err := NewMessageTool(port)
	if err != nil {
		t.Fatalf("NewMessageTool: %v", err)
	}
	registry := newToolRegistry(t, tool)

	toolErr := executeErr(t, registry, Call{
		Identifier: MessageIdentifier,
		Action:     "listPins",
		Arguments:  mustArgs(t, map[string]any{"platform": "discord", "channelId": "c"}),
		Scope:      Scope{Permissions: []string{PermissionMessageRead}},
	})
	if toolErr.Code != ErrorCodeUnauthenticated {
		t.Fatalf("unauthenticated = %#v", toolErr)
	}
	toolErr = executeErr(t, registry, Call{
		Identifier: MessageIdentifier,
		Action:     "listPins",
		Arguments:  mustArgs(t, map[string]any{"platform": "discord", "channelId": "c"}),
		Scope:      Scope{UserID: "u", Permissions: []string{PermissionMessageWrite}},
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("read permission = %#v", toolErr)
	}
	toolErr = executeErr(t, registry, Call{
		Identifier: MessageIdentifier,
		Action:     "sendMessage",
		Arguments:  mustArgs(t, map[string]any{"platform": "discord", "channelId": "c", "content": "hi"}),
		Scope:      Scope{UserID: "u", Permissions: []string{PermissionMessageRead}},
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("write permission = %#v", toolErr)
	}

	invalidCases := []struct {
		name   string
		action string
		args   map[string]any
	}{
		{"invalid platform", "sendMessage", map[string]any{"platform": "icq", "channelId": "c", "content": "hi"}},
		{"blank content", "sendMessage", map[string]any{"platform": "discord", "channelId": "c", "content": " "}},
		{"blank channel", "readMessages", map[string]any{"platform": "discord", "channelId": ""}},
		{"route conflict", "sendMessage", map[string]any{
			"platform": "discord", "channelId": "c", "content": "hi",
			"botId": "b", "messengerInstallationId": "i",
		}},
		{"invalid attachment type", "sendMessage", map[string]any{
			"platform": "discord", "channelId": "c", "content": "hi",
			"attachments": []any{map[string]any{"type": "sticker"}},
		}},
		{"attachment extra property", "sendMessage", map[string]any{
			"platform": "discord", "channelId": "c", "content": "hi",
			"attachments": []any{map[string]any{"type": "image", "extra": true}},
		}},
		{"extra top-level property", "listPins", map[string]any{"platform": "discord", "channelId": "c", "cursor": "x"}},
		{"missing emoji", "reactToMessage", map[string]any{"platform": "discord", "channelId": "c", "messageId": "m"}},
		{"reply conflict", "replyToThread", map[string]any{
			"platform": "discord", "threadId": "t", "content": "hi",
			"botId": "b", "messengerInstallationId": "i",
		}},
		{"search limit too high", "searchMessages", map[string]any{
			"platform": "discord", "channelId": "c", "query": "q", "limit": 101,
		}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			toolErr := executeErr(t, registry, Call{
				Identifier: MessageIdentifier,
				Action:     tc.action,
				Arguments:  mustArgs(t, tc.args),
				Scope:      messageScope(),
			})
			if toolErr.Code != ErrorCodeInvalidArguments {
				t.Fatalf("code = %q (%s)", toolErr.Code, toolErr.Message)
			}
		})
	}

	port.err = ErrUnavailable
	toolErr = executeErr(t, registry, Call{
		Identifier: MessageIdentifier,
		Action:     "listPins",
		Arguments:  mustArgs(t, map[string]any{"platform": "discord", "channelId": "c"}),
		Scope:      messageScope(),
	})
	if toolErr.Code != ErrorCodeUnavailable {
		t.Fatalf("unavailable mapping = %#v", toolErr)
	}
	port.err = errors.New("telegram bot token invalid: secret-token")
	toolErr = executeErr(t, registry, Call{
		Identifier: MessageIdentifier,
		Action:     "sendMessage",
		Arguments:  mustArgs(t, map[string]any{"platform": "telegram", "channelId": "c", "content": "hi"}),
		Scope:      messageScope(),
	})
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("internal error = %#v", toolErr)
	}
}
