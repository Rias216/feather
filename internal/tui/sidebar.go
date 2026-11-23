package tui

import (
	"cmp"
	"fmt"
	"image"
	"image/color"
	"strings"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/core"
)

// The sidebar is the same panel window mode draws, in cells. It exists here for
// the same reason everything else does: the two frontends read one session, and
// a feature that only one of them can show is a feature that drifts.

// blocks are the eight heights a sparkline can take in one cell.
var blocks = []string{"▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"}

func drawSidebar(scr uv.Screen, s *core.Session, rect image.Rectangle) {
	if rect.Dx() < 16 || rect.Dy() < 4 {
		return
	}
	theme := s.Cfg.Theme
	fill(scr, rect, uv.Style{Bg: theme.Surface})

	space := s.Workspace()
	title := []span{sp(" "+truncate(scr, space.Name, max(rect.Dx()-14, 4))+" ", bold(fgbg(theme.Text, theme.Surface)))}
	var branch []span
	if space.Branch != "" {
		branch = []span{sp(" ⎇ "+truncate(scr, space.Branch, 10)+" ", fgbg(theme.Dim, theme.Surface))}
	}
	drawBox(scr, rect, borderSets[config.BorderRounded], fgbg(theme.Dim, theme.Surface), title, branch)

	inner := image.Rect(rect.Min.X+1, rect.Min.Y+1, rect.Max.X-1, rect.Max.Y-1)
	if inner.Dx() <= 0 || inner.Dy() <= 0 {
		return
	}

	cursor := inner.Min.Y
	line := func(spans []span) {
		if cursor < inner.Max.Y {
			drawSpans(scr, inner.Min.X, cursor, spans, inner.Dx())
			cursor++
		}
	}

	// Follow the same order as the next-panel shortcut.
	var tabs []span
	for _, tab := range []core.SideTab{core.SideTiles, core.SideActivity, core.SideKeys, core.SideBrowser, core.SideApp} {
		style := fgbg(theme.Dim, theme.Surface)
		if tab == s.SideTab {
			style = bold(fgbg(theme.Surface, theme.Accent))
		}
		tabs = append(tabs, sp(" "+tab.String()+" ", style), sp(" ", fgbg(theme.Dim, theme.Surface)))
	}
	if spansWidth(scr, tabs) > inner.Dx() {
		tabs = []span{sp(" "+s.SideTab.String()+" ", bold(fgbg(theme.Surface, theme.Accent))),
			sp("  "+s.Cfg.Leader+" W", fgbg(theme.Dim, theme.Surface))}
	}
	line(tabs)
	line(nil)

	switch s.SideTab {
	case core.SideBrowser:
		for _, t := range s.Browser.Tabs() {
			line([]span{sp(t.Label+" · "+t.Owner, fgbg(theme.Text, theme.Surface))})
			line([]span{sp(truncate(scr, t.URL, inner.Dx()), fgbg(theme.Dim, theme.Surface))})
			if t.Error != "" {
				line([]span{sp(truncate(scr, t.Error, inner.Dx()), fgbg(theme.Error, theme.Surface))})
			}
		}
		line(nil)
		line([]span{sp("feather browser --help", fgbg(theme.Accent, theme.Surface))})
		line([]span{sp("Run inside an agent terminal.", fgbg(theme.Dim, theme.Surface))})
		line([]span{sp("Window mode shows the page.", fgbg(theme.Dim, theme.Surface))})
	case core.SideApp:
		for _, inst := range s.App.Instances() {
			title := inst.Title
			if title == "" {
				title = inst.Name
			}
			line([]span{sp(inst.Label+" · "+title, fgbg(theme.Text, theme.Surface))})
			line([]span{sp(fmt.Sprintf("PID %d · %s", inst.PID, inst.ID), fgbg(theme.Dim, theme.Surface))})
			if inst.Marks > 0 {
				line([]span{sp(fmt.Sprintf("%d native UI controls marked", inst.Marks), fgbg(theme.Accent, theme.Surface))})
			}
			if inst.Error != "" {
				line([]span{sp(truncate(scr, inst.Error, inner.Dx()), fgbg(theme.Error, theme.Surface))})
			}
		}
		line(nil)
		line([]span{sp("feather app --help", fgbg(theme.Accent, theme.Surface))})
		line([]span{sp("Run inside an agent terminal.", fgbg(theme.Dim, theme.Surface))})
		line([]span{sp("Window mode shows the app GUI.", fgbg(theme.Dim, theme.Surface))})
	case core.SideActivity:
		sidebarActivity(scr, s, inner, &cursor, line)
	case core.SideKeys:
		sidebarKeys(scr, s, inner, &cursor, line)
	default:
		sidebarTiles(scr, s, inner, &cursor, line)
	}
}

func sidebarTiles(scr uv.Screen, s *core.Session, inner image.Rectangle, cursor *int, line func([]span)) {
	theme := s.Cfg.Theme
	space := s.Workspace()

	busy := 0
	for _, id := range s.Order() {
		if work := s.Work(id); work == "working" || work == "running" {
			busy++
		}
	}

	line([]span{sp(truncate(scr, space.Path, inner.Dx()), fgbg(theme.Dim, theme.Surface))})
	// The one line at the top says the only thing that could send someone
	// somewhere: whether anything has stopped and is waiting on them.
	if id, ok := s.Attention(); ok {
		p := s.Pane(id)
		label := "a tile"
		if p != nil {
			label = cmp.Or(p.Spec.Name, p.Spec.Label)
		}
		text := fmt.Sprintf("%d %s needs you · %s", s.Number(id), label, shortDur(s.WorkSince(id)))
		if n := s.Waiting(); n > 1 {
			text = fmt.Sprintf("%d tiles need you", n)
		}
		line([]span{sp(truncate(scr, text, inner.Dx()), bold(fgbg(theme.Warn, theme.Surface)))})
	} else {
		line([]span{sp(fmt.Sprintf("%d working, nothing waiting", busy), fgbg(theme.Dim, theme.Surface))})
	}
	line(nil)
	line([]span{sp("Tiles", bold(fgbg(theme.Accent, theme.Surface)))})

	for i, id := range s.Order() {
		if *cursor >= inner.Max.Y {
			return
		}
		p := s.Pane(id)
		if p == nil {
			continue
		}
		work := s.Work(id)
		nameStyle := fgbg(theme.Dim, theme.Surface)
		bar := " "
		if id == s.Focus {
			nameStyle = bold(fgbg(theme.Text, theme.Surface))
			bar = "▏"
		}
		mark := " "
		if p.Marked {
			mark = "◉"
		}
		head := []span{
			sp(bar, fgbg(p.Accent, theme.Surface)),
			sp(fmt.Sprintf("%s%d ", mark, i+1), fgbg(theme.Dim, theme.Surface)),
			sp(p.Spec.Icon+" ", fgbg(p.Accent, theme.Surface)),
		}
		badge := " " + work
		if d := s.WorkSince(id); d >= time.Second && work != "idle" {
			badge += " " + shortDur(d)
		}
		room := max(inner.Dx()-spansWidth(scr, head)-width(scr, badge)-1, 4)
		head = append(head,
			sp(truncate(scr, p.Heading(), room), nameStyle),
			sp(badge, fgbg(workColour(theme, work), theme.Surface)))
		line(head)

		// One line under each tile for what it is doing: the sparkline, and
		// whatever it has running underneath it.
		detail := spark(s.Pulse(id), 10)
		if kids := s.Children(id); len(kids) > 0 {
			names := make([]string, 0, len(kids))
			for _, kid := range kids {
				names = append(names, kid.Name)
			}
			detail += " " + strings.Join(names, " ")
		} else if dir := p.WorkDir(); dir != "" {
			detail += " " + dir
		}
		line([]span{sp("   "+truncate(scr, detail, max(inner.Dx()-3, 0)), fgbg(theme.Dim, theme.Surface))})
	}

	if *cursor+2 >= inner.Max.Y {
		return
	}
	line(nil)
	line([]span{sp("Open", bold(fgbg(theme.Accent, theme.Surface)))})
	var openers []span
	used := 0
	for _, l := range s.Launchers() {
		if l.Kind != "agent" && l.Kind != "browser" {
			continue
		}
		chip := " " + l.Icon + " " + l.Name
		if used+width(scr, chip) > inner.Dx() {
			break
		}
		used += width(scr, chip)
		style := fgbg(theme.Text, theme.Surface)
		if !l.Ready {
			style = faint(fgbg(theme.Dim, theme.Surface))
		}
		openers = append(openers, sp(chip, style))
	}
	line(openers)
	if *cursor+2 >= inner.Max.Y {
		return
	}
	status := s.Repo()
	if !status.Git {
		return
	}
	line(nil)
	line([]span{sp("Changes", bold(fgbg(theme.Accent, theme.Surface))),
		sp(fmt.Sprintf("  %d", status.Total()), fgbg(theme.Dim, theme.Surface))})
	if status.Err != "" {
		line([]span{sp(status.Err, fgbg(theme.Error, theme.Surface))})
		return
	}
	if status.Clean() {
		line([]span{sp("Working tree clean", fgbg(theme.Dim, theme.Surface))})
		return
	}
	room := inner.Max.Y - *cursor
	visible := min(room, len(status.Files))
	if status.Total() > visible {
		visible = min(visible, max(0, room-1))
	}
	for _, file := range status.Files[:visible] {
		tone := theme.Warn
		switch file.Code {
		case "A", "?":
			tone = theme.OK
		case "D", "U":
			tone = theme.Error
		}
		line([]span{sp(" "+file.Code+" ", fgbg(tone, theme.Surface)), sp(truncate(scr, file.Path, inner.Dx()-3), fgbg(theme.Text, theme.Surface))})
	}
	if status.Total() > visible {
		line([]span{sp(fmt.Sprintf("+%d more", status.Total()-visible), fgbg(theme.Dim, theme.Surface))})
	}
}

func sidebarActivity(scr uv.Screen, s *core.Session, inner image.Rectangle, cursor *int, line func([]span)) {
	theme := s.Cfg.Theme
	if len(s.Events) == 0 {
		line([]span{sp("nothing has happened yet", fgbg(theme.Dim, theme.Surface))})
		return
	}
	for i := len(s.Events) - 1; i >= 0 && *cursor < inner.Max.Y; i-- {
		e := s.Events[i]
		colour := theme.Text
		switch e.Level {
		case core.Warn:
			colour = theme.Warn
		case core.Error:
			colour = theme.Error
		}
		stamp := fmt.Sprintf("%d:%d:%d", e.At.Hour(), e.At.Minute(), e.At.Second()) + " "
		line([]span{
			sp(stamp, fgbg(theme.Dim, theme.Surface)),
			sp(truncate(scr, e.Text, max(inner.Dx()-width(scr, stamp), 0)), fgbg(colour, theme.Surface)),
		})
	}
}

func sidebarKeys(scr uv.Screen, s *core.Session, inner image.Rectangle, cursor *int, line func([]span)) {
	theme := s.Cfg.Theme
	for _, section := range core.HelpSections(s.Cfg.Leader) {
		if *cursor >= inner.Max.Y {
			return
		}
		line([]span{sp(strings.ToUpper(section.Name), bold(fgbg(theme.Accent, theme.Surface)))})
		keyWidth := 0
		for _, row := range section.Rows {
			keyWidth = max(keyWidth, width(scr, row[0]))
		}
		keyWidth = min(keyWidth+1, max(inner.Dx()-6, 1))
		for _, row := range section.Rows {
			if *cursor >= inner.Max.Y {
				return
			}
			keys := truncate(scr, row[0], keyWidth)
			pad := strings.Repeat(" ", max(keyWidth-width(scr, keys), 0))
			line([]span{
				sp(" "+keys+pad, fgbg(theme.Text, theme.Surface)),
				sp(truncate(scr, row[1], max(inner.Dx()-keyWidth-1, 0)), fgbg(theme.Dim, theme.Surface)),
			})
		}
		line(nil)
	}
}

// shortDur is a duration at the only resolution that fits in a badge.
func shortDur(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
}

func workColour(theme config.Theme, work string) color.Color {
	switch work {
	case "working":
		return theme.OK
	case "running", "loading":
		return theme.Warn
	case "waiting":
		return theme.Accent
	case "exited":
		return theme.Error
	default:
		return theme.Dim
	}
}

// spark draws a pane's recent output rate as one row of block glyphs. The
// samples run oldest to newest, so the busy end is always on the right.
func spark(values []float64, cells int) string {
	if len(values) == 0 || cells <= 0 {
		return strings.Repeat("·", max(cells, 0))
	}
	var b strings.Builder
	// Several samples per column where there are more than there is room for,
	// keeping the peak rather than the average: a burst that lasted one tick is
	// the interesting one.
	per := max(len(values)/cells, 1)
	for i := 0; i < cells; i++ {
		start := len(values) - (cells-i)*per
		peak := 0.0
		for j := start; j < start+per; j++ {
			if j >= 0 && j < len(values) && values[j] > peak {
				peak = values[j]
			}
		}
		if peak <= 0 {
			b.WriteString("·")
			continue
		}
		b.WriteString(blocks[min(int(peak*float64(len(blocks))), len(blocks)-1)])
	}
	return b.String()
}
