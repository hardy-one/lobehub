package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// ThreadService orchestrates the conversation Thread operations over the
// ThreadRepository port. Enum validation and the baseline default active status
// happen here using core rules before the port is called; the store repeats the
// same checks so direct store use stays safe.
type ThreadService struct {
	repo ThreadRepository
}

// NewThreadService builds a service over the injected repository port.
func NewThreadService(repo ThreadRepository) *ThreadService {
	return &ThreadService{repo: repo}
}

func (s *ThreadService) repository() (ThreadRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

func prepareCreateThreadInput(input store.CreateThreadInput) (store.CreateThreadInput, error) {
	if !core.IsValidThreadType(input.Type) {
		return store.CreateThreadInput{}, fmt.Errorf("%w: thread type is not known", store.ErrInvalidInput)
	}
	if strings.TrimSpace(input.TopicID) == "" {
		return store.CreateThreadInput{}, fmt.Errorf("%w: topic id is required", store.ErrInvalidInput)
	}
	status, ok := core.DefaultThreadStatus(input.Status)
	if !ok {
		return store.CreateThreadInput{}, fmt.Errorf("%w: thread status is not known", store.ErrInvalidInput)
	}
	input.Status = &status
	return input, nil
}

// Create validates the input and inserts the thread through the repository.
func (s *ThreadService) Create(
	ctx context.Context,
	input store.CreateThreadInput,
) (*store.ThreadRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	prepared, err := prepareCreateThreadInput(input)
	if err != nil {
		return nil, err
	}
	return repo.Create(ctx, prepared)
}

func (s *ThreadService) FindByID(ctx context.Context, id string) (*store.ThreadRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindByID(ctx, id)
}

func (s *ThreadService) Query(
	ctx context.Context,
	params store.QueryThreadsParams,
) (store.QueryThreadsResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryThreadsResult{}, err
	}
	for _, value := range params.Types {
		if !core.IsValidThreadType(value) {
			return store.QueryThreadsResult{}, fmt.Errorf("%w: thread type is not known", store.ErrInvalidInput)
		}
	}
	for _, value := range params.Statuses {
		if !core.IsValidThreadStatus(value) {
			return store.QueryThreadsResult{}, fmt.Errorf("%w: thread status is not known", store.ErrInvalidInput)
		}
	}
	return repo.Query(ctx, params)
}

func (s *ThreadService) Update(
	ctx context.Context,
	id string,
	patch store.ThreadUpdate,
) (*store.ThreadRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	if patch.Type.Set {
		if patch.Type.Value == nil || !core.IsValidThreadType(*patch.Type.Value) {
			return nil, fmt.Errorf("%w: thread type is not known", store.ErrInvalidInput)
		}
	}
	if patch.Status.Set && patch.Status.Value != nil && !core.IsValidThreadStatus(*patch.Status.Value) {
		return nil, fmt.Errorf("%w: thread status is not known", store.ErrInvalidInput)
	}
	return repo.Update(ctx, id, patch)
}

func (s *ThreadService) Delete(ctx context.Context, id string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.Delete(ctx, id)
}

func (s *ThreadService) DeleteAll(ctx context.Context) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.DeleteAll(ctx)
}
