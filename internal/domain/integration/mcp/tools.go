package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

// CallOptions controls one tools/call invocation.
type CallOptions struct {
	Interactive bool
	Elicitation *ElicitationService
	MaxRounds   int
	Deadline    time.Time
	// Binding optionally binds the private continuation record to a caller
	// scope token. It never appears in the public pending projection.
	Binding string
}

// InputRequiredError reports that a non-interactive tools/call suspended for
// user input. The public pending projection carries no requestState or answers.
type InputRequiredError struct {
	Pending PendingElicitation
}

func (e *InputRequiredError) Error() string {
	return "MCP tool call requires user input"
}

type continuation struct {
	responses     map[string]core.ElicitResult
	sendResponses bool
	state         requestState
	hasState      bool
}

// ListTools calls tools/list once.
func (c *Client) ListTools(ctx context.Context, params *core.ListToolsParams) (*core.ListToolsResult, error) {
	if err := c.ensureInitialized("tools/list"); err != nil {
		return nil, err
	}
	rawParams := json.RawMessage(`{}`)
	if params != nil {
		encoded, err := json.Marshal(params)
		if err != nil {
			return nil, invalidArgumentError("tools/list", "invalid tools/list parameters")
		}
		rawParams = encoded
	}
	resultRaw, err := c.request(ctx, "tools/list", rawParams)
	if err != nil {
		return nil, err
	}
	result, decodeErr := core.DecodeListToolsResult(resultRaw)
	if decodeErr != nil {
		if errors.Is(decodeErr, core.ErrInputRequiredResult) {
			return nil, protocolError("tools/list", "MCP tools/list does not support input_required")
		}
		return nil, protocolError("tools/list", "invalid MCP tools/list result")
	}
	return result, nil
}

// ListAllTools follows nextCursor up to maxPages (default 100). It rejects
// repeated cursors so a misbehaving server cannot loop forever.
func (c *Client) ListAllTools(ctx context.Context, maxPages int) ([]core.Tool, error) {
	if maxPages <= 0 {
		maxPages = 100
	}
	seen := map[string]struct{}{}
	var cursor string
	var tools []core.Tool
	for page := 0; page < maxPages; page++ {
		result, err := c.ListTools(ctx, &core.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, err
		}
		tools = append(tools, result.Tools...)
		if result.NextCursor == "" {
			return tools, nil
		}
		if _, duplicate := seen[result.NextCursor]; duplicate {
			return nil, protocolError("tools/list", "MCP tools/list returned a repeated cursor")
		}
		seen[result.NextCursor] = struct{}{}
		cursor = result.NextCursor
	}
	return nil, protocolError("tools/list", "MCP tools/list exceeded the maximum pages")
}

// CallTool performs tools/call. Non-interactive calls return InputRequiredError
// when the server suspends; interactive calls wait for Resolve and resume the
// original call up to MaxRounds.
func (c *Client) CallTool(
	ctx context.Context,
	params core.CallToolParams,
	opts CallOptions,
) (*core.ToolCallResult, error) {
	if !opts.Interactive {
		result, pending, err := c.StartToolCall(ctx, params, opts)
		if err != nil {
			return nil, err
		}
		if pending != nil {
			return nil, &InputRequiredError{Pending: *pending}
		}
		return result, nil
	}
	service := c.serviceFor(opts)
	result, pending, err := c.StartToolCall(ctx, params, opts)
	if err != nil {
		return nil, err
	}
	for pending != nil {
		outcome, waitErr := service.Wait(ctx, pending.ID)
		if waitErr != nil {
			return nil, waitErr
		}
		if outcome.Status != ElicitationStatusResolving && outcome.Status != ElicitationStatusResolved {
			return nil, protocolError("tools/call", "MCP elicitation is not resolved")
		}
		result, nextPending, resumeErr := c.ResumeToolCall(ctx, params, pending.ID, opts)
		if resumeErr != nil {
			return nil, resumeErr
		}
		if result != nil {
			return result, nil
		}
		if nextPending == nil {
			return nil, protocolError("tools/call", "MCP continuation is missing")
		}
		pending = nextPending
	}
	return result, nil
}

// StartToolCall issues tools/call once. It returns either a complete result or
// a public pending projection whose private requestState stays in the store.
func (c *Client) StartToolCall(
	ctx context.Context,
	params core.CallToolParams,
	opts CallOptions,
) (*core.ToolCallResult, *PendingElicitation, error) {
	if err := c.ensureInitialized("tools/call"); err != nil {
		return nil, nil, err
	}
	if err := validateCallParams(params); err != nil {
		return nil, nil, err
	}
	service := c.serviceFor(opts)
	deadline := c.deadlineFor(ctx, opts, service)
	result, checkpoint, err := c.withLegacyHost(ctx, service, deadline, opts.Binding, func() (*core.ToolCallResult, *inputRequiredCheckpoint, error) {
		return c.callToolOnce(ctx, params, nil, 1)
	})
	if err != nil {
		return nil, nil, err
	}
	if result != nil {
		return result, nil, nil
	}
	if checkpoint == nil {
		return nil, nil, protocolError("tools/call", "invalid MCP tool result")
	}
	pending, suspendErr := c.suspendCheckpoint(ctx, params, checkpoint, service, deadline, opts.Binding)
	if suspendErr != nil {
		return nil, nil, suspendErr
	}
	return nil, pending, nil
}

// ResumeToolCall continues a suspended modern or legacy-URL call. The caller
// must first resolve the pending item; a still-pending item is returned as-is.
func (c *Client) ResumeToolCall(
	ctx context.Context,
	params core.CallToolParams,
	pendingID string,
	opts CallOptions,
) (*core.ToolCallResult, *PendingElicitation, error) {
	if err := c.ensureInitialized("tools/call"); err != nil {
		return nil, nil, err
	}
	if err := validateCallParams(params); err != nil {
		return nil, nil, err
	}
	service := c.serviceFor(opts)
	record, _, err := service.loadRecord(ctx, pendingID)
	if err != nil {
		return nil, nil, err
	}
	if record.CallHash != "" && record.CallHash != fingerprintCall(params) {
		return nil, nil, invalidArgumentError(
			"tools/call",
			"MCP continuation call does not match the pending elicitation",
		)
	}
	if record.Binding != "" && record.Binding != opts.Binding {
		return nil, nil, invalidArgumentError(
			"tools/call",
			"MCP continuation binding does not match the pending elicitation",
		)
	}
	if record.SupersededBy != "" {
		return nil, nil, &Error{
			Kind:    ErrorKindConflict,
			Op:      "tools/call",
			Message: "MCP elicitation was superseded by a newer round",
		}
	}
	switch record.Pending.Status {
	case ElicitationStatusPending:
		public := clonePending(record.Pending)
		return nil, &public, nil
	case ElicitationStatusDeclined:
		return nil, nil, userDeclinedError("tools/call")
	case ElicitationStatusCanceled:
		return nil, nil, elicitationCanceledError("tools/call")
	case ElicitationStatusTimedOut:
		return nil, nil, elicitationTimeoutError("tools/call")
	case ElicitationStatusResolved:
		return nil, nil, &Error{
			Kind:    ErrorKindConflict,
			Op:      "tools/call",
			Message: "MCP elicitation already completed",
		}
	case ElicitationStatusResolving:
	default:
		return nil, nil, protocolError("tools/call", "invalid MCP elicitation state")
	}

	var cont *continuation
	if record.Checkpoint.LegacyURL {
		if err := requireAccepted(record.Responses); err != nil {
			return nil, nil, err
		}
	} else {
		responses := map[string]core.ElicitResult{}
		if len(record.Pending.Requests) > 0 {
			for key := range record.Pending.Requests {
				response, exists := record.Responses[key]
				if !exists {
					return nil, nil, protocolError("tools/call", "MCP elicitation response is incomplete")
				}
				if err := requireAccepted(map[string]core.ElicitResult{key: response}); err != nil {
					return nil, nil, err
				}
				responses[key] = response
			}
		} else {
			control, exists := record.Responses[core.ContinuationControlKey]
			if !exists {
				return nil, nil, protocolError("tools/call", "MCP continuation decision is missing")
			}
			if err := requireAccepted(map[string]core.ElicitResult{core.ContinuationControlKey: control}); err != nil {
				return nil, nil, err
			}
		}
		cont = &continuation{
			responses:     responses,
			sendResponses: true,
			state:         record.Checkpoint.State,
			hasState:      record.Checkpoint.HasState,
		}
	}

	nextRound := record.Pending.Round + 1
	maxRounds := c.maxRoundsFor(opts)
	deadline := record.Pending.Deadline
	result, checkpoint, err := c.withLegacyHost(ctx, service, deadline, opts.Binding, func() (*core.ToolCallResult, *inputRequiredCheckpoint, error) {
		return c.callToolOnce(ctx, params, cont, nextRound)
	})
	if err != nil {
		return nil, nil, err
	}
	if result != nil {
		_ = service.complete(ctx, pendingID)
		return result, nil, nil
	}
	if checkpoint == nil {
		return nil, nil, protocolError("tools/call", "invalid MCP tool result")
	}
	if nextRound > maxRounds {
		_ = service.complete(ctx, pendingID)
		return nil, nil, &Error{
			Kind:    ErrorKindProtocol,
			Op:      "tools/call",
			Message: "MCP elicitation exceeded the maximum rounds",
		}
	}
	newPending, suspendErr := c.suspendCheckpoint(ctx, params, checkpoint, service, deadline, opts.Binding)
	if suspendErr != nil {
		return nil, nil, suspendErr
	}
	if err := service.supersede(ctx, pendingID, newPending.ID); err != nil {
		return nil, nil, err
	}
	return nil, newPending, nil
}

func (c *Client) callToolOnce(
	ctx context.Context,
	params core.CallToolParams,
	cont *continuation,
	round int,
) (*core.ToolCallResult, *inputRequiredCheckpoint, error) {
	rawParams, err := buildCallToolParams(params, cont)
	if err != nil {
		return nil, nil, err
	}
	resultRaw, requestErr := c.rawRequest(ctx, "tools/call", rawParams)
	if requestErr != nil {
		var rpcErr *jsonRPCError
		if errors.As(requestErr, &rpcErr) && rpcErr != nil && rpcErr.code == core.CodeURLElicitationRequired {
			checkpoint, parseErr := parseURLElicitationRequired(rpcErr.data, round)
			if parseErr != nil {
				return nil, nil, parseErr
			}
			return nil, checkpoint, nil
		}
		return nil, nil, c.mapError("tools/call", requestErr)
	}
	resultType, typeErr := core.ParseResultType(resultRaw)
	if typeErr != nil {
		return nil, nil, protocolError("tools/call", "invalid MCP tool result")
	}
	if resultType == "input_required" {
		checkpoint, parseErr := parseInputRequiredResult(resultRaw, round)
		if parseErr != nil {
			return nil, nil, parseErr
		}
		return nil, checkpoint, nil
	}
	result, decodeErr := core.DecodeToolCallResult(resultRaw)
	if decodeErr != nil {
		return nil, nil, protocolError("tools/call", "invalid MCP tool result")
	}
	return result, nil, nil
}

func buildCallToolParams(params core.CallToolParams, cont *continuation) (json.RawMessage, error) {
	obj := map[string]json.RawMessage{
		"name": mustMarshal(params.Name),
	}
	if len(params.Arguments) > 0 && !core.IsNullRaw(params.Arguments) {
		obj["arguments"] = append(json.RawMessage(nil), params.Arguments...)
	}
	if cont != nil {
		if cont.sendResponses {
			encoded, err := json.Marshal(cont.responses)
			if err != nil {
				return nil, invalidArgumentError("tools/call", "invalid MCP continuation responses")
			}
			obj["inputResponses"] = encoded
		}
		if cont.hasState {
			obj["requestState"] = mustMarshal(string(cont.state))
		}
	}
	encoded, err := json.Marshal(obj)
	if err != nil {
		return nil, invalidArgumentError("tools/call", "invalid MCP tool call parameters")
	}
	return encoded, nil
}

func (c *Client) suspendCheckpoint(
	ctx context.Context,
	params core.CallToolParams,
	checkpoint *inputRequiredCheckpoint,
	service *ElicitationService,
	deadline time.Time,
	binding string,
) (*PendingElicitation, error) {
	round := checkpoint.Checkpoint.Round
	if round <= 0 {
		round = 1
		checkpoint.Checkpoint.Round = round
	}
	if round > MaxElicitationRounds {
		return nil, &Error{
			Kind:    ErrorKindProtocol,
			Op:      "tools/call",
			Message: "MCP elicitation exceeded the maximum rounds",
		}
	}
	kind := ElicitationKindModernInputRequired
	if checkpoint.Checkpoint.LegacyURL {
		kind = ElicitationKindLegacyURL
	}
	callHash := fingerprintCall(params)
	return service.suspend(ctx, suspension{
		Kind:       kind,
		Round:      round,
		Requests:   checkpoint.Requests,
		Checkpoint: checkpoint.Checkpoint,
		Deadline:   deadline,
		ToolCallID: callHash,
		CallHash:   callHash,
		Binding:    binding,
	})
}

func requireAccepted(responses map[string]core.ElicitResult) error {
	if len(responses) == 0 {
		return protocolError("tools/call", "MCP elicitation response is missing")
	}
	for _, response := range responses {
		switch response.Action {
		case core.ElicitActionAccept:
		case core.ElicitActionDecline:
			return userDeclinedError("tools/call")
		case core.ElicitActionCancel:
			return elicitationCanceledError("tools/call")
		default:
			return protocolError("tools/call", "invalid MCP elicitation action")
		}
	}
	return nil
}

func (c *Client) serviceFor(opts CallOptions) *ElicitationService {
	if opts.Elicitation != nil {
		return opts.Elicitation
	}
	return c.elicitation
}

func (c *Client) maxRoundsFor(opts CallOptions) int {
	if opts.MaxRounds > 0 {
		return opts.MaxRounds
	}
	return MaxElicitationRounds
}

func (c *Client) deadlineFor(
	ctx context.Context,
	opts CallOptions,
	service *ElicitationService,
) time.Time {
	if !opts.Deadline.IsZero() {
		return opts.Deadline
	}
	if deadline, ok := ctx.Deadline(); ok {
		return deadline
	}
	return service.now().Add(service.defaultTimeout)
}

func (c *Client) withLegacyHost(
	ctx context.Context,
	service *ElicitationService,
	deadline time.Time,
	binding string,
	fn func() (*core.ToolCallResult, *inputRequiredCheckpoint, error),
) (*core.ToolCallResult, *inputRequiredCheckpoint, error) {
	if c.Era() != "legacy" || !c.opts.ElicitationEnabled {
		return fn()
	}
	c.legacyMu.Lock()
	defer c.legacyMu.Unlock()
	c.legacySeq++
	callID := "legacy_" + strings.TrimSpace(strconv.FormatUint(c.legacySeq, 10))
	c.setActiveLegacy(&activeLegacyCall{
		ctx:        ctx,
		service:    service,
		deadline:   deadline,
		toolCallID: callID,
		binding:    binding,
	})
	defer c.setActiveLegacy(nil)
	return fn()
}

func (c *Client) setActiveLegacy(active *activeLegacyCall) {
	c.stateMu.Lock()
	c.activeLegacy = active
	c.stateMu.Unlock()
}

func (c *Client) getActiveLegacy() *activeLegacyCall {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	return c.activeLegacy
}
