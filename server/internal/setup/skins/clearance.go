package skins

// SKINGEO: the clearance report (the research scripts' measure, in Go): does a piece stay outside the
// body in the shaper's animations? The body mesh (its arms, hands, fingers, weapons, clavicles, ribbons and the
// manifest's dropped bones left out: those cross the torso by design) and each piece are posed at frames of every
// animation the default skin plays; a piece vertex is inside when at least three of four near-horizontal rays from
// it cross the posed body an odd number of times, and counts when it is deeper than MinDepth (its distance to the
// nearest body triangle). A piece's report per animation is the frame with the largest share inside.
//
// What it can't catch (SKIN5b's and SKINB's lessons): the body isn't closed where the arms and the head join, so a
// piece there reads outside; a piece meant to sit inside another (a shell under hair) reads inside; and it says
// nothing about how a piece looks from the match camera (a hair curtain that floats off the back in the idle was
// "fine" here). Two layers of cloth crossing each other aren't measured at all.

import (
	"io/fs"
	"math"
	"sort"
	"strings"

	"dawngate/server/internal/setup/bmdl"
)

// Clearance options and thresholds.
const (
	MinDepth        = 0.01 // a vertex counts as inside only deeper than this (game units)
	ClearanceShare  = 0.05 // a warning from this share of a piece's vertices inside in some frame
	ClearanceFrames = 8    // frames sampled per animation
	clearanceVerts  = 600  // a piece's vertices sampled at most (evenly)
)

// clearanceSkip are bone name parts whose triangles leave the posed body (they cross the torso by design).
var clearanceSkip = []string{"arm", "finger", "hand", "thumb", "clavicle", "ribbon", "blade", "weapon", "knife", "sword", "gun"}

// ClearanceResult is one piece in one animation: the frame with the most vertices inside the body.
type ClearanceResult struct {
	Piece     string  `json:"piece"`
	File      string  `json:"file"`
	Animation string  `json:"animation"`
	Frame     float64 `json:"frame"` // seconds into the animation
	Share     float64 `json:"share"` // of the piece's sampled vertices inside the body, 0..1
	Depth     float64 `json:"depth"` // the deepest one, game units
}

// Clearance poses the parts folder's pieces and the shaper's body (raw its hero archive, modelPath the default
// model) at frames frames of each animation (only those whose names contain one of only, when given; the bind pose
// first, as "bind") and returns per piece and animation the worst frame.
func Clearance(raw []byte, modelPath string, fsys fs.FS, dir string, frames int, only []string) ([]ClearanceResult, error) {
	hero, tree, dm, err := readModel(raw, modelPath)
	if err != nil {
		return nil, err
	}
	body, err := bodyOf(hero, tree, dm)
	if err != nil {
		return nil, err
	}
	sk, err := skeletonOf(tree)
	if err != nil {
		return nil, err
	}
	ps, err := readParts(fsys, dir, sk)
	if err != nil {
		return nil, err
	}
	rig, err := rigOf(tree)
	if err != nil {
		return nil, err
	}
	model, _ := tree.Root.F["model"].(*bmdl.Node)
	subs, err := palettesOf(model, body.Mesh)
	if err != nil {
		return nil, err
	}
	me, err := skeletonMesh(dm.Meshes[body.Mesh], subs)
	if err != nil {
		return nil, err
	}
	dropped := map[int]bool{}
	for _, d := range ps.man.Drop {
		dropped[sk.index(d)] = true
	}
	skip := make([]bool, len(rig.Names))
	for i, n := range rig.Names {
		low := strings.ToLower(n)
		for _, s := range clearanceSkip {
			skip[i] = skip[i] || strings.Contains(low, s)
		}
		skip[i] = skip[i] || dropped[i]
	}
	lead := func(v int) int {
		best := 0
		for k := 1; k < 4; k++ {
			if me.Weights[v][k] > me.Weights[v][best] {
				best = k
			}
		}
		return int(me.Joints[v][best])
	}
	var tris [][3]int
	for q := 0; q+2 < len(me.Indices); q += 3 {
		t := [3]int{int(me.Indices[q]), int(me.Indices[q+1]), int(me.Indices[q+2])}
		if !skip[lead(t[0])] && !skip[lead(t[1])] && !skip[lead(t[2])] {
			tris = append(tris, t)
		}
	}
	type piece struct {
		name, file string
		pos        [][3]float64
		j          [][4]int
		w          [][4]float64
	}
	var pieces []piece
	for i, pf := range ps.files {
		p := piece{name: pf.Name, file: ps.file[i]}
		step := max(1, (len(pf.Vertices)+clearanceVerts-1)/clearanceVerts)
		for v := 0; v < len(pf.Vertices); v += step {
			x := pf.Vertices[v]
			var j [4]int
			var w [4]float64
			for k := 0; k < 4; k++ {
				j[k] = max(0, sk.index(pf.Bones[int(x[12+k])]))
				w[k] = x[16+k]
			}
			p.pos = append(p.pos, [3]float64{x[0], x[1], x[2]})
			p.j = append(p.j, j)
			p.w = append(p.w, w)
		}
		pieces = append(pieces, p)
	}
	anims, err := readAnims(hero, raw, modelPath, only)
	if err != nil {
		return nil, err
	}
	var out []ClearanceResult
	type clip struct {
		a     *Anim
		times []float64
	}
	clips := []clip{{nil, []float64{0}}}
	for _, a := range anims {
		clips = append(clips, clip{a, frameTimes(a.Length, frames)})
	}
	posed := make([][3]float64, len(me.Positions))
	for _, c := range clips {
		name := "bind"
		if c.a != nil {
			name = c.a.Name
		}
		worst := make([]ClearanceResult, len(pieces))
		for _, t := range c.times {
			K := rig.Skinning(c.a, t)
			if c.a == nil {
				for i := range K {
					K[i] = glbIdentityRow
				}
			}
			for v, p := range me.Positions {
				var j [4]int
				var w [4]float64
				for k := 0; k < 4; k++ {
					j[k], w[k] = int(me.Joints[v][k]), float64(me.Weights[v][k])
				}
				posed[v] = skinPoint(K, [3]float64{float64(p[0]), float64(p[1]), float64(p[2])}, j, w)
			}
			bv := newBVH(posed, tris)
			for pi, p := range pieces {
				in, deep := 0, 0.0
				for v := range p.pos {
					x := skinPoint(K, p.pos[v], p.j[v], p.w[v])
					if !bv.inside(x) {
						continue
					}
					if d := bv.nearest(x); d > MinDepth {
						in++
						deep = max(deep, d)
					}
				}
				share := float64(in) / float64(max(1, len(p.pos)))
				if share > worst[pi].Share || worst[pi].Animation == "" {
					worst[pi] = ClearanceResult{Piece: p.name, File: p.file, Animation: name, Frame: t, Share: share, Depth: deep}
				}
			}
		}
		out = append(out, worst...)
	}
	return out, nil
}

var glbIdentityRow = [16]float64{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}

// bvh is a bounding volume tree over triangles for the ray parity and the nearest distance.
type bvh struct {
	p     [][3]float64
	tris  [][3]int
	nodes []bvhNode
	order []int
}

type bvhNode struct {
	lo, hi       [3]float64
	left, right  int // children (-1: a leaf)
	start, count int // the leaf's triangles in order
}

func newBVH(p [][3]float64, tris [][3]int) *bvh {
	b := &bvh{p: p, tris: tris, order: make([]int, len(tris))}
	cent := make([][3]float64, len(tris))
	for i, t := range tris {
		b.order[i] = i
		for k := 0; k < 3; k++ {
			cent[i][k] = (p[t[0]][k] + p[t[1]][k] + p[t[2]][k]) / 3
		}
	}
	var build func(start, count int) int
	build = func(start, count int) int {
		n := bvhNode{left: -1, right: -1, start: start, count: count}
		n.lo = [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
		n.hi = [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
		for _, ti := range b.order[start : start+count] {
			for _, v := range tris[ti] {
				for k := 0; k < 3; k++ {
					n.lo[k], n.hi[k] = min(n.lo[k], p[v][k]), max(n.hi[k], p[v][k])
				}
			}
		}
		idx := len(b.nodes)
		b.nodes = append(b.nodes, n)
		if count <= 8 {
			return idx
		}
		axis := 0
		for k := 1; k < 3; k++ {
			if n.hi[k]-n.lo[k] > n.hi[axis]-n.lo[axis] {
				axis = k
			}
		}
		seg := b.order[start : start+count]
		sort.Slice(seg, func(a, c int) bool { return cent[seg[a]][axis] < cent[seg[c]][axis] })
		half := count / 2
		l := build(start, half)
		r := build(start+half, count-half)
		b.nodes[idx].left, b.nodes[idx].right = l, r
		return idx
	}
	if len(tris) > 0 {
		build(0, len(tris))
	}
	return b
}

// rays are four near-horizontal directions (the torso and legs are closed sideways; the holes are above).
var rays = func() [][3]float64 {
	var out [][3]float64
	for _, d := range [][3]float64{{1, 0.13, 0.05}, {-1, 0.11, -0.04}, {0.12, 1, 0.06}, {-0.1, -1, -0.05}} {
		out = append(out, norm3(d))
	}
	return out
}()

// inside: at least three of the four rays cross the body an odd number of times.
func (b *bvh) inside(o [3]float64) bool {
	if len(b.nodes) == 0 {
		return false
	}
	odd := 0
	for _, d := range rays {
		if b.crossings(o, d)%2 == 1 {
			odd++
		}
	}
	return odd >= 3
}

func (b *bvh) crossings(o, d [3]float64) int {
	n := 0
	stack := []int{0}
	for len(stack) > 0 {
		ni := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		nd := &b.nodes[ni]
		if !rayBox(o, d, nd.lo, nd.hi) {
			continue
		}
		if nd.left < 0 {
			for _, ti := range b.order[nd.start : nd.start+nd.count] {
				t := b.tris[ti]
				if rayTri(o, d, b.p[t[0]], b.p[t[1]], b.p[t[2]]) {
					n++
				}
			}
			continue
		}
		stack = append(stack, nd.left, nd.right)
	}
	return n
}

func rayBox(o, d, lo, hi [3]float64) bool {
	t0, t1 := 0.0, math.Inf(1)
	for k := 0; k < 3; k++ {
		if math.Abs(d[k]) < 1e-12 {
			if o[k] < lo[k] || o[k] > hi[k] {
				return false
			}
			continue
		}
		a, c := (lo[k]-o[k])/d[k], (hi[k]-o[k])/d[k]
		if a > c {
			a, c = c, a
		}
		t0, t1 = max(t0, a), min(t1, c)
		if t0 > t1 {
			return false
		}
	}
	return true
}

// rayTri is Möller-Trumbore: does the ray from o along d hit the triangle beyond o?
func rayTri(o, d, a, b, c [3]float64) bool {
	e1, e2 := sub3(b, a), sub3(c, a)
	p := cross3(d, e2)
	det := dot3(e1, p)
	if math.Abs(det) < 1e-14 {
		return false
	}
	inv := 1 / det
	s := sub3(o, a)
	u := dot3(s, p) * inv
	if u < 0 || u > 1 {
		return false
	}
	q := cross3(s, e1)
	v := dot3(d, q) * inv
	if v < 0 || u+v > 1 {
		return false
	}
	return dot3(e2, q)*inv > 1e-7
}

// nearest is the distance from x to the nearest triangle.
func (b *bvh) nearest(x [3]float64) float64 {
	best := math.Inf(1)
	stack := []int{0}
	for len(stack) > 0 {
		ni := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		nd := &b.nodes[ni]
		if boxDist(x, nd.lo, nd.hi) >= best {
			continue
		}
		if nd.left < 0 {
			for _, ti := range b.order[nd.start : nd.start+nd.count] {
				t := b.tris[ti]
				best = min(best, triDist(x, b.p[t[0]], b.p[t[1]], b.p[t[2]]))
			}
			continue
		}
		stack = append(stack, nd.left, nd.right)
	}
	return best
}

func boxDist(x, lo, hi [3]float64) float64 {
	s := 0.0
	for k := 0; k < 3; k++ {
		d := max(lo[k]-x[k], 0, x[k]-hi[k])
		s += d * d
	}
	return math.Sqrt(s)
}

// triDist is a point's distance to a triangle (Ericson's closest point).
func triDist(p, a, b, c [3]float64) float64 {
	ab, ac, ap := sub3(b, a), sub3(c, a), sub3(p, a)
	d1, d2 := dot3(ab, ap), dot3(ac, ap)
	dist := func(q [3]float64) float64 { r := sub3(p, q); return math.Sqrt(dot3(r, r)) }
	lerp := func(x, y [3]float64, t float64) [3]float64 {
		return [3]float64{x[0] + (y[0]-x[0])*t, x[1] + (y[1]-x[1])*t, x[2] + (y[2]-x[2])*t}
	}
	if d1 <= 0 && d2 <= 0 {
		return dist(a)
	}
	bp := sub3(p, b)
	d3, d4 := dot3(ab, bp), dot3(ac, bp)
	if d3 >= 0 && d4 <= d3 {
		return dist(b)
	}
	vc := d1*d4 - d3*d2
	if vc <= 0 && d1 >= 0 && d3 <= 0 {
		return dist(lerp(a, b, d1/(d1-d3)))
	}
	cp := sub3(p, c)
	d5, d6 := dot3(ab, cp), dot3(ac, cp)
	if d6 >= 0 && d5 <= d6 {
		return dist(c)
	}
	vb := d5*d2 - d1*d6
	if vb <= 0 && d2 >= 0 && d6 <= 0 {
		return dist(lerp(a, c, d2/(d2-d6)))
	}
	va := d3*d6 - d5*d4
	if va <= 0 && d4-d3 >= 0 && d5-d6 >= 0 {
		return dist(lerp(b, c, (d4-d3)/((d4-d3)+(d5-d6))))
	}
	den := 1 / (va + vb + vc)
	v, w := vb*den, vc*den
	return dist([3]float64{a[0] + ab[0]*v + ac[0]*w, a[1] + ab[1]*v + ac[1]*w, a[2] + ab[2]*v + ac[2]*w})
}
