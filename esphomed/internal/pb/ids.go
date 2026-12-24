package pb

// ESPHome Native API message type IDs. Keep in sync with proto/api.proto.
// Values come from the `option (id) = N;` message options.
const (
	MsgHelloRequest               uint16 = 1
	MsgHelloResponse              uint16 = 2
	MsgDisconnectRequest          uint16 = 5
	MsgDisconnectResponse         uint16 = 6
	MsgPingRequest                uint16 = 7
	MsgPingResponse               uint16 = 8
	MsgDeviceInfoRequest          uint16 = 9
	MsgDeviceInfoResponse         uint16 = 10
	MsgListEntitiesRequest        uint16 = 11
	MsgListEntitiesBinarySensor   uint16 = 12
	MsgListEntitiesSensor         uint16 = 16
	MsgListEntitiesTextSensor     uint16 = 18
	MsgListEntitiesDoneResponse   uint16 = 19
	MsgSubscribeStatesRequest     uint16 = 20
	MsgBinarySensorStateResponse  uint16 = 21
	MsgSensorStateResponse        uint16 = 25
	MsgTextSensorStateResponse    uint16 = 27
	MsgSubscribeLogsRequest       uint16 = 28
	MsgSubscribeLogsResponse      uint16 = 29
	MsgListEntitiesButton         uint16 = 61
	MsgButtonCommand              uint16 = 62
	MsgDeviceCapabilitiesRequest  uint16 = 149
	MsgDeviceCapabilitiesResponse uint16 = 150
)

const (
	APIVersionMajor uint32 = 1
	APIVersionMinor uint32 = 20
)
