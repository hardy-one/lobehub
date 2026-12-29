package redisdb

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/lobehub/lobehub/go/internal/testutil/testredis"
)

// A worker without turns still sends short bursts of commands. A new connection
// costs a TLS handshake and a login each time.
func TestBurstsReuseConnections(t *testing.T) {
	db, err := Open(testredis.URL(t), "pool", 12)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const burst = 12
	for range 5 {
		conns := make([]*redis.Conn, burst)
		for i := range conns {
			conns[i] = db.Conn()
			if err := conns[i].Ping(t.Context()).Err(); err != nil {
				t.Fatal(err)
			}
		}
		for _, conn := range conns {
			conn.Close()
		}
	}
	if opened := db.PoolStats().Misses; opened > burst {
		t.Fatalf("%d connections opened for bursts of %d", opened, burst)
	}
}

func TestAllowedPlainAddr(t *testing.T) {
	for _, tc := range []struct {
		addr string
		ok   bool
	}{
		{addr: "10.0.0.1", ok: true},
		{addr: "10.255.255.254", ok: true},
		{addr: "172.16.0.1", ok: true},
		{addr: "172.31.255.254", ok: true},
		{addr: "192.168.0.1", ok: true},
		{addr: "127.0.0.1", ok: true},
		{addr: "127.255.255.254", ok: true},
		{addr: "::1", ok: true},
		{addr: "fd00::1", ok: true},
		{addr: "fcff::1", ok: true},
		{addr: "::ffff:10.0.0.1", ok: true},
		{addr: "::ffff:192.168.1.5", ok: true},
		{addr: "::ffff:127.0.0.1", ok: true},
		{addr: "172.32.0.1", ok: false},
		{addr: "172.15.255.255", ok: false},
		{addr: "8.8.8.8", ok: false},
		{addr: "100.64.0.1", ok: false},
		{addr: "::ffff:8.8.8.8", ok: false},
		{addr: "fe80::1", ok: false},
	} {
		t.Run(tc.addr, func(t *testing.T) {
			addr, err := netip.ParseAddr(tc.addr)
			if err != nil {
				t.Fatal(err)
			}
			if got := allowedPlainAddr(addr); got != tc.ok {
				t.Fatalf("allowedPlainAddr(%s) = %v, want %v", tc.addr, got, tc.ok)
			}
		})
	}
	if allowedPlainAddr(netip.Addr{}) {
		t.Fatal("invalid address must not be allowed")
	}
}

func TestOpenRejectsPublicPlainAddressesBeforeDialing(t *testing.T) {
	var looked atomic.Bool
	replaceLookupIP(t, func(context.Context, string) ([]netip.Addr, error) {
		looked.Store(true)
		return nil, errors.New("literal addresses must not be looked up")
	})
	for _, endpoint := range []string{
		"redis://8.8.8.8:6379/0",
		"redis://172.32.0.1:6379/0",
		"redis://100.64.0.1:6379/0",
		"redis://[::ffff:8.8.8.8]:6379/0",
		"redis://user@8.8.8.8:6379/0",
	} {
		t.Run(endpoint, func(t *testing.T) {
			if _, err := Open(endpoint, "plain", 4); err == nil || !strings.Contains(err.Error(), "private/loopback") {
				t.Fatalf("Open(%q) error = %v, want private/loopback rejection", endpoint, err)
			}
		})
	}
	if looked.Load() {
		t.Fatal("literal public addresses must be rejected without DNS lookup")
	}
}

func TestOpenValidatesPlainEndpointShape(t *testing.T) {
	for _, endpoint := range []string{
		"http://192.0.2.1:6379",
		"unix:///tmp/redis.sock",
		"redis://",
		"redis://127.0.0.1:6379?x=1",
		"redis://127.0.0.1:6379#fragment",
	} {
		t.Run(endpoint, func(t *testing.T) {
			if _, err := Open(endpoint, "plain", 4); err == nil || !strings.Contains(err.Error(), "private/loopback") {
				t.Fatalf("Open(%q) error = %v, want endpoint rejection", endpoint, err)
			}
		})
	}
}

func TestOpenAllowsPlainRedisToLoopback(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go servePlainRedisStub(ln)
	port := ln.Addr().(*net.TCPAddr).Port

	t.Run("literal", func(t *testing.T) {
		var looked atomic.Bool
		replaceLookupIP(t, func(context.Context, string) ([]netip.Addr, error) {
			looked.Store(true)
			return nil, errors.New("literal addresses must not be looked up")
		})
		endpoint := fmt.Sprintf("redis://127.0.0.1:%d/0", port)
		db, err := Open(endpoint, "plain", 4)
		if err != nil {
			t.Fatalf("Open(%q) error = %v", endpoint, err)
		}
		defer db.Close()
		if err := db.Ping(t.Context()).Err(); err != nil {
			t.Fatalf("Ping() error = %v", err)
		}
		if looked.Load() {
			t.Fatal("literal loopback address must not be looked up")
		}
	})

	t.Run("hostname", func(t *testing.T) {
		var looked atomic.Bool
		var lookedHost atomic.Value
		replaceLookupIP(t, func(_ context.Context, host string) ([]netip.Addr, error) {
			looked.Store(true)
			lookedHost.Store(host)
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		})
		endpoint := fmt.Sprintf("redis://localhost:%d/0", port)
		db, err := Open(endpoint, "plain", 4)
		if err != nil {
			t.Fatalf("Open(%q) error = %v", endpoint, err)
		}
		defer db.Close()
		if err := db.Ping(t.Context()).Err(); err != nil {
			t.Fatalf("Ping() error = %v", err)
		}
		if !looked.Load() || lookedHost.Load() != "localhost" {
			t.Fatalf("lookup called = %v, host = %v, want localhost", looked.Load(), lookedHost.Load())
		}
	})
}

func TestPlainDialerAcceptsOnlyVerifiedPrivateAddresses(t *testing.T) {
	for _, tc := range []struct {
		name string
		ips  []string
		err  error
	}{
		{name: "public", ips: []string{"8.8.8.8"}},
		{name: "mixed", ips: []string{"127.0.0.1", "8.8.8.8"}},
		{name: "empty", ips: nil},
		{name: "lookup failure", err: errors.New("dns failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := 0
			replaceLookupIP(t, func(context.Context, string) ([]netip.Addr, error) {
				called++
				if tc.err != nil {
					return nil, tc.err
				}
				ips := make([]netip.Addr, 0, len(tc.ips))
				for _, ip := range tc.ips {
					ips = append(ips, netip.MustParseAddr(ip))
				}
				return ips, nil
			})
			conn, err := plainDialer(time.Second)(t.Context(), "tcp", "redis.invalid:6379")
			if conn != nil {
				conn.Close()
			}
			if err == nil || !strings.Contains(err.Error(), "private/loopback") {
				t.Fatalf("dial error = %v, want private/loopback rejection", err)
			}
			if called != 1 {
				t.Fatalf("lookup called %d times, want 1", called)
			}
		})
	}

	t.Run("private allowed", func(t *testing.T) {
		replaceLookupIP(t, func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("10.0.0.8")}, nil
		})
		ips, err := verifiedPlainIPs(t.Context(), "redis.internal")
		if err != nil || len(ips) != 1 || ips[0] != netip.MustParseAddr("10.0.0.8") {
			t.Fatalf("verifiedPlainIPs() = %v, %v, want 10.0.0.8", ips, err)
		}
	})

	t.Run("literal public", func(t *testing.T) {
		var looked atomic.Bool
		replaceLookupIP(t, func(context.Context, string) ([]netip.Addr, error) {
			looked.Store(true)
			return nil, errors.New("literal addresses must not be looked up")
		})
		conn, err := plainDialer(time.Second)(t.Context(), "tcp", "8.8.8.8:6379")
		if conn != nil {
			conn.Close()
		}
		if err == nil || !strings.Contains(err.Error(), "private/loopback") || looked.Load() {
			t.Fatalf("dial error = %v, looked = %v, want rejection without lookup", err, looked.Load())
		}
	})

	t.Run("dials first verified IP literal", func(t *testing.T) {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		go func() {
			conn, err := ln.Accept()
			if err == nil {
				conn.Close()
			}
		}()
		port := ln.Addr().(*net.TCPAddr).Port
		replaceLookupIP(t, func(_ context.Context, host string) ([]netip.Addr, error) {
			if host != "redis.invalid" {
				return nil, fmt.Errorf("unexpected host %q", host)
			}
			return []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("10.0.0.8")}, nil
		})
		conn, err := plainDialer(time.Second)(t.Context(), "tcp", fmt.Sprintf("redis.invalid:%d", port))
		if err != nil {
			t.Fatalf("dial error = %v", err)
		}
		defer conn.Close()
		if remote, ok := conn.RemoteAddr().(*net.TCPAddr); !ok || !remote.IP.Equal(net.ParseIP("127.0.0.1")) {
			t.Fatalf("remote address = %v, want verified 127.0.0.1", conn.RemoteAddr())
		}
	})
}

func TestPlainDialerFallsBackAcrossVerifiedAddresses(t *testing.T) {
	t.Run("falls back to the next verified literal when the first is unreachable", func(t *testing.T) {
		var looked atomic.Int32
		replaceLookupIP(t, func(_ context.Context, host string) ([]netip.Addr, error) {
			looked.Add(1)
			if host != "redis.invalid" {
				return nil, fmt.Errorf("unexpected host %q", host)
			}
			return []netip.Addr{netip.MustParseAddr("10.0.0.8"), netip.MustParseAddr("10.0.0.9")}, nil
		})
		var attempts []string
		replaceDialTCP(t, func(_ context.Context, _, addr string) (net.Conn, error) {
			attempts = append(attempts, addr)
			if strings.HasPrefix(addr, "10.0.0.8:") {
				return nil, errors.New("connection refused")
			}
			client, server := net.Pipe()
			go func() { _ = server.Close() }()
			return client, nil
		})

		conn, err := plainDialer(time.Second)(t.Context(), "tcp", "redis.invalid:6379")
		if err != nil {
			t.Fatalf("dial error = %v", err)
		}
		defer conn.Close()

		want := []string{"10.0.0.8:6379", "10.0.0.9:6379"}
		if !slices.Equal(attempts, want) {
			t.Fatalf("dial attempts = %v, want %v", attempts, want)
		}
		if looked.Load() != 1 {
			t.Fatalf("lookup called %d times, want 1", looked.Load())
		}
	})

	t.Run("stops at the first verified literal that connects", func(t *testing.T) {
		replaceLookupIP(t, func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("10.0.0.8"), netip.MustParseAddr("10.0.0.9")}, nil
		})
		calls := 0
		replaceDialTCP(t, func(_ context.Context, _, _ string) (net.Conn, error) {
			calls++
			client, server := net.Pipe()
			go func() { _ = server.Close() }()
			return client, nil
		})

		conn, err := plainDialer(time.Second)(t.Context(), "tcp", "redis.invalid:6379")
		if err != nil {
			t.Fatalf("dial error = %v", err)
		}
		defer conn.Close()
		if calls != 1 {
			t.Fatalf("dial called %d times, want 1", calls)
		}
	})

	t.Run("falls back from an unreachable loopback address to the listening one", func(t *testing.T) {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		go func() {
			conn, err := ln.Accept()
			if err == nil {
				conn.Close()
			}
		}()
		port := ln.Addr().(*net.TCPAddr).Port
		replaceLookupIP(t, func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("::1"), netip.MustParseAddr("127.0.0.1")}, nil
		})

		conn, err := plainDialer(time.Second)(t.Context(), "tcp", fmt.Sprintf("redis.invalid:%d", port))
		if err != nil {
			t.Fatalf("dial error = %v", err)
		}
		defer conn.Close()
		if remote, ok := conn.RemoteAddr().(*net.TCPAddr); !ok || !remote.IP.Equal(net.ParseIP("127.0.0.1")) {
			t.Fatalf("remote address = %v, want verified 127.0.0.1", conn.RemoteAddr())
		}
	})

	t.Run("reports the last verified address and failure when every literal fails", func(t *testing.T) {
		replaceLookupIP(t, func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("10.0.0.8"), netip.MustParseAddr("10.0.0.9")}, nil
		})
		replaceDialTCP(t, func(context.Context, string, string) (net.Conn, error) {
			return nil, errors.New("no route to host")
		})

		conn, err := plainDialer(time.Second)(t.Context(), "tcp", "redis.invalid:6379")
		if conn != nil {
			conn.Close()
		}
		if err == nil || !strings.Contains(err.Error(), "10.0.0.9:6379") || !strings.Contains(err.Error(), "no route to host") {
			t.Fatalf("dial error = %v, want last verified address and failure", err)
		}
	})

	t.Run("shares one deadline across candidates", func(t *testing.T) {
		replaceLookupIP(t, func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("10.0.0.8"), netip.MustParseAddr("10.0.0.9")}, nil
		})
		var attempts atomic.Int32
		replaceDialTCP(t, func(ctx context.Context, _, _ string) (net.Conn, error) {
			attempts.Add(1)
			<-ctx.Done()
			return nil, ctx.Err()
		})

		started := time.Now()
		conn, err := plainDialer(120*time.Millisecond)(t.Context(), "tcp", "redis.invalid:6379")
		elapsed := time.Since(started)
		if conn != nil {
			conn.Close()
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("dial error = %v, want context deadline exceeded", err)
		}
		if attempts.Load() != 2 {
			t.Fatalf("dial attempts = %d, want 2", attempts.Load())
		}
		if elapsed > time.Second || elapsed < 100*time.Millisecond {
			t.Fatalf("elapsed = %v, want the shared deadline to bound the attempts", elapsed)
		}
	})
}

func replaceDialTCP(t *testing.T, impl func(context.Context, string, string) (net.Conn, error)) {
	t.Helper()
	original := dialTCP
	dialTCP = impl
	t.Cleanup(func() { dialTCP = original })
}

func replaceLookupIP(t *testing.T, impl func(context.Context, string) ([]netip.Addr, error)) {
	t.Helper()
	original := lookupIP
	lookupIP = impl
	t.Cleanup(func() { lookupIP = original })
}

func servePlainRedisStub(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go func(conn net.Conn) {
			defer conn.Close()
			reader := bufio.NewReader(conn)
			for {
				args, err := readRESPCommand(reader)
				if err != nil {
					return
				}
				reply := "-ERR unsupported command\r\n"
				if len(args) > 0 && strings.EqualFold(args[0], "PING") {
					reply = "+PONG\r\n"
				}
				if _, err := conn.Write([]byte(reply)); err != nil {
					return
				}
			}
		}(conn)
	}
}

func readRESPCommand(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSuffix(line, "\r\n")
	if !strings.HasPrefix(line, "*") {
		return strings.Fields(line), nil
	}
	var count int
	if _, err := fmt.Sscanf(line, "*%d", &count); err != nil {
		return nil, err
	}
	args := make([]string, 0, count)
	for range count {
		header, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		header = strings.TrimSuffix(header, "\r\n")
		var size int
		if _, err := fmt.Sscanf(header, "$%d", &size); err != nil {
			return nil, err
		}
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:size]))
	}
	return args, nil
}
