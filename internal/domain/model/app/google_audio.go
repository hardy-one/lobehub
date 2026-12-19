package app

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

const geminiDefaultSampleRate = 24000

var geminiAudioBitsPattern = regexp.MustCompile(`^audio/l(\d+)$`)

type googlePcmAudio struct {
	bitsPerSample int
	channels      int
	sampleRate    int
	data          []byte
}

func parseGoogleMimeParams(mimeType string) (string, map[string]string) {
	parts := strings.Split(mimeType, ";")
	params := make(map[string]string)
	for _, part := range parts[1:] {
		part = strings.TrimSpace(part)
		index := strings.IndexByte(part, '=')
		if index <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(part[:index]))
		params[key] = strings.TrimSpace(part[index+1:])
	}
	return strings.ToLower(strings.TrimSpace(parts[0])), params
}

func parsePositiveIntParam(raw string) (int, bool) {
	if raw == "" {
		return 0, false
	}
	value, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || value <= 0 {
		return 0, false
	}
	return int(value), true
}

func isRIFFWAVE(data []byte) bool {
	return len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WAVE"
}

func parseGoogleWAV(data []byte) (googlePcmAudio, error) {
	if !isRIFFWAVE(data) {
		return googlePcmAudio{}, errors.New("Gemini returned an invalid WAV file")
	}
	offset := 12
	var format *googlePcmAudio
	for offset+8 <= len(data) {
		id := string(data[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		body := offset + 8
		switch id {
		case "fmt ":
			if body+16 > len(data) {
				return googlePcmAudio{}, errors.New("Gemini returned an invalid WAV file")
			}
			audioFormat := binary.LittleEndian.Uint16(data[body : body+2])
			if audioFormat != 1 && audioFormat != 0xfffe {
				return googlePcmAudio{}, errors.New(
					"Gemini returned unsupported WAV encoding " + strconv.Itoa(int(audioFormat)),
				)
			}
			format = &googlePcmAudio{
				bitsPerSample: int(binary.LittleEndian.Uint16(data[body+14 : body+16])),
				channels:      int(binary.LittleEndian.Uint16(data[body+2 : body+4])),
				sampleRate:    int(binary.LittleEndian.Uint32(data[body+4 : body+8])),
			}
		case "data":
			if format == nil {
				return googlePcmAudio{}, errors.New("Gemini returned a WAV file without a fmt chunk")
			}
			end := len(data)
			if size != 0 {
				candidate := body + size
				if candidate < len(data) {
					end = candidate
				}
			}
			if end < body {
				end = body
			}
			result := *format
			result.data = data[body:end]
			return result, nil
		}
		offset = body + size + (size % 2)
	}
	return googlePcmAudio{}, errors.New("Gemini returned a WAV file without audio data")
}

func decodeGeminiAudio(base64Data, mimeType string) (googlePcmAudio, error) {
	data, err := base64.StdEncoding.DecodeString(base64Data)
	if err != nil {
		data, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(base64Data, "="))
	}
	if err != nil {
		return googlePcmAudio{}, errors.New("Gemini returned invalid audio data")
	}
	if len(data) == 0 {
		return googlePcmAudio{}, errors.New("Gemini returned empty audio")
	}
	mediaType, params := parseGoogleMimeParams(mimeType)
	if isRIFFWAVE(data) || mediaType == "audio/wav" || mediaType == "audio/x-wav" || mediaType == "audio/wave" {
		return parseGoogleWAV(data)
	}
	bitsMatch := geminiAudioBitsPattern.FindStringSubmatch(mediaType)
	if len(bitsMatch) == 0 && mediaType != "audio/pcm" && mediaType != "" {
		return googlePcmAudio{}, errors.New(
			"Gemini returned unsupported audio type " + strconv.Quote(mimeType),
		)
	}
	bitsPerSample := 16
	if len(bitsMatch) > 0 {
		parsed, parseErr := strconv.Atoi(bitsMatch[1])
		if parseErr == nil {
			bitsPerSample = parsed
		}
	}
	if bitsPerSample != 16 {
		return googlePcmAudio{}, errors.New(
			"Gemini returned unsupported " + strconv.Itoa(bitsPerSample) + "-bit PCM audio",
		)
	}
	channels := 1
	if value, ok := parsePositiveIntParam(params["channels"]); ok {
		channels = value
	}
	sampleRate := geminiDefaultSampleRate
	if value, ok := parsePositiveIntParam(params["rate"]); ok {
		sampleRate = value
	}
	return googlePcmAudio{
		bitsPerSample: bitsPerSample,
		channels:      channels,
		sampleRate:    sampleRate,
		data:          data,
	}, nil
}

func createGoogleWAVHeader(bitsPerSample, channels, sampleRate, dataLength int) []byte {
	blockAlign := channels * (bitsPerSample / 8)
	header := make([]byte, 44)
	copy(header[0:4], "RIFF")
	binary.LittleEndian.PutUint32(header[4:8], uint32(36+dataLength))
	copy(header[8:12], "WAVE")
	copy(header[12:16], "fmt ")
	binary.LittleEndian.PutUint32(header[16:20], 16)
	binary.LittleEndian.PutUint16(header[20:22], 1)
	binary.LittleEndian.PutUint16(header[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(header[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(header[28:32], uint32(sampleRate*blockAlign))
	binary.LittleEndian.PutUint16(header[32:34], uint16(blockAlign))
	binary.LittleEndian.PutUint16(header[34:36], uint16(bitsPerSample))
	copy(header[36:40], "data")
	binary.LittleEndian.PutUint32(header[40:44], uint32(dataLength))
	return header
}

func encodeGoogleWAV(pcm googlePcmAudio) []byte {
	header := createGoogleWAVHeader(pcm.bitsPerSample, pcm.channels, pcm.sampleRate, len(pcm.data))
	out := make([]byte, 0, len(header)+len(pcm.data))
	out = append(out, header...)
	out = append(out, pcm.data...)
	return out
}
