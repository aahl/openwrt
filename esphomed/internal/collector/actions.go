package collector

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/aahl/openwrt/esphomed/internal/esphome"
)

// RegisterButtons wires the system and Wi-Fi restart buttons to host
// commands.
func (c *Collector) RegisterButtons(reg *esphome.Registry) error {
	handlers := map[string]func(context.Context) error{
		IDRestartSystem: c.restartSystem,
		IDRestartWiFi:   c.restartWiFi,
	}
	for id, fn := range handlers {
		if err := reg.SetButtonHandler(id, fn); err != nil {
			return err
		}
	}
	return nil
}

func (c *Collector) restartSystem(ctx context.Context) error {
	c.log.Info("restarting system", "command", c.cfg.RestartSystemCommand)
	return c.cfg.RunCommand(ctx, c.cfg.RestartSystemCommand)
}

func (c *Collector) restartWiFi(ctx context.Context) error {
	c.log.Info("restarting WiFi", "command", c.cfg.RestartWifiCommand)
	return c.cfg.RunCommand(ctx, c.cfg.RestartWifiCommand)
}

func runShellCommand(ctx context.Context, command string) error {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("%s: %w: %s", command, err, msg)
		}
		return fmt.Errorf("%s: %w", command, err)
	}
	return nil
}
