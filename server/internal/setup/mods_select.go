package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"dawngate/server/internal/setup/exepatch"
	"dawngate/server/internal/setup/modc"
)

// MOD6: what the release flow gives the mods' steps. A player copy builds the mods of its mods folder (beside
// Start-Client) that are switched on: its server's delivered ones and the player's own (ModSet, the launcher's
// choice); a server's host copy builds every mod of the mods folder beside its programs. Start-Client's delivery
// verifies a received mod with ModGame and ModScripts, the setup's own assembly of the copy's game, so the verifier
// builds exactly what the setup would install.

// ModSelection is Setup.ModSet: the mod ids to build (lower case); every other package of Setup.Mods is left out
// without a line, and the copy's mods it held before are taken out.
type ModSelection struct {
	IDs []string
}

// Has says whether the selection names id.
func (m *ModSelection) Has(id string) bool {
	for _, v := range m.IDs {
		if strings.EqualFold(v, id) {
			return true
		}
	}
	return false
}

// String is the selection in a line: "tm_rules, tm_ranks" or "none".
func (m *ModSelection) String() string {
	if len(m.IDs) == 0 {
		return "none"
	}
	ids := append([]string(nil), m.IDs...)
	sort.Strings(ids)
	return strings.Join(ids, ", ")
}

// selectMods keeps the packages of the selection (nil: all).
func (s *Setup) selectMods(pkgs []modc.Package) []modc.Package {
	if s.ModSet == nil {
		return pkgs
	}
	var out []modc.Package
	for _, p := range pkgs {
		if p.Mod != nil && s.ModSet.Has(p.Mod.ID) {
			out = append(out, p)
		}
	}
	return out
}

// ModGame is the copy's game as the mods' build reads it (the setup's own: AssetData.snap checked against the build's
// manifest, the shipped archives, MM_Map_v3, the folder maps and custom skins of this setup, and the bundled maps'
// builder). The caller closes it.
func (s *Setup) ModGame(copy string) (*modc.Game, error) { return s.modGame(copy) }

// ModScripts are the copy's game scripts for a mod with an abilities block (ServerData.package checked against the
// build's manifest).
func (s *Setup) ModScripts(copy string) (*modc.GameScripts, error) { return s.modScripts(copy) }

// LeftMods are the mods this setup left out of a copy, each with why (a rule, its build, the copy's files: the
// SKIPPED lines' reasons); none before the copy's mods step ran. A build that failed as a whole (the copy's game
// files) is one entry without an id.
func (s *Setup) LeftMods(copy string) []modc.Left {
	b, ok := s.modBuilds[copy]
	if !ok {
		return nil
	}
	if b.err != nil {
		return []modc.Left{{Why: b.err.Error()}}
	}
	return append([]modc.Left(nil), b.left...)
}

// ModsFailed says why a copy's mods could not be built as a whole ("" when they could, or the setup built none): the
// copy is then set up without mods (MODFIX2 R4), and the launcher says so.
func (s *Setup) ModsFailed(copy string) string {
	if b, ok := s.modBuilds[copy]; ok {
		return b.failed()
	}
	return ""
}

// rankGateOf says whether an exe's bytes carry the rankgate patch (MOD5a's exepatch.HasRankGate; a variable so a test
// can stand in for it).
var rankGateOf = exepatch.HasRankGate

// CopyHasRankGate says whether the copy's exe (the folder holding game\: game\Dawngate.exe) has the rankgate patch a
// mod with a levelling block needs (the rank rule's patch in the release, MOD5a). The session hello says it
// to the server (tunnel.Client.RankGate). A copy whose exe is missing or can't be read says false, without an error:
// the server then refuses only the mods that need rankgate, with its "update" text.
func CopyHasRankGate(copy string) bool {
	exe := filepath.Join(copy, "game", "Dawngate.exe")
	st, err := os.Stat(exe)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 256<<20 {
		return false
	}
	b, err := os.ReadFile(exe)
	if err != nil {
		return false
	}
	return rankGateOf(b)
}

// describeSelection is a mods step's note on the selection ("" without one).
func (s *Setup) describeSelection() string {
	if s.ModSet == nil {
		return ""
	}
	return fmt.Sprintf(" (switched on: %s)", s.ModSet)
}
