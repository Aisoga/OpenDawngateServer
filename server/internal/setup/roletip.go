package setup

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"dawngate/server/internal/setup/moviepatch"
	"dawngate/server/internal/setup/roletip"
)

// stepRoleVim installs the role-vim tooltip's files into a copy: game\Data\DG_RoleVim.package, our scripts (the
// carriers the match host sets and the text the HUD's class asks for; roletip.BuildPackage, no game input), in both
// copies, and in a player copy also game\Data\zz_RoleVim.snap, the class's settings saying "package 1"
// (moviepatch.RoleVimArchive). The two come together in one step: the class (in zz_CollectionItems.snap, whose own
// settings say "package 0") asks the game for the script only when the settings say the package is there, since the
// game asserts on a script name it doesn't know. The match host's copy needs the package to make the carriers. The
// scoreboard's power levels (client_ui/powerboard) go the same way: their scripts in the package, "power 1" in the
// settings. The package is written first, and the settings only when that worked.
func (s *Setup) stepRoleVim(step, copy string, client bool) bool {
	pkg, err := roletip.BuildPackage()
	if err != nil {
		return s.report(Failed, step, err.Error())
	}
	files := []fixedFile{{roletip.PackageRel, pkg}}
	what := "the role-vim tooltip's scripts"
	if client {
		files = append(files, fixedFile{moviepatch.RoleVimArchiveRel, moviepatch.RoleVimArchive()})
		what += " and settings"
	}
	return s.fixedFiles(step, copy, files, what)
}

// RoleVim runs only the role-vim tooltip step on one copy (the developers' setups call it through
// server/tools/roletip; client: a player copy, else a match host's): nil when its files are current or were written,
// ErrIncomplete otherwise (Bad says why).
func (s *Setup) RoleVim(step, copy string, client bool) error {
	s.stepRoleVim(step, copy, client)
	return s.result()
}

// fixedFile is a file of ours that is the same in every copy.
type fixedFile struct {
	rel  string
	data []byte
}

// fixedFiles writes the files that aren't byte for byte these, and reports them as one step.
func (s *Setup) fixedFiles(step, copy string, files []fixedFile, what string) bool {
	var names, missing, older []string
	for _, f := range files {
		names = append(names, filepath.Base(filepath.FromSlash(f.rel)))
		have, err := os.ReadFile(filepath.Join(copy, filepath.FromSlash(f.rel)))
		if err != nil {
			missing = append(missing, f.rel)
		} else if !bytes.Equal(have, f.data) {
			older = append(older, f.rel)
		}
	}
	line := fmt.Sprintf("%s: %s (%s)", s.show(filepath.Join(copy, "game", "Data")), what, strings.Join(names, ", "))
	if len(missing)+len(older) == 0 {
		return s.report(OK, step, line)
	}
	why := []string{}
	if len(missing) > 0 {
		why = append(why, "not there: "+strings.Join(missing, ", "))
	}
	if len(older) > 0 {
		why = append(why, "an older one: "+strings.Join(older, ", "))
	}
	if s.Check {
		st := Stale
		if len(missing) > 0 {
			st = Missing
		}
		return s.report(st, step, line+"; "+strings.Join(why, "; "))
	}
	for _, f := range files {
		added := filepath.Join(copy, filepath.FromSlash(f.rel))
		if have, err := os.ReadFile(added); err == nil && bytes.Equal(have, f.data) {
			continue
		}
		tmp := added + ".partial"
		err := os.WriteFile(tmp, f.data, 0o644)
		if err == nil {
			err = os.Rename(tmp, added)
		}
		if err != nil {
			os.Remove(tmp)
			return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)", s.show(added), err))
		}
	}
	return s.report(Done, step, fmt.Sprintf("%s (was: %s)", line, strings.Join(why, "; ")))
}
