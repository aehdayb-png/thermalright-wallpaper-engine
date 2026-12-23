//go:build !windows

package rgb

func DiscoverNative() ([]NativeController, error) {
	return nil, ErrNativeRGBUnsupported
}

func ProbeNative(controller NativeController) (NativeHardwareInfo, error) {
	return NativeHardwareInfo{}, ErrNativeRGBUnsupported
}
