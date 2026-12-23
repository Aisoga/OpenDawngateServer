package appwin

import (
	"os"
	"path/filepath"
	"testing"
)

// The resizable window's rectangle: the first one, the kept one, on screens of 100, 125 and 150 %.
func TestFrameBoxes(t *testing.T) {
	full := screen{Work: box{0, 0, 1920, 1040}, Scale: 1}
	at125 := screen{Work: box{1920, 0, 2560, 1392}, Scale: 1.25}
	at150 := screen{Work: box{0, 0, 1920, 1032}, Scale: 1.5}
	small := screen{Work: box{0, 0, 1366, 728}, Scale: 1}
	left := screen{Work: box{-1920, 0, 1920, 1040}, Scale: 1}
	for _, c := range []struct {
		name string
		got  box
		want box
	}{
		{"first", firstBox(full, 1440, 900), box{240, 70, 1440, 900}},
		{"first at 125 %", firstBox(at125, 1440, 900), box{1920 + 380, 133, 1800, 1125}},
		{"first at 150 %: what fits", firstBox(at150, 1440, 900), box{0, 0, 1920, 1032}},
		{"first on a small screen", firstBox(small, 1440, 900), box{0, 0, 1366, 728}},
		{"kept", keptBox(Place{X: 100, Y: 50, W: 1200, H: 800}, full, 1000, 640), box{100, 50, 1200, 800}},
		{"kept, on the left screen", keptBox(Place{X: -1800, Y: 50, W: 1200, H: 800}, left, 1000, 640), box{-1800, 50, 1200, 800}},
		{"kept, now at 125 %", keptBox(Place{X: 2000, Y: 50, W: 1200, H: 800}, at125, 1000, 640), box{2000, 50, 1500, 1000}},
		{"kept, now at 150 %: the work area", keptBox(Place{X: 10, Y: 5, W: 1440, H: 900}, at150, 1000, 640), box{10, 5, 1920, 1032}},
		{"kept, too small", keptBox(Place{X: 100, Y: 50, W: 300, H: 200}, full, 1000, 640), box{100, 50, 1000, 640}},
		{"kept, larger than the screen", keptBox(Place{X: 0, Y: 0, W: 3000, H: 2000}, full, 1000, 640), box{0, 0, 1920, 1040}},
		{"kept, half off the right edge", keptBox(Place{X: 1500, Y: 50, W: 1200, H: 800}, full, 1000, 640), box{1500, 50, 1200, 800}},
		{"kept, its strip out of reach", keptBox(Place{X: 1850, Y: 50, W: 1200, H: 800}, full, 1000, 640), box{360, 120, 1200, 800}},
		{"kept, above the screen", keptBox(Place{X: 100, Y: -500, W: 1200, H: 800}, full, 1000, 640), box{360, 120, 1200, 800}},
		{"kept, its screen gone", keptBox(Place{X: -1 << 20, W: 1200, H: 800}, full, 1000, 640), box{360, 120, 1200, 800}},
	} {
		if c.got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, c.got, c.want)
		}
	}
	for _, c := range []struct {
		s    screen
		w, h int
	}{{full, 1000, 640}, {at125, 1250, 800}, {at150, 1500, 960}, {screen{Work: box{0, 0, 1280, 680}, Scale: 1.5}, 1280, 680}} {
		if w, h := smallest(c.s, 1000, 640); w != c.w || h != c.h {
			t.Errorf("the smallest size on %+v: %d x %d, want %d x %d", c.s, w, h, c.w, c.h)
		}
	}
}

func TestPlaceFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "launcher", "window.json")
	if _, ok := readPlace(file); ok {
		t.Error("a place without a file")
	}
	want := Place{X: -1500, Y: 20, W: 1300, H: 700, Max: true}
	if err := writePlace(file, want); err != nil {
		t.Fatal(err)
	}
	if got, ok := readPlace(file); !ok || got != want {
		t.Errorf("read back %+v %v", got, ok)
	}
	for _, bad := range []string{"", "{", `{"x":1,"y":2}`, `{"x":1,"y":2,"w":-5,"h":7}`, `{"x":99999999,"y":2,"w":1000,"h":700}`} {
		os.WriteFile(file, []byte(bad), 0o600)
		if p, ok := readPlace(file); ok {
			t.Errorf("%q read as %+v", bad, p)
		}
	}
	if err := writePlace("", want); err != nil {
		t.Error(err)
	}
}

// A close asks the page; its answer, its silence and Start-Client's end decide.
func TestClosing(t *testing.T) {
	var c closing
	step := func(what string, got, want int) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %d, want %d", what, got, want)
		}
	}
	step("a page not drawn yet", c.want(false, false), closeGo)
	step("asked", c.want(true, false), closeAsk)
	step("asked again while it waits", c.want(true, false), closeNothing)
	step("stay", c.answer(false), closeStay)
	step("the timer of an answered question", c.late(), closeNothing)
	step("a stay without a question", c.answer(false), closeNothing)
	step("the player decides to leave later", c.answer(true), closeGo)
	c = closing{}
	step("asked", c.want(true, false), closeAsk)
	step("no answer", c.late(), closeGo)
	c = closing{}
	step("asked", c.want(true, false), closeAsk)
	step("Start-Client goes meanwhile", c.want(true, true), closeAsk)
	if !c.final {
		t.Error("not final")
	}
	step("a stay doesn't hold then", c.answer(false), closeNothing)
	step("a close during it", c.want(true, false), closeNothing)
	step("the draft is kept: the page lets go", c.answer(true), closeGo)
	c = closing{}
	c.want(true, true)
	step("the time is up", c.late(), closeGo)
}

func TestDoubleClick(t *testing.T) {
	for _, c := range []struct {
		since  int64
		dx, dy int
		want   bool
	}{{200, 0, 0, true}, {500, 4, -4, true}, {501, 0, 0, false}, {200, 5, 0, false}, {200, 0, -5, false}} {
		if got := doubleClick(c.since, 500, c.dx, c.dy, 4, 4); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}
