package api

import (
	"fmt"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
)

func mcpOptionalString(value string) *string {
	if value == "" {
		return nil
	}
	copied := value
	return &copied
}

func toProtoConnectorToolCallResult(
	result *app.ConnectorToolCallResult,
) (*integrationv1.ConnectorToolCallResult, error) {
	if result == nil {
		return nil, fmt.Errorf("nil connector tool call result")
	}
	structured, err := toProtoValue(result.StructuredContent)
	if err != nil {
		return nil, err
	}
	items := make([]*integrationv1.ConnectorToolCallContent, 0, len(result.Content))
	for _, block := range result.Content {
		item := &integrationv1.ConnectorToolCallContent{
			Type:        block.Type,
			Text:        mcpOptionalString(block.Text),
			Data:        mcpOptionalString(block.Data),
			MimeType:    mcpOptionalString(block.MimeType),
			Uri:         mcpOptionalString(block.URI),
			Name:        mcpOptionalString(block.Name),
			Title:       mcpOptionalString(block.Title),
			Description: mcpOptionalString(block.Description),
			Size:        block.Size,
		}
		if block.Resource != nil {
			item.Resource = &integrationv1.ConnectorToolResourceContent{
				Uri:      block.Resource.URI,
				MimeType: mcpOptionalString(block.Resource.MimeType),
				Text:     block.Resource.Text,
				Blob:     block.Resource.Blob,
			}
		}
		items = append(items, item)
	}
	return &integrationv1.ConnectorToolCallResult{
		Content:           items,
		StructuredContent: structured,
		IsError:           result.IsError,
	}, nil
}
