package authn

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func webhookReq(headers map[string]string, body string) Request {
	req := testReq("POST", "/webhook", headers)
	req.Body = []byte(body)
	return req
}

func standardWebhookSecret() string {
	return "whsec_" + base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
}

func signStandardWebhook(t *testing.T, secret, id, timestamp, body string) string {
	t.Helper()
	raw := secret
	if len(raw) >= 6 && raw[:6] == "whsec_" {
		raw = raw[6:]
	}
	key, err := base64.StdEncoding.DecodeString(raw)
	assertNoError(t, err)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + timestamp + "." + body))
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func TestStandardWebhookVerifier(t *testing.T) {
	now := time.Unix(1_800_000_000, 500*int64(time.Millisecond))
	verifier := &StandardWebhookVerifier{Secret: standardWebhookSecret(), Clock: func() time.Time { return now }}
	body := `{"data":{"message":"你好\n世界"}}`
	ts := strconv.FormatInt(now.Unix(), 10)
	validSignature := signStandardWebhook(t, verifier.Secret, "delivery-1", ts, body)
	headers := map[string]string{
		"webhook-id":        "delivery-1",
		"webhook-timestamp": ts,
		"webhook-signature": "v1,invalid " + validSignature + " v1,other",
	}
	result, err := verifier.Verify(context.Background(), webhookReq(headers, body))
	assertNoError(t, err)
	if result.Platform != "standard_webhooks" || result.WebhookID != "delivery-1" || string(result.Payload) != body {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.Actor.PrincipalType() != kernel.PrincipalWebhook || result.Actor.UserID() != "" {
		t.Fatalf("unexpected webhook actor: %+v", result.Actor)
	}

	// Tampered body.
	_, err = verifier.Verify(context.Background(), webhookReq(headers, body+" "))
	assertErrorIs(t, err, ErrInvalidSignature)

	// Wrong key.
	wrongKey := "whsec_" + base64.StdEncoding.EncodeToString([]byte("abcdefghijklmnopqrstuvwxyz012345"))
	wrong := &StandardWebhookVerifier{Secret: wrongKey, Clock: func() time.Time { return now }}
	_, err = wrong.Verify(context.Background(), webhookReq(headers, body))
	assertErrorIs(t, err, ErrInvalidSignature)

	// Stale timestamps: +/-301 fail, -290 passes.
	for _, delta := range []int64{-301, 301} {
		staleTs := strconv.FormatInt(now.Unix()+delta, 10)
		sig := signStandardWebhook(t, verifier.Secret, "delivery-1", staleTs, body)
		h := map[string]string{"webhook-id": "delivery-1", "webhook-timestamp": staleTs, "webhook-signature": sig}
		_, err = verifier.Verify(context.Background(), webhookReq(h, body))
		assertErrorIs(t, err, ErrStaleTimestamp)
	}
	okTs := strconv.FormatInt(now.Unix()-290, 10)
	okSig := signStandardWebhook(t, verifier.Secret, "delivery-1", okTs, body)
	_, err = verifier.Verify(context.Background(), webhookReq(map[string]string{
		"webhook-id": "delivery-1", "webhook-timestamp": okTs, "webhook-signature": okSig,
	}, body))
	assertNoError(t, err)

	// Missing headers.
	for _, header := range []string{"webhook-id", "webhook-timestamp", "webhook-signature"} {
		copied := make(map[string]string, len(headers))
		for k, v := range headers {
			copied[k] = v
		}
		delete(copied, header)
		_, err = verifier.Verify(context.Background(), webhookReq(copied, body))
		assertErrorIs(t, err, ErrMissingSignature)
	}

	// Missing secret.
	_, err = (&StandardWebhookVerifier{}).Verify(context.Background(), webhookReq(headers, body))
	assertErrorIs(t, err, ErrMissingSignature)

	// Linq uses the same scheme with its own platform tag.
	linq := &LinqWebhookVerifier{Secret: verifier.Secret, Clock: func() time.Time { return now }}
	result, err = linq.Verify(context.Background(), webhookReq(headers, body))
	assertNoError(t, err)
	if result.Platform != "linq" {
		t.Fatalf("linq platform = %q", result.Platform)
	}
}

func TestSlackWebhookVerifier(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	secret := "slack-signing-secret"
	verifier := &SlackWebhookVerifier{SigningSecret: secret, Clock: func() time.Time { return now }}
	body := `{"type":"url_verification","challenge":"abc"}`
	ts := strconv.FormatInt(now.Unix(), 10)
	sig := "v0=" + hexHMAC(secret, "v0:"+ts+":", body)
	headers := map[string]string{"x-slack-request-timestamp": ts, "x-slack-signature": sig}
	result, err := verifier.Verify(context.Background(), webhookReq(headers, body))
	assertNoError(t, err)
	if result.Platform != "slack" {
		t.Fatalf("platform = %q", result.Platform)
	}
	headers["x-slack-signature"] = "v0=" + hexHMAC(secret, "v0:"+ts+":", body+" ")
	_, err = verifier.Verify(context.Background(), webhookReq(headers, body))
	assertErrorIs(t, err, ErrInvalidSignature)
	staleTs := strconv.FormatInt(now.Unix()-301, 10)
	_, err = verifier.Verify(context.Background(), webhookReq(map[string]string{
		"x-slack-request-timestamp": staleTs,
		"x-slack-signature":         "v0=" + hexHMAC(secret, "v0:"+staleTs+":", body),
	}, body))
	assertErrorIs(t, err, ErrStaleTimestamp)
	_, err = verifier.Verify(context.Background(), webhookReq(map[string]string{"x-slack-request-timestamp": ts}, body))
	assertErrorIs(t, err, ErrMissingSignature)
}

func encryptFeishuBody(t *testing.T, plaintext, encryptKey string) string {
	t.Helper()
	key := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(key[:])
	assertNoError(t, err)
	iv := []byte("0123456789abcdef")
	padding := aes.BlockSize - len(plaintext)%aes.BlockSize
	padded := append([]byte(plaintext), make([]byte, padding)...)
	for i := len(plaintext); i < len(padded); i++ {
		padded[i] = byte(padding)
	}
	ciphertext := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ciphertext, padded)
	return base64.StdEncoding.EncodeToString(append(iv, ciphertext...))
}

func TestFeishuWebhookVerifier(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	verifier := &FeishuWebhookVerifier{VerificationToken: "verify-token", Clock: func() time.Time { return now }}
	body := `{"header":{"token":"verify-token","event_type":"im.message.receive_v1"}}`
	result, err := verifier.Verify(context.Background(), webhookReq(nil, body))
	assertNoError(t, err)
	if result.Platform != "feishu" {
		t.Fatalf("platform = %q", result.Platform)
	}

	// Wrong token.
	_, err = verifier.Verify(context.Background(), webhookReq(nil, `{"header":{"token":"wrong"}}`))
	assertErrorIs(t, err, ErrInvalidSignature)

	// Derived forward token when only AppSecret is configured.
	derived := &FeishuWebhookVerifier{AppSecret: "app-secret", Clock: func() time.Time { return now }}
	token := ComputeFeishuForwardToken("app-secret")
	if token != hexHMAC("app-secret", "lobehub:feishu-webhook") {
		t.Fatalf("derived token mismatch: %s", token)
	}
	_, err = derived.Verify(context.Background(), webhookReq(nil, `{"token":"`+token+`"}`))
	assertNoError(t, err)

	// Encrypted event body.
	plaintext := `{"header":{"token":"verify-token"},"event":{"message":"hello"}}`
	encrypted := encryptFeishuBody(t, plaintext, "encrypt-key")
	encVerifier := &FeishuWebhookVerifier{VerificationToken: "verify-token", EncryptKey: "encrypt-key", Clock: func() time.Time { return now }}
	encBody, err := json.Marshal(map[string]string{"encrypt": encrypted})
	assertNoError(t, err)
	result, err = encVerifier.Verify(context.Background(), webhookReq(nil, string(encBody)))
	assertNoError(t, err)
	if string(result.Payload) != plaintext {
		t.Fatalf("decrypted payload = %s", string(result.Payload))
	}

	// Encrypted body without key / wrong key.
	_, err = verifier.Verify(context.Background(), webhookReq(nil, string(encBody)))
	assertErrorIs(t, err, ErrInvalidCredential)
	wrongKey := &FeishuWebhookVerifier{VerificationToken: "verify-token", EncryptKey: "other-key", Clock: func() time.Time { return now }}
	_, err = wrongKey.Verify(context.Background(), webhookReq(nil, string(encBody)))
	assertErrorIs(t, err, ErrInvalidCredential)

	// Missing token.
	_, err = verifier.Verify(context.Background(), webhookReq(nil, `{"header":{}}`))
	assertErrorIs(t, err, ErrInvalidSignature)
}

func TestDingTalkWeComTelegramLineWebhooks(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	nowMs := strconv.FormatInt(now.UnixMilli(), 10)
	body := `{"msgtype":"text"}`

	// DingTalk.
	ding := &DingTalkWebhookVerifier{ClientSecret: "ding-secret", Clock: func() time.Time { return now }}
	sign := base64.StdEncoding.EncodeToString([]byte(hexHMACBase64("ding-secret", nowMs+"\nding-secret")))
	// hexHMACBase64 helper returns raw digest bytes encoded directly in test.
	_ = sign
	dingHeaders := map[string]string{"timestamp": nowMs, "sign": base64StdHMAC("ding-secret", nowMs+"\nding-secret")}
	result, err := ding.Verify(context.Background(), webhookReq(dingHeaders, body))
	assertNoError(t, err)
	if result.Platform != "dingtalk" {
		t.Fatalf("platform = %q", result.Platform)
	}
	dingHeaders["sign"] = "bad"
	_, err = ding.Verify(context.Background(), webhookReq(dingHeaders, body))
	assertErrorIs(t, err, ErrInvalidSignature)
	staleMs := strconv.FormatInt(now.Add(61*time.Minute).UnixMilli(), 10)
	_, err = ding.Verify(context.Background(), webhookReq(map[string]string{
		"timestamp": staleMs,
		"sign":      base64StdHMAC("ding-secret", staleMs+"\nding-secret"),
	}, body))
	assertErrorIs(t, err, ErrStaleTimestamp)

	// WeCom.
	wecom := &WeComWebhookVerifier{Secret: "wecom-secret", Clock: func() time.Time { return now }}
	wHeaders := map[string]string{
		"x-lobehub-wecom-timestamp": nowMs,
		"x-lobehub-wecom-signature": hexHMAC("wecom-secret", nowMs+".", body),
	}
	result, err = wecom.Verify(context.Background(), webhookReq(wHeaders, body))
	assertNoError(t, err)
	if result.Platform != "wecom" {
		t.Fatalf("platform = %q", result.Platform)
	}
	wHeaders["x-lobehub-wecom-signature"] = hexHMAC("wecom-secret", nowMs+".", body+"x")
	_, err = wecom.Verify(context.Background(), webhookReq(wHeaders, body))
	assertErrorIs(t, err, ErrInvalidSignature)
	wHeaders["x-lobehub-wecom-signature"] = "zz"
	_, err = wecom.Verify(context.Background(), webhookReq(wHeaders, body))
	assertErrorIs(t, err, ErrInvalidSignature)
	wHeaders["x-lobehub-wecom-timestamp"] = strconv.FormatInt(now.Add(6*time.Minute).UnixMilli(), 10)
	_, err = wecom.Verify(context.Background(), webhookReq(wHeaders, body))
	assertErrorIs(t, err, ErrStaleTimestamp)

	// Telegram.
	tg := &TelegramWebhookVerifier{SecretToken: "tg-secret", Clock: func() time.Time { return now }}
	result, err = tg.Verify(context.Background(), webhookReq(map[string]string{"X-Telegram-Bot-Api-Secret-Token": "tg-secret"}, body))
	assertNoError(t, err)
	if result.Platform != "telegram" {
		t.Fatalf("platform = %q", result.Platform)
	}
	_, err = tg.Verify(context.Background(), webhookReq(map[string]string{"X-Telegram-Bot-Api-Secret-Token": "bad"}, body))
	assertErrorIs(t, err, ErrInvalidSignature)
	_, err = tg.Verify(context.Background(), webhookReq(nil, body))
	assertErrorIs(t, err, ErrMissingSignature)

	// LINE.
	line := &LineWebhookVerifier{ChannelSecret: "line-secret", Clock: func() time.Time { return now }}
	lineSig := base64StdHMAC("line-secret", body)
	result, err = line.Verify(context.Background(), webhookReq(map[string]string{"X-Line-Signature": lineSig}, body))
	assertNoError(t, err)
	if result.Platform != "line" {
		t.Fatalf("platform = %q", result.Platform)
	}
	_, err = line.Verify(context.Background(), webhookReq(map[string]string{"X-Line-Signature": "bad"}, body))
	assertErrorIs(t, err, ErrInvalidSignature)
}

func hexHMACBase64(secret, data string) string { return hexHMAC(secret, data) }

func base64StdHMAC(secret, data string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(data))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func TestQQAndDiscordEd25519Webhooks(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	body := `{"op":13}`
	timestamp := "1800000000"

	// QQ: derive the Ed25519 key from the repeated client secret seed.
	secret := "qq-secret"
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = secret[i%len(secret)]
	}
	private := ed25519.NewKeyFromSeed(seed)
	sig := ed25519.Sign(private, append([]byte(timestamp), []byte(body)...))
	qq := &QQWebhookVerifier{ClientSecret: secret, Clock: func() time.Time { return now }}
	result, err := qq.Verify(context.Background(), webhookReq(map[string]string{
		"X-Signature-Timestamp": timestamp,
		"X-Signature-Ed25519":   hex.EncodeToString(sig),
	}, body))
	assertNoError(t, err)
	if result.Platform != "qq" {
		t.Fatalf("platform = %q", result.Platform)
	}
	_, err = qq.Verify(context.Background(), webhookReq(map[string]string{
		"X-Signature-Timestamp": timestamp,
		"X-Signature-Ed25519":   hex.EncodeToString(sig),
	}, body+" "))
	assertErrorIs(t, err, ErrInvalidSignature)
	_, err = qq.Verify(context.Background(), webhookReq(map[string]string{
		"X-Signature-Timestamp": timestamp,
		"X-Signature-Ed25519":   "zz",
	}, body))
	assertErrorIs(t, err, ErrInvalidSignature)
	_, err = qq.Verify(context.Background(), webhookReq(map[string]string{
		"X-Signature-Timestamp": "abc",
		"X-Signature-Ed25519":   hex.EncodeToString(sig),
	}, body))
	assertErrorIs(t, err, ErrMissingSignature)

	// Discord: random Ed25519 keypair.
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	assertNoError(t, err)
	discord := &DiscordWebhookVerifier{PublicKeyHex: hex.EncodeToString(publicKey), Clock: func() time.Time { return now }}
	discordSig := ed25519.Sign(privateKey, append([]byte(timestamp), []byte(body)...))
	discordHeaders := map[string]string{
		"X-Signature-Timestamp": timestamp,
		"X-Signature-Ed25519":   hex.EncodeToString(discordSig),
	}
	result, err = discord.Verify(context.Background(), webhookReq(discordHeaders, body))
	assertNoError(t, err)
	if result.Platform != "discord" {
		t.Fatalf("platform = %q", result.Platform)
	}
	_, err = discord.Verify(context.Background(), webhookReq(discordHeaders, body+"x"))
	assertErrorIs(t, err, ErrInvalidSignature)
	_, err = (&DiscordWebhookVerifier{PublicKeyHex: "abcd"}).Verify(context.Background(), webhookReq(discordHeaders, body))
	assertErrorIs(t, err, ErrMisconfigured)
}

func TestLobeHubCustomAndWeChatWebhooks(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	body := `{"type":"message"}`
	secret := "bot-signing-secret"
	ts := strconv.FormatInt(now.Unix(), 10)
	custom := &LobeHubWebhookVerifier{Secret: secret, Clock: func() time.Time { return now }}
	validSig := "v1=" + hexHMAC(secret, ts+".", body)
	headers := map[string]string{
		"X-LobeHub-Timestamp": ts,
		"X-LobeHub-Signature": "v1=other " + validSig,
	}
	result, err := custom.Verify(context.Background(), webhookReq(headers, body))
	assertNoError(t, err)
	if result.Platform != "webhook" {
		t.Fatalf("platform = %q", result.Platform)
	}
	headers["X-LobeHub-Signature"] = "v1=" + hexHMAC(secret, ts+".", body+"x")
	_, err = custom.Verify(context.Background(), webhookReq(headers, body))
	assertErrorIs(t, err, ErrInvalidSignature)
	staleTs := strconv.FormatInt(now.Unix()-301, 10)
	_, err = custom.Verify(context.Background(), webhookReq(map[string]string{
		"X-LobeHub-Timestamp": staleTs,
		"X-LobeHub-Signature": "v1=" + hexHMAC(secret, staleTs+".", body),
	}, body))
	assertErrorIs(t, err, ErrStaleTimestamp)
	_, err = custom.Verify(context.Background(), webhookReq(map[string]string{"X-LobeHub-Timestamp": ts}, body))
	assertErrorIs(t, err, ErrMissingSignature)

	// WeChat service bearer token.
	wechat := &WeChatServiceWebhookVerifier{ServiceToken: "service-token", Clock: func() time.Time { return now }}
	result, err = wechat.Verify(context.Background(), webhookReq(map[string]string{
		HeaderAuthorization: "Bearer service-token",
	}, body))
	assertNoError(t, err)
	if result.Platform != "wechat" {
		t.Fatalf("platform = %q", result.Platform)
	}
	_, err = wechat.Verify(context.Background(), webhookReq(map[string]string{HeaderAuthorization: "Bearer wrong"}, body))
	assertErrorIs(t, err, ErrInvalidSignature)
	_, err = wechat.Verify(context.Background(), webhookReq(nil, body))
	assertErrorIs(t, err, ErrMissingSignature)
	_, err = (&WeChatServiceWebhookVerifier{}).Verify(context.Background(), webhookReq(nil, body))
	assertErrorIs(t, err, ErrMisconfigured)
}
