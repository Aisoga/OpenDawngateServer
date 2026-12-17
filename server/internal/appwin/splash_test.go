package appwin

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"

	"dawngate/server/cmd/assets"
)

// The loading logo's picture: the repository's splash.png is twice the logo's size on a 100 % screen, see-through
// around the logo, and comes out of splashPixels as a layered window takes it (premultiplied, blue first).
func TestSplashPicture(t *testing.T) {
	b, err := assets.FS.ReadFile("splash.png")
	if err != nil {
		t.Fatalf("no splash.png in server/cmd/assets: %v", err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width != 2*splashW || cfg.Height != 2*splashH {
		t.Fatalf("splash.png is %d x %d (%v), not %d x %d", cfg.Width, cfg.Height, err, 2*splashW, 2*splashH)
	}
	for _, scale := range []float64{1, 1.25, 1.5, 2, 3} {
		w, h := splashSize(scale, cfg.Width, cfg.Height)
		if scale <= 2 && (w != int(splashW*scale+0.5) || h != int(splashH*scale+0.5)) || w > cfg.Width || h > cfg.Height {
			t.Fatalf("scale %v: %d x %d", scale, w, h)
		}
		pix, err := splashPixels(b, w, h)
		if err != nil || len(pix) != w*h*4 {
			t.Fatalf("scale %v: %d bytes, %v", scale, len(pix), err)
		}
		at := func(x, y int) []byte { return pix[(y*w+x)*4 : (y*w+x)*4+4] }
		if c := at(2, 2); c[3] != 0 || c[0] != 0 || c[1] != 0 || c[2] != 0 {
			t.Errorf("scale %v: the corner isn't see-through: %v", scale, c)
		}
		// the sun in the gate: opaque, more red than blue (blue is the first byte)
		if c := at(w/2, h*41/100); c[3] != 255 || c[2] < 200 || c[0] > c[2] {
			t.Errorf("scale %v: the middle of the emblem is %v (blue green red alpha)", scale, c)
		}
		seen := 0
		for i := 0; i < len(pix); i += 4 {
			if a := pix[i+3]; pix[i] > a || pix[i+1] > a || pix[i+2] > a {
				t.Fatalf("scale %v: pixel %d isn't premultiplied: %v", scale, i/4, pix[i:i+4])
			} else if a > 0 {
				seen++
			}
		}
		if seen < w*h/10 || seen > w*h*9/10 {
			t.Errorf("scale %v: %d of %d pixels show", scale, seen, w*h)
		}
	}
	if _, err := splashPixels(b, cfg.Width+1, cfg.Height); err == nil {
		t.Error("a logo larger than its picture was made")
	}
	if _, err := splashPixels([]byte("no picture"), 10, 10); err == nil {
		t.Error("no error for what is no picture")
	}
}

// Scaling down averages areas: a picture half white, half see-through, made half as wide, keeps a sharp edge where
// the edge falls between target pixels and a half-covered pixel where it doesn't; every span's shares sum to 1.
func TestSplashScaling(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 6, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 3; x++ {
			img.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	pix, err := splashPixels(buf.Bytes(), 3, 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := []byte{255, 255, 255, 255, 128, 128, 128, 128, 0, 0, 0, 0}; !bytes.Equal(pix, want) {
		t.Errorf("6 x 2 to 3 x 1: %v, want %v", pix, want)
	}
	for _, c := range [][2]int{{880, 440}, {880, 550}, {720, 450}, {7, 3}, {5, 5}} {
		for i, sp := range coverage(c[0], c[1]) {
			sum := float32(0)
			for _, w := range sp.weights {
				sum += w
			}
			if math.Abs(float64(sum)-1) > 1e-4 || sp.first < 0 || sp.first+len(sp.weights) > c[0] {
				t.Fatalf("%d to %d: pixel %d covers %d..%d with shares summing to %v", c[0], c[1], i, sp.first, sp.first+len(sp.weights)-1, sum)
			}
		}
	}
}

// The logo's opacity: from nothing to full in the fade in, then between full and its low point, never a jump of
// more than a few steps from one tick to the next; the fade out ends at nothing.
func TestSplashOpacity(t *testing.T) {
	if splashAlpha(-5) != 0 || splashAlpha(0) != 0 || splashAlpha(splashFadeIn) != 255 {
		t.Errorf("the fade in: %d %d %d", splashAlpha(-5), splashAlpha(0), splashAlpha(splashFadeIn))
	}
	low := byte(255)
	prev := splashAlpha(splashFadeIn)
	for ms := splashFadeIn; ms < splashFadeIn+3*splashBreath; ms += 33 {
		a := splashAlpha(ms)
		if d := int(a) - int(prev); d > 12 || d < -12 {
			t.Fatalf("at %d ms the opacity jumps from %d to %d", ms, prev, a)
		}
		prev, low = a, min(low, a)
	}
	if want := 255 * splashLow; float64(low) < want-1 || float64(low) > want+4 {
		t.Errorf("the lowest opacity is %d, not about %.0f", low, want)
	}
	if splashLeaving(200, 0) != 200 || splashLeaving(200, splashFadeOut/2) != 100 || splashLeaving(200, splashFadeOut) != 0 ||
		splashLeaving(200, 10*splashFadeOut) != 0 {
		t.Errorf("the fade out: %d %d %d", splashLeaving(200, 0), splashLeaving(200, splashFadeOut/2), splashLeaving(200, splashFadeOut))
	}
}
