package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"time"

	"github.com/Rias216/feather/internal/apphost"
)

// Calibration/self-test, never a model result. Derive the document region from
// the current capture rather than retaining a window size or drawing origin.
func paintProbe(m *apphost.Manager, owner, exe, dir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	launch, err := m.Do(ctx, owner, apphost.Request{Action: "launch", Path: exe, Observe: true})
	if err != nil {
		return err
	}
	raw, _ := json.MarshalIndent(launch, "", "  ")
	_ = os.WriteFile(filepath.Join(dir, "launch.json"), raw, 0600)
	var v struct{ Instance apphost.Instance }
	_ = json.Unmarshal(raw, &v)
	id := v.Instance.ID
	value, err := m.Do(ctx, owner, apphost.Request{Action: "frame", App: id, Landmarks: true, Quality: 90})
	if err != nil {
		return err
	}
	frame := value.(*apphost.FrameResult)
	var paper apphost.UniformRegion
	for _, r := range frame.Regions {
		if r.Color == "#ffffff" && r.Width*r.Height > paper.Width*paper.Height {
			paper = r
		}
	}
	if paper.Width < 400 || paper.Height < 300 {
		return fmt.Errorf("no suitable observed white document: %+v", frame.Regions)
	}
	point := func(x, y float64) []float64 {
		return []float64{float64(paper.X) + x*float64(paper.Width), float64(paper.Y) + y*float64(paper.Height)}
	}
	flow, err := m.Do(ctx, owner, apphost.Request{Action: "flow", App: id, Steps: []apphost.Request{
		{Action: "fill", Target: "id:1001", Text: "8", Commit: "Enter"},
		{Action: "stroke", Stamp: true, Spacing: 4, Points: [][]float64{point(.25, .35), point(.75, .35), point(.75, .8), point(.25, .8), point(.25, .35)}},
		{Action: "stroke", Stamp: true, Spacing: 4, Points: [][]float64{point(.2, .35), point(.5, .1), point(.8, .35), point(.2, .35)}},
	}})
	raw, _ = json.MarshalIndent(flow, "", "  ")
	_ = os.WriteFile(filepath.Join(dir, "probe-stroke.json"), raw, 0600)
	if err != nil {
		return err
	}
	if flow.(map[string]any)["status"] != "complete" {
		return fmt.Errorf("native probe stopped; inspect probe-stroke.json")
	}
	path := filepath.Join(dir, "probe.png")
	if _, err = m.Do(ctx, owner, apphost.Request{Action: "screenshot", App: id, Path: path}); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return err
	}
	for _, p := range [][]float64{point(.5, .1), point(.5, .8), point(.25, .6), point(.75, .6)} {
		dark := false
		for y := int(p[1]) - 3; y <= int(p[1])+3; y++ {
			for x := int(p[0]) - 3; x <= int(p[0])+3; x++ {
				r, g, b, _ := img.At(x, y).RGBA()
				dark = dark || r+g+b < 3*32767
			}
		}
		if !dark {
			return fmt.Errorf("native gesture did not paint expected observed point %v", p)
		}
	}
	start, end := point(.3, .35), point(.7, .35)
	ink, total := 0, 0
	for x := int(start[0]); x <= int(end[0]); x++ {
		dark := false
		for y := int(start[1]) - 2; y <= int(start[1])+2; y++ {
			r, g, b, _ := img.At(x, y).RGBA()
			dark = dark || r+g+b < 3*40000
		}
		if dark {
			ink++
		}
		total++
	}
	if ink*100 < total*95 {
		return fmt.Errorf("brush path is dotted rather than continuous: %d/%d samples", ink, total)
	}
	return nil
}
