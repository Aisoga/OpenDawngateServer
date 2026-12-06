package skins

import (
	"bytes"
	"testing"
)

// A whole drop is laid over the shipped texels by its alpha (the shipped alpha stays); its packed form (DeltaPixels)
// gives the same texels, and holds nothing where the result is the shipped texel.
func TestDropPixels(t *testing.T) {
	base := []byte{10, 20, 30, 40, 200, 100, 50, 255, 0, 0, 0, 0, 255, 255, 255, 7}
	drop := []byte{99, 99, 99, 0, 0, 0, 0, 255, 255, 128, 0, 128, 255, 255, 255, 255}
	got := append([]byte(nil), base...)
	if err := DropPixels(got, drop, false); err != nil {
		t.Fatal(err)
	}
	want := []byte{10, 20, 30, 40, 0, 0, 0, 255, 128, 64, 0, 0, 255, 255, 255, 7}
	if !bytes.Equal(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
	delta := DeltaPixels(base, got)
	if !bytes.Equal(delta[0:4], []byte{0, 0, 0, 0}) || !bytes.Equal(delta[12:16], []byte{0, 0, 0, 0}) || delta[7] != 255 || delta[11] != 255 {
		t.Errorf("delta %v", delta)
	}
	again := append([]byte(nil), base...)
	if err := DropPixels(again, delta, true); err != nil || !bytes.Equal(again, got) {
		t.Errorf("the packed form gives %v (%v), want %v", again, err, got)
	}
	if err := DropPixels(append([]byte(nil), base...), []byte{1, 1, 1, 128, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, true); err == nil {
		t.Error("a packed texel of alpha 128 taken")
	}
	if err := DropPixels(base, drop[:4], false); err == nil {
		t.Error("a drop of another size taken")
	}
}

// PNG round trip of straight-alpha pixels (a transparent texel keeps its colour).
func TestPNGRoundTrip(t *testing.T) {
	px := []byte{1, 2, 3, 0, 4, 5, 6, 255, 7, 8, 9, 128, 10, 11, 12, 1}
	b, err := EncodePNG(2, 2, px)
	if err != nil {
		t.Fatal(err)
	}
	w, h, got, err := DecodePNG(b)
	if err != nil || w != 2 || h != 2 || !bytes.Equal(got, px) {
		t.Errorf("%d x %d %v %v", w, h, got, err)
	}
}
