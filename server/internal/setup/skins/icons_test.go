package skins

import (
	"bytes"
	"strings"
	"testing"
	"testing/fstest"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/dds"
)

// A card's recipe paints the DDS and keeps its format and alpha: only the masked first pixel takes the ramp's red;
// a picture's recipe with a material or an emit is refused.
func TestPaintIcon(t *testing.T) {
	rec := `{"layers": [{"name": "red", "mask": ["m"], "ramp": {"lum": [0, 1], "stops": [[0, 255, 0, 0], [1, 255, 0, 0]]}}]}`
	fsys := fstest.MapFS{
		"x/r.json":   {Data: []byte(rec)},
		"x/m.png":    {Data: greyPNG(t, 4, 4, append([]uint8{255}, make([]uint8, 15)...))},
		"x/bad.json": {Data: []byte(`{"layers": [{"name": "e", "mask": ["m"], "emit": 0.5}]}`)},
		"x/mat.json": {Data: []byte(`{"layers": [], "material": {"EmissiveLevel": [1]}}`)},
	}
	sp := &content.SkinPaint{Dir: "x", FS: fsys}
	pt := &content.PaintTexture{Recipe: "r.json"}
	rgba := make([]byte, 4*4*4)
	for i := 0; i < 16; i++ {
		copy(rgba[4*i:], []byte{60, 50, 40, byte(10 * i)})
	}
	src, err := dds.Encode(4, 4, rgba, "argb", 1)
	if err != nil {
		t.Fatal(err)
	}
	out, err := paintIcon(sp, pt, src)
	if err != nil {
		t.Fatal(err)
	}
	oi, _ := dds.ReadInfo(src)
	ni, _ := dds.ReadInfo(out)
	_, _, px, _ := dds.Decode(out)
	if oi != ni || len(out) != len(src) || !bytes.Equal(px[:4], []byte{255, 0, 0, 0}) || !bytes.Equal(px[4:], rgba[4:]) {
		t.Errorf("DDS: %+v (shipped %+v), pixels %v", ni, oi, px[:8])
	}
	for _, bad := range []string{"bad.json", "mat.json"} {
		if _, err := paintIcon(sp, &content.PaintTexture{Recipe: bad}, src); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

// The shipped portrait and minimap icon every skin of Kindra names (the default's: The Nine and the Alchemist name
// them too), and the default's card.
const (
	kindraPortrait = "Heroes/ShadowAssassin/default/ui/Textures/shadowassassin_portrait.dds"
	kindraMinimap  = "Heroes/ShadowAssassin/shared/Images/ShadowAssassin_minimap.tga"
	kindraCard     = "heroes/ShadowAssassin/default/ui/textures/ShadowAssassin_purchase.dds"
)

// checkIconData: a custom skin's iconData (as JSON) names the default's portrait and minimap icon and its own card
// in its folder (the user, 2026-12-05: every skin keeps its shaper's default portrait and minimap icon).
func checkIconData(t *testing.T, iconData, folder string) {
	t.Helper()
	ic := strings.ReplaceAll(iconData, " ", "")
	for _, want := range []string{
		`"largeIcon":"` + kindraPortrait + `"`,
		`"minimapIcon":"` + kindraMinimap + `"`,
		`"purchaseIcon":"Heroes/ShadowAssassin/` + folder + `/ui/Textures/shadowassassin_purchase.dds"`,
	} {
		if !strings.Contains(ic, want) {
			t.Errorf("iconData %s: no %s", iconData, want)
		}
	}
}

func ddsInfo(b []byte) dds.Info {
	in, _ := dds.ReadInfo(b)
	return in
}
