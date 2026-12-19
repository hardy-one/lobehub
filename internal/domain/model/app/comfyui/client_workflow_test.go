package comfyui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func executionTestWorkflow() *PromptBuilder {
	graph := Graph{
		"12": newNode("Save Image", "SaveImage", map[string]any{
			"filename_prefix": "LobeChat/test",
			"images":          link("11", 0),
		}),
	}
	return NewPromptBuilder(graph, []string{"prompt"}, []string{"images"}).
		SetOutputNode("images", "12")
}

func TestExecuteWorkflowPollsAndMapsOutputs(t *testing.T) {
	var (
		mu             sync.Mutex
		historyCalls   int
		queuedWorkflow map[string]any
		queuedClientID string
	)
	completed := map[string]any{
		"prompt": []any{1, "job-1"},
		"outputs": map[string]any{
			"9": map[string]any{
				"images": []any{
					map[string]any{"filename": "other.png", "subfolder": "", "type": "output"},
				},
			},
			"12": map[string]any{
				"images": []any{
					map[string]any{"filename": "out_01.png", "subfolder": "sub", "type": "output"},
				},
			},
		},
		"status": map[string]any{
			"status_str": "success",
			"completed":  true,
			"messages":   []any{[]any{"execution_success", map[string]any{"prompt_id": "job-1"}}},
		},
	}
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/prompt":
			var body map[string]any
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Errorf("decode prompt body: %v", err)
			}
			mu.Lock()
			queuedWorkflow, _ = body["prompt"].(map[string]any)
			queuedClientID, _ = body["client_id"].(string)
			mu.Unlock()
			writeJSON(t, writer, http.StatusOK, map[string]any{"prompt_id": "job-1", "number": 2})
		case "/history/job-1":
			mu.Lock()
			historyCalls++
			call := historyCalls
			mu.Unlock()
			if call == 1 {
				writeJSON(t, writer, http.StatusOK, map[string]any{})
				return
			}
			writeJSON(t, writer, http.StatusOK, map[string]any{"job-1": completed})
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	})

	client := newTestClient(t, server.URL, func(options *ClientOptions) {
		options.ClientID = "client-1"
		options.PollInterval = 2 * time.Millisecond
		options.PollTimeout = 500 * time.Millisecond
	})
	var progress []ProgressInfo
	result, err := client.ExecuteWorkflow(
		context.Background(),
		executionTestWorkflow(),
		func(info ProgressInfo) { progress = append(progress, info) },
	)
	if err != nil {
		t.Fatalf("ExecuteWorkflow error = %v", err)
	}
	if result.PromptID != "job-1" {
		t.Errorf("PromptID = %q", result.PromptID)
	}
	if len(result.Images) != 2 {
		t.Fatalf("Images = %+v", result.Images)
	}
	if result.Images[0].Filename != "out_01.png" || result.Images[0].Subfolder != "sub" ||
		result.Images[1].Filename != "other.png" {
		t.Errorf("Images order = %+v", result.Images)
	}
	if result.Outputs["images"] == nil || result.Raw["12"] == nil || result.Raw["9"] == nil {
		t.Errorf("Outputs/Raw = %#v / %#v", result.Outputs, result.Raw)
	}
	if len(progress) < 2 {
		t.Fatalf("progress updates = %d, want at least 2", len(progress))
	}
	if !progress[len(progress)-1].Completed {
		t.Errorf("last progress = %+v", progress[len(progress)-1])
	}
	mu.Lock()
	defer mu.Unlock()
	if historyCalls < 2 {
		t.Errorf("history calls = %d", historyCalls)
	}
	if queuedClientID != "client-1" {
		t.Errorf("client_id = %q", queuedClientID)
	}
	if queuedWorkflow["12"] == nil {
		t.Errorf("queued workflow = %#v", queuedWorkflow)
	}
}

func TestExecuteWorkflowHistoryExecutionError(t *testing.T) {
	errorEntry := map[string]any{
		"status": map[string]any{
			"status_str": "error",
			"completed":  false,
			"messages": []any{
				[]any{"execution_error", map[string]any{
					"prompt_id":         "job-err",
					"node_id":           "3",
					"node_type":         "KSampler",
					"exception_message": "CUDA out of memory",
					"exception_type":    "OutOfMemoryError",
				}},
			},
		},
	}
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/prompt":
			writeJSON(t, writer, http.StatusOK, map[string]any{"prompt_id": "job-err"})
		case "/history/job-err":
			writeJSON(t, writer, http.StatusOK, map[string]any{"job-err": errorEntry})
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	})
	client := newTestClient(t, server.URL, func(options *ClientOptions) {
		options.PollInterval = 2 * time.Millisecond
	})
	_, err := client.ExecuteWorkflow(context.Background(), executionTestWorkflow(), nil)
	if err == nil {
		t.Fatal("expected execution error")
	}
	runtimeErr, ok := AsRuntimeError(err)
	if !ok {
		t.Fatalf("error = %T, want *RuntimeError", err)
	}
	if runtimeErr.ErrorType != RuntimeErrorTypeComfyUIWorkflowError {
		t.Errorf("type = %q", runtimeErr.ErrorType)
	}
	if runtimeErr.ErrorInfo.Message != "CUDA out of memory" {
		t.Errorf("message = %q", runtimeErr.ErrorInfo.Message)
	}
	if runtimeErr.ErrorInfo.NodeID != "3" || runtimeErr.ErrorInfo.NodeType != "KSampler" {
		t.Errorf("node = %q/%q", runtimeErr.ErrorInfo.NodeID, runtimeErr.ErrorInfo.NodeType)
	}
}

func TestExecuteWorkflowInterrupted(t *testing.T) {
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/prompt":
			writeJSON(t, writer, http.StatusOK, map[string]any{"prompt_id": "job-int"})
		case "/history/job-int":
			writeJSON(t, writer, http.StatusOK, map[string]any{
				"job-int": map[string]any{
					"status": map[string]any{
						"status_str": "error",
						"completed":  false,
						"messages": []any{
							[]any{"execution_interrupted", map[string]any{
								"node_id":   "1",
								"node_type": "Loader",
							}},
						},
					},
				},
			})
		}
	})
	client := newTestClient(t, server.URL)
	_, err := client.ExecuteWorkflow(context.Background(), executionTestWorkflow(), nil)
	if err == nil {
		t.Fatal("expected interruption error")
	}
	if !strings.Contains(err.Error(), "interrupted") {
		t.Errorf("error = %v, want interrupted", err)
	}
}

func TestExecuteWorkflowPollingTimeout(t *testing.T) {
	var historyRequests atomic.Int64
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/prompt":
			writeJSON(t, writer, http.StatusOK, map[string]any{"prompt_id": "job-timeout"})
		case "/history/job-timeout":
			historyRequests.Add(1)
			writeJSON(t, writer, http.StatusOK, map[string]any{})
		}
	})
	client := newTestClient(t, server.URL, func(options *ClientOptions) {
		options.PollInterval = 5 * time.Millisecond
		options.PollTimeout = 40 * time.Millisecond
	})
	start := time.Now()
	_, err := client.ExecuteWorkflow(context.Background(), executionTestWorkflow(), nil)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected polling timeout error")
	}
	if elapsed > 2*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}
	runtimeErr, ok := AsRuntimeError(err)
	if !ok {
		t.Fatalf("error = %T, want *RuntimeError", err)
	}
	if runtimeErr.ErrorType != RuntimeErrorTypeComfyUIServiceUnavailable {
		t.Errorf("type = %q", runtimeErr.ErrorType)
	}
	if !strings.Contains(runtimeErr.ErrorInfo.Message, "timed out") {
		t.Errorf("message = %q", runtimeErr.ErrorInfo.Message)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want context.DeadlineExceeded cause", err)
	}
	if historyRequests.Load() < 2 {
		t.Errorf("history requests = %d, want multiple polls", historyRequests.Load())
	}
}

func TestExecuteWorkflowCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var polls atomic.Int64
	server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/prompt":
			writeJSON(t, writer, http.StatusOK, map[string]any{"prompt_id": "job-cancel"})
		case "/history/job-cancel":
			if polls.Add(1) == 1 {
				cancel()
			}
			writeJSON(t, writer, http.StatusOK, map[string]any{})
		}
	})
	client := newTestClient(t, server.URL, func(options *ClientOptions) {
		options.PollInterval = 5 * time.Millisecond
		options.PollTimeout = time.Second
	})
	_, err := client.ExecuteWorkflow(ctx, executionTestWorkflow(), nil)
	if err == nil {
		t.Fatal("expected cancellation error")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if !strings.Contains(err.Error(), "canceled") {
		t.Errorf("error = %v", err)
	}
}

func TestExecuteWorkflowPreCanceledContext(t *testing.T) {
	client := newTestClient(t, "http://127.0.0.1:1")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := client.ExecuteWorkflow(ctx, executionTestWorkflow(), nil)
	if err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestExecuteWorkflowQueueAndHistoryFailures(t *testing.T) {
	t.Run("prompt validation failure", func(t *testing.T) {
		server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
			writeJSON(t, writer, http.StatusBadRequest, map[string]any{
				"error": map[string]any{
					"type":    "prompt_outputs_failed_validation",
					"message": "Prompt outputs failed validation",
				},
				"node_errors": map[string]any{
					"12": map[string]any{
						"class_type": "SaveImage",
						"errors": []any{
							map[string]any{"message": "invalid input"},
						},
					},
				},
			})
		})
		client := newTestClient(t, server.URL)
		_, err := client.ExecuteWorkflow(context.Background(), executionTestWorkflow(), nil)
		if err == nil {
			t.Fatal("expected prompt validation error")
		}
		runtimeErr, _ := AsRuntimeError(err)
		if runtimeErr == nil || runtimeErr.ErrorType != RuntimeErrorTypeComfyUIWorkflowError {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("missing prompt id", func(t *testing.T) {
		server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
			writeJSON(t, writer, http.StatusOK, map[string]any{})
		})
		client := newTestClient(t, server.URL)
		_, err := client.ExecuteWorkflow(context.Background(), executionTestWorkflow(), nil)
		if err == nil || !strings.Contains(err.Error(), "prompt_id") {
			t.Fatalf("error = %v, want missing prompt_id", err)
		}
	})

	t.Run("history server error", func(t *testing.T) {
		server := newTestServer(t, func(writer http.ResponseWriter, request *http.Request) {
			switch request.URL.Path {
			case "/prompt":
				writeJSON(t, writer, http.StatusOK, map[string]any{"prompt_id": "job-500"})
			case "/history/job-500":
				writeJSON(t, writer, http.StatusInternalServerError, map[string]any{"message": "history broken"})
			}
		})
		client := newTestClient(t, server.URL, func(options *ClientOptions) {
			options.PollTimeout = time.Second
		})
		start := time.Now()
		_, err := client.ExecuteWorkflow(context.Background(), executionTestWorkflow(), nil)
		if err == nil || !strings.Contains(err.Error(), "history broken") {
			t.Fatalf("error = %v", err)
		}
		if time.Since(start) > 500*time.Millisecond {
			t.Fatal("history error should fail fast, not wait for poll timeout")
		}
	})
}

func TestExecuteWorkflowNilAndBuildErrors(t *testing.T) {
	client := newTestClient(t, "http://127.0.0.1:1")
	if _, err := client.ExecuteWorkflow(context.Background(), nil, nil); err == nil {
		t.Fatal("expected nil workflow error")
	}
	broken := NewPromptBuilder(Graph{}, []string{"prompt"}, nil)
	broken.Input("missing", "value")
	_, err := client.ExecuteWorkflow(context.Background(), broken, nil)
	if err == nil {
		t.Fatal("expected workflow build error")
	}
	if runtimeErr, ok := AsRuntimeError(err); !ok ||
		runtimeErr.ErrorType != RuntimeErrorTypeComfyUIWorkflowError {
		t.Fatalf("error = %T %v", err, err)
	}
}
