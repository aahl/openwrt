package collector

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/aahl/openwrt/esphomed/internal/esphome"
)

func snapshotMap(t *testing.T, reg *esphome.Registry) map[string]esphome.Value {
	t.Helper()
	out := make(map[string]esphome.Value)
	for _, u := range reg.Snapshot() {
		out[u.Entity.ID] = u.Value
	}
	return out
}

func newTestRegistry(t *testing.T) *esphome.Registry {
	t.Helper()
	reg := esphome.NewRegistry()
	for _, e := range AllEntities() {
		if err := reg.Define(e); err != nil {
			t.Fatalf("define %s: %v", e.ID, err)
		}
	}
	return reg
}

func TestParseMMCLIOutput(t *testing.T) {
	sample := `
modem.generic.manufacturer                      : QUALCOMM INCORPORATED
modem.generic.state                             : connected
modem.generic.signal-quality.value              : 96
modem.generic.access-technologies.length        : 1
modem.generic.access-technologies.value[1]      : lte
modem.3gpp.operator-code                        : 46001
modem.3gpp.operator-name                        : CHN-UNICOM
modem.3gpp.registration-state                   : home
modem.generic.model                             : --
`
	values, err := parseMMCLIOutput(sample)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if values["modem.3gpp.operator-name"] != "CHN-UNICOM" {
		t.Fatalf("operator=%q", values["modem.3gpp.operator-name"])
	}
	if values["modem.generic.signal-quality.value"] != "96" {
		t.Fatalf("signal=%q", values["modem.generic.signal-quality.value"])
	}
	if values["modem.generic.access-technologies.value[1]"] != "lte" {
		t.Fatalf("access tech=%q", values["modem.generic.access-technologies.value[1]"])
	}
	if values["modem.generic.model"] != "" {
		t.Fatalf("-- should map to empty, got %q", values["modem.generic.model"])
	}
}

func TestParseQMISignalInfo(t *testing.T) {
	sample := `[/dev/wwan0qmi0] Successfully got signal info
LTE:
	RSSI: '-56 dBm'
	RSRQ: '-11 dB'
	RSRP: '-86 dBm'
	SNR: '4.4 dB'
`
	values := parseQMISignalInfo(sample)
	want := map[string]float64{"RSSI": -56, "RSRQ": -11, "RSRP": -86, "SNR": 4.4}
	for key, expected := range want {
		if got, ok := values[key]; !ok || got != expected {
			t.Fatalf("%s=%v ok=%v want %v", key, got, ok, expected)
		}
	}
}

func TestParseIWDev(t *testing.T) {
	sample := `phy#1
	Interface phy1-ap0
		ifindex 16
		wdev 0x100000001
		addr 02:00:a1:80:84:97
		ssid Alone-Mifi
		type AP
		channel 11 (2462 MHz), width: 20 MHz, center1: 2462 MHz
`
	ifaces := parseIWDev(sample)
	if len(ifaces) != 1 {
		t.Fatalf("ifaces=%+v", ifaces)
	}
	if ifaces[0].Name != "phy1-ap0" || ifaces[0].SSID != "Alone-Mifi" || !ifaces[0].IsAP {
		t.Fatalf("unexpected iface: %+v", ifaces[0])
	}
}

func TestCollectSystemAndBattery(t *testing.T) {
	root := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("proc/uptime", "3197.12 11823.28\n")
	mustWrite("proc/loadavg", "0.50 0.36 0.30 1/184 31309\n")
	mustWrite("proc/meminfo", "MemTotal:         389132 kB\nMemFree:         140068 kB\nMemAvailable:     240712 kB\n")
	mustWrite("proc/net/dev", "Inter-|   Receive |  Transmit\n face |bytes packets errs drop fifo frame compressed multicast|bytes packets errs drop fifo colls carrier compressed\n  wwan0: 15285281 38048 0 0 0 0 0 0 7540256 37375 0 0 0 0 0 0\n")
	mustWrite("proc/net/route", "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\nwwan0\t00000000\tB47A680A\t0003\t0\t0\t50\t00000000\t0\t0\t0\n")
	mustWrite("etc/openwrt_release", "DISTRIB_ID='msm8916-openwrt'\nDISTRIB_RELEASE='25.12.6-r10'\nDISTRIB_DESCRIPTION='msm8916-openwrt 25.12.6-r10 r33311'\n")
	mustWrite("sys/class/thermal/thermal_zone1/type", "modem-thermal\n")
	mustWrite("sys/class/thermal/thermal_zone1/temp", "66000\n")
	mustWrite("sys/class/thermal/thermal_zone4/type", "cpu2-3-thermal\n")
	mustWrite("sys/class/thermal/thermal_zone4/temp", "64000\n")
	mustWrite("sys/class/power_supply/pm8916-bms-vm/type", "Battery\n")
	mustWrite("sys/class/power_supply/pm8916-bms-vm/capacity", "25\n")
	mustWrite("sys/class/power_supply/pm8916-bms-vm/voltage_now", "3786732\n")
	mustWrite("sys/class/power_supply/pm8916-bms-vm/status", "Charging\n")
	mustWrite("sys/class/power_supply/pm8916-lbc-chgr/type", "USB\n")
	mustWrite("sys/class/power_supply/pm8916-lbc-chgr/online", "1\n")

	reg := newTestRegistry(t)
	c := New(Config{SysRoot: root}, nil)
	c.collectSystem(reg)
	c.collectBattery(reg)
	c.collectFirmware(reg)
	c.collectWWANNet(reg)

	values := snapshotMap(t, reg)
	checkNum := func(id string, want float32) {
		t.Helper()
		v := values[id]
		if !v.Valid || v.Number != want {
			t.Fatalf("%s=%+v want %v", id, v, want)
		}
	}
	checkNum(IDUptime, 3197.12)
	checkNum(IDLoad1m, 0.5)
	checkNum(IDBatteryLevel, 25)
	checkNum(IDBatteryVoltage, 3.786732)
	checkNum(IDCPUTemperature, 64)
	checkNum(IDModemTemperature, 66)
	checkNum(IDWwanRXBytes, 15285281)
	checkNum(IDWwanTXBytes, 7540256)
	if !values[IDCharging].Valid || !values[IDCharging].Bool {
		t.Fatalf("charging=%+v", values[IDCharging])
	}
	if !values[IDWwanConnected].Valid || !values[IDWwanConnected].Bool {
		t.Fatalf("wwan_connected=%+v", values[IDWwanConnected])
	}
	if values[IDFirmwareVersion].Text != "msm8916-openwrt 25.12.6-r10 r33311" {
		t.Fatalf("firmware=%q", values[IDFirmwareVersion].Text)
	}
	// No thermal / battery temp data in fixture.
	if values[IDBatteryTemp].Valid {
		t.Fatalf("battery temp should be invalid")
	}
	if v := values[IDMemoryUsed]; !v.Valid || v.Number < 38 || v.Number > 39 {
		t.Fatalf("memory_used=%+v", v)
	}
}

func TestCollectMalformedValuesClearState(t *testing.T) {
	root := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("proc/uptime", "100.0 200.0\n")
	mustWrite("proc/loadavg", "0.10 0.20 0.30 1/100 123\n")
	mustWrite("proc/meminfo", "MemTotal: 1000 kB\nMemFree: 200 kB\nBuffers: 100 kB\nCached: 300 kB\n")
	mustWrite("sys/class/power_supply/bat/type", "Battery\n")
	mustWrite("sys/class/power_supply/bat/capacity", "50\n")
	mustWrite("sys/class/power_supply/bat/voltage_now", "4000000\n")

	reg := newTestRegistry(t)
	c := New(Config{SysRoot: root}, nil)
	c.collectSystem(reg)
	c.collectBattery(reg)
	values := snapshotMap(t, reg)
	if !values[IDUptime].Valid || values[IDUptime].Number != 100 {
		t.Fatalf("initial uptime=%+v", values[IDUptime])
	}
	if !values[IDMemoryUsed].Valid || values[IDMemoryUsed].Number != 40 {
		// fallback: (1000 - (200+100+300)) / 1000 * 100 = 40
		t.Fatalf("memory_used fallback=%+v", values[IDMemoryUsed])
	}
	if !values[IDBatteryLevel].Valid || values[IDBatteryLevel].Number != 50 {
		t.Fatalf("initial battery=%+v", values[IDBatteryLevel])
	}

	// Corrupt and delete content: previous values must become missing instead of stale.
	mustWrite("proc/uptime", "not-a-number\n")
	mustWrite("proc/loadavg", "bad\n")
	mustWrite("proc/meminfo", "MemTotal: 1000 kB\n")
	mustWrite("sys/class/power_supply/bat/capacity", "bad\n")
	mustWrite("sys/class/power_supply/bat/voltage_now", "bad\n")
	c.collectSystem(reg)
	c.collectBattery(reg)
	values = snapshotMap(t, reg)
	for _, id := range []string{IDUptime, IDLoad1m, IDMemoryUsed, IDBatteryLevel, IDBatteryVoltage} {
		if values[id].Valid {
			t.Fatalf("%s stayed valid with malformed input: %+v", id, values[id])
		}
	}
}

func TestParseMMCLIOutputEmpty(t *testing.T) {
	if _, err := parseMMCLIOutput(""); err == nil {
		t.Fatal("expected error for empty mmcli output")
	}
}

func TestRegisterButtonsRunConfiguredCommands(t *testing.T) {
	reg := newTestRegistry(t)
	ran := map[string]bool{}
	c := New(Config{
		SysRoot:              t.TempDir(),
		RestartSystemCommand: "echo reboot",
		RestartWifiCommand:   "echo wifi",
		RunCommand: func(_ context.Context, command string) error {
			ran[command] = true
			return nil
		},
	}, nil)
	if err := c.RegisterButtons(reg); err != nil {
		t.Fatalf("register buttons: %v", err)
	}
	keys := map[string]uint32{}
	for _, e := range reg.Entities() {
		keys[e.ID] = e.Key
	}
	for _, id := range []string{IDRestartSystem, IDRestartWiFi} {
		handler, ok := reg.ButtonHandler(keys[id])
		if !ok {
			t.Fatalf("no handler for %s", id)
		}
		if err := handler(context.Background()); err != nil {
			t.Fatalf("handler %s: %v", id, err)
		}
	}
	if !ran["echo reboot"] || !ran["echo wifi"] {
		t.Fatalf("commands run: %v", ran)
	}
}
