package bufficons

import "math"

// The pictures are made in float64 the way the mockup's Python (colorsys) made them: rgbToHSV and hsvToRGB are
// colorsys's formulas, and a channel goes back to a byte with round-half-to-even (Python's round). Go on amd64 fuses
// no multiply-adds, so the bytes are the same on every PC and server the setup runs on (Windows and Linux, amd64);
// the tests pin them.

// rgbToHSV is colorsys.rgb_to_hsv: r, g, b in 0..1 -> h in 0..1 (a fraction of the circle), s, v in 0..1.
func rgbToHSV(r, g, b float64) (h, s, v float64) {
	maxc := math.Max(r, math.Max(g, b))
	minc := math.Min(r, math.Min(g, b))
	v = maxc
	if minc == maxc {
		return 0, 0, v
	}
	s = (maxc - minc) / maxc
	rc := (maxc - r) / (maxc - minc)
	gc := (maxc - g) / (maxc - minc)
	bc := (maxc - b) / (maxc - minc)
	switch {
	case r == maxc:
		h = bc - gc
	case g == maxc:
		h = 2.0 + rc - bc
	default:
		h = 4.0 + gc - rc
	}
	h = math.Mod(h/6.0, 1.0)
	if h < 0 {
		h += 1.0
	}
	return h, s, v
}

// hsvToRGB is colorsys.hsv_to_rgb.
func hsvToRGB(h, s, v float64) (r, g, b float64) {
	if s == 0 {
		return v, v, v
	}
	i := math.Floor(h * 6.0)
	f := h*6.0 - i
	p := v * (1.0 - s)
	q := v * (1.0 - s*f)
	t := v * (1.0 - s*(1.0-f))
	switch int(i) % 6 {
	case 0:
		return v, t, p
	case 1:
		return q, v, p
	case 2:
		return p, v, t
	case 3:
		return p, q, v
	case 4:
		return t, p, v
	}
	return v, p, q
}

func toByte(c float64) byte {
	return byte(math.RoundToEven(math.Max(0, math.Min(255, c*255))))
}

// MeanHue is the picture's dominant hue in degrees: the circular mean of the pixels' hues, each weighted by its
// saturation times value (so dark and grey pixels count little). Fenmore's E icon gives about 202.
func MeanHue(rgba []byte) float64 {
	var sx, sy float64
	for i := 0; i+3 < len(rgba); i += 4 {
		h, s, v := rgbToHSV(float64(rgba[i])/255, float64(rgba[i+1])/255, float64(rgba[i+2])/255)
		w := s * v
		sx += math.Cos(2*math.Pi*h) * w
		sy += math.Sin(2*math.Pi*h) * w
	}
	d := math.Atan2(sy, sx) * 180 / math.Pi
	return math.Mod(d+360, 360)
}

// Recolor shifts every pixel's hue so the picture's mean hue (base, degrees) becomes hue (degrees; Keep leaves it),
// multiplies saturation and value by sat and val (capped at 1), then mixes each channel toward white by
// whiten × value (bright parts whiten more, shadows stay dark). Alpha is kept. A new slice.
func Recolor(rgba []byte, base, hue, sat, val, whiten float64) []byte {
	shift := 0.0
	if hue != Keep {
		shift = (hue - base) / 360.0
	}
	out := make([]byte, len(rgba))
	for i := 0; i+3 < len(rgba); i += 4 {
		h, s, v := rgbToHSV(float64(rgba[i])/255, float64(rgba[i+1])/255, float64(rgba[i+2])/255)
		h = math.Mod(h+shift, 1.0)
		if h < 0 {
			h += 1.0
		}
		s = math.Min(1.0, s*sat)
		v = math.Min(1.0, v*val)
		r, g, b := hsvToRGB(h, s, v)
		mix := whiten * v
		out[i] = toByte(r + (1-r)*mix)
		out[i+1] = toByte(g + (1-g)*mix)
		out[i+2] = toByte(b + (1-b)*mix)
		out[i+3] = rgba[i+3]
	}
	return out
}
