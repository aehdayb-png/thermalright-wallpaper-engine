//go:build !windows

package rgb

func nativeSystemBoardIdentity() (string, string) { return "", "" }

func DiscoverNative() ([]NativeController, error) {
	return nil, ErrNativeRGBUnsupported
}

func ProbeNative(controller NativeController) (NativeHardwareInfo, error) {
	return NativeHardwareInfo{}, ErrNativeRGBUnsupported
}

func WriteNativeARGBColor(controller NativeController, frames []NativeARGBFrame, currentCodes [6]uint8, configure bool, beforeWrite func() error) ([6]uint8, bool, error) {
	return currentCodes, false, ErrNativeRGBUnsupported
}

func RestoreNativeARGB(controller NativeController, originalCodes [6]uint8) error {
	return ErrNativeRGBUnsupported
}
