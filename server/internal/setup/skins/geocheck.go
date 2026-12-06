package skins

import (
	"io/fs"
	"math"

	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/dds"
)

// RulePartsShaper is skinc's parts.shaper: the shaper's body can't take pieces (PartsForm says why).
const RulePartsShaper = "parts.shaper"

// CheckPartsGame is the rules on a parts folder that need the shaper's model (raw its hero archive, modelPath the
// default skin's model): the body's form (parts.shaper), the bones and the bind pose (parts.bones, parts.bind), the
// palette's size, the pieces' box against the body's (parts.bounds) and the base's own geometry and textures in the
// package (parts.base). It returns the warnings that need the game (none yet; CheckParts reports the others); an
// error is a *PartsIssue (or the game files' own failure).
func CheckPartsGame(raw []byte, modelPath string, fsys fs.FS, dir string) ([]*PartsIssue, error) {
	hero, err := openHero(raw)
	if err != nil {
		return nil, err
	}
	mb, err := hero.read(modelPath)
	if err != nil {
		return nil, err
	}
	tree, err := bmdl.Parse(mb)
	if err != nil {
		return nil, err
	}
	dm, err := bmdl.Decode(mb)
	if err != nil {
		return nil, err
	}
	body, err := bodyOf(hero, tree, dm)
	if err != nil {
		return nil, err
	}
	if _, err := partsForm(tree, dm, body); err != nil {
		return nil, issue(RulePartsShaper, "", "this shaper's body can't take pieces: %v", err)
	}
	sk, err := skeletonOf(tree)
	if err != nil {
		return nil, err
	}
	ps, err := readParts(fsys, dir, sk)
	if err != nil {
		return nil, err
	}
	for i, pf := range ps.files {
		for _, b := range pf.Bones {
			if sk.index(b) < 0 {
				return nil, issue(RulePartsBones, ps.file[i], "%s: the bone %q isn't the shaper's (skinc export writes its armature)", pf.Name, b)
			}
		}
	}
	model, _ := tree.Root.F["model"].(*bmdl.Node)
	subs, err := palettesOf(model, body.Mesh)
	if err != nil {
		return nil, err
	}
	if _, err := partsPalette(ps.files, ps.file, sk, usesPalette(subs)); err != nil {
		return nil, err
	}
	if err := checkBounds(ps, dm.Meshes[body.Mesh].Positions); err != nil {
		return nil, err
	}
	if err := checkBaseGeometry(ps, dm); err != nil {
		return nil, err
	}
	if err := checkBaseTextures(ps, hero, dm); err != nil {
		return nil, err
	}
	return nil, nil // readParts' warnings are the no-game check's (CheckParts), reported there
}

// checkBounds refuses pieces that reach further outside the body's box than the body's largest side (a cape or
// wings fit; a piece off in the distance is a mistake: an armature moved, a unit scale of 100).
func checkBounds(ps *partsSet, body [][3]float32) error {
	lo := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
	hi := [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, p := range body {
		for k := 0; k < 3; k++ {
			lo[k], hi[k] = min(lo[k], float64(p[k])), max(hi[k], float64(p[k]))
		}
	}
	size := max(hi[0]-lo[0], hi[1]-lo[1], hi[2]-lo[2])
	for i, pf := range ps.files {
		for v, x := range pf.Vertices {
			for k := 0; k < 3; k++ {
				if x[k] < lo[k]-size || x[k] > hi[k]+size {
					return issue(RulePartsBounds, ps.file[i], "%s vertex %d (%.2f, %.2f, %.2f) is further than the body's size (%.2f) outside the body's box: is the piece scaled or moved?",
						pf.Name, v, x[0], x[1], x[2], size)
				}
			}
		}
	}
	return nil
}

// checkBaseGeometry refuses a piece whose vertices are the base model's own: at least 16 and half of them on a
// vertex of any of the model's meshes (to 1e-4). A package holds only the maker's work; skinc export's body is a
// reference to model around, not a piece.
func checkBaseGeometry(ps *partsSet, dm *bmdl.Model) error {
	q := func(x float64) int64 { return int64(math.Round(x * 1e4)) }
	at := map[[3]int64]bool{}
	for _, me := range dm.Meshes {
		for _, p := range me.Positions {
			at[[3]int64{q(float64(p[0])), q(float64(p[1])), q(float64(p[2]))}] = true
		}
	}
	for i, pf := range ps.files {
		n := 0
		for _, x := range pf.Vertices {
			if at[[3]int64{q(x[0]), q(x[1]), q(x[2])}] {
				n++
			}
		}
		if n >= 16 && 2*n >= len(pf.Vertices) {
			return issue(RulePartsBase, ps.file[i], "%s: %d of its %d vertices are the base model's own: a package holds only your own geometry (model around the exported body, don't include it)", pf.Name, n, len(pf.Vertices))
		}
	}
	return nil
}

// checkBaseTextures refuses a picture of the parts folder (an atlas PNG, a .glb's image) that is one of the base
// model's textures: of its size, and at least 90 % of the texels within 8 of it in every colour channel.
func checkBaseTextures(ps *partsSet, hero *heroArchive, dm *bmdl.Model) error {
	type pic struct {
		w, h int
		px   []byte
	}
	var pics []pic
	for _, raw := range ps.images {
		w, h, px, err := DecodePNG(raw)
		if err != nil {
			return issue(RuleGLBFormat, "", "a picture: %v", err)
		}
		pics = append(pics, pic{w, h, px})
	}
	if len(pics) == 0 {
		return nil
	}
	seen := map[string]bool{}
	for _, m := range dm.Materials {
		for _, t := range m.Textures {
			if seen[t.Path] {
				continue
			}
			seen[t.Path] = true
			src, err := hero.read(t.Path)
			if err != nil {
				continue // a texture outside the hero's archive (a shared one): not the base's own
			}
			info, err := dds.ReadInfo(src)
			if err != nil {
				continue
			}
			var px []byte
			for _, p := range pics {
				if p.w != info.W || p.h != info.H {
					continue
				}
				if px == nil {
					if _, _, px, err = dds.Decode(src); err != nil {
						return err
					}
				}
				same := 0
				for k := 0; k+3 < len(px) && k+3 < len(p.px); k += 4 {
					d := 0
					for c := 0; c < 3; c++ {
						d = max(d, abs(int(px[k+c])-int(p.px[k+c])))
					}
					if d <= 8 {
						same++
					}
				}
				if 10*same >= 9*p.w*p.h {
					return issue(RulePartsBase, "", "a picture of parts/ is the base texture %s: a package holds only your own pictures", t.Path)
				}
			}
		}
	}
	return nil
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
