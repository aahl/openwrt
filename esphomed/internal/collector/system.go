package collector

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/aahl/openwrt/esphomed/internal/esphome"
)

func (c *Collector) collectSystem(reg *esphome.Registry) {
	root := c.cfg.SysRoot

	if data, err := os.ReadFile(filepath.Join(root, "proc/uptime")); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) > 0 {
			if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
				reg.SetNumber(IDUptime, v)
			} else {
				reg.SetMissing(IDUptime)
			}
		} else {
			reg.SetMissing(IDUptime)
		}
	} else {
		reg.SetMissing(IDUptime)
	}

	if data, err := os.ReadFile(filepath.Join(root, "proc/loadavg")); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) > 0 {
			if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
				reg.SetNumber(IDLoad1m, v)
			} else {
				reg.SetMissing(IDLoad1m)
			}
		} else {
			reg.SetMissing(IDLoad1m)
		}
	} else {
		reg.SetMissing(IDLoad1m)
	}

	if data, err := os.ReadFile(filepath.Join(root, "proc/meminfo")); err == nil {
		var total, free, buffers, cached, avail uint64
		haveAvail := false
		scanner := bufio.NewScanner(strings.NewReader(string(data)))
		for scanner.Scan() {
			fields := strings.Fields(scanner.Text())
			if len(fields) < 2 {
				continue
			}
			v, err := strconv.ParseUint(fields[1], 10, 64)
			if err != nil {
				continue
			}
			switch fields[0] {
			case "MemTotal:":
				total = v
			case "MemFree:":
				free = v
			case "Buffers:":
				buffers = v
			case "Cached:":
				cached = v
			case "MemAvailable:":
				avail = v
				haveAvail = true
			}
		}
		if !haveAvail && free > 0 {
			avail = free + buffers + cached
			haveAvail = true
		}
		if total > 0 && haveAvail && avail <= total {
			reg.SetNumber(IDMemoryUsed, float64(total-avail)/float64(total)*100)
		} else {
			reg.SetMissing(IDMemoryUsed)
		}
	} else {
		reg.SetMissing(IDMemoryUsed)
	}

	overlayPath := filepath.Join(root, "overlay")
	var st syscall.Statfs_t
	if err := syscall.Statfs(overlayPath, &st); err == nil && st.Blocks > 0 {
		used := float64(st.Blocks-st.Bfree) / float64(st.Blocks) * 100
		reg.SetNumber(IDOverlayUsed, used)
	} else {
		reg.SetMissing(IDOverlayUsed)
	}

	c.collectThermals(reg)
}

func (c *Collector) collectThermals(reg *esphome.Registry) {
	root := c.cfg.SysRoot
	zones, _ := filepath.Glob(filepath.Join(root, "sys/class/thermal/thermal_zone*"))
	cpuFound, modemFound := false, false
	for _, zone := range zones {
		typeBytes, err := os.ReadFile(filepath.Join(zone, "type"))
		if err != nil {
			continue
		}
		zoneType := strings.ToLower(strings.TrimSpace(string(typeBytes)))
		tempBytes, err := os.ReadFile(filepath.Join(zone, "temp"))
		if err != nil {
			continue
		}
		milli, err := strconv.ParseFloat(strings.TrimSpace(string(tempBytes)), 64)
		if err != nil {
			continue
		}
		temp := milli / 1000.0
		if strings.Contains(zoneType, "cpu") && !cpuFound {
			reg.SetNumber(IDCPUTemperature, temp)
			cpuFound = true
		}
		if strings.Contains(zoneType, "modem") && !modemFound {
			reg.SetNumber(IDModemTemperature, temp)
			modemFound = true
		}
	}
	if !cpuFound {
		reg.SetMissing(IDCPUTemperature)
	}
	if !modemFound {
		reg.SetMissing(IDModemTemperature)
	}
}
