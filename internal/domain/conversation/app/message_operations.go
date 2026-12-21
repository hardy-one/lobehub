package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// BatchMutateOperation is one discriminated batchMutate operation.
type BatchMutateOperation struct {
	Type        string
	Message     *store.CreateMessageInput
	ID          string
	Value       *store.MessageUpdate
	ToolMessage *store.ToolMessageUpdate
}

// BatchMutateOperationResult mirrors MessageService.batchMutate results[].
type BatchMutateOperationResult struct {
	Index   int
	Type    string
	ID      string
	Success bool
	Error   string
}

func describeBatchMutateError(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "request canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "request deadline exceeded"
	case errors.Is(err, store.ErrInvalidInput):
		return "invalid input"
	case errors.Is(err, store.ErrMessageNotFound), errors.Is(err, store.ErrMessagePluginNotFound), errors.Is(err, store.ErrToolCallNotFound):
		return "not found"
	case errors.Is(err, store.ErrReferenceViolation):
		return "reference not found"
	case errors.Is(err, store.ErrConflict):
		return "conflict"
	default:
		return "operation failed"
	}
}

// BatchMutate applies createMessage/updateMessage/updateToolMessage operations
// in order, each independently, mirroring MessageService.batchMutate.
func (s *MessageService) BatchMutate(
	ctx context.Context,
	operations []BatchMutateOperation,
) ([]BatchMutateOperationResult, bool, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, false, err
	}
	if len(operations) == 0 || len(operations) > 200 {
		return nil, false, fmt.Errorf("%w: batch must contain 1..200 operations", store.ErrInvalidInput)
	}
	for _, op := range operations {
		switch op.Type {
		case "createMessage":
			if op.Message == nil {
				return nil, false, fmt.Errorf("%w: createMessage payload is required", store.ErrInvalidInput)
			}
		case "updateMessage":
			if strings.TrimSpace(op.ID) == "" || op.Value == nil {
				return nil, false, fmt.Errorf("%w: updateMessage id and value are required", store.ErrInvalidInput)
			}
		case "updateToolMessage":
			if strings.TrimSpace(op.ID) == "" || op.ToolMessage == nil {
				return nil, false, fmt.Errorf("%w: updateToolMessage id and value are required", store.ErrInvalidInput)
			}
		default:
			return nil, false, fmt.Errorf("%w: unknown batch operation type", store.ErrInvalidInput)
		}
	}
	results := make([]BatchMutateOperationResult, 0, len(operations))
	allOK := true
	for index, op := range operations {
		result := BatchMutateOperationResult{Index: index, Type: op.Type, Success: true}
		switch op.Type {
		case "createMessage":
			prepared, prepErr := prepareCreateMessageInput(*op.Message)
			if prepErr != nil {
				result.Success = false
				result.ID = op.Message.ID
				result.Error = describeBatchMutateError(prepErr)
				break
			}
			prepared.Metadata = core.OmitServerOwnedMessageMetadata(prepared.Metadata)
			rec, createErr := repo.Create(ctx, prepared)
			if createErr != nil {
				result.Success = false
				result.ID = op.Message.ID
				result.Error = describeBatchMutateError(createErr)
				break
			}
			if rec != nil {
				result.ID = rec.ID
			}
		case "updateMessage":
			result.ID = op.ID
			if op.Value.Role.Set && (op.Value.Role.Value == nil || !core.IsValidMessageRole(*op.Value.Role.Value)) {
				result.Success = false
				result.Error = "invalid input"
				break
			}
			rec, updateErr := repo.Update(ctx, op.ID, *op.Value)
			if updateErr != nil {
				result.Success = false
				result.Error = describeBatchMutateError(updateErr)
			} else if rec == nil {
				result.Success = false
				result.Error = "not found"
			}
		case "updateToolMessage":
			result.ID = op.ID
			if _, updateErr := repo.UpdateToolMessage(ctx, op.ID, *op.ToolMessage); updateErr != nil {
				result.Success = false
				result.Error = describeBatchMutateError(updateErr)
			}
		}
		if !result.Success {
			allOK = false
		}
		results = append(results, result)
	}
	return results, allOK, nil
}

func (s *MessageService) Relations(ctx context.Context, ids []string) (map[string]*store.MessageRelations, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.Relations(ctx, ids)
}

func (s *MessageService) AddFilesToMessage(ctx context.Context, messageID string, fileIDs []string) ([]store.MessageFileRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.AddFilesToMessage(ctx, messageID, fileIDs)
}

func (s *MessageService) UpdateMessagePlugin(ctx context.Context, id string, patch store.MessagePluginUpdate) (*store.MessagePluginRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.UpdateMessagePlugin(ctx, id, patch)
}

func (s *MessageService) UpdatePluginState(ctx context.Context, id string, patch map[string]any) (*store.MessagePluginRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	if patch == nil {
		return nil, fmt.Errorf("%w: state is required", store.ErrInvalidInput)
	}
	return repo.UpdatePluginState(ctx, id, patch)
}

func (s *MessageService) UpdatePluginError(ctx context.Context, id string, value any) (*store.MessagePluginRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.UpdatePluginError(ctx, id, value)
}

func (s *MessageService) UpdateToolMessage(ctx context.Context, id string, patch store.ToolMessageUpdate) (*store.ToolMessageUpdateResult, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.UpdateToolMessage(ctx, id, patch)
}

func (s *MessageService) UpdateToolArguments(ctx context.Context, toolCallID, args string) (*store.MessageRecord, *store.MessagePluginRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, nil, err
	}
	return repo.UpdateToolArguments(ctx, toolCallID, args)
}

func (s *MessageService) UpdateMessageGroupMetadata(ctx context.Context, groupID string, patch map[string]any) (*store.MessageGroupRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.UpdateMessageGroupMetadata(ctx, groupID, patch)
}

func (s *MessageService) MessageGroupByID(ctx context.Context, id string) (*store.MessageGroupRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.MessageGroupByID(ctx, id)
}

func (s *MessageService) DeleteMessageQuery(ctx context.Context, id string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.DeleteMessageQuery(ctx, id)
}

func (s *MessageService) RemoveMessagesByAssistant(ctx context.Context, agentID, sessionID, topicID, groupID *string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.RemoveMessagesByAssistant(ctx, agentID, sessionID, topicID, groupID)
}

func (s *MessageService) RemoveMessagesByGroup(ctx context.Context, groupID string, topicID *string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.RemoveMessagesByGroup(ctx, groupID, topicID)
}

func (s *MessageService) CreateCompressionGroup(ctx context.Context, topicID string, threadID *string, messageIDs, sourceGroupIDs []string) (*store.CreateCompressionGroupResult, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.CreateCompressionGroup(ctx, topicID, threadID, messageIDs, sourceGroupIDs)
}

func (s *MessageService) FinalizeCompression(ctx context.Context, topicID string, threadID *string, groupID, content string, sourceGroupIDs []string) (*store.FinalizeCompressionGroup, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FinalizeCompression(ctx, topicID, threadID, groupID, content, sourceGroupIDs)
}

func (s *MessageService) CancelCompression(ctx context.Context, topicID string, threadID *string, groupID string) error {
	repo, err := s.repository()
	if err != nil {
		return err
	}
	return repo.CancelCompression(ctx, topicID, threadID, groupID)
}

func (s *MessageService) GetCompressedGroupMembers(ctx context.Context, groupID, topicID, untilID string, limit int) ([]*store.MessageRecord, *string, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, nil, err
	}
	return repo.GetCompressedGroupMembers(ctx, groupID, topicID, untilID, limit)
}

func (s *MessageService) GetMessagesByCursor(ctx context.Context, params store.MessageCursorPageParams) (store.MessageCursorPageResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.MessageCursorPageResult{}, err
	}
	return repo.GetMessagesByCursor(ctx, params)
}

func (s *MessageService) ListAll(ctx context.Context, params store.MessageAnalyticsListParams) (store.MessageAnalyticsListResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.MessageAnalyticsListResult{}, err
	}
	return repo.ListAll(ctx, params)
}

func (s *MessageService) Count(ctx context.Context, filters store.MessageAnalyticsFilters) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.Count(ctx, filters)
}

func (s *MessageService) CountByTopic(ctx context.Context, filters store.MessageAnalyticsFilters) ([]store.TopicMessageCount, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.CountByTopic(ctx, filters)
}

func (s *MessageService) CountWords(ctx context.Context, startDate, endDate, rangeStart, rangeEnd *string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.CountWords(ctx, startDate, endDate, rangeStart, rangeEnd)
}

func (s *MessageService) TopicStats(ctx context.Context, filters store.MessageAnalyticsFilters) (core.TopicMessageStats, error) {
	repo, err := s.repository()
	if err != nil {
		return core.TopicMessageStats{}, err
	}
	return repo.TopicStats(ctx, filters)
}

func (s *MessageService) RankModels(ctx context.Context, limit int) ([]store.ModelRankItem, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.RankModels(ctx, limit)
}

func (s *MessageService) GetHeatmaps(ctx context.Context) ([]store.HeatmapPoint, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.GetHeatmaps(ctx)
}

func (s *MessageService) GetTokenHeatmaps(ctx context.Context) ([]store.HeatmapPoint, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.GetTokenHeatmaps(ctx)
}

func (s *MessageService) FindReasonings(ctx context.Context, ids []string) (map[string]any, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindReasonings(ctx, ids)
}

func (s *MessageService) GetMessageOrigin(ctx context.Context, id string) (*store.MessageRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.GetMessageOrigin(ctx, id)
}

func (s *MessageService) GetToolResultPayloads(ctx context.Context, ids []string) ([]store.ToolResultPayload, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.GetToolResultPayloads(ctx, ids)
}

func (s *MessageService) GetInterventionSnapshot(ctx context.Context, topicID string, ids []string) (string, []store.InterventionStatusEntry, error) {
	repo, err := s.repository()
	if err != nil {
		return "", nil, err
	}
	return repo.GetInterventionSnapshot(ctx, topicID, ids)
}

func (s *MessageService) SearchInTopic(ctx context.Context, topicID, keyword string, limit int) ([]store.TopicMessageSearchMatch, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.SearchInTopic(ctx, topicID, keyword, limit)
}

func (s *MessageService) SearchMessages(ctx context.Context, keywords string) ([]*store.MessageRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.SearchMessages(ctx, keywords)
}

func (s *MessageService) SearchByKeyword(ctx context.Context, params store.MessageKeywordSearchParams) (store.MessageKeywordSearchResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.MessageKeywordSearchResult{}, err
	}
	return repo.SearchByKeyword(ctx, params)
}
