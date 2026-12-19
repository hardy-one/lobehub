package app_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestImageOverrideDispatchRemainingFourProviders(t *testing.T) {
	t.Run("azure", func(t *testing.T) {
		var path atomic.Value
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path.Store(r.URL.Path)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":[{"url":"https://cdn.example.test/azure.png"}]}`)
		}))
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("azure", "gpt-image-1", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		result, err := generator.CreateImage(ctx, req)
		if err != nil {
			t.Fatalf("azure dispatch: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/azure.png" ||
			path.Load() != "/openai/v1/images/generations" {
			t.Fatalf("azure result=%+v path=%v", result, path.Load())
		}
	})

	t.Run("fal", func(t *testing.T) {
		mock := &falQueueMock{}
		server := newFalQueueServer(t, mock)
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("fal", "fal-ai/flux/schnell", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		result, err := generator.CreateImage(ctx, req)
		if err != nil {
			t.Fatalf("fal dispatch: %v", err)
		}
		if result.ImageURL == "" || mock.submits[0].path != "/fal-ai/flux/schnell" {
			t.Fatalf("fal result=%+v submits=%+v", result, mock.submits)
		}
	})

	t.Run("replicate", func(t *testing.T) {
		mock := &replicateMock{}
		server := newReplicateServer(t, mock)
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("replicate", "owner/model", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		result, err := generator.CreateImage(ctx, req)
		if err != nil {
			t.Fatalf("replicate dispatch: %v", err)
		}
		mock.mu.Lock()
		defer mock.mu.Unlock()
		if result.ImageURL != "https://cdn.example.test/replicate.png" ||
			mock.predictions[0].path != "/models/owner/model/predictions" {
			t.Fatalf("replicate result=%+v predictions=%+v", result, mock.predictions)
		}
	})

	t.Run("vertexai", func(t *testing.T) {
		var path atomic.Value
		var authHeader atomic.Value
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path.Store(r.URL.Path)
			authHeader.Store(r.Header.Get("x-goog-api-key"))
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"inlineData":{"data":"eA==","mimeType":"image/png"}}]}}]}`)
		}))
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := app.CreateImageRequest{
			Provider: "vertexai", Model: "gemini-2.5-flash-image:image",
			Credentials: model.Credential{APIKey: "vertex-express-key", BaseURL: server.URL},
			Params:      app.ImageParams{Prompt: "p"},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		result, err := generator.CreateImage(ctx, req)
		if err != nil {
			t.Fatalf("vertexai dispatch: %v", err)
		}
		if result.ImageURL != "data:image/png;base64,eA==" ||
			path.Load() != "/v1beta1/publishers/google/models/gemini-2.5-flash-image:generateContent" ||
			authHeader.Load() != "vertex-express-key" {
			t.Fatalf("vertex result=%+v path=%v auth=%v", result, path.Load(), authHeader.Load())
		}
	})

	t.Run("comfyui remains unsupported and unknown provider stays typed", func(t *testing.T) {
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("comfyui", "image-model", "http://127.0.0.1:9")
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindImageUnsupported)
		if !strings.Contains(typed.Message, "dedicated override") {
			t.Fatalf("comfyui error = %+v", typed)
		}
		unknown := baseImageRequest("missing-provider", "m", "http://127.0.0.1:9")
		unknown.Params = app.ImageParams{Prompt: "p"}
		_, err = generator.CreateImage(context.Background(), unknown)
		requireErrorKind(t, err, app.ErrorKindUnknownProvider)
	})
}
