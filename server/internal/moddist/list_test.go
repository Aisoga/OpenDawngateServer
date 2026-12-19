package moddist

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"dawngate/server/internal/setup/modc"
)

// TestListTitleAndLine (LAUNCHMODS R1): the server's list carries each mod's title and line (what the launcher's row
// shows before the download), from the folder it hands out; since MODTEXT the line is the mod's own description, ""
// for a mod without one (tm_rules), never a generated line; they come through the list as they went in, up to the
// format's own limits (title 24, line 200).
func TestListTitleAndLine(t *testing.T) {
	dir, s := server(t, "tm_rules", "tm_ranks")
	list, err := ParseManifest(string(s.Manifest()))
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %v", list, err)
	}
	for _, e := range list {
		m, err := modc.Load(filepath.Join(dir, e.ID))
		if err != nil {
			t.Fatal(err)
		}
		if e.Title != m.Title || e.Line != m.Description {
			t.Errorf("%s: %q %q, want %q %q", e.ID, e.Title, e.Line, m.Title, m.Description)
		}
		switch e.ID {
		case "tm_ranks": // the fixture's own description
			if !strings.HasPrefix(e.Line, "A test mod: ") {
				t.Errorf("tm_ranks' line %q", e.Line)
			}
		case "tm_rules": // no description: no line, not DescribeMod's generated "Rules: …"
			if e.Line != "" || len(modc.DescribeMod(m)) == 0 {
				t.Errorf("tm_rules' line %q", e.Line)
			}
		}
	}
	// a description over the line's limit is cut to it
	long := modsFolder(t, "tm_ranks")
	mj := filepath.Join(long, "tm_ranks", modc.FileName)
	b, err := os.ReadFile(mj)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(mj, []byte(strings.Replace(string(b), `"description": "`, `"description": "`+strings.Repeat("d", 300), 1)), 0o644)
	if _, line := listTexts(filepath.Join(long, "tm_ranks"), "tm_ranks"); utf8.RuneCountInString(line) != ListLineMax ||
		!strings.HasPrefix(line, "ddd") || !strings.HasSuffix(line, "…") {
		t.Errorf("a long description's line: %q", line)
	}
	h := strings.Repeat("ab", 32)
	for _, c := range []struct{ title, line string }{
		{"The Quiet Hour", "A plain line."},
		{strings.Repeat("t", ListTitleMax), strings.Repeat("l", ListLineMax)},
		{`Say "hi" \ back`, ""},
		{"Ünïcødé ✓ title", "Zeile mit Umlauten: äöü, a tab-free line…"},
		{"a", "\u200b zero width is printable-less but not a control"},
	} {
		in := []Entry{{ID: "tm_rules", Size: 12, Version: h, Title: c.title, Line: c.line}}
		got, err := ParseManifest(FormatManifest(in))
		if err != nil || len(got) != 1 || got[0] != in[0] {
			t.Errorf("%q %q: %+v %v", c.title, c.line, got, err)
		}
	}
	// what the server makes fit: control characters, the ends, an over-long text
	for _, c := range []struct {
		in   string
		max  int
		want string
	}{
		{"Two\nlines\there", 24, "Two lines here"},
		{"  padded  ", 24, "padded"},
		{"C1\u0085char", 24, "C1 char"},
		{strings.Repeat("x", 30), 24, strings.Repeat("x", 23) + "…"},
		{"bad \xff utf8", 24, "bad ? utf8"},
	} {
		if got := ListText(c.in, c.max); got != c.want {
			t.Errorf("ListText(%q) = %q, want %q", c.in, got, c.want)
		}
		if _, err := ParseManifest(FormatManifest([]Entry{{ID: "tm_rules", Version: h, Title: ListText(c.in, c.max)}})); err != nil {
			t.Errorf("ListText(%q) doesn't parse: %v", c.in, err)
		}
	}
	// a folder whose mod.json doesn't load: its id as the title, no line (the list still parses)
	broken := modsFolder(t, "tm_rules")
	os.WriteFile(filepath.Join(broken, "tm_rules", modc.FileName), []byte("{ not json"), 0o644)
	if title, line := listTexts(filepath.Join(broken, "tm_rules"), "tm_rules"); title != "tm_rules" || line != "" {
		t.Errorf("listTexts of a broken mod.json: %q %q (want the id, no line)", title, line)
	}
}

// TestListStrict (LAUNCHMODS R1): the list's parser stays strict with the two texts: each must be quoted exactly as
// FormatManifest quotes it, one space apart, within its limits, without a control character; the old four-field line
// is refused.
func TestListStrict(t *testing.T) {
	h := strings.Repeat("ab", 32)
	head := "tm_rules 12 " + h + " " + h + " "
	good := head + `"Test Rules" "Kills to win: 20."`
	if list, err := ParseManifest(good + "\r\n\n"); err != nil || list[0].Title != "Test Rules" || list[0].Line != "Kills to win: 20." {
		t.Fatalf("good: %+v %v", list, err)
	}
	for name, bad := range map[string]string{
		"the old format":        "tm_rules 12 " + h + " " + h,
		"no line":               head + `"Test Rules"`,
		"an extra field":        good + ` "x"`,
		"an unquoted title":     head + `Test "x"`,
		"two spaces":            head + `"Test"  "x"`,
		"a tab between":         head + "\"Test\"\t\"x\"",
		"a space at the end":    good + " ",
		"a space at the start":  " " + good,
		"an empty title":        head + `"" "x"`,
		"a title over 24":       head + `"` + strings.Repeat("t", 25) + `" "x"`,
		"a line over 200":       head + `"T" "` + strings.Repeat("l", 201) + `"`,
		"a title's end space":   head + `"Test " "x"`,
		"a title's start space": head + `" Test" "x"`,
		"an escaped line end":   head + `"Test" "a\nb"`,
		"an escaped tab":        head + `"Test" "a\tb"`,
		"an escaped C1":         head + `"Test" "a\u0085b"`,
		"an escaped DEL":        head + `"Test" "a\x7fb"`,
		"another quoting of A":  head + `"\x41" "x"`,
		"a raw string":          head + "`Test` \"x\"",
		"a rune literal":        head + `'T' "x"`,
		"an escaped bad byte":   head + `"Test" "\xff"`,
		"bad UTF-8":             head + "\"Test\" \"\xff\"",
		"an open quote":         head + `"Test "x"`,
		"a quote in the title":  head + `"Te"st" "x"`,
	} {
		if list, err := ParseManifest(bad + "\n"); err == nil {
			t.Errorf("%s: parsed %+v", name, list)
		}
	}
	// the other fields' rules hold as before
	for name, bad := range map[string]string{
		"a bad id":      "Tm_rules 12 " + h + " " + h + ` "T" ""`,
		"a bad size":    "tm_rules -1 " + h + " " + h + ` "T" ""`,
		"a bad hash":    "tm_rules 12 abc " + h + ` "T" ""`,
		"a bad version": "tm_rules 12 " + h + " " + strings.ToUpper(h) + ` "T" ""`,
		"an id twice":   good + "\n" + good,
	} {
		if _, err := ParseManifest(bad + "\n"); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
}

// hexRun is a version or hash in a text (8 hex digits or more in a row).
var hexRun = regexp.MustCompile(`[0-9a-f]{8,}`)

// TestRefusalTexts (LAUNCHMODS R4): each way the delivery can refuse a mod (or fail to bring it) gives the player a
// plain sentence: a capital first, a full stop last, no version, hash or path; the technical detail with the versions
// stays in Err (Start-Client's log). Each case runs the real delivery.
func TestRefusalTexts(t *testing.T) {
	_, s := server(t, "tm_rules")
	check := func(name string, r Result, want Reason, errHas string) {
		t.Helper()
		if r.Reason != want || (r.Status != Refused && r.Status != Failed) {
			t.Errorf("%s: status %d reason %d, want reason %d (%v)", name, r.Status, r.Reason, want, r.Err)
			return
		}
		text := r.PlayerText()
		first, _ := utf8.DecodeRuneInString(text)
		if text == "" || text != whyText[want] || !unicode.IsUpper(first) || !strings.HasSuffix(text, ".") ||
			hexRun.MatchString(text) || strings.ContainsAny(text, `\/:`) {
			t.Errorf("%s: the player's text %q", name, text)
		}
		if r.Err == nil || !strings.Contains(r.Err.Error(), errHas) {
			t.Errorf("%s: the log's detail %v lacks %q", name, r.Err, errHas)
		}
	}
	one := func(d *Delivery) Result {
		t.Helper()
		_, rs, _ := d.Run()
		if len(rs) != 1 {
			t.Fatalf("results %+v", rs)
		}
		return rs[0]
	}
	// another version (the versions stay in the log's line)
	other := strings.Replace(string(s.Manifest()), s.Entries()[0].Version, strings.Repeat("0", 64), 1)
	check("another version", one(newDelivery(t.TempDir(), &servedGetter{s: s, list: &other})), WhyOtherVersion,
		"not the server's 0000000000000000")
	// does not build
	d := newDelivery(t.TempDir(), &servedGetter{s: s})
	d.Verify = func(string) (Checked, error) { return Checked{}, errors.New("shapers.unknown") }
	check("does not build", one(d), WhyNoBuild, "shapers.unknown")
	// refused before in this run
	d.Skip = func([32]byte) bool { return true }
	check("refused before", one(d), WhyRefusedBefore, "refused before")
	// over a limit
	d = newDelivery(t.TempDir(), &servedGetter{s: s})
	d.Limits.Total = 10
	check("over a limit", one(d), WhyTooBig, "more than a mod may be")
	// a bad bundle: a changed byte on the way
	tampered := &servedGetter{s: s, tamper: func(b []byte) []byte {
		c := append([]byte(nil), b...)
		c[len(c)-2] ^= 1
		return c
	}}
	check("a bad bundle", one(newDelivery(t.TempDir(), tampered)), WhyBadBundle, "isn't the package the server announced")
	// no room: one mod from this server already, at most one
	mods := t.TempDir()
	_, s2 := server(t, "tm_ranks")
	if r := one(newDelivery(mods, &servedGetter{s: s2})); r.Status != Installed {
		t.Fatalf("room's first: %+v", r)
	}
	d = newDelivery(mods, &servedGetter{s: s})
	d.Limits.ServerPackages = 1
	check("no room", one(d), WhyNoRoom, "as many as one server may leave there")
	// the player's own mod of that id
	check("own mod", one(newDelivery(modsFolder(t, "tm_rules"), &servedGetter{s: s})), WhyOwnMod,
		"never replaces a mod you made")
	// a file in the way
	mods = t.TempDir()
	os.WriteFile(filepath.Join(mods, "tm_rules"), []byte("x"), 0o644)
	check("in the way", one(newDelivery(mods, &servedGetter{s: s})), WhyInTheWay, "is in the way")
	// the download breaks off
	broken := func(p string) (io.ReadCloser, int64, int, error) {
		if p == ManifestPath {
			return io.NopCloser(strings.NewReader(string(s.Manifest()))), int64(len(s.Manifest())), 200, nil
		}
		return nil, 0, 0, errors.New("connection reset")
	}
	d = newDelivery(t.TempDir(), nil)
	d.Get = broken
	check("the download breaks off", one(d), WhyTransfer, "connection reset")
	// the mods folder can't take it (.incoming can't be made)
	mods = t.TempDir()
	os.WriteFile(filepath.Join(mods, IncomingDir), []byte("x"), 0o644)
	check("the folder can't take it", one(newDelivery(mods, &servedGetter{s: s})), WhyInstall, "")
	// every reason has its text, and a delivered mod none
	for w := WhyRefusedBefore; w <= WhyInstall; w++ {
		if whyText[w] == "" {
			t.Errorf("reason %d has no text", w)
		}
	}
	if (Result{Status: Installed}).PlayerText() != "" || (Result{Status: Present}).PlayerText() != "" {
		t.Error("a delivered mod has a refusal text")
	}
}
