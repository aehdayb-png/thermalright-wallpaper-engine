package engine

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func gifTestHeader(width, height int) []byte {
	b := make([]byte, 13)
	copy(b[:6], "GIF89a")
	binary.LittleEndian.PutUint16(b[6:8], uint16(width))
	binary.LittleEndian.PutUint16(b[8:10], uint16(height))
	return b
}

// gifTestFrame writes only the block structure; the resource scanner does not
// need to inflate the LZW stream to enforce dimensions and frame budgets.
func gifTestFrame(b []byte, left, top, width, height int) []byte {
	b = append(b, 0x2C)
	desc := make([]byte, 9)
	binary.LittleEndian.PutUint16(desc[0:2], uint16(left))
	binary.LittleEndian.PutUint16(desc[2:4], uint16(top))
	binary.LittleEndian.PutUint16(desc[4:6], uint16(width))
	binary.LittleEndian.PutUint16(desc[6:8], uint16(height))
	b = append(b, desc...)
	b = append(b, 2, 1, 0, 0) // LZW size, one data byte, terminator
	return b
}

func TestInspectGIFAcceptsNormalAnimatedGIF(t *testing.T) {
	info, err := inspectGIF(bytes.NewReader(testGIF()))
	if err != nil {
		t.Fatal(err)
	}
	if info.Width != 160 || info.Height != 90 || info.Frames != 4 {
		t.Fatalf("unexpected GIF structure: %+v", info)
	}
	if info.DecodedPixels != 4*160*90 {
		t.Fatalf("decoded pixel budget = %d, want %d", info.DecodedPixels, 4*160*90)
	}
}

func TestInspectGIFRejectsOversizedCanvasBeforeFrameDecode(t *testing.T) {
	data := gifTestHeader(65535, 65535)
	data = append(data, 0x3B)
	_, err := inspectGIF(bytes.NewReader(data))
	if err == nil || !strings.Contains(err.Error(), "canvas is too large") {
		t.Fatalf("expected oversized canvas rejection, got %v", err)
	}
}

func TestInspectGIFRejectsTooManyFrames(t *testing.T) {
	data := gifTestHeader(1, 1)
	for i := 0; i < maxGIFFrames+1; i++ {
		data = gifTestFrame(data, 0, 0, 1, 1)
	}
	data = append(data, 0x3B)
	_, err := inspectGIF(bytes.NewReader(data))
	if err == nil || !strings.Contains(err.Error(), "too many frames") {
		t.Fatalf("expected frame count rejection, got %v", err)
	}
}

func TestInspectGIFRejectsExcessiveCumulativeFramePixels(t *testing.T) {
	data := gifTestHeader(4000, 4000)
	for i := 0; i < 11; i++ {
		data = gifTestFrame(data, 0, 0, 4000, 4000)
	}
	data = append(data, 0x3B)
	_, err := inspectGIF(bytes.NewReader(data))
	if err == nil || !strings.Contains(err.Error(), "decoded frame data is too large") {
		t.Fatalf("expected cumulative pixel budget rejection, got %v", err)
	}
}

func TestInspectGIFRejectsFrameOutsideCanvas(t *testing.T) {
	data := gifTestHeader(100, 100)
	data = gifTestFrame(data, 0, 0, 101, 1)
	data = append(data, 0x3B)
	_, err := inspectGIF(bytes.NewReader(data))
	if err == nil || !strings.Contains(err.Error(), "extends beyond") {
		t.Fatalf("expected out-of-canvas frame rejection, got %v", err)
	}
}

func TestInspectGIFRejectsTruncatedBlocks(t *testing.T) {
	data := gifTestHeader(1, 1)
	data = gifTestFrame(data, 0, 0, 1, 1)
	// Drop the image-data terminator and GIF trailer.
	data = data[:len(data)-1]
	_, err := inspectGIF(bytes.NewReader(data))
	if err == nil {
		t.Fatal("expected truncated GIF to be rejected")
	}
}

func TestLibraryThumbnailPreflightsGIFBeforeDecoding(t *testing.T) {
	dir := t.TempDir()
	lib, err := OpenLibrary(dir)
	if err != nil {
		t.Fatal(err)
	}
	data := gifTestHeader(65535, 65535)
	data = append(data, 0x3B)
	path := filepath.Join(dir, "files", "oversized.gif")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	item := Item{ID: "oversized", File: "oversized.gif", Kind: "gif"}
	err = lib.makeThumb(&item)
	if err == nil || !strings.Contains(err.Error(), "canvas is too large") {
		t.Fatalf("thumbnail path did not reject oversized GIF before decoding: %v", err)
	}
}

func TestBuildGIFPreflightsBeforeDecodeAll(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "oversized.gif")
	data := gifTestHeader(65535, 65535)
	data = append(data, 0x3B)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	item := &Item{ID: "oversized", Name: "oversized.gif", Kind: "gif"}
	_, err := buildGIF(context.Background(), Params{
		W: 160, H: 90, Brightness: 100, Item: item, Path: path,
		CacheDir: filepath.Join(dir, "cache"),
	})
	if err == nil || !strings.Contains(err.Error(), "canvas is too large") {
		t.Fatalf("playback path did not reject oversized GIF before DecodeAll: %v", err)
	}
}
