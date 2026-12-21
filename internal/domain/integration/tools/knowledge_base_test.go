package tools

import (
	"context"
	"errors"
	"testing"
)

type fakeKnowledgeBasePort struct {
	scope          Scope
	lastAction     string
	listQuery      KnowledgeListFilesQuery
	fileID         string
	kbID           string
	kbLimit        int
	kbOffset       int
	searchQuery    string
	searchTopK     int
	readIDs        []string
	readLimit      int
	readOffset     int
	createName     string
	createDesc     *string
	createDocInput KnowledgeCreateDocumentInput
	updateDocInput KnowledgeUpdateDocumentInput
	fileIDs        []string

	listFilesResult KnowledgeFileList
	detailResult    *KnowledgeFileDetail
	basesResult     []KnowledgeBaseInfo
	viewResult      *KnowledgeBaseView
	searchResult    KnowledgeSearchResult
	readResult      []KnowledgeFileContent
	createdKBID     string
	createdDocID    string
	err             error
}

func (f *fakeKnowledgeBasePort) record(action string, scope Scope) error {
	f.scope = scope
	f.lastAction = action
	return f.err
}

func (f *fakeKnowledgeBasePort) ListFiles(ctx context.Context, scope Scope, query KnowledgeListFilesQuery) (KnowledgeFileList, error) {
	f.listQuery = query
	if err := f.record("listFiles", scope); err != nil {
		return KnowledgeFileList{}, err
	}
	return f.listFilesResult, nil
}

func (f *fakeKnowledgeBasePort) GetFileDetail(ctx context.Context, scope Scope, id string) (*KnowledgeFileDetail, error) {
	f.fileID = id
	if err := f.record("getFileDetail", scope); err != nil {
		return nil, err
	}
	return f.detailResult, nil
}

func (f *fakeKnowledgeBasePort) ListKnowledgeBases(ctx context.Context, scope Scope) ([]KnowledgeBaseInfo, error) {
	if err := f.record("listKnowledgeBases", scope); err != nil {
		return nil, err
	}
	return f.basesResult, nil
}

func (f *fakeKnowledgeBasePort) ViewKnowledgeBase(ctx context.Context, scope Scope, id string, limit, offset int) (*KnowledgeBaseView, error) {
	f.kbID = id
	f.kbLimit = limit
	f.kbOffset = offset
	if err := f.record("viewKnowledgeBase", scope); err != nil {
		return nil, err
	}
	return f.viewResult, nil
}

func (f *fakeKnowledgeBasePort) SearchKnowledgeBase(ctx context.Context, scope Scope, query string, topK int) (KnowledgeSearchResult, error) {
	f.searchQuery = query
	f.searchTopK = topK
	if err := f.record("searchKnowledgeBase", scope); err != nil {
		return KnowledgeSearchResult{}, err
	}
	return f.searchResult, nil
}

func (f *fakeKnowledgeBasePort) ReadKnowledge(ctx context.Context, scope Scope, fileIDs []string, limit, offset int) ([]KnowledgeFileContent, error) {
	f.readIDs = append([]string(nil), fileIDs...)
	f.readLimit = limit
	f.readOffset = offset
	if err := f.record("readKnowledge", scope); err != nil {
		return nil, err
	}
	return f.readResult, nil
}

func (f *fakeKnowledgeBasePort) CreateKnowledgeBase(ctx context.Context, scope Scope, name string, description *string) (string, error) {
	f.createName = name
	f.createDesc = description
	if err := f.record("createKnowledgeBase", scope); err != nil {
		return "", err
	}
	return f.createdKBID, nil
}

func (f *fakeKnowledgeBasePort) DeleteKnowledgeBase(ctx context.Context, scope Scope, id string) error {
	f.kbID = id
	return f.record("deleteKnowledgeBase", scope)
}

func (f *fakeKnowledgeBasePort) CreateDocument(ctx context.Context, scope Scope, input KnowledgeCreateDocumentInput) (string, error) {
	f.createDocInput = input
	if err := f.record("createDocument", scope); err != nil {
		return "", err
	}
	return f.createdDocID, nil
}

func (f *fakeKnowledgeBasePort) UpdateDocument(ctx context.Context, scope Scope, input KnowledgeUpdateDocumentInput) error {
	f.updateDocInput = input
	return f.record("updateDocument", scope)
}

func (f *fakeKnowledgeBasePort) AddFiles(ctx context.Context, scope Scope, knowledgeBaseID string, fileIDs []string) error {
	f.kbID = knowledgeBaseID
	f.fileIDs = append([]string(nil), fileIDs...)
	return f.record("addFiles", scope)
}

func (f *fakeKnowledgeBasePort) RemoveFiles(ctx context.Context, scope Scope, knowledgeBaseID string, fileIDs []string) error {
	f.kbID = knowledgeBaseID
	f.fileIDs = append([]string(nil), fileIDs...)
	return f.record("removeFiles", scope)
}

func kbScope() Scope {
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		Permissions: []string{PermissionKnowledgeBaseRead, PermissionKnowledgeBaseWrite},
	}
}

func TestKnowledgeBaseToolReadActions(t *testing.T) {
	port := &fakeKnowledgeBasePort{
		listFilesResult: KnowledgeFileList{
			Files: []KnowledgeFileItem{{ID: "file_1", Name: "notes.md"}},
			Total: 1,
		},
		detailResult: &KnowledgeFileDetail{ID: "file_1", Name: "notes.md", URL: "https://example.test/file"},
		basesResult:  []KnowledgeBaseInfo{{ID: "kb_1", Name: "Docs"}},
		viewResult: &KnowledgeBaseView{
			KnowledgeBase: KnowledgeBaseInfo{ID: "kb_1", Name: "Docs"},
			Files:         []KnowledgeFileItem{{ID: "file_1", Name: "notes.md"}},
			Total:         1,
		},
		searchResult: KnowledgeSearchResult{
			Documents:    []KnowledgeDocumentHit{{DocumentID: "docs_1", KnowledgeBaseID: "kb_1", Title: "Intro"}},
			TotalResults: 1,
		},
		readResult: []KnowledgeFileContent{{FileID: "file_1", Filename: "notes.md", Preview: "hello"}},
	}
	tool, err := NewKnowledgeBaseTool(port)
	if err != nil {
		t.Fatalf("NewKnowledgeBaseTool: %v", err)
	}
	registry := newToolRegistry(t, tool)

	list := executeOK(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "listFiles",
		Arguments:  mustArgs(t, map[string]any{"category": "documents", "q": "note", "limit": 10, "offset": 5}),
		Scope:      kbScope(),
	})
	if port.lastAction != "listFiles" || port.listQuery.Category != "documents" ||
		port.listQuery.Query != "note" || port.listQuery.Limit != 10 || port.listQuery.Offset != 5 {
		t.Fatalf("listFiles query = %#v", port.listQuery)
	}
	if port.scope.UserID != "user-1" || port.scope.WorkspaceID != "ws-1" {
		t.Fatalf("scope not forwarded: %#v", port.scope)
	}
	if list.Content != "1 files" {
		t.Fatalf("listFiles content = %q", list.Content)
	}

	detail := executeOK(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "getFileDetail",
		Arguments:  mustArgs(t, map[string]any{"id": "file_1"}),
		Scope:      kbScope(),
	})
	if port.fileID != "file_1" || detail.Content != "notes.md" {
		t.Fatalf("getFileDetail = %#v", detail)
	}

	bases := executeOK(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "listKnowledgeBases",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope:      kbScope(),
	})
	basesOut := outputMap(t, bases)
	if basesOut["total"] != 1 {
		t.Fatalf("listKnowledgeBases output = %#v", basesOut)
	}

	executeOK(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "viewKnowledgeBase",
		Arguments:  mustArgs(t, map[string]any{"id": "kb_1", "limit": 20, "offset": 2}),
		Scope:      kbScope(),
	})
	if port.kbID != "kb_1" || port.kbLimit != 20 || port.kbOffset != 2 {
		t.Fatalf("viewKnowledgeBase args = %s %d %d", port.kbID, port.kbLimit, port.kbOffset)
	}

	search := executeOK(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "searchKnowledgeBase",
		Arguments:  mustArgs(t, map[string]any{"query": "project", "topK": 10}),
		Scope:      kbScope(),
	})
	if port.searchQuery != "project" || port.searchTopK != 10 || search.Content != "1 results" {
		t.Fatalf("search result = %#v query=%q topK=%d", search, port.searchQuery, port.searchTopK)
	}

	// Defaults apply when optional pagination fields are omitted.
	executeOK(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "listFiles",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope:      kbScope(),
	})
	if port.listQuery.Limit != 50 || port.listQuery.Offset != 0 {
		t.Fatalf("listFiles defaults = %+v", port.listQuery)
	}

	read := executeOK(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "readKnowledge",
		Arguments:  mustArgs(t, map[string]any{"fileIds": []string{"file_1", "docs_1"}}),
		Scope:      kbScope(),
	})
	if len(port.readIDs) != 2 || port.readLimit != 400 || port.readOffset != 1 {
		t.Fatalf("readKnowledge args = %#v limit=%d offset=%d", port.readIDs, port.readLimit, port.readOffset)
	}
	if read.Content != "read 1 files" {
		t.Fatalf("readKnowledge content = %q", read.Content)
	}
}

func TestKnowledgeBaseToolWriteActions(t *testing.T) {
	port := &fakeKnowledgeBasePort{createdKBID: "kb_new", createdDocID: "docs_new"}
	tool, err := NewKnowledgeBaseTool(port)
	if err != nil {
		t.Fatalf("NewKnowledgeBaseTool: %v", err)
	}
	registry := newToolRegistry(t, tool)

	created := executeOK(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "createKnowledgeBase",
		Arguments:  mustArgs(t, map[string]any{"name": "Research", "description": "papers"}),
		Scope:      kbScope(),
	})
	if created.Content != "kb_new" || port.createName != "Research" ||
		port.createDesc == nil || *port.createDesc != "papers" {
		t.Fatalf("createKnowledgeBase result=%#v name=%q desc=%v", created, port.createName, port.createDesc)
	}

	deleted := executeOK(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "deleteKnowledgeBase",
		Arguments:  mustArgs(t, map[string]any{"id": "kb_new"}),
		Scope:      kbScope(),
	})
	if port.kbID != "kb_new" || outputMap(t, deleted)["deleted"] != true {
		t.Fatalf("deleteKnowledgeBase = %#v", deleted)
	}

	doc := executeOK(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "createDocument",
		Arguments: mustArgs(t, map[string]any{
			"knowledgeBaseId": "kb_new", "title": "Plan", "content": "# plan", "parentId": "docs_parent",
		}),
		Scope: kbScope(),
	})
	if doc.Content != "docs_new" || port.createDocInput.KnowledgeBaseID != "kb_new" ||
		port.createDocInput.Title != "Plan" || port.createDocInput.Content != "# plan" ||
		port.createDocInput.ParentID == nil || *port.createDocInput.ParentID != "docs_parent" {
		t.Fatalf("createDocument input = %#v", port.createDocInput)
	}

	updated := executeOK(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "updateDocument",
		Arguments:  mustArgs(t, map[string]any{"documentId": "docs_new", "title": "Plan v2"}),
		Scope:      kbScope(),
	})
	if port.updateDocInput.DocumentID != "docs_new" ||
		port.updateDocInput.Title == nil || *port.updateDocInput.Title != "Plan v2" ||
		port.updateDocInput.Content != nil || outputMap(t, updated)["updated"] != true {
		t.Fatalf("updateDocument input = %#v", port.updateDocInput)
	}

	added := executeOK(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "addFiles",
		Arguments:  mustArgs(t, map[string]any{"knowledgeBaseId": "kb_new", "fileIds": []string{"file_1", "file_2"}}),
		Scope:      kbScope(),
	})
	if len(port.fileIDs) != 2 || outputMap(t, added)["added"] != 2 {
		t.Fatalf("addFiles = %#v files=%#v", added, port.fileIDs)
	}

	removed := executeOK(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "removeFiles",
		Arguments:  mustArgs(t, map[string]any{"knowledgeBaseId": "kb_new", "fileIds": []string{"file_1"}}),
		Scope:      kbScope(),
	})
	if len(port.fileIDs) != 1 || outputMap(t, removed)["removed"] != 1 {
		t.Fatalf("removeFiles = %#v", removed)
	}
}

func TestKnowledgeBaseToolErrorsAndPermissions(t *testing.T) {
	port := &fakeKnowledgeBasePort{}
	tool, err := NewKnowledgeBaseTool(port)
	if err != nil {
		t.Fatalf("NewKnowledgeBaseTool: %v", err)
	}
	registry := newToolRegistry(t, tool)

	// Missing actor fails before touching the port.
	toolErr := executeErr(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "listKnowledgeBases",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope:      Scope{Permissions: []string{PermissionKnowledgeBaseRead}},
	})
	if toolErr.Code != ErrorCodeUnauthenticated || port.lastAction != "" {
		t.Fatalf("unauthenticated error = %#v lastAction=%q", toolErr, port.lastAction)
	}

	// Read actions need read permission; write actions need write permission.
	toolErr = executeErr(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "listKnowledgeBases",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope:      Scope{UserID: "user-1", Permissions: []string{PermissionKnowledgeBaseWrite}},
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("read permission error = %#v", toolErr)
	}
	toolErr = executeErr(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "deleteKnowledgeBase",
		Arguments:  mustArgs(t, map[string]any{"id": "kb_1"}),
		Scope:      Scope{UserID: "user-1", Permissions: []string{PermissionKnowledgeBaseRead}},
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("write permission error = %#v", toolErr)
	}

	// Invalid arguments.
	invalid := []struct {
		action string
		args   map[string]any
	}{
		{"getFileDetail", map[string]any{}},
		{"getFileDetail", map[string]any{"id": "  "}},
		{"searchKnowledgeBase", map[string]any{"query": ""}},
		{"readKnowledge", map[string]any{"fileIds": []string{}}},
		{"createKnowledgeBase", map[string]any{"name": ""}},
		{"createDocument", map[string]any{"knowledgeBaseId": "kb", "title": "t"}},
		{"updateDocument", map[string]any{"documentId": "docs_1"}},
		{"addFiles", map[string]any{"knowledgeBaseId": "kb", "fileIds": []string{}}},
		{"listFiles", map[string]any{"category": "unknown"}},
	}
	for _, tc := range invalid {
		call := Call{
			Identifier: KnowledgeBaseIdentifier,
			Action:     tc.action,
			Arguments:  mustArgs(t, tc.args),
			Scope:      kbScope(),
		}
		toolErr := executeErr(t, registry, call)
		if toolErr.Code != ErrorCodeInvalidArguments {
			t.Fatalf("%s invalid args code = %q (%s)", tc.action, toolErr.Code, toolErr.Message)
		}
	}

	// Port nil detail maps to not_found; port errors are classified/sanitized.
	executeErrCall := Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "getFileDetail",
		Arguments:  mustArgs(t, map[string]any{"id": "file_missing"}),
		Scope:      kbScope(),
	}
	toolErr = executeErr(t, registry, executeErrCall)
	if toolErr.Code != ErrorCodeNotFound {
		t.Fatalf("nil detail code = %q", toolErr.Code)
	}
	port.err = errors.New("pg: relation \"knowledge_bases\" does not exist")
	toolErr = executeErr(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "listKnowledgeBases",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope:      kbScope(),
	})
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("port internal error = %#v", toolErr)
	}
	port.err = ErrPermissionDenied
	toolErr = executeErr(t, registry, Call{
		Identifier: KnowledgeBaseIdentifier,
		Action:     "listKnowledgeBases",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope:      kbScope(),
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("port permission error = %#v", toolErr)
	}
}
