package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// ContactService orchestrates the address book, friend requests and personal
// contact tags over the injected persistence port. The PostgreSQL store owns
// scope, ownership and schema constraints; this layer exposes the service
// entry points shared by API callers.
type ContactService struct {
	repo ContactRepository
}

// NewContactService builds a service over the injected repository port.
func NewContactService(repo ContactRepository) *ContactService {
	return &ContactService{repo: repo}
}

func (s *ContactService) repository() (ContactRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

func (s *ContactService) CreateContact(ctx context.Context, input store.CreateContactInput) (*store.ContactRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.CreateContact(ctx, input)
}

func (s *ContactService) FindContact(ctx context.Context, contactID string) (*store.ContactRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindContact(ctx, contactID)
}

func (s *ContactService) QueryContacts(ctx context.Context, params store.QueryContactsParams) (store.QueryContactsResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryContactsResult{}, err
	}
	return repo.QueryContacts(ctx, params)
}

func (s *ContactService) UpdateContact(ctx context.Context, contactID string, patch store.ContactUpdate) (*store.ContactRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.UpdateContact(ctx, contactID, patch)
}

func (s *ContactService) DeleteContact(ctx context.Context, contactID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.DeleteContact(ctx, contactID)
}

func (s *ContactService) ScopeRole(ctx context.Context) (string, string, error) {
	repo, err := s.repository()
	if err != nil {
		return "", "", err
	}
	return repo.ScopeRole(ctx)
}

func (s *ContactService) ListAddressBook(ctx context.Context) ([]*store.AddressBookItemRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.ListAddressBook(ctx)
}

func (s *ContactService) SearchContacts(ctx context.Context, query string) ([]*store.ContactSearchResultRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.SearchContacts(ctx, query)
}

func (s *ContactService) ContactRelation(ctx context.Context, userID string) (string, error) {
	repo, err := s.repository()
	if err != nil {
		return "", err
	}
	return repo.ContactRelation(ctx, userID)
}

func (s *ContactService) ListPeople(ctx context.Context, limit int, query *string) (store.ListPeopleResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.ListPeopleResult{}, err
	}
	return repo.ListPeople(ctx, limit, query)
}

func (s *ContactService) ContactProfile(ctx context.Context, userID string) (*store.ContactProfileRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.ContactProfile(ctx, userID)
}

func (s *ContactService) ResolveAgentShare(ctx context.Context, share string) (*store.ContactAgentProfileRecord, string, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, "", err
	}
	return repo.ResolveAgentShare(ctx, share)
}

func (s *ContactService) ListExternalWorkspaces(ctx context.Context) ([]*store.ContactWorkspaceRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.ListExternalWorkspaces(ctx)
}

func (s *ContactService) OpenToExternal(ctx context.Context, externalUserID string) error {
	repo, err := s.repository()
	if err != nil {
		return err
	}
	return repo.OpenToExternal(ctx, externalUserID)
}

func (s *ContactService) RemoveExternal(ctx context.Context, externalUserID string) error {
	repo, err := s.repository()
	if err != nil {
		return err
	}
	return repo.RemoveExternal(ctx, externalUserID)
}

func (s *ContactService) SendContactRequest(ctx context.Context, input store.SendContactRequestInput) (*store.ContactRequestRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.SendContactRequest(ctx, input)
}

func (s *ContactService) FindContactRequest(ctx context.Context, requestID string) (*store.ContactRequestRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindContactRequest(ctx, requestID)
}

func (s *ContactService) QueryContactRequests(ctx context.Context, params store.QueryContactRequestsParams) (store.QueryContactRequestsResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryContactRequestsResult{}, err
	}
	return repo.QueryContactRequests(ctx, params)
}

func (s *ContactService) AcceptContactRequest(ctx context.Context, requestID string) (*store.ContactRequestRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.AcceptContactRequest(ctx, requestID)
}

func (s *ContactService) DeclineContactRequest(ctx context.Context, requestID string) (*store.ContactRequestRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.DeclineContactRequest(ctx, requestID)
}

func (s *ContactService) CancelContactRequest(ctx context.Context, requestID string) (*store.ContactRequestRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.CancelContactRequest(ctx, requestID)
}

func (s *ContactService) CreateContactTag(ctx context.Context, input store.CreateContactTagInput) (*store.ContactTagRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.CreateContactTag(ctx, input)
}

func (s *ContactService) FindContactTag(ctx context.Context, tagID string) (*store.ContactTagRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.FindContactTag(ctx, tagID)
}

func (s *ContactService) QueryContactTags(ctx context.Context, current, pageSize int) ([]*store.ContactTagRecord, int64, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, 0, err
	}
	return repo.QueryContactTags(ctx, current, pageSize)
}

func (s *ContactService) UpdateContactTag(ctx context.Context, tagID string, patch store.ContactTagUpdate) (*store.ContactTagRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.UpdateContactTag(ctx, tagID, patch)
}

func (s *ContactService) DeleteContactTag(ctx context.Context, tagID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.DeleteContactTag(ctx, tagID)
}

func (s *ContactService) AssignContactTag(ctx context.Context, tagID, contactID string) (*store.ContactTagAssignmentRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.AssignContactTag(ctx, tagID, contactID)
}

func (s *ContactService) UnassignContactTag(ctx context.Context, tagID, contactID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.UnassignContactTag(ctx, tagID, contactID)
}

func (s *ContactService) ListTagsForContact(ctx context.Context, contactID string) ([]*store.ContactTagRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.ListTagsForContact(ctx, contactID)
}

func (s *ContactService) ListTagContacts(ctx context.Context, tagID string, current, pageSize int) (store.QueryContactsResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.QueryContactsResult{}, err
	}
	return repo.ListTagContacts(ctx, tagID, current, pageSize)
}
