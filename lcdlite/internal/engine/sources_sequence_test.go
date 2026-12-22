package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSequencePreviewDoesNotAdvanceAndReusesBuffer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "frames.seq")
	content := []byte("AAAA" + "BBBB")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s := &seqSource{
		f: f,
		idx: seqIndex{W: 1, H: 1, Frames: []seqFrame{
			{Off: 0, Len: 4, DelayMs: 40},
			{Off: 4, Len: 4, DelayMs: 80},
		}},
		kind: "video",
	}
	defer s.Close()

	preview := s.Preview(time.Now())
	if string(preview) != "AAAA" || s.i != 0 {
		t.Fatalf("preview consumed or corrupted first frame: %q (index %d)", preview, s.i)
	}
	first, firstDelay := s.Next(time.Now())
	if string(first) != "AAAA" || firstDelay != 40*time.Millisecond || s.i != 1 {
		t.Fatalf("first Next = %q, %v, index %d", first, firstDelay, s.i)
	}
	second, secondDelay := s.Next(time.Now())
	if string(second) != "BBBB" || secondDelay != 80*time.Millisecond || s.i != 0 {
		t.Fatalf("second Next = %q, %v, index %d", second, secondDelay, s.i)
	}
	if len(first) == 0 || &first[0] != &second[0] {
		t.Fatal("sequence source did not reuse its frame buffer")
	}
}
