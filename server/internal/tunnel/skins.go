package tunnel

import (
	"encoding/hex"
	"fmt"
	"io"
	"strings"

	"dawngate/server/internal/setup/skinset"
)

// The skin guard: a custom skin is built into a player copy by Start-Client's setup (the server's delivered set and
// the player's own packages), and a client that draws another player's skin without its files may crash. The copy's
// setup writes a record of the skins it built, each with its version (skinset: game\DG_CustomSkins.txt); the session
// hello (skinsVersion) names those, read when the game starts, and the server offers a custom skin in a game only when
// every client of that game holds it in the server's own version (blaze.Server.SkinVersions).

// MaxHelloSkins bounds the skins a session hello names: a player copy holds at most the five-skin cap's custom skins
// per shaper, a server's set at most 32 of them (skindist), plus the player's own packages.
const MaxHelloSkins = 128

// skinsNotNamed is a version 5 hello's skins count for no list (a nil Client.Skins: the server counts the client as
// holding none).
const skinsNotNamed = 0xFF

// The flags of a version 6 hello (flagsVersion). flagSkinDownloadsOff: the player turned skin downloads off
// (Start-Client's skin_download = off): its copy holds none of a server's delivered skins, only the player's own
// packages, and the server's login notice leaves skins out (blaze's LOGINNOTE). flagContentChosen: the player chose
// this server's maps and skins in Start-Client's launcher before the game started, so what the copy lacks is their
// choice: the server's login notice says nothing, and the map check's message names the launcher. A reader of a
// release before a bit drops it (knownFlags are the bits a reader keeps).
const (
	flagSkinDownloadsOff byte = 0x01
	flagContentChosen    byte = 0x02
	knownFlags                = flagSkinDownloadsOff | flagContentChosen
)

// InstalledSkin is a custom skin a player copy holds (its setup's record) and its version (skinc's SHA-256 of what
// its build writes).
type InstalledSkin struct {
	Name    string
	Version [32]byte
}

// Hex is the version in lower-case hex, as the records write it.
func (k InstalledSkin) Hex() string { return hex.EncodeToString(k.Version[:]) }

// Short is the version's first 16 hex digits (the setups' and the servers' lines).
func (k InstalledSkin) Short() string { return k.Hex()[:16] }

// SkinsWords lists skins for a log line: "kindra_kit 952be4230eeb26b2, ..." ("none" when empty).
func SkinsWords(skins []InstalledSkin) string {
	if len(skins) == 0 {
		return "none"
	}
	b := make([]string, 0, len(skins))
	for _, k := range skins {
		b = append(b, k.Name+" "+k.Short())
	}
	return strings.Join(b, ", ")
}

// SkinsOf turns a copy's record into the hello's list: every skin with a valid name and version, once each (the first
// of a name), at most MaxHelloSkins (the rest left out: the server then counts the copy as lacking them). The list is
// never nil (an empty record names a copy without custom skins).
func SkinsOf(set skinset.Set) []InstalledSkin {
	out := []InstalledSkin{}
	seen := map[string]bool{}
	for _, k := range set.Skins {
		name := strings.ToLower(k.Name)
		if !skinset.ValidName(name) || !skinset.ValidVersion(k.Version) || seen[name] {
			continue
		}
		b, err := hex.DecodeString(k.Version)
		if err != nil || len(b) != 32 {
			continue
		}
		seen[name] = true
		ik := InstalledSkin{Name: name}
		copy(ik.Version[:], b)
		out = append(out, ik)
		if len(out) == MaxHelloSkins {
			break
		}
	}
	return out
}

// ReadInstalledSkins reads the skins of the player copy copy (the folder with game\) from its setup's record: a copy
// without a record (set up before the record existed, or a setup that stopped half-way) or with one that doesn't read
// holds none. Never nil.
func ReadInstalledSkins(copy string) []InstalledSkin {
	set, ok, err := skinset.ReadCopy(copy)
	if err != nil || !ok {
		return []InstalledSkin{}
	}
	return SkinsOf(set)
}

// appendSkins writes a version 5 hello's skins: skinsNotNamed for nil, else a count and per skin its name's length,
// its name and its version.
func appendSkins(b []byte, skins []InstalledSkin) []byte {
	if skins == nil {
		return append(b, skinsNotNamed)
	}
	if len(skins) > MaxHelloSkins {
		skins = skins[:MaxHelloSkins]
	}
	b = append(b, byte(len(skins)))
	for _, k := range skins {
		name := k.Name
		if len(name) > 255 {
			name = name[:255]
		}
		b = append(append(b, byte(len(name))), name...)
		b = append(b, k.Version[:]...)
	}
	return b
}

// readSkins reads a version 5 hello's skins (nil: not named). Strict: more than MaxHelloSkins, a name that isn't a
// skin name (skinset.ValidName, at most 48 characters) and a name twice are errors (a Start-Client writes its copy's
// record, which holds neither), so the session is refused rather than read in part.
func readSkins(r io.Reader) ([]InstalledSkin, error) {
	var count [1]byte
	if _, err := io.ReadFull(r, count[:]); err != nil {
		return nil, err
	}
	if count[0] == skinsNotNamed {
		return nil, nil
	}
	if int(count[0]) > MaxHelloSkins {
		return nil, fmt.Errorf("the session hello names %d skins (at most %d)", count[0], MaxHelloSkins)
	}
	out := make([]InstalledSkin, 0, count[0])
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
		name := string(buf[:l[0]])
		if !skinset.ValidName(name) {
			return nil, fmt.Errorf("the session hello names a skin %q, which is no skin name", CleanArchive(name))
		}
		if seen[name] {
			return nil, fmt.Errorf("the session hello names the skin %s twice", name)
		}
		seen[name] = true
		k := InstalledSkin{Name: name}
		copy(k.Version[:], buf[l[0]:])
		out = append(out, k)
	}
	return out, nil
}

// skinsName words a session hello's skins (and its skin downloads switch) for the gateway's log.
func skinsName(ver byte, skins []InstalledSkin, flags byte) string {
	if ver < skinsVersion {
		return "not named (a Start-Client from before the skin guard: it holds none)"
	}
	w := SkinsWords(skins)
	if skins == nil {
		w = "not named (it holds none)"
	}
	if flags&flagSkinDownloadsOff != 0 {
		w += "; skin downloads off"
	}
	if flags&flagContentChosen != 0 {
		w += "; content chosen in the launcher"
	}
	return w
}

// flagWords are a version 6 hello's flags for the client's log ("skin downloads off", "content chosen in the
// launcher", both joined by "and"; "" for none).
func flagWords(flags byte) string {
	var w []string
	if flags&flagSkinDownloadsOff != 0 {
		w = append(w, "skin downloads off")
	}
	if flags&flagContentChosen != 0 {
		w = append(w, "content chosen in the launcher")
	}
	return strings.Join(w, " and ")
}
