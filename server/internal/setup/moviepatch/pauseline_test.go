package moviepatch

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	"dawngate/server/internal/setup/localepatch"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/testgame"
)

func TestPauseLineTags(t *testing.T) {
	// DefineSprite 2000, DoABC "pauseline", SymbolClass 2000 -> PauseLine, PlaceObject3 at depth 2000, no name
	sp := PauseLine
	tags, err := tagsOf(sp.Tags, 0, len(sp.Tags))
	if err != nil || len(tags) != 4 || tags[3].end != len(sp.Tags) {
		t.Fatalf("pauseline_tags.hex: %d tags, %v", len(tags), err)
	}
	for i, code := range []int{39, 82, 76, 70} {
		if tags[i].code != code {
			t.Errorf("tag %d: code %d, want %d", i, tags[i].code, code)
		}
	}
	if d := sp.Tags[tags[1].start:tags[1].end]; !bytes.HasPrefix(d, []byte("\x01\x00\x00\x00pauseline\x00")) {
		t.Errorf("DoABC %x…: not lazy and named pauseline", d[:16])
	}
	ps, err := pairs(sp.Tags, tags[2].start, tags[2].end)
	if err != nil || len(ps) != 1 || ps[0] != (pair{sp.CharID, sp.Class}) {
		t.Errorf("SymbolClass %+v, %v: want %d -> %s", ps, err, sp.CharID, sp.Class)
	}
	abc := sp.Tags[tags[1].start:tags[1].end]
	// the name and method the exe calls (exepatch's pauseLineName, "Show"), the game's header font, the four lines'
	// keys and their English fallbacks (= localepatch's lines)
	want := []string{"dgPauseLine", "Show", "getChildByName", "$Header", "Global.ForceTranslateString",
		"Global.ForceTranslateStringReplace"}
	for k := uint32(0x5E70E030); k <= 0x5E70E033; k++ {
		want = append(want, fmt.Sprintf("^LabsAlerts!0x%08x", k), localepatch.LabsAlertsLines[k])
	}
	for _, s := range want {
		if !bytes.Contains(abc, []byte(s)) {
			t.Errorf("the class's ABC lacks %q", s)
		}
	}
	// only a text field: no socket, no UI channel, no chat (the rule for our classes inside a match)
	for _, s := range []string{"Socket", "ServerChannel", "dgchannel.json", "ChatManager", "URLLoader"} {
		if bytes.Contains(abc, []byte(s)) {
			t.Errorf("the class's ABC holds %q", s)
		}
	}
	d := sp.Tags[tags[3].start:tags[3].end]
	if !bytes.Equal(d, cat([]byte{0x06, 0}, u16s(sp.Depth, sp.CharID), []byte{0})) {
		t.Errorf("PlaceObject3 %x: not character %d at depth %d without a name", d, sp.CharID, sp.Depth)
	}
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
	if _, err := sp.PatchMovie(once); err == nil || !strings.Contains(err.Error(), "paused line already") {
		t.Errorf("twice: %v", err)
	}
}

// The player's own HUD.snap of build 854 (skipped without the game files).
func TestBuildPauseLine854(t *testing.T) {
	raw, err := os.ReadFile(testgame.Data(t, "HUD.snap"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := PauseLine.Build(raw)
	if err != nil {
		t.Fatal(err)
	}
	a, err := snap.Parse(out)
	if err != nil || len(a.Entries) != 1 || a.Entries[0].Name != PauseLine.MoviePath {
		t.Fatalf("the archive: %v, %+v", err, a)
	}
	movie, err := a.Read(a.Entries[0])
	if err != nil {
		t.Fatal(err)
	}
	s, err := scan(inflate(t, movie[8:]))
	if err != nil || !s.names["PauseLine"] || !s.names["maxis.HUDMessages"] || !s.ids[2000] || !s.depths[2000] {
		t.Errorf("the patched movie: %v; %v", err, s.names)
	}
	again, _ := PauseLine.Build(raw)
	if !bytes.Equal(again, out) {
		t.Errorf("Build isn't deterministic")
	}
	if p := os.Getenv("DAWNGATE_PAUSELINE_OUT"); p != "" { // for a byte-for-byte comparison with the Python twin
		if err := os.WriteFile(p, out, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
