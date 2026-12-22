package collector

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/aahl/openwrt/esphomed/internal/esphome"
)

var (
	mmcliLineRe     = regexp.MustCompile(`^\s*([^:]+?)\s*:\s*(.*)$`)
	qmiSignalLineRe = regexp.MustCompile(`^\s*(RSSI|RSRP|RSRQ|SNR):\s*'?(-?[0-9]+(?:\.[0-9]+)?)`)
)

func (c *Collector) collectModem(ctx context.Context, reg *esphome.Registry) {
	mmCtx, cancelMM := context.WithTimeout(ctx, 4*time.Second)
	c.collectModemManager(mmCtx, reg)
	cancelMM()
	qmiCtx, cancelQMI := context.WithTimeout(ctx, 4*time.Second)
	c.collectQMISignal(qmiCtx, reg)
	cancelQMI()
	c.collectWWANNet(reg)
}

func (c *Collector) collectModemManager(ctx context.Context, reg *esphome.Registry) {
	cmd := exec.CommandContext(ctx, "mmcli", "-m", "any", "--output-keyvalue")
	out, err := cmd.Output()
	if err != nil {
		if c.log != nil {
			c.log.Debug("mmcli failed", "error", err)
		}
		reg.SetMissing(IDOperator)
		reg.SetMissing(IDNetworkType)
		reg.SetMissing(IDSignalQuality)
		return
	}
	values, err := parseMMCLIOutput(string(out))
	if err != nil {
		if c.log != nil {
			c.log.Debug("parse mmcli output failed", "error", err)
		}
		reg.SetMissing(IDOperator)
		reg.SetMissing(IDNetworkType)
		reg.SetMissing(IDSignalQuality)
		return
	}
	// Prefer value[1] as reported by ModemManager; only fall back to the
	// lowest numbered entry when the first one is absent.
	accessTech := strings.TrimSpace(values["modem.generic.access-technologies.value[1]"])
	if accessTech == "" || accessTech == "--" {
		accessTech = ""
		bestIndex := -1
		for key, value := range values {
			const prefix = "modem.generic.access-technologies.value["
			if !strings.HasPrefix(key, prefix) || !strings.HasSuffix(key, "]") || value == "" || value == "--" {
				continue
			}
			index, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(key, prefix), "]"))
			if err != nil {
				continue
			}
			if bestIndex == -1 || index < bestIndex {
				bestIndex = index
				accessTech = value
			}
		}
	}
	if v := strings.TrimSpace(values["modem.3gpp.operator-name"]); v != "" && v != "--" {
		reg.SetText(IDOperator, v)
	} else {
		reg.SetMissing(IDOperator)
	}
	if accessTech != "" && accessTech != "--" {
		reg.SetText(IDNetworkType, strings.ToUpper(accessTech))
	} else {
		reg.SetMissing(IDNetworkType)
	}
	if v := strings.TrimSpace(values["modem.generic.signal-quality.value"]); v != "" && v != "--" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			reg.SetNumber(IDSignalQuality, f)
		} else {
			reg.SetMissing(IDSignalQuality)
		}
	} else {
		reg.SetMissing(IDSignalQuality)
	}
}

func parseMMCLIOutput(output string) (map[string]string, error) {
	values := make(map[string]string)
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		match := mmcliLineRe.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		key := strings.TrimSpace(match[1])
		value := strings.TrimSpace(match[2])
		if value == "--" {
			value = ""
		}
		values[key] = value
	}
	if len(values) == 0 {
		return nil, os.ErrNotExist
	}
	return values, nil
}

func (c *Collector) collectQMISignal(ctx context.Context, reg *esphome.Registry) {
	qmiDevice := c.cfg.ModemQMI
	if qmiDevice == "" {
		qmiDevice = "/dev/wwan0qmi0"
	}
	cmd := exec.CommandContext(ctx, "qmicli", "-p", "-d", qmiDevice, "--nas-get-signal-info")
	out, err := cmd.Output()
	if err != nil {
		if c.log != nil {
			c.log.Debug("qmicli signal query failed", "error", err)
		}
		reg.SetMissing(IDLTERSSI)
		reg.SetMissing(IDLTERSRP)
		reg.SetMissing(IDLTERSRQ)
		reg.SetMissing(IDLTESINR)
		return
	}
	values := parseQMISignalInfo(string(out))
	apply := func(id, key string) {
		if v, ok := values[key]; ok {
			reg.SetNumber(id, v)
		} else {
			reg.SetMissing(id)
		}
	}
	apply(IDLTERSSI, "RSSI")
	apply(IDLTERSRP, "RSRP")
	apply(IDLTERSRQ, "RSRQ")
	apply(IDLTESINR, "SNR")
}

func parseQMISignalInfo(output string) map[string]float64 {
	values := make(map[string]float64)
	for _, line := range strings.Split(output, "\n") {
		match := qmiSignalLineRe.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		// Keep the first value so an LTE block wins over later RAT blocks.
		if _, exists := values[match[1]]; exists {
			continue
		}
		if f, err := strconv.ParseFloat(match[2], 64); err == nil {
			values[match[1]] = f
		}
	}
	return values
}

func (c *Collector) collectWWANNet(reg *esphome.Registry) {
	iface := c.cfg.WWANInterface
	if iface == "" {
		iface = "wwan0"
	}

	// IPv4 address.
	if ni, err := net.InterfaceByName(iface); err == nil {
		ip := ""
		if addrs, err := ni.Addrs(); err == nil {
			for _, addr := range addrs {
				if ipnet, ok := addr.(*net.IPNet); ok {
					if v4 := ipnet.IP.To4(); v4 != nil && !v4.IsLoopback() {
						ip = v4.String()
						break
					}
				}
			}
		}
		if ip != "" {
			reg.SetText(IDWwanIP, ip)
		} else {
			reg.SetMissing(IDWwanIP)
		}
	} else {
		reg.SetMissing(IDWwanIP)
	}

	// Default route presence.
	connected := false
	if data, err := os.ReadFile(filepath.Join(c.cfg.SysRoot, "proc/net/route")); err == nil {
		for _, line := range strings.Split(string(data), "\n")[1:] {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[0] == iface && fields[1] == "00000000" {
				connected = true
				break
			}
		}
	}
	reg.SetBool(IDWwanConnected, connected)

	// Interface byte counters.
	if data, err := os.ReadFile(filepath.Join(c.cfg.SysRoot, "proc/net/dev")); err == nil {
		found := false
		for _, line := range strings.Split(string(data), "\n") {
			name, rest, ok := strings.Cut(line, ":")
			if !ok || strings.TrimSpace(name) != iface {
				continue
			}
			fields := strings.Fields(rest)
			if len(fields) >= 9 {
				if rx, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
					reg.SetNumber(IDWwanRXBytes, float64(rx))
				} else {
					reg.SetMissing(IDWwanRXBytes)
				}
				if tx, err := strconv.ParseUint(fields[8], 10, 64); err == nil {
					reg.SetNumber(IDWwanTXBytes, float64(tx))
				} else {
					reg.SetMissing(IDWwanTXBytes)
				}
				found = true
			}
			break
		}
		if !found {
			reg.SetMissing(IDWwanRXBytes)
			reg.SetMissing(IDWwanTXBytes)
		}
	} else {
		reg.SetMissing(IDWwanRXBytes)
		reg.SetMissing(IDWwanTXBytes)
	}
}
