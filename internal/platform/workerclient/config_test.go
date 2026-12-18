package workerclient

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func clearWorkerEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		EnvAddr,
		EnvDialTimeoutMS,
		EnvDefaultTimeoutMS,
		EnvMaxMessageSize,
		EnvTLS,
		EnvInsecure,
		EnvTLSServerName,
		EnvTLSRootCAFile,
	} {
		t.Setenv(name, "")
	}
}

func TestConfigFromEnvDefaults(t *testing.T) {
	clearWorkerEnv(t)

	cfg, err := ConfigFromEnv()
	if err != nil {
		t.Fatalf("ConfigFromEnv: %v", err)
	}
	if DefaultAddr != "127.0.0.1:50051" || DefaultDialTimeout != 10*time.Second ||
		DefaultCallTimeout != 30*time.Second || DefaultMaxMessageSize != 80*1024*1024 {
		t.Fatalf("package defaults drifted: %q %s %s %d", DefaultAddr, DefaultDialTimeout, DefaultCallTimeout, DefaultMaxMessageSize)
	}
	if cfg.Addr != DefaultAddr {
		t.Fatalf("Addr = %q, want %q", cfg.Addr, DefaultAddr)
	}
	if cfg.DialTimeout != DefaultDialTimeout {
		t.Fatalf("DialTimeout = %s, want %s", cfg.DialTimeout, DefaultDialTimeout)
	}
	if cfg.DefaultTimeout != DefaultCallTimeout {
		t.Fatalf("DefaultTimeout = %s, want %s", cfg.DefaultTimeout, DefaultCallTimeout)
	}
	if cfg.MaxMessageSize != DefaultMaxMessageSize {
		t.Fatalf("MaxMessageSize = %d, want %d", cfg.MaxMessageSize, DefaultMaxMessageSize)
	}
	if cfg.UseTLS || cfg.Insecure {
		t.Fatalf("UseTLS/Insecure = %v/%v, want false/false", cfg.UseTLS, cfg.Insecure)
	}
	if cfg.TLSServerName != "" || cfg.TLSRootCAFile != "" {
		t.Fatalf("TLS fields = %q/%q, want empty", cfg.TLSServerName, cfg.TLSRootCAFile)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if got := cfg.withDefaults().transportMode(); got != transportPlaintext {
		t.Fatalf("loopback default transport mode = %v, want plaintext", got)
	}

	client, err := New(cfg)
	if err != nil {
		t.Fatalf("New(default cfg): %v", err)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestConfigFromEnvOverrides(t *testing.T) {
	t.Run("all overrides", func(t *testing.T) {
		clearWorkerEnv(t)
		t.Setenv(EnvAddr, " worker.internal:8443 ")
		t.Setenv(EnvDialTimeoutMS, "2500")
		t.Setenv(EnvDefaultTimeoutMS, "4500")
		t.Setenv(EnvMaxMessageSize, "123456")
		t.Setenv(EnvTLS, "true")
		t.Setenv(EnvTLSServerName, "worker.internal")
		t.Setenv(EnvTLSRootCAFile, "/etc/lobe/worker-ca.pem")

		cfg, err := ConfigFromEnv()
		if err != nil {
			t.Fatalf("ConfigFromEnv: %v", err)
		}
		if cfg.Addr != "worker.internal:8443" {
			t.Fatalf("Addr = %q", cfg.Addr)
		}
		if cfg.DialTimeout != 2500*time.Millisecond {
			t.Fatalf("DialTimeout = %s", cfg.DialTimeout)
		}
		if cfg.DefaultTimeout != 4500*time.Millisecond {
			t.Fatalf("DefaultTimeout = %s", cfg.DefaultTimeout)
		}
		if cfg.MaxMessageSize != 123456 {
			t.Fatalf("MaxMessageSize = %d", cfg.MaxMessageSize)
		}
		if !cfg.UseTLS || cfg.Insecure {
			t.Fatalf("UseTLS/Insecure = %v/%v", cfg.UseTLS, cfg.Insecure)
		}
		if cfg.TLSServerName != "worker.internal" || cfg.TLSRootCAFile != "/etc/lobe/worker-ca.pem" {
			t.Fatalf("TLS config = %q/%q", cfg.TLSServerName, cfg.TLSRootCAFile)
		}
		if got := cfg.withDefaults().transportMode(); got != transportTLS {
			t.Fatalf("transport mode = %v, want TLS", got)
		}
	})

	t.Run("insecure requires explicit opt-in for remote", func(t *testing.T) {
		clearWorkerEnv(t)
		t.Setenv(EnvAddr, "10.0.0.5:50051")
		cfg, err := ConfigFromEnv()
		if err != nil {
			t.Fatalf("ConfigFromEnv: %v", err)
		}
		if got := cfg.withDefaults().transportMode(); got != transportTLS {
			t.Fatalf("remote default transport mode = %v, want TLS", got)
		}

		t.Setenv(EnvInsecure, "1")
		cfg, err = ConfigFromEnv()
		if err != nil {
			t.Fatalf("ConfigFromEnv insecure: %v", err)
		}
		if got := cfg.withDefaults().transportMode(); got != transportPlaintext {
			t.Fatalf("explicit insecure transport mode = %v, want plaintext", got)
		}
	})
}

func TestConfigFromEnvInvalidValues(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
	}{
		{"negative dial timeout", map[string]string{EnvDialTimeoutMS: "-1"}},
		{"non-numeric dial timeout", map[string]string{EnvDialTimeoutMS: "abc"}},
		{"zero default timeout", map[string]string{EnvDefaultTimeoutMS: "0"}},
		{"negative default timeout", map[string]string{EnvDefaultTimeoutMS: "-20"}},
		{"non-numeric default timeout", map[string]string{EnvDefaultTimeoutMS: "30s"}},
		{"negative max message size", map[string]string{EnvMaxMessageSize: "-5"}},
		{"zero max message size", map[string]string{EnvMaxMessageSize: "0"}},
		{"non-numeric max message size", map[string]string{EnvMaxMessageSize: "1.5"}},
		{"invalid tls bool", map[string]string{EnvTLS: "maybe"}},
		{"invalid insecure bool", map[string]string{EnvInsecure: "perhaps"}},
		{"tls and insecure conflict", map[string]string{EnvTLS: "1", EnvInsecure: "1"}},
		{"insecure with server name", map[string]string{EnvInsecure: "1", EnvTLSServerName: "worker"}},
		{"insecure with ca file", map[string]string{EnvInsecure: "1", EnvTLSRootCAFile: "/ca.pem"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearWorkerEnv(t)
			for key, value := range tc.env {
				t.Setenv(key, value)
			}
			if _, err := ConfigFromEnv(); err == nil {
				t.Fatalf("ConfigFromEnv accepted invalid config %v", tc.env)
			}
		})
	}
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	sentinel := "127.0.0.1:50051"
	cases := []struct {
		name string
		cfg  Config
	}{
		{"empty addr", Config{}},
		{"whitespace addr", Config{Addr: "127.0.0.1 50051"}},
		{"negative dial timeout", Config{Addr: sentinel, DialTimeout: -time.Second}},
		{"negative default timeout", Config{Addr: sentinel, DefaultTimeout: -time.Second}},
		{"negative max message size", Config{Addr: sentinel, MaxMessageSize: -1}},
		{"tls and insecure", Config{Addr: sentinel, UseTLS: true, Insecure: true}},
		{"insecure with server name", Config{Addr: sentinel, Insecure: true, TLSServerName: "worker"}},
		{"insecure with ca file", Config{Addr: sentinel, Insecure: true, TLSRootCAFile: "/ca.pem"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if client, err := New(tc.cfg); err == nil {
				_ = client.Close()
				t.Fatalf("New accepted invalid config %+v", tc.cfg)
			}
		})
	}
}

func TestNewNormalizesDefaultsAndLoadsTLSConfig(t *testing.T) {
	client, err := New(Config{Addr: "127.0.0.1:50051"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	cfg := client.Config()
	if cfg.DialTimeout != DefaultDialTimeout || cfg.DefaultTimeout != DefaultCallTimeout || cfg.MaxMessageSize != DefaultMaxMessageSize {
		t.Fatalf("normalized config = %+v", cfg)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if client, err := New(Config{
		Addr:          "worker.internal:50051",
		TLSRootCAFile: filepath.Join(t.TempDir(), "missing.pem"),
	}); err == nil {
		_ = client.Close()
		t.Fatal("New accepted a missing CA file")
	}

	invalidCA := filepath.Join(t.TempDir(), "invalid.pem")
	if err := os.WriteFile(invalidCA, []byte("not a certificate"), 0o600); err != nil {
		t.Fatalf("write invalid CA: %v", err)
	}
	if client, err := New(Config{
		Addr:          "worker.internal:50051",
		TLSRootCAFile: invalidCA,
	}); err == nil {
		_ = client.Close()
		t.Fatal("New accepted an invalid CA file")
	} else if !strings.Contains(err.Error(), "no valid certificates") {
		t.Fatalf("invalid CA error = %v", err)
	}
}

func TestTransportModeSelection(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
		want transportMode
	}{
		{name: "ipv4 loopback", cfg: Config{Addr: "127.0.0.1:50051"}, want: transportPlaintext},
		{name: "localhost", cfg: Config{Addr: "localhost:50051"}, want: transportPlaintext},
		{name: "ipv6 loopback", cfg: Config{Addr: "[::1]:50051"}, want: transportPlaintext},
		{name: "unix socket", cfg: Config{Addr: "unix:///var/run/lobe-worker.sock"}, want: transportPlaintext},
		{name: "remote host defaults to TLS", cfg: Config{Addr: "worker.internal:50051"}, want: transportTLS},
		{name: "remote ip defaults to TLS", cfg: Config{Addr: "10.0.0.5:50051"}, want: transportTLS},
		{name: "loopback with TLS", cfg: Config{Addr: "127.0.0.1:50051", UseTLS: true}, want: transportTLS},
		{name: "remote explicit insecure", cfg: Config{Addr: "10.0.0.5:50051", Insecure: true}, want: transportPlaintext},
		{name: "tls server name implies TLS", cfg: Config{Addr: "10.0.0.5:50051", TLSServerName: "worker.internal"}, want: transportTLS},
		{name: "ca file implies TLS", cfg: Config{Addr: "127.0.0.1:50051", TLSRootCAFile: "/ca.pem"}, want: transportTLS},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			normalized := tc.cfg.withDefaults()
			if err := normalized.validate(); err != nil {
				t.Fatalf("validate: %v", err)
			}
			if got := normalized.transportMode(); got != tc.want {
				t.Fatalf("transportMode() = %v, want %v", got, tc.want)
			}
		})
	}
}
