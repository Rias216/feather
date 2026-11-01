package apphost

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestUniformRegionsUseNativeCoordinatesAcrossDifferentPalettes(t *testing.T) {
	for _, paper := range []color.RGBA{{255, 255, 255, 255}, {20, 180, 90, 255}, {32, 32, 32, 255}} {
		img := image.NewRGBA(image.Rect(10, 20, 410, 320))
		draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{80, 90, 100, 255}), image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(110, 80, 310, 260), image.NewUniform(paper), image.Point{}, draw.Src)
		regions := uniformRegions(img, 800, 600)
		found := false
		for _, r := range regions {
			if r.X == 200 && r.Y == 120 && r.Width == 400 && r.Height == 360 {
				found = true
			}
		}
		if !found {
			t.Fatalf("lost observed rectangle in native space for %v: %+v", paper, regions)
		}
	}
}

func TestUniformRegionsDoNotInferAcrossInkOrReturnTinyTargets(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(198, 0, 202, 300), image.NewUniform(color.Black), image.Point{}, draw.Src)
	regions := uniformRegions(img, 400, 300)
	for _, r := range regions {
		if r.Color == "#ffffff" && r.Width > 198 {
			t.Fatalf("region bridged visible ink: %+v", r)
		}
	}
	if got := uniformRegions(image.NewRGBA(image.Rect(0, 0, 10, 10)), 10, 10); len(got) != 0 {
		t.Fatal("tiny UI targets reported as large regions", got)
	}
}
