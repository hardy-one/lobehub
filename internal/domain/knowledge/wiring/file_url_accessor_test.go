package wiring_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	platformcrypto "github.com/hardy-one/lobehub-native/internal/platform/crypto"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
)

func clearStorageEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		storage.EnvAccessKeyID,
		storage.EnvSecretAccessKey,
		storage.EnvSessionToken,
		storage.EnvEndpoint,
		storage.EnvInternalEndpoint,
		storage.EnvRegion,
		storage.EnvBucket,
		storage.EnvEnablePathStyle,
		storage.EnvSetACL,
		storage.EnvPreviewURLExpire,
		storage.EnvPublicDomain,
		storage.EnvLegacyPublicDomain,
		"LOBEHUB_URL",
		"APP_URL",
		"NODE_ENV",
	} {
		t.Setenv(key, "")
	}
}

func accessorStorageConfig() storage.Config {
	return storage.Config{
		AccessKeyID:        "AKIAACCESSKEY",
		SecretAccessKey:    "secret-access-key-value",
		Endpoint:           "https://s3.example.com",
		Bucket:             "bucket",
		Region:             "us-east-1",
		ForcePathStyle:     true,
		PreviewURLExpireIn: 2 * time.Hour,
	}
}

func TestS3FileURLAccessorProxyPublicAndSignedURLs(t *testing.T) {
	ctx := context.Background()
	signingTime := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	cfg := accessorStorageConfig()

	accessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Storage:      cfg,
		ProxyBaseURL: "https://app.lobehub.com/",
		Clock:        func() time.Time { return signingTime },
		KeyResolver: wiring.FileStorageKeyResolverFunc(func(
			_ context.Context,
			fileID string,
		) (string, error) {
			switch fileID {
			case "file_proxy":
				return "files/resolved.txt", nil
			default:
				return "", nil
			}
		}),
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor: %v", err)
	}

	proxyURL, err := accessor.GetFileAccessURL(ctx, core.AttachmentFileRecord{
		ID: "file_1", URL: "files/a.txt",
	})
	if err != nil || proxyURL != "https://app.lobehub.com/f/file_1" {
		t.Fatalf("production GetFileAccessURL = (%q, %v)", proxyURL, err)
	}

	signedRaw, err := accessor.GetFullFileURL(ctx, "files/a.txt")
	if err != nil {
		t.Fatalf("GetFullFileURL(raw): %v", err)
	}
	signedFull, err := accessor.GetFullFileURL(
		ctx, "https://s3.example.com/bucket/files/a.txt",
	)
	if err != nil {
		t.Fatalf("GetFullFileURL(full): %v", err)
	}
	if signedRaw != signedFull {
		t.Fatalf("raw and full URL resolved to different signatures:\n%s\n%s", signedRaw, signedFull)
	}
	parsed, err := url.Parse(signedRaw)
	if err != nil {
		t.Fatalf("parse signed URL: %v", err)
	}
	if parsed.Host != "s3.example.com" || parsed.Path != "/bucket/files/a.txt" {
		t.Fatalf("signed URL target = %s", signedRaw)
	}
	if parsed.Query().Get("X-Amz-Date") != "20260203T040506Z" ||
		parsed.Query().Get("X-Amz-Expires") != "7200" ||
		parsed.Query().Get("X-Amz-Signature") == "" {
		t.Fatalf("signed URL query = %v", parsed.Query())
	}
	if strings.Contains(signedRaw, cfg.SecretAccessKey) {
		t.Fatal("signed URL leaked the secret access key")
	}

	// Virtual-host URLs strip the leading slash to produce the S3 key.
	virtualHostCfg := accessorStorageConfig()
	virtualHostCfg.ForcePathStyle = false
	virtualHostClient, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Storage: virtualHostCfg,
		Clock:   func() time.Time { return signingTime },
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor virtual host: %v", err)
	}
	virtualSigned, err := virtualHostClient.GetFullFileURL(
		ctx, "https://bucket.s3.example.com/files/a.txt",
	)
	if err != nil {
		t.Fatalf("GetFullFileURL virtual host: %v", err)
	}
	if strings.Contains(virtualSigned, "s3.example.com/bucket") {
		t.Fatalf("virtual-host URL unexpectedly used path-style target: %s", virtualSigned)
	}

	// Proxy URLs resolve their backing key through the injected resolver.
	resolved, err := accessor.GetFullFileURL(ctx, "https://app.lobehub.com/f/file_proxy")
	if err != nil {
		t.Fatalf("GetFullFileURL proxy: %v", err)
	}
	resolvedParsed, err := url.Parse(resolved)
	if err != nil {
		t.Fatalf("parse resolved proxy URL: %v", err)
	}
	if resolvedParsed.Path != "/bucket/files/resolved.txt" {
		t.Fatalf("resolved proxy key path = %q", resolvedParsed.Path)
	}
	if _, err := accessor.GetFullFileURL(ctx, "https://app.lobehub.com/f/missing"); !errors.Is(
		err, wiring.ErrFileStorageKeyNotFound,
	) {
		t.Fatalf("missing proxy file error = %v, want ErrFileStorageKeyNotFound", err)
	}

	for _, stored := range []string{"", "internal://document_1"} {
		got, err := accessor.GetFullFileURL(ctx, stored)
		if err != nil || got != "" {
			t.Fatalf("GetFullFileURL(%q) = (%q, %v), want empty", stored, got, err)
		}
	}

	publicCfg := accessorStorageConfig()
	publicCfg.SetACL = true
	publicCfg.PublicDomain = "https://cdn.example.com/"
	publicAccessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Storage: publicCfg,
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor public: %v", err)
	}
	if got, err := publicAccessor.GetFullFileURL(ctx, "files/a.txt"); err != nil ||
		got != "https://cdn.example.com/bucket/files/a.txt" {
		t.Fatalf("path-style public URL = (%q, %v)", got, err)
	}

	publicCfg.ForcePathStyle = false
	publicAccessor, err = wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Storage: publicCfg,
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor public virtual host: %v", err)
	}
	if got, err := publicAccessor.GetFullFileURL(ctx, "files/a.txt"); err != nil ||
		got != "https://cdn.example.com/files/a.txt" {
		t.Fatalf("virtual-host public URL = (%q, %v)", got, err)
	}

	devAccessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Storage:      cfg,
		ProxyBaseURL: "https://app.lobehub.com",
		Dev:          true,
		Clock:        func() time.Time { return signingTime },
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor dev: %v", err)
	}
	devURL, err := devAccessor.GetFileAccessURL(ctx, core.AttachmentFileRecord{
		ID: "file_1", URL: "files/a.txt",
	})
	if err != nil || !strings.Contains(devURL, "X-Amz-Signature=") {
		t.Fatalf("dev GetFileAccessURL = (%q, %v), want signed URL", devURL, err)
	}
}

func TestS3FileURLAccessorEnvDisabledAndMissingCredentials(t *testing.T) {
	ctx := context.Background()
	signingTime := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

	t.Run("env credentials and config", func(t *testing.T) {
		clearStorageEnv(t)
		t.Setenv(storage.EnvEndpoint, "https://s3.example.com")
		t.Setenv(storage.EnvBucket, "bucket")
		t.Setenv(storage.EnvAccessKeyID, "ENVACCESS")
		t.Setenv(storage.EnvSecretAccessKey, "env-secret-value")
		t.Setenv("NODE_ENV", "development")
		t.Setenv("LOBEHUB_URL", "https://lobehub.example.com")

		accessor, err := wiring.NewS3FileURLAccessorFromEnv(nil,
			wiring.WithS3FileURLAccessorClock(func() time.Time { return signingTime }),
		)
		if err != nil {
			t.Fatalf("NewS3FileURLAccessorFromEnv: %v", err)
		}
		signed, err := accessor.GetFileAccessURL(ctx, core.AttachmentFileRecord{
			ID: "file_env", URL: "files/env.txt",
		})
		if err != nil {
			t.Fatalf("env GetFileAccessURL: %v", err)
		}
		parsed, err := url.Parse(signed)
		if err != nil {
			t.Fatalf("parse env signed URL: %v", err)
		}
		if !strings.Contains(parsed.Query().Get("X-Amz-Credential"), "ENVACCESS/") ||
			parsed.Query().Get("X-Amz-Date") != "20260304T050607Z" {
			t.Fatalf("env signed URL query = %v", parsed.Query())
		}
		if strings.Contains(signed, "env-secret-value") {
			t.Fatal("env signed URL leaked the secret")
		}
	})

	t.Run("missing credentials", func(t *testing.T) {
		clearStorageEnv(t)
		t.Setenv(storage.EnvEndpoint, "https://s3.example.com")
		t.Setenv(storage.EnvBucket, "bucket")
		t.Setenv("NODE_ENV", "development")

		accessor, err := wiring.NewS3FileURLAccessorFromEnv(nil,
			wiring.WithS3FileURLAccessorClock(func() time.Time { return signingTime }),
		)
		if err != nil {
			t.Fatalf("NewS3FileURLAccessorFromEnv: %v", err)
		}
		got, err := accessor.GetFileAccessURL(ctx, core.AttachmentFileRecord{
			ID: "file_missing", URL: "files/missing.txt",
		})
		if !errors.Is(err, wiring.ErrObjectStorageCredentialsMissing) || got != "" {
			t.Fatalf("missing credentials = (%q, %v)", got, err)
		}

		leakyResolver := wiring.ObjectStorageCredentialsResolverFunc(func(
			context.Context,
		) (storage.Credentials, error) {
			return storage.Credentials{}, errors.New("resolver failed with top-secret-value")
		})
		accessor, err = wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
			Storage:     accessorStorageConfig(),
			Credentials: leakyResolver,
		})
		if err != nil {
			t.Fatalf("NewS3FileURLAccessor leaky resolver: %v", err)
		}
		_, err = accessor.GetFullFileURL(ctx, "files/key.txt")
		if !errors.Is(err, wiring.ErrObjectStorageCredentialsMissing) ||
			strings.Contains(err.Error(), "top-secret-value") {
			t.Fatalf("leaky resolver error = %v", err)
		}
	})

	t.Run("disabled", func(t *testing.T) {
		clearStorageEnv(t)
		t.Setenv("NODE_ENV", "development")
		accessor, err := wiring.NewS3FileURLAccessorFromEnv(nil)
		if err != nil {
			t.Fatalf("NewS3FileURLAccessorFromEnv disabled: %v", err)
		}
		if got, err := accessor.GetFullFileURL(ctx, "files/a.txt"); !errors.Is(
			err, wiring.ErrObjectStorageDisabled,
		) || got != "" {
			t.Fatalf("disabled GetFullFileURL = (%q, %v)", got, err)
		}
		if _, err := accessor.GetFileAccessURL(ctx, core.AttachmentFileRecord{
			ID: "file_1", URL: "files/a.txt",
		}); !errors.Is(err, wiring.ErrObjectStorageDisabled) {
			t.Fatalf("dev disabled GetFileAccessURL error = %v", err)
		}

		production, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
			Disabled:     true,
			ProxyBaseURL: "https://app.lobehub.com",
		})
		if err != nil {
			t.Fatalf("NewS3FileURLAccessor disabled production: %v", err)
		}
		if got, err := production.GetFileAccessURL(ctx, core.AttachmentFileRecord{
			ID: "file_1", URL: "files/a.txt",
		}); err != nil || got != "https://app.lobehub.com/f/file_1" {
			t.Fatalf("disabled production proxy URL = (%q, %v)", got, err)
		}
	})
}

func TestS3FileURLAccessorKeyVaultsCredentials(t *testing.T) {
	ctx := context.Background()
	secret := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	gateKeeper, err := platformcrypto.NewKeyVaultsGateKeeper(secret, "")
	if err != nil {
		t.Fatalf("NewKeyVaultsGateKeeper: %v", err)
	}
	plaintext, err := json.Marshal(map[string]any{
		storage.EnvAccessKeyID:     "VAULTACCESS",
		storage.EnvSecretAccessKey: "vault-secret-value",
		"S3_SESSION_TOKEN":         "vault-session-token",
	})
	if err != nil {
		t.Fatalf("marshal vault payload: %v", err)
	}
	encrypted, err := gateKeeper.Encrypt(string(plaintext))
	if err != nil {
		t.Fatalf("encrypt vault payload: %v", err)
	}
	cfg := accessorStorageConfig()
	cfg.AccessKeyID = ""
	cfg.SecretAccessKey = ""
	signingTime := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)

	accessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Storage: cfg,
		Clock:   func() time.Time { return signingTime },
		Credentials: wiring.KeyVaultsObjectStorageCredentials{
			GateKeeper:         gateKeeper,
			EncryptedKeyVaults: encrypted,
			UserID:             "alice",
		},
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor KeyVaults: %v", err)
	}
	signed, err := accessor.GetFullFileURL(ctx, "files/vault.txt")
	if err != nil {
		t.Fatalf("KeyVaults GetFullFileURL: %v", err)
	}
	parsed, err := url.Parse(signed)
	if err != nil {
		t.Fatalf("parse KeyVaults signed URL: %v", err)
	}
	if !strings.Contains(parsed.Query().Get("X-Amz-Credential"), "VAULTACCESS/") ||
		parsed.Query().Get("X-Amz-Security-Token") != "vault-session-token" ||
		parsed.Query().Get("X-Amz-Date") != "20260405T060708Z" {
		t.Fatalf("KeyVaults signed URL query = %v", parsed.Query())
	}
	if strings.Contains(signed, "vault-secret-value") {
		t.Fatal("signed URL leaked the secret access key")
	}

	wrongGateKeeper, err := platformcrypto.NewKeyVaultsGateKeeper(
		base64.StdEncoding.EncodeToString([]byte("fedcba9876543210fedcba9876543210")), "",
	)
	if err != nil {
		t.Fatalf("NewKeyVaultsGateKeeper wrong key: %v", err)
	}
	brokenAccessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Storage: cfg,
		Credentials: wiring.KeyVaultsObjectStorageCredentials{
			GateKeeper:         wrongGateKeeper,
			EncryptedKeyVaults: encrypted,
			UserID:             "alice",
		},
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor broken KeyVaults: %v", err)
	}
	_, err = brokenAccessor.GetFullFileURL(ctx, "files/vault.txt")
	if !errors.Is(err, wiring.ErrObjectStorageCredentialsMissing) ||
		strings.Contains(err.Error(), encrypted) ||
		strings.Contains(err.Error(), "vault-secret-value") {
		t.Fatalf("broken KeyVaults error = %v", err)
	}
}

type recordingPresigner struct {
	key         string
	credentials storage.Credentials
}

func (p *recordingPresigner) PresignGet(
	_ context.Context,
	key string,
	_ storage.PresignGetOptions,
	credentials storage.Credentials,
) (string, error) {
	p.key = key
	p.credentials = credentials
	return "https://signed.example.com/" + key, nil
}

func TestS3FileURLAccessorInjectedPresigner(t *testing.T) {
	presigner := &recordingPresigner{}
	accessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Presigner: presigner,
		Credentials: wiring.StaticObjectStorageCredentials(storage.Credentials{
			AccessKeyID:     "injected-access",
			SecretAccessKey: "injected-secret",
		}),
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor: %v", err)
	}
	got, err := accessor.GetFullFileURL(context.Background(), "files/injected.txt")
	if err != nil {
		t.Fatalf("GetFullFileURL: %v", err)
	}
	if got != "https://signed.example.com/files/injected.txt" ||
		presigner.key != "files/injected.txt" ||
		presigner.credentials.AccessKeyID != "injected-access" ||
		presigner.credentials.SecretAccessKey != "injected-secret" {
		t.Fatalf("injected presigner got (%q, %+v)", got, presigner)
	}
}
