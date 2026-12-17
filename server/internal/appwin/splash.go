package appwin

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	_ "image/png" // the picture's format
	"math"
)

// The loading logo: until the launcher's page has drawn itself, the window's process shows only a picture, without
// a window around it and see-through where the picture is (a PNG with an alpha channel: the project's emblem over
// its wordmark, server/cmd/assets/splash.png). It fades in, breathes while the browser engine starts, and fades out
// over the launcher's window once that shows, complete, in one piece. This file is the picture's arithmetic (any
// system); splash_windows.go is the window.

// The picture's size on a 100 % screen. The file holds it at twice that, so it stays sharp up to 200 %.
const (
	splashW = 440
	splashH = 360
)

// splashSize is the logo's size in pixels at a screen scale (1 = 100 %), never larger than the picture itself.
func splashSize(scale float64, srcW, srcH int) (w, h int) {
	if scale < 1 {
		scale = 1
	}
	w, h = int(splashW*scale+0.5), int(splashH*scale+0.5)
	if w > srcW || h > srcH {
		w, h = srcW, srcH
	}
	return w, h
}

// splashPixels decodes the picture and scales it down to w x h (each pixel the average of the area it covers). The
// result is what a layered window takes: 4 bytes a pixel, blue green red alpha, the colours already multiplied by
// the alpha, the top row first.
func splashPixels(png []byte, w, h int) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(png))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || sw <= 0 || sh <= 0 || w > sw || h > sh {
		return nil, errors.New("the picture is smaller than the logo it is for")
	}
	rgba := image.NewRGBA(image.Rect(0, 0, sw, sh)) // premultiplied, as the window wants it
	draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)

	// across, then down: each pass weighs the source pixels by how much of them the target pixel covers
	mid := make([]float32, w*sh*4)
	spans := coverage(sw, w)
	for y := 0; y < sh; y++ {
		row := rgba.Pix[y*rgba.Stride:]
		for x, sp := range spans {
			var acc [4]float32
			for i, wt := range sp.weights {
				p := row[(sp.first+i)*4:]
				acc[0] += float32(p[0]) * wt
				acc[1] += float32(p[1]) * wt
				acc[2] += float32(p[2]) * wt
				acc[3] += float32(p[3]) * wt
			}
			copy(mid[(y*w+x)*4:], acc[:])
		}
	}
	out := make([]byte, w*h*4)
	for y, sp := range coverage(sh, h) {
		for x := 0; x < w; x++ {
			var acc [4]float32
			for i, wt := range sp.weights {
				p := mid[((sp.first+i)*w+x)*4:]
				acc[0] += p[0] * wt
				acc[1] += p[1] * wt
				acc[2] += p[2] * wt
				acc[3] += p[3] * wt
			}
			o := out[(y*w+x)*4:]
			a := clampByte(acc[3])
			// blue, green, red; a colour never above its alpha (rounding)
			o[0], o[1], o[2], o[3] = min(clampByte(acc[2]), a), min(clampByte(acc[1]), a), min(clampByte(acc[0]), a), a
		}
	}
	return out, nil
}

// span is the source pixels one target pixel covers, with their shares (they sum to 1).
type span struct {
	first   int
	weights []float32
}

// coverage is, for each of n target pixels over src source pixels, its span.
func coverage(src, n int) []span {
	r := float64(src) / float64(n)
	out := make([]span, n)
	for i := range out {
		lo, hi := float64(i)*r, float64(i+1)*r
		first, last := int(math.Floor(lo)), int(math.Ceil(hi))-1
		if last >= src {
			last = src - 1
		}
		sp := span{first: first, weights: make([]float32, last-first+1)}
		for j := first; j <= last; j++ {
			sp.weights[j-first] = float32((math.Min(hi, float64(j+1)) - math.Max(lo, float64(j))) / r)
		}
		out[i] = sp
	}
	return out
}

func clampByte(v float32) byte {
	switch {
	case v <= 0:
		return 0
	case v >= 255:
		return 255
	}
	return byte(v + 0.5)
}

// The logo's times, in milliseconds: it fades in, then breathes between full and splashLow, and fades out when the
// launcher's window shows.
const (
	splashFadeIn  = 220
	splashBreath  = 1700
	splashFadeOut = 160
	splashLow     = 0.62
)

// splashAlpha is the logo's opacity (0..255) ms after it showed: the fade in, then the breathing.
func splashAlpha(ms int) byte {
	if ms < 0 {
		return 0
	}
	if ms < splashFadeIn {
		return byte(255 * float64(ms) / splashFadeIn)
	}
	phase := float64(ms-splashFadeIn) / splashBreath * 2 * math.Pi
	return byte(255 * (splashLow + (1-splashLow)*(0.5+0.5*math.Cos(phase))))
}

// splashLeaving is the opacity ms after the fade out began at opacity from (0: gone).
func splashLeaving(from byte, ms int) byte {
	if ms >= splashFadeOut || ms < 0 {
		return 0
	}
	return byte(float64(from) * (1 - float64(ms)/splashFadeOut))
}
