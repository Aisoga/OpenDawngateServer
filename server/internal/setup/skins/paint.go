package skins

// SKIN5a: a skin's textures painted from the maker's own data (content.SkinPaint). The recipes, grey masks and RGBA
// overlays are in the skin package's paint/ (made e.g. in Blender from the model's geometry and the maker's own
// ornament: they hold where the parts are, not what the game's art looks like); the shipped texture is the canvas.
// The semantics (those of the prototype the first recipes were tuned with):
//
// A layer's weight per texel is the union (maximum) of its masks ("all": every texel), times 1 - each "minus" mask,
// times its gate on the shipped diffuse texel (a hue window with a feather in degrees; saturation, value and chroma
// ranges [a, b] rising from 0 at a to 1 at b, falling when a > b), times its strength. Then, mixed by the weight:
// "ramp" maps the shipped texel's luminance (or, with "src": "current", the texel as the layers before left it)
// onto colour stops; "fill" replaces the texel by the mean of the nearest texels that pass its gate inside its
// "within" masks (dilated outwards, then box-blurred by "blur"); "rim" mixes a colour in along the edge of the
// shipped alpha; "spec" is a ramp of the shipped specular texel for the specular map. Overlays are drawn over the
// diffuse map by their alpha, times their "gate" on the shipped texel if they have one (and, with "spec", that
// colour over the specular map). Alpha stays the shipped one, but for "emit" (SKIN5c, a layer's or an overlay's, 0..1):
// the diffuse map's alpha is labsHero's emission mask (the material's EmissiveLevel lights those texels; shipped
// skins mark their glowing parts so, e.g. Cleansing Fire Lillin's), so the alpha becomes the maximum of the shipped
// one and each weight (an overlay's: its alpha times its gate) times its emit. The recipe's "material" sets
// parameters of the material whose diffuse map it paints (makeArt; e.g. {"EmissiveLevel": [1]}).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"math"
	"path"
	"regexp"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/skinlimit"
)

// paintFSOf is the folder a recipe set's Dir is in: the skin package's (makeArt refuses a set without one).
func paintFSOf(sp *content.SkinPaint) fs.FS { return sp.FS }

type paintRecipe struct {
	Comment  string               `json:"comment"`
	Layers   []paintLayer         `json:"layers"`
	Overlays []paintOverlay       `json:"overlays"`
	Material map[string][]float32 `json:"material"` // parameters of the painted diffuse map's material (SKIN5c)
}

type paintLayer struct {
	Name     string     `json:"name"`
	Mask     []string   `json:"mask"`
	Minus    []string   `json:"minus"`
	Gate     *paintGate `json:"gate"`
	Strength *float64   `json:"strength"`
	Ramp     *paintRamp `json:"ramp"`
	Fill     *paintFill `json:"fill"`
	Rim      *paintRim  `json:"rim"`
	Spec     *paintRamp `json:"spec"`
	Emit     *float64   `json:"emit"` // the emission mask this layer writes, times its weight (SKIN5c)
}

type paintGate struct {
	Hue     *[2]float64 `json:"hue"`
	Feather float64     `json:"feather"`
	Sat     *[2]float64 `json:"sat"`
	Val     *[2]float64 `json:"val"`
	Chroma  *[2]float64 `json:"chroma"`
}

type paintRamp struct {
	Lum   [2]float64   `json:"lum"`
	Gamma float64      `json:"gamma"`
	Stops [][4]float64 `json:"stops"` // at, r, g, b (0..255)
	Src   string       `json:"src"`   // "" (the shipped texel) or "current"
}

type paintFill struct {
	paintGate          // the texels to fill from
	Within    []string `json:"within"`
	Blur      int      `json:"blur"`
}

type paintRim struct {
	Radius int        `json:"radius"`
	Gain   float64    `json:"gain"`
	Color  [3]float64 `json:"color"`
}

type paintOverlay struct {
	File string      `json:"file"`
	Map  string      `json:"map"`  // "" or "diffuse"
	Spec *[3]float64 `json:"spec"` // the specular map's colour under the overlay (nil: the specular map stays)
	Gate *paintGate  `json:"gate"` // drawn only where the shipped texel passes (nil: everywhere)
	Emit *float64    `json:"emit"` // the emission mask it writes, times its alpha (SKIN5c)
}

// loadRecipe reads and checks a recipe of <dir> in fsys.
func loadRecipe(fsys fs.FS, dir, name string) (*paintRecipe, error) {
	b, err := fs.ReadFile(fsys, path.Join(dir, name))
	if err != nil {
		return nil, fmt.Errorf("skins: paint recipe %s/%s: %w", dir, name, err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var r paintRecipe
	if err := dec.Decode(&r); err != nil {
		return nil, fmt.Errorf("skins: paint recipe %s/%s: %w", dir, name, err)
	}
	for _, ly := range r.Layers {
		if len(ly.Mask) == 0 {
			return nil, fmt.Errorf("skins: paint recipe %s/%s: layer %q has no mask", dir, name, ly.Name)
		}
		for _, rp := range []*paintRamp{ly.Ramp, ly.Spec} {
			if rp != nil && (len(rp.Stops) == 0 || (rp.Src != "" && rp.Src != "current")) {
				return nil, fmt.Errorf("skins: paint recipe %s/%s: layer %q: a ramp needs stops and src \"\" or \"current\"",
					dir, name, ly.Name)
			}
		}
	}
	for _, o := range r.Overlays {
		if o.Map != "" && o.Map != "diffuse" {
			return nil, fmt.Errorf("skins: paint recipe %s/%s: overlay %s: map %q", dir, name, o.File, o.Map)
		}
	}
	for _, e := range r.emits() {
		if *e < 0 || *e > 1 {
			return nil, fmt.Errorf("skins: paint recipe %s/%s: an emit of %v (0..1)", dir, name, *e)
		}
	}
	if err := r.check(); err != nil {
		return nil, fmt.Errorf("skins: paint recipe %s/%s: %w", dir, name, err)
	}
	return &r, nil
}

// maskNameRE is a mask's or an overlay's name: a file of the recipe's folder (no other folder).
var maskNameRE = regexp.MustCompile(`\A[A-Za-z0-9][A-Za-z0-9_.-]{0,63}\z`)

// paramNameRE is a material parameter's name.
var paramNameRE = regexp.MustCompile(`\A[A-Za-z][A-Za-z0-9_]{0,63}\z`)

// check is a recipe's bounds and ranges (SKINSEC; skinlimit): the painter keeps a float plane of the texture's size
// per layer and per mask, loops a ramp's stops per texel and a blur's radius per row, so every count is bounded; every
// number is in a range the painter means (none reaches a texel as NaN or infinity, whose conversion to a byte Go
// leaves to the machine); a mask names a file of the recipe's folder.
func (r *paintRecipe) check() error {
	in := func(v, lo, hi float64) bool { return v >= lo && v <= hi }
	pair := func(what string, p *[2]float64, lo, hi float64) error {
		if p != nil && (!in(p[0], lo, hi) || !in(p[1], lo, hi)) {
			return fmt.Errorf("%s %v: two numbers %v..%v", what, *p, lo, hi)
		}
		return nil
	}
	gate := func(what string, g *paintGate) error {
		if g == nil {
			return nil
		}
		if err := pair(what+".hue", g.Hue, 0, 360); err != nil {
			return err
		}
		if !in(g.Feather, 0, 180) {
			return fmt.Errorf("%s.feather %v: 0..180", what, g.Feather)
		}
		for _, q := range []struct {
			n string
			p *[2]float64
		}{{".sat", g.Sat}, {".val", g.Val}, {".chroma", g.Chroma}} {
			if err := pair(what+q.n, q.p, 0, 1); err != nil {
				return err
			}
		}
		return nil
	}
	ramp := func(what string, rp *paintRamp) error {
		if rp == nil {
			return nil
		}
		if len(rp.Stops) > skinlimit.PaintStops {
			return fmt.Errorf("%s: %d stops, at most %d", what, len(rp.Stops), skinlimit.PaintStops)
		}
		if err := pair(what+".lum", &rp.Lum, 0, 1); err != nil {
			return err
		}
		if !in(rp.Gamma, 0, 8) {
			return fmt.Errorf("%s.gamma %v: 0..8", what, rp.Gamma)
		}
		for _, st := range rp.Stops {
			if !in(st[0], 0, 1) || !in(st[1], 0, 255) || !in(st[2], 0, 255) || !in(st[3], 0, 255) {
				return fmt.Errorf("%s: a stop %v: at 0..1, r, g, b 0..255", what, st)
			}
		}
		return nil
	}
	masks := map[string]bool{}
	names := func(what string, list []string) error {
		if len(list) > skinlimit.PaintNames {
			return fmt.Errorf("%s: %d masks, at most %d", what, len(list), skinlimit.PaintNames)
		}
		for _, n := range list {
			if n != "all" && !maskNameRE.MatchString(n) {
				return fmt.Errorf("%s: mask %q: a file name of the recipe's folder (without .png) or all", what, n)
			}
			masks[n] = true
		}
		return nil
	}
	if len(r.Layers) > skinlimit.PaintLayers {
		return fmt.Errorf("%d layers, at most %d", len(r.Layers), skinlimit.PaintLayers)
	}
	if len(r.Overlays) > skinlimit.PaintOverlays {
		return fmt.Errorf("%d overlays, at most %d", len(r.Overlays), skinlimit.PaintOverlays)
	}
	for i, ly := range r.Layers {
		what := fmt.Sprintf("layer %d", i)
		if err := names(what+".mask", ly.Mask); err != nil {
			return err
		}
		if err := names(what+".minus", ly.Minus); err != nil {
			return err
		}
		if err := gate(what+".gate", ly.Gate); err != nil {
			return err
		}
		if ly.Strength != nil && !in(*ly.Strength, 0, 4) {
			return fmt.Errorf("%s.strength %v: 0..4", what, *ly.Strength)
		}
		if err := ramp(what+".ramp", ly.Ramp); err != nil {
			return err
		}
		if err := ramp(what+".spec", ly.Spec); err != nil {
			return err
		}
		if f := ly.Fill; f != nil {
			if err := names(what+".fill.within", f.Within); err != nil {
				return err
			}
			if err := gate(what+".fill", &f.paintGate); err != nil {
				return err
			}
			if f.Blur < 0 || f.Blur > skinlimit.PaintRadius {
				return fmt.Errorf("%s.fill.blur %d: 0..%d", what, f.Blur, skinlimit.PaintRadius)
			}
		}
		if rm := ly.Rim; rm != nil {
			if rm.Radius < 0 || rm.Radius > skinlimit.PaintRadius {
				return fmt.Errorf("%s.rim.radius %d: 0..%d", what, rm.Radius, skinlimit.PaintRadius)
			}
			if !in(rm.Gain, 0, 16) || !in(rm.Color[0], 0, 255) || !in(rm.Color[1], 0, 255) || !in(rm.Color[2], 0, 255) {
				return fmt.Errorf("%s.rim: gain 0..16, a colour 0..255", what)
			}
		}
	}
	if len(masks) > skinlimit.PaintMasks {
		return fmt.Errorf("%d different masks, at most %d", len(masks), skinlimit.PaintMasks)
	}
	for i, o := range r.Overlays {
		what := fmt.Sprintf("overlay %d", i)
		if !maskNameRE.MatchString(o.File) {
			return fmt.Errorf("%s: file %q: a file name of the recipe's folder", what, o.File)
		}
		if err := gate(what+".gate", o.Gate); err != nil {
			return err
		}
		if o.Spec != nil && (!in(o.Spec[0], 0, 255) || !in(o.Spec[1], 0, 255) || !in(o.Spec[2], 0, 255)) {
			return fmt.Errorf("%s.spec %v: 0..255", what, *o.Spec)
		}
	}
	return checkParams(r.Material)
}

// checkParams is a material parameter set's bounds (a recipe's or parts.json's material): at most skinlimit.Params
// names of a parameter's form, each at most skinlimit.ParamValues values of at most skinlimit.ParamMax. Whether the
// material has the parameter and how many values it takes is the build's (setParams).
func checkParams(set map[string][]float32) error {
	if len(set) > skinlimit.Params {
		return fmt.Errorf("material: %d parameters, at most %d", len(set), skinlimit.Params)
	}
	for name, v := range set {
		if !paramNameRE.MatchString(name) {
			return fmt.Errorf("material: a parameter %.40q: A-Z, a-z, 0-9 and _, a letter first, at most 64", name)
		}
		if len(v) == 0 || len(v) > skinlimit.ParamValues {
			return fmt.Errorf("material: %s takes 1 to %d values, %d given", name, skinlimit.ParamValues, len(v))
		}
		for _, x := range v {
			if math.IsNaN(float64(x)) || math.Abs(float64(x)) > skinlimit.ParamMax {
				return fmt.Errorf("material: %s: %v (at most %v either way)", name, x, skinlimit.ParamMax)
			}
		}
	}
	return nil
}

// emits lists the recipe's emits (layers', then overlays').
func (r *paintRecipe) emits() []*float64 {
	var out []*float64
	for _, ly := range r.Layers {
		if ly.Emit != nil {
			out = append(out, ly.Emit)
		}
	}
	for _, o := range r.Overlays {
		if o.Emit != nil {
			out = append(out, o.Emit)
		}
	}
	return out
}

// painter paints one texture size: the shipped diffuse texel's HSV and luminance, the masks read so far.
type painter struct {
	fsys    fs.FS
	dir     string
	w, h    int
	ref     []byte // the shipped diffuse map (RGBA)
	hue     []float32
	sat     []float32
	val     []float32
	chroma  []float32
	lum     []float32
	masks   map[string][]float32
	weights [][]float32 // per layer
}

func newPainter(fsys fs.FS, dir string, w, h int, ref []byte) *painter {
	n := w * h
	p := &painter{fsys: fsys, dir: dir, w: w, h: h, ref: ref, masks: map[string][]float32{},
		hue: make([]float32, n), sat: make([]float32, n), val: make([]float32, n), chroma: make([]float32, n),
		lum: make([]float32, n)}
	for i := 0; i < n; i++ {
		r, g, b := float64(ref[4*i])/255, float64(ref[4*i+1])/255, float64(ref[4*i+2])/255
		h, s, v := rgbToHSV(r, g, b)
		mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
		p.hue[i], p.sat[i], p.val[i], p.chroma[i] = float32(h), float32(s), float32(v), float32(mx-mn)
		p.lum[i] = float32(0.299*r + 0.587*g + 0.114*b)
	}
	return p
}

// mask is a grey PNG of paint/<dir> as weights 0..1 (the first channel); "all" is every texel.
func (p *painter) mask(name string) ([]float32, error) {
	if m, ok := p.masks[name]; ok {
		return m, nil
	}
	n := p.w * p.h
	m := make([]float32, n)
	if name == "all" {
		for i := range m {
			m[i] = 1
		}
		p.masks[name] = m
		return m, nil
	}
	img, err := p.png(name + ".png")
	if err != nil {
		return nil, err
	}
	for y := 0; y < p.h; y++ {
		for x := 0; x < p.w; x++ {
			r, _, _, _ := img.At(x, y).RGBA()
			m[y*p.w+x] = float32(r) / 0xffff
		}
	}
	p.masks[name] = m
	return m, nil
}

func (p *painter) png(file string) (image.Image, error) {
	b, err := fs.ReadFile(p.fsys, path.Join(p.dir, file))
	if err != nil {
		return nil, fmt.Errorf("skins: paint %s/%s: %w", p.dir, file, err)
	}
	// its size from the header first (SKINSEC): a picture of the wrong size is refused before it is decoded
	if cfg, err := png.DecodeConfig(bytes.NewReader(b)); err != nil || cfg.Width != p.w || cfg.Height != p.h {
		if err != nil {
			return nil, fmt.Errorf("skins: paint %s/%s: %w", p.dir, file, err)
		}
		return nil, fmt.Errorf("skins: paint %s/%s is %dx%d, the texture %dx%d", p.dir, file, cfg.Width, cfg.Height, p.w, p.h)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("skins: paint %s/%s: %w", p.dir, file, err)
	}
	if bd := img.Bounds(); bd.Dx() != p.w || bd.Dy() != p.h {
		return nil, fmt.Errorf("skins: paint %s/%s is %dx%d, the texture %dx%d", p.dir, file, bd.Dx(), bd.Dy(), p.w, p.h)
	}
	return img, nil
}

func rise(x float32, ab *[2]float64) float32 {
	a, b := ab[0], ab[1]
	if a == b {
		if float64(x) >= a {
			return 1
		}
		return 0
	}
	return float32(math.Min(1, math.Max(0, (float64(x)-a)/(b-a))))
}

func (p *painter) gate(g *paintGate, i int) float32 {
	if g == nil {
		return 1
	}
	w := float32(1)
	if g.Hue != nil {
		h, h0, h1 := float64(p.hue[i]), g.Hue[0], g.Hue[1]
		inside := h >= h0 && h <= h1
		if h0 > h1 {
			inside = h >= h0 || h <= h1
		}
		if !inside {
			d := math.Min(circ(h, h0), circ(h, h1))
			if g.Feather <= 0 || d >= g.Feather {
				return 0
			}
			w *= float32(1 - d/g.Feather)
		}
	}
	if g.Sat != nil {
		w *= rise(p.sat[i], g.Sat)
	}
	if g.Val != nil {
		w *= rise(p.val[i], g.Val)
	}
	if g.Chroma != nil {
		w *= rise(p.chroma[i], g.Chroma)
	}
	return w
}

// circ is the distance of two hues around the circle (degrees).
func circ(a, b float64) float64 {
	d := math.Abs(a - b)
	return math.Min(d, 360-d)
}

// weights computes every layer's weight (cached: the specular pass reuses the diffuse pass's).
func (p *painter) layerWeights(r *paintRecipe) error {
	if p.weights != nil {
		return nil
	}
	if err := planeBudget(r, p.w, p.h); err != nil {
		return err
	}
	n := p.w * p.h
	for _, ly := range r.Layers {
		w := make([]float32, n)
		for _, name := range ly.Mask {
			m, err := p.mask(name)
			if err != nil {
				return err
			}
			for i, v := range m {
				w[i] = max(w[i], v)
			}
		}
		for _, name := range ly.Minus {
			m, err := p.mask(name)
			if err != nil {
				return err
			}
			for i, v := range m {
				w[i] *= 1 - v
			}
		}
		s := float32(1)
		if ly.Strength != nil {
			s = float32(*ly.Strength)
		}
		for i := range w {
			if w[i] > 0 {
				w[i] *= p.gate(ly.Gate, i) * s
			}
		}
		p.weights = append(p.weights, w)
	}
	return nil
}

// planeBudget refuses a recipe whose layers and masks would hold more than skinlimit.PaintPlaneBytes of float planes
// of a w x h texture (the painter's own five planes counted; SKINSEC). The counts are bounded by check; this bounds
// their product with the texture's size, which only the game's file gives.
func planeBudget(r *paintRecipe, w, h int) error {
	masks := map[string]bool{}
	for _, ly := range r.Layers {
		for _, l := range [][]string{ly.Mask, ly.Minus} {
			for _, n := range l {
				masks[n] = true
			}
		}
		if ly.Fill != nil {
			for _, n := range ly.Fill.Within {
				masks[n] = true
			}
		}
	}
	planes := int64(len(r.Layers) + len(masks) + 5)
	if b := planes * int64(w) * int64(h) * 4; b > skinlimit.PaintPlaneBytes {
		return fmt.Errorf("skins: paint: %d layers and %d masks of a %d x %d texture hold %d MB, at most %d MB",
			len(r.Layers), len(masks), w, h, b>>20, skinlimit.PaintPlaneBytes>>20)
	}
	return nil
}

func rampAt(r *paintRamp, lum float64) [3]float64 {
	t := 0.0
	if r.Lum[1] != r.Lum[0] {
		t = math.Min(1, math.Max(0, (lum-r.Lum[0])/(r.Lum[1]-r.Lum[0])))
	}
	if r.Gamma > 0 && r.Gamma != 1 {
		t = math.Pow(t, r.Gamma)
	}
	s := r.Stops
	if t <= s[0][0] {
		return [3]float64{s[0][1] / 255, s[0][2] / 255, s[0][3] / 255}
	}
	for k := 1; k < len(s); k++ {
		if t <= s[k][0] {
			f := 0.0
			if s[k][0] > s[k-1][0] {
				f = (t - s[k-1][0]) / (s[k][0] - s[k-1][0])
			}
			var c [3]float64
			for j := 0; j < 3; j++ {
				c[j] = (s[k-1][j+1] + (s[k][j+1]-s[k-1][j+1])*f) / 255
			}
			return c
		}
	}
	l := s[len(s)-1]
	return [3]float64{l[1] / 255, l[2] / 255, l[3] / 255}
}

func lumOf(c []float32) float64 {
	return 0.299*float64(c[0]) + 0.587*float64(c[1]) + 0.114*float64(c[2])
}

// paintDiffuse paints the shipped diffuse map ref (w x h RGBA) by the recipe; the result is RGBA.
func (p *painter) paintDiffuse(r *paintRecipe) ([]byte, error) {
	if err := p.layerWeights(r); err != nil {
		return nil, err
	}
	n := p.w * p.h
	cur := make([]float32, 3*n)
	for i := 0; i < n; i++ {
		for k := 0; k < 3; k++ {
			cur[3*i+k] = float32(p.ref[4*i+k]) / 255
		}
	}
	emit := make([]float32, n) // the emission mask ("emit")
	for li, ly := range r.Layers {
		w := p.weights[li]
		if ly.Emit != nil {
			for i, wt := range w {
				emit[i] = max(emit[i], wt*float32(*ly.Emit))
			}
		}
		if ly.Ramp != nil {
			for i, wt := range w {
				if wt <= 0 {
					continue
				}
				l := float64(p.lum[i])
				if ly.Ramp.Src == "current" {
					l = lumOf(cur[3*i:])
				}
				c := rampAt(ly.Ramp, l)
				for k := 0; k < 3; k++ {
					cur[3*i+k] += (float32(c[k]) - cur[3*i+k]) * wt
				}
			}
		}
		if ly.Fill != nil {
			f, err := p.fill(cur, w, ly)
			if err != nil {
				return nil, err
			}
			for i, wt := range w {
				if wt > 0 {
					for k := 0; k < 3; k++ {
						cur[3*i+k] += (f[3*i+k] - cur[3*i+k]) * wt
					}
				}
			}
		}
		if ly.Rim != nil {
			al := make([]float32, n)
			for i := range al {
				al[i] = float32(p.ref[4*i+3]) / 255
			}
			bl := boxBlur(al, p.w, p.h, 1, ly.Rim.Radius)
			for i, wt := range w {
				rw := float32(math.Min(1, math.Max(0, float64(al[i]-bl[i])*ly.Rim.Gain))) * wt
				if rw > 0 {
					for k := 0; k < 3; k++ {
						cur[3*i+k] += (float32(ly.Rim.Color[k]/255) - cur[3*i+k]) * rw
					}
				}
			}
		}
	}
	for _, o := range r.Overlays {
		img, err := p.png(o.File)
		if err != nil {
			return nil, err
		}
		for y := 0; y < p.h; y++ {
			for x := 0; x < p.w; x++ {
				c := color8(img, x, y)
				a := float32(c[3]) / 255
				if a <= 0 {
					continue
				}
				i := y*p.w + x
				a *= p.gate(o.Gate, i)
				for k := 0; k < 3; k++ {
					cur[3*i+k] += (float32(c[k])/255 - cur[3*i+k]) * a
				}
				if o.Emit != nil {
					emit[i] = max(emit[i], a*float32(*o.Emit))
				}
			}
		}
	}
	out := make([]byte, 4*n)
	for i := 0; i < n; i++ {
		for k := 0; k < 3; k++ {
			out[4*i+k] = byte(math.Round(math.Min(1, math.Max(0, float64(cur[3*i+k]))) * 255))
		}
		out[4*i+3] = max(p.ref[4*i+3], byte(math.Round(math.Min(1, float64(emit[i]))*255)))
	}
	return out, nil
}

// paintSpecular paints the shipped specular map spec (the same size) with the layers' "spec" ramps and the
// overlays' "spec" colours, by the same weights as the diffuse map.
func (p *painter) paintSpecular(r *paintRecipe, spec []byte) ([]byte, error) {
	if err := p.layerWeights(r); err != nil {
		return nil, err
	}
	n := p.w * p.h
	cur := make([]float32, 3*n)
	sl := make([]float64, n)
	for i := 0; i < n; i++ {
		for k := 0; k < 3; k++ {
			cur[3*i+k] = float32(spec[4*i+k]) / 255
		}
		sl[i] = lumOf(cur[3*i:])
	}
	for li, ly := range r.Layers {
		if ly.Spec == nil {
			continue
		}
		for i, wt := range p.weights[li] {
			if wt <= 0 {
				continue
			}
			c := rampAt(ly.Spec, sl[i])
			for k := 0; k < 3; k++ {
				cur[3*i+k] += (float32(c[k]) - cur[3*i+k]) * wt
			}
		}
	}
	for _, o := range r.Overlays {
		if o.Spec == nil {
			continue
		}
		img, err := p.png(o.File)
		if err != nil {
			return nil, err
		}
		for y := 0; y < p.h; y++ {
			for x := 0; x < p.w; x++ {
				a := float32(color8(img, x, y)[3]) / 255
				if a <= 0 {
					continue
				}
				i := y*p.w + x
				a *= p.gate(o.Gate, i)
				for k := 0; k < 3; k++ {
					cur[3*i+k] += (float32(o.Spec[k]/255) - cur[3*i+k]) * a
				}
			}
		}
	}
	out := make([]byte, 4*n)
	for i := 0; i < n; i++ {
		for k := 0; k < 3; k++ {
			out[4*i+k] = byte(math.Round(math.Min(1, math.Max(0, float64(cur[3*i+k]))) * 255))
		}
		out[4*i+3] = spec[4*i+3]
	}
	return out, nil
}

// color8 is a pixel as 8-bit non-premultiplied RGBA.
func color8(img image.Image, x, y int) [4]uint8 {
	if nr, ok := img.(*image.NRGBA); ok {
		o := nr.PixOffset(x+nr.Rect.Min.X, y+nr.Rect.Min.Y)
		return [4]uint8{nr.Pix[o], nr.Pix[o+1], nr.Pix[o+2], nr.Pix[o+3]}
	}
	r, g, b, a := img.At(x, y).RGBA()
	if a == 0 {
		return [4]uint8{}
	}
	return [4]uint8{uint8(r * 0xff / a), uint8(g * 0xff / a), uint8(b * 0xff / a), uint8(a >> 8)}
}

// fill: the mean of the nearest known texels (passing the fill's gate, where the layer's weight is under 0.05)
// inside the "within" masks, grown outwards one texel per step (4 neighbours, 40 steps), then box-blurred inside
// those masks.
func (p *painter) fill(cur []float32, w []float32, ly paintLayer) ([]float32, error) {
	n := p.w * p.h
	region := make([]bool, n)
	within := ly.Fill.Within
	if len(within) == 0 {
		within = ly.Mask
	}
	for _, name := range within {
		m, err := p.mask(name)
		if err != nil {
			return nil, err
		}
		for i, v := range m {
			region[i] = region[i] || v > 0.5
		}
	}
	known := make([]bool, n)
	acc := make([]float32, 3*n)
	for i := 0; i < n; i++ {
		if region[i] && w[i] < 0.05 && p.gate(&ly.Fill.paintGate, i) > 0.5 {
			known[i] = true
			copy(acc[3*i:3*i+3], cur[3*i:3*i+3])
		}
	}
	next := make([]bool, n)
	for step := 0; step < 40; step++ {
		copy(next, known)
		grew := false
		for y := 0; y < p.h; y++ {
			for x := 0; x < p.w; x++ {
				i := y*p.w + x
				if known[i] || !region[i] {
					continue
				}
				var s [3]float32
				c := 0
				for _, d := range [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
					xx, yy := x+d[0], y+d[1]
					if xx < 0 || yy < 0 || xx >= p.w || yy >= p.h {
						continue
					}
					j := yy*p.w + xx
					if known[j] {
						for k := 0; k < 3; k++ {
							s[k] += acc[3*j+k]
						}
						c++
					}
				}
				if c > 0 {
					for k := 0; k < 3; k++ {
						acc[3*i+k] = s[k] / float32(c)
					}
					next[i] = true
					grew = true
				}
			}
		}
		known, next = next, known
		if !grew {
			break
		}
	}
	out := make([]float32, 3*n)
	copy(out, cur)
	for i := 0; i < n; i++ {
		if region[i] {
			copy(out[3*i:3*i+3], acc[3*i:3*i+3])
		}
	}
	if ly.Fill.Blur > 0 {
		bl := boxBlur(out, p.w, p.h, 3, ly.Fill.Blur)
		for i := 0; i < n; i++ {
			if region[i] {
				copy(out[3*i:3*i+3], bl[3*i:3*i+3])
			}
		}
	}
	return out, nil
}

// boxBlur is a (2r+1)^2 box blur of a w x h image of c channels, the edges clamped.
func boxBlur(px []float32, w, h, c, r int) []float32 {
	if r <= 0 {
		return append([]float32(nil), px...)
	}
	tmp := make([]float32, len(px))
	out := make([]float32, len(px))
	win := float32(2*r + 1)
	clamp := func(v, hi int) int { return min(max(v, 0), hi) }
	for y := 0; y < h; y++ { // along x
		for k := 0; k < c; k++ {
			var s float32
			for d := -r; d <= r; d++ {
				s += px[(y*w+clamp(d, w-1))*c+k]
			}
			for x := 0; x < w; x++ {
				tmp[(y*w+x)*c+k] = s / win
				s += px[(y*w+clamp(x+r+1, w-1))*c+k] - px[(y*w+clamp(x-r, w-1))*c+k]
			}
		}
	}
	for x := 0; x < w; x++ { // along y
		for k := 0; k < c; k++ {
			var s float32
			for d := -r; d <= r; d++ {
				s += tmp[(clamp(d, h-1)*w+x)*c+k]
			}
			for y := 0; y < h; y++ {
				out[(y*w+x)*c+k] = s / win
				s += tmp[(clamp(y+r+1, h-1)*w+x)*c+k] - tmp[(clamp(y-r, h-1)*w+x)*c+k]
			}
		}
	}
	return out
}

// paintFor is the painted texture entry for a texture path of the model (its file name, case-insensitive) and
// whether the path is its specular map.
func paintFor(sp *content.SkinPaint, p string) (*content.PaintTexture, bool) {
	if sp == nil {
		return nil, false
	}
	base := strings.ToLower(path.Base(p))
	for i := range sp.Textures {
		t := &sp.Textures[i]
		if strings.ToLower(t.Texture) == base {
			return t, false
		}
		if t.Specular != "" && strings.ToLower(t.Specular) == base {
			return t, true
		}
	}
	return nil, false
}

// paintMaterial sets the recipe's "material" parameters (by name, from the parameter's offset) on m, the material
// whose diffuse map t paints (SKIN5c).
func paintMaterial(sp *content.SkinPaint, t *content.PaintTexture, m *bmdl.Node) error {
	r, err := loadRecipe(paintFSOf(sp), sp.Dir, t.Recipe)
	if err != nil || len(r.Material) == 0 {
		return err
	}
	return setParams(m, r.Material, t.Recipe)
}

// setParams sets a material's parameters by name (at the parameter's offset, its size checked); an unknown name or
// a wrong count is an error naming src (the recipe or manifest that asked).
func setParams(m *bmdl.Node, set map[string][]float32, src string) error {
	vals, _ := m.F["values"].([]float32)
	vals = append([]float32(nil), vals...)
	params, _ := m.F["params"].([]*bmdl.Node)
	for name, v := range set {
		found := false
		for _, pn := range params {
			if s, _ := pn.F["name"].(string); s != name {
				continue
			}
			off, size := int(bmdl.U32(pn.F["offset"])), int(bmdl.U32(pn.F["size"]))
			if len(v) != size || off+size > len(vals) {
				return fmt.Errorf("skins: %s: material parameter %s takes %d values at %d (of %d), %d given",
					src, name, size, off, len(vals), len(v))
			}
			copy(vals[off:], v)
			found = true
		}
		if !found {
			return fmt.Errorf("skins: %s: the material has no parameter %s", src, name)
		}
	}
	m.F["values"] = vals
	return nil
}

// paintIcon paints the skin's card (SKIN5e): src is the shipped DDS; the result keeps the shipped format, size, mip
// count and alpha (a picture's recipe may set no material and no emit).
func paintIcon(sp *content.SkinPaint, t *content.PaintTexture, src []byte) ([]byte, error) {
	r, err := loadRecipe(paintFSOf(sp), sp.Dir, t.Recipe)
	if err != nil {
		return nil, err
	}
	if len(r.Material) > 0 || len(r.emits()) > 0 {
		return nil, fmt.Errorf("skins: paint recipe %s/%s: a picture's recipe sets no material and no emit", sp.Dir, t.Recipe)
	}
	return paintDDS(sp, t, false, src, src)
}

// paintDDS paints a texture of the model: src is the shipped DDS, diffuse the shipped diffuse map of the same
// texture entry (the DDS itself for a diffuse map); the result keeps the shipped format, size and mip count.
func paintDDS(sp *content.SkinPaint, t *content.PaintTexture, spec bool, src, diffuse []byte) ([]byte, error) {
	r, err := loadRecipe(paintFSOf(sp), sp.Dir, t.Recipe)
	if err != nil {
		return nil, err
	}
	in, err := dds.ReadInfo(src)
	if err != nil {
		return nil, err
	}
	w, h, px, err := dds.Decode(src)
	if err != nil {
		return nil, err
	}
	ref := px
	if spec {
		dw, dh, dpx, err := dds.Decode(diffuse)
		if err != nil {
			return nil, err
		}
		if dw != w || dh != h {
			return nil, fmt.Errorf("skins: %s is %dx%d, its diffuse map %dx%d", t.Specular, w, h, dw, dh)
		}
		ref = dpx
	}
	pt := newPainter(paintFSOf(sp), sp.Dir, w, h, ref)
	var out []byte
	if spec {
		out, err = pt.paintSpecular(r, px)
	} else {
		out, err = pt.paintDiffuse(r)
	}
	if err != nil {
		return nil, fmt.Errorf("skins: %s: %w", t.Recipe, err)
	}
	return dds.Encode(w, h, out, in.Format, in.Mips)
}
