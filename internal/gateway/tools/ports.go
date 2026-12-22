package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	itools "github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/gateway/device"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

const defaultRunnerTimeout = 30 * time.Second
const maxRunnerResponseBytes = 8 << 20

// RunnerEndpoint configures the HTTP base URL and static headers for one
// external runner (Tier 2/3).
type RunnerEndpoint struct {
	BaseURL string
	Headers map[string]string
}

// HTTPRunnerConfig configures the real HTTP runner port.
type HTTPRunnerConfig struct {
	Endpoints map[string]RunnerEndpoint
	Default   *RunnerEndpoint
	Client    *http.Client
	Tickets   TicketStore
	Now       func() time.Time
	Timeout   time.Duration
}

// HTTPRunner implements itools.RunnerPort by calling configured external
// runner HTTP endpoints. Missing endpoints fail closed with ErrUnavailable.
type HTTPRunner struct {
	endpoints map[string]RunnerEndpoint
	defaultEP *RunnerEndpoint
	client    *http.Client
	tickets   TicketStore
	now       func() time.Time
	timeout   time.Duration
}

// NewHTTPRunner validates config and builds the runner port.
func NewHTTPRunner(cfg HTTPRunnerConfig) (*HTTPRunner, error) {
	if cfg.Tickets == nil {
		return nil, fmt.Errorf("gateway/tools: ticket store is required for HTTP runner")
	}
	client := cfg.Client
	if client == nil {
		client = &http.Client{Timeout: defaultRunnerTimeout}
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultRunnerTimeout
	}
	endpoints := make(map[string]RunnerEndpoint, len(cfg.Endpoints))
	for key, endpoint := range cfg.Endpoints {
		if strings.TrimSpace(endpoint.BaseURL) != "" {
			endpoints[key] = endpoint
		}
	}
	return &HTTPRunner{
		endpoints: endpoints,
		defaultEP: cfg.Default,
		client:    client,
		tickets:   cfg.Tickets,
		now:       now,
		timeout:   timeout,
	}, nil
}

func (r *HTTPRunner) endpoint(toolIdentifier string) (RunnerEndpoint, error) {
	if r == nil {
		return RunnerEndpoint{}, fmt.Errorf("%w: runner is not configured", itools.ErrUnavailable)
	}
	if endpoint, ok := r.endpoints[toolIdentifier]; ok && strings.TrimSpace(endpoint.BaseURL) != "" {
		return endpoint, nil
	}
	if r.defaultEP != nil && strings.TrimSpace(r.defaultEP.BaseURL) != "" {
		return *r.defaultEP, nil
	}
	return RunnerEndpoint{}, fmt.Errorf("%w: no runner endpoint configured for %s", itools.ErrUnavailable, toolIdentifier)
}

type runnerHTTPRequest struct {
	ToolIdentifier string         `json:"toolIdentifier"`
	Action         string         `json:"action"`
	Arguments      map[string]any `json:"arguments,omitempty"`
	TimeoutMs      int            `json:"timeoutMs,omitempty"`
	Scope          itools.Scope   `json:"scope"`
}

type runnerTicketRequest struct {
	TicketID       string       `json:"ticketId"`
	Scope          itools.Scope `json:"scope"`
	ToolIdentifier string       `json:"toolIdentifier,omitempty"`
	Action         string       `json:"action,omitempty"`
}

func (r *HTTPRunner) post(
	ctx context.Context,
	endpoint RunnerEndpoint,
	path string,
	payload any,
) (itools.RunnerResult, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return itools.RunnerResult{}, fmt.Errorf("%w: encode runner request", itools.ErrInvalidInput)
	}
	target := strings.TrimRight(strings.TrimSpace(endpoint.BaseURL), "/") + path
	reqCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return itools.RunnerResult{}, fmt.Errorf("%w: invalid runner request", itools.ErrInvalidInput)
	}
	req.Header.Set("Content-Type", "application/json")
	for key, value := range endpoint.Headers {
		if strings.TrimSpace(key) != "" {
			req.Header.Set(key, value)
		}
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return itools.RunnerResult{}, fmt.Errorf("%w: runner request failed", itools.ErrUnavailable)
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxRunnerResponseBytes+1))
	if readErr != nil {
		return itools.RunnerResult{}, fmt.Errorf("%w: runner response read failed", itools.ErrUnavailable)
	}
	if len(raw) > maxRunnerResponseBytes {
		return itools.RunnerResult{}, fmt.Errorf("%w: runner response too large", itools.ErrUnavailable)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return itools.RunnerResult{}, classifyRunnerStatus(resp.StatusCode)
	}
	var result itools.RunnerResult
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &result); err != nil {
			return itools.RunnerResult{}, fmt.Errorf("%w: invalid runner response", itools.ErrUnavailable)
		}
	}
	return result, nil
}

func classifyRunnerStatus(status int) error {
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return fmt.Errorf("%w: runner rejected the request", itools.ErrInvalidInput)
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%w: runner authorization failed", itools.ErrPermissionDenied)
	case http.StatusNotFound:
		return fmt.Errorf("%w: runner resource not found", itools.ErrNotFound)
	case http.StatusConflict:
		return fmt.Errorf("%w: runner conflict", itools.ErrConflict)
	case http.StatusPreconditionFailed, http.StatusTooManyRequests:
		return fmt.Errorf("%w: runner precondition not met", itools.ErrFailedPrecondition)
	default:
		return fmt.Errorf("%w: runner returned HTTP %d", itools.ErrUnavailable, status)
	}
}

// Run implements itools.RunnerPort.
func (r *HTTPRunner) Run(
	ctx context.Context,
	scope itools.Scope,
	request itools.RunnerRequest,
) (itools.RunnerResult, error) {
	endpoint, err := r.endpoint(request.ToolIdentifier)
	if err != nil {
		return itools.RunnerResult{}, err
	}
	payload, _ := json.Marshal(request)
	result, err := r.post(ctx, endpoint, "/run", runnerHTTPRequest{
		ToolIdentifier: request.ToolIdentifier,
		Action:         request.Action,
		Arguments:      request.Arguments,
		TimeoutMs:      request.TimeoutMs,
		Scope:          scope,
	})
	if err != nil {
		return itools.RunnerResult{}, err
	}
	status := strings.ToLower(strings.TrimSpace(result.Status))
	if status == itools.RunStatusParked || status == itools.RunStatusWaiting {
		result, err = r.parkResult(ctx, scope, request, payload, result)
		if err != nil {
			return itools.RunnerResult{}, err
		}
	}
	return result, nil
}

func (r *HTTPRunner) parkResult(
	ctx context.Context,
	scope itools.Scope,
	request itools.RunnerRequest,
	payload []byte,
	result itools.RunnerResult,
) (itools.RunnerResult, error) {
	status := strings.ToLower(strings.TrimSpace(result.Status))
	parked := itools.ParkedState{}
	if result.Parked != nil {
		parked = *result.Parked
	}
	if strings.TrimSpace(parked.Status) == "" {
		parked.Status = status
	}
	if strings.TrimSpace(parked.Kind) == "" {
		parked.Kind = "external_runner"
	}
	parked.ToolIdentifier = firstNonEmptyString(parked.ToolIdentifier, request.ToolIdentifier)
	parked.Action = firstNonEmptyString(parked.Action, request.Action)
	if strings.TrimSpace(parked.TicketID) == "" {
		created, err := r.tickets.Create(ctx, Ticket{
			Kind:           TicketKindRunner,
			Scope:          scope,
			ToolIdentifier: request.ToolIdentifier,
			Action:         request.Action,
			Status:         status,
			Payload:        payload,
			Parked:         &parked,
		})
		if err != nil {
			return itools.RunnerResult{}, fmt.Errorf("%w: create parked ticket", itools.ErrUnavailable)
		}
		parked.TicketID = created.ID
		result.Parked = &parked
		return result, nil
	}
	existing, err := r.tickets.Get(ctx, parked.TicketID)
	if err != nil {
		if !errors.Is(err, ErrTicketNotFound) {
			return itools.RunnerResult{}, fmt.Errorf("%w: load parked ticket", itools.ErrUnavailable)
		}
		created, createErr := r.tickets.Create(ctx, Ticket{
			ID:             parked.TicketID,
			Kind:           TicketKindRunner,
			Scope:          scope,
			ToolIdentifier: request.ToolIdentifier,
			Action:         request.Action,
			Status:         status,
			Payload:        payload,
			Parked:         &parked,
		})
		if createErr != nil {
			return itools.RunnerResult{}, fmt.Errorf("%w: create parked ticket", itools.ErrUnavailable)
		}
		parked.TicketID = created.ID
		result.Parked = &parked
		return result, nil
	}
	if !ticketVisible(existing, scope) {
		return itools.RunnerResult{}, fmt.Errorf("%w: ticket belongs to another scope", itools.ErrPermissionDenied)
	}
	existing.Status = status
	existing.Payload = append(json.RawMessage(nil), payload...)
	existing.Parked = &parked
	if _, err := r.tickets.Update(ctx, *existing); err != nil {
		return itools.RunnerResult{}, fmt.Errorf("%w: update parked ticket", itools.ErrUnavailable)
	}
	result.Parked = &parked
	return result, nil
}

// Resume implements itools.RunnerPort.
func (r *HTTPRunner) Resume(
	ctx context.Context,
	scope itools.Scope,
	ticketID string,
) (itools.RunnerResult, error) {
	ticket, err := loadVisibleTicket(ctx, r.tickets, scope, ticketID)
	if err != nil {
		if errors.Is(err, ErrTicketNotFound) {
			return itools.RunnerResult{}, fmt.Errorf("%w: ticket not found", itools.ErrNotFound)
		}
		return itools.RunnerResult{}, err
	}
	if ticketExpired(ticket, r.now()) {
		ticket.Status = TicketStatusExpired
		_, _ = r.tickets.Update(ctx, *ticket)
		return itools.RunnerResult{Status: itools.RunStatusTimedOut, Content: "operation timed out"}, nil
	}
	if ticket.Status == TicketStatusCanceled {
		return itools.RunnerResult{Status: itools.RunStatusCanceled, Content: "operation canceled"}, nil
	}
	var request itools.RunnerRequest
	if len(ticket.Payload) > 0 {
		_ = json.Unmarshal(ticket.Payload, &request)
	}
	if request.ToolIdentifier == "" {
		request.ToolIdentifier = ticket.ToolIdentifier
	}
	if request.Action == "" {
		request.Action = ticket.Action
	}
	endpoint, err := r.endpoint(request.ToolIdentifier)
	if err != nil {
		return itools.RunnerResult{}, err
	}
	result, err := r.post(ctx, endpoint, "/resume", runnerTicketRequest{
		TicketID:       ticket.ID,
		Scope:          scope,
		ToolIdentifier: request.ToolIdentifier,
		Action:         request.Action,
	})
	if err != nil {
		return itools.RunnerResult{}, err
	}
	status := strings.ToLower(strings.TrimSpace(result.Status))
	switch status {
	case itools.RunStatusParked, itools.RunStatusWaiting:
		ticket.Status = status
		if result.Parked != nil {
			ticket.Parked = result.Parked
		}
	case itools.RunStatusTimedOut:
		ticket.Status = TicketStatusExpired
	case itools.RunStatusCanceled:
		ticket.Status = TicketStatusCanceled
	default:
		ticket.Status = TicketStatusCompleted
	}
	if _, updateErr := r.tickets.Update(ctx, *ticket); updateErr != nil {
		return itools.RunnerResult{}, fmt.Errorf("%w: update ticket", itools.ErrUnavailable)
	}
	return result, nil
}

// Cancel implements itools.RunnerPort.
func (r *HTTPRunner) Cancel(
	ctx context.Context,
	scope itools.Scope,
	ticketID string,
) (itools.RunnerResult, error) {
	ticket, err := loadVisibleTicket(ctx, r.tickets, scope, ticketID)
	if err != nil {
		if errors.Is(err, ErrTicketNotFound) {
			return itools.RunnerResult{}, fmt.Errorf("%w: ticket not found", itools.ErrNotFound)
		}
		return itools.RunnerResult{}, err
	}
	if ticket.Status == TicketStatusCanceled {
		return itools.RunnerResult{Status: itools.RunStatusCanceled, Content: "operation canceled"}, nil
	}
	endpoint, err := r.endpoint(ticket.ToolIdentifier)
	if err != nil {
		return itools.RunnerResult{}, err
	}
	result, err := r.post(ctx, endpoint, "/cancel", runnerTicketRequest{
		TicketID:       ticket.ID,
		Scope:          scope,
		ToolIdentifier: ticket.ToolIdentifier,
		Action:         ticket.Action,
	})
	ticket.Status = TicketStatusCanceled
	if _, updateErr := r.tickets.Update(ctx, *ticket); updateErr != nil {
		return itools.RunnerResult{}, fmt.Errorf("%w: update ticket", itools.ErrUnavailable)
	}
	if err != nil {
		return itools.RunnerResult{}, err
	}
	if strings.TrimSpace(result.Status) == "" {
		result.Status = itools.RunStatusCanceled
	}
	if result.Status == itools.RunStatusCanceled && strings.TrimSpace(result.Content) == "" {
		result.Content = "operation canceled"
	}
	return result, nil
}

// ---------------- Device relay ----------------

// DeviceCaller invokes one device tunnel RPC. RegistryDeviceCaller is the
// real implementation backed by the L4B-1 device Registry.
type DeviceCaller interface {
	Call(
		ctx context.Context,
		target device.Target,
		method string,
		params json.RawMessage,
		timeout time.Duration,
	) (device.RPCResult, error)
}

// RegistryDeviceCaller resolves an online tunnel in the device Registry and
// forwards the RPC through Connection.Call.
type RegistryDeviceCaller struct {
	Registry *device.Registry
	Timeout  time.Duration
}

// Call implements DeviceCaller.
func (c *RegistryDeviceCaller) Call(
	ctx context.Context,
	target device.Target,
	method string,
	params json.RawMessage,
	timeout time.Duration,
) (device.RPCResult, error) {
	if c == nil || c.Registry == nil {
		return device.RPCResult{}, device.ErrOffline
	}
	conn, err := c.Registry.Find(target)
	if err != nil {
		return device.RPCResult{}, err
	}
	if timeout <= 0 {
		timeout = c.Timeout
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return conn.Call(ctx, method, params, timeout)
}

// DeviceRelayConfig configures the device-tunnel relay port.
type DeviceRelayConfig struct {
	Registry *device.Registry
	Caller   DeviceCaller
	Tickets  TicketStore
	Now      func() time.Time
	Timeout  time.Duration
}

// DeviceRelay implements itools.DeviceRelayPort over the L4B-1 device tunnel
// registry and Connection.Call. Offline devices produce parked tickets.
type DeviceRelay struct {
	registry *device.Registry
	caller   DeviceCaller
	tickets  TicketStore
	now      func() time.Time
	timeout  time.Duration
}

// NewDeviceRelay creates the device relay port.
func NewDeviceRelay(cfg DeviceRelayConfig) (*DeviceRelay, error) {
	caller := cfg.Caller
	if caller == nil && cfg.Registry != nil {
		caller = &RegistryDeviceCaller{Registry: cfg.Registry}
	}
	if caller == nil {
		return nil, fmt.Errorf("gateway/tools: device caller is required")
	}
	if cfg.Tickets == nil {
		return nil, fmt.Errorf("gateway/tools: ticket store is required")
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &DeviceRelay{
		registry: cfg.Registry,
		caller:   caller,
		tickets:  cfg.Tickets,
		now:      now,
		timeout:  timeout,
	}, nil
}

// Call implements itools.DeviceRelayPort.
func (d *DeviceRelay) Call(
	ctx context.Context,
	scope itools.Scope,
	request itools.DeviceRelayRequest,
) (itools.RunnerResult, error) {
	return d.dispatch(ctx, scope, request, nil)
}

func (d *DeviceRelay) dispatch(
	ctx context.Context,
	scope itools.Scope,
	request itools.DeviceRelayRequest,
	existing *Ticket,
) (itools.RunnerResult, error) {
	if request.ToolIdentifier == itools.RemoteDeviceIdentifier {
		switch request.Action {
		case "listOnlineDevices":
			if d.registry == nil {
				return itools.RunnerResult{}, fmt.Errorf("%w: device registry is not configured", itools.ErrUnavailable)
			}
			devices := d.registry.List(scope.UserID, scope.WorkspaceID)
			return itools.RunnerResult{
				Status:  itools.RunStatusCompleted,
				Content: fmt.Sprintf("%d online device(s)", len(devices)),
				Output:  devices,
			}, nil
		case "activateDevice":
			deviceID := firstNonEmptyString(request.DeviceID, stringArg(request.Arguments, "deviceId"), scope.DeviceID)
			if deviceID == "" {
				return itools.RunnerResult{}, fmt.Errorf("%w: deviceId is required", itools.ErrInvalidInput)
			}
			target := device.Target{UserID: scope.UserID, WorkspaceID: scope.WorkspaceID, DeviceID: deviceID}
			return d.invoke(ctx, scope, target, request, "device.activate", map[string]any{
				"deviceId": deviceID,
			}, existing)
		}
	}
	deviceID := firstNonEmptyString(request.DeviceID, scope.DeviceID)
	if deviceID == "" {
		return itools.RunnerResult{}, fmt.Errorf("%w: device id is required", itools.ErrInvalidInput)
	}
	target := device.Target{
		UserID:      scope.UserID,
		WorkspaceID: scope.WorkspaceID,
		DeviceID:    deviceID,
	}
	method := deviceRelayMethod(request.ToolIdentifier, request.Action)
	params := make(map[string]any, len(request.Arguments)+2)
	for key, value := range request.Arguments {
		params[key] = value
	}
	sessionID := request.SessionID
	if sessionID == "" && request.ToolIdentifier == itools.BrowserIdentifier && scope.TopicID != "" {
		sessionID = "topic:" + scope.TopicID
	}
	if sessionID != "" {
		params["sessionId"] = sessionID
	}
	return d.invoke(ctx, scope, target, request, method, params, existing)
}

func (d *DeviceRelay) invoke(
	ctx context.Context,
	scope itools.Scope,
	target device.Target,
	request itools.DeviceRelayRequest,
	method string,
	params map[string]any,
	existing *Ticket,
) (itools.RunnerResult, error) {
	rawParams, err := json.Marshal(params)
	if err != nil {
		return itools.RunnerResult{}, fmt.Errorf("%w: encode device params", itools.ErrInvalidInput)
	}
	timeout := d.timeout
	if request.TimeoutMs > 0 {
		candidate := time.Duration(request.TimeoutMs) * time.Millisecond
		if candidate < timeout {
			timeout = candidate
		}
	}
	result, err := d.caller.Call(ctx, target, method, rawParams, timeout)
	if err != nil {
		switch {
		case errors.Is(err, device.ErrOffline), errors.Is(err, device.ErrClosed):
			return d.parkDevice(ctx, scope, request, existing, target.DeviceID, "device is offline")
		case errors.Is(err, device.ErrRequestTimeout):
			return itools.RunnerResult{Status: itools.RunStatusTimedOut, Content: "device operation timed out"}, nil
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			return itools.RunnerResult{}, err
		case errors.Is(err, device.ErrForbidden), errors.Is(err, device.ErrUnauthorized):
			return itools.RunnerResult{}, fmt.Errorf("%w: device operation forbidden", itools.ErrPermissionDenied)
		default:
			return itools.RunnerResult{}, fmt.Errorf("%w: device call failed", itools.ErrUnavailable)
		}
	}
	if !result.Success {
		return itools.RunnerResult{}, fmt.Errorf("%w: device operation failed", itools.ErrUnavailable)
	}
	var output any
	if len(result.Data) > 0 {
		var decoded any
		if unmarshalErr := json.Unmarshal(result.Data, &decoded); unmarshalErr == nil {
			output = decoded
		} else {
			output = string(result.Data)
		}
	}
	if existing != nil {
		existing.Status = TicketStatusCompleted
		if _, updateErr := d.tickets.Update(ctx, *existing); updateErr != nil {
			return itools.RunnerResult{}, fmt.Errorf("%w: update ticket", itools.ErrUnavailable)
		}
	}
	content := "device operation completed"
	if text, ok := output.(string); ok && text != "" {
		content = text
	}
	return itools.RunnerResult{
		Status:  itools.RunStatusCompleted,
		Content: content,
		Output:  output,
	}, nil
}

func (d *DeviceRelay) parkDevice(
	ctx context.Context,
	scope itools.Scope,
	request itools.DeviceRelayRequest,
	existing *Ticket,
	deviceID string,
	reason string,
) (itools.RunnerResult, error) {
	payload, _ := json.Marshal(request)
	parked := itools.ParkedState{
		Status:         itools.RunStatusParked,
		Kind:           "device_call",
		ToolIdentifier: request.ToolIdentifier,
		Action:         request.Action,
		Reason:         reason,
		ResumeAction:   "resumeTicket",
		Metadata:       map[string]any{"deviceId": deviceID},
	}
	if existing != nil {
		parked.TicketID = existing.ID
		existing.Status = TicketStatusParked
		existing.Payload = payload
		existing.Parked = &parked
		if _, err := d.tickets.Update(ctx, *existing); err != nil {
			return itools.RunnerResult{}, fmt.Errorf("%w: update parked ticket", itools.ErrUnavailable)
		}
		return itools.RunnerResult{Status: itools.RunStatusParked, Parked: &parked}, nil
	}
	created, err := d.tickets.Create(ctx, Ticket{
		Kind:           TicketKindDevice,
		Scope:          scope,
		ToolIdentifier: request.ToolIdentifier,
		Action:         request.Action,
		Status:         TicketStatusParked,
		Reason:         reason,
		Payload:        payload,
		Parked:         &parked,
	})
	if err != nil {
		return itools.RunnerResult{}, fmt.Errorf("%w: create parked ticket", itools.ErrUnavailable)
	}
	parked.TicketID = created.ID
	return itools.RunnerResult{Status: itools.RunStatusParked, Parked: &parked}, nil
}

// Resume implements itools.DeviceRelayPort.
func (d *DeviceRelay) Resume(
	ctx context.Context,
	scope itools.Scope,
	ticketID string,
) (itools.RunnerResult, error) {
	ticket, err := loadVisibleTicket(ctx, d.tickets, scope, ticketID)
	if err != nil {
		if errors.Is(err, ErrTicketNotFound) {
			return itools.RunnerResult{}, fmt.Errorf("%w: ticket not found", itools.ErrNotFound)
		}
		return itools.RunnerResult{}, err
	}
	if ticketExpired(ticket, d.now()) {
		ticket.Status = TicketStatusExpired
		_, _ = d.tickets.Update(ctx, *ticket)
		return itools.RunnerResult{Status: itools.RunStatusTimedOut, Content: "operation timed out"}, nil
	}
	if ticket.Status == TicketStatusCanceled {
		return itools.RunnerResult{Status: itools.RunStatusCanceled, Content: "operation canceled"}, nil
	}
	var request itools.DeviceRelayRequest
	if err := json.Unmarshal(ticket.Payload, &request); err != nil {
		return itools.RunnerResult{}, fmt.Errorf("%w: invalid ticket payload", itools.ErrFailedPrecondition)
	}
	return d.dispatch(ctx, scope, request, ticket)
}

// Cancel implements itools.DeviceRelayPort.
func (d *DeviceRelay) Cancel(
	ctx context.Context,
	scope itools.Scope,
	ticketID string,
) (itools.RunnerResult, error) {
	ticket, err := loadVisibleTicket(ctx, d.tickets, scope, ticketID)
	if err != nil {
		if errors.Is(err, ErrTicketNotFound) {
			return itools.RunnerResult{}, fmt.Errorf("%w: ticket not found", itools.ErrNotFound)
		}
		return itools.RunnerResult{}, err
	}
	if ticket.Status != TicketStatusCanceled {
		ticket.Status = TicketStatusCanceled
		if _, updateErr := d.tickets.Update(ctx, *ticket); updateErr != nil {
			return itools.RunnerResult{}, fmt.Errorf("%w: update ticket", itools.ErrUnavailable)
		}
	}
	return itools.RunnerResult{Status: itools.RunStatusCanceled, Content: "operation canceled"}, nil
}

func deviceRelayMethod(toolIdentifier, action string) string {
	if toolIdentifier == itools.LocalSystemIdentifier {
		switch action {
		case "runCommand":
			return "runCommand"
		case "readFile":
			return "readProjectFile"
		case "writeFile", "editFile":
			return "writeProjectFile"
		case "searchFiles":
			return "searchProjectFiles"
		case "moveFiles":
			return "moveProjectFiles"
		}
		return action
	}
	if toolIdentifier == itools.BrowserIdentifier {
		return "browser." + action
	}
	return action
}

// NewHTTPDeps builds the SSRF guard and HTTP port reused by web-browsing.
func NewHTTPDeps(cfg ssrf.Config, maxBodyBytes int64) (itools.HTTPPort, itools.SSRFGuard, error) {
	client, err := ssrf.New(cfg)
	if err != nil {
		return nil, nil, err
	}
	guard := itools.NewPlatformSSRFGuard(client)
	port := itools.NewHTTPClientPortWithLimit(client.HTTPClient(), maxBodyBytes)
	return port, guard, nil
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func stringArg(args map[string]any, key string) string {
	value, _ := args[key].(string)
	return value
}
