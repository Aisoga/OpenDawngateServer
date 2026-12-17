package tunnel

import (
	"bytes"
	"encoding/base64"
	"reflect"
	"strings"
	"testing"
)

// The match host servers as facts: each region's machines and name go through the info reply and come back (names
// with blanks, brackets and letters beyond ASCII too); a reader of 16 facts still gets maps and signup; nothing a
// server sends becomes more than a short printable name and a small number.
func TestHostFacts(t *testing.T) {
	regions := []HostRegion{{"eu", "Europe", 1}, {"NA", "NA East (Virginia)", 2}, {"naw", "NA West (Oregon)", 0}, {"sa", "São Paulo", 1}}
	facts := HostFacts(regions)
	if len(facts) != 4 || facts["hosts.eu"] != "1."+base64.RawURLEncoding.EncodeToString([]byte("Europe")) {
		t.Fatalf("HostFacts = %v", facts)
	}
	for k, v := range facts {
		if len(k) > 64 || len(v) > 64 {
			t.Errorf("the fact %s = %s is longer than a fact may be", k, v)
		}
	}
	facts[FactMaps], facts[FactSignup] = "ring", "open"
	reply := infoReply("v1", facts)
	_, got, err := readInfoReply(bytes.NewReader(reply))
	if err != nil {
		t.Fatal(err)
	}
	want := []HostRegion{{"eu", "Europe", 1}, {"na", "NA East (Virginia)", 2}, {"naw", "NA West (Oregon)", 0}, {"sa", "São Paulo", 1}}
	if back := FactHostRegions(got); !reflect.DeepEqual(back, want) {
		t.Errorf("the regions read back: %v, want %v", back, want)
	}
	if old := readOldInfoReply(t, bytes.NewReader(reply), 16); old[FactMaps] != "ring" || old[FactSignup] != "open" {
		t.Errorf("a reader of 16 facts got %v", old)
	}

	// no facts, or none of the hosts: nil
	if FactHostRegions(nil) != nil || FactHostRegions(map[string]string{FactSignup: "open"}) != nil || len(HostFacts(nil)) != 0 {
		t.Error("regions without their facts")
	}
	// at most MaxHostFacts regions; an alias that is no fact key is left out; a long name is cut at a character
	var many []HostRegion
	for i := 0; i < MaxHostFacts+4; i++ {
		many = append(many, HostRegion{Alias: "r" + string(rune('a'+i)), Name: "R", Machines: 1})
	}
	if n := len(HostFacts(many)); n != MaxHostFacts {
		t.Errorf("%d host facts, want %d", n, MaxHostFacts)
	}
	if f := HostFacts([]HostRegion{{"", "x", 1}, {"a b", "x", 1}, {"a.b", "x", 1}, {strings.Repeat("a", 30), "x", 1}}); len(f) != 0 {
		t.Errorf("facts for aliases that are no keys: %v", f)
	}
	long := HostFacts([]HostRegion{{"eu", strings.Repeat("é", 40), 250}})
	if back := FactHostRegions(long); len(back) != 1 || back[0].Name != strings.Repeat("é", 20) || back[0].Machines != 99 {
		t.Errorf("a long name and a large number: %v", back)
	}

	// what another program could put there
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	hostile := map[string]string{
		"hosts.a": "1." + enc("fine"),
		"hosts.b": "1." + enc("two\nlines"),            // not printable: the alias instead
		"hosts.c": "1." + enc("\xff\xfe"),              // not UTF-8
		"hosts.d": "1.!!!",                             // no base64
		"hosts.e": "1." + enc(strings.Repeat("x", 60)), // too long
		"hosts.f": "-1." + enc("f"),                    // no count
		"hosts.g": "100." + enc("g"),                   // too many
		"hosts.h": enc("h"),                            // no dot
		"hosts.":  "1." + enc("no alias"),              // no alias
		"hosts.i": "0.",                                // no name: the alias
		"hosts.j": "1." + enc(" padded "),              // blanks around
		"HOSTS.K": "3." + enc("<b>K</b>"),              // printable: kept as text (the page uses textContent)
	}
	back := FactHostRegions(hostile)
	wantHostile := []HostRegion{{"a", "fine", 1}, {"b", "B", 1}, {"c", "C", 1}, {"d", "D", 1}, {"e", "E", 1}, {"i", "I", 0}, {"j", "J", 1},
		{"k", "<b>K</b>", 3}}
	if !reflect.DeepEqual(back, wantHostile) {
		t.Errorf("hostile facts read as %v, want %v", back, wantHostile)
	}
}
