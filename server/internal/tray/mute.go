package tray

import (
	"image"
	"image/color"
	"math"
)

// The mark on the icon while no notification is shown: a crossed-out loudspeaker on a dark disc, at the lower right in
// front of the icon. It is drawn into the icon's own pixels, so it fits every size Windows asks for.

var (
	markDisc    = color.NRGBA{22, 18, 22, 255}
	markSpeaker = color.NRGBA{246, 240, 232, 255}
	markCross   = color.NRGBA{255, 84, 70, 255}
)

const markPart = 0.7 // the mark's part of the icon's width

// drawMuted draws the mark into img (an icon's square picture).
func drawMuted(img *image.NRGBA) {
	r := img.Bounds()
	w, h := r.Dx(), r.Dy()
	size := math.Max(math.Round(float64(w)*markPart), math.Min(11, float64(w)))
	left, top := float64(w)-size, float64(h)-size
	const n = 8 // samples a pixel's side
	for y := int(top) - 2; y < h; y++ {
		for x := int(left) - 2; x < w; x++ {
			if x < 0 || y < 0 {
				continue
			}
			under := img.NRGBAAt(r.Min.X+x, r.Min.Y+y)
			var cr, cg, cb, ca float64 // premultiplied
			for i := 0; i < n*n; i++ {
				px := (float64(x) + (float64(i%n)+0.5)/n - left) / size
				py := (float64(y) + (float64(i/n)+0.5)/n - top) / size
				c, own := markAt(px, py, 1/size)
				if !own {
					c = under
				}
				a := float64(c.A) / 255
				cr, cg, cb, ca = cr+float64(c.R)*a, cg+float64(c.G)*a, cb+float64(c.B)*a, ca+a
			}
			var out color.NRGBA
			if ca > 0 {
				out = color.NRGBA{uint8(cr/ca + 0.5), uint8(cg/ca + 0.5), uint8(cb/ca + 0.5), uint8(ca/(n*n)*255 + 0.5)}
			}
			img.SetNRGBA(r.Min.X+x, r.Min.Y+y, out)
		}
	}
}

// markAt is the mark's colour at a place in its square (0 to 1); own is false outside of it. px is a pixel's width.
func markAt(x, y, px float64) (c color.NRGBA, own bool) {
	d := math.Hypot(x-0.5, y-0.5)
	switch {
	case d > 0.5+px*0.6:
		return c, false
	case d > 0.5:
		return color.NRGBA{}, true // a gap around the disc, so it stands off the icon
	}
	// a red cross at the right, as Windows' own muted loudspeaker has
	cx, cy := x-0.755, y-0.5
	if math.Abs(cx) < 0.16 && math.Abs(cy) < 0.16 && math.Min(math.Abs(cx-cy), math.Abs(cx+cy)) < 0.085 {
		return markCross, true
	}
	box := x >= 0.11 && x <= 0.30 && y >= 0.37 && y <= 0.63
	cone := x > 0.28 && x <= 0.53 && math.Abs(y-0.5) <= 0.13+(x-0.28)*0.72
	if box || cone {
		return markSpeaker, true
	}
	return markDisc, true
}
