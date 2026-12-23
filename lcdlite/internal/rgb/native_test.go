package rgb

import "testing"

func TestIsGigabyteRGBInterface(t *testing.T) {
	if !isGigabyteRGBInterface(0x048D, 0x5711, 0xFF89, 0x00CC) {
		t.Fatal("known Gigabyte IT5711 RGB interface was not recognized")
	}
	cases := [][4]uint16{
		{0x048D, 0x5710, 0xFF89, 0x00CC},
		{0x048D, 0x5711, 0xFF88, 0x00CC},
		{0x048D, 0x5711, 0xFF89, 0x00CD},
		{0x1234, 0x5711, 0xFF89, 0x00CC},
	}
	for _, c := range cases {
		if isGigabyteRGBInterface(c[0], c[1], c[2], c[3]) {
			t.Fatalf("unexpectedly accepted VID:PID %04X:%04X usage %04X:%04X", c[0], c[1], c[2], c[3])
		}
	}
}
