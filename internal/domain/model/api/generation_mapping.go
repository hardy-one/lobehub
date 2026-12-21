package api

import (
	"fmt"

	"google.golang.org/protobuf/types/known/timestamppb"

	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/store"
)

func mapGenerationCreator(creator *store.GenerationCreator) *modelv1.GenerationTopicCreator {
	if creator == nil {
		return nil
	}
	return &modelv1.GenerationTopicCreator{
		Id:       creator.ID,
		Avatar:   copyString(creator.Avatar),
		FullName: copyString(creator.FullName),
		Username: copyString(creator.Username),
	}
}

func mapGenerationTopic(view app.GenerationTopicView) (*modelv1.GenerationTopic, error) {
	return &modelv1.GenerationTopic{
		Id:          view.ID,
		UserId:      view.UserID,
		Title:       copyString(view.Title),
		CoverUrl:    copyString(view.CoverURL),
		Type:        view.Type,
		Visibility:  optionalStringValue(view.Visibility),
		WorkspaceId: copyString(view.WorkspaceID),
		Creator:     mapGenerationCreator(view.Creator),
		CreatedAt:   timestamppb.New(view.CreatedAt),
		UpdatedAt:   timestamppb.New(view.UpdatedAt),
	}, nil
}

func mapGeneration(view app.GenerationView) (*modelv1.Generation, error) {
	asset, err := mapJSONStruct(view.Asset)
	if err != nil {
		return nil, err
	}
	taskError, err := mapJSONStruct(view.Task.Error)
	if err != nil {
		return nil, err
	}
	message := &modelv1.Generation{
		Id:          view.ID,
		AsyncTaskId: copyString(view.AsyncTaskID),
		FileId:      copyString(view.FileID),
		Seed:        copyInt32(view.Seed),
		Asset:       asset,
		Task: &modelv1.GenerationTask{
			Id:     view.Task.ID,
			Status: view.Task.Status,
			Error:  taskError,
		},
		CreatedAt: timestamppb.New(view.CreatedAt),
	}
	if view.PreviousGenerationID != "" {
		previous := view.PreviousGenerationID
		message.PreviousGenerationId = &previous
	}
	return message, nil
}

func mapGenerationBatch(view app.GenerationBatchView) (*modelv1.GenerationBatch, error) {
	config, err := mapJSONStruct(view.Config)
	if err != nil {
		return nil, err
	}
	generations := make([]*modelv1.Generation, 0, len(view.Generations))
	for _, generation := range view.Generations {
		mapped, mapErr := mapGeneration(generation)
		if mapErr != nil {
			return nil, mapErr
		}
		generations = append(generations, mapped)
	}
	message := &modelv1.GenerationBatch{
		Id:                view.ID,
		GenerationTopicId: optionalStringValue(view.GenerationTopicID),
		Provider:          view.Provider,
		Model:             view.Model,
		Prompt:            view.Prompt,
		Width:             copyInt32(view.Width),
		Height:            copyInt32(view.Height),
		Config:            config,
		Creator:           mapGenerationCreator(view.Creator),
		Generations:       generations,
		CreatedAt:         timestamppb.New(view.CreatedAt),
	}
	if view.RequestedModelID != "" {
		requested := view.RequestedModelID
		message.RequestedModelId = &requested
	}
	return message, nil
}

func mapGenerationStatus(view *app.GenerationStatusView) (*modelv1.GetGenerationStatusResponse, error) {
	if view == nil {
		return nil, fmt.Errorf("nil generation status")
	}
	statusError, err := mapJSONStruct(view.Error)
	if err != nil {
		return nil, err
	}
	message := &modelv1.GetGenerationStatusResponse{
		Status: view.Status,
		Error:  statusError,
	}
	if view.Generation != nil {
		generation, mapErr := mapGeneration(*view.Generation)
		if mapErr != nil {
			return nil, mapErr
		}
		message.Generation = generation
	}
	if view.RequestedModelID != "" {
		requested := view.RequestedModelID
		message.RequestedModelId = &requested
	}
	return message, nil
}

func mapAsyncTask(record *store.AsyncTaskRecord) (*modelv1.AsyncTask, error) {
	if record == nil {
		return nil, fmt.Errorf("nil async task")
	}
	taskError, err := mapJSONStruct(record.Error)
	if err != nil {
		return nil, err
	}
	metadata, err := mapJSONStruct(record.Metadata)
	if err != nil {
		return nil, err
	}
	return &modelv1.AsyncTask{
		Id:          record.ID,
		Type:        copyString(record.Type),
		Status:      copyString(record.Status),
		Error:       taskError,
		Duration:    copyInt32(record.Duration),
		ParentId:    copyString(record.ParentID),
		Metadata:    metadata,
		InferenceId: copyString(record.InferenceID),
		WorkspaceId: copyString(record.WorkspaceID),
		CreatedAt:   timestamppb.New(record.CreatedAt),
		UpdatedAt:   timestamppb.New(record.UpdatedAt),
		AccessedAt:  timestamppb.New(record.AccessedAt),
	}, nil
}

func optionalStringValue(value string) *string {
	if value == "" {
		return nil
	}
	copied := value
	return &copied
}
