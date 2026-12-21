package api

import (
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	agentv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent/agentv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
)

// AgentEvalHandler adapts AgentEvalService RPCs to app.AgentEvalService.
type AgentEvalHandler struct {
	service *app.AgentEvalService
}

var _ agentv1connect.AgentEvalServiceHandler = (*AgentEvalHandler)(nil)

// NewAgentEvalHandler builds an eval handler over the PostgreSQL pool.
func NewAgentEvalHandler(db *sql.DB, opts ...HandlerOption) *AgentEvalHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.ResourceServiceOption, 0, 1)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithResourceClock(cfg.clock))
	}
	return &AgentEvalHandler{service: app.NewAgentEvalService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *AgentEvalHandler) Handler(
	opts ...connect.HandlerOption,
) (string, http.Handler) {
	return agentv1connect.NewAgentEvalServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *AgentEvalHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}
