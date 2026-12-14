package content

// The perk board's geometry (LOADWEB1): where a perk shape at a board cell, turned some quarter turns, lies, which
// parts of the board it covers and where its sockets land. The website's loadout editor draws by the same rule, and a
// web save (blaze/webloadout.go) refuses a page whose shapes leave the board or overlap.
//
// The board is 4 x 4 cells, cell GIDX = row x 4 + column. A shape's Outline and SocketAt are in cells of its own
// unturned box (x the column, y the row). The perk screen (Perks.gfx _OnCurrentLoadoutDataChanged) puts a shape's clip at the corner mGridPoints[ROT][GIDX] = (column + dx, row + dy), (dx, dy) = (0,0), (1,0),
// (1,1), (0,1) for ROT 0-3, and turns it ROT x 90 degrees clockwise about that point, so a shape point p lands on
// anchor + R^ROT p with R (x, y) = (-y, x) (screen y points down): GIDX is the board cell the shape's own cell (0, 0)
// lands on, whatever the rotation. Sockets turn with their shape.
//
// Coverage is counted in quarter cells: the four triangles between a cell's two diagonals (top, right, bottom, left).
// Every corner of build 854's outlines is a whole cell point and every edge runs along a cell side or a cell diagonal
// (both diagonals occur: triangle shapes cut either way), so a shape covers whole quarters and its area is the
// quarters / 4 (checked on the real content by TestBoardRealContent). Half cells along one diagonal (the starter
// page's test) would not be enough: two triangles cut along different diagonals of one cell overlap in one quarter.

// BoardColumns and BoardRows are the perk board's size; BoardQuarters the quarter cells on it.
const (
	BoardColumns  = 4
	BoardRows     = 4
	BoardQuarters = BoardColumns * BoardRows * 4
)

// quarterProbe is a point inside each quarter of the unit cell (top, right, bottom, left), off every cell side and
// diagonal, so a polygon whose edges run along them holds it exactly when it holds the quarter.
var quarterProbe = [4][2]float64{{0.5, 0.2}, {0.8, 0.5}, {0.5, 0.8}, {0.2, 0.5}}

// BoardPoint places a point p of a shape (in its own cells) on the board for the shape at board cell cell turned rot
// quarter turns clockwise; the result is in board cells (0..4 on each axis for a point on the board).
func BoardPoint(cell, rot uint8, p [2]float64) [2]float64 {
	d := [4][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 1}}[rot&3]
	ax, ay := float64(cell%BoardColumns)+d[0], float64(cell/BoardColumns)+d[1]
	x, y := p[0], p[1]
	for i := uint8(0); i < rot&3; i++ {
		x, y = -y, x
	}
	return [2]float64{ax + x, ay + y}
}

// Placement is a shape placed on the board: the quarters it covers (cell x 4 + quarter, quarter 0 top, 1 right,
// 2 bottom, 3 left), whether every corner stays on the board, and its sockets' board points (SocketAt's order).
type Placement struct {
	Quarters []int
	OnBoard  bool
	Sockets  [][2]float64
}

// Place puts the shape p at cell, turned rot quarter turns. false when the shape has no outline (a content file from
// before LOADWEB1, or a gem) or cell or rot is out of range.
func (p Perk) Place(cell, rot uint8) (Placement, bool) {
	if len(p.Outline) == 0 || cell >= BoardColumns*BoardRows || rot > 3 {
		return Placement{}, false
	}
	out := Placement{OnBoard: true}
	polys := make([][][2]float64, len(p.Outline))
	for i, poly := range p.Outline {
		polys[i] = make([][2]float64, len(poly))
		for j, pt := range poly {
			q := BoardPoint(cell, rot, [2]float64{float64(pt[0]), float64(pt[1])})
			if q[0] < 0 || q[0] > BoardColumns || q[1] < 0 || q[1] > BoardRows {
				out.OnBoard = false
			}
			polys[i][j] = q
		}
	}
	for c := 0; c < BoardColumns*BoardRows; c++ {
		for k, probe := range quarterProbe {
			pt := [2]float64{float64(c%BoardColumns) + probe[0], float64(c/BoardColumns) + probe[1]}
			for _, poly := range polys {
				if insideConvex(poly, pt) {
					out.Quarters = append(out.Quarters, c*4+k)
					break
				}
			}
		}
	}
	for _, s := range p.SocketAt {
		out.Sockets = append(out.Sockets, BoardPoint(cell, rot, [2]float64{float64(s[0]), float64(s[1])}))
	}
	return out, true
}

// Box is the shape's unturned box in whole cells (columns, rows): from (0, 0) to its outline's largest x and y,
// rounded up (0, 0 without an outline). The perk screen draws the shape's board picture over this box (LOADWEB4).
func (p Perk) Box() (w, h int) {
	for _, poly := range p.Outline {
		for _, pt := range poly {
			w, h = max(w, int(pt[0]+0.999)), max(h, int(pt[1]+0.999))
		}
	}
	return w, h
}

// Area is the shape's area in cells, counted in quarter cells as Place covers them (0 without an outline). It doesn't
// depend on where the shape lies: the unturned shape is counted on a board large enough for its box.
func (p Perk) Area() float64 {
	n := 0
	if len(p.Outline) == 0 {
		return 0
	}
	maxX, maxY := p.Box()
	polys := make([][][2]float64, len(p.Outline))
	for i, poly := range p.Outline {
		for _, pt := range poly {
			polys[i] = append(polys[i], [2]float64{float64(pt[0]), float64(pt[1])})
		}
	}
	for y := 0; y < maxY; y++ {
		for x := 0; x < maxX; x++ {
			for _, probe := range quarterProbe {
				pt := [2]float64{float64(x) + probe[0], float64(y) + probe[1]}
				for _, poly := range polys {
					if insideConvex(poly, pt) {
						n++
						break
					}
				}
			}
		}
	}
	return float64(n) / 4
}

// insideConvex says whether q is inside the convex polygon (either winding; a point on an edge counts as inside).
func insideConvex(poly [][2]float64, q [2]float64) bool {
	if len(poly) < 3 {
		return false
	}
	sign := 0.0
	for i := range poly {
		a, b := poly[i], poly[(i+1)%len(poly)]
		cross := (b[0]-a[0])*(q[1]-a[1]) - (b[1]-a[1])*(q[0]-a[0])
		if cross*sign < 0 {
			return false
		}
		if cross != 0 {
			sign = cross
		}
	}
	return true
}
