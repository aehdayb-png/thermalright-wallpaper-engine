package rgb

import (
	"encoding/binary"
	"testing"
)

func TestParseNativeHardwareInfo(t *testing.T) {
	report := make([]byte, 64)
	report[0] = 0xCC
	binary.LittleEndian.PutUint32(report[4:8], 0x04030201)
	report[2] = 0
	report[3] = 1
	report[8] = 0x10
	report[9] = 0x32
	report[10] = 0x04
	report[11] = 1
	copy(report[12:40], "B850 AORUS ELITE WIFI7 ICE")
	binary.LittleEndian.PutUint32(report[44:48], 0x00000102) // RGB
	binary.LittleEndian.PutUint32(report[48:52], 0x00020100) // BGR
	binary.LittleEndian.PutUint32(report[56:60], GigabyteIT5711ChipID)

	calibration := make([]byte, 64)
	calibration[0] = 0xCC
	binary.LittleEndian.PutUint32(calibration[4:8], 0x00000102) // RGB
	binary.LittleEndian.PutUint32(calibration[8:12], 0x00010002) // GRB

	got, err := ParseNativeHardwareInfo(report, calibration, 64)
	if err != nil {
		t.Fatal(err)
	}
	if got.BoardName != "GIGABYTE B850 AORUS ELITE WIFI7 ICE" {
		t.Fatalf("board name = %q", got.BoardName)
	}
	if got.FirmwareVersion != "1.2.3.4" {
		t.Fatalf("firmware = %q", got.FirmwareVersion)
	}
	if !got.StripDetected || got.SupportFlags != 1 || got.ChipID != GigabyteIT5711ChipID {
		t.Fatalf("unexpected controller info: %+v", got)
	}
	if got.ARGBCountCodes != [6]uint8{0, 1, 2, 3, 4, 0} {
		t.Fatalf("count codes = %v", got.ARGBCountCodes)
	}
	if got.ARGBColorOrders != [4]string{"RGB", "BGR", "RGB", "GRB"} {
		t.Fatalf("ARGB color orders = %v", got.ARGBColorOrders)
	}
	if !got.CalibrationAvailable || got.FeatureReportBytes != 64 {
		t.Fatalf("calibration/feature report info = %+v", got)
	}
}

func TestParseNativeHardwareInfoRejectsInvalidReports(t *testing.T) {
	if _, err := ParseNativeHardwareInfo(make([]byte, 63), nil, 64); err == nil {
		t.Fatal("expected short report error")
	}
	report := make([]byte, 64)
	report[0] = 0x01
	if _, err := ParseNativeHardwareInfo(report, nil, 64); err == nil {
		t.Fatal("expected invalid report ID error")
	}
}

func TestParseNativeHardwareInfoMarksMissingCalibration(t *testing.T) {
	report := make([]byte, 64)
	report[0] = 0xCC
	got, err := ParseNativeHardwareInfo(report, nil, 64)
	if err != nil {
		t.Fatal(err)
	}
	if got.CalibrationAvailable || got.ARGBColorOrders[2] != "UNKNOWN" {
		t.Fatalf("missing calibration was not marked unknown: %+v", got)
	}
}


func TestIdentifyNativeBoardWithSystemSMBIOSIdentity(t *testing.T) {
	got := identifyNativeBoardWithSystem(
		GigabyteIT5711ChipID,
		"IT5711-GIGABYTE",
		"Gigabyte Technology Co., Ltd.",
		"B850 AORUS ELITE WIFI7 ICE",
	)
	if got != "GIGABYTE B850 AORUS ELITE WIFI7 ICE" {
		t.Fatalf("board identity = %q", got)
	}
}

func TestIdentifyNativeBoardDoesNotTrustIT5711ChipAlone(t *testing.T) {
	cases := []struct {
		name, manufacturer, product string
		chip uint32
	}{
		{name: "unknown board", manufacturer: "Gigabyte", product: "B850 EAGLE ICE", chip: GigabyteIT5711ChipID},
		{name: "wrong manufacturer", manufacturer: "ASUS", product: "B850 AORUS ELITE WIFI7 ICE", chip: GigabyteIT5711ChipID},
		{name: "wrong controller", manufacturer: "Gigabyte", product: "B850 AORUS ELITE WIFI7 ICE", chip: 0x094001DF},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := identifyNativeBoardWithSystem(tc.chip, "IT5711-GIGABYTE", tc.manufacturer, tc.product)
			if got == "GIGABYTE B850 AORUS ELITE WIFI7 ICE" {
				t.Fatalf("unsupported identity was accepted: %+v", tc)
			}
		})
	}
}

func TestIdentifyNativeBoardFromControllerProductString(t *testing.T) {
	got := identifyNativeBoard(GigabyteIT5711ChipID, "B850 AORUS ELITE WIFI7 ICE")
	if got != "GIGABYTE B850 AORUS ELITE WIFI7 ICE" {
		t.Fatalf("board identity = %q", got)
	}
}
