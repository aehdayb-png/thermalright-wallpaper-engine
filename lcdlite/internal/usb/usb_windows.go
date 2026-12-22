//go:build windows

package usb

import (
	"errors"
	"fmt"
	"strings"
	"syscall"
	"unsafe"

	"lcdlite/internal/proto"
)

var (
	setupapi = syscall.NewLazyDLL("setupapi.dll")
	winusb   = syscall.NewLazyDLL("winusb.dll")

	pGetClassDevs     = setupapi.NewProc("SetupDiGetClassDevsW")
	pEnumDeviceInfo   = setupapi.NewProc("SetupDiEnumDeviceInfo")
	pGetInstanceID    = setupapi.NewProc("SetupDiGetDeviceInstanceIdW")
	pGetRegProperty   = setupapi.NewProc("SetupDiGetDeviceRegistryPropertyW")
	pOpenDevRegKey    = setupapi.NewProc("SetupDiOpenDevRegKey")
	pEnumIfaces       = setupapi.NewProc("SetupDiEnumDeviceInterfaces")
	pGetIfaceDetail   = setupapi.NewProc("SetupDiGetDeviceInterfaceDetailW")
	pDestroyInfoList  = setupapi.NewProc("SetupDiDestroyDeviceInfoList")
	pWinUsbInit       = winusb.NewProc("WinUsb_Initialize")
	pWinUsbFree       = winusb.NewProc("WinUsb_Free")
	pWinUsbQueryIface = winusb.NewProc("WinUsb_QueryInterfaceSettings")
	pWinUsbQueryPipe  = winusb.NewProc("WinUsb_QueryPipe")
	pWinUsbSetPolicy  = winusb.NewProc("WinUsb_SetPipePolicy")
	pWinUsbWritePipe  = winusb.NewProc("WinUsb_WritePipe")
	pWinUsbReadPipe   = winusb.NewProc("WinUsb_ReadPipe")
	pWinUsbResetPipe  = winusb.NewProc("WinUsb_ResetPipe")
	pWinUsbAbortPipe  = winusb.NewProc("WinUsb_AbortPipe")
	pWinUsbFlushPipe  = winusb.NewProc("WinUsb_FlushPipe")
)

const (
	digcfPresent        = 0x2
	digcfAllClasses     = 0x4
	spdrpService        = 0x4
	dicsFlagGlobal      = 0x1
	diregDev            = 0x1
	keyRead             = 0x20019
	pipeTransferTimeout = 0x03
	pipeAutoClearStall  = 0x02
)

type guid struct {
	D1 uint32
	D2 uint16
	D3 uint16
	D4 [8]byte
}

type devInfoData struct {
	cbSize    uint32
	classGUID guid
	devInst   uint32
	reserved  uintptr
}

type ifaceData struct {
	cbSize   uint32
	ifGUID   guid
	flags    uint32
	reserved uintptr
}

type pipeInfo struct {
	PipeType  int32
	PipeID    uint8
	MaxPacket uint16
	Interval  uint8
}

type ifaceDesc struct {
	Length, DescType, Number, Alt, NumEndpoints, Class, SubClass, Protocol, IfaceStr uint8
}

func parseGUID(s string) (guid, bool) {
	s = strings.Trim(s, "{} \x00")
	var g guid
	var d4a, d4b uint16
	var d4c [6]uint8
	n, _ := fmt.Sscanf(s, "%08x-%04x-%04x-%04x-%02x%02x%02x%02x%02x%02x",
		&g.D1, &g.D2, &g.D3, &d4a, &d4c[0], &d4c[1], &d4c[2], &d4c[3], &d4c[4], &d4c[5])
	_ = d4b
	if n != 10 {
		return g, false
	}
	g.D4[0], g.D4[1] = byte(d4a>>8), byte(d4a)
	copy(g.D4[2:], d4c[:])
	return g, true
}

func utf16At(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	u := unsafe.Slice((*uint16)(unsafe.Pointer(&b[0])), len(b)/2)
	return syscall.UTF16ToString(u)
}

func instanceID(set uintptr, d *devInfoData) string {
	buf := make([]uint16, 512)
	var need uint32
	r, _, _ := pGetInstanceID.Call(set, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&need)))
	if r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

func regString(set uintptr, d *devInfoData, prop uintptr) string {
	buf := make([]byte, 512)
	var typ, need uint32
	r, _, _ := pGetRegProperty.Call(set, uintptr(unsafe.Pointer(d)), prop, uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&need)))
	if r == 0 {
		return ""
	}
	return utf16At(buf)
}

// interfaceGUIDs reads both registry spellings used by WinUSB installations.
// Most MS OS descriptor examples use DeviceInterfaceGUIDs (REG_MULTI_SZ),
// but this display's Windows registration exposes DeviceInterfaceGUID (REG_SZ).
func interfaceGUIDs(set uintptr, d *devInfoData) []guid {
	h, _, _ := pOpenDevRegKey.Call(set, uintptr(unsafe.Pointer(d)), dicsFlagGlobal, 0, diregDev, keyRead)
	if h == ^uintptr(0) || h == 0 {
		return nil
	}
	defer syscall.RegCloseKey(syscall.Handle(h))
	var out []guid
	for _, valueName := range []string{"DeviceInterfaceGUIDs", "DeviceInterfaceGUID"} {
		name, _ := syscall.UTF16PtrFromString(valueName)
		var typ uint32
		buf := make([]byte, 4096)
		n := uint32(len(buf))
		if err := syscall.RegQueryValueEx(syscall.Handle(h), name, nil, &typ, &buf[0], &n); err != nil {
			continue
		}
		u := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[0])), int(n)/2)
		// REG_SZ contains one NUL-terminated GUID; REG_MULTI_SZ contains
		// multiple NUL-separated GUIDs. The same loop handles both.
		start := 0
		for i, c := range u {
			if c == 0 {
				if i > start {
					if g, ok := parseGUID(syscall.UTF16ToString(u[start:i])); ok {
						duplicate := false
						for _, old := range out {
							if old == g {
								duplicate = true
								break
							}
						}
						if !duplicate {
							out = append(out, g)
						}
					}
				}
				start = i + 1
			}
		}
	}
	return out
}

// deviceSymbolicName reads the already registered USB device-interface path.
// It is a useful fallback when SetupAPI interface enumeration misses a
// WinUSB device even though Windows has created its symbolic link.
func deviceSymbolicName(set uintptr, d *devInfoData) string {
	h, _, _ := pOpenDevRegKey.Call(set, uintptr(unsafe.Pointer(d)), dicsFlagGlobal, 0, diregDev, keyRead)
	if h == ^uintptr(0) || h == 0 {
		return ""
	}
	defer syscall.RegCloseKey(syscall.Handle(h))
	name, _ := syscall.UTF16PtrFromString("SymbolicName")
	var typ uint32
	buf := make([]byte, 2048)
	n := uint32(len(buf))
	if err := syscall.RegQueryValueEx(syscall.Handle(h), name, nil, &typ, &buf[0], &n); err != nil {
		return ""
	}
	value := utf16At(buf[:n])
	if strings.HasPrefix(value, `\??\`) {
		return `\\?\` + strings.TrimPrefix(value, `\??\`)
	}
	return value
}

// ifacePath finds the device-interface path for vid:pid under interface class g.
// It builds its own DIGCF_DEVICEINTERFACE set (the enumeration set used by List
// has no interfaces) and matches the path by VID/PID.
func ifacePath(g guid, vid, pid uint16) string {
	const digcfDeviceInterface = 0x10
	set, _, _ := pGetClassDevs.Call(uintptr(unsafe.Pointer(&g)), 0, 0, digcfPresent|digcfDeviceInterface)
	if set == ^uintptr(0) || set == 0 {
		return ""
	}
	defer pDestroyInfoList.Call(set)
	want := strings.ToLower(fmt.Sprintf("vid_%04x&pid_%04x", vid, pid))
	for i := 0; i < 256; i++ {
		var ifd ifaceData
		ifd.cbSize = uint32(unsafe.Sizeof(ifd))
		r, _, _ := pEnumIfaces.Call(set, 0, uintptr(unsafe.Pointer(&g)), uintptr(i), uintptr(unsafe.Pointer(&ifd)))
		if r == 0 {
			break
		}
		var need uint32
		pGetIfaceDetail.Call(set, uintptr(unsafe.Pointer(&ifd)), 0, 0, uintptr(unsafe.Pointer(&need)), 0)
		if need < 8 {
			continue
		}
		raw := make([]uint64, (need+7)/8)
		b := unsafe.Slice((*byte)(unsafe.Pointer(&raw[0])), need)
		if unsafe.Sizeof(uintptr(0)) == 8 {
			*(*uint32)(unsafe.Pointer(&b[0])) = 8
		} else {
			*(*uint32)(unsafe.Pointer(&b[0])) = 6
		}
		r, _, _ = pGetIfaceDetail.Call(set, uintptr(unsafe.Pointer(&ifd)), uintptr(unsafe.Pointer(&b[0])), uintptr(need), uintptr(unsafe.Pointer(&need)), 0)
		if r == 0 {
			continue
		}
		path := utf16At(b[4:])
		if strings.Contains(strings.ToLower(path), want) {
			return path
		}
	}
	return ""
}

// GUID_DEVINTERFACE_USB_DEVICE: every USB device exposes it, and for a
// WinUSB-bound device the path works with WinUsb_Initialize.
var guidUSBDevice = guid{0xA5DCBF10, 0x6530, 0x11D2, [8]byte{0x90, 0x1F, 0x00, 0xC0, 0x4F, 0xB9, 0x51, 0xED}}

func parseVIDPID(id string) (uint16, uint16, bool) {
	up := strings.ToUpper(id)
	i := strings.Index(up, "VID_")
	j := strings.Index(up, "PID_")
	if i < 0 || j < 0 || len(up) < j+8 {
		return 0, 0, false
	}
	var v, p uint16
	if _, err := fmt.Sscanf(up[i+4:i+8], "%04X", &v); err != nil {
		return 0, 0, false
	}
	if _, err := fmt.Sscanf(up[j+4:j+8], "%04X", &p); err != nil {
		return 0, 0, false
	}
	return v, p, true
}

// List returns every known Thermalright LCD currently present.
func List() ([]Candidate, error) {
	usbStr, _ := syscall.UTF16PtrFromString("USB")
	set, _, e := pGetClassDevs.Call(0, uintptr(unsafe.Pointer(usbStr)), 0, digcfPresent|digcfAllClasses)
	if set == ^uintptr(0) {
		return nil, fmt.Errorf("SetupDiGetClassDevs: %v", e)
	}
	defer pDestroyInfoList.Call(set)
	var out []Candidate
	for i := 0; ; i++ {
		var d devInfoData
		d.cbSize = uint32(unsafe.Sizeof(d))
		r, _, _ := pEnumDeviceInfo.Call(set, uintptr(i), uintptr(unsafe.Pointer(&d)))
		if r == 0 {
			break
		}
		id := instanceID(set, &d)
		vid, pid, ok := parseVIDPID(id)
		if !ok {
			continue
		}
		kind := ""
		for _, k := range Known {
			if k.VID == vid && k.PID == pid {
				kind = k.Name
			}
		}
		if kind == "" {
			continue
		}
		c := Candidate{VID: vid, PID: pid, Kind: kind, InstanceID: id, Driver: regString(set, &d, spdrpService)}
		for _, g := range append(interfaceGUIDs(set, &d), guidUSBDevice) {
			if p := ifacePath(g, vid, pid); p != "" {
				c.Path = p
				break
			}
		}
		// Last-resort path: Windows has already published this symbolic link
		// in Device Parameters (the same value visible in the user's registry output).
		if c.Path == "" {
			c.Path = deviceSymbolicName(set, &d)
		}
		out = append(out, c)
	}
	return out, nil
}

type winTransport struct {
	file  syscall.Handle
	iface uintptr
	desc  string
}

// Open opens the first present device with this VID:PID through WinUSB.
func Open(vid, pid uint16) (proto.Transport, error) {
	list, err := List()
	if err != nil {
		return nil, err
	}
	var found *Candidate
	for i := range list {
		if list[i].VID == vid && list[i].PID == pid {
			found = &list[i]
			break
		}
	}
	if found == nil {
		return nil, ErrNoDevice
	}
	if found.Path == "" {
		return nil, fmt.Errorf("device %04X:%04X present but has no WinUSB interface (driver=%q). "+
			"Bind it to WinUSB (the original TRCC setup or Zadig can do that)", vid, pid, found.Driver)
	}
	p, _ := syscall.UTF16PtrFromString(found.Path)
	const fileFlagOverlapped = 0x40000000
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL|fileFlagOverlapped, 0)
	if err != nil {
		return nil, fmt.Errorf("CreateFile: %w (is the original TRCC still running? close it first)", err)
	}
	var iface uintptr
	r, _, e := pWinUsbInit.Call(uintptr(h), uintptr(unsafe.Pointer(&iface)))
	if r == 0 {
		syscall.CloseHandle(h)
		return nil, fmt.Errorf("WinUsb_Initialize: %v (driver=%q; needs WinUSB)", e, found.Driver)
	}
	t := &winTransport{file: h, iface: iface}
	var desc ifaceDesc
	pWinUsbQueryIface.Call(iface, 0, uintptr(unsafe.Pointer(&desc)))
	haveOut, haveIn := false, false
	var pipes []string
	for i := 0; i < int(desc.NumEndpoints); i++ {
		var pi pipeInfo
		if r, _, _ := pWinUsbQueryPipe.Call(iface, 0, uintptr(i), uintptr(unsafe.Pointer(&pi))); r != 0 {
			pipes = append(pipes, fmt.Sprintf("0x%02X(type%d,%dB)", pi.PipeID, pi.PipeType, pi.MaxPacket))
			if pi.PipeID == proto.EPOut {
				haveOut = true
			}
			if pi.PipeID == proto.EPIn {
				haveIn = true
			}
		}
	}
	t.desc = fmt.Sprintf("WinUSB %04X:%04X class=%d endpoints=%s", vid, pid, desc.Class, strings.Join(pipes, " "))
	if !haveOut || !haveIn {
		t.Close()
		return nil, fmt.Errorf("endpoints 0x01/0x81 not found (%s)", t.desc)
	}
	setTimeout := func(ep byte, ms uint32) {
		pWinUsbSetPolicy.Call(iface, uintptr(ep), pipeTransferTimeout, 4, uintptr(unsafe.Pointer(&ms)))
	}
	setTimeout(proto.EPOut, 2000)
	setTimeout(proto.EPIn, 1500)
	one := uint32(1)
	pWinUsbSetPolicy.Call(iface, uintptr(proto.EPOut), pipeAutoClearStall, 1, uintptr(unsafe.Pointer(&one)))
	pWinUsbSetPolicy.Call(iface, uintptr(proto.EPIn), pipeAutoClearStall, 1, uintptr(unsafe.Pointer(&one)))
	// start from a clean state, e.g. after the original software was killed mid-frame
	for _, ep := range []byte{proto.EPOut, proto.EPIn} {
		pWinUsbAbortPipe.Call(iface, uintptr(ep))
		pWinUsbFlushPipe.Call(iface, uintptr(ep))
		pWinUsbResetPipe.Call(iface, uintptr(ep))
	}
	return t, nil
}

func (t *winTransport) Describe() string { return t.desc }

func (t *winTransport) Write(p []byte) error {
	var done uint32
	r, _, e := pWinUsbWritePipe.Call(t.iface, uintptr(proto.EPOut), uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)), uintptr(unsafe.Pointer(&done)), 0)
	if r == 0 {
		return fmt.Errorf("WinUsb_WritePipe: %v", e)
	}
	if int(done) != len(p) {
		return fmt.Errorf("short write %d/%d", done, len(p))
	}
	return nil
}

func (t *winTransport) WriteZLP() error {
	var dummy byte
	var done uint32
	r, _, e := pWinUsbWritePipe.Call(t.iface, uintptr(proto.EPOut), uintptr(unsafe.Pointer(&dummy)), 0, uintptr(unsafe.Pointer(&done)), 0)
	if r == 0 {
		return fmt.Errorf("zero-length write: %v", e)
	}
	return nil
}

func (t *winTransport) Read(p []byte) (int, error) {
	var got uint32
	r, _, e := pWinUsbReadPipe.Call(t.iface, uintptr(proto.EPIn), uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)), uintptr(unsafe.Pointer(&got)), 0)
	if r == 0 {
		return 0, fmt.Errorf("WinUsb_ReadPipe: %v", e)
	}
	return int(got), nil
}

func (t *winTransport) Close() error {
	if t.iface != 0 {
		pWinUsbFree.Call(t.iface)
		t.iface = 0
	}
	if t.file != 0 {
		syscall.CloseHandle(t.file)
		t.file = 0
	}
	return nil
}

var _ = errors.New
