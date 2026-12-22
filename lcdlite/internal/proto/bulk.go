// Package proto implements the "bulk" wire protocol used by Thermalright
// LCD coolers that enumerate as USB 87AD:70DB (Wonder Vision, GrandVision, ...).
//
// Every constant below was cross-checked against USBLCDNEW.dll shipped with
// TRCC (ThreadSendDeviceData): endpoints 0x01 OUT / 0x81 IN, 64-byte handshake
// "12 34 56 78 ... [56]=01", reply byte 24 = PM (must be non-zero), byte 36 = SUB,
// frame = 64-byte header + payload, payload length stored LE at header[60:64],
// zero-length packet when the total is a multiple of 512.
package proto

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	VID = 0x87AD
	PID = 0x70DB

	EPOut = 0x01
	EPIn  = 0x81

	HeaderLen = 64
	// TRCC's shared-memory frame slot is 691200 bytes; keep payloads inside it.
	MaxPayload = 691200 - HeaderLen
	ChunkSize  = 16384 // multiple of 512, so chunk borders never create short packets

	CmdJPEG   = 2
	CmdRGB565 = 3
)

// Transport is one open bulk pipe pair.
type Transport interface {
	Write(p []byte) error // bulk OUT, whole buffer
	WriteZLP() error      // zero-length packet
	Read(p []byte) (int, error)
	Close() error
	Describe() string
}

// Info is the parsed handshake reply.
type Info struct {
	PM, SUB byte
	Raw     []byte // first 64 bytes of the reply, for diagnostics
}

func (i Info) String() string { return fmt.Sprintf("PM=%d SUB=%d", i.PM, i.SUB) }

// HandshakeRequest returns the 64-byte request.
func HandshakeRequest() []byte {
	b := make([]byte, 64)
	copy(b, []byte{0x12, 0x34, 0x56, 0x78})
	b[56] = 0x01
	return b
}

// ParseHandshake validates the reply. The device answers 1024 bytes; byte 24 == 0 means "not ready".
func ParseHandshake(resp []byte) (Info, error) {
	if len(resp) < 40 {
		return Info{}, fmt.Errorf("handshake reply too short (%d bytes)", len(resp))
	}
	if resp[24] == 0 {
		return Info{}, errors.New("device not ready (PM byte is 0)")
	}
	raw := make([]byte, 64)
	copy(raw, resp)
	return Info{PM: resp[24], SUB: resp[36], Raw: raw}, nil
}

// Handshake performs the request/response exchange.
func Handshake(t Transport) (Info, error) {
	if err := t.Write(HandshakeRequest()); err != nil {
		return Info{}, fmt.Errorf("handshake write: %w", err)
	}
	buf := make([]byte, 1024)
	n, err := t.Read(buf)
	if err != nil {
		return Info{}, fmt.Errorf("handshake read: %w", err)
	}
	return ParseHandshake(buf[:n])
}

// BuildHeader returns the 64-byte frame header for a JPEG payload.
func BuildHeader(w, h, payload int) []byte {
	b := make([]byte, HeaderLen)
	copy(b, []byte{0x12, 0x34, 0x56, 0x78})
	binary.LittleEndian.PutUint32(b[4:], CmdJPEG)
	binary.LittleEndian.PutUint32(b[8:], uint32(w))
	binary.LittleEndian.PutUint32(b[12:], uint32(h))
	binary.LittleEndian.PutUint32(b[56:], 2)
	binary.LittleEndian.PutUint32(b[60:], uint32(payload))
	return b
}

// SendJPEG sends one frame.
func SendJPEG(t Transport, w, h int, jpeg []byte) error {
	if len(jpeg) == 0 || len(jpeg) > MaxPayload {
		return fmt.Errorf("jpeg payload size %d out of range", len(jpeg))
	}
	buf := make([]byte, 0, HeaderLen+len(jpeg))
	buf = append(buf, BuildHeader(w, h, len(jpeg))...)
	buf = append(buf, jpeg...)
	for off := 0; off < len(buf); off += ChunkSize {
		end := off + ChunkSize
		if end > len(buf) {
			end = len(buf)
		}
		if err := t.Write(buf[off:end]); err != nil {
			return err
		}
	}
	if len(buf)%512 == 0 {
		return t.WriteZLP()
	}
	return nil
}

// pmRes lists panel sizes the community has documented per PM byte.
var pmRes = map[byte][2]int{
	5: {320, 240}, 7: {640, 480}, 9: {854, 480}, 10: {960, 540}, 11: {854, 480},
	12: {800, 480}, 13: {960, 320}, 14: {640, 480}, 15: {640, 172}, 16: {960, 540},
	17: {960, 320}, 18: {960, 320}, 20: {854, 480}, 32: {320, 320}, 50: {320, 240},
	63: {1600, 720}, 64: {1600, 720}, 65: {1920, 462}, 66: {1920, 462},
	68: {1280, 480}, 69: {1920, 440},
}

// Resolution maps PM to a panel size. known=false means PM is not in the
// community table; the caller's fallback is returned.
func Resolution(pm byte, fallbackW, fallbackH int) (w, h int, known bool) {
	if r, ok := pmRes[pm]; ok {
		return r[0], r[1], true
	}
	return fallbackW, fallbackH, false
}
