package tracing_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
)

type stubTracingStore struct {
	name string
}

func (s *stubTracingStore) Save(context.Context, tracing.TracingPayload) (*string, error) {
	return nil, nil
}

func envLookup(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestCreateDefaultStoreSelectionBranches(t *testing.T) {
	t.Parallel()

	s3Err := errors.New("S3 unavailable")
	fileErr := errors.New("file store unavailable")

	cases := []struct {
		name         string
		env          map[string]string
		s3Store      *stubTracingStore
		s3Err        error
		fileStore    *stubTracingStore
		fileErr      error
		want         *stubTracingStore
		wantS3Calls  int
		wantFileCall int
	}{
		{
			name:         "S3 enabled and available wins",
			env:          map[string]string{"ENABLE_LLM_GENERATION_TRACING_S3": "1"},
			s3Store:      &stubTracingStore{name: "s3"},
			fileStore:    &stubTracingStore{name: "file"},
			want:         &stubTracingStore{name: "s3"},
			wantS3Calls:  1,
			wantFileCall: 0,
		},
		{
			name: "S3 enabled available wins even in development",
			env: map[string]string{
				"ENABLE_LLM_GENERATION_TRACING_S3": "1",
				"NODE_ENV":                         "development",
			},
			s3Store:      &stubTracingStore{name: "s3"},
			fileStore:    &stubTracingStore{name: "file"},
			want:         &stubTracingStore{name: "s3"},
			wantS3Calls:  1,
			wantFileCall: 0,
		},
		{
			name: "S3 failure falls back to file store in development",
			env: map[string]string{
				"ENABLE_LLM_GENERATION_TRACING_S3": "1",
				"NODE_ENV":                         "development",
			},
			s3Store:      &stubTracingStore{name: "s3"},
			s3Err:        s3Err,
			fileStore:    &stubTracingStore{name: "file"},
			want:         &stubTracingStore{name: "file"},
			wantS3Calls:  1,
			wantFileCall: 1,
		},
		{
			name: "S3 returns nil store falls back to file in development",
			env: map[string]string{
				"ENABLE_LLM_GENERATION_TRACING_S3": "1",
				"NODE_ENV":                         "development",
			},
			fileStore: &stubTracingStore{name: "file"},
			want:      &stubTracingStore{name: "file"},
			// s3Store nil => factory returns (nil, nil)
			wantS3Calls:  1,
			wantFileCall: 1,
		},
		{
			name: "S3 failure non-development yields nil without file probe",
			env: map[string]string{
				"ENABLE_LLM_GENERATION_TRACING_S3": "1",
				"NODE_ENV":                         "production",
			},
			s3Store:      &stubTracingStore{name: "s3"},
			s3Err:        s3Err,
			fileStore:    &stubTracingStore{name: "file"},
			want:         nil,
			wantS3Calls:  1,
			wantFileCall: 0,
		},
		{
			name: "S3 failure with unset NODE_ENV yields nil",
			env: map[string]string{
				"ENABLE_LLM_GENERATION_TRACING_S3": "1",
			},
			s3Store:      &stubTracingStore{name: "s3"},
			s3Err:        s3Err,
			fileStore:    &stubTracingStore{name: "file"},
			want:         nil,
			wantS3Calls:  1,
			wantFileCall: 0,
		},
		{
			name:         "development without S3 flag uses file store",
			env:          map[string]string{"NODE_ENV": "development"},
			s3Store:      &stubTracingStore{name: "s3"},
			fileStore:    &stubTracingStore{name: "file"},
			want:         &stubTracingStore{name: "file"},
			wantS3Calls:  0,
			wantFileCall: 1,
		},
		{
			name: "flag must be exactly one",
			env: map[string]string{
				"ENABLE_LLM_GENERATION_TRACING_S3": "true",
				"NODE_ENV":                         "production",
			},
			s3Store:      &stubTracingStore{name: "s3"},
			fileStore:    &stubTracingStore{name: "file"},
			want:         nil,
			wantS3Calls:  0,
			wantFileCall: 0,
		},
		{
			name:         "production without S3 flag stays disabled",
			env:          map[string]string{"NODE_ENV": "production"},
			s3Store:      &stubTracingStore{name: "s3"},
			fileStore:    &stubTracingStore{name: "file"},
			want:         nil,
			wantS3Calls:  0,
			wantFileCall: 0,
		},
		{
			name:         "development file store failure yields nil",
			env:          map[string]string{"NODE_ENV": "development"},
			s3Store:      &stubTracingStore{name: "s3"},
			fileStore:    &stubTracingStore{name: "file"},
			fileErr:      fileErr,
			want:         nil,
			wantS3Calls:  0,
			wantFileCall: 1,
		},
		{
			name:         "development file factory nil store yields nil",
			env:          map[string]string{"NODE_ENV": "development"},
			s3Store:      &stubTracingStore{name: "s3"},
			want:         nil,
			wantS3Calls:  0,
			wantFileCall: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			s3Calls := 0
			fileCalls := 0
			store := tracing.CreateDefaultStore(tracing.DefaultStoreDeps{
				Getenv: envLookup(tc.env),
				NewS3Store: func() (tracing.TracingStore, error) {
					s3Calls++
					if tc.s3Err != nil {
						return nil, tc.s3Err
					}
					if tc.s3Store == nil {
						return nil, nil
					}
					return tc.s3Store, nil
				},
				NewFileStore: func() (tracing.TracingStore, error) {
					fileCalls++
					if tc.fileErr != nil {
						return nil, tc.fileErr
					}
					if tc.fileStore == nil {
						return nil, nil
					}
					return tc.fileStore, nil
				},
			})

			if s3Calls != tc.wantS3Calls || fileCalls != tc.wantFileCall {
				t.Fatalf("factory calls s3=%d file=%d, want s3=%d file=%d",
					s3Calls, fileCalls, tc.wantS3Calls, tc.wantFileCall)
			}
			if tc.want == nil {
				if store != nil {
					t.Fatalf("CreateDefaultStore = %#v, want nil", store)
				}
				return
			}
			if store == nil {
				t.Fatalf("CreateDefaultStore = nil, want %s store", tc.want.name)
			}
			if store != tc.fileStore && store != tc.s3Store {
				t.Fatalf("CreateDefaultStore returned unexpected store %#v", store)
			}
			if tc.want.name == "s3" && store != tc.s3Store {
				t.Fatalf("CreateDefaultStore selected %#v, want S3 store", store)
			}
			if tc.want.name == "file" && store != tc.fileStore {
				t.Fatalf("CreateDefaultStore selected %#v, want file store", store)
			}
		})
	}
}
