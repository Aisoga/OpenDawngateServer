package skins

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/dbpf"
)

// The custom skins' effects (SKIN2b): a skin's own event def (content.SkinEvent) names effects of its own, which the
// shipped effect directory doesn't export. The client looks an effect name up by FNV-1 of the lower-cased name in the
// effect directory, Effects.package's type 0xEA5118B0, instance 0xC1195706, one per quality group 0x40450200 |
// quality (EffectsCollection_Read 0x006DE040; only that instance and the empty 0x4CF9B596 are loaded,
// 0x0096DE40), and the resource manager answers a key from the first package mounted, the packages of game\Data in
// name order. So EffectsPackage holds every quality group's directory byte for byte with one more export per new
// name, {the donor effect's index, FNV-1(name)}, before the exports' end marker: an alias of a shipped effect, nothing
// copied or changed. Its name sorts before Effects.package. The route is ART3d's (Rezen's effects on the branch rezen,
// the effect package's layout).
const (
	EffectsFile = "DG_CustomSkinsEffects.package"
	EffectsRel  = "game/Data/" + EffectsFile
	// EffectsSource is the shipped package the directories come from.
	EffectsSource  = "game/Data/Effects.package"
	effdirType     = 0xEA5118B0
	effdirInstance = 0xC1195706
)

// Aliases are the custom skins' effect aliases {new name, donor} (the events of look LookDonor), in content order.
func Aliases(skins []content.CustomSkin) [][2]string {
	var out [][2]string
	for _, s := range skins {
		for _, ev := range s.Events {
			if look, err := skinLook(ev); err != nil || look != content.LookDonor {
				continue
			}
			for _, a := range ev.Effects {
				out = append(out, [2]string{a.Name, a.Donor})
			}
		}
	}
	return out
}

// effdirExports reads an effect directory to its last byte: version 4, the component and aux sections ({u16 type,
// u16 version, u32 size}, 0xFFFF ends), visual effect version 1, the effects (VisualEffectDescription_Read
// 0x006FCBF0 and its blocks, VisualEffectBlock_Read 0x006FC710), then the exports {u32 effect index, u64 key} ended
// by index -1, the named exports (none) and the imports. Big-endian. It returns the exports, the offset of their end
// marker and the effect count (the rezen branch's weaver.effdirExports, art_fx.py's effdir_exports).
func effdirExports(d []byte) (exports [][2]uint64, end int, count uint32, err error) {
	p := 0
	u16 := func() uint16 {
		if p+2 > len(d) {
			err = errors.New("skins: effect directory truncated")
			return 0xFFFF
		}
		p += 2
		return binary.BigEndian.Uint16(d[p-2:])
	}
	u32 := func() uint32 {
		if p+4 > len(d) {
			err = errors.New("skins: effect directory truncated")
			return 0xFFFFFFFF
		}
		p += 4
		return binary.BigEndian.Uint32(d[p-4:])
	}
	skip := func(n int) { p += n }
	if u16() != 4 {
		return nil, 0, 0, errors.New("skins: effect directory version is not 4")
	}
	for section := 0; section < 2; section++ {
		for err == nil {
			if u16() == 0xFFFF {
				break
			}
			u16()
			skip(int(u32()))
		}
	}
	if u16() != 1 || err != nil {
		return nil, 0, 0, errors.New("skins: visual effect version is not 1")
	}
	count = u32()
	for i := uint32(0); i < count && err == nil && p <= len(d); i++ {
		skip(4 + 4 + 4 + 8 + 4 + 1)
		skip(4 * int(u32()))
		skip(12 + 4)
		blocks := u32()
		for b := uint32(0); b < blocks && err == nil && p <= len(d); b++ {
			skip(1 + 4 + 2 + 4 + 0x24 + 0xC + 1 + 1)
			skip(12 * int(u32()))
			skip(8*4 + 2 + 2 + 4 + 4)
		}
	}
	for err == nil {
		at := p
		idx := u32()
		if idx == 0xFFFFFFFF {
			end = at
			break
		}
		key := uint64(u32())<<32 | uint64(u32())
		if idx >= count {
			return nil, 0, 0, fmt.Errorf("skins: export %d points past the %d effects", idx, count)
		}
		exports = append(exports, [2]uint64{uint64(idx), key})
	}
	if u32() != 0xFFFFFFFF {
		return nil, 0, 0, errors.New("skins: the effect directory has named exports (not expected)")
	}
	skip(8 * int(u32()))
	if err != nil {
		return nil, 0, 0, err
	}
	if p != len(d) {
		return nil, 0, 0, fmt.Errorf("skins: the effect directory has %d bytes after its imports", len(d)-p)
	}
	return exports, end, count, nil
}

// aliasEffdir is the directory with an export {the donor's effect index, FNV-1(name)} appended per alias. A name
// already exported, a donor not exported, or a name given twice is refused.
func aliasEffdir(d []byte, aliases [][2]string) ([]byte, error) {
	exports, end, _, err := effdirExports(d)
	if err != nil {
		return nil, err
	}
	byKey := map[uint64]uint64{}
	for _, e := range exports { // a repeated key: the last index, as the Python tool reads it
		byKey[e[1]] = e[0]
	}
	var extra []byte
	seen := map[uint64]bool{}
	for _, a := range aliases {
		name, donor := uint64(bmdl.FNV1(a[0])), uint64(bmdl.FNV1(a[1]))
		if _, ok := byKey[name]; ok || seen[name] {
			return nil, fmt.Errorf("skins: effect %s is already exported", a[0])
		}
		seen[name] = true
		idx, ok := byKey[donor]
		if !ok {
			return nil, fmt.Errorf("skins: donor effect %s is not exported", a[1])
		}
		extra = binary.BigEndian.AppendUint32(extra, uint32(idx))
		extra = binary.BigEndian.AppendUint64(extra, name)
	}
	out := make([]byte, 0, len(d)+len(extra))
	out = append(out, d[:end]...)
	out = append(out, extra...)
	out = append(out, d[end:]...)
	back, _, _, err := effdirExports(out)
	if err != nil || len(back) != len(exports)+len(aliases) {
		return nil, errors.New("skins: the aliased directory does not read back")
	}
	return out, nil
}

// EffectsPackage is the added effect package for the custom skins' effects, made from the copy's own Effects.package
// (the whole file): each quality group's 0xC1195706 directory in the shipped order with the own effects' recoloured
// copies (ownEffdir, SKIN2c), the fire effects' copies of their whole trees (fireEffdir, SKIN2h) and the aliases
// (SKIN2b) appended, stored uncompressed. nil when no skin has effects of
// its own.
func EffectsPackage(effects []byte, skins []content.CustomSkin) ([]byte, error) {
	for _, s := range skins {
		for _, ev := range s.Events {
			if _, err := skinLook(ev); err != nil {
				return nil, err
			}
		}
	}
	aliases, owns := Aliases(skins), OwnEffects(skins)
	fires := make([][]FireEffect, len(skins))
	nFire := 0
	for i, s := range skins {
		f, err := FireEffects(s)
		if err != nil {
			return nil, err
		}
		fires[i] = f
		nFire += len(f)
	}
	if len(aliases)+len(owns)+nFire == 0 {
		return nil, nil
	}
	names := make([]string, 0, len(aliases)+len(owns))
	for _, a := range aliases {
		names = append(names, a[0])
	}
	for _, o := range owns {
		names = append(names, o.Name)
	}
	for _, f := range fires {
		for _, x := range f {
			names = append(names, x.Name)
		}
	}
	for _, n := range names {
		if n == "" || strings.TrimSpace(n) != n {
			return nil, fmt.Errorf("skins: bad effect name %q", n)
		}
	}
	pkg, err := dbpf.Parse(effects)
	if err != nil {
		return nil, fmt.Errorf("skins: Effects.package: %w", err)
	}
	var entries []dbpf.NewEntry
	for _, e := range pkg.Entries {
		if e.Type != effdirType || e.Instance != effdirInstance {
			continue
		}
		d, err := pkg.Read(e)
		if err != nil {
			return nil, fmt.Errorf("skins: Effects.package %08x: %w", e.Group, err)
		}
		if len(owns) > 0 {
			if d, err = ownEffdir(d, owns); err != nil {
				return nil, fmt.Errorf("skins: Effects.package group %08x: %w", e.Group, err)
			}
			if d, err = ownTrees(d, owns); err != nil { // the spawners and ribbons of the own effects
				return nil, fmt.Errorf("skins: Effects.package group %08x: %w", e.Group, err)
			}
		}
		for i, f := range fires { // SKIN2h
			if len(f) == 0 {
				continue
			}
			if d, err = fireEffdir(d, skins[i], f); err != nil {
				return nil, fmt.Errorf("skins: Effects.package group %08x: %w", e.Group, err)
			}
		}
		a, err := aliasEffdir(d, aliases)
		if err == nil { // SKIN2j: no index of the written directory may point past its table
			var l *fullLayout
			if l, err = readFull(a); err == nil {
				err = checkIndexes(a, l)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("skins: Effects.package group %08x: %w", e.Group, err)
		}
		entries = append(entries, dbpf.NewEntry{Type: e.Type, Group: e.Group, Instance: e.Instance, Data: a})
	}
	if len(entries) != 4 {
		return nil, fmt.Errorf("skins: Effects.package holds %d effect directories 0x%08X (build 854: 4)", len(entries), effdirInstance)
	}
	out := dbpf.WritePackage(entries)
	if err := dbpf.CheckRoundTrip(out, entries); err != nil {
		return nil, err
	}
	return out, nil
}
