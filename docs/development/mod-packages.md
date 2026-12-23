# Mod packages (format 1)

A **mod** changes how a custom game plays: its rules, how abilities rank up, the shapers' health and other numbers, the ability tables that follow the new ranks, and the maps it is played on. A custom game's creator picks at most one mod beside the map. A mod is a **mod package**: a folder with a `mod.json`. This page is the format's reference for people who write mods by hand and for tools that write them. The mod editor writes this format for you ([Making mods](../playing.md#making-mods)). Operators offer mods as described in [hosting.md](../hosting.md#mods), players play them as described in [playing.md](../playing.md#playing-with-other-people).

- [The idea](#the-idea)
- [How a mod works](#how-a-mod-works)
- [The folder](#the-folder)
- [mod.json](#modjson)
- [The rules block](#the-rules-block)
- [Levelling](#levelling)
- [Shapers](#shapers)
- [Abilities](#abilities)
- [Economy](#economy)
- [Items](#items)
- [The compiler, modc](#the-compiler-modc)
- [The rules](#the-rules)
- [The limits](#the-limits)
- [Versions](#versions)
- [How a mod reaches players and match hosts](#how-a-mod-reaches-players-and-match-hosts)
- [Trying a mod on your own PC](#trying-a-mod-on-your-own-pc)
- [The rating of a mod](#the-rating-of-a-mod)
- [The test packages](#the-test-packages)

## The idea

- **A mod says only how a game differs from the normal game.** Everything it doesn't name stays as the game has it. Every PC that plays the mod builds it from its own untouched copy of the game, so a package holds no file of the game, only its maker's settings.
- **A mod is declarative.** `mod.json` holds numbers, names and texts; no member names a script, a program or a path, and the folder may hold nothing but the files below. Nothing of a package is ever run: the compiler reads it as JSON and PNG and turns it into records of the game's own kinds.
- **One mod per custom game.** Mods are never combined. The game's creator picks one in the CREATE GAME dialog, or none.
- **What a mod can change:** the match rules (the same block a map package has: a kill race, a time limit, the death timer, gold, experience, waves, Bindings, wells, surrender); the levelling (how many ranks Q, W, E and the ultimate have, the levels at which ranks open, the ability points per level, ranks learned at the start, an ultimate that ranks up by itself); every shaper's health curve and other attribute numbers; the ability tables, which follow the new rank counts by a fixed rule, with exceptions set by hand; the experience of jungle creatures and takedowns, the early death timer, a speed bonus out of the base, the vim for takedowns and stats to buy after the sixth Legendary item ([Economy](#economy)); the prices and stats of the stat items ([Items](#items)); and the maps it is played on, its own maps included.
- **What a mod can't change:** anything else. A mod may carry skin packages in a `skins` folder, but this version doesn't build them: the build leaves them out with a warning (`mod.skins-unbuilt`).
- **The normal game is untouched.** A mod's records are new records under new names beside the game's own; no record or script of the game is replaced ([How a mod works](#how-a-mod-works)).

## How a mod works

The setup of `Start-Server.exe` and `Start-Client.exe` builds every mod into its game copy as **variants**: copies of the game's records under names that carry the mod's id (`<name>_mod_<id>`), changed as `mod.json` says. A variant map record holds the mod's rules and levelling, a variant shaper record its attributes and abilities, a variant ability script its new tables. A game with the mod names the variants instead of the originals; every other game names the originals as before. So the normal game and every installed mod live side by side in one copy, and a player switches between them from one game to the next without a restart. The compiler, `modc`, builds the same bytes from the same game files on every PC, which gives each mod a [version](#versions). [how-it-works.md](../how-it-works.md) has the overview.

Two small patches to `Dawngate.exe`, which the setup applies to the players' copies and the match hosts' copy, let a mod's levelling work:

- **The rank gate.** The game opens an ability's ranks by a fixed rule of the level. The patch lets a map record name two more numbers for that rule (the gate's `k` and the ultimate's levels, below). The game's own records have zeros there, so a normal game opens ranks exactly as before. Without the patch the game would let no Q, W or E rank be learned in a game with a levelling block, so the server lets a player into such a game only when their game says it has the patch.
- **The rank pips.** The ability bar has five pips for Q, W and E and three for the ultimate. In a game whose abilities have more ranks than that, the bar shows one pip less for each rank above five (three for the ultimate): an ability with one rank more than usual shows no pip at rank 1 and five (three) at its top rank. With the normal ranks nothing changes.

## The folder

The folder's name is the mod's id ([`id`](#modjson)), for example `mods\my_mod`. The compiler reads only these; anything else in the folder is an error (`mod.files`).

| In the folder | What it is |
|---|---|
| `mod.json` | The mod ([below](#modjson)). Required. |
| `card.png` | Optional: the mod's picture on its row in the launcher. A PNG of at most 512 KB, each side 64 to 1024 pixels. |
| `maps\<Name>\` | A map that comes with the mod: a map package as the map editor writes it, with its `map.json` ([Making maps](../playing.md#making-maps)), in a folder named after the map's `name`. Such a map is played only with its mod. |
| `skins\<name>\` | A skin package ([skin-packages.md](skin-packages.md)). Checked by the skin compiler's rules, but not built in this version (above). |

A file directly in `maps\` or `skins\`, or a folder in `maps\` without a `map.json`, is an error (`mod.files`), and so is a link anywhere in the folder (a symbolic link or a junction): the compiler reads nothing through one. A map's `name` may not contain `_mod_` in any case (`maps.reserved`): the compiler names its own copies of records `<name>_mod_<id>`, and a map of that name could take another mod's place.

The compiler measures the folder before it reads anything in it: at most 16 maps and 16 skins, 512 files and folders and 64 MB in all ([The limits](#the-limits), `mod.limit`). A mod downloaded from a server is built on the player's own PC, so no package may make that build unbounded work.

## mod.json

One JSON object, UTF-8. An unknown member, a member given twice, a wrong type or a second JSON value is an error (`mod.json`). Every member but `format`, `id` and `title` is optional, and a block left out changes nothing. Within the blocks, a member left out keeps the normal game's value; the one exception is `levelling.points` (see [Levelling](#levelling)).

| Member | Type | Range | Default | Example |
|---|---|---|---|---|
| `format` | number | `1` | required | `1` |
| `id` | text | the folder's name: `a`-`z`, `0`-`9` and `_`, 2 to 24 characters; not holding `_mod_` and not starting `mod_` | required | `"quick_games"` |
| `title` | text | 1 to 24 characters, no control characters, no space at either end | required | `"Quick Games"` |
| `description` | text | at most 200 characters, no control characters | none | `"Short games: more gold and experience, faster respawns."` |
| `interface` | number | 1 to 4 (the interfaces this compiler builds); at least `2` with an `economy` or an `items` block, `3` with `economy.xp.minions` or `economy.xp.workers`, `4` with `abilities.numbers` | `1` | `2` |
| `maps` | text or list | `"all"`, `"own"`, or a list of map tags and map names | `"all"` | `["sm", "mm"]` |
| `rules` | object | [The rules block](#the-rules-block) | none | `{"xp": {"speed": 1.5}}` |
| `levelling.abilityRanks` | number | 1 to 8 | `5` | `6` |
| `levelling.ultimateRanks` | number | 1 to 8 | `3` | `5` |
| `levelling.gate.k` | number | 1 to 20 | `1` | `2` |
| `levelling.gate.every` | number | 1 to 20 | `2` | `2` |
| `levelling.ultimateLevels` | list of numbers | rising, each 1 to 20 | none: the ultimate ranks by points | `[4, 8, 12, 16, 20]` |
| `levelling.startRanks.q`, `.w`, `.e`, `.r` | number | 0 to the ability's rank count | `0` | `{"q": 1, "w": 1, "e": 1}` |
| `levelling.points` | list of 20 numbers | each 0 to 8 | one a level, none at an `ultimateLevels` level, none at level 1 when a start rank is given | `[1, 1, 1, 1, 1, 1, 1, 1, 1, 0, 1, 1, 1, 1, 1, 1, 1, 1, 1, 0]` |
| `shapers.health.level1` | number | 0.5 to 3 | required in `health` | `1.1` |
| `shapers.health.sameAt` | number | 2 to 20 | `20` | `11` |
| `shapers.edits[].shapers` | text or list | `"all"`, or a list of shaper names (`a`-`z`, `0`-`9`, `_`, at most 48) | `"all"` | `["alpha", "golem"]` |
| `shapers.edits[].member` | text | an attribute of the list in [Shapers](#shapers) | required | `"basePower"` |
| `shapers.edits[].set` | number | -100000 to 100000 | one of `set` and `scale` | `5` |
| `shapers.edits[].scale` | number | 0 to 100 | one of `set` and `scale` | `1.05` |
| `abilities.resample` | text | `"linear"` | `"linear"` | `"linear"` |
| `abilities.exceptions[].script` | text | an ability's or modifier's name: letters, digits and `_`, a letter first, at most 96 | required | `"modifier_Alpha_R_WolfPackHandler"` |
| `abilities.exceptions[].table` | text | a table's name in that script: letters, digits and `_`, at most 96 | required | `"damage"` |
| `abilities.exceptions[].values` | list of numbers | 1 to 8 numbers, one a rank | one of `values` and `keep` | `[45, 60, 75, 90, 110]` |
| `abilities.exceptions[].keep` | `true` | `true` | one of `values` and `keep` | `true` |
| `abilities.numbers[].script` | text | as an exception's | required | `"ability_Alpha_Q_SoulTear"` |
| `abilities.numbers[].name` | text | a single number's name in that script: letters, digits and `_`, at most 96 | required | `"damageCoefficient"` |
| `abilities.numbers[].value` | number | a quarter to four times the normal game's ([Single numbers](#single-numbers)), never 0 | required | `0.8` |
| `economy.xp.majorCamps` | number | 0 to 10 | `1` | `0.8` |
| `economy.xp.otherCamps` | number | 0 to 10 | `1` | `1.1` |
| `economy.xp.minions` | number | 0 to 10 | `1` | `1.2` |
| `economy.xp.workers` | number | 0 to 10 | `1` | `0.9` |
| `economy.xp.takedowns` | number | 0 to 10 | `1` | `0.6` |
| `economy.deathTimer.shorterBy` | number | 1 to 120 seconds | required in `deathTimer` | `4` |
| `economy.deathTimer.until` | number | 0 to 90, a match minute | required in `deathTimer` | `3` |
| `economy.deathTimer.gone` | number | 0 to 90, a match minute, not before `until` | required in `deathTimer` | `9` |
| `economy.baseSpeed.bonus` | number | 0.01 to 2 (0.4 is +40%) | required in `baseSpeed` | `0.4` |
| `economy.baseSpeed.fade` | number | 0 to 60 seconds | required in `baseSpeed` | `3` |
| `economy.baseSpeed.guardian` | number | 0 to 60 seconds | required in `baseSpeed` | `7` |
| `economy.powerLevel.vim` | whole number | 50 to 5000 | required in `powerLevel` | `200` |
| `economy.takedownVim.base`, `.min`, `.max` | whole numbers | 0 to 5000, `min` not above `max` | required in `takedownVim` | `260`, `120`, `600` |
| `economy.takedownVim.perLevelAbove`, `.perLevelBelow` | whole numbers | 0 to 500 | required in `takedownVim` | `15`, `8` |
| `economy.takedownVim.shutdown` | whole number | 1 to 200 power levels | required in `takedownVim` | `7` |
| `economy.permanentStats.price` | whole number | 1 to 20000 vim | required in `permanentStats` | `400` |
| `economy.permanentStats.stats.<entry>.<stat>` | number | entry: `Life`, `Resilience`, `Will`, `Power`, `Time` or `Hunger`; stat and range as `items[].stats` | its Basic item's stats | `{"Hunger": {"Power": 6, "LifeDrain": 0.05}}` |
| `items[].item` | text | a stat item's name in the game: `Basic_`, `Advanced_` or `Legendary_` and its name, at most 64 characters, each item once | required | `"Basic_Power"` |
| `items[].price` | whole number | 1 to 20000 | the game's | `400` |
| `items[].stats.<stat>` | number | above 0, up to the stat's most ([Items](#items)) | the game's | `{"Power": 11}` |

**The id** is the mod's name everywhere: its folder, the server's `custom_mods`, the logs, its rating board (`mod:<id>`) and the names of its variants. Two mods with the same id can't be on one server.

**The title and the description** are what players read: the title in the CREATE GAME dialog, the game browser (`[<title>] <game's name>`), the lobby, the launcher and the match's chat (one line, *Mod: <title>*); the description as the launcher row's one line and the first line of the mod's text in the lobby ([`modc describe`](#the-compiler-modc)).

**`maps`** says where the mod may be played:

- `"all"`: on every map the server offers, and on the mod's own maps;
- `"own"`: only on the mod's own maps (`maps\<Name>\`; the folder must have one);
- a list: the maps named, each by its tag (`sm` is The Dawngate, `mm` Anshavar Pass, a map package's `tag`) or by its name (`SM_Map_v5`, a map package's `name`), in any case, each once.

A mod is offered on the server's maps that its `maps` allows and on which its rules, merged with the map's own ([below](#the-rules-block)), pass the map's checks. A mod that allows none of the server's maps is not offered. `modc describe` writes a list's maps as the list names them (`Played only on: sm, mm.`); the server's text names the maps it knows by their display names (The Dawngate, Anshavar Pass).

A small mod, which passes `modc check`:

```json
{
  "format": 1,
  "id": "quick_games",
  "title": "Quick Games",
  "description": "Short games: more gold and experience, faster respawns.",
  "maps": ["sm", "mm"],
  "rules": {
    "gold": {"start": 1500},
    "xp": {"speed": 1.5},
    "respawn": {"base": 5}
  }
}
```

The smallest mod is `{"format": 1, "id": "my_mod", "title": "My Mod"}`: it changes nothing and is played on every map.

## The rules block

`rules` is the `rules` block of a map package's `map.json`, with the same members, ranges and checks (the rule ids `rules.*`):

| Member | Range | What it does |
|---|---|---|
| `victory.kills` | 1 to 200 | A kill race: the first team to this many player kills wins |
| `victory.bindings` | 1 to 12 | A Binding race: the first team to destroy this many enemy Bindings wins |
| `victory.minutes` | 3 to 90 | A time limit: then the team with more kills wins (with a Binding race, more Bindings first); a tie goes to sudden death |
| `startLevel` | 1 to 20 | Every seat, bots too, starts at this level |
| `respawn.base`, `.perLevel`, `.perMinute` | 0 to 120; 0 to 10; 0 to 10 | The death timer in seconds: base + perLevel × the level + perMinute × the match's minutes |
| `minions.firstWave`, `.every` | 0 to 600; 10 to 300 | The first minion wave's time and the time between waves, in seconds |
| `gold.start`, `.perMinute`, `.from`, `.kills` | 0 to 20000; 0 to 5000; 0 to 3600; 0 to 10 | Starting gold, the passive gold a minute, from which second it is paid, a factor on the gold for kills |
| `xp.speed` | 0.25 to 5 | Levelling speed: every level needs its experience divided by this |
| `bindings.respawn` | 30 to 3600 | A destroyed Binding comes back this many seconds after it fell |
| `wells.opensAt`, `.relock`, `.gold` | 0 to 3600; 30 to 3600; 0 to 10 | The wells open at this second, lock this long after a capture, and pay this factor of their gold |
| `surrender.after`, `.allowed` | 5 to 60; `true` or `false` | A surrender vote is possible from this minute on; `false` allows it only when a player has been gone for five minutes |
| `lobbyPreset` | a preset's id or rules in their short form | The lobby setup a custom game with the mod starts with ([Custom games' starting rules](../hosting.md#custom-games-starting-rules)); the lobby's admin may change it |

**A mod's rules and a map's:** each member the mod sets wins over the map's; a member it leaves out keeps the map's. A mod that sets no victory keeps a map's own kill race or time limit. The merged rules are checked against the map: for example a Binding race the map's Bindings can't reach takes that map out of the mod's maps (the server's log says so at the start). The check alone (`modc check`) judges a mod's rules on The Dawngate.

## Levelling

The `levelling` block changes how abilities rank up. Every mod with a levelling block needs the [rank gate](#how-a-mod-works) in the game of every player and in the match host.

**The rank counts.** `abilityRanks` is the number of ranks Q, W and E have (normally 5), `ultimateRanks` the ultimate's (normally 3); 8 at most, the most the game keeps per ability.

**The gate** decides when Q, W and E ranks open: rank *r* is open at level *L* when *r* ≤ (*L* + `k`) / `every`, divided as whole numbers. So rank *r* opens at level `every` × *r* − `k` (level 1 at the earliest). The normal game is `k` 1, `every` 2: ranks 1 to 5 open at levels 1, 3, 5, 7 and 9. The top rank must open by level 20.

**The ultimate.** Without `ultimateLevels` the ultimate ranks by points under the normal rule: rank *r* opens at level 5 × *r* + 1 (6, 11, 16), and every rank from level 19. With `ultimateLevels` the match host ranks the ultimate up by itself at those levels, and no point is spent on it. The list has one level for each rank the ultimate takes by itself (`ultimateRanks` minus its start rank), rising, and the levels must be spread evenly enough for the patched game to compute them: 5, 10, 15, 20 and 4, 8, 12, 16 work, 5, 9, 15, 20 doesn't (`levelling.ultimate`).

**Start ranks.** `startRanks` gives the ranks each ability has when the shaper enters the match. A Q, W or E start rank must be open at level 1 under the gate, or the game would offer a rank-up it can't take (`levelling.start`). The ultimate's start rank must be open at level 1 too: without `ultimateLevels` the game opens no ultimate rank before level 6, so an ultimate that ranks by points starts at rank 0; with `ultimateLevels` its start rank and the ranks it takes by itself must fit under the patched game's rule at every level (`levelling.start`, `levelling.ultimate`).

**The points** are the ability points granted at levels 1 to 20, one number per level, 0 to 3 at a level (the match host plays no more). Without `points`, the mod grants one point at every level, none at a level in `ultimateLevels`, and none at level 1 when any start rank is given. **That is not the normal game's list:** the normal game grants a point at every level but 10 and 20 (18 points). A mod that changes only the gate must give that list itself; without it the check says *the points sum to 20 but the ranks need 18*. The check simulates the levels:

- **Error:** a point the gate gives no rank to spend on at the level it is granted. A bot holding such a point would stop the game with an assert, and a player would see a rank-up with nothing to click.
- **Error:** more points than the ranks need (every Q, W and E rank above its start rank, and the ultimate's when it ranks by points). They could never be spent.
- **Warning:** fewer points than the ranks need. Some ranks stay out of reach, which a mod may want.

**A worked example.** This mod keeps five ranks for Q, W and E, opens them one level earlier, and gives the ultimate five ranks that it takes by itself every four levels (`modc check` says `mod ultimate_five: ok (0 warning(s))`):

```json
{
  "format": 1,
  "id": "ultimate_five",
  "title": "Ultimate Five",
  "description": "The ultimate has five ranks and ranks up by itself every four levels.",
  "levelling": {
    "ultimateRanks": 5,
    "gate": {"k": 2, "every": 2},
    "ultimateLevels": [4, 8, 12, 16, 20]
  },
  "shapers": {
    "health": {"level1": 1.1, "sameAt": 11},
    "edits": [
      {"member": "baseMovementSpeed", "scale": 1.05},
      {"shapers": ["alpha", "golem"], "member": "basePower", "set": 5}
    ]
  },
  "abilities": {
    "resample": "linear",
    "exceptions": [
      {"script": "modifier_Alpha_R_WolfPackHandler", "table": "damage", "values": [45, 60, 75, 90, 110]},
      {"script": "ability_Savage_Q_HauntedArrows", "table": "damageArrowDamage", "keep": true}
    ]
  }
}
```

- The gate `k` 2, `every` 2 opens Q/W/E rank *r* at level 2*r* − 2: ranks 1 to 5 at levels 1, 2, 4, 6 and 8 (normally 1, 3, 5, 7, 9).
- The ultimate's five levels 4, 8, 12, 16, 20 are rank = (*L* − 1 + 1) / 4, which the patched game computes.
- The default points: one a level, none at 4, 8, 12, 16 and 20, so 15 points, exactly the 15 Q/W/E ranks (3 × 5).

Level by level, the mod's value first and the normal game's in brackets. *Points* are the points granted at that level, *Q/W/E* the highest rank open, *ultimate* the ultimate's rank (the normal game's: the highest rank open to points):

| Level | Points | Q/W/E | Ultimate | | Level | Points | Q/W/E | Ultimate |
|---|---|---|---|---|---|---|---|---|
| 1 | 1 (1) | 1 (1) | 0 (0) | | 11 | 1 (1) | 5 (5) | 2 (2) |
| 2 | 1 (1) | 2 (1) | 0 (0) | | 12 | 0 (1) | 5 (5) | 3 (2) |
| 3 | 1 (1) | 2 (2) | 0 (0) | | 13 | 1 (1) | 5 (5) | 3 (2) |
| 4 | 0 (1) | 3 (2) | 1 (0) | | 14 | 1 (1) | 5 (5) | 3 (2) |
| 5 | 1 (1) | 3 (3) | 1 (0) | | 15 | 1 (1) | 5 (5) | 3 (2) |
| 6 | 1 (1) | 4 (3) | 1 (1) | | 16 | 0 (1) | 5 (5) | 4 (3) |
| 7 | 1 (1) | 4 (4) | 1 (1) | | 17 | 1 (1) | 5 (5) | 4 (3) |
| 8 | 0 (1) | 5 (4) | 2 (1) | | 18 | 1 (1) | 5 (5) | 4 (3) |
| 9 | 1 (1) | 5 (5) | 2 (1) | | 19 | 1 (1) | 5 (5) | 4 (3) |
| 10 | 1 (0) | 5 (5) | 2 (2) | | 20 | 0 (0) | 5 (5) | 5 (3) |

What players read about it in the lobby (`modc describe`; the launcher's row shows only the description, the match's chat only the title):

```
Ultimate Five
The ultimate has five ranks and ranks up by itself every four levels.
Q/W/E go to rank 5 (rank 1 from level 1, 2 from 2, 3 from 4, 4 from 6, 5 from 8).
The ultimate ranks by itself at levels 4, 8, 12, 16, 20.
Ability points: none at levels 4, 8, 12, 16, 20, one at every other level (15 in all).
Max health +10% at level 1, the normal game's at level 11.
Shapers: Movement speed +5% for every shaper; Power 5 at level 1 for Fenmore and Faris.
Ability numbers: 1 changed, 1 left as in the normal game, the others fitted to the new ranks.
Played on every map.
```

The rank line names, for each rank, the first level at which a player can take it: the later of the level the gate opens it and the level by which the points, all spent on that ability, reach it.

**Only earlier ranks.** A mod that keeps the rank counts and changes only the gate gives the normal game's points itself:

```json
{
  "format": 1,
  "id": "early_ranks",
  "title": "Early Ranks",
  "levelling": {
    "gate": {"k": 2},
    "points": [1, 1, 1, 1, 1, 1, 1, 1, 1, 0, 1, 1, 1, 1, 1, 1, 1, 1, 1, 0]
  }
}
```

## Shapers

**Health.** `health` raises (or lowers) every shaper's maximum health at level 1 by the factor `level1` and lowers (or raises) its growth a level so that the maximum health at level `sameAt` is the normal game's:

- health at level 1 = `level1` × the shaper's base health;
- health a level = the shaper's health a level − (`level1` − 1) × base health / (`sameAt` − 1).

With the example's 1.1 and `sameAt` 11, a shaper with 450 base health and 67 a level gets 495 at level 1 and 62.5 a level: 1,120 at level 11 as in the normal game, and less than the normal game's above it (1,682.5 instead of 1,723 at level 20). With the default `sameAt` 20 the curves meet at level 20. The check warns when a shaper with the game's largest base health (540) and smallest growth (65 a level) would lose health a level.

**Edits** change one attribute of the shapers named, by `set` (a value) or `scale` (a factor), exactly one of the two. `shapers` is `"all"` (the default) or a list of names. **A shaper's name** is its game-internal class name in lower case, the last prefix in [the skin format's table of shapers](skin-packages.md#the-shapers): `alpha` is Fenmore, `golem` Faris, `shadowassassin` Kindra. A name the game doesn't have keeps the mod out of the build (`shapers.unknown`). One attribute is edited once per shaper; `baseHealth` and `healthPerLevel` can't be edited beside a `health` block (`shapers.conflict`).

In the text players read, the edits are listed one by one, with the names and the units the game shows. When that list would take more than two lines, it becomes one line naming the attributes in plain words and how many shapers they change (attributes stand together only when they change for the same shapers), for example *Shapers: armor and health regen changed for every shaper, magic resistance for 17 shapers.* If players should see every number, put a link to a page that lists them in the description.

**The ranges.** A value a working shaper can't have (no health, a negative speed) could stop the game, so every attribute has a range (`shapers.range`). The reference is the game's own records: the lowest and highest value among the 37 shapers, widened by a factor of 4. An attribute a shaper needs above 0 (`baseHealth`, `healthPerLevel`, `baseMovementSpeed`, `deathTimeBeforeFadeOut`) may go from a quarter of the lowest to four times the highest; another one from 0 (or four times a negative lowest) to four times the highest. Where every shaper has 0 but other characters of the game don't, their highest value is the reference. A `set` must lie in the range; a `scale` must keep every shaper's value in it (the factor times the lowest and the highest). The `health` block must leave every shaper at least 110 maximum health at every level 1 to 20 (with the game's extremes of base health and growth).

| Attribute | Range | | Attribute | Range |
|---|---|---|---|---|
| `baseHealth` | 110 to 2160 | | `basePower` | 0 to 312 |
| `baseResourcePoints` | 0 to 1920 | | `powerPerLevel` | 0 to 28 |
| `baseHealthRegen` | 0 to 36 | | `baseMovementSpeed` | 2.72 to 47.08 |
| `baseResourcePointRegen` | 0 to 200 | | `basePhysicalDamageReduction` | 0 to 84 |
| `healthPerLevel` | 16.25 to 332 | | `baseMagicalDamageReduction` | 0 to 132 |
| `resourcePointsPerLevel` | 0 to 300 | | `physicalDamageReductionPerLevel` | 0 to 13.6 |
| `healthRegenPerLevel` | 0 to 3.4 | | `magicalDamageReductionPerLevel` | 0 to 5 |
| `attackSpeedPercentPerLevel` | 0 to 0.124 | | `basicAttackDamagePerLevel` | 0 to 11.4 |
| `deathTimeBeforeFadeOut` | 0.375 to 6 | | `healthBarOffset` | -60 to 0 |

`baseResourcePointPercentRegen`, `resourcePointRegenPerLevel`, `resourcePointPercentRegenPerLevel`, `baseHaste`, `hastePerLevel`, `baseRageDecayRate`, `baseRageDecayTimer`, `basicReductionPerLevel` and `abilityReductionPerLevel` are 0 in every record the game ships, so nothing shows what they do: format 1 can't set them to anything but 0.

Every number in `mod.json` must be finite and fit the game's number size (at most about 3.4 × 10^38 either way; `mod.number`).

The attributes an edit may change: `baseHealth`, `baseResourcePoints`, `baseHealthRegen`, `baseResourcePointRegen`, `baseResourcePointPercentRegen`, `healthPerLevel`, `resourcePointsPerLevel`, `healthRegenPerLevel`, `resourcePointRegenPerLevel`, `resourcePointPercentRegenPerLevel`, `basePower`, `powerPerLevel`, `baseHaste`, `hastePerLevel`, `baseMovementSpeed`, `baseRageDecayRate`, `baseRageDecayTimer`, `basicReductionPerLevel`, `abilityReductionPerLevel`, `basePhysicalDamageReduction`, `baseMagicalDamageReduction`, `physicalDamageReductionPerLevel`, `magicalDamageReductionPerLevel`, `attackSpeedPercentPerLevel`, `basicAttackDamagePerLevel`, `deathTimeBeforeFadeOut`, `healthBarOffset`. `characterResourceType`, `tieredHealth`, `tieredHealthPerLevel` and `resourceChunks` are refused as not supported in this version (`shapers.member`).

## Abilities

An ability's numbers live in tables with one entry per rank (five for Q, W and E, three for the ultimate). When a mod changes the rank counts, every such table follows by the **resampling rule** `"linear"`:

- new rank *k* of *n* takes the normal table at the position (*k* − 1) / (*n* − 1) of its length, linear between the two neighbouring entries;
- the first and the last entry are the normal game's exactly, so rank 1 and the top rank are as strong as in the normal game;
- the entries between are rounded (half away from zero) as coarsely as possible without two ranks becoming equal that the exact values keep apart: at the table's own precision first (whole numbers for a table of whole numbers), then with one more decimal, up to four;
- a table whose numbers count things (stacks, totems, extra targets) always stays whole, even if a rank then repeats;
- a table with one entry is untouched.

Examples, each from `modc report` on the game's files: the ultimate's tables from the [worked example](#levelling) (five ultimate ranks), the others from a mod with seven Q/W/E ranks:

| Table | Normal | New ranks | Resampled |
|---|---|---|---|
| Fenmore's wolves, `modifier_Alpha_R_WolfPackHandler.damage` | 45/75/105 | 5 | 45/60/75/90/105 |
| Kensu's ultimate's cooldown, `ability_Savage_R_StunArrow.cooldown` | 120/110/100 | 5 | 120/115/110/105/100 |
| Fenmore's Q damage, `ability_Alpha_Q_SoulTear.damage` | 65/115/165/215/265 | 7 | 65/98/132/165/198/232/265 (whole numbers keep the ranks apart) |
| Fenmore's E cooldown, `ability_Alpha_E_HealWolf.cooldown` | 14/12.5/11/9.5/8 | 7 | 14/13/12/11/10/9/8 (the exact values) |
| Petrus' Q cooldown, `ability_Artificer_Q_Demi.cooldown` | 9/8/7/6/5 | 7 | 9/8.3/7.7/7/6.3/5.7/5 (whole numbers would repeat a rank) |
| Marah's totems, `ability_Druid_W_Totem.maxTotems` | 2/3/4/5/6 | 7 | 2/3/3/4/5/5/6 (a count stays whole) |

A table the compiler can't place safely (read with another ability's rank, a stack count, a constant rank, a length other than five or three, ...) is **undecided**: it keeps the normal game's entries, and a rank past its end reads its last entry. `modc report` lists every undecided table with the exception to paste for it. With the rank counts unchanged nothing is resampled (the check warns when an `abilities` block is given that sets nothing); with changed rank counts and no `abilities` block, every table keeps the normal game's entries (a warning too).

**Exceptions** settle one table of one script by hand:

- `{"script": …, "table": …, "values": [...]}` sets its entries, one a rank (the report shows what the rule would have given beside them);
- `{"script": …, "table": …, "keep": true}` keeps the normal game's entries.

`script` is the ability's or modifier's name as the report prints it, `table` the table's name. An exception that settles nothing is a warning of the build (`abilities.exception-unused`: a `keep` on a table the rule leaves alone anyway, or a script no shaper uses), and so is one that names no script or table of the game (`abilities.exception-unknown`).

In the worked example, the wolves' damage takes 45/60/75/90/110 instead of the rule's 45/60/75/90/105, and Kensu's arrow damage, which the rule leaves undecided, is kept. The report's lines for them:

```
  modifier_Alpha_R_WolfPackHandler -> modifier_Alpha_R_WolfPackHandler_mod_ultimate_five
    damage 45/75/105 -> 45/60/75/90/110  exception (R) (linear: 45/60/75/90/105)
  ability_Savage_Q_HauntedArrows (no variant)
    damageArrowDamage 10/15/20/25/30  kept (undecided: the constant 1 in modifier_Savage_Passive; the context's rankUpRank (no handler of the script sets it) in modifier_Savage_Passive)
```

### Single numbers

Many of an ability's numbers are the same at every rank, and its script holds them once: how much of the shaper's Power is added to the damage, how fast a projectile flies, how long a cast takes. `abilities.numbers` sets them. It needs `"interface": 4` (`mod.needs-interface`), and it works with the normal rank counts as well as with new ones:

```json
{
  "format": 1,
  "id": "slow_heavy_shots",
  "title": "Slow Heavy Shots",
  "interface": 4,
  "abilities": {
    "exceptions": [
      {"script": "ability_Alpha_Q_SoulTear", "table": "damage", "values": [70, 120, 170, 220, 270]}
    ],
    "numbers": [
      {"script": "ability_BloodMage_Q_Atonement", "name": "damageCoefficient", "value": 1.2},
      {"script": "ability_BloodMage_Q_Atonement", "name": "projectileSpeed", "value": 19},
      {"script": "ability_Alpha_Q_SoulTear", "name": "damageCoefficient", "value": 0.8}
    ]
  }
}
```

Viyana's Q now adds 1.2 times her Power instead of 0.6 times and flies half as fast; Fenmore's Q has its damage for each rank from an exception and its Power ratio from a single number. Players read *Ability numbers: 1 table and 3 single numbers set by the mod.* The report's lines for the numbers, each with the range it may have and what the game does with it:

```
Single numbers set by the mod (3):
Alpha
  ability_Alpha_Q_SoulTear -> ability_Alpha_Q_SoulTear_mod_slow_heavy_shots
    damageCoefficient 0.65 -> 0.8  (0.1625 to 2.6; ratio: damage's Power ratio)
BloodMage
  ability_BloodMage_Q_Atonement -> ability_BloodMage_Q_Atonement_mod_slow_heavy_shots
    damageCoefficient 0.6 -> 1.2  (0.15 to 2.4; ratio: damage's Power ratio)
    projectileSpeed 38 -> 19  (9.5 to 152; speed: the shot's speed and that of the healing orbs it sets free)
```

- **A table or a single number?** A number for each rank (`damage` 65/115/165/215/265) is a table, and an exception sets it. So is a table with one entry. A number the script holds once is set here. The compiler says which it is when a mod uses the wrong one (`abilities.number-table`).
- **The range** is a quarter to four times the normal game's number, both ends allowed. A negative number stays negative, by the same factors (-0.125: from -0.5 to -0.03125).
- **Not every number can be changed.** The compiler refuses one that the normal game has at 0, one that counts things (shots, ticks, stacks), one that switches something, one that only a tooltip uses, and one it can't show the use of. A refused number, a script or a number the game doesn't have, and a value outside the range are errors of the build: the mod is left out, and the finding says why.
- **A name isn't a promise.** The number does what the script does with it, and the report says what that is. Two abilities can use the same name differently: `ability_Alpha_Q_SoulTear.projectileSpeed` is the speed of the orb that flies back to Fenmore, not of his shot, and `radius` is often only the circle drawn while aiming.
- **The tooltip** follows where it is made from the same number. Where the normal game keeps a second copy of the number for the text, only the ability changes.

About 1,300 numbers can be changed. A few, with the normal game's value:

| Number | Normal | What it is |
|---|---|---|
| `ability_Alpha_Q_SoulTear.damageCoefficient` | 0.65 | Fenmore's Q: the share of Power added to the damage |
| `ability_Alpha_Q_SoulTear.hasteCoefficient` | 0.6 | Fenmore's Q: how much Haste shortens its cooldown |
| `ability_Savage_R_StunArrow.projectileSpeed` | 45 | Kensu's ultimate: how fast the arrow flies, in metres a second |
| `ability_Savage_R_StunArrow.maxFearDuration` | 2 | Kensu's ultimate: the longest fear, in seconds |
| `ability_Survivor_W_Dash.speed` | 75 | Freia's W: how fast she dashes, in metres a second |
| `ability_Survivor_W_Dash.timeToRelease` | 0.3 | Freia's W: how long the cast holds her, in seconds |
| `modifier_Survivor_W_Sprint.moveSpeedAmount` | 0.6 | Freia's W: how much faster she runs (0.6 is +60%) |

## Economy

The `economy` block changes what fights and the jungle give, and how fast a fallen player is back. It needs `"interface": 2`, and `"interface": 3` when its `xp` states `minions` or `workers` (`mod.needs-interface`). Each of its six members can be left out: the normal game's rule then stays. A block or an `xp` that states nothing is an error (`economy.empty`). Inside `deathTimer`, `baseSpeed`, `powerLevel`, `takedownVim` and `permanentStats` every member is required, because the normal game has no value for them; only `permanentStats.stats` can be left out.

The match host alone plays these rules, so the block changes no record of the game; only `permanentStats` adds records and scripts of its own. A match host of an older build doesn't know it: the server then refuses to start the game (*This game's match host is an older build that can't play the mod …*). The same goes for `xp`'s `minions` and `workers`, which need a newer match host than the rest of the block.

**`xp`** holds factors on the normal game's experience: `majorCamps` for the major jungle creatures (the large one of a camp with a buff, and the large Gold Pig), `otherCamps` for every other jungle creature, `minions` for the lane minions (the units whose name starts with `Minion_`; not the striders or the other lane agents), `workers` for the spirit wells' workers, `takedowns` for a player kill, whoever gets a share of it. A lane minion's factor counts for all of its experience, the share of the players near it and the last hit's alike. The striders and the other lane agents, the parasite, bindings and the Guardian keep the normal game's experience. On MM_Map_v3 the large camp creatures keep it too, because the game counts them as lane units there. 0.8 is 20% less, 1.5 is 50% more, 0 is none.

**`deathTimer`** makes early deaths shorter. `shorterBy` seconds come off the death timer the game then has, after the rules' [`respawn`](#the-rules-block) (the mod's or the map's). The full amount applies until match minute `until`; then it falls linearly to 0 at minute `gone`, and from there the timer is unchanged. With `until` equal to `gone` it stops at once at that minute. A death timer never goes below 1 second.

**`baseSpeed`** is a movement speed bonus out of the base. A player has the full `bonus` while standing in their own base zone; on leaving it the bonus falls linearly to 0 over `fade` seconds (`fade` 0: it ends at the zone's edge). Damage taken ends it, also a hit that a shield absorbs whole: outside the base zone until the player's next visit, inside it until the player has taken no damage for 3 seconds. Death ends it too. While the team's own Guardian counts as fighting, nobody of that team gets the bonus and a running one ends; it counts as fighting when it attacked or was hit within the last `guardian` seconds (`guardian` 0: the Guardian never matters). Bots get it like players. The base zone is the area where the base heals; on a map whose base has none it is 40 units around the base.

The game itself dampens movement speed above a threshold, for this bonus as for every other, so the real gain is smaller than the number. A shaper of the usual speed (380) without other bonuses moves about 42% faster with `bonus` 0.6 and about 64% faster with `bonus` 1. Glowing blue feet show the bonus as long as it lasts, standing and walking (the game's Outrider perk looks the same). Vex, whose model lacks the bones the glow hangs on, shows white streaks instead, only while he moves. Everybody who sees the player sees the glow, teammates and enemies alike, and it is still there after a player reconnects.

**`powerLevel`** gives every player a power level: the total prices of the items in slots 0 to 5 (the six stat item slots) divided by `vim`, rounded down. Consumables and spells don't count. The Tab scoreboard shows every player's power level left of the kills, up to 999; spectators don't see it.

**`takedownVim`** pays a takedown by power level, in place of the bounty for kill streaks and death streaks. It needs `powerLevel`. Each receiver, the killer and each assister, is paid by their own difference to the victim:

- `base` at equal power levels;
- `perLevelAbove` more for each level the victim is above the receiver, or `perLevelBelow` less for each level the victim is below;
- never less than `min` or more than `max`.

The rules' `gold.kills` (the mod's or the map's) multiplies the result after `min` and `max`; with `gold.kills` 0 a takedown pays no vim. A takedown is a shutdown when the victim is `shutdown` or more levels above the average power level of those involved: the killer and the assisters, without the victim. The average isn't rounded. A death without a credited killer is no shutdown. The game's *has been shutdown* line follows this rule; its killing-spree lines stay. First blood, the role bonuses and the assisters' share stay the normal game's.

**`permanentStats`** gives vim a use after the sixth item: a player whose six item slots all hold Legendary items can buy the stats of a Basic item, as often as they like.

- The shop's Consumables tab lists six entries from the start: *Extra Life*, *Extra Resilience*, *Extra Will*, *Extra Power*, *Extra Time* and *Extra Hunger*, each with the icon and the stats of its Basic item. The stats are the mod's when its [`items`](#items) block changes that Basic item, else the normal game's. They have none of the Basic items' passives. All six cost `price`.
- `stats` gives single entries their own stats: `"stats": {"Hunger": {"Power": 6, "LifeDrain": 0.05}}` makes every purchase of *Extra Hunger* add 6 Power and 5% Lifedrain. They replace **all** stats of that entry, the `items` block's too, and may be any of the [stats an item can have](#items), up to the same most; an entry that isn't named keeps its Basic item's. The Basic item itself doesn't change, nor do the entry's icon, name and price. The shop and the tooltip show the new stats.
- Their description says *Needs six Legendary items.* Without them the match host refuses the purchase: nothing changes, and the player reads *You need six Legendary items for that.* A purchase refused for too little vim or away from the shop says so too.
- A purchase takes no slot. Its stats count at once and stay for the rest of the match, also after a death, a reconnect or the sale of an item. It can't be sold or refunded. There is no limit, and the purchases simply add up: twenty of 5% Lifedrain are 100%, on top of what the items give. The game has no cap on Lifedrain.
- With a `powerLevel`, each purchase adds its price to what the power level counts. A price that is no multiple of `powerLevel.vim` gets a warning (`economy.permanent-stats`).
- An icon on the buff bar shows the number of purchases, its tooltip the number of each kind (*2047+* from 2,047 on). It appears with the first purchase.
- Bots with six Legendary items buy them too, in the mix of their items' stats. An entry that gives less of a stat than another one counts less for it.
- The match history, the website and the Discord post show the six items as always; they don't list these purchases.
- A refund of an item bought in the same visit stays possible: a player can buy the sixth Legendary item, buy permanent stats and take the item back. The stats stay, and the next purchase needs six Legendary items again.
- A dead player whose two consumable slots are both full can't buy any: the game's own shop blocks it, as for every consumable. Alive it works with full slots too.

## Items

The `items` block gives stat items new prices and stats. It needs `"interface": 2` (`mod.needs-interface`). A game with such a mod sells copies of all 88 stat items, the changed ones with the mod's numbers; the normal game's items stay as they are, and the two never mix: the shop, the recommended items and the bots' builds name only the copies. Consumables and spells are the normal game's.

- `item` is the item's name in the game's files: its tier (`Basic_`, `Advanced_`, `Legendary_`) and its name, for example `Basic_Power` or `Legendary_Fate`. Consumables and spells can't be changed. An entry changes at least one thing, the price or a stat.
- `price` is the whole price, the components included. Only the items that are named change their price: an upgrade that isn't named keeps its whole price, so its upgrade step gets cheaper or dearer by what its component changed. A component can't cost more than an item built from it (the build's `items.price-tree`; the same price is allowed). `modc check` can't see that, because it doesn't read the game's files: the setup names it.
- With an `economy.powerLevel`, a price that is no multiple of its `vim` gets a warning: the rest may count for nothing (`items.price`; for the game's own prices the build's `items.price-step`).
- An item keeps its name, icon, description and passives; a changed stat shows its new number in the shop and the tooltips. The match history, the website and the Discord post name the items as in a normal game, and the history page's tooltip shows the normal game's price and stats.
- `stats` names the stats it changes, with their new values. A stat of the item that isn't named keeps the game's value, and only stats the item has in the game can be changed.

| Stat in `stats` | The shop's word | Most |
|---|---|---|
| `Power` | Power | 360 |
| `Mastery` | Mastery | 100 |
| `Haste` | Haste | 200 |
| `DefensePenetration` | Defense Penetration | 60 |
| `LifeDrain` | Lifedrain, as a share: 0.05 is 5% | 0.4 |
| `MaxHealth` | Health | 3600 |
| `HealthRegen` | Health Regen per 5 Seconds | 180 |
| `PhysicalDamageReduction` | Armor | 360 |
| `MagicalDamageReduction` | Magic Resistance | 240 |
| `MovementSpeedPercentIncrease` | Movement Speed, as a share: 0.05 is 5% | 0.4 |

The most is four times the highest value an item of the game has.

**An example** with both blocks (`modc check` says `mod strong_targets: ok (0 warning(s))`):

```json
{
  "format": 1,
  "id": "strong_targets",
  "title": "Strong Targets",
  "interface": 2,
  "economy": {
    "xp": {"majorCamps": 0.8, "otherCamps": 1.1, "takedowns": 0.6},
    "deathTimer": {"shorterBy": 4, "until": 3, "gone": 9},
    "baseSpeed": {"bonus": 0.4, "fade": 3, "guardian": 7},
    "powerLevel": {"vim": 200},
    "takedownVim": {"base": 260, "perLevelAbove": 15, "perLevelBelow": 8, "min": 120, "max": 600, "shutdown": 7}
  },
  "items": [
    {"item": "Basic_Power", "price": 400, "stats": {"Power": 11}},
    {"item": "Basic_Life", "stats": {"HealthRegen": 7}}
  ]
}
```

- A player with items of 1,700 vim has power level 8 (1700 / 200, rounded down).
- A killer of level 8 gets 260 + 15 × 4 = 320 vim for a victim of level 12; an assister of level 14 is paid by 260 − 8 × 2 = 244, of which they get the normal game's assist share.
- With attackers of level 8 and 14, the average is 11: the victim of level 12 is no shutdown, one of level 18 is.
- A death at minute 2 is 4 seconds shorter, one at minute 6 is 2 seconds shorter, one at minute 9 as long as without the mod.

`modc describe` writes:

```
Strong Targets
Experience: major jungle creatures give 20% less, other jungle creatures 10% more, takedowns 40% less.
Death timer: 4 s shorter until minute 3, then fading to no change at minute 9.
Base speed: you move 40% faster in your base, fading over 3 s after you leave it; damage ends it, and nobody gets it within 7 s of your Guardian fighting.
Power level: one level for every 200 vim of items (consumables and spells don't count).
Takedown vim: 260, 15 more for each power level the victim is above you, 8 less for each level below, between 120 and 600; kill streaks don't count.
Shutdown: a takedown of a player 7 power levels or more above the attackers' average.
Changed items: Power (basic) costs 400 vim and gives 11 Power; Life (basic) gives 7 Health Regen per 5 Seconds.
Played on every map.
```

## The compiler, modc

`modc` is the compiler's command line (`server/internal/modctool`). Run it from the checkout's `server` folder with Go ([building.md](building.md)), or from the release as `Start-Client.exe --modc <command> ...`, which runs the same code. `Start-Client.exe` is a windowed program: from a prompt, send its output to a file or a pipe.

```
go run ./tools/modc check    [--json] <mod folder>
go run ./tools/modc describe [--json] <mod folder>
go run ./tools/modc rules    [--json]
go run ./tools/modc report   [--json] <mod folder> --copy <game copy>
go run ./tools/modc version  [--json]
go run ./tools/modc catalog  --json --copy <game copy>
go run ./tools/modc catalog  [--json] --art <folder> --copy <game copy>
go run ./tools/modc inspect  --json --copy <game copy> <mod folder>
go run ./tools/modc tooltip  --json --copy <game copy> <mod folder> <script>...
go run ./tools/modc serve    --copy <game copy>
```

- `check` runs every rule that needs no game files and prints the findings, then `mod <id>: ok (<n> warning(s))` or `mod <id>: <n> error(s)`. Exit codes: 0 no error, 1 an error, 2 wrong arguments.
- `describe` prints the title and the lines players read; with `--json` also the block the match host gets. It refuses a mod with an error.
- `rules` prints the table of the rules and of the build's findings below.
- `report` builds the mod's ability tables from a game copy (the folder that holds `game\Data`, for example the `Dawngate` folder of an untouched copy of the game) and prints every table that changes, is set or kept, the undecided ones with the exceptions to paste, the findings and the totals. It writes nothing.

The other commands are for programs that edit mods. Each only reads the game copy, and each prints JSON:

- `version` prints the release, the mod format, the highest `interface` this compiler builds, and `api`, the number of this command line's JSON. `api` goes up when a member is removed or changes its meaning; ignore members you don't know.
- `catalog` lists everything a mod can change: each shaper with its attributes (value, lowest and highest) and abilities, each ability's rank count, number tables and single numbers with a label, unit and the normal game's values (`part` says what a technical number belongs to; label and part are unique within an ability), for a single number also its range or, in `locked`, why it can't be changed, for a table that counts something (activations, stacks) the smallest sensible count in `wholeFrom`, the stat items, and the limits of the other blocks. The same copy gives the same bytes. With `--art` it writes the portraits and icons as PNG files instead; a file that is already right isn't written again.
- `inspect` prints the findings of the check and the build, the levelling per level, the lines players read, the mod's version and every table that differs, each beside the normal game's. A mod with errors is answered too, without the blocks that have them (`left` names those); only when nothing but the ability points is wrong, `levelling` still shows the mod's own levels, marked `"refused": true`. The version needs a copy that the setup made; `whyNoVersion` says why it is empty. Exit codes: 0 no error, 1 an error in the mod, 2 wrong arguments or a copy that can't be read.
- `tooltip` prints abilities' texts with the mod's numbers at every rank, and the normal game's. Each text also comes in pieces (`parts`, in order): a piece that is a number read from one field has its `script` and `field`, together the catalog's `<script>.<table>` or `<script>.<name>`; a calculated number has neither.
- `serve` opens the copy once, then answers one JSON request a line on its input with one JSON line on its output, until the input ends. Opening takes about two seconds, an answer a fraction of one. Start it after the copy's first setup, or `version` stays empty. A request is `{"id": 1, "cmd": "inspect", "mod": "<mod folder>"}`; `cmd` is `version`, `catalog`, `inspect` or `tooltip` (with `"scripts": ["<script>"]`). The answer is `{"id": 1, "ok": true, "result": ...}` or `{"id": 1, "ok": false, "error": "..."}`.

A finding reads `<severity> <rule> (<place>): <message>`. Output of a real run on a test package:

```
> go run ./tools/modc check testdata/mods/tm_ranks
mod tm_ranks: ok (0 warning(s))

> go run ./tools/modc check testdata/mods/bad/levelling.points/tm_bad
error levelling.points (levelling.points[1]): at level 2 a player has had 4 points but the gate opens only 3 ranks by then: a point that can't be spent at the level it is granted (a bot then asserts in the game, LabsPlayer.cpp 1054); grant it later or open the gate earlier
mod tm_bad: 1 error(s)

> go run ./tools/modc describe testdata/mods/tm_rules
Test Rules
Rules: First to 20 kills wins; respawn 8 s; XP x1.5.
Played on every map.

> go run ./tools/modc check --json testdata/mods/tm_rules
{
  "mod": "tm_rules",
  "ok": true,
  "needsRankGate": false,
  "findings": []
}
```

`report`'s first and last lines on the worked example, run on the game's files:

```
Mod ultimate_five: Q/W/E 5 -> 5 ranks, the ultimate 3 -> 5; resample linear; package DG_Mod_ultimate_five.package (116 variants)
...
Totals: 116 scripts with variants (59 with changed tables, 57 naming variants) of 571 scripts the shapers reach; tables: 106 resampled (2 whole-number tables with decimals, 0 count tables kept whole), 1 set by an exception, 1 kept by an exception, 13 undecided (arithmetic 1, constant 1, length 2, no-group 5, no-reader 2, other-rank 2), 321 per-rank unchanged, 0 level-scaled, 894 one-entry; exceptions: 2 applied, 0 unused, 0 unknown; 5 references from outside, 0 untraced reads
```

A *reference from outside* (`abilities.outside-reference`, a warning) is a script no shaper uses, such as a bot's decision or an item's effect, that names an ability with a variant: it keeps naming the normal ability.

Without a command line, put the mod into the `mods` folder and start `Start-Server.exe` (or `Start-Client.exe`): its setup checks every mod there and says in its window why one is left out ([troubleshooting.md](../troubleshooting.md#mods)).

## The rules

`modc rules` prints this table, then the build's findings below: the compiler's own table, which every finding's rule comes from. Each rule has a failing test package in `server/testdata/mods/bad/<rule>/`.

| Rule | What it checks |
|---|---|
| `mod.json` | `mod.json` exists, is one strict JSON object (no unknown member, the right types) of at most 1 MB |
| `mod.format` | `format` is 1 |
| `mod.id` | `id` is the folder's name: `a`-`z`, `0`-`9` and `_`, 2 to 24 characters, without `_mod_` and not starting `mod_` |
| `mod.text` | `title` 1 to 24 characters, `description` at most 200, no control characters |
| `mod.interface` | `interface`, when given, is 1 to 4 |
| `mod.needs-interface` | a mod with an `economy` or an `items` block states `interface` 2 or more, one whose `economy.xp` states `minions` or `workers` `interface` 3, one with `abilities.numbers` `interface` 4 |
| `mod.files` | the folder holds only `mod.json`, `card.png`, `maps\<Name>\` (with a `map.json`) and `skins\<name>\`, and no link (a symbolic link or a junction): nothing is read through one |
| `mod.card` | `card.png` is a PNG of at most 512 KB, 64 to 1024 pixels a side |
| `mod.skins` | every skin in `skins\` passes the skin compiler's own checks |
| `mod.limit` | at most 16 maps and 16 skins, 512 files and folders and 64 MB in the folder, 1024 exceptions, 1024 single numbers, 1024 edits, 64 listed maps, 128 items: measured before anything else is read |
| `mod.number` | every number in `mod.json` is finite and fits the game's number size (about 3.4 × 10^38 either way) |
| `maps.mode` | `maps` is `"all"`, `"own"` (the mod brings maps) or a list that isn't empty |
| `maps.name` | a listed map is a tag (`a`-`z`, `0`-`9`) or a map name (letters, digits, `_`), at most 80 characters, listed once |
| `maps.check` | every map in `maps\` passes the map compiler's own checks, and its folder is its name |
| `maps.reserved` | a map's name in `maps\` doesn't contain `_mod_` |
| `levelling.ranks` | `abilityRanks` and `ultimateRanks` are 1 to 8 |
| `levelling.gate` | `gate.k` and `gate.every` are 1 to 20; Q/W/E's top rank opens by level 20 |
| `levelling.ultimate` | `ultimateLevels` rise within 1 to 20, there is one for each rank the ultimate takes by itself, and the patched game can compute them |
| `levelling.start` | a start rank is 0 to its rank count and open at level 1, the ultimate's too |
| `levelling.points` | `points` are 20 numbers of 0 to 3; every point can be spent at the level it is granted; they sum to the ranks' need (fewer: a warning) |
| `shapers.health` | `health.level1` is 0.5 to 3, `health.sameAt` 2 to 20; a warning when a shaper's growth would fall below 0 |
| `shapers.member` | an edit's member is an attribute this version supports |
| `shapers.edit` | an edit has exactly one of `set` (-100000 to 100000) and `scale` (0 to 100); `shapers` is `"all"` or a list of names |
| `shapers.conflict` | an attribute is edited once per shaper; `baseHealth` and `healthPerLevel` not beside `health` |
| `shapers.range` | a value stays in its attribute's [range](#shapers); the `health` block leaves every shaper at least 110 maximum health at every level |
| `abilities.resample` | `resample` is `"linear"`; a warning when the rank counts are the normal ones and the block sets nothing (nothing to resample), or when they change without an `abilities` block |
| `abilities.exception` | an exception names a script and a table and has `values` (1 to 8) or `keep: true`, not both; a table once |
| `abilities.number` | an entry of `abilities.numbers` names a script and a number and has a value, which isn't 0 |
| `abilities.number-twice` | a script's single number is set once |
| `abilities.number-table` | a number for each rank is set by an exception, not by `abilities.numbers`, and never by both (the build finds it too) |
| `economy.empty` | the `economy` block and its `xp`, when given, state something |
| `economy.xp` | the five factors are 0 to 10 |
| `economy.death-timer` | `deathTimer` has its three members, each in its range, and `gone` isn't before `until` |
| `economy.base-speed` | `baseSpeed` has its three members, each in its range |
| `economy.power-level` | `powerLevel.vim` is 50 to 5000 |
| `economy.takedown-vim` | `takedownVim` has its six members, each in its range, `min` isn't above `max`, and there is a `powerLevel` |
| `economy.permanent-stats` | `permanentStats.price` is 1 to 20000; a warning when it is no multiple of the mod's `powerLevel.vim`. `permanentStats.stats` names entries (`Life`, `Resilience`, `Will`, `Power`, `Time`, `Hunger`), each with at least one stat, checked as an item's |
| `items.item` | the list isn't empty; an entry names a stat item (`Basic_`, `Advanced_`, `Legendary_`) and has a `price`, `stats` or both |
| `items.price` | a price is 1 to 20000; a warning when it is no multiple of the mod's `powerLevel.vim` |
| `items.stats` | a stat is one of the [table](#items)'s, above 0 and not above its most |
| `items.twice` | an item is changed once |
| `rules.victory`, `rules.start-level`, `rules.respawn`, `rules.minions`, `rules.gold`, `rules.xp`, `rules.bindings`, `rules.wells`, `rules.surrender`, `rules.lobby-preset` | the [rules block](#the-rules-block)'s members, as in a map package |

**The build's findings.** Building a mod on a game copy (the setup, and `modc report` for the ability tables) finds what only the game's files can tell. An error keeps the mod out of that copy; the setup's window names it with its first error. Whatever a mod's content causes keeps only that mod out: the other mods, the normal game, the maps and the skins are built as before. If the mods can't be built at all, the game is set up without them and the launcher says so.

| Finding | What it means |
|---|---|
| `shapers.unknown` (error) | an edit names a shaper the game doesn't have |
| `mod.skins-unbuilt` (warning) | the mod's `skins\` are left out: this version doesn't build them |
| `items.unknown` (error) | an entry names no stat item of the game, or a stat the item doesn't have there |
| `items.price-tree` (error) | a component costs more than an item built from it, with the mod's prices and the game's: the finding names both items and both prices |
| `items.price-step` (warning) | stat items whose prices the mod leaves alone cost no multiple of its `powerLevel.vim` |
| `abilities.exception-unused` (warning) | an exception settles nothing: a `keep` on a table the rule leaves alone, or a script no shaper uses |
| `abilities.exception-unknown` (warning) | an exception names no script of the game, or no number table of its script |
| `abilities.number-unknown` (error) | an entry of `abilities.numbers` names no script of the game, one no shaper uses, or a number its script doesn't have |
| `abilities.number-range` (error) | an entry of `abilities.numbers` has a value outside a quarter to four times the normal game's; the finding says the range |
| `abilities.number-refused` (error) | an entry of `abilities.numbers` sets a number that [can't be changed](#single-numbers); the finding says why |
| `abilities.outside-reference` (warning) | a script no shaper uses names an ability with a variant; it keeps naming the normal one |
| `build.shipped`, `build.suffix` (errors) | a record or file the build would write is already the game's, or a name of the game already ends in the mod's `_mod_<id>`: rename the mod |
| `build.bundled` (error) | a map in `maps\` has the name of a map the server or another mod already has |
| `build.maps` (error) | the mod may be played on no map of this copy |
| `build.limit` (error) | over a [limit](#the-limits) of one mod's build |
| `build.extra` (error) | the compiler's own check of the ability script package's file name; a mod can't cause it |
| `build.catalog-collision` (error) | one of the mod's records would get the same catalog number as another mod's or a custom skin's: rename the mod |
| `build.id-collision` (error) | one of the mod's records or maps would get the number the game finds a record by (made from its name) that a record of the game, of the server's maps and skins, or of another mod already has: rename the mod or the map |
| `build.path-collision` (error) | one of the files the mod's build writes would get the number the game finds a file by (made from its path) that a file of the game, of another archive of the copy or of another mod already has: rename the mod or the map |
| `build.script-key` (error) | one of the mod's ability scripts would get the number of a script of the game, of another mod or of a mod file left from an earlier setup: rename the mod |
| `build.failed` (error) | the mod's content can't be built on this copy: one of its maps fails the map compiler's build, its rules or levelling can't be written into the game's records, or a number of an exception can't be stored |

When two mods clash, the one whose id sorts later is left out, and the launcher's row names the other one by its title (*can't be used together with "…"*): switch one of the two off.

`modc rules` lists these too; they come only from a build.

## The limits

| What | Limit |
|---|---|
| `mod.json` | 1 MB |
| Texts | id 2 to 24 characters, title 24, description 200; each line players read 200 characters (a longer one is cut) |
| `card.png` | 512 KB, 64 to 1024 pixels a side |
| Ranks | 8 for Q, W and E, 8 for the ultimate; 3 points at one level |
| Exceptions | 1024 in a mod, 8 values each; a script's and a table's name 96 characters |
| Single numbers | 1024 in a mod |
| Edits | 1024 in a mod |
| Changed items | 128 in a mod |
| The folder | 16 maps, 16 skins, 512 files and folders, 64 MB in all; a map list of 64 |
| One mod's build | 64 map records (variants and its own maps together, counted before anything is built), 4096 shaper records, 64 MB of files, an ability script package of 32 MB |
| A game copy | 16 mods; a server hands out 16 |
| The match's chat | one line: *Mod: <title>* |
| What a server hands out | a mod's folder of at most 1,024 files and 1 GB in all; only `mod.json`, `card.png`, `maps\<Name>\` and `skins\<name>\` travel, each map's and skin's files within their own formats' limits |
| What a player keeps | downloaded mods from one server 16 and 2 GB, 32 and 4 GB in all; the player's own mods don't count |

## Versions

A mod's **version** is the SHA-256 of its build: the mod's settings as read from `mod.json` (so spacing and the members' order don't matter) and every record and file the build writes for it, its own maps and its ability script package included. Logs show its first 8 or 16 hex digits. Two PCs with the same mod and the same untouched game files build the same version, whatever other maps or skins they have. `card.png` isn't built, so it doesn't change the version.

**Why every machine must build the same version:** a player's game and the match host each build the mod themselves, and a match only works when both play exactly the same numbers. So the server compares versions:

- the server knows the version of each mod its match hosts' copy holds;
- each player's game tells the server, at the login, which mods it holds in which version;
- a player whose game holds a mod in another version, or not at all, can't create or join a game with it: a game they create is made without the mod, and a join is refused, each with a *System* line that says why and what to do;
- a host machine (another region) runs a game with a mod only when its copy holds the mod in the main server's version.

A player's `Start-Client.exe` keeps a mod it downloads only when its own build gives the server's version. A different version comes from other game files or another release (whose compiler may build other bytes). The server reads and hashes a mod's folder at its start, so a folder changed while it runs no longer matches what it hands out: restart the server after changing a mod, so that it builds and hands out the new version. A new version of a mod keeps its rating board ([below](#the-rating-of-a-mod)).

## How a mod reaches players and match hosts

**On the server.** The mods are folders in the `mods` folder beside `Start-Server.exe`. Its setup builds every mod there into the match hosts' copy, and `custom_mods` in `Start-Server.ini` names the ones a custom game's creator may pick ([hosting.md](../hosting.md#mods)).

**To the players.** The server hands each mod a creator may pick, and that its match hosts' copy holds, to the players' `Start-Client.exe` through the tunnel, as the folder it is. In the launcher the server's mods are the *Mods* group, each with its title, its description, its card and a switch. **Play** downloads the mods that are switched on and missing (or in another version), checks each with every rule above, builds it from the player's own game files and keeps it only in the server's version; then it builds the mods that are switched on into the game. A mod switched off is neither downloaded nor built. A mod the player put into the `mods` folder beside `Start-Client.exe` is their own: the launcher shows it as *Your own* and never replaces it. The CREATE GAME dialog offers a player only the mods their game holds in the server's version.

**To host machines.** A host machine builds the mods of the `mods` folder beside its own `Start-Server.exe`: copy the main server's `mods` folder there. It tells the main server which mods its copy holds, with their versions; a game with a mod goes only to a host machine that holds it in the main server's version.

## Trying a mod on your own PC

**This PC** in the launcher is a server on your own PC, and it uses the `mods` folder beside `Start-Client.exe`:

1. Put the mod's folder into `mods` beside `Start-Client.exe` (`mods\my_mod\mod.json`).
2. Make a `Start-Server.ini` in the same folder with the line `custom_mods = my_mod` (or `all`). This PC reads it.
3. Start `Start-Client.exe`, select **This PC** and click **Play**: the *Mods* group shows your mod as *Your own*, and Play builds it into your game. A mod that breaks a rule isn't built: its row says *Your mod has a mistake: <rule>: <message>. modc check lists all of them.* with the first rule it breaks (for a `mod.json` that can't be read *Your mod can't be read.* and where the mistake is), and `Start-Client.exe`'s output has a `[skipped] client mods` line with the same rule (`modc check` lists them all).
4. In the game, CUSTOM, CREATE GAME: pick your mod in the *Mod:* list. The lobby shows "Mod: <title>", and the match's chat prints its text.

After a change to the mod, close the game and click **Play** again: the game reads its records only at its start.

## The rating of a mod

Each mod has its own rating and its own board on the Leaderboard (`mod:<id>`, under the *Mods* tab). A custom game with a mod is rated only there, by the same rule as any custom game: a winner, the same number of human players on both teams (bots filling the other seats don't count), the lobby set to *Rated*, and no kill race, Binding race or time limit (the map's, the mod's or the lobby's). The lobby's *Rated: <title>* and the match's *System* line are decided by that same rule: the line is the plain *Mod: <title>* when the game will count once it has a winner, and *Mod: <title> (Unrated)* when it won't, for example with more human players on one team. It never changes a player's Standard, Draft or Custom rating. The board belongs to the id, not to the version, so a new version keeps its ratings; after a big balance change the server's operator can clear a mod's board once per version ([hosting.md](../hosting.md#mods)).

## The test packages

`server/testdata/mods` holds small made-up mods: `tm_ranks` (levelling, health, edits and exceptions), `tm_rules` (rules only), `tm_maps` (a map of its own, `"maps": "own"`, and a skin package that isn't built), `interface2/tm_economy` (the economy and the items blocks), `permanent/tm_permanent` (permanent stats), `interface3/tm_xpkinds` (the lane minions' and the well workers' experience, interface 3), `interface3/needs-interface/tm_bad` (`minions` with interface 2), `interface4/tm_numbers` (an ability's single numbers, interface 4), `interface4/needs-interface/tm_bad` (`numbers` with interface 3), and `bad/<rule>/tm_bad`, which fails that rule.
