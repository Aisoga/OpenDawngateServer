package skins

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
	"testing/fstest"

	"dawngate/server/internal/setup/dds"
)

// cardPNG is a w x h picture whose pixel (x, y) is (x, y, 200, alpha).
func cardPNG(t *testing.T, w, h int, alpha uint8) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 200, alpha})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A package's card picture (SKIN7's pictures as card.png): it becomes a DDS like the shipped card (size, format,
// mips), its pixels the picture's with alpha 255 and the shipped card's outermost ring; no folder, no file, a
// picture of another size or a broken one is refused.
func TestPackageCard(t *testing.T) {
	const w, h = 8, 16
	ship := make([]byte, 4*w*h)
	for i := 0; i < w*h; i++ {
		copy(ship[4*i:], []byte{90, 91, 92, 255})
	}
	shipped, err := dds.Encode(w, h, ship, "argb", 2)
	if err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{"a.png": {Data: cardPNG(t, w, h, 128)}, "big.png": {Data: cardPNG(t, w+1, h, 255)},
		"bad.png": {Data: []byte("not a png")}}
	out, err := packageCard(fsys, "a.png", shipped)
	if err != nil {
		t.Fatal(err)
	}
	if oi, ni := ddsInfo(shipped), ddsInfo(out); oi != ni || len(out) != len(shipped) {
		t.Errorf("the card %+v (%d bytes), the shipped %+v (%d)", ni, len(out), oi, len(shipped))
	}
	_, _, px, err := dds.Decode(out)
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p := px[4*(y*w+x) : 4*(y*w+x)+4]
			want := []byte{byte(x), byte(y), 200, 255}
			if x == 0 || y == 0 || x == w-1 || y == h-1 {
				want = []byte{90, 91, 92, 255}
			}
			if !bytes.Equal(p, want) {
				t.Fatalf("pixel %d,%d: %v, want %v", x, y, p, want)
			}
		}
	}
	for _, name := range []string{"big.png", "bad.png", "none.png"} {
		if _, err := packageCard(fsys, name, shipped); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := packageCard(nil, "a.png", shipped); err == nil {
		t.Error("a card without a folder accepted")
	}
}
