# Skin packages (format 1)

A custom skin is a **skin package**: a folder whose files describe a new look for one shaper. This page is the format's reference for people who make skins and for tools that write them. Operators install packages as described in [hosting.md](../hosting.md#custom-skins), players in [playing.md](../playing.md#custom-skins).

- [The idea](#the-idea)
- [The name](#the-name)
- [The files](#the-files)
- [skin.json](#skinjson)
- [Textures](#textures)
- [Paint, geometry and effects](#paint-geometry-and-effects)
- [The compiler, skinc](#the-compiler-skinc)
- [The rules](#the-rules)
- [The limits](#the-limits)
- [The shapers](#the-shapers)
- [Ids and versions](#ids-and-versions)

## The idea

- **A package holds only its maker's work.** Everything else (the shaper's model, its textures, its effects, its sounds) comes from the player's own untouched copy of the game when the setup builds the skin. A texture a maker drew over the game's own travels as its difference to that texture (`skinc pack`), so no package carries a picture of the game.
- **Every file adds one thing, and an empty folder is a skin too:** a copy of the shaper's base skin under a name of its own (its title `Kindra (kindra_example)`, its card label the part after the shaper's prefix, its description `A custom skin of Kindra.`), with the base skin's model, textures, tint, effects, sounds and card.
- **The compiler is the only way in.** `skinc` checks a package against a fixed list of rules and builds it the same way on every machine; the setup of `Start-Server.exe` and `Start-Client.exe` uses it, and so does skin delivery, which checks every package it downloads on the player's machine and keeps it only when it builds to the server's version. A file or a value the compiler doesn't know is refused, not ignored.
- **What a skin can't change:** a skin keeps its shaper's portrait, minimap icon and sounds; its only picture of its own is its card. Abilities, numbers and hit boxes are the shaper's.

## The name

The folder's name is the skin's name, `<shaper>_<skin>`, for example `kindra_example`:

- lower-case letters, digits and `_`, a letter first, at most 48 characters, no `__` and no `_` at the end;
- `<shaper>` is the shaper's display name in lower case without spaces or punctuation (`kindra`, `flinsgtbuttersworth`) or its key (`shadowassassin`); `skinc shapers` lists both, and [The shapers](#the-shapers) below. A name that starts with neither may name its shaper in `skin.json` (`"shaper": "Kindra"`);
- not a name the game has (a skin, item or event of the game, or one ending `_default` or `_dollghost`);
- the part after the shaper's prefix is the skin's folder inside the game: it may not be `default`, `shared` or one of the shaper's own skins' folders (so `kindra_thenine` is refused), and two skins of one shaper on one server need different folders (`kindra_gold` and `shadowassassin_gold` can't both be offered).

The name is the skin's identity everywhere: in grants on the admin page, in `custom_skins` and `skins_free`, in delivery and in the logs.

## The files

The compiler reads only these; anything else in the folder is an error (`files.unknown`).

| In the folder | What it does |
|---|---|
| nothing | The shaper's base skin as a skin of its own (above). |
| `skin.json` | The skin's texts, tint, colour shifts and painted textures ([below](#skinjson)). |
| `<texture>.png` | One of the shaper's textures replaced: the game's file name without `.dds` (any case), or `diffuse.png` / `specular.png` for the body's two maps. The same size as the game's texture. Laid over it by its alpha: opaque replaces, transparent keeps the game's, in between blends; the texture's own alpha channel stays the game's. |
| `<texture>.delta.png` | The same texture in the packed form `skinc pack` writes: alpha 0 keeps the game's texel, alpha 255 adds the file's RGB to the game's (modulo 256); no other alpha. A texture comes in once, in one of the two forms. |
| `card.png` | The skin's card in shaper select and the Collection: the base card's size exactly (Kindra's is 64 × 128). Its outermost ring of pixels is replaced by the base card's frame and its alpha is dropped. Without it the card is the base skin's (or the base card with `skin.json`'s colour shift for the card, or a painted card). |
| `paint/` | Paint recipes (`.json`) and their masks and overlays (`.png`), used only where `skin.json` names a recipe. |
| `parts/` | Extra geometry: `.glb` files, or a `parts.json` with its pieces and atlas pictures ([below](#paint-geometry-and-effects)). |
| `effects.json` | Other colours for the shaper's ability effects ([below](#paint-geometry-and-effects)). |
| `effects/` | Pictures that replace textures the recoloured effects draw (`effects/<texture>.png`). |

File names are `A-Z a-z 0-9 _ . -`, a letter or digit first, at most 64 characters, unique in any case; the format's own names (`skin.json`, `paint/`, `.png`) are written in lower case. Only one level of folders. A `delivered.txt` at the top is skin delivery's note of where a package came from; the compiler skips it.

## skin.json

One JSON object, UTF-8 without a byte-order mark, member names in lower case. Every member is optional; an unknown member, a member twice or a wrong type is an error.

| Member | Value |
|---|---|
| `format` | `1` |
| `title` | The skin's name in the Collection and on the skin page, 1-40 characters. Default: `<shaper> (<name>)`. |
| `short` | The label on its card, 1-24 characters. Default: the part of the name after the shaper's prefix. |
| `about` | Its description, 1-400 characters. Default: `A custom skin of <shaper>.` |
| `shaper` | The shaper (its key or display name), needed only when the name doesn't start with it. |
| `tint` | Three numbers 0..1 the whole model is multiplied by. Default: the base skin's. |
| `recolor` | Hue shifts: `diffuse` (every texture of the model but its specular and normal maps), `specular`, `card` (without it, the card takes `diffuse`). Each is an object, below. |
| `paint` | A list of at most 16 `{"texture": "<a base texture of the diffuse slot>", "specular": "<that material's specular map>", "recipe": "<a recipe in paint/>"}` (`specular` optional). |
| `card_recipe` | A recipe in `paint/` that paints the card. |

The texts take letters, digits, spaces and plain punctuation only: no markup, placeholders, control or format characters.

**A colour shift** (`recolor.diffuse`, `.specular`, `.card`, and the effects' windows) moves one window of hues onto another:

| Member | Value | Default |
|---|---|---|
| `hue` | `[from, to]`, the hues it takes (degrees 0..360, rising) | required |
| `to` | `[from, to]`, the hues they become (-360..720), mapped linearly | required |
| `chroma` | `[low, high]` 0..1, rising: pixels below `low` (greys, near-blacks) stay, above `high` shift fully | `[0.04, 0.1]` |
| `feather` | degrees 0..180 over which the shift fades out beyond the window | `0` |
| `sat_scale`, `sat_add` | saturation becomes `min(1, s × sat_scale + sat_add)`; 0..4 and -1..1 | `1`, `0` |
| `lift` | value becomes `1 - (1 - v)^lift`, 0.05..8 (above 1 brightens the mid-tones) | `1` |

## Textures

`skinc textures --copy <game> --out <folder> <shaper>` writes the shaper's base textures as PNG from your own game files, with the card as `card.png`: draw over them and drop the result into the package under the same name. `skinc shapers --json` names each shaper's body textures (its `diffuse` and `specular`). A dropped-in PNG must be the texture's size (`textures.size`). Before you hand a package to anyone, `skinc pack` turns every whole texture into its `.delta.png`; both forms build the same skin.

## Paint, geometry and effects

**Paint recipes** (`paint/*.json`) paint a texture from the game's own: `layers` (each with masks from `paint/`, an optional colour gate, and a colour ramp, a fill, a rim light, a specular ramp or a glow), `overlays` (PNG pictures laid over it) and `material` (parameters of the painted texture's material). The structures are `paintRecipe` and its parts in `server/internal/setup/skins/paint.go`.

**Geometry** (`parts/`) adds pieces to the shaper's body, skinned to the shaper's own bones by name:

- Start from `skinc export --copy <game> <shaper> <out.glb>`: the shaper's body and skeleton in its bind pose, as glTF binary, from your own game files (for your own use; never put it into a package). Model the pieces on that armature without moving, rotating or scaling it, and export them as `.glb` into `parts/`.
- A `.glb` may hold only skinned triangle meshes, their armature and embedded PNG textures: no cameras, lights, animations, morph targets, external files or extensions (shading-only material extensions are ignored). Every vertex has at most 4 bone weights summing to 1; every piece has a UV map. A piece on a limb should take only its own side's bones (`parts.sides` warns otherwise).
- The compiler packs the `.glb` files' textures into one atlas. A folder with a `parts.json` instead names its pieces (our own JSON form), its atlas pictures and the body parts to hide (`drop`: bones whose parts of the body are dropped) or reshape (`swell`); see `partsManifest` in `server/internal/setup/skins/parts.go`.
- `skinc check --copy <game> --clearance <package>` also reports pieces that sink into the body in the shaper's animations (warnings).

**Effects** (`effects.json`) recolour the shaper's ability effects. Format 2 (the rule form) is the one to write:

```json
{"format": 2,
 "recolor": [{"hue": [255, 320], "to": [20, 40]}],
 "smoke": {"hue": 36, "sat": 0.08, "value": [0.09, 0.17]},
 "overrides": [{"ability": "q", "keep": true}]}
```

- `recolor`: up to 8 colour shifts (as in `skin.json`) applied to every effect of the shaper;
- `smoke`: the colour dark smoke takes (`hue`, `sat`, `value` from black to the band's top, `below` the band's top, 0.42 by default);
- `overrides`: up to 64, each for one `ability` or one `effect` (by its name), with `keep` (the game's colours), its own `recolor` and `smoke`, or `no_smoke`; an effect's override wins over its ability's;
- `effects/<texture>.png`: a texture the recoloured effects draw, replaced (its size, laid over by alpha like a texture drop).

`skinc effects --copy <game> <shaper>` lists a shaper's abilities, effects and textures and says when the shaper can't take effect colours. Format 1 writes every event and effect out instead (the structures `SkinEvent` and `SkinFire` in `server/internal/content`); it is kept for older packages. The compiler warns (`effects.advice`) about colours the game draws badly, such as a warm, pale smoke that reads khaki over the grass.

Set `fire.flame_particles` to `true` to replace wispy smoke in copied effects with the Blazing Waystone fire material and replace cloud and dust puffs with additive sparks. These particles shrink and last at most 0.46 seconds. The option defaults to `false` and leaves the original effects untouched.

In format 1, set `fire.model_hot_core` to `true` for pale highlights on bright, coloured bands of textures generated from effect models. It defaults to `false`. This preserves texture alpha and leaves shared particle textures and palettes alone. Rebuild the client setup and compiler before using this option with an older checkout.

## The compiler, skinc

`skinc` is part of the source code (`server/tools/skinc`); the release doesn't include it. Run it from the checkout's `server` folder with Go ([building.md](building.md)), with `<game>` the `Dawngate` folder of an untouched copy of the game (or its `game\Data`):

```
go run ./tools/skinc version [--json]
go run ./tools/skinc rules [--json]
go run ./tools/skinc shapers --copy <game> [--json]
go run ./tools/skinc textures --copy <game> [--json] [--out <dir>] <shaper>
go run ./tools/skinc effects --copy <game> [--json] <shaper>
go run ./tools/skinc check [--json] [--copy <game>] [--set <dir>] [--clearance [--frames N] [--anims a,b]] [<package>...]
go run ./tools/skinc build --copy <game> --out <dir> [--json] [--set <dir>] [<package>...]
go run ./tools/skinc pack --copy <game> --out <dir> [--json] <package>
go run ./tools/skinc export --copy <game> [--parts <package>] <shaper> <out.glb>
go run ./tools/skinc poses --copy <game> [--frames N] [--anims a,b] [--out <file>] <shaper>
```

`--set <dir>` adds every package folder of `<dir>`. Without `--copy`, `check` runs only the rules that need no game. Exit codes: 0 fine, 1 a package fails a rule, 2 wrong arguments or a file that can't be read.

Without Go, put the package into the `skins` folder beside `Start-Client.exe` and start it: its setup checks every package there and says in its window why one is left out (*[skipped] client skins …*, [troubleshooting.md](../troubleshooting.md#custom-skins)).

A finding reads `<severity> <rule> <skin> (<file>): <message>`, for example:

```
kindra_example: 1 error(s)
  error textures.size kindra_example (knife.png): ...
```

`error` refuses the skin, `warning` doesn't, `skipped` is the five-skin limit (below).

## The rules

`skinc rules` lists them; *[game]* marks those that need the game's files (`--copy`).

| Rule | What it checks |
|---|---|
| `name.syntax`, `name.reserved` | the name's form; no name ending `_default` or `_dollghost` |
| `files.unknown`, `files.name`, `files.limits` | only the files above; their names; 64 files, 64 MB, a JSON file 1 MB |
| `png.decode`, `png.size` | every `.png` is a PNG, at most 4096 a side |
| `json.strict`, `format.version` | strict JSON (above; nesting at most 16 deep); `skin.json`'s format 1, `effects.json`'s 1 or 2 |
| `text.limits`, `tint.range`, `recolor.range` | the texts' lengths and characters; the numbers' ranges |
| `textures.twice`, `textures.delta` | a texture comes in once (dropped in or painted, `.png` or `.delta.png`); a `.delta.png`'s alpha is 0 or 255 |
| `paint.refs` | a recipe is in `paint/` and strict; *[game]* it paints a base texture of the diffuse slot (and that material's specular map) |
| `parts.manifest`, `glb.format`, `glb.content`, `parts.weights`, `parts.limits`, `parts.degenerate`, `parts.coords`, `parts.uv`, `parts.atlas`, `parts.sides` (warning) | the geometry's form and bounds |
| `parts.shaper`, `parts.bones`, `parts.bind`, `parts.bounds`, `parts.base` *[game]*, `parts.clearance` (warning, with `--clearance`) | the pieces fit the shaper: its bones, its bind pose (within 0.002), the body's box grown by its largest side; no piece is the game's own geometry or texture |
| `effects.names`, `effects.look`, `effects.range`, `effects.files` | `effects.json` format 1 |
| `effects.advice` (warning), `effects.shaper`, `effects.target`, `effects.textures`, `effects.refs`, `effects.limits` *[game]* | `effects.json` format 2 and `effects/` |
| `name.shaper`, `shaper.refused` *[game]* | the name names a shaper that can take a skin |
| `name.shipped`, `name.table`, `name.folder` *[game]* | the name and its folder are free in the game |
| `textures.name`, `textures.size`, `card.size` *[game]* | a dropped-in picture names a base texture and has its size; the card has the base card's |
| `build.fail` *[game]* | the skin builds from the game's files |
| `set.unique` | within one server's set: names; *[game]* catalog ids and the skins' folders per shaper |
| `limit.shaper` *[game]* | the five-skin limit (severity `skipped`, below) |

## The limits

| What | Limit |
|---|---|
| A package | 64 files, 64 MB in all, a JSON file 1 MB, nested at most 16 deep; a picture at most 4096 a side; a file name 64 characters |
| Texts | title 40, card label 24, description 400 characters |
| Paint | 16 painted textures; a recipe 32 layers, 16 overlays, 16 masks a list and 32 in all, 16 stops a ramp, a blur or rim radius of 32; 16 material parameters of 16 values each |
| Geometry | 32 pieces, 32,768 vertices and 32,768 triangles together, every coordinate within 100 of the model's origin (Kindra is about 7 tall), an atlas side a power of two up to 2048, a `.glb` 16 MB with at most 16 images of 2048 a side, 512 nodes and 256 joints; on a shaper whose body is drawn in bone palettes, 63 bones |
| Effects (format 2) | 8 colour shifts, 64 overrides; at most 256 effect, 128 texture and 64 model copies, 8 MB added to the effect package and 8 MB of effect art |
| A shaper | **five skins in all**, the game's own included: shaper select's skin page shows five cards and can't turn its page, so a sixth would never be offered. The custom skins past `5 - <the shaper's own>` are left out (`limit.shaper`, *skipped*) in the server's order (`custom_skins`, else by name) |
| A server | 32 skins handed out to players |

## The shapers

`skinc shapers --copy <game>` prints this table from your own game files (build 1.0.903.854). *Own* counts the shaper's skins in the game, its default included; *room* is how many custom skins fit under the five-skin limit. Every shaper that takes a skin takes extra geometry. *Effect colours* says whether `effects.json` format 2 can recolour its abilities.

| Shaper | Prefixes | Own | Room | Effect colours |
|---|---|---|---|---|
| Amarynth | `amarynth`, `tidalqueen` | 3 | 2 | no |
| Ashabel | `ashabel`, `dancer` | 2 | 3 | no |
| Basko | `basko`, `enforcer` | 2 | 3 | yes |
| Cerulean | `cerulean`, `warden` | 3 | 2 | no |
| Desecrator | `desecrator` | 3 | 2 | yes |
| Dibs | `dibs`, `dreamer` | 4 | 1 | no |
| Faris | `faris`, `golem` | 3 | 2 | yes |
| Fenmore | `fenmore`, `alpha` | 3 | 2 | yes |
| Flin & Sgt. Buttersworth | `flinsgtbuttersworth`, `hutank` | 2 | 3 | yes |
| Freia | `freia`, `survivor` | 5 | **0** | yes |
| Kahgen | `kahgen`, `raider` | 2 | 3 | yes |
| Kel | `kel`, `shepherd` | 2 | 3 | yes |
| Kensu | `kensu`, `savage` | 2 | 3 | yes |
| Kindra | `kindra`, `shadowassassin` | 3 | 2 | yes |
| King of Masks | `kingofmasks` | 3 | 2 | yes |
| Lillin | `lillin`, `planeswalker` | 2 | 3 | yes |
| Marah | `marah`, `druid` | 2 | 3 | yes |
| Mikella | `mikella`, `merchantprincess` | 4 | 1 | yes |
| Mina | `mina`, `doll` | 2 | 3 | yes |
| Moya | `moya`, `otter` | 3 | 2 | no |
| Nissa | `nissa`, `highhuntress` | 3 | 2 | yes |
| Petrus | `petrus`, `artificer` | 4 | 1 | yes |
| Raina | `raina`, `guardian` | 3 | 2 | yes |
| Renzo | `renzo`, `sculptor` | 3 | 2 | yes |
| Ronan | `ronan`, `outlaw` | 2 | 3 | yes |
| Sakari | `sakari`, `snowqueen` | 2 | 3 | no |
| Salous | `salous`, `salousthepenitent`, `penitent` | 3 | 2 | yes |
| Tess | `tess`, `skycaptain` | 2 | 3 | no |
| Varion | `varion`, `gunman` | 3 | 2 | yes |
| Vex | `vex`, `creature` | 3 | 2 | yes |
| Viridian | `viridian`, `deepone` | 2 | 3 | no |
| Viyana | `viyana`, `bloodmage` | 2 | 3 | yes |
| Voluc | `voluc`, `warlockknight` | 3 | 2 | yes |
| Zalgus | `zalgus`, `loremaster` | 2 | 3 | yes |
| Zeri | `zeri`, `artist` | 2 | 3 | no |

**No skin** (`shaper.refused`): the testing-only shapers BattleSisters, Destroyer, Ooze, Paladin and Sloth (no player picks them), and WeaponMaster and Weaver, whose models aren't in the game's files. Freia has five skins of her own, so no custom skin fits.

**No effect colours** for Amarynth, Ashabel, Cerulean, Dibs, Moya, Sakari, Tess, Viridian and Zeri: their abilities carry their effects themselves, without the per-skin lists the other shapers' skins use, so a skin of theirs keeps the effects of their base skin. Their skins can still change everything else.

## Ids and versions

- **The catalog id** (the number the game and the server know a skin by) is derived from the name: `0x14000000 | (FNV-1(name) & 0x00FFFFFF)`, above every id of the game. Two names of one set whose ids collide are refused (`set.unique`): rename one.
- **The version** of a skin is the SHA-256 over everything its build writes (each file's name, length and bytes, its catalog entries, its texts). It doesn't depend on the other skins of the set, and a whole texture and its packed `.delta.png` give the same version. The logs show its first 16 hex digits. A player plays a custom skin only when their game holds it in the server's version; a game that lacks it shows that shaper's default skin instead ([hosting.md](../hosting.md#when-a-players-game-lacks-a-skin)).
- **The test packages** in `server/testdata/skins` are small examples of every file kind: `good/` passes, `bad/<rule>/` fails that rule.
