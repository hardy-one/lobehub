package device

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
)

type wireMessage struct {
	Type string `json:"type"`
}

type heartbeatAck struct {
	Type string `json:"type"`
}

type rpcRequestMessage struct {
	Type      string          `json:"type"`
	RequestID string          `json:"requestId"`
	Method    string          `json:"method"`
	Params    json.RawMessage `json:"params,omitempty"`
	Timeout   int64           `json:"timeout,omitempty"`
}

type rpcResponseMessage struct {
	Type      string    `json:"type"`
	RequestID string    `json:"requestId"`
	Result    RPCResult `json:"result"`
}

// Connection is one authenticated device tunnel. Outbound writes are bounded;
// overflowing the queue closes only this connection and its pending calls.
type Connection struct {
	identity Identity
	registry *Registry
	out      chan []byte
	done     chan struct{}
	close    sync.Once
	errMu    sync.Mutex
	err      error

	pendingMu sync.Mutex
	pending   map[string]chan rpcResponseMessage
}

func newConnection(identity Identity, registry *Registry, queueSize int) *Connection {
	if queueSize <= 0 {
		queueSize = DefaultQueueSize
	}
	return &Connection{
		identity: identity,
		registry: registry,
		out:      make(chan []byte, queueSize),
		done:     make(chan struct{}),
		pending:  make(map[string]chan rpcResponseMessage),
	}
}

// Identity returns a copy of the authenticated identity.
func (c *Connection) Identity() Identity {
	if c == nil {
		return Identity{}
	}
	return c.identity
}

// Done closes when the connection is no longer usable.
func (c *Connection) Done() <-chan struct{} {
	return c.done
}

// Err reports why the connection closed.
func (c *Connection) Err() error {
	if c == nil {
		return ErrClosed
	}
	c.errMu.Lock()
	defer c.errMu.Unlock()
	if c.err == nil {
		return ErrClosed
	}
	return c.err
}

func (c *Connection) outbound() <-chan []byte {
	return c.out
}

// Close terminates the tunnel once and wakes every in-flight call.
func (c *Connection) Close(err error) {
	if c == nil {
		return
	}
	c.close.Do(func() {
		if err == nil {
			err = ErrClosed
		}
		c.errMu.Lock()
		c.err = err
		c.errMu.Unlock()
		close(c.done)
	})
}

func (c *Connection) isOpen() bool {
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}

func (c *Connection) send(value any) error {
	if !c.isOpen() {
		return ErrClosed
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	select {
	case <-c.done:
		return ErrClosed
	case c.out <- payload:
		return nil
	default:
		c.Close(ErrSlowConsumer)
		return ErrSlowConsumer
	}
}

func (c *Connection) sendBestEffort(value any) {
	_ = c.send(value)
}

func (c *Connection) resolve(message rpcResponseMessage) {
	c.pendingMu.Lock()
	waiter := c.pending[message.RequestID]
	if waiter != nil {
		delete(c.pending, message.RequestID)
	}
	c.pendingMu.Unlock()
	if waiter == nil {
		return
	}
	select {
	case waiter <- message:
	default:
	}
}

// Call forwards one server-initiated RPC and waits for the matching response,
// the tunnel closing, or the caller's timeout.
func (c *Connection) Call(
	ctx context.Context,
	method string,
	params json.RawMessage,
	timeout time.Duration,
) (RPCResult, error) {
	if c == nil || !c.isOpen() {
		return RPCResult{}, ErrOffline
	}
	if method == "" {
		return RPCResult{}, ErrInvalidRequest
	}
	if timeout <= 0 {
		timeout = DefaultCallTimeout
	}
	requestID := uuid.NewString()
	wait := make(chan rpcResponseMessage, 1)
	c.pendingMu.Lock()
	c.pending[requestID] = wait
	c.pendingMu.Unlock()
	defer func() {
		c.pendingMu.Lock()
		delete(c.pending, requestID)
		c.pendingMu.Unlock()
	}()

	if err := c.send(rpcRequestMessage{
		Type:      "rpc_request",
		RequestID: requestID,
		Method:    method,
		Params:    params,
		Timeout:   timeout.Milliseconds(),
	}); err != nil {
		return RPCResult{}, err
	}

	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	select {
	case response := <-wait:
		return response.Result, nil
	case <-c.done:
		return RPCResult{}, c.Err()
	case <-callCtx.Done():
		if errors.Is(callCtx.Err(), context.DeadlineExceeded) {
			return RPCResult{}, ErrRequestTimeout
		}
		return RPCResult{}, callCtx.Err()
	}
}
