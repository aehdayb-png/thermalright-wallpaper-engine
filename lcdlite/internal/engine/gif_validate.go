package engine

import (
	"encoding/binary"
	"fmt"
	"io"
)

const (
	maxGIFFrames             = 1200
	maxGIFCanvasPixels       = int64(24_000_000)
	maxGIFDecodedFramePixels = int64(160_000_000)
)

type gifStructure struct {
	Width            int
	Height           int
	Frames           int
	DecodedPixels    int64
}

// inspectGIF walks GIF block metadata without allocating decoded image frames.
// It is deliberately run before gif.DecodeAll so limits protect the decoder,
// not merely validate its result after memory has already been allocated.
func inspectGIF(r io.Reader) (gifStructure, error) {
	var header [13]byte // signature, logical screen descriptor
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return gifStructure{}, fmt.Errorf("read GIF header: %w", err)
	}
	if string(header[:6]) != "GIF87a" && string(header[:6]) != "GIF89a" {
		return gifStructure{}, fmt.Errorf("invalid GIF signature")
	}

	info := gifStructure{
		Width:  int(binary.LittleEndian.Uint16(header[6:8])),
		Height: int(binary.LittleEndian.Uint16(header[8:10])),
	}
	if info.Width == 0 || info.Height == 0 {
		return gifStructure{}, fmt.Errorf("GIF canvas dimensions must be non-zero")
	}
	canvasPixels := int64(info.Width) * int64(info.Height)
	if canvasPixels > maxGIFCanvasPixels {
		return gifStructure{}, fmt.Errorf("GIF canvas is too large (%dx%d; limit %d pixels)", info.Width, info.Height, maxGIFCanvasPixels)
	}

	// The global color table follows the logical screen descriptor.
	if header[10]&0x80 != 0 {
		tableBytes := 3 * (1 << ((header[10] & 0x07) + 1))
		if err := skipGIFBytes(r, int64(tableBytes)); err != nil {
			return gifStructure{}, fmt.Errorf("read GIF global color table: %w", err)
		}
	}

	for {
		var marker [1]byte
		if _, err := io.ReadFull(r, marker[:]); err != nil {
			return gifStructure{}, fmt.Errorf("GIF trailer or block is missing: %w", err)
		}

		switch marker[0] {
		case 0x3B: // trailer
			if info.Frames == 0 {
				return gifStructure{}, fmt.Errorf("GIF contains no image frames")
			}
			return info, nil

		case 0x21: // extension introducer
			var label [1]byte
			if _, err := io.ReadFull(r, label[:]); err != nil {
				return gifStructure{}, fmt.Errorf("read GIF extension label: %w", err)
			}
			if err := skipGIFSubBlocks(r); err != nil {
				return gifStructure{}, fmt.Errorf("read GIF extension data: %w", err)
			}

		case 0x2C: // image descriptor
			var desc [9]byte
			if _, err := io.ReadFull(r, desc[:]); err != nil {
				return gifStructure{}, fmt.Errorf("read GIF image descriptor: %w", err)
			}
			left := int(binary.LittleEndian.Uint16(desc[0:2]))
			top := int(binary.LittleEndian.Uint16(desc[2:4]))
			width := int(binary.LittleEndian.Uint16(desc[4:6]))
			height := int(binary.LittleEndian.Uint16(desc[6:8]))
			if width == 0 || height == 0 {
				return gifStructure{}, fmt.Errorf("GIF frame %d has zero dimensions", info.Frames+1)
			}
			if left+width > info.Width || top+height > info.Height {
				return gifStructure{}, fmt.Errorf("GIF frame %d extends beyond the %dx%d canvas", info.Frames+1, info.Width, info.Height)
			}

			info.Frames++
			if info.Frames > maxGIFFrames {
				return gifStructure{}, fmt.Errorf("GIF has too many frames (%d; limit %d)", info.Frames, maxGIFFrames)
			}
			info.DecodedPixels += int64(width) * int64(height)
			if info.DecodedPixels > maxGIFDecodedFramePixels {
				return gifStructure{}, fmt.Errorf("GIF decoded frame data is too large (%d pixels; limit %d)", info.DecodedPixels, maxGIFDecodedFramePixels)
			}

			// A local color table, when present, immediately follows the image
			// descriptor and uses the same size encoding as the global table.
			if desc[8]&0x80 != 0 {
				tableBytes := 3 * (1 << ((desc[8] & 0x07) + 1))
				if err := skipGIFBytes(r, int64(tableBytes)); err != nil {
					return gifStructure{}, fmt.Errorf("read GIF frame %d color table: %w", info.Frames, err)
				}
			}

			var lzwCodeSize [1]byte
			if _, err := io.ReadFull(r, lzwCodeSize[:]); err != nil {
				return gifStructure{}, fmt.Errorf("read GIF frame %d LZW code size: %w", info.Frames, err)
			}
			if lzwCodeSize[0] < 2 || lzwCodeSize[0] > 8 {
				return gifStructure{}, fmt.Errorf("GIF frame %d has invalid LZW code size %d", info.Frames, lzwCodeSize[0])
			}
			if err := skipGIFSubBlocks(r); err != nil {
				return gifStructure{}, fmt.Errorf("read GIF frame %d image data: %w", info.Frames, err)
			}

		default:
			return gifStructure{}, fmt.Errorf("unexpected GIF block marker 0x%02x", marker[0])
		}
	}
}

// skipGIFBytes discards a small metadata region without allocating a buffer
// proportional to an untrusted color-table length.
func skipGIFBytes(r io.Reader, n int64) error {
	if n <= 0 {
		return nil
	}
	_, err := io.CopyN(io.Discard, r, n)
	return err
}

// skipGIFSubBlocks consumes a GIF sub-block chain using a fixed-size buffer.
func skipGIFSubBlocks(r io.Reader) error {
	var block [255]byte
	for {
		var size [1]byte
		if _, err := io.ReadFull(r, size[:]); err != nil {
			return err
		}
		if size[0] == 0 {
			return nil
		}
		if _, err := io.ReadFull(r, block[:size[0]]); err != nil {
			return err
		}
	}
}
