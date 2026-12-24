package rgb

import (
	"encoding/binary"
	"fmt"
	"strings"
)

const (
	IT5711ReportID byte = 0xCC

	// ARGB output report headers for the three addressable headers in the
	// B850 AORUS ELITE WIFI7 ICE board layout.
	IT5711ARGBHeader1 byte = 0x58
	IT5711ARGBHeader2 byte = 0x59
	IT5711ARGBHeader3 byte = 0x62

	IT5711ARGBMaxLEDs = 256
	it5711ReportBytes = 64
	it5711LEDsPerReport = 19
)

// BuildIT5711ARGBPackets builds fixed-size feature reports for one ARGB
// header. It is a pure encoder: it does not open a device or transmit data.
// ColorOrder is the per-header calibration string returned by ProbeNative.
func BuildIT5711ARGBPackets(header byte, ledCount int, color [3]uint8, colorOrder string) ([][]byte, error) {
	if !isSupportedIT5711ARGBHeader(header) {
		return nil, fmt.Errorf("unsupported IT5711 ARGB header 0x%02X", header)
	}
	if ledCount < 1 || ledCount > IT5711ARGBMaxLEDs {
		return nil, fmt.Errorf("ARGB LED count must be between 1 and %d", IT5711ARGBMaxLEDs)
	}

	order := strings.ToUpper(strings.TrimSpace(colorOrder))
	if len(order) != 3 || strings.Count(order, "R") != 1 ||
		strings.Count(order, "G") != 1 || strings.Count(order, "B") != 1 {
		return nil, fmt.Errorf("invalid ARGB color calibration %q", colorOrder)
	}
	positions := [3]int{
		strings.IndexByte(order, 'R'),
		strings.IndexByte(order, 'G'),
		strings.IndexByte(order, 'B'),
	}

	packets := make([][]byte, 0, (ledCount+it5711LEDsPerReport-1)/it5711LEDsPerReport)
	for firstLED := 0; firstLED < ledCount; {
		count := ledCount - firstLED
		if count > it5711LEDsPerReport {
			count = it5711LEDsPerReport
		}

		packet := make([]byte, it5711ReportBytes)
		packet[0] = IT5711ReportID
		packet[1] = header
		byteOffset := firstLED * 3
		binary.LittleEndian.PutUint16(packet[2:4], uint16(byteOffset))
		packet[4] = byte(count * 3)

		for i := 0; i < count; i++ {
			base := 5 + i*3
			packet[base+positions[0]] = color[0]
			packet[base+positions[1]] = color[1]
			packet[base+positions[2]] = color[2]
		}
		packets = append(packets, packet)
		firstLED += count
	}
	return packets, nil
}

func isSupportedIT5711ARGBHeader(header byte) bool {
	switch header {
	case IT5711ARGBHeader1, IT5711ARGBHeader2, IT5711ARGBHeader3:
		return true
	default:
		return false
	}
}
