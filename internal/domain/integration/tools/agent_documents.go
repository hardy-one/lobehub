package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	agentDocumentDefaultListLimit = 50
	agentDocumentMaxListLimit     = 200
	agentDocumentMaxMoveIDs       = 200
	agentDocumentMaxReadChars     = 200_000
)

// AgentDocumentsPort is the domain port consumed by the agent-documents tool.
type AgentDocumentsPort interface {
	CreateDocument(ctx context.Context, scope Scope, input AgentDocumentCreateInput) (AgentDocumentRecord, error)
	ListDocuments(ctx context.Context, scope Scope, input AgentDocumentListInput) ([]AgentDocumentRecord, error)
	ReadDocument(ctx context.Context, scope Scope, id string) (AgentDocumentRecord, error)
	ReplaceDocumentContent(ctx context.Context, scope Scope, id, content string) (AgentDocumentRecord, error)
	ModifyNodes(ctx context.Context, scope Scope, id string, operations []map[string]any) (map[string]any, error)
	RemoveDocument(ctx context.Context, scope Scope, id string, withChildren bool) (bool, error)
	RenameDocument(ctx context.Context, scope Scope, id, newTitle string) (AgentDocumentRecord, error)
	CopyDocument(ctx context.Context, scope Scope, id, newTitle string) (AgentDocumentRecord, error)
	CreateFolder(ctx context.Context, scope Scope, parentID, title string) (AgentDocumentFolderResult, error)
	MoveDocuments(ctx context.Context, scope Scope, ids []string, parentID *string) ([]AgentDocumentMoveResultItem, error)
	UpdateLoadRule(ctx context.Context, scope Scope, id string, rule map[string]any) (AgentDocumentRecord, error)
}

// AgentDocumentCreateInput is the normalized createDocument payload.
type AgentDocumentCreateInput struct {
	Content     string
	HintIsSkill bool
	ParentID    string
	Scope       string
	Title       string
}

// AgentDocumentListInput is the normalized listDocuments payload.
type AgentDocumentListInput struct {
	Limit         int
	Offset        int
	ParentID      string
	Scope         string
	SourceType    string
	TitleContains string
}

// AgentDocumentRecord is the document/folder projection returned by the port.
type AgentDocumentRecord struct {
	ID              string  `json:"id"`
	AgentDocumentID string  `json:"agentDocumentId,omitempty"`
	DocumentID      string  `json:"documentId,omitempty"`
	AgentID         string  `json:"agentId,omitempty"`
	Title           string  `json:"title,omitempty"`
	Filename        string  `json:"filename,omitempty"`
	ParentID        *string `json:"parentId,omitempty"`
	Type            string  `json:"type,omitempty"`
	ChildCount      int     `json:"childCount,omitempty"`
	UpdatedAt       string  `json:"updatedAt,omitempty"`
	Content         string  `json:"-"`
	LiteXML         string  `json:"-"`
}

// AgentDocumentFolderResult is the createFolder projection.
type AgentDocumentFolderResult struct {
	Created         bool   `json:"created"`
	AgentDocumentID string `json:"agentDocumentId,omitempty"`
	AgentID         string `json:"agentId,omitempty"`
	DocumentID      string `json:"documentId,omitempty"`
	Title           string `json:"title"`
}

// AgentDocumentMoveResultItem is one move result row.
type AgentDocumentMoveResultItem struct {
	DocumentID string `json:"documentId,omitempty"`
	Error      string `json:"error,omitempty"`
	ID         string `json:"id"`
	Status     string `json:"status"`
	Title      string `json:"title,omitempty"`
}

// AgentDocumentsTool implements lobe-agent-documents.
type AgentDocumentsTool struct {
	port AgentDocumentsPort
}

// NewAgentDocumentsTool constructs the tool over port.
func NewAgentDocumentsTool(port AgentDocumentsPort) (*AgentDocumentsTool, error) {
	if port == nil {
		return nil, fmt.Errorf("agent documents tool requires an AgentDocumentsPort")
	}
	return &AgentDocumentsTool{port: port}, nil
}

// Manifest returns the lobe-agent-documents manifest.
func (*AgentDocumentsTool) Manifest() Manifest {
	idProperty := map[string]any{"description": "Target agent document ID returned by listDocuments.", "type": "string"}
	scopeProperty := map[string]any{"default": "agent", "enum": []string{"agent", "currentTopic"}, "type": "string"}
	docOperation := map[string]any{
		"oneOf": []any{
			batchObject(map[string]any{
				"action":   map[string]any{"const": "insert", "type": "string"},
				"beforeId": map[string]any{"type": "string"},
				"litexml":  map[string]any{"type": "string"},
			}, "action", "beforeId", "litexml"),
			batchObject(map[string]any{
				"action":  map[string]any{"const": "insert", "type": "string"},
				"afterId": map[string]any{"type": "string"},
				"litexml": map[string]any{"type": "string"},
			}, "action", "afterId", "litexml"),
			batchObject(map[string]any{
				"action": map[string]any{"const": "modify", "type": "string"},
				"litexml": map[string]any{"oneOf": []any{
					map[string]any{"type": "string"},
					batchArray(map[string]any{"type": "string"}, 1, 0),
				}},
			}, "action", "litexml"),
			batchObject(map[string]any{
				"action": map[string]any{"const": "remove", "type": "string"},
				"id":     map[string]any{"type": "string"},
			}, "action", "id"),
		},
	}
	return Manifest{
		Identifier:    AgentDocumentsIdentifier,
		Name:          "Documents",
		Description:   "Manage agent-scoped documents and folders, including read, edit, move and load rules.",
		Avatar:        "🗂️",
		SystemRole:    "Use the agent documents tool to manage this agent's notes, skills and structured documents.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			batchAction("createDocument", "Create a new agent document.", []string{PermissionAgentDocumentsWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"content":     map[string]any{"type": "string"},
					"hintIsSkill": map[string]any{"default": false, "type": "boolean"},
					"parentId":    map[string]any{"type": "string"},
					"scope":       scopeProperty,
					"title":       map[string]any{"type": "string"},
				}, "title", "content")),
			batchAction("readDocument", "Read an existing agent document.", []string{PermissionAgentDocumentsRead}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"format": map[string]any{"default": "xml", "enum": []string{"xml", "markdown", "both"}, "type": "string"},
					"id":     idProperty,
					"limit":  map[string]any{"type": "integer"},
					"offset": map[string]any{"type": "integer"},
				}, "id")),
			batchAction("replaceDocumentContent", "Replace the full content of an agent document.", []string{PermissionAgentDocumentsWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"content": map[string]any{"type": "string"},
					"id":      idProperty,
				}, "id", "content")),
			batchAction("modifyNodes", "Apply LiteXML node insert, modify or remove operations.", []string{PermissionAgentDocumentsWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"id":         idProperty,
					"operations": batchArray(docOperation, 1, 0),
				}, "id", "operations")),
			batchAction("removeDocument", "Remove an existing agent document or folder.", []string{PermissionAgentDocumentsWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"id":           idProperty,
					"withChildren": map[string]any{"type": "boolean"},
				}, "id")),
			batchAction("renameDocument", "Rename an existing document title.", []string{PermissionAgentDocumentsWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"id":       idProperty,
					"newTitle": map[string]any{"type": "string"},
				}, "id", "newTitle")),
			batchAction("copyDocument", "Copy an existing document to a new document.", []string{PermissionAgentDocumentsWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"id":       idProperty,
					"newTitle": map[string]any{"type": "string"},
				}, "id")),
			batchAction("createFolder", "Create or reuse a folder for organizing documents.", []string{PermissionAgentDocumentsWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"parentId": map[string]any{"type": "string"},
					"title":    map[string]any{"type": "string"},
				}, "title")),
			batchAction("moveDocuments", "Move documents and folders under another parent or the root.", []string{PermissionAgentDocumentsWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"ids":      batchArray(map[string]any{"type": "string"}, 1, agentDocumentMaxMoveIDs),
					"parentId": batchNullableString(),
				}, "ids", "parentId")),
			batchAction("listDocuments", "List agent documents.", []string{PermissionAgentDocumentsRead}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"limit":         map[string]any{"default": 50, "type": "number"},
					"offset":        map[string]any{"default": 0, "type": "number"},
					"parentId":      map[string]any{"type": "string"},
					"scope":         scopeProperty,
					"sourceType":    map[string]any{"default": "all", "enum": []string{"all", "file", "web"}, "type": "string"},
					"titleContains": map[string]any{"type": "string"},
				})),
			batchAction("updateLoadRule", "Update agent-document load rules.", []string{PermissionAgentDocumentsWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"id": idProperty,
					"rule": batchObject(map[string]any{
						"maxTokens": map[string]any{"minimum": 0, "type": "number"},
						"priority":  map[string]any{"minimum": 0, "type": "number"},
					}),
				}, "id", "rule")),
		},
	}
}

// Execute dispatches an agent-documents action.
func (t *AgentDocumentsTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	ctx, err := batchScopeContext(ctx)
	if err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "agent documents service is not configured")
	}
	if err := requireAgentScope(inv.Scope, "manage agent documents"); err != nil {
		return ToolOutput{}, err
	}
	switch inv.Action {
	case "createDocument":
		return t.createDocument(ctx, inv)
	case "readDocument":
		return t.readDocument(ctx, inv)
	case "replaceDocumentContent":
		return t.replaceDocumentContent(ctx, inv)
	case "modifyNodes":
		return t.modifyNodes(ctx, inv)
	case "removeDocument":
		return t.removeDocument(ctx, inv)
	case "renameDocument":
		return t.renameDocument(ctx, inv)
	case "copyDocument":
		return t.copyDocument(ctx, inv)
	case "createFolder":
		return t.createFolder(ctx, inv)
	case "moveDocuments":
		return t.moveDocuments(ctx, inv)
	case "listDocuments":
		return t.listDocuments(ctx, inv)
	case "updateLoadRule":
		return t.updateLoadRule(ctx, inv)
	default:
		return ToolOutput{}, batchUnknownAction("agent-documents", inv.Action)
	}
}

func (t *AgentDocumentsTool) createDocument(ctx context.Context, inv Invocation) (ToolOutput, error) {
	title, err := batchRequireString(inv.Action, inv.Arguments, "title")
	if err != nil {
		return ToolOutput{}, err
	}
	content, ok := inv.Arguments["content"].(string)
	if !ok {
		return ToolOutput{}, actionError(inv.Action, "content", "must be a string")
	}
	scopeName := stringArg(inv.Arguments, "scope")
	if scopeName == "" {
		scopeName = "agent"
	}
	if scopeName == "currentTopic" && strings.TrimSpace(inv.Scope.TopicID) == "" {
		return ToolOutput{}, NewError(ErrorCodeFailedPrecondition, "createDocument scope currentTopic requires the current topic")
	}
	record, err := t.port.CreateDocument(ctx, inv.Scope, AgentDocumentCreateInput{
		Content:     content,
		HintIsSkill: boolArg(inv.Arguments, "hintIsSkill"),
		ParentID:    stringArg(inv.Arguments, "parentId"),
		Scope:       scopeName,
		Title:       title,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	if record.ID == "" && record.AgentDocumentID == "" {
		return ToolOutput{}, NewError(ErrorCodeNotFound, "created agent document was not returned")
	}
	state := map[string]any{
		"agentId":         inv.Scope.AgentID,
		"agentDocumentId": firstNonEmpty(record.ID, record.AgentDocumentID),
		"documentId":      record.DocumentID,
		"title":           firstNonEmpty(record.Title, title),
	}
	return batchPortOutput(state, fmt.Sprintf("Created document %s.", firstNonEmpty(record.Title, title))), nil
}

func (t *AgentDocumentsTool) readDocument(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := batchRequireString(inv.Action, inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, err
	}
	format := stringArg(inv.Arguments, "format")
	if format == "" {
		format = "xml"
	}
	if format != "xml" && format != "markdown" && format != "both" {
		return ToolOutput{}, actionError(inv.Action, "format", `must be "xml", "markdown" or "both"`)
	}
	offset, err := batchOptionalInt(inv.Action, inv.Arguments, "offset")
	if err != nil {
		return ToolOutput{}, err
	}
	if offset != nil && *offset < 1 {
		return ToolOutput{}, actionError(inv.Action, "offset", "must be at least 1")
	}
	limit, err := batchOptionalInt(inv.Action, inv.Arguments, "limit")
	if err != nil {
		return ToolOutput{}, err
	}
	if limit != nil && *limit < 1 {
		return ToolOutput{}, actionError(inv.Action, "limit", "must be at least 1")
	}
	record, err := t.port.ReadDocument(ctx, inv.Scope, id)
	if err != nil {
		return ToolOutput{}, err
	}
	if record.ID == "" {
		return ToolOutput{}, NewError(ErrorCodeNotFound, "agent document not found")
	}
	state := map[string]any{"id": id, "title": record.Title}
	content := readAgentDocumentContent(record, format, offset, limit)
	if content != "" {
		state["content"] = content
	}
	return batchPortOutput(state, content), nil
}

func (t *AgentDocumentsTool) replaceDocumentContent(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := batchRequireString(inv.Action, inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, err
	}
	content, ok := inv.Arguments["content"].(string)
	if !ok {
		return ToolOutput{}, actionError(inv.Action, "content", "must be a string")
	}
	record, err := t.port.ReplaceDocumentContent(ctx, inv.Scope, id, content)
	if err != nil {
		return ToolOutput{}, err
	}
	if record.ID == "" && record.AgentDocumentID == "" {
		return ToolOutput{}, NewError(ErrorCodeNotFound, "agent document not found")
	}
	return batchPortOutput(map[string]any{
		"id": id, "agentDocumentId": firstNonEmpty(record.ID, record.AgentDocumentID),
		"documentId": record.DocumentID, "agentId": inv.Scope.AgentID, "updated": true,
	}, fmt.Sprintf("Replaced content of document %s.", id)), nil
}

func (t *AgentDocumentsTool) modifyNodes(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := batchRequireString(inv.Action, inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, err
	}
	operations := objectSliceArg(inv.Arguments, "operations")
	if len(operations) == 0 {
		return ToolOutput{}, actionError(inv.Action, "operations", "requires at least one operation")
	}
	for index, operation := range operations {
		if err := validateModifyOperation(inv.Action, index, operation); err != nil {
			return ToolOutput{}, err
		}
	}
	result, err := t.port.ModifyNodes(ctx, inv.Scope, id, operations)
	if err != nil {
		return ToolOutput{}, err
	}
	state := map[string]any{"id": id, "agentDocumentId": id, "agentId": inv.Scope.AgentID, "totalCount": len(operations)}
	for key, value := range result {
		state[key] = value
	}
	return batchPortOutput(state, fmt.Sprintf("Modified %d node operation(s) in document %s.", len(operations), id)), nil
}

func (t *AgentDocumentsTool) removeDocument(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := batchRequireString(inv.Action, inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, err
	}
	deleted, err := t.port.RemoveDocument(ctx, inv.Scope, id, boolArg(inv.Arguments, "withChildren"))
	if err != nil {
		return ToolOutput{}, err
	}
	if !deleted {
		return ToolOutput{}, NewError(ErrorCodeNotFound, "agent document not found")
	}
	return batchPortOutput(map[string]any{"id": id, "deleted": true, "agentId": inv.Scope.AgentID},
		fmt.Sprintf("Removed document %s.", id)), nil
}

func (t *AgentDocumentsTool) renameDocument(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := batchRequireString(inv.Action, inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, err
	}
	newTitle, err := batchRequireString(inv.Action, inv.Arguments, "newTitle")
	if err != nil {
		return ToolOutput{}, err
	}
	record, err := t.port.RenameDocument(ctx, inv.Scope, id, newTitle)
	if err != nil {
		return ToolOutput{}, err
	}
	if record.ID == "" && record.AgentDocumentID == "" {
		return ToolOutput{}, NewError(ErrorCodeNotFound, "agent document not found")
	}
	return batchPortOutput(map[string]any{"id": id, "newTitle": newTitle, "renamed": true, "agentId": inv.Scope.AgentID},
		fmt.Sprintf("Renamed document %s to %q.", id, newTitle)), nil
}

func (t *AgentDocumentsTool) copyDocument(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := batchRequireString(inv.Action, inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, err
	}
	record, err := t.port.CopyDocument(ctx, inv.Scope, id, stringArg(inv.Arguments, "newTitle"))
	if err != nil {
		return ToolOutput{}, err
	}
	if record.ID == "" && record.AgentDocumentID == "" {
		return ToolOutput{}, NewError(ErrorCodeNotFound, "agent document not found")
	}
	return batchPortOutput(map[string]any{
		"copiedFromId": id, "agentDocumentId": firstNonEmpty(record.ID, record.AgentDocumentID),
		"documentId": record.DocumentID, "agentId": inv.Scope.AgentID,
	}, fmt.Sprintf("Copied document %s.", id)), nil
}

func (t *AgentDocumentsTool) createFolder(ctx context.Context, inv Invocation) (ToolOutput, error) {
	title, err := batchRequireString(inv.Action, inv.Arguments, "title")
	if err != nil {
		return ToolOutput{}, err
	}
	if strings.ContainsAny(title, `/\`) {
		return ToolOutput{}, actionError(inv.Action, "title", `cannot contain "/" or "\"`)
	}
	folder, err := t.port.CreateFolder(ctx, inv.Scope, stringArg(inv.Arguments, "parentId"), title)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{
		"created": folder.Created, "agentDocumentId": folder.AgentDocumentID,
		"documentId": folder.DocumentID, "agentId": inv.Scope.AgentID, "title": firstNonEmpty(folder.Title, title),
	}, fmt.Sprintf("Prepared folder %q.", title)), nil
}

func (t *AgentDocumentsTool) moveDocuments(ctx context.Context, inv Invocation) (ToolOutput, error) {
	ids := stringSliceArg(inv.Arguments, "ids")
	clean := make([]string, 0, len(ids))
	for _, id := range ids {
		if strings.TrimSpace(id) != "" {
			clean = append(clean, id)
		}
	}
	if len(clean) == 0 {
		return ToolOutput{}, actionError(inv.Action, "ids", "requires at least one document id")
	}
	if len(clean) > agentDocumentMaxMoveIDs {
		return ToolOutput{}, actionError(inv.Action, "ids", fmt.Sprintf("accepts at most %d ids", agentDocumentMaxMoveIDs))
	}
	var parentID *string
	if raw := optionalStringArg(inv.Arguments, "parentId"); raw != nil {
		trimmed := strings.TrimSpace(*raw)
		if trimmed != "" && trimmed != "root" {
			parentID = &trimmed
		}
	}
	results, err := t.port.MoveDocuments(ctx, inv.Scope, clean, parentID)
	if err != nil {
		return ToolOutput{}, err
	}
	movedCount := 0
	failedCount := 0
	for _, result := range results {
		if result.Status == "moved" {
			movedCount++
		}
		if result.Status == "failed" {
			failedCount++
		}
	}
	state := map[string]any{
		"agentId": inv.Scope.AgentID, "failedCount": failedCount, "movedCount": movedCount,
		"parentId": parentID, "results": results,
	}
	if failedCount == len(results) && len(results) > 0 {
		return ToolOutput{}, NewError(ErrorCodeConflict, "all document moves failed")
	}
	return batchPortOutput(state, fmt.Sprintf("Moved %d document(s); %d failed.", movedCount, failedCount)), nil
}

func (t *AgentDocumentsTool) listDocuments(ctx context.Context, inv Invocation) (ToolOutput, error) {
	scopeName := stringArg(inv.Arguments, "scope")
	if scopeName == "" {
		scopeName = "agent"
	}
	if scopeName == "currentTopic" && strings.TrimSpace(inv.Scope.TopicID) == "" {
		return ToolOutput{}, NewError(ErrorCodeFailedPrecondition, "listDocuments scope currentTopic requires the current topic")
	}
	sourceType := stringArg(inv.Arguments, "sourceType")
	if sourceType == "" {
		sourceType = "all"
	}
	limit := intArg(inv.Arguments, "limit", agentDocumentDefaultListLimit)
	if limit <= 0 {
		limit = agentDocumentDefaultListLimit
	}
	if limit > agentDocumentMaxListLimit {
		limit = agentDocumentMaxListLimit
	}
	offset := intArg(inv.Arguments, "offset", 0)
	if offset < 0 {
		offset = 0
	}
	input := AgentDocumentListInput{
		Limit:         limit,
		Offset:        offset,
		ParentID:      stringArg(inv.Arguments, "parentId"),
		Scope:         scopeName,
		SourceType:    sourceType,
		TitleContains: stringArg(inv.Arguments, "titleContains"),
	}
	documents, err := t.port.ListDocuments(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	return batchPortOutput(map[string]any{"documents": documents, "offset": offset, "limit": limit},
		fmt.Sprintf("Listed %d agent document(s).", len(documents))), nil
}

func (t *AgentDocumentsTool) updateLoadRule(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := batchRequireString(inv.Action, inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, err
	}
	rule := objectMapArg(inv.Arguments, "rule")
	if rule == nil {
		return ToolOutput{}, actionError(inv.Action, "rule", "is required")
	}
	if maxTokens := optionalNumberArg(rule, "maxTokens"); maxTokens != nil && *maxTokens < 0 {
		return ToolOutput{}, actionError(inv.Action, "rule.maxTokens", "must be non-negative")
	}
	if priority := optionalNumberArg(rule, "priority"); priority != nil && *priority < 0 {
		return ToolOutput{}, actionError(inv.Action, "rule.priority", "must be non-negative")
	}
	record, err := t.port.UpdateLoadRule(ctx, inv.Scope, id, rule)
	if err != nil {
		return ToolOutput{}, err
	}
	if record.ID == "" && record.AgentDocumentID == "" {
		return ToolOutput{}, NewError(ErrorCodeNotFound, "agent document not found")
	}
	return batchPortOutput(map[string]any{"id": id, "applied": true, "rule": rule},
		fmt.Sprintf("Updated load rule for document %s.", id)), nil
}

func validateModifyOperation(action string, index int, operation map[string]any) error {
	kind := stringArg(operation, "action")
	field := fmt.Sprintf("operations[%d]", index)
	switch kind {
	case "insert":
		if stringArg(operation, "litexml") == "" ||
			(stringArg(operation, "beforeId") == "" && stringArg(operation, "afterId") == "") {
			return actionError(action, field, "insert requires litexml and beforeId or afterId")
		}
	case "modify":
		raw, ok := operation["litexml"]
		if !ok {
			return actionError(action, field, "modify requires litexml")
		}
		switch value := raw.(type) {
		case string:
			if strings.TrimSpace(value) == "" {
				return actionError(action, field, "modify requires non-empty litexml")
			}
		case []any:
			if len(value) == 0 {
				return actionError(action, field, "modify requires non-empty litexml")
			}
		default:
			return actionError(action, field, "modify litexml must be a string or array")
		}
	case "remove":
		if strings.TrimSpace(stringArg(operation, "id")) == "" {
			return actionError(action, field, "remove requires id")
		}
	default:
		return actionError(action, field, "must be insert, modify or remove")
	}
	return nil
}

func readAgentDocumentContent(record AgentDocumentRecord, format string, offset, limit *int) string {
	markdown := record.Content
	xmlContent := record.LiteXML
	if xmlContent == "" {
		xmlContent = markdown
	}
	window := func(value string) string {
		if offset != nil || limit != nil {
			lines := strings.Split(value, "\n")
			start := 0
			if offset != nil && *offset > 0 {
				start = *offset - 1
			}
			if start > len(lines) {
				start = len(lines)
			}
			end := len(lines)
			if limit != nil && start+*limit < end {
				end = start + *limit
			}
			value = strings.Join(lines[start:end], "\n")
		}
		runes := []rune(value)
		if len(runes) > agentDocumentMaxReadChars {
			return string(runes[:agentDocumentMaxReadChars])
		}
		return value
	}
	switch format {
	case "markdown":
		return window(markdown)
	case "both":
		raw, err := json.Marshal(map[string]string{"markdown": window(markdown), "xml": window(xmlContent)})
		if err == nil {
			return string(raw)
		}
		return ""
	default:
		return window(xmlContent)
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
