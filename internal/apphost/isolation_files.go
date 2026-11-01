package apphost

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const appTransferLimit = 128 << 20

func (m *Manager) doFiles(ctx context.Context, o *owner, req Request) (any, error) {
	inst, id := m.instanceFor(o, req.App)
	if inst == nil || inst.retired.Load() {
		return nil, errors.New("no active app instance")
	}
	inst.targetMu.RLock() // keep private data alive; file operations do not depend on an HWND
	defer inst.targetMu.RUnlock()
	if inst.retired.Load() {
		return nil, errors.New("app instance is closed")
	}
	if err := inst.mu.LockContext(ctx); err != nil {
		return nil, err
	}
	defer inst.mu.Unlock()
	root := desktopFiles(inst.desktop)
	if root == nil {
		return nil, errors.New("file exchange requires an isolated App Lab instance")
	}
	if req.Action == "files" {
		path := req.Path
		if path == "" {
			path = "."
		}
		if err := validAppFile(path); err != nil {
			return nil, err
		}
		dir, err := root.Open(path)
		if err != nil {
			return nil, err
		}
		defer dir.Close()
		entries, err := dir.ReadDir(201)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		truncated := len(entries) > 200
		entries = entries[:min(len(entries), 200)]
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		files := make([]map[string]any, 0, len(entries))
		for _, entry := range entries {
			info, err := entry.Info()
			if err != nil {
				continue
			}
			files = append(files, map[string]any{"name": entry.Name(), "directory": entry.IsDir(), "size": info.Size()})
		}
		return map[string]any{"app": id, "path": path, "files": files, "truncated": truncated}, nil
	}
	if req.Path == "" {
		return nil, errors.New("file exchange requires a source path")
	}
	if req.Action == "import" && !filepath.IsAbs(req.Path) {
		return nil, errors.New("import requires an absolute host source path; the CLI resolves caller-relative paths")
	}
	if req.Action == "export" && !filepath.IsAbs(req.Destination) {
		return nil, errors.New("export requires an absolute host destination path; the CLI resolves caller-relative paths")
	}
	var source, destination *os.File
	var err error
	if req.Action == "import" {
		name := req.Destination
		if name == "" {
			name = filepath.Base(req.Path)
		}
		if err := validAppFile(name); err != nil {
			return nil, err
		}
		source, err = os.Open(req.Path) // explicitly selected host source
		if err != nil {
			return nil, err
		}
		defer source.Close()
		if err := validateTransferSource(source); err != nil {
			return nil, err
		}
		if err := root.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			return nil, err
		}
		destination, err = root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		req.Destination = name
	} else {
		if err := validAppFile(req.Path); err != nil {
			return nil, err
		}
		if req.Destination == "" {
			return nil, errors.New("export requires an explicit host destination")
		}
		source, err = root.Open(req.Path) // pinned Root prevents link/junction escape races
		if err != nil {
			return nil, err
		}
		defer source.Close()
		if err := validateTransferSource(source); err != nil {
			return nil, err
		}
		destination, err = os.OpenFile(req.Destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	}
	if err != nil {
		return nil, err
	}
	defer destination.Close()
	digest := sha256.New()
	n, copyErr := copyAppTransfer(ctx, io.MultiWriter(destination, digest), source)
	closeErr := destination.Close()
	if copyErr != nil || closeErr != nil {
		if req.Action == "import" {
			_ = root.Remove(req.Destination)
		} else {
			_ = os.Remove(req.Destination)
		}
		if copyErr != nil {
			return nil, copyErr
		}
		return nil, closeErr
	}
	result := map[string]any{"app": id, "action": req.Action, "path": req.Destination, "bytes": n, "sha256": hex.EncodeToString(digest.Sum(nil))}
	if req.Action == "import" {
		result["appPath"] = filepath.Join(inst.DataDir, req.Destination)
	}
	return result, nil
}

func validAppFile(path string) error {
	if !filepath.IsLocal(path) || strings.ContainsAny(path, ":\x00") {
		return fmt.Errorf("app file path must stay inside private app data: %q", path)
	}
	return nil
}

func validateTransferSource(source *os.File) error {
	info, err := source.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > appTransferLimit {
		return errors.New("file exchange accepts regular files up to 128 MiB")
	}
	return nil
}

func copyAppTransfer(ctx context.Context, out io.Writer, in io.Reader) (int64, error) {
	buffer := make([]byte, 64<<10)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, readErr := in.Read(buffer)
		total += int64(n)
		if total > appTransferLimit {
			return total, errors.New("file exchange exceeds 128 MiB")
		}
		if n > 0 {
			written, err := out.Write(buffer[:n])
			if err != nil {
				return total, err
			}
			if written != n {
				return total, io.ErrShortWrite
			}
		}
		if errors.Is(readErr, io.EOF) {
			return total, nil
		}
		if readErr != nil {
			return total, readErr
		}
	}
}
