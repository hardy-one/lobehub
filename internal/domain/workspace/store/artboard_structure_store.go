package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// GetStructure loads all pages, rounds, groups, boards and edges of an
// artboard that is visible in the caller scope.
func (s *ArtboardStore) GetStructure(
	ctx context.Context,
	artboardID string,
) (*ArtboardStructureRecord, error) {
	artboard, err := s.FindByID(ctx, artboardID)
	if err != nil {
		return nil, err
	}
	if artboard == nil {
		return nil, ErrArtboardNotFound
	}
	structure := &ArtboardStructureRecord{
		Pages: []ArtboardPageRecord{}, Rounds: []ArtboardRoundRecord{},
		Groups: []ArtboardGroupRecord{}, Boards: []ArtboardBoardRecord{},
		Edges: []ArtboardEdgeRecord{},
	}
	rows, err := s.q.QueryContext(ctx, `
		SELECT id, artboard_id, name, sort_order
		FROM artboard_pages
		WHERE artboard_id = $1
		ORDER BY sort_order ASC, created_at ASC`, artboardID)
	if err != nil {
		return nil, mapDBError("list artboard pages", ctx, err)
	}
	for rows.Next() {
		var page ArtboardPageRecord
		if scanErr := rows.Scan(&page.ID, &page.ArtboardID, &page.Name, &page.SortOrder); scanErr != nil {
			_ = rows.Close()
			return nil, mapDBError("scan artboard page", ctx, scanErr)
		}
		structure.Pages = append(structure.Pages, page)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, mapDBError("iterate artboard pages", ctx, err)
	}
	_ = rows.Close()

	roundRows, err := s.q.QueryContext(ctx, `
		SELECT id::text, artboard_id, page_id, title, status,
			recommended_board_id::text, chosen_board_id::text, metadata
		FROM artboard_rounds
		WHERE artboard_id = $1
		ORDER BY created_at ASC`, artboardID)
	if err != nil {
		return nil, mapDBError("list artboard rounds", ctx, err)
	}
	for roundRows.Next() {
		var (
			rec                 ArtboardRoundRecord
			recommended, chosen sql.NullString
			metadata            []byte
		)
		if scanErr := roundRows.Scan(
			&rec.ID, &rec.ArtboardID, &rec.PageID, &rec.Title, &rec.Status,
			&recommended, &chosen, &metadata,
		); scanErr != nil {
			_ = roundRows.Close()
			return nil, mapDBError("scan artboard round", ctx, scanErr)
		}
		rec.RecommendedBoardID = nullableString(recommended)
		rec.ChosenBoardID = nullableString(chosen)
		rec.Metadata, _ = decodeJSONObject(metadata)
		structure.Rounds = append(structure.Rounds, rec)
	}
	if err := roundRows.Err(); err != nil {
		_ = roundRows.Close()
		return nil, mapDBError("iterate artboard rounds", ctx, err)
	}
	_ = roundRows.Close()

	groupRows, err := s.q.QueryContext(ctx, `
		SELECT id, artboard_id, page_id, kind, title, description, rect, metadata
		FROM artboard_groups
		WHERE artboard_id = $1
		ORDER BY created_at ASC`, artboardID)
	if err != nil {
		return nil, mapDBError("list artboard groups", ctx, err)
	}
	for groupRows.Next() {
		var (
			rec         ArtboardGroupRecord
			description sql.NullString
			rectRaw     []byte
			metadata    []byte
		)
		if scanErr := groupRows.Scan(
			&rec.ID, &rec.ArtboardID, &rec.PageID, &rec.Kind, &rec.Title,
			&description, &rectRaw, &metadata,
		); scanErr != nil {
			_ = groupRows.Close()
			return nil, mapDBError("scan artboard group", ctx, scanErr)
		}
		rec.Description = nullableString(description)
		if unmarshalErr := json.Unmarshal(rectRaw, &rec.Rect); unmarshalErr != nil {
			_ = groupRows.Close()
			return nil, unmarshalErr
		}
		rec.Metadata, _ = decodeJSONObject(metadata)
		structure.Groups = append(structure.Groups, rec)
	}
	if err := groupRows.Err(); err != nil {
		_ = groupRows.Close()
		return nil, mapDBError("iterate artboard groups", ctx, err)
	}
	_ = groupRows.Close()

	boardRows, err := s.q.QueryContext(ctx, `
		SELECT id::text, artboard_id, page_id, group_id, round_id::text,
			project_id, type, title, description, expected, rect, source_path,
			metadata
		FROM artboard_boards
		WHERE artboard_id = $1
		ORDER BY created_at ASC, id ASC`, artboardID)
	if err != nil {
		return nil, mapDBError("list artboard boards", ctx, err)
	}
	for boardRows.Next() {
		var (
			rec                   ArtboardBoardRecord
			groupRaw, roundRaw    sql.NullString
			description, expected sql.NullString
			sourcePath            sql.NullString
			projectRaw            sql.NullString
			rectRaw, metadata     []byte
		)
		if scanErr := boardRows.Scan(
			&rec.ID, &rec.ArtboardID, &rec.PageID, &groupRaw, &roundRaw,
			&projectRaw, &rec.Type, &rec.Title, &description, &expected,
			&rectRaw, &sourcePath, &metadata,
		); scanErr != nil {
			_ = boardRows.Close()
			return nil, mapDBError("scan artboard board", ctx, scanErr)
		}
		rec.GroupID = nullableString(groupRaw)
		rec.RoundID = nullableString(roundRaw)
		rec.ProjectID = nullableString(projectRaw)
		rec.Description = nullableString(description)
		rec.Expected = nullableString(expected)
		rec.SourcePath = nullableString(sourcePath)
		if unmarshalErr := json.Unmarshal(rectRaw, &rec.Rect); unmarshalErr != nil {
			_ = boardRows.Close()
			return nil, unmarshalErr
		}
		rec.Metadata, _ = decodeJSONObject(metadata)
		structure.Boards = append(structure.Boards, rec)
	}
	if err := boardRows.Err(); err != nil {
		_ = boardRows.Close()
		return nil, mapDBError("iterate artboard boards", ctx, err)
	}
	_ = boardRows.Close()

	edgeRows, err := s.q.QueryContext(ctx, `
		SELECT id::text, artboard_id, source_board_id::text,
			target_board_id::text, label, condition, is_default, sort_order
		FROM artboard_edges
		WHERE artboard_id = $1
		ORDER BY created_at ASC`, artboardID)
	if err != nil {
		return nil, mapDBError("list artboard edges", ctx, err)
	}
	for edgeRows.Next() {
		var rec ArtboardEdgeRecord
		var condition sql.NullString
		if scanErr := edgeRows.Scan(
			&rec.ID, &rec.ArtboardID, &rec.SourceBoardID, &rec.TargetBoardID,
			&rec.Label, &condition, &rec.IsDefault, &rec.SortOrder,
		); scanErr != nil {
			_ = edgeRows.Close()
			return nil, mapDBError("scan artboard edge", ctx, scanErr)
		}
		rec.Condition = nullableString(condition)
		structure.Edges = append(structure.Edges, rec)
	}
	if err := edgeRows.Err(); err != nil {
		_ = edgeRows.Close()
		return nil, mapDBError("iterate artboard edges", ctx, err)
	}
	_ = edgeRows.Close()
	return structure, nil
}
