package tui

import (
	"fmt"
	"image"
	"os"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Rias216/feather/internal/core"
	"github.com/Rias216/feather/internal/tiling"
)

// frame is the shortest gap between draws. Agents produce output far faster
// than anyone can read it, and coalescing frames is most of what keeps feather
// cheap when three of them are building at once.
const frame = 8 * time.Millisecond

// heartbeat wakes the loop to expire status messages. Once a second is plenty,
// and a sleeping feather costs nothing between beats.
const heartbeat = time.Second

// Run drives a session in the current terminal until it quits. seed opens the
// starting panes, and is called once the terminal's size is known so that every
// pty starts at the size it will actually be drawn at.
func Run(sessions *core.Sessions, notifier *core.Notifier, seed func() error) error {
	term := uv.DefaultTerminal()
	screen := term.Screen()

	screen.EnterAltScreen()
	screen.EnableBracketedPaste()
	// Motion tracking, because dragging a border to resize needs to see the
	// drag, not just its ends.
	screen.SetMouseMode(uv.MouseModeMotion)
	// Let the host terminal paint whole frames at once where it can, which is
	// what stops a busy layout from tearing.
	screen.SetSynchronizedUpdates(true)
	screen.SetWindowTitle("feather")

	if err := term.Start(); err != nil {
		return fmt.Errorf("starting the terminal: %w", err)
	}
	// Runs on the way out of a panic too, which is what keeps a crash from
	// leaving a shell that cannot echo.
	defer term.Stop() //nolint:errcheck

	width, height, err := term.GetSize()
	if err != nil {
		return fmt.Errorf("measuring the terminal: %w", err)
	}
	screen.Resize(width, height)
	sessions.Resize(tiling.Rect(0, 0, width, height))

	if err := seed(); err != nil {
		return err
	}

	return pump(term, screen, sessions, notifier)
}

// pump is the main loop. It blocks until something happens, drains everything
// else that piled up behind it, and only then draws — so a pane dumping a
// megabyte of build output costs one frame, not thousands.
func pump(term *uv.Terminal, screen *uv.TerminalScreen, sessions *core.Sessions, notifier *core.Notifier) error {
	beat := time.NewTicker(heartbeat)
	defer beat.Stop()
	throttle := time.NewTimer(time.Hour)
	defer throttle.Stop()

	var motion *chromeMotion
	if os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb" && terminalAnimationsEnabled() {
		motion = &chromeMotion{cells: make(map[image.Point]*inkTransition)}
	}
	lastDraw := time.Now().Add(-frame)
	for !sessions.Quitting() {
		// The session on screen can change under this loop, so it is read
		// afresh every time round rather than held.
		session := sessions.Active()
		if session.Dirty {
			if waited := time.Since(lastDraw); waited >= frame {
				if err := draw(screen, session, motion); err != nil {
					return err
				}
				session.Dirty = false
				lastDraw = time.Now()
				if motion != nil && motion.moving {
					throttle.Reset(time.Second / 30)
				}
			} else {
				// Still dirty but drawn very recently: come back when the frame
				// is up, rather than spinning.
				throttle.Reset(frame - waited)
			}
		}

		var waking <-chan time.Time
		if session.Dirty || (motion != nil && motion.moving) {
			waking = throttle.C
		}

		select {
		case event, ok := <-term.Events():
			if !ok {
				return nil
			}
			handle(sessions, screen, event)
		case <-notifier.Wake:
			sessions.Wake()
		case info := <-notifier.Exits:
			sessions.Exit(info)
		case <-beat.C:
			sessions.Tick()
		case <-waking:
			session.Dirty = true
		}

		// Take whatever else is already waiting, so one draw covers it all.
		drain(sessions, screen, term, notifier)
	}
	return nil
}

func drain(sessions *core.Sessions, screen *uv.TerminalScreen, term *uv.Terminal, notifier *core.Notifier) {
	for {
		select {
		case event, ok := <-term.Events():
			if !ok {
				return
			}
			handle(sessions, screen, event)
		case <-notifier.Wake:
			sessions.Wake()
		case info := <-notifier.Exits:
			sessions.Exit(info)
		default:
			return
		}
	}
}

func handle(sessions *core.Sessions, screen *uv.TerminalScreen, event uv.Event) {
	session := sessions.Active()
	switch e := event.(type) {
	case uv.WindowSizeEvent:
		screen.Resize(e.Width, e.Height)
		sessions.Resize(tiling.Rect(0, 0, e.Width, e.Height))
	case uv.KeyPressEvent:
		session.OnKey(e)
	case uv.PasteEvent:
		session.OnPaste(e.Content)
	case uv.MouseClickEvent:
		session.OnMouse(e)
	case uv.MouseReleaseEvent:
		session.OnMouse(e)
	case uv.MouseWheelEvent:
		session.OnMouse(e)
	case uv.MouseMotionEvent:
		session.OnMouse(e)
	}
}

func draw(screen *uv.TerminalScreen, session *core.Session, motion *chromeMotion) error {
	var cursor image.Point
	var show bool
	if motion == nil {
		cursor, show = Draw(screen, session)
	} else {
		cursor, show = motion.draw(screen, session)
	}
	if show {
		screen.SetCursorPosition(cursor.X, cursor.Y)
		screen.ShowCursor()
	} else {
		screen.HideCursor()
	}
	screen.Render()
	if err := screen.Flush(); err != nil {
		return fmt.Errorf("writing to the terminal: %w", err)
	}
	return nil
}
