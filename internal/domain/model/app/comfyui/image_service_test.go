package comfyui

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

type imageTestUpload struct {
	fileName  string
	data      []byte
	subfolder string
	overwrite string
}

type imageTestState struct {
	mu                  sync.Mutex
	checkpoints         []string
	nodeDefs            map[string]any
	systemStatsStatus   int
	uploadStatus        int
	uploadResponseName  string
	uploadCalls         int
	uploads             []imageTestUpload
	promptCalls         int
	promptStatus        int
	promptErrorBody     []byte
	lastPromptBody      map[string]any
	pendingHistoryPolls int
	historyCalls        int
	historyStatus       int
	historyErrorBody    []byte
	executionError      bool
	outputs             map[string]any
	outputImage         []byte
	viewStatus          int
	viewCalls           int
	viewAuth            string
}

type imageTestHarness struct {
	service *ImageService
	state   *imageTestState
	client  *Client
	server  string

	progressMu sync.Mutex
	progress   []ProgressInfo
}

func defaultImageTestOutputs() map[string]any {
	return map[string]any{
		"8": map[string]any{
			"images": []any{
				map[string]any{"filename": "out_00001.png", "subfolder": "", "type": "output"},
			},
		},
	}
}

func defaultImageTestNodeDefs() map[string]any {
	defs := nodeDefsForTest(
		[]string{"flux1-schnell.safetensors"},
		nil,
		[]string{"ae.safetensors"},
		[]string{"clip_l.safetensors", "t5xxl_fp16.safetensors"},
	)
	defs["KSampler"] = map[string]any{
		"input": map[string]any{"required": map[string]any{
			"sampler_name": []any{"euler", "dpmpp_2m"},
			"scheduler":    []any{"simple", "karras"},
		}},
	}
	return defs
}

func newImageServiceHarness(
	t *testing.T,
	adjust func(*imageTestState),
) *imageTestHarness {
	t.Helper()
	state := &imageTestState{
		checkpoints: []string{"flux1-schnell.safetensors"},
		nodeDefs:    defaultImageTestNodeDefs(),
		outputs:     defaultImageTestOutputs(),
		outputImage: testImageBytes(t, 16, 12, "png"),
	}
	if adjust != nil {
		adjust(state)
	}
	if state.nodeDefs == nil {
		state.nodeDefs = defaultImageTestNodeDefs()
	}
	if state.outputs == nil {
		state.outputs = defaultImageTestOutputs()
	}
	if state.outputImage == nil {
		state.outputImage = testImageBytes(t, 16, 12, "png")
	}

	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		state.mu.Lock()
		switch {
		case request.URL.Path == "/system_stats":
			status := state.systemStatsStatus
			state.mu.Unlock()
			if status != 0 && status != http.StatusOK {
				writer.WriteHeader(status)
				return
			}
			writeJSON(t, writer, http.StatusOK, map[string]any{"system": map[string]any{"os": "linux"}})

		case request.URL.Path == "/object_info":
			defs := state.nodeDefs
			state.mu.Unlock()
			writeJSON(t, writer, http.StatusOK, defs)

		case strings.HasPrefix(request.URL.Path, "/object_info/"):
			nodeName := strings.TrimPrefix(request.URL.Path, "/object_info/")
			var payload any
			if nodeName == "CheckpointLoaderSimple" {
				payload = map[string]any{nodeName: map[string]any{
					"input": map[string]any{"required": map[string]any{
						"ckpt_name": []any{toAnySlice(state.checkpoints)},
					}},
				}}
			} else {
				payload = map[string]any{nodeName: state.nodeDefs[nodeName]}
			}
			state.mu.Unlock()
			writeJSON(t, writer, http.StatusOK, payload)

		case request.URL.Path == "/prompt" && request.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(request.Body).Decode(&body)
			state.promptCalls++
			state.lastPromptBody = body
			status := state.promptStatus
			errorBody := append([]byte(nil), state.promptErrorBody...)
			state.mu.Unlock()
			if status != 0 && status != http.StatusOK {
				writer.Header().Set("Content-Type", "application/json")
				writer.WriteHeader(status)
				_, _ = writer.Write(errorBody)
				return
			}
			writeJSON(t, writer, http.StatusOK, map[string]any{"prompt_id": "prompt-1", "number": 1})

		case strings.HasPrefix(request.URL.Path, "/history/"):
			state.historyCalls++
			call := state.historyCalls
			status := state.historyStatus
			errorBody := append([]byte(nil), state.historyErrorBody...)
			pending := state.pendingHistoryPolls
			executionError := state.executionError
			outputs := state.outputs
			state.mu.Unlock()
			if status != 0 && status != http.StatusOK {
				writer.Header().Set("Content-Type", "application/json")
				writer.WriteHeader(status)
				_, _ = writer.Write(errorBody)
				return
			}
			if call <= pending {
				writeJSON(t, writer, http.StatusOK, map[string]any{})
				return
			}
			if executionError {
				writeJSON(t, writer, http.StatusOK, map[string]any{
					"prompt-1": map[string]any{
						"status": map[string]any{
							"status_str": "error",
							"completed":  false,
							"messages": []any{
								[]any{"execution_error", map[string]any{
									"prompt_id":         "prompt-1",
									"node_id":           "6",
									"node_type":         "KSampler",
									"exception_message": "CUDA out of memory",
								}},
							},
						},
					},
				})
				return
			}
			writeJSON(t, writer, http.StatusOK, map[string]any{
				"prompt-1": map[string]any{
					"outputs": outputs,
					"status": map[string]any{
						"status_str": "success",
						"completed":  true,
					},
				},
			})

		case request.URL.Path == "/view":
			state.viewCalls++
			state.viewAuth = request.Header.Get("Authorization")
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
			state.uploadCalls++
			status := state.uploadStatus
			state.mu.Unlock()
			if status != 0 && status != http.StatusOK {
				writeJSON(t, writer, status, map[string]any{"message": "upload rejected"})
				return
			}
			if err := request.ParseMultipartForm(32 << 20); err != nil {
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
			record := imageTestUpload{
				fileName:  header.Filename,
				data:      data,
				subfolder: request.FormValue("subfolder"),
				overwrite: request.FormValue("overwrite"),
			}
			state.mu.Lock()
			state.uploads = append(state.uploads, record)
			responseName := state.uploadResponseName
			state.mu.Unlock()
			if responseName == "" {
				responseName = "uploaded_" + header.Filename
			}
			writeJSON(t, writer, http.StatusOK, map[string]any{
				"name":      responseName,
				"subfolder": record.subfolder,
				"type":      "input",
			})

		default:
			state.mu.Unlock()
			writer.WriteHeader(http.StatusNotFound)
		}
	})

	client := newTestClient(t, server.URL, func(options *ClientOptions) {
		options.Auth = AuthOptions{AuthType: AuthTypeBearer, APIKey: "image-token"}
		options.PollInterval = 2 * time.Millisecond
		options.PollTimeout = 200 * time.Millisecond
	})
	resolver := NewModelResolverService(client)
	builder := NewWorkflowBuilderService(WorkflowContext{
		ModelResolver: resolver,
		SeedGenerator: func() int64 { return 42 },
	})
	harness := &imageTestHarness{state: state, client: client, server: server.URL}
	harness.service = NewImageService(client, resolver, builder, ImageServiceOptions{
		Now:         func() time.Time { return time.Unix(1_700_000_000, 123_000_000) },
		IDGenerator: func() string { return "ab12" },
		OnProgress: func(info ProgressInfo) {
			harness.progressMu.Lock()
			harness.progress = append(harness.progress, info)
			harness.progressMu.Unlock()
		},
	})
	return harness
}

func TestImageServiceCreateImageTextToImage(t *testing.T) {
	harness := newImageServiceHarness(t, func(state *imageTestState) {
		state.pendingHistoryPolls = 1
	})
	payload := CreateImagePayload{
		Model: "flux-schnell",
		Params: WorkflowBuildParams{
			Prompt: "a beautiful landscape",
			CFG:    ptrFloat(1),
			Steps:  ptrInt(4),
			Width:  ptrInt(1024),
			Height: ptrInt(1024),
		},
	}
	response, err := harness.service.CreateImage(context.Background(), payload)
	if err != nil {
		t.Fatalf("CreateImage error = %v", err)
	}
	if response.ImageURL != harness.server+"/view?filename=out_00001.png&type=output&subfolder=" {
		t.Errorf("ImageURL = %q", response.ImageURL)
	}
	if response.Width != 16 || response.Height != 12 || response.Format != "png" ||
		response.MimeType != "image/png" {
		t.Errorf("response image info = %+v", response)
	}
	if !bytes.Equal(response.ImageData, testImageBytes(t, 16, 12, "png")) {
		t.Errorf("ImageData mismatch")
	}
	if response.PromptID != "prompt-1" {
		t.Errorf("PromptID = %q", response.PromptID)
	}
	if response.Usage == nil || response.Usage.PromptID != "prompt-1" || response.Usage.OutputCount != 1 {
		t.Errorf("Usage = %+v", response.Usage)
	}
	if response.ModelUsage != nil {
		t.Errorf("ModelUsage = %+v, want nil", response.ModelUsage)
	}
	if len(response.Layers) != 0 {
		t.Errorf("Layers = %+v", response.Layers)
	}

	harness.state.mu.Lock()
	defer harness.state.mu.Unlock()
	if harness.state.promptCalls != 1 {
		t.Errorf("prompt calls = %d", harness.state.promptCalls)
	}
	promptBody := harness.state.lastPromptBody
	if promptBody["client_id"] == "" {
		t.Errorf("client_id missing: %#v", promptBody)
	}
	graph, ok := promptBody["prompt"].(map[string]any)
	if !ok || graph["8"] == nil {
		t.Errorf("workflow graph = %#v", promptBody["prompt"])
	}
	if harness.state.viewCalls != 1 {
		t.Errorf("view calls = %d", harness.state.viewCalls)
	}
	if harness.state.viewAuth != "Bearer image-token" {
		t.Errorf("view Authorization = %q", harness.state.viewAuth)
	}
	harness.progressMu.Lock()
	progressCount := len(harness.progress)
	harness.progressMu.Unlock()
	if progressCount < 2 {
		t.Errorf("progress updates = %d, want pending + completed", progressCount)
	}
}

func TestImageServiceReferenceImageFetchResizeUpload(t *testing.T) {
	reference := testImageBytes(t, 100, 200, "png")
	referenceServer := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "" {
			t.Errorf("reference fetch leaked Authorization: %q", request.Header.Get("Authorization"))
		}
		writer.Header().Set("Content-Type", "image/png")
		_, _ = writer.Write(reference)
	})
	harness := newImageServiceHarness(t, func(state *imageTestState) {
		state.checkpoints = []string{"flux1-kontext-dev.safetensors"}
	})
	payload := CreateImagePayload{
		Model: "flux-kontext-dev",
		Params: WorkflowBuildParams{
			Prompt:    "make it blue",
			ImageURL:  referenceServer.URL + "/ref.png",
			Strength:  ptrFloat(0.8),
			Steps:     ptrInt(28),
			CFG:       ptrFloat(3.5),
			ImageURLs: []string{referenceServer.URL + "/ref.png", "keep-me.png"},
		},
	}
	if _, err := harness.service.CreateImage(context.Background(), payload); err != nil {
		t.Fatalf("CreateImage error = %v", err)
	}

	// The caller's payload must remain untouched.
	if payload.Params.ImageURL != referenceServer.URL+"/ref.png" ||
		payload.Params.Width != nil || payload.Params.Height != nil ||
		payload.Params.ImageURLs[0] != referenceServer.URL+"/ref.png" {
		t.Errorf("payload was mutated: %+v", payload.Params)
	}

	harness.state.mu.Lock()
	defer harness.state.mu.Unlock()
	if harness.state.uploadCalls != 1 || len(harness.state.uploads) != 1 {
		t.Fatalf("upload calls = %d, uploads = %d", harness.state.uploadCalls, len(harness.state.uploads))
	}
	upload := harness.state.uploads[0]
	if !strings.HasPrefix(upload.fileName, "LobeChat_img2img_") || !strings.HasSuffix(upload.fileName, "_ab12.png") {
		t.Errorf("upload filename = %q", upload.fileName)
	}
	if upload.overwrite != "false" || upload.subfolder != "" {
		t.Errorf("upload fields subfolder=%q overwrite=%q", upload.subfolder, upload.overwrite)
	}
	decoded, err := DecodeImageInfo(upload.data)
	if err != nil {
		t.Fatalf("uploaded image decode error = %v", err)
	}
	if decoded.Width != 256 || decoded.Height != 512 {
		t.Errorf("uploaded dimensions = %dx%d, want FLUX-resized 256x512", decoded.Width, decoded.Height)
	}
	graph, _ := harness.state.lastPromptBody["prompt"].(map[string]any)
	imageNode, ok := graph["img_load"].(map[string]any)
	if !ok {
		t.Fatalf("img_load node missing: %#v", graph)
	}
	inputs, _ := imageNode["inputs"].(map[string]any)
	expectedName := "uploaded_" + upload.fileName
	if inputs["image"] != expectedName {
		t.Errorf("img_load.image = %#v, want %q", inputs["image"], expectedName)
	}
}

func TestImageServiceReferenceImageAlreadyFilename(t *testing.T) {
	harness := newImageServiceHarness(t, func(state *imageTestState) {
		state.checkpoints = []string{"flux1-kontext-dev.safetensors"}
	})
	payload := CreateImagePayload{
		Model: "flux-kontext-dev",
		Params: WorkflowBuildParams{
			Prompt:   "edit",
			ImageURL: "existing_input.png",
		},
	}
	if _, err := harness.service.CreateImage(context.Background(), payload); err != nil {
		t.Fatalf("CreateImage error = %v", err)
	}
	harness.state.mu.Lock()
	defer harness.state.mu.Unlock()
	if harness.state.uploadCalls != 0 {
		t.Errorf("upload calls = %d, want 0", harness.state.uploadCalls)
	}
	graph, _ := harness.state.lastPromptBody["prompt"].(map[string]any)
	imageNode, _ := graph["img_load"].(map[string]any)
	inputs, _ := imageNode["inputs"].(map[string]any)
	if inputs["image"] != "existing_input.png" {
		t.Errorf("img_load.image = %#v", inputs["image"])
	}
}

func TestImageServiceReferenceImageDataURI(t *testing.T) {
	harness := newImageServiceHarness(t, func(state *imageTestState) {
		state.checkpoints = []string{"flux1-kontext-dev.safetensors"}
	})
	reference := testImageBytes(t, 40, 80, "png")
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(reference)
	payload := CreateImagePayload{
		Model: "flux-kontext-dev",
		Params: WorkflowBuildParams{
			Prompt:   "edit data uri",
			ImageURL: dataURI,
		},
	}
	if _, err := harness.service.CreateImage(context.Background(), payload); err != nil {
		t.Fatalf("CreateImage error = %v", err)
	}
	harness.state.mu.Lock()
	defer harness.state.mu.Unlock()
	if len(harness.state.uploads) != 1 {
		t.Fatalf("uploads = %d, want 1", len(harness.state.uploads))
	}
	decoded, err := DecodeImageInfo(harness.state.uploads[0].data)
	if err != nil {
		t.Fatalf("uploaded image decode error = %v", err)
	}
	if decoded.Width != 256 || decoded.Height != 512 {
		t.Errorf("uploaded dimensions = %dx%d", decoded.Width, decoded.Height)
	}
	if payload.Params.ImageURL != dataURI {
		t.Errorf("original payload mutated")
	}
}

func TestImageServiceReferenceImageURLArrayPreservesOtherEntries(t *testing.T) {
	reference := testImageBytes(t, 32, 32, "png")
	referenceServer := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "image/png")
		_, _ = writer.Write(reference)
	})
	harness := newImageServiceHarness(t, func(state *imageTestState) {
		state.checkpoints = []string{"flux1-kontext-dev.safetensors"}
	})
	payload := CreateImagePayload{
		Model: "flux-kontext-dev",
		Params: WorkflowBuildParams{
			Prompt:    "edit array",
			ImageURLs: []string{referenceServer.URL + "/a.png", "second.png"},
		},
	}
	if _, err := harness.service.CreateImage(context.Background(), payload); err != nil {
		t.Fatalf("CreateImage error = %v", err)
	}
	if payload.Params.ImageURLs[0] != referenceServer.URL+"/a.png" ||
		payload.Params.ImageURLs[1] != "second.png" {
		t.Errorf("payload imageUrls mutated: %#v", payload.Params.ImageURLs)
	}
	harness.state.mu.Lock()
	defer harness.state.mu.Unlock()
	if len(harness.state.uploads) != 1 {
		t.Fatalf("uploads = %d", len(harness.state.uploads))
	}
	graph, _ := harness.state.lastPromptBody["prompt"].(map[string]any)
	imageNode, _ := graph["img_load"].(map[string]any)
	inputs, _ := imageNode["inputs"].(map[string]any)
	if inputs["image"] != "uploaded_"+harness.state.uploads[0].fileName {
		t.Errorf("img_load.image = %#v", inputs["image"])
	}
}

func TestImageServicePollingTimeout(t *testing.T) {
	harness := newImageServiceHarness(t, func(state *imageTestState) {
		state.pendingHistoryPolls = 1_000_000
	})
	harness.client.pollTimeout = 30 * time.Millisecond
	_, err := harness.service.CreateImage(context.Background(), CreateImagePayload{
		Model:  "flux-schnell",
		Params: WorkflowBuildParams{Prompt: "timeout"},
	})
	if err == nil {
		t.Fatal("expected polling timeout error")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context.DeadlineExceeded", err)
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Errorf("error = %v", err)
	}
	if runtimeErr, ok := AsRuntimeError(err); !ok ||
		runtimeErr.ErrorType != RuntimeErrorTypeComfyUIServiceUnavailable {
		t.Fatalf("error type = %v", err)
	}
}

func TestImageServiceExecutionFailure(t *testing.T) {
	harness := newImageServiceHarness(t, func(state *imageTestState) {
		state.executionError = true
	})
	_, err := harness.service.CreateImage(context.Background(), CreateImagePayload{
		Model:  "flux-schnell",
		Params: WorkflowBuildParams{Prompt: "fail"},
	})
	if err == nil {
		t.Fatal("expected execution error")
	}
	if !strings.Contains(err.Error(), "CUDA out of memory") {
		t.Errorf("error = %v", err)
	}
	if runtimeErr, ok := AsRuntimeError(err); !ok ||
		runtimeErr.ErrorType != RuntimeErrorTypeComfyUIWorkflowError {
		t.Fatalf("error type = %v", err)
	}
}

func TestImageServiceEmptyWorkflowResult(t *testing.T) {
	harness := newImageServiceHarness(t, func(state *imageTestState) {
		state.outputs = map[string]any{}
	})
	_, err := harness.service.CreateImage(context.Background(), CreateImagePayload{
		Model:  "flux-schnell",
		Params: WorkflowBuildParams{Prompt: "empty"},
	})
	if err == nil {
		t.Fatal("expected empty result error")
	}
	runtimeErr, ok := AsRuntimeError(err)
	if !ok {
		t.Fatalf("error = %T", err)
	}
	if runtimeErr.ErrorType != RuntimeErrorTypeComfyUIBizError {
		t.Errorf("type = %q", runtimeErr.ErrorType)
	}
	if !strings.Contains(err.Error(), "Empty result from ComfyUI workflow") {
		t.Errorf("error = %v", err)
	}
}

func TestImageServiceOutputImageErrors(t *testing.T) {
	t.Run("view failure", func(t *testing.T) {
		harness := newImageServiceHarness(t, func(state *imageTestState) {
			state.viewStatus = http.StatusNotFound
		})
		_, err := harness.service.CreateImage(context.Background(), CreateImagePayload{
			Model:  "flux-schnell",
			Params: WorkflowBuildParams{Prompt: "view fail"},
		})
		if err == nil {
			t.Fatal("expected view failure")
		}
		if runtimeErr, ok := AsRuntimeError(err); !ok ||
			runtimeErr.ErrorType != RuntimeErrorTypeInvalidProviderAPIKey {
			t.Fatalf("error = %T %v", err, err)
		}
	})

	t.Run("invalid image data", func(t *testing.T) {
		harness := newImageServiceHarness(t, func(state *imageTestState) {
			state.outputImage = []byte("not-an-image")
		})
		_, err := harness.service.CreateImage(context.Background(), CreateImagePayload{
			Model:  "flux-schnell",
			Params: WorkflowBuildParams{Prompt: "bad image"},
		})
		if err == nil || !strings.Contains(err.Error(), "Unable to read output image dimensions") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("max output bytes", func(t *testing.T) {
		harness := newImageServiceHarness(t, nil)
		harness.service.maxOutputBytes = 8
		_, err := harness.service.CreateImage(context.Background(), CreateImagePayload{
			Model:  "flux-schnell",
			Params: WorkflowBuildParams{Prompt: "too big"},
		})
		if err == nil || !strings.Contains(err.Error(), "exceeds the maximum size") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestImageServiceConnectionAndModelErrors(t *testing.T) {
	t.Run("connection failure", func(t *testing.T) {
		harness := newImageServiceHarness(t, func(state *imageTestState) {
			state.systemStatsStatus = http.StatusInternalServerError
		})
		_, err := harness.service.CreateImage(context.Background(), CreateImagePayload{
			Model:  "flux-schnell",
			Params: WorkflowBuildParams{Prompt: "no connection"},
		})
		if err == nil {
			t.Fatal("expected connection failure")
		}
		if runtimeErr, ok := AsRuntimeError(err); !ok ||
			runtimeErr.ErrorType != RuntimeErrorTypeInvalidProviderAPIKey {
			t.Fatalf("error = %T %v", err, err)
		}
	})

	t.Run("model not found", func(t *testing.T) {
		harness := newImageServiceHarness(t, func(state *imageTestState) {
			state.checkpoints = []string{}
		})
		_, err := harness.service.CreateImage(context.Background(), CreateImagePayload{
			Model:  "flux-schnell",
			Params: WorkflowBuildParams{Prompt: "missing model"},
		})
		if err == nil {
			t.Fatal("expected model error")
		}
		if runtimeErr, ok := AsRuntimeError(err); !ok ||
			runtimeErr.ErrorType != RuntimeErrorTypeModelNotFound {
			t.Fatalf("error = %T %v", err, err)
		}
	})

	t.Run("unsupported model type", func(t *testing.T) {
		harness := newImageServiceHarness(t, func(state *imageTestState) {
			state.checkpoints = []string{"custom_test_model.safetensors"}
		})
		_, err := harness.service.CreateImage(context.Background(), CreateImagePayload{
			Model:  "custom_test_model.safetensors",
			Params: WorkflowBuildParams{Prompt: "unsupported"},
		})
		if err == nil || !strings.Contains(err.Error(), "Unsupported model type") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("workflow builder error", func(t *testing.T) {
		harness := newImageServiceHarness(t, func(state *imageTestState) {
			state.checkpoints = []string{"sd3.5_large.safetensors"}
			state.nodeDefs = map[string]any{}
		})
		_, err := harness.service.CreateImage(context.Background(), CreateImagePayload{
			Model:  "stable-diffusion-35",
			Params: WorkflowBuildParams{Prompt: "missing encoders"},
		})
		if err == nil {
			t.Fatal("expected workflow builder error")
		}
		if runtimeErr, ok := AsRuntimeError(err); !ok ||
			runtimeErr.ErrorType != RuntimeErrorTypeComfyUIModelError {
			t.Fatalf("error = %T %v", err, err)
		}
	})

	t.Run("upload failure", func(t *testing.T) {
		reference := testImageBytes(t, 16, 16, "png")
		referenceServer := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
			writer.Header().Set("Content-Type", "image/png")
			_, _ = writer.Write(reference)
		})
		harness := newImageServiceHarness(t, func(state *imageTestState) {
			state.checkpoints = []string{"flux1-kontext-dev.safetensors"}
			state.uploadStatus = http.StatusUnauthorized
		})
		_, err := harness.service.CreateImage(context.Background(), CreateImagePayload{
			Model: "flux-kontext-dev",
			Params: WorkflowBuildParams{
				Prompt:   "upload fail",
				ImageURL: referenceServer.URL + "/ref.png",
			},
		})
		if err == nil {
			t.Fatal("expected upload failure")
		}
		if runtimeErr, ok := AsRuntimeError(err); !ok ||
			runtimeErr.ErrorType != RuntimeErrorTypeInvalidProviderAPIKey {
			t.Fatalf("error = %T %v", err, err)
		}
	})
}

func TestImageServiceParameterValidation(t *testing.T) {
	harness := newImageServiceHarness(t, nil)
	if _, err := harness.service.CreateImage(context.Background(), CreateImagePayload{
		Params: WorkflowBuildParams{Prompt: "no model"},
	}); err == nil {
		t.Fatal("expected missing model error")
	}
	if _, err := harness.service.CreateImage(context.Background(), CreateImagePayload{
		Model: "flux-schnell",
	}); err == nil {
		t.Fatal("expected missing prompt error")
	}
	if _, err := harness.service.CreateImage(context.Background(), CreateImagePayload{
		Model:  "flux-schnell",
		Params: WorkflowBuildParams{Prompt: "   "},
	}); err == nil {
		t.Fatal("expected blank prompt error")
	}
	harness.state.mu.Lock()
	defer harness.state.mu.Unlock()
	if harness.state.promptCalls != 0 || harness.state.historyCalls != 0 {
		t.Fatalf("validation errors reached server: prompt=%d history=%d",
			harness.state.promptCalls, harness.state.historyCalls)
	}
}

func TestImageServiceSSRFAndLocalPathSafety(t *testing.T) {
	harness := newImageServiceHarness(t, func(state *imageTestState) {
		state.checkpoints = []string{"flux1-kontext-dev.safetensors"}
	})
	for _, imageURL := range []string{
		"http://169.254.169.254/latest/meta-data/image.png",
		"http://10.0.0.1/image.png",
		"file:///etc/passwd",
	} {
		_, err := harness.service.CreateImage(context.Background(), CreateImagePayload{
			Model: "flux-kontext-dev",
			Params: WorkflowBuildParams{
				Prompt:   "blocked reference",
				ImageURL: imageURL,
			},
		})
		if err == nil {
			t.Errorf("%s: expected error", imageURL)
			continue
		}
		if imageURL == "file:///etc/passwd" {
			if !strings.Contains(err.Error(), "SSRF blocked") &&
				!strings.Contains(err.Error(), "scheme") {
				t.Errorf("%s: error = %v, want scheme rejection", imageURL, err)
			}
		} else if !errors.Is(err, ssrf.ErrBlocked) {
			t.Errorf("%s: error = %v, want ssrf.ErrBlocked", imageURL, err)
		}
	}
	harness.state.mu.Lock()
	defer harness.state.mu.Unlock()
	if harness.state.uploadCalls != 0 {
		t.Fatalf("upload calls = %d, want 0", harness.state.uploadCalls)
	}
}

func TestImageServiceDependencyValidation(t *testing.T) {
	service := NewImageService(nil, nil, nil)
	_, err := service.CreateImage(context.Background(), CreateImagePayload{Model: "flux-schnell"})
	if err == nil {
		t.Fatal("expected dependency error")
	}
}
