package tools

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// RunnerTool is the shared executor for Tier 2/3 tools backed by RunnerPort.
// It validates the action/arguments through the manifest + plan builder, routes
// to the injected runner and maps the result; it never waits on a device.
type RunnerTool struct {
	manifest Manifest
	port     RunnerPort
	plan     planBuilder
}

func newRunnerTool(manifest Manifest, port RunnerPort, plan planBuilder) (*RunnerTool, error) {
	if port == nil {
		return nil, fmt.Errorf("tool %s requires a RunnerPort", manifest.Identifier)
	}
	if plan == nil {
		return nil, fmt.Errorf("tool %s requires a plan builder", manifest.Identifier)
	}
	if err := validateManifest(manifest); err != nil {
		return nil, err
	}
	return &RunnerTool{manifest: manifest, port: port, plan: plan}, nil
}

// Manifest returns the tool manifest.
func (t *RunnerTool) Manifest() Manifest { return t.manifest }

// Execute validates and routes one external-runner action.
func (t *RunnerTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if _, ok := t.manifest.Action(inv.Action); !ok {
		return ToolOutput{}, NewError(
			ErrorCodeUnknownAction,
			fmt.Sprintf("unknown %s action %q", t.manifest.Identifier, inv.Action),
		)
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "external runner is not configured")
	}
	plan, err := t.plan(ctx, inv)
	if err != nil {
		return ToolOutput{}, err
	}
	if plan.Arguments == nil {
		plan.Arguments = map[string]any{}
	}
	result, err := t.port.Run(ctx, inv.Scope, RunnerRequest{
		ToolIdentifier: t.manifest.Identifier,
		Action:         inv.Action,
		Arguments:      plan.Arguments,
		TimeoutMs:      plan.TimeoutMs,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	return runnerResultOutput(result)
}

// Resume resumes parked runner work by ticket id.
func (t *RunnerTool) Resume(ctx context.Context, scope Scope, ticketID string) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	ticket, err := requireTicket(ticketID)
	if err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "external runner is not configured")
	}
	result, err := t.port.Resume(ctx, scope, ticket)
	if err != nil {
		return ToolOutput{}, err
	}
	return runnerResultOutput(result)
}

// Cancel cancels parked runner work by ticket id.
func (t *RunnerTool) Cancel(ctx context.Context, scope Scope, ticketID string) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	ticket, err := requireTicket(ticketID)
	if err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "external runner is not configured")
	}
	result, err := t.port.Cancel(ctx, scope, ticket)
	if err != nil {
		return ToolOutput{}, err
	}
	return runnerResultOutput(result)
}

// RelayTool is the shared executor for device-bound tools backed by
// DeviceRelayPort (remote device, local system, browser).
type RelayTool struct {
	manifest Manifest
	port     DeviceRelayPort
	plan     planBuilder
}

func newRelayTool(manifest Manifest, port DeviceRelayPort, plan planBuilder) (*RelayTool, error) {
	if port == nil {
		return nil, fmt.Errorf("tool %s requires a DeviceRelayPort", manifest.Identifier)
	}
	if plan == nil {
		return nil, fmt.Errorf("tool %s requires a plan builder", manifest.Identifier)
	}
	if err := validateManifest(manifest); err != nil {
		return nil, err
	}
	return &RelayTool{manifest: manifest, port: port, plan: plan}, nil
}

// Manifest returns the tool manifest.
func (t *RelayTool) Manifest() Manifest { return t.manifest }

// Execute validates and routes one device-relay action.
func (t *RelayTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if _, ok := t.manifest.Action(inv.Action); !ok {
		return ToolOutput{}, NewError(
			ErrorCodeUnknownAction,
			fmt.Sprintf("unknown %s action %q", t.manifest.Identifier, inv.Action),
		)
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "device relay is not configured")
	}
	plan, err := t.plan(ctx, inv)
	if err != nil {
		return ToolOutput{}, err
	}
	if plan.Arguments == nil {
		plan.Arguments = map[string]any{}
	}
	deviceID := strings.TrimSpace(plan.DeviceID)
	if deviceID == "" {
		deviceID = strings.TrimSpace(inv.Scope.DeviceID)
	}
	result, err := t.port.Call(ctx, inv.Scope, DeviceRelayRequest{
		ToolIdentifier: t.manifest.Identifier,
		Action:         inv.Action,
		DeviceID:       deviceID,
		SessionID:      plan.SessionID,
		Arguments:      plan.Arguments,
		TimeoutMs:      plan.TimeoutMs,
	})
	if err != nil {
		return ToolOutput{}, err
	}
	return runnerResultOutput(result)
}

// Resume resumes parked device-relay work by ticket id.
func (t *RelayTool) Resume(ctx context.Context, scope Scope, ticketID string) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	ticket, err := requireTicket(ticketID)
	if err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "device relay is not configured")
	}
	result, err := t.port.Resume(ctx, scope, ticket)
	if err != nil {
		return ToolOutput{}, err
	}
	return runnerResultOutput(result)
}

// Cancel cancels parked device-relay work by ticket id.
func (t *RelayTool) Cancel(ctx context.Context, scope Scope, ticketID string) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	ticket, err := requireTicket(ticketID)
	if err != nil {
		return ToolOutput{}, err
	}
	if t.port == nil {
		return ToolOutput{}, NewError(ErrorCodeUnavailable, "device relay is not configured")
	}
	result, err := t.port.Cancel(ctx, scope, ticket)
	if err != nil {
		return ToolOutput{}, err
	}
	return runnerResultOutput(result)
}

// WebBrowsingTool routes search through RunnerPort and page crawling through
// the injectable HTTPPort after SSRFGuard validation.
type WebBrowsingTool struct {
	manifest Manifest
	runner   RunnerPort
	httpPort HTTPPort
	ssrf     SSRFGuard
}

func newWebBrowsingTool(
	runner RunnerPort,
	httpPort HTTPPort,
	ssrfGuard SSRFGuard,
) (*WebBrowsingTool, error) {
	if runner == nil {
		return nil, fmt.Errorf("tool %s requires a RunnerPort", WebBrowsingIdentifier)
	}
	if httpPort == nil {
		return nil, fmt.Errorf("tool %s requires an HTTPPort", WebBrowsingIdentifier)
	}
	if ssrfGuard == nil {
		return nil, fmt.Errorf("tool %s requires an SSRFGuard", WebBrowsingIdentifier)
	}
	manifest := webBrowsingManifest()
	if err := validateManifest(manifest); err != nil {
		return nil, err
	}
	return &WebBrowsingTool{
		manifest: manifest,
		runner:   runner,
		httpPort: httpPort,
		ssrf:     ssrfGuard,
	}, nil
}

// Manifest returns the web-browsing manifest.
func (t *WebBrowsingTool) Manifest() Manifest { return t.manifest }

// Execute validates and routes one web-browsing action.
func (t *WebBrowsingTool) Execute(ctx context.Context, inv Invocation) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	if _, ok := t.manifest.Action(inv.Action); !ok {
		return ToolOutput{}, NewError(
			ErrorCodeUnknownAction,
			fmt.Sprintf("unknown %s action %q", t.manifest.Identifier, inv.Action),
		)
	}
	switch inv.Action {
	case "search":
		args, timeout, err := normalizeWebBrowsingSearch(inv)
		if err != nil {
			return ToolOutput{}, err
		}
		result, err := t.runner.Run(ctx, inv.Scope, RunnerRequest{
			ToolIdentifier: t.manifest.Identifier,
			Action:         inv.Action,
			Arguments:      args,
			TimeoutMs:      timeout,
		})
		if err != nil {
			return ToolOutput{}, err
		}
		return runnerResultOutput(result)
	case "crawlSinglePage":
		urlValue, offset, err := normalizeCrawlSingle(inv)
		if err != nil {
			return ToolOutput{}, err
		}
		response, err := t.fetchPage(ctx, inv.Scope, urlValue)
		if err != nil {
			return ToolOutput{}, err
		}
		if response.StatusCode < 200 || response.StatusCode >= 400 {
			return ToolOutput{}, NewError(
				ErrorCodeUnavailable,
				fmt.Sprintf("web request failed with status %d", response.StatusCode),
			)
		}
		content := string(response.Body)
		return ToolOutput{
			Content: content,
			Output: map[string]any{
				"url":        urlValue,
				"finalUrl":   response.FinalURL,
				"statusCode": response.StatusCode,
				"content":    content,
				"offset":     offset,
			},
			Status: RunStatusCompleted,
		}, nil
	case "crawlMultiPages":
		urls, err := normalizeCrawlMulti(inv)
		if err != nil {
			return ToolOutput{}, err
		}
		results := make([]map[string]any, 0, len(urls))
		successes := 0
		sections := make([]string, 0, len(urls))
		for _, urlValue := range urls {
			response, err := t.fetchPage(ctx, inv.Scope, urlValue)
			if err != nil {
				return ToolOutput{}, err
			}
			entry := map[string]any{
				"url":        urlValue,
				"finalUrl":   response.FinalURL,
				"statusCode": response.StatusCode,
			}
			if response.StatusCode >= 200 && response.StatusCode < 400 {
				content := string(response.Body)
				entry["content"] = content
				entry["success"] = true
				successes++
				sections = append(sections, content)
			} else {
				entry["success"] = false
			}
			results = append(results, entry)
		}
		if successes == 0 {
			return ToolOutput{}, NewError(ErrorCodeUnavailable, "web crawl failed for all requested pages")
		}
		return ToolOutput{
			Content: strings.Join(sections, "\n\n"),
			Output: map[string]any{
				"results":   results,
				"count":     successes,
				"requested": len(urls),
			},
			Status: RunStatusCompleted,
		}, nil
	default:
		return ToolOutput{}, NewError(
			ErrorCodeUnknownAction,
			fmt.Sprintf("unknown %s action %q", t.manifest.Identifier, inv.Action),
		)
	}
}

func (t *WebBrowsingTool) fetchPage(
	ctx context.Context,
	scope Scope,
	urlValue string,
) (HTTPResponse, error) {
	if err := t.ssrf.ValidateURL(ctx, scope, urlValue); err != nil {
		return HTTPResponse{}, newCodedError(
			ErrorCodePermissionDenied,
			"URL is not allowed by network policy",
			err,
		)
	}
	return t.httpPort.Do(ctx, scope, HTTPRequest{
		Method: http.MethodGet,
		URL:    urlValue,
		Headers: map[string]string{
			"Accept": "text/html,application/xhtml+xml,text/plain;q=0.9,*/*;q=0.1",
		},
	})
}

// Resume resumes parked web search work through RunnerPort.
func (t *WebBrowsingTool) Resume(ctx context.Context, scope Scope, ticketID string) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	ticket, err := requireTicket(ticketID)
	if err != nil {
		return ToolOutput{}, err
	}
	result, err := t.runner.Resume(ctx, scope, ticket)
	if err != nil {
		return ToolOutput{}, err
	}
	return runnerResultOutput(result)
}

// Cancel cancels parked web search work through RunnerPort.
func (t *WebBrowsingTool) Cancel(ctx context.Context, scope Scope, ticketID string) (ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return ToolOutput{}, err
	}
	ticket, err := requireTicket(ticketID)
	if err != nil {
		return ToolOutput{}, err
	}
	result, err := t.runner.Cancel(ctx, scope, ticket)
	if err != nil {
		return ToolOutput{}, err
	}
	return runnerResultOutput(result)
}
