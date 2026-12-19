package app_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

var fixedTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

type callRecorder struct {
	mu    sync.Mutex
	calls []string
}

func (r *callRecorder) add(call string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, call)
}

func (r *callRecorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

type fakeDocumentLookup struct {
	mu            sync.Mutex
	rec           *callRecorder
	byID          map[string]*app.DocumentRecord
	bySlug        map[string]*app.DocumentRecord
	ancestors     map[string]bool
	findIDCalls   []string
	findIDsCalls  [][]string
	findSlugCalls []string
	ancestorCalls [][2]string
	findIDErr     error
	findIDsErr    error
	findSlugErr   error
	ancestorErr   error
	onFindID      func(context.Context, string)
	onFindIDs     func(context.Context, []string)
	onFindSlug    func(context.Context, string)
}

func (f *fakeDocumentLookup) FindByID(ctx context.Context, id string) (*app.DocumentRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.findIDCalls = append(f.findIDCalls, id)
	hook := f.onFindID
	rec := f.rec
	f.mu.Unlock()
	if rec != nil {
		rec.add("FindByID:" + id)
	}
	if hook != nil {
		hook(ctx, id)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.findIDErr != nil {
		return nil, f.findIDErr
	}
	return f.byID[id], nil
}

func (f *fakeDocumentLookup) FindByIDs(ctx context.Context, ids []string) ([]*app.DocumentRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.findIDsCalls = append(f.findIDsCalls, append([]string(nil), ids...))
	hook := f.onFindIDs
	rec := f.rec
	f.mu.Unlock()
	if rec != nil {
		rec.add("FindByIDs:" + joinStrings(ids))
	}
	if hook != nil {
		hook(ctx, ids)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.findIDsErr != nil {
		return nil, f.findIDsErr
	}
	result := make([]*app.DocumentRecord, 0, len(ids))
	for _, id := range ids {
		if record, ok := f.byID[id]; ok && record != nil {
			result = append(result, record)
		}
	}
	return result, nil
}

func (f *fakeDocumentLookup) FindBySlug(ctx context.Context, slug string) (*app.DocumentRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.findSlugCalls = append(f.findSlugCalls, slug)
	hook := f.onFindSlug
	rec := f.rec
	f.mu.Unlock()
	if rec != nil {
		rec.add("FindBySlug:" + slug)
	}
	if hook != nil {
		hook(ctx, slug)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.findSlugErr != nil {
		return nil, f.findSlugErr
	}
	return f.bySlug[slug], nil
}

func (f *fakeDocumentLookup) IsAncestorOf(ctx context.Context, ancestorID, nodeID string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	f.mu.Lock()
	f.ancestorCalls = append(f.ancestorCalls, [2]string{ancestorID, nodeID})
	rec := f.rec
	key := ancestorID + "\x00" + nodeID
	result := f.ancestors[key]
	f.mu.Unlock()
	if rec != nil {
		rec.add("IsAncestorOf:" + ancestorID + "->" + nodeID)
	}
	f.mu.Lock()
	err := f.ancestorErr
	f.mu.Unlock()
	if err != nil {
		return false, err
	}
	return result, nil
}

func (f *fakeDocumentLookup) setRecord(record *app.DocumentRecord) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.byID == nil {
		f.byID = map[string]*app.DocumentRecord{}
	}
	f.byID[record.ID] = record
}

func (f *fakeDocumentLookup) setSlug(slug string, record *app.DocumentRecord) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.bySlug == nil {
		f.bySlug = map[string]*app.DocumentRecord{}
	}
	f.bySlug[slug] = record
}

func (f *fakeDocumentLookup) setAncestor(ancestorID, nodeID string, value bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ancestors == nil {
		f.ancestors = map[string]bool{}
	}
	f.ancestors[ancestorID+"\x00"+nodeID] = value
}

type fakeDocumentWriter struct {
	mu     sync.Mutex
	rec    *callRecorder
	calls  []app.CreateDocumentParams
	result *app.CreateDocumentResult
	err    error
	fn     func(context.Context, app.CreateDocumentParams) (app.CreateDocumentResult, error)
}

func (f *fakeDocumentWriter) CreateDocument(
	ctx context.Context,
	params app.CreateDocumentParams,
) (app.CreateDocumentResult, error) {
	if err := ctx.Err(); err != nil {
		return app.CreateDocumentResult{}, err
	}
	f.mu.Lock()
	f.calls = append(f.calls, params)
	fn := f.fn
	result := f.result
	err := f.err
	rec := f.rec
	f.mu.Unlock()
	if rec != nil {
		rec.add("CreateDocument:" + params.Title)
	}
	if fn != nil {
		return fn(ctx, params)
	}
	if err != nil {
		return app.CreateDocumentResult{}, err
	}
	if result != nil {
		return *result, nil
	}
	return app.CreateDocumentResult{
		ID:         "doc-new",
		ParentID:   params.ParentID,
		Title:      params.Title,
		Visibility: "private",
	}, nil
}

type fakeDocumentDeleter struct {
	mu           sync.Mutex
	rec          *callRecorder
	calls        []string
	counts       map[string]int64
	defaultCount int64
	err          error
	errAt        string
	fn           func(context.Context, string) (int64, error)
}

func (f *fakeDocumentDeleter) DeleteDocument(ctx context.Context, id string) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	f.mu.Lock()
	f.calls = append(f.calls, id)
	counts := f.counts
	defaultCount := f.defaultCount
	err := f.err
	errAt := f.errAt
	fn := f.fn
	rec := f.rec
	f.mu.Unlock()
	if rec != nil {
		rec.add("DeleteDocument:" + id)
	}
	if fn != nil {
		return fn(ctx, id)
	}
	if err != nil && (errAt == "" || errAt == id) {
		return 0, err
	}
	if counts != nil {
		if count, ok := counts[id]; ok {
			return count, nil
		}
	}
	if defaultCount != 0 {
		return defaultCount, nil
	}
	return 1, nil
}

type roomWriteCall struct {
	DocumentID string
	Params     app.UpdateDocumentParams
	Actor      app.Actor
}

type fakeRoomWriter struct {
	mu     sync.Mutex
	rec    *callRecorder
	calls  []roomWriteCall
	result app.UpdateDocumentResult
	err    error
	fn     func(context.Context, string, app.UpdateDocumentParams, app.Actor) (app.UpdateDocumentResult, error)
}

func (f *fakeRoomWriter) UpdateDocumentThroughRoom(
	ctx context.Context,
	documentID string,
	params app.UpdateDocumentParams,
	actor app.Actor,
) (app.UpdateDocumentResult, error) {
	if err := ctx.Err(); err != nil {
		return app.UpdateDocumentResult{}, err
	}
	f.mu.Lock()
	f.calls = append(f.calls, roomWriteCall{DocumentID: documentID, Params: params, Actor: actor})
	fn := f.fn
	result := f.result
	err := f.err
	rec := f.rec
	f.mu.Unlock()
	if rec != nil {
		rec.add("RoomWriter:" + documentID)
	}
	if fn != nil {
		return fn(ctx, documentID, params, actor)
	}
	if err != nil {
		return app.UpdateDocumentResult{}, err
	}
	if result.ID == "" {
		result.ID = documentID
	}
	if result.UpdatedAt.IsZero() {
		result.UpdatedAt = fixedTime
	}
	return result, nil
}

type fakeKnowledgeBaseAccess struct {
	mu              sync.Mutex
	rec             *callRecorder
	browsableCalls  []string
	restrictedCalls [][]string
	actors          []app.Actor
	browsableErr    error
	restrictedErr   error
	onBrowsable     func()
	onRestricted    func()
}

func (f *fakeKnowledgeBaseAccess) AssertKnowledgeBaseBrowsable(
	ctx context.Context,
	actor app.Actor,
	knowledgeBaseID string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	f.browsableCalls = append(f.browsableCalls, knowledgeBaseID)
	f.actors = append(f.actors, actor)
	hook := f.onBrowsable
	err := f.browsableErr
	rec := f.rec
	f.mu.Unlock()
	if rec != nil {
		rec.add("AssertKBBrowsable:" + knowledgeBaseID)
	}
	if hook != nil {
		hook()
	}
	return err
}

func (f *fakeKnowledgeBaseAccess) AssertContentsNotInRestrictedKnowledgeBase(
	ctx context.Context,
	actor app.Actor,
	ids []string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	f.restrictedCalls = append(f.restrictedCalls, append([]string(nil), ids...))
	f.actors = append(f.actors, actor)
	hook := f.onRestricted
	err := f.restrictedErr
	rec := f.rec
	f.mu.Unlock()
	if rec != nil {
		rec.add("AssertRestricted:" + joinStrings(ids))
	}
	if hook != nil {
		hook()
	}
	return err
}

func joinStrings(values []string) string {
	result := ""
	for i, value := range values {
		if i > 0 {
			result += ","
		}
		result += value
	}
	return result
}

type metaCall struct {
	ResourceType app.ResourceType
	ResourceID   string
}

type fakeResourceMetaReader struct {
	mu     sync.Mutex
	rec    *callRecorder
	metas  map[string]*app.ResourceMeta
	calls  []metaCall
	err    error
	onCall func()
}

func resourceMetaKey(resourceType app.ResourceType, resourceID string) string {
	return string(resourceType) + ":" + resourceID
}

func (f *fakeResourceMetaReader) GetResourceMeta(
	ctx context.Context,
	resourceType app.ResourceType,
	resourceID string,
) (*app.ResourceMeta, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.calls = append(f.calls, metaCall{ResourceType: resourceType, ResourceID: resourceID})
	meta := f.metas[resourceMetaKey(resourceType, resourceID)]
	hook := f.onCall
	err := f.err
	rec := f.rec
	f.mu.Unlock()
	if rec != nil {
		rec.add("ResourceMeta:" + string(resourceType) + ":" + resourceID)
	}
	if hook != nil {
		hook()
	}
	if err != nil {
		return nil, err
	}
	return meta, nil
}

type fakeResourcePermissionWriter struct {
	mu    sync.Mutex
	rec   *callRecorder
	calls []app.SetAccessLevelParams
	err   error
}

func (f *fakeResourcePermissionWriter) SetAccessLevel(
	ctx context.Context,
	params app.SetAccessLevelParams,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	f.calls = append(f.calls, params)
	err := f.err
	rec := f.rec
	f.mu.Unlock()
	if rec != nil {
		rec.add("SetAccessLevel:" + params.ResourceID + ":" + params.AccessLevel + ":" + params.CreatedBy)
	}
	return err
}

type resourcePermissionRemoveCall struct {
	WorkspaceID  string
	ResourceType app.ResourceType
	ResourceIDs  []string
}

type fakeResourcePermissionRemover struct {
	mu    sync.Mutex
	rec   *callRecorder
	calls []resourcePermissionRemoveCall
	err   error
}

func (f *fakeResourcePermissionRemover) RemoveAllResourcePermissions(
	ctx context.Context,
	workspaceID string,
	resourceType app.ResourceType,
	resourceIDs []string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	f.calls = append(f.calls, resourcePermissionRemoveCall{
		WorkspaceID:  workspaceID,
		ResourceType: resourceType,
		ResourceIDs:  append([]string(nil), resourceIDs...),
	})
	err := f.err
	rec := f.rec
	f.mu.Unlock()
	if rec != nil {
		rec.add("RemoveAllPermissions:" + joinStrings(resourceIDs))
	}
	return err
}

type fakeWorkspacePermissions struct {
	mu    sync.Mutex
	rec   *callRecorder
	calls []app.WorkspaceUsersPermissionsParams
	perms map[string][]string
	err   error
}

func (f *fakeWorkspacePermissions) GetWorkspaceUsersPermissions(
	ctx context.Context,
	params app.WorkspaceUsersPermissionsParams,
) (map[string][]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.calls = append(f.calls, params)
	rec := f.rec
	err := f.err
	perms := make(map[string][]string, len(f.perms))
	for key, value := range f.perms {
		perms[key] = append([]string(nil), value...)
	}
	f.mu.Unlock()
	if rec != nil {
		rec.add("WorkspacePermissions:" + joinStrings(params.UserIDs))
	}
	if err != nil {
		return nil, err
	}
	return perms, nil
}

type fakeContentAccess struct {
	mu      sync.Mutex
	rec     *callRecorder
	calls   []app.CanViewDocumentContentParams
	canView map[string]bool
	err     error
}

func (f *fakeContentAccess) CanViewDocumentContent(
	ctx context.Context,
	params app.CanViewDocumentContentParams,
) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	f.mu.Lock()
	f.calls = append(f.calls, params)
	canView := f.canView[params.UserID]
	err := f.err
	rec := f.rec
	f.mu.Unlock()
	if rec != nil {
		rec.add("CanView:" + params.UserID)
	}
	if err != nil {
		return false, err
	}
	return canView, nil
}

type fakeMentionNotifier struct {
	mu    sync.Mutex
	rec   *callRecorder
	calls []app.DocumentMentionParams
	err   error
}

func (f *fakeMentionNotifier) NotifyDocumentMention(
	ctx context.Context,
	params app.DocumentMentionParams,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	f.calls = append(f.calls, params)
	err := f.err
	rec := f.rec
	f.mu.Unlock()
	if rec != nil {
		rec.add("NotifyMention:" + params.RecipientUserID)
	}
	return err
}

type fakeScheduler struct {
	mu    sync.Mutex
	rec   *callRecorder
	calls int
	tasks []func()
}

func (f *fakeScheduler) ScheduleAfterResponse(work func()) {
	f.mu.Lock()
	f.calls++
	f.tasks = append(f.tasks, work)
	rec := f.rec
	f.mu.Unlock()
	if rec != nil {
		rec.add("ScheduleAfterResponse")
	}
}

func (f *fakeScheduler) runAll() {
	f.mu.Lock()
	tasks := append([]func(){}, f.tasks...)
	f.tasks = nil
	f.mu.Unlock()
	for _, task := range tasks {
		task()
	}
}

func (f *fakeScheduler) pending() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.tasks)
}

type fakeSnapshotBuilder struct {
	mu     sync.Mutex
	rec    *callRecorder
	calls  []string
	result core.MarkdownEditorSnapshot
	err    error
	onCall func(context.Context, string)
}

func (f *fakeSnapshotBuilder) CreateMarkdownSnapshot(
	ctx context.Context,
	content string,
) (core.MarkdownEditorSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return core.MarkdownEditorSnapshot{}, err
	}
	f.mu.Lock()
	f.calls = append(f.calls, content)
	hook := f.onCall
	result := f.result
	err := f.err
	rec := f.rec
	f.mu.Unlock()
	if rec != nil {
		rec.add("Snapshot:" + content)
	}
	if hook != nil {
		hook(ctx, content)
	}
	if err != nil {
		return core.MarkdownEditorSnapshot{}, err
	}
	result.Content = content
	return result, nil
}

type fakeCharLimitChecker struct {
	mu     sync.Mutex
	rec    *callRecorder
	calls  []core.CheckDocumentCharLimitParams
	result core.CheckDocumentCharLimitResult
	err    error
}

func (f *fakeCharLimitChecker) CheckDocumentCharLimit(
	ctx context.Context,
	params core.CheckDocumentCharLimitParams,
) (core.CheckDocumentCharLimitResult, error) {
	if err := ctx.Err(); err != nil {
		return core.CheckDocumentCharLimitResult{}, err
	}
	f.mu.Lock()
	f.calls = append(f.calls, params)
	result := f.result
	err := f.err
	rec := f.rec
	f.mu.Unlock()
	if rec != nil {
		rec.add("CharLimit")
	}
	if err != nil {
		return core.CheckDocumentCharLimitResult{}, err
	}
	return result, nil
}

type testEnv struct {
	rec                  *callRecorder
	ctx                  *app.DocumentWriteContext
	lookup               *fakeDocumentLookup
	writer               *fakeDocumentWriter
	room                 *fakeRoomWriter
	deleter              *fakeDocumentDeleter
	kb                   *fakeKnowledgeBaseAccess
	meta                 *fakeResourceMetaReader
	permissions          *fakeResourcePermissionWriter
	permissionRemover    *fakeResourcePermissionRemover
	workspacePermissions *fakeWorkspacePermissions
	contentAccess        *fakeContentAccess
	mentions             *fakeMentionNotifier
	scheduler            *fakeScheduler
	snapshot             *fakeSnapshotBuilder
	limit                *fakeCharLimitChecker
}

func newTestEnv(userID, workspaceID string) *testEnv {
	rec := &callRecorder{}
	env := &testEnv{rec: rec}
	env.lookup = &fakeDocumentLookup{
		rec:       rec,
		byID:      map[string]*app.DocumentRecord{},
		bySlug:    map[string]*app.DocumentRecord{},
		ancestors: map[string]bool{},
	}
	env.writer = &fakeDocumentWriter{rec: rec}
	env.room = &fakeRoomWriter{rec: rec}
	env.deleter = &fakeDocumentDeleter{rec: rec}
	env.kb = &fakeKnowledgeBaseAccess{rec: rec}
	env.meta = &fakeResourceMetaReader{rec: rec, metas: map[string]*app.ResourceMeta{}}
	env.permissions = &fakeResourcePermissionWriter{rec: rec}
	env.permissionRemover = &fakeResourcePermissionRemover{rec: rec}
	env.workspacePermissions = &fakeWorkspacePermissions{rec: rec, perms: map[string][]string{}}
	env.contentAccess = &fakeContentAccess{rec: rec, canView: map[string]bool{}}
	env.mentions = &fakeMentionNotifier{rec: rec}
	env.scheduler = &fakeScheduler{rec: rec}
	env.snapshot = &fakeSnapshotBuilder{
		rec:    rec,
		result: core.MarkdownEditorSnapshot{EditorData: map[string]any{"root": map[string]any{}}},
	}
	env.limit = &fakeCharLimitChecker{rec: rec, result: core.CheckDocumentCharLimitResult{Allowed: true}}
	env.ctx = &app.DocumentWriteContext{
		Actor:                    app.Actor{UserID: userID, WorkspaceID: workspaceID},
		Documents:                env.lookup,
		DocumentWriter:           env.writer,
		RoomWriter:               env.room,
		DocumentDeleter:          env.deleter,
		KnowledgeBaseAccess:      env.kb,
		ResourceMeta:             env.meta,
		ResourcePermissions:      env.permissions,
		ResourcePermissionRemove: env.permissionRemover,
		WorkspacePermissions:     env.workspacePermissions,
		DocumentContentAccess:    env.contentAccess,
		MentionNotifier:          env.mentions,
		SnapshotBuilder:          env.snapshot,
		CharLimitChecker:         env.limit,
	}
	return env
}

func strPtr(value string) *string { return &value }

func boolPtr(value bool) *bool { return &value }

func assertStringPtrEqual(t *testing.T, label string, got *string, want string) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s = nil, want %q", label, want)
	}
	if *got != want {
		t.Fatalf("%s = %q, want %q", label, *got, want)
	}
}

func requireNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func requireErrorKind(t *testing.T, err error, want app.ErrorKind) *app.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error kind %s, got nil", want)
	}
	appErr, ok := app.AsError(err)
	if !ok {
		t.Fatalf("error %T is not *app.Error: %v", err, err)
	}
	if appErr.Kind() != want {
		t.Fatalf("error kind = %s, want %s (message=%q)", appErr.Kind(), want, appErr.Message())
	}
	return appErr
}

type coreLookupAdapter struct {
	lookup *fakeDocumentLookup
}

func (a coreLookupAdapter) FindByID(
	ctx context.Context,
	id string,
) (*core.DocumentParentRecord, error) {
	record, err := a.lookup.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, nil
	}
	return &core.DocumentParentRecord{
		ID:              record.ID,
		FileType:        record.FileType,
		KnowledgeBaseID: record.KnowledgeBaseID,
	}, nil
}

func (a coreLookupAdapter) IsAncestorOf(
	ctx context.Context,
	ancestorID string,
	nodeID string,
) (bool, error) {
	return a.lookup.IsAncestorOf(ctx, ancestorID, nodeID)
}
