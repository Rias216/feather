package tui

import (
	"image"
	"image/color"
	"time"

	"github.com/Rias216/feather/internal/core"
	uv "github.com/charmbracelet/ultraviolet"
)

// Keep terminal output on its normal render path. Only Feather's own chrome
// goes through the ink transition, so a busy process never starts animations.
type chromeMotion struct {
	uv.Screen
	now    time.Time
	cells  map[image.Point]*inkTransition
	moving bool
}

type inkTransition struct {
	glyph    uv.Cell
	leaving  bool
	from, to color.RGBA
	start    time.Time
	seen     time.Time
}

func (m *chromeMotion) SetCell(x, y int, c *uv.Cell) {
	// Fills and box edges can be overpainted by labels later in the same draw.
	// Resolve the final composited cell once all layers have been written.
	m.Screen.SetCell(x, y, c)
	if c == nil || c.Content == " " || c.Width == 0 {
		return
	}
	if _, ok := c.Style.Fg.(color.RGBA); !ok {
		return
	}
	p := image.Pt(x, y)
	ink := m.cells[p]
	if ink == nil {
		ink = &inkTransition{}
		m.cells[p] = ink
	}
	ink.seen = m.now
}

func (m *chromeMotion) finish(surface color.RGBA) {
	m.moving = false
	for p, ink := range m.cells {
		cell := m.Screen.CellAt(p.X, p.Y)
		if cell == nil {
			delete(m.cells, p)
			continue
		}
		if ink.seen != m.now {
			// Fade a departing single-column glyph only into vacant space.
			// Replacement text and wide graphemes always own their cells.
			if ink.glyph.Width != 1 || cell.Width != 1 || cell.Content != " " {
				delete(m.cells, p)
				continue
			}
			if !ink.leaving {
				end, ok := cell.Style.Bg.(color.RGBA)
				if !ok {
					end = surface
				}
				ink.from, ink.to, ink.start, ink.leaving = ink.colorAt(m.now), end, m.now, true
			}
			value := ink.colorAt(m.now)
			if value == ink.to {
				delete(m.cells, p)
				continue
			}
			next := *cell
			next.Content, next.Style.Fg = ink.glyph.Content, value
			m.Screen.SetCell(p.X, p.Y, &next)
			m.moving = true
			continue
		}
		target, ok := cell.Style.Fg.(color.RGBA)
		if !ok || cell.Content == " " || cell.Width == 0 {
			delete(m.cells, p)
			continue
		}
		if ink.leaving || ink.glyph.Content != cell.Content || ink.to != target {
			from, ok := cell.Style.Bg.(color.RGBA)
			if !ok {
				from = surface
			}
			if ink.glyph.Content == cell.Content {
				from = ink.colorAt(m.now)
			}
			ink.glyph, ink.from, ink.to, ink.start, ink.leaving = *cell, from, target, m.now, false
		}
		value := ink.colorAt(m.now)
		if value == target {
			continue
		}
		next := *cell
		next.Style.Fg = value
		m.Screen.SetCell(p.X, p.Y, &next)
		m.moving = true
	}
}

func (ink *inkTransition) colorAt(now time.Time) color.RGBA {
	t := min(1.0, float64(now.Sub(ink.start))/float64(150*time.Millisecond))
	if t == 1 {
		return ink.to
	}
	t = 1 - (1-t)*(1-t)*(1-t)
	channel := func(a, b uint8) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*t + .5) }
	return color.RGBA{R: channel(ink.from.R, ink.to.R), G: channel(ink.from.G, ink.to.G), B: channel(ink.from.B, ink.to.B), A: 255}
}

func (m *chromeMotion) draw(screen *uv.TerminalScreen, s *core.Session) (image.Point, bool) {
	m.Screen, m.now = screen, time.Now()
	cursor, show := drawSession(m, screen, s)
	m.finish(s.Cfg.Theme.Surface)
	return cursor, show
}
