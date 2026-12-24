package collector

import "github.com/aahl/openwrt/esphomed/internal/esphome"

// Entity IDs used by collectors and tests.
const (
	IDBatteryLevel     = "battery_level"
	IDBatteryVoltage   = "battery_voltage"
	IDBatteryTemp      = "battery_temperature"
	IDUptime           = "uptime"
	IDLoad1m           = "load_1m"
	IDMemoryUsed       = "memory_used"
	IDOverlayUsed      = "overlay_used"
	IDCPUTemperature   = "cpu_temperature"
	IDModemTemperature = "modem_temperature"
	IDLTERSSI          = "lte_rssi"
	IDLTERSRP          = "lte_rsrp"
	IDLTERSRQ          = "lte_rsrq"
	IDLTESINR          = "lte_sinr"
	IDSignalQuality    = "lte_signal_quality"
	IDWwanRXBytes      = "wwan_rx_bytes"
	IDWwanTXBytes      = "wwan_tx_bytes"
	IDWiFiClients      = "wifi_clients"
	IDOperator         = "operator"
	IDNetworkType      = "network_type"
	IDWwanIP           = "wwan_ip"
	IDAPSSID           = "ap_ssid"
	IDFirmwareVersion  = "firmware_version"
	IDWwanConnected    = "wwan_connected"
	IDWiFiAPUp         = "wifi_ap_up"
	IDCharging         = "charging"
	IDRestartSystem    = "restart_system"
	IDRestartWiFi      = "restart_wifi"
)

// AllEntities returns the static entity definitions. Keys must never be
// reused for a different entity, otherwise Home Assistant state history mixes.
func AllEntities() []esphome.Entity {
	return []esphome.Entity{
		{ID: IDBatteryLevel, Key: 1001, Kind: esphome.KindSensor, Name: "Battery Level", Icon: "mdi:battery", Unit: "%", DeviceClass: "battery", StateClass: esphome.StateClassMeasurement, Accuracy: 0},
		{ID: IDBatteryVoltage, Key: 1002, Kind: esphome.KindSensor, Name: "Battery Voltage", Icon: "mdi:flash", Unit: "V", DeviceClass: "voltage", StateClass: esphome.StateClassMeasurement, Accuracy: 2},
		{ID: IDBatteryTemp, Key: 1003, Kind: esphome.KindSensor, Name: "Battery Temperature", Icon: "mdi:thermometer", Unit: "°C", DeviceClass: "temperature", StateClass: esphome.StateClassMeasurement, Accuracy: 1},
		{ID: IDUptime, Key: 1004, Kind: esphome.KindSensor, Name: "Uptime", Icon: "mdi:clock-outline", Unit: "s", DeviceClass: "duration", StateClass: esphome.StateClassTotalIncreasing, Accuracy: 0},
		{ID: IDLoad1m, Key: 1005, Kind: esphome.KindSensor, Name: "Load Average 1m", Icon: "mdi:chart-line", StateClass: esphome.StateClassMeasurement, Accuracy: 2},
		{ID: IDMemoryUsed, Key: 1006, Kind: esphome.KindSensor, Name: "Memory Used", Icon: "mdi:memory", Unit: "%", StateClass: esphome.StateClassMeasurement, Accuracy: 1},
		{ID: IDOverlayUsed, Key: 1007, Kind: esphome.KindSensor, Name: "Overlay Used", Icon: "mdi:harddisk", Unit: "%", StateClass: esphome.StateClassMeasurement, Accuracy: 1},
		{ID: IDCPUTemperature, Key: 1008, Kind: esphome.KindSensor, Name: "CPU Temperature", Icon: "mdi:chip", Unit: "°C", DeviceClass: "temperature", StateClass: esphome.StateClassMeasurement, Accuracy: 1},
		{ID: IDModemTemperature, Key: 1009, Kind: esphome.KindSensor, Name: "Modem Temperature", Icon: "mdi:thermometer", Unit: "°C", DeviceClass: "temperature", StateClass: esphome.StateClassMeasurement, Accuracy: 1},
		{ID: IDLTERSSI, Key: 1010, Kind: esphome.KindSensor, Name: "LTE RSSI", Icon: "mdi:signal", Unit: "dBm", DeviceClass: "signal_strength", StateClass: esphome.StateClassMeasurement, Accuracy: 0, Category: esphome.CategoryDiagnostic},
		{ID: IDLTERSRP, Key: 1011, Kind: esphome.KindSensor, Name: "LTE RSRP", Icon: "mdi:signal", Unit: "dBm", DeviceClass: "signal_strength", StateClass: esphome.StateClassMeasurement, Accuracy: 0, Category: esphome.CategoryDiagnostic},
		{ID: IDLTERSRQ, Key: 1012, Kind: esphome.KindSensor, Name: "LTE RSRQ", Icon: "mdi:signal", Unit: "dB", StateClass: esphome.StateClassMeasurement, Accuracy: 0, Category: esphome.CategoryDiagnostic},
		{ID: IDLTESINR, Key: 1013, Kind: esphome.KindSensor, Name: "LTE SINR", Icon: "mdi:signal", Unit: "dB", StateClass: esphome.StateClassMeasurement, Accuracy: 1, Category: esphome.CategoryDiagnostic},
		{ID: IDSignalQuality, Key: 1014, Kind: esphome.KindSensor, Name: "Signal Quality", Icon: "mdi:signal-cellular-3", Unit: "%", DeviceClass: "signal_strength", StateClass: esphome.StateClassMeasurement, Accuracy: 0, Category: esphome.CategoryDiagnostic},
		{ID: IDWwanRXBytes, Key: 1015, Kind: esphome.KindSensor, Name: "WWAN RX", Icon: "mdi:download-network", Unit: "B", DeviceClass: "data_size", StateClass: esphome.StateClassTotalIncreasing, Accuracy: 0},
		{ID: IDWwanTXBytes, Key: 1016, Kind: esphome.KindSensor, Name: "WWAN TX", Icon: "mdi:upload-network", Unit: "B", DeviceClass: "data_size", StateClass: esphome.StateClassTotalIncreasing, Accuracy: 0},
		{ID: IDWiFiClients, Key: 1017, Kind: esphome.KindSensor, Name: "WiFi Clients", Icon: "mdi:wifi", StateClass: esphome.StateClassMeasurement, Accuracy: 0},
		{ID: IDOperator, Key: 1101, Kind: esphome.KindTextSensor, Name: "Operator", Icon: "mdi:sim", Category: esphome.CategoryDiagnostic},
		{ID: IDNetworkType, Key: 1102, Kind: esphome.KindTextSensor, Name: "Network Type", Icon: "mdi:cellphone-wireless", Category: esphome.CategoryDiagnostic},
		{ID: IDWwanIP, Key: 1103, Kind: esphome.KindTextSensor, Name: "WWAN IP", Icon: "mdi:ip-network", Category: esphome.CategoryDiagnostic},
		{ID: IDAPSSID, Key: 1104, Kind: esphome.KindTextSensor, Name: "AP SSID", Icon: "mdi:wifi", Category: esphome.CategoryDiagnostic},
		{ID: IDFirmwareVersion, Key: 1105, Kind: esphome.KindTextSensor, Name: "Firmware Version", Icon: "mdi:chip", Category: esphome.CategoryDiagnostic},
		{ID: IDWwanConnected, Key: 1201, Kind: esphome.KindBinarySensor, Name: "WWAN Connected", Icon: "mdi:wan", DeviceClass: "connectivity", Category: esphome.CategoryDiagnostic},
		{ID: IDWiFiAPUp, Key: 1202, Kind: esphome.KindBinarySensor, Name: "WiFi AP Up", Icon: "mdi:wifi", DeviceClass: "connectivity", Category: esphome.CategoryDiagnostic},
		{ID: IDCharging, Key: 1203, Kind: esphome.KindBinarySensor, Name: "Charging", Icon: "mdi:battery-charging", DeviceClass: "battery_charging"},
		{ID: IDRestartSystem, Key: 1301, Kind: esphome.KindButton, Name: "Restart System", Icon: "mdi:restart", DeviceClass: "restart"},
		{ID: IDRestartWiFi, Key: 1302, Kind: esphome.KindButton, Name: "Restart WiFi", Icon: "mdi:wifi"},
	}
}
