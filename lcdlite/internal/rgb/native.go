package rgb

import "errors"

const (
	GigabyteRGBVendorID  uint16 = 0x048D
	GigabyteRGBProductID uint16 = 0x5711
	GigabyteRGBUsagePage uint16 = 0xFF89
	GigabyteRGBUsage     uint16 = 0x00CC
)

// NativeController describes a supported motherboard RGB HID interface.
// Discovery is read-only: it does not send feature reports or change lighting.
type NativeController struct {
	Name                string `json:"name"`
	Vendor              string `json:"vendor"`
	VID                 uint16 `json:"vid"`
	PID                 uint16 `json:"pid"`
	UsagePage           uint16 `json:"usagePage"`
	Usage               uint16 `json:"usage"`
	FeatureReportBytes  uint16 `json:"featureReportBytes"`
	path                string
}

var ErrNativeRGBUnsupported = errors.New("native RGB discovery is only available on Windows")

func isGigabyteRGBInterface(vid, pid, usagePage, usage uint16) bool {
	return vid == GigabyteRGBVendorID && pid == GigabyteRGBProductID &&
		usagePage == GigabyteRGBUsagePage && usage == GigabyteRGBUsage
}
