package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config is the runtime configuration loaded from the YAML config file.
type Config struct {
	Listen               string `yaml:"listen"`
	Name                 string `yaml:"name"`
	FriendlyName         string `yaml:"friendly_name"`
	EncryptionKey        string `yaml:"encryption_key"`
	MAC                  string `yaml:"mac"`
	Model                string `yaml:"model"`
	Manufacturer         string `yaml:"manufacturer"`
	EsphomeVersion       string `yaml:"esphome_version"`
	ProjectName          string `yaml:"project_name"`
	ProjectVersion       string `yaml:"project_version"`
	Interval             string `yaml:"interval"`
	WifiInterface        string `yaml:"wifi_interface"`
	WWANInterface        string `yaml:"wwan_interface"`
	ModemQMI             string `yaml:"modem_qmi"`
	RestartSystemCommand string `yaml:"restart_system_command"`
	RestartWifiCommand   string `yaml:"restart_wifi_command"`
	SysRoot              string `yaml:"sys_root"`
	intervalParsed       time.Duration
	encryptionBytes      []byte
}

// Default returns sensible defaults for the MF601SL deployment.
func Default() Config {
	return Config{
		Listen:               "0.0.0.0:6053",
		Name:                 "mf601sl",
		FriendlyName:         "MF601SL MiFi",
		Model:                "MF601SL CT V06",
		Manufacturer:         "ESPhomED",
		EsphomeVersion:       "2026.12.2",
		ProjectName:          "aahl.esphomed",
		Interval:             "15s",
		WWANInterface:        "wwan0",
		ModemQMI:             "/dev/wwan0qmi0",
		RestartSystemCommand: "sync && reboot",
		RestartWifiCommand:   "wifi down; sleep 2; rmmod wcn36xx 2>/dev/null || true; sleep 1; modprobe wcn36xx 2>/dev/null || true; sleep 2; wifi up",
		SysRoot:              "/",
	}
}

// Load reads and validates a YAML config file. Environment variables
// ESPHOMED_ENCRYPTION_KEY and ESPHOMED_LISTEN override the file.
func Load(path string) (Config, error) {
	cfg := Default()
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return Config{}, fmt.Errorf("read config %q: %w", path, err)
		}
		dec := yaml.NewDecoder(strings.NewReader(string(data)))
		dec.KnownFields(true)
		if err := dec.Decode(&cfg); err != nil {
			return Config{}, fmt.Errorf("parse config %q: %w", path, err)
		}
		var extra any
		if err := dec.Decode(&extra); err != io.EOF {
			if err == nil {
				return Config{}, fmt.Errorf("parse config %q: multiple YAML documents are not supported", path)
			}
			return Config{}, fmt.Errorf("parse config %q: %w", path, err)
		}
	}
	if v := os.Getenv("ESPHOMED_ENCRYPTION_KEY"); v != "" {
		cfg.EncryptionKey = v
	}
	if v := os.Getenv("ESPHOMED_LISTEN"); v != "" {
		cfg.Listen = v
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks required fields and decodes the Noise PSK.
func (c *Config) Validate() error {
	if strings.TrimSpace(c.Listen) == "" {
		return errors.New("listen must not be empty")
	}
	if strings.TrimSpace(c.Name) == "" {
		return errors.New("name must not be empty")
	}
	if len(c.Name) > 31 {
		return errors.New("name must be at most 31 bytes")
	}
	if len(c.Manufacturer) > 20 {
		return errors.New("manufacturer must be at most 20 bytes")
	}
	if len(c.FriendlyName) > 120 {
		return errors.New("friendly_name must be at most 120 bytes")
	}
	if len(c.Model) > 127 {
		return errors.New("model must be at most 127 bytes")
	}
	if len(c.ProjectName) > 127 {
		return errors.New("project_name must be at most 127 bytes")
	}
	if len(c.ProjectVersion) > 127 {
		return errors.New("project_version must be at most 127 bytes")
	}
	if len(c.EsphomeVersion) > 32 {
		return errors.New("esphome_version must be at most 32 bytes")
	}
	if mac := strings.TrimSpace(c.MAC); mac != "" {
		hw, err := net.ParseMAC(mac)
		if err != nil || len(hw) != 6 {
			return fmt.Errorf("invalid mac address %q (expected 6 octets like 02:00:A1:80:84:97)", c.MAC)
		}
		c.MAC = strings.ToUpper(hw.String())
	}
	if strings.TrimSpace(c.EncryptionKey) == "" {
		return errors.New("encryption_key is required (base64 of 32 bytes)")
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(c.EncryptionKey))
	if err != nil {
		// Be lenient like aioesphomeapi: strip whitespace/newlines first.
		clean := strings.Map(func(r rune) rune {
			if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, c.EncryptionKey)
		key, err = base64.StdEncoding.DecodeString(clean)
		if err != nil {
			return fmt.Errorf("encryption_key is not valid base64: %w", err)
		}
	}
	if len(key) != 32 {
		return fmt.Errorf("encryption_key must decode to 32 bytes, got %d", len(key))
	}
	allZero := true
	for _, b := range key {
		if b != 0 {
			allZero = false
			break
		}
	}
	if allZero {
		return errors.New("encryption_key must not be all zeroes")
	}
	c.encryptionBytes = key
	d, err := time.ParseDuration(c.Interval)
	if err != nil || d <= 0 {
		return fmt.Errorf("invalid interval %q", c.Interval)
	}
	c.intervalParsed = d
	if strings.TrimSpace(c.SysRoot) == "" {
		c.SysRoot = "/"
	}
	if strings.TrimSpace(c.WWANInterface) == "" {
		c.WWANInterface = "wwan0"
	}
	if strings.TrimSpace(c.ModemQMI) == "" {
		c.ModemQMI = "/dev/wwan0qmi0"
	}
	if strings.TrimSpace(c.RestartSystemCommand) == "" {
		c.RestartSystemCommand = "sync && reboot"
	}
	if strings.TrimSpace(c.RestartWifiCommand) == "" {
		c.RestartWifiCommand = "wifi down; sleep 2; rmmod wcn36xx 2>/dev/null || true; sleep 1; modprobe wcn36xx 2>/dev/null || true; sleep 2; wifi up"
	}
	return nil
}

// PSK returns the decoded 32-byte Noise pre-shared key.
func (c Config) PSK() []byte {
	out := make([]byte, len(c.encryptionBytes))
	copy(out, c.encryptionBytes)
	return out
}

// CollectInterval returns the parsed collection interval.
func (c Config) CollectInterval() time.Duration {
	if c.intervalParsed > 0 {
		return c.intervalParsed
	}
	return 15 * time.Second
}
