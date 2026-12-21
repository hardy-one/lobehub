package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// MessageRepository is the persistence port consumed by MessageService. The
// PostgreSQL implementation is store.MessageStore; tests may substitute fakes.
type MessageRepository interface {
	Create(ctx context.Context, input store.CreateMessageInput) (*store.MessageRecord, error)
	BatchCreate(ctx context.Context, inputs []store.CreateMessageInput) ([]*store.MessageRecord, error)
	FindByID(ctx context.Context, id string) (*store.MessageRecord, error)
	FindByIDs(ctx context.Context, ids []string) ([]*store.MessageRecord, error)
	FindByClientID(ctx context.Context, clientID string) (*store.MessageRecord, error)
	Query(ctx context.Context, params store.QueryMessagesParams) (store.QueryMessagesResult, error)
	QueryBySessionID(ctx context.Context, sessionID *string) ([]*store.MessageRecord, error)
	QueryTopicMessageTree(ctx context.Context, topicID string, threadID *string) ([]store.MessageTreeNode, error)
	Children(ctx context.Context, parentID string) ([]*store.MessageRecord, error)
	IsDescendantOf(ctx context.Context, topicID, ancestorID, descendantID string) (bool, error)
	Update(ctx context.Context, id string, patch store.MessageUpdate) (*store.MessageRecord, error)
	UpdateMetadata(ctx context.Context, id string, patch map[string]any) (*store.MessageRecord, error)
	Delete(ctx context.Context, id string) (int64, error)
	DeleteMany(ctx context.Context, ids []string) (int64, error)
	DeleteAll(ctx context.Context) (int64, error)
	SoftDelete(ctx context.Context, ids []string, opts store.MessageSoftDeleteOptions) ([]*store.SoftDeletedMessage, error)
	Restore(ctx context.Context, entries []store.RestoreMessageEntry) ([]*store.MessageRecord, error)
	FindTrashedByIDs(ctx context.Context, ids []string) ([]*store.MessageRecord, error)
	Purge(ctx context.Context, ids []string) ([]string, error)

	Relations(ctx context.Context, messageIDs []string) (map[string]*store.MessageRelations, error)
	AddFilesToMessage(ctx context.Context, messageID string, fileIDs []string) ([]store.MessageFileRecord, error)
	UpdateMessagePlugin(ctx context.Context, id string, patch store.MessagePluginUpdate) (*store.MessagePluginRecord, error)
	UpdatePluginState(ctx context.Context, id string, patch map[string]any) (*store.MessagePluginRecord, error)
	UpdatePluginError(ctx context.Context, id string, value any) (*store.MessagePluginRecord, error)
	UpdateToolMessage(ctx context.Context, id string, patch store.ToolMessageUpdate) (*store.ToolMessageUpdateResult, error)
	UpdateToolArguments(ctx context.Context, toolCallID, args string) (*store.MessageRecord, *store.MessagePluginRecord, error)
	UpdateMessageGroupMetadata(ctx context.Context, groupID string, patch map[string]any) (*store.MessageGroupRecord, error)
	MessageGroupByID(ctx context.Context, id string) (*store.MessageGroupRecord, error)
	DeleteMessageQuery(ctx context.Context, id string) (int64, error)
	RemoveMessagesByAssistant(ctx context.Context, agentID, sessionID, topicID, groupID *string) (int64, error)
	RemoveMessagesByGroup(ctx context.Context, groupID string, topicID *string) (int64, error)
	CreateCompressionGroup(ctx context.Context, topicID string, threadID *string, messageIDs, sourceGroupIDs []string) (*store.CreateCompressionGroupResult, error)
	FinalizeCompression(ctx context.Context, topicID string, threadID *string, groupID, content string, sourceGroupIDs []string) (*store.FinalizeCompressionGroup, error)
	CancelCompression(ctx context.Context, topicID string, threadID *string, groupID string) error
	GetCompressedGroupMembers(ctx context.Context, groupID, topicID, untilID string, limit int) ([]*store.MessageRecord, *string, error)
	GetMessagesByCursor(ctx context.Context, params store.MessageCursorPageParams) (store.MessageCursorPageResult, error)
	ListAll(ctx context.Context, params store.MessageAnalyticsListParams) (store.MessageAnalyticsListResult, error)
	Count(ctx context.Context, filters store.MessageAnalyticsFilters) (int64, error)
	CountByTopic(ctx context.Context, filters store.MessageAnalyticsFilters) ([]store.TopicMessageCount, error)
	CountWords(ctx context.Context, startDate, endDate, rangeStart, rangeEnd *string) (int64, error)
	TopicStats(ctx context.Context, filters store.MessageAnalyticsFilters) (core.TopicMessageStats, error)
	RankModels(ctx context.Context, limit int) ([]store.ModelRankItem, error)
	GetHeatmaps(ctx context.Context) ([]store.HeatmapPoint, error)
	GetTokenHeatmaps(ctx context.Context) ([]store.HeatmapPoint, error)
	FindReasonings(ctx context.Context, ids []string) (map[string]any, error)
	GetMessageOrigin(ctx context.Context, id string) (*store.MessageRecord, error)
	GetToolResultPayloads(ctx context.Context, messageIDs []string) ([]store.ToolResultPayload, error)
	GetInterventionSnapshot(ctx context.Context, topicID string, messageIDs []string) (string, []store.InterventionStatusEntry, error)
	SearchInTopic(ctx context.Context, topicID, keyword string, limit int) ([]store.TopicMessageSearchMatch, error)
	SearchMessages(ctx context.Context, keywords string) ([]*store.MessageRecord, error)
	SearchByKeyword(ctx context.Context, params store.MessageKeywordSearchParams) (store.MessageKeywordSearchResult, error)
}
