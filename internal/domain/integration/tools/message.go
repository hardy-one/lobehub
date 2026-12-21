package tools

import (
	"context"
	"fmt"
)

// MessagePort is the domain port consumed by the message tool. Implementations
// own platform clients, bot/messenger routing and permission checks for the
// supplied Scope.
type MessagePort interface {
	SendMessage(ctx context.Context, scope Scope, input MessageSendInput) (MessageSendResult, error)
	ReadMessages(ctx context.Context, scope Scope, input MessageReadInput) (MessageReadResult, error)
	EditMessage(ctx context.Context, scope Scope, input MessageEditInput) (MessageMutationResult, error)
	DeleteMessage(ctx context.Context, scope Scope, target MessageTarget) (MessageMutationResult, error)
	SearchMessages(ctx context.Context, scope Scope, input MessageSearchInput) (MessageSearchResult, error)
	ReactToMessage(ctx context.Context, scope Scope, input MessageReactionInput) (MessageMutationResult, error)
	GetReactions(ctx context.Context, scope Scope, target MessageTarget) ([]MessageReaction, error)
	PinMessage(ctx context.Context, scope Scope, target MessageTarget) (MessageMutationResult, error)
	UnpinMessage(ctx context.Context, scope Scope, target MessageTarget) (MessageMutationResult, error)
	ListPins(ctx context.Context, scope Scope, target MessageTarget) ([]MessageRecord, error)
	CreateThread(ctx context.Context, scope Scope, input MessageCreateThreadInput) (MessageThread, error)
	ListThreads(ctx context.Context, scope Scope, target MessageTarget) ([]MessageThread, error)
	ReplyToThread(ctx context.Context, scope Scope, input MessageReplyInput) (MessageSendResult, error)
}

// MessageSendAttachment is one outbound attachment.
type MessageSendAttachment struct {
	Type     string `json:"type"`
	Data     string `json:"data,omitempty"`
	FetchURL string `json:"fetchUrl,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
	Name     string `json:"name,omitempty"`
}

// MessageSendInput is the sendMessage payload.
type MessageSendInput struct {
	Platform                string
	ChannelID               string
	Content                 string
	ReplyTo                 string
	BotID                   string
	MessengerInstallationID string
	Attachments             []MessageSendAttachment
	Embeds                  []map[string]any
}

// MessageSendResult is the sent message identity.
type MessageSendResult struct {
	MessageID string `json:"messageId"`
	ChannelID string `json:"channelId,omitempty"`
	Timestamp string `json:"timestamp,omitempty"`
}

// MessageRecord is the unified message item projection.
type MessageRecord struct {
	ID          string           `json:"id"`
	Platform    string           `json:"platform,omitempty"`
	ChannelID   string           `json:"channelId,omitempty"`
	AuthorID    string           `json:"authorId,omitempty"`
	AuthorName  string           `json:"authorName,omitempty"`
	Content     string           `json:"content"`
	ReplyTo     string           `json:"replyTo,omitempty"`
	Timestamp   string           `json:"timestamp,omitempty"`
	Attachments []map[string]any `json:"attachments,omitempty"`
}

// MessageReadInput is the readMessages payload.
type MessageReadInput struct {
	Platform  string
	ChannelID string
	After     string
	Before    string
	Cursor    string
	StartTime string
	EndTime   string
}

// MessageReadResult is the readMessages projection.
type MessageReadResult struct {
	Messages   []MessageRecord `json:"messages"`
	NextCursor string          `json:"nextCursor,omitempty"`
}

// MessageEditInput is the editMessage payload.
type MessageEditInput struct {
	Platform  string
	ChannelID string
	MessageID string
	Content   string
}

// MessageTarget identifies a message in a channel.
type MessageTarget struct {
	Platform  string
	ChannelID string
	MessageID string
}

// MessageMutationResult is the common result for edit/delete/react/pin/unpin.
type MessageMutationResult struct {
	MessageID string `json:"messageId,omitempty"`
	Success   bool   `json:"success"`
}

// MessageSearchInput is the searchMessages payload.
type MessageSearchInput struct {
	Platform  string
	ChannelID string
	Query     string
	AuthorID  string
	Limit     int
}

// MessageSearchResult is the searchMessages projection.
type MessageSearchResult struct {
	Messages []MessageRecord `json:"messages"`
	Total    int             `json:"total"`
}

// MessageReactionInput is the reactToMessage payload.
type MessageReactionInput struct {
	Platform  string
	ChannelID string
	MessageID string
	Emoji     string
}

// MessageReaction is one reaction summary.
type MessageReaction struct {
	Emoji string   `json:"emoji"`
	Count int      `json:"count"`
	Users []string `json:"users,omitempty"`
}

// MessageCreateThreadInput is the createThread payload.
type MessageCreateThreadInput struct {
	Platform  string
	ChannelID string
	Name      string
	Content   string
	MessageID string
}

// MessageThread is one thread summary.
type MessageThread struct {
	ID              string `json:"id"`
	ChannelID       string `json:"channelId,omitempty"`
	Name            string `json:"name,omitempty"`
	ParentMessageID string `json:"parentMessageId,omitempty"`
}

// MessageReplyInput is the replyToThread payload.
type MessageReplyInput struct {
	Platform                string
	ThreadID                string
	Content                 string
	BotID                   string
	MessengerInstallationID string
	Attachments             []MessageSendAttachment
	Embeds                  []map[string]any
}

// MessageTool implements the in-process Tier 1 lobe-message tool.
type MessageTool struct {
	port MessagePort
}

// NewMessageTool builds the tool over port.
func NewMessageTool(port MessagePort) (*MessageTool, error) {
	if port == nil {
		return nil, fmt.Errorf("message tool requires a MessagePort")
	}
	return &MessageTool{port: port}, nil
}

// Manifest returns the message manifest aligned with
// packages/builtin-tool-message for the implemented actions.
func (*MessageTool) Manifest() Manifest { return messageManifest() }

// Execute dispatches one message action.
func (t *MessageTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "message service is not configured")
	}
	switch inv.Action {
	case "sendMessage":
		return t.sendMessage(ctx, inv)
	case "readMessages":
		return t.readMessages(ctx, inv)
	case "editMessage":
		return t.editMessage(ctx, inv)
	case "deleteMessage":
		return t.deleteMessage(ctx, inv)
	case "searchMessages":
		return t.searchMessages(ctx, inv)
	case "reactToMessage":
		return t.reactToMessage(ctx, inv)
	case "getReactions":
		return t.getReactions(ctx, inv)
	case "pinMessage":
		return t.pinMessage(ctx, inv)
	case "unpinMessage":
		return t.unpinMessage(ctx, inv)
	case "listPins":
		return t.listPins(ctx, inv)
	case "createThread":
		return t.createThread(ctx, inv)
	case "listThreads":
		return t.listThreads(ctx, inv)
	case "replyToThread":
		return t.replyToThread(ctx, inv)
	default:
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown message action %q", inv.Action))
	}
}

func messagePlatformArg(action string, args map[string]any) (string, error) {
	platform, err := requiredStringArg(args, "platform")
	if err != nil {
		return "", actionError(action, "platform", "is required")
	}
	return platform, nil
}

func messageTargetArgs(action string, args map[string]any) (MessageTarget, error) {
	platform, err := messagePlatformArg(action, args)
	if err != nil {
		return MessageTarget{}, err
	}
	channelID, err := requiredStringArg(args, "channelId")
	if err != nil {
		return MessageTarget{}, actionError(action, "channelId", "is required")
	}
	return MessageTarget{Platform: platform, ChannelID: channelID}, nil
}

func messageTargetWithIDArgs(action string, args map[string]any) (MessageTarget, error) {
	target, err := messageTargetArgs(action, args)
	if err != nil {
		return MessageTarget{}, err
	}
	messageID, err := requiredStringArg(args, "messageId")
	if err != nil {
		return MessageTarget{}, actionError(action, "messageId", "is required")
	}
	target.MessageID = messageID
	return target, nil
}

func messageAttachments(args map[string]any) []MessageSendAttachment {
	rawList, ok := args["attachments"].([]any)
	if !ok {
		return nil
	}
	out := make([]MessageSendAttachment, 0, len(rawList))
	for _, item := range rawList {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, MessageSendAttachment{
			Type:     stringArg(obj, "type"),
			Data:     stringArg(obj, "data"),
			FetchURL: stringArg(obj, "fetchUrl"),
			MimeType: stringArg(obj, "mimeType"),
			Name:     stringArg(obj, "name"),
		})
	}
	return out
}

func (t *MessageTool) sendMessage(ctx context.Context, inv Invocation) (ToolOutput, error) {
	target, err := messageTargetArgs("sendMessage", inv.Arguments)
	if err != nil {
		return ToolOutput{}, err
	}
	content, err := requiredStringArg(inv.Arguments, "content")
	if err != nil {
		return ToolOutput{}, actionError("sendMessage", "content", "is required")
	}
	if botID := stringArg(inv.Arguments, "botId"); botID != "" && stringArg(inv.Arguments, "messengerInstallationId") != "" {
		return ToolOutput{}, actionError("sendMessage", "botId", "cannot be combined with messengerInstallationId")
	}
	input := MessageSendInput{
		Platform:                target.Platform,
		ChannelID:               target.ChannelID,
		Content:                 content,
		ReplyTo:                 stringArg(inv.Arguments, "replyTo"),
		BotID:                   stringArg(inv.Arguments, "botId"),
		MessengerInstallationID: stringArg(inv.Arguments, "messengerInstallationId"),
		Attachments:             messageAttachments(inv.Arguments),
		Embeds:                  objectSliceArg(inv.Arguments, "embeds"),
	}
	result, err := t.port.SendMessage(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	return ToolOutput{Content: "Message sent", Output: result}, nil
}

func (t *MessageTool) readMessages(ctx context.Context, inv Invocation) (ToolOutput, error) {
	target, err := messageTargetArgs("readMessages", inv.Arguments)
	if err != nil {
		return ToolOutput{}, err
	}
	input := MessageReadInput{
		Platform:  target.Platform,
		ChannelID: target.ChannelID,
		After:     stringArg(inv.Arguments, "after"),
		Before:    stringArg(inv.Arguments, "before"),
		Cursor:    stringArg(inv.Arguments, "cursor"),
		StartTime: stringArg(inv.Arguments, "startTime"),
		EndTime:   stringArg(inv.Arguments, "endTime"),
	}
	result, err := t.port.ReadMessages(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	if result.Messages == nil {
		result.Messages = []MessageRecord{}
	}
	return ToolOutput{Content: fmt.Sprintf("%d messages", len(result.Messages)), Output: result}, nil
}

func (t *MessageTool) editMessage(ctx context.Context, inv Invocation) (ToolOutput, error) {
	target, err := messageTargetWithIDArgs("editMessage", inv.Arguments)
	if err != nil {
		return ToolOutput{}, err
	}
	content, err := requiredStringArg(inv.Arguments, "content")
	if err != nil {
		return ToolOutput{}, actionError("editMessage", "content", "is required")
	}
	result, err := t.port.EditMessage(ctx, inv.Scope, MessageEditInput{
		Platform:  target.Platform,
		ChannelID: target.ChannelID,
		MessageID: target.MessageID,
		Content:   content,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	if result.MessageID == "" {
		result.MessageID = target.MessageID
	}
	result.Success = true
	return ToolOutput{Content: "Message edited", Output: result}, nil
}

func (t *MessageTool) deleteMessage(ctx context.Context, inv Invocation) (ToolOutput, error) {
	target, err := messageTargetWithIDArgs("deleteMessage", inv.Arguments)
	if err != nil {
		return ToolOutput{}, err
	}
	result, err := t.port.DeleteMessage(ctx, inv.Scope, target)
	if err != nil {
		return ToolOutput{}, err
	}
	if result.MessageID == "" {
		result.MessageID = target.MessageID
	}
	result.Success = true
	return ToolOutput{Content: "Message deleted", Output: result}, nil
}

func (t *MessageTool) searchMessages(ctx context.Context, inv Invocation) (ToolOutput, error) {
	target, err := messageTargetArgs("searchMessages", inv.Arguments)
	if err != nil {
		return ToolOutput{}, err
	}
	query, err := requiredStringArg(inv.Arguments, "query")
	if err != nil {
		return ToolOutput{}, actionError("searchMessages", "query", "is required")
	}
	input := MessageSearchInput{
		Platform:  target.Platform,
		ChannelID: target.ChannelID,
		Query:     query,
		AuthorID:  stringArg(inv.Arguments, "authorId"),
		Limit:     intArg(inv.Arguments, "limit", 25),
	}
	result, err := t.port.SearchMessages(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	if result.Messages == nil {
		result.Messages = []MessageRecord{}
	}
	return ToolOutput{Content: fmt.Sprintf("%d messages", result.Total), Output: result}, nil
}

func (t *MessageTool) reactToMessage(ctx context.Context, inv Invocation) (ToolOutput, error) {
	target, err := messageTargetWithIDArgs("reactToMessage", inv.Arguments)
	if err != nil {
		return ToolOutput{}, err
	}
	emoji, err := requiredStringArg(inv.Arguments, "emoji")
	if err != nil {
		return ToolOutput{}, actionError("reactToMessage", "emoji", "is required")
	}
	result, err := t.port.ReactToMessage(ctx, inv.Scope, MessageReactionInput{
		Platform:  target.Platform,
		ChannelID: target.ChannelID,
		MessageID: target.MessageID,
		Emoji:     emoji,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	if result.MessageID == "" {
		result.MessageID = target.MessageID
	}
	result.Success = true
	return ToolOutput{Content: "Reaction added", Output: result}, nil
}

func (t *MessageTool) getReactions(ctx context.Context, inv Invocation) (ToolOutput, error) {
	target, err := messageTargetWithIDArgs("getReactions", inv.Arguments)
	if err != nil {
		return ToolOutput{}, err
	}
	reactions, err := t.port.GetReactions(ctx, inv.Scope, target)
	if err != nil {
		return ToolOutput{}, err
	}
	if reactions == nil {
		reactions = []MessageReaction{}
	}
	return ToolOutput{
		Content: fmt.Sprintf("%d reactions", len(reactions)),
		Output:  map[string]any{"messageId": target.MessageID, "reactions": reactions},
	}, nil
}

func (t *MessageTool) pinMessage(ctx context.Context, inv Invocation) (ToolOutput, error) {
	target, err := messageTargetWithIDArgs("pinMessage", inv.Arguments)
	if err != nil {
		return ToolOutput{}, err
	}
	result, err := t.port.PinMessage(ctx, inv.Scope, target)
	if err != nil {
		return ToolOutput{}, err
	}
	if result.MessageID == "" {
		result.MessageID = target.MessageID
	}
	result.Success = true
	return ToolOutput{Content: "Message pinned", Output: result}, nil
}

func (t *MessageTool) unpinMessage(ctx context.Context, inv Invocation) (ToolOutput, error) {
	target, err := messageTargetWithIDArgs("unpinMessage", inv.Arguments)
	if err != nil {
		return ToolOutput{}, err
	}
	result, err := t.port.UnpinMessage(ctx, inv.Scope, target)
	if err != nil {
		return ToolOutput{}, err
	}
	if result.MessageID == "" {
		result.MessageID = target.MessageID
	}
	result.Success = true
	return ToolOutput{Content: "Message unpinned", Output: result}, nil
}

func (t *MessageTool) listPins(ctx context.Context, inv Invocation) (ToolOutput, error) {
	target, err := messageTargetArgs("listPins", inv.Arguments)
	if err != nil {
		return ToolOutput{}, err
	}
	pins, err := t.port.ListPins(ctx, inv.Scope, target)
	if err != nil {
		return ToolOutput{}, err
	}
	if pins == nil {
		pins = []MessageRecord{}
	}
	return ToolOutput{
		Content: fmt.Sprintf("%d pinned messages", len(pins)),
		Output:  map[string]any{"pins": pins},
	}, nil
}

func (t *MessageTool) createThread(ctx context.Context, inv Invocation) (ToolOutput, error) {
	target, err := messageTargetArgs("createThread", inv.Arguments)
	if err != nil {
		return ToolOutput{}, err
	}
	name, err := requiredStringArg(inv.Arguments, "name")
	if err != nil {
		return ToolOutput{}, actionError("createThread", "name", "is required")
	}
	thread, err := t.port.CreateThread(ctx, inv.Scope, MessageCreateThreadInput{
		Platform:  target.Platform,
		ChannelID: target.ChannelID,
		Name:      name,
		Content:   stringArg(inv.Arguments, "content"),
		MessageID: stringArg(inv.Arguments, "messageId"),
	})
	if err != nil {
		return ToolOutput{}, err
	}
	return ToolOutput{Content: thread.ID, Output: thread}, nil
}

func (t *MessageTool) listThreads(ctx context.Context, inv Invocation) (ToolOutput, error) {
	target, err := messageTargetArgs("listThreads", inv.Arguments)
	if err != nil {
		return ToolOutput{}, err
	}
	threads, err := t.port.ListThreads(ctx, inv.Scope, target)
	if err != nil {
		return ToolOutput{}, err
	}
	if threads == nil {
		threads = []MessageThread{}
	}
	return ToolOutput{
		Content: fmt.Sprintf("%d threads", len(threads)),
		Output:  map[string]any{"threads": threads},
	}, nil
}

func (t *MessageTool) replyToThread(ctx context.Context, inv Invocation) (ToolOutput, error) {
	platform, err := messagePlatformArg("replyToThread", inv.Arguments)
	if err != nil {
		return ToolOutput{}, err
	}
	threadID, err := requiredStringArg(inv.Arguments, "threadId")
	if err != nil {
		return ToolOutput{}, actionError("replyToThread", "threadId", "is required")
	}
	content, err := requiredStringArg(inv.Arguments, "content")
	if err != nil {
		return ToolOutput{}, actionError("replyToThread", "content", "is required")
	}
	if botID := stringArg(inv.Arguments, "botId"); botID != "" && stringArg(inv.Arguments, "messengerInstallationId") != "" {
		return ToolOutput{}, actionError("replyToThread", "botId", "cannot be combined with messengerInstallationId")
	}
	result, err := t.port.ReplyToThread(ctx, inv.Scope, MessageReplyInput{
		Platform:                platform,
		ThreadID:                threadID,
		Content:                 content,
		BotID:                   stringArg(inv.Arguments, "botId"),
		MessengerInstallationID: stringArg(inv.Arguments, "messengerInstallationId"),
		Attachments:             messageAttachments(inv.Arguments),
		Embeds:                  objectSliceArg(inv.Arguments, "embeds"),
	})
	if err != nil {
		return ToolOutput{}, err
	}
	return ToolOutput{Content: "Reply sent", Output: result}, nil
}
