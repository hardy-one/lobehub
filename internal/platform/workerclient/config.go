package workerclient

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
)

// Environment variable names. LOBE_WORKER_DEFAULT_TIMEOUT_MS and
// LOBE_WORKER_MAX_MESSAGE_SIZE intentionally mirror the Rust worker's names
// and defaults so both sides can be configured from one shared environment.
const (
	EnvAddr             = "LOBE_WORKER_ADDR"
	EnvDialTimeoutMS    = "LOBE_WORKER_DIAL_TIMEOUT_MS"
	EnvDefaultTimeoutMS = "LOBE_WORKER_DEFAULT_TIMEOUT_MS"
	EnvMaxMessageSize   = "LOBE_WORKER_MAX_MESSAGE_SIZE"
	EnvTLS              = "LOBE_WORKER_TLS"
	EnvInsecure         = "LOBE_WORKER_INSECURE"
	EnvTLSServerName    = "LOBE_WORKER_TLS_SERVER_NAME"
	EnvTLSRootCAFile    = "LOBE_WORKER_TLS_CA_FILE"
)

// Defaults mirror the Rust lobe-worker configuration
// (workers/crates/lobe-worker/src/config.rs).
const (
	// DefaultAddr matches the worker's DEFAULT_LISTEN_ADDR.
	DefaultAddr = "127.0.0.1:50051"
	// DefaultCallTimeout matches the worker's DEFAULT_TIMEOUT_MS (30s).
	DefaultCallTimeout = 30 * time.Second
	// DefaultDialTimeout bounds each connection attempt made by grpc.NewClient.
	DefaultDialTimeout = 10 * time.Second
	// DefaultMaxMessageSize matches the worker's DEFAULT_MAX_MESSAGE_SIZE (80 MiB)
	// and is applied to both send and receive limits.
	DefaultMaxMessageSize = 80 * 1024 * 1024
)

// Config controls the WorkerService gRPC client.
//
// Zero DialTimeout, DefaultTimeout and MaxMessageSize select the package
// defaults. Addr is required in a Config passed to New; ConfigFromEnv fills it
// from LOBE_WORKER_ADDR (default 127.0.0.1:50051). Negative durations and a
// negative message size are invalid; empty Addr is invalid.
//
// Transport security semantics:
//   - Loopback Addr defaults to plaintext (insecure, matching the local worker).
//   - Non-loopback Addr defaults to TLS using system roots.
//   - TLSRootCAFile and TLSServerName imply TLS.
//   - UseTLS forces TLS even for loopback targets.
//   - Insecure explicitly allows plaintext for non-loopback targets. It cannot
//     be combined with UseTLS or any TLS-specific setting.
//
// Thus plaintext to a remote address is never enabled implicitly.
type Config struct {
	// Addr is the worker gRPC target, for example "127.0.0.1:50051".
	Addr string
	// DialTimeout bounds each connection attempt (grpc MinConnectTimeout).
	DialTimeout time.Duration
	// DefaultTimeout is applied to calls whose context has no deadline.
	DefaultTimeout time.Duration
	// MaxMessageSize caps both outgoing request and incoming response messages.
	MaxMessageSize int
	// UseTLS forces TLS; normally TLS is selected automatically for
	// non-loopback addresses or when TLS fields are set.
	UseTLS bool
	// Insecure explicitly allows plaintext to a non-loopback address.
	Insecure bool
	// TLSServerName overrides the server name used for TLS verification.
	TLSServerName string
	// TLSRootCAFile is an optional PEM file with additional root CAs.
	TLSRootCAFile string
}

// ConfigFromEnv builds a Config from LOBE_WORKER_* environment variables.
// Unset or empty variables fall back to the documented defaults. Malformed
// values (non-integer milliseconds, non-positive sizes/timeouts, invalid
// booleans) return an error rather than being silently ignored.
func ConfigFromEnv() (Config, error) {
	cfg := Config{
		Addr:           strings.TrimSpace(os.Getenv(EnvAddr)),
		DialTimeout:    DefaultDialTimeout,
		DefaultTimeout: DefaultCallTimeout,
		MaxMessageSize: DefaultMaxMessageSize,
		TLSServerName:  strings.TrimSpace(os.Getenv(EnvTLSServerName)),
		TLSRootCAFile:  strings.TrimSpace(os.Getenv(EnvTLSRootCAFile)),
	}
	if cfg.Addr == "" {
		cfg.Addr = DefaultAddr
	}

	var err error
	if cfg.DialTimeout, err = durationMillisFromEnv(EnvDialTimeoutMS, cfg.DialTimeout); err != nil {
		return Config{}, err
	}
	if cfg.DefaultTimeout, err = durationMillisFromEnv(EnvDefaultTimeoutMS, cfg.DefaultTimeout); err != nil {
		return Config{}, err
	}
	if cfg.MaxMessageSize, err = sizeFromEnv(EnvMaxMessageSize, cfg.MaxMessageSize); err != nil {
		return Config{}, err
	}
	if cfg.UseTLS, err = boolFromEnv(EnvTLS); err != nil {
		return Config{}, err
	}
	if cfg.Insecure, err = boolFromEnv(EnvInsecure); err != nil {
		return Config{}, err
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate reports whether the configuration is usable. Zero durations and a
// zero MaxMessageSize are treated as "use default" and are accepted; negative
// durations, negative message sizes and an empty address are rejected.
func (c Config) Validate() error {
	normalized := c.withDefaults()
	return normalized.validate()
}

func (c Config) withDefaults() Config {
	c.Addr = strings.TrimSpace(c.Addr)
	if c.DialTimeout == 0 {
		c.DialTimeout = DefaultDialTimeout
	}
	if c.DefaultTimeout == 0 {
		c.DefaultTimeout = DefaultCallTimeout
	}
	if c.MaxMessageSize == 0 {
		c.MaxMessageSize = DefaultMaxMessageSize
	}
	c.TLSServerName = strings.TrimSpace(c.TLSServerName)
	c.TLSRootCAFile = strings.TrimSpace(c.TLSRootCAFile)
	return c
}

func (c Config) validate() error {
	if c.Addr == "" {
		return errors.New("workerclient: address must not be empty")
	}
	if strings.ContainsAny(c.Addr, " \t\r\n") {
		return fmt.Errorf("workerclient: address %q must not contain whitespace", c.Addr)
	}
	if c.DialTimeout < 0 {
		return fmt.Errorf("workerclient: dial timeout must be positive, got %s", c.DialTimeout)
	}
	if c.DefaultTimeout < 0 {
		return fmt.Errorf("workerclient: default timeout must be positive, got %s", c.DefaultTimeout)
	}
	if c.MaxMessageSize < 0 {
		return fmt.Errorf("workerclient: max message size must be positive, got %d", c.MaxMessageSize)
	}
	if c.UseTLS && c.Insecure {
		return errors.New("workerclient: TLS and Insecure cannot both be enabled")
	}
	if c.Insecure && (c.TLSServerName != "" || c.TLSRootCAFile != "") {
		return errors.New("workerclient: Insecure cannot be combined with TLS server name or CA file")
	}
	return nil
}

type transportMode int

const (
	transportPlaintext transportMode = iota
	transportTLS
)

// transportMode resolves the security mode from the configuration. It assumes
// the configuration has already been normalized and validated.
func (c Config) transportMode() transportMode {
	if c.UseTLS || c.TLSServerName != "" || c.TLSRootCAFile != "" {
		return transportTLS
	}
	if c.Insecure {
		return transportPlaintext
	}
	if isLoopbackAddr(c.Addr) {
		return transportPlaintext
	}
	return transportTLS
}

func isLoopbackAddr(addr string) bool {
	if strings.HasPrefix(addr, "unix:") || strings.HasPrefix(addr, "unix://") {
		return true
	}
	host := addr
	if h, _, err := net.SplitHostPort(addr); err == nil {
		host = h
	} else if idx := strings.Index(addr, "://"); idx >= 0 {
		rest := addr[idx+3:]
		rest = strings.TrimPrefix(rest, "/")
		if slash := strings.IndexByte(rest, '/'); slash >= 0 {
			rest = rest[:slash]
		}
		if h, _, err := net.SplitHostPort(rest); err == nil {
			host = h
		} else {
			host = rest
		}
	}
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (c Config) transportCredentials() (credentials.TransportCredentials, error) {
	if c.transportMode() == transportPlaintext {
		return insecure.NewCredentials(), nil
	}
	tlsConfig := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: c.TLSServerName,
	}
	if c.TLSRootCAFile != "" {
		pemBytes, err := os.ReadFile(c.TLSRootCAFile)
		if err != nil {
			return nil, fmt.Errorf("workerclient: read TLS root CA file: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, fmt.Errorf("workerclient: TLS root CA file %q contains no valid certificates", c.TLSRootCAFile)
		}
		tlsConfig.RootCAs = pool
	}
	return credentials.NewTLS(tlsConfig), nil
}

func durationMillisFromEnv(name string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}
	ms, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("workerclient: %s must be an integer number of milliseconds: %w", name, err)
	}
	if ms <= 0 {
		return 0, fmt.Errorf("workerclient: %s must be greater than zero, got %d", name, ms)
	}
	return time.Duration(ms) * time.Millisecond, nil
}

func sizeFromEnv(name string, fallback int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}
	size, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("workerclient: %s must be an integer number of bytes: %w", name, err)
	}
	if size <= 0 {
		return 0, fmt.Errorf("workerclient: %s must be greater than zero, got %d", name, size)
	}
	if int64(int(size)) != size {
		return 0, fmt.Errorf("workerclient: %s exceeds the platform int range: %d", name, size)
	}
	return int(size), nil
}

func boolFromEnv(name string) (bool, error) {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	switch raw {
	case "", "0", "false", "no", "off":
		return false, nil
	case "1", "true", "yes", "on":
		return true, nil
	default:
		return false, fmt.Errorf("workerclient: %s must be a boolean, got %q", name, raw)
	}
}
