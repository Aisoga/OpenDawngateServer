package setup

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"dawngate/server/internal/setup/bufficons"
)

// stepBuffIcons installs a player copy's two added files for the buff icons (bufficons): game\Data\zz_BuffIcons.snap,
// the six tinted icons (no marks), and game\Data\DG_BuffIcons.package, the eleven jungle, Parasite and MM
// buff scripts with their new icon paths. Both are made from the copy's own Alpha.snap and ServerData.package, which
// must be the build's. Every player copy gets them, whatever server it plays on (nothing on the server or the match
// host changes); the match host's copy doesn't need them.
//
// Current means: on build 854 each file's SHA-256 is the pinned one (no build needed); on another build (the tests'
// synthetic one) byte for byte what bufficons makes now. A build whose manifest lacks a source skips the step.
func (s *Setup) stepBuffIcons(step, copy string) bool {
	if s.untouched(bufficons.SourceSnap) == "" || s.untouched(bufficons.SourcePackage) == "" {
		return s.report(Skipped, step, fmt.Sprintf("this build has no %s or %s", bufficons.SourceSnap,
			bufficons.SourcePackage))
	}
	ok := s.derivedFile(step+" (pictures)", copy, bufficons.SnapRel, bufficons.SourceSnap, bufficons.Game854SnapSHA256,
		bufficons.BuildSnap, "the buff icons' pictures")
	return s.derivedFile(step+" (scripts)", copy, bufficons.PackageRel, bufficons.SourcePackage,
		bufficons.Game854PackageSHA256, bufficons.BuildPackage, "the buffs' scripts with their own icons") && ok
}

// BuffIcons runs only the buff icon step on one copy (the developers' setups call it through server/tools/bufficons):
// nil when both files are current or were written, ErrIncomplete otherwise (Bad says why).
func (s *Setup) BuffIcons(step, copy string) error {
	s.stepBuffIcons(step, copy)
	return s.result()
}

// derivedFile installs one added file made by build from one of the copy's untouched files (the stepMapMM pattern):
// on build 854 a file with the pinned SHA-256 is current without a build.
func (s *Setup) derivedFile(step, copy, rel, source, game854 string, build func([]byte) ([]byte, error),
	what string) bool {
	added := filepath.Join(copy, filepath.FromSlash(rel))
	pinned := ""
	if s.Manifest == nil {
		pinned = game854
	}
	line := func(sum string) string { return fmt.Sprintf("%s: %s (%s)", s.show(added), what, sum[:16]) }
	stale := func(haveErr error) bool {
		if haveErr != nil {
			return s.report(Missing, step, s.show(added)+": not there")
		}
		return s.report(Stale, step, s.show(added)+": an older one")
	}
	have, haveErr := os.ReadFile(added)
	if pinned != "" && haveErr == nil && digest(have) == pinned {
		return s.report(OK, step, line(pinned))
	}
	if pinned != "" && s.Check {
		return stale(haveErr)
	}
	src := filepath.Join(copy, filepath.FromSlash(source))
	data, err := os.ReadFile(src)
	if err != nil {
		if s.Check {
			return s.report(Missing, step, fmt.Sprintf("%s (the copy is incomplete)", s.show(src)))
		}
		return s.report(Failed, step, err.Error())
	}
	if digest(data) != s.untouched(source) {
		return s.report(Failed, step, fmt.Sprintf("%s is not the untouched build-854 file (docs/file_manifest.csv); "+
			"delete %s and start again (it is extracted anew)", s.show(src), copy))
	}
	want, err := build(data)
	if err != nil {
		return s.report(Failed, step, err.Error())
	}
	sum := digest(want)
	if haveErr == nil && bytes.Equal(have, want) {
		return s.report(OK, step, line(sum))
	}
	if s.Check {
		return stale(haveErr)
	}
	note := ""
	if pinned != "" && sum != pinned {
		// the files are deterministic on the build's inputs, so this would be a fault of this code: the file is
		// still written (the game loads it), and the line says so
		note = fmt.Sprintf("; not the reference file %s", pinned[:16])
	}
	tmp := added + ".partial"
	err = os.WriteFile(tmp, want, 0o644)
	if err == nil {
		err = os.Rename(tmp, added)
	}
	if err != nil {
		os.Remove(tmp)
		return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)", s.show(added), err))
	}
	why := "an older one"
	if haveErr != nil {
		why = "not there"
	}
	return s.report(Done, step, fmt.Sprintf("%s%s (was: %s)", line(sum), note, why))
}
