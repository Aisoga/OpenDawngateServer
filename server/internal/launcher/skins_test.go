package launcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/skinset"
)

// SKINDIST2: Start-Server.ini's custom_skins and skins_free. on (or empty, a file of an earlier release) is every
// package of the skins folder beside the programs by name, a list its packages in its order, off no folder (the setup
// removes the skins); bad values stop the start. The player's set (Start-Client, This PC) is skinset.ForPlayer's.
func TestServerSkinSetup(t *testing.T) {
	exe := t.TempDir()
	for _, n := range []string{"kindra_b", "kindra_a"} {
		if err := os.MkdirAll(filepath.Join(SkinsDir(exe), n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	base := func(dirs []string) string {
		var out []string
		for _, d := range dirs {
			out = append(out, filepath.Base(d))
		}
		return strings.Join(out, ",")
	}
	for _, tc := range []struct{ value, want string }{{"", "kindra_a,kindra_b"}, {"on", "kindra_a,kindra_b"},
		{"kindra_b, kindra_a", "kindra_b,kindra_a"}, {"kindra_a", "kindra_a"}} {
		dir, sel, err := ServerSkinSetup(Config{CustomSkinsKey: tc.value}, exe)
		if err != nil || dir != SkinsDir(exe) || sel == nil || base(sel.Dirs) != tc.want {
			t.Errorf("custom_skins = %s: %q %+v %v", tc.value, dir, sel, err)
		}
	}
	if dir, sel, err := ServerSkinSetup(Config{CustomSkinsKey: "off"}, exe); dir != "" || sel != nil || err != nil {
		t.Errorf("off: %q %+v %v", dir, sel, err)
	}
	for _, cfg := range []Config{{CustomSkinsKey: "kindra_a,,"}, {CustomSkinsKey: "kindra-a"}, {SkinsFreeKey: "Kindra A"}, {SkinsRequiredKey: "yes"}} {
		if _, _, err := ServerSkinSetup(cfg, exe); err == nil {
			t.Errorf("%v taken", cfg)
		}
	}
	dir, sel, err := PlayerSkinSetup(exe)
	if err != nil || dir != SkinsDir(exe) || base(sel.Dirs) != "kindra_a,kindra_b" {
		t.Errorf("the player's set: %q %+v %v", dir, sel, err)
	}
	s := &setup.Setup{}
	setupSkins(s, dir, sel)
	if s.Skins != dir || s.SkinSet != sel {
		t.Error("setupSkins")
	}
}

// dgserver's flags from the host copy's record: none without skins (off, or nothing built), --skins with them;
// skins_free all, or its names the record holds (another name is a note, not a stop).
func TestSkinsFlags(t *testing.T) {
	v := strings.Repeat("a", 64)
	rec := skinset.Set{Skins: []skinset.Skin{{Name: "kindra_b", Version: v}, {Name: "kindra_a", Version: v}}}
	for _, tc := range []struct {
		name, free, dir, required string
		rec                       skinset.Set
		flags, line               string
	}{
		{name: "off", rec: rec, flags: "", line: "off"},
		{name: "none built", dir: "skins", flags: "", line: "none"},
		{name: "admins", dir: "skins", rec: rec, flags: "--skins=skins", line: "2 offered (kindra_b, kindra_a); owned by admins"},
		{name: "all", dir: "skins", free: "all", rec: rec, flags: "--skins=skins --skins-free=all", line: "free for everyone"},
		{name: "names", dir: "skins", free: "kindra_a, kindra_x", rec: rec, flags: "--skins=skins --skins-free=kindra_a",
			line: "free for everyone: kindra_a|note: skins_free names kindra_x"},
		// the skin guard's skins_required
		{name: "required", dir: "skins", required: "on", rec: rec, flags: "--skins=skins --skins-required=on",
			line: "; required: a player whose copy lacks one can't join or queue (skins_required = on)"},
		{name: "required off", dir: "skins", required: "off", rec: rec, flags: "--skins=skins", line: "owned by admins"},
		{name: "required without skins", dir: "skins", required: "on", flags: "", line: "none"},
	} {
		f, lines := SkinsFlags(Config{SkinsFreeKey: tc.free, SkinsRequiredKey: tc.required}, tc.dir, tc.rec)
		got := strings.Join(lines, "|")
		if strings.Join(f, " ") != tc.flags || !strings.Contains(got, tc.line) {
			t.Errorf("%s: %v %q", tc.name, f, got)
		}
	}
}

// This PC passes --skins for the skins its host copy holds after the setup (and skins_free of the folder's
// Start-Server.ini among them); with local trust its player owns every one anyway.
func TestThisPCSkinsFlags(t *testing.T) {
	l := setup.Layout{Root: t.TempDir()}
	bm := &Bookmarks{}
	pc := newThisPC(IO{}, l, "127.0.0.1", "host", Config{SkinsFreeKey: "kindra_a"}, bm, true, true)
	if f := strings.Join(pc.flags(), " "); strings.Contains(f, "--skins") {
		t.Errorf("before a setup: %s", f)
	}
	pc.skinsDir = filepath.Join("release", "skins")
	pc.skins = skinset.Set{Skins: []skinset.Skin{{Name: "kindra_a", Version: strings.Repeat("a", 64)}}}
	f := strings.Join(pc.flags(), " ")
	if !strings.Contains(f, "--skins="+pc.skinsDir+" --skins-free=kindra_a") || !strings.Contains(f, "--local-trust") {
		t.Errorf("with skins: %s", f)
	}
}
