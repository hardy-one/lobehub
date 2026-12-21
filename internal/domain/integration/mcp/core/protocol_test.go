package core_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

func TestProtocolVersionNegotiation(t *testing.T) {
	t.Parallel()
	if !core.IsModernProtocolVersion(core.ProtocolVersion2026_07_28) {
		t.Fatal("2026-07-28 must be modern")
	}
	if core.IsModernProtocolVersion(core.ProtocolVersion2025_11_25) {
		t.Fatal("2025-11-25 must be legacy")
	}
	if version, ok := core.NegotiateLegacyVersion(core.ProtocolVersion2025_06_18); !ok || version != core.ProtocolVersion2025_06_18 {
		t.Fatalf("legacy negotiation = %q, %v", version, ok)
	}
	if _, ok := core.NegotiateLegacyVersion(core.ProtocolVersion2026_07_28); ok {
		t.Fatal("modern version must not negotiate through initialize")
	}
	if _, ok := core.NegotiateLegacyVersion("2099-01-01"); ok {
		t.Fatal("unknown version must be rejected")
	}
	if version, ok := core.NegotiateModernVersion([]string{"2025-11-25", "2026-07-28"}); !ok || version != core.ProtocolVersion2026_07_28 {
		t.Fatalf("modern negotiation = %q, %v", version, ok)
	}
	if _, ok := core.NegotiateModernVersion([]string{"2025-11-25"}); ok {
		t.Fatal("modern negotiation must reject legacy-only servers")
	}
}

func TestDecodeMessages(t *testing.T) {
	t.Parallel()
	raw := `[
		{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"cursor":"a"}},
		{"jsonrpc":"2.0","method":"notifications/tools/list_changed"},
		{"jsonrpc":"2.0","id":2,"result":{"tools":[]}},
		{"jsonrpc":"2.0","id":"srv","error":{"code":-32601,"message":"Method not found"}}
	]`
	messages, err := core.DecodeMessages([]byte(raw))
	if err != nil {
		t.Fatalf("DecodeMessages: %v", err)
	}
	if len(messages) != 4 {
		t.Fatalf("got %d messages", len(messages))
	}
	if messages[0].Kind != core.MessageKindRequest || messages[0].Method != "tools/list" || core.IDKey(messages[0].ID) != "1" {
		t.Fatalf("unexpected request: %+v", messages[0])
	}
	if messages[1].Kind != core.MessageKindNotification || messages[1].ID != nil {
		t.Fatalf("unexpected notification: %+v", messages[1])
	}
	if messages[2].Kind != core.MessageKindResponse || string(messages[2].Result) != `{"tools":[]}` {
		t.Fatalf("unexpected result response: %+v", messages[2])
	}
	if messages[3].Kind != core.MessageKindResponse || messages[3].Error == nil || messages[3].Error.Code != core.CodeMethodNotFound {
		t.Fatalf("unexpected error response: %+v", messages[3])
	}

	invalid := []string{
		`{`,
		`[]`,
		`{"jsonrpc":"1.0","id":1,"method":"x"}`,
		`{"jsonrpc":"2.0","id":1}`,
		`{"jsonrpc":"2.0","id":1,"result":{},"error":{"code":1,"message":"x"}}`,
		`{"jsonrpc":"2.0","method":""}`,
	}
	for _, item := range invalid {
		if _, err := core.DecodeMessages([]byte(item)); err == nil {
			t.Fatalf("expected invalid message %s", item)
		}
	}
}

func TestDecodeInitializeAndDiscoverResults(t *testing.T) {
	t.Parallel()
	initRaw := `{"protocolVersion":"2025-06-18","capabilities":{"tools":{"listChanged":true}},"serverInfo":{"name":"fixture","version":"1.2.3"},"instructions":"hello"}`
	initResult, err := core.DecodeInitializeResult(json.RawMessage(initRaw))
	if err != nil {
		t.Fatalf("DecodeInitializeResult: %v", err)
	}
	if initResult.ProtocolVersion != "2025-06-18" || initResult.ServerInfo.Name != "fixture" || initResult.Instructions != "hello" {
		t.Fatalf("unexpected initialize result: %+v", initResult)
	}
	for _, bad := range []string{
		`{}`,
		`{"protocolVersion":"","serverInfo":{"name":"x","version":"1"}}`,
		`{"protocolVersion":"2025-06-18"}`,
		`{"protocolVersion":"2025-06-18","serverInfo":{"name":"","version":"1"}}`,
	} {
		if _, err := core.DecodeInitializeResult(json.RawMessage(bad)); err == nil {
			t.Fatalf("expected invalid initialize result %s", bad)
		}
	}

	discoverRaw := `{"supportedVersions":["2026-07-28"],"capabilities":{"tools":{}},"instructions":"modern"}`
	discover, err := core.DecodeDiscoverResult(json.RawMessage(discoverRaw))
	if err != nil {
		t.Fatalf("DecodeDiscoverResult: %v", err)
	}
	if len(discover.SupportedVersions) != 1 || discover.SupportedVersions[0] != "2026-07-28" {
		t.Fatalf("unexpected discover: %+v", discover)
	}
	for _, bad := range []string{
		`{}`,
		`{"supportedVersions":[]}`,
		`{"supportedVersions":[""]}`,
	} {
		if _, err := core.DecodeDiscoverResult(json.RawMessage(bad)); err == nil {
			t.Fatalf("expected invalid discover result %s", bad)
		}
	}
}

func TestDecodeListToolsResult(t *testing.T) {
	t.Parallel()
	raw := `{"tools":[{"name":"echo","description":"Echo","inputSchema":{"type":"object","properties":{"text":{"type":"string"}}}}],"nextCursor":"page2"}`
	result, err := core.DecodeListToolsResult(json.RawMessage(raw))
	if err != nil {
		t.Fatalf("DecodeListToolsResult: %v", err)
	}
	if len(result.Tools) != 1 || result.Tools[0].Name != "echo" || result.NextCursor != "page2" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if _, err := core.DecodeListToolsResult(json.RawMessage(`{"resultType":"input_required","inputRequests":{}}`)); !errors.Is(err, core.ErrInputRequiredResult) {
		t.Fatalf("expected input_required sentinel, got %v", err)
	}
	for _, bad := range []string{
		`{}`,
		`{"tools":[{"name":"","inputSchema":{"type":"object"}}]}`,
		`{"tools":[{"name":"echo"}]}`,
		`{"tools":[{"name":"echo","inputSchema":{"type":"array"}}]}`,
		`{"tools":[],"resultType":"unknown"}`,
	} {
		if _, err := core.DecodeListToolsResult(json.RawMessage(bad)); err == nil {
			t.Fatalf("expected invalid tools result %s", bad)
		}
	}
}

func TestDecodeToolCallResultMapsContent(t *testing.T) {
	t.Parallel()
	raw := `{
		"resultType":"complete",
		"content":[
			{"type":"text","text":"hello"},
			{"type":"image","data":"aGVsbG8=","mimeType":"image/png"},
			{"type":"audio","data":"c2FsdA==","mimeType":"audio/mpeg"},
			{"type":"resource","resource":{"uri":"file:///a.txt","mimeType":"text/plain","text":"body"}},
			{"type":"resource","resource":{"uri":"file:///b.bin","blob":"Ymlu"}},
			{"type":"resource_link","uri":"https://example.com","name":"site","title":"Site","description":"desc","mimeType":"text/html","size":12}
		],
		"structuredContent":{"ok":true},
		"isError":false
	}`
	result, err := core.DecodeToolCallResult(json.RawMessage(raw))
	if err != nil {
		t.Fatalf("DecodeToolCallResult: %v", err)
	}
	if len(result.Content) != 6 {
		t.Fatalf("got %d content blocks", len(result.Content))
	}
	if result.Content[0].Type != "text" || result.Content[0].Text != "hello" {
		t.Fatalf("text block: %+v", result.Content[0])
	}
	if result.Content[1].Type != "image" || result.Content[1].MimeType != "image/png" || result.Content[1].Data == "" {
		t.Fatalf("image block: %+v", result.Content[1])
	}
	if result.Content[2].Type != "audio" || result.Content[2].MimeType != "audio/mpeg" {
		t.Fatalf("audio block: %+v", result.Content[2])
	}
	if result.Content[3].Resource == nil || result.Content[3].Resource.Text == nil || *result.Content[3].Resource.Text != "body" {
		t.Fatalf("resource block: %+v", result.Content[3])
	}
	if result.Content[4].Resource == nil || result.Content[4].Resource.Blob == nil || *result.Content[4].Resource.Blob != "Ymlu" {
		t.Fatalf("blob resource block: %+v", result.Content[4])
	}
	link := result.Content[5]
	if link.Type != "resource_link" || link.URI != "https://example.com" || link.Name != "site" || link.Size == nil || *link.Size != 12 {
		t.Fatalf("resource_link block: %+v", link)
	}
	if string(result.StructuredContent) != `{"ok":true}` {
		t.Fatalf("structured content: %s", result.StructuredContent)
	}
}

func TestDecodeToolCallResultStructuredFallbackAndValidation(t *testing.T) {
	t.Parallel()
	fallback, err := core.DecodeToolCallResult(json.RawMessage(`{"content":[],"structuredContent":["a","b"]}`))
	if err != nil {
		t.Fatalf("fallback: %v", err)
	}
	if len(fallback.Content) != 1 || fallback.Content[0].Type != "text" || fallback.Content[0].Text != `["a","b"]` {
		t.Fatalf("unexpected fallback content: %+v", fallback.Content)
	}
	// An existing text block suppresses the SEP-2106 fallback.
	withText, err := core.DecodeToolCallResult(json.RawMessage(`{"content":[{"type":"text","text":"x"}],"structuredContent":42}`))
	if err != nil {
		t.Fatalf("with text: %v", err)
	}
	if len(withText.Content) != 1 {
		t.Fatalf("fallback should be suppressed: %+v", withText.Content)
	}
	nullFallback, err := core.DecodeToolCallResult(json.RawMessage(`{"content":[],"structuredContent":null}`))
	if err != nil || len(nullFallback.Content) != 1 || nullFallback.Content[0].Text != "null" {
		t.Fatalf("null structuredContent fallback = %+v, %v", nullFallback, err)
	}
	errResult, err := core.DecodeToolCallResult(json.RawMessage(`{"content":[{"type":"text","text":"bad"}],"isError":true}`))
	if err != nil || !errResult.IsError {
		t.Fatalf("isError mapping = %+v, %v", errResult, err)
	}
	if _, err := core.DecodeToolCallResult(json.RawMessage(`{"resultType":"input_required","inputRequests":{}}`)); !errors.Is(err, core.ErrInputRequiredResult) {
		t.Fatalf("expected input_required sentinel, got %v", err)
	}
	for _, bad := range []string{
		`{"content":"no"}`,
		`{"content":[{"type":"text"}]}`,
		`{"content":[{"type":"image","data":"x"}]}`,
		`{"content":[{"type":"resource","resource":{"uri":"file:///a","text":"a","blob":"b"}}]}`,
		`{"content":[{"type":"resource_link","uri":"","name":"x"}]}`,
		`{"content":[{"type":"unknown"}]}`,
		`{"content":[],"resultType":"weird"}`,
	} {
		if _, err := core.DecodeToolCallResult(json.RawMessage(bad)); err == nil {
			t.Fatalf("expected invalid tool result %s", bad)
		}
	}
}
