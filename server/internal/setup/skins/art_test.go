package skins

import (
	"bytes"
	"math"
	"testing"

	"dawngate/server/internal/content"
)

// orangeRecolor is SKIN2's diffuse recolour of Kindra's purple (hues 255-335) to orange and gold, saturated and lifted.
var orangeRecolor = content.Recolor{Hue: [2]float64{255, 335}, To: [2]float64{20, 44}, Chroma: [2]float64{0.04, 0.1}, Feather: 12,
	SatScale: 1.2, SatAdd: 0.12, Lift: 3}

// The recolouring on made-up pixels: Kindra's outfit purple, its dark fold and the magenta trim turn orange to gold
// (hues in the target window, saturated, the mid-tones lifted); her skin, a grey, the red mouth and the blue
// specular sheen stay; a hue in the feather moves part of the way; alpha stays.
func TestRecolorPixels(t *testing.T) {
	d := orangeRecolor
	cases := []struct {
		name        string
		in          [4]byte
		changed     bool
		hueLo, hueH float64
	}{
		{"purple", [4]byte{92, 40, 150, 0}, true, 20, 30},
		{"dark fold", [4]byte{40, 16, 64, 0}, true, 20, 30},
		{"magenta trim", [4]byte{200, 30, 210, 246}, true, 28, 40},
		{"skin", [4]byte{240, 200, 170, 0}, false, 0, 0},
		{"grey metal", [4]byte{120, 120, 125, 0}, false, 0, 0},
		{"red mouth", [4]byte{170, 40, 40, 0}, false, 0, 0},
		{"blue sheen", [4]byte{90, 100, 200, 0}, false, 0, 0},
	}
	for _, c := range cases {
		px := []byte{c.in[0], c.in[1], c.in[2], c.in[3]}
		RecolorPixels(px, d)
		if px[3] != c.in[3] {
			t.Errorf("%s: alpha %d", c.name, px[3])
		}
		if !c.changed {
			if !bytes.Equal(px, c.in[:]) {
				t.Errorf("%s: %v -> %v, want unchanged", c.name, c.in, px)
			}
			continue
		}
		h, s, v := rgbToHSV(float64(px[0])/255, float64(px[1])/255, float64(px[2])/255)
		_, s0, v0 := rgbToHSV(float64(c.in[0])/255, float64(c.in[1])/255, float64(c.in[2])/255)
		if h < c.hueLo || h > c.hueH || s < s0 || v <= v0 {
			t.Errorf("%s: %v -> %v (hue %.1f, s %.2f <- %.2f, v %.2f <- %.2f)", c.name, c.in, px, h, s, s0, v, v0)
		}
	}
	// the feather: 6 degrees outside a 12-degree feather is half way
	r := content.Recolor{Hue: [2]float64{100, 200}, To: [2]float64{0, 0}, Chroma: [2]float64{0, 0.01}, Feather: 12,
		SatScale: 1, Lift: 1}
	if w := hueWeight(94, r); math.Abs(w-0.5) > 1e-9 {
		t.Errorf("feather weight %v", w)
	}
	if w := hueWeight(355, content.Recolor{Hue: [2]float64{0, 20}, Feather: 10}); math.Abs(w-0.5) > 1e-9 {
		t.Errorf("weight across 0 degrees %v", w)
	}
	// HSV round trip
	for _, c := range [][3]float64{{0.2, 0.4, 0.9}, {1, 0.5, 0}, {0.3, 0.3, 0.3}, {0.9, 0.1, 0.5}} {
		h, s, v := rgbToHSV(c[0], c[1], c[2])
		r, g, b := hsvToRGB(h, s, v)
		if math.Abs(r-c[0])+math.Abs(g-c[1])+math.Abs(b-c[2]) > 1e-9 {
			t.Errorf("HSV round trip %v -> %v %v %v", c, r, g, b)
		}
	}
}
