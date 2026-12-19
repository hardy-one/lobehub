package comfyui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// HistoryStatus mirrors the status object in a ComfyUI /history entry.
type HistoryStatus struct {
	Completed bool
	Messages  [][]any
	StatusStr string
}

// HistoryEntry mirrors one prompt entry returned by GET /history/{prompt_id}.
type HistoryEntry struct {
	Outputs map[string]map[string]any
	Prompt  []any
	Raw     map[string]any
	Status  *HistoryStatus
}

// ProgressInfo describes one execution poll update.
type ProgressInfo struct {
	PromptID  string  `json:"promptId,omitempty"`
	StatusStr string  `json:"status,omitempty"`
	Completed bool    `json:"completed"`
	Messages  [][]any `json:"messages,omitempty"`
	Poll      int     `json:"poll"`
}

// ProgressCallback receives execution poll updates while a workflow runs.
type ProgressCallback func(info ProgressInfo)

// WorkflowResult mirrors the baseline WorkflowResult, exposing both the raw
// node outputs and a flattened list of output images.
type WorkflowResult struct {
	PromptID string                    `json:"promptId,omitempty"`
	Raw      map[string]map[string]any `json:"_raw,omitempty"`
	Outputs  map[string]any            `json:"outputs,omitempty"`
	Images   []ImageOutput             `json:"images,omitempty"`
}

// GetHistory mirrors the SDK getHistory: GET /history/{prompt_id} and unwrap
// the prompt_id key. A 404 or an empty/missing entry returns (nil, nil) so
// callers can treat the job as still pending.
func (c *Client) GetHistory(ctx context.Context, promptID string) (*HistoryEntry, error) {
	if strings.TrimSpace(promptID) == "" {
		return nil, c.errorHandler.HandleError(NewServicesError(
			"ComfyUI prompt id is required",
			ServicesReasonInvalidArgs,
			nil,
		))
	}
	response, err := c.FetchAPI(
		ctx,
		"/history/"+url.PathEscape(promptID),
		&FetchOptions{Method: http.MethodGet},
	)
	if err != nil {
		return nil, err
	}
	if response.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, c.errorHandler.ParseResponse(
			response.StatusCode,
			response.StatusText,
			response.Body,
		)
	}

	var raw map[string]any
	if err := json.Unmarshal(response.Body, &raw); err != nil {
		return nil, c.errorHandler.ParseResponse(
			response.StatusCode,
			response.StatusText,
			response.Body,
		)
	}
	if len(raw) == 0 {
		return nil, nil
	}
	if entryValue, exists := raw[promptID]; exists {
		if entryValue == nil {
			return nil, nil
		}
		entryMap, ok := asMap(entryValue)
		if !ok {
			return nil, c.errorHandler.HandleError(NewServicesError(
				"Invalid ComfyUI history response",
				ServicesReasonInvalidResponse,
				map[string]any{"promptId": promptID},
			))
		}
		return parseHistoryEntryMap(entryMap), nil
	}
	if _, hasOutputs := raw["outputs"]; hasOutputs {
		return parseHistoryEntryMap(raw), nil
	}
	if _, hasStatus := raw["status"]; hasStatus {
		return parseHistoryEntryMap(raw), nil
	}
	if _, hasPrompt := raw["prompt"]; hasPrompt {
		return parseHistoryEntryMap(raw), nil
	}
	return nil, nil
}

// GetHistories mirrors GET /history?max_items=N.
func (c *Client) GetHistories(
	ctx context.Context,
	maxItems int,
) (map[string]*HistoryEntry, error) {
	if maxItems <= 0 {
		maxItems = 200
	}
	route := "/history?max_items=" + strconv.Itoa(maxItems)
	response, err := c.FetchAPI(ctx, route, &FetchOptions{Method: http.MethodGet})
	if err != nil {
		return nil, err
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, c.errorHandler.ParseResponse(
			response.StatusCode,
			response.StatusText,
			response.Body,
		)
	}
	var raw map[string]any
	if err := json.Unmarshal(response.Body, &raw); err != nil {
		return nil, c.errorHandler.ParseResponse(
			response.StatusCode,
			response.StatusText,
			response.Body,
		)
	}
	result := make(map[string]*HistoryEntry, len(raw))
	for _, key := range sortedAnyMapKeys(raw) {
		entryMap, ok := asMap(raw[key])
		if !ok {
			continue
		}
		result[key] = parseHistoryEntryMap(entryMap)
	}
	return result, nil
}

func parseHistoryEntryMap(raw map[string]any) *HistoryEntry {
	entry := &HistoryEntry{Raw: raw}
	if promptSlice, ok := asSlice(raw["prompt"]); ok {
		entry.Prompt = promptSlice
	}
	outputs := make(map[string]map[string]any)
	if rawOutputs, ok := asMap(raw["outputs"]); ok {
		for nodeID, value := range rawOutputs {
			if nodeOutput, ok := asMap(value); ok {
				outputs[nodeID] = nodeOutput
			}
		}
	}
	entry.Outputs = outputs
	if statusMap, ok := asMap(raw["status"]); ok {
		status := &HistoryStatus{
			StatusStr: asStringOrEmpty(statusMap["status_str"]),
		}
		if completed, ok := statusMap["completed"].(bool); ok {
			status.Completed = completed
		}
		if messages, ok := asSlice(statusMap["messages"]); ok {
			status.Messages = make([][]any, 0, len(messages))
			for _, item := range messages {
				if row, ok := asSlice(item); ok {
					status.Messages = append(status.Messages, row)
				}
			}
		}
		entry.Status = status
	}
	return entry
}

// ExecuteWorkflow mirrors ComfyUIClientService.executeWorkflow using HTTP
// polling instead of the SDK WebSocket transport: queue the PromptBuilder
// graph, poll GET /history/{prompt_id} until status.completed, surface
// execution_error/interruption through ErrorHandler, and map configured output
// nodes back into WorkflowResult.Images.
func (c *Client) ExecuteWorkflow(
	ctx context.Context,
	workflow *PromptBuilder,
	onProgress ProgressCallback,
) (*WorkflowResult, error) {
	if c == nil {
		return nil, NewErrorHandler().HandleError(NewServicesError(
			"ComfyUI client is not initialized",
			ServicesReasonConnectionFailed,
			nil,
		))
	}
	if workflow == nil {
		return nil, c.errorHandler.HandleError(NewServicesError(
			"ComfyUI workflow is required",
			ServicesReasonInvalidArgs,
			nil,
		))
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, c.workflowContextError(ctx, contextErr, "")
	}
	graph, err := workflow.Build()
	if err != nil {
		return nil, c.errorHandler.HandleError(NewServicesErrorWithCause(
			"Failed to build ComfyUI workflow: "+err.Error(),
			ServicesReasonWorkflowBuildFailed,
			nil,
			err,
		))
	}

	queued, err := c.QueuePrompt(ctx, graph)
	if err != nil {
		return nil, err
	}
	if queued == nil || queued.PromptID == "" {
		return nil, c.errorHandler.HandleError(NewServicesError(
			"Invalid response from ComfyUI server: missing prompt_id",
			ServicesReasonInvalidResponse,
			map[string]any{"endpoint": "/prompt"},
		))
	}

	pollCtx, cancel := context.WithTimeout(ctx, c.pollTimeout)
	defer cancel()

	outputNodes := workflow.OutputNodes()
	polls := 0
	for {
		if parentErr := ctx.Err(); parentErr != nil {
			return nil, c.workflowContextError(ctx, parentErr, queued.PromptID)
		}
		if pollErr := pollCtx.Err(); pollErr != nil {
			return nil, c.workflowContextError(ctx, pollErr, queued.PromptID)
		}

		entry, historyErr := c.GetHistory(pollCtx, queued.PromptID)
		if historyErr != nil {
			if ctx.Err() != nil || pollCtx.Err() != nil ||
				errors.Is(historyErr, context.Canceled) ||
				errors.Is(historyErr, context.DeadlineExceeded) {
				return nil, c.workflowContextError(
					ctx,
					firstContextError(ctx, pollCtx),
					queued.PromptID,
				)
			}
			return nil, historyErr
		}

		if entry != nil {
			info := ProgressInfo{PromptID: queued.PromptID, Poll: polls}
			if entry.Status != nil {
				info.StatusStr = entry.Status.StatusStr
				info.Completed = entry.Status.Completed
				info.Messages = entry.Status.Messages
			}
			if onProgress != nil {
				onProgress(info)
			}
			if failure := c.errorHandler.ParseHistoryEntry(entry.Raw); failure != nil {
				return nil, failure
			}
			if entry.Status != nil && entry.Status.Completed {
				return buildWorkflowResult(queued.PromptID, entry.Outputs, outputNodes), nil
			}
		} else if onProgress != nil {
			onProgress(ProgressInfo{PromptID: queued.PromptID, Poll: polls})
		}
		polls++

		timer := time.NewTimer(c.pollInterval)
		select {
		case <-pollCtx.Done():
			timer.Stop()
			return nil, c.workflowContextError(
				ctx,
				firstContextError(ctx, pollCtx),
				queued.PromptID,
			)
		case <-timer.C:
		}
	}
}

func firstContextError(parent, poll context.Context) error {
	if parent != nil && parent.Err() != nil {
		return parent.Err()
	}
	if poll != nil && poll.Err() != nil {
		return poll.Err()
	}
	return context.DeadlineExceeded
}

func (c *Client) workflowContextError(
	parent context.Context,
	contextErr error,
	promptID string,
) *RuntimeError {
	details := map[string]any{"promptId": promptID}
	if errors.Is(contextErr, context.DeadlineExceeded) {
		if parent != nil && errors.Is(parent.Err(), context.DeadlineExceeded) {
			return c.errorHandler.HandleError(NewServicesErrorWithCause(
				"ComfyUI workflow execution timed out",
				ServicesReasonTimeout,
				details,
				errors.Join(context.DeadlineExceeded, parent.Err()),
			))
		}
		return c.errorHandler.HandleError(NewServicesErrorWithCause(
			fmt.Sprintf("ComfyUI workflow execution timed out after %s", c.pollTimeout),
			ServicesReasonTimeout,
			details,
			context.DeadlineExceeded,
		))
	}
	if errors.Is(contextErr, context.Canceled) {
		return c.errorHandler.HandleError(NewServicesErrorWithCause(
			"ComfyUI workflow execution canceled",
			ServicesReasonExecutionFailed,
			details,
			context.Canceled,
		))
	}
	return c.errorHandler.HandleError(NewServicesErrorWithCause(
		"ComfyUI workflow execution failed",
		ServicesReasonExecutionFailed,
		details,
		contextErr,
	))
}

func buildWorkflowResult(
	promptID string,
	outputs map[string]map[string]any,
	outputNodes map[string]string,
) *WorkflowResult {
	raw := make(map[string]map[string]any, len(outputs))
	for nodeID, output := range outputs {
		raw[nodeID] = output
	}
	orderedOutputs := make(map[string]any, len(outputs))
	for _, outputKey := range sortedStringKeys(outputNodes) {
		nodeID := outputNodes[outputKey]
		if nodeID == "" {
			continue
		}
		if output, ok := outputs[nodeID]; ok {
			orderedOutputs[outputKey] = output
		}
	}

	nodeOrder := make([]string, 0, len(outputs))
	seenNodes := make(map[string]struct{}, len(outputs))
	for _, outputKey := range sortedStringKeys(outputNodes) {
		nodeID := outputNodes[outputKey]
		if nodeID == "" {
			continue
		}
		if _, exists := outputs[nodeID]; !exists {
			continue
		}
		if _, seen := seenNodes[nodeID]; seen {
			continue
		}
		seenNodes[nodeID] = struct{}{}
		nodeOrder = append(nodeOrder, nodeID)
	}
	remaining := make([]string, 0, len(outputs))
	for nodeID := range outputs {
		if _, seen := seenNodes[nodeID]; !seen {
			remaining = append(remaining, nodeID)
		}
	}
	sortNodeIDs(remaining)
	nodeOrder = append(nodeOrder, remaining...)

	images := make([]ImageOutput, 0)
	for _, nodeID := range nodeOrder {
		output := outputs[nodeID]
		rawImages, ok := asSlice(output["images"])
		if !ok {
			continue
		}
		for _, rawImage := range rawImages {
			imageMap, ok := asMap(rawImage)
			if !ok {
				continue
			}
			image := ImageOutput{
				Filename:  asStringOrEmpty(imageMap["filename"]),
				Subfolder: asStringOrEmpty(imageMap["subfolder"]),
				Type:      asStringOrEmpty(imageMap["type"]),
			}
			if image.Filename == "" {
				continue
			}
			images = append(images, image)
		}
	}

	return &WorkflowResult{
		PromptID: promptID,
		Raw:      raw,
		Outputs:  orderedOutputs,
		Images:   images,
	}
}

func sortNodeIDs(nodeIDs []string) {
	sort.SliceStable(nodeIDs, func(i, j int) bool {
		left, leftErr := strconv.Atoi(nodeIDs[i])
		right, rightErr := strconv.Atoi(nodeIDs[j])
		if leftErr == nil && rightErr == nil {
			return left < right
		}
		return nodeIDs[i] < nodeIDs[j]
	})
}
