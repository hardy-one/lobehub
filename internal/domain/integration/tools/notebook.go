package tools

import (
	"context"
	"fmt"
	"strings"
)

// NotebookPort is the domain port consumed by the deprecated legacy
// lobe-notebook tool. Implementations own topic association, document
// persistence and visibility checks for the supplied Scope.
type NotebookPort interface {
	CreateDocument(ctx context.Context, scope Scope, input NotebookCreateInput) (NotebookDocument, error)
	UpdateDocument(ctx context.Context, scope Scope, input NotebookUpdateInput) (NotebookDocument, error)
	GetDocument(ctx context.Context, scope Scope, id string) (NotebookDocument, error)
	DeleteDocument(ctx context.Context, scope Scope, id string) error
}

// NotebookDocument is the notebook document projection.
type NotebookDocument struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Content     string `json:"content"`
	Type        string `json:"type"`
	SourceType  string `json:"sourceType"`
	WordCount   int    `json:"wordCount"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

// NotebookCreateInput is the createDocument payload.
type NotebookCreateInput struct {
	Title       string
	Description string
	Content     string
	Type        string
	WordCount   int
	LineCount   int
	TopicID     string
	TaskID      string
}

// NotebookUpdateInput is the updateDocument payload. Nil fields stay unchanged.
type NotebookUpdateInput struct {
	ID      string
	Title   *string
	Content *string
}

// NotebookTool implements the legacy in-process Tier 1 lobe-notebook tool.
type NotebookTool struct {
	port NotebookPort
}

// NewNotebookTool builds the tool over port.
func NewNotebookTool(port NotebookPort) (*NotebookTool, error) {
	if port == nil {
		return nil, fmt.Errorf("notebook tool requires a NotebookPort")
	}
	return &NotebookTool{port: port}, nil
}

// Manifest returns the notebook manifest aligned with packages/builtin-tool-notebook.
func (*NotebookTool) Manifest() Manifest {
	never := InterventionPolicy{Mode: InterventionNever}
	readPerm := []string{PermissionNotebookRead}
	writePerm := []string{PermissionNotebookWrite}
	return Manifest{
		Identifier:    NotebookIdentifier,
		Name:          "Notebook",
		Description:   "Save and organize notes, reports, and drafts within the current topic.",
		Avatar:        "📓",
		SystemRole:    "Use the notebook tool to save reports, notes, articles, or any content that should persist in the topic.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:         "createDocument",
				Description:  "Create a new document in the notebook. Use this to save reports, notes, articles, or any content that should persist in the topic.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"content": map[string]any{
							"type":        "string",
							"description": "The document content in Markdown format",
						},
						"description": map[string]any{
							"type":        "string",
							"description": "A brief summary of the document (1-2 sentences)",
						},
						"title": map[string]any{
							"type":        "string",
							"description": "A descriptive title for the document",
						},
						"type": map[string]any{
							"type":        "string",
							"enum":        []string{"markdown", "note", "report", "article"},
							"default":     "markdown",
							"description": "The type of document",
						},
					},
					"required": []string{"title", "description", "content"},
				},
			},
			{
				Name:         "updateDocument",
				Description:  "Update an existing document. Can modify title, content, or append new content to existing document.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"append": map[string]any{
							"type":        "boolean",
							"default":     false,
							"description": "If true, append content to existing document instead of replacing",
						},
						"content": map[string]any{
							"type":        "string",
							"description": "New content for the document",
						},
						"id": map[string]any{
							"type":        "string",
							"description": "The document ID to update",
						},
						"title": map[string]any{
							"type":        "string",
							"description": "New title for the document",
						},
					},
					"required": []string{"id"},
				},
			},
			{
				Name:         "getDocument",
				Description:  "Retrieve the full content of a specific document from the notebook.",
				Permissions:  readPerm,
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id": map[string]any{
							"type":        "string",
							"description": "The document ID to retrieve",
						},
					},
					"required": []string{"id"},
				},
			},
			{
				Name:         "deleteDocument",
				Description:  "Delete a document from the notebook. This action cannot be undone.",
				Permissions:  readPerm,
				Intervention: never,
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id": map[string]any{
							"type":        "string",
							"description": "The document ID to delete",
						},
					},
					"required": []string{"id"},
				},
			},
		},
	}
}

// Execute dispatches one notebook action.
func (t *NotebookTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "notebook service is not configured")
	}
	switch inv.Action {
	case "createDocument":
		return t.createDocument(ctx, inv)
	case "updateDocument":
		return t.updateDocument(ctx, inv)
	case "getDocument":
		return t.getDocument(ctx, inv)
	case "deleteDocument":
		return t.deleteDocument(ctx, inv)
	default:
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown notebook action %q", inv.Action))
	}
}

func (t *NotebookTool) createDocument(ctx context.Context, inv Invocation) (ToolOutput, error) {
	args := inv.Arguments
	title := stringArg(args, "title")
	description := stringArg(args, "description")
	content := stringArg(args, "content")
	if strings.TrimSpace(content) == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "content is required")
	}
	if strings.TrimSpace(inv.Scope.TopicID) == "" {
		return ToolOutput{}, NewError(ErrorCodeFailedPrecondition, "a topic context is required to create a notebook document")
	}
	docType := stringArg(args, "type")
	if docType == "" {
		docType = "markdown"
	}
	input := NotebookCreateInput{
		Title:       title,
		Description: description,
		Content:     content,
		Type:        docType,
		WordCount:   len(strings.Fields(content)),
		LineCount:   strings.Count(content, "\n") + 1,
		TopicID:     inv.Scope.TopicID,
		TaskID:      inv.Scope.TaskID,
	}
	doc, err := t.port.CreateDocument(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	document := notebookDocumentMap(doc)
	contentText := fmt.Sprintf("📄 Created document: %q\n\nYou can view and edit this document in the Portal sidebar.", title)
	return ToolOutput{
		Content: contentText,
		Output:  map[string]any{"document": document},
	}, nil
}

func (t *NotebookTool) updateDocument(ctx context.Context, inv Invocation) (ToolOutput, error) {
	args := inv.Arguments
	id := stringArg(args, "id")
	if strings.TrimSpace(id) == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "id is required")
	}
	existing, err := t.port.GetDocument(ctx, inv.Scope, id)
	if err != nil {
		return ToolOutput{}, err
	}
	update := NotebookUpdateInput{ID: id}
	if title, ok := args["title"].(string); ok {
		update.Title = &title
	}
	appendMode := boolArg(args, "append")
	if content, ok := args["content"].(string); ok {
		if appendMode && existing.Content != "" {
			combined := existing.Content + "\n\n" + content
			update.Content = &combined
		} else {
			update.Content = &content
		}
	}
	doc, err := t.port.UpdateDocument(ctx, inv.Scope, update)
	if err != nil {
		return ToolOutput{}, err
	}
	document := notebookDocumentMap(doc)
	actionDesc := "Updated"
	if appendMode {
		actionDesc = "Appended to"
	}
	contentText := fmt.Sprintf("📝 %s document: %q", actionDesc, doc.Title)
	return ToolOutput{
		Content: contentText,
		Output:  map[string]any{"document": document},
	}, nil
}

func (t *NotebookTool) getDocument(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id := stringArg(inv.Arguments, "id")
	if strings.TrimSpace(id) == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "id is required")
	}
	doc, err := t.port.GetDocument(ctx, inv.Scope, id)
	if err != nil {
		return ToolOutput{}, err
	}
	document := notebookDocumentMap(doc)
	contentText := fmt.Sprintf("📄 Document: %q\n\n%s", doc.Title, doc.Content)
	return ToolOutput{
		Content: contentText,
		Output:  map[string]any{"document": document},
	}, nil
}

func (t *NotebookTool) deleteDocument(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id := stringArg(inv.Arguments, "id")
	if strings.TrimSpace(id) == "" {
		return ToolOutput{}, NewError(ErrorCodeInvalidArguments, "id is required")
	}
	doc, err := t.port.GetDocument(ctx, inv.Scope, id)
	if err != nil {
		return ToolOutput{}, err
	}
	if err := t.port.DeleteDocument(ctx, inv.Scope, id); err != nil {
		return ToolOutput{}, err
	}
	contentText := fmt.Sprintf("🗑️ Deleted document: %q", doc.Title)
	return ToolOutput{
		Content: contentText,
		Output:  map[string]any{"deletedId": id},
	}, nil
}

func notebookDocumentMap(doc NotebookDocument) map[string]any {
	title := doc.Title
	if title == "" {
		title = "Untitled"
	}
	docType := doc.Type
	if docType == "" {
		docType = "markdown"
	}
	sourceType := doc.SourceType
	if sourceType == "" {
		sourceType = "ai"
	}
	wordCount := doc.WordCount
	if wordCount == 0 && strings.TrimSpace(doc.Content) != "" {
		wordCount = len(strings.Fields(doc.Content))
	}
	return map[string]any{
		"id":          doc.ID,
		"title":       title,
		"description": doc.Description,
		"content":     doc.Content,
		"type":        docType,
		"sourceType":  sourceType,
		"wordCount":   wordCount,
		"createdAt":   doc.CreatedAt,
		"updatedAt":   doc.UpdatedAt,
	}
}
