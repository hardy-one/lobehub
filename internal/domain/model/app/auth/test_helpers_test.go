package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"sync"
	"testing"
	"time"
)

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestClock(now time.Time) *testClock {
	return &testClock{now: now}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(duration time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(duration)
}

var (
	testRSAKeyOnce sync.Once
	testRSAKey     *rsa.PrivateKey
	testRSAKeyErr  error
)

func loadTestRSAKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	testRSAKeyOnce.Do(func() {
		testRSAKey, testRSAKeyErr = rsa.GenerateKey(rand.Reader, 2048)
	})
	if testRSAKeyErr != nil {
		t.Fatalf("generate RSA key: %v", testRSAKeyErr)
	}
	return testRSAKey
}

func testServiceAccountJSON(t *testing.T, project string) string {
	t.Helper()
	key := loadTestRSAKey(t)
	der := x509.MarshalPKCS1PrivateKey(key)
	payload, err := json.Marshal(map[string]string{
		"type":         "service_account",
		"client_email": "vertex-test@example.test",
		"private_key": string(pem.EncodeToMemory(&pem.Block{
			Type:  "RSA PRIVATE KEY",
			Bytes: der,
		})),
		"project_id": project,
	})
	if err != nil {
		t.Fatalf("marshal service account: %v", err)
	}
	return string(payload)
}
