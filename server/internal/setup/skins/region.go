package skins

// SKIN2e: a recolour of one part of the model (content.RegionRecolor), chosen by the model's triangles rather than
// by colour. Kindra's boots are dark steel, like her belt and her other metal, so no hue or chroma window can
// tell them apart; their triangles can: the islands whose dominant bones are the shin, foot and toe bones. SKIN2f:
// her belt is part of the torso's island, so a region can also take runs of triangles inside an island, chosen by
// their bones and by their texels in the shipped diffuse map (dark and grey).

import (
	"fmt"
	"math"
	"sort"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/bmdl"
)

// uvTri is one triangle's three UVs (as stored: D3D's top-left origin).
type uvTri [3][2]float32

// Ref is a material's shipped diffuse map (RGBA, before any recolour), read by a region's texel test
// (content.TexelTest, SKIN2f).
type Ref struct {
	W, H int
	Px   []byte
}

// regionTris splits the triangles drawn with material mat into the region's (picked) and the others. A triangle
// counts for the region when its bones do (its dominant bone in r.Bones, or with r.Bound every weight of its three
// vertices on r.Bones) and, with r.Texels, its texels in ref are dark and grey enough. An island where at least half
// the triangles count is picked whole (islands); in the others, with r.MinRun, each run of counting triangles joined
// through vertices (uvIslands' rule) of at least MinRun triangles is picked (runs). A model without parts draws each
// mesh with the mesh's own material.
func regionTris(m *bmdl.Model, mat int, r content.RegionRecolor, ref *Ref) (picked, others []uvTri, islands, runs int, err error) {
	want := map[int]bool{}
	for _, name := range r.Bones {
		found := false
		for i, b := range m.BoneNames {
			if b == name {
				want[i], found = true, true
			}
		}
		if !found {
			return nil, nil, 0, 0, fmt.Errorf("skins: the model has no bone %q", name)
		}
	}
	ranges := map[int][][2]int{} // mesh -> index ranges drawn with mat
	if len(m.Parts) == 0 {
		for k, me := range m.Meshes {
			if me.Material == mat {
				ranges[k] = append(ranges[k], [2]int{0, len(me.Indices)})
			}
		}
	}
	for _, p := range m.Parts {
		for _, s := range p.Submeshes {
			if s.Material == mat {
				ranges[p.Mesh] = append(ranges[p.Mesh], [2]int{s.Start, s.Start + s.Count})
			}
		}
	}
	meshes := make([]int, 0, len(ranges))
	for k := range ranges {
		meshes = append(meshes, k)
	}
	sort.Ints(meshes)
	for _, k := range meshes {
		me := &m.Meshes[k]
		if me.UVs == nil {
			continue
		}
		var tris [][3]uint16
		for _, rg := range ranges[k] {
			for q := rg[0]; q+2 < rg[1]; q += 3 {
				tris = append(tris, [3]uint16{me.Indices[q], me.Indices[q+1], me.Indices[q+2]})
			}
		}
		uvs := func(t [3]uint16) (u uvTri) {
			for c := 0; c < 3; c++ {
				u[c] = me.UVs[t[c]]
			}
			return u
		}
		counts := func(t [3]uint16) bool {
			if me.Joints == nil || me.Weights == nil {
				return false
			}
			if r.Bound {
				for _, v := range t {
					for j := 0; j < 4; j++ {
						if me.Weights[v][j] > 0 && !want[int(me.Joints[v][j])] {
							return false
						}
					}
				}
			} else if !want[dominantBone(me, t)] {
				return false
			}
			return r.Texels == nil || texelsPass(ref, uvs(t), *r.Texels)
		}
		for _, g := range uvIslands(me, tris) {
			var hit [][3]uint16
			in := map[int]bool{}
			for _, t := range g {
				if counts(tris[t]) {
					hit = append(hit, tris[t])
					in[t] = true
				}
			}
			take := map[int]bool{}
			switch {
			case len(hit) > 0 && 2*len(hit) >= len(g):
				islands++
				for _, t := range g {
					take[t] = true
				}
			case r.MinRun > 0 && len(hit) >= r.MinRun:
				idx := make([]int, 0, len(hit)) // hit's triangles as indexes into tris
				for _, t := range g {
					if in[t] {
						idx = append(idx, t)
					}
				}
				for _, run := range uvIslands(me, hit) {
					if len(run) >= r.MinRun {
						runs++
						for _, q := range run {
							take[idx[q]] = true
						}
					}
				}
			}
			for _, t := range g {
				if take[t] {
					picked = append(picked, uvs(tris[t]))
				} else {
					others = append(others, uvs(tris[t]))
				}
			}
		}
	}
	return picked, others, islands, runs, nil
}

// texelsPass: the mean luminance and chroma of a triangle's texels in ref (those whose centres it holds; with none,
// those its edges touch) are at most the test's. No ref: false.
func texelsPass(ref *Ref, t uvTri, tt content.TexelTest) bool {
	if ref == nil {
		return false
	}
	var n int
	var lum, chroma float64
	add := func(i int) {
		q := 4 * i
		r, g, b := float64(ref.Px[q])/255, float64(ref.Px[q+1])/255, float64(ref.Px[q+2])/255
		lum += 0.299*r + 0.587*g + 0.114*b
		chroma += math.Max(r, math.Max(g, b)) - math.Min(r, math.Min(g, b))
		n++
	}
	centres(t, ref.W, ref.H, add)
	if n == 0 {
		coverage(t, ref.W, ref.H, add)
	}
	return n > 0 && lum/float64(n) <= tt.MaxLum && chroma/float64(n) <= tt.MaxChroma
}

// dominantBone is the bone with the largest weight summed over a triangle's three vertices (the lower index on a tie).
func dominantBone(me *bmdl.Mesh, t [3]uint16) int {
	sum := map[int]float32{}
	for _, v := range t {
		for k := 0; k < 4; k++ {
			if w := me.Weights[v][k]; w > 0 {
				sum[int(me.Joints[v][k])] += w
			}
		}
	}
	best, bw := -1, float32(-1)
	for j, w := range sum {
		if w > bw || (w == bw && j < best) {
			best, bw = j, w
		}
	}
	return best
}

// uvIslands groups triangles (indexes into tris) into UV islands: triangles joined through a vertex, or through
// vertices with the same position and UV (the mesh is split at normal seams too). Groups are in order of their
// first triangle.
func uvIslands(me *bmdl.Mesh, tris [][3]uint16) [][]int {
	parent := make([]int, len(tris))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	type key struct {
		p  [3]uint32
		uv [2]uint32
	}
	owner := map[key]int{}
	for ti, t := range tris {
		for _, v := range t {
			p, uv := me.Positions[v], me.UVs[v]
			k := key{[3]uint32{math.Float32bits(p[0]), math.Float32bits(p[1]), math.Float32bits(p[2])},
				[2]uint32{math.Float32bits(uv[0]), math.Float32bits(uv[1])}}
			if o, ok := owner[k]; ok {
				if a, b := find(o), find(ti); a != b {
					parent[a] = b
				}
			} else {
				owner[k] = ti
			}
		}
	}
	idx := map[int]int{}
	var groups [][]int
	for ti := range tris {
		r := find(ti)
		g, ok := idx[r]
		if !ok {
			g = len(groups)
			idx[r] = g
			groups = append(groups, nil)
		}
		groups[g] = append(groups[g], ti)
	}
	return groups
}

// centres marks the texels of a w x h texture (wrapped) whose centres a triangle's UVs hold (its edges included).
func centres(t uvTri, w, h int, mark func(int)) {
	var x, y [3]float64
	for c := 0; c < 3; c++ {
		x[c], y[c] = float64(t[c][0])*float64(w), float64(t[c][1])*float64(h)
	}
	area := (x[1]-x[0])*(y[2]-y[0]) - (x[2]-x[0])*(y[1]-y[0])
	if area == 0 {
		return
	}
	x0, x1 := int(math.Floor(math.Min(x[0], math.Min(x[1], x[2])))), int(math.Ceil(math.Max(x[0], math.Max(x[1], x[2]))))
	y0, y1 := int(math.Floor(math.Min(y[0], math.Min(y[1], y[2])))), int(math.Ceil(math.Max(y[0], math.Max(y[1], y[2]))))
	for py := y0; py <= y1; py++ {
		for px := x0; px <= x1; px++ {
			cx, cy := float64(px)+0.5, float64(py)+0.5
			w0 := ((x[1]-cx)*(y[2]-cy) - (x[2]-cx)*(y[1]-cy)) / area
			w1 := ((x[2]-cx)*(y[0]-cy) - (x[0]-cx)*(y[2]-cy)) / area
			if w0 >= 0 && w1 >= 0 && 1-w0-w1 >= 0 {
				mark(((py%h)+h)%h*w + ((px%w)+w)%w)
			}
		}
	}
}

// coverage marks the texels a triangle's UVs touch on a w x h texture (wrapped): every texel whose centre is
// inside it, and every texel a point of its edges (sampled each half texel) falls in, so a sliver still marks texels.
func coverage(t uvTri, w, h int, mark func(int)) {
	centres(t, w, h, mark)
	var x, y [3]float64
	for c := 0; c < 3; c++ {
		x[c], y[c] = float64(t[c][0])*float64(w), float64(t[c][1])*float64(h)
	}
	for c := 0; c < 3; c++ {
		ax, ay, bx, by := x[c], y[c], x[(c+1)%3], y[(c+1)%3]
		n := int(math.Ceil(2*math.Max(math.Abs(bx-ax), math.Abs(by-ay)))) + 1
		for s := 0; s <= n; s++ {
			f := float64(s) / float64(n)
			px, py := int(math.Floor(ax+(bx-ax)*f)), int(math.Floor(ay+(by-ay)*f))
			mark(((py%h)+h)%h*w + ((px%w)+w)%w)
		}
	}
}

// Mask is a region's weight per texel (0..1) on a W x H texture, with what it was made from.
type Mask struct {
	W, H      int
	Weight    []float32
	Core      []bool // texels the region owns: its triangles cover them and no other triangle holds their centre
	Islands   int    // islands picked whole
	Runs      int    // runs picked inside other islands (content.RegionRecolor.MinRun)
	Triangles int    // the picked triangles
	Others    int    // the material's other triangles
	Shared    int    // texels whose centres both a picked and another triangle hold (overlapping UVs; they stay out)
	Border    int    // texels both a picked and another triangle's edges touch (a run's seam with its island)
}

// RegionMask rasterises a region's triangles of material mat into a mask at w x h (content.RegionRecolor): 1 on the
// texels they own and up to Grow texels away, falling linearly to 0 over Feather more, 0 on texels other triangles of
// the material touch. A texel that both touch (the seam of a run with the rest of its island) goes to the triangle
// holding its centre, the others' when neither or both do. ref is the material's shipped diffuse map, for a region
// with a texel test (nil otherwise).
func RegionMask(m *bmdl.Model, mat, w, h int, r content.RegionRecolor, ref *Ref) (*Mask, error) {
	picked, others, islands, runs, err := regionTris(m, mat, r, ref)
	if err != nil {
		return nil, err
	}
	mk := &Mask{W: w, H: h, Weight: make([]float32, w*h), Core: make([]bool, w*h), Islands: islands, Runs: runs,
		Triangles: len(picked), Others: len(others)}
	pickCov, pickCen := make([]bool, w*h), make([]bool, w*h)
	othCov, othCen := make([]bool, w*h), make([]bool, w*h)
	for _, t := range picked {
		coverage(t, w, h, func(i int) { pickCov[i] = true })
		centres(t, w, h, func(i int) { pickCen[i] = true })
	}
	for _, t := range others {
		coverage(t, w, h, func(i int) { othCov[i] = true })
		centres(t, w, h, func(i int) { othCen[i] = true })
	}
	for i := range mk.Core {
		if pickCen[i] && othCen[i] {
			mk.Shared++
		}
		if pickCov[i] && othCov[i] {
			mk.Border++
		}
		mk.Core[i] = pickCov[i] && !othCen[i] && (!othCov[i] || pickCen[i])
	}
	reach := r.Grow + r.Feather
	rad := int(math.Ceil(reach))
	for i, c := range mk.Core {
		if !c {
			continue
		}
		mk.Weight[i] = 1
		cx, cy := i%w, i/w
		for dy := -rad; dy <= rad; dy++ {
			for dx := -rad; dx <= rad; dx++ {
				d := math.Hypot(float64(dx), float64(dy))
				if d > reach {
					continue
				}
				wt := 1.0
				if d > r.Grow {
					wt = 1 - (d-r.Grow)/r.Feather
				}
				px, py := cx+dx, cy+dy
				if px < 0 || py < 0 || px >= w || py >= h {
					continue
				}
				if k := py*w + px; float32(wt) > mk.Weight[k] {
					mk.Weight[k] = float32(wt)
				}
			}
		}
	}
	for i := range mk.Weight {
		if othCov[i] && !mk.Core[i] {
			mk.Weight[i] = 0
		}
	}
	return mk, nil
}

// ApplyRamp recolours RGBA pixels inside a mask with a ramp (content.RegionRamp), blended by the mask's weight;
// alpha and every texel of weight 0 stay.
func ApplyRamp(px []byte, mk *Mask, rp content.RegionRamp) {
	if len(rp.Stops) == 0 {
		return
	}
	for i, wt := range mk.Weight {
		if wt <= 0 {
			continue
		}
		q := 4 * i
		c := rampColor(rp, (0.299*float64(px[q])+0.587*float64(px[q+1])+0.114*float64(px[q+2]))/255)
		for k := 0; k < 3; k++ {
			px[q+k] = mix(px[q+k], c[k]/255, float64(wt))
		}
	}
}

// rampColor is the ramp's colour (0..255 per channel) for a luminance.
func rampColor(rp content.RegionRamp, lum float64) [3]float64 {
	t := 0.0
	if rp.Lum[1] > rp.Lum[0] {
		t = math.Min(1, math.Max(0, (lum-rp.Lum[0])/(rp.Lum[1]-rp.Lum[0])))
	}
	if rp.Gamma > 0 && rp.Gamma != 1 {
		t = math.Pow(t, rp.Gamma)
	}
	s := rp.Stops
	if t <= s[0].At {
		return rgbf(s[0].RGB)
	}
	for k := 1; k < len(s); k++ {
		if t <= s[k].At {
			f := (t - s[k-1].At) / (s[k].At - s[k-1].At)
			a, b := rgbf(s[k-1].RGB), rgbf(s[k].RGB)
			return [3]float64{a[0] + f*(b[0]-a[0]), a[1] + f*(b[1]-a[1]), a[2] + f*(b[2]-a[2])}
		}
	}
	return rgbf(s[len(s)-1].RGB)
}

func rgbf(c [3]uint8) [3]float64 { return [3]float64{float64(c[0]), float64(c[1]), float64(c[2])} }
