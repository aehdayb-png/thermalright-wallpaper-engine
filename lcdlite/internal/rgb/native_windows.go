//go:build windows

package rgb

import (
	"fmt"
	"syscall"
	"time"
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
	pNativeSetFeature   = nativeHID.NewProc("HidD_SetFeature")
	pNativeGetFeature   = nativeHID.NewProc("HidD_GetFeature")
	pNativeCreateFile   = nativeKernel32.NewProc("CreateFileW")
	pNativeCloseHandle  = nativeKernel32.NewProc("CloseHandle")
)

const (
	nativeDIGCFPresent         = 0x00000002
	nativeDIGCFDeviceInterface = 0x00000010
	nativeOpenExisting         = 3
	nativeGenericRead           = 0x80000000
	nativeGenericWrite          = 0x40000000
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


// ProbeNative performs an explicit IT5711 information query. The only
// feature commands sent are 0x60 (controller information) and 0x61
// (ARGB calibration). It does not send LED colors, effects, reset, or save
// commands. This function is never called from application startup.
func ProbeNative(controller NativeController) (NativeHardwareInfo, error) {
	var info NativeHardwareInfo
	if controller.path == "" {
		return info, fmt.Errorf("controller path is unavailable; run discovery again")
	}
	if controller.FeatureReportBytes < 64 {
		return info, fmt.Errorf("controller feature report is %d bytes; need at least 64", controller.FeatureReportBytes)
	}

	pathPtr, err := syscall.UTF16PtrFromString(controller.path)
	if err != nil {
		return info, fmt.Errorf("encode controller path: %w", err)
	}
	handle, _, callErr := pNativeCreateFile.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		nativeGenericRead|nativeGenericWrite,
		nativeShareRead|nativeShareWrite,
		0,
		nativeOpenExisting,
		nativeFileAttributeNormal,
		0,
	)
	if handle == ^uintptr(0) {
		return info, nativeProbeCallError("open controller for information query", callErr)
	}
	defer pNativeCloseHandle.Call(handle)

	report, err := readNativeInfoReport(handle, 0x60)
	if err != nil {
		return info, err
	}

	calibration, calErr := readNativeInfoReport(handle, 0x61)
	if calErr != nil {
		// Keep valid base information, but leave calibration unknown. The
		// future color writer must refuse to operate without known calibration.
		calibration = nil
	}
	info, err = ParseNativeHardwareInfo(report, calibration, controller.FeatureReportBytes)
	if err != nil {
		return info, err
	}
	info.SystemBoardManufacturer, info.SystemBoardProduct = nativeSystemBoardIdentity()
	info.BoardName = identifyNativeBoardWithSystem(
		info.ChipID, info.ProductName,
		info.SystemBoardManufacturer, info.SystemBoardProduct,
	)
	return info, nil
}

func readNativeInfoReport(handle uintptr, command byte) ([]byte, error) {
	var request [64]byte
	request[0] = 0xCC
	request[1] = command

	ok, _, callErr := pNativeSetFeature.Call(
		handle,
		uintptr(unsafe.Pointer(&request[0])),
		uintptr(len(request)),
	)
	if ok == 0 {
		return nil, nativeProbeCallError(fmt.Sprintf("request controller report 0x%02X", command), callErr)
	}

	var response [64]byte
	response[0] = 0xCC
	ok, _, callErr = pNativeGetFeature.Call(
		handle,
		uintptr(unsafe.Pointer(&response[0])),
		uintptr(len(response)),
	)
	if ok == 0 {
		return nil, nativeProbeCallError(fmt.Sprintf("read controller report 0x%02X", command), callErr)
	}
	return append([]byte(nil), response[:]...), nil
}

func nativeProbeCallError(operation string, callErr error) error {
	if callErr != nil && callErr != syscall.Errno(0) {
		return fmt.Errorf("%s: %w", operation, callErr)
	}
	return fmt.Errorf("%s failed", operation)
}


// WriteNativeARGBColor writes only the validated IT5711 count (0x34), direct
// header mode (0x32), and ARGB data reports prepared by the pure codec. It
// never resets the controller, saves settings to flash, or writes RAM.
func WriteNativeARGBColor(
	controller NativeController,
	frames []NativeARGBFrame,
	currentCodes [6]uint8,
	configure bool,
	beforeWrite func() error,
) ([6]uint8, bool, error) {
	var (
		reports      [][]byte
		updatedCodes = currentCodes
		err          error
	)
	if configure {
		reports, updatedCodes, err = PrepareNativeARGBReports(frames, currentCodes)
	} else {
		reports, err = PrepareNativeARGBColorReports(frames)
	}
	if err != nil {
		return currentCodes, false, err
	}
	handle, err := openNativeOutputHandle(controller)
	if err != nil {
		return currentCodes, false, err
	}
	defer pNativeCloseHandle.Call(handle)

	// Save the original controller state only for a new direct-mode session.
	// This runs after validation/open, immediately before the first HID report.
	if configure && beforeWrite != nil {
		if err := beforeWrite(); err != nil {
			return currentCodes, false, fmt.Errorf("persist native RGB restore baseline: %w", err)
		}
	}

	sender := func(report []byte) error {
		ok, _, callErr := pNativeSetFeature.Call(
			handle,
			uintptr(unsafe.Pointer(&report[0])),
			uintptr(len(report)),
		)
		if ok == 0 {
			return nativeProbeCallError("write IT5711 feature report", callErr)
		}
		return nil
	}

	mayHaveChanged := false
	for i, report := range reports {
		// A direct-mode command or a color report may have reached the
		// controller even when Windows reports a failed feature write.
		if report[1] == 0x32 || (!configure && i == 0) {
			mayHaveChanged = true
		}
		if sendErr := sender(report); sendErr != nil {
			return currentCodes, mayHaveChanged, fmt.Errorf("send native RGB report %d: %w", i+1, sendErr)
		}
		mayHaveChanged = true // successful LED-count/color reports changed state
		if report[1] == 0x32 {
			// Give the controller time to switch between built-in and direct mode.
			time.Sleep(50 * time.Millisecond)
		}
	}
	return updatedCodes, mayHaveChanged, nil
}

// RestoreNativeARGB restores the count codes captured by the information
// probe and enables built-in mode on the three supported addressable headers.
// It cannot restore a prior custom effect preset because IT5711 does not expose
// the previous mode mask in the information reports.
func RestoreNativeARGB(controller NativeController, originalCodes [6]uint8) error {
	reports, err := PrepareNativeARGBRestoreReports(originalCodes)
	if err != nil {
		return err
	}
	handle, err := openNativeOutputHandle(controller)
	if err != nil {
		return err
	}
	defer pNativeCloseHandle.Call(handle)

	sender := func(report []byte) error {
		ok, _, callErr := pNativeSetFeature.Call(
			handle,
			uintptr(unsafe.Pointer(&report[0])),
			uintptr(len(report)),
		)
		if ok == 0 {
			return nativeProbeCallError("restore IT5711 feature report", callErr)
		}
		return nil
	}
	return SendNativeRestoreReports(func(report []byte) error {
		err := sender(report)
		if err == nil && report[1] == 0x32 {
			time.Sleep(50 * time.Millisecond)
		}
		return err
	}, reports)
}

func sendNativeOutputReports(sender func([]byte) error, reports [][]byte) error {
	for i, report := range reports {
		if len(report) != 64 || report[0] != IT5711ReportID {
			return fmt.Errorf("native RGB report %d is not a 64-byte IT5711 report", i)
		}
		if err := sender(report); err != nil {
			return fmt.Errorf("send native RGB report %d: %w", i+1, err)
		}
		if report[1] == 0x32 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	return nil
}

func openNativeOutputHandle(controller NativeController) (uintptr, error) {
	if controller.path == "" {
		return 0, fmt.Errorf("controller path is unavailable; run the controller scan again")
	}
	if controller.VID != GigabyteRGBVendorID || controller.PID != GigabyteRGBProductID ||
		controller.UsagePage != GigabyteRGBUsagePage || controller.Usage != GigabyteRGBUsage {
		return 0, fmt.Errorf("refusing output to an unverified HID interface")
	}
	if controller.FeatureReportBytes < 64 {
		return 0, fmt.Errorf("controller feature report is %d bytes; need at least 64", controller.FeatureReportBytes)
	}
	pathPtr, err := syscall.UTF16PtrFromString(controller.path)
	if err != nil {
		return 0, fmt.Errorf("encode controller path: %w", err)
	}
	handle, _, callErr := pNativeCreateFile.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		nativeGenericRead|nativeGenericWrite,
		nativeShareRead|nativeShareWrite,
		0,
		nativeOpenExisting,
		nativeFileAttributeNormal,
		0,
	)
	if handle == ^uintptr(0) {
		return 0, nativeProbeCallError("open controller for native ARGB output", callErr)
	}
	return handle, nil
}
