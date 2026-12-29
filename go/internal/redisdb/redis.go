package redisdb

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"time"

	"github.com/redis/go-redis/v9"
)

// Timeout limits one request.
const Timeout = 3 * time.Second

var (
	deploymentID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)

	errPlainRedis = errors.New("durable Redis requires rediss or private/loopback address")

	// lookupIP resolves hostnames before a plaintext connection is opened. Tests
	// replace it to check the address rules without depending on DNS.
	lookupIP = func(ctx context.Context, host string) ([]netip.Addr, error) {
		return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	}

	// dialTCP dials one verified address. Tests replace it to exercise the
	// multi-address fallback without real listeners.
	dialTCP = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
)

// Open connects to the Redis that execution, scheduling and device dispatch
// share.
func Open(endpoint, deployment string, concurrency int) (*redis.Client, error) {
	if !deploymentID.MatchString(deployment) {
		return nil, errors.New("durable Redis requires a deployment ID")
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" ||
		u.Scheme != "rediss" && u.Scheme != "redis" {
		return nil, errPlainRedis
	}
	if u.Scheme == "redis" {
		if addr, err := netip.ParseAddr(u.Hostname()); err == nil && !allowedPlainAddr(addr) {
			return nil, errPlainRedis
		}
	}
	opt, err := redis.ParseURL(endpoint)
	if err != nil {
		return nil, errors.New("invalid durable Redis endpoint")
	}
	// Retrying a command with an uncertain response is an application decision.
	opt.MaxRetries = -1
	opt.PoolSize = min(64, concurrency+4)
	opt.MaxActiveConns = opt.PoolSize
	// go-redis otherwise creates a second, independently sized pipeline
	// pool. Keep batched and single requests inside the same socket budget.
	opt.PipelinePoolSize = -1
	// Each new connection costs a TLS handshake and a login. Those not used for
	// ConnMaxIdleTime are closed.
	opt.MaxIdleConns = opt.PoolSize
	opt.ConnMaxIdleTime = time.Minute
	opt.ContextTimeoutEnabled = true
	opt.DialTimeout = Timeout
	opt.ReadTimeout = Timeout
	opt.WriteTimeout = Timeout
	opt.PoolTimeout = Timeout
	if u.Scheme == "redis" {
		opt.Dialer = plainDialer(opt.DialTimeout)
	}
	db := redis.NewClient(opt)
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	if db.Ping(ctx).Err() != nil {
		db.Close()
		return nil, errors.New("durable Redis unavailable")
	}
	return db, nil
}

// allowedPlainAddr reports whether a plaintext Redis connection may go to this
// address. Private and loopback addresses are on one machine or one private
// network; everything else needs TLS.
func allowedPlainAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsValid() && (addr.IsPrivate() || addr.IsLoopback())
}

// verifiedPlainIPs resolves a host and refuses it unless every address is
// private or loopback. Returning the verified addresses lets the caller dial a
// literal IP instead of resolving the hostname again.
func verifiedPlainIPs(ctx context.Context, host string) ([]netip.Addr, error) {
	if addr, err := netip.ParseAddr(host); err == nil {
		if !allowedPlainAddr(addr) {
			return nil, errPlainRedis
		}
		return []netip.Addr{addr.Unmap()}, nil
	}
	ips, err := lookupIP(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil, errPlainRedis
	}
	verified := make([]netip.Addr, 0, len(ips))
	for _, addr := range ips {
		if !allowedPlainAddr(addr) {
			return nil, errPlainRedis
		}
		verified = append(verified, addr.Unmap())
	}
	return verified, nil
}

// plainDialer validates every resolved address on each new connection, so a
// hostname cannot later resolve to a public address and bypass the check. It
// then dials the verified literals in order within one shared timeout, so a
// host with several private addresses (for example ::1 before 127.0.0.1)
// still reaches the server listening on a later one. The hostname is never
// resolved again and nothing outside the verified set is dialed.
func plainDialer(timeout time.Duration) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, errPlainRedis
		}
		ips, err := verifiedPlainIPs(ctx, host)
		if err != nil {
			return nil, err
		}

		dialCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()

		// Split the budget evenly so an unreachable address (such as an IPv6
		// loopback with nothing listening) cannot spend the whole deadline.
		attemptTimeout := timeout / time.Duration(len(ips))
		var lastErr error
		for _, ip := range ips {
			if dialCtx.Err() != nil {
				break
			}
			target := net.JoinHostPort(ip.String(), port)
			attemptCtx, cancelAttempt := context.WithTimeout(dialCtx, attemptTimeout)
			conn, err := dialTCP(attemptCtx, network, target)
			cancelAttempt()
			if err == nil {
				return conn, nil
			}
			lastErr = fmt.Errorf("dial verified address %s: %w", target, err)
		}
		if lastErr == nil {
			lastErr = dialCtx.Err()
		}
		return nil, lastErr
	}
}
