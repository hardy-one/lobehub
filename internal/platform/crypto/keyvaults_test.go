package crypto

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

const vectorsRelativePath = "../../../docs/development/native-migration-assets/keyvaults-vectors.json"

type vectorDocument struct {
	SchemaVersion  string       `json:"schemaVersion"`
	BaselineCommit string       `json:"baselineCommit"`
	VectorCount    int          `json:"vectorCount"`
	Vectors        []testVector `json:"vectors"`
}

type testVector struct {
	ID          string          `json:"id"`
	Category    string          `json:"category"`
	Operation   string          `json:"operation"`
	Description string          `json:"description"`
	Keys        vectorKeys      `json:"keys"`
	IVHex       *string         `json:"ivHex"`
	Input       json.RawMessage `json:"input"`
	Expected    json.RawMessage `json:"expected"`
}

type vectorKeys struct {
	ActiveSecretBase64           *string `json:"activeSecretBase64"`
	ActiveKeyBytes               *int    `json:"activeKeyBytes"`
	FallbackSecretBase64         *string `json:"fallbackSecretBase64"`
	FallbackKeyBytes             *int    `json:"fallbackKeyBytes"`
	CiphertextOriginSecretBase64 *string `json:"ciphertextOriginSecretBase64"`
}

type expectedDecryptResult struct {
	Plaintext    string `json:"plaintext"`
	WasAuthentic bool   `json:"wasAuthentic"`
}

type recordingLogHandler struct {
	mu      sync.Mutex
	records []slog.Record
}

func (h *recordingLogHandler) Enabled(_ context.Context, _ slog.Level) bool { return true }

func (h *recordingLogHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, r.Clone())
	return nil
}

func (h *recordingLogHandler) WithAttrs(_ []slog.Attr) slog.Handler { return h }
func (h *recordingLogHandler) WithGroup(_ string) slog.Handler      { return h }

func (h *recordingLogHandler) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.records)
}

func setKeyVaultsEnv(t *testing.T, active, fallback *string) {
	t.Helper()
	if active != nil {
		t.Setenv(EnvKeyVaultsSecret, *active)
	} else {
		t.Setenv(EnvKeyVaultsSecret, "")
	}
	if fallback != nil {
		t.Setenv(EnvKeyVaultsFallbackSecret, *fallback)
	} else {
		t.Setenv(EnvKeyVaultsFallbackSecret, "")
	}
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func mustDecodeHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("decode hex %q: %v", s, err)
	}
	return b
}

func assertDecryptResult(t *testing.T, got DecryptionResult, want expectedDecryptResult) {
	t.Helper()
	if got.Plaintext != want.Plaintext || got.WasAuthentic != want.WasAuthentic {
		t.Fatalf("decrypt result mismatch:\n  got:  {Plaintext: %q, WasAuthentic: %v}\n  want: {Plaintext: %q, WasAuthentic: %v}",
			got.Plaintext, got.WasAuthentic, want.Plaintext, want.WasAuthentic)
	}
}

func TestKeyVaultsDeterministicVectors(t *testing.T) {
	raw, err := os.ReadFile(filepath.Clean(vectorsRelativePath))
	if err != nil {
		t.Fatalf("read vectors file %q: %v", vectorsRelativePath, err)
	}

	var doc vectorDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal vectors JSON: %v", err)
	}

	if doc.VectorCount != 32 {
		t.Fatalf("expected vectorCount == 32, got %d", doc.VectorCount)
	}
	if len(doc.Vectors) != doc.VectorCount {
		t.Fatalf("expected %d vectors, got %d", doc.VectorCount, len(doc.Vectors))
	}

	expectedCategories := map[string]int{
		"roundtrip_16":     2,
		"roundtrip_24":     2,
		"roundtrip_32":     3,
		"fallback":         4,
		"invalid_format":   8,
		"auth_failure":     4,
		"key_validation":   6,
		"edge_case":        2,
		"helper_semantics": 1,
	}
	seenCategories := make(map[string]int, len(expectedCategories))

	for _, vec := range doc.Vectors {
		seenCategories[vec.Category]++
		t.Run(fmt.Sprintf("%s/%s", vec.Category, vec.ID), func(t *testing.T) {
			runDeterministicVector(t, vec)
		})
	}

	if !reflect.DeepEqual(seenCategories, expectedCategories) {
		t.Fatalf("vector category counts mismatch:\n  got:  %v\n  want: %v", seenCategories, expectedCategories)
	}
}

func runDeterministicVector(t *testing.T, v testVector) {
	t.Helper()

	switch v.Operation {
	case "encrypt_decrypt":
		var in struct {
			Plaintext string `json:"plaintext"`
		}
		var exp struct {
			Ciphertext    string                `json:"ciphertext"`
			IVHex         string                `json:"ivHex"`
			AuthTagHex    string                `json:"authTagHex"`
			CiphertextHex string                `json:"ciphertextHex"`
			DecryptResult expectedDecryptResult `json:"decryptResult"`
		}
		mustUnmarshal(t, v.Input, &in)
		mustUnmarshal(t, v.Expected, &exp)

		setKeyVaultsEnv(t, v.Keys.ActiveSecretBase64, v.Keys.FallbackSecretBase64)
		gk, err := NewKeyVaultsGateKeeperFromEnv()
		if err != nil {
			t.Fatalf("NewKeyVaultsGateKeeperFromEnv failed: %v", err)
		}

		iv := mustDecodeHex(t, derefString(v.IVHex))
		gotCiphertext, err := gk.encryptWithIV(in.Plaintext, iv)
		if err != nil {
			t.Fatalf("encryptWithIV failed: %v", err)
		}
		if gotCiphertext != exp.Ciphertext {
			t.Fatalf("ciphertext mismatch:\n  got:  %s\n  want: %s", gotCiphertext, exp.Ciphertext)
		}

		parts := strings.Split(gotCiphertext, ":")
		if len(parts) != 3 {
			t.Fatalf("expected 3 wire segments, got %d", len(parts))
		}
		if parts[0] != exp.IVHex || len(parts[0]) != 24 {
			t.Fatalf("ivHex mismatch: got %q (len %d), want %q", parts[0], len(parts[0]), exp.IVHex)
		}
		if parts[1] != exp.AuthTagHex || len(parts[1]) != 32 {
			t.Fatalf("authTagHex mismatch: got %q (len %d), want %q", parts[1], len(parts[1]), exp.AuthTagHex)
		}
		if parts[2] != exp.CiphertextHex {
			t.Fatalf("ciphertextHex mismatch: got %q, want %q", parts[2], exp.CiphertextHex)
		}

		gotDecrypt, err := gk.Decrypt(exp.Ciphertext)
		if err != nil {
			t.Fatalf("Decrypt(%q) unexpected error: %v", exp.Ciphertext, err)
		}
		assertDecryptResult(t, gotDecrypt, exp.DecryptResult)

		// Also verify live random-IV Encrypt -> Decrypt roundtrip for the same key and plaintext.
		randomCiphertext, err := gk.Encrypt(in.Plaintext)
		if err != nil {
			t.Fatalf("Encrypt failed: %v", err)
		}
		roundtrip, err := gk.Decrypt(randomCiphertext)
		if err != nil {
			t.Fatalf("Decrypt(randomCiphertext) unexpected error: %v", err)
		}
		assertDecryptResult(t, roundtrip, exp.DecryptResult)

	case "decrypt_fallback":
		var in struct {
			EncryptedBy            string `json:"encryptedBy"`
			PlaintextForGeneration string `json:"plaintextForGeneration"`
			Ciphertext             string `json:"ciphertext"`
		}
		var exp struct {
			ActiveOnlyDecryptResult expectedDecryptResult `json:"activeOnlyDecryptResult"`
			DecryptResult           expectedDecryptResult `json:"decryptResult"`
		}
		mustUnmarshal(t, v.Input, &in)
		mustUnmarshal(t, v.Expected, &exp)

		// Confirm Go reproduces the legacy fallback ciphertext byte-for-byte.
		fallbackOnlyGK, err := NewKeyVaultsGateKeeper(derefString(v.Keys.FallbackSecretBase64), "")
		if err != nil {
			t.Fatalf("NewKeyVaultsGateKeeper(fallback) failed: %v", err)
		}
		recomputed, err := fallbackOnlyGK.encryptWithIV(in.PlaintextForGeneration, mustDecodeHex(t, derefString(v.IVHex)))
		if err != nil {
			t.Fatalf("recompute fallback ciphertext: %v", err)
		}
		if recomputed != in.Ciphertext {
			t.Fatalf("recomputed fallback ciphertext mismatch:\n  got:  %s\n  want: %s", recomputed, in.Ciphertext)
		}

		// Active-only gatekeeper must reject with wasAuthentic=false.
		setKeyVaultsEnv(t, v.Keys.ActiveSecretBase64, nil)
		activeOnlyGK, err := NewKeyVaultsGateKeeperFromEnv()
		if err != nil {
			t.Fatalf("NewKeyVaultsGateKeeperFromEnv(active only) failed: %v", err)
		}
		activeOnlyRes, err := activeOnlyGK.Decrypt(in.Ciphertext)
		if err != nil {
			t.Fatalf("activeOnly.Decrypt unexpected error: %v", err)
		}
		assertDecryptResult(t, activeOnlyRes, exp.ActiveOnlyDecryptResult)

		// Rotating gatekeeper (active + fallback) must succeed via fallback with wasAuthentic=true.
		setKeyVaultsEnv(t, v.Keys.ActiveSecretBase64, v.Keys.FallbackSecretBase64)
		rotatingGK, err := NewKeyVaultsGateKeeperFromEnv()
		if err != nil {
			t.Fatalf("NewKeyVaultsGateKeeperFromEnv(active+fallback) failed: %v", err)
		}
		rotatingRes, err := rotatingGK.Decrypt(in.Ciphertext)
		if err != nil {
			t.Fatalf("rotating.Decrypt unexpected error: %v", err)
		}
		assertDecryptResult(t, rotatingRes, exp.DecryptResult)

	case "encrypt_uses_active_only":
		var in struct {
			Plaintext string `json:"plaintext"`
		}
		var exp struct {
			Ciphertext                    string                `json:"ciphertext"`
			IVHex                         string                `json:"ivHex"`
			AuthTagHex                    string                `json:"authTagHex"`
			CiphertextHex                 string                `json:"ciphertextHex"`
			DecryptWithActiveOnlyResult   expectedDecryptResult `json:"decryptWithActiveOnlyResult"`
			DecryptWithFallbackOnlyResult expectedDecryptResult `json:"decryptWithFallbackOnlyResult"`
		}
		mustUnmarshal(t, v.Input, &in)
		mustUnmarshal(t, v.Expected, &exp)

		setKeyVaultsEnv(t, v.Keys.ActiveSecretBase64, v.Keys.FallbackSecretBase64)
		gk, err := NewKeyVaultsGateKeeperFromEnv()
		if err != nil {
			t.Fatalf("NewKeyVaultsGateKeeperFromEnv failed: %v", err)
		}

		gotCiphertext, err := gk.encryptWithIV(in.Plaintext, mustDecodeHex(t, derefString(v.IVHex)))
		if err != nil {
			t.Fatalf("encryptWithIV failed: %v", err)
		}
		if gotCiphertext != exp.Ciphertext {
			t.Fatalf("ciphertext mismatch:\n  got:  %s\n  want: %s", gotCiphertext, exp.Ciphertext)
		}

		parts := strings.Split(gotCiphertext, ":")
		if len(parts) != 3 || parts[0] != exp.IVHex || parts[1] != exp.AuthTagHex || parts[2] != exp.CiphertextHex {
			t.Fatalf("wire parts mismatch: got %v, want [%s %s %s]", parts, exp.IVHex, exp.AuthTagHex, exp.CiphertextHex)
		}

		activeOnlyGK, err := NewKeyVaultsGateKeeper(derefString(v.Keys.ActiveSecretBase64), "")
		if err != nil {
			t.Fatalf("NewKeyVaultsGateKeeper(active) failed: %v", err)
		}
		decActive, err := activeOnlyGK.Decrypt(exp.Ciphertext)
		if err != nil {
			t.Fatalf("activeOnly.Decrypt unexpected error: %v", err)
		}
		assertDecryptResult(t, decActive, exp.DecryptWithActiveOnlyResult)

		fallbackOnlyGK, err := NewKeyVaultsGateKeeper(derefString(v.Keys.FallbackSecretBase64), "")
		if err != nil {
			t.Fatalf("NewKeyVaultsGateKeeper(fallback) failed: %v", err)
		}
		decFallback, err := fallbackOnlyGK.Decrypt(exp.Ciphertext)
		if err != nil {
			t.Fatalf("fallbackOnly.Decrypt unexpected error: %v", err)
		}
		assertDecryptResult(t, decFallback, exp.DecryptWithFallbackOnlyResult)

	case "decrypt_expect_error":
		var in struct {
			Ciphertext string `json:"ciphertext"`
		}
		var exp struct {
			Throws       bool   `json:"throws"`
			ErrorMessage string `json:"errorMessage"`
		}
		mustUnmarshal(t, v.Input, &in)
		mustUnmarshal(t, v.Expected, &exp)

		setKeyVaultsEnv(t, v.Keys.ActiveSecretBase64, v.Keys.FallbackSecretBase64)
		gk, err := NewKeyVaultsGateKeeperFromEnv()
		if err != nil {
			t.Fatalf("NewKeyVaultsGateKeeperFromEnv failed: %v", err)
		}

		_, err = gk.Decrypt(in.Ciphertext)
		if !exp.Throws {
			t.Fatalf("vector expected throws=false, unexpected for decrypt_expect_error")
		}
		if err == nil {
			t.Fatalf("expected error %q, got nil", exp.ErrorMessage)
		}
		if !errors.Is(err, ErrInvalidEncryptedFormat) {
			t.Fatalf("expected ErrInvalidEncryptedFormat, got %v", err)
		}
		if err.Error() != exp.ErrorMessage {
			t.Fatalf("error message mismatch: got %q, want %q", err.Error(), exp.ErrorMessage)
		}

	case "decrypt_unauthentic":
		var in struct {
			PlaintextForGeneration *string `json:"plaintextForGeneration"`
			Ciphertext             string  `json:"ciphertext"`
		}
		var exp struct {
			DecryptResult expectedDecryptResult `json:"decryptResult"`
		}
		mustUnmarshal(t, v.Input, &in)
		mustUnmarshal(t, v.Expected, &exp)

		if v.Keys.CiphertextOriginSecretBase64 != nil && v.IVHex != nil && in.PlaintextForGeneration != nil {
			originGK, err := NewKeyVaultsGateKeeper(*v.Keys.CiphertextOriginSecretBase64, "")
			if err != nil {
				t.Fatalf("NewKeyVaultsGateKeeper(origin) failed: %v", err)
			}
			recomputed, err := originGK.encryptWithIV(*in.PlaintextForGeneration, mustDecodeHex(t, *v.IVHex))
			if err != nil {
				t.Fatalf("recompute origin ciphertext: %v", err)
			}
			if recomputed != in.Ciphertext {
				t.Fatalf("origin ciphertext mismatch:\n  got:  %s\n  want: %s", recomputed, in.Ciphertext)
			}
		}

		setKeyVaultsEnv(t, v.Keys.ActiveSecretBase64, v.Keys.FallbackSecretBase64)
		gk, err := NewKeyVaultsGateKeeperFromEnv()
		if err != nil {
			t.Fatalf("NewKeyVaultsGateKeeperFromEnv failed: %v", err)
		}
		got, err := gk.Decrypt(in.Ciphertext)
		if err != nil {
			t.Fatalf("Decrypt(%q) unexpected error: %v", in.Ciphertext, err)
		}
		assertDecryptResult(t, got, exp.DecryptResult)

	case "decrypt_authentic":
		var in struct {
			Ciphertext string `json:"ciphertext"`
		}
		var exp struct {
			DecryptResult expectedDecryptResult `json:"decryptResult"`
		}
		mustUnmarshal(t, v.Input, &in)
		mustUnmarshal(t, v.Expected, &exp)

		setKeyVaultsEnv(t, v.Keys.ActiveSecretBase64, v.Keys.FallbackSecretBase64)
		gk, err := NewKeyVaultsGateKeeperFromEnv()
		if err != nil {
			t.Fatalf("NewKeyVaultsGateKeeperFromEnv failed: %v", err)
		}
		got, err := gk.Decrypt(in.Ciphertext)
		if err != nil {
			t.Fatalf("Decrypt(%q) unexpected error: %v", in.Ciphertext, err)
		}
		assertDecryptResult(t, got, exp.DecryptResult)

	case "init_expect_error":
		var in struct {
			Env struct {
				Active   *string `json:"KEY_VAULTS_SECRET"`
				Fallback *string `json:"KEY_VAULTS_FALLBACK_SECRET"`
			} `json:"env"`
		}
		var exp struct {
			Throws        bool   `json:"throws"`
			ErrorContains string `json:"errorContains"`
		}
		mustUnmarshal(t, v.Input, &in)
		mustUnmarshal(t, v.Expected, &exp)

		setKeyVaultsEnv(t, in.Env.Active, in.Env.Fallback)
		_, err := NewKeyVaultsGateKeeperFromEnv()
		if !exp.Throws {
			t.Fatalf("vector expected throws=false, unexpected for init_expect_error")
		}
		if err == nil {
			t.Fatalf("expected init error containing %q, got nil", exp.ErrorContains)
		}
		if !strings.Contains(err.Error(), exp.ErrorContains) {
			t.Fatalf("init error mismatch:\n  got:  %q\n  want substring: %q", err.Error(), exp.ErrorContains)
		}

	case "secret_resolution_and_bearer":
		var in struct {
			Env struct {
				Active   *string `json:"KEY_VAULTS_SECRET"`
				Fallback *string `json:"KEY_VAULTS_FALLBACK_SECRET"`
			} `json:"env"`
			AuthorizationHeader string `json:"authorizationHeader"`
		}
		var exp struct {
			Secrets struct {
				Active   *string `json:"active"`
				Fallback *string `json:"fallback"`
			} `json:"secrets"`
			IsBearerTokenValid bool   `json:"isBearerTokenValid"`
			InitThrows         bool   `json:"initThrows"`
			InitErrorContains  string `json:"initErrorContains"`
		}
		mustUnmarshal(t, v.Input, &in)
		mustUnmarshal(t, v.Expected, &exp)

		setKeyVaultsEnv(t, in.Env.Active, in.Env.Fallback)
		gotSecrets := GetKeyVaultsSecrets()
		if gotSecrets.Active != derefString(exp.Secrets.Active) {
			t.Fatalf("secrets.Active mismatch: got %q, want %q", gotSecrets.Active, derefString(exp.Secrets.Active))
		}
		if gotSecrets.Fallback != derefString(exp.Secrets.Fallback) {
			t.Fatalf("secrets.Fallback mismatch: got %q, want %q", gotSecrets.Fallback, derefString(exp.Secrets.Fallback))
		}

		gotBearer := IsKeyVaultsSecretBearerToken(in.AuthorizationHeader)
		if gotBearer != exp.IsBearerTokenValid {
			t.Fatalf("IsKeyVaultsSecretBearerToken(%q) = %v, want %v", in.AuthorizationHeader, gotBearer, exp.IsBearerTokenValid)
		}

		gk, err := NewKeyVaultsGateKeeperFromEnv()
		if exp.InitThrows {
			if err == nil {
				t.Fatalf("expected init error containing %q, got nil", exp.InitErrorContains)
			}
			if !strings.Contains(err.Error(), exp.InitErrorContains) {
				t.Fatalf("init error mismatch: got %q, want substring %q", err.Error(), exp.InitErrorContains)
			}
		} else {
			if err != nil {
				t.Fatalf("unexpected init error: %v", err)
			}
			if gk == nil {
				t.Fatal("expected non-nil gatekeeper")
			}
		}

	case "whitespace_secret_semantics":
		var in struct {
			Ciphertext            string `json:"ciphertext"`
			TrimmedBearerHeader   string `json:"trimmedBearerHeader"`
			UntrimmedBearerHeader string `json:"untrimmedBearerHeader"`
		}
		var exp struct {
			ResolvedActiveSecret string                `json:"resolvedActiveSecret"`
			DecryptResult        expectedDecryptResult `json:"decryptResult"`
			TrimmedBearerValid   bool                  `json:"trimmedBearerValid"`
			UntrimmedBearerValid bool                  `json:"untrimmedBearerValid"`
		}
		mustUnmarshal(t, v.Input, &in)
		mustUnmarshal(t, v.Expected, &exp)

		setKeyVaultsEnv(t, v.Keys.ActiveSecretBase64, v.Keys.FallbackSecretBase64)
		secrets := GetKeyVaultsSecrets()
		if secrets.Active != exp.ResolvedActiveSecret {
			t.Fatalf("resolved active secret mismatch: got %q, want %q", secrets.Active, exp.ResolvedActiveSecret)
		}

		if got := IsKeyVaultsSecretBearerToken(in.TrimmedBearerHeader); got != exp.TrimmedBearerValid {
			t.Fatalf("trimmed bearer token check = %v, want %v", got, exp.TrimmedBearerValid)
		}
		if got := IsKeyVaultsSecretBearerToken(in.UntrimmedBearerHeader); got != exp.UntrimmedBearerValid {
			t.Fatalf("untrimmed bearer token check = %v, want %v", got, exp.UntrimmedBearerValid)
		}

		gk, err := NewKeyVaultsGateKeeperFromEnv()
		if err != nil {
			t.Fatalf("NewKeyVaultsGateKeeperFromEnv failed: %v", err)
		}
		got, err := gk.Decrypt(in.Ciphertext)
		if err != nil {
			t.Fatalf("Decrypt failed: %v", err)
		}
		assertDecryptResult(t, got, exp.DecryptResult)

	case "get_user_key_vaults":
		type subCase struct {
			Name                   string          `json:"name"`
			EncryptedKeyVaults     *string         `json:"encryptedKeyVaults"`
			ActiveSecretOverride   json.RawMessage `json:"activeSecretOverride"`
			IVHex                  *string         `json:"ivHex"`
			PlaintextForGeneration *string         `json:"plaintextForGeneration"`
			ExpectedObject         map[string]any  `json:"expectedObject"`
		}
		var in struct {
			Cases []subCase `json:"cases"`
		}
		var exp struct {
			AllCasesMatch bool `json:"allCasesMatch"`
		}
		mustUnmarshal(t, v.Input, &in)
		mustUnmarshal(t, v.Expected, &exp)

		handler := &recordingLogHandler{}
		logger := slog.New(handler)

		for _, sub := range in.Cases {
			t.Run(sub.Name, func(t *testing.T) {
				if sub.IVHex != nil && sub.PlaintextForGeneration != nil {
					genGK, err := NewKeyVaultsGateKeeper(derefString(v.Keys.ActiveSecretBase64), "")
					if err != nil {
						t.Fatalf("NewKeyVaultsGateKeeper failed: %v", err)
					}
					recomputed, err := genGK.encryptWithIV(*sub.PlaintextForGeneration, mustDecodeHex(t, *sub.IVHex))
					if err != nil {
						t.Fatalf("recompute sub-case ciphertext: %v", err)
					}
					if recomputed != derefString(sub.EncryptedKeyVaults) {
						t.Fatalf("sub-case %s ciphertext mismatch:\n  got:  %s\n  want: %s",
							sub.Name, recomputed, derefString(sub.EncryptedKeyVaults))
					}
				}

				active := v.Keys.ActiveSecretBase64
				if len(sub.ActiveSecretOverride) > 0 {
					var override *string
					if err := json.Unmarshal(sub.ActiveSecretOverride, &override); err != nil {
						t.Fatalf("unmarshal activeSecretOverride: %v", err)
					}
					active = override
				}

				setKeyVaultsEnv(t, active, nil)
				got, err := GetUserKeyVaultsWithLogger(sub.EncryptedKeyVaults, "test-user", logger)
				if err != nil {
					t.Fatalf("GetUserKeyVaultsWithLogger(%s) unexpected error: %v", sub.Name, err)
				}
				if !reflect.DeepEqual(got, sub.ExpectedObject) {
					t.Fatalf("sub-case %s mismatch:\n  got:  %#v\n  want: %#v", sub.Name, got, sub.ExpectedObject)
				}
			})
		}

		if handler.count() != 1 {
			t.Fatalf("expected exactly 1 logged error for non-JSON payload, got %d", handler.count())
		}

	default:
		t.Fatalf("unhandled vector operation: %q", v.Operation)
	}
}

func mustUnmarshal(t *testing.T, raw json.RawMessage, dst any) {
	t.Helper()
	if err := json.Unmarshal(raw, dst); err != nil {
		t.Fatalf("unmarshal %s: %v", string(raw), err)
	}
}

func randomKeyBase64(t *testing.T, n int) string {
	t.Helper()
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("rand.Read(%d): %v", n, err)
	}
	return base64.StdEncoding.EncodeToString(buf)
}

func TestKeyVaultsRandomPlaintextRoundtrip(t *testing.T) {
	keySizes := []int{16, 24, 32}
	plaintexts := []string{
		"",
		"a",
		"short secret",
		`{"openai":{"apiKey":"sk-live-1234567890","baseURL":"https://api.openai.com/v1"}}`,
		"中文、日本語、한국어、العربية、🔐🚀✨\nline2\t\r\nend",
		strings.Repeat("0123456789abcdef", 256), // 4 KiB
	}

	// Add random valid UTF-8 ASCII payloads of varying lengths.
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_+=/:{}[]\"' "
	for _, length := range []int{1, 15, 16, 17, 63, 64, 65, 513, 4097} {
		raw := make([]byte, length)
		if _, err := rand.Read(raw); err != nil {
			t.Fatalf("rand.Read: %v", err)
		}
		for i, b := range raw {
			raw[i] = alphabet[int(b)%len(alphabet)]
		}
		plaintexts = append(plaintexts, string(raw))
	}

	for _, keySize := range keySizes {
		t.Run(fmt.Sprintf("AES-%d-GCM", keySize*8), func(t *testing.T) {
			secret := randomKeyBase64(t, keySize)
			gk, err := NewKeyVaultsGateKeeper(secret, "")
			if err != nil {
				t.Fatalf("NewKeyVaultsGateKeeper(%dB): %v", keySize, err)
			}

			for i, pt := range plaintexts {
				ct1, err := gk.Encrypt(pt)
				if err != nil {
					t.Fatalf("case %d Encrypt: %v", i, err)
				}
				ct2, err := gk.Encrypt(pt)
				if err != nil {
					t.Fatalf("case %d second Encrypt: %v", i, err)
				}
				if ct1 == ct2 {
					t.Fatalf("case %d: two encryptions produced identical ciphertext (IV reuse)", i)
				}

				parts := strings.Split(ct1, ":")
				if len(parts) != 3 {
					t.Fatalf("case %d: expected 3 segments, got %d", i, len(parts))
				}
				if len(parts[0]) != 24 || parts[0] != strings.ToLower(parts[0]) {
					t.Fatalf("case %d: invalid IV hex %q", i, parts[0])
				}
				if len(parts[1]) != 32 || parts[1] != strings.ToLower(parts[1]) {
					t.Fatalf("case %d: invalid authTag hex %q", i, parts[1])
				}
				if len(parts[2]) != len(pt)*2 || parts[2] != strings.ToLower(parts[2]) {
					t.Fatalf("case %d: invalid ciphertext hex length %d, want %d", i, len(parts[2]), len(pt)*2)
				}

				res, err := gk.Decrypt(ct1)
				if err != nil {
					t.Fatalf("case %d Decrypt: %v", i, err)
				}
				if !res.WasAuthentic || res.Plaintext != pt {
					t.Fatalf("case %d roundtrip mismatch: WasAuthentic=%v, len(got)=%d, len(want)=%d",
						i, res.WasAuthentic, len(res.Plaintext), len(pt))
				}
			}
		})
	}
}

func TestKeyVaultsWrongTagAndTampering(t *testing.T) {
	gk, err := NewKeyVaultsGateKeeper(randomKeyBase64(t, 32), "")
	if err != nil {
		t.Fatalf("NewKeyVaultsGateKeeper: %v", err)
	}

	ct, err := gk.Encrypt(`{"provider":"secret-value"}`)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	parts := strings.Split(ct, ":")
	ivHex, tagHex, bodyHex := parts[0], parts[1], parts[2]

	flipHexByte := func(h string, byteIdx int, mask byte) string {
		b := mustDecodeHex(t, h)
		b[byteIdx] ^= mask
		return hex.EncodeToString(b)
	}

	cases := []struct {
		name  string
		input string
	}{
		{"wrong_tag_first_bit", ivHex + ":" + flipHexByte(tagHex, 0, 0x01) + ":" + bodyHex},
		{"wrong_tag_last_bit", ivHex + ":" + flipHexByte(tagHex, 15, 0x80) + ":" + bodyHex},
		{"all_zero_tag", ivHex + ":" + strings.Repeat("00", 16) + ":" + bodyHex},
		{"truncated_tag_15B", ivHex + ":" + tagHex[:30] + ":" + bodyHex},
		{"oversized_tag_17B", ivHex + ":" + tagHex + "aa:" + bodyHex},
		{"odd_length_tag_hex", ivHex + ":" + tagHex[:31] + ":" + bodyHex},
		{"non_hex_tag", ivHex + ":" + strings.Repeat("zz", 16) + ":" + bodyHex},
		{"wrong_iv_bit", flipHexByte(ivHex, 0, 0x01) + ":" + tagHex + ":" + bodyHex},
		{"oversized_iv_13B", ivHex + "00:" + tagHex + ":" + bodyHex},
		{"tampered_body", ivHex + ":" + tagHex + ":" + flipHexByte(bodyHex, 0, 0x01)},
		{"truncated_body", ivHex + ":" + tagHex + ":" + bodyHex[:len(bodyHex)-2]},
		{"non_hex_body", ivHex + ":" + tagHex + ":gggg"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := gk.Decrypt(tc.input)
			if err != nil {
				t.Fatalf("expected nil error for 3-part unauthentic input, got %v", err)
			}
			if res.WasAuthentic || res.Plaintext != "" {
				t.Fatalf("expected unauthentic empty result, got %+v", res)
			}
		})
	}
}

func TestKeyVaultsWrongKeyAndCrossSizeRotation(t *testing.T) {
	sizes := []int{16, 24, 32}
	for _, oldSize := range sizes {
		for _, newSize := range sizes {
			t.Run(fmt.Sprintf("%dB_to_%dB", oldSize, newSize), func(t *testing.T) {
				oldKey := randomKeyBase64(t, oldSize)
				newKey := randomKeyBase64(t, newSize)
				unrelatedKey := randomKeyBase64(t, 32)

				oldGK, err := NewKeyVaultsGateKeeper(oldKey, "")
				if err != nil {
					t.Fatalf("init oldGK: %v", err)
				}
				legacyCT, err := oldGK.Encrypt("legacy-secret")
				if err != nil {
					t.Fatalf("oldGK.Encrypt: %v", err)
				}

				// New key alone cannot decrypt legacy ciphertext.
				newOnlyGK, err := NewKeyVaultsGateKeeper(newKey, "")
				if err != nil {
					t.Fatalf("init newOnlyGK: %v", err)
				}
				res, err := newOnlyGK.Decrypt(legacyCT)
				if err != nil || res.WasAuthentic || res.Plaintext != "" {
					t.Fatalf("newOnlyGK should fail authentically: res=%+v err=%v", res, err)
				}

				// Rotating gatekeeper (new active + old fallback) decrypts legacy ciphertext.
				rotatingGK, err := NewKeyVaultsGateKeeper(newKey, oldKey)
				if err != nil {
					t.Fatalf("init rotatingGK: %v", err)
				}
				res, err = rotatingGK.Decrypt(legacyCT)
				if err != nil || !res.WasAuthentic || res.Plaintext != "legacy-secret" {
					t.Fatalf("rotatingGK should decrypt via fallback: res=%+v err=%v", res, err)
				}

				// Unrelated key still fails both active and fallback.
				unrelatedGK, err := NewKeyVaultsGateKeeper(unrelatedKey, "")
				if err != nil {
					t.Fatalf("init unrelatedGK: %v", err)
				}
				unrelatedCT, err := unrelatedGK.Encrypt("other")
				if err != nil {
					t.Fatalf("unrelatedGK.Encrypt: %v", err)
				}
				res, err = rotatingGK.Decrypt(unrelatedCT)
				if err != nil || res.WasAuthentic || res.Plaintext != "" {
					t.Fatalf("rotatingGK must reject unrelated key ciphertext: res=%+v err=%v", res, err)
				}
			})
		}
	}
}

func TestKeyVaultsKeyLengthAndEncodingValidation(t *testing.T) {
	valid32 := randomKeyBase64(t, 32)

	invalidLengths := []int{1, 5, 15, 17, 23, 25, 31, 33, 64}
	for _, n := range invalidLengths {
		badKey := randomKeyBase64(t, n)

		t.Run(fmt.Sprintf("active_%dB", n), func(t *testing.T) {
			_, err := NewKeyVaultsGateKeeper(badKey, "")
			if !errors.Is(err, ErrInvalidKeyLength) {
				t.Fatalf("expected ErrInvalidKeyLength for %dB active key, got %v", n, err)
			}
			wantSub := fmt.Sprintf("`%s` must be 16, 24, or 32 bytes (128, 192, or 256 bits) when base64 decoded, got %d bytes.", EnvKeyVaultsSecret, n)
			if !strings.Contains(err.Error(), wantSub) {
				t.Fatalf("error %q missing %q", err.Error(), wantSub)
			}
		})

		t.Run(fmt.Sprintf("fallback_%dB", n), func(t *testing.T) {
			_, err := NewKeyVaultsGateKeeper(valid32, badKey)
			if !errors.Is(err, ErrInvalidKeyLength) {
				t.Fatalf("expected ErrInvalidKeyLength for %dB fallback key, got %v", n, err)
			}
			wantSub := fmt.Sprintf("`%s` must be 16, 24, or 32 bytes (128, 192, or 256 bits) when base64 decoded, got %d bytes.", EnvKeyVaultsFallbackSecret, n)
			if !strings.Contains(err.Error(), wantSub) {
				t.Fatalf("error %q missing %q", err.Error(), wantSub)
			}
		})
	}

	t.Run("invalid_base64_active", func(t *testing.T) {
		_, err := NewKeyVaultsGateKeeper("!!!not-valid-base64!!!", "")
		if !errors.Is(err, ErrInvalidBase64Secret) {
			t.Fatalf("expected ErrInvalidBase64Secret, got %v", err)
		}
	})

	t.Run("invalid_base64_fallback", func(t *testing.T) {
		_, err := NewKeyVaultsGateKeeper(valid32, "!!!not-valid-base64!!!")
		if !errors.Is(err, ErrInvalidBase64Secret) {
			t.Fatalf("expected ErrInvalidBase64Secret, got %v", err)
		}
	})

	t.Run("unpadded_and_urlsafe_base64_accepted", func(t *testing.T) {
		raw := make([]byte, 32)
		for i := range raw {
			raw[i] = byte(0xf0 + (i % 16)) // ensures '+' / '/' in std and '-' / '_' in URL-safe
		}
		stdPadded := base64.StdEncoding.EncodeToString(raw)
		stdRaw := base64.RawStdEncoding.EncodeToString(raw)
		urlPadded := base64.URLEncoding.EncodeToString(raw)
		urlRaw := base64.RawURLEncoding.EncodeToString(raw)

		refGK, err := NewKeyVaultsGateKeeper(stdPadded, "")
		if err != nil {
			t.Fatalf("refGK: %v", err)
		}
		ct, err := refGK.Encrypt("encoding-compat")
		if err != nil {
			t.Fatalf("Encrypt: %v", err)
		}

		for name, enc := range map[string]string{
			"raw_std":    stdRaw,
			"url_padded": urlPadded,
			"url_raw":    urlRaw,
		} {
			gk, err := NewKeyVaultsGateKeeper(enc, "")
			if err != nil {
				t.Fatalf("%s init failed: %v", name, err)
			}
			res, err := gk.Decrypt(ct)
			if err != nil || !res.WasAuthentic || res.Plaintext != "encoding-compat" {
				t.Fatalf("%s decrypt mismatch: res=%+v err=%v", name, res, err)
			}
		}
	})
}

func TestIsKeyVaultsSecretBearerToken(t *testing.T) {
	active := "active-secret-token"
	fallback := "fallback-secret-token"

	cases := []struct {
		name     string
		active   string
		fallback string
		header   string
		want     bool
	}{
		{"matches_active", active, fallback, "Bearer " + active, true},
		{"matches_fallback", active, fallback, "Bearer " + fallback, true},
		{"rejects_wrong_token", active, fallback, "Bearer wrong-secret-token", false},
		{"rejects_empty_header", active, fallback, "", false},
		{"rejects_missing_prefix", active, fallback, active, false},
		{"rejects_lowercase_prefix", active, fallback, "bearer " + active, false},
		{"rejects_extra_space", active, fallback, "Bearer  " + active, false},
		{"missing_active_disables_fallback", "", fallback, "Bearer " + fallback, false},
		{"blank_active_disables_fallback", "  \t\n ", fallback, "Bearer " + fallback, false},
		{"untrimmed_active_matches_raw_only", "  " + active + "  ", "", "Bearer   " + active + "  ", true},
		{"untrimmed_active_rejects_trimmed", "  " + active + "  ", "", "Bearer " + active, false},
		{"same_fallback_dedup_still_matches_active", active, active, "Bearer " + active, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(EnvKeyVaultsSecret, tc.active)
			t.Setenv(EnvKeyVaultsFallbackSecret, tc.fallback)

			if got := IsKeyVaultsSecretBearerToken(tc.header); got != tc.want {
				t.Fatalf("IsKeyVaultsSecretBearerToken(%q) = %v, want %v", tc.header, got, tc.want)
			}
			if got := IsKeyVaultsSecretBearerTokenForSecrets(tc.header, tc.active, tc.fallback); got != tc.want {
				t.Fatalf("IsKeyVaultsSecretBearerTokenForSecrets(%q) = %v, want %v", tc.header, got, tc.want)
			}
		})
	}
}

func TestGetUserKeyVaultsErrorsAndConcurrency(t *testing.T) {
	t.Run("format_error_propagates", func(t *testing.T) {
		t.Setenv(EnvKeyVaultsSecret, randomKeyBase64(t, 32))
		t.Setenv(EnvKeyVaultsFallbackSecret, "")
		malformed := "not-three-parts"
		_, err := GetUserKeyVaults(&malformed, "usr_1")
		if !errors.Is(err, ErrInvalidEncryptedFormat) {
			t.Fatalf("expected ErrInvalidEncryptedFormat, got %v", err)
		}
	})

	t.Run("missing_env_error_propagates_for_non_empty_input", func(t *testing.T) {
		t.Setenv(EnvKeyVaultsSecret, "")
		t.Setenv(EnvKeyVaultsFallbackSecret, "")
		blob := "aa:bb:cc"
		_, err := GetUserKeyVaults(&blob, "usr_1")
		if !errors.Is(err, ErrKeyVaultsSecretNotSet) {
			t.Fatalf("expected ErrKeyVaultsSecretNotSet, got %v", err)
		}
	})

	t.Run("concurrent_encrypt_decrypt", func(t *testing.T) {
		gk, err := NewKeyVaultsGateKeeper(randomKeyBase64(t, 32), randomKeyBase64(t, 16))
		if err != nil {
			t.Fatalf("init: %v", err)
		}

		const workers = 16
		const iterations = 25
		var wg sync.WaitGroup
		errCh := make(chan error, workers*iterations)

		for w := range workers {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for i := range iterations {
					msg := fmt.Sprintf("worker-%d-iter-%d", id, i)
					ct, err := gk.Encrypt(msg)
					if err != nil {
						errCh <- err
						return
					}
					res, err := gk.Decrypt(ct)
					if err != nil {
						errCh <- err
						return
					}
					if !res.WasAuthentic || res.Plaintext != msg {
						errCh <- fmt.Errorf("mismatch for %s: %+v", msg, res)
						return
					}
				}
			}(w)
		}

		wg.Wait()
		close(errCh)
		for err := range errCh {
			t.Fatal(err)
		}
	})
}
