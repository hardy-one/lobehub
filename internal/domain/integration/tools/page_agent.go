package tools

import (
	"context"
	"fmt"
	"strings"
)

// PageAgentPort is the domain port consumed by lobe-page-agent. The
// implementation owns the collaborative page session and editor runtime.
type PageAgentPort interface {
	InitPage(ctx context.Context, scope Scope, input PageAgentInitInput) (PageAgentInitResult, error)
}

// PageAgentInitInput is the initPage payload.
type PageAgentInitInput struct {
	Markdown string
}

// PageAgentInitResult is the page rewrite result.
type PageAgentInitResult struct {
	Content   string
	Changed   bool
	NodeCount int
	RootID    string
}

// PageAgentTool implements the in-process Tier 1 lobe-page-agent tool.
type PageAgentTool struct {
	port PageAgentPort
}

// NewPageAgentTool builds the tool over port.
func NewPageAgentTool(port PageAgentPort) (*PageAgentTool, error) {
	if port == nil {
		return nil, fmt.Errorf("page-agent tool requires a PageAgentPort")
	}
	return &PageAgentTool{port: port}, nil
}

// Manifest returns the page-agent manifest aligned with packages/builtin-tool-page-agent.
func (*PageAgentTool) Manifest() Manifest {
	return Manifest{
		Identifier:    PageAgentIdentifier,
		Name:          "Document",
		Description:   "Read and edit the current page",
		Avatar:        "📄",
		SystemRole:    "Use initPage to replace the whole page with Markdown content.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:         "initPage",
				Description:  "Replace the whole page with Markdown content. Use it for a new page or a full rewrite, not for targeted edits. A leading \"# Heading\" line becomes the page title.",
				Permissions:  []string{PermissionPageAgentWrite},
				Intervention: InterventionPolicy{Mode: InterventionNever},
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"markdown": map[string]any{
							"type":        "string",
							"description": "The complete page as Markdown: headings, paragraphs, lists, tables, images, links, code blocks.",
						},
					},
					"required": []string{"markdown"},
				},
			},
		},
	}
}

// Execute dispatches initPage.
func (t *PageAgentTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "page-agent service is not configured")
	}
	if inv.Action != "initPage" {
		return ToolOutput{}, NewError(ErrorCodeUnknownAction, fmt.Sprintf("unknown page-agent action %q", inv.Action))
	}
	if strings.TrimSpace(inv.Scope.DocumentID) == "" {
		return ToolOutput{}, NewError(
			ErrorCodeFailedPrecondition,
			"page-agent requires an open page document context",
		)
	}
	markdown := stringArg(inv.Arguments, "markdown")
	result, err := t.port.InitPage(ctx, inv.Scope, PageAgentInitInput{Markdown: markdown})
	if err != nil {
		return ToolOutput{}, err
	}
	rootID := result.RootID
	if rootID == "" {
		rootID = "root"
	}
	content := result.Content
	if content == "" {
		content = fmt.Sprintf("Page replaced with %d blocks.", result.NodeCount)
	}
	output := map[string]any{
		"documentId": inv.Scope.DocumentID,
		"changed":    result.Changed,
		"nodeCount":  result.NodeCount,
		"rootId":     rootID,
	}
	return ToolOutput{Content: content, Output: output}, nil
}
