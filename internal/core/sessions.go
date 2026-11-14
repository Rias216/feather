package core

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/proc"
	"github.com/Rias216/feather/internal/tiling"
)

// Sessions is several sessions in one window. Each one owns its own layout,
// its own panes and its own working directory, and they keep running whether
// or not you are looking at them — switching is a change of what is on screen,
// never a restart.
//
// One session is still the ordinary case, and a list with one session in it
// behaves exactly as feather did before there were any.
type Sessions struct {
	cfg      *config.Config
	notifier *Notifier

	list   []*Session
	active int

	// Callbacks a frontend wants on every session, including the ones that do
	// not exist yet. A session opened three hours in has to feed the same
	// terminals as the one the window started with.
	onOutput     OutputSink
	onPaneClosed func(tiling.ID)

	// area is the whole grid, kept so a session opened later can be sized
	// before its first pane starts rather than after.
	area image.Rectangle
	// The operating system process table is shared by all sessions in a window.
	procs     atomic.Pointer[proc.Table]
	scanning  atomic.Bool
	repoPolls repoPollCache
}

// paneIDs hands out pane identifiers unique across every session in the
// process. Two sessions each numbering their panes from one would make an exit
// ambiguous, and the notifier that carries exits is shared between them.
var paneIDs atomic.Int64

func nextPaneID() tiling.ID { return tiling.ID(paneIDs.Add(1)) }

// NewSessions opens a list with one empty session in it.
func NewSessions(cfg *config.Config, n *Notifier) *Sessions {
	first := NewSession(cfg, n)
	w := &Sessions{cfg: cfg, notifier: n, list: []*Session{first}}
	first.Name = defaultSessionName()
	first.sessions = w
	return w
}

// defaultSessionName is the directory feather was started in, which is what
// anyone would call this session if they had to name it themselves.
func defaultSessionName() string {
	cwd, err := os.Getwd()
	if err != nil || cwd == "" {
		return "session"
	}
	name := filepath.Base(cwd)
	if name == "." || name == string(filepath.Separator) {
		return "session"
	}
	return name
}

// Active is the session on screen. There is always one.
func (w *Sessions) Active() *Session { return w.list[w.active] }

// All is every session, in the order the rail lists them.
func (w *Sessions) All() []*Session { return w.list }

// Index is where the active session sits in that list.
func (w *Sessions) Index() int { return w.active }

// Watch records the callbacks every session should carry, now and later. It
// has to run before the first pane opens, or the first thing a child prints
// goes nowhere.
func (w *Sessions) Watch(onOutput OutputSink, onPaneClosed func(tiling.ID)) {
	w.onOutput, w.onPaneClosed = onOutput, onPaneClosed
	for _, s := range w.list {
		s.OnOutput, s.OnPaneClosed = onOutput, onPaneClosed
	}
}

// Resize sizes every session, not only the one on screen. A session you are
// not looking at is still running programs that would be very surprised to
// find the window had changed shape while they were away.
func (w *Sessions) Resize(area image.Rectangle) {
	w.area = area
	for _, s := range w.list {
		s.OnResize(area)
	}
}

// New opens another session and switches to it, holding whatever the config
// says a fresh session should contain.
func (w *Sessions) New() *Session {
	previous := w.Active()
	s := NewSession(w.cfg, w.notifier)
	s.sessions = w
	s.Name = w.freeName()
	s.OnOutput, s.OnPaneClosed = w.onOutput, w.onPaneClosed
	// Everything else on screen keeps its shape across a switch, so a new
	// session inherits the chrome rather than opening with it all shut. The
	// directory is inherited quietly: it is where you already were, which is
	// not news worth a line in the status bar.
	s.Rail, s.Sidebar, s.SideTab = previous.Rail, previous.Sidebar, previous.SideTab
	if previous.ViewLayout != nil {
		view := *previous.ViewLayout
		s.ViewLayout = &view
	}
	s.cwd = previous.Workspace().Path
	if !w.area.Empty() {
		s.OnResize(w.area)
	}

	w.list = append(w.list, s)
	w.active = len(w.list) - 1
	// Going from one session to two makes room for the rail, which takes
	// columns from every session's tiles, not only this one's.
	w.retile()

	if w.cfg.DefaultPreset != "" {
		if err := s.OpenPreset(w.cfg.DefaultPreset); err == nil {
			return s
		}
	}
	if _, err := s.OpenAgent("shell", nil); err != nil {
		s.Say(Error, "%v", err)
	}
	return s
}

// freeName is the next unused "session N", counting from two because the first
// session is named after the directory instead.
func (w *Sessions) freeName() string {
	for n := 2; ; n++ {
		name := fmt.Sprintf("session %d", n)
		taken := false
		for _, s := range w.list {
			if s.Name == name {
				taken = true
				break
			}
		}
		if !taken {
			return name
		}
	}
}

// Rename gives a session a name of its own. Blank input is ignored: a session
// with no name is one nobody can pick out of the rail.
func (w *Sessions) Rename(i int, name string) {
	name = strings.TrimSpace(name)
	if i < 0 || i >= len(w.list) || name == "" {
		return
	}
	w.list[i].Name = name
	w.list[i].Dirty = true
}

// Select puts the nth session on screen. Out of range does nothing, which is
// what a rail holding a stale index needs it to do.
func (w *Sessions) Select(i int) {
	if i < 0 || i >= len(w.list) || i == w.active {
		return
	}
	w.active = i
	// It may have been resized while it was away.
	w.Active().Relayout()
	w.Active().Dirty = true
}

// Step walks along the rail, wrapping, so one key reaches the whole list.
func (w *Sessions) Step(delta int) {
	n := len(w.list)
	if n < 2 {
		return
	}
	w.Select(((w.active+delta)%n + n) % n)
}

// Move puts a session at another rail position without changing the active one.
func (w *Sessions) Move(from, to int) {
	if from < 0 || to < 0 || from >= len(w.list) || to >= len(w.list) || from == to {
		return
	}
	active, moved := w.Active(), w.list[from]
	if from < to {
		copy(w.list[from:to], w.list[from+1:to+1])
	} else {
		copy(w.list[to+1:from+1], w.list[to:from])
	}
	w.list[to] = moved
	for i, session := range w.list {
		if session == active {
			w.active = i
		}
		session.Dirty = true
	}
}

// Close shuts a session and everything running in it. Closing the last one is
// how feather quits: a list with no sessions is not a thing anyone can look at.
func (w *Sessions) Close(i int) {
	if i < 0 || i >= len(w.list) {
		return
	}
	if len(w.list) == 1 {
		w.list[0].Quit = true
		return
	}
	w.list[i].Shutdown()
	w.list = append(w.list[:i], w.list[i+1:]...)
	w.pruneRepoPolls()
	switch {
	case w.active >= len(w.list):
		w.active = len(w.list) - 1
	case i < w.active:
		w.active--
	}
	w.retile()
}

// retile re-lays every session. The rail appears with the second session and
// goes again with the last, and either way the tiles in every session have a
// different number of columns to fit into afterwards.
func (w *Sessions) retile() {
	for _, s := range w.list {
		s.Relayout()
	}
}

// Peers is where this session sits in the window and how many there are, so a
// frontend can say "2 of 3" without reaching into the list itself. A session
// standing on its own is the only one there is.
func (s *Session) Peers() (index, total int) {
	if s.sessions == nil {
		return 0, 1
	}
	for i, other := range s.sessions.list {
		if other == s {
			return i, len(s.sessions.list)
		}
	}
	return s.sessions.active, len(s.sessions.list)
}

// Owner is the session a pane belongs to, which is how an exit arriving on the
// shared notifier finds its way home.
func (w *Sessions) Owner(id tiling.ID) *Session {
	for _, s := range w.list {
		if s.Pane(id) != nil {
			return s
		}
	}
	return nil
}

// Tick advances every session. Ages, sparklines and process trees carry on in
// the ones nobody is watching, because being able to look away is the point.
func (w *Sessions) Tick() {
	w.pruneRepoPolls()
	if w.scanning.CompareAndSwap(false, true) {
		go func() {
			defer w.scanning.Store(false)
			w.procs.Store(proc.NewTable(proc.Snapshot()))
		}()
	}
	for _, s := range w.list {
		s.OnTick()
	}
}

// Wake refreshes every session's view of what its panes have been up to.
func (w *Sessions) Wake() {
	for _, s := range w.list {
		s.OnWake()
	}
}

// Exit routes a finished program to the session that started it.
func (w *Sessions) Exit(info ExitInfo) {
	if s := w.Owner(info.Pane); s != nil {
		s.OnExit(info)
	}
	// Otherwise its session has already been closed, and there is nobody left
	// the news would mean anything to.
}

// Dirty reports whether anything anywhere needs redrawing. A background
// session that has just lost a pane still changes what the rail should say.
func (w *Sessions) Dirty() bool {
	for _, s := range w.list {
		if s.Dirty {
			return true
		}
	}
	return false
}

// Clean clears the flag everywhere, once a frame has gone out.
func (w *Sessions) Clean() {
	for _, s := range w.list {
		s.Dirty = false
	}
}

// Quitting reports whether anything has asked feather to stop.
func (w *Sessions) Quitting() bool {
	for _, s := range w.list {
		if s.Quit {
			return true
		}
	}
	return false
}

// Shutdown closes every session.
func (w *Sessions) Shutdown() {
	w.repoPolls.close()
	for _, s := range w.list {
		s.Shutdown()
	}
}
