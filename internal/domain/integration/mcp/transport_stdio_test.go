package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

type pipeDeviceRelay struct {
	stream io.ReadWriteCloser
}

func (r pipeDeviceRelay) OpenStdio(context.Context, DeviceStdioRequest) (io.ReadWriteCloser, error) {
	return r.stream, nil
}

var _ DeviceStdioRelay = pipeDeviceRelay{}

func TestStdioTransportFramingAndLegacyElicitation(t *testing.T) {
	t.Parallel()
	clientStream, peerStream := net.Pipe()
	relay := pipeDeviceRelay{stream: clientStream}
	relayed, err := relay.OpenStdio(context.Background(), DeviceStdioRequest{
		UserID:   "user_1",
		DeviceID: "device_1",
		Command:  "fixture-mcp",
	})
	if err != nil {
		t.Fatalf("relay stub: %v", err)
	}
	transport := NewStdioTransport(relayed)

	var (
		mu              sync.Mutex
		seenElicitReply []byte
		peerErr         error
	)
	peerDone := make(chan struct{})
	go func() {
		defer close(peerDone)
		defer peerStream.Close()
		reader := bufio.NewReader(peerStream)
		var pendingToolCallID json.RawMessage
		for {
			line, readErr := reader.ReadBytes('\n')
			if len(line) > 0 {
				messages, decodeErr := core.DecodeMessages(line)
				if decodeErr != nil {
					mu.Lock()
					peerErr = decodeErr
					mu.Unlock()
					return
				}
				for _, message := range messages {
					switch message.Kind {
					case core.MessageKindNotification:
						// notifications/initialized
					case core.MessageKindRequest:
						switch message.Method {
						case "initialize":
							writePeerLine(t, peerStream, fmt.Sprintf(
								`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"stdio-fixture","version":"1"}}}`,
								message.ID,
							))
						case "tools/list":
							writePeerLine(t, peerStream, fmt.Sprintf(
								`{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"echo","inputSchema":{"type":"object"}}]}}`,
								message.ID,
							))
						case "tools/call":
							var params map[string]json.RawMessage
							_ = json.Unmarshal(message.Params, &params)
							var name string
							_ = json.Unmarshal(params["name"], &name)
							if name == "elicit" {
								pendingToolCallID = message.ID
								writePeerLine(t, peerStream,
									`{"jsonrpc":"2.0","id":"srv-1","method":"elicitation/create","params":{"mode":"form","message":"Label?","requestedSchema":{"type":"object","properties":{"label":{"type":"string"}},"required":["label"]}}}`,
								)
								continue
							}
							writePeerLine(t, peerStream, fmt.Sprintf(
								`{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"stdio:ok"}]}}`,
								message.ID,
							))
						}
					case core.MessageKindResponse:
						if core.IDKey(message.ID) == `"srv-1"` {
							mu.Lock()
							seenElicitReply = append([]byte(nil), message.Result...)
							mu.Unlock()
							var reply core.ElicitResult
							_ = json.Unmarshal(message.Result, &reply)
							label, _ := reply.Content["label"].(string)
							writePeerLine(t, peerStream, fmt.Sprintf(
								`{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"saved:%s"}]}}`,
								pendingToolCallID,
								label,
							))
						}
					}
				}
			}
			if readErr != nil {
				return
			}
		}
	}()

	pendingCh := make(chan PendingElicitation, 4)
	service := NewElicitationService(ElicitationServiceOptions{
		OnPending: func(pending PendingElicitation) {
			pendingCh <- pending
		},
	})
	client := NewClient(transport, ClientOptions{
		NegotiationMode:    NegotiationLegacy,
		ElicitationEnabled: true,
		Elicitation:        service,
	})
	defer func() {
		_ = client.Close()
		<-peerDone
		if peerErr != nil {
			t.Errorf("peer error: %v", peerErr)
		}
	}()

	if err := client.Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	if client.Era() != "legacy" || client.ProtocolVersion() != core.ProtocolVersion2025_11_25 {
		t.Fatalf("era=%q version=%q", client.Era(), client.ProtocolVersion())
	}
	tools, err := client.ListTools(context.Background(), nil)
	if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "echo" {
		t.Fatalf("ListTools = %+v, %v", tools, err)
	}
	echoResult, err := client.CallTool(context.Background(), core.CallToolParams{Name: "echo"}, CallOptions{})
	if err != nil || len(echoResult.Content) != 1 || echoResult.Content[0].Text != "stdio:ok" {
		t.Fatalf("echo CallTool = %+v, %v", echoResult, err)
	}

	callDone := asyncCall(func() (*core.ToolCallResult, error) {
		return client.CallTool(context.Background(), core.CallToolParams{Name: "elicit"}, CallOptions{Interactive: true})
	})
	pending := waitPending(t, pendingCh)
	if pending.Kind != ElicitationKindLegacyRequest || pending.Requests["input"].Message != "Label?" {
		t.Fatalf("unexpected pending: %+v", pending)
	}
	if _, err := service.Resolve(context.Background(), pending.ID, "stdio-res", map[string]core.ElicitResult{
		"input": {Action: core.ElicitActionAccept, Content: map[string]any{"label": "hello"}},
	}); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	elicitResult := awaitCall(t, callDone)
	if elicitResult.err != nil || len(elicitResult.value.Content) != 1 || elicitResult.value.Content[0].Text != "saved:hello" {
		t.Fatalf("elicit CallTool = %+v, %v", elicitResult.value, elicitResult.err)
	}
	mu.Lock()
	reply := append([]byte(nil), seenElicitReply...)
	mu.Unlock()
	var parsed core.ElicitResult
	if err := json.Unmarshal(reply, &parsed); err != nil || parsed.Action != core.ElicitActionAccept || parsed.Content["label"] != "hello" {
		t.Fatalf("elicit reply = %s, %v", reply, err)
	}
}

func writePeerLine(t *testing.T, stream io.Writer, line string) {
	t.Helper()
	if _, err := io.WriteString(stream, line+"\n"); err != nil {
		t.Errorf("peer write: %v", err)
	}
}

func TestStdioTransportRejectsInvalidFrames(t *testing.T) {
	t.Parallel()
	clientStream, peerStream := net.Pipe()
	defer peerStream.Close()
	transport := NewStdioTransport(clientStream)
	defer func() { _ = transport.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	go func() {
		_, _ = io.WriteString(peerStream, "not-json\n")
	}()
	line, err := transport.Receive(ctx)
	if err != nil {
		t.Fatalf("raw receive: %v", err)
	}
	if string(line) != "not-json" {
		t.Fatalf("line = %q", line)
	}
}
