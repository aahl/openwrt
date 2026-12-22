package collector

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/aahl/openwrt/esphomed/internal/esphome"
)

type apInterface struct {
	Name string
	SSID string
	IsAP bool
}

func parseIWDev(output string) []apInterface {
	var result []apInterface
	var cur *apInterface
	flush := func() {
		if cur != nil && cur.Name != "" {
			result = append(result, *cur)
		}
		cur = nil
	}
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(line, "Interface "):
			flush()
			cur = &apInterface{Name: strings.TrimSpace(strings.TrimPrefix(line, "Interface "))}
		case cur == nil:
			continue
		case strings.HasPrefix(line, "ssid "):
			cur.SSID = strings.TrimSpace(strings.TrimPrefix(line, "ssid "))
		case line == "type AP":
			cur.IsAP = true
		}
	}
	flush()
	return result
}

func (c *Collector) collectWiFi(ctx context.Context, reg *esphome.Registry) {
	cmd := exec.CommandContext(ctx, "iw", "dev")
	out, err := cmd.Output()
	if err != nil {
		if c.log != nil {
			c.log.Debug("iw dev failed", "error", err)
		}
		reg.SetBool(IDWiFiAPUp, false)
		reg.SetMissing(IDWiFiClients)
		reg.SetMissing(IDAPSSID)
		return
	}
	ifaces := parseIWDev(string(out))
	var ap *apInterface
	// If wifi_interface is configured, prefer that interface; otherwise use
	// the first AP interface reported.
	if wanted := strings.TrimSpace(c.cfg.WifiInterface); wanted != "" {
		for i := range ifaces {
			if ifaces[i].IsAP && ifaces[i].Name == wanted {
				ap = &ifaces[i]
				break
			}
		}
	}
	if ap == nil {
		for i := range ifaces {
			if ifaces[i].IsAP {
				ap = &ifaces[i]
				break
			}
		}
	}
	if ap == nil {
		reg.SetBool(IDWiFiAPUp, false)
		reg.SetMissing(IDWiFiClients)
		reg.SetMissing(IDAPSSID)
	} else {
		operstatePath := filepath.Join(c.cfg.SysRoot, "sys/class/net", ap.Name, "operstate")
		if state, err := readTrimmedFile(operstatePath); err == nil {
			reg.SetBool(IDWiFiAPUp, state == "up")
		} else {
			reg.SetMissing(IDWiFiAPUp)
		}
		if ap.SSID != "" {
			reg.SetText(IDAPSSID, ap.SSID)
		} else {
			reg.SetMissing(IDAPSSID)
		}
		stationCmd := exec.CommandContext(ctx, "iw", "dev", ap.Name, "station", "dump")
		if stationOut, err := stationCmd.Output(); err == nil {
			count := 0
			for _, line := range strings.Split(string(stationOut), "\n") {
				if strings.HasPrefix(line, "Station ") {
					count++
				}
			}
			reg.SetNumber(IDWiFiClients, float64(count))
		} else {
			reg.SetMissing(IDWiFiClients)
		}
	}
}
