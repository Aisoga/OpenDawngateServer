package progress

import (
	"math"
	"reflect"
	"testing"
)

// The chance and k, the roll, the pick and the place of the skin among the items.
func TestSkinDrop(t *testing.T) {
	for _, tc := range []struct{ chance, k, want float64 }{
		{0.02, 1, 0.02}, {0.02, 0.5, 0.01}, {0, 1, 0}, {0.02, 0, 0}, {1, 1, 1}, {0.8, 2, 1}, {-1, 1, 0},
		{math.NaN(), 1, 0},
	} {
		if got := SkinDropChance(tc.chance, tc.k); math.Abs(got-tc.want) > 1e-12 {
			t.Errorf("SkinDropChance(%g, %g) = %g, want %g", tc.chance, tc.k, got, tc.want)
		}
	}
	r := &seq{v: []float64{0.5}}
	if RollSkinDrop(0, r) || r.i != 0 {
		t.Errorf("a chance of 0 dropped or drew (%d draws)", r.i)
	}
	if !RollSkinDrop(1, r) || r.i != 0 {
		t.Errorf("a chance of 1 didn't drop or drew (%d draws)", r.i)
	}
	if RollSkinDrop(0.01, &seq{v: []float64{0.01}}) || !RollSkinDrop(0.01, &seq{v: []float64{0.0099}}) {
		t.Error("the roll is not draw < chance")
	}
	if _, ok := PickSkin(0, r); ok {
		t.Error("a pick among none")
	}
	for draw, want := range map[float64]int{0: 0, 0.34: 1, 0.999: 2} {
		if got, ok := PickSkin(3, &seq{v: []float64{draw}}); !ok || got != want {
			t.Errorf("PickSkin(3) with %g = %d, want %d", draw, got, want)
		}
	}
	// the skin first; the last ordinary item gives way at five; the crafting currency follows the items kept
	dup := Item{CatalogID: 4, Duplicate: true, Alternate: 15}
	items, cc := WithSkin([]Item{{CatalogID: 1}, {CatalogID: 2}, {CatalogID: 3}, dup}, 99)
	if want := []Item{{CatalogID: 99}, {CatalogID: 1}, {CatalogID: 2}, {CatalogID: 3}}; !reflect.DeepEqual(items, want) || cc != 0 {
		t.Errorf("WithSkin of four: %v, %d CC", items, cc)
	}
	items, cc = WithSkin([]Item{dup}, 99)
	if len(items) != 2 || items[0].CatalogID != 99 || cc != 15 {
		t.Errorf("WithSkin of one duplicate: %v, %d CC", items, cc)
	}
	if items, cc = WithSkin(nil, 99); !reflect.DeepEqual(items, []Item{{CatalogID: 99}}) || cc != 0 {
		t.Errorf("WithSkin of a bag without items: %v, %d CC", items, cc)
	}
}
