package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// GetPersona returns the latest persona document for one profile, or
// (nil, nil) when none exists.
func (s *UserMemoryStore) GetPersona(
	ctx context.Context,
	profile string,
) (*UserPersonaDocumentRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	profile = core.NormalizePersonaProfile(profile)
	query := fmt.Sprintf(
		`SELECT %s
		 FROM user_memory_persona_documents p
		 WHERE p.user_id = $1 AND p.profile = $2
		 ORDER BY p.version DESC, p.updated_at DESC
		 LIMIT 1`,
		userPersonaDocumentColumns("p"),
	)
	rec, err := scanPersonaDocument(s.db.QueryRowContext(ctx, query, s.userID, profile))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapWriteError("find persona", ctx, err)
	}
	return rec, nil
}

// ListPersonaVersions returns persona history versions newest-first.
func (s *UserMemoryStore) ListPersonaVersions(
	ctx context.Context,
	limit int,
	profile string,
) ([]*UserPersonaDocumentHistoryRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	profile = core.NormalizePersonaProfile(profile)
	if limit <= 0 {
		limit = 50
	}
	query := fmt.Sprintf(
		`SELECT %s
		 FROM user_memory_persona_document_histories h
		 WHERE h.user_id = $1 AND h.profile = $2
		 ORDER BY h.created_at DESC, h.next_version DESC
		 LIMIT $3`,
		userPersonaHistoryColumns("h"),
	)
	rows, err := s.db.QueryContext(ctx, query, s.userID, profile, limit)
	if err != nil {
		return nil, mapWriteError("list persona versions", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]*UserPersonaDocumentHistoryRecord, 0)
	for rows.Next() {
		record, scanErr := scanPersonaHistory(rows)
		if scanErr != nil {
			return nil, mapWriteError("scan persona version", ctx, scanErr)
		}
		items = append(items, record)
	}
	if err := rows.Err(); err != nil {
		return nil, mapWriteError("iterate persona versions", ctx, err)
	}
	return items, nil
}

// UpsertPersona mirrors UserPersonaModel.upsertPersona and its transaction
// helper, including per-user lock, version bump and optional history row.
func (s *UserMemoryStore) UpsertPersona(
	ctx context.Context,
	params UpsertPersonaParams,
) (*UserPersonaUpsertResult, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	var result *UserPersonaUpsertResult
	err := s.withUserMemoryTx(ctx, "upsert user persona", func(tx *sql.Tx) error {
		var err error
		result, err = s.upsertPersonaTx(ctx, tx, params)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// RestorePersonaVersion restores one history snapshot as a new persona version.
func (s *UserMemoryStore) RestorePersonaVersion(
	ctx context.Context,
	historyID string,
) (*UserPersonaDocumentRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	historyID = strings.TrimSpace(historyID)
	if historyID == "" {
		return nil, ErrPersonaVersionNotFound
	}

	var document *UserPersonaDocumentRecord
	err := s.withUserMemoryTx(ctx, "restore persona version", func(tx *sql.Tx) error {
		if err := lockUserPersonaOwner(ctx, tx, s.userID); err != nil {
			return err
		}
		var (
			snapshotPersona sql.NullString
			snapshotTagline sql.NullString
		)
		err := tx.QueryRowContext(
			ctx,
			`SELECT h.snapshot_persona, h.snapshot_tagline
			 FROM user_memory_persona_document_histories h
			 WHERE h.id = $1 AND h.user_id = $2 AND h.profile = 'default'
			 FOR UPDATE`,
			historyID,
			s.userID,
		).Scan(&snapshotPersona, &snapshotTagline)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrPersonaVersionNotFound
		}
		if err != nil {
			return mapWriteError("find persona version", ctx, err)
		}
		if !snapshotPersona.Valid {
			return ErrPersonaSnapshotMissing
		}

		restored := snapshotPersona.String
		result, err := s.upsertPersonaTx(ctx, tx, UpsertPersonaParams{
			EditedBy: "user",
			Persona:  restored,
			Snapshot: &restored,
			Tagline:  SetOptional(nullableStringPtr(snapshotTagline)),
		})
		if err != nil {
			return err
		}
		document = result.Document
		return nil
	})
	if err != nil {
		return nil, err
	}
	return document, nil
}

// DeletePersona deletes one persona document; history cascades.
func (s *UserMemoryStore) DeletePersona(
	ctx context.Context,
	profile string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	profile = core.NormalizePersonaProfile(profile)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapWriteError("begin delete persona transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	var deletedID string
	err = tx.QueryRowContext(
		ctx,
		`DELETE FROM user_memory_persona_documents WHERE user_id = $1 AND profile = $2 RETURNING id`,
		s.userID,
		profile,
	).Scan(&deletedID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapWriteError("delete persona", ctx, err)
	}
	if err := enqueueMemoryEntityIDsTx(
		ctx, tx, PersonaDocumentFtsOutboxEntity, []string{deletedID},
		queue.OutboxPriorityDestructive,
	); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, mapWriteError("commit delete persona", ctx, err)
	}
	return true, nil
}

func (s *UserMemoryStore) upsertPersonaTx(
	ctx context.Context,
	tx *sql.Tx,
	params UpsertPersonaParams,
) (*UserPersonaUpsertResult, error) {
	if err := lockUserPersonaOwner(ctx, tx, s.userID); err != nil {
		return nil, err
	}
	profile := core.NormalizePersonaProfile(params.Profile)

	existing, err := getPersonaForUpdate(ctx, tx, s.userID, profile)
	if err != nil {
		return nil, err
	}

	nextVersion := 1
	var existingMemoryIDs, existingSourceIDs []string
	var existingMetadata map[string]any
	var existingTagline *string
	var existingPersona *string
	if existing != nil {
		nextVersion = existing.Version + 1
		existingMemoryIDs = existing.MemoryIDs
		existingSourceIDs = existing.SourceIDs
		existingMetadata = existing.Metadata
		existingTagline = existing.Tagline
		existingPersona = existing.Persona
	}

	nextMemoryIDs := cloneStringSlice(existingMemoryIDs)
	if params.MemoryIDs.Set {
		nextMemoryIDs = cloneStringSlice(params.MemoryIDs.Value)
	}
	nextSourceIDs := cloneStringSlice(existingSourceIDs)
	if params.SourceIDs.Set {
		nextSourceIDs = cloneStringSlice(params.SourceIDs.Value)
	}
	nextMetadata := cloneAnyMap(existingMetadata)
	if params.Metadata.Set {
		nextMetadata = cloneAnyMap(params.Metadata.Value)
	}
	if len(params.MetadataPatch) > 0 {
		if nextMetadata == nil {
			nextMetadata = map[string]any{}
		}
		for key, value := range params.MetadataPatch {
			nextMetadata[key] = value
		}
	}
	nextTagline := cloneStringPtr(existingTagline)
	if params.Tagline.Set {
		nextTagline = cloneStringPtr(params.Tagline.Value)
	}
	nextPersona := params.Persona

	hasDocumentChanges := existing == nil ||
		!stringPtrEqualValue(existingPersona, nextPersona) ||
		!stringPtrEqual(existingTagline, nextTagline) ||
		!reflect.DeepEqual(existingMemoryIDs, nextMemoryIDs) ||
		!reflect.DeepEqual(existingSourceIDs, nextSourceIDs) ||
		!reflect.DeepEqual(existingMetadata, nextMetadata)
	if existing != nil && !hasDocumentChanges {
		return &UserPersonaUpsertResult{Document: existing}, nil
	}

	now := s.clock().UTC()
	capturedAt := now
	if params.CapturedAt != nil {
		capturedAt = params.CapturedAt.UTC()
	} else if existing != nil {
		capturedAt = existing.CapturedAt
	}
	metadataArg, err := encodeJSONArg("persona.metadata", nextMetadata)
	if err != nil {
		return nil, mapWriteError("upsert persona", ctx, err)
	}
	memoryIDsArg, err := encodeJSONArg("persona.memory_ids", nextMemoryIDs)
	if err != nil {
		return nil, mapWriteError("upsert persona", ctx, err)
	}
	sourceIDsArg, err := encodeJSONArg("persona.source_ids", nextSourceIDs)
	if err != nil {
		return nil, mapWriteError("upsert persona", ctx, err)
	}

	var document *UserPersonaDocumentRecord
	if existing == nil {
		id, genErr := kernel.NewNanoID(18)
		if genErr != nil {
			return nil, mapWriteError("upsert persona", ctx, genErr)
		}
		document, err = scanPersonaDocument(tx.QueryRowContext(
			ctx,
			fmt.Sprintf(
				`INSERT INTO user_memory_persona_documents (
					id, user_id, profile, tagline, persona, memory_ids, source_ids,
					metadata, version, captured_at, accessed_at, created_at, updated_at
				) VALUES (
					$1, $2, $3, $4, $5, $6::jsonb, $7::jsonb,
					$8::jsonb, $9, $10, $11, $12, $13
				)
				RETURNING %s`,
				userPersonaDocumentColumns(""),
			),
			id,
			s.userID,
			profile,
			nullableString(nextTagline),
			nextPersona,
			memoryIDsArg,
			sourceIDsArg,
			metadataArg,
			nextVersion,
			capturedAt,
			now,
			now,
			now,
		))
		if err != nil {
			return nil, mapWriteError("upsert persona", ctx, err)
		}
	} else {
		document, err = scanPersonaDocument(tx.QueryRowContext(
			ctx,
			fmt.Sprintf(
				`UPDATE user_memory_persona_documents
				 SET tagline = $1, persona = $2, memory_ids = $3::jsonb,
					source_ids = $4::jsonb, metadata = $5::jsonb, version = $6,
					captured_at = $7, updated_at = $8
				 WHERE id = $9 AND user_id = $10
				 RETURNING %s`,
				userPersonaDocumentColumns(""),
			),
			nullableString(nextTagline),
			nextPersona,
			memoryIDsArg,
			sourceIDsArg,
			metadataArg,
			nextVersion,
			capturedAt,
			now,
			existing.ID,
			s.userID,
		))
		if err != nil {
			return nil, mapWriteError("upsert persona", ctx, err)
		}
	}
	if err := enqueueMemoryEntityIDsTx(
		ctx, tx, PersonaDocumentFtsOutboxEntity, []string{document.ID},
		queue.OutboxPriorityDefault,
	); err != nil {
		return nil, err
	}

	hasDiff := (params.DiffPersona != nil && *params.DiffPersona != "") ||
		(params.DiffTagline != nil && *params.DiffTagline != "") ||
		params.Snapshot != nil ||
		(params.Reasoning != nil && *params.Reasoning != "") ||
		(params.MemoryIDs.Set && len(params.MemoryIDs.Value) > 0) ||
		(params.SourceIDs.Set && len(params.SourceIDs.Value) > 0)
	if !hasDiff {
		return &UserPersonaUpsertResult{Document: document}, nil
	}

	historyID, genErr := kernel.NewNanoID(18)
	if genErr != nil {
		return nil, mapWriteError("upsert persona", ctx, genErr)
	}
	historyCapturedAt := now
	if params.CapturedAt != nil {
		historyCapturedAt = params.CapturedAt.UTC()
	}
	editedBy := strings.TrimSpace(params.EditedBy)
	if editedBy == "" {
		editedBy = "agent"
	}
	snapshot := cloneStringPtr(params.Snapshot)
	if snapshot == nil {
		snapshot = cloneStringPtr(&nextPersona)
	}
	var historyMemoryIDsArg any
	if params.MemoryIDs.Set {
		historyMemoryIDsArg, err = encodeJSONArg("history.memory_ids", params.MemoryIDs.Value)
		if err != nil {
			return nil, mapWriteError("upsert persona", ctx, err)
		}
	}
	var historySourceIDsArg any
	if params.SourceIDs.Set {
		historySourceIDsArg, err = encodeJSONArg("history.source_ids", params.SourceIDs.Value)
		if err != nil {
			return nil, mapWriteError("upsert persona", ctx, err)
		}
	}
	var previousVersion any
	if existing != nil {
		previousVersion = existing.Version
	}

	history, err := scanPersonaHistory(tx.QueryRowContext(
		ctx,
		fmt.Sprintf(
			`INSERT INTO user_memory_persona_document_histories (
				id, user_id, persona_id, profile, snapshot_persona, snapshot_tagline,
				reasoning, diff_persona, diff_tagline, snapshot, summary, edited_by,
				memory_ids, source_ids, metadata, previous_version, next_version,
				captured_at, accessed_at, created_at, updated_at
			) VALUES (
				$1, $2, $3, $4, $5, $6,
				$7, $8, $9, $10, $11, $12,
				$13::jsonb, $14::jsonb, $15::jsonb, $16, $17,
				$18, $19, $20, $21
			)
			RETURNING %s`,
			userPersonaHistoryColumns(""),
		),
		historyID,
		s.userID,
		document.ID,
		document.Profile,
		nullableString(document.Persona),
		nullableString(document.Tagline),
		nullableString(params.Reasoning),
		nullableString(params.DiffPersona),
		nullableString(params.DiffTagline),
		nullableString(snapshot),
		nil,
		editedBy,
		historyMemoryIDsArg,
		historySourceIDsArg,
		metadataArg,
		previousVersion,
		document.Version,
		historyCapturedAt,
		now,
		now,
		now,
	))
	if err != nil {
		return nil, mapWriteError("upsert persona history", ctx, err)
	}
	return &UserPersonaUpsertResult{Document: document, History: history}, nil
}

func lockUserPersonaOwner(ctx context.Context, tx *sql.Tx, userID string) error {
	var id string
	err := tx.QueryRowContext(
		ctx,
		`SELECT id FROM users WHERE id = $1 FOR UPDATE`,
		userID,
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return &WriteError{Op: "lock persona owner", Kind: WriteErrorReference}
	}
	if err != nil {
		return mapWriteError("lock persona owner", ctx, err)
	}
	return nil
}

func getPersonaForUpdate(
	ctx context.Context,
	tx *sql.Tx,
	userID string,
	profile string,
) (*UserPersonaDocumentRecord, error) {
	query := fmt.Sprintf(
		`SELECT %s
		 FROM user_memory_persona_documents p
		 WHERE p.user_id = $1 AND p.profile = $2
		 FOR UPDATE`,
		userPersonaDocumentColumns("p"),
	)
	rec, err := scanPersonaDocument(tx.QueryRowContext(ctx, query, userID, profile))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapWriteError("find persona for update", ctx, err)
	}
	return rec, nil
}

type userPersonaDocumentRaw struct {
	ID         string
	UserID     sql.NullString
	Profile    string
	Tagline    sql.NullString
	Persona    sql.NullString
	MemoryIDs  []byte
	SourceIDs  []byte
	Metadata   []byte
	Version    int64
	CapturedAt time.Time
	AccessedAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (r *userPersonaDocumentRaw) dest() []any {
	return []any{
		&r.ID,
		&r.UserID,
		&r.Profile,
		&r.Tagline,
		&r.Persona,
		&r.MemoryIDs,
		&r.SourceIDs,
		&r.Metadata,
		&r.Version,
		&r.CapturedAt,
		&r.AccessedAt,
		&r.CreatedAt,
		&r.UpdatedAt,
	}
}

func (r *userPersonaDocumentRaw) record() *UserPersonaDocumentRecord {
	return &UserPersonaDocumentRecord{
		ID:         r.ID,
		UserID:     nullableStringPtr(r.UserID),
		Profile:    r.Profile,
		Tagline:    nullableStringPtr(r.Tagline),
		Persona:    nullableStringPtr(r.Persona),
		MemoryIDs:  decodeStringArrayJSON(r.MemoryIDs),
		SourceIDs:  decodeStringArrayJSON(r.SourceIDs),
		Metadata:   decodeMetadata(r.Metadata),
		Version:    int(r.Version),
		CapturedAt: r.CapturedAt.UTC(),
		AccessedAt: r.AccessedAt.UTC(),
		CreatedAt:  r.CreatedAt.UTC(),
		UpdatedAt:  r.UpdatedAt.UTC(),
	}
}

func scanPersonaDocument(row rowScanner) (*UserPersonaDocumentRecord, error) {
	var raw userPersonaDocumentRaw
	if err := row.Scan(raw.dest()...); err != nil {
		return nil, err
	}
	return raw.record(), nil
}

type userPersonaHistoryRaw struct {
	ID              string
	UserID          sql.NullString
	PersonaID       sql.NullString
	Profile         string
	SnapshotPersona sql.NullString
	SnapshotTagline sql.NullString
	Reasoning       sql.NullString
	DiffPersona     sql.NullString
	DiffTagline     sql.NullString
	Snapshot        sql.NullString
	Summary         sql.NullString
	EditedBy        sql.NullString
	MemoryIDs       []byte
	SourceIDs       []byte
	Metadata        []byte
	PreviousVersion sql.NullInt64
	NextVersion     sql.NullInt64
	CapturedAt      time.Time
	AccessedAt      time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (r *userPersonaHistoryRaw) dest() []any {
	return []any{
		&r.ID,
		&r.UserID,
		&r.PersonaID,
		&r.Profile,
		&r.SnapshotPersona,
		&r.SnapshotTagline,
		&r.Reasoning,
		&r.DiffPersona,
		&r.DiffTagline,
		&r.Snapshot,
		&r.Summary,
		&r.EditedBy,
		&r.MemoryIDs,
		&r.SourceIDs,
		&r.Metadata,
		&r.PreviousVersion,
		&r.NextVersion,
		&r.CapturedAt,
		&r.AccessedAt,
		&r.CreatedAt,
		&r.UpdatedAt,
	}
}

func (r *userPersonaHistoryRaw) record() *UserPersonaDocumentHistoryRecord {
	return &UserPersonaDocumentHistoryRecord{
		ID:              r.ID,
		UserID:          nullableStringPtr(r.UserID),
		PersonaID:       nullableStringPtr(r.PersonaID),
		Profile:         r.Profile,
		SnapshotPersona: nullableStringPtr(r.SnapshotPersona),
		SnapshotTagline: nullableStringPtr(r.SnapshotTagline),
		Reasoning:       nullableStringPtr(r.Reasoning),
		DiffPersona:     nullableStringPtr(r.DiffPersona),
		DiffTagline:     nullableStringPtr(r.DiffTagline),
		Snapshot:        nullableStringPtr(r.Snapshot),
		Summary:         nullableStringPtr(r.Summary),
		EditedBy:        nullableStringPtr(r.EditedBy),
		MemoryIDs:       decodeStringArrayJSON(r.MemoryIDs),
		SourceIDs:       decodeStringArrayJSON(r.SourceIDs),
		Metadata:        decodeMetadata(r.Metadata),
		PreviousVersion: nullIntPtr(r.PreviousVersion),
		NextVersion:     nullIntPtr(r.NextVersion),
		CapturedAt:      r.CapturedAt.UTC(),
		AccessedAt:      r.AccessedAt.UTC(),
		CreatedAt:       r.CreatedAt.UTC(),
		UpdatedAt:       r.UpdatedAt.UTC(),
	}
}

func scanPersonaHistory(row rowScanner) (*UserPersonaDocumentHistoryRecord, error) {
	var raw userPersonaHistoryRaw
	if err := row.Scan(raw.dest()...); err != nil {
		return nil, err
	}
	return raw.record(), nil
}

func cloneStringSlice(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string{}, values...)
}

func cloneAnyMap(values map[string]any) map[string]any {
	if values == nil {
		return nil
	}
	copied := make(map[string]any, len(values))
	for key, value := range values {
		copied[key] = value
	}
	return copied
}

func stringPtrEqual(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func stringPtrEqualValue(left *string, right string) bool {
	if left == nil {
		return false
	}
	return *left == right
}
