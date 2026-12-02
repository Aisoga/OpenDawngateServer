// Package bufficons makes a client copy's own buff icons for the jungle, Parasite and MM buffs: two added files in
// game\Data, both made at setup time from the copy's own build-854 files (EA's art can't ship).
//
// The game gives all eleven of these buffs one icon: each modifier script in ServerData.package sets
// .icon = "Heroes/Alpha/shared/ui/textures/alpha_e_active_full.dds", Fenmore's E (a blue spirit wolf), a placeholder
// EA never replaced. The buff bar (cBuffs_Update 0x0040D210) draws each entry's icon from its script's static ability
// (StaticAbility_GetIcon 0x00901C40, the +0xA5 path), and new entries go to the end of the bar, so a player can't tell
// which buff is which or how long each has left. The icon never crosses the network: the client must hold the
// changed script itself.
//
//   - zz_BuffIcons.snap holds six pictures at new paths (no shipped texture is replaced), each the wolf tinted to
//     its buff's colour, nothing drawn on it (the buffs differ by hue; a short proc is its buff's colour, paler):
//     Icons.
//   - DG_BuffIcons.package holds the eleven scripts (Scripts) from ServerData.package under their own keys, each with
//     only the icon string constant changed. For game\Data\*.package the package that sorts first answers a key (the
//     resource manager keeps the packages in alphabetical order), and DG_ sorts before ServerData; the client's
//     script loader lists every package's keys and reads each through that lookup, so the changed script is the one
//     that runs.
//
// The match host doesn't need either file: it has no use for icons.
package bufficons

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"reflect"
	"strings"

	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/luac"
	"dawngate/server/internal/setup/pytext"
	"dawngate/server/internal/setup/snap"
)

// The added files, in a copy, and the files they are made from.
const (
	SnapFile       = "zz_BuffIcons.snap"
	PackageFile    = "DG_BuffIcons.package"
	SnapRel        = "game/Data/" + SnapFile
	PackageRel     = "game/Data/" + PackageFile
	SourceSnap     = "game/Data/Alpha.snap"
	SourcePackage  = "game/Data/ServerData.package"
	Placeholder    = "Heroes/Alpha/shared/ui/textures/alpha_e_active_full.dds"
	IconDir        = "UI/Icons/DGBuffIcons/textures/"
	ScriptType     = 0x3681D755 // FNV-1 of "lua": every ServerData script
	ModifiersGroup = 0xFC0FF8F5 // FNV-1 of "modifiers": the folder of these scripts
	iconSize       = 128        // the placeholder's size
	maxIconPath    = 127        // the static ability's icon is char[128] (+0xA5)
)

// Keep as an icon's hue leaves the source's hue as it is.
const Keep = -1.0

// The files' SHA-256 when made from build 854's Alpha.snap and ServerData.package: the setup takes a file with this
// digest as current without building it (the tests check that the build gives them).
const (
	Game854SnapSHA256    = "762109c9b7ad8493b405afb73bc90010496ea304e2e7013869c40679523a98cf"
	Game854PackageSHA256 = "48fa701ccf138cb9d0a5020478783f2d6b731fbaf7c287b283eab01a5720e0eb"
)

// Icon is one picture: the placeholder recoloured (Recolor's hue in degrees or Keep, saturation and value factors,
// whiten).
type Icon struct {
	Name                  string
	Hue, Sat, Val, Whiten float64
}

// Path is the icon's path in the archive and in its scripts.
func (i Icon) Path() string { return IconDir + i.Name + ".dds" }

// Icons are the six pictures, in the archive's order: variant A of the mockup, hue only (the user's choice of
// 2026-12-02, BUFFICONS5, after variant B's corner badges in game: "They were only supposed to be tinted version").
// The values are the mockup's (re/out/bufficons/mockup_tool/mock.py, its icon_*.png); a buff's short proc is its
// colour, paler.
var Icons = []Icon{
	{"Buff_Green", 118, 1.00, 0.95, 0},
	{"Buff_Blue", Keep, 1.00, 1.00, 0},
	{"Buff_BlueProc", Keep, 0.55, 1.00, 0.35},
	{"Buff_Orange", 30, 1.05, 1.00, 0},
	{"Buff_OrangeProc", 30, 0.55, 1.00, 0.35},
	{"Buff_Parasite", 290, 0.95, 1.00, 0},
}

// Script is one modifier script and the icon it gets.
type Script struct{ Name, Icon string }

// Scripts are the eleven scripts, in the package's order. MM's Flocklord procs have no scripts of their own (the host
// sends them to the Jungle procs, MAPLUA).
var Scripts = []Script{
	{"modifier_Jungle_GreenBuff", "Buff_Green"},
	{"modifier_Jungle_BlueBuff", "Buff_Blue"},
	{"modifier_Jungle_BlueBuff_BonusHaste", "Buff_BlueProc"},
	{"modifier_Jungle_OrangeBuff", "Buff_Orange"},
	{"modifier_Jungle_OrangeBuff_DamageReduction", "Buff_OrangeProc"},
	{"modifier_Parasite_MajorBuff", "Buff_Parasite"},
	{"modifier_Parasite_MinorBuff", "Buff_Parasite"},
	{"modifier_MM_GreenBuff", "Buff_Green"},
	{"modifier_MM_BlueBuff", "Buff_Blue"},
	{"modifier_MM_OrangeBuff", "Buff_Orange"},
	{"modifier_MM_Deer_MajorBuff", "Buff_Parasite"},
}

// ScriptInstance is a script's instance key: FNV-1 of its lower-cased name (the group is its folder's, the same way).
func ScriptInstance(name string) uint32 { return pytext.FNV1([]byte(strings.ToLower(name))) }

func iconByName(name string) (Icon, bool) {
	for _, i := range Icons {
		if i.Name == name {
			return i, true
		}
	}
	return Icon{}, false
}

// Picture is one icon's RGBA pixels made from the placeholder's (iconSize square).
func Picture(src []byte, base float64, i Icon) []byte {
	return Recolor(src, base, i.Hue, i.Sat, i.Val, i.Whiten)
}

// Pictures are the six icons' RGBA pixels made from the placeholder's .dds, in Icons' order.
func Pictures(placeholder []byte) ([][]byte, error) {
	w, h, src, err := dds.Decode(placeholder)
	if err != nil {
		return nil, fmt.Errorf("bufficons: %s: %w", Placeholder, err)
	}
	if w != iconSize || h != iconSize {
		return nil, fmt.Errorf("bufficons: %s is %d x %d, not %d x %d", Placeholder, w, h, iconSize, iconSize)
	}
	base := MeanHue(src)
	out := make([][]byte, len(Icons))
	for k, i := range Icons {
		out[k] = Picture(src, base, i)
	}
	return out, nil
}

// BuildSnap is zz_BuffIcons.snap's bytes, made from a copy's Alpha.snap (the whole file): the six icons as
// uncompressed A8R8G8B8 with the shipped chain of 5 levels, the placeholder's own format.
func BuildSnap(alphaSnap []byte) ([]byte, error) {
	a, err := snap.Parse(alphaSnap)
	if err != nil {
		return nil, err
	}
	var src []byte
	for _, e := range a.Entries {
		if strings.EqualFold(e.Name, Placeholder) {
			if src, err = a.Read(e); err != nil {
				return nil, err
			}
			break
		}
	}
	if src == nil {
		return nil, fmt.Errorf("bufficons: %s has no %s", SourceSnap, Placeholder)
	}
	pics, err := Pictures(src)
	if err != nil {
		return nil, err
	}
	files := make([]snap.File, len(Icons))
	for k, i := range Icons {
		tex, err := dds.Encode(iconSize, iconSize, pics[k], "argb", 0)
		if err != nil {
			return nil, err
		}
		files[k] = snap.File{Name: i.Path(), Data: tex}
	}
	return snap.Pack(files), nil
}

// stringConstant is a chunk's string constant as Lua 5.1 writes it: tag 4, size_t length counting the NUL, the
// bytes, the NUL (the game's chunks: little-endian, 4-byte size_t).
func stringConstant(s string) []byte {
	b := []byte{4}
	b = binary.LittleEndian.AppendUint32(b, uint32(len(s)+1))
	return append(append(b, s...), 0)
}

// SetIcon is the chunk with its icon string constant changed from Placeholder to path. A chunk holds no absolute
// offsets (instructions name constants by index), so only the constant's length and text change. The result is
// checked: both chunks parse, and they differ in that one constant only.
func SetIcon(chunk []byte, path string) ([]byte, error) {
	if len(path) > maxIconPath {
		return nil, fmt.Errorf("bufficons: icon path %q is longer than %d bytes", path, maxIconPath)
	}
	old := stringConstant(Placeholder)
	if n := bytes.Count(chunk, old); n != 1 {
		return nil, fmt.Errorf("bufficons: the chunk holds the placeholder icon %d times, not once", n)
	}
	out := bytes.Replace(chunk, old, stringConstant(path), 1)
	before, err := luac.Parse(chunk)
	if err != nil {
		return nil, fmt.Errorf("bufficons: the shipped chunk: %w", err)
	}
	after, err := luac.Parse(out)
	if err != nil {
		return nil, fmt.Errorf("bufficons: the changed chunk: %w", err)
	}
	changed := 0
	for k, c := range before.Constants {
		if c == luac.Value(Placeholder) {
			before.Constants[k] = luac.Value(path)
			changed++
		}
	}
	if changed != 1 || !reflect.DeepEqual(before, after) {
		return nil, fmt.Errorf("bufficons: the changed chunk differs from the shipped one in more than its icon")
	}
	return out, nil
}

// BuildPackage is DG_BuffIcons.package's bytes, made from a copy's ServerData.package (the whole file): the eleven
// scripts under their own keys, each with its icon's path, in Scripts' order.
func BuildPackage(serverData []byte) ([]byte, error) {
	p, err := dbpf.Parse(serverData)
	if err != nil {
		return nil, err
	}
	byInstance := map[uint64]dbpf.Entry{}
	for _, e := range p.Entries {
		if e.Type == ScriptType && e.Group == ModifiersGroup {
			byInstance[e.Instance] = e
		}
	}
	entries := make([]dbpf.NewEntry, 0, len(Scripts))
	for _, s := range Scripts {
		icon, ok := iconByName(s.Icon)
		if !ok {
			return nil, fmt.Errorf("bufficons: %s's icon %s isn't one of Icons", s.Name, s.Icon)
		}
		inst := uint64(ScriptInstance(s.Name))
		e, ok := byInstance[inst]
		if !ok {
			return nil, fmt.Errorf("bufficons: %s has no script %s (%08X-%08X-%016X)", SourcePackage, s.Name,
				ScriptType, ModifiersGroup, inst)
		}
		chunk, err := p.Read(e)
		if err != nil {
			return nil, fmt.Errorf("bufficons: %s: %w", s.Name, err)
		}
		changed, err := SetIcon(chunk, icon.Path())
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.Name, err)
		}
		entries = append(entries, dbpf.NewEntry{Type: ScriptType, Group: ModifiersGroup, Instance: inst, Data: changed})
	}
	out := dbpf.WritePackage(entries)
	if err := dbpf.CheckRoundTrip(out, entries); err != nil {
		return nil, err
	}
	return out, nil
}
