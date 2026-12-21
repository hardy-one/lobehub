package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp"
	mcpcore "github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

func TestSelectOAuthMCPCredentials(t *testing.T) {
	connectedToken := "connected"
	errorToken := "error-token"
	stored := map[string]any{
		"type": "oauth2",
		"accounts": []any{
			map[string]any{
				"id":     "lnk_one",
				"status": "error",
				"credentials": map[string]any{
					"type": "oauth2", "accessToken": errorToken,
				},
			},
			map[string]any{
				"id":     "lnk_two",
				"status": "connected",
				"credentials": map[string]any{
					"type": "oauth2", "accessToken": connectedToken,
				},
			},
		},
	}
	selected, err := selectOAuthMCPCredentials(stored, "")
	if err != nil || selected["accessToken"] != connectedToken {
		t.Fatalf("primary selection = %v, %v", selected, err)
	}
	if _, err := selectOAuthMCPCredentials(stored, "lnk_one"); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("error account selection = %v", err)
	}
	if _, err := selectOAuthMCPCredentials(stored, "lnk_missing"); err == nil {
		t.Fatal("missing account accepted")
	} else if kind, _ := ErrorKindOf(err); kind != ErrorKindNotFound {
		t.Fatalf("missing account kind = %q", kind)
	}
	legacy := map[string]any{"type": "oauth2", "accessToken": "legacy"}
	if selected, err := selectOAuthMCPCredentials(legacy, "lnk_default"); err != nil ||
		selected["accessToken"] != "legacy" {
		t.Fatalf("legacy default selection = %v, %v", selected, err)
	}
	if _, err := selectOAuthMCPCredentials(legacy, "lnk_other"); err == nil {
		t.Fatal("unknown legacy account accepted")
	}
	if _, err := selectOAuthMCPCredentials(map[string]any{
		"type": "oauth2", "accounts": []any{},
	}, ""); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("empty accounts error = %v", err)
	}
}

func TestApplyConnectorMCPCredentials(t *testing.T) {
	headers := make(http.Header)
	secrets, err := applyStaticCredentials(headers, "apikey", map[string]any{"apiKey": "key-1"})
	if err != nil || headers.Get("Authorization") != "Bearer key-1" ||
		len(secrets) != 1 || secrets[0] != "key-1" {
		t.Fatalf("apikey headers = %v, secrets = %v, err = %v", headers, secrets, err)
	}
	headers = make(http.Header)
	secrets, err = applyStaticCredentials(headers, "header", map[string]any{
		"headers": map[string]any{"X-API-Key": "header-secret"},
	})
	if err != nil || headers.Get("X-API-Key") != "header-secret" ||
		len(secrets) != 1 || secrets[0] != "header-secret" {
		t.Fatalf("header credentials = %v, %v, %v", headers, secrets, err)
	}
	if _, err := applyStaticCredentials(make(http.Header), "bearer", map[string]any{}); err == nil {
		t.Fatal("missing bearer token accepted")
	}
	if err := setConnectorHeader(make(http.Header), "Bad Header", "v"); err == nil {
		t.Fatal("invalid header name accepted")
	}

	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	headers = make(http.Header)
	secrets, err = applyOAuthCredentials(headers, map[string]any{
		"accessToken":  "access-1",
		"refreshToken": "refresh-1",
		"clientSecret": "client-secret-1",
		"expiresAt":    float64(now.Add(time.Minute).UnixMilli()),
	}, now)
	if err != nil || headers.Get("Authorization") != "Bearer access-1" || len(secrets) != 3 {
		t.Fatalf("oauth credentials = %v, %v, %v", headers, secrets, err)
	}
	for index, want := range []string{"access-1", "refresh-1", "client-secret-1"} {
		if secrets[index] != want {
			t.Fatalf("oauth secret[%d] = %q, want %q", index, secrets[index], want)
		}
	}
	if _, err := applyOAuthCredentials(make(http.Header), map[string]any{
		"accessToken": "expired",
		"expiresAt":   float64(now.Add(-time.Second).UnixMilli()),
	}, now); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expired token error = %v", err)
	}
	if _, err := applyOAuthCredentials(make(http.Header), map[string]any{
		"accessToken":  "reconnect",
		"refreshState": map[string]any{"status": "reconnect_required"},
	}, now); err == nil || !strings.Contains(err.Error(), "reconnection") {
		t.Fatalf("reconnect token error = %v", err)
	}
}

func TestBuildRemoteSyncInputsAndMapResult(t *testing.T) {
	inputs, err := buildRemoteSyncInputs([]mcpcore.Tool{
		{
			Name:         "get_doc",
			Description:  "Get a document",
			InputSchema:  json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}}}`),
			OutputSchema: json.RawMessage(`{"type":"object"}`),
		},
		{
			Name:        "create_doc",
			InputSchema: json.RawMessage(`{"type":"object"}`),
		},
	}, map[string]bool{"get_doc": true})
	if err != nil || len(inputs) != 2 {
		t.Fatalf("buildRemoteSyncInputs = %v, %v", inputs, err)
	}
	if inputs[0].ToolName != "get_doc" || inputs[0].CRUDType != "read" ||
		inputs[0].Description == nil || *inputs[0].Description != "Get a document" ||
		inputs[0].Metadata["mandatoryApproval"] != true ||
		inputs[0].OutputSchema["type"] != "object" {
		t.Fatalf("get_doc input = %#v", inputs[0])
	}
	if inputs[1].CRUDType != "write" || inputs[1].Metadata != nil {
		t.Fatalf("create_doc input = %#v", inputs[1])
	}
	if _, err := buildRemoteSyncInputs([]mcpcore.Tool{{
		Name: "bad", InputSchema: json.RawMessage(`null`),
	}}, nil); err == nil {
		t.Fatal("invalid MCP tool input schema accepted")
	}

	size := int64(12)
	resourceText := "resource body"
	result := mapMCPToolCallResult(&mcpcore.ToolCallResult{
		Content: []mcpcore.ContentBlock{
			{Type: "text", Text: "hello"},
			{
				Type: "resource", Resource: &mcpcore.ResourceContents{
					URI: "file:///a", MimeType: "text/plain", Text: &resourceText,
				},
			},
			{Type: "resource_link", URI: "https://example/a", Name: "a", Size: &size},
		},
		StructuredContent: json.RawMessage(`{"count":2}`),
		IsError:           true,
	})
	if !result.IsError || len(result.Content) != 3 ||
		result.Content[0].Text != "hello" ||
		result.Content[1].Resource == nil || result.Content[1].Resource.Text == nil ||
		*result.Content[1].Resource.Text != resourceText ||
		result.Content[2].Size == nil || *result.Content[2].Size != 12 {
		t.Fatalf("mapped result = %#v", result)
	}
	structured, ok := result.StructuredContent.(map[string]any)
	if !ok || structured["count"] != float64(2) {
		t.Fatalf("structured content = %#v", result.StructuredContent)
	}
}

func TestMapMCPErrorSanitized(t *testing.T) {
	if err := mapMCPError(nil); err != nil {
		t.Fatalf("nil error mapped to %v", err)
	}
	auth := mapMCPError(&mcp.Error{
		Kind: mcp.ErrorKindAuth, Op: "initialize", Message: "MCP server authorization failed",
	})
	if kind, _ := ErrorKindOf(auth); kind != ErrorKindFailedPrecondition {
		t.Fatalf("auth kind = %q", kind)
	}
	timeout := mapMCPError(&mcp.Error{Kind: mcp.ErrorKindTimeout, Message: "timed out"})
	if !errors.Is(timeout, context.DeadlineExceeded) {
		t.Fatalf("timeout error = %v", timeout)
	}
	canceled := mapMCPError(&mcp.Error{Kind: mcp.ErrorKindCanceled, Message: "canceled"})
	if !errors.Is(canceled, context.Canceled) {
		t.Fatalf("canceled error = %v", canceled)
	}
	protocolErr := mapMCPError(&mcp.Error{Kind: mcp.ErrorKindProtocol, Message: "upstream-secret"})
	if kind, _ := ErrorKindOf(protocolErr); kind != ErrorKindUnavailable {
		t.Fatalf("protocol kind = %q", kind)
	}
	if strings.Contains(protocolErr.Error(), "upstream-secret") {
		t.Fatalf("protocol error leaked upstream message: %v", protocolErr)
	}
	inputRequired := mapMCPError(&mcp.InputRequiredError{})
	if kind, _ := ErrorKindOf(inputRequired); kind != ErrorKindFailedPrecondition {
		t.Fatalf("input_required kind = %q", kind)
	}
}
