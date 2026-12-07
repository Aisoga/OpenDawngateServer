package economy

import (
	"reflect"
	"testing"

	"dawngate/server/internal/content"
)

// ids lists the items' catalogIDs.
func ids(items []content.Item) []uint32 {
	var out []uint32
	for _, it := range items {
		out = append(out, it.CatalogID)
	}
	return out
}

// The skin drop's candidates: sold and not owned, by the ownership rule; never default, held, withheld or a
// non-cosmetic; nothing with the economy off; the caller's limit applies.
func TestDroppable(t *testing.T) {
	c := withCustom()
	// Eastern Harmony default, Frost Ember held, the custom skin ember_glow sold (ember_coal stays held)
	on := build(t, c, Settings{On: true, File: parse(t,
		"Eastern Harmony = default\nFrost Ember = held\n[custom]\nember_glow = 900\n")})
	all := func(content.Item) bool { return true }
	for _, tc := range []struct {
		name  string
		tb    *Table
		h     Holder
		allow func(content.Item) bool
		want  []uint32
	}{
		{"a new account: every sold skin and ward, the sold custom skin", on, Holder{}, nil,
			[]uint32{idAsh, idEmber}},
		{"wards only: none sold left (the lantern default, east default, the waystone held)", on, Holder{},
			func(it content.Item) bool { return it.ItemType == content.ItemWardSkin }, nil},
		{"a row is owned: no duplicate", on, Holder{Items: map[uint32]uint32{idAsh: 1}}, all, []uint32{idEmber}},
		{"an admin owns every cosmetic", on, Holder{Admin: true}, all, nil},
		{"a free custom skin is owned", on, Holder{Covers: func(it content.Item) bool { return it.Name == "ember_glow" }},
			all, []uint32{idAsh}},
		{"the caller's limit: the client lacks the custom skin", on, Holder{},
			func(it content.Item) bool { return !it.Custom }, []uint32{idAsh}},
		{"the economy off: nothing sold", Off(c), Holder{}, all, nil},
	} {
		if got := ids(tc.tb.Droppable(tc.h, tc.allow)); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	// a sold ward drops; a held or default one never
	wards := build(t, c, Settings{On: true})
	got := ids(wards.Droppable(Holder{}, func(it content.Item) bool { return it.ItemType == content.ItemWardSkin }))
	if !reflect.DeepEqual(got, []uint32{idEast}) {
		t.Errorf("wards with the first prices: %v, want only Eastern Harmony", got)
	}
}
