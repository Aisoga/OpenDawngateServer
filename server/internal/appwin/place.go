package appwin

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
)

// A resizable window's size and place: the first one, the one it kept, and the correction when the screen it was on
// is gone, smaller or scaled differently. Everything here is about the page's rectangle (the client area: Windows'
// invisible resize borders lie outside it).

// Place is what a resizable window keeps in its Options.Place file.
type Place struct {
	X   int  `json:"x"` // the screen's pixels
	Y   int  `json:"y"`
	W   int  `json:"w"` // 96-dpi pixels, so the size holds on a screen of another scale
	H   int  `json:"h"`
	Max bool `json:"maximised"`
}

// box is a rectangle in the screen's pixels.
type box struct{ X, Y, W, H int }

// screen is a monitor: its work area (without the taskbar) and its scale (1 = 96 dpi).
type screen struct {
	Work  box
	Scale float64
}

func scaled(n int, scale float64) int { return int(float64(n)*scale + 0.5) }

// firstBox is the first window's rectangle: w x h (96-dpi pixels) in the middle of the screen, or what fits there.
func firstBox(s screen, w, h int) box {
	b := box{W: min(scaled(w, s.Scale), s.Work.W), H: min(scaled(h, s.Scale), s.Work.H)}
	b.X, b.Y = s.Work.X+(s.Work.W-b.W)/2, s.Work.Y+(s.Work.H-b.H)/2
	return b
}

// smallest is the smallest size on a screen: minW x minH (96-dpi pixels), or the work area when that is smaller.
func smallest(s screen, minW, minH int) (w, h int) {
	return min(scaled(minW, s.Scale), s.Work.W), min(scaled(minH, s.Scale), s.Work.H)
}

// stripHeld is how much of the title strip must be on a screen for a window to be taken hold of (96-dpi pixels).
const stripHeld = 120

// keptBox is a kept place on the screen it lies on: its size in that screen's scale, never larger than the work area
// nor smaller than the smallest size. A window whose strip couldn't be reached there goes to the screen's middle.
func keptBox(p Place, s screen, minW, minH int) box {
	mw, mh := smallest(s, minW, minH)
	b := box{X: p.X, Y: p.Y, W: max(min(scaled(p.W, s.Scale), s.Work.W), mw), H: max(min(scaled(p.H, s.Scale), s.Work.H), mh)}
	held, strip := scaled(stripHeld, s.Scale), scaled(32, s.Scale)
	seen := min(b.X+b.W, s.Work.X+s.Work.W) - max(b.X, s.Work.X)
	if seen < held || b.Y < s.Work.Y || b.Y+strip > s.Work.Y+s.Work.H {
		b.X, b.Y = s.Work.X+(s.Work.W-b.W)/2, s.Work.Y+(s.Work.H-b.H)/2
	}
	return b
}

// onScreen moves a rectangle from one screen to the same spot of another, its size as it is (keptBox corrects it when
// the window opens again).
func onScreen(b box, from, to screen) box {
	k := to.Scale / from.Scale
	return box{X: to.Work.X + int(math.Round(float64(b.X-from.Work.X)*k)), Y: to.Work.Y + int(math.Round(float64(b.Y-from.Work.Y)*k)), W: b.W, H: b.H}
}

// readPlace reads a kept place (false: none, or not one).
func readPlace(file string) (Place, bool) {
	var p Place
	if file == "" {
		return p, false
	}
	b, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(b, &p) != nil || p.W <= 0 || p.H <= 0 || p.W > 1<<15 || p.H > 1<<15 ||
		p.X < -1<<20 || p.X > 1<<20 || p.Y < -1<<20 || p.Y > 1<<20 {
		return Place{}, false
	}
	return p, true
}

// writePlace keeps a place (a file cut short by a power loss is read as none).
func writePlace(file string, p Place) error {
	if file == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	b, _ := json.Marshal(p)
	return os.WriteFile(file, append(b, '\n'), 0o600)
}
