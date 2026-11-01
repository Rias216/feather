package apphost

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/jpeg"
	"sort"
	"strings"
)

// UniformRegion is a geometric hint, not a claim that a rectangle is a canvas,
// document or clickable control. All coordinates use the captured native client.
type UniformRegion struct {
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Color  string `json:"color"`
}

func frameRegions(frame *FrameResult) ([]UniformRegion, error) {
	_, data, ok := strings.Cut(frame.Data, ",")
	if !ok {
		return nil, fmt.Errorf("screenshot has no encoded pixels")
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	return uniformRegions(img, frame.NativeWidth, frame.NativeHeight), nil
}

// Bounded, application-independent analysis of the existing capture. Quantized
// color tolerates JPEG noise. Largest rectangles never bridge text/ink holes.
func uniformRegions(img image.Image, nativeWidth, nativeHeight int) []UniformRegion {
	b := img.Bounds()
	if b.Dx() == 0 || b.Dy() == 0 || nativeWidth <= 0 || nativeHeight <= 0 {
		return nil
	}
	step := max(1, (max(b.Dx(), b.Dy())+799)/800)
	w, h := b.Dx()/step, b.Dy()/step
	if w == 0 || h == 0 {
		return nil
	}
	pixels := make([]uint16, w*h)
	counts := make([]int, 4096)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bl, _ := img.At(b.Min.X+x*step, b.Min.Y+y*step).RGBA()
			key := uint16((r>>12)<<8 | (g>>12)<<4 | bl>>12)
			pixels[y*w+x] = key
			counts[key]++
		}
	}
	colors := make([]int, 4096)
	for i := range colors {
		colors[i] = i
	}
	sort.Slice(colors, func(i, j int) bool {
		if counts[colors[i]] == counts[colors[j]] {
			return colors[i] < colors[j]
		}
		return counts[colors[i]] > counts[colors[j]]
	})
	type candidate struct {
		rect  image.Rectangle
		color int
	}
	var candidates []candidate
	for _, color := range colors[:8] {
		if counts[color] < w*h/100 {
			continue
		}
		heights := make([]int, w+1)
		best := image.Rectangle{}
		stack := make([]int, 0, w+1)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				if pixels[y*w+x] == uint16(color) {
					heights[x]++
				} else {
					heights[x] = 0
				}
			}
			stack = stack[:0]
			for x := 0; x <= w; x++ {
				for len(stack) > 0 && heights[stack[len(stack)-1]] > heights[x] {
					top := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					left := 0
					if len(stack) > 0 {
						left = stack[len(stack)-1] + 1
					}
					rect := image.Rect(left, y-heights[top]+1, x, y+1)
					if rect.Dx()*rect.Dy() > best.Dx()*best.Dy() {
						best = rect
					}
				}
				stack = append(stack, x)
			}
		}
		if best.Dx()*step >= 80 && best.Dy()*step >= 60 && best.Dx()*best.Dy() >= w*h/100 {
			candidates = append(candidates, candidate{best, color})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].rect.Dx()*candidates[i].rect.Dy() > candidates[j].rect.Dx()*candidates[j].rect.Dy()
	})
	regions := make([]UniformRegion, 0, min(4, len(candidates)))
	for _, c := range candidates[:min(4, len(candidates))] {
		x, y := c.rect.Min.X*step*nativeWidth/b.Dx(), c.rect.Min.Y*step*nativeHeight/b.Dy()
		right, bottom := c.rect.Max.X*step*nativeWidth/b.Dx(), c.rect.Max.Y*step*nativeHeight/b.Dy()
		regions = append(regions, UniformRegion{X: x, Y: y, Width: right - x, Height: bottom - y, Color: fmt.Sprintf("#%02x%02x%02x", ((c.color>>8)&15)*17, ((c.color>>4)&15)*17, (c.color&15)*17)})
	}
	return regions
}
