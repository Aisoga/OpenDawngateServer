package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestCropScale(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 50))
	img.Set(50, 25, color.RGBA{255, 0, 0, 255})
	out := cropScale(img, [4]float64{0.5, 0.5, 0.6, 0.6}, 3)
	if out.Bounds().Dx() != 30 || out.Bounds().Dy() != 15 {
		t.Fatalf("size %v", out.Bounds())
	}
	if r, _, _, _ := out.At(2, 2).RGBA(); r != 0xFFFF {
		t.Errorf("the top-left pixel isn't the source's (50, 25)")
	}
	if r, _, _, _ := out.At(3, 3).RGBA(); r != 0 {
		t.Errorf("(3, 3) should be the source's (51, 26)")
	}
}

func TestCropDir(t *testing.T) {
	dir, out := t.TempDir(), filepath.Join(t.TempDir(), "bar")
	for _, name := range []string{"p60.png", "p64.png", "t70.png"} {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 192, 108))); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	n, err := cropDir([]string{dir, out})
	if err != nil || n != 2 {
		t.Fatalf("cropDir: %d, %v (want the two p*.png)", n, err)
	}
	f, err := os.Open(filepath.Join(out, "p64.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfg, err := png.DecodeConfig(f)
	if err != nil {
		t.Fatal(err)
	}
	// the default bar of a 192 x 108 picture: x 74-103, y 92-104, four times larger
	if cfg.Width != (103-74)*4 || cfg.Height != (104-92)*4 {
		t.Errorf("cut %dx%d", cfg.Width, cfg.Height)
	}
	for _, bad := range [][]string{{dir}, {dir, out, "0.5,0.5,0.4,0.6"}, {dir, out, "0,0,1,1", "9"}, {dir, out, "a,b"}} {
		if _, err := cropDir(bad); err == nil {
			t.Errorf("%v: no error", bad)
		}
	}
}
