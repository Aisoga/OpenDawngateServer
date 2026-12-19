package tunnel

import (
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"regexp"
	"strings"
)

// The mods' hello (MOD6): a mod is built into a player copy by Start-Client's setup, which writes the copy's manifest
// game\DG_Mods.txt (modc: every mod the copy holds with its build's version). The session hello (modsVersion) names
// those, read when the game starts (what the copy really holds, not what the launcher has switched on), and whether
// the copy's exe has the rankgate patch (flagRankGate); dgserver's mod guard lets a client create or join a game with
// a mod only when its hello named the mod at the host copy's version (mods.ModVersions.ClientMods, MOD4FIX: a client
// that named no list holds no mod).

// MaxHelloMods bounds the mods a session hello names: a copy holds at most modc.MaxInstalledMods (16).
const MaxHelloMods = 16

// flagRankGate (a version 7 hello's flags, bit 2): the player copy's exe has the rankgate patch. An earlier hello's
// reader drops the bit (knownFlags), and a version 6 hello's is dropped here too: only a hello that names the mods
// says it.
const flagRankGate byte = 0x04

// InstalledMod is a mod a player copy holds (its manifest's line) and its version (modc's SHA-256 of its build).
type InstalledMod struct {
	ID      string
	Version [32]byte
}

// Hex is the version in lower-case hex, as the manifests write it.
func (m InstalledMod) Hex() string { return hex.EncodeToString(m.Version[:]) }

// modIDRE is a mod id's syntax (modc's: a-z 0-9 _, 2-24 characters).
var modIDRE = regexp.MustCompile(`\A[a-z0-9_]{2,24}\z`)

// ModsOf turns a copy's mods (id -> version in hex, the manifest's) into the hello's list: every mod with a valid id
// and version, in the given order, once each, at most MaxHelloMods. Never nil (a copy without mods names an empty
// list: it holds none, and says so).
func ModsOf(ids []string, versions map[string]string) []InstalledMod {
	out := []InstalledMod{}
	seen := map[string]bool{}
	for _, id := range ids {
		b, err := hex.DecodeString(versions[id])
		if !modIDRE.MatchString(id) || err != nil || len(b) != 32 || seen[id] || len(out) == MaxHelloMods {
			continue
		}
		seen[id] = true
		m := InstalledMod{ID: id}
		copy(m.Version[:], b)
		out = append(out, m)
	}
	return out
}

// ModsWords lists mods for a log line: "tm_rules 1a2b3c4d5e6f7a8b, ..." ("none" when empty).
func ModsWords(mods []InstalledMod) string {
	if len(mods) == 0 {
		return "none"
	}
	b := make([]string, 0, len(mods))
	for _, m := range mods {
		b = append(b, m.ID+" "+m.Hex()[:16])
	}
	return strings.Join(b, ", ")
}

// appendMods writes a version 7 hello's mods: a count and per mod its id's length, its id and its version.
func appendMods(b []byte, mods []InstalledMod) []byte {
	if len(mods) > MaxHelloMods {
		mods = mods[:MaxHelloMods]
	}
	b = append(b, byte(len(mods)))
	for _, m := range mods {
		id := m.ID
		if len(id) > 255 {
			id = id[:255]
		}
		b = append(append(b, byte(len(id))), id...)
		b = append(b, m.Version[:]...)
	}
	return b
}

// readMods reads a version 7 hello's mods (never nil: the hello named its list). Strict: more than MaxHelloMods, an
// id that isn't a mod id and an id twice are errors (a Start-Client writes its copy's manifest, which holds neither),
// so the session is refused rather than read in part.
func readMods(r io.Reader) ([]InstalledMod, error) {
	var count [1]byte
	if _, err := io.ReadFull(r, count[:]); err != nil {
		return nil, err
	}
	if int(count[0]) > MaxHelloMods {
		return nil, fmt.Errorf("the session hello names %d mods (at most %d)", count[0], MaxHelloMods)
	}
	out := make([]InstalledMod, 0, count[0])
	seen := map[string]bool{}
	for i := 0; i < int(count[0]); i++ {
		var l [1]byte
		if _, err := io.ReadFull(r, l[:]); err != nil {
			return nil, err
		}
		buf := make([]byte, int(l[0])+32)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		id := string(buf[:l[0]])
		if !modIDRE.MatchString(id) {
			return nil, fmt.Errorf("the session hello names a mod %q, which is no mod id", CleanArchive(id))
		}
		if seen[id] {
			return nil, fmt.Errorf("the session hello names the mod %s twice", id)
		}
		seen[id] = true
		m := InstalledMod{ID: id}
		copy(m.Version[:], buf[l[0]:])
		out = append(out, m)
	}
	return out, nil
}

// modsName words a session hello's mods for the gateway's log.
func modsName(ver byte, mods []InstalledMod, flags byte) string {
	if ver < modsVersion {
		return "not named (a Start-Client from before mod delivery: no mod)"
	}
	w := ModsWords(mods)
	if flags&flagRankGate != 0 {
		w += "; rankgate"
	}
	return w
}

// Mods are the mods the session's Start-Client named in its hello (its copy's manifest when the game started) with
// their versions in hex, whether its exe has the rankgate patch, and named whether it named a list: false for a
// Start-Client from before mod delivery (a hello before modsVersion) or an address without a session. The mod guard
// treats a client that named no list as holding no mod (mods.ClientMods.Named, MOD4FIX).
func (a *Addr) Mods() (mods map[string]string, rankGate, named bool) {
	if a == nil || a.sess == nil {
		return nil, false, false
	}
	a.sess.mu.Lock()
	defer a.sess.mu.Unlock()
	if a.sess.mods == nil {
		return nil, false, false
	}
	mods = map[string]string{}
	for _, m := range a.sess.mods {
		mods[m.ID] = m.Hex()
	}
	return mods, a.sess.flags&flagRankGate != 0, true
}

// FakeSessionModsAddr is FakeSessionAddr whose Start-Client named its copy's mods (nil: none named, an older hello)
// and said whether its exe has rankgate (a version 7 hello).
func FakeSessionModsAddr(ip net.IP, port int, release string, same bool, mods []InstalledMod, rankGate bool) *Addr {
	a := FakeSessionAddr(ip, port, release, same)
	if mods != nil {
		a.sess.mods = append([]InstalledMod{}, mods...)
		if rankGate {
			a.sess.flags |= flagRankGate
		}
	}
	return a
}
