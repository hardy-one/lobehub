package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

const (
	doubaoSpeechDefaultBaseURL    = "https://openspeech.bytedance.com"
	doubaoSpeechDefaultVoiceID    = "zh_female_vv_uranus_bigtts"
	doubaoSpeechMaxInputChars     = 4096
	doubaoSpeechDoneCode          = 20000000
	doubaoSpeechMaxFallbackLogLen = 500
)

var (
	doubaoSpeechCloneResources = map[string]string{
		"seed-tts-1.0":         "seed-icl-1.0",
		"seed-tts-1.0-concurr": "seed-icl-1.0-concurr",
		"seed-tts-2.0":         "seed-icl-2.0",
	}
	doubaoSpeechResourcesOrdered = []string{
		"seed-tts-1.0",
		"seed-tts-1.0-concurr",
		"seed-tts-2.0",
		"seed-icl-1.0",
		"seed-icl-1.0-concurr",
		"seed-icl-2.0",
	}
	doubaoSpeechResources = func() map[string]struct{} {
		out := make(map[string]struct{}, len(doubaoSpeechResourcesOrdered))
		for _, resource := range doubaoSpeechResourcesOrdered {
			out[resource] = struct{}{}
		}
		return out
	}()
	doubaoSpeechVoiceIDs = map[string]struct{}{
		"zh_female_vv_uranus_bigtts":                    {},
		"zh_female_xiaohe_uranus_bigtts":                {},
		"zh_male_m191_uranus_bigtts":                    {},
		"zh_male_taocheng_uranus_bigtts":                {},
		"zh_female_tuanzi_uranus_bigtts":                {},
		"zh_female_shuangkuaisisi_uranus_bigtts":        {},
		"zh_female_cancan_uranus_bigtts":                {},
		"zh_female_qingxinnvsheng_uranus_bigtts":        {},
		"zh_female_kefunvsheng_uranus_bigtts":           {},
		"zh_male_shenyeboke_uranus_bigtts":              {},
		"en_male_tim_uranus_bigtts":                     {},
		"en_female_dacey_uranus_bigtts":                 {},
		"en_female_stokie_uranus_bigtts":                {},
		"en_male_alex_uranus_bigtts":                    {},
		"en_female_authoritative-british_uranus_bigtts": {},
		"en_male_ryan_uranus_bigtts":                    {},
	}
	doubaoSpeechFormats = map[TTSAudioFormat]string{
		TTSFormatMP3:  "mp3",
		TTSFormatOpus: "ogg_opus",
		TTSFormatPCM:  "pcm",
		TTSFormatWAV:  "wav",
	}
	doubaoRatePattern             = regexp.MustCompile(`(?i)quota exceeded for types:\s*concurrency|too many requests|rate limit`)
	doubaoQuotaPattern            = regexp.MustCompile(`(?i)quota exceeded|insufficient|balance|arrear|欠费|余额`)
	doubaoPermissionPattern       = regexp.MustCompile(`(?i)speaker permission denied|access denied`)
	doubaoInvalidKeyPattern       = regexp.MustCompile(`(?i)grant not found|invalid (?:api[\s_-]?key|x-api-key|token|app[\s_-]?id|access[\s_-]?key)|authenticat|unauthori[sz]ed|api key (?:is )?(?:invalid|not found)`)
	doubaoSpeakerMismatchPattern  = regexp.MustCompile(`(?i)mismatched with speaker`)
	doubaoSpeechSchemaSampleRates = []int{8000, 16000, 22050, 24000, 32000, 44100, 48000}
	doubaoSpeechSchemaFormats     = []string{"mp3", "opus", "wav", "pcm"}
)

type doubaoSpeechFrame struct {
	Code    *float64 `json:"code"`
	Data    *string  `json:"data"`
	Message string   `json:"message"`
	Header  *struct {
		Code    *float64 `json:"code"`
		Message string   `json:"message"`
	} `json:"header"`
	Usage *struct {
		TextWords *float64 `json:"text_words"`
	} `json:"usage"`
}

func normalizeDoubaoSpeechBaseURL(baseURL string) string {
	value := normalizeTrailingSlashes(baseURL)
	if value == "" {
		value = doubaoSpeechDefaultBaseURL
	}
	return strings.TrimSuffix(value, "/api/v3")
}

func jsRound(value float64) float64 {
	return math.Floor(value + 0.5)
}

func doubaoSpeechAuthHeaders(cred model.Credential) map[string]string {
	if key := strings.TrimSpace(cred.APIKey); key != "" {
		return map[string]string{"X-Api-Key": key}
	}
	appID := strings.TrimSpace(cred.AppID)
	accessToken := strings.TrimSpace(cred.AccessToken)
	if appID != "" && accessToken != "" {
		return map[string]string{
			"X-Api-Access-Key": accessToken,
			"X-Api-App-Id":     appID,
		}
	}
	return nil
}

func resolveDoubaoSpeechResource(modelID, speaker string) string {
	if strings.HasPrefix(speaker, "S_") {
		if resource, ok := doubaoSpeechCloneResources[modelID]; ok {
			return resource
		}
	}
	return modelID
}

func doubaoSpeechHashUID(userID string) string {
	if userID == "" {
		return "lobehub"
	}
	sum := sha256.Sum256([]byte(userID))
	return hex.EncodeToString(sum[:16])
}

type doubaoParamIssue struct {
	key    string
	reason string
}

func validateDoubaoSpeechParams(params TTSParams) []doubaoParamIssue {
	issues := make([]doubaoParamIssue, 0, 4)
	if params.Emotion != nil {
		issues = append(issues, doubaoParamIssue{"emotion", "not supported by this model"})
	}
	if params.Format != nil {
		if !stringInSlice(*params.Format, doubaoSpeechSchemaFormats) {
			issues = append(issues, doubaoParamIssue{
				"format",
				"must be one of " + strings.Join(doubaoSpeechSchemaFormats, ", "),
			})
		}
	}
	if params.Instructions != nil {
		issues = append(issues, doubaoParamIssue{"instructions", "not supported by this model"})
	}
	if params.Pitch != nil {
		if *params.Pitch < -12 || *params.Pitch > 12 {
			issues = append(issues, doubaoParamIssue{"pitch", "must be between -12 and 12"})
		}
	}
	if params.SampleRate != nil {
		if !intInSlice(*params.SampleRate, doubaoSpeechSchemaSampleRates) {
			values := make([]string, 0, len(doubaoSpeechSchemaSampleRates))
			for _, rate := range doubaoSpeechSchemaSampleRates {
				values = append(values, strconv.Itoa(rate))
			}
			issues = append(issues, doubaoParamIssue{
				"sampleRate",
				"must be one of " + strings.Join(values, ", "),
			})
		}
	}
	if params.Speed != nil {
		if *params.Speed < 0.5 || *params.Speed > 2 {
			issues = append(issues, doubaoParamIssue{"speed", "must be between 0.5 and 2"})
		}
	}
	if params.Volume != nil {
		if *params.Volume < 0.5 || *params.Volume > 2 {
			issues = append(issues, doubaoParamIssue{"volume", "must be between 0.5 and 2"})
		}
	}
	return issues
}

func doubaoSpeechParamError(info runtimeErrorInfo, message string) *Error {
	out := info.err(ErrorKindInvalidInput, message, nil)
	out.ErrorType = providers.ErrorProviderBiz
	return out
}

func buildDoubaoSpeechRequest(
	payload TextToSpeechPayload,
	uid string,
	info runtimeErrorInfo,
) (map[string]any, TTSAudioFormat, *Error) {
	params := ResolveTextToSpeechParams(payload)
	format := DefaultTTSAudioFormat
	if params.Format != nil {
		format = TTSAudioFormat(*params.Format)
	}
	upstreamFormat, ok := doubaoSpeechFormats[format]
	if !ok {
		return nil, "", doubaoSpeechParamError(
			info,
			fmt.Sprintf("Doubao Speech does not support the %q format", string(format)),
		)
	}
	speaker := strings.TrimSpace(payload.Voice)
	if speaker == "" {
		return nil, "", doubaoSpeechParamError(info, "Doubao Speech requires a voice id")
	}
	audioParams := map[string]any{"format": upstreamFormat}
	if format == TTSFormatOpus {
		if params.SampleRate != nil && *params.SampleRate != 48000 {
			return nil, "", doubaoSpeechParamError(
				info,
				fmt.Sprintf(
					"Doubao Speech opus is only produced at 48000 Hz; %d Hz is not supported",
					*params.SampleRate,
				),
			)
		}
		audioParams["sample_rate"] = 48000
	} else if params.SampleRate != nil {
		audioParams["sample_rate"] = *params.SampleRate
	}
	if params.Speed != nil {
		audioParams["speech_rate"] = int(jsRound((*params.Speed - 1) * 100))
	}
	if params.Volume != nil {
		audioParams["loudness_rate"] = int(jsRound((*params.Volume - 1) * 100))
	}

	reqParams := map[string]any{
		"audio_params": audioParams,
		"speaker":      speaker,
		"text":         payload.Input,
	}
	if params.Pitch != nil && *params.Pitch != 0 {
		encoded, err := json.Marshal(map[string]any{
			"post_process": map[string]any{"pitch": int(jsRound(*params.Pitch))},
		})
		if err != nil {
			return nil, "", doubaoSpeechParamError(info, "failed to encode speech request")
		}
		reqParams["additions"] = string(encoded)
	}
	return map[string]any{
		"req_params": reqParams,
		"user":       map[string]any{"uid": uid},
	}, format, nil
}

func splitDoubaoSpeechFrames(body string) []string {
	frames := make([]string, 0, 4)
	depth := 0
	inString := false
	escaped := false
	start := 0
	push := func(end int) {
		if end > len(body) {
			end = len(body)
		}
		if end <= start {
			start = end
			return
		}
		frame := strings.TrimSpace(body[start:end])
		if frame != "" {
			frames = append(frames, frame)
		}
		start = end
	}
	for i := 0; i < len(body); i++ {
		c := body[i]
		if inString {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			if depth == 0 {
				push(i)
			}
			depth++
		case '}':
			if depth > 0 {
				depth--
				if depth == 0 {
					push(i + 1)
				}
			}
		}
	}
	push(len(body))
	return frames
}

func parseDoubaoSpeechFrame(line string) *doubaoSpeechFrame {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || trimmed[0] != '{' {
		return nil
	}
	var frame doubaoSpeechFrame
	if err := json.Unmarshal([]byte(trimmed), &frame); err != nil {
		return nil
	}
	return &frame
}

func classifyDoubaoSpeechError(httpStatus int, message string) providers.ErrorType {
	switch {
	case doubaoRatePattern.MatchString(message):
		return providers.ErrorRateLimitExceeded
	case doubaoQuotaPattern.MatchString(message):
		return providers.ErrorInsufficientQuota
	case doubaoPermissionPattern.MatchString(message):
		return providers.ErrorPermissionDenied
	case doubaoInvalidKeyPattern.MatchString(message):
		return providers.ErrorInvalidAPIKey
	case httpStatus == 401:
		return providers.ErrorInvalidAPIKey
	case httpStatus == 403:
		return providers.ErrorPermissionDenied
	case httpStatus == 429:
		return providers.ErrorRateLimitExceeded
	default:
		return providers.ErrorProviderBiz
	}
}

func doubaoSpeechErrorHint(errorType providers.ErrorType, message string) string {
	if doubaoSpeakerMismatchPattern.MatchString(message) {
		return "The voice does not belong to this model version, or the Doubao Speech 2.0 service is not enabled for the account."
	}
	if errorType == providers.ErrorPermissionDenied {
		return "Enable the voice for this account in the Volcengine speech console, or pick another voice."
	}
	return ""
}

func doubaoSpeechFrameError(
	info runtimeErrorInfo,
	httpStatus int,
	frame *doubaoSpeechFrame,
	fallbackMessage string,
	logID string,
	kind ErrorKind,
) *Error {
	var code *float64
	if frame != nil {
		code = frame.Code
		if code == nil && frame.Header != nil {
			code = frame.Header.Code
		}
	}
	message := fallbackMessage
	if frame != nil {
		if frame.Message != "" {
			message = frame.Message
		} else if frame.Header != nil && frame.Header.Message != "" {
			message = frame.Header.Message
		}
	}
	errorType := classifyDoubaoSpeechError(httpStatus, message)
	hint := doubaoSpeechErrorHint(errorType, message)
	label := strconv.Itoa(httpStatus)
	codeValue := int64(0)
	if code != nil && *code != 0 {
		codeValue = int64(*code)
		label = fmt.Sprintf("%d, code %d", httpStatus, codeValue)
	}
	reason := message
	if hint != "" {
		reason = strings.TrimRight(reason, ".") + ". " + hint
	}
	codeText := ""
	if codeValue != 0 {
		codeText = strconv.FormatInt(codeValue, 10)
	}
	return newSpeechOverrideError(
		info,
		kind,
		errorType,
		fmt.Sprintf("Doubao Speech API error (%s): %s", label, reason),
		httpStatus,
		codeText,
		logID,
		nil,
	)
}

func (s *SpeechRuntime) textToSpeechDoubao(
	ctx context.Context,
	payload TextToSpeechPayload,
	manifest providers.Provider,
	span trace.Span,
	secrets *[]string,
) (*TextToSpeechResponse, *Error) {
	modelID := strings.TrimSpace(payload.Model)
	requestModel := strings.TrimSpace(payload.RequestModel)
	if requestModel == "" {
		requestModel = modelID
	}
	info := runtimeErrorInfo{provider: manifest.ID, model: modelID, secrets: append([]string(nil), (*secrets)...)}
	in := speechCallInput{
		Provider:           manifest.ID,
		Model:              modelID,
		RequestModel:       requestModel,
		Credentials:        payload.Credentials,
		EncryptedKeyVaults: payload.EncryptedKeyVaults,
		ExtraHeaders:       payload.ExtraHeaders,
		UserID:             payload.UserID,
		WorkspaceID:        payload.WorkspaceID,
		Attempt:            payload.Attempt,
	}
	cfg, err := s.setupSpeechOverride(
		ctx,
		span,
		in,
		manifest,
		&info,
		secrets,
		speechRequireDoubaoCredentials,
		normalizeDoubaoSpeechBaseURL,
	)
	if err != nil {
		return nil, err
	}
	info = runtimeErrorInfo{
		provider:   manifest.ID,
		model:      modelID,
		protocol:   manifest.Protocol,
		authScheme: manifest.AuthScheme,
		secrets:    append([]string(nil), (*secrets)...),
	}

	if _, ok := doubaoSpeechResources[requestModel]; !ok {
		return nil, doubaoSpeechParamError(
			info,
			fmt.Sprintf(
				"Unknown Doubao Speech model %q; expected one of %s",
				requestModel,
				strings.Join(doubaoSpeechResourcesOrdered, ", "),
			),
		)
	}

	// A caller-omitted voice may have been filled from another vendor's default.
	if payload.VoiceIsDefault {
		if _, known := doubaoSpeechVoiceIDs[payload.Voice]; !known {
			payload.Voice = doubaoSpeechDefaultVoiceID
		}
	}

	params := ResolveTextToSpeechParams(payload)
	if requestModel == "seed-tts-2.0" {
		if issues := validateDoubaoSpeechParams(params); len(issues) > 0 {
			parts := make([]string, 0, len(issues))
			for _, issue := range issues {
				parts = append(parts, fmt.Sprintf("params.%s %s", issue.key, issue.reason))
			}
			return nil, doubaoSpeechParamError(
				info,
				fmt.Sprintf("Doubao Speech %s: %s", requestModel, strings.Join(parts, "; ")),
			)
		}
	}

	inputCharacters := countTextToSpeechCharacters(payload.Input)
	if inputCharacters > doubaoSpeechMaxInputChars {
		return nil, doubaoSpeechParamError(
			info,
			fmt.Sprintf(
				"Doubao Speech input is %d characters; the limit is %d per request. Split the text into shorter requests.",
				inputCharacters,
				doubaoSpeechMaxInputChars,
			),
		)
	}
	if strings.TrimSpace(payload.Input) == "" {
		return nil, doubaoSpeechParamError(info, "Doubao Speech input is empty")
	}

	body, format, buildErr := buildDoubaoSpeechRequest(payload, doubaoSpeechHashUID(payload.UserID), info)
	if buildErr != nil {
		return nil, buildErr
	}
	reqParams := body["req_params"].(map[string]any)
	speaker := reqParams["speaker"].(string)
	resource := resolveDoubaoSpeechResource(requestModel, speaker)
	encoded, encodeErr := json.Marshal(body)
	if encodeErr != nil {
		return nil, info.err(ErrorKindInvalidInput, "failed to encode speech request", encodeErr)
	}

	endpoint := cfg.baseURL + "/api/v3/tts/unidirectional"
	headers := cfg.requestHeaders(doubaoSpeechAuthHeaders(cfg.cred))
	headers.Set("Content-Type", "application/json")
	headers.Set("X-Api-Request-Id", uuid.NewString())
	headers.Set("X-Api-Resource-Id", resource)
	headers.Set("X-Control-Require-Usage-Tokens-Return", "text_words")

	response, typedErr := s.executeSpeechMethod(ctx, http.MethodPost, endpoint, encoded, headers, info)
	if typedErr != nil {
		return nil, typedErr
	}
	defer closeSpeechResponse(response)
	responseBody, readErr := s.readSpeechResponseBody(ctx, response, info)
	if readErr != nil {
		return nil, readErr
	}
	logID := speechRequestID(response.Header, "x-tt-logid")
	responseText := string(responseBody)

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var frame *doubaoSpeechFrame
		if frames := splitDoubaoSpeechFrames(responseText); len(frames) > 0 {
			frame = parseDoubaoSpeechFrame(frames[0])
		}
		fallback := responseText
		if len(fallback) > doubaoSpeechMaxFallbackLogLen {
			runes := []rune(fallback)
			if len(runes) > doubaoSpeechMaxFallbackLogLen {
				fallback = string(runes[:doubaoSpeechMaxFallbackLogLen])
			}
		}
		if fallback == "" {
			fallback = http.StatusText(response.StatusCode)
		}
		if fallback == "" {
			fallback = "request failed"
		}
		return nil, doubaoSpeechFrameError(
			info,
			response.StatusCode,
			frame,
			fallback,
			logID,
			ErrorKindUpstreamHTTP,
		)
	}

	audio, textWords, parseErr := readDoubaoSpeechFrames(responseText, response.StatusCode, info, logID)
	if parseErr != nil {
		return nil, parseErr
	}
	tokenUsage := (*ModelUsage)(nil)
	if textWords != nil {
		value := int64(jsRound(*textWords))
		tokenUsage = &ModelUsage{InputCharacters: int64Ptr(value)}
	}
	usage := buildTextToSpeechUsage(payload.Input, false, false, "", false, tokenUsage)
	return &TextToSpeechResponse{
		Audio:  audio,
		Format: format,
		MIME:   TTSAudioMIME(string(format)),
		Usage:  usage,
	}, nil
}

func readDoubaoSpeechFrames(
	body string,
	httpStatus int,
	info runtimeErrorInfo,
	logID string,
) ([]byte, *float64, *Error) {
	chunks := make([][]byte, 0, 4)
	done := false
	var textWords *float64
	for _, line := range splitDoubaoSpeechFrames(body) {
		frame := parseDoubaoSpeechFrame(line)
		if frame == nil {
			return nil, nil, newSpeechOverrideError(
				info,
				ErrorKindSpeechResponseInvalid,
				providers.ErrorProviderBiz,
				"Doubao Speech returned an unreadable response frame",
				0,
				"",
				logID,
				nil,
			)
		}
		code := 0.0
		if frame.Code != nil {
			code = *frame.Code
		} else if frame.Header != nil && frame.Header.Code != nil {
			code = *frame.Header.Code
		}
		if int64(code) == doubaoSpeechDoneCode {
			done = true
			if frame.Usage != nil && frame.Usage.TextWords != nil {
				value := *frame.Usage.TextWords
				textWords = &value
			}
			break
		}
		if code != 0 {
			return nil, nil, doubaoSpeechFrameError(
				info,
				httpStatus,
				frame,
				"synthesis failed",
				logID,
				ErrorKindUpstreamBiz,
			)
		}
		if frame.Data != nil && *frame.Data != "" {
			decoded, err := base64.StdEncoding.DecodeString(*frame.Data)
			if err != nil {
				decoded, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(*frame.Data, "="))
			}
			if err != nil {
				return nil, nil, newSpeechOverrideError(
					info,
					ErrorKindSpeechResponseInvalid,
					providers.ErrorProviderBiz,
					"Doubao Speech returned malformed audio data",
					0,
					"",
					logID,
					nil,
				)
			}
			if len(decoded) > 0 {
				chunks = append(chunks, decoded)
			}
		}
	}
	total := 0
	for _, chunk := range chunks {
		total += len(chunk)
	}
	if !done || total == 0 {
		message := "Doubao Speech response ended before the synthesis finished"
		if done {
			message = "Doubao Speech returned empty audio"
		}
		return nil, nil, newSpeechOverrideError(
			info,
			ErrorKindSpeechResponseInvalid,
			providers.ErrorProviderBiz,
			message,
			0,
			"",
			logID,
			nil,
		)
	}
	audio := make([]byte, 0, total)
	for _, chunk := range chunks {
		audio = append(audio, chunk...)
	}
	return audio, textWords, nil
}
