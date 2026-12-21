package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

// ServerRequest is a JSON-RPC request initiated by the MCP server.
type ServerRequest struct {
	ID     json.RawMessage
	Method string
	Params json.RawMessage
}

// ServerRequestHandler handles one server-initiated JSON-RPC request.
type ServerRequestHandler func(ctx context.Context, request ServerRequest) (any, error)

type rpcHandlerError struct {
	code int
}

func (e *rpcHandlerError) Error() string {
	return "MCP JSON-RPC handler error"
}

type rpcReply struct {
	result json.RawMessage
	err    error
}

type rpcClient struct {
	transport Transport

	mu            sync.Mutex
	nextID        int64
	pending       map[string]chan rpcReply
	handlers      map[string]ServerRequestHandler
	notifications map[string]func(ctx context.Context, method string, params json.RawMessage)
	closed        bool
	terminalErr   *Error

	connCtx   context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	closedCh  chan struct{}
	closeOnce sync.Once
}

func newRPCClient(transport Transport) *rpcClient {
	connCtx, cancel := context.WithCancel(context.Background())
	client := &rpcClient{
		transport:     transport,
		pending:       make(map[string]chan rpcReply),
		handlers:      make(map[string]ServerRequestHandler),
		notifications: make(map[string]func(ctx context.Context, method string, params json.RawMessage)),
		connCtx:       connCtx,
		cancel:        cancel,
		done:          make(chan struct{}),
		closedCh:      make(chan struct{}),
	}
	go client.readLoop(connCtx)
	return client
}

func (r *rpcClient) setRequestHandler(method string, handler ServerRequestHandler) {
	r.mu.Lock()
	r.handlers[method] = handler
	r.mu.Unlock()
}

func (r *rpcClient) setNotificationHandler(
	handler func(ctx context.Context, method string, params json.RawMessage),
) {
	r.mu.Lock()
	r.notifications["*"] = handler
	r.mu.Unlock()
}

// Request sends a JSON-RPC request and waits for its response.
func (r *rpcClient) Request(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	r.mu.Lock()
	if r.closed {
		err := r.terminalForLocked(method)
		r.mu.Unlock()
		return nil, err
	}
	r.nextID++
	rawID := json.RawMessage(strconv.FormatInt(r.nextID, 10))
	key := core.IDKey(rawID)
	replyCh := make(chan rpcReply, 1)
	r.pending[key] = replyCh
	r.mu.Unlock()

	payload, err := json.Marshal(core.RPCRequest{
		JSONRPC: core.JSONRPCVersion,
		ID:      rawID,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		r.removePending(key)
		return nil, invalidArgumentError(method, "invalid MCP request params")
	}
	if err := r.transport.Send(ctx, payload); err != nil {
		r.removePending(key)
		if ctx.Err() != nil {
			return nil, contextError(method, ctx.Err())
		}
		return nil, normalizeError(method, err)
	}

	select {
	case reply := <-replyCh:
		if reply.err != nil {
			return nil, reply.err
		}
		return reply.result, nil
	case <-ctx.Done():
		r.removePending(key)
		return nil, contextError(method, ctx.Err())
	case <-r.closedCh:
		r.removePending(key)
		return nil, r.closedErrorFor(method)
	}
}

// Notify sends a JSON-RPC notification without waiting for a response.
func (r *rpcClient) Notify(ctx context.Context, method string, params json.RawMessage) error {
	payload, err := json.Marshal(core.RPCNotification{
		JSONRPC: core.JSONRPCVersion,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return invalidArgumentError(method, "invalid MCP notification params")
	}
	if err := r.transport.Send(ctx, payload); err != nil {
		if ctx.Err() != nil {
			return contextError(method, ctx.Err())
		}
		return normalizeError(method, err)
	}
	return nil
}

func (r *rpcClient) removePending(key string) {
	r.mu.Lock()
	delete(r.pending, key)
	r.mu.Unlock()
}

func (r *rpcClient) readLoop(ctx context.Context) {
	defer close(r.done)
	for {
		data, err := r.transport.Receive(ctx)
		if err != nil {
			if ctx.Err() != nil {
				r.closeWithError(&Error{Kind: ErrorKindNetwork, Message: "MCP connection closed"})
			} else {
				r.closeWithError(normalizeError("receive", err))
			}
			return
		}
		messages, decodeErr := core.DecodeMessages(data)
		if decodeErr != nil {
			r.closeWithError(protocolError("receive", "invalid MCP JSON-RPC message"))
			_ = r.transport.Close()
			return
		}
		for _, message := range messages {
			r.dispatch(ctx, message)
		}
	}
}

func (r *rpcClient) dispatch(ctx context.Context, message core.Message) {
	switch message.Kind {
	case core.MessageKindResponse:
		key := core.IDKey(message.ID)
		r.mu.Lock()
		replyCh, ok := r.pending[key]
		if ok {
			delete(r.pending, key)
		}
		r.mu.Unlock()
		if !ok {
			return
		}
		if message.Error != nil {
			replyCh <- rpcReply{err: &jsonRPCError{code: message.Error.Code, data: message.Error.Data}}
			return
		}
		replyCh <- rpcReply{result: message.Result}
	case core.MessageKindRequest:
		r.mu.Lock()
		handler := r.handlers[message.Method]
		r.mu.Unlock()
		request := ServerRequest{
			ID:     append(json.RawMessage(nil), message.ID...),
			Method: message.Method,
			Params: append(json.RawMessage(nil), message.Params...),
		}
		if handler == nil {
			go r.sendError(ctx, request.ID, core.CodeMethodNotFound)
			return
		}
		go func() {
			result, err := handler(ctx, request)
			if err != nil {
				code := core.CodeInternalError
				var handlerErr *rpcHandlerError
				if errors.As(err, &handlerErr) {
					code = handlerErr.code
				}
				r.sendError(ctx, request.ID, code)
				return
			}
			r.sendResult(ctx, request.ID, result)
		}()
	case core.MessageKindNotification:
		if message.Method == "notifications/cancelled" {
			r.applyServerCancellation(message.Params)
		}
		r.mu.Lock()
		handler := r.notifications["*"]
		r.mu.Unlock()
		if handler != nil {
			method := message.Method
			params := append(json.RawMessage(nil), message.Params...)
			go handler(ctx, method, params)
		}
	}
}

func (r *rpcClient) applyServerCancellation(params json.RawMessage) {
	obj, err := core.DecodeObject(params)
	if err != nil {
		return
	}
	requestID, ok := obj["requestId"]
	if !ok {
		return
	}
	key := core.IDKey(requestID)
	r.mu.Lock()
	replyCh, pending := r.pending[key]
	if pending {
		delete(r.pending, key)
	}
	r.mu.Unlock()
	if pending {
		replyCh <- rpcReply{err: &Error{
			Kind:    ErrorKindCanceled,
			Op:      "request",
			Message: "MCP request canceled by server",
		}}
	}
}

func (r *rpcClient) sendResult(ctx context.Context, id json.RawMessage, result any) {
	raw, err := json.Marshal(result)
	if err != nil {
		r.sendError(ctx, id, core.CodeInternalError)
		return
	}
	payload, err := json.Marshal(core.RPCResponse{
		JSONRPC: core.JSONRPCVersion,
		ID:      id,
		Result:  raw,
	})
	if err != nil {
		r.sendError(ctx, id, core.CodeInternalError)
		return
	}
	r.sendServerResponse(ctx, payload)
}

func (r *rpcClient) sendError(ctx context.Context, id json.RawMessage, code int) {
	payload, err := json.Marshal(core.RPCResponse{
		JSONRPC: core.JSONRPCVersion,
		ID:      id,
		Error: &core.RPCError{
			Code:    code,
			Message: genericRPCMessage(code),
		},
	})
	if err != nil {
		return
	}
	r.sendServerResponse(ctx, payload)
}

func (r *rpcClient) sendServerResponse(ctx context.Context, payload []byte) {
	sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := r.transport.Send(sendCtx, payload); err != nil && ctx.Err() == nil {
		r.closeWithError(normalizeError("send", err))
	}
}

func genericRPCMessage(code int) string {
	switch code {
	case core.CodeParseError:
		return "Parse error"
	case core.CodeInvalidRequest:
		return "Invalid Request"
	case core.CodeMethodNotFound:
		return "Method not found"
	case core.CodeInvalidParams:
		return "Invalid params"
	default:
		return "Internal error"
	}
}

func (r *rpcClient) closeWithError(err *Error) {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	r.terminalErr = err
	pending := r.pending
	r.pending = make(map[string]chan rpcReply)
	r.mu.Unlock()
	for _, replyCh := range pending {
		select {
		case replyCh <- rpcReply{err: err}:
		default:
		}
	}
	r.closeOnce.Do(func() {
		close(r.closedCh)
	})
}

func (r *rpcClient) terminalForLocked(op string) *Error {
	if r.terminalErr != nil {
		copied := *r.terminalErr
		copied.Op = op
		return &copied
	}
	return &Error{Kind: ErrorKindNetwork, Op: op, Message: "MCP connection closed"}
}

func (r *rpcClient) closedErrorFor(op string) *Error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.terminalForLocked(op)
}

// Close fails pending requests, closes the transport and waits for the read
// loop to exit.
func (r *rpcClient) Close() error {
	r.closeWithError(&Error{Kind: ErrorKindNetwork, Op: "close", Message: "MCP connection closed"})
	r.cancel()
	closeErr := r.transport.Close()
	<-r.done
	return closeErr
}
