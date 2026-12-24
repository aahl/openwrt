package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `listen: 127.0.0.1:16053
name: mf601sl
friendly_name: MF601SL MiFi
encryption_key: "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
mac: 02:00:A1:80:84:97
interval: 5s
wwan_interface: wwan0
modem_qmi: /dev/wwan0qmi0
sys_root: /
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Name != "mf601sl" || cfg.Listen != "127.0.0.1:16053" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if cfg.CollectInterval().String() != "5s" {
		t.Fatalf("interval=%v", cfg.CollectInterval())
	}
	if len(cfg.PSK()) != 32 {
		t.Fatalf("psk len=%d", len(cfg.PSK()))
	}
	if cfg.RestartSystemCommand != "sync && reboot" || cfg.RestartWifiCommand != "wifi down; sleep 2; rmmod wcn36xx 2>/dev/null || true; sleep 1; modprobe wcn36xx 2>/dev/null || true; sleep 2; wifi up" {
		t.Fatalf("unexpected default restart commands: %+v", cfg)
	}
}

func TestLoadYAMLUnknownField(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `encryption_key: "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
does_not_exist: 1
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected unknown field error")
	}
}

func TestLoadMissingKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("name: mf601sl\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected missing encryption_key error")
	}
}

func TestLoadInvalidValues(t *testing.T) {
	dir := t.TempDir()
	base := "encryption_key: \"MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=\"\n"
	cases := map[string]string{
		"bad_mac":           base + "mac: not-a-mac\n",
		"short_mac":         base + "mac: 02:00:A1:80:84\n",
		"bad_interval":      base + "interval: nope\n",
		"long_manufacturer": base + "manufacturer: \"123456789012345678901\"\n",
		"short_key":         "encryption_key: c2hvcnQ=\n",
		"zero_key":          "encryption_key: AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n",
		"multi_document":    base + "---\nname: other\n",
	}
	for name, content := range cases {
		path := filepath.Join(dir, name+".yaml")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatalf("%s: expected validation error", name)
		}
	}
	// Valid MAC is normalized to uppercase colon notation.
	validPath := filepath.Join(dir, "valid.yaml")
	if err := os.WriteFile(validPath, []byte(base+"mac: 02:00:a1:80:84:97\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(validPath)
	if err != nil {
		t.Fatalf("valid config: %v", err)
	}
	if cfg.MAC != "02:00:A1:80:84:97" {
		t.Fatalf("mac=%q", cfg.MAC)
	}
}
