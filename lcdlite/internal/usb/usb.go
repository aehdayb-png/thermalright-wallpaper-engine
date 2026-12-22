// Package usb opens the LCD's bulk pipes. On Windows it talks to WinUSB
// directly through winusb.dll/setupapi.dll (no libusb, no extra DLLs).
package usb

import "errors"

// Known VID:PID pairs TRCC supports (from USBLCDNEW.dll). Only 87AD:70DB is
// driven by this program; the rest are detected so the diagnostics can say so.
var Known = []struct {
	VID, PID uint16
	Name     string
}{
	{0x87AD, 0x70DB, "bulk (supported)"},
	{0x0416, 0x5302, "HID/LCD type 2 (not supported yet)"},
	{0x0416, 0x5406, "F5 bulk (not supported yet)"},
	{0x0416, 0x5408, "LY bulk (not supported yet)"},
	{0x0416, 0x5409, "LY bulk (not supported yet)"},
	{0x0402, 0x3922, "SCSI mass-storage (not supported yet)"},
}

// Candidate is one matching device found on the bus.
type Candidate struct {
	VID, PID   uint16
	Kind       string
	InstanceID string
	Driver     string // Windows service bound to the device (WinUSB, libusb0, ...)
	Path       string // device interface path, empty if none
}

var ErrNoDevice = errors.New("no supported LCD found on USB")
var ErrUnsupportedOS = errors.New("USB access is only implemented for Windows (use --simulate elsewhere)")
