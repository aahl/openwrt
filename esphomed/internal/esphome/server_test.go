package esphome

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/flynn/noise"
	"google.golang.org/protobuf/proto"

	"github.com/aahl/openwrt/esphomed/internal/pb"
)

func testKey(t *testing.T) []byte {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) != 32 {
		t.Fatalf("key len=%d", len(raw))
	}
	return raw
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func rawWriteFrame(w io.Writer, payload []byte) error {
	header := []byte{0x01, byte(len(payload) >> 8), byte(len(payload))}
	_, err := w.Write(append(header, payload...))
	return err
}

func rawReadFrame(r io.Reader) ([]byte, error) {
	var h [3]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return nil, err
	}
	if h[0] != 0x01 {
		return nil, fmt.Errorf("indicator=%x", h[0])
	}
	n := int(binary.BigEndian.Uint16(h[1:]))
	buf := make([]byte, n)
	_, err := io.ReadFull(r, buf)
	return buf, err
}

func parseServerHello(payload []byte) (name, mac string, err error) {
	if len(payload) < 1 || payload[0] != 0x01 {
		return "", "", fmt.Errorf("bad server hello protocol byte: %q", payload)
	}
	rest := payload[1:]
	nameEnd := bytes.IndexByte(rest, 0)
	if nameEnd < 0 {
		return "", "", fmt.Errorf("server hello missing name terminator: %q", payload)
	}
	name = string(rest[:nameEnd])
	rest = rest[nameEnd+1:]
	macEnd := bytes.IndexByte(rest, 0)
	if macEnd < 0 {
		return "", "", fmt.Errorf("server hello missing mac terminator: %q", payload)
	}
	mac = string(rest[:macEnd])
	if len(rest[macEnd+1:]) != 0 {
		return "", "", fmt.Errorf("server hello has trailing bytes: %q", payload)
	}
	return name, mac, nil
}

func waitForListener(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("listener %s not ready: %v", addr, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

type testClient struct {
	conn net.Conn
	send *noise.CipherState
	recv *noise.CipherState
}

func dialNoise(t *testing.T, addr string, psk []byte, name string) (*testClient, error) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	// Empty Noise client hello.
	if err := rawWriteFrame(conn, nil); err != nil {
		_ = conn.Close()
		return nil, err
	}
	hello, err := rawReadFrame(conn)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	serverName, serverMAC, err := parseServerHello(hello)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if serverName != name || len(serverMAC) != 17 {
		_ = conn.Close()
		return nil, fmt.Errorf("unexpected server hello name=%q mac=%q", serverName, serverMAC)
	}
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite:  cipherSuite,
		Pattern:      noise.HandshakeNN,
		Initiator:    true,
		Prologue:     append([]byte("NoiseAPIInit"), 0, 0),
		PresharedKey: psk,
	})
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	msg, _, _, err := hs.WriteMessage(nil, nil)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := rawWriteFrame(conn, append([]byte{0x00}, msg...)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	reply, err := rawReadFrame(conn)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if len(reply) < 1 || reply[0] != 0x00 {
		_ = conn.Close()
		return nil, fmt.Errorf("handshake rejected: %q", reply)
	}
	_, sendCS, recvCS, err := hs.ReadMessage(nil, reply[1:])
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	return &testClient{conn: conn, send: sendCS, recv: recvCS}, nil
}

func (c *testClient) sendMsg(t *testing.T, msgType uint16, msg proto.Message) {
	t.Helper()
	payload, err := proto.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	plain := make([]byte, 4+len(payload))
	binary.BigEndian.PutUint16(plain[0:2], msgType)
	binary.BigEndian.PutUint16(plain[2:4], uint16(len(payload)))
	copy(plain[4:], payload)
	enc, err := c.send.Encrypt(nil, nil, plain)
	if err != nil {
		t.Fatal(err)
	}
	if err := rawWriteFrame(c.conn, enc); err != nil {
		t.Fatal(err)
	}
}

func (c *testClient) readMsg(t *testing.T) (uint16, []byte) {
	t.Helper()
	enc, err := rawReadFrame(c.conn)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := c.recv.Decrypt(nil, nil, enc)
	if err != nil {
		t.Fatal(err)
	}
	if len(plain) < 4 {
		t.Fatalf("short plaintext %d", len(plain))
	}
	msgType := binary.BigEndian.Uint16(plain[0:2])
	n := int(binary.BigEndian.Uint16(plain[2:4]))
	if n > len(plain)-4 {
		t.Fatalf("bad data len")
	}
	return msgType, plain[4 : 4+n]
}

func TestNoiseServerFlow(t *testing.T) {
	reg := NewRegistry()
	if err := reg.Define(Entity{ID: "temp", Key: 1, Kind: KindSensor, Name: "Temp", Unit: "°C"}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Define(Entity{ID: "online", Key: 2, Kind: KindBinarySensor, Name: "Online"}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Define(Entity{ID: "op", Key: 3, Kind: KindTextSensor, Name: "Operator"}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Define(Entity{ID: "restart", Key: 4, Kind: KindButton, Name: "Restart"}); err != nil {
		t.Fatal(err)
	}
	var buttonPressed atomic.Bool
	if err := reg.SetButtonHandler("restart", func(context.Context) error {
		buttonPressed.Store(true)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	reg.SetNumber("temp", 42.5)
	reg.SetBool("online", true)
	reg.SetText("op", "CHN-UNICOM")

	addr := freeAddr(t)
	key := testKey(t)
	srv := NewServer(ServerConfig{
		Listen: addr, Name: "mf601sl", FriendlyName: "MF601SL MiFi", MAC: "02:00:A1:80:84:97",
		Model: "MF601SL CT V06", Manufacturer: "ESPhomED", EsphomeVersion: "2026.12.2",
		ProjectName: "aahl.esphomed", ProjectVersion: "test", CompilationTime: "test",
		PSK: key,
	}, reg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.Serve(ctx) }()

	var cli *testClient
	var err error
	// Wait for the listener to come up.
	deadline := time.Now().Add(3 * time.Second)
	for {
		cli, err = dialNoise(t, addr, key, "mf601sl")
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("dial failed: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	defer cli.conn.Close()

	// Hello
	cli.sendMsg(t, pb.MsgHelloRequest, &pb.HelloRequest{ClientInfo: "go-test", ApiVersionMajor: 1, ApiVersionMinor: 20})
	typ, payload := cli.readMsg(t)
	if typ != pb.MsgHelloResponse {
		t.Fatalf("expected hello response, got %d", typ)
	}
	var helloResp pb.HelloResponse
	if err := proto.Unmarshal(payload, &helloResp); err != nil {
		t.Fatal(err)
	}
	if helloResp.Name != "mf601sl" || helloResp.ApiVersionMajor != 1 || helloResp.ApiVersionMinor != 20 {
		t.Fatalf("unexpected hello response: %+v", &helloResp)
	}

	// Device info
	cli.sendMsg(t, pb.MsgDeviceInfoRequest, &pb.DeviceInfoRequest{})
	typ, payload = cli.readMsg(t)
	if typ != pb.MsgDeviceInfoResponse {
		t.Fatalf("expected device info response, got %d", typ)
	}
	var info pb.DeviceInfoResponse
	if err := proto.Unmarshal(payload, &info); err != nil {
		t.Fatal(err)
	}
	if info.Name != "mf601sl" || info.Model != "MF601SL CT V06" || !info.ApiEncryptionSupported {
		t.Fatalf("unexpected device info: %+v", &info)
	}

	// Capabilities
	cli.sendMsg(t, pb.MsgDeviceCapabilitiesRequest, &pb.DeviceCapabilitiesRequest{})
	typ, _ = cli.readMsg(t)
	if typ != pb.MsgDeviceCapabilitiesResponse {
		t.Fatalf("expected capabilities response, got %d", typ)
	}

	// List entities
	cli.sendMsg(t, pb.MsgListEntitiesRequest, &pb.ListEntitiesRequest{})
	counts := map[uint16]int{}
	for {
		typ, _ = cli.readMsg(t)
		counts[typ]++
		if typ == pb.MsgListEntitiesDoneResponse {
			break
		}
	}
	if counts[pb.MsgListEntitiesSensor] != 1 || counts[pb.MsgListEntitiesBinarySensor] != 1 || counts[pb.MsgListEntitiesTextSensor] != 1 || counts[pb.MsgListEntitiesButton] != 1 {
		t.Fatalf("entity counts=%v", counts)
	}

	// Subscribe states
	cli.sendMsg(t, pb.MsgSubscribeStatesRequest, &pb.SubscribeStatesRequest{})
	stateCounts := map[uint16]int{}
	for i := 0; i < 3; i++ {
		typ, payload = cli.readMsg(t)
		stateCounts[typ]++
		if typ == pb.MsgSensorStateResponse {
			var s pb.SensorStateResponse
			_ = proto.Unmarshal(payload, &s)
			if s.Key != 1 || s.State != 42.5 || s.MissingState {
				t.Fatalf("sensor state=%+v", &s)
			}
		}
	}
	if stateCounts[pb.MsgSensorStateResponse] != 1 || stateCounts[pb.MsgBinarySensorStateResponse] != 1 || stateCounts[pb.MsgTextSensorStateResponse] != 1 {
		t.Fatalf("state counts=%v", stateCounts)
	}

	// Ping
	cli.sendMsg(t, pb.MsgPingRequest, &pb.PingRequest{})
	typ, _ = cli.readMsg(t)
	if typ != pb.MsgPingResponse {
		t.Fatalf("expected ping response, got %d", typ)
	}

	// Button command
	cli.sendMsg(t, pb.MsgButtonCommand, &pb.ButtonCommandRequest{Key: 4})
	deadline = time.Now().Add(2 * time.Second)
	for !buttonPressed.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !buttonPressed.Load() {
		t.Fatal("button handler was not invoked")
	}

	// Disconnect
	cli.sendMsg(t, pb.MsgDisconnectRequest, &pb.DisconnectRequest{})
	typ, _ = cli.readMsg(t)
	if typ != pb.MsgDisconnectResponse {
		t.Fatalf("expected disconnect response, got %d", typ)
	}
}

func TestNoiseWrongKeyRejected(t *testing.T) {
	reg := NewRegistry()
	addr := freeAddr(t)
	key := testKey(t)
	srv := NewServer(ServerConfig{
		Listen: addr, Name: "mf601sl", MAC: "02:00:A1:80:84:97", PSK: key,
	}, reg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.Serve(ctx) }()
	waitForListener(t, addr)

	wrong := make([]byte, 32)
	for i := range wrong {
		wrong[i] = byte(i + 1)
	}
	_, err := dialNoise(t, addr, wrong, "mf601sl")
	if err == nil {
		t.Fatal("expected handshake failure with wrong key")
	}
	if !strings.Contains(err.Error(), "Handshake MAC failure") {
		t.Fatalf("unexpected wrong-key error: %v", err)
	}
}

func TestPlaintextProbeGetsEncryptionRequired(t *testing.T) {
	reg := NewRegistry()
	addr := freeAddr(t)
	key := testKey(t)
	srv := NewServer(ServerConfig{
		Listen: addr, Name: "mf601sl", MAC: "02:00:A1:80:84:97", PSK: key,
	}, reg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.Serve(ctx) }()
	waitForListener(t, addr)

	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	// Plaintext frame indicator 0x00 (like HA's initial unencrypted probe).
	if _, err := conn.Write([]byte{0x00, 0x00, 0x00}); err != nil {
		t.Fatalf("write probe: %v", err)
	}
	frame, err := rawReadFrame(conn)
	if err != nil {
		t.Fatalf("read reject frame: %v", err)
	}
	if len(frame) < 2 || frame[0] != 0x01 || string(frame[1:]) != "Bad indicator byte" {
		t.Fatalf("unexpected reject payload: %q", frame)
	}
}

func TestTruncateUTF8(t *testing.T) {
	if got := truncateUTF8("中文中文", 4); got != "中" || !utf8.ValidString(got) {
		t.Fatalf("truncateUTF8=%q valid=%v", got, utf8.ValidString(got))
	}
	if got := truncateUTF8("abcdef", 3); got != "abc" {
		t.Fatalf("truncateUTF8 ascii=%q", got)
	}
	if got := truncateUTF8("中", 3); got != "中" {
		t.Fatalf("truncateUTF8 exact=%q", got)
	}
}

func TestDeviceInfoLengths(t *testing.T) {
	reg := NewRegistry()
	srv := NewServer(ServerConfig{
		Name:            "mf601sl",
		MAC:             "02:00:A1:80:84:97",
		Manufacturer:    strings.Repeat("厂", 10),
		FriendlyName:    strings.Repeat("名", 50),
		Model:           strings.Repeat("m", 200),
		ProjectName:     strings.Repeat("p", 200),
		ProjectVersion:  strings.Repeat("v", 200),
		EsphomeVersion:  strings.Repeat("e", 50),
		CompilationTime: strings.Repeat("t", 50),
	}, reg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	info := srv.deviceInfo()
	checks := []struct {
		name  string
		value string
		max   int
	}{
		{"name", info.Name, 31},
		{"mac", info.MacAddress, 17},
		{"manufacturer", info.Manufacturer, 20},
		{"friendly", info.FriendlyName, 120},
		{"model", info.Model, 127},
		{"project", info.ProjectName, 127},
		{"project_version", info.ProjectVersion, 127},
		{"esphome_version", info.EsphomeVersion, 32},
		{"compilation_time", info.CompilationTime, 25},
	}
	for _, check := range checks {
		if len(check.value) > check.max {
			t.Fatalf("%s length %d > %d", check.name, len(check.value), check.max)
		}
		if !utf8.ValidString(check.value) {
			t.Fatalf("%s is not valid UTF-8", check.name)
		}
	}
	if _, err := proto.Marshal(info); err != nil {
		t.Fatalf("marshal device info: %v", err)
	}
}
