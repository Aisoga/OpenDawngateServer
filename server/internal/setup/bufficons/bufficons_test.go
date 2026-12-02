package bufficons

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/luac"
	"dawngate/server/internal/setup/pytext"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/testgame"
)

func digest(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// The scripts' instance keys as build 854's ServerData.package holds them.
var shippedInstances = map[string]uint32{
	"modifier_Jungle_GreenBuff":                  0xB1682E5D,
	"modifier_Jungle_BlueBuff":                   0xE509898E,
	"modifier_Jungle_BlueBuff_BonusHaste":        0xD291F26F,
	"modifier_Jungle_OrangeBuff":                 0xF6867208,
	"modifier_Jungle_OrangeBuff_DamageReduction": 0xE0822DCB,
	"modifier_Parasite_MajorBuff":                0x70F251F3,
	"modifier_Parasite_MinorBuff":                0x402D652F,
	"modifier_MM_BlueBuff":                       0x3FFD7829,
	"modifier_MM_GreenBuff":                      0x4C1909F0,
	"modifier_MM_OrangeBuff":                     0xF04B711B,
	"modifier_MM_Deer_MajorBuff":                 0x08D2226F,
}

func TestKeys(t *testing.T) {
	if got := pytext.FNV1([]byte("lua")); got != ScriptType {
		t.Errorf("FNV-1 of lua %08X, ScriptType %08X", got, ScriptType)
	}
	if got := pytext.FNV1([]byte("modifiers")); got != ModifiersGroup {
		t.Errorf("FNV-1 of modifiers %08X, ModifiersGroup %08X", got, ModifiersGroup)
	}
	if len(Scripts) != len(shippedInstances) {
		t.Errorf("%d scripts, %d shipped instances", len(Scripts), len(shippedInstances))
	}
	for _, s := range Scripts {
		if want, ok := shippedInstances[s.Name]; !ok || ScriptInstance(s.Name) != want {
			t.Errorf("%s: instance %08X, shipped %08X", s.Name, ScriptInstance(s.Name), want)
		}
	}
}

func TestTables(t *testing.T) {
	used := map[string]bool{}
	for _, s := range Scripts {
		if _, ok := iconByName(s.Icon); !ok {
			t.Errorf("%s: no icon %s", s.Name, s.Icon)
		}
		used[s.Icon] = true
	}
	names := map[string]bool{}
	for _, i := range Icons {
		if names[i.Name] {
			t.Errorf("icon %s twice", i.Name)
		}
		names[i.Name] = true
		if !used[i.Name] {
			t.Errorf("icon %s is used by no script", i.Name)
		}
		if len(i.Path()) > maxIconPath {
			t.Errorf("%s: path longer than %d", i.Path(), maxIconPath)
		}
	}
}

// The colour maths is colorsys's: a few values Python gives.
func TestHSV(t *testing.T) {
	for _, c := range []struct{ r, g, b, h, s, v float64 }{
		{1, 0, 0, 0, 1, 1}, {0, 1, 0, 1.0 / 3, 1, 1}, {0, 0, 1, 2.0 / 3, 1, 1},
		{0.2, 0.4, 0.6, 7.0 / 12, 2.0 / 3, 0.6}, {0.5, 0.5, 0.5, 0, 0, 0.5}, {0.6, 0.2, 0.4, 11.0 / 12, 2.0 / 3, 0.6},
	} {
		h, s, v := rgbToHSV(c.r, c.g, c.b)
		if math.Abs(h-c.h) > 1e-12 || math.Abs(s-c.s) > 1e-12 || math.Abs(v-c.v) > 1e-12 {
			t.Errorf("rgbToHSV(%v, %v, %v) = %v, %v, %v; want %v, %v, %v", c.r, c.g, c.b, h, s, v, c.h, c.s, c.v)
		}
		r, g, b := hsvToRGB(h, s, v)
		if math.Abs(r-c.r) > 1e-12 || math.Abs(g-c.g) > 1e-12 || math.Abs(b-c.b) > 1e-12 {
			t.Errorf("hsvToRGB back %v, %v, %v; want %v, %v, %v", r, g, b, c.r, c.g, c.b)
		}
	}
}

// madeUpChunk is a stripped Lua 5.1 chunk in the game's format: a main function whose constants are the script's
// name, the placeholder icon, 150 and true (code: LOADK, SETGLOBAL, RETURN). Nothing in it comes from the game.
func madeUpChunk(name string) []byte {
	le := binary.LittleEndian
	b := []byte("\x1bLuaQ\x00\x01\x04\x04\x04\x04\x00")
	b = le.AppendUint32(b, 0)                     // source: none
	b = le.AppendUint32(le.AppendUint32(b, 0), 0) // line defined, last line
	b = append(b, 0, 0, 2, 2)                     // upvalues, parameters, vararg, max stack
	b = le.AppendUint32(b, 3)
	for _, ins := range []uint32{1 | 1<<14, 7, 30 | 1<<23} {
		b = le.AppendUint32(b, ins)
	}
	b = le.AppendUint32(b, 4)
	b = append(b, stringConstant(name)...)
	b = append(b, stringConstant(Placeholder)...)
	b = le.AppendUint32(append(b, 3), math.Float32bits(150))
	b = append(b, 1, 1)
	for range 4 { // protos, line info, locals, upvalue names
		b = le.AppendUint32(b, 0)
	}
	return b
}

func TestSetIcon(t *testing.T) {
	in := madeUpChunk("modifier_Test")
	out, err := SetIcon(in, IconDir+"Buff_Green.dds")
	if err != nil {
		t.Fatal(err)
	}
	f, err := luac.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Constants[1]; got != luac.Value(IconDir+"Buff_Green.dds") {
		t.Errorf("constant 1 %v", got)
	}
	if len(out) != len(in)+len(IconDir+"Buff_Green.dds")-len(Placeholder) {
		t.Errorf("length %d from %d", len(out), len(in))
	}
	if _, err := SetIcon(out, IconDir+"Buff_Blue.dds"); err == nil {
		t.Error("a chunk without the placeholder was changed")
	}
	twice := bytes.Replace(in, stringConstant("modifier_Test"), stringConstant(Placeholder), 1)
	if _, err := SetIcon(twice, IconDir+"Buff_Blue.dds"); err == nil {
		t.Error("a chunk with the placeholder twice was changed")
	}
	if _, err := SetIcon(in, strings.Repeat("x", maxIconPath+1)); err == nil {
		t.Error("an icon path of 128 bytes was taken")
	}
}

// madeUpIcon is a 128 × 128 blue picture with gradients (not the game's), as the placeholder's .dds.
func madeUpIcon() []byte {
	px := make([]byte, iconSize*iconSize*4)
	for y := range iconSize {
		for x := range iconSize {
			k := (y*iconSize + x) * 4
			px[k], px[k+1], px[k+2], px[k+3] = byte(x/4), byte(96+y/2), byte(160+x/2-y/4), 255
		}
	}
	raw, err := dds.Encode(iconSize, iconSize, px, "argb", 0)
	if err != nil {
		panic(err)
	}
	return raw
}

func madeUpAlpha() []byte {
	return snap.Pack([]snap.File{{Name: "heroes/Alpha/shared/ui/textures/alpha_q_active_full.dds", Data: []byte("other")},
		{Name: "heroes/Alpha/shared/ui/textures/alpha_e_active_full.dds", Data: madeUpIcon()}})
}

func madeUpServerData() []byte {
	entries := []dbpf.NewEntry{{Type: ScriptType, Group: ModifiersGroup, Instance: 1, Data: madeUpChunk("other")}}
	for _, s := range Scripts {
		entries = append(entries, dbpf.NewEntry{Type: ScriptType, Group: ModifiersGroup,
			Instance: uint64(ScriptInstance(s.Name)), Data: madeUpChunk(s.Name)})
	}
	return dbpf.WritePackage(entries)
}

const (
	madeUpSnapSHA    = "020c018c7cde957a4e140cd8a1b5a2052161adc2552a20655e8d8e0f6ea79b37"
	madeUpPackageSHA = "a40ce5ba5dd284d163be123a877c1aef5a0f4dfd9f732bb42563e977ab4f96f8"
)

func TestBuildSnapMadeUp(t *testing.T) {
	out, err := BuildSnap(madeUpAlpha())
	if err != nil {
		t.Fatal(err)
	}
	if got := digest(out); got != madeUpSnapSHA {
		t.Errorf("the archive from the made-up Alpha.snap: SHA-256 %s, pinned %s", got, madeUpSnapSHA)
	}
	checkSnap(t, out)
}

func TestBuildPackageMadeUp(t *testing.T) {
	in := madeUpServerData()
	out, err := BuildPackage(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := digest(out); got != madeUpPackageSHA {
		t.Errorf("the package from the made-up ServerData.package: SHA-256 %s, pinned %s", got, madeUpPackageSHA)
	}
	checkPackage(t, in, out)
}

// checkSnap reads the archive back: the six icons in order at their paths, each a 128 × 128 A8R8G8B8 .dds with five
// levels, as the placeholder.
func checkSnap(t *testing.T, out []byte) {
	t.Helper()
	a, err := snap.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Entries) != len(Icons) {
		t.Fatalf("%d entries, want %d", len(a.Entries), len(Icons))
	}
	for k, e := range a.Entries {
		if e.Name != Icons[k].Path() {
			t.Errorf("entry %d %s, want %s", k, e.Name, Icons[k].Path())
		}
		raw, err := a.Read(e)
		if err != nil {
			t.Fatal(err)
		}
		info, err := dds.ReadInfo(raw)
		if err != nil {
			t.Fatal(err)
		}
		if info.W != iconSize || info.H != iconSize || info.Mips != 5 || info.Format != "argb" {
			t.Errorf("%s: %+v", e.Name, info)
		}
	}
}

// checkPackage reads the package back: the eleven scripts in order under their keys, each the source's chunk with
// its icon's path (SetIcon checks that nothing else changed).
func checkPackage(t *testing.T, in, out []byte) {
	t.Helper()
	src, err := dbpf.Parse(in)
	if err != nil {
		t.Fatal(err)
	}
	p, err := dbpf.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Entries) != len(Scripts) {
		t.Fatalf("%d entries, want %d", len(p.Entries), len(Scripts))
	}
	shipped := map[uint64][]byte{}
	for _, e := range src.Entries {
		b, err := src.Read(e)
		if err != nil {
			t.Fatal(err)
		}
		shipped[e.Instance] = b
	}
	for k, e := range p.Entries {
		s := Scripts[k]
		if e.Type != ScriptType || e.Group != ModifiersGroup || e.Instance != uint64(ScriptInstance(s.Name)) {
			t.Errorf("entry %d: %s, want %s's", k, e.Key(), s.Name)
		}
		got, err := p.Read(e)
		if err != nil {
			t.Fatal(err)
		}
		icon, _ := iconByName(s.Icon)
		want, err := SetIcon(shipped[e.Instance], icon.Path())
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s: the stored chunk isn't the shipped one with %s", s.Name, icon.Path())
		}
	}
}

// TestBuildGame makes both files from build 854's own files (skipped without the game). With BUFFICONS_PNG set to a
// folder it also writes the six pictures there as PNGs, to look at.
func TestBuildGame(t *testing.T) {
	alpha := testgame.Read(t, "Alpha.snap")
	serverData := testgame.Read(t, "ServerData.package")
	s, err := BuildSnap(alpha)
	if err != nil {
		t.Fatal(err)
	}
	if got := digest(s); got != Game854SnapSHA256 {
		t.Errorf("%s from build 854: SHA-256 %s, pinned %s", SnapFile, got, Game854SnapSHA256)
	}
	checkSnap(t, s)
	p, err := BuildPackage(serverData)
	if err != nil {
		t.Fatal(err)
	}
	if got := digest(p); got != Game854PackageSHA256 {
		t.Errorf("%s from build 854: SHA-256 %s, pinned %s", PackageFile, got, Game854PackageSHA256)
	}
	checkPackage(t, serverData, p)
	if dir := os.Getenv("BUFFICONS_PNG"); dir != "" {
		a, _ := snap.Parse(s)
		for _, e := range a.Entries {
			raw, _ := a.Read(e)
			w, h, px, err := dds.Decode(raw)
			if err != nil {
				t.Fatal(err)
			}
			img := &image.NRGBA{Pix: px, Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				t.Fatal(err)
			}
			name := filepath.Join(dir, strings.TrimSuffix(filepath.Base(e.Name), ".dds")+".png")
			if err := os.WriteFile(name, buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
