package collector

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/aahl/openwrt/esphomed/internal/esphome"
)

func (c *Collector) collectBattery(reg *esphome.Registry) {
	base := filepath.Join(c.cfg.SysRoot, "sys/class/power_supply")
	entries, err := os.ReadDir(base)
	if err != nil {
		reg.SetMissing(IDBatteryLevel)
		reg.SetMissing(IDBatteryVoltage)
		reg.SetMissing(IDBatteryTemp)
		reg.SetMissing(IDCharging)
		return
	}

	var batteryDir string
	usbOnline := false
	for _, entry := range entries {
		dir := filepath.Join(base, entry.Name())
		typeBytes, err := os.ReadFile(filepath.Join(dir, "type"))
		if err != nil {
			continue
		}
		typeName := strings.TrimSpace(string(typeBytes))
		if typeName == "USB" || typeName == "Mains" {
			if online, err := readTrimmedFile(filepath.Join(dir, "online")); err == nil && online == "1" {
				usbOnline = true
			}
		}
		if typeName == "Battery" && batteryDir == "" {
			batteryDir = dir
		}
	}
	if batteryDir == "" {
		reg.SetMissing(IDBatteryLevel)
		reg.SetMissing(IDBatteryVoltage)
		reg.SetMissing(IDBatteryTemp)
		reg.SetMissing(IDCharging)
		return
	}

	if v, err := readTrimmedFile(filepath.Join(batteryDir, "capacity")); err == nil {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			reg.SetNumber(IDBatteryLevel, f)
		} else {
			reg.SetMissing(IDBatteryLevel)
		}
	} else {
		reg.SetMissing(IDBatteryLevel)
	}

	if v, err := readTrimmedFile(filepath.Join(batteryDir, "voltage_now")); err == nil {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			reg.SetNumber(IDBatteryVoltage, f/1e6)
		} else {
			reg.SetMissing(IDBatteryVoltage)
		}
	} else {
		reg.SetMissing(IDBatteryVoltage)
	}

	var tempFile string
	if v, err := readTrimmedFile(filepath.Join(batteryDir, "temp")); err == nil {
		tempFile = v
	}
	if tempFile != "" {
		if f, err := strconv.ParseFloat(tempFile, 64); err == nil {
			// power_supply temp is in tenths of a degree Celsius.
			reg.SetNumber(IDBatteryTemp, f/10.0)
		} else {
			reg.SetMissing(IDBatteryTemp)
		}
	} else {
		reg.SetMissing(IDBatteryTemp)
	}

	charging := false
	if status, err := readTrimmedFile(filepath.Join(batteryDir, "status")); err == nil {
		charging = strings.EqualFold(status, "charging")
	} else {
		charging = usbOnline
	}
	reg.SetBool(IDCharging, charging)
}

func readTrimmedFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}
