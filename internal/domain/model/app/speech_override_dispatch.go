package app

import (
	"context"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

// dispatchTextToSpeechOverride routes the six providers whose baseline
// textToSpeech is a dedicated override instead of the generic
// OpenAI-compatible /audio/speech path.
func (s *SpeechRuntime) dispatchTextToSpeechOverride(
	ctx context.Context,
	payload TextToSpeechPayload,
	manifest providers.Provider,
	span trace.Span,
	secrets *[]string,
) (*TextToSpeechResponse, bool, *Error) {
	switch manifest.ID {
	case "doubaospeech":
		result, err := s.textToSpeechDoubao(ctx, payload, manifest, span, secrets)
		return result, true, err
	case "elevenlabs":
		result, err := s.textToSpeechElevenLabs(ctx, payload, manifest, span, secrets)
		return result, true, err
	case "fishaudio":
		result, err := s.textToSpeechFishAudio(ctx, payload, manifest, span, secrets)
		return result, true, err
	case "google":
		result, err := s.textToSpeechGoogle(ctx, payload, manifest, span, secrets)
		return result, true, err
	case "minimax":
		result, err := s.textToSpeechMiniMax(ctx, payload, manifest, span, secrets)
		return result, true, err
	case "xiaomimimo":
		result, err := s.textToSpeechXiaomiMiMo(ctx, payload, manifest, span, secrets)
		return result, true, err
	default:
		return nil, false, nil
	}
}

// dispatchTranscribeOverride routes the three providers whose baseline
// transcribe path is a dedicated override instead of the generic multipart
// /audio/transcriptions upload.
func (s *SpeechRuntime) dispatchTranscribeOverride(
	ctx context.Context,
	payload ASRPayload,
	manifest providers.Provider,
	span trace.Span,
	secrets *[]string,
) (*ASRResponse, bool, *Error) {
	switch manifest.ID {
	case "google":
		result, err := s.transcribeGoogle(ctx, payload, manifest, span, secrets)
		return result, true, err
	case "xiaomimimo":
		result, err := s.transcribeXiaomiMiMo(ctx, payload, manifest, span, secrets)
		return result, true, err
	case "azure":
		result, err := s.transcribeAzure(ctx, payload, manifest, span, secrets)
		return result, true, err
	default:
		return nil, false, nil
	}
}
