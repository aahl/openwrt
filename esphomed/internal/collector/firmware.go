package collector

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"github.com/aahl/openwrt/esphomed/internal/esphome"
)

func (c *Collector) collectFirmware(reg *esphome.Registry) {
	path := filepath.Join(c.cfg.SysRoot, "etc/openwrt_release")
	data, err := os.ReadFile(path)
	if err != nil {
		reg.SetMissing(IDFirmwareVersion)
		return
	}
	values := make(map[string]string)
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		values[strings.TrimSpace(key)] = strings.Trim(strings.TrimSpace(value), `"'`)
	}
	version := values["DISTRIB_DESCRIPTION"]
	if version == "" {
		id := values["DISTRIB_ID"]
		release := values["DISTRIB_RELEASE"]
		version = strings.TrimSpace(id + " " + release)
	}
	if version == "" {
		reg.SetMissing(IDFirmwareVersion)
		return
	}
	reg.SetText(IDFirmwareVersion, version)
}
