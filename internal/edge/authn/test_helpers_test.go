package authn

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type testKey struct {
	kid     string
	private *rsa.PrivateKey
}

func newTestKey(t *testing.T, kid string) *testKey {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	return &testKey{kid: kid, private: private}
}

func (k *testKey) jwks() *JWKS {
	return NewJWKS(JWKKey{KID: k.kid, Public: &k.private.PublicKey})
}

func (k *testKey) jwksJSON(t *testing.T) []byte {
	t.Helper()
	raw := map[string]any{
		"keys": []map[string]any{{
			"kty": "RSA",
			"alg": "RS256",
			"kid": k.kid,
			"n":   base64.RawURLEncoding.EncodeToString(k.private.PublicKey.N.Bytes()),
			"e":   base64.RawURLEncoding.EncodeToString([]byte{0x01, 0x00, 0x01}),
		}},
	}
	out, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal JWKS: %v", err)
	}
	return out
}

func signRS256(t *testing.T, key *testKey, claims map[string]any) string {
	t.Helper()
	return signRS256WithHeader(t, key, map[string]any{"alg": "RS256", "kid": key.kid}, claims)
}

func signRS256WithHeader(t *testing.T, key *testKey, header, claims map[string]any) string {
	t.Helper()
	headerBytes, err := json.Marshal(header)
	if err != nil {
		t.Fatalf("marshal header: %v", err)
	}
	claimsBytes, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}
	signingInput := base64.RawURLEncoding.EncodeToString(headerBytes) + "." +
		base64.RawURLEncoding.EncodeToString(claimsBytes)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key.private, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func baseClaims(now time.Time) map[string]any {
	return map[string]any{
		"sub": "user_1",
		"iat": now.Unix(),
		"exp": now.Add(time.Hour).Unix(),
	}
}

func testReq(method, path string, headers map[string]string) Request {
	h := make(map[string][]string, len(headers))
	for k, v := range headers {
		h[http.CanonicalHeaderKey(k)] = []string{v}
	}
	return Request{Method: method, Path: path, Header: h}
}

func testReqWithCookie(name, value string) Request {
	req := testReq("POST", "/trpc/topic.list", nil)
	req.Header.Set("Cookie", name+"="+value)
	return req
}

type fakeSessionStore struct {
	record   *SessionRecord
	err      error
	gotToken string
	calls    int
}

func (f *fakeSessionStore) GetSession(_ context.Context, cookieValue string) (*SessionRecord, error) {
	f.calls++
	f.gotToken = cookieValue
	if f.err != nil {
		return nil, f.err
	}
	return f.record, nil
}

type fakeUsers struct {
	active bool
	err    error
	gotID  string
	calls  int
}

func (f *fakeUsers) IsUserActive(_ context.Context, userID string) (bool, error) {
	f.calls++
	f.gotID = userID
	if f.err != nil {
		return false, f.err
	}
	return f.active, nil
}

type fakeAPIKeyStore struct {
	record *APIKeyRecord
	err    error
	gotKey string
	calls  int
}

func (f *fakeAPIKeyStore) FindByKey(_ context.Context, key string) (*APIKeyRecord, error) {
	f.calls++
	f.gotKey = key
	if f.err != nil {
		return nil, f.err
	}
	return f.record, nil
}

type fakeLastUsed struct {
	ch chan string
}

func newFakeLastUsed() *fakeLastUsed {
	return &fakeLastUsed{ch: make(chan string, 4)}
}

func (f *fakeLastUsed) UpdateLastUsed(_ context.Context, apiKeyID string) error {
	select {
	case f.ch <- apiKeyID:
	default:
	}
	return nil
}

type fakeWorkspacePort struct {
	active  bool
	allowed bool
	err     error
	calls   int
}

func (f *fakeWorkspacePort) HasActiveWorkspaceMembership(_ context.Context, _, _ string) (bool, error) {
	f.calls++
	if f.err != nil {
		return false, f.err
	}
	return f.active, nil
}

func (f *fakeWorkspacePort) CanUseWorkspaceAPIKeys(_ context.Context, _ string) (bool, error) {
	f.calls++
	if f.err != nil {
		return false, f.err
	}
	return f.allowed, nil
}

type fakeTicketStore struct {
	raw      string
	found    bool
	err      error
	gotKey   string
	getCalls int
}

func (f *fakeTicketStore) GetDel(_ context.Context, key string) (string, bool, error) {
	f.getCalls++
	f.gotKey = key
	if f.err != nil {
		return "", false, f.err
	}
	return f.raw, f.found, nil
}

type fakeChatAuth struct {
	userID string
	err    error
	calls  int
}

func (f *fakeChatAuth) DecryptChatAuth(_ context.Context, _ string) (string, error) {
	f.calls++
	if f.err != nil {
		return "", f.err
	}
	return f.userID, nil
}

type fakeOperationLiveness struct {
	principal *HeteroOperationPrincipal
	err       error
	gotCap    kernel.HeteroOperationCapability
	gotOp     string
	calls     int
}

func (f *fakeOperationLiveness) ResolveActiveHeteroOperation(_ context.Context, operationID string, capability kernel.HeteroOperationCapability) (*HeteroOperationPrincipal, error) {
	f.calls++
	f.gotOp = operationID
	f.gotCap = capability
	if f.err != nil {
		return nil, f.err
	}
	return f.principal, nil
}

type fakeGeoResolver struct {
	geo *kernel.ClientGeo
	err error
	got string
}

func (f *fakeGeoResolver) ResolveClientGeo(_ context.Context, _ Request, clientIP string) (*kernel.ClientGeo, error) {
	f.got = clientIP
	if f.err != nil {
		return nil, f.err
	}
	return f.geo, nil
}

func signLeaseForTest(t *testing.T, secret string, claims map[string]any) string {
	t.Helper()
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal lease claims: %v", err)
	}
	body := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("llm-relay-lease:" + body))
	return body + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func hexHMAC(secret string, parts ...string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	for _, part := range parts {
		mac.Write([]byte(part))
	}
	return hex.EncodeToString(mac.Sum(nil))
}

func assertErrorIs(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("expected error %v, got %v", target, err)
	}
}

func assertNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func ptr[T any](value T) *T { return &value }

func validAPIKeyString(prefix string) string {
	suffixLen := APIKeySuffixLength(prefix)
	return prefix + strings.Repeat("a", suffixLen)
}
