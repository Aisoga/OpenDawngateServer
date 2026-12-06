# Skin package fixtures

Our own tiny skin packages for the skin compiler's tests (`server/internal/setup/skinc`); every picture and `.glb` is
generated (`fixtures_test.go`, `go test ./internal/setup/skinc -run 'TestFixturePictures|TestFixtureGLBs' -update`
writes them), every JSON file is written by hand. No game bytes.

- `good/kindra_swap`: one texture dropped in (`knife.png`: stripes across the middle, transparent elsewhere).
- `good/kindra_kit`: texts, tint, recolours, a painted blade, a piece of geometry and a card.
- `good/kindra_fx`: ability effects in format 1 (`effects.json`): the mantle's smoke recoloured, the basic hit a fire
  copy two events share.
- `good/kindra_fxrules`, `good/basko_fxrules`: ability effect colours in format 2 (rules), Kindra's with an own effect
  texture (`effects/vfx_bubble.png`).
- `good/kindra_geo`: a piece of geometry as a `.glb` (`parts/box.glb`: a box on a stub one-bone armature with a small
  texture of its own).
- `bad/<rule>/<name>`: a package that fails exactly that rule (`skinc rules` lists them).

Every `good/` package passes the rules that need no game (`skinc check --set good`, `TestGoodFixtures`). With a game
copy, `good/kindra_geo`'s box is refused by `parts.bind` on purpose: its armature is a stub at the origin, not the
shaper's bind pose, so that no game data sits in the fixtures; the game tests make their own boxes on the real
skeleton (`geo_test.go`). Checked as one set with a game copy, the five Kindra packages also meet the five-skin limit:
the ones past Kindra's two free places are `skipped`.

The empty package, the limits, a catalog id collision and the five-skin limit are made by the tests.
