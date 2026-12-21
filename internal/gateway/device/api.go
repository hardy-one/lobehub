package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

const (
	defaultAPITimeout = 60 * time.Second
	maxAPITimeout     = 10 * time.Minute
	maxAPIRequestBody = 1 << 20
	ptyStreamPoll     = 100 * time.Millisecond
)

// HTTPAuthFunc authenticates a device-control API request.
type HTTPAuthFunc func(ctx context.Context, req *http.Request) (RequestActor, error)

// TicketIssuer issues one-use device connection tickets.
type TicketIssuer interface {
	Issue(ctx context.Context, grant DeviceTicketGrant) (string, bool, error)
}

type apiOptions struct {
	authenticate HTTPAuthFunc
	authorizer   Authorizer
	tickets      TicketIssuer
	logger       *slog.Logger
}

// APIOption customizes the device-control HTTP API.
type APIOption func(*apiOptions)

// WithHTTPAuthenticator sets the verified caller authentication adapter.
func WithHTTPAuthenticator(authenticate HTTPAuthFunc) APIOption {
	return func(o *apiOptions) {
		o.authenticate = authenticate
	}
}

// WithAuthorizer sets the device permission checker.
func WithAuthorizer(authorizer Authorizer) APIOption {
	return func(o *apiOptions) {
		o.authorizer = authorizer
	}
}

// WithTicketIssuer enables ticket issuance for authenticated callers.
func WithTicketIssuer(issuer TicketIssuer) APIOption {
	return func(o *apiOptions) {
		o.tickets = issuer
	}
}

// WithAPILogger sets the API logger.
func WithAPILogger(logger *slog.Logger) APIOption {
	return func(o *apiOptions) {
		if logger != nil {
			o.logger = logger
		}
	}
}

// API exposes authenticated device management, shell, PTY, Git, and file RPCs.
type API struct {
	registry     *Registry
	authenticate HTTPAuthFunc
	authorizer   Authorizer
	tickets      TicketIssuer
	logger       *slog.Logger
	upgrader     websocket.Upgrader
}

// NewAPI creates the device-control API.
func NewAPI(registry *Registry, opts ...APIOption) (*API, error) {
	if registry == nil {
		return nil, errors.New("device: registry is required")
	}
	resolved := apiOptions{logger: slog.Default()}
	for _, opt := range opts {
		if opt != nil {
			opt(&resolved)
		}
	}
	if resolved.authenticate == nil || resolved.authorizer == nil {
		return nil, errors.New("device: HTTP authenticator and authorizer are required")
	}
	return &API{
		registry:     registry,
		authenticate: resolved.authenticate,
		authorizer:   resolved.authorizer,
		tickets:      resolved.tickets,
		logger:       resolved.logger,
		upgrader: websocket.Upgrader{
			CheckOrigin: sameHostWebSocketOrigin,
		},
	}, nil
}

// Register mounts the control routes on mux.
func (a *API) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/device/status", a.handleStatus)
	mux.HandleFunc("GET /api/device/status", a.handleStatus)
	mux.HandleFunc("POST /api/device/devices", a.handleDevices)
	mux.HandleFunc("GET /api/device/devices", a.handleDevices)
	mux.HandleFunc("POST /api/device/tickets", a.handleTicket)
	mux.HandleFunc("POST /api/device/exec", a.handleExec)
	mux.HandleFunc("POST /api/device/pty", a.handlePTYCreate)
	mux.HandleFunc("POST /api/device/pty/{sessionID}/input", a.handlePTYInput)
	mux.HandleFunc("POST /api/device/pty/{sessionID}/resize", a.handlePTYResize)
	mux.HandleFunc("GET /api/device/pty/{sessionID}/stream", a.handlePTYStream)
	mux.HandleFunc("GET /api/device/pty/{sessionID}", a.handlePTYRead)
	mux.HandleFunc("DELETE /api/device/pty/{sessionID}", a.handlePTYClose)
	mux.HandleFunc("POST /api/device/git/read", a.handleGitRead)
	mux.HandleFunc("POST /api/device/git/write", a.handleGitWrite)
	mux.HandleFunc("POST /api/device/files", a.handleFiles)
}

type deviceRequest struct {
	Channel      string          `json:"channel,omitempty"`
	ConnectionID string          `json:"connectionId,omitempty"`
	DeviceID     string          `json:"deviceId"`
	Method       string          `json:"method,omitempty"`
	Params       json.RawMessage `json:"params,omitempty"`
	TimeoutMs    int64           `json:"timeoutMs,omitempty"`
}

func (a *API) actor(w http.ResponseWriter, req *http.Request) (RequestActor, bool) {
	actor, err := a.authenticate(req.Context(), req)
	if err != nil || strings.TrimSpace(actor.UserID) == "" {
		writeAPIError(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return RequestActor{}, false
	}
	return actor, true
}

func (a *API) handleStatus(w http.ResponseWriter, req *http.Request) {
	actor, ok := a.actor(w, req)
	if !ok {
		return
	}
	devices := a.registry.List(actor.UserID, actor.WorkspaceID)
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"deviceCount": len(devices),
		"online":      len(devices) > 0,
	})
}

func (a *API) handleDevices(w http.ResponseWriter, req *http.Request) {
	actor, ok := a.actor(w, req)
	if !ok {
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"devices": a.registry.List(actor.UserID, actor.WorkspaceID),
	})
}

func (a *API) handleTicket(w http.ResponseWriter, req *http.Request) {
	actor, ok := a.actor(w, req)
	if !ok {
		return
	}
	if a.tickets == nil {
		writeAPIError(w, http.StatusServiceUnavailable, "TICKET_UNAVAILABLE", "ticket issuance is unavailable")
		return
	}
	var body struct {
		DeviceID string `json:"deviceId"`
	}
	if err := decodeAPIBody(w, req, &body); err != nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	target := Identity{
		UserID:      actor.UserID,
		WorkspaceID: actor.WorkspaceID,
		DeviceID:    strings.TrimSpace(body.DeviceID),
	}
	if err := a.authorizer.Authorize(req.Context(), actor, target, "ticket"); err != nil {
		writeAPIError(w, http.StatusForbidden, "FORBIDDEN", "device operation is forbidden")
		return
	}
	var workspace *string
	if actor.WorkspaceID != "" {
		workspace = &actor.WorkspaceID
	}
	ticket, issued, err := a.tickets.Issue(req.Context(), DeviceTicketGrant{
		DeviceID:    target.DeviceID,
		UserID:      actor.UserID,
		WorkspaceID: workspace,
	})
	if err != nil {
		writeAPIError(w, http.StatusServiceUnavailable, "TICKET_UNAVAILABLE", "ticket issuance is unavailable")
		return
	}
	if !issued {
		writeAPIError(w, http.StatusConflict, "TICKET_REJECTED", "ticket could not be issued")
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"expiresIn": managedTicketTTLSeconds,
		"ticket":    ticket,
	})
}

const managedTicketTTLSeconds = 60

func (a *API) handleExec(w http.ResponseWriter, req *http.Request) {
	actor, ok := a.actor(w, req)
	if !ok {
		return
	}
	var body struct {
		deviceRequest
		Command string `json:"command"`
		Cwd     string `json:"cwd,omitempty"`
	}
	if err := decodeAPIBody(w, req, &body); err != nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	if strings.TrimSpace(body.Command) == "" {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "command is required")
		return
	}
	params, _ := json.Marshal(map[string]any{
		"command": body.Command,
		"cwd":     body.Cwd,
	})
	a.dispatchAndWrite(w, req, actor, body.deviceRequest, "runCommand", params)
}

func (a *API) handlePTYCreate(w http.ResponseWriter, req *http.Request) {
	actor, ok := a.actor(w, req)
	if !ok {
		return
	}
	var body struct {
		deviceRequest
		Cols uint16 `json:"cols"`
		Cwd  string `json:"cwd,omitempty"`
		Rows uint16 `json:"rows"`
	}
	if err := decodeAPIBody(w, req, &body); err != nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	if body.Cols == 0 || body.Rows == 0 {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", "cols and rows are required")
		return
	}
	params, _ := json.Marshal(map[string]any{
		"cols": body.Cols,
		"cwd":  body.Cwd,
		"rows": body.Rows,
	})
	a.dispatchAndWrite(w, req, actor, body.deviceRequest, "createTerminalSession", params)
}

func (a *API) handlePTYInput(w http.ResponseWriter, req *http.Request) {
	actor, ok := a.actor(w, req)
	if !ok {
		return
	}
	var body struct {
		deviceRequest
		Data string `json:"data"`
	}
	if err := decodeAPIBody(w, req, &body); err != nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	params, _ := json.Marshal(map[string]any{
		"data": body.Data,
		"id":   req.PathValue("sessionID"),
	})
	a.dispatchAndWrite(w, req, actor, body.deviceRequest, "writeTerminal", params)
}

func (a *API) handlePTYResize(w http.ResponseWriter, req *http.Request) {
	actor, ok := a.actor(w, req)
	if !ok {
		return
	}
	var body struct {
		deviceRequest
		Cols uint16 `json:"cols"`
		Rows uint16 `json:"rows"`
	}
	if err := decodeAPIBody(w, req, &body); err != nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	params, _ := json.Marshal(map[string]any{
		"cols": body.Cols,
		"id":   req.PathValue("sessionID"),
		"rows": body.Rows,
	})
	a.dispatchAndWrite(w, req, actor, body.deviceRequest, "resizeTerminal", params)
}

func (a *API) handlePTYRead(w http.ResponseWriter, req *http.Request) {
	actor, ok := a.actor(w, req)
	if !ok {
		return
	}
	cursor, _ := strconv.ParseInt(req.URL.Query().Get("cursor"), 10, 64)
	spec := deviceRequest{
		DeviceID:     req.URL.Query().Get("deviceId"),
		ConnectionID: req.URL.Query().Get("connectionId"),
		Channel:      req.URL.Query().Get("channel"),
	}
	params, _ := json.Marshal(map[string]any{
		"cursor": cursor,
		"id":     req.PathValue("sessionID"),
	})
	a.dispatchAndWrite(w, req, actor, spec, "readTerminal", params)
}

func (a *API) handlePTYClose(w http.ResponseWriter, req *http.Request) {
	actor, ok := a.actor(w, req)
	if !ok {
		return
	}
	spec := deviceRequest{
		DeviceID:     req.URL.Query().Get("deviceId"),
		ConnectionID: req.URL.Query().Get("connectionId"),
		Channel:      req.URL.Query().Get("channel"),
	}
	params, _ := json.Marshal(map[string]any{"id": req.PathValue("sessionID")})
	a.dispatchAndWrite(w, req, actor, spec, "closeTerminal", params)
}

var gitReadMethods = setOf(
	"gitBranch",
	"gitInfo",
	"gitLinkedPullRequest",
	"gitPullRequestActivity",
	"gitPullRequestDetail",
	"gitPullRequestMergeContext",
	"gitWorkingTreeStatus",
	"gitAheadBehind",
	"listGitWorktrees",
	"listGitBranches",
	"getGitWorkingTreePatches",
	"getGitBranchDiff",
	"getGitWorkingTreeFiles",
	"listGitRemoteBranches",
)

var gitWriteMethods = setOf(
	"checkoutGitBranch",
	"renameGitBranch",
	"deleteGitBranch",
	"removeGitWorktree",
	"addGitWorktree",
	"cleanupOwnedWorktree",
	"restoreOwnedWorktree",
	"pullGitBranch",
	"pushGitBranch",
	"runGitPullRequestAction",
	"revertGitFile",
)

var fileMethods = setOf(
	"getProjectFileIndex",
	"listProjectDirectory",
	"browseDirectory",
	"searchProjectFiles",
	"readProjectFilePreview",
	"readProjectFile",
	"writeProjectFile",
	"moveProjectFiles",
	"renameProjectFile",
	"createProjectFile",
	"createProjectFolder",
	"copyProjectFiles",
	"trashLocalFiles",
)

func setOf(values ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		set[value] = struct{}{}
	}
	return set
}

func (a *API) handleGitRead(w http.ResponseWriter, req *http.Request) {
	a.handleMethodRoute(w, req, gitReadMethods)
}

func (a *API) handleGitWrite(w http.ResponseWriter, req *http.Request) {
	a.handleMethodRoute(w, req, gitWriteMethods)
}

func (a *API) handleFiles(w http.ResponseWriter, req *http.Request) {
	a.handleMethodRoute(w, req, fileMethods)
}

func (a *API) handleMethodRoute(
	w http.ResponseWriter,
	req *http.Request,
	allowed map[string]struct{},
) {
	actor, ok := a.actor(w, req)
	if !ok {
		return
	}
	var body deviceRequest
	if err := decodeAPIBody(w, req, &body); err != nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	if _, exists := allowed[body.Method]; !exists {
		writeAPIError(w, http.StatusBadRequest, "UNSUPPORTED_METHOD", "method is not allowed on this route")
		return
	}
	if len(body.Params) == 0 {
		body.Params = json.RawMessage(`{}`)
	}
	a.dispatchAndWrite(w, req, actor, body, body.Method, body.Params)
}

func (a *API) dispatchAndWrite(
	w http.ResponseWriter,
	req *http.Request,
	actor RequestActor,
	spec deviceRequest,
	method string,
	params json.RawMessage,
) {
	result, status, err := a.dispatch(req.Context(), actor, spec, method, params)
	if err != nil {
		code := "DEVICE_UNAVAILABLE"
		switch {
		case errors.Is(err, ErrForbidden):
			status, code = http.StatusForbidden, "FORBIDDEN"
		case errors.Is(err, ErrRequestTimeout):
			status, code = http.StatusGatewayTimeout, "TIMEOUT"
		case errors.Is(err, ErrInvalidRequest), errors.Is(err, ErrUnsupportedMethod):
			status, code = http.StatusBadRequest, "INVALID_REQUEST"
		}
		writeAPIError(w, status, code, err.Error())
		return
	}
	writeAPIJSON(w, http.StatusOK, result)
}

func (a *API) dispatch(
	ctx context.Context,
	actor RequestActor,
	spec deviceRequest,
	method string,
	params json.RawMessage,
) (RPCResult, int, error) {
	target := Target{
		UserID:       actor.UserID,
		WorkspaceID:  actor.WorkspaceID,
		DeviceID:     strings.TrimSpace(spec.DeviceID),
		ConnectionID: strings.TrimSpace(spec.ConnectionID),
		Channel:      strings.TrimSpace(spec.Channel),
	}
	conn, err := a.registry.Find(target)
	if err != nil {
		return RPCResult{}, http.StatusServiceUnavailable, err
	}
	if err := a.authorizer.Authorize(ctx, actor, conn.Identity(), method); err != nil {
		return RPCResult{}, http.StatusForbidden, err
	}
	timeout := time.Duration(spec.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = defaultAPITimeout
	}
	if timeout > maxAPITimeout {
		timeout = maxAPITimeout
	}
	result, err := conn.Call(ctx, method, params, timeout)
	if err != nil {
		return RPCResult{}, http.StatusServiceUnavailable, err
	}
	return result, http.StatusOK, nil
}

func (a *API) handlePTYStream(w http.ResponseWriter, req *http.Request) {
	actor, ok := a.actor(w, req)
	if !ok {
		return
	}
	spec := deviceRequest{
		DeviceID:     req.URL.Query().Get("deviceId"),
		ConnectionID: req.URL.Query().Get("connectionId"),
		Channel:      req.URL.Query().Get("channel"),
	}
	target := Target{
		UserID:       actor.UserID,
		WorkspaceID:  actor.WorkspaceID,
		DeviceID:     strings.TrimSpace(spec.DeviceID),
		ConnectionID: strings.TrimSpace(spec.ConnectionID),
		Channel:      strings.TrimSpace(spec.Channel),
	}
	conn, err := a.registry.Find(target)
	if err != nil {
		writeAPIError(w, http.StatusServiceUnavailable, "DEVICE_OFFLINE", err.Error())
		return
	}
	if err := a.authorizer.Authorize(req.Context(), actor, conn.Identity(), "readTerminal"); err != nil {
		writeAPIError(w, http.StatusForbidden, "FORBIDDEN", "device operation is forbidden")
		return
	}
	ws, err := a.upgrader.Upgrade(w, req, nil)
	if err != nil {
		return
	}
	defer func() { _ = ws.Close() }()

	sessionID := req.PathValue("sessionID")
	ctx := req.Context()
	var cursor int64
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			_, payload, readErr := ws.ReadMessage()
			if readErr != nil {
				return
			}
			data := string(payload)
			var input struct {
				Data string `json:"data"`
			}
			if json.Unmarshal(payload, &input) == nil && input.Data != "" {
				data = input.Data
			}
			params, _ := json.Marshal(map[string]any{"data": data, "id": sessionID})
			if _, callErr := conn.Call(ctx, "writeTerminal", params, 15*time.Second); callErr != nil {
				return
			}
		}
	}()

	ticker := time.NewTicker(ptyStreamPoll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-readDone:
			return
		case <-ticker.C:
			params, _ := json.Marshal(map[string]any{"cursor": cursor, "id": sessionID})
			result, callErr := conn.Call(ctx, "readTerminal", params, 15*time.Second)
			if callErr != nil {
				_ = ws.WriteJSON(map[string]any{"error": callErr.Error(), "type": "error"})
				return
			}
			if result.Success && len(result.Data) > 0 {
				var cursorOnly struct {
					Cursor int64 `json:"cursor"`
				}
				if json.Unmarshal(result.Data, &cursorOnly) == nil && cursorOnly.Cursor > cursor {
					cursor = cursorOnly.Cursor
				}
			}
			_ = ws.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			if writeErr := ws.WriteJSON(map[string]any{
				"result": result,
				"type":   "terminal",
			}); writeErr != nil {
				return
			}
		}
	}
}

func decodeAPIBody(w http.ResponseWriter, req *http.Request, dst any) error {
	if req.Body == nil {
		return errors.New("request body is required")
	}
	if req.ContentLength > maxAPIRequestBody {
		return fmt.Errorf("request body exceeds %d bytes", maxAPIRequestBody)
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, maxAPIRequestBody))
	if err := decoder.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("request body is required")
		}
		return errors.New("invalid JSON body")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("request body must contain one JSON object")
	}
	return nil
}

func writeAPIError(w http.ResponseWriter, status int, code, message string) {
	writeAPIJSON(w, status, map[string]any{
		"code":    code,
		"error":   message,
		"success": false,
	})
}

func writeAPIJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
