package skins

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"

	"dawngate/server/internal/setup/dds"
)

// A skin's card is a picture (SKIN7, the user, 2026-12-05: "the character cards don't seem to be an actual screenshot
// of the skin? It looks like a cheap imitation of it"): the shipped skins' cards are pictures of the model as the game
// draws it, which a recolour or a repaint of the default's card only imitates. So a skin package's card.png can be a
// picture of the skin taken in the game, cut to the card's size exactly (64 x 128 for Kindra); as part of a package it
// is the maker's file (packageCard).

// cardPicture is a card picture (a PNG; name for the messages) as a DDS like the shipped card (its size, format and
// mip count): its alpha dropped (255, the shipped cards') and its outermost pixel ring the shipped card's (the cards'
// thin grey frame). A picture of another size is refused.
func cardPicture(name string, raw, shipped []byte) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("skins: %s: %w", name, err)
	}
	in, err := dds.ReadInfo(shipped)
	if err != nil {
		return nil, err
	}
	w, h, spx, err := dds.Decode(shipped)
	if err != nil {
		return nil, err
	}
	if b := img.Bounds(); b.Dx() != w || b.Dy() != h {
		return nil, fmt.Errorf("skins: %s is %d x %d, the card is %d x %d", name, b.Dx(), b.Dy(), w, h)
	}
	rgba := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(rgba, rgba.Bounds(), img, img.Bounds().Min, draw.Src)
	px := rgba.Pix
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := 4 * (y*w + x)
			if x == 0 || y == 0 || x == w-1 || y == h-1 { // the frame
				copy(px[i:i+4], spx[i:i+4])
			}
			px[i+3] = 255
		}
	}
	out, err := dds.Encode(w, h, px, in.Format, in.Mips)
	if err != nil {
		return nil, fmt.Errorf("skins: %s: %w", name, err)
	}
	return out, nil
}
