package collector

import (
	"context"
	"log/slog"
	"time"

	"github.com/aahl/openwrt/esphomed/internal/esphome"
)

// Config controls data collection paths and interval.
type Config struct {
	Interval             time.Duration
	SysRoot              string
	WifiInterface        string
	WWANInterface        string
	ModemQMI             string
	RestartSystemCommand string
	RestartWifiCommand   string
	RunCommand           func(ctx context.Context, command string) error `yaml:"-"`
}

// Collector polls host state and pushes it into the entity registry.
type Collector struct {
	cfg Config
	log *slog.Logger
}

func New(cfg Config, logger *slog.Logger) *Collector {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.Interval <= 0 {
		cfg.Interval = 15 * time.Second
	}
	if cfg.SysRoot == "" {
		cfg.SysRoot = "/"
	}
	if cfg.WWANInterface == "" {
		cfg.WWANInterface = "wwan0"
	}
	if cfg.ModemQMI == "" {
		cfg.ModemQMI = "/dev/wwan0qmi0"
	}
	if cfg.RestartSystemCommand == "" {
		cfg.RestartSystemCommand = "sync && reboot"
	}
	if cfg.RestartWifiCommand == "" {
		cfg.RestartWifiCommand = "wifi down; sleep 2; rmmod wcn36xx 2>/dev/null || true; sleep 1; modprobe wcn36xx 2>/dev/null || true; sleep 2; wifi up"
	}
	if cfg.RunCommand == nil {
		cfg.RunCommand = runShellCommand
	}
	return &Collector{cfg: cfg, log: logger}
}

// Run collects immediately and then on every interval until ctx is done.
func (c *Collector) Run(ctx context.Context, reg *esphome.Registry) {
	c.Collect(ctx, reg)
	ticker := time.NewTicker(c.cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.Collect(ctx, reg)
		}
	}
}

// Collect performs one collection pass.
func (c *Collector) Collect(ctx context.Context, reg *esphome.Registry) {
	c.collectSystem(reg)
	c.collectBattery(reg)
	c.collectFirmware(reg)
	c.collectModem(ctx, reg)
	wifiCtx, cancelWifi := context.WithTimeout(ctx, 5*time.Second)
	c.collectWiFi(wifiCtx, reg)
	cancelWifi()
}
