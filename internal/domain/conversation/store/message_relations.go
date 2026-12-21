package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// MessagePluginRecord mirrors one public.message_plugins row keyed by the
// message id.
type MessagePluginRecord struct {
	ID           string
	ToolCallID   *string
	Type         *string
	APIName      *string
	Arguments    *string
	Identifier   *string
	State        any
	Error        any
	UserID       string
	ClientID     *string
	Intervention any
	WorkspaceID  *string
}

// MessageFileRecord is one messages_files link joined with the caller-visible
// files row. Name/FileType/Size/URL/Metadata are nil when the file is missing
// or outside caller scope; Inaccessible marks that tombstone.
type MessageFileRecord struct {
	FileID       string
	MessageID    string
	UserID       string
	WorkspaceID  *string
	Name         *string
	FileType     *string
	Size         *int64
	URL          *string
	Metadata     any
	Inaccessible bool
}

// MessageGroupRecord mirrors one public.message_groups row.
type MessageGroupRecord struct {
	ID              string
	TopicID         *string
	UserID          string
	ParentGroupID   *string
	ParentMessageID *string
	Title           *string
	Description     *string
	ClientID        *string
	AccessedAt      time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
	Type            *string
	Content         *string
	EditorData      any
	Metadata        map[string]any
	WorkspaceID     *string
}

// MessageTranslateRecord mirrors one public.message_translates row.
type MessageTranslateRecord struct {
	ID          string
	Content     *string
	From        *string
	To          *string
	UserID      string
	ClientID    *string
	WorkspaceID *string
}

// MessageTTSRecord mirrors one public.message_tts row.
type MessageTTSRecord struct {
	ID          string
	ContentMD5  *string
	FileID      *string
	Voice       *string
	UserID      string
	ClientID    *string
	WorkspaceID *string
}

// MessageRagQueryRecord mirrors one public.message_queries row.
type MessageRagQueryRecord struct {
	ID           string
	MessageID    string
	RewriteQuery *string
	UserQuery    *string
	EmbeddingsID *string
	UserID       string
	ClientID     *string
	WorkspaceID  *string
}

// MessageRagChunkRecord mirrors one message_query_chunks row joined with its
// chunk and caller-visible file metadata.
type MessageRagChunkRecord struct {
	ID         string
	MessageID  string
	ChunkID    string
	QueryID    string
	Similarity *float64
	FileID     *string
	Filename   *string
	FileType   *string
	FileURL    *string
	Text       *string
}

// MessageTaskDetailRecord mirrors the thread relation attached to a task
// message (threads.source_message_id = message.id).
type MessageTaskDetailRecord struct {
	ThreadID string
	Status   *string
	Title    *string
	Metadata map[string]any
}

// MessageRelations is the relation projection assembled for one message.
type MessageRelations struct {
	Plugin       *MessagePluginRecord
	Files        []MessageFileRecord
	MessageGroup *MessageGroupRecord
	Translate    *MessageTranslateRecord
	TTS          *MessageTTSRecord
	RagQueries   []MessageRagQueryRecord
	RagChunks    []MessageRagChunkRecord
	TaskDetail   *MessageTaskDetailRecord
}

func addStringPlaceholders(b *queryBuilder, values []string) string {
	placeholders := make([]string, len(values))
	for i, value := range values {
		placeholders[i] = b.add(value)
	}
	return strings.Join(placeholders, ", ")
}

func dedupeNonEmptyStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func ensureRelations(result map[string]*MessageRelations, messageID string) *MessageRelations {
	relations, ok := result[messageID]
	if !ok {
		relations = &MessageRelations{}
		result[messageID] = relations
	}
	return relations
}

// Relations assembles the relation projection for messageIDs inside caller
// scope. Child rows are always fenced by both the child table's ownership
// columns and a join to the visible live parent message, so a foreign or
// trashed message id can never leak attached rows.
func (s *MessageStore) Relations(
	ctx context.Context,
	messageIDs []string,
) (map[string]*MessageRelations, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("load message relations", ctx); err != nil {
		return nil, err
	}
	ids := dedupeNonEmptyStrings(messageIDs)
	result := make(map[string]*MessageRelations, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	if err := s.loadMessagePlugins(ctx, ids, result); err != nil {
		return nil, err
	}
	if err := s.loadMessageFiles(ctx, ids, result); err != nil {
		return nil, err
	}
	if err := s.loadMessageGroups(ctx, ids, result); err != nil {
		return nil, err
	}
	if err := s.loadMessageTranslates(ctx, ids, result); err != nil {
		return nil, err
	}
	if err := s.loadMessageTTS(ctx, ids, result); err != nil {
		return nil, err
	}
	if err := s.loadMessageRag(ctx, ids, result); err != nil {
		return nil, err
	}
	if err := s.loadMessageTaskDetails(ctx, ids, result); err != nil {
		return nil, err
	}
	return result, nil
}

func scanPluginRow(row rowScanner) (*MessagePluginRecord, error) {
	var (
		rec          MessagePluginRecord
		toolCallID   sql.NullString
		pluginType   sql.NullString
		apiName      sql.NullString
		arguments    sql.NullString
		identifier   sql.NullString
		stateRaw     []byte
		errorRaw     []byte
		clientID     sql.NullString
		intervention []byte
		workspaceID  sql.NullString
	)
	if err := row.Scan(
		&rec.ID, &toolCallID, &pluginType, &apiName, &arguments, &identifier,
		&stateRaw, &errorRaw, &rec.UserID, &clientID, &intervention, &workspaceID,
	); err != nil {
		return nil, err
	}
	state, err := decodeJSONValue(stateRaw)
	if err != nil {
		return nil, err
	}
	errorValue, err := decodeJSONValue(errorRaw)
	if err != nil {
		return nil, err
	}
	interventionValue, err := decodeJSONValue(intervention)
	if err != nil {
		return nil, err
	}
	rec.ToolCallID = nullableString(toolCallID)
	rec.Type = nullableString(pluginType)
	rec.APIName = nullableString(apiName)
	rec.Arguments = nullableString(arguments)
	rec.Identifier = nullableString(identifier)
	rec.State = state
	rec.Error = errorValue
	rec.ClientID = nullableString(clientID)
	rec.Intervention = interventionValue
	rec.WorkspaceID = nullableString(workspaceID)
	return &rec, nil
}

const messagePluginColumns = `message_plugins.id, message_plugins.tool_call_id,
	message_plugins.type, message_plugins.api_name, message_plugins.arguments,
	message_plugins.identifier, message_plugins.state, message_plugins.error,
	message_plugins.user_id, message_plugins.client_id, message_plugins.intervention,
	message_plugins.workspace_id`

func (s *MessageStore) loadMessagePlugins(
	ctx context.Context,
	ids []string,
	result map[string]*MessageRelations,
) error {
	b := &queryBuilder{}
	placeholders := addStringPlaceholders(b, ids)
	msgScope := s.messageOwnershipSQL(b)
	pluginScope := b.pluginScopeSQL(s.userID, s.workspaceID)
	query := fmt.Sprintf(`
		SELECT %s FROM message_plugins
		JOIN messages ON messages.id = message_plugins.id
		WHERE message_plugins.id IN (%s) AND %s AND %s`,
		messagePluginColumns, placeholders, msgScope, pluginScope,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return mapDBError("load message plugins", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		rec, scanErr := scanPluginRow(rows)
		if scanErr != nil {
			return mapDBError("scan message plugin", ctx, scanErr)
		}
		ensureRelations(result, rec.ID).Plugin = rec
	}
	if err := rows.Err(); err != nil {
		return mapDBError("iterate message plugins", ctx, err)
	}
	return nil
}

func (s *MessageStore) loadMessageFiles(
	ctx context.Context,
	ids []string,
	result map[string]*MessageRelations,
) error {
	b := &queryBuilder{}
	placeholders := addStringPlaceholders(b, ids)
	msgScope := s.messageOwnershipSQL(b)
	linkScope := b.workspaceScopeQualified("messages_files", s.userID, s.workspaceID, false, false, false)
	fileScope := b.workspaceScopeQualified("files", s.userID, s.workspaceID, true, true, false)
	query := fmt.Sprintf(`
		SELECT messages_files.file_id, messages_files.message_id,
			messages_files.user_id, messages_files.workspace_id,
			files.name, files.file_type, files.size, files.url, files.metadata
		FROM messages_files
		JOIN messages ON messages.id = messages_files.message_id
		LEFT JOIN files ON files.id = messages_files.file_id AND %s
		WHERE messages_files.message_id IN (%s) AND %s AND %s
		ORDER BY messages_files.message_id ASC, messages_files.file_id ASC`,
		fileScope, placeholders, msgScope, linkScope,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return mapDBError("load message files", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			rec         MessageFileRecord
			workspaceID sql.NullString
			name        sql.NullString
			fileType    sql.NullString
			size        sql.NullInt64
			url         sql.NullString
			metadataRaw []byte
		)
		if scanErr := rows.Scan(
			&rec.FileID, &rec.MessageID, &rec.UserID, &workspaceID,
			&name, &fileType, &size, &url, &metadataRaw,
		); scanErr != nil {
			return mapDBError("scan message file", ctx, scanErr)
		}
		rec.WorkspaceID = nullableString(workspaceID)
		rec.Name = nullableString(name)
		rec.FileType = nullableString(fileType)
		if size.Valid {
			value := size.Int64
			rec.Size = &value
		}
		rec.URL = nullableString(url)
		metadata, decodeErr := decodeJSONValue(metadataRaw)
		if decodeErr != nil {
			return mapDBError("decode message file metadata", ctx, decodeErr)
		}
		rec.Metadata = metadata
		rec.Inaccessible = !name.Valid
		relations := ensureRelations(result, rec.MessageID)
		relations.Files = append(relations.Files, rec)
	}
	if err := rows.Err(); err != nil {
		return mapDBError("iterate message files", ctx, err)
	}
	return nil
}

const messageGroupColumns = `message_groups.id, message_groups.topic_id,
	message_groups.user_id, message_groups.parent_group_id,
	message_groups.parent_message_id, message_groups.title,
	message_groups.description, message_groups.client_id,
	message_groups.accessed_at, message_groups.created_at, message_groups.updated_at,
	message_groups.type, message_groups.content, message_groups.editor_data,
	message_groups.metadata, message_groups.workspace_id`

func scanMessageGroup(row rowScanner) (*MessageGroupRecord, error) {
	var (
		rec             MessageGroupRecord
		topicID         sql.NullString
		parentGroupID   sql.NullString
		parentMessageID sql.NullString
		title           sql.NullString
		description     sql.NullString
		clientID        sql.NullString
		groupType       sql.NullString
		content         sql.NullString
		editorRaw       []byte
		metadataRaw     []byte
		workspaceID     sql.NullString
	)
	if err := row.Scan(
		&rec.ID, &topicID, &rec.UserID, &parentGroupID, &parentMessageID,
		&title, &description, &clientID, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt,
		&groupType, &content, &editorRaw, &metadataRaw, &workspaceID,
	); err != nil {
		return nil, err
	}
	editorData, err := decodeJSONValue(editorRaw)
	if err != nil {
		return nil, err
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.TopicID = nullableString(topicID)
	rec.ParentGroupID = nullableString(parentGroupID)
	rec.ParentMessageID = nullableString(parentMessageID)
	rec.Title = nullableString(title)
	rec.Description = nullableString(description)
	rec.ClientID = nullableString(clientID)
	rec.Type = nullableString(groupType)
	rec.Content = nullableString(content)
	rec.EditorData = editorData
	rec.Metadata = metadata
	rec.WorkspaceID = nullableString(workspaceID)
	return &rec, nil
}

func (s *MessageStore) loadMessageGroups(
	ctx context.Context,
	ids []string,
	result map[string]*MessageRelations,
) error {
	b := &queryBuilder{}
	placeholders := addStringPlaceholders(b, ids)
	msgScope := s.messageOwnershipSQL(b)
	groupScope := b.messageGroupScopeSQL(s.userID, s.workspaceID)
	query := fmt.Sprintf(`
		SELECT messages.id, %s
		FROM messages
		JOIN message_groups ON message_groups.id = messages.message_group_id AND %s
		WHERE messages.id IN (%s) AND %s`,
		messageGroupColumns, groupScope, placeholders, msgScope,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return mapDBError("load message groups", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var messageID string
		group, scanErr := scanMessageGroupWithPrefix(rows, &messageID)
		if scanErr != nil {
			return mapDBError("scan message group", ctx, scanErr)
		}
		ensureRelations(result, messageID).MessageGroup = group
	}
	if err := rows.Err(); err != nil {
		return mapDBError("iterate message groups", ctx, err)
	}
	return nil
}

func scanMessageGroupWithPrefix(row rowScanner, messageID *string) (*MessageGroupRecord, error) {
	var (
		rec             MessageGroupRecord
		topicID         sql.NullString
		parentGroupID   sql.NullString
		parentMessageID sql.NullString
		title           sql.NullString
		description     sql.NullString
		clientID        sql.NullString
		groupType       sql.NullString
		content         sql.NullString
		editorRaw       []byte
		metadataRaw     []byte
		workspaceID     sql.NullString
	)
	if err := row.Scan(
		messageID, &rec.ID, &topicID, &rec.UserID, &parentGroupID, &parentMessageID,
		&title, &description, &clientID, &rec.AccessedAt, &rec.CreatedAt, &rec.UpdatedAt,
		&groupType, &content, &editorRaw, &metadataRaw, &workspaceID,
	); err != nil {
		return nil, err
	}
	editorData, err := decodeJSONValue(editorRaw)
	if err != nil {
		return nil, err
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	rec.TopicID = nullableString(topicID)
	rec.ParentGroupID = nullableString(parentGroupID)
	rec.ParentMessageID = nullableString(parentMessageID)
	rec.Title = nullableString(title)
	rec.Description = nullableString(description)
	rec.ClientID = nullableString(clientID)
	rec.Type = nullableString(groupType)
	rec.Content = nullableString(content)
	rec.EditorData = editorData
	rec.Metadata = metadata
	rec.WorkspaceID = nullableString(workspaceID)
	return &rec, nil
}

// MessageGroupByID returns one visible message_groups row in caller scope.
func (s *MessageStore) MessageGroupByID(
	ctx context.Context,
	id string,
) (*MessageGroupRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find message group", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, nil
	}
	b := &queryBuilder{}
	idExpr := b.add(id)
	scope := b.messageGroupScopeSQL(s.userID, s.workspaceID)
	query := fmt.Sprintf(
		`SELECT %s FROM message_groups WHERE message_groups.id = %s AND %s LIMIT 1`,
		messageGroupColumns, idExpr, scope,
	)
	rec, err := scanMessageGroup(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find message group", ctx, err)
	}
	return rec, nil
}

func (s *MessageStore) loadMessageTranslates(
	ctx context.Context,
	ids []string,
	result map[string]*MessageRelations,
) error {
	b := &queryBuilder{}
	placeholders := addStringPlaceholders(b, ids)
	msgScope := s.messageOwnershipSQL(b)
	translateScope := b.workspaceScopeQualified("message_translates", s.userID, s.workspaceID, false, false, false)
	query := fmt.Sprintf(`
		SELECT message_translates.id, message_translates.content,
			message_translates."from", message_translates."to",
			message_translates.user_id, message_translates.client_id,
			message_translates.workspace_id
		FROM message_translates
		JOIN messages ON messages.id = message_translates.id
		WHERE message_translates.id IN (%s) AND %s AND %s`,
		placeholders, msgScope, translateScope,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return mapDBError("load message translates", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			rec         MessageTranslateRecord
			content     sql.NullString
			from        sql.NullString
			to          sql.NullString
			clientID    sql.NullString
			workspaceID sql.NullString
		)
		if scanErr := rows.Scan(
			&rec.ID, &content, &from, &to, &rec.UserID, &clientID, &workspaceID,
		); scanErr != nil {
			return mapDBError("scan message translate", ctx, scanErr)
		}
		rec.Content = nullableString(content)
		rec.From = nullableString(from)
		rec.To = nullableString(to)
		rec.ClientID = nullableString(clientID)
		rec.WorkspaceID = nullableString(workspaceID)
		ensureRelations(result, rec.ID).Translate = &rec
	}
	if err := rows.Err(); err != nil {
		return mapDBError("iterate message translates", ctx, err)
	}
	return nil
}

func (s *MessageStore) loadMessageTTS(
	ctx context.Context,
	ids []string,
	result map[string]*MessageRelations,
) error {
	b := &queryBuilder{}
	placeholders := addStringPlaceholders(b, ids)
	msgScope := s.messageOwnershipSQL(b)
	ttsScope := b.workspaceScopeQualified("message_tts", s.userID, s.workspaceID, false, false, false)
	query := fmt.Sprintf(`
		SELECT message_tts.id, message_tts.content_md5, message_tts.file_id,
			message_tts.voice, message_tts.user_id, message_tts.client_id,
			message_tts.workspace_id
		FROM message_tts
		JOIN messages ON messages.id = message_tts.id
		WHERE message_tts.id IN (%s) AND %s AND %s`,
		placeholders, msgScope, ttsScope,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return mapDBError("load message tts", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			rec         MessageTTSRecord
			contentMD5  sql.NullString
			fileID      sql.NullString
			voice       sql.NullString
			clientID    sql.NullString
			workspaceID sql.NullString
		)
		if scanErr := rows.Scan(
			&rec.ID, &contentMD5, &fileID, &voice, &rec.UserID, &clientID, &workspaceID,
		); scanErr != nil {
			return mapDBError("scan message tts", ctx, scanErr)
		}
		rec.ContentMD5 = nullableString(contentMD5)
		rec.FileID = nullableString(fileID)
		rec.Voice = nullableString(voice)
		rec.ClientID = nullableString(clientID)
		rec.WorkspaceID = nullableString(workspaceID)
		ensureRelations(result, rec.ID).TTS = &rec
	}
	if err := rows.Err(); err != nil {
		return mapDBError("iterate message tts", ctx, err)
	}
	return nil
}

func (s *MessageStore) loadMessageRag(
	ctx context.Context,
	ids []string,
	result map[string]*MessageRelations,
) error {
	b := &queryBuilder{}
	placeholders := addStringPlaceholders(b, ids)
	msgScope := s.messageOwnershipSQL(b)
	queryScope := b.workspaceScopeQualified("message_queries", s.userID, s.workspaceID, false, false, false)
	query := fmt.Sprintf(`
		SELECT message_queries.id::text, message_queries.message_id,
			message_queries.rewrite_query, message_queries.user_query,
			message_queries.embeddings_id::text, message_queries.user_id,
			message_queries.client_id, message_queries.workspace_id
		FROM message_queries
		JOIN messages ON messages.id = message_queries.message_id
		WHERE message_queries.message_id IN (%s) AND %s AND %s
		ORDER BY message_queries.id::text ASC`,
		placeholders, msgScope, queryScope,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return mapDBError("load message queries", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			rec          MessageRagQueryRecord
			rewriteQuery sql.NullString
			userQuery    sql.NullString
			embeddingsID sql.NullString
			clientID     sql.NullString
			workspaceID  sql.NullString
		)
		if scanErr := rows.Scan(
			&rec.ID, &rec.MessageID, &rewriteQuery, &userQuery, &embeddingsID,
			&rec.UserID, &clientID, &workspaceID,
		); scanErr != nil {
			return mapDBError("scan message query", ctx, scanErr)
		}
		rec.RewriteQuery = nullableString(rewriteQuery)
		rec.UserQuery = nullableString(userQuery)
		rec.EmbeddingsID = nullableString(embeddingsID)
		rec.ClientID = nullableString(clientID)
		rec.WorkspaceID = nullableString(workspaceID)
		rel := ensureRelations(result, rec.MessageID)
		rel.RagQueries = append(rel.RagQueries, rec)
	}
	if err := rows.Err(); err != nil {
		return mapDBError("iterate message queries", ctx, err)
	}
	_ = rows.Close()

	chunkBuilder := &queryBuilder{}
	chunkPlaceholders := addStringPlaceholders(chunkBuilder, ids)
	chunkMsgScope := s.messageOwnershipSQL(chunkBuilder)
	chunkScope := chunkBuilder.workspaceScopeQualified(
		"message_query_chunks", s.userID, s.workspaceID, false, false, false,
	)
	fileScope := chunkBuilder.workspaceScopeQualified(
		"files", s.userID, s.workspaceID, true, true, false,
	)
	chunkQuery := fmt.Sprintf(`
		SELECT message_query_chunks.chunk_id::text, message_query_chunks.id,
			message_query_chunks.chunk_id::text, message_query_chunks.query_id::text,
			message_query_chunks.similarity::double precision,
			files.id, files.name, files.file_type, files.url, chunks.text
		FROM message_query_chunks
		JOIN messages ON messages.id = message_query_chunks.id
		JOIN file_chunks ON file_chunks.chunk_id = message_query_chunks.chunk_id
		JOIN files ON files.id = file_chunks.file_id AND %s
		LEFT JOIN chunks ON chunks.id = message_query_chunks.chunk_id
		WHERE message_query_chunks.id IN (%s) AND %s AND %s
		ORDER BY message_query_chunks.id ASC, message_query_chunks.chunk_id ASC`,
		fileScope, chunkPlaceholders, chunkMsgScope, chunkScope,
	)
	chunkRows, err := s.db.QueryContext(ctx, chunkQuery, chunkBuilder.args...)
	if err != nil {
		return mapDBError("load message query chunks", ctx, err)
	}
	defer func() { _ = chunkRows.Close() }()
	for chunkRows.Next() {
		var (
			rec        MessageRagChunkRecord
			similarity sql.NullFloat64
			fileID     sql.NullString
			filename   sql.NullString
			fileType   sql.NullString
			fileURL    sql.NullString
			text       sql.NullString
		)
		if scanErr := chunkRows.Scan(
			&rec.ID, &rec.MessageID, &rec.ChunkID, &rec.QueryID, &similarity,
			&fileID, &filename, &fileType, &fileURL, &text,
		); scanErr != nil {
			return mapDBError("scan message query chunk", ctx, scanErr)
		}
		if similarity.Valid {
			value := similarity.Float64
			rec.Similarity = &value
		}
		rec.FileID = nullableString(fileID)
		rec.Filename = nullableString(filename)
		rec.FileType = nullableString(fileType)
		rec.FileURL = nullableString(fileURL)
		rec.Text = nullableString(text)
		rel := ensureRelations(result, rec.MessageID)
		rel.RagChunks = append(rel.RagChunks, rec)
	}
	if err := chunkRows.Err(); err != nil {
		return mapDBError("iterate message query chunks", ctx, err)
	}
	return nil
}

func (s *MessageStore) loadMessageTaskDetails(
	ctx context.Context,
	ids []string,
	result map[string]*MessageRelations,
) error {
	b := &queryBuilder{}
	placeholders := addStringPlaceholders(b, ids)
	msgScope := s.messageOwnershipSQL(b)
	threadScope := b.threadScopeSQL(s.userID, s.workspaceID)
	query := fmt.Sprintf(`
		SELECT threads.source_message_id, threads.id, threads.status,
			threads.title, threads.metadata
		FROM threads
		JOIN messages ON messages.id = threads.source_message_id
		WHERE threads.source_message_id IN (%s) AND %s AND %s
			AND messages.role = 'task'
		ORDER BY threads.created_at ASC, threads.id ASC`,
		placeholders, msgScope, threadScope,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return mapDBError("load message task threads", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			messageID   string
			rec         MessageTaskDetailRecord
			status      sql.NullString
			title       sql.NullString
			metadataRaw []byte
		)
		if scanErr := rows.Scan(&messageID, &rec.ThreadID, &status, &title, &metadataRaw); scanErr != nil {
			return mapDBError("scan message task thread", ctx, scanErr)
		}
		rec.Status = nullableString(status)
		rec.Title = nullableString(title)
		metadata, decodeErr := decodeJSONObject(metadataRaw)
		if decodeErr != nil {
			return mapDBError("decode message task thread metadata", ctx, decodeErr)
		}
		rec.Metadata = metadata
		rel := ensureRelations(result, messageID)
		if rel.TaskDetail == nil {
			detail := rec
			rel.TaskDetail = &detail
		}
	}
	if err := rows.Err(); err != nil {
		return mapDBError("iterate message task threads", ctx, err)
	}
	return nil
}

const messagePluginReturningColumns = `id, tool_call_id, type, api_name, arguments, identifier, state, error, user_id, client_id, intervention, workspace_id`
const messageGroupReturningColumns = `id, topic_id, user_id, parent_group_id, parent_message_id, title, description, client_id, accessed_at, created_at, updated_at, type, content, editor_data, metadata, workspace_id`
