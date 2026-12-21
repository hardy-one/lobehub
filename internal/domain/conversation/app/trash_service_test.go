package app

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

type fakeTrashRepository struct {
	listParams      store.TrashListParams
	countTypes      []string
	countVisibility string
	restoreIDs      []string
	purgeIDs        []string
	emptyParams     store.EmptyTrashParams
	trashResources  []store.TrashResourceSpec
	listResult      store.TrashListResult
	countResult     map[string]int64
	restoreResult   []*store.TrashItemRecord
	purgeResult     store.TrashPurgeResult
	emptyResult     store.EmptyTrashResult
	trashResult     []*store.TrashItemRecord
	scopeRoots      []*store.TrashItemRecord
	manageableIDs   map[string]bool
	children        []*store.TrashItemRecord
	rootByResource  map[string]*store.TrashItemRecord
	removedRootIDs  []string
}

func (f *fakeTrashRepository) List(_ context.Context, params store.TrashListParams) (store.TrashListResult, error) {
	f.listParams = params
	return f.listResult, nil
}

func (f *fakeTrashRepository) CountByType(_ context.Context, types []string, visibility string) (map[string]int64, error) {
	f.countTypes = types
	f.countVisibility = visibility
	return f.countResult, nil
}

func (f *fakeTrashRepository) Restore(_ context.Context, ids []string) ([]*store.TrashItemRecord, error) {
	f.restoreIDs = ids
	return f.restoreResult, nil
}

func (f *fakeTrashRepository) Purge(_ context.Context, ids []string) (store.TrashPurgeResult, error) {
	f.purgeIDs = ids
	return f.purgeResult, nil
}

func (f *fakeTrashRepository) Empty(_ context.Context, params store.EmptyTrashParams) (store.EmptyTrashResult, error) {
	f.emptyParams = params
	return f.emptyResult, nil
}

func (f *fakeTrashRepository) TrashResources(_ context.Context, resources []store.TrashResourceSpec) ([]*store.TrashItemRecord, error) {
	f.trashResources = resources
	return f.trashResult, nil
}

func (f *fakeTrashRepository) FindRootsInScope(_ context.Context, _ []string) ([]*store.TrashItemRecord, error) {
	return f.scopeRoots, nil
}

func (f *fakeTrashRepository) FindPrivateRootIDs(_ context.Context, _ []string) (map[string]bool, error) {
	return map[string]bool{}, nil
}

func (f *fakeTrashRepository) FindManageableRootIDs(_ context.Context, ids []string) (map[string]bool, error) {
	if f.manageableIDs != nil {
		return f.manageableIDs, nil
	}
	result := make(map[string]bool, len(ids))
	for _, id := range ids {
		result[id] = true
	}
	return result, nil
}

func (f *fakeTrashRepository) FindChildrenByRootID(_ context.Context, _ string) ([]*store.TrashItemRecord, error) {
	return f.children, nil
}

func (f *fakeTrashRepository) FindRootByResource(_ context.Context, resourceType, resourceID string) (*store.TrashItemRecord, error) {
	if f.rootByResource != nil {
		return f.rootByResource[resourceType+"\x00"+resourceID], nil
	}
	if len(f.trashResult) > 0 {
		return f.trashResult[0], nil
	}
	return nil, nil
}

func (f *fakeTrashRepository) RemoveRootByID(_ context.Context, itemID string) error {
	f.removedRootIDs = append(f.removedRootIDs, itemID)
	return nil
}

func (f *fakeTrashRepository) CheckEmptyAccess(_ context.Context, _ string) error {
	return nil
}

func (f *fakeTrashRepository) ListRootCandidates(
	_ context.Context,
	_ []string,
	_ string,
	_ bool,
	_ int,
) ([]*store.TrashItemRecord, error) {
	return f.scopeRoots, nil
}

func TestTrashServiceNilRepository(t *testing.T) {
	ctx := context.Background()
	svc := NewTrashService(nil)
	if _, err := svc.List(ctx, store.TrashListParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("List err = %v, want ErrNilDB", err)
	}
	if _, err := svc.CountByType(ctx, nil, ""); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("CountByType err = %v, want ErrNilDB", err)
	}
	if _, err := svc.Restore(ctx, []string{"id"}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("Restore err = %v, want ErrNilDB", err)
	}
	if _, err := svc.Purge(ctx, []string{"id"}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("Purge err = %v, want ErrNilDB", err)
	}
	if _, err := svc.Empty(ctx, store.EmptyTrashParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("Empty err = %v, want ErrNilDB", err)
	}
	if _, err := svc.TrashResources(ctx, []store.TrashResourceSpec{{ResourceType: core.TrashResourceTypeTopic, ResourceID: "t"}}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("TrashResources err = %v, want ErrNilDB", err)
	}
}

func TestTrashServiceListAndCountValidation(t *testing.T) {
	ctx := context.Background()
	repo := &fakeTrashRepository{listResult: store.TrashListResult{Total: 3}}
	svc := NewTrashService(repo)
	cursorAt := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)

	result, err := svc.List(ctx, store.TrashListParams{
		ResourceTypes: []string{" topic ", core.TrashResourceTypeMessage, core.TrashResourceTypeTopic},
		Cursor:        &store.TrashCursor{DeletedAt: cursorAt, ID: "id"},
		Limit:         20,
	})
	if err != nil || result.Total != 3 {
		t.Fatalf("List = %#v, %v", result, err)
	}
	if !reflect.DeepEqual(repo.listParams.ResourceTypes, []string{core.TrashResourceTypeTopic, core.TrashResourceTypeMessage}) {
		t.Fatalf("normalized list types = %#v", repo.listParams.ResourceTypes)
	}
	for _, params := range []store.TrashListParams{
		{Limit: -1},
		{Limit: store.MaxTrashListLimit + 1},
		{ResourceTypes: []string{"agent"}},
		{Cursor: &store.TrashCursor{DeletedAt: cursorAt}},
	} {
		if _, err := svc.List(ctx, params); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("List(%#v) err = %v, want ErrInvalidInput", params, err)
		}
	}

	repo.countResult = map[string]int64{core.TrashResourceTypeTopic: 2}
	counts, err := svc.CountByType(ctx, []string{" thread ", core.TrashResourceTypeThread}, "")
	if err != nil || counts[core.TrashResourceTypeTopic] != 2 {
		t.Fatalf("CountByType = %#v, %v", counts, err)
	}
	if !reflect.DeepEqual(repo.countTypes, []string{core.TrashResourceTypeThread}) {
		t.Fatalf("normalized count types = %#v", repo.countTypes)
	}
	if _, err := svc.CountByType(ctx, []string{"unknown"}, ""); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("CountByType unknown err = %v, want ErrInvalidInput", err)
	}
}

func TestTrashServiceBatchValidationAndPassThrough(t *testing.T) {
	ctx := context.Background()
	repo := &fakeTrashRepository{
		purgeResult: store.TrashPurgeResult{RemovedItemIDs: []string{"id-1"}},
		emptyResult: store.EmptyTrashResult{PurgedCount: 1},
		trashResult: []*store.TrashItemRecord{{ID: "item"}},
	}
	svc := NewTrashService(repo)

	if _, err := svc.Restore(ctx, nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Restore empty err = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.Purge(ctx, nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Purge empty err = %v, want ErrInvalidInput", err)
	}
	tooMany := make([]string, 201)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("id-%d", i)
	}
	if _, err := svc.Restore(ctx, tooMany); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Restore too many err = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.Purge(ctx, tooMany); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Purge too many err = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.Restore(ctx, []string{" id-1 ", "id-1", "id-2"}); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if !reflect.DeepEqual(repo.restoreIDs, []string{"id-1", "id-2"}) {
		t.Fatalf("restore ids = %#v", repo.restoreIDs)
	}
	if _, err := svc.Purge(ctx, []string{" id-1 ", "id-1"}); err != nil {
		t.Fatalf("Purge: %v", err)
	}
	if !reflect.DeepEqual(repo.purgeIDs, []string{"id-1"}) {
		t.Fatalf("purge ids = %#v", repo.purgeIDs)
	}

	for _, params := range []store.EmptyTrashParams{
		{Limit: -1},
		{Limit: 1001},
		{ResourceTypes: []string{"agent"}},
	} {
		if _, err := svc.Empty(ctx, params); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("Empty(%#v) err = %v, want ErrInvalidInput", params, err)
		}
	}
	if _, err := svc.Empty(ctx, store.EmptyTrashParams{
		ResourceTypes: []string{core.TrashResourceTypeTopic},
		ExpiredOnly:   true,
		Limit:         10,
	}); err != nil {
		t.Fatalf("Empty: %v", err)
	}
	if len(repo.emptyParams.ResourceTypes) != 1 || !repo.emptyParams.ExpiredOnly || repo.emptyParams.Limit != 10 {
		t.Fatalf("empty params = %#v", repo.emptyParams)
	}

	if _, err := svc.TrashResources(ctx, nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("TrashResources empty err = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.TrashResources(ctx, []store.TrashResourceSpec{{
		ResourceType: "agent", ResourceID: "a",
	}}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("TrashResources invalid type err = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.TrashResources(ctx, []store.TrashResourceSpec{{
		ResourceType: core.TrashResourceTypeTopic, ResourceID: " ",
	}}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("TrashResources blank id err = %v, want ErrInvalidInput", err)
	}
	tooManyResources := make([]store.TrashResourceSpec, 201)
	for i := range tooManyResources {
		tooManyResources[i] = store.TrashResourceSpec{
			ResourceType: core.TrashResourceTypeTopic, ResourceID: fmt.Sprintf("tpc_%d", i),
		}
	}
	if _, err := svc.TrashResources(ctx, tooManyResources); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("TrashResources too many err = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.TrashResources(ctx, []store.TrashResourceSpec{
		{ResourceType: " topic ", ResourceID: " tpc_1 "},
		{ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_1"},
		{ResourceType: core.TrashResourceTypeThread, ResourceID: "thd_1"},
	}); err != nil {
		t.Fatalf("TrashResources: %v", err)
	}
	wantResources := []store.TrashResourceSpec{
		{ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_1"},
		{ResourceType: core.TrashResourceTypeThread, ResourceID: "thd_1"},
	}
	if !reflect.DeepEqual(repo.trashResources, wantResources) {
		t.Fatalf("trash resources = %#v, want %#v", repo.trashResources, wantResources)
	}
}
