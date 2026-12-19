package launcher

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"dawngate/server/internal/moddist"
	"dawngate/server/internal/pkgdist"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/tunnel"
)

// Mod delivery on the player's side (MOD6: delivery, the launcher and the hello): the front asks
// the server for its mod list through a tunnel session (the server whose key the player confirmed): at the login, at
// Start-Client's start (PREFETCH: installed at once) and at the launcher's Play (only the mods switched on). It
// fetches each mod the mods folder lacks or holds in another delivered version, unpacks it into the folder's
// .incoming with every bound checked first, checks and builds it with the mod compiler on the player's own copy (the
// setup's own game: setup.Setup.ModGame) and keeps it only when the build gives the server's version. A delivered mod's
// marker is mods\.delivered\<id>.txt; a folder without one (or changed since) is the player's own, never replaced.

// ModsDir is the mods folder beside the programs (a player's own mods and the delivered ones; a server's mods).
func ModsDir(exeDir string) string { return filepath.Join(exeDir, ModsFolderName) }

// ModDownload is mod delivery for the front (nil: none).
type ModDownload struct {
	Dir    string         // the mods folder (beside Start-Client)
	Limits pkgdist.Limits // the bounds of a mod (moddist.DefaultLimits)
	Notify func(line string)
	// Verify checks a mod against the copy (nil: defaultModVerifier, the setup's game without its manifest); done ends it.
	Verify func(copy string) (v moddist.Verifier, done func())
	Every  time.Duration // the progress lines' interval (0: 10 s)
	// BeforeStart says the delivery runs at Start-Client's start, before the game (prefetch): a kept mod is built at
	// once, so the lines say so instead of asking for a restart.
	BeforeStart bool
	// The launcher's Play (nil: none): Want says whether a mod of the server's list is fetched (the player's switch;
	// nil: every one), Progress gets a mod's bytes as they come, Building a mod whose download has finished and whose
	// build on the player's copy starts (the verifier's start), Done each mod's result.
	Want     func(id string) bool
	Progress func(id string, done, size int64)
	Building func(id string)
	Done     func(r moddist.Result)
}

// buildingVerifier is v that first tells building the mod's id (the received folder's name: moddist names it as the
// mod): the download has finished and the build starts.
func buildingVerifier(v moddist.Verifier, building func(id string)) moddist.Verifier {
	return func(dir string) (moddist.Checked, error) {
		building(filepath.Base(dir))
		return v(dir)
	}
}

// modDownloadFor is Start-Client's mod delivery: into the mods folder beside the programs, verified with the setup's
// own game of the copy (newSetup: a setup of the copy with the build's file list the setup checks the game files
// with); its lines go to out. What an earlier run left in the folder's .incoming is removed first.
func modDownloadFor(exeDir string, newSetup func() *setup.Setup, out io.Writer) *ModDownload {
	dir := ModsDir(exeDir)
	if err := moddist.Leftovers(dir); err != nil {
		fmt.Fprintf(out, "  mods     note: %v\n", err)
	}
	var mu sync.Mutex
	return &ModDownload{Dir: dir, Limits: moddist.DefaultLimits(), Notify: func(line string) {
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintf(out, "  mods     %s\n", line)
	}, Verify: func(copy string) (moddist.Verifier, func()) {
		return setupVerifier(newSetup(), copy)
	}}
}

// setupVerifier is moddist's verifier with s's own assembly of copy's game.
func setupVerifier(s *setup.Setup, copy string) (moddist.Verifier, func()) {
	return moddist.BuildVerifier(moddist.Game{
		Game:    func() (*modc.Game, error) { return s.ModGame(copy) },
		Scripts: func() (*modc.GameScripts, error) { return s.ModScripts(copy) }})
}

// defaultModVerifier is setupVerifier with a setup of the layout's own (no manifest given: the setup's default).
func defaultModVerifier(l setup.Layout) func(copy string) (moddist.Verifier, func()) {
	return func(copy string) (moddist.Verifier, func()) {
		return setupVerifier(&setup.Setup{Layout: l, Out: io.Discard}, copy)
	}
}

// frontModDL is the front's mod delivery state: one delivery at a time, the mods refused for their content in this
// run (not fetched again), and a wait for the tests.
type frontModDL struct {
	mu      sync.Mutex
	running bool
	refused map[[32]byte]bool
	changed bool // a delivery put a mod into the folder that the copy doesn't hold yet
	wg      sync.WaitGroup
}

// deliverMods starts the mod delivery for a login's session, in the background (the login goes on). This PC's server
// is never asked (its mods are the folder's own).
func (f *Front) deliverMods(s *frontSession) {
	md := f.ModDownload
	if md == nil || md.Dir == "" || s.b.Tag == ThisPCTag {
		return
	}
	f.listMu.Lock()
	copy := f.listCopy
	f.listMu.Unlock()
	if copy == "" {
		return
	}
	f.modDL.mu.Lock()
	if f.modDL.running {
		f.modDL.mu.Unlock()
		f.logf("mod delivery from %s: another one runs; tried at the next login", s.b.Tag)
		return
	}
	f.modDL.running = true
	f.modDL.wg.Add(1)
	f.modDL.mu.Unlock()
	go func() {
		defer func() {
			f.modDL.mu.Lock()
			f.modDL.running = false
			f.modDL.mu.Unlock()
			f.modDL.wg.Done()
		}()
		if f.runModDelivery(s, copy) {
			f.modDL.mu.Lock()
			f.modDL.changed = true
			f.modDL.mu.Unlock()
		}
	}()
}

// runModDelivery runs one mod delivery; changed says whether the copy's setup now has something to build: a mod kept
// in the folder that the copy's manifest doesn't hold in the server's version.
func (f *Front) runModDelivery(s *frontSession, copy string) (changed bool) {
	md := f.ModDownload
	say := func(format string, a ...any) {
		line := cleanLine(fmt.Sprintf(format, a...))
		f.logf("mod delivery: %s", line)
		if md.Notify != nil {
			md.Notify(line)
		}
	}
	mk := md.Verify
	if mk == nil {
		mk = defaultModVerifier(f.Layout)
	}
	verify, done := mk(copy)
	defer done()
	if md.Building != nil {
		verify = buildingVerifier(verify, md.Building)
	}
	get := f.tunnelGetter(s)
	if md.Progress != nil {
		get = progressGetter(get, moddist.PackagePrefix, md.Progress)
	}
	d := &moddist.Delivery{ModsDir: md.Dir, Server: s.b.Tag + " (" + s.b.Gateway() + ")", Limits: md.Limits, Get: get,
		Verify: verify, Every: md.Every, Want: md.Want,
		Skip: func(sum [32]byte) bool {
			f.modDL.mu.Lock()
			defer f.modDL.mu.Unlock()
			return f.modDL.refused[sum]
		},
		Logf: func(format string, a ...any) { say("%s: "+format, append([]any{s.b.Tag}, a...)...) }}
	list, rs, err := d.Run()
	switch {
	case errors.Is(err, moddist.ErrNoDelivery):
		f.logf("mod delivery: %s: %v", s.b.Tag, err)
		return false
	case err != nil && len(list) == 0:
		say("%s's mods: not downloaded: %v (tried again at your next login to it)", s.b.Tag, err)
		return false
	case len(list) == 0:
		f.logf("mod delivery: %s offers no mods", s.b.Tag)
		return false
	}
	held := installedModVersions(copy)
	f.logf("mod delivery: %s offers %d mod(s); the game holds %s", s.b.Tag, len(list), describeHeld(held))
	for _, r := range rs {
		if md.Done != nil {
			md.Done(r)
		}
		name := r.ID
		if r.Title != "" {
			name = r.Title + " (" + r.ID + ")"
		}
		switch r.Status {
		case moddist.Installed:
			changed = true
			say("%s from %s: downloaded and built from your game's files into %s; %s", name, s.b.Tag,
				filepath.Join(md.Dir, r.ID), installTail(md.BeforeStart))
		case moddist.Present:
			if held[r.ID] == r.Version {
				f.logf("mod delivery: %s from %s: built in this server's version", name, s.b.Tag)
				continue
			}
			changed = true
			say("%s from %s: this server's version is in the mods folder already; %s", name, s.b.Tag,
				installTail(md.BeforeStart))
		case moddist.Refused:
			if errors.Is(r.Err, moddist.ErrBundle) && r.Package != ([32]byte{}) {
				f.modDL.mu.Lock()
				if f.modDL.refused == nil {
					f.modDL.refused = map[[32]byte]bool{}
				}
				f.modDL.refused[r.Package] = true
				f.modDL.mu.Unlock()
			}
			say("%s from %s: not installed: %v", name, s.b.Tag, r.Err)
		default:
			say("%s from %s: not downloaded: %v (tried again at your next login to it)", name, s.b.Tag, r.Err)
		}
	}
	if err != nil {
		say("%s's mods: %v", s.b.Tag, err)
	}
	return changed
}

// WaitModDelivery waits until a running mod delivery has ended (tests).
func (f *Front) WaitModDelivery() { f.modDL.wg.Wait() }

// installedModVersions are the copy's mods (its game\DG_Mods.txt) by id with their versions (none: empty).
func installedModVersions(copy string) map[string]string {
	out := map[string]string{}
	ins, ok, err := modc.ReadInstalled(copy)
	if err != nil || !ok {
		return out
	}
	for _, m := range ins {
		out[m.ID] = m.Version
	}
	return out
}

// describeHeld words a copy's mods for a line: "tm_rules (1a2b3c4d5e6f7a8b)" each, or "no mods".
func describeHeld(held map[string]string) string {
	if len(held) == 0 {
		return "no mods"
	}
	var parts []string
	for _, id := range sortedKeys(held) {
		parts = append(parts, fmt.Sprintf("%s (%.16s)", id, held[id]))
	}
	return strings.Join(parts, ", ")
}

// InstalledMods are the player copy's mods for the session hello (R5): its manifest game\DG_Mods.txt as the setup
// wrote it (modc.ReadInstalled: what the copy really holds, not what the launcher has switched on), in id order. Never
// nil: a copy without mods, or with a manifest that doesn't read, names an empty list (it holds none).
func InstalledMods(copy string) []tunnel.InstalledMod {
	ins, ok, err := modc.ReadInstalled(copy)
	if err != nil || !ok {
		return []tunnel.InstalledMod{}
	}
	var ids []string
	vers := map[string]string{}
	for _, m := range ins {
		ids = append(ids, m.ID)
		vers[m.ID] = m.Version
	}
	return tunnel.ModsOf(ids, vers)
}

// PlayerModSet is a player copy's selection of the mods folder's mods without the launcher (R3): the player's own mods
// and the delivered ones of the last server that offered mods (mods\.delivered\last_server.txt) in its version; nil
// when the folder holds none. keep (the launcher's start, --check for its copy): the mods the copy's manifest holds,
// as far as the folder still has them, so the start doesn't undo what the last Play built.
func PlayerModSet(exeDir, copy string, keep bool) *setup.ModSelection {
	dir := ModsDir(exeDir)
	sel := &setup.ModSelection{IDs: []string{}}
	if keep {
		for _, id := range sortedKeys(installedModVersions(copy)) {
			if isDir(filepath.Join(dir, id)) {
				sel.IDs = append(sel.IDs, id)
			}
		}
		return sel
	}
	last, _ := moddist.ReadServer(dir)
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		id := e.Name()
		if !e.IsDir() || strings.HasPrefix(id, ".") || !moddist.ValidID(id) {
			continue
		}
		m, delivered := moddist.Delivered(dir, id)
		if !delivered || (m.Server == last.Server && lastVersion(last, id) == m.Version) {
			sel.IDs = append(sel.IDs, id)
		}
	}
	return sel
}

// lastVersion is the version the last server's list gives id ("": not listed).
func lastVersion(s moddist.LastServer, id string) string {
	for _, e := range s.Mods {
		if e.ID == id {
			return e.Version
		}
	}
	return ""
}

// setupMods gives a player copy's setup its mods: the mods folder and the selection.
func setupMods(s *setup.Setup, exeDir string, sel *setup.ModSelection) {
	s.Mods, s.ModSet = ModsDir(exeDir), sel
}
