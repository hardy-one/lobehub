package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	// DefaultContactPageSize is used when a contact list omits page_size.
	DefaultContactPageSize = 50
)

// ContactStoreOptions configures a per-request ContactStore. UserID is the
// authenticated caller; WorkspaceID selects workspace scope (empty means
// personal scope where workspace_id IS NULL).
type ContactStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// ContactStore is the PostgreSQL store for public.user_contacts,
// public.user_contact_requests, public.user_contact_tags and
// public.user_contact_tag_assignments. Construct one per request so UserID and
// WorkspaceID never leak across requests.
type ContactStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewContactStore creates a per-request contact store. A nil db is accepted;
// every operation then returns ErrNilDB.
func NewContactStore(db *sql.DB, opts ContactStoreOptions) *ContactStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ContactStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

const contactColumns = `id::text, user_id, workspace_id, type, contact_user_id,
	agent_id, remark, description, to_json(phones)::text, metadata,
	accessed_at, created_at, updated_at`

// ContactRecord mirrors one row of public.user_contacts.
type ContactRecord struct {
	ID            string
	UserID        string
	WorkspaceID   *string
	Type          string
	ContactUserID *string
	AgentID       *string
	Remark        *string
	Description   *string
	Phones        []string
	Metadata      map[string]any
	AccessedAt    time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time

	// Read-only profile aggregation populated by hydration.
	UserProfile        *ContactUserProfileRecord
	AgentProfile       *ContactAgentProfileRecord
	AgentAvailable     bool
	ExternalOpenedToMe bool
}

// CreateContactInput is the writable payload for ContactStore.CreateContact.
// Ownership, id and timestamps are owned by the store.
type CreateContactInput struct {
	Type          string
	ContactUserID *string
	AgentID       *string
	Remark        *string
	Description   *string
	Phones        []string
	Metadata      map[string]any
	// AgentShare optionally names an Agent link share (id, slug or pasted
	// /a/<slug> URL) used when AgentID is empty or does not resolve directly.
	AgentShare *string
}

// ContactUpdate is the partial update payload for ContactStore.UpdateContact.
type ContactUpdate struct {
	Remark      Optional[*string]
	Description Optional[*string]
	Phones      Optional[[]string]
	Metadata    Optional[map[string]any]
}

// QueryContactsParams configures ContactStore.QueryContacts.
type QueryContactsParams struct {
	Type     *string
	TagID    *string
	Query    *string
	Current  int
	PageSize int
}

// QueryContactsResult is a paginated contact list.
type QueryContactsResult struct {
	Items []*ContactRecord
	Total int64
}

func scanContact(row rowScanner) (*ContactRecord, error) {
	var (
		rec         ContactRecord
		workspaceID sql.NullString
		contactUser sql.NullString
		agentID     sql.NullString
		remark      sql.NullString
		description sql.NullString
		phonesText  sql.NullString
		metadataRaw []byte
	)
	if err := row.Scan(&rec.ID, &rec.UserID, &workspaceID, &rec.Type, &contactUser,
		&agentID, &remark, &description, &phonesText, &metadataRaw,
		&rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return nil, err
	}
	phones, err := decodePhonesText(phonesText)
	if err != nil {
		return nil, err
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.ContactUserID = nullableString(contactUser)
	rec.AgentID = nullableString(agentID)
	rec.Remark = nullableString(remark)
	rec.Description = nullableString(description)
	rec.Phones = phones
	rec.Metadata = metadata
	return &rec, nil
}

func decodePhonesText(value sql.NullString) ([]string, error) {
	if !value.Valid || strings.TrimSpace(value.String) == "" || value.String == "null" {
		return nil, nil
	}
	var phones []string
	if err := json.Unmarshal([]byte(value.String), &phones); err != nil {
		return nil, fmt.Errorf("decode phones: %w", err)
	}
	if phones == nil {
		phones = []string{}
	}
	return phones, nil
}

func encodePhonesArg(phones []string) (any, error) {
	if phones == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(phones)
	if err != nil {
		return nil, fmt.Errorf("encode phones: %w", err)
	}
	return string(encoded), nil
}

// contactScopeSQL renders the personal/workspace boundary for table carrying
// workspace_id.
func (s *ContactStore) contactScopeSQL(b *queryBuilder, table string) string {
	prefix := ""
	if table != "" {
		prefix = table + "."
	}
	if s.workspaceID == "" {
		return "(" + prefix + "workspace_id IS NULL)"
	}
	return "(" + prefix + "workspace_id = " + b.add(s.workspaceID) + ")"
}

// contactOwnerScopeSQL requires user_id = caller and the scope boundary.
func (s *ContactStore) contactOwnerScopeSQL(b *queryBuilder, table string) string {
	prefix := ""
	if table != "" {
		prefix = table + "."
	}
	user := b.add(s.userID)
	return "(" + prefix + "user_id = " + user + " AND " + s.contactScopeSQL(b, table) + ")"
}

func (s *ContactStore) requireUser() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if s.userID == "" {
		return invalidInputError("contact store", "user id is required")
	}
	return nil
}

func (s *ContactStore) normalizePagination(op string, current, pageSize int) (int, int, error) {
	if pageSize == 0 {
		pageSize = DefaultContactPageSize
	}
	if current < 0 || pageSize < 0 {
		return 0, 0, invalidInputError(op, "negative pagination values")
	}
	offset := current * pageSize
	if offset < 0 {
		return 0, 0, invalidInputError(op, "pagination offset overflow")
	}
	return pageSize, offset, nil
}

const contactRequestColumns = `id::text, requester_id, addressee_id, workspace_id,
	message, source, status, responded_at, accessed_at, created_at, updated_at`

// ContactRequestRecord mirrors one row of public.user_contact_requests.
type ContactRequestRecord struct {
	ID          string
	RequesterID string
	AddresseeID string
	WorkspaceID *string
	Message     *string
	Source      map[string]any
	Status      string
	RespondedAt *time.Time
	AccessedAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// SendContactRequestInput is the writable payload for SendContactRequest.
type SendContactRequestInput struct {
	AddresseeID string
	Message     *string
	Source      map[string]any
}

// QueryContactRequestsParams configures ContactStore.QueryContactRequests.
type QueryContactRequestsParams struct {
	Direction string
	Status    *string
	Current   int
	PageSize  int
}

// QueryContactRequestsResult is a paginated request list.
type QueryContactRequestsResult struct {
	Items []*ContactRequestRecord
	Total int64
}

func scanContactRequest(row rowScanner) (*ContactRequestRecord, error) {
	var (
		rec         ContactRequestRecord
		workspaceID sql.NullString
		message     sql.NullString
		sourceRaw   []byte
		respondedAt sql.NullTime
	)
	if err := row.Scan(&rec.ID, &rec.RequesterID, &rec.AddresseeID, &workspaceID,
		&message, &sourceRaw, &rec.Status, &respondedAt,
		&rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return nil, err
	}
	source, err := decodeJSONObject(sourceRaw)
	if err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.Message = nullableString(message)
	rec.Source = source
	rec.RespondedAt = nullableTime(respondedAt)
	return &rec, nil
}

const contactTagColumns = `id::text, user_id, name, color, sort_order,
	accessed_at, created_at, updated_at`

// ContactTagRecord mirrors one row of public.user_contact_tags.
type ContactTagRecord struct {
	ID         string
	UserID     string
	Name       string
	Color      *string
	SortOrder  int
	AccessedAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// CreateContactTagInput is the writable payload for CreateContactTag.
type CreateContactTagInput struct {
	Name      string
	Color     *string
	SortOrder *int
}

// ContactTagUpdate is the partial update payload for ContactTag.
type ContactTagUpdate struct {
	Name      Optional[string]
	Color     Optional[*string]
	SortOrder Optional[int]
}

// ContactTagAssignmentRecord mirrors one row of
// public.user_contact_tag_assignments.
type ContactTagAssignmentRecord struct {
	ID         string
	TagID      string
	ContactID  string
	UserID     string
	AccessedAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func scanContactTag(row rowScanner) (*ContactTagRecord, error) {
	var (
		rec   ContactTagRecord
		color sql.NullString
	)
	if err := row.Scan(&rec.ID, &rec.UserID, &rec.Name, &color, &rec.SortOrder,
		&rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return nil, err
	}
	rec.Color = nullableString(color)
	return &rec, nil
}

const contactTagAssignmentColumns = `id::text, tag_id::text, contact_id::text,
	user_id, accessed_at, created_at, updated_at`

func scanContactTagAssignment(row rowScanner) (*ContactTagAssignmentRecord, error) {
	var rec ContactTagAssignmentRecord
	if err := row.Scan(&rec.ID, &rec.TagID, &rec.ContactID, &rec.UserID,
		&rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return nil, err
	}
	return &rec, nil
}
