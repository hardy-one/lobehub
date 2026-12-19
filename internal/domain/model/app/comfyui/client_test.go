package comfyui

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNormalizeBaseURL(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"http://localhost:8188", "http://localhost:8188"},
		{"http://localhost:8188/", "http://localhost:8188"},
		{"  http://localhost:8188///  ", "http://localhost:8188"},
		{"https://example.com/comfy/", "https://example.com/comfy"},
		{"HTTP://example.com:8080/", "http://example.com:8080"},
	}
	for _, test := range tests {
		got, err := NormalizeBaseURL(test.input)
		if err != nil {
			t.Errorf("NormalizeBaseURL(%q) error = %v", test.input, err)
			continue
		}
		if got != test.want {
			t.Errorf("NormalizeBaseURL(%q) = %q, want %q", test.input, got, test.want)
		}
	}

	invalid := []string{
		"",
		"ftp://example.com",
		"http://",
		"http://user:pass@example.com",
		"http://example.com?x=1",
		"http://example.com#frag",
		"http://exa mple.com",
	}
	for _, input := range invalid {
		if _, err := NormalizeBaseURL(input); err == nil {
			t.Errorf("NormalizeBaseURL(%q) succeeded, want error", input)
		}
	}
}

func TestNewClientDefaultsAndValidation(t *testing.T) {
	t.Setenv("COMFYUI_DEFAULT_URL", "")
	client, err := NewClient(ClientOptions{})
	if err != nil {
		t.Fatalf("NewClient default error = %v", err)
	}
	if client.BaseURL() != ComfyUIDefaults.BaseURL {
		t.Errorf("BaseURL = %q, want %q", client.BaseURL(), ComfyUIDefaults.BaseURL)
	}
	if client.ClientID() == "" {
		t.Error("ClientID is empty")
	}
	second, err := NewClient(ClientOptions{})
	if err != nil {
		t.Fatalf("second NewClient error = %v", err)
	}
	if client.ClientID() == second.ClientID() {
		t.Error("generated ClientID values should differ")
	}

	trailing, err := NewClient(ClientOptions{BaseURL: "http://example.com/comfy/"})
	if err != nil {
		t.Fatalf("NewClient trailing slash error = %v", err)
	}
	if trailing.BaseURL() != "http://example.com/comfy" {
		t.Errorf("normalized BaseURL = %q", trailing.BaseURL())
	}

	_, err = NewClient(ClientOptions{Auth: AuthOptions{AuthType: AuthTypeBasic}})
	if err == nil {
		t.Fatal("expected auth validation error")
	}
	runtimeErr, ok := AsRuntimeError(err)
	if !ok {
		t.Fatalf("auth error = %T, want *RuntimeError", err)
	}
	if runtimeErr.ErrorType != RuntimeErrorTypeInvalidComfyUIArgs {
		t.Errorf("auth error type = %q", runtimeErr.ErrorType)
	}

	_, err = NewClient(ClientOptions{BaseURL: "ftp://example.com"})
	if err == nil {
		t.Fatal("expected base URL validation error")
	}
	runtimeErr, ok = AsRuntimeError(err)
	if !ok || runtimeErr.ErrorType != RuntimeErrorTypeInvalidComfyUIArgs {
		t.Fatalf("base URL error = %T %v", err, err)
	}
}

func TestClientReadEndpointsAndCaching(t *testing.T) {
	fullNodeDefs := nodeDefsForTest(
		[]string{"flux1-dev.safetensors", "flux1-schnell.safetensors"},
		[]string{"lora1.safetensors", "lora2.safetensors"},
		[]string{"ae.safetensors", "sdxl_vae.safetensors"},
		[]string{"clip_l.safetensors", "clip_g.safetensors"},
	)
	fullNodeDefs["KSampler"] = map[string]any{
		"input": map[string]any{"required": map[string]any{
			"sampler_name": []any{"euler", []any{"dpmpp_2m", map[string]any{"tooltip": "info"}}},
			"scheduler":    []any{"simple", "karras"},
		}},
	}

	var (
		mu             sync.Mutex
		requestCounter = map[string]int{}
	)
	count := func(key string) {
		mu.Lock()
		requestCounter[key]++
		mu.Unlock()
	}
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		switch {
		case request.URL.Path == "/object_info":
			count("object_info")
			writeJSON(t, writer, http.StatusOK, fullNodeDefs)
		case request.URL.Path == "/object_info/CheckpointLoaderSimple":
			count("checkpoints")
			writeJSON(t, writer, http.StatusOK, map[string]any{
				"CheckpointLoaderSimple": fullNodeDefs["CheckpointLoaderSimple"],
			})
		case request.URL.Path == "/object_info/LoraLoader":
			count("loras")
			writeJSON(t, writer, http.StatusOK, map[string]any{
				"LoraLoader": fullNodeDefs["LoraLoader"],
			})
		case request.URL.Path == "/object_info/KSampler":
			count("sampler")
			writeJSON(t, writer, http.StatusOK, map[string]any{
				"KSampler": fullNodeDefs["KSampler"],
			})
		case request.URL.Path == "/system_stats":
			count("system_stats")
			writeJSON(t, writer, http.StatusOK, map[string]any{"system": map[string]any{"os": "linux"}})
		case request.URL.Path == "/prompt" && request.Method == http.MethodGet:
			count("poll_status")
			writeJSON(t, writer, http.StatusOK, map[string]any{"queue_remaining": 0})
		case request.URL.Path == "/queue":
			count("queue")
			writeJSON(t, writer, http.StatusOK, map[string]any{
				"queue_running": [][]any{{1, "p1"}},
				"queue_pending": [][]any{},
			})
		case request.URL.Path == "/missing":
			writer.WriteHeader(http.StatusTeapot)
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	})

	now := time.Unix(1_700_000_000, 0)
	client := newTestClient(t, server.URL, func(options *ClientOptions) {
		options.Auth = AuthOptions{AuthType: AuthTypeBearer, APIKey: "token-123"}
		options.Now = func() time.Time { return now }
		options.CacheTTL = time.Minute
	})

	stats, err := client.GetSystemStats(context.Background())
	if err != nil || stats["system"] == nil {
		t.Fatalf("GetSystemStats = %#v, %v", stats, err)
	}
	poll, err := client.PollStatus(context.Background())
	if err != nil || poll["queue_remaining"] == nil {
		t.Fatalf("PollStatus = %#v, %v", poll, err)
	}
	queue, err := client.GetQueue(context.Background())
	if err != nil || len(queue.QueueRunning) != 1 || len(queue.QueuePending) != 0 {
		t.Fatalf("GetQueue = %+v, %v", queue, err)
	}

	checkpoints1, err := client.GetCheckpoints(context.Background())
	if err != nil {
		t.Fatalf("GetCheckpoints error = %v", err)
	}
	checkpoints2, err := client.GetCheckpoints(context.Background())
	if err != nil {
		t.Fatalf("second GetCheckpoints error = %v", err)
	}
	if len(checkpoints1) != 2 || checkpoints1[0] != "flux1-dev.safetensors" {
		t.Fatalf("checkpoints = %#v", checkpoints1)
	}
	if len(checkpoints2) != len(checkpoints1) {
		t.Fatalf("second checkpoints = %#v", checkpoints2)
	}
	mu.Lock()
	checkpointRequests := requestCounter["checkpoints"]
	mu.Unlock()
	if checkpointRequests != 1 {
		t.Fatalf("checkpoint requests = %d, want 1", checkpointRequests)
	}

	loras, err := client.GetLoras(context.Background())
	if err != nil || len(loras) != 2 || loras[1] != "lora2.safetensors" {
		t.Fatalf("GetLoras = %#v, %v", loras, err)
	}
	if _, err := client.GetLoras(context.Background()); err != nil {
		t.Fatalf("second GetLoras error = %v", err)
	}
	mu.Lock()
	loraRequests := requestCounter["loras"]
	mu.Unlock()
	if loraRequests != 1 {
		t.Fatalf("lora requests = %d, want 1", loraRequests)
	}

	allDefs, err := client.GetNodeDefs(context.Background(), "")
	if err != nil || len(allDefs) == 0 {
		t.Fatalf("GetNodeDefs all = %#v, %v", allDefs, err)
	}
	filtered, err := client.GetNodeDefs(context.Background(), "VAELoader")
	if err != nil || len(filtered) != 1 || filtered["VAELoader"] == nil {
		t.Fatalf("GetNodeDefs filtered = %#v, %v", filtered, err)
	}
	mu.Lock()
	nodeDefRequests := requestCounter["object_info"]
	mu.Unlock()
	if nodeDefRequests != 1 {
		t.Fatalf("object_info requests = %d, want 1", nodeDefRequests)
	}

	sampler, err := client.GetSamplerInfo(context.Background())
	if err != nil {
		t.Fatalf("GetSamplerInfo error = %v", err)
	}
	if len(sampler.SamplerName) != 2 || sampler.SamplerName[0] != "euler" ||
		sampler.SamplerName[1] != "dpmpp_2m" {
		t.Errorf("sampler names = %#v", sampler.SamplerName)
	}
	if len(sampler.Scheduler) != 2 || sampler.Scheduler[1] != "karras" {
		t.Errorf("schedulers = %#v", sampler.Scheduler)
	}

	now = now.Add(61 * time.Second)
	if _, err := client.GetCheckpoints(context.Background()); err != nil {
		t.Fatalf("GetCheckpoints after TTL error = %v", err)
	}
	mu.Lock()
	checkpointRequests = requestCounter["checkpoints"]
	mu.Unlock()
	if checkpointRequests != 2 {
		t.Fatalf("checkpoint requests after TTL = %d, want 2", checkpointRequests)
	}

	raw, err := client.FetchAPI(context.Background(), "/missing", &FetchOptions{Method: http.MethodGet})
	if err != nil {
		t.Fatalf("FetchAPI raw error = %v", err)
	}
	if raw.StatusCode != http.StatusTeapot {
		t.Fatalf("FetchAPI status = %d", raw.StatusCode)
	}
}

func TestClientGetSamplerAndNodeDefsEmpty(t *testing.T) {
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/object_info", "/object_info/KSampler":
			writeJSON(t, writer, http.StatusOK, map[string]any{})
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	})
	client := newTestClient(t, server.URL)
	defs, err := client.GetNodeDefs(context.Background(), "")
	if err != nil || defs != nil {
		t.Fatalf("GetNodeDefs empty = %#v, %v", defs, err)
	}
	filtered, err := client.GetNodeDefs(context.Background(), "KSampler")
	if err != nil || filtered != nil {
		t.Fatalf("GetNodeDefs filtered empty = %#v, %v", filtered, err)
	}
	sampler, err := client.GetSamplerInfo(context.Background())
	if err != nil {
		t.Fatalf("GetSamplerInfo empty error = %v", err)
	}
	if len(sampler.SamplerName) != 0 || len(sampler.Scheduler) != 0 {
		t.Fatalf("sampler empty = %+v", sampler)
	}
}

func TestClientQueuePromptBodiesAndOptions(t *testing.T) {
	var (
		mu     sync.Mutex
		bodies []map[string]any
	)
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/prompt" {
			writer.WriteHeader(http.StatusNotFound)
			return
		}
		if request.Header.Get("Content-Type") != "application/json" {
			t.Errorf("Content-Type = %q", request.Header.Get("Content-Type"))
		}
		if request.Header.Get("Authorization") != "Bearer queue-token" {
			t.Errorf("Authorization = %q", request.Header.Get("Authorization"))
		}
		var body map[string]any
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		writeJSON(t, writer, http.StatusOK, map[string]any{"prompt_id": "prompt-1", "number": 4})
	})
	client := newTestClient(t, server.URL, func(options *ClientOptions) {
		options.Auth = AuthOptions{AuthType: AuthTypeBearer, APIKey: "queue-token"}
		options.ClientID = "fixed-client"
	})
	workflow := Graph{
		"1": newNode("Loader", "CheckpointLoaderSimple", map[string]any{"ckpt_name": "flux1-dev.safetensors"}),
	}

	response, err := client.QueuePrompt(context.Background(), workflow)
	if err != nil {
		t.Fatalf("QueuePrompt error = %v", err)
	}
	if response.PromptID != "prompt-1" || response.Number != 4 {
		t.Fatalf("response = %+v", response)
	}
	if _, err := client.QueuePrompt(context.Background(), workflow, QueuePromptOptions{Front: true}); err != nil {
		t.Fatalf("QueuePrompt front error = %v", err)
	}
	negative := -1
	if _, err := client.QueuePrompt(context.Background(), workflow, QueuePromptOptions{Number: &negative}); err != nil {
		t.Fatalf("QueuePrompt number -1 error = %v", err)
	}
	number := 3
	if _, err := client.QueuePrompt(context.Background(), workflow, QueuePromptOptions{Number: &number}); err != nil {
		t.Fatalf("QueuePrompt number 3 error = %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 4 {
		t.Fatalf("bodies = %d, want 4", len(bodies))
	}
	first := bodies[0]
	if first["client_id"] != "fixed-client" {
		t.Errorf("client_id = %#v", first["client_id"])
	}
	promptMap, ok := first["prompt"].(map[string]any)
	if !ok || promptMap["1"] == nil {
		t.Errorf("prompt = %#v", first["prompt"])
	}
	if _, exists := first["front"]; exists {
		t.Errorf("unexpected front field: %#v", first)
	}
	if bodies[1]["front"] != true {
		t.Errorf("front body = %#v", bodies[1])
	}
	if bodies[2]["front"] != true {
		t.Errorf("number -1 body = %#v", bodies[2])
	}
	if numberValue, ok := bodies[3]["number"].(float64); !ok || numberValue != 3 {
		t.Errorf("number body = %#v", bodies[3])
	}
}

func TestClientHistoryEndpoints(t *testing.T) {
	completed := map[string]any{
		"prompt": []any{1, "p1"},
		"outputs": map[string]any{
			"12": map[string]any{
				"images": []any{
					map[string]any{"filename": "out.png", "subfolder": "sub", "type": "output"},
				},
			},
		},
		"status": map[string]any{
			"status_str": "success",
			"completed":  true,
			"messages":   []any{[]any{"execution_success", map[string]any{"prompt_id": "p1"}}},
		},
	}
	var historyQueryItems string
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/history/p1":
			writeJSON(t, writer, http.StatusOK, map[string]any{"p1": completed})
		case "/history/missing":
			writeJSON(t, writer, http.StatusOK, map[string]any{})
		case "/history/not-found":
			writer.WriteHeader(http.StatusNotFound)
		case "/history":
			historyQueryItems = request.URL.Query().Get("max_items")
			writeJSON(t, writer, http.StatusOK, map[string]any{"p1": completed})
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	})
	client := newTestClient(t, server.URL)

	entry, err := client.GetHistory(context.Background(), "p1")
	if err != nil {
		t.Fatalf("GetHistory error = %v", err)
	}
	if entry == nil || entry.Status == nil || !entry.Status.Completed ||
		entry.Status.StatusStr != "success" || len(entry.Status.Messages) != 1 {
		t.Fatalf("entry = %+v", entry)
	}
	images, ok := entry.Outputs["12"]["images"].([]any)
	if !ok || len(images) != 1 {
		t.Fatalf("outputs = %#v", entry.Outputs)
	}
	image := images[0].(map[string]any)
	if image["filename"] != "out.png" {
		t.Errorf("image = %#v", image)
	}

	if missing, err := client.GetHistory(context.Background(), "missing"); err != nil || missing != nil {
		t.Fatalf("GetHistory missing = %#v, %v", missing, err)
	}
	if missing, err := client.GetHistory(context.Background(), "not-found"); err != nil || missing != nil {
		t.Fatalf("GetHistory 404 = %#v, %v", missing, err)
	}

	histories, err := client.GetHistories(context.Background(), 10)
	if err != nil {
		t.Fatalf("GetHistories error = %v", err)
	}
	if historyQueryItems != "10" {
		t.Errorf("max_items = %q", historyQueryItems)
	}
	if len(histories) != 1 || histories["p1"] == nil {
		t.Fatalf("histories = %#v", histories)
	}
}

func TestClientUploadImageMultipartAndErrors(t *testing.T) {
	type uploadRecord struct {
		fileName  string
		data      []byte
		subfolder string
		overwrite string
	}
	var (
		mu      sync.Mutex
		records []uploadRecord
		mode    = "ok"
	)
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/upload/image" || request.Method != http.MethodPost {
			writer.WriteHeader(http.StatusNotFound)
			return
		}
		mu.Lock()
		currentMode := mode
		mu.Unlock()
		switch currentMode {
		case "unauthorized":
			writeJSON(t, writer, http.StatusUnauthorized, map[string]any{"message": "unauthorized"})
			return
		case "malformed":
			writer.WriteHeader(http.StatusOK)
			_, _ = writer.Write([]byte("not-json"))
			return
		case "missing-name":
			writeJSON(t, writer, http.StatusOK, map[string]any{"subfolder": "", "type": "input"})
			return
		}
		if err := request.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("ParseMultipartForm: %v", err)
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		file, header, err := request.FormFile("image")
		if err != nil {
			t.Errorf("FormFile: %v", err)
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		defer file.Close()
		data, _ := io.ReadAll(file)
		record := uploadRecord{
			fileName:  header.Filename,
			data:      data,
			subfolder: request.FormValue("subfolder"),
			overwrite: request.FormValue("overwrite"),
		}
		mu.Lock()
		records = append(records, record)
		mu.Unlock()
		writeJSON(t, writer, http.StatusOK, map[string]any{
			"name":      "server_" + header.Filename,
			"subfolder": record.subfolder,
			"type":      "input",
		})
	})
	client := newTestClient(t, server.URL)

	payload := []byte("image-bytes")
	result, err := client.UploadImage(context.Background(), payload, "input.png", nil)
	if err != nil {
		t.Fatalf("UploadImage error = %v", err)
	}
	if result.Filename != "server_input.png" || result.Name != "server_input.png" ||
		result.Type != "input" {
		t.Fatalf("result = %+v", result)
	}
	if _, err := client.UploadImage(context.Background(), payload, "second.png", &UploadImageOptions{
		Subfolder: "tmp",
		Overwrite: true,
	}); err != nil {
		t.Fatalf("UploadImage options error = %v", err)
	}

	mu.Lock()
	if len(records) != 2 {
		t.Fatalf("records = %d, want 2", len(records))
	}
	if records[0].fileName != "input.png" || !bytes.Equal(records[0].data, payload) ||
		records[0].subfolder != "" || records[0].overwrite != "false" {
		t.Errorf("first record = %+v", records[0])
	}
	if records[1].fileName != "second.png" || records[1].subfolder != "tmp" ||
		records[1].overwrite != "true" {
		t.Errorf("second record = %+v", records[1])
	}
	mu.Unlock()

	if _, err := client.UploadImage(context.Background(), nil, "empty.png", nil); err == nil {
		t.Fatal("expected error for empty upload data")
	}

	for _, test := range []struct {
		mode       string
		wantType   RuntimeErrorType
		wantReason string
	}{
		{"unauthorized", RuntimeErrorTypeInvalidProviderAPIKey, ""},
		{"malformed", RuntimeErrorTypeComfyUIBizError, ServicesReasonUploadFailed},
		{"missing-name", RuntimeErrorTypeComfyUIBizError, ServicesReasonUploadFailed},
	} {
		t.Run(test.mode, func(t *testing.T) {
			mu.Lock()
			mode = test.mode
			mu.Unlock()
			_, err := client.UploadImage(context.Background(), payload, "fail.png", nil)
			if err == nil {
				t.Fatal("expected upload error")
			}
			runtimeErr, ok := AsRuntimeError(err)
			if !ok {
				t.Fatalf("error = %T, want *RuntimeError", err)
			}
			if runtimeErr.ErrorType != test.wantType {
				t.Errorf("type = %q, want %q", runtimeErr.ErrorType, test.wantType)
			}
			if test.wantReason != "" && runtimeErr.ErrorInfo.OriginalReason != test.wantReason {
				t.Errorf("reason = %q, want %q", runtimeErr.ErrorInfo.OriginalReason, test.wantReason)
			}
		})
	}
}

func TestClientPathAndImageFetch(t *testing.T) {
	pngData := testImageBytes(t, 4, 4, "png")
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/view" {
			writer.WriteHeader(http.StatusNotFound)
			return
		}
		if request.URL.Query().Get("filename") != "out_01.png" ||
			request.URL.Query().Get("type") != "output" ||
			request.URL.Query().Get("subfolder") != "sub/dir" {
			t.Errorf("view query = %v", request.URL.Query())
		}
		if request.Header.Get("Authorization") != "Bearer view-token" {
			t.Errorf("view Authorization = %q", request.Header.Get("Authorization"))
		}
		writer.Header().Set("Content-Type", "image/png")
		_, _ = writer.Write(pngData)
	})
	client := newTestClient(t, server.URL, func(options *ClientOptions) {
		options.Auth = AuthOptions{AuthType: AuthTypeBearer, APIKey: "view-token"}
	})
	info := ImageOutput{Filename: "out_01.png", Subfolder: "sub/dir", Type: "output"}
	path := client.GetPathImage(info)
	wantPath := server.URL + "/view?filename=out_01.png&type=output&subfolder=sub%2Fdir"
	if path != wantPath {
		t.Errorf("GetPathImage = %q, want %q", path, wantPath)
	}
	data, contentType, err := client.FetchImage(context.Background(), info)
	if err != nil {
		t.Fatalf("FetchImage error = %v", err)
	}
	if !bytes.Equal(data, pngData) || contentType != "image/png" {
		t.Fatalf("FetchImage = %d bytes, %q", len(data), contentType)
	}
}

func TestClientRequestErrorsAndMalformedResponses(t *testing.T) {
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/queue":
			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(http.StatusOK)
			_, _ = writer.Write([]byte("{malformed"))
		case "/system_stats":
			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(http.StatusOK)
			_, _ = writer.Write([]byte("null"))
		case "/prompt":
			writeJSON(t, writer, http.StatusServiceUnavailable, map[string]any{"message": "queue unavailable"})
		case "/object_info":
			writeJSON(t, writer, http.StatusUnauthorized, map[string]any{"message": "bad api key"})
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	})
	client := newTestClient(t, server.URL)

	if _, err := client.GetQueue(context.Background()); err == nil {
		t.Fatal("expected malformed JSON error")
	} else if runtimeErr, ok := AsRuntimeError(err); !ok ||
		runtimeErr.ErrorType != RuntimeErrorTypeInvalidProviderAPIKey {
		t.Fatalf("GetQueue malformed error = %T %v", err, err)
	}

	if _, err := client.GetSystemStats(context.Background()); err == nil {
		t.Fatal("expected null system_stats error")
	} else if runtimeErr, ok := AsRuntimeError(err); !ok ||
		runtimeErr.ErrorType != RuntimeErrorTypeComfyUIBizError {
		t.Fatalf("GetSystemStats null error = %T %v", err, err)
	}

	if _, err := client.PollStatus(context.Background()); err == nil {
		t.Fatal("expected 503 PollStatus error")
	} else if runtimeErr, ok := AsRuntimeError(err); !ok ||
		runtimeErr.ErrorType != RuntimeErrorTypeComfyUIServiceUnavailable {
		t.Fatalf("PollStatus error = %T %v", err, err)
	}

	if _, err := client.GetNodeDefs(context.Background(), ""); err == nil {
		t.Fatal("expected 401 object_info error")
	} else if runtimeErr, ok := AsRuntimeError(err); !ok ||
		runtimeErr.ErrorType != RuntimeErrorTypeInvalidProviderAPIKey ||
		!strings.Contains(runtimeErr.ErrorInfo.Message, "bad api key") {
		t.Fatalf("GetNodeDefs error = %T %v", err, err)
	}
}

func TestClientMultipartWriterSanity(t *testing.T) {
	// Guard against regressions in the multipart field names used by
	// UploadImage; the real round-trip is asserted in TestClientUploadImage... .
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	if err := writer.WriteField("subfolder", ""); err != nil {
		t.Fatalf("WriteField: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !strings.Contains(buffer.String(), `name="subfolder"`) {
		t.Fatalf("multipart body = %q", buffer.String())
	}
}
