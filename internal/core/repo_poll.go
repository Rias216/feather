package core

import (
	"context"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Rias216/feather/internal/repo"
)

// Polls belong to a window rather than its sessions: several sessions can watch
// the same worktree. Entries retain no session or application-manager pointers.
// Explicit Git operations and their validation continue to read Git directly.
type repoPollCache struct {
	mu      sync.Mutex
	entries map[string]*repoPoll
	closed  bool
	read    func(context.Context, string) repo.Status
	watch   func(string) (repoChangeMonitor, error)
}

type repoPoll struct {
	status     *repo.Status
	at         time.Time
	running    bool
	generation uint64
	cancel     context.CancelFunc
	monitor    repoChangeMonitor
	watchTried bool
	changed    bool
}

// Root already resolves symlinks. Keep the actual worktree root as the key;
// linked worktrees share Git storage but have different indexes and files.
func repoPollKey(root string) string {
	if root == "" {
		return ""
	}
	key := filepath.Clean(root)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	return key
}

func cloneRepoStatus(status repo.Status) repo.Status {
	status.Files = slices.Clone(status.Files)
	return status
}

func (c *repoPollCache) snapshot(root string) *repo.Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry := c.entries[repoPollKey(root)]; entry != nil {
		return entry.status
	}
	return nil
}

func (c *repoPollCache) entry(key string) *repoPoll {
	if c.entries == nil {
		c.entries = make(map[string]*repoPoll)
	}
	entry := c.entries[key]
	if entry == nil {
		entry = &repoPoll{}
		c.entries[key] = entry
	}
	return entry
}

func (c *repoPollCache) request(root string, every time.Duration, notifier *Notifier) {
	key := repoPollKey(root)
	if key == "" {
		return
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	entry := c.entry(key)
	if !entry.watchTried {
		entry.watchTried = true
		watch := c.watch
		if watch == nil {
			watch = newRepoChangeMonitor
		}
		entry.monitor, _ = watch(root)
	}
	if entry.monitor != nil {
		changed, err := entry.monitor.changed()
		entry.changed = entry.changed || changed || err != nil
		if err != nil {
			entry.monitor.close()
			entry.monitor = nil
		} else if entry.changed {
			every = min(every, treeBusy)
		} else {
			every = max(every, treeQuiet)
		}
	}
	if entry.running || entry.status != nil && repo.SameRoot(entry.status.Root, root) && time.Since(entry.at) < every {
		c.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	entry.running, entry.cancel = true, cancel
	entry.changed = false
	started, generation := time.Now(), entry.generation
	read := c.read
	if read == nil {
		read = repo.ReadContext
	}
	c.mu.Unlock()
	go func() {
		status := read(ctx, root)
		cancel()
		c.mu.Lock()
		current := c.entries[key] == entry && !c.closed
		if current {
			entry.running, entry.cancel = false, nil
			// Unsupported or failed monitors retain ordinary polling, with one
			// retry per completed poll in case the filesystem has recovered.
			if entry.monitor == nil {
				entry.watchTried = false
			}
			current = generation == entry.generation
			if current && entry.status != nil && status.Revision != 0 && entry.status.Revision > status.Revision {
				current = false
			}
			if current {
				entry.status, entry.at = &status, started
			}
		}
		c.mu.Unlock()
		if current && notifier != nil {
			notifier.Wakeup()
		}
	}()
}

// An action's fresh result supersedes any earlier poll, including one whose
// subprocess completes just as cancellation arrives. Peers see it on this frame.
func (c *repoPollCache) publish(status repo.Status) {
	key := repoPollKey(status.Root)
	if key == "" {
		return
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	entry := c.entry(key)
	if entry.status != nil && entry.status.Revision > status.Revision {
		c.mu.Unlock()
		return
	}
	copy := cloneRepoStatus(status)
	entry.status, entry.at = &copy, time.Now()
	entry.generation++
	cancel := entry.cancel
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (c *repoPollCache) prune(roots map[string]bool) {
	c.mu.Lock()
	var cancel []context.CancelFunc
	for key, entry := range c.entries {
		if !roots[key] {
			delete(c.entries, key)
			if entry.monitor != nil {
				entry.monitor.close()
			}
			if entry.cancel != nil {
				cancel = append(cancel, entry.cancel)
			}
		}
	}
	c.mu.Unlock()
	for _, stop := range cancel {
		stop()
	}
}

func (c *repoPollCache) close() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	c.prune(nil)
}

func (w *Sessions) pruneRepoPolls() {
	roots := make(map[string]bool, len(w.list))
	for _, session := range w.list {
		if root := session.Workspace().Root; root != "" {
			roots[repoPollKey(root)] = true
		}
	}
	w.repoPolls.prune(roots)
}

// SetRepoStatus publishes a freshly read action result to live sessions still
// watching its worktree. Its initiating session may have moved or closed while
// Git was running; that must neither redirect the result nor delay its peers.
func (w *Sessions) SetRepoStatus(status repo.Status) {
	var peers []*Session
	for _, session := range w.list {
		root, ok := repo.Root(session.Workspace().Path)
		if ok && repo.SameRoot(status.Root, root) {
			peers = append(peers, session)
		}
	}
	if len(peers) == 0 {
		return
	}
	w.repoPolls.publish(status)
	for _, session := range peers {
		session.workspaceAt = time.Time{}
		session.Dirty = true
	}
}
