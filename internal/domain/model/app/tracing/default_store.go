package tracing

import "os"

const (
	// EnvEnableLLMGenerationTracingS3 toggles the S3 store when exactly "1".
	EnvEnableLLMGenerationTracingS3 = "ENABLE_LLM_GENERATION_TRACING_S3"
	// EnvNodeEnv is the baseline environment selector; development enables the
	// local file store fallback.
	EnvNodeEnv = "NODE_ENV"
	// NodeEnvDevelopment is the only NODE_ENV value that enables the file store.
	NodeEnvDevelopment = "development"
)

// StoreFactory builds a payload store or reports why it is unavailable. A
// returned error (or nil store) makes CreateDefaultStore fall through.
type StoreFactory func() (TracingStore, error)

// DefaultStoreDeps injects the environment and store factories for
// CreateDefaultStore. Zero-value fields use the real process environment and
// real S3/file store constructors. Tests supply explicit deps instead of
// mutating global state.
type DefaultStoreDeps struct {
	Getenv       func(string) string
	NewS3Store   StoreFactory
	NewFileStore StoreFactory
}

// CreateDefaultStore mirrors the baseline createDefaultStore:
//
//  1. ENABLE_LLM_GENERATION_TRACING_S3 == "1" tries the S3 store; success
//     returns it even in development.
//  2. Any S3 failure/unavailability falls through to the file store when
//     NODE_ENV == "development"; a file store construction failure falls
//     through to nil.
//  3. Otherwise (non-development and no S3 store) tracing is disabled (nil).
func CreateDefaultStore(deps DefaultStoreDeps) TracingStore {
	getenv := deps.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}

	if getenv(EnvEnableLLMGenerationTracingS3) == "1" {
		factory := deps.NewS3Store
		if factory == nil {
			factory = func() (TracingStore, error) {
				return NewS3TracingStoreFromEnv()
			}
		}
		if store, err := factory(); err == nil && store != nil {
			return store
		}
	}

	if getenv(EnvNodeEnv) == NodeEnvDevelopment {
		factory := deps.NewFileStore
		if factory == nil {
			factory = func() (TracingStore, error) {
				store, err := NewFileTracingStore("")
				if err != nil {
					return nil, err
				}
				return store, nil
			}
		}
		if store, err := factory(); err == nil && store != nil {
			return store
		}
	}

	return nil
}

// CreateDefaultStoreFromEnv selects the default store from the process
// environment using the real S3 and file constructors.
func CreateDefaultStoreFromEnv() TracingStore {
	return CreateDefaultStore(DefaultStoreDeps{})
}
