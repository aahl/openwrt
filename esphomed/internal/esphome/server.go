package esphome

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"

	"github.com/aahl/openwrt/esphomed/internal/buildinfo"
	"github.com/aahl/openwrt/esphomed/internal/pb"
)

// ServerConfig holds immutable device metadata and the Noise PSK.
type ServerConfig struct {
	Listen          string
	Name            string
	FriendlyName    string
	MAC             string
	Model           string
	Manufacturer    string
	EsphomeVersion  string
	ProjectName     string
	ProjectVersion  string
	CompilationTime string
	PSK             []byte
}

type clientConn struct {
	nc         *NoiseConn
	subscribed atomic.Bool
	closeOnce  sync.Once
}

func (c *clientConn) close() {
	c.closeOnce.Do(func() { _ = c.nc.Close() })
}

// Server implements the ESPHome Native API over Noise.
type Server struct {
	cfg      ServerConfig
	registry *Registry
	log      *slog.Logger

	mu    sync.Mutex
	ln    net.Listener
	conns map[*clientConn]struct{}
	// pending holds raw TCP connections that are still in the Noise handshake
	// so shutdown can close them too.
	pending      map[net.Conn]struct{}
	handshakeSem chan struct{}

	runningButtons sync.Map
	stateSignal    chan struct{}
}

const maxConcurrentHandshakes = 8

func NewServer(cfg ServerConfig, registry *Registry, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		cfg:          cfg,
		registry:     registry,
		log:          logger,
		conns:        make(map[*clientConn]struct{}),
		pending:      make(map[net.Conn]struct{}),
		handshakeSem: make(chan struct{}, maxConcurrentHandshakes),
		stateSignal:  make(chan struct{}, 1),
	}
}

// Serve listens and serves ESPHome connections until ctx is cancelled.
func (s *Server) Serve(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen %s: %w", s.cfg.Listen, err)
	}
	s.mu.Lock()
	s.ln = ln
	s.mu.Unlock()
	s.log.Info("listening", "addr", ln.Addr().String(), "name", s.cfg.Name)

	// Coalesce registry updates into a single state broadcast.
	go s.broadcastLoop(ctx)
	go func() {
		<-ctx.Done()
		_ = ln.Close()
		s.mu.Lock()
		for c := range s.conns {
			c.close()
		}
		for raw := range s.pending {
			_ = raw.Close()
		}
		s.mu.Unlock()
	}()

	for {
		raw, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			s.log.Warn("accept failed", "error", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go s.handleConn(ctx, raw)
	}
}

func (s *Server) broadcastLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stateSignal:
		}
		// Debounce bursts of entity updates from one collection pass.
		select {
		case <-ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	drain:
		for {
			select {
			case <-s.stateSignal:
			default:
				break drain
			}
		}
		s.broadcastStates()
	}
}

func (s *Server) handleConn(ctx context.Context, raw net.Conn) {
	peer := raw.RemoteAddr().String()
	if tcp, ok := raw.(*net.TCPConn); ok {
		_ = tcp.SetNoDelay(true)
		_ = tcp.SetKeepAlive(true)
		_ = tcp.SetKeepAlivePeriod(30 * time.Second)
	}
	select {
	case s.handshakeSem <- struct{}{}:
		defer func() { <-s.handshakeSem }()
	default:
		s.log.Warn("too many pending Noise handshakes, rejecting", "peer", peer)
		_ = raw.Close()
		return
	}
	s.mu.Lock()
	s.pending[raw] = struct{}{}
	s.mu.Unlock()
	nc, err := ServerHandshake(raw, s.cfg.Name, s.cfg.MAC, s.cfg.PSK)
	s.mu.Lock()
	delete(s.pending, raw)
	s.mu.Unlock()
	if err != nil {
		s.log.Warn("noise handshake failed", "peer", peer, "error", err)
		_ = raw.Close()
		return
	}
	cc := &clientConn{nc: nc}
	s.mu.Lock()
	s.conns[cc] = struct{}{}
	s.mu.Unlock()
	s.log.Info("client connected", "peer", peer)

	defer func() {
		s.mu.Lock()
		delete(s.conns, cc)
		s.mu.Unlock()
		cc.close()
		s.log.Info("client disconnected", "peer", peer)
	}()

	for {
		if ctx.Err() != nil {
			return
		}
		msgType, payload, err := nc.ReadPacket()
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
				return
			}
			s.log.Debug("read packet failed", "peer", peer, "error", err)
			return
		}
		closeConn, err := s.handlePacket(cc, peer, msgType, payload)
		if err != nil {
			s.log.Debug("handle packet failed", "peer", peer, "type", msgType, "error", err)
		}
		if closeConn {
			return
		}
	}
}

func (s *Server) handlePacket(cc *clientConn, peer string, msgType uint16, payload []byte) (bool, error) {
	switch msgType {
	case pb.MsgHelloRequest:
		var req pb.HelloRequest
		if err := proto.Unmarshal(payload, &req); err != nil {
			return true, fmt.Errorf("decode hello request: %w", err)
		}
		s.log.Info("hello", "peer", peer, "client", req.GetClientInfo(),
			"api", fmt.Sprintf("%d.%d", req.GetApiVersionMajor(), req.GetApiVersionMinor()))
		resp := &pb.HelloResponse{
			ApiVersionMajor: pb.APIVersionMajor,
			ApiVersionMinor: pb.APIVersionMinor,
			ServerInfo:      s.serverInfo(),
			Name:            s.cfg.Name,
		}
		return false, s.send(cc, pb.MsgHelloResponse, resp)

	case pb.MsgDisconnectRequest:
		var req pb.DisconnectRequest
		_ = proto.Unmarshal(payload, &req)
		_ = s.send(cc, pb.MsgDisconnectResponse, &pb.DisconnectResponse{})
		return true, nil

	case pb.MsgPingRequest:
		return false, s.send(cc, pb.MsgPingResponse, &pb.PingResponse{})

	case pb.MsgDeviceInfoRequest:
		return false, s.send(cc, pb.MsgDeviceInfoResponse, s.deviceInfo())

	case pb.MsgDeviceCapabilitiesRequest:
		return false, s.send(cc, pb.MsgDeviceCapabilitiesResponse, &pb.DeviceCapabilitiesResponse{})

	case pb.MsgListEntitiesRequest:
		return false, s.sendEntities(cc)

	case pb.MsgSubscribeStatesRequest:
		cc.subscribed.Store(true)
		return false, s.sendStates(cc)

	case pb.MsgSubscribeLogsRequest:
		// Optional log subscription: acknowledge by doing nothing. HA's ESPHome
		// integration only subscribes when the user opens the log view.
		return false, nil

	case pb.MsgButtonCommand:
		var req pb.ButtonCommandRequest
		if err := proto.Unmarshal(payload, &req); err != nil {
			return false, fmt.Errorf("decode button command: %w", err)
		}
		s.dispatchButton(peer, req.GetKey())
		return false, nil

	default:
		s.log.Debug("ignoring unsupported message", "peer", peer, "type", msgType, "bytes", len(payload))
		return false, nil
	}
}

func (s *Server) serverInfo() string {
	return truncateUTF8("esphomed "+buildinfo.Version, 32)
}

func (s *Server) deviceInfo() *pb.DeviceInfoResponse {
	return &pb.DeviceInfoResponse{
		Name:                   truncateUTF8(s.cfg.Name, 31),
		MacAddress:             truncateUTF8(s.cfg.MAC, 17),
		EsphomeVersion:         truncateUTF8(s.cfg.EsphomeVersion, 32),
		CompilationTime:        truncateUTF8(s.cfg.CompilationTime, 25),
		Model:                  truncateUTF8(s.cfg.Model, 127),
		Manufacturer:           truncateUTF8(s.cfg.Manufacturer, 20),
		FriendlyName:           truncateUTF8(s.cfg.FriendlyName, 120),
		ProjectName:            truncateUTF8(s.cfg.ProjectName, 127),
		ProjectVersion:         truncateUTF8(s.cfg.ProjectVersion, 127),
		ApiEncryptionSupported: true,
		UsesPassword:           false,
	}
}

// truncateUTF8 shortens a string to at most max bytes without splitting a
// multi-byte UTF-8 rune (protobuf string fields reject invalid UTF-8).
func truncateUTF8(value string, max int) string {
	if len(value) <= max {
		return value
	}
	cut := 0
	for cut < len(value) {
		_, size := utf8.DecodeRuneInString(value[cut:])
		if size <= 0 || cut+size > max {
			break
		}
		cut += size
	}
	return value[:cut]
}

func (s *Server) send(cc *clientConn, msgType uint16, msg proto.Message) error {
	payload, err := proto.Marshal(msg)
	if err != nil {
		cc.close()
		return fmt.Errorf("marshal message %d: %w", msgType, err)
	}
	if err := cc.nc.WritePacket(msgType, payload); err != nil {
		cc.close()
		return err
	}
	return nil
}

func (s *Server) dispatchButton(peer string, key uint32) {
	handler, ok := s.registry.ButtonHandler(key)
	if !ok {
		s.log.Warn("button command for unknown key", "peer", peer, "key", key)
		return
	}
	if _, loaded := s.runningButtons.LoadOrStore(key, struct{}{}); loaded {
		s.log.Info("button already running, ignoring press", "peer", peer, "key", key)
		return
	}
	s.log.Info("button pressed", "peer", peer, "key", key)
	go func() {
		defer s.runningButtons.Delete(key)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := handler(ctx); err != nil {
			s.log.Error("button action failed", "key", key, "error", err)
			return
		}
		s.log.Info("button action completed", "key", key)
	}()
}

func mapCategory(category string) pb.EntityCategory {
	switch category {
	case CategoryDiagnostic:
		return pb.EntityCategory_ENTITY_CATEGORY_DIAGNOSTIC
	default:
		return pb.EntityCategory_ENTITY_CATEGORY_NONE
	}
}

func mapStateClass(class string) pb.SensorStateClass {
	switch class {
	case StateClassMeasurement:
		return pb.SensorStateClass_STATE_CLASS_MEASUREMENT
	case StateClassTotalIncreasing:
		return pb.SensorStateClass_STATE_CLASS_TOTAL_INCREASING
	default:
		return pb.SensorStateClass_STATE_CLASS_NONE
	}
}

func (s *Server) sendEntities(cc *clientConn) error {
	for _, e := range s.registry.Entities() {
		var (
			msgType uint16
			msg     proto.Message
		)
		switch e.Kind {
		case KindSensor:
			msgType = pb.MsgListEntitiesSensor
			msg = &pb.ListEntitiesSensorResponse{
				ObjectId:          e.ID,
				Key:               e.Key,
				Name:              e.Name,
				Icon:              e.Icon,
				UnitOfMeasurement: e.Unit,
				AccuracyDecimals:  e.Accuracy,
				DeviceClass:       e.DeviceClass,
				StateClass:        mapStateClass(e.StateClass),
				EntityCategory:    mapCategory(e.Category),
			}
		case KindBinarySensor:
			msgType = pb.MsgListEntitiesBinarySensor
			msg = &pb.ListEntitiesBinarySensorResponse{
				ObjectId:       e.ID,
				Key:            e.Key,
				Name:           e.Name,
				DeviceClass:    e.DeviceClass,
				Icon:           e.Icon,
				EntityCategory: mapCategory(e.Category),
			}
		case KindTextSensor:
			msgType = pb.MsgListEntitiesTextSensor
			msg = &pb.ListEntitiesTextSensorResponse{
				ObjectId:       e.ID,
				Key:            e.Key,
				Name:           e.Name,
				Icon:           e.Icon,
				EntityCategory: mapCategory(e.Category),
			}
		case KindButton:
			msgType = pb.MsgListEntitiesButton
			msg = &pb.ListEntitiesButtonResponse{
				ObjectId:       e.ID,
				Key:            e.Key,
				Name:           e.Name,
				Icon:           e.Icon,
				DeviceClass:    e.DeviceClass,
				EntityCategory: mapCategory(e.Category),
			}
		default:
			continue
		}
		if err := s.send(cc, msgType, msg); err != nil {
			return err
		}
	}
	return s.send(cc, pb.MsgListEntitiesDoneResponse, &pb.ListEntitiesDoneResponse{})
}

func stateMessage(u Update) (uint16, proto.Message) {
	e, v := u.Entity, u.Value
	switch e.Kind {
	case KindSensor:
		return pb.MsgSensorStateResponse, &pb.SensorStateResponse{
			Key:          e.Key,
			State:        v.Number,
			MissingState: !v.Valid,
		}
	case KindBinarySensor:
		return pb.MsgBinarySensorStateResponse, &pb.BinarySensorStateResponse{
			Key:          e.Key,
			State:        v.Bool,
			MissingState: !v.Valid,
		}
	case KindTextSensor:
		return pb.MsgTextSensorStateResponse, &pb.TextSensorStateResponse{
			Key:          e.Key,
			State:        v.Text,
			MissingState: !v.Valid,
		}
	default:
		return 0, nil
	}
}

func (s *Server) sendStates(cc *clientConn) error {
	for _, u := range s.registry.Snapshot() {
		msgType, msg := stateMessage(u)
		if msg == nil {
			continue
		}
		if err := s.send(cc, msgType, msg); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) broadcastStates() {
	updates := s.registry.Snapshot()
	s.mu.Lock()
	conns := make([]*clientConn, 0, len(s.conns))
	for c := range s.conns {
		if c.subscribed.Load() {
			conns = append(conns, c)
		}
	}
	s.mu.Unlock()
	for _, cc := range conns {
		for _, u := range updates {
			msgType, msg := stateMessage(u)
			if msg == nil {
				continue
			}
			if err := s.send(cc, msgType, msg); err != nil {
				break
			}
		}
	}
}

// NotifyStates requests a coalesced state broadcast.
func (s *Server) NotifyStates() {
	select {
	case s.stateSignal <- struct{}{}:
	default:
	}
}
