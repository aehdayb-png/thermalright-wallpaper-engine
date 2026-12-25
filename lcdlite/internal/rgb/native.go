package rgb

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

const (
	GigabyteRGBVendorID  uint16 = 0x048D
	GigabyteRGBProductID uint16 = 0x5711
	GigabyteRGBUsagePage uint16 = 0xFF89
	GigabyteRGBUsage     uint16 = 0x00CC

	// GigabyteIT5711ChipID is reported by the IT5711 controller.
	GigabyteIT5711ChipID uint32 = 0x5711C000
)

// NativeController describes a supported motherboard RGB HID interface.
// Discovery is read-only: it does not send feature reports or change lighting.
type NativeController struct {
	Name               string `json:"name"`
	Vendor             string `json:"vendor"`
	VID                uint16 `json:"vid"`
	PID                uint16 `json:"pid"`
	UsagePage          uint16 `json:"usagePage"`
	Usage              uint16 `json:"usage"`
	FeatureReportBytes uint16 `json:"featureReportBytes"`
	path               string
}

// NativeHardwareInfo is returned by the explicit IT5711 controller information
// probe. It describes firmware and ARGB calibration; it contains no LED output.
type NativeHardwareInfo struct {
	BoardName               string    `json:"boardName"`
	ProductName             string    `json:"productName"`
	SystemBoardManufacturer string    `json:"systemBoardManufacturer"`
	SystemBoardProduct      string    `json:"systemBoardProduct"`
	FirmwareVersion         string    `json:"firmwareVersion"`
	FirmwareID           uint8     `json:"firmwareId"`
	DeviceNumber         uint8     `json:"deviceNumber"`
	StripDetected        bool      `json:"stripDetected"`
	SupportFlags         uint8     `json:"supportFlags"`
	ChipID               uint32    `json:"chipId"`
	ARGBCountCodes       [6]uint8  `json:"argbCountCodes"`
	ARGBColorOrders      [4]string `json:"argbColorOrders"`
	CalibrationAvailable bool      `json:"calibrationAvailable"`
	FeatureReportBytes   uint16    `json:"featureReportBytes"`
}

// NativeARGBFrame represents one selected, calibrated motherboard ARGB header.
type NativeARGBFrame struct {
	Header     byte
	LEDCount   int
	Color      [3]uint8
	ColorOrder string
}

var ErrNativeRGBUnsupported = errors.New("native RGB discovery is only available on Windows")

func isGigabyteRGBInterface(vid, pid, usagePage, usage uint16) bool {
	return vid == GigabyteRGBVendorID && pid == GigabyteRGBProductID &&
		usagePage == GigabyteRGBUsagePage && usage == GigabyteRGBUsage
}

func ParseNativeHardwareInfo(report, calibration []byte, featureReportBytes uint16) (NativeHardwareInfo, error) {
	var info NativeHardwareInfo
	if len(report) < 64 {
		return info, fmt.Errorf("controller information report is %d bytes; expected 64", len(report))
	}
	if report[0] != 0xCC {
		return info, fmt.Errorf("unexpected controller report ID 0x%02X", report[0])
	}
	firmware := binary.LittleEndian.Uint32(report[4:8])
	info.FirmwareVersion = fmt.Sprintf("%d.%d.%d.%d",
		firmware&0xFF, (firmware>>8)&0xFF, (firmware>>16)&0xFF, (firmware>>24)&0xFF)
	info.FirmwareID = uint8(firmware >> 24)
	info.DeviceNumber = report[2]
	info.StripDetected = report[3] == 1
	info.SupportFlags = report[11]
	info.ProductName = strings.TrimRight(string(report[12:40]), "\x00")
	info.ChipID = binary.LittleEndian.Uint32(report[56:60])
	info.FeatureReportBytes = featureReportBytes
	info.ARGBCountCodes = [6]uint8{
		report[8] & 0x0F, report[8] >> 4,
		report[9] & 0x0F, report[9] >> 4,
		report[10] & 0x0F, report[10] >> 4,
	}
	info.ARGBColorOrders = [4]string{
		decodeNativeColorOrder(binary.LittleEndian.Uint32(report[44:48])),
		decodeNativeColorOrder(binary.LittleEndian.Uint32(report[48:52])),
		"UNKNOWN", "UNKNOWN",
	}
	info.BoardName = identifyNativeBoard(info.ChipID, info.ProductName)
	if len(calibration) >= 20 && calibration[0] == 0xCC {
		info.CalibrationAvailable = true
		info.ARGBColorOrders[2] = decodeNativeColorOrder(binary.LittleEndian.Uint32(calibration[4:8]))
		info.ARGBColorOrders[3] = decodeNativeColorOrder(binary.LittleEndian.Uint32(calibration[8:12]))
	}
	return info, nil
}

func identifyNativeBoard(chipID uint32, productName string) string {
	return identifyNativeBoardWithSystem(chipID, productName, "", "")
}

// identifyNativeBoardWithSystem requires both the IT5711 controller and an
// exact baseboard identity. The controller chip alone is not sufficient:
// multiple Gigabyte boards use this controller.
func identifyNativeBoardWithSystem(chipID uint32, productName, systemManufacturer, systemProduct string) string {
	if chipID != GigabyteIT5711ChipID {
		return "Unknown Gigabyte IT5711 board"
	}
	if isB850AorusEliteWiFi7ICE(productName) {
		return "GIGABYTE B850 AORUS ELITE WIFI7 ICE"
	}
	if strings.Contains(strings.ToUpper(systemManufacturer), "GIGABYTE") &&
		isB850AorusEliteWiFi7ICE(systemProduct) {
		return "GIGABYTE B850 AORUS ELITE WIFI7 ICE"
	}
	return "Unknown Gigabyte IT5711 board"
}

func isB850AorusEliteWiFi7ICE(value string) bool {
	name := strings.ToUpper(strings.TrimSpace(value))
	return strings.Contains(name, "B850") &&
		strings.Contains(name, "AORUS") &&
		strings.Contains(name, "ELITE") &&
		strings.Contains(name, "WIFI7") &&
		strings.Contains(name, "ICE")
}

func decodeNativeColorOrder(value uint32) string {
	if value == 0 {
		return "OFF"
	}
	blue, green := uint8(value), uint8(value>>8)
	red, reserved := uint8(value>>16), uint8(value>>24)
	if reserved != 0 || red >= 3 || green >= 3 || blue >= 3 ||
		red == green || red == blue || green == blue {
		return "UNKNOWN"
	}
	var order [3]byte
	order[red], order[green], order[blue] = 'R', 'G', 'B'
	return string(order[:])
}
