package setup

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/archive"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/testgame"
)

// mapSetFixture is a player copy with the game's inputs of the map builds, a maps folder with the fixture maps names
// (copied from the repository's test maps) and the copy's manifest (the inputs plus extra shipped files: path → bytes).
func mapSetFixture(t *testing.T, game bool, names []string, shipped map[string][]byte) (copyDir, maps string, m *archive.Manifest) {
	t.Helper()
	copyDir = t.TempDir()
	var files []archive.File
	put := func(rel string, b []byte) {
		p := filepath.Join(copyDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, archive.File{Path: archive.Top + "/" + rel, Size: int64(len(b)), SHA256: digest(b)})
	}
	if game {
		for _, rel := range append(append([]string{}, mapc.Sources...), "game/Data/anshavar2.snap") {
			b, err := os.ReadFile(filepath.Join(testgame.Dir(t), filepath.FromSlash(rel)))
			if err != nil {
				t.Fatal(err)
			}
			put(rel, b)
		}
	}
	for rel, b := range shipped {
		put(rel, b)
	}
	maps = t.TempDir()
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(repoMaps, n, mapc.FileName))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(maps, n), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(maps, n, mapc.FileName), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return copyDir, maps, archive.NewManifest(files)
}

// TestMapSetSwitch (LAUNCH2a): two servers' sets in turn on one copy. A map switched off has its archive removed, one
// switched on is built and kept; the record names the set (and its server); a name the folder lacks is SKIPPED; the
// set's names match in any case. Only the setup's own archives go: a shipped archive, the release's own (even when a
// record names them), an archive no package or record names, and the maps folder's package folders stay. A nil set
// afterwards builds every package and removes nothing (the flow without the launcher), and --check sees a switch as
// stale.
func TestMapSetSwitch(t *testing.T) {
	shippedZZ := []byte("a shipped archive named like ours")
	copyDir, maps, m := mapSetFixture(t, true, []string{"CM_Ring", "CM_Grove"},
		map[string][]byte{"game/Data/zz_Shipped.snap": shippedZZ})
	data := filepath.Join(copyDir, "game", "Data")
	keep := map[string][]byte{"zz_BotProfiles.snap": []byte("the release's"), "zz_Stray.snap": []byte("nobody's")}
	for n, b := range keep {
		if err := os.WriteFile(filepath.Join(data, n), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	keep["zz_Shipped.snap"] = shippedZZ
	ring, grove := filepath.Join(data, "zz_CM_Ring.snap"), filepath.Join(data, "zz_CM_Grove.snap")
	run := func(check bool, set *MapSelection) *Setup {
		s := &Setup{Out: &bytes.Buffer{}, Manifest: m, Check: check, Maps: maps, MapSet: set}
		s.stepFolderMaps("client", copyDir)
		return s
	}
	line := func(s *Setup, step string) Line {
		for _, l := range s.Lines() {
			if l.Step == step {
				return l
			}
		}
		return Line{}
	}
	record := func() string {
		r, ok, err := ReadMapsRecord(copyDir)
		if err != nil || !ok {
			return fmt.Sprintf("none (%v)", err)
		}
		var parts []string
		for _, x := range r.Maps {
			parts = append(parts, x.Name+"="+x.Archive)
		}
		return r.Server + ": " + strings.Join(parts, ",")
	}
	// server X: the ring alone, a name the folder lacks
	s := run(false, &MapSelection{Names: []string{"cm_ring", "CM_Gone"}, Server: "x.example"})
	if s.Failed() || !isFile(ring) || isFile(grove) || record() != "x.example: CM_Ring=zz_CM_Ring.snap" {
		t.Fatalf("server X: ring %v grove %v record %s\n%v", isFile(ring), isFile(grove), record(), s.Lines())
	}
	if l := line(s, "client CM_Gone"); l.Status != Skipped || !strings.Contains(l.Detail, "no package of that name") {
		t.Errorf("CM_Gone: %v", l)
	}
	if l := line(s, "client map slots"); l.Status != OK || !strings.Contains(l.Detail, "1 map(s) switched on for x.example") {
		t.Errorf("slots: %v", l)
	}
	// server Y: the grove alone: the ring's archive removed
	s = run(false, &MapSelection{Names: []string{"CM_Grove"}, Server: "y.example"})
	if s.Failed() || isFile(ring) || !isFile(grove) || record() != "y.example: CM_Grove=zz_CM_Grove.snap" {
		t.Fatalf("server Y: ring %v grove %v record %s\n%v", isFile(ring), isFile(grove), record(), s.Lines())
	}
	if l := line(s, "client CM_Ring"); l.Status != Done || !strings.Contains(l.Detail, "removed (switched off for y.example)") {
		t.Errorf("the ring's removal: %v", l)
	}
	// --check with server X's set again: stale (the ring missing, the grove there but off)
	if s := run(true, &MapSelection{Names: []string{"CM_Ring"}, Server: "x.example"}); !s.Failed() && len(s.Bad()) == 0 {
		t.Errorf("--check of another set: %v", s.Lines())
	} else if l := line(s, "client CM_Grove"); l.Status != Stale {
		t.Errorf("--check, the grove: %v", l)
	}
	// server Y again: everything current
	s = run(false, &MapSelection{Names: []string{"CM_Grove"}, Server: "y.example"})
	if len(s.Bad()) != 0 || line(s, "client CM_Grove").Status != OK || line(s, "client maps record").Status != OK ||
		line(s, "client CM_Ring").Detail != "switched off for y.example (not in the copy)" {
		t.Errorf("current: %v", s.Lines())
	}
	// an empty set: no folder map; then both
	run(false, &MapSelection{})
	if isFile(ring) || isFile(grove) || record() != ": " {
		t.Errorf("an empty set: ring %v grove %v record %q", isFile(ring), isFile(grove), record())
	}
	run(false, &MapSelection{Names: []string{"CM_GROVE", "cm_ring"}})
	if !isFile(ring) || !isFile(grove) || record() != ": CM_Grove=zz_CM_Grove.snap,CM_Ring=zz_CM_Ring.snap" {
		t.Errorf("both: record %q", record())
	}
	// a record that names the release's archive and a shipped one: neither is removed (nor the stray no record names)
	rec := MapsRecord{Maps: []RecordedMap{{"CM_Ring", "zz_CM_Ring.snap"}, {"Bots", "zz_BotProfiles.snap"},
		{"Shipped", "zz_Shipped.snap"}}}
	if err := os.WriteFile(MapsRecordPath(copyDir), rec.Text(), 0o644); err != nil {
		t.Fatal(err)
	}
	s = run(false, &MapSelection{Names: []string{"CM_Grove"}})
	if isFile(ring) || !isFile(grove) {
		t.Errorf("after the odd record: ring %v grove %v\n%v", isFile(ring), isFile(grove), s.Lines())
	}
	for n, b := range keep {
		if got, err := os.ReadFile(filepath.Join(data, n)); err != nil || !bytes.Equal(got, b) {
			t.Errorf("%s: %v (removed or changed)", n, err)
		}
	}
	// the maps folder's packages are untouched
	for _, n := range []string{"CM_Ring", "CM_Grove"} {
		if !isFile(filepath.Join(maps, n, mapc.FileName)) {
			t.Errorf("the package %s is gone", n)
		}
	}
	// without a set: every package built, nothing removed, the record as it was
	before, _ := os.ReadFile(MapsRecordPath(copyDir))
	s = run(false, nil)
	after, _ := os.ReadFile(MapsRecordPath(copyDir))
	if s.Failed() || !isFile(ring) || !isFile(grove) || !bytes.Equal(before, after) || line(s, "client map slots").Step != "" ||
		line(s, "client maps record").Step != "" {
		t.Errorf("no set: %v", s.Lines())
	}
}

// TestMapSetSlots (LAUNCH2a): a set that doesn't fit the game's 128 archive slots (2 kept free) is refused with a
// line that names the numbers; nothing is built or removed, and the record stays. The setup's own map archives don't
// count against the room (they are rebuilt or removed); every other *.snap does, and the release's own archives count
// before they are written. MapRoom gives the same numbers.
func TestMapSetSlots(t *testing.T) {
	shipped := map[string][]byte{}
	for i := 0; i < 100; i++ { // the build's archives: 100 here
		shipped[fmt.Sprintf("game/Data/Pack%03d.snap", i)] = []byte{byte(i)}
	}
	copyDir, maps, m := mapSetFixture(t, false, []string{"CM_Ring", "CM_Grove"}, shipped)
	data := filepath.Join(copyDir, "game", "Data")
	// 100 shipped + 16 release + 9 others = 125: room for 1
	for i := 0; i < 9; i++ {
		if err := os.WriteFile(filepath.Join(data, fmt.Sprintf("Other%d.snap", i)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old := filepath.Join(data, "zz_CM_Ring.snap") // an archive of ours from an earlier setup: doesn't count
	if err := os.WriteFile(old, []byte("an older ring"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := MapsRecord{Server: "x.example", Maps: []RecordedMap{{"CM_Ring", "zz_CM_Ring.snap"}}}
	if err := os.WriteFile(MapsRecordPath(copyDir), rec.Text(), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Setup{Out: &bytes.Buffer{}, Manifest: m, Maps: maps}
	if base, room := s.MapRoom(copyDir); base != 125 || room != 1 {
		t.Errorf("MapRoom = %d, %d; want 125, 1", base, room)
	}
	s.MapSet = &MapSelection{Names: []string{"CM_Ring", "CM_Grove"}, Server: "y.example"}
	s.stepFolderMaps("client", copyDir)
	l := s.Lines()
	want := "2 maps are switched on for y.example, but your game has room for 1: switch 1 off (the game holds 128 " +
		"archives at most; 125 are its own and this release's, 2 stay free for the game's downloads)"
	if len(l) != 1 || l[0].Status != Failed || l[0].Step != "client map slots" || l[0].Detail != want {
		t.Fatalf("the refusal: %v\nwant %s", l, want)
	}
	if b, err := os.ReadFile(old); err != nil || string(b) != "an older ring" {
		t.Errorf("the ring's archive: %q, %v", b, err)
	}
	if r, ok, err := ReadMapsRecord(copyDir); !ok || err != nil || r.Server != "x.example" {
		t.Errorf("the record: %+v %v %v", r, ok, err)
	}
	// one map fits (the refusal's line names none then)
	s = &Setup{Out: &bytes.Buffer{}, Manifest: m, Maps: maps, MapSet: &MapSelection{Names: []string{"CM_Grove"}}, Check: true}
	s.stepFolderMaps("client", copyDir)
	if l := s.Lines(); len(l) == 0 || l[0].Step != "client map slots" || l[0].Status != OK ||
		l[0].Detail != "1 map(s) switched on, room for 1 (126 of 128 archives in use, 2 kept free)" {
		t.Errorf("one map: %v", l)
	}
}

// TestParseMapsRecord: the record's text reads back; anything but its lines is refused (a record that names a path,
// a file not of mapc's form, a name twice).
func TestParseMapsRecord(t *testing.T) {
	r := MapsRecord{Server: "a.example:42127", Maps: []RecordedMap{{"CM_Ring", "zz_CM_Ring.snap"}, {"cm_x", "zz_cm_x.snap"}}}
	back, err := ParseMapsRecord(r.Text())
	if err != nil || back.Server != r.Server || len(back.Maps) != 2 || back.Maps[1] != r.Maps[1] {
		t.Errorf("round trip: %+v, %v", back, err)
	}
	for _, bad := range []string{"", "map A zz_A.snap\n", "format 2\n", "format 1\nmap A ..\\x.snap\n",
		"format 1\nmap A zz_A.snap\nmap B zz_a.snap\n", "format 1\nmap A Alpha.snap\n", "format 1\nmap A\n",
		"format 1\nmap A zz_A.snap.txt\n", "format 1\nskin a b\n", "format 1\nserver a\nserver b\n"} {
		if _, err := ParseMapsRecord([]byte(bad)); err == nil {
			t.Errorf("%q read", bad)
		}
	}
}
