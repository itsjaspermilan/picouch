package player

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"
)

// bitmap is a premultiplied BGRA image in the layout mpv's overlay-add expects.
type bitmap struct {
	W, H int
	Pix  []byte
}

func decodeJPEG(data []byte) (image.Image, error) {
	return jpeg.Decode(bytes.NewReader(data))
}

// toBitmap scales the src rectangle of img to w×h (bilinear) and rounds the
// corners with the given radius, producing premultiplied BGRA.
func toBitmap(img image.Image, src image.Rectangle, w, h int, radius float64) *bitmap {
	out := &bitmap{W: w, H: h, Pix: make([]byte, w*h*4)}
	sw, sh := float64(src.Dx()), float64(src.Dy())
	if w <= 0 || h <= 0 || sw <= 0 || sh <= 0 {
		return out
	}
	sample := func(x, y int) (r, g, b float64) {
		x = min(max(x, src.Min.X), src.Max.X-1)
		y = min(max(y, src.Min.Y), src.Max.Y-1)
		cr, cg, cb, _ := img.At(x, y).RGBA()
		return float64(cr >> 8), float64(cg >> 8), float64(cb >> 8)
	}
	for y := range h {
		fy := (float64(y)+0.5)*sh/float64(h) - 0.5
		y0 := int(math.Floor(fy))
		dy := fy - float64(y0)
		for x := range w {
			fx := (float64(x)+0.5)*sw/float64(w) - 0.5
			x0 := int(math.Floor(fx))
			dx := fx - float64(x0)
			r00, g00, b00 := sample(src.Min.X+x0, src.Min.Y+y0)
			r10, g10, b10 := sample(src.Min.X+x0+1, src.Min.Y+y0)
			r01, g01, b01 := sample(src.Min.X+x0, src.Min.Y+y0+1)
			r11, g11, b11 := sample(src.Min.X+x0+1, src.Min.Y+y0+1)
			lerp := func(a, b, c, d float64) float64 {
				return (a*(1-dx)+b*dx)*(1-dy) + (c*(1-dx)+d*dx)*dy
			}
			a := cornerAlpha(x, y, w, h, radius)
			i := (y*w + x) * 4
			out.Pix[i] = byte(lerp(b00, b10, b01, b11)*a + 0.5)
			out.Pix[i+1] = byte(lerp(g00, g10, g01, g11)*a + 0.5)
			out.Pix[i+2] = byte(lerp(r00, r10, r01, r11)*a + 0.5)
			out.Pix[i+3] = byte(255*a + 0.5)
		}
	}
	return out
}

// cornerAlpha is the anti-aliased coverage of pixel (x, y) in a rounded rectangle.
func cornerAlpha(x, y, w, h int, r float64) float64 {
	if r <= 0 {
		return 1
	}
	px, py := float64(x)+0.5, float64(y)+0.5
	cx := math.Max(r, math.Min(px, float64(w)-r))
	cy := math.Max(r, math.Min(py, float64(h)-r))
	d := math.Hypot(px-cx, py-cy)
	return math.Max(0, math.Min(1, r-d+0.5))
}
