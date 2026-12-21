package wiring

import (
	"context"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

const (
	artboardGroupPaddingTop    = 144.0
	artboardGroupPaddingSide   = 48.0
	artboardGroupPaddingBottom = 48.0
	artboardDefaultBoardWidth  = 640.0
	artboardDefaultBoardHeight = 400.0
)

type artboardOpError struct {
	code    string
	message string
}

func (e *artboardOpError) Error() string {
	if e == nil {
		return ""
	}
	return e.message
}

func artboardOpFail(code, message string) error {
	return &artboardOpError{code: code, message: message}
}

type artboardDraftBoard struct {
	rec      store.ArtboardBoardRecord
	pageRect store.ArtboardRect
	stored   store.ArtboardRect
}

type artboardDraft struct {
	store          *store.ArtboardStore
	artboard       *store.ArtboardRecord
	pages          []store.ArtboardPageRecord
	rounds         []store.ArtboardRoundRecord
	groups         []store.ArtboardGroupRecord
	boards         []artboardDraftBoard
	edges          []store.ArtboardEdgeRecord
	refs           map[string]string
	changed        []string
	changedSet     map[string]bool
	placeholderPID string
}

type artboardOpsOptions struct {
	adoptPlaceholderPage bool
}

func applyArtboardOps(
	ctx context.Context,
	artboardStore *store.ArtboardStore,
	artboard *store.ArtboardRecord,
	ops []map[string]any,
	options artboardOpsOptions,
) ([]string, error) {
	structure, err := artboardStore.GetStructure(ctx, artboard.ID)
	if err != nil {
		return nil, err
	}
	draft := &artboardDraft{
		store:      artboardStore,
		artboard:   artboard,
		pages:      append([]store.ArtboardPageRecord{}, structure.Pages...),
		rounds:     append([]store.ArtboardRoundRecord{}, structure.Rounds...),
		groups:     append([]store.ArtboardGroupRecord{}, structure.Groups...),
		edges:      append([]store.ArtboardEdgeRecord{}, structure.Edges...),
		refs:       map[string]string{},
		changedSet: map[string]bool{},
	}
	origins := map[string]store.ArtboardRect{}
	for _, group := range draft.groups {
		origins[group.ID] = group.Rect
	}
	for _, board := range structure.Boards {
		pageRect := board.Rect
		if board.GroupID != nil {
			if origin, ok := origins[*board.GroupID]; ok {
				pageRect.X += origin.X
				pageRect.Y += origin.Y
			}
		}
		draft.boards = append(draft.boards, artboardDraftBoard{
			rec: board, pageRect: pageRect, stored: board.Rect,
		})
	}
	if options.adoptPlaceholderPage && len(draft.pages) == 1 {
		draft.placeholderPID = draft.pages[0].ID
	}

	for index, raw := range ops {
		ref, _ := raw["ref"].(string)
		ref = strings.TrimSpace(ref)
		if ref != "" {
			if _, exists := draft.refs[ref]; exists {
				return nil, &artboardOpError{
					code:    "invalid",
					message: fmt.Sprintf("ref %q is used twice in this batch (op %d)", ref, index),
				}
			}
		}
		resolved := resolveArtboardOpRefs(raw, draft.refs)
		createdID, applyErr := draft.apply(ctx, resolved)
		if applyErr != nil {
			if opErr, ok := applyErr.(*artboardOpError); ok {
				return nil, &artboardOpError{
					code:    opErr.code,
					message: fmt.Sprintf("%s (op %d)", opErr.message, index),
				}
			}
			return nil, applyErr
		}
		if ref != "" && createdID != "" {
			draft.refs[ref] = createdID
		}
	}
	if err := draft.flushLayout(ctx); err != nil {
		return nil, err
	}
	return draft.changed, nil
}

func resolveArtboardOpRefs(raw map[string]any, refs map[string]string) map[string]any {
	resolve := func(value any) any {
		if text, ok := value.(string); ok {
			if target, exists := refs[text]; exists {
				return target
			}
		}
		return value
	}
	copyMap := func(source map[string]any) map[string]any {
		target := make(map[string]any, len(source))
		for key, value := range source {
			target[key] = value
		}
		return target
	}
	result := copyMap(raw)
	for _, key := range []string{"id", "boardId"} {
		if value, exists := result[key]; exists {
			result[key] = resolve(value)
		}
	}
	if nested, ok := raw["round"].(map[string]any); ok {
		copied := copyMap(nested)
		if value, exists := copied["pageId"]; exists {
			copied["pageId"] = resolve(value)
		}
		result["round"] = copied
	}
	if nested, ok := raw["group"].(map[string]any); ok {
		copied := copyMap(nested)
		if value, exists := copied["pageId"]; exists {
			copied["pageId"] = resolve(value)
		}
		result["group"] = copied
	}
	if nested, ok := raw["board"].(map[string]any); ok {
		copied := copyMap(nested)
		for _, key := range []string{"groupId", "pageId", "roundId"} {
			if value, exists := copied[key]; exists {
				copied[key] = resolve(value)
			}
		}
		result["board"] = copied
	}
	if nested, ok := raw["patch"].(map[string]any); ok {
		copied := copyMap(nested)
		for _, key := range []string{"groupId", "roundId"} {
			if value, exists := copied[key]; exists && value != nil {
				copied[key] = resolve(value)
			}
		}
		result["patch"] = copied
	}
	if nested, ok := raw["edge"].(map[string]any); ok {
		copied := copyMap(nested)
		for _, key := range []string{"from", "to"} {
			if value, exists := copied[key]; exists {
				copied[key] = resolve(value)
			}
		}
		result["edge"] = copied
	}
	return result
}

func (d *artboardDraft) touch(id string) {
	if id == "" || d.changedSet[id] {
		return
	}
	d.changedSet[id] = true
	d.changed = append(d.changed, id)
}

func (d *artboardDraft) page(id string) (*store.ArtboardPageRecord, error) {
	if id == "" {
		if len(d.pages) == 0 {
			return nil, artboardOpFail("not_found", "artboard has no page")
		}
		return &d.pages[0], nil
	}
	for index := range d.pages {
		if d.pages[index].ID == id {
			return &d.pages[index], nil
		}
	}
	return nil, artboardOpFail("not_found", fmt.Sprintf("No page %s", id))
}

func (d *artboardDraft) roundIndex(id string) (int, error) {
	for index := range d.rounds {
		if d.rounds[index].ID == id {
			return index, nil
		}
	}
	return -1, artboardOpFail("not_found", fmt.Sprintf("No round %s", id))
}

func (d *artboardDraft) groupIndex(id string) (int, error) {
	for index := range d.groups {
		if d.groups[index].ID == id {
			return index, nil
		}
	}
	return -1, artboardOpFail("not_found", fmt.Sprintf("No group %s", id))
}

func (d *artboardDraft) boardIndex(id string) (int, error) {
	for index := range d.boards {
		if d.boards[index].rec.ID == id {
			return index, nil
		}
	}
	return -1, artboardOpFail("not_found", fmt.Sprintf("No board %s", id))
}

func (d *artboardDraft) inJourney(groupID *string) bool {
	if groupID == nil || *groupID == "" {
		return false
	}
	index, err := d.groupIndex(*groupID)
	return err == nil && d.groups[index].Kind == "journey"
}

func (d *artboardDraft) assertJourneyOpen(action string) error {
	if d.artboard.Phase == "finalized" {
		return artboardOpFail(
			"locked", fmt.Sprintf("The journey is finalized; %s can no longer change", action),
		)
	}
	return nil
}

func (d *artboardDraft) assertNoOtherJourney(exceptID string) error {
	for _, group := range d.groups {
		if group.Kind == "journey" && group.ID != exceptID {
			return artboardOpFail("invalid", "The board already has a journey group")
		}
	}
	return nil
}

func (d *artboardDraft) assertPlacement(
	pageID string,
	group *store.ArtboardGroupRecord,
	round *store.ArtboardRoundRecord,
	boardID string,
) error {
	if group != nil && group.PageID != pageID {
		return artboardOpFail("invalid", "A board is on the page of its group")
	}
	if round != nil && round.PageID != pageID {
		return artboardOpFail("invalid", "A board is on the page of its round")
	}
	if group != nil && group.Kind == "options" && round == nil {
		return artboardOpFail(
			"invalid",
			"A board in an options group is an option of a round; add a round and pass its id as roundId",
		)
	}
	if round != nil && (group == nil || group.Kind != "options") {
		return artboardOpFail("invalid", "Only a board in an options group can be an option of a round")
	}
	if round == nil || group == nil {
		return nil
	}
	for _, board := range d.boards {
		if board.rec.ID == boardID {
			continue
		}
		if board.rec.RoundID != nil && *board.rec.RoundID == round.ID &&
			(board.rec.GroupID == nil || *board.rec.GroupID != group.ID) {
			return artboardOpFail(
				"invalid", fmt.Sprintf("Round %s already has options in another group", round.ID),
			)
		}
		if board.rec.GroupID != nil && *board.rec.GroupID == group.ID &&
			board.rec.RoundID != nil && *board.rec.RoundID != round.ID {
			return artboardOpFail(
				"invalid", fmt.Sprintf("Group %s already holds the options of another round", group.ID),
			)
		}
	}
	return nil
}

func (d *artboardDraft) apply(ctx context.Context, op map[string]any) (string, error) {
	opType, _ := op["type"].(string)
	switch opType {
	case "addPage":
		return d.addPage(ctx, op)
	case "updatePage":
		return "", d.updatePage(ctx, op)
	case "removePage":
		return "", d.removePage(ctx, op)
	case "addRound":
		return d.addRound(ctx, op)
	case "updateRound":
		return "", d.updateRound(ctx, op)
	case "addGroup":
		return d.addGroup(ctx, op)
	case "updateGroup":
		return "", d.updateGroup(ctx, op)
	case "removeGroup":
		return "", d.removeGroup(ctx, op)
	case "addBoard":
		return d.addBoard(ctx, op)
	case "updateBoard":
		return "", d.updateBoard(ctx, op)
	case "removeBoard":
		return "", d.removeBoard(ctx, op)
	case "addEdge":
		return d.addEdge(ctx, op)
	case "removeEdge":
		return "", d.removeEdge(ctx, op)
	case "setCheck":
		return "", d.setCheck(ctx, op)
	default:
		return "", artboardOpFail("invalid", fmt.Sprintf("unsupported op %q", opType))
	}
}

func (d *artboardDraft) addPage(ctx context.Context, op map[string]any) (string, error) {
	page, _ := op["page"].(map[string]any)
	name, _ := page["name"].(string)
	name = strings.TrimSpace(name)
	if name == "" {
		return "", artboardOpFail("invalid", "addPage.page.name is required")
	}
	if id := d.placeholderPID; id != "" {
		d.placeholderPID = ""
		used := false
		for _, round := range d.rounds {
			if round.PageID == id {
				used = true
				break
			}
		}
		for _, group := range d.groups {
			if group.PageID == id {
				used = true
				break
			}
		}
		for _, board := range d.boards {
			if board.rec.PageID == id {
				used = true
				break
			}
		}
		if !used {
			updated, err := d.store.UpdatePage(ctx, d.artboard.ID, id, name)
			if err != nil {
				return "", err
			}
			for index := range d.pages {
				if d.pages[index].ID == id {
					d.pages[index] = *updated
				}
			}
			d.touch(id)
			return id, nil
		}
	}
	row, err := d.store.CreatePage(ctx, d.artboard.ID, name)
	if err != nil {
		return "", err
	}
	d.pages = append(d.pages, *row)
	d.touch(row.ID)
	return row.ID, nil
}

func (d *artboardDraft) updatePage(ctx context.Context, op map[string]any) error {
	id, _ := op["id"].(string)
	if _, err := d.page(id); err != nil {
		return err
	}
	patch, _ := op["patch"].(map[string]any)
	name, _ := patch["name"].(string)
	name = strings.TrimSpace(name)
	if name == "" {
		return artboardOpFail("invalid", "updatePage.patch.name is required")
	}
	row, err := d.store.UpdatePage(ctx, d.artboard.ID, id, name)
	if err != nil {
		return err
	}
	for index := range d.pages {
		if d.pages[index].ID == id {
			d.pages[index] = *row
		}
	}
	d.touch(id)
	return nil
}

func (d *artboardDraft) removePage(ctx context.Context, op map[string]any) error {
	id, _ := op["id"].(string)
	if _, err := d.page(id); err != nil {
		return err
	}
	if err := d.store.DeletePage(ctx, d.artboard.ID, id); err != nil {
		return err
	}
	for index := range d.pages {
		if d.pages[index].ID == id {
			d.pages = append(d.pages[:index], d.pages[index+1:]...)
			break
		}
	}
	d.touch(id)
	return nil
}

func (d *artboardDraft) addRound(ctx context.Context, op map[string]any) (string, error) {
	round, _ := op["round"].(map[string]any)
	title, _ := round["title"].(string)
	title = strings.TrimSpace(title)
	if title == "" {
		return "", artboardOpFail("invalid", "addRound.round.title is required")
	}
	pageID, _ := round["pageId"].(string)
	page, err := d.page(pageID)
	if err != nil {
		return "", err
	}
	var metadata map[string]any
	if batchID, _ := round["batchId"].(string); strings.TrimSpace(batchID) != "" {
		metadata = map[string]any{"batchId": strings.TrimSpace(batchID)}
	}
	row, err := d.store.CreateRound(ctx, d.artboard.ID, page.ID, title, metadata)
	if err != nil {
		return "", err
	}
	d.rounds = append(d.rounds, *row)
	d.touch(row.ID)
	return row.ID, nil
}

func (d *artboardDraft) updateRound(ctx context.Context, op map[string]any) error {
	id, _ := op["id"].(string)
	index, err := d.roundIndex(id)
	if err != nil {
		return err
	}
	patch, _ := op["patch"].(map[string]any)
	title, _ := patch["title"].(string)
	title = strings.TrimSpace(title)
	if title == "" {
		return artboardOpFail("invalid", "updateRound.patch.title is required")
	}
	row, err := d.store.UpdateRound(ctx, id, store.ArtboardRoundPatch{Title: &title})
	if err != nil {
		return err
	}
	d.rounds[index] = *row
	d.touch(id)
	return nil
}

func (d *artboardDraft) addGroup(ctx context.Context, op map[string]any) (string, error) {
	group, _ := op["group"].(map[string]any)
	kind, _ := group["kind"].(string)
	if !validArtboardGroupKind(kind) {
		return "", artboardOpFail("invalid", "addGroup.group.kind is invalid")
	}
	title, _ := group["title"].(string)
	pageID, _ := group["pageId"].(string)
	page, err := d.page(pageID)
	if err != nil {
		return "", err
	}
	if kind == "journey" {
		if err := d.assertNoOtherJourney(""); err != nil {
			return "", err
		}
	}
	desc, _ := group["desc"].(string)
	var description *string
	if _, exists := group["desc"]; exists {
		description = &desc
	}
	row, err := d.store.CreateGroup(
		ctx, d.artboard.ID, page.ID, kind, title, description, store.ArtboardRect{},
	)
	if err != nil {
		return "", err
	}
	d.groups = append(d.groups, *row)
	d.touch(row.ID)
	return row.ID, nil
}

func (d *artboardDraft) updateGroup(ctx context.Context, op map[string]any) error {
	id, _ := op["id"].(string)
	index, err := d.groupIndex(id)
	if err != nil {
		return err
	}
	previous := d.groups[index]
	patch, _ := op["patch"].(map[string]any)
	rowPatch := store.ArtboardGroupPatch{}
	if title, ok := patch["title"].(string); ok {
		rowPatch.Title = &title
	}
	newKind := previous.Kind
	kindProvided := false
	if kind, ok := patch["kind"].(string); ok {
		if !validArtboardGroupKind(kind) {
			return artboardOpFail("invalid", "updateGroup.patch.kind is invalid")
		}
		newKind = kind
		kindProvided = true
		rowPatch.Kind = &kind
	}
	if desc, ok := patch["desc"].(string); ok {
		if desc == "" {
			rowPatch.ClearDesc = true
		} else {
			rowPatch.Description = &desc
		}
	}
	kindChanges := kindProvided && newKind != previous.Kind
	if kindChanges {
		if newKind == "journey" {
			if err := d.assertNoOtherJourney(id); err != nil {
				return err
			}
		}
		if previous.Kind == "journey" || newKind == "journey" {
			if err := d.assertJourneyOpen("the journey group"); err != nil {
				return err
			}
		}
		members := d.groupMembers(id)
		if newKind == "options" {
			for _, member := range members {
				if member.rec.RoundID == nil || *member.rec.RoundID == "" {
					return artboardOpFail("invalid", "Every board in an options group is an option of a round")
				}
			}
		}
		if previous.Kind == "options" {
			for _, member := range members {
				if member.rec.RoundID != nil && *member.rec.RoundID != "" {
					return artboardOpFail(
						"invalid", "Take the boards out of their round before changing this group",
					)
				}
			}
		}
	}
	row, err := d.store.UpdateGroup(ctx, id, rowPatch)
	if err != nil {
		return err
	}
	// Preserve the computed rect; UpdateGroup without Rect keeps it.
	row.Rect = previous.Rect
	d.groups[index] = *row
	d.touch(id)
	if kindChanges && previous.Kind == "journey" {
		for boardIndex := range d.boards {
			if d.boards[boardIndex].rec.GroupID == nil ||
				*d.boards[boardIndex].rec.GroupID != id ||
				d.boards[boardIndex].rec.Expected == nil {
				continue
			}
			if _, err := d.store.UpdateBoard(ctx, d.boards[boardIndex].rec.ID, store.ArtboardBoardPatch{
				ClearExpected: true,
			}); err != nil {
				return err
			}
			d.boards[boardIndex].rec.Expected = nil
		}
	}
	return nil
}

func (d *artboardDraft) removeGroup(ctx context.Context, op map[string]any) error {
	id, _ := op["id"].(string)
	index, err := d.groupIndex(id)
	if err != nil {
		return err
	}
	if len(d.groupMembers(id)) > 0 {
		return artboardOpFail("invalid", "Group still has boards; remove or move them first")
	}
	if d.groups[index].Kind == "journey" {
		if err := d.assertJourneyOpen("the journey group"); err != nil {
			return err
		}
	}
	if err := d.store.DeleteGroup(ctx, id); err != nil {
		return err
	}
	d.groups = append(d.groups[:index], d.groups[index+1:]...)
	d.touch(id)
	return nil
}

func (d *artboardDraft) addBoard(ctx context.Context, op map[string]any) (string, error) {
	board, _ := op["board"].(map[string]any)
	title, _ := board["title"].(string)
	groupId, hasGroup := optionalString(board, "groupId")
	roundId, hasRound := optionalString(board, "roundId")
	var group *store.ArtboardGroupRecord
	if hasGroup {
		index, err := d.groupIndex(groupId)
		if err != nil {
			return "", err
		}
		group = &d.groups[index]
	}
	var round *store.ArtboardRoundRecord
	if hasRound {
		index, err := d.roundIndex(roundId)
		if err != nil {
			return "", err
		}
		round = &d.rounds[index]
	}
	pageID, _ := board["pageId"].(string)
	if pageID == "" && group != nil {
		pageID = group.PageID
	}
	if pageID == "" && round != nil {
		pageID = round.PageID
	}
	page, err := d.page(pageID)
	if err != nil {
		return "", err
	}
	if err := d.assertPlacement(page.ID, group, round, ""); err != nil {
		return "", err
	}
	if round != nil && round.Status != "open" {
		return "", artboardOpFail("locked", fmt.Sprintf("Round %s is submitted; its options can no longer change", round.ID))
	}
	sourcePath, sourceType, err := artboardSourceFromInput(board)
	if err != nil {
		return "", err
	}
	requestedType, _ := board["type"].(string)
	boardType, err := artboardBoardType(requestedType, sourcePath)
	if err != nil {
		return "", err
	}
	journey := group != nil && group.Kind == "journey"
	if journey {
		if err := d.assertJourneyOpen("journey boards"); err != nil {
			return "", err
		}
	}
	_ = sourceType
	expectedRaw, hasExpected := board["expected"]
	if hasExpected && (!journey || boardType == "decision") {
		return "", artboardOpFail("invalid", "Only journey boards that show a screen carry a check")
	}
	recommended, _ := board["recommended"].(bool)
	if recommended && round == nil {
		return "", artboardOpFail("invalid", "Only an option of a round can be recommended")
	}
	x, okX := finiteNumber(board["x"])
	y, okY := finiteNumber(board["y"])
	if !okX || !okY {
		return "", artboardOpFail("invalid", "addBoard.board.x and y are required numbers")
	}
	width := artboardDefaultBoardWidth
	height := artboardDefaultBoardHeight
	if value, ok := finiteNumber(board["w"]); ok {
		if value <= 0 {
			return "", artboardOpFail("invalid", "addBoard.board.w must be positive")
		}
		width = value
	}
	if value, ok := finiteNumber(board["h"]); ok {
		if value <= 0 {
			return "", artboardOpFail("invalid", "addBoard.board.h must be positive")
		}
		height = value
	}
	rect := store.ArtboardRect{X: x, Y: y, W: width, H: height}
	var groupPtr, roundPtr *string
	if group != nil {
		groupPtr = stringCopy(group.ID)
	}
	if round != nil {
		roundPtr = stringCopy(round.ID)
	}
	var expected *string
	if hasExpected {
		if value, ok := expectedRaw.(string); ok {
			expected = &value
		} else {
			return "", artboardOpFail("invalid", "addBoard.board.expected must be a string")
		}
	}
	row, err := d.store.CreateBoard(ctx, store.ArtboardBoardInput{
		ArtboardID: d.artboard.ID, PageID: page.ID, GroupID: groupPtr,
		RoundID: roundPtr, ProjectID: d.artboard.ProjectID, Type: boardType,
		Title: title, Expected: expected, Rect: rect, SourcePath: sourcePath,
	})
	if err != nil {
		return "", err
	}
	d.boards = append(d.boards, artboardDraftBoard{
		rec: *row, pageRect: rect, stored: rect,
	})
	d.touch(row.ID)
	if recommended && round != nil {
		if err := d.recommend(ctx, round.ID, row.ID); err != nil {
			return "", err
		}
	}
	return row.ID, nil
}

func (d *artboardDraft) updateBoard(ctx context.Context, op map[string]any) error {
	id, _ := op["id"].(string)
	index, err := d.boardIndex(id)
	if err != nil {
		return err
	}
	board := &d.boards[index]
	patch, _ := op["patch"].(map[string]any)
	if patch == nil {
		patch = map[string]any{}
	}
	layoutOnly := true
	for key := range patch {
		if key != "x" && key != "y" && key != "w" && key != "h" {
			layoutOnly = false
			break
		}
	}

	previousGroupID := board.rec.GroupID
	previousRoundID := board.rec.RoundID
	newGroupID := previousGroupID
	if value, exists := patch["groupId"]; exists {
		if value == nil {
			newGroupID = nil
		} else if text, ok := value.(string); ok {
			if _, err := d.groupIndex(text); err != nil {
				return err
			}
			newGroupID = stringCopy(text)
		} else {
			return artboardOpFail("invalid", "updateBoard.patch.groupId must be a string or null")
		}
	}
	newRoundID := previousRoundID
	if value, exists := patch["roundId"]; exists {
		if value == nil {
			newRoundID = nil
		} else if text, ok := value.(string); ok {
			if _, err := d.roundIndex(text); err != nil {
				return err
			}
			newRoundID = stringCopy(text)
		} else {
			return artboardOpFail("invalid", "updateBoard.patch.roundId must be a string or null")
		}
	}
	var group *store.ArtboardGroupRecord
	if newGroupID != nil {
		groupIndex, _ := d.groupIndex(*newGroupID)
		group = &d.groups[groupIndex]
	}
	var round *store.ArtboardRoundRecord
	if newRoundID != nil {
		roundIndex, _ := d.roundIndex(*newRoundID)
		round = &d.rounds[roundIndex]
	}
	newJourney := group != nil && group.Kind == "journey"
	if (newJourney || d.inJourney(previousGroupID)) && !layoutOnly {
		if err := d.assertJourneyOpen("journey boards"); err != nil {
			return err
		}
	}
	roundChanges := pointerDiffers(previousRoundID, newRoundID)
	if roundChanges {
		if previousRoundID != nil {
			previousIndex, _ := d.roundIndex(*previousRoundID)
			previous := d.rounds[previousIndex]
			if previous.Status != "open" {
				return artboardOpFail("locked", fmt.Sprintf("Round %s is submitted; its options can no longer change", previous.ID))
			}
			if previous.RecommendedBoardID != nil && *previous.RecommendedBoardID == id ||
				previous.ChosenBoardID != nil && *previous.ChosenBoardID == id {
				return artboardOpFail(
					"invalid",
					fmt.Sprintf("Board %s is the recommendation or the pick of round %s; remove the board instead of moving it", id, previous.ID),
				)
			}
		}
		if round != nil && round.Status != "open" {
			return artboardOpFail("locked", fmt.Sprintf("Round %s is submitted; its options can no longer change", round.ID))
		}
	}
	if roundChanges || pointerDiffers(previousGroupID, newGroupID) {
		if err := d.assertPlacement(board.rec.PageID, group, round, id); err != nil {
			return err
		}
	}

	storePatch := store.ArtboardBoardPatch{}
	if roundChanges {
		storePatch.RoundID = newRoundID
		if newRoundID == nil {
			storePatch.ClearRound = true
		}
	}
	if pointerDiffers(previousGroupID, newGroupID) {
		storePatch.GroupID = newGroupID
		if newGroupID == nil {
			storePatch.ClearGroup = true
		}
	}
	if title, ok := patch["title"].(string); ok {
		storePatch.Title = &title
	}
	// Source updates are optional; support replacing the source path.
	if source, ok := patch["source"].(map[string]any); ok {
		if board.rec.Type == "decision" {
			return artboardOpFail("invalid", "A decision board has no source")
		}
		rawPath, _ := source["path"].(string)
		normalized, valid := normalizeArtboardPath(rawPath)
		if !valid {
			return artboardOpFail("invalid", fmt.Sprintf("%q is not a valid artboard file path", rawPath))
		}
		boardType, typeErr := artboardBoardType("", &normalized)
		if typeErr != nil {
			return typeErr
		}
		if boardType == "decision" {
			return artboardOpFail("invalid", "A decision board has no source")
		}
		storePatch.SourcePath = &normalized
		board.rec.SourcePath = &normalized
		board.rec.Type = boardType
	}
	boardType := board.rec.Type
	carriesCheck := newJourney && boardType != "decision"
	expectedRaw, hasExpected := patch["expected"]
	var expected *string
	if hasExpected && !carriesCheck {
		return artboardOpFail("invalid", "Only journey boards that show a screen carry a check")
	}
	switch {
	case carriesCheck && hasExpected:
		text, ok := expectedRaw.(string)
		if !ok {
			return artboardOpFail("invalid", "updateBoard.patch.expected must be a string")
		}
		expected = &text
		storePatch.Expected = &text
	case carriesCheck:
		expected = board.rec.Expected
	case !carriesCheck && board.rec.Expected != nil:
		storePatch.ClearExpected = true
	}
	if value, ok := finiteNumber(patch["x"]); ok {
		board.pageRect.X = value
	}
	if value, ok := finiteNumber(patch["y"]); ok {
		board.pageRect.Y = value
	}
	if value, ok := finiteNumber(patch["w"]); ok {
		if value <= 0 {
			return artboardOpFail("invalid", "updateBoard.patch.w must be positive")
		}
		board.pageRect.W = value
	}
	if value, ok := finiteNumber(patch["h"]); ok {
		if value <= 0 {
			return artboardOpFail("invalid", "updateBoard.patch.h must be positive")
		}
		board.pageRect.H = value
	}
	if previousRoundID != nil {
		previousIndex, _ := d.roundIndex(*previousRoundID)
		if recommended, exists := patch["recommended"]; exists {
			flag, _ := recommended.(bool)
			if !flag && d.rounds[previousIndex].RecommendedBoardID != nil &&
				*d.rounds[previousIndex].RecommendedBoardID == id {
				if err := d.recommend(ctx, previousRoundIDValue(previousRoundID), ""); err != nil {
					return err
				}
			}
		}
	}
	if _, err := d.store.UpdateBoard(ctx, id, storePatch); err != nil {
		return err
	}
	board.rec.GroupID = newGroupID
	board.rec.RoundID = newRoundID
	board.rec.Expected = expected
	if value, ok := patch["title"].(string); ok {
		board.rec.Title = value
	}
	d.touch(id)
	if recommended, ok := patch["recommended"].(bool); ok && recommended {
		targetRoundID := newRoundID
		if targetRoundID == nil {
			return artboardOpFail("invalid", "Only an option of a round can be recommended")
		}
		if err := d.recommend(ctx, *targetRoundID, id); err != nil {
			return err
		}
	}
	return nil
}

func previousRoundIDValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (d *artboardDraft) removeBoard(ctx context.Context, op map[string]any) error {
	id, _ := op["id"].(string)
	index, err := d.boardIndex(id)
	if err != nil {
		return err
	}
	board := d.boards[index]
	if d.inJourney(board.rec.GroupID) {
		if err := d.assertJourneyOpen("journey boards"); err != nil {
			return err
		}
	}
	if board.rec.RoundID != nil {
		roundIndex, _ := d.roundIndex(*board.rec.RoundID)
		round := d.rounds[roundIndex]
		if round.Status == "submitted" && round.ChosenBoardID != nil && *round.ChosenBoardID == id {
			return artboardOpFail(
				"locked",
				fmt.Sprintf("Board %s is the submitted pick of round %s", id, round.ID),
			)
		}
	}
	if err := d.store.DeleteBoard(ctx, id); err != nil {
		return err
	}
	d.boards = append(d.boards[:index], d.boards[index+1:]...)
	d.touch(id)
	remainingEdges := d.edges[:0]
	for _, edge := range d.edges {
		if edge.SourceBoardID == id || edge.TargetBoardID == id {
			d.touch(edge.ID)
			continue
		}
		remainingEdges = append(remainingEdges, edge)
	}
	d.edges = remainingEdges
	for roundIndex := range d.rounds {
		if d.rounds[roundIndex].ChosenBoardID != nil && *d.rounds[roundIndex].ChosenBoardID == id {
			d.rounds[roundIndex].ChosenBoardID = nil
		}
		if d.rounds[roundIndex].RecommendedBoardID != nil &&
			*d.rounds[roundIndex].RecommendedBoardID == id {
			d.rounds[roundIndex].RecommendedBoardID = nil
		}
	}
	return nil
}

func (d *artboardDraft) addEdge(ctx context.Context, op map[string]any) (string, error) {
	edge, _ := op["edge"].(map[string]any)
	from, _ := edge["from"].(string)
	to, _ := edge["to"].(string)
	fromIndex, err := d.boardIndex(from)
	if err != nil {
		return "", err
	}
	toIndex, err := d.boardIndex(to)
	if err != nil {
		return "", err
	}
	if from == to {
		return "", artboardOpFail("invalid", "An edge needs two different boards")
	}
	fromBoard := d.boards[fromIndex]
	toBoard := d.boards[toIndex]
	if fromBoard.rec.PageID != toBoard.rec.PageID {
		return "", artboardOpFail("invalid", "An edge connects two boards on the same page")
	}
	if d.inJourney(fromBoard.rec.GroupID) || d.inJourney(toBoard.rec.GroupID) {
		if err := d.assertJourneyOpen("journey edges"); err != nil {
			return "", err
		}
	}
	isDefault, _ := edge["isDefault"].(bool)
	siblings := 0
	for _, existing := range d.edges {
		if existing.SourceBoardID != from {
			continue
		}
		if isDefault && existing.IsDefault {
			return "", artboardOpFail("invalid", fmt.Sprintf("Board %s already has a default edge", from))
		}
		siblings++
	}
	label, _ := edge["label"].(string)
	condition, _ := edge["condition"].(string)
	var conditionPtr *string
	if strings.TrimSpace(condition) != "" {
		conditionPtr = &condition
	}
	row, err := d.store.CreateEdge(
		ctx, d.artboard.ID, from, to, label, conditionPtr, isDefault, siblings,
	)
	if err != nil {
		return "", err
	}
	d.edges = append(d.edges, *row)
	d.touch(row.ID)
	return row.ID, nil
}

func (d *artboardDraft) removeEdge(ctx context.Context, op map[string]any) error {
	id, _ := op["id"].(string)
	index := -1
	for i := range d.edges {
		if d.edges[i].ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return artboardOpFail("not_found", fmt.Sprintf("No edge %s", id))
	}
	edge := d.edges[index]
	fromIndex, _ := d.boardIndex(edge.SourceBoardID)
	toIndex, _ := d.boardIndex(edge.TargetBoardID)
	if d.inJourney(d.boards[fromIndex].rec.GroupID) || d.inJourney(d.boards[toIndex].rec.GroupID) {
		if err := d.assertJourneyOpen("journey edges"); err != nil {
			return err
		}
	}
	if err := d.store.DeleteEdge(ctx, id); err != nil {
		return err
	}
	d.edges = append(d.edges[:index], d.edges[index+1:]...)
	d.touch(id)
	return nil
}

func (d *artboardDraft) setCheck(ctx context.Context, op map[string]any) error {
	boardID, _ := op["boardId"].(string)
	index, err := d.boardIndex(boardID)
	if err != nil {
		return err
	}
	board := &d.boards[index]
	if !d.inJourney(board.rec.GroupID) || board.rec.Type == "decision" {
		return artboardOpFail("invalid", "Only journey boards that show a screen carry a check")
	}
	if err := d.assertJourneyOpen("acceptance checks"); err != nil {
		return err
	}
	expected, _ := op["expected"].(string)
	patch := store.ArtboardBoardPatch{}
	if expected == "" {
		patch.ClearExpected = true
		board.rec.Expected = nil
	} else {
		patch.Expected = &expected
		board.rec.Expected = &expected
	}
	if _, err := d.store.UpdateBoard(ctx, boardID, patch); err != nil {
		return err
	}
	d.touch(boardID)
	return nil
}

func (d *artboardDraft) recommend(ctx context.Context, roundID, boardID string) error {
	index, err := d.roundIndex(roundID)
	if err != nil {
		return err
	}
	patch := store.ArtboardRoundPatch{}
	if boardID == "" {
		patch.ClearRecommended = true
	} else {
		patch.RecommendedBoardID = &boardID
	}
	row, err := d.store.UpdateRound(ctx, roundID, patch)
	if err != nil {
		return err
	}
	d.rounds[index] = *row
	d.touch(roundID)
	return nil
}

func (d *artboardDraft) groupMembers(groupID string) []artboardDraftBoard {
	members := make([]artboardDraftBoard, 0)
	for _, board := range d.boards {
		if board.rec.GroupID != nil && *board.rec.GroupID == groupID {
			members = append(members, board)
		}
	}
	return members
}
