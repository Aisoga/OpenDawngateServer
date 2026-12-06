package skins

import (
	"fmt"
	"testing"
)

// Kindra's body is mesh 0 and material 0 with the hero layout, and its flat normal texel is parts.go's flatNormal
// (the constant SKIN5b took from her map: SKINPKG3 derives it per shaper the same way).
func TestBodyGame(t *testing.T) {
	raw, err := gameArchive(t)("ShadowAssassin.snap")
	if err != nil {
		t.Fatal(err)
	}
	b, err := BodyOf(raw, "Heroes/ShadowAssassin/default/models/Shadow_Assassin.bmdl")
	if err != nil {
		t.Fatal(err)
	}
	if b.Mesh != 0 || b.Material != 0 || b.Meshes != 4 || !b.Decl || b.FlatNormal != flatNormal ||
		b.Diffuse != "Shadow_Assassin_D.dds" || b.Specular != "Shadow_Assassin_S.dds" || b.Normal != "Shadow_Assassin_N.dds" {
		t.Errorf("%+v", b)
	}
	// a backslashed model path reads the same file (SlashPath)
	b2, err := BodyOf(raw, `Heroes\ShadowAssassin\default\models\Shadow_Assassin.bmdl`)
	if err != nil || b2 != b {
		t.Errorf("%+v %v", b2, err)
	}
}

func TestSkinTags(t *testing.T) {
	for _, c := range []struct{ in, want []any }{
		{[]any{"ShadowAssassin.CollectionTag", "Assassin.CollectionTag", "Melee.CollectionTag"}, []any{"ShadowAssassin.CollectionTag", "Assassin.CollectionTag"}},
		{[]any{"DeepOne.CollectionTag", "East.CollectionTag", "Shorewind.CollectionTag", "Assassin.CollectionTag"}, []any{"DeepOne.CollectionTag", "Assassin.CollectionTag"}},
		{[]any{"Outlaw.CollectionTag", "Nine.CollectionTag", "Ottrekin.CollectionTag", "Ranged_Carry.CollectionTag"}, []any{"Outlaw.CollectionTag", "Ranged_Carry.CollectionTag"}},
		{[]any{"Weaver.CollectionTag"}, []any{"Weaver.CollectionTag"}},
	} {
		if got := skinTags(c.in); fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%v: %v", c.in, got)
		}
	}
	if SlashPath(`Heroes\Gunman\default\models\gunman.bmdl`) != "Heroes/Gunman/default/models/gunman.bmdl" {
		t.Error("SlashPath")
	}
	if m := medians([]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}); m != [4]byte{5, 6, 7, 8} {
		t.Errorf("medians %v", m)
	}
}
