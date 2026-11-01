package apphost

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

type transferZeroReader struct{}

func (transferZeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

type transferTestWriter func([]byte) (int, error)

func (write transferTestWriter) Write(p []byte) (int, error) { return write(p) }

func TestFileTransferSizeBoundaries(t *testing.T) {
	for _, size := range []int64{0, 1, appTransferLimit - 1, appTransferLimit, appTransferLimit + 1} {
		var written int64
		out := transferTestWriter(func(p []byte) (int, error) { written += int64(len(p)); return len(p), nil })
		n, err := copyAppTransfer(t.Context(), out, io.LimitReader(transferZeroReader{}, size))
		if size <= appTransferLimit {
			if err != nil || n != size || written != size {
				t.Fatalf("size %d: read=%d written=%d err=%v", size, n, written, err)
			}
		} else if err == nil || written > appTransferLimit {
			t.Fatalf("oversized transfer escaped limit: read=%d written=%d err=%v", n, written, err)
		}
	}
}

func TestFileTransferCancellationAndWriteFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	var writes int
	out := transferTestWriter(func(p []byte) (int, error) { writes++; cancel(); return len(p), nil })
	_, err := copyAppTransfer(ctx, out, transferZeroReader{})
	if !errors.Is(err, context.Canceled) || writes != 1 {
		t.Fatalf("cancelled copy continued: writes=%d err=%v", writes, err)
	}
	_, err = copyAppTransfer(t.Context(), transferTestWriter(func(p []byte) (int, error) { return len(p) - 1, nil }), strings.NewReader("source"))
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("short write was accepted: %v", err)
	}
	want := errors.New("destination unavailable")
	_, err = copyAppTransfer(t.Context(), transferTestWriter(func([]byte) (int, error) { return 0, want }), strings.NewReader("source"))
	if !errors.Is(err, want) {
		t.Fatalf("lost destination error: %v", err)
	}
}
