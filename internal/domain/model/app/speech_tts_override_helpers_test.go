package app_test

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

type overrideHTTPCapture struct {
	method     string
	path       string
	rawQuery   string
	requestURI string
	headers    http.Header
	body       []byte
}

func captureOverrideHTTP(r *http.Request) overrideHTTPCapture {
	body, _ := io.ReadAll(r.Body)
	return overrideHTTPCapture{
		method:     r.Method,
		path:       r.URL.Path,
		rawQuery:   r.URL.RawQuery,
		requestURI: r.RequestURI,
		headers:    r.Header.Clone(),
		body:       body,
	}
}

func overrideJSONMap(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatalf("decode json body %q: %v", string(body), err)
	}
	return parsed
}

func overrideNumber(t *testing.T, value any) float64 {
	t.Helper()
	number, ok := value.(float64)
	if !ok {
		t.Fatalf("expected number, got %#v", value)
	}
	return number
}
