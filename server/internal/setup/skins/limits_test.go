package skins

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"dawngate/server/internal/setup/skinlimit"
)

// TestRecipeLimits (SKINSEC): each bound of a paint recipe at the bound (read) and just past it (refused).
func TestRecipeLimits(t *testing.T) {
	layer := func(masks ...string) map[string]any { return map[string]any{"mask": masks} }
	layers := func(n int) []any {
		var out []any
		for i := 0; i < n; i++ {
			out = append(out, layer("all"))
		}
		return out
	}
	names := func(n, from int) []string {
		var out []string
		for i := 0; i < n; i++ {
			out = append(out, fmt.Sprintf("m%d", from+i))
		}
		return out
	}
	ramp := func(stops int) map[string]any {
		var s [][4]float64
		for i := 0; i < stops; i++ {
			s = append(s, [4]float64{float64(i) / float64(stops), 10, 20, 30})
		}
		return map[string]any{"lum": []float64{0, 1}, "stops": s}
	}
	overlays := func(n int) []any {
		var out []any
		for i := 0; i < n; i++ {
			out = append(out, map[string]any{"file": "o.png"})
		}
		return out
	}
	params := func(n, values int, v float32) map[string][]float32 {
		m := map[string][]float32{}
		for i := 0; i < n; i++ {
			var vs []float32
			for k := 0; k < values; k++ {
				vs = append(vs, v)
			}
			m[fmt.Sprintf("P%d", i)] = vs
		}
		return m
	}
	maskLayers := func(distinct int) []any { // distinct masks spread over layers of at most PaintNames each
		var out []any
		for i := 0; i < distinct; i += skinlimit.PaintNames {
			out = append(out, layer(names(min(skinlimit.PaintNames, distinct-i), i)...))
		}
		return out
	}
	L := skinlimit.PaintRadius
	cases := []struct {
		what     string
		at, past map[string]any
	}{
		{"layers", map[string]any{"layers": layers(skinlimit.PaintLayers)}, map[string]any{"layers": layers(skinlimit.PaintLayers + 1)}},
		{"overlays", map[string]any{"overlays": overlays(skinlimit.PaintOverlays)}, map[string]any{"overlays": overlays(skinlimit.PaintOverlays + 1)}},
		{"masks in a list", map[string]any{"layers": []any{layer(names(skinlimit.PaintNames, 0)...)}},
			map[string]any{"layers": []any{layer(names(skinlimit.PaintNames+1, 0)...)}}},
		{"minus in a list", map[string]any{"layers": []any{map[string]any{"mask": []string{"all"}, "minus": names(skinlimit.PaintNames, 0)}}},
			map[string]any{"layers": []any{map[string]any{"mask": []string{"all"}, "minus": names(skinlimit.PaintNames+1, 0)}}}},
		{"different masks", map[string]any{"layers": maskLayers(skinlimit.PaintMasks)}, map[string]any{"layers": maskLayers(skinlimit.PaintMasks + 1)}},
		{"stops", map[string]any{"layers": []any{map[string]any{"mask": []string{"all"}, "ramp": ramp(skinlimit.PaintStops)}}},
			map[string]any{"layers": []any{map[string]any{"mask": []string{"all"}, "ramp": ramp(skinlimit.PaintStops + 1)}}}},
		{"blur", map[string]any{"layers": []any{map[string]any{"mask": []string{"all"}, "fill": map[string]any{"blur": L}}}},
			map[string]any{"layers": []any{map[string]any{"mask": []string{"all"}, "fill": map[string]any{"blur": L + 1}}}}},
		{"rim", map[string]any{"layers": []any{map[string]any{"mask": []string{"all"}, "rim": map[string]any{"radius": L}}}},
			map[string]any{"layers": []any{map[string]any{"mask": []string{"all"}, "rim": map[string]any{"radius": L + 1}}}}},
		{"parameters", map[string]any{"material": params(skinlimit.Params, 1, 1)}, map[string]any{"material": params(skinlimit.Params+1, 1, 1)}},
		{"values", map[string]any{"material": params(1, skinlimit.ParamValues, 1)}, map[string]any{"material": params(1, skinlimit.ParamValues+1, 1)}},
		{"a value", map[string]any{"material": params(1, 1, skinlimit.ParamMax)}, map[string]any{"material": params(1, 1, skinlimit.ParamMax*1.001)}},
		{"strength", map[string]any{"layers": []any{map[string]any{"mask": []string{"all"}, "strength": 4}}},
			map[string]any{"layers": []any{map[string]any{"mask": []string{"all"}, "strength": 4.01}}}},
		{"gamma", map[string]any{"layers": []any{map[string]any{"mask": []string{"all"}, "ramp": map[string]any{"stops": [][4]float64{{0, 1, 1, 1}}, "gamma": 8}}}},
			map[string]any{"layers": []any{map[string]any{"mask": []string{"all"}, "ramp": map[string]any{"stops": [][4]float64{{0, 1, 1, 1}}, "gamma": 8.01}}}}},
		{"a stop", map[string]any{"layers": []any{map[string]any{"mask": []string{"all"}, "ramp": map[string]any{"stops": [][4]float64{{1, 255, 0, 0}}}}}},
			map[string]any{"layers": []any{map[string]any{"mask": []string{"all"}, "ramp": map[string]any{"stops": [][4]float64{{1, 256, 0, 0}}}}}}},
		{"a gate", map[string]any{"layers": []any{map[string]any{"mask": []string{"all"}, "gate": map[string]any{"hue": []float64{0, 360}, "feather": 180}}}},
			map[string]any{"layers": []any{map[string]any{"mask": []string{"all"}, "gate": map[string]any{"hue": []float64{0, 361}}}}}},
		{"a mask's name", map[string]any{"layers": []any{layer("a.b-c_d")}}, map[string]any{"layers": []any{layer("../skin")}}},
	}
	for _, c := range cases {
		for _, past := range []bool{false, true} {
			r := c.at
			if past {
				r = c.past
			}
			b, _ := json.Marshal(r)
			var rec paintRecipe
			if err := json.Unmarshal(b, &rec); err != nil {
				t.Fatal(err)
			}
			err := rec.check()
			if (err != nil) != past {
				t.Errorf("%s (past %v): %v", c.what, past, err)
			}
		}
	}
	// the planes: the largest recipe on a 1024 x 1024 texture (the largest a shaper's model draws in build 854) fits
	// (32 layers, 48 masks with "all": 85 planes, 340 MB), on 2048 x 1024 it doesn't
	big := paintRecipe{}
	b, _ := json.Marshal(map[string]any{"layers": append(maskLayers(skinlimit.PaintMasks-1), layers(skinlimit.PaintLayers-3)...)})
	json.Unmarshal(b, &big)
	if err := big.check(); err != nil {
		t.Fatal(err)
	}
	if err := planeBudget(&big, 1024, 1024); err != nil {
		t.Errorf("1024: %v", err)
	}
	if err := planeBudget(&big, 2048, 1024); err == nil || !strings.Contains(err.Error(), "at most 512 MB") {
		t.Errorf("2048 x 1024: %v", err)
	}
}

// TestPartsManifestLimits (SKINSEC): each bound of parts.json at the bound and just past it.
func TestPartsManifestLimits(t *testing.T) {
	list := func(n int, f string) []string {
		var out []string
		for i := 0; i < n; i++ {
			out = append(out, fmt.Sprintf(f, i))
		}
		return out
	}
	swells := func(n int, c, s float64) []any {
		var out []any
		for i := 0; i < n; i++ {
			out = append(out, map[string]any{"bone": "b", "centre": []float64{c, 0, 0}, "scale": []float64{s, 0, 0}})
		}
		return out
	}
	base := func(k string, v any) map[string]any {
		m := map[string]any{"mesh": "pieces", "parts": []string{"a.json"}}
		m[k] = v
		return m
	}
	cases := []struct {
		what     string
		at, past map[string]any
	}{
		{"pieces", base("parts", list(skinlimit.Pieces, "p%d.json")), base("parts", list(skinlimit.Pieces+1, "p%d.json"))},
		{"a piece twice", base("parts", []string{"a.json", "b.json"}), base("parts", []string{"a.json", "A.json"})},
		{"drop", base("drop", list(skinlimit.DropBones, "b%d")), base("drop", list(skinlimit.DropBones+1, "b%d"))},
		{"swells", base("swell", swells(skinlimit.Swells, 0, 0.1)), base("swell", swells(skinlimit.Swells+1, 0, 0.1))},
		{"a swell's scale", base("swell", swells(1, 0, skinlimit.SwellMax)), base("swell", swells(1, 0, skinlimit.SwellMax+0.01))},
		{"a swell's shrink", base("swell", swells(1, 0, skinlimit.SwellMin)), base("swell", swells(1, 0, skinlimit.SwellMin-0.01))},
		{"a swell's centre", base("swell", swells(1, skinlimit.Coord, 0)), base("swell", swells(1, skinlimit.Coord+0.1, 0))},
		{"the mesh's name", base("mesh", strings.Repeat("m", skinlimit.MeshName)), base("mesh", strings.Repeat("m", skinlimit.MeshName+1))},
		{"the mesh's characters", base("mesh", "a_B9"), base("mesh", "../../x")},
		{"a material value", base("material", map[string][]float32{"EmissiveLevel": {skinlimit.ParamMax}}),
			base("material", map[string][]float32{"EmissiveLevel": {3e38}})},
	}
	for _, c := range cases {
		for _, past := range []bool{false, true} {
			m := c.at
			if past {
				m = c.past
			}
			b, _ := json.Marshal(m)
			_, err := decodeManifest(b, "parts")
			if (err != nil) != past {
				t.Errorf("%s (past %v): %v", c.what, past, err)
			}
		}
	}
}
