# esphomed

A small Go implementation of an **ESPHome Native API server** (Noise encrypted)
for the MF601SL / OpenWrt MiFi. Home Assistant connects to it using the built-in
ESPHome integration and auto-creates sensors from the device without any ESP
hardware or ESPHome YAML.

## Features

- Noise encryption (`Noise_NNpsk0_25519_ChaChaPoly_SHA256`, ESPHome API 1.20)
- Native ESPHome API subset:
  - Hello / DeviceInfo / DeviceCapabilities
  - ListEntities (sensor, binary_sensor, text_sensor, button)
  - SubscribeStates with push updates
  - ButtonCommand for restart buttons
  - Ping / Disconnect
- Collectors for:
  - system: uptime, load, memory, overlay usage, CPU/modem temperature
  - battery: capacity, voltage, temperature, charging
  - buttons: restart system, restart WiFi (host commands configurable)
  - modem: ModemManager (`mmcli`) operator/network/signal quality, QMI
    (`qmicli --nas-get-signal-info`) RSSI/RSRP/RSRQ/SINR, WWAN IPv4, default
    route, counters
  - WiFi: AP interfaces via `iw`, SSID, client count (optional `wifi_interface`
    selects a specific AP interface; otherwise auto-detected)
  - firmware version from `/etc/openwrt_release`

## Build

```sh
cd esphomed
go test ./...
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o dist/esphomed ./cmd/esphomed
```

GitHub Actions workflow `.github/workflows/esphomed.yml` runs tests, builds
`linux/arm64`, `linux/amd64`, `linux/armv7`, runs an `aioesphomeapi` Noise
interop test, and uploads artifacts.

## Configuration

Copy `config.example.yaml` to `/etc/esphomed/config.yaml` (`chmod 600`) and
generate a key:

```sh
head -c 32 /dev/urandom | base64
```

The same base64 key must be entered in Home Assistant's ESPHome integration.
`ESPHOMED_ENCRYPTION_KEY` and `ESPHOMED_LISTEN` environment variables override
the file.

## Deploy on OpenWrt

```sh
cp config.example.yaml config.yaml   # edit encryption_key, mac, etc.
mkdir -p /etc/esphomed
cp esphomed-linux-arm64 /usr/sbin/esphomed && chmod 0755 /usr/sbin/esphomed
cp deploy/esphomed.init /etc/init.d/esphomed && chmod 0755 /etc/init.d/esphomed
cp config.yaml /etc/esphomed/config.yaml && chmod 0600 /etc/esphomed/config.yaml
/etc/init.d/esphomed enable
/etc/init.d/esphomed start
```

Add backup paths to `/etc/sysupgrade.conf`:

```text
/usr/sbin/esphomed
/etc/init.d/esphomed
/etc/esphomed/
/etc/rc.d/S98esphomed
```

## Home Assistant

Settings → Devices & Services → ESPHome → Add device, enter the device IP
(`192.168.88.1` or the Tailscale IP) and port `6053`, then the encryption key.

The endpoint should only be reachable from LAN/Tailscale; fw4 drops WAN input by
default on OpenWrt.

## Entities

| Entity | Key | Type |
| --- | --- | --- |
| battery_level | 1001 | sensor % |
| battery_voltage | 1002 | sensor V |
| battery_temperature | 1003 | sensor °C |
| uptime | 1004 | sensor s |
| load_1m | 1005 | sensor |
| memory_used | 1006 | sensor % |
| overlay_used | 1007 | sensor % |
| cpu_temperature | 1008 | sensor °C |
| modem_temperature | 1009 | sensor °C |
| lte_rssi | 1010 | sensor dBm |
| lte_rsrp | 1011 | sensor dBm |
| lte_rsrq | 1012 | sensor dB |
| lte_sinr | 1013 | sensor dB |
| lte_signal_quality | 1014 | sensor % |
| wwan_rx_bytes | 1015 | sensor B |
| wwan_tx_bytes | 1016 | sensor B |
| wifi_clients | 1017 | sensor |
| operator | 1101 | text_sensor |
| network_type | 1102 | text_sensor |
| wwan_ip | 1103 | text_sensor |
| ap_ssid | 1104 | text_sensor |
| firmware_version | 1105 | text_sensor |
| wwan_connected | 1201 | binary_sensor |
| wifi_ap_up | 1202 | binary_sensor |
| charging | 1203 | binary_sensor |
| restart_system | 1301 | button |
| restart_wifi | 1302 | button |

The buttons run `restart_system_command` (default `sync && reboot`) and
`restart_wifi_command` (default `wifi down; sleep 2; rmmod wcn36xx 2>/dev/null || true; sleep 1; modprobe wcn36xx 2>/dev/null || true; sleep 2; wifi up`) via `/bin/sh -c`.
Both can be overridden in `config.yaml`.

## Protocol notes

- Plaintext framing is intentionally not implemented; Noise is mandatory.
- Handshake follows ESPHome/aioesphomeapi:
  1. client sends empty Noise hello frame `01 00 00`
  2. server replies with Noise server hello frame `01 | be16(len) | 01 + name\0 + mac\0`
  3. client sends `01 | be16(len) | 00 + Noise message 1`; server replies with `01 | be16(len) | 00 + Noise message 2`
  4. transport frames are `01 | be16(len) | ChaChaPoly(be16 type | be16 data_len | protobuf)`
- `proto/api.proto` and `proto/api_options.proto` are vendored from ESPHome
  (2026.12.2 era). Regenerate with:

```sh
protoc -I proto --go_out=. \
  --go_opt=module=github.com/aahl/openwrt/esphomed \
  --go_opt=Mapi.proto=github.com/aahl/openwrt/esphomed/internal/pb \
  --go_opt=Mapi_options.proto=github.com/aahl/openwrt/esphomed/internal/pb \
  proto/api.proto proto/api_options.proto
```
