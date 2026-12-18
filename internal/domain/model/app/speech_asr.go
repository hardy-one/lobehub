package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

type resolvedAudio struct {
	data     []byte
	filename string
	mimeType string
}

var audioExtensionMIMETypes = map[string]string{
	".aac":  "audio/aac",
	".flac": "audio/flac",
	".l16":  "audio/pcm",
	".m4a":  "audio/mp4",
	".mp3":  "audio/mpeg",
	".mp4":  "audio/mp4",
	".oga":  "audio/ogg",
	".ogg":  "audio/ogg",
	".opus": "audio/ogg",
	".pcm":  "audio/pcm",
	".wav":  "audio/wav",
	".webm": "audio/webm",
}

func normalizeAudioContentType(raw string) string {
	value := strings.TrimSpace(raw)
	if index := strings.IndexByte(value, ';'); index >= 0 {
		value = value[:index]
	}
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "":
		return ""
	case "audio/mp3", "audio/x-mp3", "audio/mpeg", "audio/mpeg3", "audio/x-mpeg":
		return "audio/mpeg"
	case "audio/wav", "audio/wave", "audio/x-wav", "audio/x-wave":
		return "audio/wav"
	case "audio/flac", "audio/x-flac":
		return "audio/flac"
	case "audio/ogg", "application/ogg":
		return "audio/ogg"
	case "audio/mp4", "audio/m4a", "audio/x-m4a", "video/mp4":
		return "audio/mp4"
	case "audio/pcm", "audio/l16", "audio/x-pcm":
		return "audio/pcm"
	case "audio/x-aac":
		return "audio/aac"
	}
	if strings.HasPrefix(value, "audio/") {
		return value
	}
	return ""
}

// sniffAudioMimeType detects common audio containers from magic bytes. Byte
// sniffing prefers the real payload over a declared Content-Type, matching
// resolveReferenceMimeType for images.
func sniffAudioMimeType(data []byte) string {
	switch {
	case len(data) >= 12 && bytes.HasPrefix(data, []byte("RIFF")) &&
		bytes.Equal(data[8:12], []byte("WAVE")):
		return "audio/wav"
	case len(data) >= 4 && bytes.HasPrefix(data, []byte("fLaC")):
		return "audio/flac"
	case len(data) >= 4 && bytes.HasPrefix(data, []byte("OggS")):
		return "audio/ogg"
	case len(data) >= 8 && bytes.Equal(data[4:8], []byte("ftyp")):
		return "audio/mp4"
	case len(data) >= 4 && bytes.Equal(data[:4], []byte{0x1a, 0x45, 0xdf, 0xa3}):
		return "audio/webm"
	case len(data) >= 3 && bytes.HasPrefix(data, []byte("ID3")):
		return "audio/mpeg"
	case len(data) >= 2 && data[0] == 0xff && data[1]&0xe0 == 0xe0:
		// ADTS AAC has layer bits 00; MPEG audio frames have a non-zero layer.
		if data[1]&0x06 == 0 {
			return "audio/aac"
		}
		return "audio/mpeg"
	default:
		return ""
	}
}

func audioMimeFromFilename(filename string) string {
	ext := strings.ToLower(path.Ext(strings.TrimSpace(filename)))
	if ext == "" {
		return ""
	}
	return audioExtensionMIMETypes[ext]
}

func resolveAudioMimeType(data []byte, declared string, filename string) (string, error) {
	if sniffed := sniffAudioMimeType(data); sniffed != "" {
		return sniffed, nil
	}
	if strings.TrimSpace(declared) != "" {
		if normalized := normalizeAudioContentType(declared); normalized != "" {
			return normalized, nil
		}
		return "", errors.New("audio has an unsupported content type")
	}
	if fromName := audioMimeFromFilename(filename); fromName != "" {
		return fromName, nil
	}
	return "", errors.New("audio has an unsupported content type")
}

func decodeBase64Audio(encoded string) ([]byte, error) {
	if strings.TrimSpace(encoded) == "" {
		return nil, errors.New("Audio URL doesn't contain base64 data")
	}
	cleaned := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\r', '\n':
			return -1
		default:
			return r
		}
	}, encoded)
	decoded, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(cleaned, "="))
	}
	if err != nil || len(decoded) == 0 {
		return nil, errors.New("Audio URL doesn't contain base64 data")
	}
	return decoded, nil
}

func audioReferenceFailed(info runtimeErrorInfo, err error) *Error {
	if err == nil {
		return info.err(ErrorKindAudioReferenceFailed, "audio source failed", nil)
	}
	if isCanceledError(err) {
		return canceledRequestError(info, err)
	}
	var refErr *referenceImageError
	if errors.As(err, &refErr) {
		if refErr.kind == referenceErrorBlocked {
			return info.err(
				ErrorKindAudioReferenceBlocked,
				"audio destination blocked by SSRF policy",
				nil,
			)
		}
		return info.err(ErrorKindAudioReferenceFailed, refErr.message, nil)
	}
	return info.err(ErrorKindAudioReferenceFailed, "audio source failed", nil)
}

func (s *SpeechRuntime) resolveASRAudio(
	ctx context.Context,
	payload ASRPayload,
	info runtimeErrorInfo,
) (*resolvedAudio, *Error) {
	hasBytes := len(payload.File) > 0
	hasURL := strings.TrimSpace(payload.FileURL) != ""
	if hasBytes && hasURL {
		return nil, info.err(
			ErrorKindInvalidInput,
			"provide either file bytes or fileUrl, not both",
			nil,
		)
	}
	if !hasBytes && !hasURL {
		return nil, info.err(ErrorKindInvalidInput, "audio file is required", nil)
	}

	var (
		data        []byte
		declared    = payload.ContentType
		filename    = strings.TrimSpace(payload.FileName)
		sourceLabel = "audio"
	)
	if hasBytes {
		data = payload.File
		if int64(len(data)) > s.limits.MaxAudioBytes {
			return nil, info.err(
				ErrorKindAudioReferenceFailed,
				fmt.Sprintf("audio exceeds the %d-byte limit", s.limits.MaxAudioBytes),
				nil,
			)
		}
	} else {
		rawURL := strings.TrimSpace(payload.FileURL)
		if strings.HasPrefix(rawURL, "data:") {
			mimeType, base64Data := parseBase64DataURI(rawURL)
			if base64Data == "" {
				return nil, info.err(
					ErrorKindAudioReferenceFailed,
					"Audio URL doesn't contain base64 data",
					nil,
				)
			}
			decoded, decodeErr := decodeBase64Audio(base64Data)
			if decodeErr != nil {
				return nil, info.err(ErrorKindAudioReferenceFailed, decodeErr.Error(), nil)
			}
			if int64(len(decoded)) > s.limits.MaxAudioBytes {
				return nil, info.err(
					ErrorKindAudioReferenceFailed,
					fmt.Sprintf("audio exceeds the %d-byte limit", s.limits.MaxAudioBytes),
					nil,
				)
			}
			data = decoded
			if declared == "" {
				declared = mimeType
			}
		} else {
			parsed, parseErr := url.Parse(rawURL)
			if parseErr != nil || parsed.Scheme == "" {
				return nil, info.err(ErrorKindAudioReferenceFailed, "unsupported audio URL", nil)
			}
			scheme := strings.ToLower(parsed.Scheme)
			if scheme != "http" && scheme != "https" {
				return nil, info.err(ErrorKindAudioReferenceFailed, "unsupported audio URL", nil)
			}
			fetched, contentType, fetchErr := fetchProtectedResource(
				ctx,
				rawURL,
				sourceLabel,
				s.limits.MaxAudioBytes,
				s.limits.FetchTimeout,
				s.ssrfClient,
			)
			if fetchErr != nil {
				return nil, audioReferenceFailed(info, fetchErr)
			}
			data = fetched
			if declared == "" {
				declared = contentType
			}
			if filename == "" {
				if base := path.Base(parsed.Path); base != "" && base != "." && base != "/" {
					filename = base
				}
			}
		}
	}

	if filename == "" {
		filename = "audio"
	}
	mimeType, mimeErr := resolveAudioMimeType(data, declared, filename)
	if mimeErr != nil {
		return nil, info.err(ErrorKindAudioReferenceFailed, mimeErr.Error(), nil)
	}
	return &resolvedAudio{
		data:     data,
		filename: filename,
		mimeType: mimeType,
	}, nil
}

func buildASRMultipartBody(
	payload ASRPayload,
	requestModel string,
	responseFormat string,
	audio *resolvedAudio,
) ([]byte, string, error) {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)

	if err := writer.WriteField("model", requestModel); err != nil {
		return nil, "", err
	}
	if payload.Language != "" {
		if err := writer.WriteField("language", payload.Language); err != nil {
			return nil, "", err
		}
	}
	if payload.Prompt != "" {
		if err := writer.WriteField("prompt", payload.Prompt); err != nil {
			return nil, "", err
		}
	}
	if responseFormat != "" {
		if err := writer.WriteField("response_format", responseFormat); err != nil {
			return nil, "", err
		}
	}
	if payload.Temperature != nil {
		if err := writer.WriteField(
			"temperature",
			strconv.FormatFloat(*payload.Temperature, 'f', -1, 64),
		); err != nil {
			return nil, "", err
		}
	}

	header := make(textproto.MIMEHeader)
	header.Set(
		"Content-Disposition",
		fmt.Sprintf(`form-data; name="file"; filename=%q`, audio.filename),
	)
	header.Set("Content-Type", audio.mimeType)
	part, err := writer.CreatePart(header)
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(audio.data); err != nil {
		return nil, "", err
	}
	if err := writer.Close(); err != nil {
		return nil, "", err
	}
	return buffer.Bytes(), writer.FormDataContentType(), nil
}

type asrResponseEnvelope struct {
	Text     *string         `json:"text"`
	Task     string          `json:"task"`
	Language string          `json:"language"`
	Duration *float64        `json:"duration"`
	Segments []ASRSegment    `json:"segments"`
	Usage    json.RawMessage `json:"usage"`
	Error    json.RawMessage `json:"error"`
}

func convertOpenAITranscriptionUsage(raw json.RawMessage) *ModelUsage {
	if !hasJSONValue(raw) {
		return nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil
	}
	inputFloat, ok := decodeSpeechUsageNumber(fields["input_tokens"])
	if !ok {
		return nil
	}
	inputTokens := int64(inputFloat)
	inputText := int64(0)
	inputAudio := int64(0)
	audioTokensReported := false
	if detailsRaw, exists := fields["input_token_details"]; exists && hasJSONValue(detailsRaw) {
		var details map[string]json.RawMessage
		if json.Unmarshal(detailsRaw, &details) == nil {
			if value, ok := decodeSpeechUsageNumber(details["text_tokens"]); ok {
				inputText = int64(value)
			}
			if value, ok := decodeSpeechUsageNumber(details["audio_tokens"]); ok {
				inputAudio = int64(value)
				audioTokensReported = true
			}
		}
	}
	if !audioTokensReported {
		inputAudio = inputTokens - inputText
		if inputAudio < 0 {
			inputAudio = 0
		}
	}
	outputTokens := int64(0)
	if value, ok := decodeSpeechUsageNumber(fields["output_tokens"]); ok {
		outputTokens = int64(value)
	}
	totalTokens := inputTokens + outputTokens
	if value, ok := decodeSpeechUsageNumber(fields["total_tokens"]); ok {
		totalTokens = int64(value)
	}
	return &ModelUsage{
		InputAudioTokens:  int64Ptr(inputAudio),
		InputTextTokens:   int64Ptr(inputText),
		OutputTextTokens:  int64Ptr(outputTokens),
		TotalInputTokens:  int64Ptr(inputTokens),
		TotalOutputTokens: int64Ptr(outputTokens),
		TotalTokens:       int64Ptr(totalTokens),
	}
}

func (s *SpeechRuntime) parseTranscriptionResponse(
	body []byte,
	responseFormat string,
	status int,
	header http.Header,
	manifest providers.Provider,
	resolution *Resolution,
	info runtimeErrorInfo,
) (*ASRResponse, *Error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, info.err(
			ErrorKindSpeechResponseInvalid,
			"Invalid transcription response: empty response body",
			nil,
		)
	}
	contentType := strings.ToLower(header.Get("Content-Type"))
	isTextFormat := responseFormat == "text" || responseFormat == "srt" || responseFormat == "vtt"
	looksJSON := strings.Contains(contentType, "json") || trimmed[0] == '{' || trimmed[0] == '"'
	if isTextFormat && !looksJSON {
		return &ASRResponse{Text: string(body)}, nil
	}
	if trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(trimmed, &text); err != nil {
			return nil, info.err(
				ErrorKindSpeechResponseInvalid,
				"Invalid transcription response: malformed JSON",
				err,
			)
		}
		return &ASRResponse{Text: text}, nil
	}

	var envelope asrResponseEnvelope
	if err := json.Unmarshal(trimmed, &envelope); err != nil {
		if isTextFormat {
			return &ASRResponse{Text: string(body)}, nil
		}
		return nil, info.err(
			ErrorKindSpeechResponseInvalid,
			"Invalid transcription response: malformed JSON",
			err,
		)
	}
	if hasJSONValue(envelope.Error) && envelope.Text == nil {
		protoErr := decodeImageBusinessError(trimmed, status, header)
		return nil, mapProviderUpstreamError(manifest, resolution, info, protoErr, ErrorKindUpstreamBiz)
	}
	if envelope.Text == nil {
		return nil, info.err(
			ErrorKindSpeechResponseInvalid,
			"Invalid transcription response: missing text field",
			nil,
		)
	}

	result := &ASRResponse{
		Text:     *envelope.Text,
		Task:     envelope.Task,
		Language: envelope.Language,
		Duration: envelope.Duration,
		Segments: envelope.Segments,
	}
	if hasJSONValue(envelope.Usage) {
		result.Usage = convertOpenAITranscriptionUsage(envelope.Usage)
	}
	return result, nil
}

// Transcribe runs one OpenAI-compatible multipart POST
// /audio/transcriptions request. Every failure is a typed *Error.
func (s *SpeechRuntime) Transcribe(
	ctx context.Context,
	payload ASRPayload,
) (*ASRResponse, error) {
	if s == nil {
		return nil, &Error{Kind: ErrorKindInvalidInput, Message: "speech runtime is nil"}
	}
	if ctx == nil {
		ctx = context.Background()
	}

	providerID := strings.TrimSpace(payload.Provider)
	modelID := strings.TrimSpace(payload.Model)
	secrets := make([]string, 0, 2)
	if payload.Credentials.APIKey != "" {
		secrets = append(secrets, payload.Credentials.APIKey)
	}

	ctx, span := s.tracer.Start(
		ctx,
		"model.speech.transcribe",
		trace.WithAttributes(
			attribute.String("provider", providerID),
			attribute.String("model", modelID),
		),
	)
	defer span.End()
	setAttemptSpanAttributes(span, payload.Attempt)

	result, err := s.transcribe(ctx, payload, span, &secrets)
	if err != nil {
		recordSpanError(span, err, secrets...)
		return nil, err
	}
	span.SetStatus(codes.Ok, "")
	return result, nil
}

func (s *SpeechRuntime) transcribe(
	ctx context.Context,
	payload ASRPayload,
	span trace.Span,
	secrets *[]string,
) (*ASRResponse, *Error) {
	providerID := strings.TrimSpace(payload.Provider)
	modelID := strings.TrimSpace(payload.Model)
	info := runtimeErrorInfo{
		provider: providerID,
		model:    modelID,
		secrets:  append([]string(nil), (*secrets)...),
	}
	if providerID == "" {
		return nil, info.err(ErrorKindInvalidInput, "provider is required", nil)
	}
	if modelID == "" {
		return nil, info.err(ErrorKindInvalidInput, "model is required", nil)
	}

	manifest, ok := s.registry.Get(providerID)
	if !ok {
		return nil, info.err(
			ErrorKindUnknownProvider,
			fmt.Sprintf("unknown provider %q", providerID),
			nil,
		)
	}
	info.provider = manifest.ID
	info.authScheme = manifest.AuthScheme
	info.protocol = manifest.Protocol

	if gap, exists := asrOverrideGapProviders[manifest.ID]; exists {
		return nil, info.err(
			ErrorKindSpeechUnsupported,
			fmt.Sprintf(
				"provider %q transcription path requires a dedicated override (%s) that is not implemented",
				manifest.ID,
				gap,
			),
			nil,
		)
	}
	if manifest.Protocol == providers.ProtocolAdapter {
		return nil, info.err(
			ErrorKindSpeechUnsupported,
			fmt.Sprintf(
				"provider %q requires dedicated adapter %q, which is not implemented",
				manifest.ID,
				manifest.Adapter,
			),
			nil,
		)
	}
	if !isOpenAIFamily(manifest.Protocol) {
		return nil, info.err(
			ErrorKindSpeechUnsupported,
			fmt.Sprintf(
				"provider %q protocol %q is not OpenAI-compatible for speech",
				manifest.ID,
				manifest.Protocol,
			),
			nil,
		)
	}
	if !manifest.Capabilities.STT {
		return nil, info.err(
			ErrorKindSpeechUnsupported,
			fmt.Sprintf("provider %q does not support speech transcription", manifest.ID),
			nil,
		)
	}

	responseFormat, formatOK := normalizeResponseFormat(payload.ResponseFormat)
	if !formatOK {
		return nil, info.err(
			ErrorKindInvalidInput,
			fmt.Sprintf("invalid responseFormat %q", payload.ResponseFormat),
			nil,
		)
	}
	if payload.Temperature != nil && (*payload.Temperature < 0 || *payload.Temperature > 1) {
		return nil, info.err(
			ErrorKindInvalidInput,
			"temperature must be between 0 and 1",
			nil,
		)
	}
	hasBytes := len(payload.File) > 0
	hasURL := strings.TrimSpace(payload.FileURL) != ""
	if hasBytes && hasURL {
		return nil, info.err(
			ErrorKindInvalidInput,
			"provide either file bytes or fileUrl, not both",
			nil,
		)
	}
	if !hasBytes && !hasURL {
		return nil, info.err(ErrorKindInvalidInput, "audio file is required", nil)
	}

	requestModel := strings.TrimSpace(payload.RequestModel)
	if requestModel == "" {
		requestModel = modelID
	}

	resolution, assembly, err := s.assembleSpeech(
		ctx,
		span,
		speechCallInput{
			Provider:           manifest.ID,
			Model:              modelID,
			RequestModel:       requestModel,
			Credentials:        payload.Credentials,
			EncryptedKeyVaults: payload.EncryptedKeyVaults,
			ExtraHeaders:       payload.ExtraHeaders,
			UserID:             payload.UserID,
			WorkspaceID:        payload.WorkspaceID,
			Attempt:            payload.Attempt,
		},
		manifest,
		&info,
		secrets,
	)
	if err != nil {
		return nil, err
	}

	audio, audioErr := s.resolveASRAudio(ctx, payload, info)
	if audioErr != nil {
		return nil, audioErr
	}
	body, contentType, buildErr := buildASRMultipartBody(payload, requestModel, responseFormat, audio)
	if buildErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode transcription request", buildErr)
	}
	endpoint, joinErr := protocol.JoinURL(assembly.BaseURL, "/audio/transcriptions")
	if joinErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to build transcription request URL", nil)
	}
	headers := speechRequestHeaders(ctx, assembly, contentType, "application/json")
	response, typedErr := s.executeSpeechRequest(ctx, endpoint, body, headers, info)
	if typedErr != nil {
		return nil, typedErr
	}
	defer func() {
		_ = response.Body.Close()
	}()

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		protoErr := protocol.DecodeHTTPError(response)
		return nil, mapProviderUpstreamError(manifest, resolution, info, protoErr, ErrorKindUpstreamHTTP)
	}
	payloadBytes, readErr := s.readSpeechResponseBody(ctx, response, info)
	if readErr != nil {
		return nil, readErr
	}
	return s.parseTranscriptionResponse(
		payloadBytes,
		responseFormat,
		response.StatusCode,
		response.Header,
		manifest,
		resolution,
		info,
	)
}
