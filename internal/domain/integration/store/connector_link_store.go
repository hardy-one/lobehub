package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
)

const connectorLinkIDAlphabet = "1234567890abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

// SecretCodec encrypts and decrypts persisted connector OAuth accounts. It is
// satisfied by integration.SecretCipher and the platform keyvault adapter.
type SecretCodec interface {
	Encrypt(plaintext string) (string, error)
	Decrypt(ciphertext string) (string, error)
}

// ConnectorLinkStoreOptions configures a per-request ConnectorLinkStore.
type ConnectorLinkStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Cipher      SecretCodec
	Clock       func() time.Time
}

// ConnectorLinkRecord is the safe projection of one OAuth account stored in a
// connector's credentials column. Credentials are intentionally omitted; only
// the expiry timestamp derived from them is exposed.
type ConnectorLinkRecord struct {
	ID                 string
	ConnectorID        string
	UserID             string
	Name               string
	Status             string
	CreatedAt          time.Time
	TokenExpiresAt     *time.Time
	ExternalAccountID  *string
	Profile            map[string]any
	AuthorizedByAvatar *string
	AuthorizedByName   *string
}

// ConnectorLinkTargetMode mirrors ConnectorLinkTarget.
type ConnectorLinkTargetMode string

const (
	ConnectorLinkTargetNew      ConnectorLinkTargetMode = "new"
	ConnectorLinkTargetExisting ConnectorLinkTargetMode = "existing"
)

// ApplyConnectorAuthorizationInput is one completed OAuth authorization result.
type ApplyConnectorAuthorizationInput struct {
	AuthorizerID      string
	Target            ConnectorLinkTargetMode
	TargetLinkID      string
	Credentials       map[string]any
	ExternalAccountID *string
	Profile           map[string]any
}

// ConnectorLinkAuthorizationResult reports the stored account and outcome.
type ConnectorLinkAuthorizationResult struct {
	LinkID  string
	Outcome string
	Link    *ConnectorLinkRecord
}

// storedConnectorLink is the JSON shape persisted inside the encrypted
// credentials blob (ConnectorLinkRecord in packages/types/src/connector.ts).
type storedConnectorLink struct {
	ID                string         `json:"id"`
	Name              string         `json:"name"`
	UserID            string         `json:"userId"`
	Status            string         `json:"status"`
	CreatedAt         int64          `json:"createdAt"`
	Credentials       map[string]any `json:"credentials"`
	ExternalAccountID *string        `json:"externalAccountId,omitempty"`
	Profile           map[string]any `json:"profile,omitempty"`
}

type storedOAuthAccounts struct {
	Accounts []storedConnectorLink `json:"accounts"`
	Type     string                `json:"type"`
}

type connectorLinkRow struct {
	ID          string
	UserID      string
	Status      string
	CreatedAt   time.Time
	Credentials sql.NullString
}

// ConnectorLinkStore mirrors packages/database/src/models/connectorLink.ts.
// OAuth accounts live encrypted together in user_connectors.credentials; every
// change locks the connector row and rewrites the whole account list in one
// transaction. Credentials never appear in the returned records.
type ConnectorLinkStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	cipher      SecretCodec
	now         func() time.Time
}

// NewConnectorLinkStore creates a per-request OAuth account store.
func NewConnectorLinkStore(
	db *sql.DB,
	opts ConnectorLinkStoreOptions,
) *ConnectorLinkStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ConnectorLinkStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		cipher:      opts.Cipher,
		now:         now,
	}
}

func (s *ConnectorLinkStore) requireReady(op string, ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if s.cipher == nil {
		return ErrCipherUnavailable
	}
	if err := contextError(op, ctx); err != nil {
		return err
	}
	return nil
}

func (s *ConnectorLinkStore) linkScopeConditions(b *queryBuilder) []string {
	return connectorAccessScopeConditions(b, "", s.userID, s.workspaceID)
}

func stripIDToken(credentials map[string]any) map[string]any {
	if credentials == nil {
		return nil
	}
	stripped := make(map[string]any, len(credentials))
	for key, value := range credentials {
		if key == "idToken" {
			continue
		}
		stripped[key] = value
	}
	return stripped
}

func expiresAtMillis(credentials map[string]any) (int64, bool) {
	if credentials == nil {
		return 0, false
	}
	raw, ok := credentials["expiresAt"]
	if !ok || raw == nil {
		return 0, false
	}
	value, ok := numericToInt64(raw)
	if !ok {
		return 0, false
	}
	return value, true
}

func numericToInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return 0, false
		}
		return int64(typed), true
	case float32:
		return int64(typed), true
	case int:
		return int64(typed), true
	case int32:
		return int64(typed), true
	case int64:
		return typed, true
	case uint:
		return int64(typed), true
	case uint32:
		return int64(typed), true
	case uint64:
		return int64(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil {
			asFloat, floatErr := typed.Float64()
			if floatErr != nil {
				return 0, false
			}
			return int64(asFloat), true
		}
		return parsed, true
	default:
		return 0, false
	}
}

func (s *ConnectorLinkStore) decryptStored(
	ciphertext string,
	strict bool,
) (map[string]any, error) {
	if strings.TrimSpace(ciphertext) == "" {
		return nil, nil
	}
	plaintext, err := s.cipher.Decrypt(ciphertext)
	if err != nil {
		if strict {
			return nil, errors.New("integration/store: stored connector credentials are unreadable")
		}
		return nil, nil
	}
	var stored map[string]any
	if err := json.Unmarshal([]byte(plaintext), &stored); err != nil {
		if strict {
			return nil, errors.New("integration/store: stored connector credentials are unreadable")
		}
		return nil, nil
	}
	return stored, nil
}

func (s *ConnectorLinkStore) encryptStored(records []storedConnectorLink) (string, error) {
	payload := storedOAuthAccounts{Accounts: records, Type: "oauth2"}
	if payload.Accounts == nil {
		payload.Accounts = []storedConnectorLink{}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return s.cipher.Encrypt(string(raw))
}

func toStoredLinkRecords(row connectorLinkRow, stored map[string]any) []storedConnectorLink {
	if stored == nil {
		return nil
	}
	if storedType, _ := stored["type"].(string); storedType != "oauth2" {
		return nil
	}
	if rawAccounts, ok := stored["accounts"]; ok {
		encoded, err := json.Marshal(rawAccounts)
		if err != nil {
			return nil
		}
		var accounts []storedConnectorLink
		if err := json.Unmarshal(encoded, &accounts); err != nil {
			return nil
		}
		return accounts
	}
	status := core.ConnectorLinkStatusConnected
	if row.Status == core.ConnectorStatusError {
		status = core.ConnectorLinkStatusError
	}
	return []storedConnectorLink{{
		ID:          core.LegacyConnectorLinkID,
		Name:        "Default",
		UserID:      row.UserID,
		Status:      status,
		CreatedAt:   row.CreatedAt.UnixMilli(),
		Credentials: stripIDToken(stored),
	}}
}

func earliestLinkExpiry(records []storedConnectorLink) *time.Time {
	var found bool
	var min int64
	for _, record := range records {
		expiresAt, ok := expiresAtMillis(record.Credentials)
		if !ok {
			continue
		}
		if !found || expiresAt < min {
			min = expiresAt
			found = true
		}
	}
	if !found {
		return nil
	}
	value := time.UnixMilli(min).UTC()
	return &value
}

func linkRecordFromStored(connectorID string, record storedConnectorLink) *ConnectorLinkRecord {
	out := &ConnectorLinkRecord{
		ID:                record.ID,
		ConnectorID:       connectorID,
		UserID:            record.UserID,
		Name:              record.Name,
		Status:            record.Status,
		CreatedAt:         time.UnixMilli(record.CreatedAt).UTC(),
		ExternalAccountID: record.ExternalAccountID,
		Profile:           record.Profile,
	}
	if expiresAt, ok := expiresAtMillis(record.Credentials); ok && expiresAt != 0 {
		value := time.UnixMilli(expiresAt).UTC()
		out.TokenExpiresAt = &value
	}
	return out
}

func (s *ConnectorLinkStore) withLockedConnector(
	ctx context.Context,
	op, connectorID string,
	fn func(
		tx *sql.Tx,
		row connectorLinkRow,
		records []storedConnectorLink,
	) ([]storedConnectorLink, bool, error),
) error {
	if err := s.requireReady(op, ctx); err != nil {
		return err
	}
	normalized, err := normalizeID(connectorID)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	b := &queryBuilder{}
	conditions := s.linkScopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	var (
		row         connectorLinkRow
		workspaceID sql.NullString
	)
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT id::text, user_id, workspace_id, status, created_at, credentials
		FROM user_connectors
		WHERE %s
		LIMIT 1 FOR UPDATE`,
		strings.Join(conditions, " AND ")),
		b.args...,
	).Scan(&row.ID, &row.UserID, &workspaceID, &row.Status, &row.CreatedAt, &row.Credentials)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return mapDBError(op, ctx, err)
	}

	stored, err := s.decryptStored(row.Credentials.String, true)
	if err != nil {
		return err
	}
	records := toStoredLinkRecords(row, stored)
	next, write, err := fn(tx, row, records)
	if err != nil {
		return err
	}
	if write {
		var credentialArg any
		if len(next) > 0 {
			encrypted, err := s.encryptStored(next)
			if err != nil {
				return err
			}
			credentialArg = encrypted
		}
		expiry := earliestLinkExpiry(next)
		expiryArg := nullableTimeArg(expiry)
		updatedArg := s.now()
		if len(next) == 0 {
			_, err = tx.ExecContext(ctx, `
				UPDATE user_connectors
				SET credentials = $1, token_expires_at = $2, status = $3, updated_at = $4
				WHERE id = $5::uuid`,
				credentialArg, expiryArg, core.ConnectorStatusDisconnected, updatedArg, row.ID,
			)
		} else {
			_, err = tx.ExecContext(ctx, `
				UPDATE user_connectors
				SET credentials = $1, token_expires_at = $2, updated_at = $3
				WHERE id = $4::uuid`,
				credentialArg, expiryArg, updatedArg, row.ID,
			)
		}
		if err != nil {
			return mapDBError(op, ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

func (s *ConnectorLinkStore) listLinksForRow(
	connectorID string,
	row connectorLinkRow,
) []*ConnectorLinkRecord {
	stored, _ := s.decryptStored(row.Credentials.String, false)
	records := toStoredLinkRecords(row, stored)
	sort.SliceStable(records, func(i, j int) bool {
		return records[i].CreatedAt < records[j].CreatedAt
	})
	links := make([]*ConnectorLinkRecord, 0, len(records))
	for _, record := range records {
		links = append(links, linkRecordFromStored(connectorID, record))
	}
	return links
}

// ListByConnectorIDs mirrors listByConnectorIds: every account of the given
// connectors the caller may reach, ordered by input connector id then account
// creation time, enriched with authorizer display fields.
func (s *ConnectorLinkStore) ListByConnectorIDs(
	ctx context.Context,
	connectorIDs []string,
) ([]*ConnectorLinkRecord, error) {
	if err := s.requireReady("list connector links", ctx); err != nil {
		return nil, err
	}
	if len(connectorIDs) == 0 {
		return []*ConnectorLinkRecord{}, nil
	}
	order := make([]string, 0, len(connectorIDs))
	seen := make(map[string]struct{}, len(connectorIDs))
	for _, id := range connectorIDs {
		normalized, err := normalizeID(id)
		if err != nil {
			return nil, err
		}
		if _, ok := seen[normalized]; ok {
			continue
		}
		seen[normalized] = struct{}{}
		order = append(order, normalized)
	}

	b := &queryBuilder{}
	conditions := s.linkScopeConditions(b)
	conditions = append(conditions, inCondition(b, "id::text", order))
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id::text, user_id, status, created_at, credentials
		FROM user_connectors
		WHERE %s`,
		strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return nil, mapDBError("list connector links", ctx, err)
	}
	defer rows.Close()
	byID := make(map[string]connectorLinkRow, len(order))
	for rows.Next() {
		var row connectorLinkRow
		if err := rows.Scan(
			&row.ID, &row.UserID, &row.Status, &row.CreatedAt, &row.Credentials,
		); err != nil {
			return nil, mapDBError("list connector links", ctx, err)
		}
		byID[row.ID] = row
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("list connector links", ctx, err)
	}

	links := make([]*ConnectorLinkRecord, 0)
	for _, connectorID := range order {
		row, ok := byID[connectorID]
		if !ok {
			continue
		}
		links = append(links, s.listLinksForRow(connectorID, row)...)
	}
	if len(links) == 0 {
		return links, nil
	}

	authorizerIDs := make([]string, 0)
	authorizerSeen := make(map[string]struct{})
	for _, link := range links {
		if _, ok := authorizerSeen[link.UserID]; ok {
			continue
		}
		authorizerSeen[link.UserID] = struct{}{}
		authorizerIDs = append(authorizerIDs, link.UserID)
	}
	userBuilder := &queryBuilder{}
	userConditions := []string{inCondition(userBuilder, "id", authorizerIDs)}
	userRows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, avatar, COALESCE(full_name, username)
		FROM users WHERE %s`,
		strings.Join(userConditions, " AND ")),
		userBuilder.args...,
	)
	if err != nil {
		return nil, mapDBError("list connector link authorizers", ctx, err)
	}
	defer userRows.Close()
	type authorizer struct {
		avatar *string
		name   *string
	}
	authorizers := make(map[string]authorizer)
	for userRows.Next() {
		var (
			id     string
			avatar sql.NullString
			name   sql.NullString
		)
		if err := userRows.Scan(&id, &avatar, &name); err != nil {
			return nil, mapDBError("list connector link authorizers", ctx, err)
		}
		authorizers[id] = authorizer{
			avatar: nullableString(avatar),
			name:   nullableString(name),
		}
	}
	if err := userRows.Err(); err != nil {
		return nil, mapDBError("list connector link authorizers", ctx, err)
	}
	for _, link := range links {
		if author, ok := authorizers[link.UserID]; ok {
			link.AuthorizedByAvatar = author.avatar
			link.AuthorizedByName = author.name
		}
	}
	return links, nil
}

// FindByID mirrors findById: one account of one visible connector.
func (s *ConnectorLinkStore) FindByID(
	ctx context.Context,
	connectorID, linkID string,
) (*ConnectorLinkRecord, error) {
	links, err := s.ListByConnectorIDs(ctx, []string{connectorID})
	if err != nil {
		return nil, err
	}
	for _, link := range links {
		if link.ID == linkID {
			return link, nil
		}
	}
	return nil, ErrConnectorLinkNotFound
}

func generateConnectorLinkID() (string, error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	var builder strings.Builder
	builder.WriteString("lnk_")
	for _, value := range buf {
		builder.WriteByte(connectorLinkIDAlphabet[int(value)%len(connectorLinkIDAlphabet)])
	}
	return builder.String(), nil
}

// ApplyAuthorization mirrors applyAuthorization: store one completed OAuth
// authorization. An already-connected identity is refreshed in place; the
// targeted account is updated otherwise, or a new account is appended.
func (s *ConnectorLinkStore) ApplyAuthorization(
	ctx context.Context,
	connectorID string,
	input ApplyConnectorAuthorizationInput,
) (*ConnectorLinkAuthorizationResult, error) {
	if err := core.ValidateConnectorOAuthCredentials(input.Credentials); err != nil {
		return nil, invalidInputError("apply connector authorization", err.Error())
	}
	authorizerID := strings.TrimSpace(input.AuthorizerID)
	if authorizerID == "" {
		return nil, invalidInputError("apply connector authorization", "authorizer id is required")
	}
	if input.Target == "" {
		input.Target = ConnectorLinkTargetNew
	}
	if input.Target != ConnectorLinkTargetNew && input.Target != ConnectorLinkTargetExisting {
		return nil, invalidInputError("apply connector authorization", "target mode must be new or existing")
	}
	if input.Target == ConnectorLinkTargetExisting &&
		strings.TrimSpace(input.TargetLinkID) == "" {
		return nil, invalidInputError("apply connector authorization", "target link id is required")
	}

	var result *ConnectorLinkAuthorizationResult
	err := s.withLockedConnector(ctx, "apply connector authorization", connectorID,
		func(
			_ *sql.Tx,
			_ connectorLinkRow,
			records []storedConnectorLink,
		) ([]storedConnectorLink, bool, error) {
			requestedIndex := -1
			if input.Target == ConnectorLinkTargetExisting {
				for index, record := range records {
					if record.ID == input.TargetLinkID {
						requestedIndex = index
						break
					}
				}
				if requestedIndex < 0 {
					return nil, false, ErrConnectorLinkNotFound
				}
			}
			matchedIndex := -1
			if input.ExternalAccountID != nil && *input.ExternalAccountID != "" {
				for index, record := range records {
					if record.ExternalAccountID != nil &&
						*record.ExternalAccountID == *input.ExternalAccountID {
						matchedIndex = index
						break
					}
				}
			}
			currentIndex := requestedIndex
			if matchedIndex >= 0 {
				currentIndex = matchedIndex
			}
			displayName := core.DeriveConnectorLinkDisplayName(input.Profile)
			credentials := stripIDToken(input.Credentials)

			if currentIndex < 0 {
				linkID, err := generateConnectorLinkID()
				if err != nil {
					return nil, false, err
				}
				existingNames := make([]string, 0, len(records))
				for _, record := range records {
					existingNames = append(existingNames, record.Name)
				}
				created := storedConnectorLink{
					ID:                linkID,
					Name:              core.AllocateConnectorLinkName(existingNames, displayName),
					UserID:            authorizerID,
					Status:            core.ConnectorLinkStatusConnected,
					CreatedAt:         s.now().UnixMilli(),
					Credentials:       credentials,
					ExternalAccountID: input.ExternalAccountID,
					Profile:           input.Profile,
				}
				next := append(append([]storedConnectorLink{}, records...), created)
				result = &ConnectorLinkAuthorizationResult{
					LinkID:  linkID,
					Outcome: "created",
					Link:    linkRecordFromStored(connectorID, created),
				}
				return next, true, nil
			}

			current := records[currentIndex]
			name := current.Name
			if displayName != "" &&
				current.Name == core.DeriveConnectorLinkDisplayName(current.Profile) {
				otherNames := make([]string, 0, len(records)-1)
				for index, record := range records {
					if index != currentIndex {
						otherNames = append(otherNames, record.Name)
					}
				}
				name = core.AllocateConnectorLinkName(otherNames, displayName)
			}
			updated := storedConnectorLink{
				ID:                current.ID,
				Name:              name,
				UserID:            authorizerID,
				Status:            core.ConnectorLinkStatusConnected,
				CreatedAt:         current.CreatedAt,
				Credentials:       credentials,
				ExternalAccountID: input.ExternalAccountID,
				Profile:           input.Profile,
			}
			next := append([]storedConnectorLink{}, records...)
			next[currentIndex] = updated
			outcome := "matchedExisting"
			if currentIndex == requestedIndex {
				outcome = "reauthorized"
			}
			result = &ConnectorLinkAuthorizationResult{
				LinkID:  updated.ID,
				Outcome: outcome,
				Link:    linkRecordFromStored(connectorID, updated),
			}
			return next, true, nil
		})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// UpdateCredentials mirrors updateCredentials: replace one account's tokens
// and status. Missing accounts are left untouched and reported as found=false.
func (s *ConnectorLinkStore) UpdateCredentials(
	ctx context.Context,
	connectorID, linkID string,
	credentials map[string]any,
	status *string,
) (*ConnectorLinkRecord, bool, error) {
	if err := core.ValidateConnectorOAuthCredentials(credentials); err != nil {
		return nil, false, invalidInputError("update connector link credentials", err.Error())
	}
	nextStatus := core.ConnectorLinkStatusConnected
	if status != nil {
		nextStatus = *status
		if err := core.ValidateConnectorLinkStatus(nextStatus); err != nil {
			return nil, false, invalidInputError("update connector link credentials", err.Error())
		}
	}
	var (
		found bool
		link  *ConnectorLinkRecord
	)
	err := s.withLockedConnector(ctx, "update connector link credentials", connectorID,
		func(
			_ *sql.Tx,
			_ connectorLinkRow,
			records []storedConnectorLink,
		) ([]storedConnectorLink, bool, error) {
			for index, record := range records {
				if record.ID != linkID {
					continue
				}
				updated := record
				updated.Credentials = stripIDToken(credentials)
				updated.Status = nextStatus
				next := append([]storedConnectorLink{}, records...)
				next[index] = updated
				found = true
				link = linkRecordFromStored(connectorID, updated)
				return next, true, nil
			}
			return nil, false, nil
		})
	if err != nil {
		return nil, false, err
	}
	return link, found, nil
}

// UpdateStatus mirrors updateStatus: set one account's status only when changed.
func (s *ConnectorLinkStore) UpdateStatus(
	ctx context.Context,
	connectorID, linkID, status string,
) (*ConnectorLinkRecord, bool, error) {
	if err := core.ValidateConnectorLinkStatus(status); err != nil {
		return nil, false, invalidInputError("update connector link status", err.Error())
	}
	var (
		found bool
		link  *ConnectorLinkRecord
	)
	err := s.withLockedConnector(ctx, "update connector link status", connectorID,
		func(
			_ *sql.Tx,
			_ connectorLinkRow,
			records []storedConnectorLink,
		) ([]storedConnectorLink, bool, error) {
			for index, record := range records {
				if record.ID != linkID {
					continue
				}
				updated := record
				found = true
				if record.Status == status {
					link = linkRecordFromStored(connectorID, record)
					return nil, false, nil
				}
				updated.Status = status
				next := append([]storedConnectorLink{}, records...)
				next[index] = updated
				link = linkRecordFromStored(connectorID, updated)
				return next, true, nil
			}
			return nil, false, nil
		})
	if err != nil {
		return nil, false, err
	}
	return link, found, nil
}

// Rename mirrors rename: unique display name per connector, 1–64 characters.
func (s *ConnectorLinkStore) Rename(
	ctx context.Context,
	connectorID, linkID, name string,
) (*ConnectorLinkRecord, error) {
	if err := core.ValidateConnectorLinkName(name); err != nil {
		return nil, invalidInputError("rename connector link", err.Error())
	}
	trimmed := strings.TrimSpace(name)
	var link *ConnectorLinkRecord
	err := s.withLockedConnector(ctx, "rename connector link", connectorID,
		func(
			_ *sql.Tx,
			_ connectorLinkRow,
			records []storedConnectorLink,
		) ([]storedConnectorLink, bool, error) {
			target := -1
			for index, record := range records {
				if record.ID == linkID {
					target = index
					break
				}
			}
			if target < 0 {
				return nil, false, ErrConnectorLinkNotFound
			}
			for index, record := range records {
				if index != target && record.Name == trimmed {
					return nil, false, ErrConnectorLinkNameTaken
				}
			}
			updated := records[target]
			updated.Name = trimmed
			next := append([]storedConnectorLink{}, records...)
			next[target] = updated
			link = linkRecordFromStored(connectorID, updated)
			return next, true, nil
		})
	if err != nil {
		return nil, err
	}
	return link, nil
}

// Remove mirrors remove: drop one account; when the last account goes, its
// connector's credentials are cleared, token expiry removed and status reset
// to disconnected.
func (s *ConnectorLinkStore) Remove(
	ctx context.Context,
	connectorID, linkID string,
) (int, bool, error) {
	var (
		remaining int
		removed   bool
	)
	err := s.withLockedConnector(ctx, "remove connector link", connectorID,
		func(
			_ *sql.Tx,
			_ connectorLinkRow,
			records []storedConnectorLink,
		) ([]storedConnectorLink, bool, error) {
			next := make([]storedConnectorLink, 0, len(records))
			for _, record := range records {
				if record.ID == linkID {
					removed = true
					continue
				}
				next = append(next, record)
			}
			if !removed {
				return nil, false, nil
			}
			remaining = len(next)
			return next, true, nil
		})
	if err != nil {
		return 0, false, err
	}
	return remaining, removed, nil
}

// RemoveAll mirrors removing every OAuth account at once: static credentials
// are left untouched because they read as no accounts.
func (s *ConnectorLinkStore) RemoveAll(
	ctx context.Context,
	connectorID string,
) (int, error) {
	removed := 0
	err := s.withLockedConnector(ctx, "revoke connector OAuth accounts", connectorID,
		func(
			_ *sql.Tx,
			_ connectorLinkRow,
			records []storedConnectorLink,
		) ([]storedConnectorLink, bool, error) {
			if len(records) == 0 {
				return nil, false, nil
			}
			removed = len(records)
			return []storedConnectorLink{}, true, nil
		})
	if err != nil {
		return 0, err
	}
	return removed, nil
}
