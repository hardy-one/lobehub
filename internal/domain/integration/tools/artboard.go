package tools

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ArtboardFileEdit is one exact-text edit of an artboard file.
type ArtboardFileEdit struct {
	NewText string
	OldText string
	Path    string
}

// ArtboardCanvasRef copies a Canvas page into an artboard file.
type ArtboardCanvasRef struct {
	CanvasID string
	Version  *int
}

// ArtboardFileWrite is one whole-file write of an artboard file.
type ArtboardFileWrite struct {
	Content    string
	FileRef    string
	FromCanvas *ArtboardCanvasRef
	Path       string
}

// ArtboardFiles is the file change set shared by create/update/writeFiles.
type ArtboardFiles struct {
	Deletes []string
	Edits   []ArtboardFileEdit
	Writes  []ArtboardFileWrite
}

// ArtboardCreateInput is the createArtboard payload.
type ArtboardCreateInput struct {
	Description string
	Files       *ArtboardFiles
	Ops         []map[string]any
	TaskID      string
	Title       string
}

// ArtboardUpdateInput is the updateArtboard payload.
type ArtboardUpdateInput struct {
	Files    *ArtboardFiles
	ID       string
	Ops      []map[string]any
	Revision int
}

// ArtboardWriteFilesInput is the writeArtboardFiles payload.
type ArtboardWriteFilesInput struct {
	Files *ArtboardFiles
	ID    string
}

// ArtboardAskQuestionInput is the askArtboardQuestion payload.
type ArtboardAskQuestionInput struct {
	BoardID string
	Content string
	GroupID string
	ID      string
	PageID  string
}

// ArtboardSource is the file a board shows.
type ArtboardSource struct {
	Hash string
	Kind string
	Path string
}

// ArtboardRect is a board's page rectangle.
type ArtboardRect struct {
	H float64
	W float64
	X float64
	Y float64
}

// ArtboardPage is one artboard page.
type ArtboardPage struct {
	ID   string
	Name string
}

// ArtboardRound is one choice question.
type ArtboardRound struct {
	BatchID            string
	ChosenBoardID      string
	ID                 string
	PageID             string
	RecommendedBoardID string
	Status             string
	Title              string
}

// ArtboardGroup is one group of boards.
type ArtboardGroup struct {
	Desc   string
	ID     string
	Kind   string
	PageID string
	Title  string
}

// ArtboardBoard is one board of an artboard.
type ArtboardBoard struct {
	Expected string
	GroupID  string
	ID       string
	PageID   string
	Rect     ArtboardRect
	RoundID  string
	Source   *ArtboardSource
	Title    string
	Type     string
}

// ArtboardEdge is one connection between boards.
type ArtboardEdge struct {
	Condition string
	From      string
	ID        string
	IsDefault bool
	Label     string
	To        string
}

// ArtboardQuestion is one unresolved question attached to the artboard.
type ArtboardQuestion struct {
	BoardID string
	Content string
	GroupID string
	ID      string
	PageID  string
}

// ArtboardContent is the layout of an artboard.
type ArtboardContent struct {
	Boards    []ArtboardBoard
	Edges     []ArtboardEdge
	Groups    []ArtboardGroup
	Pages     []ArtboardPage
	Questions []ArtboardQuestion
	Rounds    []ArtboardRound
}

// ArtboardSnapshot is the current state of one artboard.
type ArtboardSnapshot struct {
	Content     ArtboardContent
	Description string
	ID          string
	Phase       string
	ProjectID   string
	Revision    int
	TaskID      string
	Title       string
}

// ArtboardFailure is a domain refusal meant for the model (for example a stale
// revision). Infrastructure errors stay Go errors and are sanitized.
type ArtboardFailure struct {
	Code    string
	Message string
}

// ArtboardTaskRef is the linked task reference returned by createArtboard.
type ArtboardTaskRef struct {
	Identifier string
}

// ArtboardWriteOutcome is the create/update result.
type ArtboardWriteOutcome struct {
	Artboard   ArtboardSnapshot
	ChangedIDs []string
	Failure    *ArtboardFailure
	OK         bool
	Task       *ArtboardTaskRef
}

// ArtboardFile is one artboard file summary.
type ArtboardFile struct {
	Hash string
	Path string
	Size int64
}

// ArtboardReadOutcome is the readArtboard result.
type ArtboardReadOutcome struct {
	Artboard ArtboardSnapshot
	Failure  *ArtboardFailure
	Files    []ArtboardFile
	OK       bool
}

// ArtboardFilesOutcome is the writeArtboardFiles result.
type ArtboardFilesOutcome struct {
	Failure *ArtboardFailure
	OK      bool
	Paths   []string
}

// ArtboardFileOutcome is the readArtboardFile result.
type ArtboardFileOutcome struct {
	Content *string
	Failure *ArtboardFailure
	OK      bool
	Path    string
}

// ArtboardListEntry is one artboard in the listArtboards result.
type ArtboardListEntry struct {
	ID       string
	Phase    string
	Revision int
	TaskID   string
	Title    string
}

// ArtboardListOutcome is the listArtboards result.
type ArtboardListOutcome struct {
	Artboards []ArtboardListEntry
	Failure   *ArtboardFailure
	OK        bool
}

// ArtboardComment is one comment or reply.
type ArtboardComment struct {
	AuthorAgentID string
	Content       string
	ID            string
}

// ArtboardCommentThread is one unresolved comment thread.
type ArtboardCommentThread struct {
	AuthorAgentID string
	BoardID       string
	Content       string
	GroupID       string
	ID            string
	PageID        string
	Replies       []ArtboardComment
}

// ArtboardCommentsOutcome is the listArtboardComments result.
type ArtboardCommentsOutcome struct {
	Failure *ArtboardFailure
	OK      bool
	Threads []ArtboardCommentThread
}

// ArtboardCommentOutcome is the reply/resolve/ask result.
type ArtboardCommentOutcome struct {
	CommentID string
	Failure   *ArtboardFailure
	OK        bool
}

// ArtboardPort is the domain port consumed by the artboard tool. The
// implementation owns revision checks, op application, file storage and
// project/conversation access; the tool only validates arguments and formats
// model-facing results.
type ArtboardPort interface {
	Create(ctx context.Context, scope Scope, input ArtboardCreateInput) (ArtboardWriteOutcome, error)
	Update(ctx context.Context, scope Scope, input ArtboardUpdateInput) (ArtboardWriteOutcome, error)
	Read(ctx context.Context, scope Scope, id string) (ArtboardReadOutcome, error)
	WriteFiles(ctx context.Context, scope Scope, input ArtboardWriteFilesInput) (ArtboardFilesOutcome, error)
	ReadFile(ctx context.Context, scope Scope, id, path string) (ArtboardFileOutcome, error)
	List(ctx context.Context, scope Scope) (ArtboardListOutcome, error)
	ListComments(ctx context.Context, scope Scope, id string) (ArtboardCommentsOutcome, error)
	ReplyComment(ctx context.Context, scope Scope, commentID, content string) (ArtboardCommentOutcome, error)
	ResolveComment(ctx context.Context, scope Scope, commentID string) (ArtboardCommentOutcome, error)
	AskQuestion(ctx context.Context, scope Scope, input ArtboardAskQuestionInput) (ArtboardCommentOutcome, error)
}

// ArtboardTool implements the in-process Tier 1 builtin-artboard tool.
type ArtboardTool struct {
	port ArtboardPort
}

// NewArtboardTool builds the tool over port.
func NewArtboardTool(port ArtboardPort) (*ArtboardTool, error) {
	if port == nil {
		return nil, fmt.Errorf("artboard tool requires an ArtboardPort")
	}
	return &ArtboardTool{port: port}, nil
}

// Manifest returns the artboard manifest aligned with
// packages/builtin-tool-artboard.
func (*ArtboardTool) Manifest() Manifest { return artboardManifest() }

// Execute dispatches one artboard action.
func (t *ArtboardTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "artboard service is not configured")
	}
	switch inv.Action {
	case "createArtboard":
		return t.create(ctx, inv)
	case "updateArtboard":
		return t.update(ctx, inv)
	case "readArtboard":
		return t.read(ctx, inv)
	case "writeArtboardFiles":
		return t.writeFiles(ctx, inv)
	case "readArtboardFile":
		return t.readFile(ctx, inv)
	case "listArtboards":
		return t.list(ctx, inv)
	case "listArtboardComments":
		return t.listComments(ctx, inv)
	case "replyArtboardComment":
		return t.replyComment(ctx, inv)
	case "resolveArtboardComment":
		return t.resolveComment(ctx, inv)
	case "askArtboardQuestion":
		return t.askQuestion(ctx, inv)
	default:
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown artboard action %q", inv.Action))
	}
}

func (t *ArtboardTool) create(ctx context.Context, inv Invocation) (ToolOutput, error) {
	title, err := requiredStringArg(inv.Arguments, "title")
	if err != nil {
		return ToolOutput{}, actionError("createArtboard", "title", "is required")
	}
	files, err := parseArtboardFiles(objectMapArg(inv.Arguments, "files"))
	if err != nil {
		return ToolOutput{}, actionError("createArtboard", "files", err.Error())
	}
	ops, err := parseArtboardOps(inv.Arguments["ops"])
	if err != nil {
		return ToolOutput{}, actionError("createArtboard", "ops", err.Error())
	}
	outcome, err := t.port.Create(ctx, inv.Scope, ArtboardCreateInput{
		Description: stringArg(inv.Arguments, "description"),
		Files:       files,
		Ops:         ops,
		TaskID:      stringArg(inv.Arguments, "taskId"),
		Title:       title,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	if !outcome.OK {
		return ToolOutput{}, artboardFailureError(outcome.Failure)
	}
	taskNote := ""
	if outcome.Task != nil && outcome.Task.Identifier != "" {
		taskNote = " for task " + outcome.Task.Identifier
	}
	artboard := outcome.Artboard
	content := fmt.Sprintf(
		"Created artboard %s \"%s\"%s · revision %d · %s. The user sees it as a card under your reply; "+
			"use updateArtboard with this id and revision for changes.",
		artboard.ID, artboard.Title, taskNote, artboard.Revision, describeArtboardContent(artboard.Content),
	)
	return ToolOutput{Content: content, Output: artboardState(artboard, outcome.ChangedIDs)}, nil
}

func (t *ArtboardTool) update(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := requiredStringArg(inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, actionError("updateArtboard", "id", "is required")
	}
	revision := optionalIntArg(inv.Arguments, "revision")
	if revision == nil {
		return ToolOutput{}, actionError("updateArtboard", "revision", "is required")
	}
	files, err := parseArtboardFiles(objectMapArg(inv.Arguments, "files"))
	if err != nil {
		return ToolOutput{}, actionError("updateArtboard", "files", err.Error())
	}
	ops, err := parseArtboardOps(inv.Arguments["ops"])
	if err != nil {
		return ToolOutput{}, actionError("updateArtboard", "ops", err.Error())
	}
	outcome, err := t.port.Update(ctx, inv.Scope, ArtboardUpdateInput{
		Files:    files,
		ID:       id,
		Ops:      ops,
		Revision: *revision,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	if !outcome.OK {
		return ToolOutput{}, artboardFailureError(outcome.Failure)
	}
	artboard := outcome.Artboard
	changed := "nothing"
	if len(outcome.ChangedIDs) > 0 {
		changed = strings.Join(outcome.ChangedIDs, ", ")
	}
	content := fmt.Sprintf(
		"Updated artboard %s · revision %d · %s. Changed: %s.",
		artboard.ID, artboard.Revision, describeArtboardContent(artboard.Content), changed,
	)
	return ToolOutput{Content: content, Output: artboardState(artboard, outcome.ChangedIDs)}, nil
}

func (t *ArtboardTool) read(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := requiredStringArg(inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, actionError("readArtboard", "id", "is required")
	}
	outcome, err := t.port.Read(ctx, inv.Scope, id)
	if err != nil {
		return ToolOutput{}, err
	}
	if !outcome.OK {
		return ToolOutput{}, artboardFailureError(outcome.Failure)
	}
	lines := []string{formatArtboardBoard(outcome.Artboard), "Files:"}
	for _, file := range outcome.Files {
		lines = append(lines, fmt.Sprintf("- %s %d B", file.Path, file.Size))
	}
	return ToolOutput{
		Content: strings.Join(lines, "\n"),
		Output:  artboardState(outcome.Artboard, nil),
	}, nil
}

func (t *ArtboardTool) writeFiles(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := requiredStringArg(inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, actionError("writeArtboardFiles", "id", "is required")
	}
	files, err := artboardFilesFromTopLevel(inv.Arguments)
	if err != nil {
		return ToolOutput{}, actionError("writeArtboardFiles", "files", err.Error())
	}
	outcome, err := t.port.WriteFiles(ctx, inv.Scope, ArtboardWriteFilesInput{Files: files, ID: id})
	if err != nil {
		return ToolOutput{}, err
	}
	if !outcome.OK {
		return ToolOutput{}, artboardFailureError(outcome.Failure)
	}
	content := fmt.Sprintf("Saved no new content on artboard %s.", id)
	if len(outcome.Paths) > 0 {
		noun := "files"
		if len(outcome.Paths) == 1 {
			noun = "file"
		}
		content = fmt.Sprintf("Saved %d %s on artboard %s: %s.", len(outcome.Paths), noun, id, strings.Join(outcome.Paths, ", "))
	}
	return ToolOutput{
		Content: content,
		Output: map[string]any{
			"artboardId": id,
			"paths":      outcome.Paths,
		},
	}, nil
}

func (t *ArtboardTool) readFile(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := requiredStringArg(inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, actionError("readArtboardFile", "id", "is required")
	}
	path, err := requiredStringArg(inv.Arguments, "path")
	if err != nil {
		return ToolOutput{}, actionError("readArtboardFile", "path", "is required")
	}
	outcome, err := t.port.ReadFile(ctx, inv.Scope, id, path)
	if err != nil {
		return ToolOutput{}, err
	}
	if !outcome.OK {
		return ToolOutput{}, artboardFailureError(outcome.Failure)
	}
	content := fmt.Sprintf("%s is binary; it has no text to show.", outcome.Path)
	if outcome.Content != nil {
		content = *outcome.Content
	}
	return ToolOutput{
		Content: content,
		Output:  map[string]any{"path": outcome.Path},
	}, nil
}

func (t *ArtboardTool) list(ctx context.Context, inv Invocation) (ToolOutput, error) {
	outcome, err := t.port.List(ctx, inv.Scope)
	if err != nil {
		return ToolOutput{}, err
	}
	if !outcome.OK {
		return ToolOutput{}, artboardFailureError(outcome.Failure)
	}
	if len(outcome.Artboards) == 0 {
		return ToolOutput{
			Content: "No artboards in this project yet.",
			Output:  map[string]any{"artboards": []ArtboardListEntry{}},
		}, nil
	}
	lines := make([]string, 0, len(outcome.Artboards))
	for _, entry := range outcome.Artboards {
		lines = append(lines, fmt.Sprintf(
			"- %s \"%s\" · task %s · %s · revision %d",
			entry.ID, entry.Title, entry.TaskID, entry.Phase, entry.Revision,
		))
	}
	return ToolOutput{
		Content: strings.Join(lines, "\n"),
		Output:  map[string]any{"artboards": outcome.Artboards},
	}, nil
}

func (t *ArtboardTool) listComments(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := requiredStringArg(inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, actionError("listArtboardComments", "id", "is required")
	}
	outcome, err := t.port.ListComments(ctx, inv.Scope, id)
	if err != nil {
		return ToolOutput{}, err
	}
	if !outcome.OK {
		return ToolOutput{}, artboardFailureError(outcome.Failure)
	}
	content := fmt.Sprintf("No unresolved comments on artboard %s.", id)
	if len(outcome.Threads) > 0 {
		lines := []string{fmt.Sprintf("Unresolved comments on artboard %s:", id)}
		for _, thread := range outcome.Threads {
			lines = append(lines, formatArtboardThread(thread))
		}
		lines = append(lines, "Answer with replyArtboardComment; close a thread you have dealt with using resolveArtboardComment.")
		content = strings.Join(lines, "\n")
	}
	return ToolOutput{
		Content: content,
		Output: map[string]any{
			"artboardId":  id,
			"threadCount": len(outcome.Threads),
		},
	}, nil
}

func (t *ArtboardTool) replyComment(ctx context.Context, inv Invocation) (ToolOutput, error) {
	commentID, err := requiredStringArg(inv.Arguments, "commentId")
	if err != nil {
		return ToolOutput{}, actionError("replyArtboardComment", "commentId", "is required")
	}
	content, err := requiredStringArg(inv.Arguments, "content")
	if err != nil {
		return ToolOutput{}, actionError("replyArtboardComment", "content", "is required")
	}
	outcome, err := t.port.ReplyComment(ctx, inv.Scope, commentID, content)
	if err != nil {
		return ToolOutput{}, err
	}
	if !outcome.OK {
		return ToolOutput{}, artboardFailureError(outcome.Failure)
	}
	return ToolOutput{
		Content: fmt.Sprintf("Replied in thread %s as comment %s.", commentID, outcome.CommentID),
		Output:  map[string]any{"commentId": outcome.CommentID},
	}, nil
}

func (t *ArtboardTool) resolveComment(ctx context.Context, inv Invocation) (ToolOutput, error) {
	commentID, err := requiredStringArg(inv.Arguments, "commentId")
	if err != nil {
		return ToolOutput{}, actionError("resolveArtboardComment", "commentId", "is required")
	}
	outcome, err := t.port.ResolveComment(ctx, inv.Scope, commentID)
	if err != nil {
		return ToolOutput{}, err
	}
	if !outcome.OK {
		return ToolOutput{}, artboardFailureError(outcome.Failure)
	}
	return ToolOutput{
		Content: fmt.Sprintf("Resolved thread %s.", outcome.CommentID),
		Output:  map[string]any{"commentId": outcome.CommentID},
	}, nil
}

func (t *ArtboardTool) askQuestion(ctx context.Context, inv Invocation) (ToolOutput, error) {
	id, err := requiredStringArg(inv.Arguments, "id")
	if err != nil {
		return ToolOutput{}, actionError("askArtboardQuestion", "id", "is required")
	}
	content, err := requiredStringArg(inv.Arguments, "content")
	if err != nil {
		return ToolOutput{}, actionError("askArtboardQuestion", "content", "is required")
	}
	outcome, err := t.port.AskQuestion(ctx, inv.Scope, ArtboardAskQuestionInput{
		BoardID: stringArg(inv.Arguments, "boardId"),
		Content: content,
		GroupID: stringArg(inv.Arguments, "groupId"),
		ID:      id,
		PageID:  stringArg(inv.Arguments, "pageId"),
	})
	if err != nil {
		return ToolOutput{}, err
	}
	if !outcome.OK {
		return ToolOutput{}, artboardFailureError(outcome.Failure)
	}
	return ToolOutput{
		Content: fmt.Sprintf(
			"Asked as thread %s on artboard %s. The user answers on the board; the board cannot "+
				"finalize until you resolve this thread with resolveArtboardComment.",
			outcome.CommentID, id,
		),
		Output: map[string]any{"artboardId": id, "commentId": outcome.CommentID},
	}, nil
}

func artboardState(artboard ArtboardSnapshot, changedIDs []string) map[string]any {
	changed := changedIDs
	if changed == nil {
		changed = []string{}
	}
	return map[string]any{
		"artboardId": artboard.ID,
		"boardCount": len(artboard.Content.Boards),
		"changedIds": changed,
		"groupCount": len(artboard.Content.Groups),
		"phase":      artboard.Phase,
		"revision":   artboard.Revision,
		"title":      artboard.Title,
	}
}

func describeArtboardContent(content ArtboardContent) string {
	return fmt.Sprintf("%d groups · %d boards", len(content.Groups), len(content.Boards))
}

func formatArtboardBoard(artboard ArtboardSnapshot) string {
	content := artboard.Content
	lines := []string{
		fmt.Sprintf(
			"Artboard %s \"%s\" · revision %d · %s",
			artboard.ID, artboard.Title, artboard.Revision, artboard.Phase,
		),
		"Pages:",
	}
	for _, page := range content.Pages {
		lines = append(lines, fmt.Sprintf("- %s \"%s\"", page.ID, page.Name))
	}
	lines = append(lines, "Rounds:")
	for _, round := range content.Rounds {
		line := fmt.Sprintf("- %s on %s \"%s\" · %s", round.ID, round.PageID, round.Title, round.Status)
		if round.BatchID != "" {
			line += " · batch " + round.BatchID
		}
		recommended := round.RecommendedBoardID
		if recommended == "" {
			recommended = "none"
		}
		chosen := round.ChosenBoardID
		if chosen == "" {
			chosen = "none"
		}
		line += fmt.Sprintf(" · recommended %s · chosen %s", recommended, chosen)
		lines = append(lines, line)
	}
	lines = append(lines, "Groups:")
	for _, group := range content.Groups {
		line := fmt.Sprintf("- %s on %s [%s] %s", group.ID, group.PageID, group.Kind, group.Title)
		if group.Desc != "" {
			line += " — " + group.Desc
		}
		lines = append(lines, line)
	}
	lines = append(lines, "Boards:")
	for _, board := range content.Boards {
		line := fmt.Sprintf("- %s on %s", board.ID, board.PageID)
		if board.GroupID != "" {
			line += " in " + board.GroupID
		}
		if board.RoundID != "" {
			line += " round " + board.RoundID
		}
		line += fmt.Sprintf(
			" \"%s\" at (%s, %s) %s×%s %s",
			board.Title,
			formatArtboardNumber(board.Rect.X),
			formatArtboardNumber(board.Rect.Y),
			formatArtboardNumber(board.Rect.W),
			formatArtboardNumber(board.Rect.H),
			formatArtboardSource(board),
		)
		if board.Expected != "" {
			line += " check: " + board.Expected
		}
		lines = append(lines, line)
	}
	lines = append(lines, "Edges:")
	for _, edge := range content.Edges {
		line := fmt.Sprintf("- %s %s → %s", edge.ID, edge.From, edge.To)
		if edge.Label != "" {
			line += fmt.Sprintf(" \"%s\"", edge.Label)
		}
		if edge.Condition != "" {
			line += " if: " + edge.Condition
		}
		if edge.IsDefault {
			line += " (default)"
		}
		lines = append(lines, line)
	}
	lines = append(lines, "Your open questions:")
	for _, question := range content.Questions {
		lines = append(lines, fmt.Sprintf("- %s %s: %s", question.ID, formatArtboardAnchor(question.BoardID, question.GroupID, question.PageID), question.Content))
	}
	return strings.Join(lines, "\n")
}

func formatArtboardSource(board ArtboardBoard) string {
	if board.Type == "decision" {
		return "decision"
	}
	if board.Source == nil {
		return board.Type + " source unavailable"
	}
	text := "file " + board.Source.Path
	if board.Source.Hash == "" {
		text += " (missing: write it)"
	}
	return text
}

func formatArtboardAnchor(boardID, groupID, pageID string) string {
	switch {
	case boardID != "":
		return "on board " + boardID
	case groupID != "":
		return "on group " + groupID
	case pageID != "":
		return "on page " + pageID
	default:
		return "on the artboard"
	}
}

func formatArtboardAuthor(authorAgentID string) string {
	if authorAgentID != "" {
		return "agent"
	}
	return "user"
}

func formatArtboardThread(thread ArtboardCommentThread) string {
	lines := []string{fmt.Sprintf(
		"- %s %s · %s: %s",
		thread.ID,
		formatArtboardAnchor(thread.BoardID, thread.GroupID, thread.PageID),
		formatArtboardAuthor(thread.AuthorAgentID),
		thread.Content,
	)}
	for _, reply := range thread.Replies {
		lines = append(lines, fmt.Sprintf(
			"  - %s · %s: %s",
			reply.ID, formatArtboardAuthor(reply.AuthorAgentID), reply.Content,
		))
	}
	return strings.Join(lines, "\n")
}

func formatArtboardNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

var artboardHints = map[string]string{
	"conflict": "Call readArtboard for the latest revision, then apply your change to it.",
	"exists":   "Use readArtboard and updateArtboard on that board instead.",
	"locked":   "Change other groups instead, or tell the user the journey is finalized.",
}

func artboardFailureError(failure *ArtboardFailure) *Error {
	if failure == nil {
		return NewError(ErrorCodeFailedPrecondition, "artboard operation failed")
	}
	message := strings.TrimSpace(failure.Message)
	if hint := artboardHints[strings.ToLower(strings.TrimSpace(failure.Code))]; hint != "" {
		if message != "" {
			message += " " + hint
		} else {
			message = hint
		}
	}
	if message == "" {
		message = "artboard operation failed"
	}
	return NewError(artboardFailureCode(failure.Code), message)
}

func artboardFailureCode(code string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "conflict", "exists":
		return ErrorCodeConflict
	case "not_found", "missing":
		return ErrorCodeNotFound
	case "locked":
		return ErrorCodeFailedPrecondition
	case "invalid", "validation", "bad_request":
		return ErrorCodeInvalidArguments
	case "permission", "forbidden", "denied":
		return ErrorCodePermissionDenied
	case "unavailable":
		return ErrorCodeUnavailable
	default:
		return ErrorCodeFailedPrecondition
	}
}

func parseArtboardFiles(raw map[string]any) (*ArtboardFiles, error) {
	if raw == nil {
		return nil, nil
	}
	files := &ArtboardFiles{
		Deletes: stringSliceArg(raw, "deletes"),
	}
	for index, edit := range objectSliceArg(raw, "edits") {
		path := stringArg(edit, "path")
		if strings.TrimSpace(path) == "" {
			return nil, fmt.Errorf("edits[%d].path is required", index)
		}
		files.Edits = append(files.Edits, ArtboardFileEdit{
			NewText: stringArg(edit, "newText"),
			OldText: stringArg(edit, "oldText"),
			Path:    path,
		})
	}
	for index, write := range objectSliceArg(raw, "writes") {
		path := stringArg(write, "path")
		if strings.TrimSpace(path) == "" {
			return nil, fmt.Errorf("writes[%d].path is required", index)
		}
		entry := ArtboardFileWrite{
			Content: stringArg(write, "content"),
			FileRef: stringArg(write, "fileRef"),
			Path:    path,
		}
		if canvas := objectMapArg(write, "fromCanvas"); canvas != nil {
			canvasID := stringArg(canvas, "canvasId")
			if strings.TrimSpace(canvasID) == "" {
				return nil, fmt.Errorf("writes[%d].fromCanvas.canvasId is required", index)
			}
			entry.FromCanvas = &ArtboardCanvasRef{
				CanvasID: canvasID,
				Version:  optionalIntArg(canvas, "version"),
			}
		}
		files.Writes = append(files.Writes, entry)
	}
	return files, nil
}

func artboardFilesFromTopLevel(args map[string]any) (*ArtboardFiles, error) {
	raw := map[string]any{}
	for _, key := range []string{"deletes", "edits", "writes"} {
		if value, exists := args[key]; exists {
			raw[key] = value
		}
	}
	if len(raw) == 0 {
		return nil, nil
	}
	return parseArtboardFiles(raw)
}

func parseArtboardOps(raw any) ([]map[string]any, error) {
	if raw == nil {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, errors.New("must be an array")
	}
	allowed := make(map[string]struct{}, len(ArtboardOpTypes))
	for _, opType := range ArtboardOpTypes {
		allowed[opType] = struct{}{}
	}
	ops := make([]map[string]any, 0, len(list))
	for index, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("[%d] must be an object", index)
		}
		opType, _ := obj["type"].(string)
		if _, ok := allowed[opType]; !ok {
			return nil, fmt.Errorf("[%d].type is not an allowed value", index)
		}
		ops = append(ops, obj)
	}
	return ops, nil
}
