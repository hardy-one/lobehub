package auth

import (
	"time"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
)

// WebhookSecrets configures the reusable platform webhook verifiers. Empty
// values disable only that platform; no fallback secret is invented.
type WebhookSecrets struct {
	Standard                string
	LobeHub                 string
	SlackSigningSecret      string
	FeishuVerificationToken string
	FeishuAppSecret         string
	FeishuEncryptKey        string
	DingTalkClientSecret    string
	WeComSecret             string
	TelegramSecretToken     string
	LineChannelSecret       string
	QQClientSecret          string
	DiscordPublicKeyHex     string
	WeChatServiceToken      string
	Clock                   func() time.Time
}

// WebhookVerifiers maps normalized platform ids to the existing authn
// verifiers. The gateway only routes to a configured verifier; it never treats
// an unknown platform as verified.
func WebhookVerifiers(secrets WebhookSecrets) map[string]authn.WebhookVerifier {
	verifiers := make(map[string]authn.WebhookVerifier)
	clock := secrets.Clock
	if secrets.Standard != "" {
		verifiers["standard"] = &authn.StandardWebhookVerifier{Secret: secrets.Standard, Clock: clock}
	}
	if secrets.LobeHub != "" {
		verifiers["lobehub"] = &authn.LobeHubWebhookVerifier{Secret: secrets.LobeHub, Clock: clock}
	}
	if secrets.SlackSigningSecret != "" {
		verifiers["slack"] = &authn.SlackWebhookVerifier{SigningSecret: secrets.SlackSigningSecret, Clock: clock}
	}
	if secrets.FeishuVerificationToken != "" || secrets.FeishuAppSecret != "" {
		verifiers["feishu"] = &authn.FeishuWebhookVerifier{
			VerificationToken: secrets.FeishuVerificationToken,
			AppSecret:         secrets.FeishuAppSecret,
			EncryptKey:        secrets.FeishuEncryptKey,
			Clock:             clock,
		}
	}
	if secrets.DingTalkClientSecret != "" {
		verifiers["dingtalk"] = &authn.DingTalkWebhookVerifier{
			ClientSecret: secrets.DingTalkClientSecret,
			Clock:        clock,
		}
	}
	if secrets.WeComSecret != "" {
		verifiers["wecom"] = &authn.WeComWebhookVerifier{Secret: secrets.WeComSecret, Clock: clock}
	}
	if secrets.TelegramSecretToken != "" {
		verifiers["telegram"] = &authn.TelegramWebhookVerifier{
			SecretToken: secrets.TelegramSecretToken,
			Clock:       clock,
		}
	}
	if secrets.LineChannelSecret != "" {
		verifiers["line"] = &authn.LineWebhookVerifier{
			ChannelSecret: secrets.LineChannelSecret,
			Clock:         clock,
		}
	}
	if secrets.QQClientSecret != "" {
		verifiers["qq"] = &authn.QQWebhookVerifier{ClientSecret: secrets.QQClientSecret, Clock: clock}
	}
	if secrets.DiscordPublicKeyHex != "" {
		verifiers["discord"] = &authn.DiscordWebhookVerifier{
			PublicKeyHex: secrets.DiscordPublicKeyHex,
			Clock:        clock,
		}
	}
	if secrets.WeChatServiceToken != "" {
		verifiers["wechat"] = &authn.WeChatServiceWebhookVerifier{
			ServiceToken: secrets.WeChatServiceToken,
			Clock:        clock,
		}
	}
	return verifiers
}
