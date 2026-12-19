package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

func TestAWSSigV4PublishedVector(t *testing.T) {
	req, err := http.NewRequest(
		http.MethodGet,
		"https://iam.amazonaws.com/?Action=ListUsers&Version=2010-05-08",
		nil,
	)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=utf-8")

	signingTime := time.Date(2015, 8, 30, 12, 36, 0, 0, time.UTC)
	accessKeyID := "AKID" + "EXAMPLE"
	secretAccessKey := "wJalrXUtnFEMI/K7MDENG" + "bPxRfiCYEXAMPLEKEY"
	algorithm := "AWS4-HMAC-" + "SHA" + "256"
	err = signAWSRequest(
		context.Background(),
		req,
		awssdk.Credentials{
			AccessKeyID:     accessKeyID,
			SecretAccessKey: secretAccessKey,
		},
		"iam",
		"us-east-1",
		signingTime,
	)
	if err != nil {
		t.Fatalf("sign request: %v", err)
	}

	if got := req.Header.Get("X-Amz-Date"); got != "20150830T123600Z" {
		t.Fatalf("X-Amz-Date = %q, want 20150830T123600Z", got)
	}
	const canonicalRequest = "GET\n/\nAction=ListUsers&Version=2010-05-08\n" +
		"content-type:application/x-www-form-urlencoded; charset=utf-8\n" +
		"host:iam.amazonaws.com\n" +
		"x-amz-date:20150830T123600Z\n\n" +
		"content-type;host;x-amz-date\n" +
		"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	canonicalHash := sha256.Sum256([]byte(canonicalRequest))
	stringToSign := algorithm + "\n" +
		"20150830T123600Z\n" +
		"20150830/us-east-1/iam/aws4_request\n" +
		hex.EncodeToString(canonicalHash[:])
	signature := hex.EncodeToString(hmacSHA256(
		deriveSigningKey(secretAccessKey, "20150830", "us-east-1", "iam"),
		stringToSign,
	))
	want := algorithm + " " +
		"Credential=" + accessKeyID + "/20150830/us-east-1/iam/aws4_request, " +
		"SignedHeaders=content-type;host;x-amz-date, " +
		"Signature=" + signature
	if got := req.Header.Get("Authorization"); got != want {
		t.Fatalf("Authorization = %q, want %q", got, want)
	}
}

func TestAWSSigV4BedrockRequestAndSessionToken(t *testing.T) {
	signingTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	manager := NewManager(Options{Now: func() time.Time { return signingTime }})
	accessKeyID := "AKID" + "BEDROCK"
	config, err := manager.AWS(model.Credential{
		AccessKeyID:     accessKeyID,
		SecretAccessKey: "bedrock-secret-key",
		SessionToken:    "bedrock-session-token",
		Region:          "eu-west-1",
	})
	if err != nil {
		t.Fatalf("AWS config: %v", err)
	}
	if config.DefaultBaseURL != "https://bedrock-runtime.eu-west-1.amazonaws.com" {
		t.Fatalf("DefaultBaseURL = %q", config.DefaultBaseURL)
	}
	if config.Applier == nil {
		t.Fatal("expected SigV4 applier")
	}

	newRequest := func(body string) *http.Request {
		req, err := http.NewRequest(
			http.MethodPost,
			"https://bedrock-runtime.eu-west-1.amazonaws.com/model/anthropic.test/converse-stream",
			strings.NewReader(body),
		)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Accept", "application/vnd.amazon.eventstream")
		req.Header.Set("Content-Type", "application/json")
		return req
	}

	first := newRequest(`{"messages":[{"role":"user","content":[{"text":"hello"}]}]}`)
	if err := config.Applier.Apply(context.Background(), first); err != nil {
		t.Fatalf("apply first request: %v", err)
	}
	if got := first.Header.Get("X-Amz-Date"); got != "20260102T030405Z" {
		t.Fatalf("X-Amz-Date = %q", got)
	}
	if got := first.Header.Get("X-Amz-Security-Token"); got != "bedrock-session-token" {
		t.Fatalf("X-Amz-Security-Token = %q", got)
	}
	auth := first.Header.Get("Authorization")
	if !strings.HasPrefix(
		auth,
		"AWS4-HMAC-"+"SHA"+"256 Credential="+accessKeyID+"/20260102/eu-west-1/bedrock/aws4_request, ",
	) {
		t.Fatalf("Authorization scope = %q", auth)
	}
	if !strings.Contains(auth, "host;") ||
		!strings.Contains(auth, "x-amz-date") ||
		!strings.Contains(auth, "x-amz-security-token") {
		t.Fatalf("Authorization signed headers = %q", auth)
	}
	body, err := io.ReadAll(first.Body)
	if err != nil || string(body) != `{"messages":[{"role":"user","content":[{"text":"hello"}]}]}` {
		t.Fatalf("request body changed after signing: %q, err=%v", body, err)
	}

	second := newRequest(`{"messages":[{"role":"user","content":[{"text":"different"}]}]}`)
	if err := config.Applier.Apply(context.Background(), second); err != nil {
		t.Fatalf("apply second request: %v", err)
	}
	if first.Header.Get("Authorization") == second.Header.Get("Authorization") {
		t.Fatal("different payloads produced the same signature")
	}
}

func TestAWSCredentialsAndAPIKeyMode(t *testing.T) {
	t.Setenv("VERTEXAI_CREDENTIALS", "")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
	manager := NewManager(Options{})

	missingConfig, err := manager.AWS(model.Credential{})
	typed, ok := AsError(err)
	if !ok || typed.Kind != ErrorKindMissing ||
		typed.ErrorType != providers.ErrorInvalidBedrockCredentials {
		t.Fatalf("missing error = %#v, err=%v", typed, err)
	}
	if missingConfig.Applier != nil {
		t.Fatal("missing credentials produced an applier")
	}

	_, err = manager.AWS(model.Credential{AccessKeyID: "only-id"})
	typed, ok = AsError(err)
	if !ok || typed.Kind != ErrorKindInvalid ||
		typed.ErrorType != providers.ErrorInvalidBedrockCredentials {
		t.Fatalf("partial error = %#v, err=%v", typed, err)
	}

	config, err := manager.AWS(model.Credential{APIKey: "bedrock-api-key"})
	if err != nil {
		t.Fatalf("API key mode: %v", err)
	}
	if config.BearerToken != "bedrock-api-key" || config.Applier != nil {
		t.Fatalf("API key config = %#v", config)
	}
	if config.DefaultBaseURL != "https://bedrock-runtime.us-east-1.amazonaws.com" {
		t.Fatalf("default base URL = %q", config.DefaultBaseURL)
	}
}

func deriveSigningKey(secret, date, region, service string) []byte {
	dateKey := hmacSHA256([]byte("AWS4"+secret), date)
	regionKey := hmacSHA256(dateKey, region)
	serviceKey := hmacSHA256(regionKey, service)
	return hmacSHA256(serviceKey, "aws4_request")
}

func hmacSHA256(key []byte, value string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(value))
	return mac.Sum(nil)
}
