//go:build windows

package apphost

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Native title bars normally enter a mouse tracking loop on the input desktop.
// Apply their geometry directly so remote gestures stay on the private desktop.
type desktopGesture struct {
	root, window uintptr
	hit          uintptr
	origin       point
	bounds       rect
	double       bool
	moved        bool
}

func desktopHit(window, root uintptr, x, y float64) uintptr {
	pt := point{X: int32(x), Y: int32(y)}
	procMapWindowPoints.Call(root, 0, uintptr(unsafe.Pointer(&pt)), 1)
	hit, _ := sendTimeout(window, 0x0084, 0, uintptr(uint16(pt.X))|uintptr(uint16(pt.Y))<<16, 100)
	return hit
}

func beginDesktopGesture(root uintptr, req Request) *desktopGesture {
	if _, desktop := desktopSurfaces.Load(root); !desktop || req.Button != "" && req.Button != "left" {
		return nil
	}
	window, _, _ := desktopPointTarget(root, req.X, req.Y)
	if window == root {
		return nil
	}
	hit := desktopHit(window, root, req.X, req.Y)
	if hit != 2 && hit != 8 && hit != 9 && hit != 20 && (hit < 10 || hit > 17) {
		return nil
	}
	g := &desktopGesture{root: root, window: window, hit: hit, origin: point{X: int32(req.X), Y: int32(req.Y)}, double: req.Clicks >= 2}
	procGetWindowRect.Call(window, uintptr(unsafe.Pointer(&g.bounds)))
	if hit == 2 && g.double {
		g.toggleMaximize()
	}
	return g
}

func (g *desktopGesture) toggleMaximize() {
	zoomed, _, _ := modUser32.NewProc("IsZoomed").Call(g.window)
	command := uintptr(3)
	if zoomed != 0 {
		command = 1
	}
	_ = desktopShellWindowCommand(g.root, g.window, command)
}

func (g *desktopGesture) update(req Request) error {
	if req.Phase == "up" {
		if g.hit == 2 && g.moved && !g.double {
			var area rect
			procGetClientRect.Call(g.root, uintptr(unsafe.Pointer(&area)))
			var command uintptr
			switch {
			case req.Y <= 10:
				command = 3
			case req.X <= 10:
				command = 4
			case req.X >= float64(area.Right-11):
				command = 5
			}
			if command != 0 {
				return desktopShellWindowCommand(g.root, g.window, command)
			}
		}
		if desktopHit(g.window, g.root, req.X, req.Y) == g.hit {
			switch g.hit {
			case 8:
				modUser32.NewProc("ShowWindowAsync").Call(g.window, 6)
			case 9:
				g.toggleMaximize()
			case 20:
				postWindowClose(nativeHandle(g.window))
			}
		}
		return nil
	}
	if g.double || g.hit != 2 && (g.hit < 10 || g.hit > 17) {
		return nil
	}
	dx, dy := int32(req.X)-g.origin.X, int32(req.Y)-g.origin.Y
	if !g.moved && dx > -4 && dx < 4 && dy > -4 && dy < 4 {
		return nil
	}
	if !g.moved {
		zoomed, _, _ := modUser32.NewProc("IsZoomed").Call(g.window)
		name, _ := windows.UTF16PtrFromString("Feather.Snapped")
		snapped, _, _ := modUser32.NewProc("GetPropW").Call(g.window, uintptr(unsafe.Pointer(name)))
		if g.hit == 2 && (zoomed != 0 || snapped != 0) {
			fraction := float64(g.origin.X-g.bounds.Left) / float64(max(1, g.bounds.Right-g.bounds.Left))
			_ = desktopShellWindowCommand(g.root, g.window, 1)
			procGetWindowRect.Call(g.window, uintptr(unsafe.Pointer(&g.bounds)))
			width, height := g.bounds.Right-g.bounds.Left, g.bounds.Bottom-g.bounds.Top
			g.bounds.Left = max(0, g.origin.X-int32(float64(width)*fraction))
			g.bounds.Top = max(0, g.origin.Y-16)
			g.bounds.Right, g.bounds.Bottom = g.bounds.Left+width, g.bounds.Top+height
		} else if g.hit != 2 {
			_ = desktopShellWindowCommand(g.root, g.window, 8)
		}
	}
	g.moved = true
	b := g.bounds
	var area rect
	procGetClientRect.Call(g.root, uintptr(unsafe.Pointer(&area)))
	if g.hit == 2 {
		width, height := b.Right-b.Left, b.Bottom-b.Top
		b.Left = min(max(0, b.Left+dx), max(0, area.Right-width))
		b.Top = min(max(0, b.Top+dy), max(0, area.Bottom-desktopTaskbarHeight-32))
		b.Right, b.Bottom = b.Left+width, b.Top+height
	} else {
		switch g.hit {
		case 10, 13, 16: // left edge
			b.Left = max(0, min(b.Left+dx, b.Right-160))
		case 11, 14, 17: // right edge
			b.Right = min(area.Right, max(b.Right+dx, b.Left+160))
		}
		switch g.hit {
		case 12, 13, 14: // top edge
			b.Top = max(0, min(b.Top+dy, b.Bottom-100))
		case 15, 16, 17: // bottom edge
			b.Bottom = min(area.Bottom-desktopTaskbarHeight, max(b.Bottom+dy, b.Top+100))
		}
	}
	if ok, _, err := procSetWindowPos.Call(g.window, 0, uintptr(b.Left), uintptr(b.Top), uintptr(b.Right-b.Left), uintptr(b.Bottom-b.Top), 0x0014); ok == 0 {
		return fmt.Errorf("desktop drag rejected: %w", err)
	}
	return nil
}
