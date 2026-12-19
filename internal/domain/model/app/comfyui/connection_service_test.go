package comfyui

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

func TestConnectionServiceInitialState(t *testing.T) {
	service := NewConnectionService()
	if service.IsValidated() {
		t.Fatal("new service should not be validated")
	}
	status := service.GetStatus()
	if status.IsValidated || status.LastValidationTime != nil || status.TimeUntilExpiry != nil {
		t.Fatalf("status = %+v", status)
	}
}

func TestConnectionServiceValidateSuccessHeadersAndCache(t *testing.T) {
	var requests atomic.Int64
	var gotMethod, gotContentType, gotAuth string
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		if request.URL.Path != "/system_stats" {
			t.Errorf("path = %q", request.URL.Path)
		}
		gotMethod = request.Method
		gotContentType = request.Header.Get("Content-Type")
		gotAuth = request.Header.Get("Authorization")
		writeJSON(t, writer, http.StatusOK, map[string]any{"system": map[string]any{"os": "linux"}})
	})

	now := time.Unix(1_700_000_000, 0)
	service := NewConnectionService(ConnectionServiceOptions{
		SSRFClient: loopbackSSRF(t),
		Now:        func() time.Time { return now },
	})
	ok, err := service.ValidateConnection(
		context.Background(),
		server.URL+"/",
		map[string]string{"Authorization": "Bearer token"},
	)
	if err != nil || !ok {
		t.Fatalf("ValidateConnection = %v, %v", ok, err)
	}
	if gotMethod != http.MethodGet || gotContentType != "application/json" || gotAuth != "Bearer token" {
		t.Fatalf("request method=%q content-type=%q auth=%q", gotMethod, gotContentType, gotAuth)
	}
	if !service.IsValidated() {
		t.Fatal("service should be validated")
	}
	status := service.GetStatus()
	if !status.IsValidated || status.LastValidationTime == nil || status.TimeUntilExpiry == nil {
		t.Fatalf("status = %+v", status)
	}
	if *status.TimeUntilExpiry != 5*time.Minute {
		t.Errorf("timeUntilExpiry = %v, want 5m", *status.TimeUntilExpiry)
	}

	// Cached result within TTL.
	if ok, err := service.ValidateConnection(context.Background(), server.URL); err != nil || !ok {
		t.Fatalf("cached ValidateConnection = %v, %v", ok, err)
	}
	if requests.Load() != 1 {
		t.Fatalf("requests = %d, want 1", requests.Load())
	}

	// Still valid at exact TTL (baseline uses > ttl for expiry).
	now = now.Add(5 * time.Minute)
	if !service.IsValidated() {
		t.Fatal("connection should still be valid at exact TTL")
	}
	now = now.Add(time.Second)
	if service.IsValidated() {
		t.Fatal("connection should expire after TTL")
	}
	if ok, err := service.ValidateConnection(context.Background(), server.URL); err != nil || !ok {
		t.Fatalf("revalidated ValidateConnection = %v, %v", ok, err)
	}
	if requests.Load() != 2 {
		t.Fatalf("requests after TTL = %d, want 2", requests.Load())
	}
}

func TestConnectionServiceAcceptsEmptyObjectAndEmptyHeaders(t *testing.T) {
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		writeJSON(t, writer, http.StatusOK, map[string]any{})
	})
	service := NewConnectionService(ConnectionServiceOptions{SSRFClient: loopbackSSRF(t)})
	if ok, err := service.ValidateConnection(context.Background(), server.URL, map[string]string{}); err != nil || !ok {
		t.Fatalf("ValidateConnection = %v, %v", ok, err)
	}
}

func TestConnectionServiceHTTPErrorInvalidates(t *testing.T) {
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusNotFound)
	})
	service := NewConnectionService(ConnectionServiceOptions{SSRFClient: loopbackSSRF(t)})
	service.MarkAsValidated()
	service.Invalidate()

	ok, err := service.ValidateConnection(context.Background(), server.URL)
	if ok || err == nil {
		t.Fatalf("ValidateConnection = %v, %v", ok, err)
	}
	servicesErr, isServices := AsServicesError(err)
	if !isServices {
		t.Fatalf("error = %T, want *ServicesError", err)
	}
	if servicesErr.Reason != ServicesReasonConnectionFailed {
		t.Errorf("reason = %q", servicesErr.Reason)
	}
	if !strings.Contains(err.Error(), "HTTP 404") {
		t.Errorf("error = %q, want HTTP 404", err.Error())
	}
	if status, _ := servicesErr.Details["status"].(int); status != http.StatusNotFound {
		t.Errorf("details status = %#v", servicesErr.Details["status"])
	}
	if service.IsValidated() {
		t.Fatal("failed validation should invalidate")
	}
}

func TestConnectionServiceInvalidJSONAndNull(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"invalid json", "{not-json"},
		{"null", "null"},
		{"scalar", `"hello"`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
				writer.Header().Set("Content-Type", "application/json")
				_, _ = writer.Write([]byte(test.body))
			})
			service := NewConnectionService(ConnectionServiceOptions{SSRFClient: loopbackSSRF(t)})
			ok, err := service.ValidateConnection(context.Background(), server.URL)
			if ok || err == nil {
				t.Fatalf("ValidateConnection = %v, %v", ok, err)
			}
			if service.IsValidated() {
				t.Fatal("failed validation should not mark validated")
			}
		})
	}
}

func TestConnectionServiceNetworkError(t *testing.T) {
	server := newTestServer(t, func(http.ResponseWriter, *http.Request) {})
	url := server.URL
	server.Close()

	service := NewConnectionService(ConnectionServiceOptions{SSRFClient: loopbackSSRF(t)})
	ok, err := service.ValidateConnection(context.Background(), url)
	if ok || err == nil {
		t.Fatalf("ValidateConnection = %v, %v", ok, err)
	}
	if service.IsValidated() {
		t.Fatal("network error should leave connection invalidated")
	}
}

func TestConnectionServiceSSRFBoundary(t *testing.T) {
	blocked := []string{
		"http://169.254.169.254:8188",
		"http://127.0.0.1:8188",
		"http://10.0.0.1:8188",
		"http://192.168.1.1:8188",
		"http://[::1]:8188",
	}
	for _, baseURL := range blocked {
		t.Run(baseURL, func(t *testing.T) {
			service := NewConnectionService(ConnectionServiceOptions{SSRFClient: denySSRF(t)})
			_, err := service.ValidateConnection(context.Background(), baseURL)
			if err == nil {
				t.Fatal("expected SSRF rejection")
			}
			if !strings.Contains(err.Error(), "SSRF blocked") &&
				!strings.Contains(err.Error(), "not allowed") {
				t.Fatalf("error = %v, want SSRF rejection", err)
			}
			if !errors.Is(err, ssrf.ErrBlocked) {
				t.Fatalf("error = %v, want wrapped ssrf.ErrBlocked", err)
			}
			if service.IsValidated() {
				t.Fatal("blocked URL should not validate")
			}
		})
	}
}

func TestConnectionServiceStateTransitions(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	service := NewConnectionService(ConnectionServiceOptions{Now: func() time.Time { return now }})
	service.MarkAsValidated()
	if !service.IsValidated() {
		t.Fatal("MarkAsValidated did not validate")
	}
	now = now.Add(2 * time.Minute)
	status := service.GetStatus()
	if status.TimeUntilExpiry == nil || *status.TimeUntilExpiry != 3*time.Minute {
		t.Fatalf("timeUntilExpiry = %v, want 3m", status.TimeUntilExpiry)
	}

	now = now.Add(4 * time.Minute)
	status = service.GetStatus()
	if status.TimeUntilExpiry == nil || *status.TimeUntilExpiry != 0 {
		t.Fatalf("expired timeUntilExpiry = %v, want 0", status.TimeUntilExpiry)
	}
	if !status.IsValidated {
		t.Fatal("GetStatus should report stored validated state until IsValidated runs")
	}
	if service.IsValidated() {
		t.Fatal("IsValidated should clear expired state")
	}
	status = service.GetStatus()
	if status.IsValidated || status.LastValidationTime != nil || status.TimeUntilExpiry != nil {
		t.Fatalf("status after expiry check = %+v", status)
	}

	service.MarkAsValidated()
	service.Invalidate()
	if service.IsValidated() {
		t.Fatal("Invalidate did not clear state")
	}
}

func TestConnectionServiceConcurrentCallsDoNotShareInflight(t *testing.T) {
	const concurrency = 3
	var requests atomic.Int64
	release := make(chan struct{})
	arrived := make(chan struct{}, concurrency)
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		arrived <- struct{}{}
		<-release
		writeJSON(t, writer, http.StatusOK, map[string]any{"system": "data"})
	})

	service := NewConnectionService(ConnectionServiceOptions{SSRFClient: loopbackSSRF(t)})
	var wg sync.WaitGroup
	results := make(chan error, concurrency)
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := service.ValidateConnection(context.Background(), server.URL)
			results <- err
		}()
	}
	for i := 0; i < concurrency; i++ {
		<-arrived
	}
	close(release)
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatalf("concurrent ValidateConnection error = %v", err)
		}
	}
	if requests.Load() != concurrency {
		t.Fatalf("requests = %d, want %d", requests.Load(), concurrency)
	}
}
