package rgb

import (
	"encoding/binary"
	"testing"
)

func TestBuildIT5711ARGBPacketsSinglePacket(t *testing.T) {
	color := [3]uint8{0x11, 0x22, 0x33}
	packets, err := BuildIT5711ARGBPackets(IT5711ARGBHeader2, 2, color, "GRB")
	if err != nil {
		t.Fatal(err)
	}
	if len(packets) != 1 || len(packets[0]) != 64 {
		t.Fatalf("unexpected packet dimensions: count=%d", len(packets))
	}
	p := packets[0]
	if p[0] != 0xCC || p[1] != IT5711ARGBHeader2 {
		t.Fatalf("unexpected report/header: %02X %02X", p[0], p[1])
	}
	if got := binary.LittleEndian.Uint16(p[2:4]); got != 0 {
		t.Fatalf("first byte offset = %d, want 0", got)
	}
	if p[4] != 6 {
		t.Fatalf("byte count = %d, want 6", p[4])
	}
	// GRB calibration: G,R,B channel order in each 3-byte LED tuple.
	want := []byte{0x22, 0x11, 0x33, 0x22, 0x11, 0x33}
	for i, b := range want {
		if p[5+i] != b {
			t.Fatalf("LED payload byte %d = %02X, want %02X", i, p[5+i], b)
		}
	}
}

func TestBuildIT5711ARGBPacketsSplitsAtNineteenLEDs(t *testing.T) {
	packets, err := BuildIT5711ARGBPackets(IT5711ARGBHeader1, 20, [3]uint8{1, 2, 3}, "RGB")
	if err != nil {
		t.Fatal(err)
	}
	if len(packets) != 2 {
		t.Fatalf("packet count = %d, want 2", len(packets))
	}
	if packets[0][4] != 57 {
		t.Fatalf("first packet byte count = %d, want 57", packets[0][4])
	}
	if got := binary.LittleEndian.Uint16(packets[1][2:4]); got != 57 {
		t.Fatalf("second packet byte offset = %d, want 57", got)
	}
	if packets[1][4] != 3 {
		t.Fatalf("second packet byte count = %d, want 3", packets[1][4])
	}
	if packets[1][5] != 1 || packets[1][6] != 2 || packets[1][7] != 3 {
		t.Fatalf("second packet color = %v, want [1 2 3]", packets[1][5:8])
	}
}

func TestBuildIT5711ARGBPacketsSupportsAllThreeBoardHeaders(t *testing.T) {
	for _, header := range []byte{IT5711ARGBHeader1, IT5711ARGBHeader2, IT5711ARGBHeader3} {
		packets, err := BuildIT5711ARGBPackets(header, 1, [3]uint8{1, 2, 3}, "RGB")
		if err != nil {
			t.Fatalf("header 0x%02X rejected: %v", header, err)
		}
		if packets[0][1] != header {
			t.Fatalf("header changed in packet: got 0x%02X want 0x%02X", packets[0][1], header)
		}
	}
}

func TestBuildIT5711ARGBPacketsRejectsUnsafeInputs(t *testing.T) {
	cases := []struct {
		name      string
		header    byte
		ledCount  int
		colorOrder string
	}{
		{"unsupported header", 0x63, 1, "RGB"},
		{"zero LEDs", IT5711ARGBHeader1, 0, "RGB"},
		{"too many LEDs", IT5711ARGBHeader1, IT5711ARGBMaxLEDs + 1, "RGB"},
		{"unknown calibration", IT5711ARGBHeader1, 1, "UNKNOWN"},
		{"off calibration", IT5711ARGBHeader1, 1, "OFF"},
		{"duplicate channel", IT5711ARGBHeader1, 1, "RRG"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := BuildIT5711ARGBPackets(tc.header, tc.ledCount, [3]uint8{1, 2, 3}, tc.colorOrder); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}
