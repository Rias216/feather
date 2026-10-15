package core

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Rias216/feather/internal/browse"
	"github.com/Rias216/feather/internal/proc"
	"github.com/Rias216/feather/internal/repo"
	"github.com/Rias216/feather/internal/tiling"
)

// The sidebar is the answer to the one thing a terminal cannot tell you about
// an agent: what it is actually doing. A pane that has switched to the
// alternate screen shows a spinner and nothing else — not the tools it
// spawned, not how long it has been at it, not whether it is still producing
// anything. All of that is knowable from outside the program, and this is
// where it is gathered.

// samples is how many ticks of output rate the sparkline remembers. One a
// second, so this is the last three quarters of a minute.
const samples = 45

// quiet is how many seconds of silence separate a pane that is working from
// one that has stopped. See classify.
const quiet = 5

// childLimit is how many descendants one pane contributes to the tree. Past a
// handful the list stops being readable, and a build can fork hundreds.
const childLimit = 12

// SideTab is which face of the sidebar is showing.
type SideTab int

const (
	// SideTiles lists the tiles, and what each one has running under it.
	SideTiles SideTab = iota
	// SideActivity is the session's log: what opened, what exited, what rang.
	SideActivity
	// SideKeys is the keymap, always one glance away.
	SideKeys
	// SideBrowser is the agent browser.
	SideBrowser
	// SideApp is the native desktop app runner.
	SideApp
	// sideTabs is how many there are, for the key that cycles them.
	sideTabs
	// SideReview is a desktop-only diff view, outside the terminal tab cycle.
	SideReview
)

// Next is the tab after this one, wrapping.
func (t SideTab) Next() SideTab {
	if t >= sideTabs {
		return SideTiles
	}
	return (t + 1) % sideTabs
}

func (t SideTab) String() string {
	switch t {
	case SideReview:
		return "review"
	case SideApp:
		return "app"
	case SideBrowser:
		return "browser"
	case SideActivity:
		return "activity"
	case SideKeys:
		return "keys"
	default:
		return "tiles"
	}
}

func ParseSideTab(s string) SideTab {
	switch s {
	case "review":
		return SideReview
	case "app":
		return SideApp
	case "browser":
		return SideBrowser
	case "activity":
		return SideActivity
	case "keys":
		return SideKeys
	default:
		return SideTiles
	}
}

// Event is one line of the session log.
type Event struct {
	At    time.Time
	Pane  tiling.ID
	Level Level
	Text  string
}

// eventLimit is how much history the log keeps. It is a sidebar, not an audit
// trail; anything older has scrolled out of anyone's interest.
const eventLimit = 200

// Log records something worth seeing in the sidebar. Repeating the last line
// is collapsed rather than stacked, because a pane that rings twice a second
// should not push everything else off the list.
func (s *Session) Log(level Level, pane tiling.ID, format string, args ...any) {
	text := fmt.Sprintf(format, args...)
	if n := len(s.Events); n > 0 && s.Events[n-1].Text == text && s.Events[n-1].Pane == pane {
		s.Events[n-1].At = time.Now()
		s.Dirty = true
		return
	}
	s.Events = append(s.Events, Event{At: time.Now(), Pane: pane, Level: level, Text: text})
	if len(s.Events) > eventLimit {
		s.Events = s.Events[len(s.Events)-eventLimit:]
	}
	s.Dirty = true
}

// ---------------------------------------------------------------------------
// Sampling
// ---------------------------------------------------------------------------

// pulse is one pane's recent output rate, as a ring of bytes-per-tick.
type pulse struct {
	last   uint64
	values [samples]float64
	at     int
	cached []float64
	dirty  bool
}

func (p *pulse) push(total uint64) {
	// A restart resets the counter, and a negative delta would read as a spike.
	delta := float64(0)
	if total >= p.last {
		delta = float64(total - p.last)
	}
	p.last = total
	p.values[p.at] = delta
	p.at = (p.at + 1) % samples
	p.dirty = true
}

// Series is the ring straightened out, oldest first, scaled to 0..1 against its
// own busiest moment. Absolute byte counts mean nothing at a glance; the shape
// of the last minute does.
func (p *pulse) Series() []float64 {
	if !p.dirty && p.cached != nil {
		return p.cached
	}
	if p.cached == nil {
		p.cached = make([]float64, samples)
	}
	peak := 0.0
	for i := range samples {
		v := p.values[(p.at+i)%samples]
		if v > peak {
			peak = v
		}
		p.cached[i] = v
	}
	if peak > 0 {
		for i := range p.cached {
			// A square root keeps a quiet pane's trickle visible next to a build
			// that dumped a megabyte in one tick.
			p.cached[i] = min(1, sqrt(p.cached[i]/peak))
		}
	}
	p.dirty = false
	return p.cached
}

// quiet is how many ticks of silence it takes for a pane to stop reading as
// working. Three was too eager: agents pause to think, and a pane that flipped
// to "idle" between two lines of its own output made the panel look nervous.
func (p *pulse) recent(ticks int) float64 {
	total := 0.0
	for i := 0; i < ticks && i < samples; i++ {
		total += p.values[((p.at-1-i)%samples+samples)%samples]
	}
	return total
}

func sqrt(v float64) float64 {
	if v <= 0 {
		return 0
	}
	// Newton, three passes: plenty for a sparkline, and no import.
	x := v
	for range 6 {
		x = 0.5 * (x + v/x)
	}
	return x
}

// sample updates every pane's rate and refreshes the process tree beneath it.
// It runs once a second, from the tick every frontend already has.
func (s *Session) sample() {
	if s.activity == nil {
		s.activity = map[tiling.ID]*pulse{}
	}
	if s.states == nil {
		s.states = map[tiling.ID]*workState{}
	}
	if s.lines == nil {
		s.lines = map[tiling.ID]string{}
	}
	for _, p := range s.Panes {
		ring, ok := s.activity[p.ID]
		if !ok {
			ring = &pulse{last: p.Written()}
			s.activity[p.ID] = ring
		}
		ring.push(p.Written())
	}
	for id := range s.activity {
		if s.Pane(id) == nil {
			delete(s.activity, id)
		}
	}

	// Reading the process table costs about ten milliseconds, which is more
	// than a frame; it happens on a goroutine of its own and this tick uses
	// whatever the last one left behind. A tree that is a second stale is not a
	// tree anybody notices being stale.
	s.rescan()
	children := make(map[tiling.ID][]proc.Child, len(s.Panes))
	if table := s.procs.Load(); table != nil && table.Len() > 0 {
		for _, p := range s.Panes {
			if pid := p.PID(); pid > 0 && p.Running() {
				children[p.ID] = table.Descendants(pid, childLimit)
			}
		}
	}
	s.children = children

	// The last line and the condition are worked out together, because the
	// condition is partly read off the line.
	for _, p := range s.Panes {
		s.lines[p.ID] = p.LastLine()
	}
	for _, p := range s.Panes {
		next := s.classify(p.ID)
		if now, ok := s.states[p.ID]; !ok || now.state != next {
			s.states[p.ID] = &workState{state: next, since: time.Now()}
		}
	}
	for id := range s.states {
		if s.Pane(id) == nil {
			delete(s.states, id)
			delete(s.lines, id)
		}
	}

	s.readTree()
	s.Dirty = true
}

// treeBusy and treeQuiet are how often the working tree is re-read. git is a
// process, and asking it a question ten times a second because a spinner is
// spinning would be worse than not asking at all — but while an agent is
// writing files, the list is the whole point.
const (
	treeBusy  = 2 * time.Second
	treeQuiet = 15 * time.Second
)

// readTree refreshes the git status behind the panel, on a goroutine, at a rate
// that depends on whether anything is likely to be changing.
func (s *Session) readTree() {
	if !s.Sidebar && s.ViewLayout == nil && !s.SelectWithMouse {
		return
	}
	dir := s.Workspace().Path
	root, _ := repo.Root(dir)
	every := treeQuiet
	for _, p := range s.Panes {
		if w := s.Work(p.ID); s.Sidebar && (w == "working" || w == "running") {
			every = treeBusy
			break
		}
	}
	if s.sessions != nil {
		s.sessions.repoPolls.request(root, every, s.notifier)
		return
	}
	status := s.tree.Load()
	current := status != nil && (repo.SameRoot(status.Root, root) || !status.Git && root == "")
	if current && !s.treeAt.IsZero() && time.Since(s.treeAt) < every {
		return
	}
	if !s.treeScan.CompareAndSwap(false, true) {
		return
	}
	s.treeAt = time.Now()
	previous := s.tree.Load()
	go func() {
		defer s.treeScan.Store(false)
		status := repo.Read(dir)
		s.tree.CompareAndSwap(previous, &status)
		// The panel is only redrawn when something asks it to be, and this
		// arrived on nobody's frame.
		if s.notifier != nil {
			s.notifier.Wakeup()
		}
	}()
}

// Repo is the last reading of the working tree: the branch, how far it has
// drifted from its upstream, and every file the agents have touched. It is
// empty until the first read comes back, and for a session that is not in a
// repository at all.
func (s *Session) Repo() repo.Status {
	root := s.Workspace().Root
	if s.sessions != nil {
		shared := s.sessions.repoPolls.snapshot(root)
		if shared == nil {
			return repo.Status{}
		}
		if shared != s.treeShared {
			status := cloneRepoStatus(*shared)
			s.tree.Store(&status)
			s.treeShared = shared
		}
	}
	if status := s.tree.Load(); status != nil {
		if root == "" || !repo.SameRoot(status.Root, root) {
			return repo.Status{}
		}
		return *status
	}
	return repo.Status{}
}

// Refresh status.
func (s *Session) SetRepoStatus(status repo.Status) {
	if s.sessions != nil {
		s.sessions.SetRepoStatus(status)
		return
	}
	root, ok := repo.Root(s.Workspace().Path)
	if !ok || !repo.SameRoot(status.Root, root) {
		return
	}
	s.tree.Store(&status)
	s.treeAt = time.Now()
	s.workspaceAt = time.Time{}
	s.Dirty = true
}

// rescan starts a process-table read unless one is already running. One
// snapshot serves every pane; taking one each would walk the whole table once
// per tile, and the table is the expensive part.
//
// The goroutine touches nothing but the two atomics, so it needs no lock and
// nothing needs to wait for it — including a session that has already ended.
func (s *Session) rescan() {
	if s.sessions != nil {
		if table := s.sessions.procs.Load(); table != nil {
			s.procs.Store(table)
		}
		return
	}
	if !s.scanning.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer s.scanning.Store(false)
		s.procs.Store(proc.NewTable(proc.Snapshot()))
	}()
}

// Pulse is a pane's recent output rate, oldest sample first, scaled to 0..1.
func (s *Session) Pulse(id tiling.ID) []float64 {
	if ring, ok := s.activity[id]; ok {
		return ring.Series()
	}
	return nil
}

// Children is what a pane's program has running underneath it: the greps, the
// language servers, the sub-agents. Empty for a pane that spawned nothing, and
// for one feather could not read the process table for.
func (s *Session) Children(id tiling.ID) []proc.Child { return s.children[id] }

// workState is a pane's condition and the moment it entered it.
type workState struct {
	state string
	since time.Time
}

// Work is what a pane looks like it is doing, in one word:
//
//	working   bytes are arriving
//	running   nothing is being printed, but something is running underneath
//	waiting   quiet, and the last thing it said was a question
//	idle      quiet, with nothing to say for itself
//	exited    the program has gone
//
// Only "waiting" is a guess. It is the guess worth making: the whole difficulty
// of watching several agents at once is that the one that needs you is the one
// that stopped moving, and every other signal in the window rewards the ones
// that are still going.
func (s *Session) Work(id tiling.ID) string {
	if w, ok := s.states[id]; ok {
		return w.state
	}
	if s.Pane(id) == nil {
		return ""
	}
	return s.classify(id)
}

// WorkSince is how long a pane has been in its current condition. Zero for a
// pane that has not been sampled yet, which is a pane less than a tick old.
func (s *Session) WorkSince(id tiling.ID) time.Duration {
	if w, ok := s.states[id]; ok && !w.since.IsZero() {
		return time.Since(w.since)
	}
	return 0
}

// Line is the last thing a pane printed, as of the most recent tick.
func (s *Session) Line(id tiling.ID) string { return s.lines[id] }

func (s *Session) classify(id tiling.ID) string {
	p := s.Pane(id)
	if p == nil {
		return ""
	}
	if !p.Running() {
		return "exited"
	}
	if ring, ok := s.activity[id]; ok && ring.recent(quiet) > 0 {
		return "working"
	}
	if asking(s.lines[id]) {
		return "waiting"
	}
	if len(s.children[id]) > 0 {
		return "running"
	}
	return "idle"
}

// prompts are the shapes a program takes when it has stopped to ask something.
// They are deliberately few: a false "waiting" sends someone to a pane that did
// not want them, and doing that twice teaches them to ignore the panel.
var prompts = []string{
	"(y/n)", "[y/n]", "(yes/no)", "y/n]", "[y/n/a]",
	"do you want", "would you like", "shall i", "may i",
	"press enter", "press any key", "continue?", "proceed?",
	"waiting for", "awaiting", "your input", "choose an option",
	"1)", "› 1.", "overwrite?", "are you sure",
}

var promptBytes = func() [][]byte {
	out := make([][]byte, len(prompts))
	for i, p := range prompts {
		out[i] = []byte(p)
	}
	return out
}()

// asking reports whether a line reads as a question put to a person. A trailing
// question mark is the strong signal; the rest are the phrasings agents reach
// for when they want a yes.
func asking(line string) bool {
	line = strings.TrimSpace(line)
	if line == "" {
		return false
	}
	// Agents draw a box around the question as often as not, so a trailing
	// border character should not hide the mark that matters.
	trimmed := strings.TrimRight(line, " │┃|╎┆▌")
	if strings.HasSuffix(strings.TrimSpace(trimmed), "?") {
		return true
	}
	var stackBuf [256]byte
	var lowerBytes []byte
	if len(line) <= len(stackBuf) {
		lowerBytes = stackBuf[:len(line)]
		for i := 0; i < len(line); i++ {
			c := line[i]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			lowerBytes[i] = c
		}
	} else {
		lower := strings.ToLower(line)
		for _, hint := range prompts {
			if strings.Contains(lower, hint) {
				return true
			}
		}
		return false
	}
	for _, hint := range promptBytes {
		if bytes.Contains(lowerBytes, hint) {
			return true
		}
	}
	return false
}

// Attention is the pane most in need of a person, and whether there is one at
// all. The order is the order anybody would walk the window in: something that
// died, then something that asked and has been waiting longest, then something
// that rang.
func (s *Session) Attention() (tiling.ID, bool) {
	var best tiling.ID
	rank, longest := 0, time.Duration(0)
	for _, id := range s.Order() {
		p := s.Pane(id)
		if p == nil {
			continue
		}
		score := 0
		switch {
		case !p.Running():
			score = 3
		case s.Work(id) == "waiting":
			score = 2
		case p.Bell:
			score = 1
		}
		if score == 0 {
			continue
		}
		waited := s.WorkSince(id)
		if score > rank || (score == rank && waited > longest) {
			best, rank, longest = id, score, waited
		}
	}
	return best, rank > 0
}

// Waiting counts the panes that have stopped and want something.
func (s *Session) Waiting() int {
	n := 0
	for _, id := range s.Order() {
		if p := s.Pane(id); p != nil && (!p.Running() || s.Work(id) == "waiting") {
			n++
		}
	}
	return n
}

// ---------------------------------------------------------------------------
// Where the session is
// ---------------------------------------------------------------------------

// Workspace is the directory feather was started in and, when there is one, the
// branch checked out in it. It names the session in the sidebar, because that
// is what everything in the session is about.
type Workspace struct {
	Name   string
	Path   string
	Branch string
	Root   string
}

func (s *Session) Workspace() Workspace {
	dir := s.cwd
	if dir == "" {
		dir, _ = os.Getwd()
		s.cwd = dir
	}
	if s.workspace.Path != dir || time.Since(s.workspaceAt) >= time.Second {
		root, _ := repo.Root(dir)
		s.workspace = Workspace{Name: filepath.Base(dir), Path: dir, Branch: branchOf(dir), Root: root}
		s.workspaceAt = time.Now()
	}
	return s.workspace
}

// branchOf reads the checked-out branch straight out of .git/HEAD, walking up
// to the repository root. Shelling out to git for a label drawn every frame
// would be absurd, and this is the whole of what git does for the answer.
func branchOf(dir string) string {
	for range 24 {
		head := filepath.Join(dir, ".git", "HEAD")
		if data, err := os.ReadFile(head); err == nil {
			text := strings.TrimSpace(string(data))
			if ref, ok := strings.CutPrefix(text, "ref: refs/heads/"); ok {
				return ref
			}
			// A detached head: the commit is the most useful thing to show.
			if len(text) >= 7 {
				return text[:7]
			}
			return ""
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
	return ""
}

// Uptime is how long the session has been open.
func (s *Session) Uptime() time.Duration { return time.Since(s.started) }

// ---------------------------------------------------------------------------
// Launchers
// ---------------------------------------------------------------------------

// Launcher is one thing the sidebar offers to open: an agent that is on PATH, a
// preset, or the browser. It is the short list — the palette has everything.
type Launcher struct {
	Kind   string // "agent" | "preset" | "browser"
	Name   string
	Icon   string
	Key    string
	Accent string
	Ready  bool
}

// Launchers is the row of one-click openers under the tile list. Anything that
// cannot actually start is still listed, greyed, because knowing an agent is
// missing is more useful than wondering where it went.
func (s *Session) Launchers() []Launcher {
	out := make([]Launcher, 0, len(s.Cfg.Agents)+len(s.Cfg.Presets)+1)
	for _, a := range s.Cfg.Agents {
		argv := a.Command(s.Cfg.Shell)
		ready := len(argv) > 0
		if ready {
			ready = s.executableReady(argv[0])
		}
		out = append(out, Launcher{
			Kind: "agent", Name: a.Name, Icon: a.Icon, Key: a.Key,
			Accent: hexOf(a.Accent, s.Cfg.Theme.Accent), Ready: ready,
		})
	}
	out = append(out, Launcher{
		Kind: "browser", Name: "browser", Icon: "◍", Key: "b",
		Accent: hexOf(nil, s.Cfg.Theme.Accent), Ready: true,
	})
	for _, p := range s.Cfg.Presets {
		out = append(out, Launcher{Kind: "preset", Name: p.Name, Icon: "▣", Ready: true})
	}
	return out
}

type executableResult struct {
	found bool
	at    time.Time
}

type executableAvailability struct {
	result   atomic.Pointer[executableResult]
	checking atomic.Bool
}

func (s *Session) executableReady(bin string) bool {
	path, ext := os.Getenv("PATH"), os.Getenv("PATHEXT")
	if s.executables == nil || path != s.executablePath || ext != s.executableExt || s.cwd != s.executableDir {
		s.executables = map[string]*executableAvailability{}
		s.executablePath, s.executableExt, s.executableDir = path, ext, s.cwd
	}
	availability := s.executables[bin]
	if availability == nil {
		_, found := configWhich(bin)
		availability = &executableAvailability{}
		availability.result.Store(&executableResult{found: found, at: time.Now()})
		s.executables[bin] = availability
	}
	result := availability.result.Load()
	if time.Since(result.at) >= 30*time.Second && availability.checking.CompareAndSwap(false, true) {
		go func() {
			defer availability.checking.Store(false)
			_, found := configWhich(bin)
			availability.result.Store(&executableResult{found: found, at: time.Now()})
			if s.notifier != nil {
				s.notifier.Wakeup()
			}
		}()
	}
	return result.found
}

// Bookmarks are the addresses a browser tile offers before it has been pointed
// anywhere: whatever the config lists, plus the local server most projects run.
func (s *Session) Bookmarks() []string { return s.Cfg.Browser.Bookmarks }

// PrettyURL is an address the way a browser shows one.
func PrettyURL(raw string) string { return browse.Pretty(raw) }
