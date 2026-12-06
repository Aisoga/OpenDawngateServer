package dgserver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/setup/skinset"
)

// SKINDIST2: --skins offers the skins the match-host copy's record names, in its order (a package the setup left out
// isn't offered, even if the folder holds it), notes a recorded skin whose package left the folder, and without a
// record or a host copy every package of the folder (the developers' copies set up before the record); a broken
// record stops the start.
func TestServerSkinsRecord(t *testing.T) {
	c, err := content.Build(filepath.Join(golden.Dir(), "assetdata"))
	if err != nil {
		t.Fatal(err)
	}
	key, room := "", -1
	for _, sh := range c.Shapers { // the shaper with the most room for custom skins
		n := 1
		for _, it := range c.Items {
			if it.ItemType == content.ItemShaperSkin && it.Shaper == sh.Name {
				n++
			}
		}
		if k := strings.ToLower(strings.TrimPrefix(sh.Name, "PC_")); 5-n > room && k != "" && skinset.ValidName(k+"_a") {
			key, room = k, 5-n
		}
	}
	if room < 3 {
		t.Skipf("no shaper with room for three custom skins (%d)", room)
	}
	dir := t.TempDir()
	for _, n := range []string{"_a", "_b", "_c"} {
		if err := os.MkdirAll(filepath.Join(dir, key+n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	host := filepath.Join(t.TempDir(), "Dawngate")
	if err := os.MkdirAll(filepath.Join(host, "game"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(host, "game", "Dawngate.exe"), []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	offered := func(gms string) (string, string) {
		t.Helper()
		list, _, note, err := serverSkins(dir, gms, c)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, s := range list {
			names = append(names, strings.TrimPrefix(s.Name, key))
		}
		return strings.Join(names, ","), note
	}
	if got, note := offered(host); got != "_a,_b,_c" || !strings.Contains(note, "no record") {
		t.Errorf("no record: %s (%s)", got, note)
	}
	if got, note := offered(""); got != "_a,_b,_c" || !strings.Contains(note, "no host copy") {
		t.Errorf("no host copy: %s (%s)", got, note)
	}
	v := strings.Repeat("a", 64)
	rec := skinset.Set{Skins: []skinset.Skin{{Name: key + "_c", Version: v}, {Name: key + "_a", Version: v}, {Name: key + "_gone", Version: v}}}
	if err := skinset.WriteCopy(host, rec); err != nil {
		t.Fatal(err)
	}
	if got, note := offered(host); got != "_c,_a" || !strings.Contains(note, "the host copy's skins") || !strings.Contains(note, key+"_gone") {
		t.Errorf("the record: %s (%s)", got, note)
	}
	if err := skinset.WriteCopy(host, skinset.Set{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := offered(host); got != "" {
		t.Errorf("an empty record: %s", got)
	}
	if err := os.WriteFile(skinset.RecordPath(host), []byte("format 9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := serverSkins(dir, host, c); err == nil {
		t.Error("a broken record taken")
	}
}
