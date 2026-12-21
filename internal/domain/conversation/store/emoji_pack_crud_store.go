package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const emojiCatalogColumns = `ce.id, ce.pack_id, ce.user_id, ce.file_hash, ce.name,
	ce.keywords, ce.bound_emojis, ce.animated, ce.width, ce.height,
	ce.sort_order, ce.removed_at, ce.accessed_at, ce.created_at, ce.updated_at,
	gf.url, gf.file_type`

// ListAccessibleEmojiPacksParams configures ListAccessibleEmojiPacks.
type ListAccessibleEmojiPacksParams struct {
	Scope           *string
	Kind            *string
	Visibility      *string
	Query           *string
	OwnedOnly       bool
	InUserPacksOnly bool
	Current         int
	PageSize        int
}

// EmojiPackCollectionRecord is one accessible pack with live emoji metadata.
type EmojiPackCollectionRecord struct {
	Pack        *EmojiPackRecord
	Emojis      []*CustomEmojiRecord
	TotalEmojis int64
	Owned       bool
	InUserPacks bool
	SortOrder   *int
}

// ListAccessibleEmojiPacksResult is a paginated accessible pack list.
type ListAccessibleEmojiPacksResult struct {
	Items []*EmojiPackCollectionRecord
	Total int64
}

// CreateCustomEmojiInput is the writable payload for CreateCustomEmoji. When
// FileID is set the files row supplies file_hash/file_type/size/url/metadata
// and a missing global_files row is written from it. Otherwise FileHash,
// FileType, Size and URL describe the metadata-only global_files row.
type CreateCustomEmojiInput struct {
	PackID       string
	FileID       *string
	FileHash     *string
	FileType     *string
	Size         *int
	URL          *string
	FileMetadata map[string]any
	Name         *string
	Keywords     []string
	BoundEmojis  []string
	Animated     *bool
	Width        *int
	Height       *int
	SortOrder    *int
}

// CreateCustomEmojiResult reports the created (or deduplicated existing) emoji.
type CreateCustomEmojiResult struct {
	Created bool
	Emoji   *CustomEmojiRecord
}

// UpdateCustomEmojiInput configures UpdateCustomEmoji. Nil fields are left
// unchanged; non-nil list pointers replace the stored JSON array.
type UpdateCustomEmojiInput struct {
	EmojiID     string
	Name        *string
	Keywords    *[]string
	BoundEmojis *[]string
	SortOrder   *int
}

func scanEmojiCatalogRow(row rowScanner) (*CustomEmojiRecord, error) {
	var (
		rec                   CustomEmojiRecord
		userID                sql.NullString
		keywordsRaw, boundRaw []byte
		width, height         sql.NullInt64
		removedAt             sql.NullTime
		url, fileType         sql.NullString
	)
	if err := row.Scan(&rec.ID, &rec.PackID, &userID, &rec.FileHash, &rec.Name,
		&keywordsRaw, &boundRaw, &rec.Animated, &width, &height, &rec.SortOrder,
		&removedAt, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt, &url, &fileType); err != nil {
		return nil, err
	}
	keywords, err := decodeJSONStringSlice(keywordsRaw)
	if err != nil {
		return nil, err
	}
	bound, err := decodeJSONStringSlice(boundRaw)
	if err != nil {
		return nil, err
	}
	rec.UserID = nullableString(userID)
	rec.Keywords = keywords
	rec.BoundEmojis = bound
	rec.Width = nullableIntValue(width)
	rec.Height = nullableIntValue(height)
	rec.RemovedAt = nullableTime(removedAt)
	rec.URL = nullableString(url)
	rec.FileType = nullableString(fileType)
	return &rec, nil
}

func (s *EmojiPackStore) writablePackSQL(b *queryBuilder, alias string) string {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	conds := []string{
		fmt.Sprintf("(%sscope = 'user' AND %suser_id = %s)", prefix, prefix, b.add(s.userID)),
	}
	if s.workspaceID != "" {
		conds = append(conds, fmt.Sprintf("(%sscope = 'workspace' AND %sworkspace_id = %s)", prefix, prefix, b.add(s.workspaceID)))
	}
	return "(" + strings.Join(conds, " OR ") + ")"
}

func (s *EmojiPackStore) findWritablePack(
	ctx context.Context,
	q dbTX,
	op, packID string,
) (*EmojiPackRecord, error) {
	b := &queryBuilder{}
	idExpr := b.add(packID)
	query := fmt.Sprintf(
		`SELECT %s FROM emoji_packs WHERE emoji_packs.id = %s AND emoji_packs.removed_at IS NULL AND %s LIMIT 1`,
		prefixedEmojiPackColumns("emoji_packs"), idExpr, s.writablePackSQL(b, "emoji_packs"),
	)
	rec, err := scanEmojiPack(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *EmojiPackStore) liveFavoritesPack(ctx context.Context, q dbTX, op string) (*EmojiPackRecord, error) {
	b := &queryBuilder{}
	userExpr := b.add(s.userID)
	query := fmt.Sprintf(
		`SELECT %s FROM emoji_packs
		 WHERE scope = 'user' AND user_id = %s AND kind = 'favorites' AND removed_at IS NULL
		 ORDER BY created_at ASC, id ASC LIMIT 1`,
		prefixedEmojiPackColumns("emoji_packs"), userExpr,
	)
	rec, err := scanEmojiPack(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *EmojiPackStore) ensureFavoritesPackTx(ctx context.Context, tx dbTX, op string) (*EmojiPackRecord, error) {
	existing, err := s.liveFavoritesPack(ctx, tx, op)
	if err != nil || existing != nil {
		return existing, err
	}
	id, err := kernel.NewPrefixedID(kernel.NamespaceEmojiPacks)
	if err != nil {
		return nil, fmt.Errorf("conversation/store: %s: generate pack id: %w", op, err)
	}
	now := s.now()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO emoji_packs (
			id, scope, user_id, workspace_id, kind, title, visibility,
			accessed_at, created_at, updated_at
		) VALUES ($1, 'user', $2, NULL, 'favorites', 'Favorites', 'private', $3, $3, $3)
		ON CONFLICT DO NOTHING`, id.String(), s.userID, now); err != nil {
		return nil, mapDBError(op+" create favorites pack", ctx, err)
	}
	created, err := s.liveFavoritesPack(ctx, tx, op)
	if err != nil {
		return nil, err
	}
	if created == nil {
		return nil, contactNotFoundError(op, ErrEmojiPackNotFound, "favorites pack is missing")
	}
	return created, nil
}

// CreateEmojiPack creates one private user-owned kind=pack row for the caller.
func (s *EmojiPackStore) CreateEmojiPack(ctx context.Context, title string) (*EmojiPackRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("create emoji pack", ctx); err != nil {
		return nil, err
	}
	normalized, ok := core.NormalizeEmojiPackTitle(title)
	if !ok {
		return nil, invalidInputError("create emoji pack", "title must be 1..64 characters")
	}
	id, err := kernel.NewPrefixedID(kernel.NamespaceEmojiPacks)
	if err != nil {
		return nil, fmt.Errorf("conversation/store: create emoji pack: generate id: %w", err)
	}
	now := s.now()
	row := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO emoji_packs (
			id, scope, user_id, workspace_id, kind, title, visibility,
			accessed_at, created_at, updated_at
		) VALUES ($1, 'user', $2, NULL, 'pack', $3, 'private', $4, $4, $4)
		RETURNING %s`, emojiPackColumns),
		id.String(), s.userID, normalized, now,
	)
	rec, err := scanEmojiPack(row)
	if err != nil {
		return nil, mapDBError("create emoji pack", ctx, err)
	}
	return rec, nil
}

// RenameEmojiPack updates the title of one live writable pack.
func (s *EmojiPackStore) RenameEmojiPack(ctx context.Context, packID, title string) (*EmojiPackRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("rename emoji pack", ctx); err != nil {
		return nil, err
	}
	packID = strings.TrimSpace(packID)
	if packID == "" {
		return nil, invalidInputError("rename emoji pack", "pack id is required")
	}
	normalized, ok := core.NormalizeEmojiPackTitle(title)
	if !ok {
		return nil, invalidInputError("rename emoji pack", "title must be 1..64 characters")
	}
	b := &queryBuilder{}
	titleExpr := b.add(normalized)
	nowExpr := b.add(s.now())
	idExpr := b.add(packID)
	writable := s.writablePackSQL(b, "emoji_packs")
	row := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE emoji_packs SET title = %s, updated_at = %s
		WHERE emoji_packs.id = %s AND emoji_packs.removed_at IS NULL
			AND emoji_packs.kind = 'pack' AND %s
		RETURNING %s`, titleExpr, nowExpr, idExpr, writable, emojiPackColumns), b.args...)
	rec, err := scanEmojiPack(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, contactNotFoundError("rename emoji pack", ErrEmojiPackNotFound, "emoji pack not found or not writable")
	}
	if err != nil {
		return nil, mapDBError("rename emoji pack", ctx, err)
	}
	return rec, nil
}

// DeleteEmojiPack soft-removes one writable pack by setting removed_at. The
// implicit favorites pack is protected.
func (s *EmojiPackStore) DeleteEmojiPack(ctx context.Context, packID string) (int64, error) {
	if err := s.requireUser(); err != nil {
		return 0, err
	}
	if err := contextError("delete emoji pack", ctx); err != nil {
		return 0, err
	}
	packID = strings.TrimSpace(packID)
	if packID == "" {
		return 0, invalidInputError("delete emoji pack", "pack id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin delete emoji pack transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	pack, err := s.loadPackByID(ctx, tx, "delete emoji pack", packID)
	if err != nil {
		return 0, err
	}
	if pack == nil {
		return 0, contactNotFoundError("delete emoji pack", ErrEmojiPackNotFound, "emoji pack not found")
	}
	b := &queryBuilder{}
	writable := s.writablePackSQL(b, "p")
	checkQuery := fmt.Sprintf(
		`SELECT 1 FROM emoji_packs p WHERE p.id = %s AND %s LIMIT 1`,
		b.add(packID), writable,
	)
	var found int
	if err := tx.QueryRowContext(ctx, checkQuery, b.args...).Scan(&found); errors.Is(err, sql.ErrNoRows) {
		return 0, contactNotFoundError("delete emoji pack", ErrEmojiPackNotFound, "emoji pack not found or not writable")
	} else if err != nil {
		return 0, mapDBError("check emoji pack writable", ctx, err)
	}
	if pack.Scope == "user" && pack.UserID != nil && *pack.UserID == s.userID && pack.Kind == "favorites" {
		return 0, contactStateError("delete emoji pack", ErrEmojiPackFavoritesProtected, "favorites pack cannot be deleted")
	}
	if pack.RemovedAt != nil {
		if err := tx.Commit(); err != nil {
			return 0, mapDBError("commit delete emoji pack", ctx, err)
		}
		return 0, nil
	}
	now := s.now()
	result, err := tx.ExecContext(ctx, `
		UPDATE emoji_packs SET removed_at = $2, updated_at = $2
		WHERE id = $1 AND removed_at IS NULL`, packID, now)
	if err != nil {
		return 0, mapDBError("delete emoji pack", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete emoji pack rows affected", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit delete emoji pack", ctx, err)
	}
	return affected, nil
}

// UpdateEmojiPackVisibility changes share visibility of one live writable pack.
func (s *EmojiPackStore) UpdateEmojiPackVisibility(ctx context.Context, packID, visibility string) (*EmojiPackRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("update emoji pack visibility", ctx); err != nil {
		return nil, err
	}
	packID = strings.TrimSpace(packID)
	if packID == "" {
		return nil, invalidInputError("update emoji pack visibility", "pack id is required")
	}
	if !core.IsValidEmojiPackVisibility(visibility) {
		return nil, invalidInputError("update emoji pack visibility", "visibility must be private or public")
	}
	b := &queryBuilder{}
	visExpr := b.add(visibility)
	nowExpr := b.add(s.now())
	idExpr := b.add(packID)
	writable := s.writablePackSQL(b, "emoji_packs")
	row := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE emoji_packs SET visibility = %s, updated_at = %s
		WHERE emoji_packs.id = %s AND emoji_packs.removed_at IS NULL AND %s
		RETURNING %s`, visExpr, nowExpr, idExpr, writable, emojiPackColumns), b.args...)
	rec, err := scanEmojiPack(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, contactNotFoundError("update emoji pack visibility", ErrEmojiPackNotFound, "emoji pack not found or not writable")
	}
	if err != nil {
		return nil, mapDBError("update emoji pack visibility", ctx, err)
	}
	return rec, nil
}

// ListAccessibleEmojiPacks lists live accessible packs with live emoji
// metadata, optionally filtered and paginated.
func (s *EmojiPackStore) ListAccessibleEmojiPacks(
	ctx context.Context,
	params ListAccessibleEmojiPacksParams,
) (ListAccessibleEmojiPacksResult, error) {
	if err := s.requireUser(); err != nil {
		return ListAccessibleEmojiPacksResult{}, err
	}
	if err := contextError("list accessible emoji packs", ctx); err != nil {
		return ListAccessibleEmojiPacksResult{}, err
	}
	if params.Scope != nil && !core.IsValidEmojiPackScope(*params.Scope) {
		return ListAccessibleEmojiPacksResult{}, invalidInputError("list accessible emoji packs", "scope must be user or workspace")
	}
	if params.Kind != nil && !core.IsValidEmojiPackKind(*params.Kind) {
		return ListAccessibleEmojiPacksResult{}, invalidInputError("list accessible emoji packs", "kind must be favorites or pack")
	}
	if params.Visibility != nil && !core.IsValidEmojiPackVisibility(*params.Visibility) {
		return ListAccessibleEmojiPacksResult{}, invalidInputError("list accessible emoji packs", "visibility must be private or public")
	}
	if params.PageSize == 0 {
		params.PageSize = DefaultContactPageSize
	}
	if params.Current < 0 || params.PageSize < 0 {
		return ListAccessibleEmojiPacksResult{}, invalidInputError("list accessible emoji packs", "negative pagination values")
	}
	offset := params.Current * params.PageSize
	if offset < 0 {
		return ListAccessibleEmojiPacksResult{}, invalidInputError("list accessible emoji packs", "pagination offset overflow")
	}
	b := &queryBuilder{}
	conditions := []string{"p.removed_at IS NULL", s.accessiblePackSQL(b, "p")}
	if params.Scope != nil {
		conditions = append(conditions, "p.scope = "+b.add(*params.Scope))
	}
	if params.Kind != nil {
		conditions = append(conditions, "p.kind = "+b.add(*params.Kind))
	}
	if params.Visibility != nil {
		conditions = append(conditions, "p.visibility = "+b.add(*params.Visibility))
	}
	if params.Query != nil {
		trimmed := strings.TrimSpace(*params.Query)
		if trimmed != "" {
			conditions = append(conditions, "p.title ILIKE "+b.add("%"+trimmed+"%"))
		}
	}
	if params.OwnedOnly {
		conditions = append(conditions, fmt.Sprintf("(p.scope = 'user' AND p.user_id = %s)", b.add(s.userID)))
	}
	if params.InUserPacksOnly {
		conditions = append(conditions, fmt.Sprintf(
			"EXISTS (SELECT 1 FROM user_emoji_packs u WHERE u.pack_id = p.id AND u.user_id = %s)", b.add(s.userID),
		))
	}
	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) FROM emoji_packs p WHERE %s`, where), b.args...,
	).Scan(&total); err != nil {
		return ListAccessibleEmojiPacksResult{}, mapDBError("count accessible emoji packs", ctx, err)
	}
	args := append([]any(nil), b.args...)
	limitExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, params.PageSize)
	offsetExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, offset)
	query := fmt.Sprintf(`
		SELECT %s FROM emoji_packs p WHERE %s
		ORDER BY p.created_at ASC, p.id ASC LIMIT %s OFFSET %s`,
		prefixedEmojiPackColumns("p"), where, limitExpr, offsetExpr)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return ListAccessibleEmojiPacksResult{}, mapDBError("list accessible emoji packs", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	packs := make([]*EmojiPackRecord, 0)
	for rows.Next() {
		rec, scanErr := scanEmojiPack(rows)
		if scanErr != nil {
			return ListAccessibleEmojiPacksResult{}, mapDBError("scan accessible emoji pack", ctx, scanErr)
		}
		packs = append(packs, rec)
	}
	if err := rows.Err(); err != nil {
		return ListAccessibleEmojiPacksResult{}, mapDBError("iterate accessible emoji packs", ctx, err)
	}
	items := make([]*EmojiPackCollectionRecord, 0, len(packs))
	for _, pack := range packs {
		emojis, emojiErr := s.liveEmojisForPack(ctx, pack.ID)
		if emojiErr != nil {
			return ListAccessibleEmojiPacksResult{}, emojiErr
		}
		entry, entryErr := s.loadUserEmojiPack(ctx, s.db, "list accessible emoji packs", pack.ID)
		if entryErr != nil {
			return ListAccessibleEmojiPacksResult{}, entryErr
		}
		item := &EmojiPackCollectionRecord{
			Pack:        pack,
			Emojis:      emojis,
			TotalEmojis: int64(len(emojis)),
			Owned:       pack.Scope == "user" && pack.UserID != nil && *pack.UserID == s.userID,
		}
		if entry != nil {
			item.InUserPacks = true
			sortOrder := entry.SortOrder
			item.SortOrder = &sortOrder
		}
		items = append(items, item)
	}
	return ListAccessibleEmojiPacksResult{Items: items, Total: total}, nil
}

func (s *EmojiPackStore) liveEmojisForPack(ctx context.Context, packID string) ([]*CustomEmojiRecord, error) {
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM custom_emojis ce
		LEFT JOIN global_files gf ON gf.hash_id = ce.file_hash
		WHERE ce.pack_id = $1 AND ce.removed_at IS NULL
		ORDER BY ce.sort_order ASC, ce.created_at ASC, ce.id ASC`, emojiCatalogColumns), packID)
	if err != nil {
		return nil, mapDBError("list emoji pack custom emojis", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	emojis := make([]*CustomEmojiRecord, 0)
	for rows.Next() {
		rec, scanErr := scanEmojiCatalogRow(rows)
		if scanErr != nil {
			return nil, mapDBError("scan custom emoji row", ctx, scanErr)
		}
		emojis = append(emojis, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate custom emoji rows", ctx, err)
	}
	return emojis, nil
}

type resolvedEmojiFile struct {
	Hash     string
	FileType string
	Size     int
	URL      string
	Metadata map[string]any
	Name     string
}

func (s *EmojiPackStore) resolveEmojiFileTx(
	ctx context.Context,
	tx dbTX,
	op string,
	input CreateCustomEmojiInput,
) (*resolvedEmojiFile, error) {
	if input.FileID != nil && strings.TrimSpace(*input.FileID) != "" {
		fileID := strings.TrimSpace(*input.FileID)
		b := &queryBuilder{}
		idExpr := b.add(fileID)
		scope := b.workspaceScopeQualified("files", s.userID, s.workspaceID, true, true, false)
		var (
			fileHash, fileType, url, name sql.NullString
			size                          sql.NullInt64
			metadataRaw                   []byte
		)
		err := tx.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT file_hash, file_type, size, url, metadata, name
			FROM files WHERE id = %s AND %s LIMIT 1`, idExpr, scope), b.args...).
			Scan(&fileHash, &fileType, &size, &url, &metadataRaw, &name)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, contactNotFoundError(op, ErrEmojiFileNotFound, "emoji source file is missing, trashed or outside caller scope")
		}
		if err != nil {
			return nil, mapDBError(op+" resolve file", ctx, err)
		}
		if !fileHash.Valid || strings.TrimSpace(fileHash.String) == "" {
			return nil, invalidInputError(op, "source file has no content hash")
		}
		metadata, metaErr := decodeJSONObject(metadataRaw)
		if metaErr != nil {
			return nil, mapDBError(op+" decode file metadata", ctx, metaErr)
		}
		return &resolvedEmojiFile{
			Hash:     strings.TrimSpace(fileHash.String),
			FileType: fileType.String,
			Size:     int(size.Int64),
			URL:      url.String,
			Metadata: metadata,
			Name:     name.String,
		}, nil
	}
	fileHash := ""
	if input.FileHash != nil {
		fileHash = strings.TrimSpace(*input.FileHash)
	}
	if fileHash == "" || len(fileHash) > 64 {
		return nil, invalidInputError(op, "file_id or a 1..64 character file_hash is required")
	}
	fileType := ""
	if input.FileType != nil {
		fileType = strings.TrimSpace(*input.FileType)
	}
	url := ""
	if input.URL != nil {
		url = strings.TrimSpace(*input.URL)
	}
	size := 0
	if input.Size != nil {
		size = *input.Size
	}
	if fileType == "" || url == "" || size < 0 {
		return nil, invalidInputError(op, "file_type, url and non-negative size are required without file_id")
	}
	return &resolvedEmojiFile{
		Hash:     fileHash,
		FileType: fileType,
		Size:     size,
		URL:      url,
		Metadata: input.FileMetadata,
	}, nil
}

func deriveEmojiName(source *resolvedEmojiFile) string {
	if source == nil || strings.TrimSpace(source.Name) == "" {
		return ""
	}
	base := filepath.Base(strings.TrimSpace(source.Name))
	ext := filepath.Ext(base)
	if ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	return base
}

func (s *EmojiPackStore) emojiCatalogByIDTx(
	ctx context.Context,
	q dbTX,
	op, emojiID string,
) (*CustomEmojiRecord, error) {
	row := q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM custom_emojis ce
		LEFT JOIN global_files gf ON gf.hash_id = ce.file_hash
		WHERE ce.id = $1 LIMIT 1`, emojiCatalogColumns), emojiID)
	rec, err := scanEmojiCatalogRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

func (s *EmojiPackStore) existingCallerEmojiByHashTx(
	ctx context.Context,
	tx dbTX,
	op, fileHash string,
) (*CustomEmojiRecord, error) {
	b := &queryBuilder{}
	hashExpr := b.add(fileHash)
	access := s.accessiblePackSQL(b, "p")
	row := tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM custom_emojis ce
		INNER JOIN emoji_packs p ON p.id = ce.pack_id
		LEFT JOIN global_files gf ON gf.hash_id = ce.file_hash
		WHERE ce.file_hash = %s AND ce.removed_at IS NULL AND p.removed_at IS NULL
			AND ce.user_id = %s AND %s
		ORDER BY ce.created_at ASC, ce.id ASC LIMIT 1`,
		emojiCatalogColumns, hashExpr, b.add(s.userID), access), b.args...)
	rec, err := scanEmojiCatalogRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// CreateCustomEmoji inserts one custom emoji and its global_files metadata row
// in a transaction, deduplicating by file hash among the caller's live emojis.
func (s *EmojiPackStore) CreateCustomEmoji(
	ctx context.Context,
	input CreateCustomEmojiInput,
) (*CreateCustomEmojiResult, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("create custom emoji", ctx); err != nil {
		return nil, err
	}
	keywords, ok := core.NormalizeEmojiStringList(input.Keywords)
	if !ok {
		return nil, invalidInputError("create custom emoji", "keywords are invalid")
	}
	bound, ok := core.NormalizeEmojiStringList(input.BoundEmojis)
	if !ok {
		return nil, invalidInputError("create custom emoji", "bound emojis are invalid")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create custom emoji transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	source, err := s.resolveEmojiFileTx(ctx, tx, "create custom emoji", input)
	if err != nil {
		return nil, err
	}
	var targetPack *EmojiPackRecord
	if strings.TrimSpace(input.PackID) != "" {
		targetPack, err = s.findWritablePack(ctx, tx, "create custom emoji", strings.TrimSpace(input.PackID))
		if err != nil {
			return nil, err
		}
		if targetPack == nil {
			return nil, contactNotFoundError("create custom emoji", ErrEmojiPackNotFound, "emoji pack not found or not writable")
		}
	} else {
		targetPack, err = s.ensureFavoritesPackTx(ctx, tx, "create custom emoji")
		if err != nil {
			return nil, err
		}
	}
	rawName := ""
	if input.Name != nil {
		rawName = strings.TrimSpace(*input.Name)
	}
	if rawName == "" {
		rawName = deriveEmojiName(source)
	}
	name, ok := core.NormalizeEmojiName(rawName)
	if !ok {
		return nil, invalidInputError("create custom emoji", "name is required and must be a valid shortcode")
	}
	existing, err := s.existingCallerEmojiByHashTx(ctx, tx, "create custom emoji", source.Hash)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("commit create custom emoji", ctx, err)
		}
		return &CreateCustomEmojiResult{Created: false, Emoji: existing}, nil
	}
	now := s.now()
	metadataArg, err := encodeJSONObjectArg(source.Metadata)
	if err != nil {
		return nil, invalidInputError("create custom emoji", err.Error())
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO global_files (hash_id, file_type, size, url, metadata, created_at, accessed_at, creator)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6, $6, $7)
		ON CONFLICT (hash_id) DO NOTHING`,
		source.Hash, source.FileType, source.Size, source.URL, metadataArg, now, s.userID,
	); err != nil {
		return nil, mapDBError("write global_files metadata", ctx, err)
	}
	id, err := kernel.NewPrefixedID(kernel.NamespaceCustomEmojis)
	if err != nil {
		return nil, fmt.Errorf("conversation/store: create custom emoji: generate id: %w", err)
	}
	sortOrder := 0
	if input.SortOrder != nil {
		if *input.SortOrder < 0 {
			return nil, invalidInputError("create custom emoji", "sort_order must be non-negative")
		}
		sortOrder = *input.SortOrder
	} else {
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(sort_order), -1) + 1 FROM custom_emojis WHERE pack_id = $1`,
			targetPack.ID,
		).Scan(&sortOrder); err != nil {
			return nil, mapDBError("next custom emoji sort order", ctx, err)
		}
	}
	animated := false
	if input.Animated != nil {
		animated = *input.Animated
	}
	if input.Width != nil && *input.Width < 0 || input.Height != nil && *input.Height < 0 {
		return nil, invalidInputError("create custom emoji", "width and height must be non-negative")
	}
	keywordsArg, err := encodeJSONStringSliceArg(keywords)
	if err != nil {
		return nil, invalidInputError("create custom emoji", err.Error())
	}
	boundArg, err := encodeJSONStringSliceArg(bound)
	if err != nil {
		return nil, invalidInputError("create custom emoji", err.Error())
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO custom_emojis (
			id, pack_id, user_id, file_hash, name, keywords, bound_emojis,
			animated, width, height, sort_order, accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8, $9, $10, $11, $12, $12, $12)`,
		id.String(), targetPack.ID, s.userID, source.Hash, name,
		keywordsArg, boundArg, animated, nullableIntArgPtr(input.Width),
		nullableIntArgPtr(input.Height), sortOrder, now,
	); err != nil {
		return nil, mapDBError("create custom emoji", ctx, err)
	}
	rec, err := s.emojiCatalogByIDTx(ctx, tx, "create custom emoji", id.String())
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, contactNotFoundError("create custom emoji", ErrEmojiNotFound, "custom emoji missing after insert")
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create custom emoji", ctx, err)
	}
	return &CreateCustomEmojiResult{Created: true, Emoji: rec}, nil
}

func (s *EmojiPackStore) findManageableEmojiTx(
	ctx context.Context,
	tx dbTX,
	op, emojiID string,
) (*CustomEmojiRecord, error) {
	b := &queryBuilder{}
	idExpr := b.add(emojiID)
	writable := s.writablePackSQL(b, "p")
	row := tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM custom_emojis ce
		INNER JOIN emoji_packs p ON p.id = ce.pack_id
		LEFT JOIN global_files gf ON gf.hash_id = ce.file_hash
		WHERE ce.id = %s AND p.removed_at IS NULL AND %s LIMIT 1`,
		emojiCatalogColumns, idExpr, writable), b.args...)
	rec, err := scanEmojiCatalogRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// UpdateCustomEmoji patches name/keywords/bound emojis/sort order of one
// manageable live custom emoji.
func (s *EmojiPackStore) UpdateCustomEmoji(
	ctx context.Context,
	input UpdateCustomEmojiInput,
) (*CustomEmojiRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("update custom emoji", ctx); err != nil {
		return nil, err
	}
	emojiID := strings.TrimSpace(input.EmojiID)
	if emojiID == "" {
		return nil, invalidInputError("update custom emoji", "emoji id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update custom emoji transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	target, err := s.findManageableEmojiTx(ctx, tx, "update custom emoji", emojiID)
	if err != nil {
		return nil, err
	}
	if target == nil || target.RemovedAt != nil {
		return nil, contactNotFoundError("update custom emoji", ErrEmojiNotFound, "custom emoji not found")
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 5)
	if input.Name != nil {
		name, ok := core.NormalizeEmojiName(*input.Name)
		if !ok {
			return nil, invalidInputError("update custom emoji", "name must be a valid shortcode")
		}
		sets = append(sets, "name = "+b.add(name))
	}
	if input.Keywords != nil {
		keywords, ok := core.NormalizeEmojiStringList(*input.Keywords)
		if !ok {
			return nil, invalidInputError("update custom emoji", "keywords are invalid")
		}
		encoded, encodeErr := encodeJSONStringSliceArg(keywords)
		if encodeErr != nil {
			return nil, invalidInputError("update custom emoji", encodeErr.Error())
		}
		sets = append(sets, "keywords = "+b.add(encoded)+"::jsonb")
	}
	if input.BoundEmojis != nil {
		bound, ok := core.NormalizeEmojiStringList(*input.BoundEmojis)
		if !ok {
			return nil, invalidInputError("update custom emoji", "bound emojis are invalid")
		}
		encoded, encodeErr := encodeJSONStringSliceArg(bound)
		if encodeErr != nil {
			return nil, invalidInputError("update custom emoji", encodeErr.Error())
		}
		sets = append(sets, "bound_emojis = "+b.add(encoded)+"::jsonb")
	}
	if input.SortOrder != nil {
		if *input.SortOrder < 0 {
			return nil, invalidInputError("update custom emoji", "sort_order must be non-negative")
		}
		sets = append(sets, "sort_order = "+b.add(*input.SortOrder))
	}
	now := s.now()
	sets = append(sets, "updated_at = "+b.add(now))
	idExpr := b.add(emojiID)
	query := fmt.Sprintf(
		`UPDATE custom_emojis SET %s WHERE id = %s AND removed_at IS NULL RETURNING id`,
		strings.Join(sets, ", "), idExpr,
	)
	var updatedID string
	if err := tx.QueryRowContext(ctx, query, b.args...).Scan(&updatedID); errors.Is(err, sql.ErrNoRows) {
		return nil, contactNotFoundError("update custom emoji", ErrEmojiNotFound, "custom emoji not found")
	} else if err != nil {
		return nil, mapDBError("update custom emoji", ctx, err)
	}
	rec, err := s.emojiCatalogByIDTx(ctx, tx, "update custom emoji", emojiID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update custom emoji", ctx, err)
	}
	return rec, nil
}

// DeleteCustomEmoji soft-removes one manageable emoji (removed_at). Removing an
// already removed emoji is idempotent and reports 0 changed rows.
func (s *EmojiPackStore) DeleteCustomEmoji(ctx context.Context, emojiID string) (int64, error) {
	if err := s.requireUser(); err != nil {
		return 0, err
	}
	if err := contextError("delete custom emoji", ctx); err != nil {
		return 0, err
	}
	emojiID = strings.TrimSpace(emojiID)
	if emojiID == "" {
		return 0, invalidInputError("delete custom emoji", "emoji id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin delete custom emoji transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	target, err := s.findManageableEmojiTx(ctx, tx, "delete custom emoji", emojiID)
	if err != nil {
		return 0, err
	}
	if target == nil {
		return 0, contactNotFoundError("delete custom emoji", ErrEmojiNotFound, "custom emoji not found")
	}
	if target.RemovedAt != nil {
		if err := tx.Commit(); err != nil {
			return 0, mapDBError("commit delete custom emoji", ctx, err)
		}
		return 0, nil
	}
	now := s.now()
	result, err := tx.ExecContext(ctx, `
		UPDATE custom_emojis SET removed_at = $2, updated_at = $2
		WHERE id = $1 AND removed_at IS NULL`, emojiID, now)
	if err != nil {
		return 0, mapDBError("delete custom emoji", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete custom emoji rows affected", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit delete custom emoji", ctx, err)
	}
	return affected, nil
}

func (s *EmojiPackStore) accessibleLiveEmojiByID(
	ctx context.Context,
	q dbTX,
	op, emojiID string,
) (*CustomEmojiRecord, error) {
	b := &queryBuilder{}
	idExpr := b.add(emojiID)
	access := s.accessiblePackSQL(b, "p")
	row := q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM custom_emojis ce
		INNER JOIN emoji_packs p ON p.id = ce.pack_id
		LEFT JOIN global_files gf ON gf.hash_id = ce.file_hash
		WHERE ce.id = %s AND ce.removed_at IS NULL AND p.removed_at IS NULL AND %s LIMIT 1`,
		emojiCatalogColumns, idExpr, access), b.args...)
	rec, err := scanEmojiCatalogRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// SaveCustomEmoji copies an accessible live emoji into the caller's implicit
// favorites pack, deduplicating by file hash among live favorites.
func (s *EmojiPackStore) SaveCustomEmoji(ctx context.Context, emojiID string) (*CreateCustomEmojiResult, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("save custom emoji", ctx); err != nil {
		return nil, err
	}
	emojiID = strings.TrimSpace(emojiID)
	if emojiID == "" {
		return nil, invalidInputError("save custom emoji", "emoji id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin save custom emoji transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	source, err := s.accessibleLiveEmojiByID(ctx, tx, "save custom emoji", emojiID)
	if err != nil {
		return nil, err
	}
	if source == nil {
		return nil, contactNotFoundError("save custom emoji", ErrEmojiNotFound, "custom emoji not found")
	}
	favorites, err := s.ensureFavoritesPackTx(ctx, tx, "save custom emoji")
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	packExpr := b.add(favorites.ID)
	hashExpr := b.add(source.FileHash)
	existingRow := tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM custom_emojis ce
		LEFT JOIN global_files gf ON gf.hash_id = ce.file_hash
		WHERE ce.pack_id = %s AND ce.file_hash = %s AND ce.removed_at IS NULL
		ORDER BY ce.created_at ASC, ce.id ASC LIMIT 1`,
		emojiCatalogColumns, packExpr, hashExpr), b.args...)
	existing, scanErr := scanEmojiCatalogRow(existingRow)
	if scanErr != nil && !errors.Is(scanErr, sql.ErrNoRows) {
		return nil, mapDBError("save custom emoji lookup", ctx, scanErr)
	}
	if scanErr == nil && existing != nil {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("commit save custom emoji", ctx, err)
		}
		return &CreateCustomEmojiResult{Created: false, Emoji: existing}, nil
	}
	now := s.now()
	id, err := kernel.NewPrefixedID(kernel.NamespaceCustomEmojis)
	if err != nil {
		return nil, fmt.Errorf("conversation/store: save custom emoji: generate id: %w", err)
	}
	sortOrder := 0
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(sort_order), -1) + 1 FROM custom_emojis WHERE pack_id = $1`, favorites.ID,
	).Scan(&sortOrder); err != nil {
		return nil, mapDBError("next favorite emoji sort order", ctx, err)
	}
	keywordsArg, err := encodeJSONStringSliceArg(source.Keywords)
	if err != nil {
		return nil, invalidInputError("save custom emoji", err.Error())
	}
	boundArg, err := encodeJSONStringSliceArg(source.BoundEmojis)
	if err != nil {
		return nil, invalidInputError("save custom emoji", err.Error())
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO custom_emojis (
			id, pack_id, user_id, file_hash, name, keywords, bound_emojis,
			animated, width, height, sort_order, accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8, $9, $10, $11, $12, $12, $12)`,
		id.String(), favorites.ID, s.userID, source.FileHash, source.Name,
		keywordsArg, boundArg, source.Animated, nullableIntArgPtr(source.Width),
		nullableIntArgPtr(source.Height), sortOrder, now,
	); err != nil {
		return nil, mapDBError("save custom emoji", ctx, err)
	}
	rec, err := s.emojiCatalogByIDTx(ctx, tx, "save custom emoji", id.String())
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit save custom emoji", ctx, err)
	}
	return &CreateCustomEmojiResult{Created: true, Emoji: rec}, nil
}

// ListFavoriteEmojis ensures the caller has the implicit favorites pack and
// returns its live emojis in sort order.
func (s *EmojiPackStore) ListFavoriteEmojis(ctx context.Context) ([]*CustomEmojiRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("list favorite emojis", ctx); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin list favorite emojis transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	favorites, err := s.ensureFavoritesPackTx(ctx, tx, "list favorite emojis")
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM custom_emojis ce
		LEFT JOIN global_files gf ON gf.hash_id = ce.file_hash
		WHERE ce.pack_id = $1 AND ce.removed_at IS NULL
		ORDER BY ce.sort_order ASC, ce.created_at ASC, ce.id ASC`, emojiCatalogColumns), favorites.ID)
	if err != nil {
		return nil, mapDBError("list favorite emojis", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	emojis := make([]*CustomEmojiRecord, 0)
	for rows.Next() {
		rec, scanErr := scanEmojiCatalogRow(rows)
		if scanErr != nil {
			return nil, mapDBError("scan favorite emoji row", ctx, scanErr)
		}
		emojis = append(emojis, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate favorite emoji rows", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit list favorite emojis", ctx, err)
	}
	return emojis, nil
}

// ResolveCustomEmojis returns accessible custom emojis by id in request order.
// Removed emojis and packs still resolve so historical message tokens render.
func (s *EmojiPackStore) ResolveCustomEmojis(ctx context.Context, ids []string) ([]*CustomEmojiRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("resolve custom emojis", ctx); err != nil {
		return nil, err
	}
	normalized := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, invalidInputError("resolve custom emojis", "emoji ids must not contain blanks")
		}
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		normalized = append(normalized, id)
	}
	if len(normalized) == 0 {
		return []*CustomEmojiRecord{}, nil
	}
	b := &queryBuilder{}
	access := s.accessiblePackSQL(b, "p")
	query := fmt.Sprintf(`
		SELECT %s
		FROM custom_emojis ce
		INNER JOIN emoji_packs p ON p.id = ce.pack_id
		LEFT JOIN global_files gf ON gf.hash_id = ce.file_hash
		WHERE ce.id = ANY(%s::text[]) AND %s`,
		emojiCatalogColumns, b.add(normalized), access)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("resolve custom emojis", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	byID := make(map[string]*CustomEmojiRecord, len(normalized))
	for rows.Next() {
		rec, scanErr := scanEmojiCatalogRow(rows)
		if scanErr != nil {
			return nil, mapDBError("scan resolved emoji row", ctx, scanErr)
		}
		byID[rec.ID] = rec
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate resolved emoji rows", ctx, err)
	}
	out := make([]*CustomEmojiRecord, 0, len(normalized))
	for _, id := range normalized {
		if rec, ok := byID[id]; ok {
			out = append(out, rec)
		}
	}
	return out, nil
}
