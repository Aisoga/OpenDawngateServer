package skindist

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"dawngate/server/internal/pkgdist"
	"dawngate/server/internal/setup/skinc"
	"dawngate/server/internal/setup/skinset"
)

// Checked is what the compiler made of a received package: its version (the SHA-256 of its build from the player's
// game files), the files it read (each the package's) and its title for the lines (skin.json's, checked by the
// compiler's text rule: no control character, at most skinc.MaxTitle).
type Checked struct {
	Version string
	Files   []string
	Title   string
}

// Verifier runs the compiler on a received package folder (named as the skin) against the player copy: every rule,
// then the build in memory (BuildVerifier).
type Verifier func(dir string) (Checked, error)

// Status is how a skin's delivery ended.
type Status int

const (
	Installed Status = iota // downloaded, checked and put into the skins folder: the next start builds it
	Present                 // the skins folder holds that package already
	NotServed               // the server hands out no skins (off there, or a release before skin delivery)
	Refused                 // the package or the folder refused it (its content, the rules, the version, the player's own package)
	Failed                  // the transfer failed (tried again at the next login)
)

// Result is one skin's delivery.
type Result struct {
	Name, Title string
	Status      Status
	Package     [32]byte // the bundle's SHA-256 (zero when unknown)
	Version     string   // the server's version
	Err         error
}

// Delivery fetches a server's skins into a skins folder.
type Delivery struct {
	SkinsDir string // the client's skins folder (written only inside it: skinset.FolderName beside Start-Client)
	Server   string // the server's name for delivered.txt, last_server.txt and the lines (one line, no control character)
	Limits   pkgdist.Limits
	Get      pkgdist.Getter
	Verify   Verifier
	// Skip says whether a package (by its bundle SHA-256) was refused before in this run: it isn't fetched again.
	Skip func(sum [32]byte) bool
	// Logf gets the progress lines (a download's start, every Every while it runs; nil: none).
	Logf  func(format string, a ...any)
	Every time.Duration // 0: 10 s
	Now   func() time.Time
	// Want says whether a skin of the list is fetched (nil: every one): one it doesn't want (switched off in the
	// launcher) is neither fetched nor in the results; the record of the server's set names it all the same.
	Want func(name string) bool
}

// ErrNoDelivery is a server without the list: skin delivery is off there, or it is a release before it.
var ErrNoDelivery = errors.New("the server doesn't hand out its skins (turned off there, or a release before skin delivery)")

// Run fetches the server's list and delivers each skin the folder lacks or holds in another version, in the list's
// order. A server that offers skins becomes the folder's last server (skinset.WriteServer: the list's names and
// versions, whatever came of each package); one that offers none (an empty list, or ErrNoDelivery) leaves the record
// as it is. The list is the server's offer; the error is the list's (nothing was delivered).
func (d *Delivery) Run() ([]Entry, []Result, error) {
	text, err := pkgdist.GetList(d.Get, ManifestPath, "the server's skin list")
	if errors.Is(err, pkgdist.ErrNotServed) {
		return nil, nil, ErrNoDelivery
	}
	if err != nil {
		return nil, nil, err
	}
	list, err := ParseManifest(text)
	if err != nil || len(list) == 0 {
		return nil, nil, err
	}
	if err := os.MkdirAll(d.SkinsDir, 0o755); err != nil {
		return list, nil, err
	}
	var out []Result
	for _, e := range list {
		if d.Want != nil && !d.Want(e.Name) {
			continue
		}
		out = append(out, d.one(e))
	}
	set := skinset.Set{Server: d.Server}
	for _, e := range list {
		set.Skins = append(set.Skins, skinset.Skin{Name: e.Name, Version: e.Version})
	}
	if err := skinset.WriteServer(d.SkinsDir, set); err != nil {
		return list, out, fmt.Errorf("the skins folder's record of this server: %v", err)
	}
	return list, out, nil
}

// kept are the skins folder's delivered packages but those in skip (their folder and the server of their marker).
func (d *Delivery) kept(skip []string) []pkgdist.Kept {
	ents, _ := os.ReadDir(d.SkinsDir)
	var out []pkgdist.Kept
	for _, e := range ents {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(d.SkinsDir, e.Name())
		m, delivered, _ := skinset.Delivered(dir)
		if delivered && !pkgdist.ContainsFold(skip, dir) {
			out = append(out, pkgdist.Kept{Dir: dir, From: m.Server})
		}
	}
	return out
}

// FolderPackage is a package folder's files as a bundle would carry them (skinc's allow-list; the marker left out):
// ok false when the folder fails a rule.
func FolderPackage(dir string) (*Package, bool) {
	p, fs := skinc.Load(dir)
	if skinc.Errors(fs) > 0 {
		return nil, false
	}
	return &Package{Name: p.Name, Files: p.Files}, true
}

// one delivers one skin of the list.
func (d *Delivery) one(e Entry) (r Result) {
	r = Result{Name: e.Name, Package: e.SHA256, Version: e.Version}
	fail := func(st Status, format string, a ...any) Result {
		r.Status, r.Err = st, fmt.Errorf(format, a...)
		return r
	}
	if d.Skip != nil && d.Skip(e.SHA256) {
		return fail(Refused, "package %s was refused before (start Start-Client again to try it once more)", e.Short())
	}
	if e.Size > d.Limits.Total {
		return fail(Refused, "%s, more than a skin package may be (%s)", pkgdist.Bytes(e.Size), pkgdist.Bytes(d.Limits.Total))
	}
	target := filepath.Join(d.SkinsDir, e.Name)
	var replace []string
	if st, err := os.Lstat(target); err == nil {
		if !st.IsDir() {
			return fail(Refused, "%s is in the way (not a skin package): move it out of the skins folder to get this skin", target)
		}
		m, delivered, _ := skinset.Delivered(target)
		if !delivered {
			return fail(Refused, "the skins folder has your own %s (folder %s): Start-Client never replaces a skin you made "+
				"or copied, and the game uses yours (the server lets it into a game only in its own version); move that "+
				"folder out of the skins folder to get this server's", e.Name, target)
		}
		if m.Version == e.Version {
			if p, ok := FolderPackage(target); ok {
				if sum, _, err := p.Hash(); err == nil && sum == e.SHA256 {
					r.Status = Present
					return r
				}
			}
		}
		replace = []string{target}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fail(Failed, "%v", err)
	}
	if err := pkgdist.Room(d.kept(replace), d.Server, e.Size, d.Limits, "skin"); err != nil {
		return fail(Refused, "%v", err)
	}
	in := filepath.Join(d.SkinsDir, pkgdist.IncomingDir)
	if err := os.MkdirAll(in, 0o755); err != nil {
		return fail(Failed, "%v", err)
	}
	defer os.Remove(in) // only when empty
	work := filepath.Join(in, e.Name+"-"+pkgdist.RandomHex())
	if err := os.Mkdir(work, 0o755); err != nil {
		return fail(Failed, "%v", err)
	}
	defer os.RemoveAll(work)
	tmp := filepath.Join(work, e.Name) // the compiler takes the skin's name from its folder's
	got, err := pkgdist.Download{Format: Format, Limits: d.Limits, Get: d.Get, Path: PackagePrefix + e.Name, Name: e.Name,
		Label: e.Name, Plural: "skins", Size: e.Size, SHA256: e.SHA256, Logf: d.Logf, Every: d.Every}.Into(tmp)
	if err != nil {
		st := Failed
		if errors.Is(err, ErrBundle) {
			st = Refused
		}
		r.Status, r.Err = st, err
		return r
	}
	c, err := d.Verify(tmp)
	if err != nil {
		return fail(Refused, "%w: %v", ErrBundle, err)
	}
	r.Title = c.Title
	if !pkgdist.SameSet(c.Files, got.Files) {
		return fail(Refused, "%w: its files (%s) aren't the ones the compiler read (%s)", ErrBundle,
			strings.Join(sorted(got.Files), ", "), strings.Join(sorted(c.Files), ", "))
	}
	if c.Version != e.Version {
		return fail(Refused, "%w: it builds to version %.16s, not the server's %.16s (a server of another build, or "+
			"other game files?)", ErrBundle, c.Version, e.Version)
	}
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	mk := skinset.MarkerText(skinset.Marker{Server: d.Server, Skin: e.Name, Package: hex.EncodeToString(e.SHA256[:]),
		Version: e.Version}, now())
	f, err := os.OpenFile(filepath.Join(tmp, skinset.MarkerFile), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fail(Failed, "%v", err)
	}
	_, err = f.Write(mk)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fail(Failed, "%v", err)
	}
	if err := pkgdist.Install(in, tmp, target, replace); err != nil {
		return fail(Failed, "%v", err)
	}
	r.Status = Installed
	return r
}

func sorted(s []string) []string {
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}

// BuildVerifier checks a received package against the player copy (the folder with game\): skinc.Check with the
// copy's game files, every rule, then the skin's build in memory (its version). The game is opened once per verifier.
func BuildVerifier(copy string) Verifier {
	var g *skinc.Game
	return func(dir string) (Checked, error) {
		if g == nil {
			var err error
			if g, err = skinc.OpenGame(filepath.Join(copy, "game", "Data")); err != nil {
				return Checked{}, fmt.Errorf("the game copy's files: %v", err)
			}
		}
		return check(dir, g)
	}
}

// check is the compiler's verdict on one package folder. A panic in the compiler on a delivered package is the
// package's refusal, not the end of Start-Client (SKINSEC: the delivery runs in Start-Client's own process, beside the
// tunnel the running game talks through; no fuzzed input made one, this is the net under that).
func check(dir string, g *skinc.Game) (Checked, error) {
	return noPanic(func() (Checked, error) { return compile(dir, g) })
}

// noPanic runs f, a panic its error.
func noPanic(f func() (Checked, error)) (c Checked, err error) {
	defer func() {
		if r := recover(); r != nil {
			c, err = Checked{}, fmt.Errorf("the compiler failed on it: %v", r)
		}
	}()
	return f()
}

func compile(dir string, g *skinc.Game) (c Checked, err error) {
	sk := skinc.Check([]string{dir}, g)[0]
	if f := firstError(sk.Findings); f != "" {
		return Checked{}, fmt.Errorf("the compiler refuses it: %s", f)
	}
	if sk.Version == "" {
		return Checked{}, errors.New("the compiler didn't build it")
	}
	c = Checked{Version: sk.Version, Title: sk.Skin.Title}
	for n := range sk.Package.Files {
		c.Files = append(c.Files, n)
	}
	return c, nil
}

// Leftovers removes what an interrupted delivery left in the skins folder's .incoming (a Start-Client closed during
// a download); nothing else.
func Leftovers(skinsDir string) error { return pkgdist.Leftovers(skinsDir) }
