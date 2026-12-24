package rgb

import (
	"reflect"
	"testing"
)

func TestBuildIT5711LEDCountReportPreservesOtherHeaders(t *testing.T) {
	current := [6]uint8{1, 2, 0, 3, 1, 4}
	report, updated, changed, err := BuildIT5711LEDCountReport(current, 2, 100)
	if err != nil {
		t.Fatal(err)
	}
	want := [6]uint8{1, 2, 2, 3, 1, 4}
	if !changed || updated != want {
		t.Fatalf("updated=%v changed=%v, want %v true", updated, changed, want)
	}
	if len(report) != 64 || report[0] != 0xCC || report[1] != 0x34 {
		t.Fatalf("invalid count packet header/length: len=%d bytes=%v", len(report), report[:5])
	}
	if got, wantBytes := report[2:5], []byte{0x21, 0x32, 0x41}; !reflect.DeepEqual(got, wantBytes) {
		t.Fatalf("packed counts = % X, want % X", got, wantBytes)
	}
}

func TestBuildIT5711LEDCountReportNoopWhenBucketAlreadyMatches(t *testing.T) {
	current := [6]uint8{0, 1, 2, 3, 4, 0}
	report, updated, changed, err := BuildIT5711LEDCountReport(current, 0, 32)
	if err != nil {
		t.Fatal(err)
	}
	if changed || report != nil || updated != current {
		t.Fatalf("expected no-op; report=%v updated=%v changed=%v", report, updated, changed)
	}
}

func TestBuildIT5711LEDCountReportRejectsInvalidInput(t *testing.T) {
	cases := []struct {
		name string
		current [6]uint8
		index int
		count int
	}{
		{"invalid header index", [6]uint8{}, 3, 20},
		{"zero LEDs", [6]uint8{}, 0, 0},
		{"too many LEDs", [6]uint8{}, 0, 257},
		{"bad existing code", [6]uint8{0, 1, 2, 3, 4, 5}, 0, 12},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, _, err := BuildIT5711LEDCountReport(tc.current, tc.index, tc.count); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestBuildIT5711StripModeReport(t *testing.T) {
	report, err := BuildIT5711StripModeReport(0x0B)
	if err != nil {
		t.Fatal(err)
	}
	if len(report) != 64 || report[0] != 0xCC || report[1] != 0x32 || report[2] != 0x0B {
		t.Fatalf("unexpected mode report: % X", report[:5])
	}
	if _, err := BuildIT5711StripModeReport(0x04); err == nil {
		t.Fatal("unsupported mask bit should be rejected")
	}
}

func TestIT5711ARGBHeaderMask(t *testing.T) {
	cases := map[byte]byte{
		IT5711ARGBHeader1: 0x01,
		IT5711ARGBHeader2: 0x02,
		IT5711ARGBHeader3: 0x08,
	}
	for header, want := range cases {
		got, err := IT5711ARGBHeaderMask(header)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("header 0x%02X mask=0x%02X want 0x%02X", header, got, want)
		}
	}
}

func TestDecodeIT5711LEDCountFields(t *testing.T) {
	report := make([]byte, 64)
	report[0] = 0xCC
	report[8], report[9], report[10] = 0x10, 0x32, 0x04
	got, err := DecodeIT5711LEDCountFields(report)
	if err != nil {
		t.Fatal(err)
	}
	if got != [6]uint8{0, 1, 2, 3, 4, 0} {
		t.Fatalf("decoded count codes = %v", got)
	}
	if n, err := ReadIT5711LEDBucket(got[2]); err != nil || n != 256 {
		t.Fatalf("count bucket = %d, error=%v", n, err)
	}
}

func TestDecodeIT5711LEDCountFieldsRejectsBadCodes(t *testing.T) {
	report := make([]byte, 64)
	report[0] = 0xCC
	report[8] = 0x0F
	if _, err := DecodeIT5711LEDCountFields(report); err == nil {
		t.Fatal("expected invalid count-code error")
	}
}
