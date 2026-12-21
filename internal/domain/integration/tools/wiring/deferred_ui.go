package wiring

import (
	"context"
	"fmt"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

const (
	defaultA2UIDeferredReason = "A2UI processor/catalog and live-surface sandbox are not wired in this deployment"
	defaultAUVDeferredReason  = "computer-use device gateway is not wired in this deployment"
)

type deferredA2UIPort struct {
	reason string
}

func (p deferredA2UIPort) err() error {
	reason := p.reason
	if reason == "" {
		reason = defaultA2UIDeferredReason
	}
	return fmt.Errorf("%w: %s", tools.ErrUnavailable, reason)
}

// NewDeferredA2UIPort returns an A2UI port whose actions fail closed with a
// clear reason. It never fabricates a validated card or live surface.
func NewDeferredA2UIPort(reason string) tools.A2UIPort {
	return deferredA2UIPort{reason: reason}
}

func (p deferredA2UIPort) RenderUI(
	context.Context,
	tools.Scope,
	tools.A2UIRenderInput,
) (tools.A2UIRenderOutcome, error) {
	return tools.A2UIRenderOutcome{}, p.err()
}

func (p deferredA2UIPort) ReadCardDocs(
	context.Context,
	tools.Scope,
	tools.A2UICardDocsInput,
) (string, error) {
	return "", p.err()
}

func (p deferredA2UIPort) CreateLiveSurface(
	context.Context,
	tools.Scope,
	tools.A2UILiveSurfaceInput,
) (tools.A2UILiveSurfaceOutcome, error) {
	return tools.A2UILiveSurfaceOutcome{}, p.err()
}

func (p deferredA2UIPort) RepairLiveSurfaceScript(
	context.Context,
	tools.Scope,
	tools.A2UIRepairLiveSurfaceInput,
) (tools.A2UILiveSurfaceOutcome, error) {
	return tools.A2UILiveSurfaceOutcome{}, p.err()
}

type deferredAUVPort struct {
	reason string
}

func (p deferredAUVPort) err() error {
	reason := p.reason
	if reason == "" {
		reason = defaultAUVDeferredReason
	}
	return fmt.Errorf("%w: %s", tools.ErrUnavailable, reason)
}

// NewDeferredAUVPort returns a Computer Use port whose invocation fails closed
// because no device gateway is wired. It never fabricates an exit code.
func NewDeferredAUVPort(reason string) tools.AUVPort {
	return deferredAUVPort{reason: reason}
}

func (p deferredAUVPort) RunCommand(
	context.Context,
	tools.Scope,
	tools.AUVCommandInput,
) (tools.AUVCommandResult, error) {
	return tools.AUVCommandResult{}, p.err()
}
