//go:build windows

package rgb

import (
	"encoding/binary"
	"strings"
	"syscall"
	"unicode/utf16"
)

const (
	nativeRegistryBIOSPath = `HARDWARE\DESCRIPTION\System\BIOS`
	nativeHKEYLocalMachine = syscall.Handle(0x80000002)
	nativeKeyRead          = 0x20019
	nativeRegSZ             = 1
	nativeRegExpandSZ       = 2
)

// nativeSystemBoardIdentity reads the SMBIOS baseboard strings Windows
// exposes in the BIOS registry key. It is read-only and needs no elevation.
func nativeSystemBoardIdentity() (manufacturer, product string) {
	path, err := syscall.UTF16PtrFromString(nativeRegistryBIOSPath)
	if err != nil {
		return "", ""
	}
	var key syscall.Handle
	if err := syscall.RegOpenKeyEx(nativeHKEYLocalMachine, path, 0, nativeKeyRead, &key); err != nil {
		return "", ""
	}
	defer syscall.RegCloseKey(key)
	return nativeRegistryString(key, "BaseBoardManufacturer"),
		nativeRegistryString(key, "BaseBoardProduct")
}

func nativeRegistryString(key syscall.Handle, valueName string) string {
	name, err := syscall.UTF16PtrFromString(valueName)
	if err != nil {
		return ""
	}
	var valueType uint32
	var size uint32
	err = syscall.RegQueryValueEx(key, name, nil, &valueType, nil, &size)
	if size < 2 || size > 4096 || (err != nil && size == 0) {
		return ""
	}
	if valueType != nativeRegSZ && valueType != nativeRegExpandSZ {
		return ""
	}
	data := make([]byte, size)
	if err := syscall.RegQueryValueEx(key, name, nil, &valueType, &data[0], &size); err != nil {
		return ""
	}
	if size > uint32(len(data)) {
		return ""
	}
	words := make([]uint16, size/2)
	for i := range words {
		words[i] = binary.LittleEndian.Uint16(data[i*2 : i*2+2])
	}
	return strings.TrimSpace(strings.TrimRight(string(utf16.Decode(words)), "\x00"))
}
