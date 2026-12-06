package skinset

import (
	"testing"
	"time"
)

// FuzzParse (SKINSEC): the three line files (a copy's record, last_server.txt, a delivered package's marker) on any
// bytes. last_server.txt and the marker are written from a server's list and name, and a player may edit any of them:
// refuse or read, never panic; what reads is valid and writes back to a file that reads the same.
func FuzzParse(f *testing.F) {
	s := Set{Server: "example 127.0.0.1", Skins: []Skin{{Name: "kindra_kit", Version: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}}}
	f.Add(s.Text("a comment"))
	f.Add(MarkerText(Marker{Server: "example", Skin: "kindra_kit", Package: "00", Version: s.Skins[0].Version}, time.Unix(0, 0)))
	f.Add([]byte("format 1\nskin a_b 00\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if set, err := ParseSet(b); err == nil {
			for _, k := range set.Skins {
				if !ValidName(k.Name) || !ValidVersion(k.Version) {
					t.Fatalf("read an invalid skin %+v", k)
				}
			}
			again, err := ParseSet(set.Text())
			if err != nil || !again.Equal(set) {
				t.Fatalf("written back: %v, %+v vs %+v", err, again, set)
			}
		}
		ParseMarker(b)
	})
}
