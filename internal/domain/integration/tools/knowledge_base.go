package tools

import (
	"context"
	"fmt"
)

// KnowledgeFileCategory is the baseline file category filter enum.
var KnowledgeFileCategories = []string{"images", "documents", "audios", "videos", "websites"}

// KnowledgeBasePort is the domain port consumed by the knowledge-base tool.
// Implementations are bound to the composition root and must enforce
// visibility/permission rules for the supplied Scope (actor + workspace).
type KnowledgeBasePort interface {
	ListFiles(ctx context.Context, scope Scope, query KnowledgeListFilesQuery) (KnowledgeFileList, error)
	GetFileDetail(ctx context.Context, scope Scope, id string) (*KnowledgeFileDetail, error)
	ListKnowledgeBases(ctx context.Context, scope Scope) ([]KnowledgeBaseInfo, error)
	ViewKnowledgeBase(ctx context.Context, scope Scope, id string, limit, offset int) (*KnowledgeBaseView, error)
	SearchKnowledgeBase(ctx context.Context, scope Scope, query string, topK int) (KnowledgeSearchResult, error)
	ReadKnowledge(ctx context.Context, scope Scope, fileIDs []string, limit, offset int) ([]KnowledgeFileContent, error)
	CreateKnowledgeBase(ctx context.Context, scope Scope, name string, description *string) (string, error)
	DeleteKnowledgeBase(ctx context.Context, scope Scope, id string) error
	CreateDocument(ctx context.Context, scope Scope, input KnowledgeCreateDocumentInput) (string, error)
	UpdateDocument(ctx context.Context, scope Scope, input KnowledgeUpdateDocumentInput) error
	AddFiles(ctx context.Context, scope Scope, knowledgeBaseID string, fileIDs []string) error
	RemoveFiles(ctx context.Context, scope Scope, knowledgeBaseID string, fileIDs []string) error
}

// KnowledgeListFilesQuery describes listFiles filters and pagination.
type KnowledgeListFilesQuery struct {
	Category string
	Query    string
	Limit    int
	Offset   int
}

// KnowledgeFileList is the listFiles projection.
type KnowledgeFileList struct {
	Files   []KnowledgeFileItem `json:"files"`
	HasMore bool                `json:"hasMore"`
	Total   int                 `json:"total"`
}

// KnowledgeFileItem is one library file summary.
type KnowledgeFileItem struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	FileType   string `json:"fileType"`
	SourceType string `json:"sourceType"`
	Size       int64  `json:"size"`
	UpdatedAt  string `json:"updatedAt"`
}

// KnowledgeFileDetail is the getFileDetail projection.
type KnowledgeFileDetail struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	FileType   string `json:"fileType"`
	SourceType string `json:"sourceType"`
	Size       int64  `json:"size"`
	URL        string `json:"url,omitempty"`
	CreatedAt  string `json:"createdAt,omitempty"`
	UpdatedAt  string `json:"updatedAt,omitempty"`
}

// KnowledgeBaseInfo is the knowledge base summary.
type KnowledgeBaseInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Avatar      string `json:"avatar,omitempty"`
	UpdatedAt   string `json:"updatedAt,omitempty"`
}

// KnowledgeBaseView is the viewKnowledgeBase projection.
type KnowledgeBaseView struct {
	KnowledgeBase KnowledgeBaseInfo   `json:"knowledgeBase"`
	Files         []KnowledgeFileItem `json:"files"`
	Total         int                 `json:"total"`
	HasMore       bool                `json:"hasMore"`
}

// KnowledgeDocumentHit is one inline/search document result.
type KnowledgeDocumentHit struct {
	DocumentID      string  `json:"documentId"`
	FileID          string  `json:"fileId,omitempty"`
	KnowledgeBaseID string  `json:"knowledgeBaseId"`
	Relevance       float64 `json:"relevance"`
	Snippet         string  `json:"snippet"`
	Title           string  `json:"title"`
	UpdatedAt       string  `json:"updatedAt,omitempty"`
}

// KnowledgeSearchResult mirrors the baseline searchKnowledgeBase state.
type KnowledgeSearchResult struct {
	Chunks       []map[string]any       `json:"chunks"`
	Documents    []KnowledgeDocumentHit `json:"documents"`
	FileResults  []map[string]any       `json:"fileResults"`
	Errors       map[string]string      `json:"errors,omitempty"`
	Scope        string                 `json:"scope,omitempty"`
	TotalResults int                    `json:"totalResults"`
}

// KnowledgeFileContent is one bounded window returned by readKnowledge.
type KnowledgeFileContent struct {
	FileID         string `json:"fileId"`
	Filename       string `json:"filename"`
	Content        string `json:"content,omitempty"`
	Preview        string `json:"preview,omitempty"`
	StartLine      int    `json:"startLine,omitempty"`
	EndLine        int    `json:"endLine,omitempty"`
	TotalCharCount int    `json:"totalCharCount,omitempty"`
	TotalLineCount int    `json:"totalLineCount,omitempty"`
	Truncated      bool   `json:"truncated,omitempty"`
	Error          string `json:"error,omitempty"`
}

// KnowledgeCreateDocumentInput is the createDocument payload.
type KnowledgeCreateDocumentInput struct {
	KnowledgeBaseID string
	Title           string
	Content         string
	ParentID        *string
}

// KnowledgeUpdateDocumentInput is the updateDocument payload. Omitted fields
// are nil and left unchanged.
type KnowledgeUpdateDocumentInput struct {
	DocumentID string
	Title      *string
	Content    *string
	ParentID   *string
}

// KnowledgeBaseTool implements the in-process Tier 1 lobe-knowledge-base tool.
type KnowledgeBaseTool struct {
	port KnowledgeBasePort
}

// NewKnowledgeBaseTool builds the tool over port.
func NewKnowledgeBaseTool(port KnowledgeBasePort) (*KnowledgeBaseTool, error) {
	if port == nil {
		return nil, fmt.Errorf("knowledge-base tool requires a KnowledgeBasePort")
	}
	return &KnowledgeBaseTool{port: port}, nil
}

// Manifest returns the knowledge-base manifest aligned with
// packages/builtin-tool-knowledge-base.
func (*KnowledgeBaseTool) Manifest() Manifest {
	noApproval := InterventionPolicy{Mode: InterventionNever}
	readPerm := []string{PermissionKnowledgeBaseRead}
	writePerm := []string{PermissionKnowledgeBaseWrite}
	limit100 := map[string]any{
		"type":        "number",
		"minimum":     1,
		"maximum":     100,
		"description": "Number of items per page (default 50, max 100).",
	}
	offset0 := map[string]any{
		"type":        "number",
		"minimum":     0,
		"description": "Offset for pagination (default 0).",
	}
	return Manifest{
		Identifier:    KnowledgeBaseIdentifier,
		Name:          "Knowledge Base",
		Description:   "Find, browse, search and read the user's files and knowledge bases, and manage knowledge bases and documents.",
		Avatar:        "📚",
		SystemRole:    "Use the knowledge base tool to search, browse and manage the user's files, knowledge bases and documents.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:         "listFiles",
				Description:  "List files from the user's resource library, optionally filtered by category or search query.",
				Permissions:  readPerm,
				Intervention: noApproval,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"category": map[string]any{
							"type":        "string",
							"enum":        KnowledgeFileCategories,
							"description": "Filter by file category.",
						},
						"limit":  limit100,
						"offset": offset0,
						"q": map[string]any{
							"type":        "string",
							"description": "Search query to filter files by name.",
						},
					},
				},
			},
			{
				Name:         "getFileDetail",
				Description:  "Get detailed metadata of a specific file by ID.",
				Permissions:  readPerm,
				Intervention: noApproval,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"id": map[string]any{"type": "string", "description": "The file ID to get details for."},
					},
					"required": []string{"id"},
				},
			},
			{
				Name:         "listKnowledgeBases",
				Description:  "List all knowledge bases available to the current user.",
				Permissions:  readPerm,
				Intervention: noApproval,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties":           map[string]any{},
				},
			},
			{
				Name:         "viewKnowledgeBase",
				Description:  "View a knowledge base and list its files and documents with pagination.",
				Permissions:  readPerm,
				Intervention: noApproval,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"id":     map[string]any{"type": "string", "description": "The knowledge base ID to view."},
						"limit":  limit100,
						"offset": offset0,
					},
					"required": []string{"id"},
				},
			},
			{
				Name:         "searchKnowledgeBase",
				Description:  "Search the knowledge base via semantic vector search (files) and full-text search (documents).",
				Permissions:  readPerm,
				Intervention: noApproval,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"query": map[string]any{"type": "string", "description": "The search query."},
						"topK": map[string]any{
							"type":        "number",
							"minimum":     5,
							"maximum":     100,
							"description": "Number of top relevant chunks to return (default 15).",
						},
					},
					"required": []string{"query"},
				},
			},
			{
				Name:         "readKnowledge",
				Description:  "Read the content of specific resources from the knowledge base, one bounded window per file.",
				Permissions:  readPerm,
				Intervention: noApproval,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"fileIds": map[string]any{
							"type":        "array",
							"minItems":    1,
							"items":       map[string]any{"type": "string"},
							"description": "Array of resource IDs to read (file_* or docs_*).",
						},
						"limit": map[string]any{
							"type":        "number",
							"minimum":     1,
							"maximum":     2000,
							"description": "Maximum number of lines to return per file (default 400, max 2000).",
						},
						"offset": map[string]any{
							"type":        "number",
							"minimum":     1,
							"description": "1-based line number to start reading from (default 1).",
						},
					},
					"required": []string{"fileIds"},
				},
			},
			{
				Name:         "createKnowledgeBase",
				Description:  "Create a new knowledge base and return its ID.",
				Permissions:  writePerm,
				Intervention: noApproval,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"name":        map[string]any{"type": "string", "description": "Name of the knowledge base to create."},
						"description": map[string]any{"type": "string", "description": "Optional description of the knowledge base."},
					},
					"required": []string{"name"},
				},
			},
			{
				Name:         "deleteKnowledgeBase",
				Description:  "Delete a knowledge base by ID and remove its file associations.",
				Permissions:  writePerm,
				Intervention: noApproval,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"id": map[string]any{"type": "string", "description": "The knowledge base ID to delete."},
					},
					"required": []string{"id"},
				},
			},
			{
				Name:         "createDocument",
				Description:  "Create a new text/markdown document directly inside a knowledge base.",
				Permissions:  writePerm,
				Intervention: noApproval,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"knowledgeBaseId": map[string]any{"type": "string", "description": "The knowledge base ID to create the document in."},
						"title":           map[string]any{"type": "string", "description": "Title of the document."},
						"content":         map[string]any{"type": "string", "description": "The text or markdown content of the document."},
						"parentId":        map[string]any{"type": "string", "description": "Optional parent folder ID."},
					},
					"required": []string{"knowledgeBaseId", "title", "content"},
				},
			},
			{
				Name:         "updateDocument",
				Description:  "Edit an existing text/markdown document in place: replace its content, rename it, or move it.",
				Permissions:  writePerm,
				Intervention: noApproval,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"documentId": map[string]any{"type": "string", "description": "The ID of the document to edit (docs_*)."},
						"title":      map[string]any{"type": "string", "description": "New title of the document."},
						"content":    map[string]any{"type": "string", "description": "New full text or markdown content."},
						"parentId":   map[string]any{"type": "string", "description": "Optional folder ID to move the document under."},
					},
					"required": []string{"documentId"},
				},
			},
			{
				Name:         "addFiles",
				Description:  "Add existing files to a knowledge base by their file IDs.",
				Permissions:  writePerm,
				Intervention: noApproval,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"knowledgeBaseId": map[string]any{"type": "string", "description": "The knowledge base ID."},
						"fileIds": map[string]any{
							"type":        "array",
							"minItems":    1,
							"items":       map[string]any{"type": "string"},
							"description": "Array of file IDs to add.",
						},
					},
					"required": []string{"knowledgeBaseId", "fileIds"},
				},
			},
			{
				Name:         "removeFiles",
				Description:  "Remove files from a knowledge base by their file IDs without deleting the files.",
				Permissions:  writePerm,
				Intervention: noApproval,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"knowledgeBaseId": map[string]any{"type": "string", "description": "The knowledge base ID."},
						"fileIds": map[string]any{
							"type":        "array",
							"minItems":    1,
							"items":       map[string]any{"type": "string"},
							"description": "Array of file IDs to remove.",
						},
					},
					"required": []string{"knowledgeBaseId", "fileIds"},
				},
			},
		},
	}
}

// Execute dispatches one knowledge-base action.
func (t *KnowledgeBaseTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "knowledge-base service is not configured")
	}
	switch inv.Action {
	case "listFiles":
		return t.listFiles(ctx, inv)
	case "getFileDetail":
		return t.getFileDetail(ctx, inv)
	case "listKnowledgeBases":
		return t.listKnowledgeBases(ctx, inv)
	case "viewKnowledgeBase":
		return t.viewKnowledgeBase(ctx, inv)
	case "searchKnowledgeBase":
		return t.searchKnowledgeBase(ctx, inv)
	case "readKnowledge":
		return t.readKnowledge(ctx, inv)
	case "createKnowledgeBase":
		return t.createKnowledgeBase(ctx, inv)
	case "deleteKnowledgeBase":
		return t.deleteKnowledgeBase(ctx, inv)
	case "createDocument":
		return t.createDocument(ctx, inv)
	case "updateDocument":
		return t.updateDocument(ctx, inv)
	case "addFiles":
		return t.addFiles(ctx, inv)
	case "removeFiles":
		return t.removeFiles(ctx, inv)
	default:
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown knowledge-base action %q", inv.Action))
	}
}

func (t *KnowledgeBaseTool) listFiles(ctx context.Context, inv Invocation) (ToolOutput, error) {
	limit := intArg(inv.Arguments, "limit", 50)
	offset := intArg(inv.Arguments, "offset", 0)
	query := KnowledgeListFilesQuery{
		Category: stringArg(inv.Arguments, "category"),
		Query:    stringArg(inv.Arguments, "q"),
		Limit:    limit,
		Offset:   offset,
	}
	result, err := t.port.ListFiles(ctx, inv.Scope, query)
	if err != nil {
		return ToolOutput{}, err
	}
	if result.Files == nil {
		result.Files = []KnowledgeFileItem{}
	}
	return ToolOutput{Content: fmt.Sprintf("%d files", len(result.Files)), Output: result}, nil
}

func (t *KnowledgeBaseTool) getFileDetail(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := requiredStringArg(inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, actionError("getFileDetail", "id", "is required")
	}
	detail, err := t.port.GetFileDetail(ctx, inv.Scope, id)
	if err != nil {
		return ToolOutput{}, err
	}
	if detail == nil {
		return ToolOutput{}, NewError(ErrorCodeNotFound, "file not found")
	}
	return ToolOutput{Content: detail.Name, Output: detail}, nil
}

func (t *KnowledgeBaseTool) listKnowledgeBases(ctx context.Context, inv Invocation) (ToolOutput, error) {
	items, err := t.port.ListKnowledgeBases(ctx, inv.Scope)
	if err != nil {
		return ToolOutput{}, err
	}
	if items == nil {
		items = []KnowledgeBaseInfo{}
	}
	output := map[string]any{
		"knowledgeBases": items,
		"total":          len(items),
	}
	return ToolOutput{Content: fmt.Sprintf("%d knowledge bases", len(items)), Output: output}, nil
}

func (t *KnowledgeBaseTool) viewKnowledgeBase(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := requiredStringArg(inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, actionError("viewKnowledgeBase", "id", "is required")
	}
	limit := intArg(inv.Arguments, "limit", 50)
	offset := intArg(inv.Arguments, "offset", 0)
	view, err := t.port.ViewKnowledgeBase(ctx, inv.Scope, id, limit, offset)
	if err != nil {
		return ToolOutput{}, err
	}
	if view == nil {
		return ToolOutput{}, NewError(ErrorCodeNotFound, "knowledge base not found")
	}
	if view.Files == nil {
		view.Files = []KnowledgeFileItem{}
	}
	return ToolOutput{Content: view.KnowledgeBase.Name, Output: view}, nil
}

func (t *KnowledgeBaseTool) searchKnowledgeBase(ctx context.Context, inv Invocation) (ToolOutput, error) {
	query, err := requiredStringArg(inv.Arguments, "query")
	if err != nil {
		return ToolOutput{}, actionError("searchKnowledgeBase", "query", "is required")
	}
	topK := intArg(inv.Arguments, "topK", 15)
	result, err := t.port.SearchKnowledgeBase(ctx, inv.Scope, query, topK)
	if err != nil {
		return ToolOutput{}, err
	}
	if result.Chunks == nil {
		result.Chunks = []map[string]any{}
	}
	if result.Documents == nil {
		result.Documents = []KnowledgeDocumentHit{}
	}
	if result.FileResults == nil {
		result.FileResults = []map[string]any{}
	}
	return ToolOutput{Content: fmt.Sprintf("%d results", result.TotalResults), Output: result}, nil
}

func (t *KnowledgeBaseTool) readKnowledge(ctx context.Context, inv Invocation) (ToolOutput, error) {
	fileIDs := stringSliceArg(inv.Arguments, "fileIds")
	if len(fileIDs) == 0 {
		return ToolOutput{}, actionError("readKnowledge", "fileIds", "requires at least one id")
	}
	for index, id := range fileIDs {
		if id == "" {
			return ToolOutput{}, actionError("readKnowledge", fmt.Sprintf("fileIds[%d]", index), "must not be blank")
		}
	}
	limit := intArg(inv.Arguments, "limit", 400)
	offset := intArg(inv.Arguments, "offset", 1)
	files, err := t.port.ReadKnowledge(ctx, inv.Scope, fileIDs, limit, offset)
	if err != nil {
		return ToolOutput{}, err
	}
	if files == nil {
		files = []KnowledgeFileContent{}
	}
	output := map[string]any{"files": files}
	return ToolOutput{Content: fmt.Sprintf("read %d files", len(files)), Output: output}, nil
}

func (t *KnowledgeBaseTool) createKnowledgeBase(ctx context.Context, inv Invocation) (ToolOutput, error) {
	name, err := requiredStringArg(inv.Arguments, "name")
	if err != nil {
		return ToolOutput{}, actionError("createKnowledgeBase", "name", "is required")
	}
	description := optionalStringArg(inv.Arguments, "description")
	id, err := t.port.CreateKnowledgeBase(ctx, inv.Scope, name, description)
	if err != nil {
		return ToolOutput{}, err
	}
	return ToolOutput{Content: id, Output: map[string]any{"id": id}}, nil
}

func (t *KnowledgeBaseTool) deleteKnowledgeBase(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := requiredStringArg(inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, actionError("deleteKnowledgeBase", "id", "is required")
	}
	if err := t.port.DeleteKnowledgeBase(ctx, inv.Scope, id); err != nil {
		return ToolOutput{}, err
	}
	return ToolOutput{
		Content: "Knowledge base deleted",
		Output:  map[string]any{"deleted": true, "id": id},
	}, nil
}

func (t *KnowledgeBaseTool) createDocument(ctx context.Context, inv Invocation) (ToolOutput, error) {
	knowledgeBaseID, err := requiredStringArg(inv.Arguments, "knowledgeBaseId")
	if err != nil {
		return ToolOutput{}, actionError("createDocument", "knowledgeBaseId", "is required")
	}
	title, err := requiredStringArg(inv.Arguments, "title")
	if err != nil {
		return ToolOutput{}, actionError("createDocument", "title", "is required")
	}
	if _, ok := inv.Arguments["content"].(string); !ok {
		return ToolOutput{}, actionError("createDocument", "content", "is required")
	}
	input := KnowledgeCreateDocumentInput{
		KnowledgeBaseID: knowledgeBaseID,
		Title:           title,
		Content:         stringArg(inv.Arguments, "content"),
		ParentID:        optionalStringArg(inv.Arguments, "parentId"),
	}
	id, err := t.port.CreateDocument(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	return ToolOutput{Content: id, Output: map[string]any{"id": id}}, nil
}

func (t *KnowledgeBaseTool) updateDocument(ctx context.Context, inv Invocation) (ToolOutput, error) {
	documentID, err := requiredStringArg(inv.Arguments, "documentId")
	if err != nil {
		return ToolOutput{}, actionError("updateDocument", "documentId", "is required")
	}
	title := optionalStringArg(inv.Arguments, "title")
	content := optionalStringArg(inv.Arguments, "content")
	parentID := optionalStringArg(inv.Arguments, "parentId")
	if title == nil && content == nil && parentID == nil {
		return ToolOutput{}, actionError("updateDocument", "", "requires at least one of title, content or parentId")
	}
	if title != nil && *title == "" {
		return ToolOutput{}, actionError("updateDocument", "title", "must not be blank")
	}
	if parentID != nil && *parentID == "" {
		return ToolOutput{}, actionError("updateDocument", "parentId", "must not be blank")
	}
	input := KnowledgeUpdateDocumentInput{
		DocumentID: documentID,
		Title:      title,
		Content:    content,
		ParentID:   parentID,
	}
	if err := t.port.UpdateDocument(ctx, inv.Scope, input); err != nil {
		return ToolOutput{}, err
	}
	return ToolOutput{
		Content: "Document updated",
		Output:  map[string]any{"documentId": documentID, "updated": true},
	}, nil
}

func (t *KnowledgeBaseTool) addFiles(ctx context.Context, inv Invocation) (ToolOutput, error) {
	knowledgeBaseID, fileIDs, err := knowledgeBaseFileArgs("addFiles", inv.Arguments)
	if err != nil {
		return ToolOutput{}, err
	}
	if err := t.port.AddFiles(ctx, inv.Scope, knowledgeBaseID, fileIDs); err != nil {
		return ToolOutput{}, err
	}
	return ToolOutput{
		Content: fmt.Sprintf("Added %d files", len(fileIDs)),
		Output:  map[string]any{"added": len(fileIDs), "knowledgeBaseId": knowledgeBaseID},
	}, nil
}

func (t *KnowledgeBaseTool) removeFiles(ctx context.Context, inv Invocation) (ToolOutput, error) {
	knowledgeBaseID, fileIDs, err := knowledgeBaseFileArgs("removeFiles", inv.Arguments)
	if err != nil {
		return ToolOutput{}, err
	}
	if err := t.port.RemoveFiles(ctx, inv.Scope, knowledgeBaseID, fileIDs); err != nil {
		return ToolOutput{}, err
	}
	return ToolOutput{
		Content: fmt.Sprintf("Removed %d files", len(fileIDs)),
		Output:  map[string]any{"removed": len(fileIDs), "knowledgeBaseId": knowledgeBaseID},
	}, nil
}

func knowledgeBaseFileArgs(action string, args map[string]any) (string, []string, error) {
	knowledgeBaseID, err := requiredStringArg(args, "knowledgeBaseId")
	if err != nil {
		return "", nil, actionError(action, "knowledgeBaseId", "is required")
	}
	fileIDs := stringSliceArg(args, "fileIds")
	if len(fileIDs) == 0 {
		return "", nil, actionError(action, "fileIds", "requires at least one id")
	}
	for index, id := range fileIDs {
		if id == "" {
			return "", nil, actionError(action, fmt.Sprintf("fileIds[%d]", index), "must not be blank")
		}
	}
	return knowledgeBaseID, fileIDs, nil
}
