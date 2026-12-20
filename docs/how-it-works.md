# How the restoration works

This page explains, in plain terms, what the project rebuilt and how the pieces fit together. You don't need it to play or to host.

## What was lost

The Dawngate client (build 1.0.903.854, late 2014) is preserved on archive.org. It needed two kinds of online servers, and both went offline in 2015. Neither was ever released.

- **EA's online platform ("Blaze")**: logins, accounts, the menus' data, the store, matchmaking, parties and chat.
- **The game server**: one per match. It ran the match itself, with units, abilities, damage, bots and the rules of the map, and sent the result to every player over the RakNet network library.

## What the client still has

The client contains much more than a client needs. The game shares one simulation between client and server. The server's code paths are still in the client, just switched off, and so are the scripts that define the gameplay rules: about 1,400 Lua scripts for every ability, item, creature and bot.

What the client doesn't have is the server's outer shell: accepting players, taking their commands, running the server's update loop, and sending the world to the players. The project reconstructed that part by studying how the client reads and writes every network message.

## The pieces

```
   Player's PC                       Server PC
  +------------------------+        +--------------------------------------------+
  | Dawngate.exe (patched) |        | Start-Server.exe                           |
  |                        | Blaze  |   logins, accounts, menus, matchmaking,    |
  |                        |<------>|   parties, chat, website, tunnel           |
  |                        |        |        |                                   |
  |                        |        |        | starts one per match              |
  |                        |        |        v                                   |
  |                        | RakNet | Match host: Dawngate.exe + dgsim.dll       |
  |                        |<------>|   runs the game's own simulation as the    |
  |                        |        |   match's server                           |
  +------------------------+        +--------------------------------------------+
```

**The server** (`server/`, written in Go) replaces EA's platform. It speaks the same protocol the client expects: the same secure handshake, the same message formats and the same notifications. It stores accounts, collections, perk pages and match history in a SQLite database. It also runs the matchmaker, the website and the encrypted tunnel, which is the only way players reach it.

**The match host** (`gms/`, written in C++) replaces the game server. It's an unusual design:

- Each match runs inside an unmodified copy of the game's own `Dawngate.exe`.
- The project's `dgsim.dll` is loaded in place of one of the game's libraries.
- The DLL switches the game into server mode and runs the game's own simulation, with the original Lua scripts, as the match's server.
- It adds the pieces the client lacks: the server's update loop, damage and death handling, command intake, sending the world to the players, fog of war, match flow (waves, camps, wells, the end of the match), bots' team decisions, and the network session with the players.

Because the game's own code and data run the match, every shaper, ability and item behaves the way the original game defines it. The match host runs without a window, graphics or sound.

**The player's game copy** is patched in a few places, in its own copy and never in your download:

- It contacts `Start-Client.exe` on your own PC (`127.0.0.21`, or the next free address up to `127.0.0.29`) instead of EA's addresses.
- It keeps its options and log in folders of its own (`%APPDATA%\DawngateData1`, `Documents\Dawngate1`) and may run beside another Dawngate client.
- It trusts a certificate authority made fresh for your PC, instead of EA's.
- Its network sockets stay on the addresses it needs, and router port-opening (UPnP) is switched off.
- It may use 4 GB of memory instead of 2 GB, so long matches don't run out.
- It loads every player's shaper before a match, sounds included. The game loads only as many seats as the match has players, counted from the first seat, and the match host seats the second team from the sixth seat on, so without this change the second team's shapers made no ability sounds on the other players' PCs in a match of fewer than six players.
- It lets a server's mod change at which level an ability's rank opens, and it shows one pip less on the ability bar for each rank a mod gives an ability beyond the bar's pips; neither changes anything in the normal game.

**The tunnel** carries every connection to every server, the one on your own PC included. `Start-Client.exe` runs a small relay on the player's PC. The game connects to that relay, and the relay carries everything to the server over one encrypted port (TLS 1.3 for TCP, AES-GCM for UDP). The game's own 2014 security never leaves the player's PC. On the server's side the tunnel hands each connection to the server's services inside its own process, so the server needs no other port; its match hosts listen on a loopback address of their own, and the server and a player's relay can run on one PC.

**The server's key** is how a player knows they reach the right server. Each server has a tunnel key, and each player's `Start-Client.exe` remembers it per server. The first login to a new server stops and the server list shows the key's fingerprint, which the player compares with the one the operator publishes; the next login trusts it, and every later one checks it. A key the operator hands out, the key of the project's public server, which every release carries, and the key of the server on the player's own PC need no confirmation.

**The server list on the login screen** works without any change to how the game talks to a server:

- Since the game only ever talks to the relay on its own PC, one game copy serves every server. What differs per server is only where the relay connects to.
- The relay has a **front**: it answers the game's first requests itself (where to log in, the pre-login handshake, the connection-quality test), so the login screen appears before any server is chosen.
- The login screen's movie gets a small addition of this project's own, written in ActionScript and compiled into `Start-Client.exe`. `Start-Client.exe` adds it to a copy of the player's own movie. It shows the list, and at LOGIN it adds the pick to the login name (`alex#b`). The game sends the login name as typed, so the pick reaches the front.
- At the login, the front opens the tunnel to the picked server, checks the server's key against the one trusted before (a new one stops the first login, as above), replays the game's two pre-login requests there so the server sees an ordinary connection, and passes the login on with the pick removed. From then on the connection belongs to that server.
- After a logout the game asks the front again where to log in, so the player is back at the list. Additions and removals also travel in the login name (`alex#+<address>`, `alex#-b`), because the movie has no other way to reach `Start-Client.exe`; the front keeps the list and writes it into the game copy for the next time the login screen loads.

**This PC** is the list's fixed first entry, so that a player needs only `Start-Client.exe`. `Start-Client.exe` contains the whole server, as `Start-Server.exe` does. At the first login to This PC it sets up the match host's copy of the game and starts the server in its own process, with the tunnel, on a loopback address of its own (`127.0.21.11`); the front then connects there like to any other server, and the server stops when the game ends. If `Start-Server.exe` already runs the server of the same folder, This PC is that one: a small lock file in the folder says which program runs the folder's server, so one folder never has two.

**Updates** keep players on the newest numbered release, since a server plays only with `Start-Client.exe` of its own release. At its start `Start-Client.exe` contacts github.com once: it asks the project's repository for its latest release (nothing about the player is sent beyond what any web request carries). When that release is newer and the player agrees, it downloads the release's zip, checks every file against the release's list of SHA-256 hashes (`BUILD.txt`), and swaps the files in. Windows doesn't let a running program be replaced, but it lets it be renamed, so the running `Start-Client.exe` steps aside as `Start-Client.old.exe` and starts the new one; the next start deletes the old file. Its setup then refreshes the game copies from the new release's files.

**Custom skins** are new looks for shapers that a server offers. A skin is a small folder, a skin package, that holds only its maker's work: texts, colour shifts, painted patterns, extra pieces for the model, effect colours, a card. A picture a maker drew over one of the game's textures is stored as its difference to that texture. Each machine's setup builds the skin from its own copy of the game: the model, the textures and the effects are copies of the shaper's base skin, changed as the package says, so no package carries the game's files. The compiler that does it, `skinc`, checks every file against a fixed list of rules and builds the same bytes on every machine, so a skin has a version, a checksum of what it builds. The server hands its packages to the players' `Start-Client.exe` through the tunnel; each checks and builds them against its own game and keeps one only when its version is the server's. Every game in a match draws every player's shaper, so each needs the files of every skin in use there; a 2014 game asked to draw a skin it lacks could break. So `Start-Client.exe` tells the server which skins its game holds, with their versions, and the server offers a custom skin in a game only when every player's game holds it.

**Mods** change how a custom game plays: its rules, how abilities rank up, the shapers' health and other numbers, and the maps it is played on. A mod is a folder with a `mod.json` that states only how its games differ from the normal game; it holds no program and no file of the game. Each machine's setup compiles it with `modc` from its own copy of the game into *variants*: copies of the game's records (a map's rules and levelling, a shaper's attributes and abilities, an ability script's number tables) under new names that carry the mod's id. A game with the mod names the variants, every other game the originals, so the normal game and every mod live side by side in one copy and nothing is replaced. When a mod gives an ability more ranks, its number tables are spread over the new ranks along the original curve, with the first and the last rank kept. As with skins, the build is the same on every machine, so a mod has a version; the server hands its mods to the players' `Start-Client.exe`, each builds them and keeps one only in the server's version, and the server lets a player into a game with a mod only when their game holds it. The format: [mod-packages.md](development/mod-packages.md).

## Why three languages

- **Go** for the server and the release's two programs: a single program file with no installation, modern TLS, and enough flexibility to also speak the client's old TLS 1.1 handshake.
- **C++** for the match host, because it runs inside the 32-bit game process and calls the game's own code.
- **Python** for the developers' setup and test scripts. The release doesn't need it: its setup is written in Go and tested to produce the same result byte for byte.

The detailed decision records are in [development/decisions/](development/decisions/).

## What's not in this repository

- No game files. Every player downloads the client from archive.org, and the setup checks it against a list of the original files' checksums ([`file_manifest.csv`](file_manifest.csv)). The files the setup adds to the game are made on the player's machine from the player's own copy. One file ships ready-made: the physics mesh of the cut map Anshavar Pass (`MM_Map_v3`) in PhysX's cooked form (`server/internal/setup/mapmm/physmesh`). Its triangles are our own, a floor and walls traced from the map's line-of-sight image, plus the search tree NVIDIA's cooker builds over them. Only that cooker can make the file, and running it on every player's machine would mean shipping an extra program.
- The reverse-engineering notes and research tools that led here aren't published. The code's comments still name the parts of the client each piece relies on.
