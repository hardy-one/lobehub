package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
)

// imageResponseError is an internal malformed-response failure. The generator
// wraps it as ErrorKindImageResponseInvalid.
type imageResponseError struct {
	message string
}

func (e *imageResponseError) Error() string { return e.message }

func invalidImageResponse(message string) error {
	return &imageResponseError{message: message}
}

type imageAPIEnvelope struct {
	Data         json.RawMessage `json:"data"`
	OutputFormat string          `json:"output_format"`
	Usage        json.RawMessage `json:"usage"`
	Error        json.RawMessage `json:"error"`
}

type imageAPIItem struct {
	B64JSON string `json:"b64_json"`
	URL     string `json:"url"`
	Width   *int   `json:"width"`
	Height  *int   `json:"height"`
}

type rawImageUsage struct {
	InputTokens        *int64 `json:"input_tokens"`
	OutputTokens       *int64 `json:"output_tokens"`
	TotalTokens        *int64 `json:"total_tokens"`
	InputTokensDetails *struct {
		TextTokens  *int64 `json:"text_tokens"`
		ImageTokens *int64 `json:"image_tokens"`
	} `json:"input_tokens_details"`
}

func int64Ptr(value int64) *int64 { return &value }

func hasJSONValue(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

// decodeImageBusinessError maps a provider error envelope embedded in a 2xx
// response through the same protocol decoder used for non-2xx responses.
func decodeImageBusinessError(
	body []byte,
	status int,
	header http.Header,
) *protocol.Error {
	if status == 0 {
		status = http.StatusOK
	}
	return protocol.DecodeHTTPError(&http.Response{
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		StatusCode: status,
		Header:     header,
		Body:       io.NopCloser(bytes.NewReader(body)),
	})
}

// parseImagesResponse implements the baseline Images API response contract
// (packages/model-runtime/src/core/openaiCompatible/createImage.ts:118-168):
// data must be a non-empty array, the first item non-null with b64_json or
// url, b64_json is wrapped into a data URI with a MIME type resolved from
// response.output_format -> requested output_format -> image/png, and usage is
// converted with convertOpenAIImageUsage semantics.
func parseImagesResponse(
	body []byte,
	requestedOutputFormat string,
	params ImageParams,
	status int,
	header http.Header,
) (*CreateImageResponse, *protocol.Error, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, nil, invalidImageResponse("Invalid image response: empty response body")
	}

	var envelope imageAPIEnvelope
	if err := json.Unmarshal(trimmed, &envelope); err != nil {
		return nil, nil, invalidImageResponse("Invalid image response: malformed JSON")
	}
	if hasJSONValue(envelope.Error) {
		return nil, decodeImageBusinessError(trimmed, status, header), nil
	}

	rawData := bytes.TrimSpace(envelope.Data)
	if len(rawData) == 0 || bytes.Equal(rawData, []byte("null")) || rawData[0] != '[' {
		return nil, nil, invalidImageResponse(
			"Invalid image response: missing or empty data array",
		)
	}
	var items []json.RawMessage
	if err := json.Unmarshal(rawData, &items); err != nil || len(items) == 0 {
		return nil, nil, invalidImageResponse(
			"Invalid image response: missing or empty data array",
		)
	}
	firstRaw := bytes.TrimSpace(items[0])
	if len(firstRaw) == 0 || bytes.Equal(firstRaw, []byte("null")) {
		return nil, nil, invalidImageResponse(
			"Invalid image response: first data item is null or undefined",
		)
	}
	if firstRaw[0] != '{' {
		return nil, nil, invalidImageResponse(
			"Invalid image response: malformed data item",
		)
	}
	var item imageAPIItem
	if err := json.Unmarshal(firstRaw, &item); err != nil {
		return nil, nil, invalidImageResponse(
			"Invalid image response: malformed data item",
		)
	}

	var imageURL string
	switch {
	case item.B64JSON != "":
		mimeType := resolveImageOutputMimeType(
			strings.ToLower(envelope.OutputFormat),
			strings.ToLower(requestedOutputFormat),
		)
		imageURL = "data:" + mimeType + ";base64," + item.B64JSON
	case item.URL != "":
		imageURL = item.URL
	default:
		return nil, nil, invalidImageResponse(
			"Invalid image response: missing both b64_json and url fields",
		)
	}

	result := &CreateImageResponse{ImageURL: imageURL}
	if item.Width != nil && *item.Width > 0 {
		result.Width = *item.Width
	} else if params.Width != nil && *params.Width > 0 {
		result.Width = *params.Width
	}
	if item.Height != nil && *item.Height > 0 {
		result.Height = *item.Height
	} else if params.Height != nil && *params.Height > 0 {
		result.Height = *params.Height
	}

	if hasJSONValue(envelope.Usage) {
		usage, err := convertOpenAIImageUsage(envelope.Usage)
		if err != nil {
			return nil, nil, invalidImageResponse("Invalid image response: malformed usage")
		}
		result.ModelUsage = usage
	}
	return result, nil, nil
}

// convertOpenAIImageUsage mirrors convertOpenAIImageUsage in
// packages/model-runtime/src/core/usageConverters/openai.ts:211-233: missing
// input_tokens_details counts the whole input as text, output tokens are image
// tokens, and a zero/missing total_tokens falls back to input + output.
func convertOpenAIImageUsage(raw json.RawMessage) (*ModelUsage, error) {
	var usage rawImageUsage
	if err := json.Unmarshal(raw, &usage); err != nil {
		return nil, err
	}
	totalInput := int64(0)
	if usage.InputTokens != nil {
		totalInput = *usage.InputTokens
	}
	totalOutput := int64(0)
	if usage.OutputTokens != nil {
		totalOutput = *usage.OutputTokens
	}
	inputImage := int64(0)
	inputText := totalInput
	if usage.InputTokensDetails != nil {
		if usage.InputTokensDetails.ImageTokens != nil {
			inputImage = *usage.InputTokensDetails.ImageTokens
		}
		if usage.InputTokensDetails.TextTokens != nil {
			inputText = *usage.InputTokensDetails.TextTokens
		}
	}
	total := totalInput + totalOutput
	if usage.TotalTokens != nil && *usage.TotalTokens != 0 {
		total = *usage.TotalTokens
	}
	return &ModelUsage{
		InputTextTokens:   int64Ptr(inputText),
		InputImageTokens:  int64Ptr(inputImage),
		OutputImageTokens: int64Ptr(totalOutput),
		TotalInputTokens:  int64Ptr(totalInput),
		TotalOutputTokens: int64Ptr(totalOutput),
		TotalTokens:       int64Ptr(total),
	}, nil
}

type chatImageEnvelope struct {
	Choices []struct {
		Message *struct {
			Images []struct {
				ImageURL *struct {
					URL string `json:"url"`
				} `json:"image_url"`
			} `json:"images"`
		} `json:"message"`
	} `json:"choices"`
	Usage json.RawMessage `json:"usage"`
	Error json.RawMessage `json:"error"`
}

type rawChatUsage struct {
	PromptTokens        *int64 `json:"prompt_tokens"`
	CompletionTokens    *int64 `json:"completion_tokens"`
	TotalTokens         *int64 `json:"total_tokens"`
	PromptTokensDetails *struct {
		CachedTokens *int64 `json:"cached_tokens"`
		AudioTokens  *int64 `json:"audio_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionTokensDetails *struct {
		ReasoningTokens *int64 `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

// parseChatImagesResponse implements the baseline chat image response shape
// (packages/model-runtime/src/core/openaiCompatible/createImage.ts:244-267):
// choices[0].message.images[0].image_url.url. Extension: multiple returned
// images are also exposed in Layers in message order. Usage, when present, is
// normalized with OpenAI chat converter semantics.
func parseChatImagesResponse(
	body []byte,
	params ImageParams,
	status int,
	header http.Header,
) (*CreateImageResponse, *protocol.Error, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, nil, invalidImageResponse("Invalid image response: empty response body")
	}
	var envelope chatImageEnvelope
	if err := json.Unmarshal(trimmed, &envelope); err != nil {
		return nil, nil, invalidImageResponse("Invalid image response: malformed JSON")
	}
	if hasJSONValue(envelope.Error) {
		return nil, decodeImageBusinessError(trimmed, status, header), nil
	}
	if len(envelope.Choices) == 0 || envelope.Choices[0].Message == nil {
		return nil, nil, invalidImageResponse("No message in chat completion response")
	}
	images := envelope.Choices[0].Message.Images
	if len(images) == 0 {
		return nil, nil, invalidImageResponse("No image generated in chat completion response")
	}
	first := images[0]
	if first.ImageURL == nil || first.ImageURL.URL == "" {
		return nil, nil, invalidImageResponse("No image generated in chat completion response")
	}

	result := &CreateImageResponse{ImageURL: first.ImageURL.URL}
	for _, image := range images {
		if image.ImageURL == nil || image.ImageURL.URL == "" {
			continue
		}
		result.Layers = append(result.Layers, ImageLayer{ImageURL: image.ImageURL.URL})
	}
	if len(result.Layers) == 1 {
		result.Layers = nil
	}
	if params.Width != nil && *params.Width > 0 {
		result.Width = *params.Width
	}
	if params.Height != nil && *params.Height > 0 {
		result.Height = *params.Height
	}
	if hasJSONValue(envelope.Usage) {
		usage, err := convertOpenAIChatUsage(envelope.Usage)
		if err != nil {
			return nil, nil, invalidImageResponse("Invalid image response: malformed usage")
		}
		result.ModelUsage = usage
	}
	return result, nil, nil
}

func convertOpenAIChatUsage(raw json.RawMessage) (*ModelUsage, error) {
	var usage rawChatUsage
	if err := json.Unmarshal(raw, &usage); err != nil {
		return nil, err
	}
	prompt := int64(0)
	if usage.PromptTokens != nil {
		prompt = *usage.PromptTokens
	}
	completion := int64(0)
	if usage.CompletionTokens != nil {
		completion = *usage.CompletionTokens
	}
	audio := int64(0)
	cached := int64(0)
	if usage.PromptTokensDetails != nil {
		if usage.PromptTokensDetails.AudioTokens != nil {
			audio = *usage.PromptTokensDetails.AudioTokens
		}
		if usage.PromptTokensDetails.CachedTokens != nil {
			cached = *usage.PromptTokensDetails.CachedTokens
		}
	}
	reasoning := int64(0)
	if usage.CompletionTokensDetails != nil && usage.CompletionTokensDetails.ReasoningTokens != nil {
		reasoning = *usage.CompletionTokensDetails.ReasoningTokens
	}
	inputText := prompt - audio
	if inputText < 0 {
		inputText = 0
	}
	outputText := completion - reasoning
	if outputText < 0 {
		outputText = 0
	}
	total := prompt + completion
	if usage.TotalTokens != nil && *usage.TotalTokens != 0 {
		total = *usage.TotalTokens
	}
	modelUsage := &ModelUsage{
		InputTextTokens:       int64Ptr(inputText),
		OutputTextTokens:      int64Ptr(outputText),
		TotalInputTokens:      int64Ptr(prompt),
		TotalOutputTokens:     int64Ptr(completion),
		TotalTokens:           int64Ptr(total),
		OutputReasoningTokens: int64Ptr(reasoning),
	}
	if cached != 0 {
		modelUsage.InputCachedTokens = int64Ptr(cached)
	}
	if audio != 0 {
		modelUsage.InputAudioTokens = int64Ptr(audio)
	}
	return modelUsage, nil
}
