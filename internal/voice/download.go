package voice

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"hash/crc32"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func assetHash(kind string) hash.Hash {
	if kind == "crc32c" {
		return crc32.New(crc32.MakeTable(crc32.Castagnoli))
	}
	return sha256.New()
}

func assetDigest(h hash.Hash, kind string) string {
	if kind == "crc32c" {
		var bytes [4]byte
		binary.BigEndian.PutUint32(bytes[:], h.(hash.Hash32).Sum32())
		return base64.StdEncoding.EncodeToString(bytes[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func validAsset(path, kind, digest string, size int64) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || size > 0 && info.Size() != size {
		return false
	}
	h := assetHash(kind)
	if _, err = io.Copy(h, f); err != nil {
		return false
	}
	return assetDigest(h, kind) == digest
}

// Every asset is version-pinned and verified before an atomic rename. A failed
// or cancelled setup never leaves a partial model at its final path.
func downloadAsset(ctx context.Context, url, path, kind, digest string, size int64, progress func(int64)) error {
	if validAsset(path, kind, digest, size) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 10 * time.Minute}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download speech assets: %s", response.Status)
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".download-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	h := assetHash(kind)
	reader := io.Reader(response.Body)
	if size > 0 {
		reader = io.LimitReader(reader, size+1)
	}
	buffer := make([]byte, 128<<10)
	var total int64
	last := time.Time{}
	for {
		n, readErr := reader.Read(buffer)
		if n > 0 {
			if _, err = f.Write(buffer[:n]); err != nil {
				return err
			}
			h.Write(buffer[:n])
			total += int64(n)
			if progress != nil && time.Since(last) >= 250*time.Millisecond {
				progress(total)
				last = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if size > 0 && total != size || assetDigest(h, kind) != digest {
		return fmt.Errorf("speech asset checksum or size mismatch; retry setup")
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
