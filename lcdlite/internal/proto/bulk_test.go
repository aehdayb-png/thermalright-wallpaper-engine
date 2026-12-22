package proto

import (
	"bytes"
	"encoding/binary"
	"testing"
)

type mem struct {
	writes [][]byte
	zlp    int
	reply  []byte
}

func (m *mem) Write(p []byte) error {
	m.writes = append(m.writes, append([]byte(nil), p...))
	return nil
}
func (m *mem) WriteZLP() error            { m.zlp++; return nil }
func (m *mem) Read(p []byte) (int, error) { return copy(p, m.reply), nil }
func (m *mem) Close() error               { return nil }
func (m *mem) Describe() string           { return "mem" }

func TestHandshake(t *testing.T) {
	req := HandshakeRequest()
	if len(req) != 64 || !bytes.Equal(req[:4], []byte{0x12, 0x34, 0x56, 0x78}) || req[56] != 1 {
		t.Fatal("bad request")
	}
	reply := make([]byte, 1024)
	reply[24], reply[36] = 64, 2
	m := &mem{reply: reply}
	info, err := Handshake(m)
	if err != nil || info.PM != 64 || info.SUB != 2 {
		t.Fatalf("got %v %v", info, err)
	}
	reply[24] = 0
	if _, err := Handshake(m); err == nil {
		t.Fatal("expected not-ready error")
	}
}

func TestFrameLayoutAndChunks(t *testing.T) {
	jpeg := bytes.Repeat([]byte{0xAB}, 50000)
	m := &mem{}
	if err := SendJPEG(m, 2400, 1080, jpeg); err != nil {
		t.Fatal(err)
	}
	var all []byte
	for i, w := range m.writes {
		if i < len(m.writes)-1 && len(w) != ChunkSize {
			t.Fatalf("chunk %d len %d", i, len(w))
		}
		all = append(all, w...)
	}
	if len(all) != HeaderLen+len(jpeg) {
		t.Fatalf("total %d", len(all))
	}
	if binary.LittleEndian.Uint32(all[4:]) != 2 || binary.LittleEndian.Uint32(all[8:]) != 2400 ||
		binary.LittleEndian.Uint32(all[12:]) != 1080 || binary.LittleEndian.Uint32(all[56:]) != 2 ||
		binary.LittleEndian.Uint32(all[60:]) != uint32(len(jpeg)) {
		t.Fatal("header fields wrong")
	}
	if m.zlp != 0 {
		t.Fatal("unexpected ZLP")
	}
	// total multiple of 512 -> ZLP
	m2 := &mem{}
	if err := SendJPEG(m2, 10, 10, make([]byte, 512*4-HeaderLen)); err != nil {
		t.Fatal(err)
	}
	if m2.zlp != 1 {
		t.Fatal("expected ZLP")
	}
	if err := SendJPEG(m2, 10, 10, make([]byte, MaxPayload+1)); err == nil {
		t.Fatal("oversize must fail")
	}
}

func TestResolution(t *testing.T) {
	if w, h, ok := Resolution(64, 2400, 1080); !ok || w != 1600 || h != 720 {
		t.Fatal("PM 64")
	}
	if w, h, ok := Resolution(99, 2400, 1080); ok || w != 2400 || h != 1080 {
		t.Fatal("fallback")
	}
}
