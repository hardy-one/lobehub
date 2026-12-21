package tools

import (
	"context"
	"fmt"
	"strings"
)

// WorkPort is the domain port consumed by the work tool. Implementations own
// Work persistence and must scope every read/write to the supplied Scope.
type WorkPort interface {
	CreateWork(ctx context.Context, scope Scope, input WorkCreateInput) (WorkSummary, error)
	UpdateWork(ctx context.Context, scope Scope, input WorkUpdateInput) (WorkSummary, error)
	DeleteWork(ctx context.Context, scope Scope, workID string) (WorkDeleted, error)
}

// WorkImage is one collection image reference.
type WorkImage struct {
	Caption string `json:"caption,omitempty"`
	Image   string `json:"image"`
}

// WorkCreateInput is the normalized createWork payload.
type WorkCreateInput struct {
	Type        string
	Title       string
	Description string
	URL         string
	CoverImage  string
	Items       []WorkImage
}

// WorkUpdateInput is the normalized updateWork payload. Nil fields are omitted.
type WorkUpdateInput struct {
	WorkID      string
	Title       *string
	Description *string
	CoverImage  *string
	Items       []WorkImage
}

// WorkSummary is the Work projection returned after a create/update.
type WorkSummary struct {
	WorkID     string `json:"workId"`
	Title      string `json:"title"`
	Type       string `json:"type"`
	URL        string `json:"url,omitempty"`
	ImageCount int    `json:"imageCount,omitempty"`
}

// WorkDeleted is the deletion receipt returned by deleteWork.
type WorkDeleted struct {
	WorkID string `json:"workId"`
	Title  string `json:"title,omitempty"`
}

// WorkTool implements the in-process lobe-work builtin tool.
type WorkTool struct {
	port WorkPort
}

// NewWorkTool constructs the work tool over port.
func NewWorkTool(port WorkPort) (*WorkTool, error) {
	if port == nil {
		return nil, fmt.Errorf("work tool requires a WorkPort")
	}
	return &WorkTool{port: port}, nil
}

// Manifest returns the lobe-work manifest.
func (*WorkTool) Manifest() Manifest {
	workID := map[string]any{
		"description": "Id of a Work you created in this conversation, as createWork returned it.",
		"type":        "string",
	}
	items := batchArray(batchObject(map[string]any{
		"caption": map[string]any{"description": "Short caption shown with the image.", "type": "string"},
		"image":   map[string]any{"description": "generationId, file id or /f/file link of the image.", "type": "string"},
	}, "image"), 1, 50)
	items["description"] = "Collection images in display order."

	return Manifest{
		Identifier:    WorkIdentifier,
		Name:          "Works",
		Description:   "Show what you produced as a collection or published link, and update or delete Works you created.",
		Avatar:        "🗂️",
		SystemRole:    "Use the work tool to register collections or published links produced in this conversation.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			batchAction("createWork", "Create a Work card for a collection or link.", []string{PermissionWorkWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"coverImage":  map[string]any{"description": "One of the collection images to use as the cover.", "type": "string"},
					"description": map[string]any{"description": "Short card description.", "type": "string"},
					"items":       items,
					"title":       map[string]any{"description": "Card title.", "type": "string"},
					"type":        batchEnum("collection", "link"),
					"url":         map[string]any{"description": "http(s) link; required for type link.", "type": "string"},
				}, "type", "title")),
			batchAction("updateWork", "Save a new version of a Work you created.", []string{PermissionWorkWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{
					"coverImage":  map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
					"items":       items,
					"title":       map[string]any{"type": "string"},
					"workId":      workID,
				}, "workId")),
			batchAction("deleteWork", "Delete a Work you created by mistake.", []string{PermissionWorkWrite}, InterventionPolicy{Mode: InterventionNever},
				batchObject(map[string]any{"workId": workID}, "workId")),
		},
	}
}

// Execute dispatches a work action.
func (t *WorkTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	ctx, err := batchScopeContext(ctx)
	if err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "work service is not configured")
	}
	switch inv.Action {
	case "createWork":
		return t.createWork(ctx, inv)
	case "updateWork":
		return t.updateWork(ctx, inv)
	case "deleteWork":
		return t.deleteWork(ctx, inv)
	default:
		return ToolOutput{}, batchUnknownAction("work", inv.Action)
	}
}

func (t *WorkTool) createWork(ctx context.Context, inv Invocation) (ToolOutput, error) {
	args := inv.Arguments
	title, err := batchRequireString("createWork", args, "title")
	if err != nil {
		return ToolOutput{}, err
	}
	workType := stringArg(args, "type")
	input := WorkCreateInput{
		Type:        workType,
		Title:       title,
		Description: stringArg(args, "description"),
		URL:         stringArg(args, "url"),
		CoverImage:  stringArg(args, "coverImage"),
		Items:       parseWorkImages(args["items"]),
	}
	switch workType {
	case "collection":
		if len(input.Items) == 0 {
			return ToolOutput{}, actionError("createWork", "items", "requires at least one image")
		}
		if strings.TrimSpace(input.URL) != "" {
			return ToolOutput{}, actionError("createWork", "url", "is not allowed for a collection")
		}
	case "link":
		if strings.TrimSpace(input.URL) == "" {
			return ToolOutput{}, actionError("createWork", "url", "is required for a link")
		}
		if len(input.Items) > 0 || strings.TrimSpace(input.CoverImage) != "" {
			return ToolOutput{}, actionError("createWork", "items", "are not allowed for a link")
		}
	default:
		return ToolOutput{}, actionError("createWork", "type", `must be "collection" or "link"`)
	}
	for index, item := range input.Items {
		if strings.TrimSpace(item.Image) == "" {
			return ToolOutput{}, actionError("createWork", fmt.Sprintf("items[%d].image", index), "is required")
		}
	}

	work, err := t.port.CreateWork(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	content := fmt.Sprintf("Created %s Work %s (\"%s\"). Use workId %s to update or delete it.",
		work.Type, work.WorkID, work.Title, work.WorkID)
	return ToolOutput{Content: content, Output: map[string]any{"work": work, "success": true}}, nil
}

func (t *WorkTool) updateWork(ctx context.Context, inv Invocation) (ToolOutput, error) {
	args := inv.Arguments
	workID, err := batchRequireString("updateWork", args, "workId")
	if err != nil {
		return ToolOutput{}, err
	}
	input := WorkUpdateInput{
		WorkID:      workID,
		Title:       optionalStringArg(args, "title"),
		Description: optionalStringArg(args, "description"),
		CoverImage:  optionalStringArg(args, "coverImage"),
		Items:       parseWorkImages(args["items"]),
	}
	if rawItems, exists := args["items"]; exists {
		if items, ok := rawItems.([]any); ok && len(items) == 0 {
			return ToolOutput{}, actionError("updateWork", "items", "must list at least one image; delete the Work instead")
		}
	}
	if input.CoverImage != nil && input.Items == nil {
		return ToolOutput{}, actionError("updateWork", "coverImage", "requires the full items list")
	}
	if input.Title == nil && input.Description == nil && input.Items == nil {
		return ToolOutput{}, actionError("updateWork", "", "nothing to update: pass title, description or items")
	}
	for index, item := range input.Items {
		if strings.TrimSpace(item.Image) == "" {
			return ToolOutput{}, actionError("updateWork", fmt.Sprintf("items[%d].image", index), "is required")
		}
	}

	work, err := t.port.UpdateWork(ctx, inv.Scope, input)
	if err != nil {
		return ToolOutput{}, err
	}
	content := fmt.Sprintf("Updated %s Work %s (\"%s\").", work.Type, work.WorkID, work.Title)
	return ToolOutput{Content: content, Output: map[string]any{"work": work, "success": true}}, nil
}

func (t *WorkTool) deleteWork(ctx context.Context, inv Invocation) (ToolOutput, error) {
	workID, err := batchRequireString("deleteWork", inv.Arguments, "workId")
	if err != nil {
		return ToolOutput{}, err
	}
	deleted, err := t.port.DeleteWork(ctx, inv.Scope, workID)
	if err != nil {
		return ToolOutput{}, err
	}
	content := fmt.Sprintf("Deleted Work %s. Its images stay in the file store.", deleted.WorkID)
	if strings.TrimSpace(deleted.Title) != "" {
		content = fmt.Sprintf("Deleted Work %s (\"%s\"). Its images stay in the file store.", deleted.WorkID, deleted.Title)
	}
	return ToolOutput{Content: content, Output: map[string]any{"deleted": deleted, "success": true}}, nil
}

func parseWorkImages(raw any) []WorkImage {
	if raw == nil {
		return nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]WorkImage, 0, len(items))
	for _, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, WorkImage{Caption: stringArg(obj, "caption"), Image: stringArg(obj, "image")})
	}
	return out
}
