package moddist

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dawngate/server/internal/pkgdist"
)

// Status is how a mod's delivery ended.
type Status int

const (
	Installed Status = iota // downloaded, built to the server's version and put into the mods folder
	Present                 // the mods folder holds that mod in the server's version already
	Refused                 // the mod or the folder refused it (its content, the rules, the build, the version, the player's own mod)
	Failed                  // the transfer failed (tried again at the next login)
)

// Result is one mod's delivery.
type Result struct {
	ID, Title string
	Lines     []string // the players' lines (modc.DescribeMod) of a mod that was checked
	Status    Status
	Reason    Reason   // why it is Refused or Failed (WhyNone otherwise)
	Package   [32]byte // the bundle's SHA-256 (zero when unknown)
	Version   string   // the server's version
	Err       error    // the technical detail, for Start-Client's log
}

// Reason is why a mod wasn't delivered, for the player's sentence (PlayerText); the detail is in Result.Err.
type Reason int

const (
	WhyNone          Reason = iota
	WhyRefusedBefore        // refused earlier in this run (Skip)
	WhyTooBig               // over a limit: the list's size over Limits.Total
	WhyInTheWay             // a file of the mod's name in the mods folder
	WhyOwnMod               // the player's own mod of that id in the mods folder
	WhyNoRoom               // the mods folder keeps as many delivered mods as it may (from the server or in all)
	WhyBadBundle            // the bundle is refused (Unpack's rules and limits, the list's size or hash, gone, not canonical)
	WhyNoBuild              // the mod compiler refused it or failed on it on the player's copy
	WhyOtherVersion         // it builds to another version than the server's
	WhyTransfer             // the download didn't finish (tried again)
	WhyInstall              // the mods folder couldn't take it (a folder not made, the old version not moved)
)

// whyText are the players' sentences (the launcher's row: LAUNCHMODS R4), one per Reason.
var whyText = map[Reason]string{
	WhyRefusedBefore: "This mod was refused earlier since Start-Client started. Start Start-Client again to try it once more.",
	WhyTooBig:        "This mod is bigger than a mod may be, so it isn't downloaded. Ask the server's operator.",
	WhyInTheWay:      "A file in your mods folder has this mod's name. Move it out of the mods folder to get this mod.",
	WhyOwnMod:        "Your mods folder has your own mod by this name. Move that folder out of the mods folder to get the server's.",
	WhyNoRoom:        "Your mods folder keeps as many downloaded mods as it may. Remove one you no longer play to get this one.",
	WhyBadBundle:     "The server sent this mod in a form Start-Client refuses, so it isn't kept. Ask the server's operator.",
	WhyNoBuild:       "This mod doesn't build from your game's files on this PC. Ask the server's operator.",
	WhyOtherVersion:  "This mod can't be built to match the server's on this PC. Ask the server's operator.",
	WhyTransfer:      "The download didn't finish. Play tries it again.",
	WhyInstall:       "This mod couldn't be put into your mods folder. Close what uses that folder, then Play again.",
}

// PlayerText is the player's sentence for a mod that wasn't delivered ("" for one that was): plain, no version or
// path; the detail with the versions is Err's, which goes to Start-Client's log.
func (r Result) PlayerText() string {
	if r.Status == Installed || r.Status == Present {
		return ""
	}
	if t, ok := whyText[r.Reason]; ok {
		return t
	}
	if r.Status == Failed {
		return whyText[WhyTransfer]
	}
	return "This mod was refused. Ask the server's operator."
}

// Delivery fetches a server's mods into a mods folder.
type Delivery struct {
	ModsDir string // the client's mods folder (written only inside it: the mods folder beside Start-Client)
	Server  string // the server's name for the markers, last_server.txt and the lines (one line, no control character)
	Limits  pkgdist.Limits
	Get     pkgdist.Getter
	Verify  Verifier
	// Skip says whether a mod (by its bundle SHA-256) was refused before in this run: it isn't fetched again.
	Skip func(sum [32]byte) bool
	// Logf gets the progress lines (a download's start, every Every while it runs; nil: none).
	Logf  func(format string, a ...any)
	Every time.Duration // 0: 10 s
	Now   func() time.Time
	// Want says whether a mod of the list is fetched (nil: every one): one it doesn't want (switched off in the
	// launcher) is neither fetched nor in the results; the last server's record names it all the same.
	Want func(id string) bool
}

// ErrNoDelivery is a server without the list: it offers no mod, or it is a release before mod delivery.
var ErrNoDelivery = errors.New("the server hands out no mods (it offers none, or it is a release before mod delivery)")

// Run fetches the server's list and delivers each mod the folder lacks or holds in another delivered version, in the
// list's order. A server whose list names mods becomes the folder's last server (WriteServer). The list is the
// server's offer; the error is the list's (nothing was delivered).
func (d *Delivery) Run() ([]Entry, []Result, error) {
	text, err := pkgdist.GetList(d.Get, ManifestPath, "the server's mod list")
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
	if err := os.MkdirAll(d.ModsDir, 0o755); err != nil {
		return list, nil, err
	}
	var out []Result
	for _, e := range list {
		if d.Want != nil && !d.Want(e.ID) {
			continue
		}
		out = append(out, d.one(e))
	}
	if err := WriteServer(d.ModsDir, LastServer{Server: d.Server, Mods: list}); err != nil {
		return list, out, fmt.Errorf("the mods folder's record of this server: %v", err)
	}
	return list, out, nil
}

// kept are the mods folder's delivered mods but those in skip (their folder and the server of their marker).
func (d *Delivery) kept(skip []string) []pkgdist.Kept {
	ents, _ := os.ReadDir(d.ModsDir)
	var out []pkgdist.Kept
	for _, e := range ents {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || !ValidID(e.Name()) {
			continue
		}
		dir := filepath.Join(d.ModsDir, e.Name())
		if m, delivered := Delivered(d.ModsDir, e.Name()); delivered && !pkgdist.ContainsFold(skip, dir) {
			out = append(out, pkgdist.Kept{Dir: dir, From: m.Server})
		}
	}
	return out
}

// one delivers one mod of the list.
func (d *Delivery) one(e Entry) (r Result) {
	r = Result{ID: e.ID, Package: e.SHA256, Version: e.Version}
	fail := func(st Status, why Reason, format string, a ...any) Result {
		r.Status, r.Reason, r.Err = st, why, fmt.Errorf(format, a...)
		return r
	}
	if d.Skip != nil && d.Skip(e.SHA256) {
		return fail(Refused, WhyRefusedBefore, "mod %s was refused before (start Start-Client again to try it once "+
			"more)", e.Short())
	}
	if e.Size > d.Limits.Total {
		return fail(Refused, WhyTooBig, "%s, more than a mod may be (%s)", pkgdist.Bytes(e.Size),
			pkgdist.Bytes(d.Limits.Total))
	}
	target := filepath.Join(d.ModsDir, e.ID)
	var replace []string
	if st, err := os.Lstat(target); err == nil {
		if !st.IsDir() {
			return fail(Refused, WhyInTheWay, "%s is in the way (not a mod's folder): move it out of the mods folder "+
				"to get this mod", target)
		}
		m, delivered := Delivered(d.ModsDir, e.ID)
		if !delivered {
			return fail(Refused, WhyOwnMod, "the mods folder has your own %s (folder %s): Start-Client never replaces a "+
				"mod you made, copied or changed, and the server lets it into a game only in its own version; move that "+
				"folder out of the mods folder to get this server's", e.ID, target)
		}
		if m.Version == e.Version && m.Package == e.SHA256 {
			r.Status = Present
			return r
		}
		replace = []string{target}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fail(Failed, WhyInstall, "%v", err)
	}
	if err := pkgdist.Room(d.kept(replace), d.Server, e.Size, d.Limits, "mod"); err != nil {
		return fail(Refused, WhyNoRoom, "%v", err)
	}
	in := filepath.Join(d.ModsDir, IncomingDir)
	if err := os.MkdirAll(in, 0o755); err != nil {
		return fail(Failed, WhyInstall, "%v", err)
	}
	defer os.Remove(in) // only when empty
	work := filepath.Join(in, e.ID+"-"+pkgdist.RandomHex())
	if err := os.Mkdir(work, 0o755); err != nil {
		return fail(Failed, WhyInstall, "%v", err)
	}
	defer os.RemoveAll(work)
	tmp := filepath.Join(work, e.ID) // the compiler takes the mod's id from its folder's name
	_, err := pkgdist.Download{Format: Format, Limits: d.Limits, Get: d.Get, Path: PackagePrefix + e.ID, Name: e.ID,
		Label: e.ID, Plural: "mods", Size: e.Size, SHA256: e.SHA256, Logf: d.Logf, Every: d.Every}.Into(tmp)
	if err != nil {
		st, why := Failed, WhyTransfer
		if errors.Is(err, ErrBundle) {
			st, why = Refused, WhyBadBundle
		}
		r.Status, r.Reason, r.Err = st, why, err
		return r
	}
	// MOD6FIX: the folder as stored must bundle to the bytes sent, or its marker's SHA-256 would not name it and it
	// would count as the player's own (outside the limits, never replaced). Unpack refuses what isn't canonical; this
	// is the check of the result.
	if sum, ok := folderSum(tmp, e.ID); !ok || sum != e.SHA256 {
		return fail(Refused, WhyBadBundle, "%w: its files don't bundle again to the package the server sent (a name "+
			"in another order or case than a bundle's?)", ErrBundle)
	}
	c, err := d.Verify(tmp)
	if err != nil {
		return fail(Refused, WhyNoBuild, "%w: %v", ErrBundle, err)
	}
	r.Title, r.Lines = c.Title, c.Lines
	if c.Version != e.Version {
		return fail(Refused, WhyOtherVersion, "%w: it builds to version %.16s on your game copy, not the server's %.16s "+
			"(a server of another build, or other game files?)", ErrBundle, c.Version, e.Version)
	}
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	if err := d.install(in, tmp, target, replace, Marker{Server: d.Server, ID: e.ID, Package: e.SHA256,
		Version: e.Version}, now()); err != nil {
		return fail(Failed, WhyInstall, "%v", err)
	}
	r.Status = Installed
	return r
}

// crashAt is the tests' stand-in for a crash (R2 of MOD6FIX): when it says true at a step of install, the install
// stops there as if Start-Client ended (nil: never).
var crashAt func(step string) bool

var errCrash = errors.New("moddist: the test's crash (nothing undone)")

// install moves a checked mod (tmp, under in) to target in an order that never leaves a server's mod in the mods
// folder without a marker that says so (MOD6FIX R2): the delivered version it replaces aside into in, the marker in
// the state "installing", the new folder in, the marker without the state. A crash between two steps leaves either no
// folder, or the new one with an "installing" marker (delivered while its files are the package's; Leftovers removes
// it at the next start); an old version aside in .incoming goes with Leftovers too. A failed move puts the old
// version and its marker back.
func (d *Delivery) install(in, tmp, target string, replace []string, m Marker, now time.Time) error {
	step := func(name string) bool { return crashAt != nil && crashAt(name) }
	var old string
	var oldMarker Marker
	if len(replace) > 0 {
		oldMarker, _ = ReadMarker(d.ModsDir, m.ID)
		old = filepath.Join(in, m.ID+"-old-"+pkgdist.RandomHex())
		if err := os.Rename(target, old); err != nil {
			return fmt.Errorf("the old version in %s can't be moved: %v (is a program using it?)", target, err)
		}
	}
	putBack := func() {
		if old == "" {
			os.Remove(MarkerPath(d.ModsDir, m.ID))
			return
		}
		if os.Rename(old, target) == nil && WriteMarker(d.ModsDir, oldMarker, now) != nil {
			os.RemoveAll(target) // without its marker it would count as the player's own
		}
	}
	if step("aside") {
		return errCrash
	}
	busy := m
	busy.Installing = true
	if err := WriteMarker(d.ModsDir, busy, now); err != nil {
		putBack()
		return fmt.Errorf("its marker: %v", err)
	}
	if step("marked") {
		return errCrash
	}
	if err := os.Rename(tmp, target); err != nil {
		putBack()
		return err
	}
	if step("moved") {
		return errCrash
	}
	if err := WriteMarker(d.ModsDir, m, now); err != nil {
		os.RemoveAll(target) // removed with its "installing" marker at the next start otherwise
		os.Remove(MarkerPath(d.ModsDir, m.ID))
		return fmt.Errorf("its marker: %v", err)
	}
	if old != "" {
		os.RemoveAll(old)
	}
	return nil
}

// Leftovers removes what an interrupted delivery left in the mods folder: its .incoming (a Start-Client closed during
// a download), and each mod whose marker still says "installing" (a crash in the middle of an install): its folder
// when its files are the marker's package (a folder that isn't is the player's, made since: kept) and the marker.
// Nothing else.
func Leftovers(modsDir string) error {
	err := pkgdist.Leftovers(modsDir)
	ents, _ := os.ReadDir(filepath.Join(modsDir, MarkerDir))
	for _, e := range ents {
		id, ok := strings.CutSuffix(e.Name(), ".txt")
		if !ok || !ValidID(id) {
			continue
		}
		m, ok := ReadMarker(modsDir, id)
		if !ok || !m.Installing {
			continue
		}
		dir := filepath.Join(modsDir, id)
		if sum, ok := folderSum(dir, id); ok && sum == m.Package {
			if rerr := os.RemoveAll(dir); rerr != nil {
				err = errors.Join(err, rerr)
				continue // the marker stays: the folder counts as delivered still, and is tried again next time
			}
		}
		if rerr := os.Remove(MarkerPath(modsDir, id)); rerr != nil {
			err = errors.Join(err, rerr)
		}
	}
	return err
}
