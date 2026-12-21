package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

const (
	messageReadPageSize = 50
	messageQueryPage    = 100
)

// MessageAdapterOption customizes MessageAdapter.
type MessageAdapterOption func(*MessageAdapter)

// WithMessageClock overrides the clock used by the scoped channel store.
func WithMessageClock(now func() time.Time) MessageAdapterOption {
	return func(a *MessageAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// MessageAdapter implements tools.MessagePort over the conversation channel
// store (channels, channel_messages, reactions, pins and threads).
type MessageAdapter struct {
	db  *sql.DB
	now func() time.Time
}

var _ tools.MessagePort = (*MessageAdapter)(nil)

// NewMessageAdapter builds the real message tool port over db.
func NewMessageAdapter(db *sql.DB, opts ...MessageAdapterOption) *MessageAdapter {
	adapter := &MessageAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *MessageAdapter) ready() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("%w: conversation database is not configured", tools.ErrUnavailable)
	}
	return nil
}

func (a *MessageAdapter) storeFor(scope tools.Scope) (*store.ChannelStore, error) {
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return nil, tools.ErrPermissionDenied
	}
	var workspaceID *string
	if ws := strings.TrimSpace(scope.WorkspaceID); ws != "" {
		workspaceID = &ws
	}
	return store.NewChannelStore(a.db, store.ChannelStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       a.now,
	}), nil
}

func mapConversationToolError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, store.ErrNilDB) {
		return fmt.Errorf("%w: conversation database is not configured", tools.ErrUnavailable)
	}
	switch {
	case errors.Is(err, store.ErrInvalidInput):
		return fmt.Errorf("%w: invalid message input", tools.ErrInvalidInput)
	case errors.Is(err, store.ErrConflict):
		return fmt.Errorf("%w: message resource conflict", tools.ErrConflict)
	case errors.Is(err, store.ErrChannelNotFound),
		errors.Is(err, store.ErrChannelMessageNotFound),
		errors.Is(err, store.ErrChannelThreadNotFound),
		errors.Is(err, store.ErrReferenceViolation):
		return fmt.Errorf("%w: message resource not found", tools.ErrNotFound)
	case errors.Is(err, store.ErrChannelForbidden):
		return fmt.Errorf("%w: message operation is not permitted", tools.ErrPermissionDenied)
	case errors.Is(err, store.ErrChannelArchived),
		errors.Is(err, store.ErrChannelThreadArchived),
		errors.Is(err, store.ErrChannelPinLimitReached):
		return fmt.Errorf("%w: message operation is not available in the current state", tools.ErrFailedPrecondition)
	default:
		return err
	}
}

func validateMessagePlatform(platform string) (string, error) {
	trimmed := strings.TrimSpace(platform)
	for _, candidate := range tools.MessagePlatforms {
		if trimmed == candidate {
			return trimmed, nil
		}
	}
	return "", fmt.Errorf("%w: unsupported message platform %q", tools.ErrInvalidInput, platform)
}

func channelMetadataPlatform(channel *store.ChannelRecord) string {
	if channel == nil || channel.Metadata == nil {
		return ""
	}
	value, _ := channel.Metadata["platform"].(string)
	return strings.TrimSpace(value)
}

func verifyChannelPlatform(channel *store.ChannelRecord, platform string) error {
	expected := channelMetadataPlatform(channel)
	if expected != "" && expected != platform {
		return fmt.Errorf(
			"%w: channel platform %q does not match %q",
			tools.ErrInvalidInput, expected, platform,
		)
	}
	return nil
}

func (a *MessageAdapter) resolveChannel(
	ctx context.Context,
	scope tools.Scope,
	platform, channelID string,
) (*store.ChannelStore, *store.ChannelRecord, error) {
	if err := a.ready(); err != nil {
		return nil, nil, err
	}
	normalizedPlatform, err := validateMessagePlatform(platform)
	if err != nil {
		return nil, nil, err
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return nil, nil, tools.ErrInvalidInput
	}
	channelStore, err := a.storeFor(scope)
	if err != nil {
		return nil, nil, err
	}
	channel, err := channelStore.FindByID(ctx, channelID)
	if err != nil {
		return nil, nil, mapConversationToolError(err)
	}
	if channel == nil {
		return nil, nil, tools.ErrNotFound
	}
	if err := verifyChannelPlatform(channel, normalizedPlatform); err != nil {
		return nil, nil, err
	}
	return channelStore, channel, nil
}

func messageRecord(
	record *store.ChannelMessageRecord,
	platform string,
	channel *store.ChannelRecord,
) tools.MessageRecord {
	if record == nil {
		return tools.MessageRecord{}
	}
	authorID := ""
	if record.UserID != nil {
		authorID = *record.UserID
	} else if record.AgentID != nil {
		authorID = *record.AgentID
	}
	replyTo := ""
	if record.ReplyToID != nil {
		replyTo = *record.ReplyToID
	}
	platformValue := platform
	if record.Metadata != nil {
		if raw, ok := record.Metadata["platform"].(string); ok && strings.TrimSpace(raw) != "" {
			platformValue = strings.TrimSpace(raw)
		}
	}
	if platformValue == "" {
		platformValue = channelMetadataPlatform(channel)
	}
	authorName := ""
	if record.Metadata != nil {
		authorName, _ = record.Metadata["authorName"].(string)
	}
	return tools.MessageRecord{
		ID:          record.ID,
		Platform:    platformValue,
		ChannelID:   record.ChannelID,
		AuthorID:    authorID,
		AuthorName:  authorName,
		Content:     record.Content,
		ReplyTo:     replyTo,
		Timestamp:   record.CreatedAt.UTC().Format(time.RFC3339Nano),
		Attachments: metadataAttachments(record.Metadata),
	}
}

func metadataAttachments(metadata map[string]any) []map[string]any {
	if metadata == nil {
		return nil
	}
	raw, ok := metadata["attachments"]
	if !ok || raw == nil {
		return nil
	}
	switch typed := raw.(type) {
	case []map[string]any:
		return typed
	case []any:
		out := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			if object, ok := item.(map[string]any); ok {
				out = append(out, object)
			}
		}
		return out
	default:
		return nil
	}
}

func messageSendMetadata(input tools.MessageSendInput, platform string) map[string]any {
	metadata := map[string]any{"platform": platform}
	if len(input.Attachments) > 0 {
		metadata["attachments"] = input.Attachments
	}
	if len(input.Embeds) > 0 {
		metadata["embeds"] = input.Embeds
	}
	if input.BotID != "" {
		metadata["botId"] = input.BotID
	}
	if input.MessengerInstallationID != "" {
		metadata["messengerInstallationId"] = input.MessengerInstallationID
	}
	return metadata
}

func (a *MessageAdapter) queryAllMessages(
	ctx context.Context,
	channelStore *store.ChannelStore,
	channelID string,
	beforeSequence *int,
) ([]*store.ChannelMessageRecord, error) {
	items := make([]*store.ChannelMessageRecord, 0)
	cursor := beforeSequence
	for {
		params := store.QueryChannelMessagesParams{
			ChannelID: channelID,
			Limit:     messageQueryPage,
		}
		if cursor != nil {
			params.BeforeSequence = cursor
		}
		result, err := channelStore.QueryMessages(ctx, params)
		if err != nil {
			return nil, mapConversationToolError(err)
		}
		if len(result.Items) == 0 {
			break
		}
		items = append(items, result.Items...)
		if len(result.Items) < messageQueryPage {
			break
		}
		oldest := result.Items[len(result.Items)-1].Sequence
		if oldest <= 1 {
			break
		}
		next := oldest
		cursor = &next
	}
	return items, nil
}

func resolveMessageSequence(
	ctx context.Context,
	channelStore *store.ChannelStore,
	channelID, raw string,
) (int, bool, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return 0, false, nil
	}
	if parsed, err := strconv.Atoi(value); err == nil {
		if parsed <= 0 {
			return 0, false, tools.ErrInvalidInput
		}
		return parsed, true, nil
	}
	record, err := channelStore.FindMessage(ctx, channelID, value)
	if err != nil {
		return 0, false, mapConversationToolError(err)
	}
	if record == nil {
		return 0, false, tools.ErrNotFound
	}
	return record.Sequence, true, nil
}

func parseMessageTime(raw string) (*time.Time, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return nil, nil
	}
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		parsed := time.Unix(seconds, 0).UTC()
		return &parsed, nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return &parsed, nil
		}
	}
	return nil, fmt.Errorf("%w: invalid message timestamp %q", tools.ErrInvalidInput, raw)
}

// SendMessage creates one message in the target channel.
func (a *MessageAdapter) SendMessage(
	ctx context.Context,
	scope tools.Scope,
	input tools.MessageSendInput,
) (tools.MessageSendResult, error) {
	channelStore, channel, err := a.resolveChannel(ctx, scope, input.Platform, input.ChannelID)
	if err != nil {
		return tools.MessageSendResult{}, err
	}
	content := strings.TrimSpace(input.Content)
	if content == "" {
		return tools.MessageSendResult{}, tools.ErrInvalidInput
	}
	payload := store.CreateChannelMessageInput{
		Content:  input.Content,
		Metadata: messageSendMetadata(input, input.Platform),
	}
	if replyTo := strings.TrimSpace(input.ReplyTo); replyTo != "" {
		payload.ReplyToID = &replyTo
	}
	record, createErr := channelStore.CreateMessage(ctx, channel.ID, payload)
	if createErr != nil {
		return tools.MessageSendResult{}, mapConversationToolError(createErr)
	}
	if record == nil {
		return tools.MessageSendResult{}, errors.New("conversation store returned no message")
	}
	return tools.MessageSendResult{
		MessageID: record.ID,
		ChannelID: record.ChannelID,
		Timestamp: record.CreatedAt.UTC().Format(time.RFC3339Nano),
	}, nil
}

// ReadMessages reads recent channel messages in chronological order.
func (a *MessageAdapter) ReadMessages(
	ctx context.Context,
	scope tools.Scope,
	input tools.MessageReadInput,
) (tools.MessageReadResult, error) {
	channelStore, channel, err := a.resolveChannel(ctx, scope, input.Platform, input.ChannelID)
	if err != nil {
		return tools.MessageReadResult{}, err
	}
	cursorRaw := input.Cursor
	if strings.TrimSpace(cursorRaw) == "" {
		cursorRaw = input.Before
	}
	before, hasBefore, err := resolveMessageSequence(ctx, channelStore, channel.ID, cursorRaw)
	if err != nil {
		return tools.MessageReadResult{}, err
	}
	after, hasAfter, err := resolveMessageSequence(ctx, channelStore, channel.ID, input.After)
	if err != nil {
		return tools.MessageReadResult{}, err
	}
	startTime, err := parseMessageTime(input.StartTime)
	if err != nil {
		return tools.MessageReadResult{}, err
	}
	endTime, err := parseMessageTime(input.EndTime)
	if err != nil {
		return tools.MessageReadResult{}, err
	}
	var beforePtr *int
	if hasBefore {
		beforePtr = &before
	}
	all, err := a.queryAllMessages(ctx, channelStore, channel.ID, beforePtr)
	if err != nil {
		return tools.MessageReadResult{}, err
	}
	filtered := make([]*store.ChannelMessageRecord, 0, len(all))
	for _, record := range all {
		if hasBefore && record.Sequence >= before {
			continue
		}
		if hasAfter && record.Sequence <= after {
			continue
		}
		if startTime != nil && record.CreatedAt.Before(*startTime) {
			continue
		}
		if endTime != nil && !record.CreatedAt.Before(*endTime) {
			continue
		}
		filtered = append(filtered, record)
	}
	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].Sequence < filtered[j].Sequence
	})
	nextCursor := ""
	var page []*store.ChannelMessageRecord
	switch {
	case hasBefore:
		if len(filtered) > messageReadPageSize {
			page = filtered[len(filtered)-messageReadPageSize:]
			nextCursor = strconv.Itoa(page[0].Sequence)
		} else {
			page = filtered
		}
	case hasAfter:
		if len(filtered) > messageReadPageSize {
			page = filtered[:messageReadPageSize]
			nextCursor = strconv.Itoa(page[len(page)-1].Sequence)
		} else {
			page = filtered
		}
	default:
		if len(filtered) > messageReadPageSize {
			page = filtered[len(filtered)-messageReadPageSize:]
			nextCursor = strconv.Itoa(page[0].Sequence)
		} else {
			page = filtered
		}
	}
	messages := make([]tools.MessageRecord, 0, len(page))
	for _, record := range page {
		messages = append(messages, messageRecord(record, input.Platform, channel))
	}
	return tools.MessageReadResult{Messages: messages, NextCursor: nextCursor}, nil
}

// EditMessage edits the content of an existing message.
func (a *MessageAdapter) EditMessage(
	ctx context.Context,
	scope tools.Scope,
	input tools.MessageEditInput,
) (tools.MessageMutationResult, error) {
	channelStore, channel, err := a.resolveChannel(ctx, scope, input.Platform, input.ChannelID)
	if err != nil {
		return tools.MessageMutationResult{}, err
	}
	messageID := strings.TrimSpace(input.MessageID)
	if messageID == "" || strings.TrimSpace(input.Content) == "" {
		return tools.MessageMutationResult{}, tools.ErrInvalidInput
	}
	content := input.Content
	updated, updateErr := channelStore.UpdateMessage(ctx, channel.ID, messageID, store.ChannelMessageUpdate{
		Content: store.SetOptional(&content),
	})
	if updateErr != nil {
		return tools.MessageMutationResult{}, mapConversationToolError(updateErr)
	}
	if updated == nil {
		return tools.MessageMutationResult{}, tools.ErrNotFound
	}
	return tools.MessageMutationResult{MessageID: updated.ID, Success: true}, nil
}

// DeleteMessage removes one message from its channel.
func (a *MessageAdapter) DeleteMessage(
	ctx context.Context,
	scope tools.Scope,
	target tools.MessageTarget,
) (tools.MessageMutationResult, error) {
	channelStore, channel, err := a.resolveChannel(ctx, scope, target.Platform, target.ChannelID)
	if err != nil {
		return tools.MessageMutationResult{}, err
	}
	messageID := strings.TrimSpace(target.MessageID)
	if messageID == "" {
		return tools.MessageMutationResult{}, tools.ErrInvalidInput
	}
	affected, deleteErr := channelStore.DeleteMessage(ctx, channel.ID, messageID)
	if deleteErr != nil {
		return tools.MessageMutationResult{}, mapConversationToolError(deleteErr)
	}
	if affected == 0 {
		return tools.MessageMutationResult{}, tools.ErrNotFound
	}
	return tools.MessageMutationResult{MessageID: messageID, Success: true}, nil
}

// SearchMessages searches channel history by content and optional author.
func (a *MessageAdapter) SearchMessages(
	ctx context.Context,
	scope tools.Scope,
	input tools.MessageSearchInput,
) (tools.MessageSearchResult, error) {
	channelStore, channel, err := a.resolveChannel(ctx, scope, input.Platform, input.ChannelID)
	if err != nil {
		return tools.MessageSearchResult{}, err
	}
	query := strings.TrimSpace(input.Query)
	if query == "" || input.Limit < 1 || input.Limit > 100 {
		return tools.MessageSearchResult{}, tools.ErrInvalidInput
	}
	authorID := strings.TrimSpace(input.AuthorID)
	all, err := a.queryAllMessages(ctx, channelStore, channel.ID, nil)
	if err != nil {
		return tools.MessageSearchResult{}, err
	}
	lowerQuery := strings.ToLower(query)
	matches := make([]*store.ChannelMessageRecord, 0)
	for _, record := range all {
		if !strings.Contains(strings.ToLower(record.Content), lowerQuery) {
			continue
		}
		if authorID != "" {
			matchUser := record.UserID != nil && *record.UserID == authorID
			matchAgent := record.AgentID != nil && *record.AgentID == authorID
			if !matchUser && !matchAgent {
				continue
			}
		}
		matches = append(matches, record)
	}
	sort.Slice(matches, func(i, j int) bool {
		return matches[i].Sequence > matches[j].Sequence
	})
	total := len(matches)
	if len(matches) > input.Limit {
		matches = matches[:input.Limit]
	}
	messages := make([]tools.MessageRecord, 0, len(matches))
	for _, record := range matches {
		messages = append(messages, messageRecord(record, input.Platform, channel))
	}
	return tools.MessageSearchResult{Messages: messages, Total: total}, nil
}

// ReactToMessage adds one emoji reaction to a message.
func (a *MessageAdapter) ReactToMessage(
	ctx context.Context,
	scope tools.Scope,
	input tools.MessageReactionInput,
) (tools.MessageMutationResult, error) {
	channelStore, channel, err := a.resolveChannel(ctx, scope, input.Platform, input.ChannelID)
	if err != nil {
		return tools.MessageMutationResult{}, err
	}
	messageID := strings.TrimSpace(input.MessageID)
	emoji := strings.TrimSpace(input.Emoji)
	if messageID == "" || emoji == "" {
		return tools.MessageMutationResult{}, tools.ErrInvalidInput
	}
	if _, reactErr := channelStore.AddReaction(ctx, channel.ID, messageID, emoji); reactErr != nil {
		return tools.MessageMutationResult{}, mapConversationToolError(reactErr)
	}
	return tools.MessageMutationResult{MessageID: messageID, Success: true}, nil
}

// GetReactions returns aggregated reactions for one message.
func (a *MessageAdapter) GetReactions(
	ctx context.Context,
	scope tools.Scope,
	target tools.MessageTarget,
) ([]tools.MessageReaction, error) {
	channelStore, channel, err := a.resolveChannel(ctx, scope, target.Platform, target.ChannelID)
	if err != nil {
		return nil, err
	}
	messageID := strings.TrimSpace(target.MessageID)
	if messageID == "" {
		return nil, tools.ErrInvalidInput
	}
	records, queryErr := channelStore.QueryReactions(ctx, channel.ID, messageID)
	if queryErr != nil {
		return nil, mapConversationToolError(queryErr)
	}
	order := make([]string, 0)
	byEmoji := make(map[string]*tools.MessageReaction)
	for _, record := range records {
		reaction := byEmoji[record.Emoji]
		if reaction == nil {
			reaction = &tools.MessageReaction{Emoji: record.Emoji}
			byEmoji[record.Emoji] = reaction
			order = append(order, record.Emoji)
		}
		reaction.Count++
		reaction.Users = append(reaction.Users, record.MemberID)
	}
	out := make([]tools.MessageReaction, 0, len(order))
	for _, emoji := range order {
		out = append(out, *byEmoji[emoji])
	}
	return out, nil
}

// PinMessage pins a main-timeline message in a channel.
func (a *MessageAdapter) PinMessage(
	ctx context.Context,
	scope tools.Scope,
	target tools.MessageTarget,
) (tools.MessageMutationResult, error) {
	channelStore, channel, err := a.resolveChannel(ctx, scope, target.Platform, target.ChannelID)
	if err != nil {
		return tools.MessageMutationResult{}, err
	}
	messageID := strings.TrimSpace(target.MessageID)
	if messageID == "" {
		return tools.MessageMutationResult{}, tools.ErrInvalidInput
	}
	if _, pinErr := channelStore.PinMessage(ctx, channel.ID, messageID); pinErr != nil {
		return tools.MessageMutationResult{}, mapConversationToolError(pinErr)
	}
	return tools.MessageMutationResult{MessageID: messageID, Success: true}, nil
}

// UnpinMessage removes a message pin.
func (a *MessageAdapter) UnpinMessage(
	ctx context.Context,
	scope tools.Scope,
	target tools.MessageTarget,
) (tools.MessageMutationResult, error) {
	channelStore, channel, err := a.resolveChannel(ctx, scope, target.Platform, target.ChannelID)
	if err != nil {
		return tools.MessageMutationResult{}, err
	}
	messageID := strings.TrimSpace(target.MessageID)
	if messageID == "" {
		return tools.MessageMutationResult{}, tools.ErrInvalidInput
	}
	message, findErr := channelStore.FindMessage(ctx, channel.ID, messageID)
	if findErr != nil {
		return tools.MessageMutationResult{}, mapConversationToolError(findErr)
	}
	if message == nil {
		return tools.MessageMutationResult{}, tools.ErrNotFound
	}
	if _, unpinErr := channelStore.UnpinMessage(ctx, channel.ID, messageID); unpinErr != nil {
		return tools.MessageMutationResult{}, mapConversationToolError(unpinErr)
	}
	return tools.MessageMutationResult{MessageID: messageID, Success: true}, nil
}

// ListPins lists pinned messages in a channel.
func (a *MessageAdapter) ListPins(
	ctx context.Context,
	scope tools.Scope,
	target tools.MessageTarget,
) ([]tools.MessageRecord, error) {
	channelStore, channel, err := a.resolveChannel(ctx, scope, target.Platform, target.ChannelID)
	if err != nil {
		return nil, err
	}
	pins, queryErr := channelStore.QueryPins(ctx, channel.ID)
	if queryErr != nil {
		return nil, mapConversationToolError(queryErr)
	}
	messages := make([]tools.MessageRecord, 0, len(pins))
	for _, pin := range pins {
		record, findErr := channelStore.FindMessage(ctx, channel.ID, pin.MessageID)
		if findErr != nil {
			return nil, mapConversationToolError(findErr)
		}
		if record != nil {
			messages = append(messages, messageRecord(record, target.Platform, channel))
		}
	}
	return messages, nil
}

// CreateThread creates a thread, optionally rooted at MessageID and optionally
// posting an initial message into the new thread.
func (a *MessageAdapter) CreateThread(
	ctx context.Context,
	scope tools.Scope,
	input tools.MessageCreateThreadInput,
) (tools.MessageThread, error) {
	channelStore, channel, err := a.resolveChannel(ctx, scope, input.Platform, input.ChannelID)
	if err != nil {
		return tools.MessageThread{}, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return tools.MessageThread{}, tools.ErrInvalidInput
	}
	rootID := strings.TrimSpace(input.MessageID)
	if rootID != "" {
		root, findErr := channelStore.FindMessage(ctx, channel.ID, rootID)
		if findErr != nil {
			return tools.MessageThread{}, mapConversationToolError(findErr)
		}
		if root == nil {
			return tools.MessageThread{}, tools.ErrNotFound
		}
	} else {
		rootContent := input.Content
		if strings.TrimSpace(rootContent) == "" {
			rootContent = name
		}
		root, createErr := channelStore.CreateMessage(ctx, channel.ID, store.CreateChannelMessageInput{
			Content:  rootContent,
			Metadata: map[string]any{"platform": input.Platform, "threadRoot": true},
		})
		if createErr != nil {
			return tools.MessageThread{}, mapConversationToolError(createErr)
		}
		rootID = root.ID
	}
	thread, threadErr := channelStore.CreateThread(ctx, channel.ID, store.CreateChannelThreadInput{
		RootMessageID: rootID,
		Metadata: map[string]any{
			"name":     name,
			"platform": input.Platform,
		},
	})
	if threadErr != nil {
		return tools.MessageThread{}, mapConversationToolError(threadErr)
	}
	if input.MessageID != "" && strings.TrimSpace(input.Content) != "" {
		content := input.Content
		threadID := thread.ID
		if _, replyErr := channelStore.CreateMessage(ctx, channel.ID, store.CreateChannelMessageInput{
			ThreadID: &threadID,
			Content:  content,
			Metadata: map[string]any{"platform": input.Platform},
		}); replyErr != nil {
			return tools.MessageThread{}, mapConversationToolError(replyErr)
		}
	}
	return tools.MessageThread{
		ID:              thread.ID,
		ChannelID:       thread.ChannelID,
		Name:            name,
		ParentMessageID: thread.RootMessageID,
	}, nil
}

func threadName(thread *store.ChannelThreadRecord) string {
	if thread == nil || thread.Metadata == nil {
		return ""
	}
	name, _ := thread.Metadata["name"].(string)
	return name
}

// ListThreads lists live threads in a channel.
func (a *MessageAdapter) ListThreads(
	ctx context.Context,
	scope tools.Scope,
	target tools.MessageTarget,
) ([]tools.MessageThread, error) {
	channelStore, channel, err := a.resolveChannel(ctx, scope, target.Platform, target.ChannelID)
	if err != nil {
		return nil, err
	}
	threads := make([]tools.MessageThread, 0)
	const pageSize = 50
	for page := 0; ; page++ {
		result, queryErr := channelStore.QueryThreads(ctx, store.QueryChannelThreadsParams{
			ChannelID: channel.ID,
			Current:   page,
			PageSize:  pageSize,
		})
		if queryErr != nil {
			return nil, mapConversationToolError(queryErr)
		}
		for _, record := range result.Items {
			threads = append(threads, tools.MessageThread{
				ID:              record.ID,
				ChannelID:       record.ChannelID,
				Name:            threadName(record),
				ParentMessageID: record.RootMessageID,
			})
		}
		if len(result.Items) == 0 || int64((page+1)*pageSize) >= result.Total {
			break
		}
	}
	return threads, nil
}

func (a *MessageAdapter) findThreadChannel(
	ctx context.Context,
	channelStore *store.ChannelStore,
	threadID string,
) (*store.ChannelRecord, *store.ChannelThreadRecord, error) {
	const pageSize = 50
	for page := 0; ; page++ {
		result, err := channelStore.Query(ctx, store.QueryChannelsParams{
			Current:  page,
			PageSize: pageSize,
		})
		if err != nil {
			return nil, nil, mapConversationToolError(err)
		}
		for _, channel := range result.Items {
			thread, findErr := channelStore.FindThread(ctx, channel.ID, threadID)
			if findErr != nil {
				return nil, nil, mapConversationToolError(findErr)
			}
			if thread != nil {
				return channel, thread, nil
			}
		}
		if len(result.Items) == 0 || int64((page+1)*pageSize) >= result.Total {
			break
		}
	}
	return nil, nil, tools.ErrNotFound
}

// ReplyToThread posts a reply into an existing thread.
func (a *MessageAdapter) ReplyToThread(
	ctx context.Context,
	scope tools.Scope,
	input tools.MessageReplyInput,
) (tools.MessageSendResult, error) {
	if err := a.ready(); err != nil {
		return tools.MessageSendResult{}, err
	}
	platform, err := validateMessagePlatform(input.Platform)
	if err != nil {
		return tools.MessageSendResult{}, err
	}
	threadID := strings.TrimSpace(input.ThreadID)
	if threadID == "" || strings.TrimSpace(input.Content) == "" {
		return tools.MessageSendResult{}, tools.ErrInvalidInput
	}
	channelStore, err := a.storeFor(scope)
	if err != nil {
		return tools.MessageSendResult{}, err
	}
	channel, thread, findErr := a.findThreadChannel(ctx, channelStore, threadID)
	if findErr != nil {
		return tools.MessageSendResult{}, findErr
	}
	if err := verifyChannelPlatform(channel, platform); err != nil {
		return tools.MessageSendResult{}, err
	}
	metadata := map[string]any{"platform": platform}
	if len(input.Attachments) > 0 {
		metadata["attachments"] = input.Attachments
	}
	if len(input.Embeds) > 0 {
		metadata["embeds"] = input.Embeds
	}
	if input.BotID != "" {
		metadata["botId"] = input.BotID
	}
	if input.MessengerInstallationID != "" {
		metadata["messengerInstallationId"] = input.MessengerInstallationID
	}
	record, createErr := channelStore.CreateMessage(ctx, channel.ID, store.CreateChannelMessageInput{
		ThreadID: &thread.ID,
		Content:  input.Content,
		Metadata: metadata,
	})
	if createErr != nil {
		return tools.MessageSendResult{}, mapConversationToolError(createErr)
	}
	return tools.MessageSendResult{
		MessageID: record.ID,
		ChannelID: record.ChannelID,
		Timestamp: record.CreatedAt.UTC().Format(time.RFC3339Nano),
	}, nil
}
