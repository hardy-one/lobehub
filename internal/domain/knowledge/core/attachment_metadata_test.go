package core

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"
)

func floatPtr(value float64) *float64 { return &value }
func stringPtr(value string) *string  { return &value }
func int64Ptr(value int64) *int64     { return &value }
func boolPtr(value bool) *bool        { return &value }

func TestFileAccessScopeValidationAndJSON(t *testing.T) {
	if !IsValidFileAccessScope(OrdinaryFileAccessScope()) {
		t.Fatal("ordinary scope must be valid")
	}
	if !IsValidFileAccessScope(AgentShareFileAccessScope("share-1", "visitor-1")) {
		t.Fatal("agentShare scope must be valid")
	}
	if !IsValidFileAccessScope(AgentShareFileAccessScopeWithTopic("share-1", "visitor-1", "topic-1")) {
		t.Fatal("agentShare scope with topic must be valid")
	}

	invalid := []FileAccessScope{
		{},
		{Type: "unknown"},
		{Type: FileAccessScopeTypeAgentShare},
		{Type: FileAccessScopeTypeAgentShare, ShareID: "share-1"},
		{Type: FileAccessScopeTypeAgentShare, VisitorUserID: "visitor-1"},
		{Type: FileAccessScopeTypeOrdinary, ShareID: "share-1"},
		{Type: FileAccessScopeTypeOrdinary, VisitorUserID: "visitor-1"},
		{Type: FileAccessScopeTypeOrdinary, TopicID: "topic-1"},
	}
	for _, scope := range invalid {
		if IsValidFileAccessScope(scope) {
			t.Fatalf("expected invalid scope: %+v", scope)
		}
		if err := scope.Validate(); !errors.Is(err, ErrInvalidFileAccessScope) {
			t.Fatalf("expected ErrInvalidFileAccessScope for %+v, got %v", scope, err)
		}
	}

	ordinaryJSON, err := json.Marshal(OrdinaryFileAccessScope())
	if err != nil {
		t.Fatal(err)
	}
	if string(ordinaryJSON) != `{"type":"ordinary"}` {
		t.Fatalf("ordinary JSON = %s", ordinaryJSON)
	}

	shareJSON, err := json.Marshal(AgentShareFileAccessScope("share-1", "visitor-1"))
	if err != nil {
		t.Fatal(err)
	}
	if string(shareJSON) != `{"type":"agentShare","shareId":"share-1","visitorUserId":"visitor-1"}` {
		t.Fatalf("agentShare JSON = %s", shareJSON)
	}

	topicJSON, err := json.Marshal(AgentShareFileAccessScopeWithTopic("share-1", "visitor-1", "topic-1"))
	if err != nil {
		t.Fatal(err)
	}
	if string(topicJSON) != `{"type":"agentShare","shareId":"share-1","visitorUserId":"visitor-1","topicId":"topic-1"}` {
		t.Fatalf("agentShare topic JSON = %s", topicJSON)
	}
}

func TestNormalizeAudioDurationMs(t *testing.T) {
	nan := math.NaN()
	positiveInf := math.Inf(1)
	negativeInf := math.Inf(-1)

	cases := []struct {
		name  string
		value any
		want  *float64
	}{
		{name: "rounds up fractional", value: 2500.2, want: floatPtr(2501)},
		{name: "integer", value: 1200, want: floatPtr(1200)},
		{name: "tiny positive rounds to one", value: 0.0001, want: floatPtr(1)},
		{name: "go int", value: int(42), want: floatPtr(42)},
		{name: "go int64", value: int64(43), want: floatPtr(43)},
		{name: "json number", value: json.Number("44.2"), want: floatPtr(45)},
		{name: "zero", value: 0, want: nil},
		{name: "negative", value: -1, want: nil},
		{name: "negative zero", value: math.Copysign(0, -1), want: nil},
		{name: "nan", value: nan, want: nil},
		{name: "positive infinity", value: positiveInf, want: nil},
		{name: "negative infinity", value: negativeInf, want: nil},
		{name: "numeric string", value: "2500", want: nil},
		{name: "bool", value: true, want: nil},
		{name: "nil", value: nil, want: nil},
		{name: "bad json number", value: json.Number("not-a-number"), want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertOptionalFloat(t, NormalizeAudioDurationMs(tc.value), tc.want)
		})
	}
}

func TestReadAudioDurationMs(t *testing.T) {
	cases := []struct {
		name     string
		metadata any
		want     *float64
	}{
		{name: "reads durationMs only", metadata: map[string]any{"durationMs": 1200, "transcript": "private"}, want: floatPtr(1200)},
		{name: "ignores duration field", metadata: map[string]any{"duration": 1200}, want: nil},
		{name: "null metadata", metadata: nil, want: nil},
		{name: "array metadata", metadata: []any{map[string]any{"durationMs": 1200}}, want: nil},
		{name: "string metadata", metadata: "durationMs", want: nil},
		{name: "invalid duration string", metadata: map[string]any{"durationMs": "1200"}, want: nil},
		{name: "invalid duration zero", metadata: map[string]any{"durationMs": 0}, want: nil},
		{name: "invalid duration infinity", metadata: map[string]any{"durationMs": math.Inf(1)}, want: nil},
		{name: "rounded", metadata: map[string]any{"durationMs": 1200.1}, want: floatPtr(1201)},
		{name: "empty object", metadata: map[string]any{}, want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertOptionalFloat(t, ReadAudioDurationMs(tc.metadata), tc.want)
		})
	}
}

func TestReadOriginalCharCount(t *testing.T) {
	nan := math.NaN()
	inf := math.Inf(1)
	cases := []struct {
		name     string
		metadata any
		want     *float64
	}{
		{name: "int count", metadata: map[string]any{"originalCharCount": 9_000_000, "truncated": true}, want: floatPtr(9_000_000)},
		{name: "float64 count", metadata: map[string]any{"originalCharCount": float64(1234.5)}, want: floatPtr(1234.5)},
		{name: "int64 count", metadata: map[string]any{"originalCharCount": int64(42)}, want: floatPtr(42)},
		{name: "json number count", metadata: map[string]any{"originalCharCount": json.Number("77")}, want: floatPtr(77)},
		{name: "zero is still a finite number", metadata: map[string]any{"originalCharCount": 0}, want: floatPtr(0)},
		{name: "negative is still a finite number", metadata: map[string]any{"originalCharCount": -5}, want: floatPtr(-5)},
		{name: "missing key", metadata: map[string]any{"truncated": true}, want: nil},
		{name: "numeric string", metadata: map[string]any{"originalCharCount": "9000"}, want: nil},
		{name: "bool", metadata: map[string]any{"originalCharCount": true}, want: nil},
		{name: "nan", metadata: map[string]any{"originalCharCount": nan}, want: nil},
		{name: "infinity", metadata: map[string]any{"originalCharCount": inf}, want: nil},
		{name: "nil metadata", metadata: nil, want: nil},
		{name: "array metadata", metadata: []any{1, 2}, want: nil},
		{name: "string metadata", metadata: "originalCharCount", want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertOptionalFloat(t, ReadOriginalCharCount(tc.metadata), tc.want)
		})
	}
}

func TestGetAudioMetadata(t *testing.T) {
	cases := []struct {
		name     string
		metadata any
		fileType string
		want     AudioMetadata
	}{
		{
			name:     "metadata overrides codec duration and mime",
			metadata: map[string]any{"codec": "opus", "durationMs": 1200.4, "mimeType": "audio/ogg", "transcript": "private"},
			fileType: "audio/mpeg",
			want: AudioMetadata{
				Codec:      stringPtr("opus"),
				DurationMs: floatPtr(1201),
				MimeType:   "audio/ogg",
			},
		},
		{
			name:     "non string fields fall back",
			metadata: map[string]any{"codec": 42, "durationMs": "1200", "mimeType": 42},
			fileType: "audio/mp4",
			want:     AudioMetadata{MimeType: "audio/mp4"},
		},
		{
			name:     "empty string codec and mime are strings",
			metadata: map[string]any{"codec": "", "mimeType": ""},
			fileType: "audio/mp4",
			want: AudioMetadata{
				Codec:    stringPtr(""),
				MimeType: "",
			},
		},
		{
			name:     "nil metadata uses file type",
			metadata: nil,
			fileType: "audio/wav",
			want:     AudioMetadata{MimeType: "audio/wav"},
		},
		{
			name:     "array metadata uses file type",
			metadata: []any{map[string]any{"codec": "aac"}},
			fileType: "audio/wav",
			want:     AudioMetadata{MimeType: "audio/wav"},
		},
		{
			name:     "duration field is ignored",
			metadata: map[string]any{"duration": 1200},
			fileType: "audio/wav",
			want:     AudioMetadata{MimeType: "audio/wav"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := GetAudioMetadata(tc.metadata, tc.fileType)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("GetAudioMetadata() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestGetFileProxyURLAndBuilder(t *testing.T) {
	cases := []struct {
		name       string
		lobeHubURL string
		appURL     string
		fileID     string
		want       string
	}{
		{
			name:   "builds on APP_URL without LOBEHUB_URL",
			appURL: "https://app.lobehub.com",
			fileID: "file_1",
			want:   "https://app.lobehub.com/f/file_1",
		},
		{
			name:       "builds on LOBEHUB_URL when set",
			lobeHubURL: "https://lobehub.com",
			appURL:     "https://app.lobehub.com",
			fileID:     "file_1",
			want:       "https://lobehub.com/f/file_1",
		},
		{
			name:       "drops a trailing slash",
			lobeHubURL: "https://lobehub.com/",
			appURL:     "https://app.lobehub.com",
			fileID:     "file_1",
			want:       "https://lobehub.com/f/file_1",
		},
		{
			name:       "drops multiple trailing slashes",
			lobeHubURL: "https://lobehub.com///",
			appURL:     "https://app.lobehub.com",
			fileID:     "file_1",
			want:       "https://lobehub.com/f/file_1",
		},
		{
			name:       "keeps base path",
			lobeHubURL: "",
			appURL:     "https://example.com/prefix/",
			fileID:     "file_1",
			want:       "https://example.com/prefix/f/file_1",
		},
		{
			name:       "empty LOBEHUB_URL falls back to APP_URL",
			lobeHubURL: "",
			appURL:     "https://app.lobehub.com/",
			fileID:     "file_1",
			want:       "https://app.lobehub.com/f/file_1",
		},
		{
			name:       "whitespace LOBEHUB_URL falls back after trim",
			lobeHubURL: "   ",
			appURL:     "https://app.lobehub.com",
			fileID:     "file_1",
			want:       "https://app.lobehub.com/f/file_1",
		},
		{
			name:       "trims whitespace around LOBEHUB_URL",
			lobeHubURL: " https://lobehub.com ",
			appURL:     "https://app.lobehub.com",
			fileID:     "file_1",
			want:       "https://lobehub.com/f/file_1",
		},
		{
			name:       "does not percent-encode file id",
			lobeHubURL: "https://lobehub.com/",
			fileID:     "a b/c?d=e&f%=ü",
			want:       "https://lobehub.com/f/a b/c?d=e&f%=ü",
		},
		{
			name:       "empty file id keeps proxy path",
			lobeHubURL: "https://lobehub.com",
			fileID:     "",
			want:       "https://lobehub.com/f/",
		},
		{
			name:   "empty base keeps /f/ path",
			fileID: "file_1",
			want:   "/f/file_1",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := NewFileProxyURLBuilder(tc.lobeHubURL, tc.appURL).BuildFileProxyURL(tc.fileID)
			if got != tc.want {
				t.Fatalf("builder = %q, want %q", got, tc.want)
			}
		})
	}

	if got := GetFileProxyURL("https://lobehub.com/", "file_1"); got != "https://lobehub.com/f/file_1" {
		t.Fatalf("GetFileProxyURL() = %q", got)
	}
	if got := ResolveFileProxyBaseURL(" https://lobehub.com ", "https://app.lobehub.com"); got != "https://lobehub.com" {
		t.Fatalf("ResolveFileProxyBaseURL() = %q", got)
	}
	if got := ResolveFileProxyBaseURL("", "https://app.lobehub.com"); got != "https://app.lobehub.com" {
		t.Fatalf("ResolveFileProxyBaseURL fallback = %q", got)
	}
	var nilBuilder FileProxyURLBuilderFunc
	if got := nilBuilder.BuildFileProxyURL("file_1"); got != "" {
		t.Fatalf("nil builder = %q", got)
	}
}

func assertOptionalFloat(t *testing.T, got, want *float64) {
	t.Helper()
	if got == nil || want == nil {
		if got != nil || want != nil {
			t.Fatalf("got %v, want %v", pointerText(got), pointerText(want))
		}
		return
	}
	if *got != *want {
		t.Fatalf("got %v, want %v", *got, *want)
	}
}

func pointerText(value *float64) any {
	if value == nil {
		return "nil"
	}
	return *value
}

func TestAttachmentRepresentativeTypesJSON(t *testing.T) {
	item := ChatFileItem{
		DownloadURL: "https://app.lobehub.com/f/file_1",
		FileType:    "application/pdf",
		ID:          "file_1",
		Name:        "report.pdf",
		Size:        42,
		URL:         "https://app.lobehub.com/f/file_1",
	}
	encoded, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"downloadUrl":"https://app.lobehub.com/f/file_1","fileType":"application/pdf","id":"file_1","name":"report.pdf","size":42,"url":"https://app.lobehub.com/f/file_1"}`
	if string(encoded) != want {
		t.Fatalf("ChatFileItem JSON = %s, want %s", encoded, want)
	}

	audio := ChatAudioItem{
		Alt:        "clip.mp3",
		Codec:      stringPtr("mp3"),
		DurationMs: floatPtr(1200),
		ID:         "file_audio",
		MimeType:   "audio/mpeg",
		URL:        "https://app.lobehub.com/f/file_audio",
	}
	encodedAudio, err := json.Marshal(audio)
	if err != nil {
		t.Fatal(err)
	}
	wantAudio := `{"alt":"clip.mp3","codec":"mp3","durationMs":1200,"id":"file_audio","mimeType":"audio/mpeg","url":"https://app.lobehub.com/f/file_audio"}`
	if string(encodedAudio) != wantAudio {
		t.Fatalf("ChatAudioItem JSON = %s, want %s", encodedAudio, wantAudio)
	}
}
