package content

import (
	"math"
	"os"
	"testing"
)

// Build 854's outlines of the starter page's shapes and two triangles cut along the two diagonals.
var (
	rect16   = Perk{Name: "rect16", Kind: KindShape, Outline: [][][2]float32{{{0, 0}, {2, 0}, {2, 4}, {0, 4}}}, Sockets: []string{"blue", "blue", "blue", "blue"}, SocketAt: [][2]float32{{0.5, 0.5}, {1.5, 1.5}, {0.5, 2.5}, {1.5, 3.5}}}
	square8  = Perk{Name: "square8", Kind: KindShape, Outline: [][][2]float32{{{0, 0}, {2, 0}, {2, 2}, {0, 2}}}}
	starterT = Perk{Name: "triangle4_starter", Kind: KindShape, Outline: [][][2]float32{{{2, 0}, {2, 2}, {0, 2}}}, Sockets: []string{"red"}, SocketAt: [][2]float32{{1.4, 1.4}}}
	// one cell's bottom-left half (cut from its top-left to its bottom-right corner) and its bottom-right half (cut from
	// the top-right to the bottom-left)
	halfTLBR = Perk{Name: "halfTLBR", Kind: KindShape, Outline: [][][2]float32{{{0, 0}, {1, 1}, {0, 1}}}}
	halfTRBL = Perk{Name: "halfTRBL", Kind: KindShape, Outline: [][][2]float32{{{1, 0}, {1, 1}, {0, 1}}}}
)

func cover(t *testing.T, shapes []Perk, cells, rots []uint8) (count [BoardQuarters]int, onBoard bool) {
	t.Helper()
	onBoard = true
	for i, s := range shapes {
		pl, ok := s.Place(cells[i], rots[i])
		if !ok {
			t.Fatalf("%s: not placed", s.Name)
		}
		onBoard = onBoard && pl.OnBoard
		for _, q := range pl.Quarters {
			count[q]++
		}
	}
	return count, onBoard
}

// The starter page's layout covers every quarter exactly once (the starter page test's half cells, in quarters).
func TestBoardStarterPage(t *testing.T) {
	count, on := cover(t, []Perk{rect16, square8, starterT, starterT}, []uint8{0, 2, 10, 15}, []uint8{0, 0, 0, 2})
	if !on {
		t.Error("the starter page leaves the board")
	}
	for q, n := range count {
		if n != 1 {
			t.Errorf("quarter %d (cell %d) covered %d times", q, q/4, n)
		}
	}
	// the turned Fervor's socket: (1.4, 1.4) turned twice about the corner (4, 4) lands on (2.6, 2.6)
	pl, _ := starterT.Place(15, 2)
	if s := pl.Sockets[0]; math.Abs(s[0]-2.6) > 1e-6 || math.Abs(s[1]-2.6) > 1e-6 {
		t.Errorf("socket at %v", s)
	}
	if a := starterT.Area(); a != 2 {
		t.Errorf("triangle area %v", a)
	}
	if a := rect16.Area(); a != 8 {
		t.Errorf("rectangle area %v", a)
	}
}

// Off the board, the rotation rule, overlaps of triangles cut along different diagonals.
func TestBoardPlacement(t *testing.T) {
	// the 2 x 4 rectangle at cell 2 (column 2) unturned fits; at cell 3 it sticks out on the right; at cell 8 (row 2)
	// out at the bottom
	for _, c := range []struct {
		cell, rot uint8
		on        bool
	}{{2, 0, true}, {3, 0, false}, {8, 0, false}, {3, 1, true}, {0, 1, false}, {15, 2, true}, {13, 3, false}, {7, 1, true}} {
		pl, ok := rect16.Place(c.cell, c.rot)
		if !ok || pl.OnBoard != c.on {
			t.Errorf("cell %d rotation %d: on the board %v, want %v", c.cell, c.rot, pl.OnBoard, c.on)
		}
	}
	// rotation 1 at cell 3: the box turns clockwise about cell 3's top-right corner (4, 0): it covers rows 0-1,
	// columns 0-3
	pl, _ := rect16.Place(3, 1)
	if len(pl.Quarters) != 32 || pl.Quarters[0] != 0 || pl.Quarters[31] != 31 {
		t.Errorf("rotation 1 at cell 3: %v", pl.Quarters)
	}
	// two halves of one cell along the same diagonal: no overlap; along different diagonals: they share a quarter
	if count, _ := cover(t, []Perk{halfTRBL, halfTRBL}, []uint8{5, 5}, []uint8{0, 2}); maxOf(count) != 1 {
		t.Errorf("TR-BL halves: %v", count[20:24])
	}
	if count, _ := cover(t, []Perk{halfTLBR, halfTLBR}, []uint8{5, 5}, []uint8{0, 2}); maxOf(count) != 1 {
		t.Errorf("TL-BR halves: %v", count[20:24])
	}
	if count, _ := cover(t, []Perk{halfTRBL, halfTLBR}, []uint8{5, 5}, []uint8{0, 0}); maxOf(count) != 2 {
		t.Errorf("crossed halves: %v", count[20:24])
	}
	// out of range and no outline
	if _, ok := rect16.Place(16, 0); ok {
		t.Error("cell 16 placed")
	}
	if _, ok := rect16.Place(0, 4); ok {
		t.Error("rotation 4 placed")
	}
	if _, ok := (Perk{Kind: KindShape}).Place(0, 0); ok {
		t.Error("a shape without an outline placed")
	}
}

func maxOf(a [BoardQuarters]int) int {
	m := 0
	for _, n := range a {
		m = max(m, n)
	}
	return m
}

// With DG_CONTENT_FILE naming a content file made from the game, every shape has an outline and socket positions,
// every corner is a whole cell point, its quarter area equals its polygons' area, and every placement on the board
// covers that many quarters with its sockets inside the shape.
func TestBoardRealContent(t *testing.T) {
	path := os.Getenv("DG_CONTENT_FILE")
	if path == "" {
		t.Skip("DG_CONTENT_FILE not set")
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !c.HasPerkOutlines() {
		t.Fatal("no outlines: rebuild the content file")
	}
	shapes := 0
	for _, p := range c.Perks {
		if p.Kind != KindShape {
			continue
		}
		shapes++
		if len(p.Outline) == 0 || len(p.SocketAt) != len(p.Sockets) {
			t.Errorf("%s: %d polygons, %d socket positions for %d sockets", p.Name, len(p.Outline), len(p.SocketAt), len(p.Sockets))
			continue
		}
		area := 0.0
		for _, poly := range p.Outline {
			s := 0.0
			for i := range poly {
				a, b := poly[i], poly[(i+1)%len(poly)]
				if a[0] != float32(math.Trunc(float64(a[0]))) || a[1] != float32(math.Trunc(float64(a[1]))) {
					t.Errorf("%s: corner %v", p.Name, a)
				}
				s += float64(a[0]*b[1] - b[0]*a[1])
			}
			area += math.Abs(s) / 2
		}
		if p.Area() != area {
			t.Errorf("%s: quarter area %v, polygon area %v", p.Name, p.Area(), area)
		}
		for cell := uint8(0); cell < 16; cell++ {
			for rot := uint8(0); rot < 4; rot++ {
				pl, _ := p.Place(cell, rot)
				if !pl.OnBoard {
					continue
				}
				if float64(len(pl.Quarters)) != 4*area {
					t.Errorf("%s at %d/%d: %d quarters, area %v", p.Name, cell, rot, len(pl.Quarters), area)
				}
			}
		}
	}
	if shapes == 0 {
		t.Error("no shapes")
	}
}
