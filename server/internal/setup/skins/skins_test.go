package skins

import (
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/testgame"
)

// gameArchive reads a shipped archive of the game's (skipping without the game files).
func gameArchive(t *testing.T) func(string) ([]byte, error) {
	return func(name string) ([]byte, error) { return testgame.Read(t, name), nil }
}

func hasEntry(byName map[string]snap.Entry, name string) bool {
	_, ok := byName[strings.ToLower(name)]
	return ok
}

func member(o *assetdata.Object, name string) string {
	v, _ := o.Get(name)
	return string(assetdata.AppendJSON(nil, v))
}

// localeSkins are two made-up skins with texts.
var localeSkins = []content.CustomSkin{
	{Name: "shadowassassin_listone", Title: "One Kindra", Short: "One", About: "The first test skin."},
	{Name: "shadowassassin_listtwo", Title: "Two Kindra", Short: "Two", About: "The second test skin, with a longer text."},
}

// The string table package: one stored entry per skin under the string table key {FNV-1(name), 0x02FAC0B6,
// 0x02FABF01}, the three texts in the shipped tables' line form.
func TestLocalePackage(t *testing.T) {
	b := LocalePackage(localeSkins)
	p, err := dbpf.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Entries) != len(localeSkins) {
		t.Fatalf("%d entries", len(p.Entries))
	}
	for i, e := range p.Entries {
		s := localeSkins[i]
		if e.Type != tableType || e.Group != tableGroup || e.Instance != uint64(s.Table()) {
			t.Errorf("%s: key %08x/%08x/%x", s.Name, e.Type, e.Group, e.Instance)
		}
		d, err := p.Read(e)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"0x0d0712d6 " + s.Title + "\r\n", "0x0b6a9b6a " + s.Short + "\r\n", "0x816f907b " + s.About + "\r\n"} {
			if !strings.Contains(string(d), want) {
				t.Errorf("%s: no line %q", s.Name, want)
			}
		}
	}
}
