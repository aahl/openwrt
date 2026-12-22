package esphome

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/flynn/noise"
)

const (
	noiseFrameIndicator      = 0x01
	noiseFrameHeaderSize     = 3
	noiseMaxHandshakePayload = 128
	noiseMaxMessagePayload   = 32768
	noiseMACSize             = 16
	noiseHandshakeTimeout    = 15 * time.Second
	noiseWriteTimeout        = 10 * time.Second
)

var (
	// ErrBadIndicator indicates a non-Noise frame marker.
	ErrBadIndicator = errors.New("bad frame indicator")
	// ErrFrameTooLarge indicates an oversized frame.
	ErrFrameTooLarge = errors.New("frame too large")
	// ErrBadHandshake indicates a malformed handshake frame.
	ErrBadHandshake = errors.New("bad handshake frame")
)

var cipherSuite = noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256)

// NoiseConn is an authenticated ESPHome Native API transport.
type NoiseConn struct {
	conn   net.Conn
	send   *noise.CipherState
	recv   *noise.CipherState
	writeM sync.Mutex
	// maxDataSize bounds decrypted data frames.
	maxDataSize int
}

// ServerHandshake performs the ESPHome Noise_NNpsk0 handshake as responder.
// The protocol matches aioesphomeapi / ESPHome:
//   - client sends an empty Noise "hello" frame (0x01 0x00 0x00)
//   - server replies with [0x01][server hello: proto=1, name\0, mac\0]
//   - client sends first Noise handshake message prefixed with status 0x00
//   - server replies with second message prefixed with status 0x00
//   - transport frames: 0x01 | uint16be len | encrypted(type,uint16be, data_len,uint16be, payload)
func ServerHandshake(conn net.Conn, name, mac string, psk []byte) (*NoiseConn, error) {
	if len(psk) != 32 {
		return nil, fmt.Errorf("noise psk must be 32 bytes, got %d", len(psk))
	}
	if err := conn.SetDeadline(time.Now().Add(noiseHandshakeTimeout)); err != nil {
		return nil, err
	}
	defer func() { _ = conn.SetDeadline(time.Time{}) }()

	// 1. Client hello frame. Payload is normally empty; server appends
	// uint16be(len) + payload to the Noise prologue.
	helloPayload, err := readNoiseFrame(conn, noiseMaxHandshakePayload)
	if err != nil {
		// A plaintext client starts with 0x00 (plaintext frame indicator).
		// ESPHome answers with a Noise reject frame starting with 0x01 so
		// aioesphomeapi/HA can detect RequiresEncryptionAPIError and proceed
		// to the encryption-key step. Closing silently here makes HA report a
		// misleading "ensure your YAML contains api" connection error.
		switch {
		case errors.Is(err, ErrBadIndicator):
			rejectHandshake(conn, "Bad indicator byte")
		case errors.Is(err, ErrFrameTooLarge):
			rejectHandshake(conn, "Bad handshake packet len")
		}
		return nil, fmt.Errorf("read client hello: %w", err)
	}
	prologue := make([]byte, 0, len("NoiseAPIInit")+2+len(helloPayload))
	prologue = append(prologue, "NoiseAPIInit"...)
	var lenBuf [2]byte
	binary.BigEndian.PutUint16(lenBuf[:], uint16(len(helloPayload)))
	prologue = append(prologue, lenBuf[:]...)
	prologue = append(prologue, helloPayload...)

	// 2. Server hello frame (chosen protocol 0x01, device name, MAC).
	serverHello := make([]byte, 0, 1+len(name)+1+len(mac)+1)
	serverHello = append(serverHello, 0x01)
	serverHello = append(serverHello, name...)
	serverHello = append(serverHello, 0)
	serverHello = append(serverHello, mac...)
	serverHello = append(serverHello, 0)
	if err := writeNoiseFrame(conn, serverHello); err != nil {
		return nil, fmt.Errorf("write server hello: %w", err)
	}

	// 3. Noise NNpsk0 responder handshake.
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite:           cipherSuite,
		Pattern:               noise.HandshakeNN,
		Initiator:             false,
		Prologue:              prologue,
		PresharedKey:          psk,
		PresharedKeyPlacement: 0,
	})
	if err != nil {
		return nil, fmt.Errorf("init noise handshake: %w", err)
	}

	clientHandshake, err := readNoiseFrame(conn, noiseMaxHandshakePayload)
	if err != nil {
		return nil, fmt.Errorf("read noise handshake: %w", err)
	}
	if len(clientHandshake) < 1 || clientHandshake[0] != 0x00 {
		rejectHandshake(conn, "Bad handshake error byte")
		return nil, fmt.Errorf("%w: missing handshake status byte", ErrBadHandshake)
	}
	if _, _, _, err := hs.ReadMessage(nil, clientHandshake[1:]); err != nil {
		// ESPHome clients recognize this exact string as a wrong encryption key.
		rejectHandshake(conn, "Handshake MAC failure")
		return nil, fmt.Errorf("noise handshake read: %w", err)
	}
	serverMsg, cs0, cs1, err := hs.WriteMessage(nil, nil)
	if err != nil {
		rejectHandshake(conn, "Handshake error")
		return nil, fmt.Errorf("noise handshake write: %w", err)
	}
	reply := make([]byte, 1+len(serverMsg))
	reply[0] = 0x00
	copy(reply[1:], serverMsg)
	if err := writeNoiseFrame(conn, reply); err != nil {
		return nil, fmt.Errorf("write noise handshake: %w", err)
	}
	// For a responder flynn/noise returns (recv, send).
	return &NoiseConn{
		conn:        conn,
		send:        cs1,
		recv:        cs0,
		maxDataSize: noiseMaxMessagePayload + 4,
	}, nil
}

func rejectHandshake(conn net.Conn, reason string) {
	payload := make([]byte, 1+len(reason))
	payload[0] = 0x01
	copy(payload[1:], reason)
	_ = writeNoiseFrame(conn, payload)
}

func readNoiseFrame(r io.Reader, maxPayload int) ([]byte, error) {
	var header [noiseFrameHeaderSize]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	if header[0] != noiseFrameIndicator {
		return nil, fmt.Errorf("%w: 0x%02x", ErrBadIndicator, header[0])
	}
	length := int(binary.BigEndian.Uint16(header[1:3]))
	if length > maxPayload {
		return nil, fmt.Errorf("%w: %d > %d", ErrFrameTooLarge, length, maxPayload)
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, err
	}
	return payload, nil
}

func writeAll(w io.Writer, buf []byte) error {
	for len(buf) > 0 {
		n, err := w.Write(buf)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrUnexpectedEOF
		}
		buf = buf[n:]
	}
	return nil
}

func writeNoiseFrame(w io.Writer, payload []byte) error {
	if len(payload) > 0xffff {
		return ErrFrameTooLarge
	}
	header := [noiseFrameHeaderSize]byte{
		noiseFrameIndicator,
		byte(len(payload) >> 8),
		byte(len(payload)),
	}
	buf := make([]byte, 0, len(header)+len(payload))
	buf = append(buf, header[:]...)
	buf = append(buf, payload...)
	return writeAll(w, buf)
}

// ReadPacket reads and decrypts one ESPHome protobuf message.
func (c *NoiseConn) ReadPacket() (uint16, []byte, error) {
	encrypted, err := readNoiseFrame(c.conn, c.maxDataSize+noiseMACSize)
	if err != nil {
		return 0, nil, err
	}
	plain, err := c.recv.Decrypt(nil, nil, encrypted)
	if err != nil {
		return 0, nil, fmt.Errorf("decrypt frame: %w", err)
	}
	if len(plain) < 4 {
		return 0, nil, fmt.Errorf("%w: decrypted packet too short (%d)", ErrBadHandshake, len(plain))
	}
	msgType := binary.BigEndian.Uint16(plain[0:2])
	dataLen := int(binary.BigEndian.Uint16(plain[2:4]))
	if dataLen > len(plain)-4 {
		return 0, nil, fmt.Errorf("%w: data_len %d exceeds payload %d", ErrBadHandshake, dataLen, len(plain)-4)
	}
	payload := make([]byte, dataLen)
	copy(payload, plain[4:4+dataLen])
	return msgType, payload, nil
}

// WritePacket encrypts and writes one ESPHome protobuf message.
func (c *NoiseConn) WritePacket(msgType uint16, payload []byte) error {
	if len(payload) > noiseMaxMessagePayload {
		return fmt.Errorf("%w: %d > %d", ErrFrameTooLarge, len(payload), noiseMaxMessagePayload)
	}
	plain := make([]byte, 4+len(payload))
	binary.BigEndian.PutUint16(plain[0:2], msgType)
	binary.BigEndian.PutUint16(plain[2:4], uint16(len(payload)))
	copy(plain[4:], payload)

	// The cipher state and nonce are not safe for concurrent use; serialize
	// both encryption and frame write under the same mutex.
	c.writeM.Lock()
	defer c.writeM.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(noiseWriteTimeout))
	defer func() { _ = c.conn.SetWriteDeadline(time.Time{}) }()
	encrypted, err := c.send.Encrypt(nil, nil, plain)
	if err != nil {
		return fmt.Errorf("encrypt frame: %w", err)
	}
	return writeNoiseFrame(c.conn, encrypted)
}

// Close closes the underlying connection.
func (c *NoiseConn) Close() error {
	return c.conn.Close()
}

// RemoteAddr returns the peer address.
func (c *NoiseConn) RemoteAddr() string {
	if c.conn == nil || c.conn.RemoteAddr() == nil {
		return ""
	}
	return c.conn.RemoteAddr().String()
}
