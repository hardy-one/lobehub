package mcp

import (
	"context"
	"errors"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

// handleLegacyElicitationRequest answers a legacy server-initiated
// elicitation/create request. The handler parks on the ElicitationService and
// replies only after the person accepts, declines or cancels.
func (c *Client) handleLegacyElicitationRequest(
	ctx context.Context,
	request ServerRequest,
) (any, error) {
	if c.Era() != "legacy" || !c.opts.ElicitationEnabled {
		return nil, &rpcHandlerError{code: core.CodeMethodNotFound}
	}
	active := c.getActiveLegacy()
	if active == nil || active.service == nil {
		return nil, &rpcHandlerError{code: core.CodeInternalError}
	}
	parsed, err := core.ParseElicitRequest(request.Params, false)
	if err != nil {
		return nil, &rpcHandlerError{code: core.CodeInvalidParams}
	}
	callCtx, release := mergeCancel(ctx, active.ctx)
	defer release()

	pending, err := active.service.suspend(callCtx, suspension{
		Kind:       ElicitationKindLegacyRequest,
		Round:      1,
		Requests:   map[string]core.ElicitRequest{"input": parsed},
		Checkpoint: elicitationCheckpoint{Round: 1},
		Deadline:   active.deadline,
		ToolCallID: active.toolCallID,
		Binding:    active.binding,
	})
	if err != nil {
		return nil, &rpcHandlerError{code: core.CodeInternalError}
	}
	responses, _, waitErr := active.service.waitForDecision(callCtx, pending.ID)
	if waitErr != nil {
		var mcpErr *Error
		if errors.As(waitErr, &mcpErr) && mcpErr != nil {
			switch mcpErr.Kind {
			case ErrorKindUserDeclined:
				return core.ElicitResult{Action: core.ElicitActionDecline}, nil
			case ErrorKindCanceled, ErrorKindTimeout:
				return core.ElicitResult{Action: core.ElicitActionCancel}, nil
			}
		}
		if callCtx.Err() != nil {
			return core.ElicitResult{Action: core.ElicitActionCancel}, nil
		}
		return nil, &rpcHandlerError{code: core.CodeInternalError}
	}
	response, ok := responses["input"]
	if !ok {
		return nil, &rpcHandlerError{code: core.CodeInternalError}
	}
	completeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = active.service.complete(completeCtx, pending.ID)
	return response, nil
}
