package rgb

import (\n\t"fmt"\n\t"strings"\n)

func nativeARGBHeaderIndex(header byte) (int, error) {
	switch header {
	case IT5711ARGBHeader1:
		return 0, nil
	case IT5711ARGBHeader2:
		return 1, nil
	case IT5711ARGBHeader3:
		return 2, nil
	default:
		return 0, fmt.Errorf("unsupported IT5711 ARGB header 0x%02X", header)
	}
}

// PrepareNativeARGBReports validates all selected headers and builds the
// complete hardware-write sequence. It has no device or operating-system I/O.
// Other header counts are preserved, and the direct-mode mask contains only
// the selected headers.
// PrepareNativeARGBColorReports builds only per-header color payloads. It is
// used after direct mode has already been configured so regular wallpaper
// updates do not resend the global mode/count commands.
func PrepareNativeARGBColorReports(frames []NativeARGBFrame) ([][]byte, error) {
	if len(frames) == 0 {
		return nil, fmt.Errorf("no ARGB headers are selected")
	}
	seen := make(map[byte]bool, len(frames))
	var reports [][]byte
	for _, frame := range frames {
		if seen[frame.Header] {
			return nil, fmt.Errorf("ARGB header 0x%02X is selected more than once", frame.Header)
		}
		seen[frame.Header] = true
		packets, err := BuildIT5711ARGBPackets(frame.Header, frame.LEDCount, frame.Color, frame.ColorOrder)
		if err != nil {
			return nil, err
		}
		reports = append(reports, packets...)
	}
	return reports, nil
}

func PrepareNativeARGBReports(frames []NativeARGBFrame, currentCodes [6]uint8) ([][]byte, [6]uint8, error) {
	updatedCodes := currentCodes
	if len(frames) == 0 {
		return nil, updatedCodes, fmt.Errorf("no ARGB headers are selected")
	}

	seen := make(map[byte]bool, len(frames))
	var countReport []byte
	var directMask byte
	var colorReports [][]byte

	for _, frame := range frames {
		if seen[frame.Header] {
			return nil, currentCodes, fmt.Errorf("ARGB header 0x%02X is selected more than once", frame.Header)
		}
		seen[frame.Header] = true

		headerIndex, err := nativeARGBHeaderIndex(frame.Header)
		if err != nil {
			return nil, currentCodes, err
		}
		mask, err := IT5711ARGBHeaderMask(frame.Header)
		if err != nil {
			return nil, currentCodes, err
		}
		directMask |= mask

		updated, nextCodes, changed, err := BuildIT5711LEDCountReport(
			updatedCodes, headerIndex, frame.LEDCount,
		)
		if err != nil {
			return nil, currentCodes, err
		}
		if changed {
			countReport = updated
		}
		updatedCodes = nextCodes

		packets, err := BuildIT5711ARGBPackets(
			frame.Header, frame.LEDCount, frame.Color, frame.ColorOrder,
		)
		if err != nil {
			return nil, currentCodes, err
		}
		colorReports = append(colorReports, packets...)
	}

	modeReport, err := BuildIT5711StripModeReport(directMask)
	if err != nil {
		return nil, currentCodes, err
	}
	reports := make([][]byte, 0, len(colorReports)+2)
	if countReport != nil {
		reports = append(reports, countReport)
	}
	reports = append(reports, modeReport)
	reports = append(reports, colorReports...)
	return reports, updatedCodes, nil
}

// PrepareNativeARGBRestoreReports restores the six count codes captured during
// the read-only scan and returns all supported headers to built-in mode.
// The controller does not expose its exact previous effect selection, so that
// custom preset cannot be reconstructed here.
func PrepareNativeARGBRestoreReports(originalCodes [6]uint8) ([][]byte, error) {
	countReport, err := BuildIT5711LEDCountStateReport(originalCodes)
	if err != nil {
		return nil, err
	}
	modeReport, err := BuildIT5711StripModeReport(0)
	if err != nil {
		return nil, err
	}
	return [][]byte{countReport, modeReport}, nil
}

// SendNativeFeatureReports emits an already validated sequence. Tests inject a
// fake sender; the Windows HID adapter supplies the real HidD_SetFeature call.
func SendNativeFeatureReports(sender func([]byte) error, reports [][]byte) error {
	if sender == nil {
		return fmt.Errorf("native RGB report sender is unavailable")
	}
	for i, report := range reports {
		if len(report) != 64 || report[0] != IT5711ReportID {
			return fmt.Errorf("native RGB report %d is not a 64-byte IT5711 report", i)
		}
		if err := sender(report); err != nil {
			return fmt.Errorf("send native RGB report %d: %w", i+1, err)
		}
	}
	return nil
}


// SendNativeRestoreReports attempts every restore report even when an earlier
// one fails. A failed count restore must not prevent the mode-reset report.
func SendNativeRestoreReports(sender func([]byte) error, reports [][]byte) error {
	if sender == nil {
		return fmt.Errorf("native RGB report sender is unavailable")
	}
	var failures []string
	for i, report := range reports {
		if len(report) != 64 || report[0] != IT5711ReportID {
			failures = append(failures, fmt.Sprintf("restore report %d is not a 64-byte IT5711 report", i+1))
			continue
		}
		if err := sender(report); err != nil {
			failures = append(failures, fmt.Sprintf("restore report %d: %v", i+1, err))
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("native RGB restore incomplete: %s", strings.Join(failures, "; "))
	}
	return nil
}
