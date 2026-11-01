package apphost

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// SavedSession describes durable storage. Runtime app IDs, handles and owner
// credentials are deliberately never persisted: resume starts new owned jobs.
type SavedSession struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
	Width     int        `json:"width"`
	Height    int        `json:"height"`
	Apps      []SavedApp `json:"apps"`
	Running   bool       `json:"running,omitempty"`
	Version   int        `json:"version"`
}

type SavedApp struct {
	ID      string         `json:"id"`
	Stopped bool           `json:"stopped,omitempty"`
	Path    string         `json:"path"`
	Args    []string       `json:"args,omitempty"`
	Package string         `json:"package,omitempty"`
	Bounds  *DesktopWindow `json:"bounds,omitempty"`
}

type sessionLease struct {
	mu        sync.Mutex
	dir       string
	meta      SavedSession
	lock      io.Closer
	launching map[string]bool
	once      sync.Once
}

func sessionStorageDir() (string, error) {
	if override := os.Getenv("FEATHER_APP_SESSIONS_DIR"); override != "" {
		return filepath.Abs(override)
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "feather", "app-sessions"), nil
}

func storageID() string {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(value[:])
}

func validStorageID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil && strings.ToLower(id) == id
}

func savedSessionPath(id string) (string, error) {
	if !validStorageID(id) {
		return "", errors.New("invalid saved session ID; use sessions to list saved desktops")
	}
	root, err := sessionStorageDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, id), nil
}

func readSavedSession(dir string) (SavedSession, error) {
	var meta SavedSession
	f, err := os.Open(filepath.Join(dir, "session.json"))
	if err != nil {
		return meta, err
	}
	defer f.Close()
	err = json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&meta)
	if err != nil {
		return meta, err
	}
	if meta.Version != 1 || !validStorageID(meta.ID) || filepath.Base(dir) != meta.ID || meta.Width < 640 || meta.Width > 4096 || meta.Height < 480 || meta.Height > 4096 || len(meta.Apps) > 64 {
		return meta, errors.New("invalid saved desktop manifest")
	}
	seen := map[string]bool{}
	for _, app := range meta.Apps {
		if !validStorageID(app.ID) || seen[app.ID] || app.Path == "" {
			return meta, errors.New("invalid saved app manifest")
		}
		seen[app.ID] = true
	}
	return meta, nil
}

// Keep the lock beside the directory so Windows can rename a deleted session
// while the lock is still held. Never unlink lock files: Unix waiters may
// otherwise acquire different inodes for the same session.
func sessionLockPath(dir string) string {
	return filepath.Join(filepath.Dir(dir), "."+filepath.Base(dir)+".lock")
}

// An OS file lock, rather than the presence of a file, proves a desktop is in
// use. A crash releases it automatically. Two Feather processes cannot open the
// same mutable profiles, rename them, or delete a running session.
func openSavedSession(id, name string, width, height int) (*sessionLease, error) {
	creating := id == ""
	if creating && utf8.RuneCountInString(strings.TrimSpace(name)) > 120 {
		return nil, errors.New("session name must be at most 120 characters")
	}
	if creating {
		id = storageID()
	}
	dir, err := savedSessionPath(id)
	if err != nil {
		return nil, err
	}
	if creating {
		if err = os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	lock, err := lockSession(sessionLockPath(dir))
	if err != nil {
		return nil, fmt.Errorf("session is already open or unavailable: %w", err)
	}
	s := &sessionLease{dir: dir, lock: lock}
	if creating {
		name = strings.TrimSpace(name)
		if name == "" {
			name = "Desktop · " + time.Now().Format("Jan 2, 15:04")
		}
		s.meta = SavedSession{ID: id, Name: name, CreatedAt: time.Now(), Width: width, Height: height, Version: 1, Apps: []SavedApp{}}
		err = s.write()
	} else {
		s.meta, err = readSavedSession(dir)
	}
	if err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

// Atomic replacement keeps the last complete manifest on interruption.
func (s *sessionLease) write() error {
	s.meta.UpdatedAt = time.Now()
	data, err := json.MarshalIndent(s.meta, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, ".session-*.json")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0o600); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(name, filepath.Join(s.dir, "session.json"))
	}
	return err
}

func (s *sessionLease) close() {
	if s != nil {
		s.once.Do(func() { _ = s.lock.Close() })
	}
}

func savedSessions() ([]SavedSession, error) {
	root, err := sessionStorageDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return []SavedSession{}, nil
	}
	if err != nil {
		return nil, err
	}
	list := []SavedSession{}
	for _, entry := range entries {
		if !entry.IsDir() || !validStorageID(entry.Name()) {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		meta, err := readSavedSession(dir)
		if err != nil {
			continue
		}
		lock, err := lockSession(sessionLockPath(dir))
		meta.Running = err != nil
		if err == nil {
			_ = lock.Close()
		}
		list = append(list, meta)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].UpdatedAt.After(list[j].UpdatedAt) })
	return list, nil
}

func (m *Manager) doSavedSession(ctx context.Context, o *owner, req Request) (any, error) {
	switch req.Action {
	case "sessions":
		return savedSessions()
	case "resume":
		if req.SessionID == "" {
			return nil, errors.New("resume requires sessionId")
		}
		s, err := openSavedSession(req.SessionID, "", 0, 0)
		if err != nil {
			return nil, err
		}
		desktop, err := m.launch(ctx, o, o.id, Request{Action: "desktop", Name: s.meta.Name, Width: s.meta.Width, Height: s.meta.Height, savedSession: s})
		if err != nil {
			s.close()
			return nil, err
		}
		inst := desktop.(Instance)
		result := map[string]any{"instance": inst, "apps": []Instance{}, "errors": []string{}}
		// Keep failed entries for the next attempt and report each independently.
		// Never replay a successful launch when another app cannot be restored.
		s.mu.Lock()
		apps := append([]SavedApp(nil), s.meta.Apps...)
		s.mu.Unlock()
		for _, app := range apps {
			if app.Stopped {
				continue
			}
			value, launchErr := m.launch(ctx, o, o.id, Request{Action: "launch", Desktop: inst.ID, Path: app.Path, Args: app.Args, Package: app.Package, savedApp: &app})
			if launchErr != nil {
				result["errors"] = append(result["errors"].([]string), fmt.Sprintf("%s: %v", app.Path, launchErr))
			} else {
				result["apps"] = append(result["apps"].([]Instance), value.(Instance))
			}
		}
		return result, nil
	case "rename-session":
		if req.SessionID == "" {
			return nil, errors.New("rename-session requires sessionId")
		}
		name := strings.TrimSpace(req.Name)
		if name == "" || utf8.RuneCountInString(name) > 120 {
			return nil, errors.New("session name must be 1–120 characters")
		}
		// A running desktop may only be renamed by its owner.
		o.mu.Lock()
		defer o.mu.Unlock()
		for _, inst := range o.instances {
			if inst.Kind == "desktop" && inst.SessionID == req.SessionID {
				s := inst.saved
				s.mu.Lock()
				defer s.mu.Unlock()
				s.meta.Name = name
				if err := s.write(); err != nil {
					return nil, err
				}
				inst.Title = name
				o.publishSnapshot()
				return s.meta, nil
			}
		}
		s, err := openSavedSession(req.SessionID, "", 0, 0)
		if err != nil {
			return nil, err
		}
		defer s.close()
		s.meta.Name = name
		return s.meta, s.write()
	case "delete-session":
		if !req.Confirm {
			return nil, errors.New("confirm:true is required to delete saved files and profiles")
		}
		if req.SessionID == "" {
			return nil, errors.New("delete-session requires sessionId")
		}
		s, err := openSavedSession(req.SessionID, "", 0, 0)
		if err != nil {
			return nil, err
		}
		// Rename while still holding the lock. New resume attempts now fail at
		// the original path. The lock permits renames but prevents other opens.
		trash := s.dir + ".deleted-" + storageID()
		err = os.Rename(s.dir, trash)
		s.close()
		if err == nil {
			err = os.RemoveAll(trash)
		}
		return map[string]any{"deleted": req.SessionID}, err
	}
	return nil, errors.New("unknown saved session action")
}

// Called under the owner lock, before disposal or on metadata refresh. Only
// changed geometry is written; frame polling never rewrites an idle manifest.
func checkpointSessionLocked(o *owner, desktop *instanceInternal) {
	if desktop.saved == nil || desktop.retired.Load() {
		return
	}
	s := desktop.saved
	s.mu.Lock()
	defer s.mu.Unlock()
	before := append([]SavedApp(nil), s.meta.Apps...)
	windows := desktop.desktop.windows()
	for i := range s.meta.Apps {
		for _, child := range o.instances {
			if child.DesktopID != desktop.ID || child.savedAppID != s.meta.Apps[i].ID {
				continue
			}
			for _, w := range windows {
				if w.Handle == child.HWND && !w.Minimized {
					w.Handle, w.App, w.Title = 0, "", ""
					s.meta.Apps[i].Bounds = &w
				}
			}
		}
	}
	width, height := windowClientSize(desktop.targetHWND)
	changed := !reflect.DeepEqual(before, s.meta.Apps) || strings.HasPrefix(desktop.Error, "Session save failed:")
	if width >= 640 && height >= 480 && (width != s.meta.Width || height != s.meta.Height) {
		s.meta.Width, s.meta.Height = width, height
		changed = true
	}
	if changed {
		if err := s.write(); err != nil {
			desktop.Error = "Session save failed: " + err.Error()
		} else if strings.HasPrefix(desktop.Error, "Session save failed:") {
			desktop.Error = ""
		}
	}
}

func removeSavedAppLocked(o *owner, inst *instanceInternal) {
	parent := o.instances[inst.DesktopID]
	if parent == nil || parent.Closing || parent.saved == nil || inst.savedAppID == "" {
		return
	}
	s := parent.saved
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, app := range s.meta.Apps {
		if app.ID == inst.savedAppID {
			s.meta.Apps[i].Stopped = true
			if err := s.write(); err != nil {
				parent.Error = "Session save failed: " + err.Error()
			}
			break
		}
	}
}
