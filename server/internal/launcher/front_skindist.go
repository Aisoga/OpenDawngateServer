package launcher

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"dawngate/server/internal/pkgdist"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/skindist"
)

// SkinDownload is skin delivery on the player's side (SKINDIST1): at a login the front asks the server for its skin
// list through the login's tunnel session (the server whose key the player confirmed), fetches each skin the skins
// folder lacks or holds in another delivered version, checks it with the compiler against the player copy and keeps
// it only in the server's version; it records the server's set (skinset.WriteServer) for the next start's setup.
type SkinDownload struct {
	Dir    string                              // the skins folder (beside Start-Client)
	Limits pkgdist.Limits                      // the bounds of a package (skindist.DefaultLimits)
	Notify func(line string)                   // shows a line to the player (Start-Client's window; nil: the front's log only)
	Verify func(copy string) skindist.Verifier // checks a package against the copy (nil: skindist.BuildVerifier)
	Every  time.Duration                       // the progress lines' interval (0: 10 s)
}

// frontSkinDL is the front's skin delivery state: one delivery at a time, the packages refused for their content in
// this run (not fetched again), and a wait for the tests.
type frontSkinDL struct {
	mu      sync.Mutex
	running bool
	refused map[[32]byte]bool
	wg      sync.WaitGroup
}

// deliverSkins starts the skin delivery for a login's session, in the background (the login goes on). This PC's
// server is never asked (its skins are the folder's own).
func (f *Front) deliverSkins(s *frontSession) {
	sd := f.SkinDownload
	if sd == nil || sd.Dir == "" || s.b.Tag == ThisPCTag {
		return
	}
	f.listMu.Lock()
	copy := f.listCopy
	f.listMu.Unlock()
	if copy == "" {
		return
	}
	f.skinDL.mu.Lock()
	if f.skinDL.running {
		f.skinDL.mu.Unlock()
		f.logf("skin delivery from %s: another one runs; tried at the next login", s.b.Tag)
		return
	}
	f.skinDL.running = true
	f.skinDL.wg.Add(1)
	f.skinDL.mu.Unlock()
	go func() {
		defer func() {
			f.skinDL.mu.Lock()
			f.skinDL.running = false
			f.skinDL.mu.Unlock()
			f.skinDL.wg.Done()
		}()
		f.runSkinDelivery(s, copy)
	}()
}

func (f *Front) runSkinDelivery(s *frontSession, copy string) {
	sd := f.SkinDownload
	say := func(format string, a ...any) {
		line := cleanLine(fmt.Sprintf(format, a...))
		f.logf("skin delivery: %s", line)
		if sd.Notify != nil {
			sd.Notify(line)
		}
	}
	verify := skindist.BuildVerifier(copy)
	if sd.Verify != nil {
		verify = sd.Verify(copy)
	}
	d := &skindist.Delivery{SkinsDir: sd.Dir, Server: s.b.Tag + " (" + s.b.Gateway() + ")", Limits: sd.Limits,
		Get: f.tunnelGetter(s), Verify: verify, Every: sd.Every,
		Skip: func(sum [32]byte) bool {
			f.skinDL.mu.Lock()
			defer f.skinDL.mu.Unlock()
			return f.skinDL.refused[sum]
		},
		Logf: func(format string, a ...any) { say("%s: "+format, append([]any{s.b.Tag}, a...)...) }}
	list, rs, err := d.Run()
	switch {
	case errors.Is(err, skindist.ErrNoDelivery):
		f.logf("skin delivery: %s: %v", s.b.Tag, err)
		return
	case err != nil && len(list) == 0:
		say("%s's custom skins: not downloaded: %v (tried again at your next login to it)", s.b.Tag, err)
		return
	case len(list) == 0:
		f.logf("skin delivery: %s offers no custom skins: the game keeps the skins it has", s.b.Tag)
		return
	}
	rec, _, _ := skinset.ReadCopy(copy)
	f.logf("skin delivery: %s offers %d custom skin(s); the game holds %s", s.b.Tag, len(list), rec.Describe())
	for _, r := range rs {
		name := r.Name
		if r.Title != "" {
			name = r.Title + " (" + r.Name + ")"
		}
		switch r.Status {
		case skindist.Installed:
			say("%s from %s: downloaded and checked into %s; close the game and start Start-Client.exe again to "+
				"install it", name, s.b.Tag, filepath.Join(sd.Dir, r.Name))
		case skindist.Present:
			if rec.Version(r.Name) == r.Version {
				f.logf("skin delivery: %s from %s: installed in this server's version", name, s.b.Tag)
				continue
			}
			say("%s from %s: this server's version is in the skins folder already; close the game and start "+
				"Start-Client.exe again to install it", name, s.b.Tag)
		case skindist.Refused:
			if errors.Is(r.Err, skindist.ErrBundle) && r.Package != ([32]byte{}) {
				f.skinDL.mu.Lock()
				if f.skinDL.refused == nil {
					f.skinDL.refused = map[[32]byte]bool{}
				}
				f.skinDL.refused[r.Package] = true
				f.skinDL.mu.Unlock()
			}
			say("%s from %s: not installed: %v", name, s.b.Tag, r.Err)
		default:
			say("%s from %s: not downloaded: %v (tried again at your next login to it)", name, s.b.Tag, r.Err)
		}
	}
	if err != nil {
		say("%s's custom skins: %v", s.b.Tag, err)
	}
}

// cleanLine keeps a line the player sees on one line and short: a control character (which a package's text can't
// hold past the compiler's rules, but a server's error could) becomes "?", and the line ends after 600 characters.
func cleanLine(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n == 600 {
			b.WriteString(" …")
			break
		}
		if unicode.IsControl(r) {
			r = '?'
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// WaitSkinDelivery waits until a running skin delivery has ended (tests).
func (f *Front) WaitSkinDelivery() { f.skinDL.wg.Wait() }
