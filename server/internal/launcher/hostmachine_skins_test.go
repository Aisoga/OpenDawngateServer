package launcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A host machine's ini: custom_skins is its own key (its setup builds its host copy's skins by it), while skins_free
// and serve_skins are the main server's: noted as such, never read, so a value only the main server would refuse
// doesn't stop a host machine. The removed skins_required gets its own note.
func TestHostMachineSkinKeys(t *testing.T) {
	cfg := Config{RoleKey: RoleHostMachine, CustomSkinsKey: "on", SkinsFreeKey: "all", SkinsRequiredKey: "on",
		ServeSkinsKey: "on", "signup": "open", "colour": "blue"}
	notes := strings.Join(hostMachineKeyNotes(cfg, "Start-Server.ini"), "\n")
	if strings.Contains(notes, CustomSkinsKey+", ") || strings.Contains(notes, CustomSkinsKey+": ") ||
		strings.Contains(notes, `"`+CustomSkinsKey+`"`) || strings.Contains(notes, "options ("+CustomSkinsKey) {
		t.Errorf("custom_skins noted:\n%s", notes)
	}
	for _, want := range []string{`unknown option "colour" (ignored)`, "a host machine doesn't use a main server's options (signup; ignored)",
		"the main server decides these for every game, also the ones that run here (ignored on a host machine; its custom_skins is read)"} {
		if !strings.Contains(notes, want) {
			t.Errorf("no note %q:\n%s", want, notes)
		}
	}
	for _, k := range []string{SkinsFreeKey, ServeSkinsKey} {
		if !strings.Contains(notes, k) || strings.Contains(notes, "options ("+k) {
			t.Errorf("%s not noted as the main server's skin key:\n%s", k, notes)
		}
	}
	// skins_required is gone: one note of its own, not among the main server's keys
	if want := "Start-Server.ini: skins_required is gone and ignored: a player whose game lacks a custom skin now plays and " +
		"is shown the shaper's default skin instead (delete the line)"; strings.Count(notes, "skins_required") != 1 ||
		!strings.Contains(notes, want) {
		t.Errorf("skins_required's note:\n%s", notes)
	}
	if n := hostMachineKeyNotes(Config{RoleKey: RoleHostMachine, CustomSkinsKey: "off"}, "x"); len(n) != 0 {
		t.Errorf("custom_skins alone: %v", n)
	}

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "skins"), 0o755); err != nil {
		t.Fatal(err)
	}
	// the ini --new-host-machine writes carries custom_skins, and its start notes nothing about it
	ini := filepath.Join(dir, "host.ini")
	if err := os.WriteFile(ini, []byte(hostMachineConfigText("main.example:42128", strings.Repeat("ab", 32), "na1", strings.Repeat("cd", 32))), 0o600); err != nil {
		t.Fatal(err)
	}
	tmpl, err := ReadConfig(ini)
	if err != nil || tmpl[CustomSkinsKey] != "on" {
		t.Fatalf("the template: %v %v", tmpl[CustomSkinsKey], err)
	}
	if n := hostMachineKeyNotes(tmpl, ini); len(n) != 0 {
		t.Errorf("the template's notes: %v", n)
	}
	bad := Config{SkinsFreeKey: "!!"} // a value the main server refuses
	if _, sel, err := HostMachineSkinSetup(bad, dir); err != nil || sel == nil {
		t.Errorf("a host machine read the main server's keys: %v %v", sel, err)
	}
	if _, _, err := ServerSkinSetup(bad, dir); err == nil {
		t.Error("the main server took them")
	}
	if d, sel, err := HostMachineSkinSetup(Config{CustomSkinsKey: "off"}, dir); err != nil || sel != nil || d != "" {
		t.Errorf("custom_skins = off: %q %v %v", d, sel, err)
	}
	if _, _, err := HostMachineSkinSetup(Config{CustomSkinsKey: "Bad Name!"}, dir); err == nil {
		t.Error("a bad custom_skins taken")
	}
}
