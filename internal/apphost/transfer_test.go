package apphost

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

type shortWriter struct{}

func (shortWriter) Write(p []byte) (int, error) { return len(p) / 2, nil }

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestAppTransferBoundariesAndCancellation(t *testing.T) {
	for _, count := range []int64{0, appTransferLimit, appTransferLimit + 1} {
		n, err := copyAppTransfer(context.Background(), io.Discard, io.LimitReader(zeroReader{}, count))
		if (err == nil) != (count <= appTransferLimit) || n != count {
			t.Errorf("%d bytes: copied %d, error %v", count, n, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out bytes.Buffer
	if n, err := copyAppTransfer(ctx, &out, bytes.NewBufferString("private")); !errors.Is(err, context.Canceled) || n != 0 || out.Len() != 0 {
		t.Fatalf("cancelled transfer wrote data: %d %v", n, err)
	}
	if _, err := copyAppTransfer(context.Background(), shortWriter{}, bytes.NewBufferString("data")); !errors.Is(err, io.ErrShortWrite) {
		t.Fatal("short write hidden:", err)
	}
	if _, err := copyAppTransfer(context.Background(), io.Discard, failingReader{}); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal("source read failure hidden:", err)
	}
}

func TestPrivateFilePathsRejectTraversalAndAbsolutePaths(t *testing.T) {
	for _, path := range []string{"", "..", "../outside.txt", "nested/../../outside.txt", filepath.Join(t.TempDir(), "host.txt"), "file:stream", "nul\x00file"} {
		if err := validAppFile(path); err == nil {
			t.Errorf("unsafe path accepted: %q", path)
		}
	}
	for _, path := range []string{".", "input.txt", "nested/Zażółć 世界.txt"} {
		if err := validAppFile(path); err != nil {
			t.Errorf("safe path rejected: %q: %v", path, err)
		}
	}
}

func TestTransferSourceRejectsDirectoriesAndOversizedFiles(t *testing.T) {
	for _, directory := range []bool{true, false} {
		path := t.TempDir()
		if !directory {
			path = filepath.Join(path, "oversize.bin")
			f, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.Truncate(appTransferLimit + 1); err != nil {
				f.Close()
				t.Fatal(err)
			}
			f.Close()
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		err = validateTransferSource(f)
		f.Close()
		if err == nil {
			t.Fatalf("directory=%v was accepted as transfer source", directory)
		}
	}
}
