// Package core owns the running session: the panes, the layout tree and every
// action that can be taken on them. It knows nothing about how it is drawn, so
// the terminal frontend and the window frontend can share all of it.
package core

import (
	"fmt"
	"github.com/Rias216/feather/internal/config"
	"image/color"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	pty "github.com/aymanbagabas/go-pty"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"

	"github.com/Rias216/feather/internal/tiling"
)

// inputBuffer is how much of a pane's pending input is moved to the pty in one
// go. It is generously sized on purpose: the emulator's input pipe blocks the
// caller until a reader drains it, and a paste that fits in a single read never
// makes a keystroke wait behind it.
const inputBuffer = 64 << 10

type Status int

const (
	Running Status = iota
	Exited
)

// Launch kind
type Kind int

const (
	KindTerm Kind = iota
	KindBrowser
)

func (k Kind) String() string {
	if k == KindBrowser {
		return "browser"
	}
	return "term"
}

// Spec is everything needed to start — or restart — a pane.
type Spec struct {
	Kind  Kind
	Label string
	// Name is the tile's own name — a short word picked for it when it opens,
	// so a wall of identical labels still has something to call each pane by.
	// It lives on the spec rather than the pane so that a restart keeps it.
	Name string
	Icon string
	Argv []string
	Dir  string
	Env  map[string]string
	// Browser request
	URL string
}

// Pane is one tile: a pseudo-terminal, the emulator interpreting its output,
// and the little bit of state feather draws around it.
//
// Two locks, and never both at once. screenMu guards the emulator, which the
// output pump writes and whoever is drawing reads. stateMu guards the small
// facts below it, which the emulator's callbacks set from inside a
// screenMu-held write — so a callback may take stateMu, and nothing holding
// stateMu may ever reach for screenMu.
type Pane struct {
	Generation uint64
	onExit     func()
	closed     atomic.Bool
	ID         tiling.ID
	Spec       Spec
	Accent     color.RGBA

	tty         pty.Pty
	cmd         *pty.Cmd
	ptyMu       sync.Mutex
	ttyTimer    *time.Timer
	lastTTYCols int
	lastTTYRows int
	// tee mirrors the child's output to a second consumer; see SpawnOptions.
	tee OutputSink
	// outputDone interrupts a window frontend waiting for parser credit. It
	// closes before PTY teardown, independently of the UI/session goroutine.
	outputDone chan struct{}
	// input is the emulator's own input pipe, held so that closing the pane can
	// unblock the input pump. Emulator.Close would do it too, but it also flips
	// a flag the pump reads without synchronisation.
	input *io.PipeWriter

	screenMu sync.Mutex
	emu      *vt.Emulator

	stateMu     sync.Mutex
	status      Status
	exitCode    int
	exitErr     string
	title       string
	displayName string
	workDir     string
	cursorOn    bool
	// bellPending is set by the emulator's callback and cleared by whoever
	// draws, which is how a bell in an unfocused pane leaves a mark.
	bellPending bool
	// mouseModes tracks which of the mouse reporting modes the child has asked
	// for; any of them means the mouse belongs to the child.
	mouseModes map[ansi.DECMode]bool
	cols, rows int
	// scroll is how many lines back from the live edge the view is sitting.
	scroll int

	// pid is the child's process id, kept so the process tree below it can be
	// found after the command itself has been replaced by a restart.
	pid int
	// started is when the pane's program began, for the age shown in the
	// sidebar. A restart resets it, because that is the run being watched.
	started time.Time
	// written counts every byte the child has produced. The sidebar samples the
	// difference between ticks, which is the closest thing to "is it working?"
	// that can be known from outside a program.
	written uint64

	// Owned by whichever goroutine drives the UI, never by the pty pumps.
	Marked   bool
	Activity bool
	Bell     bool
}

// Notifier is how panes tell the session something happened. Wake carries no
// information and may be coalesced; Exits must not be lost, so it is buffered.
type Notifier struct {
	Wake  chan struct{}
	Exits chan ExitInfo
}

type ExitInfo struct {
	Generation uint64
	Pane       tiling.ID
	Code       int
	Err        string
}

func NewNotifier() *Notifier {
	return &Notifier{
		Wake:  make(chan struct{}, 1),
		Exits: make(chan ExitInfo, 64),
	}
}

// Wakeup nudges the UI. Dropping a nudge is harmless: the next draw shows
// everything that has arrived, and a draw is always pending after one.
func (n *Notifier) Wakeup() {
	select {
	case n.Wake <- struct{}{}:
	default:
	}
}

// SpawnOptions is everything Spawn needs. It is a struct because the list grew
// past the point where positional arguments were readable.
type SpawnOptions struct {
	OnExit     func()
	Generation uint64
	Theme      *config.Theme
	ID         tiling.ID
	Spec       Spec
	Accent     color.RGBA
	Cols, Rows int
	Scrollback int
	Notifier   *Notifier
	// Tee, when set, receives a copy of everything the child writes. Window
	// mode uses it to feed terminals that do their own emulation. It is called
	// from the output pump after releasing screenMu. It may apply backpressure
	// until done closes; it must never wait for the session goroutine to close.
	Tee OutputSink
}

// OutputSink consumes raw PTY bytes. A sink that waits for downstream capacity
// must select on done so closing/restarting a pane always unblocks its pump.
type OutputSink func(id tiling.ID, generation uint64, data []byte, done <-chan struct{})

// Spawn terminal
func Spawn(o SpawnOptions) (*Pane, error) {
	spec, n := o.Spec, o.Notifier
	id := o.ID
	if spec.Kind == KindBrowser {
		return nil, fmt.Errorf("browser belongs in the sidebar")
	}
	if len(spec.Argv) == 0 {
		return nil, fmt.Errorf("no command to run")
	}
	cols, rows := max(o.Cols, 1), max(o.Rows, 1)

	tty, err := pty.New()
	if err != nil {
		return nil, fmt.Errorf("opening a pty: %w", err)
	}
	if err := tty.Resize(cols, rows); err != nil {
		tty.Close()
		return nil, fmt.Errorf("sizing the pty: %w", err)
	}

	p := &Pane{
		ID:         id,
		Generation: o.Generation, onExit: o.OnExit, workDir: spec.Dir,
		Spec:        spec,
		Accent:      o.Accent,
		tee:         o.Tee,
		outputDone:  make(chan struct{}),
		emu:         vt.NewEmulator(cols, rows),
		tty:         tty,
		cursorOn:    true,
		mouseModes:  map[ansi.DECMode]bool{},
		cols:        cols,
		rows:        rows,
		lastTTYCols: cols,
		lastTTYRows: rows,
		started:     time.Now(),
	}
	p.emu.SetScrollbackSize(o.Scrollback)
	if o.Theme != nil {
		p.emu.SetDefaultForegroundColor(o.Theme.Text)
		p.emu.SetDefaultBackgroundColor(o.Theme.Surface)
		p.emu.SetDefaultCursorColor(o.Theme.Accent)
		for i := 0; i < 256; i++ {
			p.emu.SetIndexedColor(i, config.ANSI(i))
		}
	}
	// The emulator's input side is an io.Pipe, which is safe to close from any
	// goroutine. If that ever stops being true, closing simply leaves the input
	// pump to end when the pty does.
	if pw, ok := p.emu.InputPipe().(*io.PipeWriter); ok {
		p.input = pw
	}
	// Callbacks fire from the output pump, inside a screenMu write, so they may
	// only take stateMu. Setting them here, before anything runs, needs no lock.
	p.emu.SetCallbacks(vt.Callbacks{
		Bell:  func() { p.setState(func() { p.bellPending = true }) },
		Title: func(s string) { p.setState(func() { p.title = strings.TrimSpace(s); p.displayName = "" }) },
		WorkingDirectory: func(s string) {
			hostname, _ := os.Hostname()
			if u, e := url.Parse(s); e == nil && u.Scheme == "file" && (u.Host == "" || u.Host == "localhost" || strings.EqualFold(u.Host, hostname)) {
				dir := filepath.FromSlash(u.Path)
				if len(dir) > 2 && dir[0] == '\\' && dir[2] == ':' {
					dir = dir[1:]
				}
				if d, e := ResolveDirectory(spec.Dir, dir); e == nil {
					p.setState(func() { p.workDir = d })
				}
			}
		},
		CursorVisibility: func(v bool) { p.setState(func() { p.cursorOn = v }) },
		EnableMode:       func(m ansi.Mode) { p.setMode(m, true) },
		DisableMode:      func(m ansi.Mode) { p.setMode(m, false) },
	})

	cmd := tty.Command(spec.Argv[0], spec.Argv[1:]...)
	cmd.Env = buildEnv(id, spec.Env)
	if spec.Dir != "" {
		info, e := os.Stat(spec.Dir)
		if e != nil || !info.IsDir() {
			tty.Close()
			return nil, fmt.Errorf("invalid working directory %q", spec.Dir)
		}
		cmd.Dir = spec.Dir
	}
	if err := cmd.Start(); err != nil {
		tty.Close()
		return nil, fmt.Errorf("starting %q: %w", strings.Join(spec.Argv, " "), err)
	}
	p.cmd = cmd
	if cmd.Process != nil {
		p.pid = cmd.Process.Pid
	}

	go p.pumpOutput(n)
	go p.pumpInput()
	go p.awaitExit(n)
	return p, nil
}

// PID is the process id of the pane's own program, or zero for a pane that
// never had one.
func (p *Pane) PID() int { return p.pid }

// Age is how long the pane's current program has been running.
func (p *Pane) Age() time.Duration {
	if p.started.IsZero() {
		return 0
	}
	return time.Since(p.started)
}

// Written is how many bytes the child has produced since it started. Sampling
// the difference is how the sidebar tells a working agent from a waiting one.
func (p *Pane) Written() uint64 {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	return p.written
}

// pumpOutput moves bytes from the child into the emulator. This is the only
// writer of screen state.
func (p *Pane) pumpOutput(n *Notifier) {
	buf := make([]byte, 32<<10)
	for {
		count, err := p.tty.Read(buf)
		if count > 0 {
			p.screenMu.Lock()
			_, _ = p.emu.Write(buf[:count])
			p.screenMu.Unlock()
			p.setState(func() { p.written += uint64(count) })
			if p.tee != nil && !p.closed.Load() {
				p.tee(p.ID, p.Generation, buf[:count], p.outputDone)
			}
			n.Wakeup()
		}
		if err != nil {
			return
		}
	}
}

// pumpInput moves whatever has been typed at the pane into the child. It takes
// no lock on purpose: the emulator's Read touches only its input pipe, and
// holding the screen lock across a blocking read would stop the child's output
// from being processed at all.
func (p *Pane) pumpInput() {
	buf := make([]byte, inputBuffer)
	for {
		count, err := p.emu.Read(buf)
		if count > 0 {
			if _, werr := p.tty.Write(buf[:count]); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (p *Pane) awaitExit(n *Notifier) {
	err := p.cmd.Wait()
	if p.onExit != nil {
		p.onExit()
	}
	info := ExitInfo{Pane: p.ID, Generation: p.Generation}
	switch {
	case p.cmd.ProcessState != nil:
		info.Code = p.cmd.ProcessState.ExitCode()
	case err != nil:
		// The process never reported a status of its own, so all we can say is
		// that something went wrong, and what.
		info.Code, info.Err = 1, err.Error()
	}
	p.setState(func() {
		p.status = Exited
		p.exitCode, p.exitErr = info.Code, info.Err
	})

	select {
	case n.Exits <- info:
	default:
	}
	n.Wakeup()
}

// ---------------------------------------------------------------------------
// Reading the screen
// ---------------------------------------------------------------------------

// Screen is a borrowed view of a pane's emulator. The cells it hands out point
// straight into the live buffer, so it is valid only inside the Read call that
// produced it — copy anything that needs to outlive that.
type Screen struct {
	emu     *vt.Emulator
	scroll  int
	history int
}

func (s *Screen) Cols() int { return s.emu.Width() }
func (s *Screen) Rows() int { return s.emu.Height() }

// CellAt returns the cell at a viewport position, following the pane's scroll
// offset back into the scrollback where the viewport has moved off the live
// edge.
func (s *Screen) CellAt(x, y int) *uv.Cell {
	if s.scroll == 0 {
		return s.emu.CellAt(x, y)
	}
	line := s.history - s.scroll + y
	if line < s.history {
		return s.emu.ScrollbackCellAt(x, line)
	}
	return s.emu.CellAt(x, line-s.history)
}

// Cursor is where the child's cursor sits in the viewport.
func (s *Screen) Cursor() uv.Position { return s.emu.CursorPosition() }

// Read runs f with exclusive access to the pane's screen. Every read of
// emulator state belongs inside it: a cell pointer taken out from under the
// lock and dereferenced outside it races with the output pump.
func (p *Pane) Read(f func(*Screen)) {
	if p.emu == nil {
		return
	}
	scroll := p.Scroll()
	p.screenMu.Lock()
	defer p.screenMu.Unlock()
	f(&Screen{emu: p.emu, scroll: scroll, history: p.emu.ScrollbackLen()})
}

// Text extracts the characters between two viewport positions, inclusive of
// both, which is what a selection covers.
func (p *Pane) Text(fromRow, fromCol, toRow, toCol int) string {
	var b strings.Builder
	p.Read(func(s *Screen) {
		cols := s.Cols()
		for row := fromRow; row <= toRow; row++ {
			start, end := 0, cols-1
			if row == fromRow {
				start = fromCol
			}
			if row == toRow {
				end = min(toCol, cols-1)
			}
			var line strings.Builder
			for x := start; x <= end; x++ {
				if cell := s.CellAt(x, row); cell != nil && cell.Content != "" {
					line.WriteString(cell.Content)
				} else {
					line.WriteByte(' ')
				}
			}
			// Trailing blanks are padding, not content anybody wants pasted.
			b.WriteString(strings.TrimRight(line.String(), " "))
			if row != toRow {
				b.WriteByte('\n')
			}
		}
	})
	return b.String()
}

// LastLine is the most recent line a pane has anything on. The panel shows it
// beside the tile's name: a sparkline says a pane is busy, and this says what
// it is busy with, which is the question anyone actually has.
func (p *Pane) LastLine() string {
	var out string
	p.Read(func(s *Screen) {
		cols, rows := s.Cols(), s.Rows()
		cursor := s.Cursor()
		// Start at the cursor rather than the bottom: a full-screen program
		// leaves its status bar below the line it just wrote, and everything
		// under the cursor in an ordinary one is blank anyway.
		from := min(max(cursor.Y, 0), rows-1)
		for row := from; row >= 0 && row > from-rows; row-- {
			var line strings.Builder
			for x := range cols {
				if cell := s.CellAt(x, row); cell != nil && cell.Content != "" {
					line.WriteString(cell.Content)
				} else {
					line.WriteByte(' ')
				}
			}
			if text := strings.TrimSpace(line.String()); text != "" {
				out = text
				return
			}
		}
	})
	return out
}

// CursorPosition is where the cursor should be drawn, and whether it should be
// drawn at all. Scrolled back, it is off-screen and is not.
func (p *Pane) CursorPosition() (uv.Position, bool) {
	if p.emu == nil || !p.CursorVisible() || p.Scroll() > 0 || !p.Running() {
		return uv.Position{}, false
	}
	var pos uv.Position
	p.Read(func(s *Screen) { pos = s.Cursor() })
	return pos, true
}

// ScrollbackLen is how many lines of history the pane is holding.
func (p *Pane) ScrollbackLen() int {
	if p.emu == nil {
		return 0
	}
	p.screenMu.Lock()
	defer p.screenMu.Unlock()
	return p.emu.ScrollbackLen()
}

// AltScreen reports whether the child has switched to the alternate screen,
// which is how full-screen programs announce themselves.
func (p *Pane) AltScreen() bool {
	if p.emu == nil {
		return false
	}
	p.screenMu.Lock()
	defer p.screenMu.Unlock()
	return p.emu.IsAltScreen()
}

// ---------------------------------------------------------------------------
// Small facts, behind stateMu
// ---------------------------------------------------------------------------

func (p *Pane) setState(f func()) {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	f()
}

// TakeBell reports whether the child rang the bell since the last check, and
// clears it.
func (p *Pane) TakeBell() bool {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	rang := p.bellPending
	p.bellPending = false
	return rang
}

func (p *Pane) setMode(m ansi.Mode, on bool) {
	dec, ok := m.(ansi.DECMode)
	if !ok {
		return
	}
	switch dec {
	case ansi.ModeMouseX10, ansi.ModeMouseNormal, ansi.ModeMouseButtonEvent, ansi.ModeMouseAnyEvent:
		p.setState(func() { p.mouseModes[dec] = on })
	}
}

// Status reports whether the child is still running, and how it ended if not.
func (p *Pane) Status() (Status, int, string) {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	return p.status, p.exitCode, p.exitErr
}

func (p *Pane) Running() bool {
	s, _, _ := p.Status()
	return s == Running
}

// Title is whatever the child set with an OSC title sequence, if anything.
func (p *Pane) Title() string {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	return p.title
}

// Current directory
func (p *Pane) WorkDir() string {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	return p.workDir
}

// DisplayName is the pane's label, plus the child's own title when it has set
// one worth showing.
func (p *Pane) DisplayName() string {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	if p.displayName != "" {
		return p.displayName
	}
	title := p.title
	if title == "" || strings.EqualFold(title, p.Spec.Label) {
		p.displayName = p.Spec.Label
		return p.displayName
	}
	// Shells habitually set their title to a full path — the working directory,
	// or the executable they were launched from — which is mostly noise in a
	// narrow tile. The last component is the part that carries anything, and a
	// space somewhere in the path does not make the rest of it worth reading.
	if strings.ContainsAny(title, `/\`) {
		title = baseName(title)
	}
	p.displayName = p.Spec.Label + " · " + title
	return p.displayName
}

// baseName is the last component of a slash- or backslash-separated path,
// without converting the whole title first. DisplayName runs on every snapshot
// for every visible tile, chip and sidebar row; slicing the tail off costs no
// allocation while ToSlash plus path.Base copies twice.
func baseName(title string) string {
	trimmed := strings.TrimRight(title, `/\`)
	if trimmed == "" {
		// Matches path.Base("") for a title of only separators.
		return "."
	}
	if j := strings.LastIndexAny(trimmed, `/\`); j >= 0 {
		return trimmed[j+1:]
	}
	return trimmed
}

// Heading is what to call the tile: its own name first, because that is what
// tells two tiles of the same agent apart, then what it is running. Panes that
// predate naming — or arrive without one — fall back to the label alone.
func (p *Pane) Heading() string {
	if p.Spec.Name == "" {
		return p.DisplayName()
	}
	return p.Spec.Name + " · " + p.DisplayName()
}

// WantsMouse reports whether the child has asked to receive mouse events. When
// it has not, the wheel scrolls feather's own scrollback instead.
func (p *Pane) WantsMouse() bool {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	for _, on := range p.mouseModes {
		if on {
			return true
		}
	}
	return false
}

func (p *Pane) CursorVisible() bool {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	return p.cursorOn
}

func (p *Pane) Size() (cols, rows int) {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	return p.cols, p.rows
}

// Scroll is how many lines back from the live edge the view is sitting.
func (p *Pane) Scroll() int {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	return p.scroll
}

// SetScroll moves the view, clamped to the scrollback actually available.
func (p *Pane) SetScroll(lines int) {
	limit := p.ScrollbackLen()
	p.setState(func() { p.scroll = clamp(lines, 0, limit) })
}

func (p *Pane) ScrollBy(delta int) { p.SetScroll(p.Scroll() + delta) }

// Resize tells both the pty and the emulator about a new size. Sizes are in
// cells; anything under one cell is nonsense no child can cope with.
func (p *Pane) Resize(cols, rows int) {
	p.resizeInternal(cols, rows, false)
}

// ResizeSoft updates the in-memory emulator and logical dimensions immediately
// while debouncing the operating system pty resize. During continuous drag
// or resize interactions, this keeps layout tracking real-time and fluid without
// flooding ConPTY with full-screen redraws on every pixel.
func (p *Pane) ResizeSoft(cols, rows int) {
	p.resizeInternal(cols, rows, true)
}

func (p *Pane) resizeInternal(cols, rows int, soft bool) {
	cols, rows = max(cols, 1), max(rows, 1)
	p.stateMu.Lock()
	unchanged := p.cols == cols && p.rows == rows
	p.cols, p.rows = cols, rows
	p.stateMu.Unlock()

	if soft && unchanged {
		return
	}

	if !unchanged && p.emu != nil {
		p.screenMu.Lock()
		p.emu.Resize(cols, rows)
		p.screenMu.Unlock()
	}

	p.ptyMu.Lock()
	defer p.ptyMu.Unlock()
	if p.tty == nil {
		return
	}
	if p.lastTTYCols == cols && p.lastTTYRows == rows {
		if p.ttyTimer != nil {
			p.ttyTimer.Stop()
			p.ttyTimer = nil
		}
		return
	}

	if soft {
		if p.ttyTimer != nil {
			p.ttyTimer.Stop()
		}
		targetCols, targetRows := cols, rows
		p.ttyTimer = time.AfterFunc(120*time.Millisecond, func() {
			p.ptyMu.Lock()
			defer p.ptyMu.Unlock()
			if !p.closed.Load() && p.tty != nil && (p.lastTTYCols != targetCols || p.lastTTYRows != targetRows) {
				p.lastTTYCols, p.lastTTYRows = targetCols, targetRows
				_ = p.tty.Resize(targetCols, targetRows)
			}
			p.ttyTimer = nil
		})
		return
	}

	if p.ttyTimer != nil {
		p.ttyTimer.Stop()
		p.ttyTimer = nil
	}
	p.lastTTYCols, p.lastTTYRows = cols, rows
	_ = p.tty.Resize(cols, rows)
}

// ---------------------------------------------------------------------------
// Input
// ---------------------------------------------------------------------------

// SendKey hands a keypress to the child, encoded the way the child's own
// current modes ask for it — application cursor keys and all.
func (p *Pane) SendKey(k uv.KeyEvent) {
	if p.emu == nil || !p.Running() {
		return
	}
	p.SetScroll(0)
	p.screenMu.Lock()
	defer p.screenMu.Unlock()
	if kp, ok := k.(uv.KeyPressEvent); ok {
		// The emulator only emits bytes for Mod==0 (plus ctrl chords and
		// shift+tab), so a shifted printable — "H", "?", "!" — would vanish.
		// Typing is the printed text, verbatim and unbracketed.
		if kp.Text != "" && kp.Mod&(uv.ModCtrl|uv.ModAlt|uv.ModMeta|uv.ModHyper|uv.ModSuper) == 0 {
			p.emu.SendText(kp.Text)
			return
		}
		if sequence, ok := modifiedKeySequence(kp); ok {
			p.emu.SendText(sequence)
			return
		}
	}
	p.emu.SendKey(k)
}

func (p *Pane) SendMouse(m uv.MouseEvent) {
	if p.emu == nil || !p.Running() {
		return
	}
	p.screenMu.Lock()
	p.emu.SendMouse(m)
	p.screenMu.Unlock()
}

// Paste sends text, bracketed if the child asked for bracketed paste, so that a
// multi-line paste arrives as text rather than as a series of commands.
func (p *Pane) Paste(text string) {
	if p.emu == nil || !p.Running() {
		return
	}
	p.SetScroll(0)
	p.screenMu.Lock()
	p.emu.Paste(text)
	p.screenMu.Unlock()
}

// SendText writes text verbatim, with no bracketing and no newline.
func (p *Pane) SendText(text string) {
	if p.emu == nil || !p.Running() {
		return
	}
	p.SetScroll(0)
	p.screenMu.Lock()
	p.emu.SendText(text)
	p.screenMu.Unlock()
}

// Submit sends text and then a return, the way a person would.
func (p *Pane) Submit(text string) {
	p.Paste(text)
	p.SendText("\r")
}

// ---------------------------------------------------------------------------
// Shutdown
// ---------------------------------------------------------------------------

// Close kills the child and releases the pty. Safe to call more than once.
func (p *Pane) Owner() string { return fmt.Sprintf("%d:%d", p.ID, p.Generation) }
func (p *Pane) Close() {
	if p.closed.Swap(true) {
		return
	}
	if p.outputDone != nil {
		close(p.outputDone)
	}
	if p.Running() && p.pid > 0 {
		killTree(p.pid)
	}
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	if p.input != nil {
		_ = p.input.CloseWithError(io.EOF)
	}
	p.ptyMu.Lock()
	if p.ttyTimer != nil {
		p.ttyTimer.Stop()
		p.ttyTimer = nil
	}
	if p.tty != nil {
		_ = p.tty.Close()
	}
	p.ptyMu.Unlock()
	// Drop scrollback promptly so a closed pane's history does not linger
	// until the pane itself is garbage-collected.
	if p.emu != nil {
		p.screenMu.Lock()
		p.emu.SetScrollbackSize(0)
		p.screenMu.Unlock()
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// buildEnv starts from the current environment and layers feather's own
// variables on top, replacing rather than shadowing, so a child never sees TERM
// twice with two different values.
func buildEnv(id tiling.ID, extra map[string]string) []string {
	env := os.Environ()
	set := func(key, value string) {
		prefix := key + "="
		for i, kv := range env {
			if strings.EqualFold(strings.SplitN(kv, "=", 2)[0], key) {
				env[i] = prefix + value
				return
			}
		}
		env = append(env, prefix+value)
	}
	set("TERM", "xterm-256color")
	set("COLORTERM", "truecolor")
	if runtime.GOOS == "windows" {
		// Electron GUI children can attach to their ancestor's console even
		// when a tool captured their stdout. That bypasses the agent's renderer
		// and corrupts its interactive screen. Preserve explicit pane overrides.
		set("ELECTRON_NO_ATTACH_CONSOLE", "1")
	}
	set("FEATHER", "1")
	set("FEATHER_PANE", fmt.Sprint(id))
	for k, v := range extra {
		set(k, v)
	}
	return env
}

func clamp(v, lo, hi int) int { return min(max(v, lo), hi) }
