package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/aahl/openwrt/esphomed/internal/buildinfo"
	"github.com/aahl/openwrt/esphomed/internal/collector"
	"github.com/aahl/openwrt/esphomed/internal/config"
	"github.com/aahl/openwrt/esphomed/internal/esphome"
)

func main() {
	configPath := flag.String("config", "/etc/esphomed/config.yaml", "path to YAML configuration")
	versionFlag := flag.Bool("version", false, "print version and exit")
	logLevel := flag.String("log-level", "info", "log level: debug, info, warn, error")
	flag.Parse()

	if *versionFlag {
		fmt.Printf("esphomed %s (commit %s, built %s)\n", buildinfo.Version, buildinfo.Commit, buildinfo.Date)
		return
	}

	level := slog.LevelInfo
	switch strings.ToLower(*logLevel) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)

	debug.SetMemoryLimit(64 << 20)
	debug.SetGCPercent(50)

	cfg, err := config.Load(*configPath)
	if err != nil {
		logger.Error("load config failed", "error", err)
		os.Exit(1)
	}

	mac := strings.ToUpper(strings.TrimSpace(cfg.MAC))
	if mac == "" {
		mac = detectMAC()
	}
	if strings.TrimSpace(cfg.FriendlyName) == "" {
		cfg.FriendlyName = cfg.Name
	}
	if strings.TrimSpace(cfg.Manufacturer) == "" {
		cfg.Manufacturer = "ESPhomED"
	}

	registry := esphome.NewRegistry()
	for _, entity := range collector.AllEntities() {
		if err := registry.Define(entity); err != nil {
			logger.Error("define entity failed", "id", entity.ID, "error", err)
			os.Exit(1)
		}
	}

	server := esphome.NewServer(esphome.ServerConfig{
		Listen:          cfg.Listen,
		Name:            cfg.Name,
		FriendlyName:    cfg.FriendlyName,
		MAC:             mac,
		Model:           cfg.Model,
		Manufacturer:    cfg.Manufacturer,
		EsphomeVersion:  cfg.EsphomeVersion,
		ProjectName:     cfg.ProjectName,
		ProjectVersion:  cfg.ProjectVersion,
		CompilationTime: buildinfo.Date,
		PSK:             cfg.PSK(),
	}, registry, logger.With("component", "api"))
	registry.SetUpdateHook(server.NotifyStates)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	col := collector.New(collector.Config{
		Interval:             cfg.CollectInterval(),
		SysRoot:              cfg.SysRoot,
		WifiInterface:        cfg.WifiInterface,
		WWANInterface:        cfg.WWANInterface,
		ModemQMI:             cfg.ModemQMI,
		RestartSystemCommand: cfg.RestartSystemCommand,
		RestartWifiCommand:   cfg.RestartWifiCommand,
	}, logger.With("component", "collector"))
	if err := col.RegisterButtons(registry); err != nil {
		logger.Error("register buttons failed", "error", err)
		os.Exit(1)
	}
	go col.Run(ctx, registry)

	logger.Info("starting esphomed", "version", buildinfo.Version, "name", cfg.Name,
		"listen", cfg.Listen, "interval", cfg.CollectInterval().String())

	errCh := make(chan error, 1)
	go func() {
		errCh <- server.Serve(ctx)
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutting down")
		select {
		case <-errCh:
		case <-time.After(3 * time.Second):
		}
	case err := <-errCh:
		if err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("server stopped", "error", err)
			os.Exit(1)
		}
	}
}

func detectMAC() string {
	interfaces, err := net.Interfaces()
	if err != nil {
		return "02:00:00:00:00:00"
	}
	for _, iface := range interfaces {
		if len(iface.HardwareAddr) == 6 && iface.Name != "lo" && !strings.HasPrefix(iface.Name, "tailscale") {
			return strings.ToUpper(iface.HardwareAddr.String())
		}
	}
	return "02:00:00:00:00:00"
}
