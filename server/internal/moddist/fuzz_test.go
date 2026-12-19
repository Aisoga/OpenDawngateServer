package moddist

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"dawngate/server/internal/setup/modc"
)

// The delivery's readers on any bytes (R7, as SKINSEC's): what a server sends reaches them on every player's machine
// before anything else does. A longer local run:
// go test -run=^$ -fuzz=^FuzzUnpack$ -fuzztime=5m ./internal/moddist

// FuzzUnpack: a bundle through Unpack and, when it unpacks, the mod compiler's checks (modc.Check, as the verifier
// runs them first). Nothing may be written outside the mod's folder. Seeds: the good fixtures' bundles, one with a
// card.
func FuzzUnpack(f *testing.F) {
	tmp, _ := os.MkdirTemp("", "dgmodfuzz-")
	defer os.RemoveAll(tmp)
	for _, id := range []string{"tm_rules", "tm_ranks", "tm_maps"} {
		p, err := FolderPackage(filepath.Join(fixtures(), id), id)
		if err != nil {
			f.Fatal(err)
		}
		var b bytes.Buffer
		p.WriteTo(&b)
		f.Add(b.Bytes())
	}
	f.Add(fakeBundle(Magic, 1, [2]string{"mod.json", `{"format": 1, "id": "tm_fuzz", "title": "F"}`},
		[2]string{"card.png", string(cardPNG(64, 64))}))
	lim := DefaultLimits()
	lim.Total, lim.File = 4<<20, 4<<20 // keep an input's writes small; the bounds' own tests are TestUnpackRefuses'
	f.Fuzz(func(t *testing.T, b []byte) {
		// a folder of its own removed without retries (t.TempDir's cleanup waits out files another program, a virus
		// scanner, holds open on Windows, which stalled every worker here)
		root, err := os.MkdirTemp(tmp, "in-")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(root)
		dir := filepath.Join(root, "mods", "tm_fuzz")
		os.MkdirAll(filepath.Dir(dir), 0o755)
		u, err := Unpack(bytes.NewReader(b), dir, lim)
		filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
			if err == nil && p != root && p != filepath.Dir(dir) && p != dir && !strings.HasPrefix(p, dir+string(filepath.Separator)) {
				t.Fatalf("wrote %s outside the mod's folder", p)
			}
			return nil
		})
		if err != nil {
			return
		}
		for _, n := range u.Files {
			if CheckName(n) != nil {
				t.Fatalf("unpacked a name the rule refuses: %q", n)
			}
		}
		modc.Check(dir)
	})
}

// FuzzCheckUnpacked (MOD6FIX R3): the verifier's first step, modc.Check (with the bundled maps' and skins' own
// checks), on every folder Unpack makes from the input, the folder named as its mod.json's id (as the delivery names
// it) so the checks get past the id. Nothing may panic. Seeds: the fixtures' bundles, one with a card. A run:
// go test -run=^$ -fuzz=^FuzzCheckUnpacked$ -fuzztime=30s -fuzzminimizetime=100x ./internal/moddist
func FuzzCheckUnpacked(f *testing.F) {
	tmp, _ := os.MkdirTemp("", "dgmodcheck-")
	defer os.RemoveAll(tmp)
	for _, id := range []string{"tm_rules", "tm_ranks", "tm_maps"} {
		p, err := FolderPackage(filepath.Join(fixtures(), id), id)
		if err != nil {
			f.Fatal(err)
		}
		var b bytes.Buffer
		p.WriteTo(&b)
		f.Add(b.Bytes())
	}
	f.Add(fakeBundle(Magic, 1, [2]string{"mod.json", `{"format": 1, "id": "tm_card", "title": "C"}`},
		[2]string{"card.png", string(cardPNG(64, 64))}))
	lim := DefaultLimits()
	lim.Total, lim.File = 4<<20, 4<<20
	f.Fuzz(func(t *testing.T, b []byte) {
		root, err := os.MkdirTemp(tmp, "in-")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(root)
		dir := filepath.Join(root, "incoming")
		if _, err := Unpack(bytes.NewReader(b), dir, lim); err != nil {
			return
		}
		var head struct {
			ID string `json:"id"`
		}
		if raw, err := os.ReadFile(filepath.Join(dir, modc.FileName)); err == nil && json.Unmarshal(raw, &head) == nil &&
			ValidID(head.ID) {
			named := filepath.Join(root, head.ID)
			if os.Rename(dir, named) == nil {
				dir = named
			}
		}
		modc.Check(dir)
	})
}

// FuzzParseManifest: a server's mod list. What parses holds only valid ids, sizes, hashes and versions, a title and a
// line within their limits (valid UTF-8, no control character, no space at the title's ends), at most MaxMods, each
// id once, and formats back to the same list.
func FuzzParseManifest(f *testing.F) {
	h := strings.Repeat("ab", 32)
	f.Add(FormatManifest([]Entry{{ID: "tm_rules", Size: 12, Version: strings.Repeat("0", 64), Title: "Test Rules",
		Line: "Kills to win: 20."}}))
	f.Add("tm_rules 12 " + h + " " + h + ` "T" ""` + "\ntm_ranks 1 " + h + " " + h + ` "Ränks \"q\"" "a\\b"` + "\n")
	f.Add("tm_rules 12 " + h + " " + h + "\n")
	f.Add("tm_rules 12 " + h + " " + h + ` "\x41" "\u0085"` + "\r\n")
	f.Add("mod_x 1 " + h + " " + h + ` "T" "x"` + "\n")
	f.Fuzz(func(t *testing.T, text string) {
		list, err := ParseManifest(text)
		if err != nil {
			return
		}
		if len(list) > MaxMods {
			t.Fatalf("%d mods", len(list))
		}
		again, err := ParseManifest(FormatManifest(list))
		if err != nil || len(again) != len(list) {
			t.Fatalf("formatted back: %v", err)
		}
		for i, e := range list {
			if again[i] != e || e.Size < 0 || e.Size > MaxBytes || !ValidID(e.ID) {
				t.Fatalf("entry %d: %+v vs %+v", i, e, again[i])
			}
			nt, nl := utf8.RuneCountInString(e.Title), utf8.RuneCountInString(e.Line)
			if nt == 0 || nt > ListTitleMax || nl > ListLineMax || strings.TrimSpace(e.Title) != e.Title ||
				!utf8.ValidString(e.Title+e.Line) || strings.ContainsFunc(e.Title+e.Line, isListControl) {
				t.Fatalf("entry %d's texts: %q %q", i, e.Title, e.Line)
			}
		}
	})
}

// FuzzParseMarker: a marker in the mods folder (the player's disk; a broken one makes the folder their own).
func FuzzParseMarker(f *testing.F) {
	f.Add(string(MarkerText(Marker{Server: "srv", ID: "tm_rules", Version: strings.Repeat("a", 64)}, timeZero)))
	f.Fuzz(func(t *testing.T, text string) {
		m, err := ParseMarker([]byte(text))
		if err != nil {
			return
		}
		if !ValidID(m.ID) || !ValidVersion(m.Version) || m.Server == "" {
			t.Fatalf("%+v", m)
		}
	})
}
