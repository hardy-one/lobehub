package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

type comfyUITestUpload struct {
	fileName string
	data     []byte
}

type comfyUITestState struct {
	mu sync.Mutex

	checkpoints []string

	systemStatsStatus int
	systemStatsBody   string
	promptStatus      int
	promptErrorBody   string
	pendingPolls      int
	historyStatus     int
	historyErrorBody  string
	executionError    string
	outputs           map[string]any
	outputImage       []byte
	viewStatus        int
	uploadStatus      int

	systemStatsCalls   int
	systemStatsAuth    []string
	systemStatsHeaders []http.Header
	promptCalls        int
	promptBody         map[string]any
	promptAuth         string
	promptHeaders      http.Header
	historyCalls       int
	viewCalls          int
	viewAuth           string
	viewHeaders        http.Header
	uploadCalls        int
	uploads            []comfyUITestUpload
	uploadHeaders      []http.Header
}

type comfyUITestHarness struct {
	state  *comfyUITestState
	server *httptest.Server
	url    string
}

func comfyUITestPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	state := uint32(width*65537 + height*257 + 1)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			state = state*1664525 + 1013904223
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(state),
				G: uint8(state >> 8),
				B: uint8(state >> 16),
				A: 255,
			})
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		t.Fatalf("encode test PNG: %v", err)
	}
	return buffer.Bytes()
}

func comfyUITestOutputs(fileName string) map[string]any {
	return map[string]any{
		"8": map[string]any{
			"images": []any{
				map[string]any{
					"filename":  fileName,
					"subfolder": "",
					"type":      "output",
				},
			},
		},
	}
}

func comfyUITestNodeDefs(checkpoints []string) map[string]any {
	ckpts := make([]any, len(checkpoints))
	for index, name := range checkpoints {
		ckpts[index] = name
	}
	return map[string]any{
		"CheckpointLoaderSimple": map[string]any{
			"input": map[string]any{
				"required": map[string]any{"ckpt_name": []any{ckpts}},
			},
		},
		"VAELoader": map[string]any{
			"input": map[string]any{
				"required": map[string]any{
					"vae_name": []any{[]any{"ae.safetensors"}},
				},
			},
		},
		"CLIPLoader": map[string]any{
			"input": map[string]any{
				"required": map[string]any{
					"clip_name": []any{[]any{"clip_l.safetensors", "t5xxl_fp16.safetensors"}},
				},
			},
		},
	}
}

func writeComfyUITestJSON(t *testing.T, writer http.ResponseWriter, status int, payload any) {
	t.Helper()
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	switch typed := payload.(type) {
	case string:
		_, _ = io.WriteString(writer, typed)
	case []byte:
		_, _ = writer.Write(typed)
	default:
		if err := json.NewEncoder(writer).Encode(payload); err != nil {
			t.Errorf("encode comfyui test response: %v", err)
		}
	}
}

func newComfyUITestHarness(
	t *testing.T,
	adjust func(*comfyUITestState),
) *comfyUITestHarness {
	t.Helper()
	state := &comfyUITestState{
		checkpoints: []string{
			"flux1-schnell.safetensors",
			"flux1-kontext-dev.safetensors",
		},
		outputs:     comfyUITestOutputs("out_00001.png"),
		outputImage: comfyUITestPNG(t, 16, 12),
	}
	if adjust != nil {
		adjust(state)
	}
	if state.outputs == nil {
		state.outputs = comfyUITestOutputs("out_00001.png")
	}
	if state.outputImage == nil {
		state.outputImage = comfyUITestPNG(t, 16, 12)
	}

	harness := &comfyUITestHarness{state: state}
	harness.server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch {
		case request.URL.Path == "/system_stats":
			state.mu.Lock()
			state.systemStatsCalls++
			state.systemStatsAuth = append(state.systemStatsAuth, request.Header.Get("Authorization"))
			state.systemStatsHeaders = append(state.systemStatsHeaders, request.Header.Clone())
			status := state.systemStatsStatus
			body := state.systemStatsBody
			state.mu.Unlock()
			if status != 0 && status != http.StatusOK {
				writeComfyUITestJSON(t, writer, status, body)
				return
			}
			if body != "" {
				writeComfyUITestJSON(t, writer, http.StatusOK, body)
				return
			}
			writeComfyUITestJSON(t, writer, http.StatusOK, map[string]any{
				"system": map[string]any{"os": "linux"},
			})

		case request.URL.Path == "/object_info":
			state.mu.Lock()
			defs := comfyUITestNodeDefs(append([]string(nil), state.checkpoints...))
			state.mu.Unlock()
			writeComfyUITestJSON(t, writer, http.StatusOK, defs)

		case strings.HasPrefix(request.URL.Path, "/object_info/"):
			nodeName := strings.TrimPrefix(request.URL.Path, "/object_info/")
			state.mu.Lock()
			defs := comfyUITestNodeDefs(append([]string(nil), state.checkpoints...))
			state.mu.Unlock()
			writeComfyUITestJSON(t, writer, http.StatusOK, map[string]any{
				nodeName: defs[nodeName],
			})

		case request.URL.Path == "/prompt" && request.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(request.Body).Decode(&body)
			state.mu.Lock()
			state.promptCalls++
			state.promptBody = body
			state.promptAuth = request.Header.Get("Authorization")
			state.promptHeaders = request.Header.Clone()
			status := state.promptStatus
			errorBody := state.promptErrorBody
			state.mu.Unlock()
			if status != 0 && status != http.StatusOK {
				writeComfyUITestJSON(t, writer, status, errorBody)
				return
			}
			writeComfyUITestJSON(t, writer, http.StatusOK, map[string]any{
				"prompt_id": "prompt-1",
				"number":    1,
			})

		case strings.HasPrefix(request.URL.Path, "/history/"):
			state.mu.Lock()
			state.historyCalls++
			call := state.historyCalls
			pending := state.pendingPolls
			status := state.historyStatus
			errorBody := state.historyErrorBody
			executionError := state.executionError
			outputs := state.outputs
			state.mu.Unlock()
			if status != 0 && status != http.StatusOK {
				writeComfyUITestJSON(t, writer, status, errorBody)
				return
			}
			if call <= pending {
				writeComfyUITestJSON(t, writer, http.StatusOK, map[string]any{})
				return
			}
			if executionError != "" {
				writeComfyUITestJSON(t, writer, http.StatusOK, map[string]any{
					"prompt-1": map[string]any{
						"status": map[string]any{
							"status_str": "error",
							"completed":  false,
							"messages": []any{
								[]any{"execution_error", map[string]any{
									"prompt_id":         "prompt-1",
									"node_id":           "6",
									"node_type":         "KSampler",
									"exception_message": executionError,
								}},
							},
						},
					},
				})
				return
			}
			writeComfyUITestJSON(t, writer, http.StatusOK, map[string]any{
				"prompt-1": map[string]any{
					"outputs": outputs,
					"status": map[string]any{
						"status_str": "success",
						"completed":  true,
					},
				},
			})

		case request.URL.Path == "/view":
			state.mu.Lock()
			state.viewCalls++
			state.viewAuth = request.Header.Get("Authorization")
			state.viewHeaders = request.Header.Clone()
			status := state.viewStatus
			imageData := state.outputImage
			state.mu.Unlock()
			if status != 0 && status != http.StatusOK {
				writer.WriteHeader(status)
				return
			}
			writer.Header().Set("Content-Type", "image/png")
			_, _ = writer.Write(imageData)

		case request.URL.Path == "/upload/image" && request.Method == http.MethodPost:
			state.mu.Lock()
			state.uploadCalls++
			state.uploadHeaders = append(state.uploadHeaders, request.Header.Clone())
			status := state.uploadStatus
			state.mu.Unlock()
			if status != 0 && status != http.StatusOK {
				writeComfyUITestJSON(t, writer, status, `{"message":"upload rejected"}`)
				return
			}
			if err := request.ParseMultipartForm(32 << 20); err != nil {
				writeComfyUITestJSON(t, writer, http.StatusBadRequest, `{"message":"bad form"}`)
				return
			}
			file, header, err := request.FormFile("image")
			if err != nil {
				writeComfyUITestJSON(t, writer, http.StatusBadRequest, `{"message":"missing image"}`)
				return
			}
			data, _ := io.ReadAll(file)
			_ = file.Close()
			state.mu.Lock()
			state.uploads = append(state.uploads, comfyUITestUpload{
				fileName: header.Filename,
				data:     data,
			})
			state.mu.Unlock()
			writeComfyUITestJSON(t, writer, http.StatusOK, map[string]any{
				"name":      "uploaded_ref.png",
				"subfolder": "",
				"type":      "input",
			})

		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(harness.server.Close)
	harness.url = harness.server.URL
	return harness
}

func comfyUITestGraphNode(t *testing.T, body map[string]any, nodeID string) map[string]any {
	t.Helper()
	graph, ok := body["prompt"].(map[string]any)
	if !ok {
		t.Fatalf("prompt body missing graph: %#v", body)
	}
	node, ok := graph[nodeID].(map[string]any)
	if !ok {
		t.Fatalf("graph node %q missing: %#v", nodeID, graph)
	}
	inputs, ok := node["inputs"].(map[string]any)
	if !ok {
		t.Fatalf("graph node %q missing inputs: %#v", nodeID, node)
	}
	return inputs
}

func comfyUITestBaseRequest(baseURL string, params app.ImageParams) app.CreateImageRequest {
	return app.CreateImageRequest{
		Provider:    "comfyui",
		Model:       "flux-schnell",
		Credentials: model.Credential{BaseURL: baseURL, AuthType: "none"},
		Params:      params,
	}
}

func TestComfyUIImageGeneratorEndToEndTextToImage(t *testing.T) {
	harness := newComfyUITestHarness(t, func(state *comfyUITestState) {
		state.pendingPolls = 2
	})
	exporter, tracer := newSpanRecorder(t)
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{Tracer: tracer})

	req := comfyUITestBaseRequest(harness.url+"/", app.ImageParams{
		Prompt:      "a red cube on a table",
		Width:       intPtr(768),
		Height:      intPtr(512),
		Steps:       intPtr(12),
		CFG:         float64Ptr(2.5),
		Seed:        int64PtrValue(42),
		SamplerName: stringPtr("euler"),
		Scheduler:   stringPtr("simple"),
		AspectRatio: stringPtr("3:2"),
		Quality:     stringPtr("high"),
	})
	req.Model = "comfyui/flux-schnell"

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := generator.CreateImage(ctx, req)
	if err != nil {
		t.Fatalf("CreateImage error = %v", err)
	}

	wantURL := harness.url + "/view?filename=out_00001.png&type=output&subfolder="
	if result.ImageURL != wantURL {
		t.Fatalf("ImageURL = %q, want %q", result.ImageURL, wantURL)
	}
	if result.Width != 16 || result.Height != 12 {
		t.Fatalf("dimensions = %dx%d, want 16x12", result.Width, result.Height)
	}
	if result.ModelUsage != nil {
		t.Fatalf("ModelUsage = %+v, want nil", result.ModelUsage)
	}
	if len(result.Layers) != 0 {
		t.Fatalf("Layers = %+v, want none", result.Layers)
	}

	harness.state.mu.Lock()
	defer harness.state.mu.Unlock()
	if harness.state.systemStatsCalls != 1 || harness.state.promptCalls != 1 ||
		harness.state.viewCalls != 1 {
		t.Fatalf(
			"calls system_stats=%d prompt=%d view=%d, want 1/1/1",
			harness.state.systemStatsCalls,
			harness.state.promptCalls,
			harness.state.viewCalls,
		)
	}
	if harness.state.historyCalls != 3 {
		t.Fatalf("history calls = %d, want 3 (2 pending + completed)", harness.state.historyCalls)
	}
	if harness.state.systemStatsAuth[0] != "" || harness.state.promptAuth != "" ||
		harness.state.viewAuth != "" {
		t.Fatalf("auth none sent Authorization header")
	}
	if got := harness.state.systemStatsHeaders[0].Get("traceparent"); !strings.HasPrefix(got, "00-") {
		t.Fatalf("traceparent = %q", got)
	}
	if got := harness.state.promptHeaders.Get("traceparent"); !strings.HasPrefix(got, "00-") {
		t.Fatalf("prompt traceparent = %q", got)
	}
	if got := harness.state.viewHeaders.Get("traceparent"); !strings.HasPrefix(got, "00-") {
		t.Fatalf("view traceparent = %q", got)
	}

	body := harness.state.promptBody
	if body["client_id"] == "" {
		t.Fatalf("prompt client_id missing: %#v", body)
	}
	unet := comfyUITestGraphNode(t, body, "2")
	if unet["unet_name"] != "flux1-schnell.safetensors" {
		t.Fatalf("unet_name = %#v", unet["unet_name"])
	}
	clip := comfyUITestGraphNode(t, body, "4")
	if !strings.Contains(fmt.Sprint(clip["clip_l"]), "red cube") ||
		!strings.Contains(fmt.Sprint(clip["t5xxl"]), "red cube") {
		t.Fatalf("prompt split = %#v", clip)
	}
	if _, exists := clip["aspect_ratio"]; exists {
		t.Fatalf("aspectRatio must not be injected into the baseline workflow: %#v", clip)
	}
	latent := comfyUITestGraphNode(t, body, "5")
	if latent["width"] != float64(768) || latent["height"] != float64(512) {
		t.Fatalf("latent dimensions = %#v", latent)
	}
	ksampler := comfyUITestGraphNode(t, body, "6")
	if ksampler["steps"] != float64(12) || ksampler["cfg"] != 2.5 ||
		ksampler["seed"] != float64(42) || ksampler["sampler_name"] != "euler" ||
		ksampler["scheduler"] != "simple" {
		t.Fatalf("ksampler inputs = %#v", ksampler)
	}

	spans := exporter.snapshot()
	if len(spans) != 1 {
		t.Fatalf("spans = %d, want 1", len(spans))
	}
	attributes := map[string]string{}
	for _, attr := range spans[0].Attributes() {
		attributes[string(attr.Key)] = fmt.Sprint(attr.Value.AsInterface())
	}
	if attributes["provider"] != "comfyui" || attributes["model"] != "comfyui/flux-schnell" ||
		attributes["protocol"] != "adapter" || attributes["comfyui.auth_type"] != "none" {
		t.Fatalf("span attributes = %#v", attributes)
	}
}

func TestComfyUIImageGeneratorWorkflowParamsAndExtraFields(t *testing.T) {
	harness := newComfyUITestHarness(t, nil)
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})

	req := comfyUITestBaseRequest(harness.url, app.ImageParams{
		Prompt:         "a cat",
		NegativePrompt: stringPtr("blurry"),
		Extra: map[string]any{
			"cfgScale": 3.5,
		},
		Size:           stringPtr("1024x1024"),
		OutputFormat:   stringPtr("gif"),
		ImageTask:      stringPtr("generate"),
		Watermark:      boolPtr(true),
		N:              intPtr(2),
		ResponseFormat: stringPtr("b64_json"),
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := generator.CreateImage(ctx, req); err != nil {
		t.Fatalf("CreateImage error = %v", err)
	}

	harness.state.mu.Lock()
	defer harness.state.mu.Unlock()
	ksampler := comfyUITestGraphNode(t, harness.state.promptBody, "6")
	if ksampler["cfg"] != 3.5 {
		t.Fatalf("cfgScale fallback cfg = %#v, want 3.5", ksampler["cfg"])
	}
	if _, ok := ksampler["seed"].(float64); !ok {
		t.Fatalf("auto seed missing: %#v", ksampler["seed"])
	}
	if _, exists := ksampler["sampler_name"]; exists {
		t.Fatalf("unset samplerName unexpectedly present: %#v", ksampler)
	}
	latent := comfyUITestGraphNode(t, harness.state.promptBody, "5")
	if _, exists := latent["width"]; exists {
		t.Fatalf("unset width unexpectedly present: %#v", latent)
	}
	if _, exists := latent["height"]; exists {
		t.Fatalf("unset height unexpectedly present: %#v", latent)
	}
}

func TestComfyUIImageGeneratorReferenceImageUpload(t *testing.T) {
	reference := comfyUITestPNG(t, 512, 512)
	var (
		referenceAuth        atomic.Value
		referenceExtraHeader atomic.Value
		referenceCalls       atomic.Int64
	)
	referenceServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		referenceCalls.Add(1)
		referenceAuth.Store(request.Header.Get("Authorization"))
		referenceExtraHeader.Store(request.Header.Get("X-Caller-Tag"))
		writer.Header().Set("Content-Type", "image/png")
		_, _ = writer.Write(reference)
	}))
	t.Cleanup(referenceServer.Close)

	harness := newComfyUITestHarness(t, func(state *comfyUITestState) {
		state.checkpoints = []string{"flux1-kontext-dev.safetensors"}
	})
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})

	req := app.CreateImageRequest{
		Provider: "comfyui",
		Model:    "flux-kontext-dev",
		Credentials: model.Credential{
			BaseURL:  harness.url,
			AuthType: "bearer",
			APIKey:   "comfy-upload-secret-123",
		},
		Params: app.ImageParams{
			Prompt:    "make it blue",
			ImageURLs: []string{referenceServer.URL + "/ref.png", "keep-me.png"},
			Strength:  float64Ptr(0.65),
			Steps:     intPtr(20),
			CFG:       float64Ptr(3.5),
			Seed:      int64PtrValue(7),
		},
		ExtraHeaders: map[string]string{
			"X-Caller-Tag": "caller-extra-value",
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := generator.CreateImage(ctx, req)
	if err != nil {
		t.Fatalf("CreateImage error = %v", err)
	}
	if result.ImageURL != harness.url+"/view?filename=out_00001.png&type=output&subfolder=" {
		t.Fatalf("ImageURL = %q", result.ImageURL)
	}
	if auth, _ := referenceAuth.Load().(string); auth != "" {
		t.Fatalf("reference fetch leaked Authorization: %q", auth)
	}
	if referenceCalls.Load() != 1 {
		t.Fatalf("reference fetch calls = %d, want 1", referenceCalls.Load())
	}
	if got, _ := referenceExtraHeader.Load().(string); got != "" {
		t.Fatalf("reference fetch leaked extra header: %q", got)
	}

	harness.state.mu.Lock()
	defer harness.state.mu.Unlock()
	if harness.state.uploadCalls != 1 || len(harness.state.uploads) != 1 {
		t.Fatalf("upload calls = %d, uploads = %d", harness.state.uploadCalls, len(harness.state.uploads))
	}
	upload := harness.state.uploads[0]
	if !strings.HasPrefix(upload.fileName, "LobeChat_img2img_") ||
		!strings.HasSuffix(upload.fileName, ".png") {
		t.Fatalf("upload filename = %q", upload.fileName)
	}
	if _, err := png.Decode(bytes.NewReader(upload.data)); err != nil {
		t.Fatalf("uploaded reference is not PNG: %v", err)
	}
	wantBearer := "Bearer comfy-upload-secret-123"
	if harness.state.systemStatsAuth[0] != wantBearer ||
		harness.state.promptAuth != wantBearer ||
		harness.state.viewAuth != wantBearer {
		t.Fatalf(
			"comfy auth system_stats=%q prompt=%q view=%q",
			harness.state.systemStatsAuth[0],
			harness.state.promptAuth,
			harness.state.viewAuth,
		)
	}
	if got := harness.state.promptHeaders.Get("X-Caller-Tag"); got != "caller-extra-value" {
		t.Fatalf("ComfyUI prompt missing caller extra header: %q", got)
	}
	if got := harness.state.viewHeaders.Get("X-Caller-Tag"); got != "caller-extra-value" {
		t.Fatalf("ComfyUI view missing caller extra header: %q", got)
	}

	body := harness.state.promptBody
	loadImage := comfyUITestGraphNode(t, body, "img_load")
	if loadImage["image"] != "uploaded_ref.png" {
		t.Fatalf("img_load.image = %#v", loadImage["image"])
	}
	scheduler := comfyUITestGraphNode(t, body, "9")
	if scheduler["denoise"] != 0.65 || scheduler["steps"] != float64(20) {
		t.Fatalf("scheduler inputs = %#v", scheduler)
	}
	guider := comfyUITestGraphNode(t, body, "6")
	if guider["guidance"] != 3.5 {
		t.Fatalf("guidance = %#v", guider["guidance"])
	}
	noise := comfyUITestGraphNode(t, body, "13")
	if noise["noise_seed"] != float64(7) {
		t.Fatalf("noise_seed = %#v", noise["noise_seed"])
	}
}

func TestComfyUIImageGeneratorReferenceImageForms(t *testing.T) {
	reference := comfyUITestPNG(t, 512, 512)
	referenceServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "image/png")
		_, _ = writer.Write(reference)
	}))
	t.Cleanup(referenceServer.Close)

	t.Run("imageUrl pointer", func(t *testing.T) {
		harness := newComfyUITestHarness(t, func(state *comfyUITestState) {
			state.checkpoints = []string{"flux1-kontext-dev.safetensors"}
		})
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := comfyUITestBaseRequest(harness.url, app.ImageParams{
			Prompt:   "edit",
			ImageURL: stringPtr(referenceServer.URL + "/ref.png"),
		})
		req.Model = "flux-kontext-dev"
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("CreateImage error = %v", err)
		}
		harness.state.mu.Lock()
		defer harness.state.mu.Unlock()
		if harness.state.uploadCalls != 1 {
			t.Fatalf("upload calls = %d", harness.state.uploadCalls)
		}
		loadImage := comfyUITestGraphNode(t, harness.state.promptBody, "img_load")
		if loadImage["image"] != "uploaded_ref.png" {
			t.Fatalf("img_load.image = %#v", loadImage["image"])
		}
	})

	t.Run("existing ComfyUI filename is not fetched", func(t *testing.T) {
		harness := newComfyUITestHarness(t, func(state *comfyUITestState) {
			state.checkpoints = []string{"flux1-kontext-dev.safetensors"}
		})
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := comfyUITestBaseRequest(harness.url, app.ImageParams{
			Prompt:   "edit",
			ImageURL: stringPtr("already_uploaded.png"),
		})
		req.Model = "flux-kontext-dev"
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("CreateImage error = %v", err)
		}
		harness.state.mu.Lock()
		defer harness.state.mu.Unlock()
		if harness.state.uploadCalls != 0 {
			t.Fatalf("upload calls = %d, want 0", harness.state.uploadCalls)
		}
		loadImage := comfyUITestGraphNode(t, harness.state.promptBody, "img_load")
		if loadImage["image"] != "already_uploaded.png" {
			t.Fatalf("img_load.image = %#v", loadImage["image"])
		}
	})
}

func TestComfyUIImageGeneratorAuthModesAndExtraHeaders(t *testing.T) {
	const (
		bearerKey    = "comfy-bearer-secret-123"
		basicUser    = "comfy-user"
		basicPass    = "comfy-basic-secret-456"
		customSecret = "custom-auth-secret-789"
	)
	tests := []struct {
		name      string
		cred      model.Credential
		extra     map[string]string
		wantAuth  string
		wantHook  string
		wantValue string
	}{
		{
			name:     "auth none",
			cred:     model.Credential{AuthType: "none"},
			wantAuth: "",
		},
		{
			name:     "auth bearer",
			cred:     model.Credential{AuthType: "bearer", APIKey: bearerKey},
			wantAuth: "Bearer " + bearerKey,
		},
		{
			name: "auth basic",
			cred: model.Credential{
				AuthType: "basic",
				Username: basicUser,
				Password: basicPass,
			},
			wantAuth: "Basic " + base64.StdEncoding.EncodeToString([]byte(basicUser+":"+basicPass)),
		},
		{
			name: "auth custom",
			cred: model.Credential{
				AuthType:      "custom",
				CustomHeaders: map[string]string{"X-Comfy-Auth": customSecret},
			},
			wantHook:  "X-Comfy-Auth",
			wantValue: customSecret,
		},
		{
			name: "caller extra header",
			cred: model.Credential{AuthType: "none"},
			extra: map[string]string{
				"X-Caller-Tag": "caller-value",
			},
			wantHook:  "X-Caller-Tag",
			wantValue: "caller-value",
		},
		{
			name: "unknown auth type behaves as none",
			cred: model.Credential{AuthType: "digest", APIKey: bearerKey},
			// matching the baseline switch fallthrough: no auth header
			wantAuth: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			harness := newComfyUITestHarness(t, nil)
			generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
			req := comfyUITestBaseRequest(harness.url, app.ImageParams{Prompt: "p"})
			req.Credentials = tc.cred
			req.Credentials.BaseURL = harness.url
			req.ExtraHeaders = tc.extra

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := generator.CreateImage(ctx, req); err != nil {
				t.Fatalf("CreateImage error = %v", err)
			}
			harness.state.mu.Lock()
			defer harness.state.mu.Unlock()
			if tc.wantAuth != "" {
				for label, got := range map[string]string{
					"system_stats": harness.state.systemStatsAuth[0],
					"prompt":       harness.state.promptAuth,
					"view":         harness.state.viewAuth,
				} {
					if got != tc.wantAuth {
						t.Fatalf("%s Authorization = %q, want %q", label, got, tc.wantAuth)
					}
				}
			} else if harness.state.promptAuth != "" {
				t.Fatalf("unexpected Authorization = %q", harness.state.promptAuth)
			}
			if tc.wantHook != "" {
				for label, headers := range map[string]http.Header{
					"system_stats": harness.state.systemStatsHeaders[0],
					"prompt":       harness.state.promptHeaders,
					"view":         harness.state.viewHeaders,
				} {
					if got := headers.Get(tc.wantHook); got != tc.wantValue {
						t.Fatalf("%s %s = %q, want %q", label, tc.wantHook, got, tc.wantValue)
					}
				}
			}
		})
	}
}

func TestComfyUIImageGeneratorAuthValidation(t *testing.T) {
	harness := newComfyUITestHarness(t, nil)
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})

	tests := []struct {
		name string
		cred model.Credential
		kind app.ErrorKind
		want string
	}{
		{
			name: "basic missing password",
			cred: model.Credential{AuthType: "basic", Username: "user"},
			kind: app.ErrorKindCredentialsMissing,
			want: "Basic authentication requires username and " + "password",
		},
		{
			name: "bearer missing apiKey",
			cred: model.Credential{AuthType: "bearer"},
			kind: app.ErrorKindCredentialsMissing,
			want: "Bearer token authentication requires API key",
		},
		{
			name: "custom missing headers",
			cred: model.Credential{AuthType: "custom"},
			kind: app.ErrorKindInvalidInput,
			want: "Custom authentication requires custom headers",
		},
		{
			name: "custom invalid header name",
			cred: model.Credential{
				AuthType:      "custom",
				CustomHeaders: map[string]string{"Bad Name": "value"},
			},
			kind: app.ErrorKindInvalidInput,
			want: "invalid ComfyUI custom header",
		},
		{
			name: "custom invalid header value",
			cred: model.Credential{
				AuthType:      "custom",
				CustomHeaders: map[string]string{"X-Auth": "bad\r\nvalue"},
			},
			kind: app.ErrorKindInvalidInput,
			want: "invalid ComfyUI custom header",
		},
		{
			name: "custom too many headers",
			cred: model.Credential{
				AuthType:      "custom",
				CustomHeaders: comfyUIManyHeaders(65),
			},
			kind: app.ErrorKindInvalidInput,
			want: "custom headers exceed",
		},
		{
			name: "custom oversized headers",
			cred: model.Credential{
				AuthType: "custom",
				CustomHeaders: map[string]string{
					"X-Big": strings.Repeat("a", (16<<10)+1),
				},
			},
			kind: app.ErrorKindInvalidInput,
			want: "custom headers exceed",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := comfyUITestBaseRequest(harness.url, app.ImageParams{Prompt: "p"})
			req.Credentials = tc.cred
			req.Credentials.BaseURL = harness.url
			_, err := generator.CreateImage(context.Background(), req)
			typed := requireErrorKind(t, err, tc.kind)
			if !strings.Contains(typed.Message, tc.want) {
				t.Fatalf("message = %q, want substring %q", typed.Message, tc.want)
			}
		})
	}

	t.Run("invalid extra header is rejected", func(t *testing.T) {
		req := comfyUITestBaseRequest(harness.url, app.ImageParams{Prompt: "p"})
		req.ExtraHeaders = map[string]string{"Bad Header": "value"}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "invalid extra header") {
			t.Fatalf("message = %q", typed.Message)
		}
	})

	harness.state.mu.Lock()
	defer harness.state.mu.Unlock()
	if harness.state.systemStatsCalls != 0 || harness.state.promptCalls != 0 {
		t.Fatalf("invalid auth made requests: system_stats=%d prompt=%d",
			harness.state.systemStatsCalls, harness.state.promptCalls)
	}
}

func comfyUIManyHeaders(count int) map[string]string {
	headers := make(map[string]string, count)
	for index := 0; index < count; index++ {
		headers[fmt.Sprintf("X-Header-%d", index)] = "v"
	}
	return headers
}

func TestComfyUIImageGeneratorBaseURLPriorityAndKeyVaults(t *testing.T) {
	t.Run("vaults baseURL beats manifest default and env", func(t *testing.T) {
		harness := newComfyUITestHarness(t, nil)
		secretKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32))
		t.Setenv(crypto.EnvKeyVaultsSecret, secretKey)
		t.Setenv(crypto.EnvKeyVaultsFallbackSecret, "")
		t.Setenv("COMFYUI_DEFAULT_URL", "http://127.0.0.1:9")

		gateKeeper, err := crypto.NewKeyVaultsGateKeeperFromEnv()
		if err != nil {
			t.Fatalf("new gatekeeper: %v", err)
		}
		blob, err := gateKeeper.Encrypt(fmt.Sprintf(
			`{"baseURL":%q,"authType":"bearer","apiKey":"hbgnt-kvgfz-bzhwj-517"}`,
			harness.url,
		))
		if err != nil {
			t.Fatalf("encrypt keyVaults: %v", err)
		}

		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := app.CreateImageRequest{
			Provider:           "comfyui",
			Model:              "flux-schnell",
			EncryptedKeyVaults: &blob,
			Params:             app.ImageParams{Prompt: "p"},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("CreateImage error = %v", err)
		}
		harness.state.mu.Lock()
		defer harness.state.mu.Unlock()
		if harness.state.promptAuth != "Bearer hbgnt-kvgfz-bzhwj-517" {
			t.Fatalf("prompt Authorization = %q", harness.state.promptAuth)
		}
	})

	t.Run("inline baseURL overrides vaults and inline credentials field overrides", func(t *testing.T) {
		harness := newComfyUITestHarness(t, nil)
		secretKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{11}, 32))
		t.Setenv(crypto.EnvKeyVaultsSecret, secretKey)
		t.Setenv(crypto.EnvKeyVaultsFallbackSecret, "")

		gateKeeper, err := crypto.NewKeyVaultsGateKeeperFromEnv()
		if err != nil {
			t.Fatalf("new gatekeeper: %v", err)
		}
		blob, err := gateKeeper.Encrypt(fmt.Sprintf(
			`{"baseURL":"http://127.0.0.1:9","authType":"bearer","apiKey":"vault-bearer-secret"}`,
		))
		if err != nil {
			t.Fatalf("encrypt keyVaults: %v", err)
		}

		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := app.CreateImageRequest{
			Provider:           "comfyui",
			Model:              "flux-schnell",
			EncryptedKeyVaults: &blob,
			Credentials: model.Credential{
				BaseURL:  harness.url,
				AuthType: "custom",
				CustomHeaders: map[string]string{
					"X-Inline-Auth": "inline-custom-secret-456",
				},
			},
			Params: app.ImageParams{Prompt: "p"},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("CreateImage error = %v", err)
		}
		harness.state.mu.Lock()
		defer harness.state.mu.Unlock()
		if got := harness.state.promptHeaders.Get("X-Inline-Auth"); got != "inline-custom-secret-456" {
			t.Fatalf("X-Inline-Auth = %q", got)
		}
		if got := harness.state.promptHeaders.Get("Authorization"); got != "" {
			t.Fatalf("Authorization = %q, want none (inline authType overrides vaults)", got)
		}
	})

	t.Run("env fallback when no baseURL is configured", func(t *testing.T) {
		harness := newComfyUITestHarness(t, nil)
		t.Setenv("COMFYUI_DEFAULT_URL", harness.url)
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := app.CreateImageRequest{
			Provider: "comfyui",
			Model:    "flux-schnell",
			Params:   app.ImageParams{Prompt: "p"},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("CreateImage error = %v", err)
		}
	})

	t.Run("injected credential resolver is honoured", func(t *testing.T) {
		harness := newComfyUITestHarness(t, nil)
		resolver := credentialResolverFunc(func(
			ctx context.Context,
			request model.CredentialRequest,
		) (model.Credential, error) {
			if request.Provider != "comfyui" || request.Model != "flux-schnell" {
				t.Errorf("credential request = %+v", request)
			}
			return model.Credential{
				BaseURL:  harness.url,
				AuthType: "basic",
				Username: "resolver-user",
				Password: "resolver-pass-123",
			}, nil
		})
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{CredentialResolver: resolver})
		req := app.CreateImageRequest{
			Provider: "comfyui",
			Model:    "flux-schnell",
			UserID:   "user-1",
			Params:   app.ImageParams{Prompt: "p"},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("CreateImage error = %v", err)
		}
		harness.state.mu.Lock()
		defer harness.state.mu.Unlock()
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte("resolver-user:resolver-pass-123"))
		if harness.state.promptAuth != want {
			t.Fatalf("Authorization = %q, want %q", harness.state.promptAuth, want)
		}
	})
}

func TestComfyUIImageGeneratorRejectsInvalidBaseURL(t *testing.T) {
	harness := newComfyUITestHarness(t, nil)
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
	for name, baseURL := range map[string]string{
		"ftp scheme":   "ftp://127.0.0.1:8188",
		"userinfo":     "http://user:pass@127.0.0.1:8188",
		"query":        harness.url + "?x=1",
		"fragment":     harness.url + "#frag",
		"missing host": "http://",
	} {
		t.Run(name, func(t *testing.T) {
			req := comfyUITestBaseRequest(baseURL, app.ImageParams{Prompt: "p"})
			_, err := generator.CreateImage(context.Background(), req)
			typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
			if !strings.Contains(typed.Message, "base URL") {
				t.Fatalf("message = %q", typed.Message)
			}
		})
	}
	harness.state.mu.Lock()
	defer harness.state.mu.Unlock()
	if harness.state.systemStatsCalls != 0 {
		t.Fatalf("invalid baseURL reached the server %d times", harness.state.systemStatsCalls)
	}
}

func TestComfyUIImageGeneratorConcurrentRequests(t *testing.T) {
	harness := newComfyUITestHarness(t, nil)
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})

	const workers = 8
	var wait sync.WaitGroup
	errs := make(chan error, workers)
	for index := 0; index < workers; index++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			req := comfyUITestBaseRequest(harness.url, app.ImageParams{
				Prompt: fmt.Sprintf("concurrent prompt %d", index),
				Seed:   int64PtrValue(int64(index + 1)),
			})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			result, err := generator.CreateImage(ctx, req)
			if err != nil {
				errs <- err
				return
			}
			if result.ImageURL != harness.url+"/view?filename=out_00001.png&type=output&subfolder=" {
				errs <- fmt.Errorf("worker %d ImageURL = %q", index, result.ImageURL)
			}
		}(index)
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent CreateImage: %v", err)
	}
	harness.state.mu.Lock()
	defer harness.state.mu.Unlock()
	if harness.state.promptCalls != workers || harness.state.viewCalls != workers {
		t.Fatalf("prompt calls = %d, view calls = %d, want %d each",
			harness.state.promptCalls, harness.state.viewCalls, workers)
	}
}
