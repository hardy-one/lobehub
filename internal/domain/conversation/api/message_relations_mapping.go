package api

import (
	"context"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func messageRelationsToProto(relations *store.MessageRelations) (*conversationv1.MessageRelations, error) {
	if relations == nil {
		return nil, nil
	}
	plugin, err := messagePluginToProto(relations.Plugin)
	if err != nil {
		return nil, err
	}
	files, err := messageFilesToProto(relations.Files)
	if err != nil {
		return nil, err
	}
	group, err := messageGroupToProto(relations.MessageGroup)
	if err != nil {
		return nil, err
	}
	result := &conversationv1.MessageRelations{
		Plugin:       plugin,
		Files:        files,
		MessageGroup: group,
		Translate:    messageTranslateToProto(relations.Translate),
		Tts:          messageTTSToProto(relations.TTS),
	}
	for index := range relations.RagQueries {
		query := relations.RagQueries[index]
		result.RagQueries = append(result.RagQueries, &conversationv1.MessageRagQuery{
			Id:           query.ID,
			MessageId:    query.MessageID,
			RewriteQuery: copyString(query.RewriteQuery),
			UserQuery:    copyString(query.UserQuery),
			EmbeddingsId: copyString(query.EmbeddingsID),
			UserId:       query.UserID,
			ClientId:     copyString(query.ClientID),
			WorkspaceId:  copyString(query.WorkspaceID),
		})
	}
	for index := range relations.RagChunks {
		chunk := relations.RagChunks[index]
		result.RagChunks = append(result.RagChunks, &conversationv1.MessageRagChunk{
			Id:         chunk.ID,
			MessageId:  chunk.MessageID,
			ChunkId:    chunk.ChunkID,
			QueryId:    chunk.QueryID,
			Similarity: chunk.Similarity,
			FileId:     copyString(chunk.FileID),
			Filename:   copyString(chunk.Filename),
			FileType:   copyString(chunk.FileType),
			FileUrl:    copyString(chunk.FileURL),
			Text:       copyString(chunk.Text),
		})
	}
	if relations.TaskDetail != nil {
		metadata, err := toProtoStruct(relations.TaskDetail.Metadata)
		if err != nil {
			return nil, err
		}
		result.TaskDetail = &conversationv1.MessageTaskDetail{
			ThreadId: relations.TaskDetail.ThreadID,
			Status:   copyString(relations.TaskDetail.Status),
			Title:    copyString(relations.TaskDetail.Title),
			Metadata: metadata,
		}
	}
	return result, nil
}

func messageRecordWithRelationsToProto(
	rec *store.MessageRecord,
	relations *store.MessageRelations,
) (*conversationv1.Message, error) {
	mapped, err := messageRecordToProto(rec)
	if err != nil {
		return nil, err
	}
	relationProto, err := messageRelationsToProto(relations)
	if err != nil {
		return nil, err
	}
	mapped.Relations = relationProto
	return mapped, nil
}

// messageRecordsWithRelationsToProto maps records and attaches relation
// projections loaded in one batched store call.
func messageRecordsWithRelationsToProto(
	ctx context.Context,
	svc *app.MessageService,
	records []*store.MessageRecord,
) ([]*conversationv1.Message, error) {
	ids := make([]string, 0, len(records))
	for _, rec := range records {
		if rec != nil {
			ids = append(ids, rec.ID)
		}
	}
	relations, err := svc.Relations(ctx, ids)
	if err != nil {
		return nil, err
	}
	messages := make([]*conversationv1.Message, len(records))
	for index, rec := range records {
		if rec == nil {
			continue
		}
		mapped, mapErr := messageRecordWithRelationsToProto(rec, relations[rec.ID])
		if mapErr != nil {
			return nil, mapErr
		}
		messages[index] = mapped
	}
	return messages, nil
}
