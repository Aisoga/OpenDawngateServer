# skins

The custom skins' folder: one skin package per sub-folder, named `<shaper>_<skin>` (for example `kindra_example`).
A package holds only its maker's own work (texts, recolours, paint masks and overlays, extra geometry, ability
effect colours, its card); everything else comes from the player's own game files when the setup builds it. The
format, its rules and limits: `docs/development/skin-packages.md`.

- Build the skins into a game copy: `go run ./tools/mapsetup --skins ..\skins [--client] <copy>` (from `server\`).
- Offer them in shaper select: `dgserver --skins ..\skins` (or `--custom-skins`, this folder).
- Check a package: `go run ./tools/skinc check --copy <game> --set ..\skins`; `go run ./tools/skinc rules` lists
  the rules.
- The tests don't read this folder: their packages are fixtures in `server/testdata/skins`.

The public repository ships this folder empty: the skins are their makers' and stay out of it. The release has its
own empty `skins` folder beside its programs, with a `README.txt` for operators and players (made from
`re/scripts/release/skins-README.txt` by the release build). How operators install skins: `docs/hosting.md`
(Custom skins); what players see: `docs/playing.md`.
