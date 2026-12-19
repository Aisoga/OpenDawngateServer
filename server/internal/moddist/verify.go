package moddist

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"dawngate/server/internal/setup/modc"
)

// Checked is what the compiler made of a received mod: its version (the SHA-256 of its build from the player's game
// files), its title and the players' lines (modc.DescribeMod).
type Checked struct {
	Version string
	Title   string
	Lines   []string
}

// Verifier runs the compiler on a received mod folder (named as the mod) against the player copy: every rule, then
// the whole build in memory (BuildVerifier).
type Verifier func(dir string) (Checked, error)

// Game is the player copy's game as the mods' build reads it: the setup's own assembly (setup.Setup.ModGame and
// ModScripts), so the verifier builds exactly what the setup would install. Scripts is asked only for a mod with an
// abilities block.
type Game struct {
	Game    func() (*modc.Game, error)
	Scripts func() (*modc.GameScripts, error)
}

// BuildVerifier checks a received mod against the player copy: modc.Check (every rule, the bundled maps' and skins'
// own compilers' checks), then modc.BuildMod, the one build every machine runs; a finding of the build's that is an
// error refuses it. The game is opened once per verifier, at the first mod; done closes it (the delivery's end).
func BuildVerifier(src Game) (v Verifier, done func()) {
	var mu sync.Mutex
	var g *modc.Game
	var gs *modc.GameScripts
	done = func() {
		mu.Lock()
		defer mu.Unlock()
		if g != nil {
			g.Close()
			g = nil
		}
	}
	return func(dir string) (Checked, error) {
		mu.Lock()
		defer mu.Unlock()
		// MOD6FIX R3: everything that runs on the mod's bytes is inside the guard: the checks (with the bundled maps'
		// and skins'), opening the game and its scripts, the build and the players' lines.
		return noPanic(func() (Checked, error) {
			r, m := checkMod(dir)
			if r.Errors() > 0 || m == nil {
				return Checked{}, fmt.Errorf("the mod compiler refuses it: %s", firstError(r.Findings))
			}
			if g == nil {
				var err error
				if g, err = src.Game(); err != nil {
					g = nil
					return Checked{}, fmt.Errorf("your game copy's files: %v", err)
				}
			}
			if modc.NeedsScripts(m) && gs == nil {
				var err error
				if src.Scripts == nil {
					return Checked{}, errors.New("this Start-Client can't read your game's scripts")
				}
				if gs, err = src.Scripts(); err != nil {
					gs = nil
					return Checked{}, fmt.Errorf("your game copy's scripts: %v", err)
				}
			}
			built, _, err := modc.BuildMod(m, g, gs)
			if err != nil {
				return Checked{}, fmt.Errorf("it doesn't build on your game copy: %v", err)
			}
			if f := firstError(built.Findings); f != "" {
				return Checked{}, fmt.Errorf("it doesn't build on your game copy: %s", f)
			}
			return Checked{Version: built.Version, Title: m.Title, Lines: modc.DescribeMod(m)}, nil
		})
	}, done
}

// checkMod is the verifier's first step (modc.Check; a variable so a test can make it panic).
var checkMod = modc.Check

// firstError is a list's first error finding ("": none).
func firstError(fs []modc.Finding) string {
	for _, f := range fs {
		if f.Severity == modc.Error {
			return f.String()
		}
	}
	return ""
}

// noPanic runs f, a panic its error: a panic in the compiler on a delivered mod is the mod's refusal, not the end of
// Start-Client (the delivery runs in Start-Client's own process, beside the tunnel the running game talks through).
func noPanic(f func() (Checked, error)) (c Checked, err error) {
	defer func() {
		if r := recover(); r != nil {
			c, err = Checked{}, fmt.Errorf("the mod compiler failed on it: %v", strings.TrimSpace(fmt.Sprint(r)))
		}
	}()
	return f()
}
