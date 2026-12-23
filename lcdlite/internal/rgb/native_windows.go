//go:build windows

package rgb

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	nativeSetupAPI = syscall.NewLazyDLL("setupapi.dll")
	nativeHID      = syscall.NewLazyDLL("hid.dll")
	nativeKernel32 = syscall.NewLazyDLL("kernel32.dll")

	pNativeGetClassDevs = nativeSetupAPI.NewProc("SetupDiGetClassDevsW")
	pNativeEnumIfaces   = nativeSetupAPI.NewProc("SetupDiEnumDeviceInterfaces")
	pNativeGetDetail    = nativeSetupAPI.NewProc("SetupDiGetDeviceInterfaceDetailW")
	pNativeDestroySet   = nativeSetupAPI.NewProc("SetupDiDestroyDeviceInfoList")
	pNativeGetHIDGuid   = nativeHID.NewProc("HidD_GetHidGuid")
	pNativeGetAttrs     = nativeHID.NewProc("HidD_GetAttributes")
	pNativeGetPrep      = nativeHID.NewProc("HidD_GetPreparsedData")
	pNativeFreePrep     = nativeHID.NewProc("HidD_FreePreparsedData")
	pNativeGetCaps      = nativeHID.NewProc("HidP_GetCaps")
	pNativeCreateFile   = nativeKernel32.NewProc("CreateFileW")
	pNativeCloseHandle  = nativeKernel32.NewProc("CloseHandle")
)

const (
	nativeDIGCFPresent         = 0x00000002
	nativeDIGCFDeviceInterface = 0x00000010
	nativeOpenExisting         = 3
	nativeFileAttributeNormal  = 0x00000080
	nativeShareRead            = 0x00000001
	nativeShareWrite           = 0x00000002
)

type nativeGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type nativeInterfaceData struct {
	Size      uint32
	ClassGUID nativeGUID
	Flags     uint32
	Reserved  uintptr
}

type nativeHIDAttributes struct {
	Size         uint32
	VendorID     uint16
	ProductID    uint16
	VersionNumber uint16
}

// HIDP_CAPS is the fixed 64-byte structure returned by HidP_GetCaps.
type nativeHIDCaps struct {
	Usage                     uint16
	UsagePage                 uint16
	InputReportByteLength     uint16
	OutputReportByteLength    uint16
	FeatureReportByteLength   uint16
	Reserved                  [17]uint16
	NumberLinkCollectionNodes uint16
	NumberInputButtonCaps     uint16
	NumberInputValueCaps      uint16
	NumberInputDataIndices    uint16
	NumberOutputButtonCaps    uint16
	NumberOutputValueCaps     uint16
	NumberOutputDataIndices   uint16
	NumberFeatureButtonCaps   uint16
	NumberFeatureValueCaps    uint16
	NumberFeatureDataIndices  uint16
}

// DiscoverNative enumerates HID interfaces and identifies the exact Gigabyte
// IT5711 interface used by supported B850 AORUS boards. It opens handles with
// zero desired access and performs metadata queries only; no LED data is sent.
func DiscoverNative() ([]NativeController, error) {
	var class nativeGUID
	pNativeGetHIDGuid.Call(uintptr(unsafe.Pointer(&class)))
	set, _, callErr := pNativeGetClassDevs.Call(
		uintptr(unsafe.Pointer(&class)), 0, 0,
		nativeDIGCFPresent|nativeDIGCFDeviceInterface,
	)
	if set == ^uintptr(0) {
		return nil, fmt.Errorf("enumerate HID interfaces: %w", callErr)
	}
	defer pNativeDestroySet.Call(set)

	var found []NativeController
	for index := uint32(0); index < 4096; index++ {
		var iface nativeInterfaceData
		iface.Size = uint32(unsafe.Sizeof(iface))
		ok, _, _ := pNativeEnumIfaces.Call(
			set, 0, uintptr(unsafe.Pointer(&class)), uintptr(index),
			uintptr(unsafe.Pointer(&iface)),
		)
		if ok == 0 {
			break
		}

		var required uint32
		pNativeGetDetail.Call(set, uintptr(unsafe.Pointer(&iface)), 0, 0,
			uintptr(unsafe.Pointer(&required)), 0)
		if required < 8 || required > 1<<20 {
			continue
		}
		detail := make([]byte, required)
		if unsafe.Sizeof(uintptr(0)) == 8 {
			*(*uint32)(unsafe.Pointer(&detail[0])) = 8
		} else {
			*(*uint32)(unsafe.Pointer(&detail[0])) = 6
		}
		ok, _, _ = pNativeGetDetail.Call(
			set, uintptr(unsafe.Pointer(&iface)),
			uintptr(unsafe.Pointer(&detail[0])), uintptr(required),
			uintptr(unsafe.Pointer(&required)), 0,
		)
		if ok == 0 {
			continue
		}
		path := syscall.UTF16ToString(unsafe.Slice(
			(*uint16)(unsafe.Pointer(&detail[4])), (len(detail)-4)/2,
		))
		pathPtr, err := syscall.UTF16PtrFromString(path)
		if err != nil {
			continue
		}
		handle, _, _ := pNativeCreateFile.Call(
			uintptr(unsafe.Pointer(pathPtr)), 0,
			nativeShareRead|nativeShareWrite, 0,
			nativeOpenExisting, nativeFileAttributeNormal, 0,
		)
		if handle == ^uintptr(0) {
			continue
		}

		var attrs nativeHIDAttributes
		attrs.Size = uint32(unsafe.Sizeof(attrs))
		gotAttrs, _, _ := pNativeGetAttrs.Call(handle, uintptr(unsafe.Pointer(&attrs)))
		if gotAttrs == 0 || attrs.VendorID != GigabyteRGBVendorID || attrs.ProductID != GigabyteRGBProductID {
			pNativeCloseHandle.Call(handle)
			continue
		}

		var preparsed uintptr
		gotPrep, _, _ := pNativeGetPrep.Call(handle, uintptr(unsafe.Pointer(&preparsed)))
		if gotPrep == 0 || preparsed == 0 {
			pNativeCloseHandle.Call(handle)
			continue
		}
		var caps nativeHIDCaps
		status, _, _ := pNativeGetCaps.Call(preparsed, uintptr(unsafe.Pointer(&caps)))
		pNativeFreePrep.Call(preparsed)
		pNativeCloseHandle.Call(handle)
		// HidP_GetCaps returns HIDP_STATUS_SUCCESS (0x00110000), not BOOL.
		if uint32(status) != 0x00110000 {
			continue
		}
		if !isGigabyteRGBInterface(attrs.VendorID, attrs.ProductID, caps.UsagePage, caps.Usage) {
			continue
		}

		found = append(found, NativeController{
			Name:               "Gigabyte motherboard RGB controller",
			Vendor:             "GIGABYTE",
			VID:                attrs.VendorID,
			PID:                attrs.ProductID,
			UsagePage:          caps.UsagePage,
			Usage:              caps.Usage,
			FeatureReportBytes: caps.FeatureReportByteLength,
			path:               path,
		})
	}
	return found, nil
}
