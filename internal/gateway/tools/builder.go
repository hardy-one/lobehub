package tools

import (
	"fmt"
	"net/http"
	"time"

	itools "github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/gateway/device"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

// BundleConfig configures the gateway Tier 2/3 tool composition root.
type BundleConfig struct {
	DeviceRegistry *device.Registry
	DeviceCaller   DeviceCaller
	Runner         HTTPRunnerConfig
	HTTP           ssrf.Config
	HTTPMaxBody    int64
	Tickets        TicketStore
	Approvals      ApprovalResolver
	Now            func() time.Time
}

// Bundle owns the assembled Tier 2/3 registry and real gateway ports.
type Bundle struct {
	Registry  *itools.Registry
	Service   *Service
	Tickets   TicketStore
	Runner    *HTTPRunner
	Relay     *DeviceRelay
	HTTP      itools.HTTPPort
	SSRFGuard itools.SSRFGuard
}

// NewBundle assembles the eleven Tier 2/3 tools over the gateway ports.
func NewBundle(cfg BundleConfig) (*Bundle, error) {
	if cfg.DeviceRegistry == nil {
		return nil, fmt.Errorf("gateway/tools: device registry is required")
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	tickets := cfg.Tickets
	if tickets == nil {
		tickets = NewMemoryTicketStore(now, 15*time.Minute)
	}
	runnerCfg := cfg.Runner
	if runnerCfg.Tickets == nil {
		runnerCfg.Tickets = tickets
	}
	if runnerCfg.Now == nil {
		runnerCfg.Now = now
	}
	runner, err := NewHTTPRunner(runnerCfg)
	if err != nil {
		return nil, err
	}
	caller := cfg.DeviceCaller
	if caller == nil {
		caller = &RegistryDeviceCaller{Registry: cfg.DeviceRegistry}
	}
	relay, err := NewDeviceRelay(DeviceRelayConfig{
		Registry: cfg.DeviceRegistry,
		Caller:   caller,
		Tickets:  tickets,
		Now:      now,
	})
	if err != nil {
		return nil, err
	}
	httpPort, guard, err := NewHTTPDeps(cfg.HTTP, cfg.HTTPMaxBody)
	if err != nil {
		return nil, err
	}
	registry, err := itools.NewTier2BuiltinRegistry(itools.Tier2Dependencies{
		Runner:      runner,
		DeviceRelay: relay,
		HTTP:        httpPort,
		SSRF:        guard,
	})
	if err != nil {
		return nil, err
	}
	service, err := NewService(ServiceConfig{
		Registry:  registry,
		Tickets:   tickets,
		Approvals: cfg.Approvals,
		Now:       now,
	})
	if err != nil {
		return nil, err
	}
	return &Bundle{
		Registry:  registry,
		Service:   service,
		Tickets:   tickets,
		Runner:    runner,
		Relay:     relay,
		HTTP:      httpPort,
		SSRFGuard: guard,
	}, nil
}

var _ = http.DefaultClient
