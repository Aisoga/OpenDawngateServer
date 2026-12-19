# mods

The mods' folder: one mod package per sub-folder, named after the mod's id (`a-z`, `0-9` and `_`, 2 to 24
characters; for example `quick_ranks`). A mod changes how a custom game plays when its creator picks it beside the
map: its rules (gold, respawn, a kill race, ...), how abilities rank up, the shapers' health and other attributes,
and the maps it may be played on. One mod per game; classic games stay as they are.

A package holds only text and its maker's own work, never game files or code:
- `mod.json`: the mod's id, title (at most 24 characters), description (at most 200) and what it changes;
- `card.png` (optional): its picture;
- `maps/<Name>/`: maps that come with the mod (map packages, as in the `maps` folder);
- `skins/<name>/`: skins that come with the mod (skin packages, as in the `skins` folder).

When a mod changes how many ranks an ability has (`levelling`), its numbers are spread over the new ranks along the
classic curve (`abilities.resample`, `"linear"`): the first and last rank keep classic's numbers, and the ranks
between are rounded as coarsely as they can be without two ranks giving the same number (whole numbers where that
works, else 1 to 4 decimals: a cooldown 10/9/8/7/6 over 6 ranks is 10/9.2/8.4/7.6/6.8/6). Numbers that count
things (stacks, charges, targets) stay whole. `go run ./tools/modc report ..\mods\<id> --copy <game copy>` lists
every number and the few the rule leaves to the mod's `exceptions`.

Everything a mod changes is built on each PC from that PC's own game files. The format is described in
`docs/development/mod-packages.md` (the code: `server/internal/setup/modc`, `format.go`); an example is
`server/testdata/mods/tm_ranks/mod.json`.

- Check a mod: `go run ./tools/modc check ..\mods\<id>` (from `server\`); `go run ./tools/modc describe ..\mods\<id>`
  prints what players read about it; `go run ./tools/modc rules` lists the rules.
- The tests don't read this folder: their mods are fixtures in `server/testdata/mods`.

The public repository ships this folder empty: the mods are their makers' and stay out of it.
