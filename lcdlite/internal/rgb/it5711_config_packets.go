package rgb

import (
	"encoding/binary"
	"fmt"
)

const (
	it5711CmdSetStripMode  byte = 0x32
	it5711CmdSetLEDCounts  byte = 0x34
	it5711MaskARGBHeader1  byte = 0x01
	it5711MaskARGBHeader2  byte = 0x02
	it5711MaskARGBHeader3  byte = 0x08
)

// BuildIT5711LEDCountReport returns the controller's 0x34 report when a
// selected D_LED header needs a different capacity bucket. Codes for all
// other headers are preserved exactly as read from the 0x60 information
// report. headerIndex is 0, 1, or 2 for D_LED1, D_LED2, or D_LED3.
func BuildIT5711LEDCountReport(current [6]uint8, headerIndex, ledCount int) ([]byte, [6]uint8, bool, error) {
	updated := current
	if headerIndex < 0 || headerIndex > 2 {
		return nil, updated, false, fmt.Errorf("unsupported ARGB header index %d", headerIndex)
	}
	if ledCount < 1 || ledCount > IT5711ARGBMaxLEDs {
		return nil, updated, false, fmt.Errorf("ARGB LED count must be between 1 and %d", IT5711ARGBMaxLEDs)
	}
	for i, code := range current {
		if code > 4 {
			return nil, updated, false, fmt.Errorf("unknown current LED count code %d at index %d", code, i)
		}
	}

	var code uint8
	switch {
	case ledCount <= 32:
		code = 0
	case ledCount <= 64:
		code = 1
	default:
		code = 2
	}
	if updated[headerIndex] == code {
		return nil, updated, false, nil
	}
	updated[headerIndex] = code

	report := make([]byte, 64)
	report[0] = IT5711ReportID
	report[1] = it5711CmdSetLEDCounts
	report[2] = (updated[1] << 4) | updated[0]
	report[3] = (updated[3] << 4) | updated[2]
	report[4] = (updated[5] << 4) | updated[4]
	return report, updated, true, nil
}

// BuildIT5711StripModeReport builds command 0x32. The controller stores this
// as a whole bitmask, not a per-header delta. Callers must deliberately choose
// the complete mask; this helper does not assume the previous mode.
func BuildIT5711StripModeReport(disabledMask byte) ([]byte, error) {
	const supportedBits = it5711MaskARGBHeader1 | it5711MaskARGBHeader2 | it5711MaskARGBHeader3
	if disabledMask & ^supportedBits != 0 {
		return nil, fmt.Errorf("unsupported IT5711 strip-mode mask 0x%02X", disabledMask)
	}
	report := make([]byte, 64)
	report[0] = IT5711ReportID
	report[1] = it5711CmdSetStripMode
	report[2] = disabledMask
	return report, nil
}

// IT5711ARGBHeaderMask returns the disable bit used by command 0x32 for one
// supported ARGB header.
func IT5711ARGBHeaderMask(header byte) (byte, error) {
	switch header {
	case IT5711ARGBHeader1:
		return it5711MaskARGBHeader1, nil
	case IT5711ARGBHeader2:
		return it5711MaskARGBHeader2, nil
	case IT5711ARGBHeader3:
		return it5711MaskARGBHeader3, nil
	default:
		return 0, fmt.Errorf("unsupported IT5711 ARGB header 0x%02X", header)
	}
}

// BuildIT5711LEDCountReportBytes decodes the packed count fields in a 0x60
// report. This is provided for tests and diagnostics; it never accesses HID.
func BuildIT5711LEDCountReportBytes(codes [6]uint8) []byte {
	var out [3]byte
	out[0] = (codes[1] << 4) | codes[0]
	out[1] = (codes[3] << 4) | codes[2]
	out[2] = (codes[5] << 4) | codes[4]
	return out[:]
}

// ReadIT5711LEDBucket reports the actual capacity represented by a count code.
func ReadIT5711LEDBucket(code uint8) (int, error) {
	switch code {
	case 0:
		return 32, nil
	case 1:
		return 64, nil
	case 2:
		return 256, nil
	case 3:
		return 512, nil
	case 4:
		return 1024, nil
	default:
		return 0, fmt.Errorf("unknown IT5711 LED count code %d", code)
	}
}

// DecodeIT5711LEDCountFields decodes the three packed count bytes from report
// 0x60. This can be used to display capacity information without mutation.
func DecodeIT5711LEDCountFields(report []byte) ([6]uint8, error) {
	var codes [6]uint8
	if len(report) < 11 || report[0] != IT5711ReportID {
		return codes, fmt.Errorf("invalid IT5711 information report")
	}
	codes = [6]uint8{
		report[8] & 0x0F, report[8] >> 4,
		report[9] & 0x0F, report[9] >> 4,
		report[10] & 0x0F, report[10] >> 4,
	}
	for i, code := range codes {
		if code > 4 {
			return codes, fmt.Errorf("unknown IT5711 LED count code %d at index %d", code, i)
		}
	}
	return codes, nil
}

// ParseIT5711CountReport is a convenience for tests that validate packet
// encoding uses little-endian offsets and fixed 64-byte frames.
func ParseIT5711CountReport(report []byte) ([6]uint8, error) {
	var codes [6]uint8
	if len(report) < 5 || report[0] != IT5711ReportID || report[1] != it5711CmdSetLEDCounts {
		return codes, fmt.Errorf("not an IT5711 LED-count report")
	}
	codes[0] = report[2] & 0x0F
	codes[1] = report[2] >> 4
	codes[2] = report[3] & 0x0F
	codes[3] = report[3] >> 4
	codes[4] = report[4] & 0x0F
	codes[5] = report[4] >> 4
	return codes, nil
}

// DecodeIT5711Offset is used by tests to validate direct LED packets.
func DecodeIT5711Offset(report []byte) (uint16, error) {
	if len(report) != 64 || report[0] != IT5711ReportID {
		return 0, fmt.Errorf("invalid IT5711 ARGB report")
	}
	return binary.LittleEndian.Uint16(report[2:4]), nil
}


// BuildIT5711LEDCountStateReport writes an exact six-header count state. It is
// used only to restore the count codes observed before native sync was enabled.
func BuildIT5711LEDCountStateReport(codes [6]uint8) ([]byte, error) {
	for i, code := range codes {
		if code > 4 {
			return nil, fmt.Errorf("unknown current LED count code %d at index %d", code, i)
		}
	}
	report := make([]byte, 64)
	report[0] = IT5711ReportID
	report[1] = it5711CmdSetLEDCounts
	report[2] = (codes[1] << 4) | codes[0]
	report[3] = (codes[3] << 4) | codes[2]
	report[4] = (codes[5] << 4) | codes[4]
	return report, nil
}
