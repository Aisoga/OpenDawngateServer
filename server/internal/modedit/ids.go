package modedit

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"dawngate/server/internal/moddist"
	"dawngate/server/internal/pkgdist"
	"dawngate/server/internal/setup/modc"
)

// validID says whether id may name a mod's folder: the format's rule, and no Windows device (con, nul, com1), which
// the rule lets through and no folder can be called. Every call checks it before it makes a path.
func validID(id string) bool { return moddist.ValidID(id) && !pkgdist.DeviceName(id) }

// checkedID is a call's {id}, or the refusal.
func checkedID(id string) (string, error) {
	if !validID(id) {
		return "", refuse(400, "id", "There is no mod of this name.")
	}
	return id, nil
}

// checkTitle is a mod's title without the space around it, or why it can't be one (the format's rule mod.text).
func checkTitle(t string) (string, error) {
	t = strings.TrimSpace(t)
	n := utf8.RuneCountInString(t)
	switch {
	case n == 0:
		return "", refuse(400, "title", "Give the mod a name.")
	case n > modc.MaxTitle:
		return "", refuse(400, "title", "The name is too long: at most %d characters.", modc.MaxTitle)
	case !utf8.ValidString(t) || strings.ContainsFunc(t, func(r rune) bool { return r < 0x20 || (r >= 0x7F && r < 0xA0) }):
		return "", refuse(400, "title", "The name holds a character that can't be shown.")
	}
	return t, nil
}

// umlauts are written with their usual letters.
var umlauts = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss")

// slug is a title's letters and digits in lower case with _ between its words ("" when it has none of a-z, 0-9).
func slug(title string) string {
	var b strings.Builder
	gap := false
	for _, r := range umlauts.Replace(strings.ToLower(title)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			if gap && b.Len() > 0 {
				b.WriteByte('_')
			}
			gap = false
			b.WriteRune(r)
		case r != '\'' && r != '\u2019': // "Marc's" is marcs
			gap = true
		}
	}
	return b.String()
}

// taken are the ids a new mod can't have, in lower case: the folders of the mods folder, the mods the last server
// offered (its delivery would find the folder taken), the drafts, and the words Start-Server.ini's custom_mods knows.
func (s *Server) taken() map[string]bool {
	t := map[string]bool{"all": true, "none": true}
	ents, _ := os.ReadDir(s.c.Mods)
	for _, e := range ents {
		t[strings.ToLower(e.Name())] = true
	}
	if l, ok := moddist.ReadServer(s.c.Mods); ok {
		for _, m := range l.Mods {
			t[m.ID] = true
		}
	}
	for _, d := range s.drafts() {
		t[d.ID] = true
	}
	return t
}

// freeID is the first of base, base_2, base_3, ... that is a valid id nothing has. It keeps at least the first keep
// bytes of base ("": there is none).
func freeID(base string, keep int, taken map[string]bool) string {
	for n := 1; n < 1000; n++ {
		tail := ""
		if n > 1 {
			tail = "_" + strconv.Itoa(n)
		}
		head := base
		if room := modc.MaxIDLen - len(tail); len(head) > room {
			if room < keep {
				return ""
			}
			head = strings.TrimRight(head[:room], "_")
		}
		if id := head + tail; len(head) >= keep && validID(id) && !taken[id] {
			return id
		}
	}
	return ""
}

// newID is a new mod's id, made from its title.
func newID(title string, taken map[string]bool) string {
	s := slug(title)
	for _, base := range []string{s, strings.ReplaceAll(s, "_", ""), "my_" + s} { // "_mod_" and "mod_" are the format's own
		if s != "" && len(base) >= modc.MinIDLen {
			if id := freeID(base, modc.MinIDLen, taken); id != "" {
				return id
			}
		}
	}
	return freeID("mymod", 2, taken)
}

// copyID is a copy's id: one that sorts after the original's. When two mods can't be in one game together (their maps
// have one name, an id they would share), the setup keeps the one that sorts first (modc.BuildSet), and a copy must
// never push the mod it was made from out of the player's game.
func copyID(original, title string, taken map[string]bool) string {
	s := slug(title)
	if s == "" {
		s = "copy"
	}
	for _, t := range []string{s, strings.ReplaceAll(s, "_", "")} { // <original>_mod_x would hold _mod_
		if id := freeID(original+"_"+t, len(original)+1, taken); id > original {
			return id
		}
	}
	// no room behind the original's id: its first characters with one of them raised
	const chars = "0123456789_abcdefghijklmnopqrstuvwxyz" // in the order names sort
	for i := min(len(original), modc.MaxIDLen-4) - 1; i >= 0; i-- {
		for k := strings.IndexByte(chars, original[i]) + 1; k < len(chars); k++ {
			head := original[:i] + chars[k:k+1]
			if id := freeID(head+"_2", len(head), taken); id > original {
				return id
			}
		}
	}
	return ""
}

func (s *Server) modDir(id string) string { return filepath.Join(s.c.Mods, id) }
