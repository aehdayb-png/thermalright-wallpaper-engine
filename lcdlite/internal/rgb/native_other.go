//go:build !windows

package rgb

func DiscoverNative() ([]NativeController, error) {
	return nil, ErrNativeRGBUnsupported
}
