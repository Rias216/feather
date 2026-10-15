package apphost

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
)

// frameEncoder compares pixels before resampling and JPEG encoding. Its caller
// holds the capture lock; cached frames are immutable and safe to return.
type frameEncoder struct {
	last     *FrameResult
	lastPix  []byte
	lastW    int
	lastH    int
	lastQ    int
	lastMaxW int
}

func (e *frameEncoder) encode(pixels []byte, width, height, quality, maxWidth int, revision string) (*FrameResult, error) {
	if quality <= 0 || quality > 100 {
		quality = 60
	}
	if maxWidth <= 0 || maxWidth > width {
		maxWidth = width
	}
	if e.last != nil && e.lastW == width && e.lastH == height && e.lastQ == quality && e.lastMaxW == maxWidth && bytes.Equal(e.lastPix, pixels) {
		key := e.last.Revision
		if revision == key {
			unchanged := *e.last
			unchanged.Data, unchanged.Unchanged = "", true
			return &unchanged, nil
		}
		return e.last, nil
	}
	hash := sha256.Sum256(pixels)
	key := fmt.Sprintf("%x:%d:%d:%d:%d", hash, width, height, quality, maxWidth)
	if e.last == nil || e.last.Revision != key {
		// The capture buffer stays locked through encoding, so no copy is needed.
		img := &image.RGBA{Pix: pixels, Stride: width * 4, Rect: image.Rect(0, 0, width, height)}
		ow, oh := width, height
		if width > maxWidth {
			oh = max(1, height*maxWidth/width)
			ow = maxWidth
			scaled := image.NewRGBA(image.Rect(0, 0, ow, oh))
			for dy := 0; dy < oh; dy++ {
				srcOff, dstOff := dy*height/oh*img.Stride, dy*scaled.Stride
				for dx := 0; dx < ow; dx++ {
					sx := dx * width / ow
					copy(scaled.Pix[dstOff+dx*4:dstOff+dx*4+4], img.Pix[srcOff+sx*4:srcOff+sx*4+4])
				}
			}
			img = scaled
		}
		var out bytes.Buffer
		if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
		e.lastPix = append(e.lastPix[:0], pixels...)
		e.lastW = width
		e.lastH = height
		e.lastQ = quality
		e.lastMaxW = maxWidth
		e.last = &FrameResult{
			Data:  "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(out.Bytes()),
			Width: ow, Height: oh, NativeWidth: width, NativeHeight: height, Revision: key,
		}
	}
	if revision == key {
		unchanged := *e.last
		unchanged.Data, unchanged.Unchanged = "", true
		return &unchanged, nil
	}
	return e.last, nil
}
