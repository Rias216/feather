//go:build windows

package apphost

import (
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

func TestFastPngPreservesOpaqueRGBAndCroppedRegions(t *testing.T) {
	_, _, ctx := integrationManager(t)
	worker, err := nativeHostExecutable(ctx)
	if err != nil {
		t.Fatal(err)
	}
	source, err := filepath.Abs(filepath.Join("testdata", "png_probe.cs"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	probe := filepath.Join(dir, "png-probe.exe")
	csc := filepath.Join(os.Getenv("WINDIR"), "Microsoft.NET", "Framework64", "v4.0.30319", "csc.exe")
	cmd := exec.CommandContext(ctx, csc, "/nologo", "/target:exe", "/out:"+probe, "/r:System.Drawing.dll", source)
	cmd.SysProcAttr = execHideWindow()
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile PNG probe: %v\n%s", err, output)
	}
	cmd = exec.CommandContext(ctx, probe, worker, dir)
	cmd.SysProcAttr = execHideWindow()
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("encode PNG probe: %v\n%s", err, output)
	}
	for i, area := range []image.Rectangle{image.Rect(0, 0, 137, 73), image.Rect(11, 7, 102, 56), image.Rect(136, 72, 137, 73)} {
		file, err := os.Open(filepath.Join(dir, strconv.Itoa(i)+".png"))
		if err != nil {
			t.Fatal(err)
		}
		pixels, err := png.Decode(file)
		file.Close()
		if err != nil {
			t.Fatal("invalid PNG stream:", err)
		}
		if pixels.Bounds().Dx() != area.Dx() || pixels.Bounds().Dy() != area.Dy() {
			t.Fatal("incorrect PNG region bounds", pixels.Bounds())
		}
		for y := 0; y < area.Dy(); y++ {
			for x := 0; x < area.Dx(); x++ {
				sx, sy := x+area.Min.X, y+area.Min.Y
				r, g, b, a := pixels.At(x, y).RGBA()
				if r != uint32((sx*17+sy*11)&255)*257 || g != uint32((sx*3+sy*7)&255)*257 || b != uint32((sx*5+sy*19)&255)*257 || a != 65535 {
					t.Fatalf("RGB/opacity corrupted at %d,%d: %d %d %d %d", sx, sy, r, g, b, a)
				}
			}
		}
	}
}
