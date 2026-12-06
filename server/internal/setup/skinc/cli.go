package skinc

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/skins"
	"dawngate/server/internal/version"
)

// API is the command line's version (skinc version --json's "api"): a program that runs skinc checks it first.
const API = 2 // 2: export (SKINGEO), the shapers' parts form

const usage = `usage: skinc <command> [options]
  version  [--json]                                       the release, package format and interface
  rules    [--json]                                       the rules skinc check runs
  shapers  --copy <game> [--json]                         the shapers, their keys and display names, room for skins
  textures --copy <game> [--json] [--out <dir>] <shaper>  a shaper's base textures (--out: as PNG, with the card)
  effects  --copy <game> [--json] <shaper>                 a shaper's effect inventory (events, abilities, effects, textures)
  check    [--json] [--copy <game>] [--set <dir>] [--clearance [--frames N] [--anims a,b]] [<package>...]
                                                          --clearance: the pieces against the body in the shaper's animations
  build    --copy <game> --out <dir> [--json] [--set <dir>] [<package>...]
  pack     --copy <game> --out <dir> [--json] <package>   whole textures to .delta.png into <dir>/<name>
  export   --copy <game> [--parts <package>] <shaper> <out.glb>
                                                          the shaper's body (or the package's pieces) as glTF binary
  poses    --copy <game> [--frames N] [--anims a,b] [--out <file>] <shaper>
                                                          the skeleton's local poses per animation frame (JSON, glTF axes)
<game> is the Dawngate folder of an untouched copy (or its game\Data); --set adds every package folder in <dir>.
Exit codes: 0 fine, 1 a package fails a rule, 2 usage or I/O.`

type opts struct {
	json            bool
	copyDir, setDir string
	out             string
	parts           string
	clearance       bool
	frames          int
	anims           []string
	args            []string
}

func parseArgs(argv []string) (opts, error) {
	var o opts
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		val := func() (string, error) {
			if i+1 >= len(argv) {
				return "", fmt.Errorf("%s needs a value", a)
			}
			i++
			return argv[i], nil
		}
		var err error
		switch a {
		case "--json":
			o.json = true
		case "--copy":
			o.copyDir, err = val()
		case "--set":
			o.setDir, err = val()
		case "--out":
			o.out, err = val()
		case "--parts":
			o.parts, err = val()
		case "--clearance":
			o.clearance = true
		case "--frames":
			var v string
			if v, err = val(); err == nil {
				if _, err = fmt.Sscanf(v, "%d", &o.frames); err == nil && (o.frames < 1 || o.frames > 120) {
					err = fmt.Errorf("--frames %d: 1 to 120", o.frames)
				}
			}
		case "--anims":
			var v string
			if v, err = val(); err == nil {
				o.anims = strings.Split(v, ",")
			}
		default:
			if strings.HasPrefix(a, "-") {
				return o, fmt.Errorf("unknown option %s", a)
			}
			o.args = append(o.args, a)
		}
		if err != nil {
			return o, err
		}
	}
	return o, nil
}

// Run is skinc's command line (server/tools/skinc; later Start-Client --skinc).
func Run(argv []string, stdout, stderr io.Writer) int {
	if len(argv) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	cmd := argv[0]
	o, err := parseArgs(argv[1:])
	fail := func(err error) int {
		fmt.Fprintf(stderr, "skinc: %v\n", err)
		return 2
	}
	if err != nil {
		fmt.Fprintf(stderr, "skinc: %v\n%s\n", err, usage)
		return 2
	}
	emit := func(v any) {
		b, _ := json.MarshalIndent(v, "", "  ")
		fmt.Fprintln(stdout, string(b))
	}
	var g *Game
	needGame := map[string]bool{"shapers": true, "textures": true, "effects": true, "build": true, "pack": true, "export": true, "poses": true}
	if needGame[cmd] && o.copyDir == "" {
		fmt.Fprintf(stderr, "skinc: %s needs --copy <game>\n%s\n", cmd, usage)
		return 2
	}
	if o.copyDir != "" {
		if g, err = OpenGame(o.copyDir); err != nil {
			return fail(err)
		}
	}
	switch cmd {
	case "version":
		v := struct {
			Release string `json:"release"`
			Format  int    `json:"format"`
			API     int    `json:"api"`
			Version string `json:"compiler"`
		}{version.String(), Format, API, Version}
		if o.json {
			emit(v)
		} else {
			fmt.Fprintf(stdout, "skinc %s: skin package format %d, interface %d (%s)\n", v.Release, v.Format, v.API, Version)
		}
		return 0
	case "rules":
		if o.json {
			emit(Rules)
			return 0
		}
		for _, r := range Rules {
			game := ""
			if r.Game {
				game = " [game]"
			}
			fmt.Fprintf(stdout, "%-15s %s%s\n", r.ID, r.Text, game)
		}
		return 0
	case "shapers":
		if o.json {
			d, err := g.Describe()
			if err != nil {
				return fail(err)
			}
			emit(d)
			return 0
		}
		for _, s := range g.Shapers {
			state := fmt.Sprintf("room for %d", s.Room())
			if s.Why != "" {
				state = "refused: " + s.Why
			}
			fmt.Fprintf(stdout, "%-18s %-20s %-20s %d shipped, %s\n", s.Key, s.Name, s.Class, s.Shipped, state)
		}
		return 0
	case "textures":
		if len(o.args) != 1 {
			return fail(fmt.Errorf("textures takes one shaper"))
		}
		return runTextures(g, o, stdout, emit)
	case "export":
		if len(o.args) != 2 {
			return fail(fmt.Errorf("export takes a shaper and the .glb to write"))
		}
		b, err := Export(g, o.args[0], o.parts)
		if err != nil {
			return fail(err)
		}
		if err := os.WriteFile(o.args[1], b, 0o644); err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "wrote %s (%d bytes)\n", o.args[1], len(b))
		return 0
	case "poses":
		if len(o.args) != 1 {
			return fail(fmt.Errorf("poses takes one shaper"))
		}
		sh, ok := g.Shaper(o.args[0])
		if !ok || sh.Archive == "" {
			return fail(fmt.Errorf("%q is no shaper with art (skinc shapers lists them)", o.args[0]))
		}
		raw, err := g.Archive(sh.Archive)
		if err != nil {
			return fail(err)
		}
		frames := o.frames
		if frames == 0 {
			frames = skins.ClearanceFrames
		}
		ps, err := skins.ModelPoses(raw, sh.ModelPath, frames, o.anims)
		if err != nil {
			return fail(err)
		}
		b, _ := json.Marshal(ps)
		if o.out == "" {
			fmt.Fprintln(stdout, string(b))
			return 0
		}
		if err := os.WriteFile(o.out, b, 0o644); err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "wrote %s: %d bones, %d animations\n", o.out, len(ps.Bones), len(ps.Animations))
		return 0
	case "effects":
		if len(o.args) != 1 {
			return fail(fmt.Errorf("effects takes one shaper"))
		}
		return runEffects(g, o, stdout, emit)
	case "check", "build":
		dirs, err := packageDirs(o)
		if err != nil {
			return fail(err)
		}
		if cmd == "build" && o.out == "" {
			return fail(fmt.Errorf("build needs --out <dir>"))
		}
		set := Check(dirs, g)
		if o.clearance && g != nil {
			if err := CheckClearance(set, g, o.frames, o.anims); err != nil {
				return fail(err)
			}
		}
		res := struct {
			Game   bool    `json:"game"`
			Errors int     `json:"errors"`
			Skins  []*Skin `json:"skins"`
		}{Game: g != nil, Skins: set}
		for _, s := range set {
			res.Errors += Errors(s.Findings)
		}
		if cmd == "build" && res.Errors == 0 {
			ok := OKSkins(set)
			b, err := BuildSet(g, ok)
			if err != nil {
				return fail(err)
			}
			versions := map[string]string{}
			for _, s := range set {
				versions[s.Name] = s.Version
			}
			if err := b.Write(o.out, versions); err != nil {
				return fail(err)
			}
		}
		if o.json {
			emit(res)
		} else {
			for _, s := range set {
				state := "ok " + s.Version
				switch {
				case Errors(s.Findings) > 0:
					state = fmt.Sprintf("%d error(s)", Errors(s.Findings))
				case s.Skipped:
					state = "skipped"
				case g == nil:
					state = "ok without the game's rules (no --copy)"
				}
				fmt.Fprintf(stdout, "%s: %s\n", s.Name, state)
				for _, f := range s.Findings {
					fmt.Fprintf(stdout, "  %s\n", f)
				}
			}
			if cmd == "build" && res.Errors == 0 {
				fmt.Fprintf(stdout, "built %d skin(s) into %s\n", len(OKSkins(set)), o.out)
			}
		}
		if res.Errors > 0 {
			return 1
		}
		return 0
	case "pack":
		if len(o.args) != 1 || o.out == "" {
			return fail(fmt.Errorf("pack takes --out <dir> and one package"))
		}
		s := Check(o.args, g)[0]
		if !s.OK() {
			for _, f := range s.Findings {
				fmt.Fprintf(stdout, "  %s\n", f)
			}
			return 1
		}
		packed, err := Pack(s, g, o.out)
		if err != nil {
			return fail(err)
		}
		if o.json {
			emit(struct {
				Name    string   `json:"name"`
				Version string   `json:"version"`
				Packed  []string `json:"packed"`
			}{s.Name, s.Version, packed})
		} else {
			fmt.Fprintf(stdout, "%s: packed %d texture(s) into %s (version %s)\n", s.Name, len(packed),
				filepath.Join(o.out, s.Name), s.Version)
			for _, p := range packed {
				fmt.Fprintf(stdout, "  %s\n", p)
			}
		}
		return 0
	}
	fmt.Fprintf(stderr, "skinc: unknown command %q\n%s\n", cmd, usage)
	return 2
}

// packageDirs are the packages named on the command line and those of --set (its folders whose names don't start
// with a dot), in that order.
func packageDirs(o opts) ([]string, error) {
	dirs := append([]string(nil), o.args...)
	if o.setDir != "" {
		set, err := SetDirs(o.setDir)
		if err != nil {
			return nil, err
		}
		dirs = append(dirs, set...)
	}
	if len(dirs) == 0 {
		return nil, fmt.Errorf("no package (name one or use --set)")
	}
	return dirs, nil
}

// runTextures lists a shaper's base textures and with --out writes each as a PNG (and the card as card.png): the
// maker's own export from their own files, never part of a package as it is (skinc pack).
func runTextures(g *Game, o opts, stdout io.Writer, emit func(any)) int {
	sh, ok := g.Shaper(o.args[0])
	if !ok {
		fmt.Fprintf(stdout, "skinc: no shaper %q (skinc shapers lists them)\n", o.args[0])
		return 2
	}
	ts, err := g.Textures(sh)
	if err != nil {
		fmt.Fprintf(stdout, "skinc: %v\n", err)
		return 2
	}
	d, s, err := g.BodyPair(sh)
	if err != nil {
		fmt.Fprintf(stdout, "skinc: %v\n", err)
		return 2
	}
	if o.out != "" {
		raw, err := g.Archive(sh.Archive)
		if err != nil {
			fmt.Fprintf(stdout, "skinc: %v\n", err)
			return 2
		}
		if err := os.MkdirAll(o.out, 0o755); err != nil {
			fmt.Fprintf(stdout, "skinc: %v\n", err)
			return 2
		}
		write := func(name string, src []byte) error {
			w, h, px, err := dds.Decode(src)
			if err != nil {
				return err
			}
			b, err := skins.EncodePNG(w, h, px)
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(o.out, name), b, 0o644)
		}
		for _, t := range ts {
			src, err := skins.ReadHeroFile(raw, t.Path)
			if err == nil {
				err = write(strings.TrimSuffix(t.Name, filepath.Ext(t.Name))+".png", src)
			}
			if err != nil {
				fmt.Fprintf(stdout, "skinc: %s: %v\n", t.Name, err)
				return 2
			}
		}
		if card, err := g.CardFile(sh); err == nil {
			if err := write(CardFile, card); err != nil {
				fmt.Fprintf(stdout, "skinc: the card: %v\n", err)
				return 2
			}
		}
	}
	if o.json {
		emit(struct {
			Shaper   string              `json:"shaper"`
			Diffuse  string              `json:"diffuse"`
			Specular string              `json:"specular"`
			Textures []skins.BaseTexture `json:"textures"`
		}{sh.Key, d, s, ts})
		return 0
	}
	for _, t := range ts {
		alias := ""
		switch t.Name {
		case d:
			alias = " (diffuse.png)"
		case s:
			alias = " (specular.png)"
		}
		fmt.Fprintf(stdout, "%-32s %-12s material %d, %d x %d %s%s\n", t.Name, t.Slot, t.Material, t.W, t.H, t.Format, alias)
	}
	return 0
}

// Export is skinc export: the shaper's default model as a .glb (skins.ExportBody: the maker's reference, from their
// own game files, never part of a package), or with pkg the package's pieces (skins.PiecesGLB).
func Export(g *Game, shaper, pkg string) ([]byte, error) {
	sh, ok := g.Shaper(shaper)
	if !ok {
		return nil, fmt.Errorf("%q is no shaper's key or display name (skinc shapers lists them)", shaper)
	}
	if sh.Archive == "" {
		return nil, fmt.Errorf("%s: %s", sh.Title, sh.Why)
	}
	raw, err := g.Archive(sh.Archive)
	if err != nil {
		return nil, err
	}
	if pkg == "" {
		return skins.ExportBody(raw, sh.ModelPath)
	}
	p, fs := Load(pkg)
	if Errors(fs) > 0 {
		return nil, fmt.Errorf("%s: %v", pkg, fs)
	}
	if !hasPartsDir(p) {
		return nil, fmt.Errorf("%s has no parts/", pkg)
	}
	return skins.PiecesGLB(raw, sh.ModelPath, p.FS(), PartsDir)
}

// CheckClearance adds the clearance report (skins.Clearance) to every OK skin of the set with parts/: a warning
// parts.clearance for each piece and animation where at least skins.ClearanceShare of the piece's vertices are
// inside the body in some frame (frames per animation, 0 the default; only the animations whose names contain one
// of anims, when given).
func CheckClearance(set []*Skin, g *Game, frames int, anims []string) error {
	if frames == 0 {
		frames = skins.ClearanceFrames
	}
	for _, s := range set {
		if !s.OK() || s.Package == nil || !hasPartsDir(s.Package) {
			continue
		}
		sh, ok := g.shaperOfClass(s.Skin.Shaper)
		if !ok {
			continue
		}
		raw, err := g.Archive(sh.Archive)
		if err != nil {
			return err
		}
		res, err := skins.Clearance(raw, sh.ModelPath, s.Package.FS(), PartsDir, frames, anims)
		if err != nil {
			return fmt.Errorf("%s: %w", s.Name, err)
		}
		for i := range res {
			r := res[i]
			if r.Share < skins.ClearanceShare {
				continue
			}
			s.Findings = append(s.Findings, Finding{Rule: RulePartsClearance, Severity: Warning, Skin: s.Name,
				File: partsFile(r.File), Clearance: &r, Message: fmt.Sprintf(
					"%s: %.0f %% of its vertices inside the body at %.2f s of %s (the deepest %.3f): check it in that pose from the match camera",
					r.Piece, 100*r.Share, r.Frame, r.Animation, r.Depth)})
		}
	}
	return nil
}
