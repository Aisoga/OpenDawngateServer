// Command barcut cuts every placed screenshot (p*.png) of a test session's folder to the match HUD's ability bar and
// enlarges the cut, so the rank pips and the "+" can be read without an image library (the mod packages' live
// script writes the cuts to <session>\bar\). Nearest neighbour; the same file names in the out folder.
//
// Usage (from server\):
//
//	go run ./tools/barcut <session dir> <out dir> [x0,y0,x1,y1] [scale]
//
// The rectangle is in fractions of the picture (default 0.39,0.86,0.54,0.97: the four ability icons at x 0.415,
// 0.447, 0.479, 0.511 and y 0.91 of a 16:9 match window, their pips under them and the "+" above); the scale 1-8
// (default 4).
package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// defaultBar is the HUD's ability bar in a match picture, as fractions of its size.
var defaultBar = [4]float64{0.39, 0.86, 0.54, 0.97}

func main() {
	n, err := cropDir(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "barcut:", err)
		os.Exit(2)
	}
	fmt.Printf("barcut: %d picture(s) cut\n", n)
}

// cropDir cuts every p*.png of args[0] to a rectangle (fractions) and scales it up by an integer factor into args[1]
// (same name): args <dir> <out dir> [x0,y0,x1,y1] [scale]. It returns how many pictures it wrote.
func cropDir(args []string) (int, error) {
	if len(args) < 2 || len(args) > 4 {
		return 0, fmt.Errorf("usage: barcut <dir> <out dir> [x0,y0,x1,y1] [scale]")
	}
	rect, scale := defaultBar, 4
	if len(args) >= 3 {
		parts := strings.Split(args[2], ",")
		if len(parts) != 4 {
			return 0, fmt.Errorf("the rectangle %q is not x0,y0,x1,y1", args[2])
		}
		for i, p := range parts {
			v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
			if err != nil || v < 0 || v > 1 {
				return 0, fmt.Errorf("%q is not a fraction", p)
			}
			rect[i] = v
		}
		if rect[0] >= rect[2] || rect[1] >= rect[3] {
			return 0, fmt.Errorf("an empty rectangle %v", rect)
		}
	}
	if len(args) == 4 {
		v, err := strconv.Atoi(args[3])
		if err != nil || v < 1 || v > 8 {
			return 0, fmt.Errorf("the scale %q is not 1-8", args[3])
		}
		scale = v
	}
	names, err := filepath.Glob(filepath.Join(args[0], "p*.png"))
	if err != nil {
		return 0, err
	}
	sort.Strings(names)
	if err := os.MkdirAll(args[1], 0o755); err != nil {
		return 0, err
	}
	n := 0
	for _, name := range names {
		if err := cropFile(name, filepath.Join(args[1], filepath.Base(name)), rect, scale); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func cropFile(in, out string, rect [4]float64, scale int) error {
	f, err := os.Open(in)
	if err != nil {
		return err
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil {
		return fmt.Errorf("%s: %v", in, err)
	}
	w, err := os.Create(out)
	if err != nil {
		return err
	}
	err = png.Encode(w, cropScale(img, rect, scale))
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	return err
}

// cropScale cuts img to rect (fractions of its bounds) and scales the cut by scale, nearest neighbour.
func cropScale(img image.Image, rect [4]float64, scale int) *image.RGBA {
	b := img.Bounds()
	x0 := b.Min.X + int(rect[0]*float64(b.Dx()))
	y0 := b.Min.Y + int(rect[1]*float64(b.Dy()))
	x1 := b.Min.X + int(rect[2]*float64(b.Dx()))
	y1 := b.Min.Y + int(rect[3]*float64(b.Dy()))
	if x1 <= x0 {
		x1 = x0 + 1
	}
	if y1 <= y0 {
		y1 = y0 + 1
	}
	out := image.NewRGBA(image.Rect(0, 0, (x1-x0)*scale, (y1-y0)*scale))
	for y := 0; y < out.Bounds().Dy(); y++ {
		for x := 0; x < out.Bounds().Dx(); x++ {
			out.Set(x, y, img.At(x0+x/scale, y0+y/scale))
		}
	}
	return out
}
