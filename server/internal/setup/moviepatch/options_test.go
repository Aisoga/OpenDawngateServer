package moviepatch

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/testgame"
)

func TestOptionsTags(t *testing.T) {
	// DefineSprite 2000, DoABC "draggraboption", SymbolClass 2000 -> DragGrabOption, PlaceObject3 at depth 2000, no name
	sp := Options
	tags, err := tagsOf(sp.Tags, 0, len(sp.Tags))
	if err != nil || len(tags) != 4 || tags[3].end != len(sp.Tags) {
		t.Fatalf("options_tags.hex: %d tags, %v", len(tags), err)
	}
	for i, code := range []int{39, 82, 76, 70} {
		if tags[i].code != code {
			t.Errorf("tag %d: code %d, want %d", i, tags[i].code, code)
		}
	}
	if d := sp.Tags[tags[1].start:tags[1].end]; !bytes.HasPrefix(d, []byte("\x01\x00\x00\x00draggraboption\x00")) {
		t.Errorf("DoABC %x…: not lazy and named draggraboption", d[:16])
	}
	ps, err := pairs(sp.Tags, tags[2].start, tags[2].end)
	// the class, and the tab's own panel body (74) and header bar (77) bound to ours, so the layout can make more panels
	if err != nil || len(ps) != 3 || ps[0] != (pair{sp.CharID, sp.Class}) || ps[1] != (pair{74, "OptPanelBody"}) ||
		ps[2] != (pair{77, "OptPanelBar"}) {
		t.Errorf("SymbolClass %+v, %v: want %d -> %s, 74 -> OptPanelBody, 77 -> OptPanelBar", ps, err, sp.CharID, sp.Class)
	}
	// The game's save stores every root child whose String() contains "CheckBox" as a check box (Options.as
	// _StartSaveAndClose casts it to CheckBox): our own class must never match, the box it makes must.
	if strings.Contains(sp.Class, "CheckBox") {
		t.Errorf("the class %q would be saved as a check box", sp.Class)
	}
	abc := sp.Tags[tags[1].start:tags[1].end]
	for _, s := range []string{"OptionDragGrab", "Options_GameSetCheckBox", "^Options!0x5e70f001", "Options.GetGameSettings",
		// the frame rate limit's dropdown (FpsCapOption, compiled with the class): its three boxes, the tab's dropdown
		// and its label's line
		"FpsCapOption", "OptionFpsCapBit0", "OptionFpsCapBit1", "OptionFpsCapBit2", "GameSettings_OptionDropdown",
		"^Options!0x5e70f002",
		// the HUD scale's (HudScaleOption, the same OptionCodeDropdown): its boxes, rows and label's line
		"HudScaleOption", "OptionCodeDropdown", "OptionHudScaleBit0", "OptionHudScaleBit1", "OptionHudScaleBit2",
		"hudScaleMenu", "Auto", "150 %", "^Options!0x5e70f004",
		// the layout (OptionsLayout): the panels, the GRAPHICS tab's own pieces it copies, the RESET hooks
		"OptionsLayout", "OptPanelBody", "OptPanelBar", "displayModes", "refreshRates", "resetBtn", "buttonClick",
		"fpsLimitMenu", " fps"} {
		if !bytes.Contains(abc, []byte(s)) {
			t.Errorf("the class's ABC lacks %q", s)
		}
	}
	d := sp.Tags[tags[3].start:tags[3].end]
	if !bytes.Equal(d, cat([]byte{0x06, 0}, u16s(sp.Depth, sp.CharID), []byte{0})) {
		t.Errorf("PlaceObject3 %x: not character %d at depth %d without a name", d, sp.CharID, sp.Depth)
	}
	// the same splice as the picker's (whose bytes the Python twin pins); refused twice
	m := synth()
	withOurs := sp
	withOurs.Tags = []byte("OURTAGS")
	a, err1 := withOurs.PatchMovie(m)
	b, err2 := PatchMovie(m, []byte("OURTAGS"))
	if err1 != nil || err2 != nil || !bytes.Equal(a, b) {
		t.Errorf("the spec's patch differs from the picker's: %v, %v", err1, err2)
	}
	once, err := sp.PatchMovie(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sp.PatchMovie(once); err == nil || !strings.Contains(err.Error(), "drag scroll check box already") {
		t.Errorf("twice: %v", err)
	}
}

func TestPauseMenuTags(t *testing.T) {
	// DefineSprite 2000, DoABC "pausemenubutton", SymbolClass 2000 -> PauseMenuButton, PlaceObject3 at depth 2000
	p := PauseMenu.Parts[0]
	if len(PauseMenu.Parts) != 1 || p.Class != "PauseMenuButton" || p.CharID != 2000 || p.Depth != 2000 {
		t.Fatalf("PauseMenu: %+v", PauseMenu)
	}
	tags, err := tagsOf(p.Tags, 0, len(p.Tags))
	if err != nil || len(tags) != 4 || tags[3].end != len(p.Tags) {
		t.Fatalf("optionsmm_tags.hex: %d tags, %v", len(tags), err)
	}
	for i, code := range []int{39, 82, 76, 70} {
		if tags[i].code != code {
			t.Errorf("tag %d: code %d, want %d", i, tags[i].code, code)
		}
	}
	if d := p.Tags[tags[1].start:tags[1].end]; !bytes.HasPrefix(d, []byte("\x01\x00\x00\x00pausemenubutton\x00")) {
		t.Errorf("DoABC %x…: not lazy and named pausemenubutton", d[:16])
	}
	ps, err := pairs(p.Tags, tags[2].start, tags[2].end)
	if err != nil || len(ps) != 1 || ps[0] != (pair{p.CharID, p.Class}) {
		t.Errorf("SymbolClass %+v, %v: want %d -> %s", ps, err, p.CharID, p.Class)
	}
	abc := p.Tags[tags[1].start:tags[1].end]
	// the menu's own button symbol and layout, the patched game's action 6 through the menu's own native, the
	// spectator check, the label's line
	for _, s := range []string{"OptMM_TaskButton", "mcOptionMenu", "inGame", "outro", "optionsMM", "OptionsMM.Closed",
		"Global.IsPlayerSpectating", "buttonClick", "btnSurrender", "btnAbort", "^Options!0x5e70f003",
		// the panel's cut corner (PanelCorner, compiled with the class): in a match only, a mask on the frame
		"PanelCorner", "OptionsMM.InFrontEnd", "scale9Grid", "mask"} {
		if !bytes.Contains(abc, []byte(s)) {
			t.Errorf("the class's ABC lacks %q", s)
		}
	}
	d := p.Tags[tags[3].start:tags[3].end]
	if !bytes.Equal(d, cat([]byte{0x06, 0}, u16s(p.Depth, p.CharID), []byte{0})) {
		t.Errorf("PlaceObject3 %x: not character %d at depth %d without a name", d, p.CharID, p.Depth)
	}
	// the same splice as the picker's; refused twice
	m := synth()
	sp := PauseMenu.spec()
	if sp.What != PauseMenu.What || sp.MoviePath != PauseMenu.Path || sp.Class != p.Class || len(sp.More) != 0 {
		t.Errorf("the movie's spec: %+v", sp)
	}
	withOurs := sp
	withOurs.Tags = []byte("OURTAGS")
	a, err1 := withOurs.PatchMovie(m)
	b, err2 := PatchMovie(m, []byte("OURTAGS"))
	if err1 != nil || err2 != nil || !bytes.Equal(a, b) {
		t.Errorf("the movie's patch differs from the picker's: %v, %v", err1, err2)
	}
	once, err := sp.PatchMovie(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sp.PatchMovie(once); err == nil || !strings.Contains(err.Error(), "pause button already") {
		t.Errorf("twice: %v", err)
	}
}

// The Options archive holds both movies, the gameplay tab's first; an Options.snap without the menu's movie is
// refused.
func TestBuildOptionsAlso(t *testing.T) {
	tab, menu := synth(), synth()
	src := snap.Pack([]snap.File{{Name: Options.MoviePath, Data: tab}, {Name: PauseMenu.Path, Data: menu}})
	out, err := Options.Build(src)
	if err != nil {
		t.Fatal(err)
	}
	a, err := snap.Parse(out)
	if err != nil || len(a.Entries) != 2 || a.Entries[0].Name != Options.MoviePath || a.Entries[1].Name != PauseMenu.Path {
		t.Fatalf("the archive: %v, %+v", err, a)
	}
	want := make([][]byte, 2)
	want[0], _ = Options.PatchMovie(tab)
	want[1], _ = PauseMenu.spec().PatchMovie(menu)
	for i, e := range a.Entries {
		if got, err := a.Read(e); err != nil || !bytes.Equal(got, want[i]) {
			t.Errorf("%s: not the patched movie (%v)", e.Name, err)
		}
	}
	only := snap.Pack([]snap.File{{Name: Options.MoviePath, Data: tab}})
	if _, err := Options.Build(only); err == nil || !strings.Contains(err.Error(), "no "+PauseMenu.Path) {
		t.Errorf("without the menu's movie: %v", err)
	}
}

// The player's own Options.snap of build 854 (skipped without the game files).
func TestBuildOptions854(t *testing.T) {
	raw, err := os.ReadFile(testgame.Data(t, "Options.snap"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := Options.Build(raw)
	if err != nil {
		t.Fatal(err)
	}
	a, err := snap.Parse(out)
	if err != nil || len(a.Entries) != 2 || a.Entries[0].Name != Options.MoviePath || a.Entries[1].Name != PauseMenu.Path {
		t.Fatalf("the archive: %v, %+v", err, a)
	}
	movie, err := a.Read(a.Entries[0])
	if err != nil {
		t.Fatal(err)
	}
	s, err := scan(inflate(t, movie[8:]))
	if err != nil || !s.names["DragGrabOption"] || !s.names["Options_GameSettings_fla.MainTimeline"] ||
		!s.names["Options_GameSetCheckBox"] || !s.ids[2000] || !s.depths[2000] {
		t.Errorf("the patched movie: %v; %v", err, s.names)
	}
	menu, err := a.Read(a.Entries[1])
	if err != nil {
		t.Fatal(err)
	}
	s, err = scan(inflate(t, menu[8:]))
	if err != nil || !s.names["PauseMenuButton"] || !s.names["maxis.OptionsMM"] || !s.names["OptMM_TaskButton"] ||
		!s.ids[2000] || !s.depths[2000] {
		t.Errorf("the patched menu: %v; %v", err, s.names)
	}
	again, _ := Options.Build(raw)
	if !bytes.Equal(again, out) {
		t.Errorf("Build isn't deterministic")
	}
	if p := os.Getenv("DAWNGATE_OPTIONS_OUT"); p != "" { // for a byte-for-byte comparison with the Python twin
		if err := os.WriteFile(p, out, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
