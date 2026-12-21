package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

type unifiedFakeRepo struct {
	roots             []*store.TrashItemRecord
	manageable        map[string]bool
	children          map[string][]*store.TrashItemRecord
	rootByResource    map[string]*store.TrashItemRecord
	restoreErrors     map[string]error
	purgeErrors       map[string]error
	emptyAccessErr    error
	candidateRoots    []*store.TrashItemRecord
	restoreCalls      [][]string
	purgeCalls        [][]string
	removedRoots      []string
	trashResourceCall []store.TrashResourceSpec
	expiredRoots      []*store.TrashItemRecord
	pruned            int64
	pruneErr          error
	lastSweepLimit    int
	delay             time.Duration
}

func (f *unifiedFakeRepo) List(context.Context, store.TrashListParams) (store.TrashListResult, error) {
	return store.TrashListResult{}, nil
}

func (f *unifiedFakeRepo) CountByType(context.Context, []string, string) (map[string]int64, error) {
	return map[string]int64{}, nil
}

func (f *unifiedFakeRepo) Restore(_ context.Context, ids []string) ([]*store.TrashItemRecord, error) {
	f.restoreCalls = append(f.restoreCalls, append([]string(nil), ids...))
	if len(ids) == 1 {
		if err := f.restoreErrors[ids[0]]; err != nil {
			return nil, err
		}
	}
	out := make([]*store.TrashItemRecord, 0, len(ids))
	for _, id := range ids {
		if root := f.rootByID(id); root != nil {
			out = append(out, root)
		}
	}
	return out, nil
}

func (f *unifiedFakeRepo) Purge(_ context.Context, ids []string) (store.TrashPurgeResult, error) {
	f.purgeCalls = append(f.purgeCalls, append([]string(nil), ids...))
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	result := store.TrashPurgeResult{}
	for _, id := range ids {
		if err := f.purgeErrors[id]; err != nil {
			return store.TrashPurgeResult{}, err
		}
		root := f.rootByID(id)
		if root != nil {
			result.RemovedItemIDs = append(result.RemovedItemIDs, root.ID)
			result.RemovedResourceIDs = append(result.RemovedResourceIDs, root.ResourceID)
		}
	}
	return result, nil
}

func (f *unifiedFakeRepo) Empty(context.Context, store.EmptyTrashParams) (store.EmptyTrashResult, error) {
	return store.EmptyTrashResult{}, nil
}

func (f *unifiedFakeRepo) TrashResources(_ context.Context, resources []store.TrashResourceSpec) ([]*store.TrashItemRecord, error) {
	f.trashResourceCall = append(f.trashResourceCall, resources...)
	out := make([]*store.TrashItemRecord, 0, len(resources))
	for _, resource := range resources {
		if root := f.rootByResource[resource.ResourceType+"\x00"+resource.ResourceID]; root != nil {
			out = append(out, root)
		}
	}
	return out, nil
}

func (f *unifiedFakeRepo) FindRootsInScope(_ context.Context, ids []string) ([]*store.TrashItemRecord, error) {
	out := make([]*store.TrashItemRecord, 0, len(ids))
	for _, id := range ids {
		if root := f.rootByID(id); root != nil {
			out = append(out, root)
		}
	}
	return out, nil
}

func (f *unifiedFakeRepo) FindPrivateRootIDs(context.Context, []string) (map[string]bool, error) {
	return map[string]bool{}, nil
}

func (f *unifiedFakeRepo) FindManageableRootIDs(_ context.Context, ids []string) (map[string]bool, error) {
	if f.manageable != nil {
		return f.manageable, nil
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

func (f *unifiedFakeRepo) FindChildrenByRootID(_ context.Context, rootID string) ([]*store.TrashItemRecord, error) {
	return f.children[rootID], nil
}

func (f *unifiedFakeRepo) FindRootByResource(_ context.Context, resourceType, resourceID string) (*store.TrashItemRecord, error) {
	return f.rootByResource[resourceType+"\x00"+resourceID], nil
}

func (f *unifiedFakeRepo) RemoveRootByID(_ context.Context, itemID string) error {
	f.removedRoots = append(f.removedRoots, itemID)
	if f.rootByResource != nil {
		for key, root := range f.rootByResource {
			if root.ID == itemID {
				delete(f.rootByResource, key)
			}
		}
	}
	return nil
}

func (f *unifiedFakeRepo) CheckEmptyAccess(context.Context, string) error {
	return f.emptyAccessErr
}

func (f *unifiedFakeRepo) ListRootCandidates(
	context.Context,
	[]string,
	string,
	bool,
	int,
) ([]*store.TrashItemRecord, error) {
	return f.candidateRoots, nil
}

func (f *unifiedFakeRepo) rootByID(id string) *store.TrashItemRecord {
	for _, root := range f.roots {
		if root.ID == id {
			return root
		}
	}
	if f.rootByResource != nil {
		for _, root := range f.rootByResource {
			if root.ID == id {
				return root
			}
		}
	}
	return nil
}

func (f *unifiedFakeRepo) ListExpiredRoots(
	_ context.Context,
	_ time.Time,
	limit int,
	_ []string,
) ([]*store.TrashItemRecord, error) {
	f.lastSweepLimit = limit
	return f.expiredRoots, nil
}

func (f *unifiedFakeRepo) PruneOrphans(context.Context, []string) (int64, error) {
	return f.pruned, f.pruneErr
}

type fakeTrashPort struct {
	types         []string
	trashCalls    [][]conversation.TrashResourceRef
	restoreCalls  []string
	purgeCalls    []string
	restoreErrors map[string]error
	purgeErrors   map[string]error
	attempts      map[string]int
	childrenSeen  map[string][]conversation.TrashChild
}

func newFakeTrashPort(types ...string) *fakeTrashPort {
	return &fakeTrashPort{
		types:         types,
		restoreErrors: map[string]error{},
		purgeErrors:   map[string]error{},
		attempts:      map[string]int{},
		childrenSeen:  map[string][]conversation.TrashChild{},
	}
}

func (p *fakeTrashPort) Supports(resourceType string) bool {
	for _, candidate := range p.types {
		if candidate == resourceType {
			return true
		}
	}
	return false
}

func (p *fakeTrashPort) TrashResources(_ context.Context, resources []conversation.TrashResourceRef) error {
	p.trashCalls = append(p.trashCalls, append([]conversation.TrashResourceRef(nil), resources...))
	return nil
}

func (p *fakeTrashPort) RestoreRoot(_ context.Context, root conversation.TrashRoot) error {
	p.attempts[root.ResourceID]++
	p.restoreCalls = append(p.restoreCalls, root.ResourceID)
	if err := p.restoreErrors[root.ResourceID]; err != nil {
		if errors.Is(err, conversation.ErrTrashParentTrashed) && p.attempts[root.ResourceID] > 1 {
			return nil
		}
		return err
	}
	return nil
}

func (p *fakeTrashPort) PurgeRoot(
	_ context.Context,
	root conversation.TrashRoot,
	children []conversation.TrashChild,
) error {
	p.purgeCalls = append(p.purgeCalls, root.ResourceID)
	p.childrenSeen[root.ResourceID] = children
	return p.purgeErrors[root.ResourceID]
}

func TestTrashServiceUnifiedRestoreDependenciesAndPartialFailures(t *testing.T) {
	ctx := context.Background()
	docItem := &store.TrashItemRecord{ID: "11111111-1111-4111-8111-111111111111", ResourceType: core.TrashResourceTypeDocument, ResourceID: "doc_1"}
	topicItem := &store.TrashItemRecord{ID: "22222222-2222-4222-8222-222222222222", ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_1"}
	unknownID := "33333333-3333-4333-8333-333333333333"
	port := newFakeTrashPort(core.TrashResourceTypeDocument)
	port.restoreErrors["doc_1"] = conversation.ErrTrashParentTrashed
	repo := &unifiedFakeRepo{roots: []*store.TrashItemRecord{docItem, topicItem}}
	service := NewTrashService(repo, WithTrashPort(port))
	if types := service.SupportedTypes(); len(types) != 6 || types[5] != core.TrashResourceTypeDocument {
		t.Fatalf("supported types with port = %#v", types)
	}
	if types := NewTrashService(repo).SupportedTypes(); len(types) != 5 {
		t.Fatalf("supported types without port = %#v", types)
	}

	outcome, err := service.Restore(ctx, []string{docItem.ID, unknownID, topicItem.ID})
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if len(outcome.Items) != 2 || outcome.Items[0].ID != docItem.ID || outcome.Items[1].ID != topicItem.ID {
		t.Fatalf("restored = %#v", outcome.Items)
	}
	if len(outcome.Failures) != 1 || outcome.Failures[0].ItemID != unknownID ||
		outcome.Failures[0].Code != TrashFailureNotFound {
		t.Fatalf("failures = %#v", outcome.Failures)
	}
	if port.attempts["doc_1"] != 2 {
		t.Fatalf("doc restore attempts = %d, want 2", port.attempts["doc_1"])
	}
	if len(repo.removedRoots) != 1 || repo.removedRoots[0] != docItem.ID {
		t.Fatalf("removed registry roots = %#v", repo.removedRoots)
	}
	if len(repo.restoreCalls) != 1 || repo.restoreCalls[0][0] != topicItem.ID {
		t.Fatalf("conversation restore calls = %#v", repo.restoreCalls)
	}

	// A permanently blocked port root reports parentTrashed in the outcome.
	blockedPort := newFakeTrashPort(core.TrashResourceTypeDocument)
	blockedPort.restoreErrors["doc_1"] = conversation.ErrTrashParentTrashed
	blockedService := NewTrashService(&unifiedFakeRepo{roots: []*store.TrashItemRecord{docItem}}, WithTrashPort(blockedPort))
	blocked, err := blockedService.Restore(ctx, []string{docItem.ID})
	if err != nil || len(blocked.Items) != 0 || len(blocked.Failures) != 1 ||
		blocked.Failures[0].Code != TrashFailureParentTrashed {
		t.Fatalf("blocked restore = %#v, %v", blocked, err)
	}

	// In-scope but unmanageable roots report permissionDenied.
	unmanageableRepo := &unifiedFakeRepo{
		roots:      []*store.TrashItemRecord{docItem},
		manageable: map[string]bool{docItem.ID: false},
	}
	denied, err := NewTrashService(unmanageableRepo, WithTrashPort(newFakeTrashPort(core.TrashResourceTypeDocument))).
		Restore(ctx, []string{docItem.ID})
	if err != nil || len(denied.Failures) != 1 || denied.Failures[0].Code != TrashFailurePermissionDenied {
		t.Fatalf("unmanageable restore = %#v, %v", denied, err)
	}
}

func TestTrashServiceUnifiedPurgeTrashResourcesAndEmpty(t *testing.T) {
	ctx := context.Background()
	topicItem := &store.TrashItemRecord{ID: "11111111-1111-4111-8111-111111111111", ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_1"}
	fileItem := &store.TrashItemRecord{ID: "22222222-2222-4222-8222-222222222222", ResourceType: core.TrashResourceTypeFile, ResourceID: "file_1"}
	child := &store.TrashItemRecord{ID: "33333333-3333-4333-8333-333333333333", ResourceType: core.TrashResourceTypeMessage, ResourceID: "msg_child"}
	port := newFakeTrashPort(core.TrashResourceTypeDocument, core.TrashResourceTypeFile)
	port.purgeErrors["file_1"] = conversation.ErrTrashPurgeBlocked
	repo := &unifiedFakeRepo{
		roots:    []*store.TrashItemRecord{topicItem, fileItem},
		children: map[string][]*store.TrashItemRecord{fileItem.ID: {child}},
	}
	service := NewTrashService(repo, WithTrashPort(port))

	outcome, err := service.Purge(ctx, []string{topicItem.ID, fileItem.ID})
	if err != nil {
		t.Fatalf("Purge: %v", err)
	}
	if len(outcome.Result.RemovedItemIDs) != 1 || outcome.Result.RemovedItemIDs[0] != topicItem.ID ||
		len(outcome.Failures) != 1 || outcome.Failures[0].Code != TrashFailureBlocked ||
		outcome.Failures[0].ItemID != fileItem.ID {
		t.Fatalf("purge outcome = %#v", outcome)
	}
	if len(port.childrenSeen["file_1"]) != 1 || port.childrenSeen["file_1"][0].ResourceID != "msg_child" {
		t.Fatalf("port children = %#v", port.childrenSeen)
	}
	if len(repo.removedRoots) != 0 {
		t.Fatalf("failed purge removed registry root: %#v", repo.removedRoots)
	}

	port.purgeErrors["file_1"] = nil
	repo.removedRoots = nil
	retry, err := service.Purge(ctx, []string{fileItem.ID})
	if err != nil || len(retry.Result.RemovedItemIDs) != 1 || len(retry.Failures) != 0 ||
		len(repo.removedRoots) != 1 || repo.removedRoots[0] != fileItem.ID {
		t.Fatalf("retry purge = %#v, removed=%#v, err=%v", retry, repo.removedRoots, err)
	}

	// TrashResources splits conversation and domain resources.
	docRoot := &store.TrashItemRecord{ID: "44444444-4444-4444-8444-444444444444", ResourceType: core.TrashResourceTypeDocument, ResourceID: "doc_1"}
	convRoot := &store.TrashItemRecord{ID: "55555555-5555-4555-8555-555555555555", ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_new"}
	trashRepo := &unifiedFakeRepo{
		rootByResource: map[string]*store.TrashItemRecord{
			"document\x00doc_1": docRoot,
			"topic\x00tpc_new":  convRoot,
		},
	}
	trashPort := newFakeTrashPort(core.TrashResourceTypeDocument)
	trashService := NewTrashService(trashRepo, WithTrashPort(trashPort))
	registered, err := trashService.TrashResources(ctx, []store.TrashResourceSpec{
		{ResourceType: core.TrashResourceTypeDocument, ResourceID: "doc_1"},
		{ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_new"},
	})
	if err != nil || len(registered.Items) != 2 ||
		registered.Items[0].ID != docRoot.ID || registered.Items[1].ID != convRoot.ID {
		t.Fatalf("TrashResources = %#v, %v", registered, err)
	}
	if len(trashRepo.trashResourceCall) != 1 || trashRepo.trashResourceCall[0].ResourceID != "tpc_new" {
		t.Fatalf("conversation trash specs = %#v", trashRepo.trashResourceCall)
	}
	if len(trashPort.trashCalls) != 1 || len(trashPort.trashCalls[0]) != 1 ||
		trashPort.trashCalls[0][0].ResourceID != "doc_1" {
		t.Fatalf("port trash specs = %#v", trashPort.trashCalls)
	}

	// Empty processes the candidate batch; a blocked root stops hasMore.
	emptyRepo := &unifiedFakeRepo{
		roots:          []*store.TrashItemRecord{topicItem, fileItem},
		candidateRoots: []*store.TrashItemRecord{topicItem, fileItem},
	}
	emptyPort := newFakeTrashPort(core.TrashResourceTypeFile)
	emptyPort.purgeErrors["file_1"] = conversation.ErrTrashPurgeBlocked
	emptyService := NewTrashService(emptyRepo, WithTrashPort(emptyPort))
	empty, err := emptyService.Empty(ctx, store.EmptyTrashParams{Limit: 2})
	if err != nil || empty.PurgedCount != 1 || len(empty.Failures) != 1 || empty.HasMore {
		t.Fatalf("Empty = %#v, %v", empty, err)
	}
}

func TestTrashSweepWorkerTickOrderingBudgetAndFailures(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	rootA := &store.TrashItemRecord{ID: "11111111-1111-4111-8111-111111111111", ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_a", UserID: "alice"}
	rootB := &store.TrashItemRecord{ID: "22222222-2222-4222-8222-222222222222", ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_b", UserID: "alice"}
	rootC := &store.TrashItemRecord{ID: "33333333-3333-4333-8333-333333333333", ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_c", UserID: "alice"}
	repo := &unifiedFakeRepo{
		roots:        []*store.TrashItemRecord{rootA, rootB, rootC},
		expiredRoots: []*store.TrashItemRecord{rootA, rootB, rootC},
		purgeErrors:  map[string]error{rootB.ID: store.ErrTrashPurgeBlocked},
		pruned:       7,
	}
	factory := &fakeSweepFactory{repo: repo}
	worker := NewTrashSweepWorker(
		repo, factory,
		WithSweepClock(func() time.Time { return now }),
		WithSweepLimit(2),
		WithSweepResourceTypes([]string{core.TrashResourceTypeTopic}),
	)
	result, err := worker.Tick(ctx)
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if result.Purged != 1 || result.Failed != 1 || result.Pruned != 7 || !result.HasMore {
		t.Fatalf("tick result = %#v", result)
	}
	if repo.lastSweepLimit != 3 {
		t.Fatalf("sweep limit passed = %d, want limit+1=3", repo.lastSweepLimit)
	}
	if len(factory.roots) != 2 || factory.roots[0] != rootA.ID || factory.roots[1] != rootB.ID {
		t.Fatalf("sweep attempted roots = %#v", factory.roots)
	}

	// Zero budget stops after the first successful purge.
	repo2 := &unifiedFakeRepo{
		roots:        []*store.TrashItemRecord{rootA, rootB, rootC},
		expiredRoots: []*store.TrashItemRecord{rootA, rootB, rootC},
		delay:        2 * time.Millisecond,
	}
	factory2 := &fakeSweepFactory{repo: repo2}
	budgetWorker := NewTrashSweepWorker(
		repo2, factory2,
		WithSweepClock(func() time.Time { return now }),
		WithSweepLimit(3),
		WithSweepTimeBudget(time.Millisecond),
	)
	budgetResult, err := budgetWorker.Tick(ctx)
	if err != nil || budgetResult.Purged != 1 || !budgetResult.HasMore || len(factory2.roots) != 1 {
		t.Fatalf("budget tick = %#v, roots=%#v, err=%v", budgetResult, factory2.roots, err)
	}

	// Prune error is propagated alongside the result.
	pruneErrRepo := &unifiedFakeRepo{pruneErr: errors.New("prune failed")}
	_, err = NewTrashSweepWorker(pruneErrRepo, &fakeSweepFactory{repo: pruneErrRepo}).Tick(ctx)
	if err == nil || err.Error() != "prune failed" {
		t.Fatalf("prune error = %v", err)
	}
}

type fakeSweepFactory struct {
	repo  *unifiedFakeRepo
	roots []string
}

func (f *fakeSweepFactory) ForRoot(root *store.TrashItemRecord) (*TrashService, error) {
	f.roots = append(f.roots, root.ID)
	return NewTrashService(f.repo), nil
}
