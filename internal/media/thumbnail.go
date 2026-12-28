package media

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"

	"golang.org/x/image/draw"
)

// Keep only a small JPEG for the shelf. Limit concurrent full-size decodes
// since even a single compressed comic page may contain millions of pixels.
var thumbnailSlots = make(chan struct{}, 2)

func Thumbnail(data []byte) []byte {
	if ImageExt(data) == "" {
		return nil
	}
	thumbnailSlots <- struct{}{}
	defer func() { <-thumbnailSlots }()
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	w, h := float64(src.Bounds().Dx()), float64(src.Bounds().Dy())
	scale := min(1, 300/w, 400/h)
	dst := image.NewRGBA(image.Rect(0, 0, max(1, int(math.Round(w*scale))), max(1, int(math.Round(h*scale)))))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, nil); err != nil {
		return nil
	}
	return buf.Bytes()
}
