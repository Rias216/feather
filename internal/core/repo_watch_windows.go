package core

import (
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

type windowsRepoChangeMonitor struct {
	root    string
	handles map[string]windows.Handle
}

func newRepoChangeMonitor(root string) (repoChangeMonitor, error) {
	m := &windowsRepoChangeMonitor{root: root, handles: make(map[string]windows.Handle)}
	if err := m.refreshDirectories(); err != nil {
		m.close()
		return nil, err
	}
	return m, nil
}

func (m *windowsRepoChangeMonitor) refreshDirectories() error {
	directories, err := repoWatchDirectories(m.root)
	if err != nil {
		return err
	}
	wanted := make(map[string]bool, len(directories))
	for _, dir := range directories {
		// Remote filesystems can silently omit notifications. Keep their
		// established polling cadence, including mapped network drives.
		volume := filepath.VolumeName(dir)
		if strings.HasPrefix(volume, `\\`) {
			return fmt.Errorf("network repository uses polling")
		}
		volumePath, err := windows.UTF16PtrFromString(volume + `\`)
		if err != nil {
			return err
		}
		if windows.GetDriveType(volumePath) != windows.DRIVE_FIXED {
			return fmt.Errorf("repository volume uses polling")
		}
		key := repoPollKey(dir)
		wanted[key] = true
		if _, exists := m.handles[key]; exists {
			continue
		}
		const filter = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME |
			windows.FILE_NOTIFY_CHANGE_ATTRIBUTES | windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE
		handle, err := windows.FindFirstChangeNotification(dir, true, filter)
		if err != nil {
			return err
		}
		m.handles[key] = handle
	}
	for key, handle := range m.handles {
		if !wanted[key] {
			windows.FindCloseChangeNotification(handle)
			delete(m.handles, key)
		}
	}
	return nil
}

func (m *windowsRepoChangeMonitor) changed() (bool, error) {
	changed := false
	for _, handle := range m.handles {
		state, err := windows.WaitForSingleObject(handle, 0)
		if err != nil {
			return false, err
		}
		switch state {
		case uint32(windows.WAIT_TIMEOUT):
			continue
		case windows.WAIT_OBJECT_0:
			changed = true
			if err := windows.FindNextChangeNotification(handle); err != nil {
				return false, err
			}
		default:
			return false, fmt.Errorf("repository notification wait returned %d", state)
		}
	}
	if changed {
		// A worktree's .git file or commondir may itself have changed. Install
		// replacement handles before dropping obsolete metadata directories.
		if err := m.refreshDirectories(); err != nil {
			return false, err
		}
	}
	return changed, nil
}

func (m *windowsRepoChangeMonitor) close() {
	for key, handle := range m.handles {
		windows.FindCloseChangeNotification(handle)
		delete(m.handles, key)
	}
}
