package rgb

import (
	"errors"
	"testing"
)

func TestPrepareNativeARGBReportsBuildsSelectedHeaderSequence(t *testing.T) {
	current := [6]uint8{0, 1, 1, 2, 3, 4}
	frames := []NativeARGBFrame{
		{Header: IT5711ARGBHeader1, LEDCount: 12, Color: [3]uint8{0x10, 0x20, 0x30}, ColorOrder: "RGB"},
		{Header: IT5711ARGBHeader3, LEDCount: 90, Color: [3]uint8{0xAA, 0xBB, 0xCC}, ColorOrder: "GRB"},
	}
	reports, updated, err := PrepareNativeARGBReports(frames, current)
	if err != nil {
		t.Fatal(err)
	}
	// Both selected headers change bucket 1 and 2, while every other code stays.
	if updated != [6]uint8{0, 1, 2, 2, 3, 4} {
		t.Fatalf("updated count codes = %v", updated)
	}
	if len(reports) != 8 {
		t.Fatalf("report count=%d, want count + mode + one D_LED1 packet + five D_LED3 packets", len(reports))
	}
	if reports[0][1] != 0x34 || reports[1][1] != 0x32 {
		t.Fatalf("first reports should configure counts then direct mode: %02X %02X", reports[0][1], reports[1][1])
	}
	// Only D_LED1 and D_LED3 bits are set; D_LED2 and internal bits stay clear.
	if reports[1][2] != 0x09 {
		t.Fatalf("direct-mode mask=0x%02X, want 0x09", reports[1][2])
	}
	if reports[2][1] != IT5711ARGBHeader1 || reports[3][1] != IT5711ARGBHeader3 || reports[7][1] != IT5711ARGBHeader3 {
		t.Fatalf("color packet order is wrong: %02X %02X ... %02X", reports[2][1], reports[3][1], reports[7][1])
	}
}

func TestPrepareNativeARGBReportsPreservesCountsWhenBucketsMatch(t *testing.T) {
	current := [6]uint8{0, 1, 2, 3, 4, 0}
	frames := []NativeARGBFrame{
		{Header: IT5711ARGBHeader1, LEDCount: 20, ColorOrder: "RGB"},
	}
	reports, updated, err := PrepareNativeARGBReports(frames, current)
	if err != nil {
		t.Fatal(err)
	}
	if updated != current {
		t.Fatalf("count codes changed unexpectedly: %v", updated)
	}
	if len(reports) != 3 || reports[0][1] != 0x32 {
		t.Fatalf("expected mode + two color reports for 20 LEDs, got %d reports", len(reports))
	}
}

func TestPrepareNativeARGBReportsRejectsBadCalibrationBeforeAnyIO(t *testing.T) {
	frames := []NativeARGBFrame{
		{Header: IT5711ARGBHeader2, LEDCount: 20, ColorOrder: "UNKNOWN"},
	}
	if _, _, err := PrepareNativeARGBReports(frames, [6]uint8{}); err == nil {
		t.Fatal("expected unknown calibration to be rejected")
	}
}

func TestPrepareNativeARGBRestoreReports(t *testing.T) {
	codes := [6]uint8{4, 3, 2, 1, 0, 4}
	reports, err := PrepareNativeARGBRestoreReports(codes)
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 2 || reports[0][1] != 0x34 || reports[1][1] != 0x32 || reports[1][2] != 0 {
		t.Fatalf("unexpected restore sequence: %v", reports)
	}
	decoded, err := ParseIT5711CountReport(reports[0])
	if err != nil {
		t.Fatal(err)
	}
	if decoded != codes {
		t.Fatalf("restore codes=%v, want %v", decoded, codes)
	}
}

func TestSendNativeFeatureReportsStopsOnFirstFailure(t *testing.T) {
	reports, _, err := PrepareNativeARGBReports([]NativeARGBFrame{
		{Header: IT5711ARGBHeader1, LEDCount: 1, ColorOrder: "RGB"},
	}, [6]uint8{})
	if err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("simulated HID write failure")
	sent := 0
	err = SendNativeFeatureReports(func([]byte) error {
		sent++
		return sentinel
	}, reports)
	if !errors.Is(err, sentinel) {
		t.Fatalf("error=%v, want wrapped send error", err)
	}
	if sent != 1 {
		t.Fatalf("sender called %d times after first failure", sent)
	}
}

func TestSendNativeFeatureReportsRejectsInvalidPacket(t *testing.T) {
	var captured [][]byte
	err := SendNativeFeatureReports(func(p []byte) error {
		captured = append(captured, append([]byte(nil), p...))
		return nil
	}, [][]byte{{0xCC, 0x32}})
	if err == nil {
		t.Fatal("expected invalid report to be rejected")
	}
	if len(captured) != 0 {
		t.Fatal("invalid report reached sender")
	}
}

func TestPrepareNativeARGBReportsRejectsDuplicateAndNoHeaders(t *testing.T) {
	frame := NativeARGBFrame{Header: IT5711ARGBHeader1, LEDCount: 1, ColorOrder: "RGB"}
	if _, _, err := PrepareNativeARGBReports(nil, [6]uint8{}); err == nil {
		t.Fatal("expected no-selection error")
	}
	if _, _, err := PrepareNativeARGBReports([]NativeARGBFrame{frame, frame}, [6]uint8{}); err == nil {
		t.Fatal("expected duplicate-header error")
	}
}


func TestSendNativeRestoreReportsAttemptsModeResetAfterCountFailure(t *testing.T) {
	reports, err := PrepareNativeARGBRestoreReports([6]uint8{1, 2, 3, 4, 0, 1})
	if err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("count restore failed")
	var sent []byte
	err = SendNativeRestoreReports(func(report []byte) error {
		sent = append(sent, report[1])
		if report[1] == 0x34 {
			return sentinel
		}
		return nil
	}, reports)
	if err == nil {
		t.Fatal("expected incomplete restore error")
	}
	if len(sent) != 2 || sent[0] != 0x34 || sent[1] != 0x32 {
		t.Fatalf("restore did not attempt both reports: % X", sent)
	}
}

func TestSendNativeRestoreReportsContinuesAfterInvalidReport(t *testing.T) {
	var sent int
	valid := make([]byte, 64)
	valid[0] = IT5711ReportID
	err := SendNativeRestoreReports(func([]byte) error {
		sent++
		return nil
	}, [][]byte{{0xCC}, valid})
	if err == nil {
		t.Fatal("expected invalid report error")
	}
	if sent != 1 {
		t.Fatalf("sender called %d times, want valid report attempted once", sent)
	}
}


func TestPrepareNativeARGBColorReportsOmitsModeAndCountCommands(t *testing.T) {
	frames := []NativeARGBFrame{
		{Header: IT5711ARGBHeader1, LEDCount: 20, Color: [3]uint8{1, 2, 3}, ColorOrder: "RGB"},
		{Header: IT5711ARGBHeader3, LEDCount: 45, Color: [3]uint8{4, 5, 6}, ColorOrder: "GRB"},
	}
	reports, err := PrepareNativeARGBColorReports(frames)
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 5 {
		t.Fatalf("color report count=%d, want 2 + 3 chunks", len(reports))
	}
	for _, report := range reports {
		if len(report) != 64 || report[0] != IT5711ReportID {
			t.Fatalf("invalid color report: %v", report)
		}
		if report[1] == 0x32 || report[1] == 0x34 {
			t.Fatalf("regular color update unexpectedly contains mode/count command 0x%02X", report[1])
		}
	}
	if reports[0][1] != IT5711ARGBHeader1 || reports[1][1] != IT5711ARGBHeader1 ||
		reports[2][1] != IT5711ARGBHeader3 || reports[4][1] != IT5711ARGBHeader3 {
		t.Fatalf("color reports were not grouped by selected headers")
	}
}

func TestPrepareNativeARGBColorReportsRejectsDuplicateHeaders(t *testing.T) {
	frame := NativeARGBFrame{Header: IT5711ARGBHeader1, LEDCount: 1, ColorOrder: "RGB"}
	if _, err := PrepareNativeARGBColorReports([]NativeARGBFrame{frame, frame}); err == nil {
		t.Fatal("expected duplicate header error")
	}
}
