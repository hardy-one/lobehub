package createimagecomfyui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/comfyui"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

func loopbackSSRF(t *testing.T) *ssrf.Client {
	t.Helper()
	client, err := ssrf.New(ssrf.Config{
		AllowPrefixes: []netip.Prefix{
			netip.MustParsePrefix("127.0.0.0/8"),
			netip.MustParsePrefix("::1/128"),
		},
	})
	if err != nil {
		t.Fatalf("create loopback SSRF client: %v", err)
	}
	return client
}

func testPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 128, A: 255})
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		t.Fatalf("encode test PNG: %v", err)
	}
	return buffer.Bytes()
}

type stubAuthenticator struct {
	mu            sync.Mutex
	calls         int
	lastTransport authn.Transport
	lastRequest   authn.Request
	lastEdge      authn.EdgeInfo
	fn            func(ctx context.Context, transport authn.Transport, req authn.Request, edge authn.EdgeInfo) (*authn.AuthOutcome, error)
}

func (s *stubAuthenticator) Authenticate(
	ctx context.Context,
	transport authn.Transport,
	req authn.Request,
	edge authn.EdgeInfo,
) (*authn.AuthOutcome, error) {
	s.mu.Lock()
	s.calls++
	s.lastTransport = transport
	s.lastRequest = req
	s.lastEdge = edge
	fn := s.fn
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, transport, req, edge)
	}
	return nil, nil
}

func (s *stubAuthenticator) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func (s *stubAuthenticator) snapshot() (int, authn.Transport, authn.Request, authn.EdgeInfo) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls, s.lastTransport, s.lastRequest, s.lastEdge
}

func okAuthOutcome(t *testing.T, userID string) *authn.AuthOutcome {
	t.Helper()
	principal, err := kernel.NewBrowserSessionPrincipal(userID, "")
	if err != nil {
		t.Fatalf("create principal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("create actor: %v", err)
	}
	return &authn.AuthOutcome{
		Actor:         actor,
		PrincipalType: kernel.PrincipalBrowserSession,
		Method:        "session",
	}
}

type stubImageService struct {
	fn func(ctx context.Context, payload comfyui.CreateImagePayload) (*comfyui.CreateImageResponse, error)
}

func (s *stubImageService) CreateImage(
	ctx context.Context,
	payload comfyui.CreateImagePayload,
) (*comfyui.CreateImageResponse, error) {
	if s.fn != nil {
		return s.fn(ctx, payload)
	}
	return &comfyui.CreateImageResponse{
		ImageURL: "http://comfyui.test/view?filename=out.png",
		Width:    64,
		Height:   48,
	}, nil
}

type captureFactory struct {
	mu       sync.Mutex
	requests []ServiceRequest
	actors   []*kernel.ActorContext
	service  ImageService
	err      error
}

func (f *captureFactory) factory(ctx context.Context, req ServiceRequest) (ImageService, error) {
	actor, _ := kernel.ActorContextFrom(ctx)
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.actors = append(f.actors, actor)
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	if f.service != nil {
		return f.service, nil
	}
	return &stubImageService{}, nil
}

func (f *captureFactory) snapshot() ([]ServiceRequest, []*kernel.ActorContext) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ServiceRequest(nil), f.requests...), append([]*kernel.ActorContext(nil), f.actors...)
}

type captureLogHandler struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (h *captureLogHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *captureLogHandler) Handle(_ context.Context, record slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	fmt.Fprintf(&h.buf, "%s %s", record.Level, record.Message)
	record.Attrs(func(attr slog.Attr) bool {
		fmt.Fprintf(&h.buf, " %s=%s", attr.Key, attr.Value.String())
		return true
	})
	h.buf.WriteByte('\n')
	return nil
}

func (h *captureLogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureLogHandler) WithGroup(string) slog.Handler      { return h }

func (h *captureLogHandler) String() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.buf.String()
}

func doRequest(h *Handler, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func jsonHeaders() map[string]string {
	return map[string]string{"Content-Type": "application/json"}
}

func decodeMap(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response JSON %q: %v", rec.Body.String(), err)
	}
	return payload
}

func agentErrorFields(t *testing.T, payload map[string]any) (string, string, map[string]any) {
	t.Helper()
	errorType, _ := payload["errorType"].(string)
	provider, _ := payload["provider"].(string)
	errorInfo, _ := payload["error"].(map[string]any)
	return errorType, provider, errorInfo
}

const testValidRequestBody = `{
	"model": "flux-dev",
	"params": {"prompt": "a cat"},
	"options": {"baseURL": "http://127.0.0.1:8188"}
}`

type recordedRequest struct {
	method string
	path   string
	query  string
	header http.Header
	body   []byte
}

type fakeComfyUI struct {
	server *httptest.Server

	mu sync.Mutex

	checkpoints []string
	clipFiles   []string
	vaeFiles    []string

	systemStatsStatus int
	systemStatsRaw    string

	promptStatus  int
	promptRaw     string
	promptHandler func(w http.ResponseWriter, r *http.Request, body []byte)

	historyStatus int
	historyRaw    string
	outputNode    string
	outputFile    string

	viewStatus int
	viewPNG    []byte

	uploadStatus int
	uploadName   string

	requests     []recordedRequest
	promptBodies []map[string]any
	uploads      [][]byte
}

func newFakeComfyUI(t *testing.T) *fakeComfyUI {
	t.Helper()
	fake := &fakeComfyUI{
		checkpoints:       []string{"flux1-dev.safetensors"},
		clipFiles:         []string{"clip_l.safetensors"},
		vaeFiles:          []string{"ae.safetensors"},
		systemStatsStatus: http.StatusOK,
		promptStatus:      http.StatusOK,
		historyStatus:     http.StatusOK,
		outputNode:        "12",
		outputFile:        "out.png",
		viewStatus:        http.StatusOK,
		viewPNG:           testPNG(t, 64, 48),
		uploadStatus:      http.StatusOK,
		uploadName:        "uploaded.png",
	}
	fake.server = httptest.NewServer(http.HandlerFunc(fake.serveHTTP))
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *fakeComfyUI) URL() string { return f.server.URL }

func (f *fakeComfyUI) set(fn func(*fakeComfyUI)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *fakeComfyUI) snapshot() ([]recordedRequest, []map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	requests := append([]recordedRequest(nil), f.requests...)
	prompts := append([]map[string]any(nil), f.promptBodies...)
	return requests, prompts
}

func (f *fakeComfyUI) authHeadersFor(path string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, request := range f.requests {
		if request.path == path {
			out = append(out, request.header.Get("Authorization"))
		}
	}
	return out
}

func (f *fakeComfyUI) serveHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))

	f.mu.Lock()
	f.requests = append(f.requests, recordedRequest{
		method: r.Method,
		path:   r.URL.Path,
		query:  r.URL.RawQuery,
		header: r.Header.Clone(),
		body:   body,
	})
	systemStatsStatus := f.systemStatsStatus
	systemStatsRaw := f.systemStatsRaw
	promptStatus := f.promptStatus
	promptRaw := f.promptRaw
	promptHandler := f.promptHandler
	historyStatus := f.historyStatus
	historyRaw := f.historyRaw
	outputNode := f.outputNode
	outputFile := f.outputFile
	viewStatus := f.viewStatus
	viewPNG := append([]byte(nil), f.viewPNG...)
	uploadStatus := f.uploadStatus
	uploadName := f.uploadName
	checkpoints := append([]string(nil), f.checkpoints...)
	clipFiles := append([]string(nil), f.clipFiles...)
	vaeFiles := append([]string(nil), f.vaeFiles...)
	f.mu.Unlock()

	switch {
	case r.URL.Path == "/system_stats":
		if systemStatsStatus != http.StatusOK {
			writeRawResponse(w, systemStatsStatus, "text/plain", systemStatsRaw)
			return
		}
		if systemStatsRaw != "" {
			writeRawResponse(w, http.StatusOK, "application/json", systemStatsRaw)
			return
		}
		writeJSONResponse(w, http.StatusOK, map[string]any{"system": map[string]any{"os": "linux"}})
	case r.URL.Path == "/object_info":
		writeJSONResponse(w, http.StatusOK, buildObjectInfo(checkpoints, clipFiles, vaeFiles))
	case strings.HasPrefix(r.URL.Path, "/object_info/"):
		node := strings.TrimPrefix(r.URL.Path, "/object_info/")
		all := buildObjectInfo(checkpoints, clipFiles, vaeFiles)
		if def, ok := all[node]; ok {
			writeJSONResponse(w, http.StatusOK, map[string]any{node: def})
			return
		}
		writeJSONResponse(w, http.StatusOK, map[string]any{})
	case r.URL.Path == "/prompt":
		if promptHandler != nil {
			promptHandler(w, r, body)
			return
		}
		var decoded map[string]any
		if err := json.Unmarshal(body, &decoded); err != nil {
			writeJSONResponse(w, http.StatusBadRequest, map[string]any{"error": "bad request"})
			return
		}
		f.mu.Lock()
		f.promptBodies = append(f.promptBodies, decoded)
		f.mu.Unlock()
		if promptStatus != http.StatusOK {
			writeRawResponse(w, promptStatus, "application/json", promptRaw)
			return
		}
		if promptRaw != "" {
			writeRawResponse(w, promptStatus, "application/json", promptRaw)
			return
		}
		writeJSONResponse(w, http.StatusOK, map[string]any{"prompt_id": "prompt-1", "number": 1})
	case strings.HasPrefix(r.URL.Path, "/history/"):
		promptID := strings.TrimPrefix(r.URL.Path, "/history/")
		if historyStatus != http.StatusOK {
			writeRawResponse(w, historyStatus, "application/json", historyRaw)
			return
		}
		if historyRaw != "" {
			writeRawResponse(w, http.StatusOK, "application/json", historyRaw)
			return
		}
		outputs := map[string]any{}
		if outputFile != "" {
			outputs[outputNode] = map[string]any{
				"images": []any{
					map[string]any{
						"filename":  outputFile,
						"subfolder": "",
						"type":      "output",
					},
				},
			}
		}
		writeJSONResponse(w, http.StatusOK, map[string]any{
			promptID: map[string]any{
				"status": map[string]any{
					"completed":  true,
					"status_str": "success",
					"messages":   []any{},
				},
				"outputs": outputs,
			},
		})
	case r.URL.Path == "/view":
		if viewStatus != http.StatusOK {
			writeRawResponse(w, viewStatus, "text/plain", "view failed")
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(viewPNG)
	case r.URL.Path == "/upload/image":
		if uploadStatus != http.StatusOK {
			writeRawResponse(w, uploadStatus, "text/plain", "upload failed")
			return
		}
		data, err := readMultipartImage(r)
		if err != nil {
			writeJSONResponse(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		f.mu.Lock()
		f.uploads = append(f.uploads, data)
		f.mu.Unlock()
		writeJSONResponse(w, http.StatusOK, map[string]any{
			"name":      uploadName,
			"subfolder": "",
			"type":      "input",
		})
	default:
		writeJSONResponse(w, http.StatusNotFound, map[string]any{"error": "not found"})
	}
}

func buildObjectInfo(checkpoints, clipFiles, vaeFiles []string) map[string]any {
	return map[string]any{
		"CheckpointLoaderSimple": nodeFileDef("ckpt_name", checkpoints),
		"CLIPLoader":             nodeFileDef("clip_name", clipFiles),
		"VAELoader":              nodeFileDef("vae_name", vaeFiles),
	}
}

func nodeFileDef(field string, files []string) map[string]any {
	return map[string]any{
		"input": map[string]any{
			"required": map[string]any{
				field: []any{files},
			},
		},
	}
}

func readMultipartImage(r *http.Request) ([]byte, error) {
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		return nil, err
	}
	file, _, err := r.FormFile("image")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}

func writeJSONResponse(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeRawResponse(w http.ResponseWriter, status int, contentType, body string) {
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}
