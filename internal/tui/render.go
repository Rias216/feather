// Package tui draws a session into a terminal.
//
// Everything here writes into a uv.Screen, which is either the real terminal or
// a plain buffer in tests, so what is on screen can be asserted on without a
// terminal anywhere in sight.
package tui

import (
	"cmp"
	"fmt"
	"image"
	"image/color"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/core"
)

// borders are the four frame styles, indexed by config.BorderStyle.
type borders struct {
	topLeft, topRight, bottomLeft, bottomRight, horizontal, vertical string
}

var borderSets = map[config.BorderStyle]borders{
	config.BorderRounded: {"╭", "╮", "╰", "╯", "─", "│"},
	config.BorderPlain:   {"┌", "┐", "└", "┘", "─", "│"},
	config.BorderThick:   {"┏", "┓", "┗", "┛", "━", "┃"},
	config.BorderNone:    {"╭", "╮", "╰", "╯", "─", "│"},
}

// span is a run of text with one style, which is how every piece of chrome is
// described before it reaches the screen.
type span struct {
	text  string
	style uv.Style
}

func sp(text string, style uv.Style) span { return span{text: text, style: style} }

func fg(c color.Color) uv.Style            { return uv.Style{Fg: c} }
func fgbg(f, b color.Color) uv.Style       { return uv.Style{Fg: f, Bg: b} }
func bold(s uv.Style) uv.Style             { s.Attrs |= uv.AttrBold; return s }
func faint(s uv.Style) uv.Style            { s.Attrs |= uv.AttrFaint; return s }
func width(scr uv.Screen, text string) int { return scr.WidthMethod().StringWidth(text) }

// width2 is width under another name, for the places where a local variable is
// already called width and shadows it.
func width2(scr uv.Screen, text string) int { return width(scr, text) }
func spansWidth(scr uv.Screen, ss []span) int {
	total := 0
	for _, s := range ss {
		total += width(scr, s.text)
	}
	return total
}

// Draw renders a whole session, and reports where the cursor belongs.
func Draw(scr uv.Screen, s *core.Session) (cursor image.Point, showCursor bool) {
	return drawSession(scr, scr, s)
}

func drawSession(scr, terminal uv.Screen, s *core.Session) (cursor image.Point, showCursor bool) {
	area := scr.Bounds()
	if area.Dx() < 4 || area.Dy() < 3 {
		return image.Point{}, false
	}
	theme := s.Cfg.Theme

	// Nothing else covers the gaps between tiles, so start from blank. The
	// blank carries no colours of its own, which leaves the host terminal's own
	// background showing between the cards.
	fill(scr, area, uv.Style{})

	for _, tile := range s.Geom {
		if p := s.Pane(tile.Pane); p != nil {
			drawPane(scr, terminal, s, p, tile.Rect)
		}
	}
	drawSidebar(scr, s, s.SidebarRect())

	bar := image.Rect(area.Min.X, area.Max.Y-1, area.Max.X, area.Max.Y)
	if s.Mode == core.ModePrompt || s.Mode == core.ModeRename {
		cursor, showCursor = drawPrompt(scr, s, bar)
	} else {
		drawStatus(scr, s, bar)
		if p := s.Focused(); p != nil && !s.Mode.IsOverlay() && s.Mode != core.ModeScroll {
			if pos, ok := p.CursorPosition(); ok {
				if r, found := s.RectOf(p.ID); found {
					inner := s.Inner(r)
					if pos.X < inner.Dx() && pos.Y < inner.Dy() {
						cursor = image.Pt(inner.Min.X+pos.X, inner.Min.Y+pos.Y)
						showCursor = true
					}
				}
			}
		}
	}

	switch s.Mode {
	case core.ModePalette:
		drawPalette(scr, s, area, theme)
		showCursor = false
	case core.ModeHelp:
		drawHelp(scr, s, area, theme)
		showCursor = false
	case core.ModeWelcome:
		drawWelcome(scr, s, area, theme)
		showCursor = false
	case core.ModeConfirm:
		if pending := s.Confirmation; pending != nil {
			inner := panel(scr, area, pending.Title, 76, 8, theme)
			if !inner.Empty() {
				drawSpans(scr, inner.Min.X, inner.Min.Y+1, []span{sp(truncate(scr, pending.Text, inner.Dx()), fg(theme.Text))}, inner.Dx())
				drawSpans(scr, inner.Min.X, inner.Max.Y-1, []span{sp("y: "+pending.ConfirmLabel+"   n / esc: Cancel", fg(theme.Accent))}, inner.Dx())
			}
		}
		showCursor = false
	}
	return cursor, showCursor
}

// ---------------------------------------------------------------------------
// Panes
// ---------------------------------------------------------------------------

func drawPane(scr, terminal uv.Screen, s *core.Session, p *core.Pane, rect image.Rectangle) {
	if rect.Dx() == 0 || rect.Dy() == 0 {
		return
	}
	theme := s.Cfg.Theme
	focused := p.ID == s.Focus
	_, exitCode, _ := p.Status()
	finished := !p.Running()

	edge := theme.Dim
	if focused {
		edge = p.Accent
		if finished {
			edge = theme.Error
		}
	}

	inner := rect
	if s.Cfg.Border != config.BorderNone {
		left := []span{sp(fmt.Sprintf(" %d ", s.Number(p.ID)), fg(theme.Dim))}
		if p.Spec.Icon != "" {
			iconColour := color.Color(p.Accent)
			if finished {
				iconColour = theme.Dim
			}
			left = append(left, sp(p.Spec.Icon+" ", fg(iconColour)))
		}
		nameStyle := fg(theme.Dim)
		if focused {
			nameStyle = bold(fg(theme.Text))
		}
		room := max(rect.Dx()-14, 0)
		left = append(left, sp(truncate(scr, p.Heading(), room), nameStyle), sp(" ", fg(edge)))

		drawBox(scr, rect, borderSets[s.Cfg.Border], fg(edge), left, badges(s, p, exitCode, finished))
		inner = s.Inner(rect)
	}
	if inner.Dx() <= 0 || inner.Dy() <= 0 {
		return
	}
	blit(terminal, s, p, inner)
}

// badges are the little markers on the right of a pane's frame. They are kept
// to single glyphs so they never crowd out the title.
func badges(s *core.Session, p *core.Pane, exitCode int, finished bool) []span {
	theme := s.Cfg.Theme
	var out []span
	if p.Marked {
		out = append(out, sp(" ◉", fg(theme.Accent)))
	}
	switch {
	case p.Bell:
		out = append(out, sp(" ▲", fg(theme.Warn)))
	case p.Activity && p.ID != s.Focus:
		out = append(out, sp(" ●", fg(p.Accent)))
	}
	if scroll := p.Scroll(); scroll > 0 {
		out = append(out, sp(fmt.Sprintf(" ↑%d", scroll), fg(theme.Warn)))
	}
	if finished {
		style := fg(theme.Error)
		if exitCode == 0 {
			style = fg(theme.Dim)
		}
		out = append(out, sp(fmt.Sprintf(" exit %d", exitCode), style))
	}
	if len(out) > 0 {
		out = append(out, sp(" ", fg(theme.Dim)))
	}
	return out
}

// blit copies a pane's emulated screen into the frame. This is the hot path: it
// runs for every visible cell of every pane on every frame, and it holds the
// pane's lock for exactly as long as it takes to copy the cells out.
func blit(scr uv.Screen, s *core.Session, p *core.Pane, area image.Rectangle) {
	var selection *core.Selection
	if s.Selection != nil && s.Selection.Pane == p.ID {
		selection = s.Selection
	}
	p.Read(func(view *core.Screen) {
		rows := min(area.Dy(), view.Rows())
		cols := min(area.Dx(), view.Cols())
		for y := range rows {
			for x := range cols {
				src := view.CellAt(x, y)
				if src == nil {
					continue
				}
				// SetCell copies what it is given, so this pointer never
				// escapes the lock.
				cell := *src
				if cell.Style.Fg == nil {
					cell.Style.Fg = s.Cfg.Theme.Text
				}
				if cell.Style.Bg == nil {
					cell.Style.Bg = s.Cfg.Theme.Surface
				}
				if selection != nil && selection.Contains(y, x) {
					// Flipping rather than forcing means a selection over
					// already-inverted text still stands out.
					cell.Style.Attrs ^= uv.AttrReverse
				}
				scr.SetCell(area.Min.X+x, area.Min.Y+y, &cell)
			}
		}
	})
}

// ---------------------------------------------------------------------------
// Status bar
// ---------------------------------------------------------------------------

func drawStatus(scr uv.Screen, s *core.Session, bar image.Rectangle) {
	theme := s.Cfg.Theme
	fill(scr, bar, uv.Style{Bg: theme.Surface})

	right := statusRight(s)
	rightWidth := spansWidth(scr, right)

	var left []span
	switch s.Mode {
	case core.ModeLeader:
		left = leaderHints(s)
	case core.ModeScroll:
		left = scrollHints(s)
	default:
		left = paneChips(scr, s, max(bar.Dx()-rightWidth-2, 0))
	}
	drawSpans(scr, bar.Min.X, bar.Min.Y, left, bar.Dx())
	if rightWidth > 0 && rightWidth < bar.Dx() {
		drawSpans(scr, bar.Max.X-rightWidth, bar.Min.Y, right, rightWidth)
	}
}

// paneChips is one chip per pane, in the order they are numbered.
func paneChips(scr uv.Screen, s *core.Session, budget int) []span {
	theme := s.Cfg.Theme
	var out []span
	used := 0
	order := s.Order()

	for i, id := range order {
		p := s.Pane(id)
		if p == nil {
			continue
		}
		mark := ""
		if p.Marked {
			mark = "◉"
		}
		icon := ""
		if p.Spec.Icon != "" {
			icon = p.Spec.Icon + " "
		}
		chip := fmt.Sprintf(" %s%d %s%s ", mark, i+1, icon, cmp.Or(p.Spec.Name, p.Spec.Label))

		// Stop before overflowing rather than letting the bar wrap.
		if w := width(scr, chip); used+w > budget && i > 0 {
			out = append(out, sp(fmt.Sprintf(" +%d", len(order)-i), fgbg(theme.Dim, theme.Surface)))
			break
		}
		used += width(scr, chip)

		var style uv.Style
		switch {
		case id == s.Focus && p.Running():
			style = bold(fgbg(theme.Surface, p.Accent))
		case id == s.Focus:
			style = bold(fgbg(theme.Surface, theme.Error))
		case !p.Running():
			style = faint(fgbg(theme.Dim, theme.Surface))
		case p.Bell:
			style = fgbg(theme.Warn, theme.Surface)
		case p.Activity:
			style = fgbg(p.Accent, theme.Surface)
		default:
			style = fgbg(theme.Dim, theme.Surface)
		}
		out = append(out, sp(chip, style))
	}
	return out
}

// leaderHints is the which-key strip: after the leader, what the next key does.
func leaderHints(s *core.Session) []span {
	theme := s.Cfg.Theme
	out := []span{sp(" "+s.Cfg.Leader+" ", bold(fgbg(theme.Surface, theme.Accent)))}
	for _, pair := range [][2]string{
		{`\ -`, "split"}, {"hjkl", "focus"}, {"z", "zoom"}, {"space", "layout"},
		{"m", "mark"}, {"↵", "prompt"}, {"p", "palette"}, {"?", "help"},
	} {
		out = append(out,
			sp(" "+pair[0], fgbg(theme.Text, theme.Surface)),
			sp(" "+pair[1], fgbg(theme.Dim, theme.Surface)))
	}
	return out
}

func scrollHints(s *core.Session) []span {
	theme := s.Cfg.Theme
	at := 0
	if p := s.Focused(); p != nil {
		at = p.Scroll()
	}
	return []span{
		sp(" SCROLL ", bold(fgbg(theme.Surface, theme.Warn))),
		sp(fmt.Sprintf(" ↑%d ", at), fgbg(theme.Warn, theme.Surface)),
		sp(" j/k line · f/b page · g top · G live · esc done", fgbg(theme.Dim, theme.Surface)),
	}
}

func statusRight(s *core.Session) []span {
	theme := s.Cfg.Theme
	if s.Toast != nil {
		colour := theme.Accent
		switch s.Toast.Level {
		case core.Warn:
			colour = theme.Warn
		case core.Error:
			colour = theme.Error
		}
		return []span{sp(" "+s.Toast.Text+" ", fgbg(colour, theme.Surface))}
	}

	var out []span
	// A window with more than one session says which one you are looking at.
	// The terminal has no room for a rail, and a session you cannot see the
	// existence of is a session you will forget you left running.
	if index, total := s.Peers(); total > 1 {
		out = append(out, sp(fmt.Sprintf(" %s %d/%d ", s.Name, index+1, total), fgbg(theme.Accent, theme.Surface)))
	}
	if s.Zoom {
		out = append(out, sp(" zoom ", bold(fgbg(theme.Surface, theme.Warn))))
	}
	if marked := len(s.Marked()); marked > 0 {
		out = append(out, sp(fmt.Sprintf(" ◉%d ", marked), fgbg(theme.Accent, theme.Surface)))
	}
	if s.LayoutHint != nil {
		out = append(out, sp(" "+s.LayoutHint.String()+" ", fgbg(theme.Dim, theme.Surface)))
	}
	return append(out, sp(" "+s.Cfg.Leader+" ? ", fgbg(theme.Dim, theme.Surface)))
}

// ---------------------------------------------------------------------------
// Prompt
// ---------------------------------------------------------------------------

func drawPrompt(scr uv.Screen, s *core.Session, bar image.Rectangle) (image.Point, bool) {
	theme := s.Cfg.Theme
	fill(scr, bar, uv.Style{Bg: theme.SurfaceHi})
	if s.Editor == nil {
		return image.Point{}, false
	}

	var names []string
	for _, id := range s.Targets() {
		if p := s.Pane(id); p != nil {
			names = append(names, p.Spec.Label)
		}
	}
	if s.DirectoryMode != "" {
		names = []string{s.DirectoryMode + " directory"}
		if s.DirectoryConfirm {
			names = []string{"Stop process? y / n"}
		}
	}
	if s.Mode == core.ModeRename {
		names = []string{"Rename session · enter: save · esc: cancel"}
	}
	to := " → " + strings.Join(names, ", ") + " "
	toWidth := min(width(scr, to), bar.Dx()/2)

	drawSpans(scr, bar.Min.X, bar.Min.Y, []span{
		sp(" ❯ ", bold(fgbg(theme.Accent, theme.SurfaceHi))),
		sp(s.Editor.Text, fgbg(theme.Text, theme.SurfaceHi)),
	}, bar.Dx()-toWidth)

	if toWidth > 0 {
		drawSpans(scr, bar.Max.X-toWidth, bar.Min.Y,
			[]span{sp(truncate(scr, to, toWidth), fgbg(theme.Dim, theme.SurfaceHi))}, toWidth)
	}

	caret := bar.Min.X + 3 + width(scr, s.Editor.Text[:s.Editor.Cursor])
	return image.Pt(min(caret, bar.Max.X-1), bar.Min.Y), true
}

// ---------------------------------------------------------------------------
// Overlays
// ---------------------------------------------------------------------------

// panel draws a centred frame with a solid background and returns the area left
// for content.
func panel(scr uv.Screen, area image.Rectangle, title string, w, h int, theme config.Theme) image.Rectangle {
	w = min(w, area.Dx()-2)
	h = min(h, area.Dy()-2)
	if w < 4 || h < 2 {
		return image.Rectangle{}
	}
	rect := image.Rect(0, 0, w, h).Add(image.Pt(
		area.Min.X+(area.Dx()-w)/2,
		area.Min.Y+(area.Dy()-h)/3,
	))
	fill(scr, rect, uv.Style{Bg: theme.Surface})
	drawBox(scr, rect, borderSets[config.BorderRounded], fgbg(theme.Accent, theme.Surface),
		[]span{sp(" "+title+" ", bold(fgbg(theme.Accent, theme.Surface)))}, nil)
	return image.Rect(rect.Min.X+1, rect.Min.Y+1, rect.Max.X-1, rect.Max.Y-1)
}

func drawPalette(scr uv.Screen, s *core.Session, area image.Rectangle, theme config.Theme) {
	p := s.Picker
	if p == nil {
		return
	}
	rows := clamp(len(p.Hits)+2, 3, 16)
	inner := panel(scr, area, "run", 68, rows+1, theme)
	if inner.Dy() < 2 {
		return
	}

	hint := ""
	if p.Query == "" {
		hint = "type to filter"
	}
	drawSpans(scr, inner.Min.X, inner.Min.Y, []span{
		sp("❯ ", fgbg(theme.Accent, theme.Surface)),
		sp(p.Query, fgbg(theme.Text, theme.Surface)),
		sp(hint, fgbg(theme.Dim, theme.Surface)),
	}, inner.Dx())

	list := image.Rect(inner.Min.X, inner.Min.Y+1, inner.Max.X, inner.Max.Y)
	if list.Dy() <= 0 {
		return
	}
	if len(p.Hits) == 0 {
		drawSpans(scr, list.Min.X, list.Min.Y,
			[]span{sp("  no matches", fgbg(theme.Dim, theme.Surface))}, list.Dx())
		return
	}

	// Keep the selection inside the window without the list jumping around.
	start := max(p.Sel-list.Dy()+1, 0)
	for row := 0; row < list.Dy() && start+row < len(p.Hits); row++ {
		item := p.Items[p.Hits[start+row]]
		y := list.Min.Y + row
		selected := start+row == p.Sel

		background := theme.Surface
		if selected {
			background = theme.SurfaceHi
			fill(scr, image.Rect(list.Min.X, y, list.Max.X, y+1), uv.Style{Bg: background})
		}
		accent := color.Color(theme.Accent)
		if item.Accent != nil {
			accent = item.Accent
		}
		bar, iconColour := " ", color.Color(theme.Dim)
		labelStyle := fgbg(theme.Text, background)
		if selected {
			bar, iconColour = "┃", accent
			labelStyle = bold(labelStyle)
		}
		spans := []span{
			sp(bar, fgbg(accent, background)),
			sp(" "+item.Icon+" ", fgbg(iconColour, background)),
			sp(item.Label, labelStyle),
		}
		if item.Hint != "" {
			room := max(list.Dx()-spansWidth(scr, spans)-2, 0)
			spans = append(spans, sp("  "+truncate(scr, item.Hint, room), fgbg(theme.Dim, background)))
		}
		drawSpans(scr, list.Min.X, y, spans, list.Dx())
	}
}

// drawWelcome is the first thing a new user sees: what feather is for, which
// agents it can actually find, and the few keys worth learning. Everything else
// is one keypress away and does not belong here.
func drawWelcome(scr uv.Screen, s *core.Session, area image.Rectangle, theme config.Theme) {
	agents := s.WelcomeAgents()
	keys := s.WelcomeKeys()

	// Two lines of blurb, a heading, the two lists with a blank line around
	// each, the footer, and the frame itself.
	height := 9 + len(agents) + len(keys)
	inner := panel(scr, area, "feather", 62, height, theme)
	if inner.Dy() <= 0 {
		return
	}

	y := inner.Min.Y
	line := func(spans []span) {
		if y < inner.Max.Y {
			drawSpans(scr, inner.Min.X, y, spans, inner.Dx())
			y++
		}
	}

	line([]span{sp(" Run several coding agents side by side,", fgbg(theme.Text, theme.Surface))})
	line([]span{sp(" and prompt them all at once.", fgbg(theme.Text, theme.Surface))})
	y++

	line([]span{sp(" agents", bold(fgbg(theme.Accent, theme.Surface)))})
	for _, agent := range agents {
		mark, markStyle := "·", fgbg(theme.Dim, theme.Surface)
		note := "not on PATH"
		nameStyle := fgbg(theme.Dim, theme.Surface)
		if agent.Found {
			mark, markStyle = "✓", fgbg(theme.OK, theme.Surface)
			note = ""
			nameStyle = fgbg(theme.Text, theme.Surface)
		}
		row := []span{
			sp("  "+mark+" ", markStyle),
			sp(agent.Icon+" ", fgbg(theme.Dim, theme.Surface)),
			sp(fmt.Sprintf("%-11s", agent.Name), nameStyle),
		}
		if agent.Key != "" && agent.Found {
			row = append(row, sp(s.Cfg.Leader+" "+agent.Key, fgbg(theme.Dim, theme.Surface)))
		} else if note != "" {
			row = append(row, sp(note, fgbg(theme.Dim, theme.Surface)))
		}
		line(row)
	}
	y++

	for _, pair := range keys {
		line([]span{
			sp(fmt.Sprintf("  %-16s", pair[0]), fgbg(theme.Text, theme.Surface)),
			sp(pair[1], fgbg(theme.Dim, theme.Surface)),
		})
	}
	y++

	line([]span{
		sp("  enter ", bold(fgbg(theme.Accent, theme.Surface))),
		sp("write a starter config", fgbg(theme.Dim, theme.Surface)),
		sp("   esc ", bold(fgbg(theme.Text, theme.Surface))),
		sp("not now", fgbg(theme.Dim, theme.Surface)),
	})
}

func drawHelp(scr uv.Screen, s *core.Session, area image.Rectangle, theme config.Theme) {
	leader := s.Cfg.Leader
	sections := core.HelpSections(leader)

	// The keymap has outgrown one column on a normal terminal, and a keymap
	// you have to scroll is not a keymap you glance at. Two columns, balanced
	// by height, wherever there is room for them.
	columns := [][]core.HelpSection{sections}
	columnWidth := 56
	if area.Dx() >= 76 {
		columns = balance(sections)
		columnWidth = 36
	}

	tallest := 0
	for _, column := range columns {
		tallest = max(tallest, height(column))
	}

	inner := panel(scr, area, leader+" then", columnWidth*len(columns)+2, tallest+2, theme)
	if inner.Dy() <= 0 {
		return
	}

	for i, column := range columns {
		x := inner.Min.X + i*columnWidth
		width := min(columnWidth, inner.Max.X-x)
		if width <= 0 {
			break
		}
		y := inner.Min.Y
		for _, section := range column {
			if y >= inner.Max.Y {
				break
			}
			drawSpans(scr, x, y,
				[]span{sp(" "+section.Name, bold(fgbg(theme.Accent, theme.Surface)))}, width)
			y++
			// The key column is only as wide as this section's widest chord, so
			// a section of single letters does not steal room from its own
			// descriptions to make space for "alt+enter" three sections away.
			keyWidth := 0
			for _, row := range section.Rows {
				keyWidth = max(keyWidth, width2(scr, row[0]))
			}
			keyWidth = min(keyWidth+1, max(width-8, 1))
			for _, row := range section.Rows {
				if y >= inner.Max.Y {
					break
				}
				keys := truncate(scr, row[0], keyWidth)
				pad := strings.Repeat(" ", max(keyWidth-width2(scr, keys), 0))
				drawSpans(scr, x, y, []span{
					sp("  "+keys+pad, fgbg(theme.Text, theme.Surface)),
					sp(truncate(scr, row[1], max(width-keyWidth-2, 0)), fgbg(theme.Dim, theme.Surface)),
				}, width)
				y++
			}
			y++
		}
	}
}

// height is how many lines a column of sections takes: a heading and its rows
// each, with a blank between them but not after the last.
func height(sections []core.HelpSection) int {
	lines := 0
	for _, section := range sections {
		lines += len(section.Rows) + 2
	}
	return max(lines-1, 0)
}

// balance splits the sections into two columns, keeping their order so the
// keymap still reads top to bottom then left to right, and choosing the break
// that leaves the shorter panel.
func balance(sections []core.HelpSection) [][]core.HelpSection {
	best, bestTall := 1, 1<<30
	for at := 1; at < len(sections); at++ {
		tall := max(height(sections[:at]), height(sections[at:]))
		if tall < bestTall {
			best, bestTall = at, tall
		}
	}
	return [][]core.HelpSection{sections[:best], sections[best:]}
}

// ---------------------------------------------------------------------------
// Primitives
// ---------------------------------------------------------------------------

func fill(scr uv.Screen, r image.Rectangle, style uv.Style) {
	cell := uv.Cell{Content: " ", Width: 1, Style: style}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			scr.SetCell(x, y, &cell)
		}
	}
}

// drawBox frames a rectangle, laying the left spans along the top edge from the
// corner and the right spans back from the far corner.
func drawBox(scr uv.Screen, r image.Rectangle, set borders, style uv.Style, left, right []span) {
	if r.Dx() < 2 || r.Dy() < 2 {
		return
	}
	edge := uv.Cell{Content: set.horizontal, Width: 1, Style: style}
	for x := r.Min.X + 1; x < r.Max.X-1; x++ {
		scr.SetCell(x, r.Min.Y, &edge)
		scr.SetCell(x, r.Max.Y-1, &edge)
	}
	side := uv.Cell{Content: set.vertical, Width: 1, Style: style}
	for y := r.Min.Y + 1; y < r.Max.Y-1; y++ {
		scr.SetCell(r.Min.X, y, &side)
		scr.SetCell(r.Max.X-1, y, &side)
	}
	for _, corner := range []struct {
		x, y int
		text string
	}{
		{r.Min.X, r.Min.Y, set.topLeft},
		{r.Max.X - 1, r.Min.Y, set.topRight},
		{r.Min.X, r.Max.Y - 1, set.bottomLeft},
		{r.Max.X - 1, r.Max.Y - 1, set.bottomRight},
	} {
		cell := uv.Cell{Content: corner.text, Width: 1, Style: style}
		scr.SetCell(corner.x, corner.y, &cell)
	}

	// Titles never reach the corners, and the right title yields to the left
	// one when the frame is too narrow for both.
	room := r.Dx() - 2
	rightWidth := min(spansWidth(scr, right), room)
	if rightWidth > 0 {
		drawSpans(scr, r.Max.X-1-rightWidth, r.Min.Y, right, rightWidth)
	}
	drawSpans(scr, r.Min.X+1, r.Min.Y, left, room-rightWidth)
}

// drawSpans writes styled runs from left to right, stopping at limit columns.
// It returns how many columns it used.
func drawSpans(scr uv.Screen, x, y int, spans []span, limit int) int {
	method := scr.WidthMethod()
	used := 0
	for _, s := range spans {
		for _, r := range s.text {
			text := string(r)
			w := method.StringWidth(text)
			if w == 0 {
				w = 1
			}
			if used+w > limit {
				return used
			}
			cell := uv.Cell{Content: text, Width: w, Style: s.style}
			scr.SetCell(x+used, y, &cell)
			used += w
		}
	}
	return used
}

// truncate cuts a string to a display width, marking the cut with an ellipsis.
// Widths, not bytes: a truncated pane title full of CJK would otherwise overrun.
func truncate(scr uv.Screen, text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if width(scr, text) <= limit {
		return text
	}
	method := scr.WidthMethod()
	var b strings.Builder
	used := 0
	for _, r := range text {
		w := method.StringWidth(string(r))
		if used+w > limit-1 {
			break
		}
		b.WriteRune(r)
		used += w
	}
	return b.String() + "…"
}

func clamp(v, lo, hi int) int { return min(max(v, lo), hi) }
