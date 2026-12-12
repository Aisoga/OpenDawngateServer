package skins

// SKINGEO: a shaper's animations (.banim) and its skeleton posed by them, in Go (the research
// scripts' reading): a .banim is a model tree (tag banm) with one Anim whose channels are "<bone>.rotate" (quaternion x y z w)
// and "<bone>.translate" (x y z), each key's value offset + scale * u16 per component and its time u16 / 65535 of
// the clip's frame_time. A bone not animated keeps its rest rotation, translation and scale (the skeleton's Bone
// node). The matrices here are the game's: row vectors (v' = v M, the translation in the last row), the model space
// Z up; a bone's world matrix is its local times its parent's, its skinning matrix its inverse bind times its world.

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"

	"dawngate/server/internal/setup/bmdl"
)

// Anim is one animation: its name, length (seconds) and tracks by channel name ("hand_1_L_1.rotate").
type Anim struct {
	Name   string
	File   string
	Length float64
	Tracks map[string]Track
}

// Track is one channel's keys: times (seconds) and values (components each).
type Track struct {
	Times  []float64
	Values [][]float64
}

// The .banim limits (a game file, read with bounds all the same).
const (
	maxChannels = 4096
	maxKeys     = 1 << 16
)

// ReadAnim decodes a .banim.
func ReadAnim(raw []byte, file string) (*Anim, error) {
	t, err := bmdl.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("skins: %s: %w", file, err)
	}
	anims, _ := t.Root.F["anims"].([]*bmdl.Node)
	if len(anims) == 0 {
		return nil, fmt.Errorf("skins: %s holds no animation", file)
	}
	a := anims[0]
	out := &Anim{File: file, Tracks: map[string]Track{}}
	out.Name, _ = a.F["name"].(string)
	ft, _ := a.F["frame_time"].(float32)
	out.Length = float64(ft)
	chs, _ := a.F["channels"].([]*bmdl.Node)
	if len(chs) > maxChannels || !(out.Length >= 0) {
		return nil, fmt.Errorf("skins: %s: %d channels, length %v", file, len(chs), out.Length)
	}
	le := binary.LittleEndian
	for _, c := range chs {
		name, _ := c.F["name"].(string)
		n, k := int(bmdl.U32(c.F["components"])), int(bmdl.U32(c.F["key_count"]))
		times, _ := c.F["times"].([]byte)
		vals, _ := c.F["values"].([]byte)
		off, _ := c.F["offset"].(float32)
		sc, _ := c.F["scale"].(float32)
		if n < 1 || n > 4 || k < 1 || k > maxKeys || len(times) < 2*k || len(vals) < 2*k*n {
			return nil, fmt.Errorf("skins: %s: channel %s has %d keys of %d components in %d and %d bytes", file, name, k, n, len(times), len(vals))
		}
		tr := Track{Times: make([]float64, k), Values: make([][]float64, k)}
		for i := 0; i < k; i++ {
			tr.Times[i] = float64(le.Uint16(times[2*i:])) / 65535 * out.Length
			v := make([]float64, n)
			for j := 0; j < n; j++ {
				v[j] = float64(le.Uint16(vals[2*(i*n+j):]))*float64(sc) + float64(off)
			}
			tr.Values[i] = v
		}
		out.Tracks[name] = tr
	}
	return out, nil
}

// sample is a track's value at t (linear; a quaternion along the shorter way and normalised).
func (tr Track) sample(t float64) []float64 {
	ts, vs := tr.Times, tr.Values
	if t <= ts[0] {
		return vs[0]
	}
	if t >= ts[len(ts)-1] {
		return vs[len(vs)-1]
	}
	i := sort.SearchFloat64s(ts, t) - 1
	i = max(0, min(i, len(ts)-2))
	f := 0.0
	if d := ts[i+1] - ts[i]; d > 0 {
		f = (t - ts[i]) / d
	}
	a, b := vs[i], append([]float64(nil), vs[i+1]...)
	if len(a) == 4 && a[0]*b[0]+a[1]*b[1]+a[2]*b[2]+a[3]*b[3] < 0 {
		for k := range b {
			b[k] = -b[k]
		}
	}
	out := make([]float64, len(a))
	l := 0.0
	for k := range a {
		out[k] = a[k] + (b[k]-a[k])*f
		l += out[k] * out[k]
	}
	if len(out) == 4 && l > 0 {
		for k := range out {
			out[k] /= math.Sqrt(l)
		}
	}
	return out
}

// Rig is a skeleton for posing: per bone its name, parent, rest rotation, translation and scale and its inverse bind
// matrix (row-major, row vectors).
type Rig struct {
	Names  []string
	Parent []int
	Rot    [][4]float64
	Trans  [][3]float64
	Scale  [][3]float64
	IB     [][16]float64
}

// rigOf reads a model tree's skeleton for posing.
func rigOf(tree *bmdl.Tree) (*Rig, error) {
	sk, _ := tree.Root.F["skeleton"].(*bmdl.Node)
	if sk == nil {
		return nil, fmt.Errorf("skins: the model has no skeleton")
	}
	bones, _ := sk.F["bones"].([]*bmdl.Node)
	r := &Rig{}
	for i, b := range bones {
		name, _ := b.F["name"].(string)
		par := -1
		switch p := b.F["parent"].(type) {
		case int32:
			par = int(p)
		case int:
			par = p
		}
		if par >= i {
			return nil, fmt.Errorf("skins: bone %d's parent %d", i, par)
		}
		f := func(k string, n int) []float64 {
			v, _ := b.F[k].([]float32)
			out := make([]float64, n)
			for j := 0; j < n && j < len(v); j++ {
				out[j] = float64(v[j])
			}
			return out
		}
		q, t, s, ib := f("rotation", 4), f("translation", 3), f("scale", 3), f("inverse_bind", 16)
		r.Names = append(r.Names, name)
		r.Parent = append(r.Parent, par)
		r.Rot = append(r.Rot, [4]float64{q[0], q[1], q[2], q[3]})
		r.Trans = append(r.Trans, [3]float64{t[0], t[1], t[2]})
		r.Scale = append(r.Scale, [3]float64{s[0], s[1], s[2]})
		var m [16]float64
		copy(m[:], ib)
		r.IB = append(r.IB, m)
	}
	return r, nil
}

// local is a bone's local TRS at t of a (nil: the rest pose).
func (r *Rig) local(i int, a *Anim, t float64) (q [4]float64, tr, sc [3]float64) {
	q, tr, sc = r.Rot[i], r.Trans[i], r.Scale[i]
	if a != nil {
		if k, ok := a.Tracks[r.Names[i]+".rotate"]; ok {
			v := k.sample(t)
			if len(v) == 4 {
				q = [4]float64{v[0], v[1], v[2], v[3]}
			}
		}
		if k, ok := a.Tracks[r.Names[i]+".translate"]; ok {
			v := k.sample(t)
			if len(v) >= 3 {
				tr = [3]float64{v[0], v[1], v[2]}
			}
		}
	}
	return
}

// rowLocal is the research scripts' local matrix: diag(scale) times the quaternion's row-vector rotation, the translation in
// the last row.
func rowLocal(q [4]float64, t, s [3]float64) [16]float64 {
	x, y, z, w := q[0], q[1], q[2], q[3]
	n := x*x + y*y + z*z + w*w
	f := 0.0
	if n > 0 {
		f = 2 / n
	}
	r := [9]float64{
		1 - f*(y*y+z*z), f * (x*y + w*z), f * (x*z - w*y),
		f * (x*y - w*z), 1 - f*(x*x+z*z), f * (y*z + w*x),
		f * (x*z + w*y), f * (y*z - w*x), 1 - f*(x*x+y*y)}
	var m [16]float64
	for row := 0; row < 3; row++ {
		for c := 0; c < 3; c++ {
			m[4*row+c] = s[row] * r[3*row+c]
		}
	}
	m[12], m[13], m[14], m[15] = t[0], t[1], t[2], 1
	return m
}

// mulRow is a times b, row-major.
func mulRow(a, b [16]float64) [16]float64 {
	var m [16]float64
	for r := 0; r < 4; r++ {
		for c := 0; c < 4; c++ {
			s := 0.0
			for k := 0; k < 4; k++ {
				s += a[4*r+k] * b[4*k+c]
			}
			m[4*r+c] = s
		}
	}
	return m
}

// Skinning are the bones' skinning matrices at t of a (nil: the rest pose): inverse bind times world, row vectors.
func (r *Rig) Skinning(a *Anim, t float64) [][16]float64 {
	world := make([][16]float64, len(r.Names))
	out := make([][16]float64, len(r.Names))
	for i := range r.Names {
		q, tr, sc := r.local(i, a, t)
		m := rowLocal(q, tr, sc)
		if p := r.Parent[i]; p >= 0 {
			m = mulRow(m, world[p])
		}
		world[i] = m
		out[i] = mulRow(r.IB[i], m)
	}
	return out
}

// skinPoint is a point posed by joints and weights (row vectors).
func skinPoint(K [][16]float64, p [3]float64, j [4]int, w [4]float64) [3]float64 {
	var out [3]float64
	for k := 0; k < 4; k++ {
		if w[k] == 0 {
			continue
		}
		m := K[j[k]]
		for c := 0; c < 3; c++ {
			out[c] += w[k] * (p[0]*m[c] + p[1]*m[4+c] + p[2]*m[8+c] + m[12+c])
		}
	}
	return out
}

// AnimFiles are the animations a shaper's default skin plays: every .banim under its hero's shared and default
// folders (heroes/<hero>/shared/animations, heroes/<hero>/default/animations), by path.
func AnimFiles(raw []byte, modelPath string) ([]string, error) {
	hero, err := openHero(raw)
	if err != nil {
		return nil, err
	}
	hd, err := heroDir(modelPath)
	if err != nil {
		return nil, err
	}
	hd = strings.ToLower(hd)
	var out []string
	for name := range hero.byName {
		if strings.HasSuffix(name, ".banim") && (strings.HasPrefix(name, hd+"/shared/") || strings.HasPrefix(name, hd+"/default/")) {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// Poses is skinc poses: a shaper's skeleton posed by its animations for the editor's 3-D view, in the export's
// glTF space (ExportBody's joints): per animation and sampled frame each bone's local translation, rotation
// (quaternion x y z w) and scale, ten numbers.
type Poses struct {
	Bones      []string    `json:"bones"`
	Parents    []int       `json:"parents"`
	Animations []AnimPoses `json:"animations"`
}

// AnimPoses are one animation's sampled frames.
type AnimPoses struct {
	Name   string       `json:"name"`
	File   string       `json:"file"`
	Length float64      `json:"length"`
	Frames []FramePoses `json:"frames"`
}

// FramePoses is one frame: its time and each bone's local TRS (glTF space).
type FramePoses struct {
	Time  float64       `json:"time"`
	Bones [][10]float32 `json:"bones"`
}

// glTRS is a game local TRS in glTF's axes (the rotation's axis and the translation moved, the scale's y and z
// swapped).
func glTRS(q [4]float64, t, s [3]float64) [10]float32 {
	return [10]float32{float32(t[0]), float32(t[2]), float32(-t[1]), float32(q[0]), float32(q[2]), float32(-q[1]),
		float32(q[3]), float32(s[0]), float32(s[2]), float32(s[1])}
}

// ModelPoses samples every animation of the shaper (AnimFiles; only those whose names contain one of only, when
// given) at frames evenly spaced over its length.
func ModelPoses(raw []byte, modelPath string, frames int, only []string) (*Poses, error) {
	hero, tree, _, err := readModel(raw, modelPath)
	if err != nil {
		return nil, err
	}
	rig, err := rigOf(tree)
	if err != nil {
		return nil, err
	}
	anims, err := readAnims(hero, raw, modelPath, only)
	if err != nil {
		return nil, err
	}
	out := &Poses{Bones: rig.Names, Parents: rig.Parent}
	for _, a := range anims {
		ap := AnimPoses{Name: a.Name, File: a.File, Length: a.Length}
		for _, t := range frameTimes(a.Length, frames) {
			fp := FramePoses{Time: t}
			for i := range rig.Names {
				q, tr, sc := rig.local(i, a, t)
				fp.Bones = append(fp.Bones, glTRS(q, tr, sc))
			}
			ap.Frames = append(ap.Frames, fp)
		}
		out.Animations = append(out.Animations, ap)
	}
	return out, nil
}

// PoseAnim samples one animation file (a .banim path in the hero archive raw, from any of the hero's folders, any
// case) at the given times (seconds) on the skeleton of the model at modelPath: the same local TRS in the export's
// glTF axes as ModelPoses, for a skin whose own animation state names a file outside the default's folders.
func PoseAnim(raw []byte, modelPath, anim string, times []float64) (*Poses, error) {
	hero, tree, _, err := readModel(raw, modelPath)
	if err != nil {
		return nil, err
	}
	rig, err := rigOf(tree)
	if err != nil {
		return nil, err
	}
	b, err := hero.read(anim)
	if err != nil {
		return nil, err
	}
	a, err := ReadAnim(b, anim)
	if err != nil {
		return nil, err
	}
	ap := AnimPoses{Name: a.Name, File: a.File, Length: a.Length}
	for _, t := range times {
		fp := FramePoses{Time: t}
		for i := range rig.Names {
			q, tr, sc := rig.local(i, a, t)
			fp.Bones = append(fp.Bones, glTRS(q, tr, sc))
		}
		ap.Frames = append(ap.Frames, fp)
	}
	return &Poses{Bones: rig.Names, Parents: rig.Parent, Animations: []AnimPoses{ap}}, nil
}

func readAnims(hero *heroArchive, raw []byte, modelPath string, only []string) ([]*Anim, error) {
	files, err := AnimFiles(raw, modelPath)
	if err != nil {
		return nil, err
	}
	var out []*Anim
	for _, f := range files {
		if len(only) > 0 {
			keep := false
			for _, o := range only {
				keep = keep || strings.Contains(path0(f), strings.ToLower(o))
			}
			if !keep {
				continue
			}
		}
		b, err := hero.read(f)
		if err != nil {
			return nil, err
		}
		a, err := ReadAnim(b, f)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

// path0 is a path's file name without .banim.
func path0(f string) string {
	f = f[strings.LastIndex(f, "/")+1:]
	return strings.TrimSuffix(f, ".banim")
}

// frameTimes are n times from 0 to length (one at 0 for n < 2 or a still clip).
func frameTimes(length float64, n int) []float64 {
	if n < 2 || length <= 0 {
		return []float64{0}
	}
	out := make([]float64, n)
	for i := range out {
		out[i] = length * float64(i) / float64(n-1)
	}
	return out
}
