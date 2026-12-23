# Reference

Settings, commands, ports and limits of the release's two programs. For explanations, see [hosting.md](hosting.md) and [playing.md](playing.md). The Linux server's `start-server` takes the same settings and options as `Start-Server.exe`; what differs is in [Linux](#linux).

- [Start-Server.ini](#start-serverini)
- [Start-Server.exe options](#start-serverexe-options)
- [Start-Client.exe and Start-Client.ini](#start-clientexe-and-start-clientini)
- [Extra server options (server_flags)](#extra-server-options-server_flags)
- [The Dawngate-Data folder](#the-dawngate-data-folder)
- [Ports](#ports)
- [Linux](#linux)
- [Limits](#limits)
- [The issue tracker's API](#the-issue-trackers-api) (and [checking logins](#checking-logins))

## Start-Server.ini

`Start-Server.exe` writes this file next to itself on its first start. Use `key = value` lines; lines starting with `;` are comments. After editing, start `Start-Server.exe` again.

| Key | Default | Meaning |
|---|---|---|
| `address` | `127.0.0.1` | The address the server listens on and tells players. `127.0.0.1` means this PC only. Use a LAN address (for example `192.168.1.20`) for your home network, or your public internet address for a public server. |
| `bind` | empty | Only for a public server behind a router: this PC's LAN address, which the router forwards to. |
| `i_accept_the_risk` | `no` | A public address starts only with `yes` (or `--i-accept-the-risk`). |
| `profile` | `auto` | `auto` uses `public` for a public address and `home` otherwise. `public` requires the tunnel and turns on the limits. |
| `tunnel` | `auto` | The encrypted tunnel: `auto` and `on` turn it on, for every address. Players then reach the server only on `gateway_port`. `off` is an option for developers: the server's plain ports instead, and players need `Start-Client.exe --tunnel off` (not allowed with `public`). A file from an earlier release keeps its value; `auto` now means on. |
| `gateway_port` | `42128` | The tunnel's port, TCP and UDP. |
| `shaper_select` | `on` | `off` skips shaper select, and everyone plays Fenmore. |
| `halloween` | `off` | `on` shows the map's Halloween decoration (candles, pumpkins, jack-o'-lanterns and a tomb around the map) in every match on this server. `Start-Client.exe` prepares every player's game for it (`game\Data\zz_Halloween.snap`), and the game shows it only in matches on a server that has it on, so players can switch between servers with and without it. A change takes effect at the next start of `Start-Server.exe`. |
| `pause` | `on` | A player in a custom or practice game may pause it with the keyboard's Pause key (the game's own pause: everything stands still, the chat stays open). A System line in the chat tells everyone who paused, how many pauses that team has left, when the other team may resume and when the game runs again. A matchmade game is never paused, and spectators can't pause. `off` turns the pause off. It doesn't concern the gameplay tips: a practice game with one player and bots stands still while that player reads a tip, also with `off`. |
| `pause_per_team` | `3` | The pauses each team may take per match (0-99). A lone player in a practice game has no limit. |
| `pause_other_after` | `60s` | The team that paused may resume at once; the other team after this long (0s-1h). |
| `pause_max` | `5m` | A pause ends by itself after this long (`0` = never; at most 1h). The game's idle check disconnects nobody while the game is paused. An open gameplay tip holds a solo practice game for at most this long too (5 minutes with `0`), so a tip left open can't hold a match for ever. |
| `pause_countdown` | `3` | The seconds counted down before a paused game runs again (0-9), the game still standing until the end. |
| `map` | `SM_Map_v5` | The map of every match: `SM_Map_v5` (The Dawngate) or `MM_Map_v3` (Anshavar Pass, the cut one-lane map, unfinished: it follows The Dawngate's rules, and every player's game and the match hosts' copy need `game\Data\zz_MM_Map_v3.snap`, which the setup makes from the game's own files), or a map of the `maps` folder beside the program, by its name or tag (see [Maps from the maps folder](hosting.md#maps-from-the-maps-folder)). Another name stops the server at its start. See [The map](hosting.md#the-map). |
| `custom_maps` | empty | The maps a custom game's creator may pick, comma-separated: in the CREATE GAME dialog's map list (it lists the maps of `map` and `custom_maps` that the player's game has the files of; Start-Client learns them at the login), which ends the game's name with the map's tag (`~#mm` for `MM_Map_v3`, `~#sm` for `SM_Map_v5`; typing the tag works too, and a typed tag beats the list's pick). A pick of a map not offered plays on `map`. `SM_Map_v5` and `map` are always allowed. The game browser and the lobby show an `MM_Map_v3` game as `[Pass] <name>`, the lobby's map line and the browser's Map column as *Anshavar Pass* (a folder map by its package's `display` name). The maps of the `maps` folder may be named too, with the tags their packages give. |
| `custom_mods` | empty | The mods a custom game's creator may pick beside the map: the ids (folder names) of mods in the `mods` folder beside the program, comma-separated, or `all`. A mod that fails a check of the mod compiler is not offered. See [Mods](hosting.md#mods). |
| `serve_maps` | `on` | Map delivery: `on` hands the `maps` folder's packages of the maps of `map` and `custom_maps` to the players' `Start-Client.exe` through the tunnel when they log in without them (each player's `Start-Client.exe` checks a package against your version and installs it at its next start); `off` hands out none, and players copy the packages by hand. See [Maps from the maps folder](hosting.md#maps-from-the-maps-folder). |
| `serve_skins` | `on` | Skin delivery: `on` hands the custom skins this server offers to the players' `Start-Client.exe` through the tunnel when they log in without them (each player's `Start-Client.exe` checks a package against its own game files and your version and installs it at its next start; a drawn-over texture travels as its difference to the player's own); `off` hands out none, and players copy the packages by hand. See [Custom skins](hosting.md#custom-skins). |
| `custom_skins` | `on` | The custom skins this server offers, from the `skins` folder beside the program: `on` every skin package there, `off` none (the setup takes them out of the game copies), or package names, comma-separated, in order. A shaper has at most five skins, its own included: the custom ones past that are left out in this order (with `on`, by name). A package that breaks a rule or doesn't build is left out with a line saying why. |
| `skins_free` | empty | The custom skins every account owns, by name, comma-separated, or `all`. Empty: only admins and the accounts an admin granted a skin on the admin page own it. |
| `economy` | `on` | The skin economy, also `on` when the key is missing (a file of an earlier release): shaper skins and ward skins are bought in the Collection with Waypoints, which players earn by playing; every shaper, The Lantern and every announcer pack stay everyone's. A new account owns each shaper's own look and starts with 100 Waypoints. Prices and states come from `store.ini` beside the program when it exists ([below](#the-store-file-storeini)), else a shaper skin costs 750 Waypoints, a ward 400, and custom skins are held. `off`: every skin and ward is everyone's. See [The skin economy](hosting.md#the-skin-economy). |
| `waypoints_per_minute` | empty (`2.5`) | Waypoints a finished game pays per minute of match time. Each `waypoints_…` key is passed to the server only when set; empty means the default in brackets. |
| `waypoints_minutes_cap` | empty (`45`) | The most minutes of a game that pay. |
| `waypoints_win` | empty (`25`) | What a won game adds. |
| `waypoints_first_win` | empty (`60`) | What an account's first win of the day (UTC) adds. |
| `waypoints_practice_factor` | empty (`0.5`) | The share (0 to 1) a game pays without players on both teams, or one that doesn't count for the Leaderboard (practice, bots filling the teams, match rules, a map's or the lobby's own win condition). |
| `waypoints_min_minutes` | empty (`10`) | A shorter game pays nothing; a player who left before the end gets nothing either. |
| `waypoints_daily_cap` | empty (`0`) | The most Waypoints an account gets from games in one day (UTC); `0` is no cap. A whole number. |
| `start_waypoints` | empty (`100`) | The Waypoints a new account starts with (with `economy = off`: 1000). A whole number. |
| `skin_drop_chance` | empty (`0.02`) | The chance (0 to 1) that a game which pays a player Waypoints also puts a ward skin into that player's loot bag: one the store sells that the player doesn't own, at most one per game; times `waypoints_practice_factor` in the games that pay at that share. `0` switches it off. Shaper skins don't drop. See [Ward skins in the loot bag](hosting.md#ward-skins-in-the-loot-bag). |
| `new_player_games` | `0` | An account that played fewer full 5v5 matches than this is new: ten players and no bots, and it stayed to the end; custom, queued and modded games all count, also those from before you set the key. In a custom game's lobby a sprout marks a new player (who can hide it for that game), and everyone else on the two teams agrees not to target them on purpose before the game starts. A queue match names its new players in a chat line. `0` switches all of it off; `5` is a good number. |
| `waypoints_new_player` | `1` | The bonus everyone gets for a full 5v5 with a new player who showed the sprout and stayed to the end, as a multiple of the match's own Waypoints: `1` doubles them, `0` gives none. Needs `new_player_games` above 0 and `economy = on`. |
| `economy_reset` | `off` | `on` resets each account made before the economy once, at its next login (needs `economy = on`, else the server doesn't start): its shaper skins and wards that aren't everyone's are taken away (custom skins an admin granted stay), a saved skin or ward choice falls back to the default, and it gets the gift below on top of its Waypoints. Accounts made while the economy is on are never reset. Back up the database first; `off` later stops further resets but undoes none. See [Resetting older accounts](hosting.md#resetting-older-accounts). |
| `economy_reset_gift` | empty (`1500`) | The reset's gift in Waypoints. A whole number. |
| `economy_reset_gift_per_game` | empty (`30`) | The reset's gift for each game the account finished in the match history (practice games too). A whole number. |
| `economy_reset_gift_games_cap` | empty (`3000`) | The most the per-game part of the gift pays. A whole number. |
| `dedicated` | `no` | `yes` sets up and runs only the match hosts' copy `Dawngate-Data\host`, never a copy for playing, also with `tunnel = off`. A complete folder then starts without `Dawngate.zip`. See [A server that only hosts](hosting.md#a-server-that-only-hosts). |
| `signup` | `open` | Who can make accounts: `open`, `invite` or `closed`. See [Accounts](hosting.md#accounts). |
| `signups_per_address` | `3` | Under `open`: the most accounts one internet address may make per day. `0` means no limit. Home-network addresses never count. |
| `log_days` | `30` | Delete logs older than this many days. `0` keeps them. |
| `web_port` | `443` | The website's HTTPS port. `0` turns the website off. |
| `web_domain` | empty | Your domain name for the website, for a free Let's Encrypt certificate. Needs TCP 443 forwarded. |
| `web_email` | empty | An e-mail address for Let's Encrypt (optional). |
| `web_proxy` | `off` | `on` puts the website behind a reverse proxy such as nginx that already serves HTTPS on port 443: the website then listens on `127.0.0.1:<web_port>` over plain HTTP, for the proxy only, and has no certificate of its own. Needs `web_domain` and a `web_port` above 1023 (for example `8095`); `web_email` isn't used. See [The website behind nginx](hosting.md#the-website-behind-nginx). |
| `web_site_dir` | empty | Your own website: a folder of static files the server serves at every address its own pages and endpoints leave free (`/` = `index.html`; `/x` = the file `x`, `x.html` or `x/index.html`; a miss gets the folder's `404.html` with the status 404). Relative to the program's folder, or a full path; read at each request, so a link to the folder can be switched while the server runs. Never served: names starting with a dot, anything outside the folder, anything under `/api`, `/admin`, `/issues`, `/status.json` and `/dawngate`. See [Your own website](hosting.md#your-own-website). Needs `web_port`. |
| `web_pages` | `on` | The server's own pages for players on the website (`/`, `/signup`, `/password`, `/account/...`, `/status`, `/privacy`, `/terms`, `/download`). `off` leaves them out for your own site in `web_site_dir`; `/status.json`, `/api/...`, `/admin`, `/issues` and the client package's file stay (with `web_site_dir`, `/issues` and `/issues/<id>` redirect to your `/rules` and `/rules/?id=<id>`). Without `web_site_dir` those addresses then answer 404. |
| `issues` | `off` | `on` adds the issue tracker to the website: the pages *Check the rules* at `/issues`, where players log in with their game account and say whether the server's guesses about the original game look correct or wrong, with a note and up to three YouTube links (only the video ids and times are stored; the server never contacts YouTube), and the same as JSON for your own site under `/api/site/rules`. Needs `web_port`. |
| `client_package` | `off` | `on` hands out the game client for your server: the Windows release of the server's own version, with a `Start-Client.ini` that preselects your server and trusts its key, at `/dawngate/download/OpenDawngate-<name>.zip` and on the website's **Download** page. The server downloads that release from github.com once and keeps it in `Dawngate-Data\data\client-package`. Needs the tunnel. See [Hand out a ready package](hosting.md#hand-out-a-ready-package). |
| `folder` | `Dawngate-Data` | Where the game copies, certificates, accounts and logs go: relative to the program's folder, or a full path. |
| `zip` | empty | Where `Dawngate.zip` is, if it's not next to the program or in your Downloads folder. Only needed for setup and repairs. Set, it turns the download off. |
| `game_sources` | empty | Mirrors of `Dawngate.zip`, separated by commas: tried in turn after archive.org when the zip is downloaded ([Downloading the game](hosting.md#downloading-the-game)). Every download is checked against build 1.0.903.854; a source with another file is skipped. |
| `rule_presets` | empty | Your own presets for custom games' rules: a file in `Dawngate-Data\data` (for example `presets.txt`) with a line `id \| Name \| rules` each, such as `brawl \| Bind Brawl \| pick=random,shop=onDeath,victory=bind1`. A map may suggest a preset by its id, `default_rules` may name one, and the game browser shows a game whose rules are exactly a preset's as `[Name] <name>`. Bad lines are left out with a line in the server's log. Read at the start. See [Custom games' starting rules](hosting.md#custom-games-starting-rules). |
| `default_rules` | empty | The preset every custom game's lobby starts with (`standard`, `draft`, `aram`, `allRandom` or an id of `rule_presets`), unless its map suggests other rules or its creator has the settings of an earlier custom game kept (a lobby opens with its creator's last settings); the lobby's creator can still change them. An unknown id is a line in the log, and lobbies start on Standard. Empty: Standard. |
| `server_flags` | empty | More server options, separated by spaces. See [below](#extra-server-options-server_flags). |
| `role` | `server` | `server` is a main server, the one players log in to. `host-machine` makes this program a host machine that runs another server's matches in its region ([below](#a-host-machines-start-serverini)). |
| `region` | empty | This server's own region, 2-8 lower-case letters (for example `eu`): the region of its own matches and of every player who chose none. Empty: no regions. See [Host machines in other regions](hosting.md#host-machines-in-other-regions). |
| `host_machines` | empty | The host machines that may register with this server, as `name=region` separated by commas (for example `na1=na`). Each needs its key in `Dawngate-Data\agents\<name>.key`, which `--new-host-machine` makes. Needs `region` and the tunnel. Read at the start. |
| `region_names` | empty | The names players see for the regions (the play screen's Preferred Region, the group lobby, the custom lobby, the game browser), as `region=name` separated by semicolons (for example `eu=Europe; na=NA (Virginia)`), at most 32 characters each. Each must be `region` or a region of `host_machines`; without `region`, `local=<name>` names the server's only one. A region without a name shows its letters in capitals. Read at the start. |
| `wine` | empty | Linux only: the Wine program that runs the match hosts, for example `/opt/wine-stable/bin/wine`. Empty: `wine` from the `PATH`. |
| `discord_webhook` | empty | A Discord webhook address (`https://discord.com/api/webhooks/…`) for the match results, unless they have their own. Keep it secret: whoever has it can post to the channel. Empty: no posts. See [Discord channel posts](hosting.md#discord-channel-posts). |
| `discord_webhook_board` | empty | The webhook for the live message: who waits in the PvP queue, the open custom games and the running matches, with their maps and mods. One message, edited in place, that notifies nobody; give it a channel of its own. Only this one; never `discord_webhook`. See [Discord channel posts](hosting.md#discord-channel-posts). |
| `discord_webhook_result` | empty | The match results' own webhook (empty: `discord_webhook`). |
| `discord_webhook_server` | empty | The webhook for the server's status: online, going down, back after a crash. Only this one; never `discord_webhook`. |
| `discord_names` | `on` | `off` writes "a player" instead of player names in the posts, and only numbers in the live message. |
| `discord_result_modes` | `pvp,custom` | The modes whose match results are posted, comma-separated: `pvp`, `custom`, `practice`, or `none`. A practice group's game against bots counts as `practice`. |
| `discord_result_style` | `text` | How a match result is posted: `text` lists every player and bot with shaper, kills/deaths/assists, CS, vim and final items; `image` posts a picture of the scoreboard instead, drawn with the game's icons, portraits and fonts from the data folder (it shows the game's art in your channel; without that art the text is posted). |
| `discord_invite` | `community` | The Discord box on the game's home page, which opens an invite in the player's browser: `community` (the project's own Discord), `off` (no box), or an invite link of yours (`https://discord.gg/…`). |
| `discord_bot_token` | empty | The token of a Discord bot of yours that is a member of your Discord server. With `discord_events_guild` the website lists the server's scheduled events at `/api/site/events`, for your own site's pages. The bot only reads and needs no permission. Keep it secret; the server never logs it. Needs the website (`web_port`). See [Discord events on the website](hosting.md#discord-events-on-the-website). |
| `discord_events_guild` | empty | Your Discord server's id (digits) whose events are listed. Needs `discord_bot_token`; one without the other stops the server at its start. |
| `discord_events_poll` | `2m` | How often the events are read from Discord. At least `30s`. |
| `online_count` | `on` | The main menu's status line and shaper select show how many players are online ("14 players online, 3 in a match") after the announcements. `off` turns it off. See [Announcements](hosting.md#announcements). |
| `online_count_every` | `30s` | The players-online count updates at most this often (at least `1s`). A burst of logins and logouts makes one update. |
| `call_players` | `on` | The creator of a custom game can call for players from its lobby, once every 10 minutes: players whose launcher waits in the tray get a notification if they switched that on, and players in the Matchmaking chat room get a line. The PvP queue tells the launchers by itself, at most every 5 minutes. `off` turns both off. See [Call players](hosting.md#call-players). |
| `chat_rooms` | `General, Looking for group, Matchmaking:queue:open` | The public chat rooms, comma-separated in the list's order: a name, optionally `:<capacity>` (2-1000, default 50), `:queue` (the room that gets the PvP queue's news, at most one) and `:open` (every player joins it by itself at each login, as a minimised tab; closed, it stays closed until the next login). `none` = no rooms. See [Chat rooms](hosting.md#chat-rooms). |
| `match_record` | `off` | `on` records every match: a file per match in its folder `Dawngate-Data\logs\hosts\<match>\` (`matchrec_<match>_<start time>.txt`: the seats, every player's commands, every player's position and state five times a second, the minion waves, structures, jungle camps and wells once a second, the events; about 350 KB per match minute, at most 64 MB a match). See [Recording matches](hosting.md#recording-matches). |
| `match_history_names` | `on` | The match history shows every player's name. `off`: each player sees only their own name (everyone else's games without names) and only their own list of games. See [The match history](hosting.md#the-match-history). |
| `rating_leaderboard` | `on` | The main menu's Leaderboard ranks the players by skill rating from rated games (PvP and custom games with a winner and as many human players on each team, at least one each). The screen has a tab per game type (Standard, Draft, Custom), each ranking by its own rating. `off`: by wins in every PvP and custom game, as before, without tabs. The ratings are kept either way. The Leaderboard screen's text describes the rating whatever this key says. See [The Leaderboard](hosting.md#the-leaderboard). |
| `leaderboard_active_games` | `3` | The Leaderboard lists only the players with at least this many rated games of any type (Standard, Draft and Custom together) in the last `leaderboard_active_days` days, on every tab, also when ranking by wins; a player who stops playing drops off the list and is back after playing enough again. Ratings are never changed by it. `0`: no such rule. The Leaderboard screen's text says 3 games in 28 days whatever these keys say. See [The Leaderboard](hosting.md#the-leaderboard). |
| `leaderboard_active_days` | `28` | The days (UTC, today included) in which `leaderboard_active_games` counts rated games; 1 to 3650. |
| `show_rating` | `on` | Each player sees their own skill rating in the main menu's profile box ("Rating 1532", above their name) once they have as many rated games as the Leaderboard needs (10), and the Leaderboard has a Rating column with the rating of every player listed who has that many, and a custom game's lobby shows each such team player's rating after their wins. `off`: no rating is shown (the Leaderboard keeps its four columns). The ratings are kept, and the custom lobby's team balancing uses them, either way. See [The Leaderboard](hosting.md#the-leaderboard). |

### A host machine's Start-Server.ini

With `role = host-machine` the program runs match hosts for a main server and nothing else. `Start-Server.exe --new-host-machine` on the main server writes this file. It takes these keys; a main server's other keys are ignored.

| Key | Default | Meaning |
|---|---|---|
| `role` | | `host-machine`. |
| `main_server` | | The main server's address or domain name and its `gateway_port`, for example `203.0.113.7:42128` (without a port: 42128). The host machine connects to it there over TCP. |
| `main_pin` | | The main server's tunnel key pin, 64 hex digits. The host machine refuses a server with another key. |
| `machine_name` | | This machine's name in the main server's `host_machines`: 1-32 of `a-z`, `0-9` and `-`. |
| `machine_key` | | This machine's own key, 64 hex digits, or a file that holds it. It registers only this name. Keep it private. |
| `address` | | This machine's public IPv4 address. Players' games connect to its match gateway there. |
| `bind` | empty | Only behind a router or a cloud's NAT: the address of this machine the match gateway listens on. Empty: `address`. |
| `gateway_port` | `42128` | The match gateway's port, TCP and UDP. |
| `gms_ports` | `10042-10051` | The match hosts' UDP ports, one per running match, on `127.0.0.1`. They must lie inside the main server's. |
| `log_days` | `30` | Delete the matches' logs and recordings older than this many days. `0` keeps them. |
| `custom_skins` | `on` | The custom skins its match hosts' copy gets from the `skins` folder beside the program, as on a main server: give it the main server's value and a copy of its `skins` folder. The main server offers a skin in a game that may run here only when this machine holds it in the main server's version. `skins_free` and `serve_skins` are the main server's alone: here they are ignored with a note. See [Setting up a host machine](hosting.md#setting-up-a-host-machine). |
| `folder`, `zip`, `game_sources`, `server_flags`, `wine` | | As on a main server. |

## Start-Server.exe options

| Option | Effect |
|---|---|
| `--configure` | Ask the first start's questions again. |
| `--check` | Only report what is missing; change nothing. |
| `--setup-only` | Set up or repair everything, then exit without starting the server. |
| `--dedicated` | The same as `dedicated = yes`: only the match hosts' copy. |
| `--zip <file>` | Use this `Dawngate.zip`. |
| `--game-source <url>[,<url>...]` | When `Dawngate.zip` isn't found, download it from these addresses only (not archive.org, not `game_sources`), without asking, also with `--non-interactive`. |
| `--config <file>` | Use another config file instead of `Start-Server.ini`. |
| `--i-accept-the-risk` | Accept the risk notice for a public address. |
| `--non-interactive` | Never ask anything (for scripts). |
| `--version` | Print the release's version and exit. Players need a `Start-Client.exe` of the same version. |
| `--new-host-machine <name> <region>` | On a main server: make the host machine's key `Dawngate-Data\agents\<name>.key` (an existing key is kept), add `<name>=<region>` to `host_machines`, and write the host machine's `Start-Server.ini` to `Dawngate-Data\agents\<name>-Start-Server.ini`; it prints the lines too, without the key. Restart the server to take the machine. |

**Account commands** (they work while the server runs, print their result and exit):

| Command | Effect |
|---|---|
| `--create-account <name>` | Create an account and print its password once. |
| `--reset-password <name>` | Print a new password for the account. |
| `--account-status <name>=<state>` | `disabled`, `banned`, `deleted` or `active`. |
| `--make-invite [--invite-uses N] [--invite-days D] [--invite-note <text>]` | Print a new invite code once. |
| `--list-invites` | List the invite codes with their uses and expiry dates. |
| `--revoke-invite <id>` | Cancel an invite code. |
| `--make-admin <name>`, `--remove-admin <name>` | Give or take the admin role (for the website's admin page). |

**Counting the Leaderboard's games from old logs** (once, after updating from v0.8 or older; stop the server first; [hosting.md](hosting.md#after-updating-from-v08-or-older)):

| Command | Effect |
|---|---|
| `--import-ranked-logs <logs folder or log file>` | Print what the log files of v0.8 and older say: per account the PvP and custom games and wins, per UTC day, and the profile's totals for comparison. Changes nothing. May be given more than once. A folder's files of v0.9 or newer and of developer builds are skipped; a developer build's file is read when it is named itself. The log times are read in the computer's time zone (the server wrote them in it). |
| `--import-ranked-logs <…> --apply` | Add those games to the Leaderboard's counts, in one step, and note in the database that it ran. Refused when it ran before. |
| `--import-ranked-logs <…> --apply --force` | Add them again (the same games count twice). |

The same import as a program of its own, for a server of a version without the option: `go build ./cmd/import-ranked` in the source's `server` folder (for Linux from any system: `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o import-ranked ./cmd/import-ranked`), then `import-ranked --data <Dawngate-Data>/data [--apply [--force]] <logs folder>`. It changes no table layout, so the version that made the database opens it as before.

## Start-Client.exe and Start-Client.ini

```
Start-Client.exe [<server address or tag>] [options]
```

`Start-Client.exe` is a windowed program, so a command line doesn't wait for it: its lines arrive after the prompt has come back. To wait for it, start it with `start /wait Start-Client.exe ...` in `cmd`, or pipe its output in PowerShell (`.\Start-Client.exe --check | Out-Host`). A batch file waits by itself.

| Option | Effect |
|---|---|
| `<server>` or `--server <server>` | The server to play on: an address, or the tag or name of a server in the server list. It is added to the list if it's missing, and preselected in the launcher and on the login screen. Without it the server used last is preselected; when none was used yet, the project's public server in a new list ([The server list](#the-server-list)), else This PC. |
| `--launcher on\|off` | The launcher: `on` (the default) opens the launcher's own window before the game. Its left side lists your servers: select one, add one (*Add a server*, once it answers) or remove one. Under the selected server's name the launcher says how many match host servers it has at the moment and, when they stand in several regions, which (a server of an earlier release doesn't tell). The middle shows the selected server's maps and skins, each with a switch: what is switched off is never downloaded and stays out of your game. A new server's key is reviewed first (*Review key* shows its fingerprint; *Trust this key* takes it only while the server still shows it). *Log in* asks for your account on that server; with *Stay logged in on this PC* the next start needs no password (the server keeps such a login for 30 days from its last use, `--login-token-days` on the server; *Log out*, in the launcher or in the game, and a changed password end it; quitting the game doesn't). The server on this PC needs no account, only a player name. *Play* downloads what is switched on and missing, gets the game copy ready for that server and starts the game already logged in: one bar at the bottom shows each step. When the game ends the window comes back. Closing the window ends `Start-Client.exe` (while a game runs, when that game ends); starting it again while it runs brings its window forward. `Start-Client.exe` shows no console window: its logo stands on the screen at once, then the window, which says *Getting the game ready* while the game copy is checked, with a bar and the step it is at. What stops a start (another Dawngate client already running, another setup in the same folder, a game copy that can't be completed) is said in the window. Maps and skins are built only when something they are made from changed (the program itself, their package, the game's files): `Dawngate-Data\cache` holds the record of what was built, and deleting it only makes the next start build everything once. The launcher's start leaves the maps and skins in the copy as the last *Play* set them; *Play* puts in the selected server's. Its console comes up when it has something to say that waits for Enter, and without the launcher (`off`, `--check`); started from a console it writes there, and Ctrl+C there ends it and the game. The window uses the WebView2 runtime that Windows 10 and 11 have; on a PC without it the same launcher opens in Microsoft Edge or your browser. `off` starts the game at once with the server list on the login screen. `--picker off` and `--tunnel off` turn the launcher off; `--non-interactive` too, unless `--launcher on` is given. |
| `--tray` | Start in the tray without a window (what *Start with Windows* uses). A window opens all the same when there is something to ask or to say: the first start, a game copy that has to be made, an error. While `Start-Client.exe` runs already, it does nothing. |
| `--launcher-addr <address:port>` | Where the launcher's page is served, `127.0.0.1:17880` by default (this PC only). The page answers only its own window: a page of another website can't use it. |
| `--picker auto\|on\|off` | The server list on the login screen. `auto` (the default) and `on` show it whenever the tunnel is used, which is for every server unless `--tunnel off`. `off` never: the game plays on one server through its tunnel, and that server has to use the game's own TCP ports (one with another `--blaze-port` or `--qos-port` is refused; the server list handles those). Your games follow your Preferred Region as with the server list: a match in another region (for example *NA (Virginia)*) goes through a second tunnel to that region's server. |
| `--tunnel auto\|on\|off` | The encrypted tunnel. `auto` (the default) and `on` use it for every server. `off` (for a server with `tunnel = off`, an option for developers) plays on one server directly; a `Start-Server.ini` with `tunnel = off` in the same folder makes it the default. |
| `--gateway-pin <64 hex digits>` | The server's key, if the operator handed it out (the server's window shows it): it is trusted without the confirmation, and the server list checks it. |
| `--gateway-port <port>` | The server's tunnel port, if it's not 42128. |
| `--ca <file>` | With `--tunnel off`: the `ca_modulus.bin` the operator handed out, instead of asking about the fingerprint. |
| `--trust` | Trust a new key or certificate authority without asking (scripts; with `--picker off` or `--tunnel off`). |
| `--tunnel-address <address>` | The address on this PC `Start-Client.exe` listens on for the game (`127.x.x.x`). Without it: the first of `127.0.0.21` to `127.0.0.29` whose ports are free, starting with the one the game copy is set up for; under Wine `127.0.0.1`. |
| `--zip <file>` | Use this `Dawngate.zip` to set up or repair the game copy. |
| `--game-source <url>[,<url>...]` | When `Dawngate.zip` isn't found, download it from these addresses only, without asking (also with `--non-interactive`). Without it, the first start asks before it downloads from archive.org and then the mirrors of `game_sources` in `Start-Client.ini` (or `Start-Server.ini`) ([Downloading the game](hosting.md#downloading-the-game)). |
| `--check` | Only report what is missing. It builds every map and skin again and compares, so it takes as long as a first start; for the launcher's copy it checks the maps and skins the copy holds. |
| `--setup-only` | Prepare the game copy for the server without starting the game. With the launcher on, the copy's maps and skins stay as the last *Play* set them (a new copy has none until the first *Play*); with `--launcher off` or `--non-interactive` every map of the `maps` folder and your skin set go in. |
| `--version` | Print the release's version and exit. It plays only on servers of the same version. |
| `--local-trust on\|off` | This PC without passwords: `on` (the default) lets any login name in on the server `Start-Client.exe` runs for This PC, with any password; `off` checks passwords there. |
| `--economy on\|off` | The skin economy on the server `Start-Client.exe` runs for This PC: `on` buys shaper skins and ward skins with Waypoints earned by playing, as on a server; `off` makes every skin and ward yours. Without it (and without `economy` in `Start-Client.ini`): the `economy` of a `Start-Server.ini` in the same folder, else `on`. |
| `--discord on\|off` | Your Discord status while the game runs: `on` (the default) or `off`. |
| `--discord-join on\|off` | Join from Discord: `on` (the default) or `off`. Needs the Discord status. |
| `--skin-download on\|off` | Skin delivery: `on` (the default) downloads the custom skins a server offers that your `skins` folder lacks, or has in another version, when you log in to it, and at each start from the server you played on last, before the game starts (installed at once); `off` never, and your game (and This PC's match hosts' copy) then holds none of the skins servers delivered before, only the skin packages that are your own (without `delivered.txt`); the delivered ones stay in the `skins` folder, unused, until downloads are on again. Your `Start-Client.exe` tells the server so when you log in, and its login notice then names no skins (maps as before). Every custom skin your game lacks shows as its shaper's default skin; other players aren't affected. |
| `--map-download on\|off` | Map delivery: `on` (the default) downloads the maps a server offers that your game lacks, or has in another version, when you log in to it, and at each start from the server you played on last, before the game starts (installed at once); `off` never. |
| `--editor` | Opens the map editor together with the launcher ([Making maps](playing.md#making-maps)), as a click on its entry does. While `Start-Client.exe` runs already, it asks that one to open the editor. It needs the folder `map-editor` beside `Start-Client.exe`, from the editor's zip. It stops with a line when this start shows no launcher (`launcher = off`, `picker = off`, `tunnel = off`, `--check`, `--setup-only`, `--non-interactive`), and it doesn't go together with `--mod-editor`, the mod editor. |
| `--editor-addr <address:port>` | Where the map editor's page is served, `127.0.0.1:17890` by default; when that port is taken, another free one. Only an address of this PC (`127.x.x.x`) is taken, since the page writes into your `maps` folder. The page answers only its own window. |
| `--editor-pages <folder>` | The folder with the map editor's page, `map-editor\web` beside `Start-Client.exe` by default (a relative path is taken from that folder). `editor.json` and `templates` are read from the folder above it. For work on the page. |
| `--mod-editor` | Opens the mod editor together with the launcher ([Making mods](playing.md#making-mods)), as a click on its entry does. While `Start-Client.exe` runs already, it asks that one to open the editor. It needs the folder `mod-editor` beside `Start-Client.exe`, from the editor's zip. It stops with a line when this start shows no launcher (`launcher = off`, `picker = off`, `tunnel = off`, `--check`, `--setup-only`, `--non-interactive`), and it doesn't go together with `--editor`, the map editor. |
| `--mod-editor-addr <address:port>` | Where the mod editor's page is served, `127.0.0.1:17892` by default; when that port is taken, another free one. Only an address of this PC (`127.x.x.x`) is taken, since the page writes into your `mods` folder. The page answers only its own window. |
| `--mod-editor-pages <folder>` | The folder with the mod editor's page, `mod-editor\web` beside `Start-Client.exe` by default (a relative path is taken from that folder). `editor.json` and `templates` are read from the folder above it. For work on the page. |
| `--mapc <command> ...` | Runs the map compiler instead of the client, with the compiler's own commands and arguments (`version`, `check`, `build`, `preview`, `bake`, `import`, and the listings and exports of the game's props, models and textures; most take `--json` for programs) and its exit code (0 done, 1 failed, 2 wrong arguments): for the map editor and for scripts that build or check map packages without Go. It must be the first argument. `Start-Client.exe --mapc version --json` prints the release, the map format and the version of the compiler's command line. |
| `--modc <command> ...` | Runs the mod compiler instead of the client: for the mod editor and for scripts that check mods without Go. It must be the first argument. `check <mod folder>` checks a mod by the format's rules, `describe <mod folder>` prints the text players read; `version`, `rules`, `report`, `catalog`, `inspect`, `tooltip` and `serve` are the others, and `Start-Client.exe --modc` alone lists them with their arguments. Exit code 0: done; 1: the mod has an error, or the command failed; 2: wrong arguments. `Start-Client.exe --modc version --json` prints the release, the mod format and the version of this command line ([mod-packages.md](development/mod-packages.md#the-compiler-modc)). |

**The server list also protects you from a server you try.** With it (`picker` `auto` or `on`) the game's web pages and files come from your own `Start-Client.exe`, only the game's programs on your PC can use its ports, your network card's address stays with you, and a server can't send the game outside the tunnel. With `--picker off` or `--tunnel off` the game talks to that one server directly, so use them only for a server you trust.

**The fetch at the start.** With the server list, each start (also `--setup-only`, never `--check`) first asks the server the login screen preselects (the one named on the command line, else the one you logged in to last; never This PC) for its skins and maps (when `skin_download` or `map_download` is on) and its mods (always), once you have confirmed that server's key: a probe of 2 seconds, a session of its own, at most 90 seconds for the downloads, then the setup again when something arrived. A server that doesn't answer, presents another key or runs another version is skipped with one line, and the game starts; the login's delivery stays as the fallback.

**Mods.** A server's mods go into the `mods` folder beside `Start-Client.exe` (one folder per mod, with the record of the downloaded ones in `mods\.delivered`). Each is built on your PC from your own game files and kept only when the build gives the server's version. The launcher's *Mods* group has a switch per mod: *Play* downloads and builds only what is switched on, and a mod switched off leaves your game copy at that build. Without the launcher the copy holds your own mods and those of the last server that offered mods. A folder you made or changed is your own and is never replaced. When you log in, your `Start-Client.exe` tells the server which mods your game copy really holds, with their versions.

**The mod editor.** `Start-Client.exe` looks for the folder `mod-editor` beside it (`editor.json`, `web\`, `templates\`) when the launcher starts and every ten seconds. When it is there, the launcher shows *Mod editor* under the servers. `editor.json` names the interface the editor was made for; with another one than this release's the entry is grey and says which of the two needs an update. The editor writes your mods into the `mods` folder and keeps its own files in `Dawngate-Data\mod-editor`. Its *Test* starts the server on This PC again with a copy of the mod and a copy of `Dawngate-Data\data`, so the test's results never reach your accounts; when the test ends, both copies are deleted, and the next *Play* sets your own mods up again.

**The map editor.** `Start-Client.exe` looks for the folder `map-editor` beside it in the same way and shows *Map editor* under the servers, below the mod editor's entry. Both editors can be open at once. When only the folder `editor` of an earlier map editor (up to 0.3) is there, the entry is grey and asks for the new version. The editor writes your maps into the `maps` folder and keeps its own files in `Dawngate-Data\editor`. Its *Test* starts the server on This PC again with your saved map for every game and a copy of `Dawngate-Data\data`, with your own mods and skins as in a normal game, so the test's results never reach your accounts; when the test ends, the copy is deleted, and the next *Play* sets your own maps up again.

`Start-Client.ini` has the keys `server` (empty: the server list, which starts with the project's public server `opendawngate.com`), `folder`, `tunnel`, `gateway_port`, `launcher` (`on`, `off`), `picker` (`auto`, `on`, `off`), `local_trust` (`on`, `off`), `economy` (`on`, `off`, empty: as the folder's `Start-Server.ini`, else `on`), `update_check` (`on`, `off`), `discord` (`on`, `off`), `discord_join` (`on`, `off`), `discord_app_id`, `map_download` (`on`, `off`), `map_download_max_mb` (the largest map package taken, in MB; empty: 512) and `skin_download` (`on`, `off`). An older `Start-Client.ini` keeps working: its `server` becomes the first server of a new list, and its comments are updated. The option on the command line wins over the key.

`gateway_pin = <64 hex digits>` in `Start-Client.ini` is the key of the ini's `server`, as its operator handed it out: it works as `--gateway-pin` does for that server (trusted without the confirmation), and the ini's server is preselected until a login has used a server of the list. A key that differs from one already trusted for that server is not taken: `Start-Client.exe` says so, and the server's key is checked against the trusted one (*KEY CHANGED* when it differs). A `gateway_pin` without `server`, or one that isn't 64 hex digits, stops `Start-Client.exe` with a message.

**Discord status.** While the game runs, `Start-Client.exe` shows your friends on Discord what you do in Dawngate, through the Discord app on the same PC (its local connection; the app passes the status on to Discord, and nothing happens without the app; [privacy.md](privacy.md)). Your profile shows *Playing OpenDawngate* with the project's logo and the status below it, which shows only the state, the mode, a timer and your party's size, never a name or a server. The logo links to the project's page on GitHub and the status text to the community's Discord; both links are built in, so a server can't change them:

| You are | The status |
|---|---|
| at the login screen | *At the login screen* |
| in the main menu | *In the menu* |
| in a party, or in the PvP lobby | *In the lobby · PvP* in the menu, and *In a party (2 of 5)* below the line in the queue and the match too |
| in the queue | *In queue · PvP*, with the time in the queue |
| in shaper select | *Shaper select · PvP*, *· Practice vs bots*, *· Practice group* or *· Custom game* |
| in a custom game's lobby | *In the lobby · Custom game* |
| in a match | *In match · PvP*, with the time since the match started |
| after the match | *Post-game · PvP* |

With `--picker off` or `--tunnel off` (one server, without the server list) the status is only *In the game* with the time since the game started. It changes at most once every 4 seconds (Discord's limit), clears when the game ends, and comes back by itself when Discord starts after the game or restarts while it runs. `discord = off` (or `--discord off`) turns it off. `discord_app_id` is the Discord application the status is shown as (its numeric id); empty, the project's own (*OpenDawngate*).

**Join from Discord** adds the server to your list, but doesn't trust its key by itself: a server new to you stops at the usual new-key message at your first login, and your second login confirms it. While you are in a party, a practice group's lobby or a custom game's lobby that has a free seat and no password, your Discord profile gets a *Join* button for your Discord friends, and the status shows the seats (*In a party (2 of 5)*, *Open to join (3 of 10)*). It goes away when the party or lobby is full, while your party is in the queue, when the match starts (a started custom game has no Join; friends can still watch it through the custom games list) and outside these screens. A friend who clicks *Join*:

- needs `Start-Client.exe` with the Discord app on the friend's own PC. If the game isn't running, Discord starts `Start-Client.exe` (it works after the friend started `Start-Client.exe` once, which registers it with Discord).
- gets the server added to the server list with its key (no fingerprint to confirm) and preselected, when it isn't in the list yet. Logged in on that server, the friend gets the game's usual invite pop-up in your name (the party's leader's, the lobby's owner's) right after the login (after the game's news panel, when it shows, is closed), and *YES* joins; when the game doesn't answer it, the invite comes again after half a minute (three times at most). Not logged in yet: the invite comes after the login there.
- logged in on another server: a line in the game's chat says to log out and log in on that server (it is selected in the list then).
- a refused join (the party is full or gone, the match started, the friend blocked you) is a line in the chat too.

Discord's own *Invite to join* in a channel or a direct message (the + button beside the message field) carries the same join, so anyone who sees that invite can use it while the party or lobby is open. The join tells the friend's `Start-Client.exe` the server's address and key and a code for the party; the code works only while somebody who was in the party when it was made is still in it, and the server never puts a player into a party by itself: the friend's *YES* does. The server on This PC that `Start-Client.exe` runs itself listens on this PC only, so it has no Join; a `Start-Server.exe` on the same folder that runs on a network address has. `discord_join = off` (or `--discord-join off`) turns Join off both ways: no *Join* button for others and none of your clicks taken; a server of an older version has no Join either.

To let Discord start the game, each start with Join on writes `HKEY_CURRENT_USER\Software\Classes\discord-<application id>` (for the built-in application `discord-1561733580789514310`): `URL Protocol`, `DefaultIcon` and `shell\open\command` = `"<the folder>\Start-Client.exe"`, only when the path changed. It is your own user's registry (no administrator); to remove it, delete that key with `regedit`, or run `reg delete HKCU\Software\Classes\discord-1561733580789514310 /f`. While a game runs, a second `Start-Client.exe` stops at once and changes nothing; a Join then goes to the running game.

**Updates.** A numbered release (`v0.6`, `v1.2.3`) asks once at each start for the project's latest release (one HTTPS request to `api.github.com`, at most 5 seconds; no answer: it starts as usual). When that one is newer (`v0.10` is newer than `v0.9`), it asks *Version v0.6 is available (you have v0.5). Update now? [Y/n]*; Enter or `y` updates:

1. The release's `<version>.zip` is downloaded into `Dawngate-Data\update\`, unpacked there, and every file is checked against the SHA-256 in its `BUILD.txt`; the new `Start-Client.exe` must say it is that version.
2. It refuses while the folder's `Start-Server.exe` runs (close it and start `Start-Client.exe` again).
3. The release's files replace the old ones (the programs, `README.txt`, the licences, `BUILD.txt`, `host\`); files only the old release had are removed. The running `Start-Client.exe` becomes `Start-Client.old.exe`, which the next start deletes. `Start-Client.ini`, `Start-Server.ini`, `Dawngate.zip` and `Dawngate-Data` are never touched. If a file can't be replaced, the files replaced so far are put back.
4. The new `Start-Client.exe` starts in the same window with the same options; its setup brings the game copy and the match-host copy up to date (they are made from the release's files).

The launcher asks on its page (*Update now*, *Not now*), without the launcher `Start-Client.exe` asks in its console. It doesn't ask with `update_check = off`, `--check`, `--setup-only` or `--non-interactive`, or in a build that isn't a numbered release (a nightly or a build from source). A failed update says why, keeps the old release and starts it; the downloaded zip stays in `Dawngate-Data\update\` when it was complete.

**This PC.** The server list's first entry, tag `pc`, is the server on this PC; it can't be removed. A login to it goes to the server of `Start-Server.exe` in the same folder while that runs (`Dawngate-Data\server.lock` says which program runs the folder's server, its address and its key). Otherwise `Start-Client.exe` runs the server itself, in its own process, until the game ends:

- It starts at the first login to This PC, not at `Start-Client.exe`'s start. Its first start sets up the match-host copy `host\` (about half a minute and 1.5 GB, from `Dawngate.zip`); the login waits up to 50 seconds for it (a longer setup goes on, and the login is refused with `00E90001` until it is done), and the list shows the progress.
- It listens on its own loopback address, `127.0.21.11` (`127.0.N.11` while `Start-Client.exe` uses `127.0.0.N` for the game): the tunnel's port 42128, the control port 10040 and its matches' UDP ports. Nothing else listens and no website runs.
- It uses the folder's accounts (`data\accounts.db`), the same certificate set as the folder's `Start-Server.exe` (`certs\<its address>`, else `certs\127.0.1.11`), and the game options of a `Start-Server.ini` in the same folder (`shaper_select`, `halloween`, `map`, `custom_maps`, `skins_free`, `economy` and the `waypoints_…` keys, `start_waypoints`, the `economy_reset…` keys (left out with a note when This PC's economy is off), `signup`, `signups_per_address`, `log_days`, `server_flags`, `custom_mods`); its mods are those of the `mods` folder beside the program, and `custom_mods` names the ones a custom game's creator may pick (none without it); its custom skins are the player's own set (the skins of the last server they logged in to that offers skins, and their own packages); without one, shaper select is on and sign-up is open.
- It runs the skin economy as a server does: on, unless `economy` in `Start-Client.ini` (or `--economy`) or in the folder's `Start-Server.ini` says `off`; `Start-Client.ini`'s wins. Skins and wards are bought with Waypoints earned in its games (practice and games with bots pay half), and `store.ini` beside the program sets the prices when it exists (one it can't read stops This PC's server with the file's line). With `local_trust = on` every custom skin there is yours (your own packages and the ones a server handed you), whatever the store file says, so making and trying a skin needs no Waypoints; the game's own skins and wards are bought there as anywhere.
- It has no passwords while `local_trust` is `on` (the default): any login name logs in with any password, whatever the sign-up mode; a new name makes its account without a password, and none is checked or stored. The folder's `Start-Server.exe` checks passwords: an account made without one gets the password of its first login there from this PC (one of this PC's own addresses), and a login to it from anywhere else is refused.
- Its log goes to `Dawngate-Data\logs`, as `Start-Server.exe`'s; the console shows its setup and one line when it runs.
- A folder has one server at a time: `Start-Server.exe` refuses to start (or set up) while `Start-Client.exe` runs the folder's server.

**The server's key.** Each server's key is pinned in `Dawngate-Data\servers\<address>\gateway.pin`. A new key is confirmed once: the first login to that server is refused with `00E70001` while the list shows the key's fingerprint, and the next login to the same server, showing the same key, trusts it. No confirmation is needed for a key given with `--gateway-pin` or `Start-Client.ini`'s `gateway_pin`, for the public server's key, which the release carries (below), nor for This PC (its key is in the folder: `Dawngate-Data\certs`, or the running `Start-Server.exe`'s from `server.lock`). A key that differs from the pinned one is refused (`00E20001`).

### The server list

The servers on the login screen are kept in `Dawngate-Data\servers\bookmarks.json`, written by `Start-Client.exe` (and by the list's ADD SERVER and REMOVE at the next login):

```json
{
  "servers": [
    { "tag": "a", "name": "Alex's server", "address": "203.0.113.5", "gateway_port": 42128, "last_used": "2026-10-15T12:00:00Z" },
    { "tag": "b", "name": "play.example.org", "address": "play.example.org", "gateway_port": 42128 }
  ],
  "this_pc_last_used": "2026-10-15T13:00:00Z",
  "default_server": "opendawngate.com"
}
```

This PC isn't in `servers`: its address depends on which program runs it. `this_pc_last_used` is its last login, for the preselection. `default_server` says that the project's public server was put into this list once (the release's default, below): it isn't put in again, also after you remove it.

**The public server.** A start with the server list puts the project's public server `opendawngate.com` (tunnel port 42128) into the list once, when the list has no server of yours yet (This PC doesn't count) and `Start-Client.ini` names no server (no file, or `server =` empty). It is selected on the login screen until a login has used a server of the list, then the list's last one is, as for every list; with a `Start-Server.ini` in the same folder, This PC stays selected. While it is the selected one, the `Start-Client` window says so in one line, with how to pick another. A `Start-Client.ini` with `server = <address>` (a server's ready package, or an address you set), a list with servers of yours, `--picker off` and `--tunnel off` get no public server. The release carries its key (64 hex digits, `ReleaseDefaultServerPin` in `server/internal/launcher/defserver.go`) and stores it as the trusted one for `opendawngate.com` when none is trusted for that address yet: at a start for the server in the list, and for one added later when it is first looked at. So its first login needs no confirmation, a server answering there with another key is refused as a changed key, and a key you trusted before stays. Because its key is trusted, the launcher and the start's fetch ask it for its maps and skins as they ask every trusted server, before your first login.

| Field | Rule |
|---|---|
| `tag` | 1–16 of `a`–`z`, `0`–`9`, `_` and `-`, not starting with `-`; unique; not `pc` (This PC's; a server given it gets another). A server added without one gets the next free letter. |
| `name` | Shown in the list; the address when empty. |
| `address` | An IPv4 address or a host name; unique. |
| `gateway_port` | The server's tunnel port; 0 or missing means 42128. |
| `last_used` | When a login last went there (UTC). The login screen preselects the server used last. |

You may edit the file while the game isn't running. A file that doesn't follow these rules stops `Start-Client.exe` with its name: fix or delete it. Each server's trusted key is kept apart from the list, in `Dawngate-Data\servers\<address>\gateway.pin`, and stays when the server is removed from the list. `Start-Client.exe` writes the list into the game copy before each start, with each server's status (`game\Data\zz_ServerList.snap`, which the login screen reads; don't edit it).

The login name carries the pick ([playing.md](playing.md#the-server-list)):

| Login name | Effect |
|---|---|
| `<name>` | Log in on the server selected on the login screen, else the one used last. |
| `<name>#<tag>` | Log in on that server (a tag, address or name of the list). |
| `<name>#+<address>[:<port>][=<display name>]` | Add the server once it answers, then log in there. |
| `<name>#*<address>[:<port>][=<display name>]` | Add the server once it answers, without a login (the list's ADD; refused with `00EC0001` as its confirmation). |
| `<name>#-<tag>` | Remove the server from the list (the login is then refused with a confirmation). |
| `<name>#pc` | Log in on This PC. |

The refusals the list can show at LOGIN, besides the server's own:

| Code | Text |
|---|---|
| `00E00001` | That server isn't in your list. |
| `00E10001` | The server you picked doesn't answer. |
| `00E20001` | The server's key has changed since you last played, so the login was refused. |
| `00E30001` | Something answers at that address, but no Dawngate server with the tunnel on. |
| `00E40001` | The server you picked answered, but couldn't take the login. |
| `00E50001` | The server was removed from your list. |
| `00E60001` | That isn't a server address. |
| `00E70001` | New server key: check the fingerprint shown in the list, then log in again to trust it. |
| `00E80001` | This PC is always in the list: it can't be removed. |
| `00E90001` | The server on this PC is still being set up. Log in again when the list says online. |
| `00EA0001` | The server on this PC didn't start: Start-Client's window says why. |
| `00EB0001` | This server runs another version than your Start-Client, or doesn't tell its version: both need the same one. SERVER above the login shows both versions; restart Start-Client to update. |
| `00EC0001` | The server was added to your list. |

A server whose sign-up isn't open refuses an unknown login name and a wrong password alike with `000B0001`: *The login name or password you entered is incorrect. No account on this server yet? Make one first: Sign up now! below.* (An open server refuses a wrong password with `000C0001`, without the second sentence.)

**Sign-up and the login screen's links.** The list shows each server's sign-up mode (`open`, `invite only`, `closed`, `no password` for This PC without passwords), which the server answers inside its tunnel with its version. *Sign up now!* and *Forgot Password?* open the selected server's page through `Start-Client.exe` (`http://127.0.0.1:18080/dawngate/pick/<n>/signup` and `…/password`, where `<n>` is the server's place in the list for this run; the game's own links `/dawngate/signup` and `/dawngate/password` open a page that lists the servers). `Start-Client.exe` reaches a server for its page through a short tunnel session of its own, without a login; a key that isn't trusted yet is shown on the page with its fingerprint and trusted only when you confirm it there, and a changed key is refused. The server answers with its own page, or sends the browser on to its website. The start page and the legal links go to the server of your last login, else to the list.

**Versions.** Every release has a version, its name (`Start-Client.exe --version` and `Start-Server.exe --version` print it; both windows show it at the start). A login is refused with `00EB0001` before it reaches a server whose version differs from `Start-Client.exe`'s in any way, or that doesn't tell its version (a release from before this check); This PC never is. The server answers its version inside the tunnel, without opening a session, and the list asks it with each status check. A server without the tunnel answers it on its HTTP port (`/dawngate/version.txt`); `Start-Client.exe --tunnel off` asks it at its start and doesn't start the game on another version. The server checks the other side: `Start-Client.exe` names its release when it opens a tunnel session (and again when the session reconnects), and the server refuses a session of another release or of none (a `Start-Client.exe` from before this check, which then shows *The server you picked doesn't answer*, `00E10001`; the server's log names both). This PC's session names the folder's server's own release, so it is never refused. `--allow-any-client` (in `server_flags`) lets every release in, for tests with mixed builds. A build made from the source without the release script names its commit instead (`dev-<commit>`, `+dirty` with uncommitted changes).

## Extra server options (server_flags)

These go into `server_flags` in `Start-Server.ini`, separated by spaces, for example `server_flags = --mm-team-size 1 --mm-fill-after 5s`. They override the keys above.

| Option | Default | Effect |
|---|---|---|
| `--gms-hello-check on\|off` | `on` | Whether a match host seats a connection only after the server confirmed it may claim that player. Turn it off only when a NAT sits between your server and a machine that runs match hosts: with it off, whoever reaches a host's port can take a seat in that match. |
| `--owned all\|starter` | `all` | What new accounts own: everything, or only the starter items (the always-owned items, a few shapers, a perk page, and the Spiritstones and Sparks of the filled starter page). |
| `--login-token-days N` | `30` | How many days a kept login (the launcher's *Stay logged in on this PC*) lives after its last use. `0`: none are given, and every one kept so far is refused. |
| `--start-pages N` | `0` (all) | How many perk pages (Loadouts) every account has without buying one. `0` gives all 10, also to existing accounts at their next login; `1` is the original's single page, with the others for sale at the **+** beside the page tabs. Lowering it later takes no page away. A value below 10 needs `--shaper-pages 0`. |
| `--shaper-pages N` | `10` | How many Loadouts of its own every account has for each shaper, beside the shared ones of `--start-pages`, which every shaper can use (0 to 10). Shaper select lists the picked shaper's own Loadouts that have a Spiritstone on them first, then the shared ones. `0` turns them off: those already saved stay stored and come back when you turn them on again. The server refuses to start with both this and `--start-pages` below 10: the game's Loadouts screen couldn't offer the shared pages for sale. |
| `--ftue-required` | off | Bring back the original's first-time screen, where new accounts can only play practice. Such a server has no **Guided experience** box: that screen decides which game is a first-time game, and the PRACTICE tab's check box is the game's own *Show Gameplay Tips*. |
| `--waypoints-per-minute N` | `2.5` | With the skin economy on (`--economy on`), a finished game pays Waypoints, decided by the server alone: this many per minute of match time, for the shorter of the match host's reported length and the time the server saw the game running. New accounts then start with 100 Waypoints (a `--start-pc` given in `server_flags` wins). With the defaults a 25-minute game with players on both teams pays 62 Waypoints lost and 87 won. |
| `--waypoints-minutes-cap N` | `45` | The most minutes of a game that pay. |
| `--waypoints-win N` | `25` | What a won game adds. |
| `--waypoints-first-win N` | `60` | What an account's first win of the day (UTC) adds. |
| `--waypoints-practice-factor N` | `0.5` | The share (0 to 1) a game pays without players on both teams, or as a practice game, a game with bots filling the teams, an unrated game, a game with match rules or one played to a map's or the lobby's own win condition. A game with players on both teams that counts for the Leaderboard pays in full. |
| `--waypoints-min-minutes N` | `10` | A shorter game pays no Waypoints. A player who left before the end gets none either. |
| `--waypoints-daily-cap N` | `0` (none) | The most Waypoints an account gets from games in one day (UTC). |
| `--skin-drop-chance N` | `0.02` | With the skin economy on, the chance (0 to 1) that a game which pays a player Waypoints also gives that player a ward skin the store sells and they don't own, as an extra item of the loot bag (at most one per game); times `--waypoints-practice-factor` in the games that pay that share. `0` switches it off. Shaper skins don't drop: the game's loot screen can't show one. |
| `--new-player-games N` | `0` (off) | An account with fewer full 5v5 matches than this (ten players, no bots, played to the end) is new: see `new_player_games` above. |
| `--waypoints-new-player N` | `1` | The bonus of a full 5v5 with a new player, as a multiple of the match's own Waypoints (`0`: none). |
| `--reset-mod-rating <ids>` | none | Clears the rating and Leaderboard board of these mods (their ids, comma-separated) at the start, once per version of each mod: a later start with the same option and the same mod version clears nothing, so it may stay. For after changing a mod's balance; back up the database first. |
| `--free-rotation <names>` | none | Shapers everyone can pick in shaper select, comma-separated (for example `Fenmore`). |
| `--shaper-timers <ms>,<ms>,<ms>,<ms>` | the game's | The lengths of shaper select's four phases. |
| `--mm-team-size N` | `5` | Players per team in the queue (1 = 1v1 … 5 = 5v5). |
| `--mm-min-players N` | `1` | The fewest players a queue match starts with. |
| `--mm-fill-after <time>` | `90s` | How long the queue waits for full teams before starting a smaller match. |
| `--mm-fill-extend <time>` | `30s` | The least time the queue still waits after another player (or group) joins the match: a join with less time left sets the rest to this; it doesn't add up per join. With the defaults a 5v5 waits at most 330 seconds; the tenth player starts it at once. `0s` turns the extension off. |
| `--mm-max-wait <time>` | `0` (no limit) | The longest a player waits in the queue before being told it timed out. |
| `--mm-bots=false` | on | Leave the empty seats of a queue match empty instead of filling them with bots. |
| `--custom-bots` | off | Fill a custom game's empty seats with bots. In shaper select the bots pick their shapers and roles after the players have chosen, as in every game with bots. |
| `--left-loss-after` | 15m | A game a player leaves before its end counts as that player's loss when it ended by a surrender or the Guardian's death, or had run at least this long (match time). A game every player left within about a minute of each other counts for nobody (a restart). |
| `--custom-autostart` | 0 (off) | Start a custom game by itself this long (e.g. `5s`) after every human in it has moved to the spectators. The lobby offers no Start Game without players on the teams, so this is how a game of bots alone (with `--custom-bots`) starts, for example to watch two bot teams play each other. |
| `--draft-turn` | `45s` | The time of one turn of a custom game's draft (the match rule Draft): each team's top player in the lobby bans two shapers, alternating with the other team, one ban per turn; then the teams pick in the order 1-2-2-1-1-2-2-1-1-2 (1 is the team that starts, see `--draft-shuffle`), where the two picks of a team in a row are one turn for both players at once (each locks on its own). When a turn's time runs out, the shaper the player on turn has selected is banned or picked for them if it is still free; without one, the ban is skipped and the pick takes a random free shaper of the game's shaper pool. |
| `--draft-role-time` | `20s` | The role phase at the start of a draft: every player declares a role (Gladiator, Tactician, Hunter or Predator), which only their own team sees. A player needs a role before they can hover, ban or pick. |
| `--draft-trade-time` | `30s` | The longest time of the trade phase after a draft's last pick, in which teammates may exchange their drafted shapers. It ends early once every player clicked Ready, and is skipped when no team has two players. |
| `--draft-shuffle` | `on` | `on`: when a draft begins, each team's pick order is shuffled and a coin flip decides which team starts (the first ban and the first pick). `off`: the lobby's order, and the Mortal team starts, for tests that need a fixed order. Either way each team's bans are its top player's in the lobby. |
| `--vote-time` | `30s` | The time of the vote of a custom game with the match rule Army Pick or Clone Pick: every player votes for one shaper of the pool and may lock the vote. Army Pick then draws one of each team's votes for the whole team, Clone Pick one of all the votes for everyone (a shaper with three votes has three times the chance of one with one; without votes the draw is any shaper of the pool). The vote ends early once every player has locked. |
| `--vote-show-time` | `3s` | How long the lobby shows the shapers an Army Pick or Clone Pick vote drew before the game starts. |
| `--test-roll-seed` | 0 (off) | A test aid: every custom game's All Random rolls and draft use this seed (the pick orders, the team that starts, the random picks) instead of a random one, so a test can repeat them. |
| `--test-draft` | 0 (off) | A test aid: in every draft the server acts for every player this long (e.g. `2s`) into each phase and turn: it declares their roles, bans and picks for everyone on turn, makes one pick-order swap and one trade between teammates, and marks everyone ready, so a draft runs without anyone choosing. In an Army Pick or Clone Pick vote every player votes and locks. |
| `--test-rules` | none | A test aid: every new custom game starts with these match rules (before a map's suggestion and `default_rules`), a preset (`standard`, `aram`, `allRandom`), a JSON object of categories to options such as `{"pick":"random"}`, or its short form `pick=random,shaperPool=melee`. A game with rules is never rated and shows them in the game browser, the match history and a System line at the match start. All Random and the shaper pools (`melee`, `ranged`, `tank`, `bruiser`, `carry`, `mage`, `support`) work in shaper select (they need `--shaper-select`); Shop on Death and the item pools (`noLegendary`, `basics`, `lightning`) apply to the players' purchases. The win condition `victory` (`guardian`, `race10`, `race20`, `race30`, `time15`, `race20time20`, `bind1`, `bind3`; such as `victory=bind1`) needs a match host of this version and a map without a victory of its own. |
| `--test-roles <roles>` | none | A test aid: every custom game's start gives its players these roles in roster order, repeating the list (`gladiator`, `tactician`, `hunter`, `predator`, comma-separated, e.g. `hunter` or `hunter,gladiator`), as if each had declared it; the role page of shaper select then opens with that role selected, and the player can still change it. |
| `--test-full-match N` | 0 (off) | A test aid: a match with at least this many players counts as a full 5v5 for `--new-player-games` and its bonus, with or without bots. Refused on a public address. |
| `--leaderboard-min-games N` | `10` | The fewest games a player needs to appear on the Leaderboard: rated games (with `--rating-leaderboard off`: PvP and custom games). Practice games never count. The same number of rated games shows a player's rating in their profile box (`--show-rating`). The Leaderboard screen's text says 10 whatever this flag is (the number is written into the players' game copies by their setup), so a server that changes it makes the screen's number wrong. |
| `--leaderboard-active-games N` | `3` | Besides `--leaderboard-min-games`, the Leaderboard lists only the players with at least this many rated games of any type (Standard, Draft and Custom together) in the last `--leaderboard-active-days` days (UTC), on every tab and also with `--rating-leaderboard off`. Ratings are never changed by it; a player off the list is back after playing enough again. `0` switches the rule off; 0 to 1000. Start-Server.ini's `leaderboard_active_games`. The Leaderboard screen's text says 3 games in 28 days whatever these flags are (it is written into the players' game copies by their setup). |
| `--leaderboard-active-days N` | `28` | The days in which `--leaderboard-active-games` counts rated games: today and the days before it, in UTC; 1 to 3650. Start-Server.ini's `leaderboard_active_days`. |
| `--rating-leaderboard on\|off` | `on` | The Leaderboard by skill rating (`on`) or by wins (`off`); Start-Server.ini's `rating_leaderboard`. The screen's text describes the rating either way (it is written into the players' game copies by their setup). |
| `--show-rating on\|off` | `on` | Players see their own skill rating in the main menu's profile box and every listed player's in the Leaderboard's Rating column and on a custom lobby's team tiles (`on`, from `--leaderboard-min-games` rated games) or none (`off`); Start-Server.ini's `show_rating`. Needs the players' game copies set up by this release (an older copy shows no rating). |
| `--kill-switches <names>` | `WalletTopUp` | Client features to switch off, comma-separated: `Matchmaking`, `WalletTopUp` (the add-funds button), `EUGameServers`, `PracticeSoloGames`, `FTUESoloGames`, `PurchaseWithWaypoints`, `PracticeGroupGames`, `CustomGames`, `ForwardRenderer`. `none` switches nothing off. |
| `--broadcast <text>` | none | One announcement, in addition to `broadcast.txt`. |
| `--broadcast-flags N` | `4` | Where announcements show by default (see [Announcements](hosting.md#announcements)). |
| `--chat-rooms <rooms>` | `General, Looking for group, Matchmaking:queue:open` | The public chat rooms, as the key `chat_rooms`. |
| `--match-record on\|off` | `off` | Record every match, as the key `match_record`. |
| `--issues on\|off` | `off` | The issue tracker on the website (`/issues`), as the key `issues`. |
| `--halloween on\|off` | `off` | The map's Halloween decoration in every match, as the key `halloween`. |
| `--pause on\|off` | `on` | The pause in custom and practice games, as the key `pause`. |
| `--pause-per-team N` | `3` | Pauses per team per match, as the key `pause_per_team`. |
| `--pause-other-after <duration>` | `60s` | When the other team may resume, as the key `pause_other_after`. |
| `--pause-max <duration>` | `5m` | When a pause ends by itself (`0` = never), as the key `pause_max`. |
| `--pause-countdown N` | `3` | The countdown before the game runs again, as the key `pause_countdown`. |
| `--map <name>` | `SM_Map_v5` | The map of every match, as the key `map`. `--level` is the same option. |
| `--custom-maps <names>` | none | The maps custom games may pick by a name tag, as the key `custom_maps`; `none` = none. |
| `--serve-maps on\|off` | `on` | Map delivery, as the key `serve_maps`: the packages of `--maps` whose maps `--map` and `--custom-maps` offer, handed out on the HTTP port (`/dawngate/mappkgs.txt`, `/dawngate/mappkg/<tag>`) to the players' `Start-Client.exe`, which asks through the tunnel only. Only maps with a version in the match hosts' copy are handed out; at most four downloads at a time. |
| `--serve-maps-max-mb <MB>` | `512` | The largest map package handed out; a bigger one isn't (a warning in the log). |
| `--maps <folder>` | none | A folder of map packages (a sub-folder with `map.json` each) whose maps `--map` and `--custom-maps` may name. `Start-Server.exe` passes its `maps` folder when there is one; the release's comes empty (no map package comes with the release or the code), and a checkout's `maps` folder keeps only its README in git. A package that doesn't read is left out with a warning in the log. |
| `--mods <folder>` | none | A folder of mod packages (a sub-folder with `mod.json` each); a package that fails a check of the mod compiler is left out with a line naming the check. `Start-Server.exe` passes its `mods` folder when there is one. |
| `--custom-mods <ids>\|all` | none | The mods of `--mods` a custom game's creator may pick, as the key `custom_mods`; `none` = none. |
| `--test-mod <id>` | none | A test aid: every custom and practice game is played with this mod of `--mods`, as far as its map and its creator's game allow. The mod must be built into the server's game copy; one that isn't stops the start. |
| (mod delivery) | on | Every mod a custom game may play (or `--test-mod` plays) that is built into the match hosts' copy is handed out as its folder: `/dawngate/modpkgs.txt` and `/dawngate/modpkg/<id>` on the HTTP port, asked through the tunnel only, at most four downloads at a time (apart from the maps' and skins'). Each player's `Start-Client.exe` builds it from its own game files and keeps it only in the server's version. There is no option to turn it off. |
| `--trust-maps none\|all\|<addresses>` | `none` | Which players connecting without the tunnel count as having the files of the maps beside `SM_Map_v5`: `all`, or comma-separated addresses and networks (`192.168.1.20,10.0.0.0/8`). The others can't join or queue for a game on `MM_Map_v3`, and their own games play on `SM_Map_v5`. Through the tunnel a player counts when their `Start-Client.exe` is the server's release. For a mod only the addresses count, not the release: a player connecting without the tunnel whose address it names holds every mod the server has built; one it doesn't name, and a player through the tunnel whose game doesn't say which mods it has, can't join a game with a mod, and their own game is created without it. |
| `--skins <folder>` | none | A folder of skin packages (a sub-folder `<shaper>_<skin>` each) whose skins are offered in shaper select to the accounts that own them. With the match hosts' copy's record of its skins (made by the setup), exactly those skins, in its order. `Start-Server.exe` passes its `skins` folder when the match hosts' copy holds a custom skin. |
| `--skins-free <names>\|all` | none | The custom skins every account owns, as the key `skins_free`. An unknown name stops the server at its start. |
| `--economy on\|off` | `off` | The skin economy; `Start-Server.exe` and This PC pass `on` unless `economy = off` (a server started without them has it off). `on`: shaper skins and ward skins are bought with Waypoints only (a shaper skin 750, a ward 400, unless a store file says otherwise), the wards the game hides unless owned are not for sale, The Lantern and every announcer pack stay everyone's, and a custom skin is held (usable by the accounts an admin granted it to and by admins, never sold) unless the store file prices it or `--skins-free` names it. Shapers stay free either way. Finished games pay Waypoints (the `--waypoints-…` options), and new accounts start with 100 Waypoints unless `--start-pc` is given. `off`: every skin, ward and announcer is everyone's and the store keeps its fixed prices. |
| `--store-file <file>` | none | The store file (`store.ini`): prices and states of single skins and wards, the prices of each type, and the custom skins' default (see below). `Start-Server.exe` and This PC pass `store.ini` beside the program when it exists. A missing file, a line it can't read or a name it can't set stops the server at its start; a line about a custom skin this server hasn't loaded is only a note in the log. With `--economy off` the file is checked but doesn't apply. |
| `--rules-file <file>` | none | The server's rules (`rules.txt`), which players' launchers show behind the button *Rules* (see below). `Start-Server.exe` passes `rules.txt` beside the program, whether it exists or not. |
| `--economy-reset` | off | The one-time reset of the accounts made before the economy (only with `--economy on`; otherwise the server doesn't start): at its next login each such account loses its shipped shaper skins and ward skins that aren't everyone's and its saved choices of them, and gets the gift in Waypoints, once (the start-up log names the switch and the gift). Custom skins, shapers, perks, gems, pages, avatars, announcer packs and Destiny stay. An account made with the economy on is never reset. |
| `--economy-reset-gift N` | `1500` | The reset's gift in Waypoints. |
| `--economy-reset-gift-per-game N` | `30` | The reset's gift for each game the account finished in the match history, practice games too. |
| `--economy-reset-gift-games-cap N` | `3000` | The most the per-game part of the reset's gift pays. |
| `--serve-skins on\|off` | `on` | Skin delivery, as the key `serve_skins`: `/dawngate/skinpkgs.txt` and `/dawngate/skinpkg/<name>` on the HTTP port, asked through the tunnel only. At most four downloads at a time (apart from the maps'). |
| `--serve-skins-max-mb <MB>` | `64` | The largest skin package handed out, 1 to 64; a bigger one isn't (a warning in the log). |
| `--trust-skins none\|all\|<addresses>` | `none` | Which players connecting without the tunnel count as holding the match hosts' copy's custom skins: `all`, or comma-separated addresses and networks. The others hold none, so a game with one of them offers no custom skin. Through the tunnel each `Start-Client.exe` names the skins its game holds, with their versions. |
| `--online-count on\|off`, `--online-count-every <time>` | `on`, `30s` | The players-online count in the status line, as the keys `online_count` and `online_count_every`. |
| `--call-players on\|off` | `on` | "Call players" in custom games' lobbies, as the key `call_players`. `off`: no button, and launchers that ask to listen get 404. |
| `--gms-ports <from>-<to>` | `10042-10051` | The match hosts' UDP ports, one per running match. A port that something else holds, or that a match host can't bind, is left out for a while (5 minutes, longer if it keeps failing; the server log says when it's back), and the game starts on the next free port. With the tunnel these and the QoS port must be 1024 or higher and at most 64 in all, or the server doesn't start (Start-Client would refuse it). |
| `--gms-warm N` | `0` | Keep N idle match hosts ready, so a match starts instantly. Each holds a port and about 90 MB of memory. |
| `--gms-runner auto\|none\|<command>` | `auto` | What starts the match hosts' `Dawngate.exe`: `auto` starts it directly on Windows and through `wine` on other systems, `none` always directly, or a command such as `/opt/wine-stable/bin/wine`. |
| `--limits auto\|on\|off` | `auto` | The limits: `auto` turns them on for a public address. |
| `--status-check <time>` | `5s` | How often the server rechecks logged-in accounts, so that a disabled account is taken out quickly. |
| `--discord-webhook <address>` and the other `--discord-…` options | off | The `discord_…` keys above, as options: `--discord-webhook-board`, `--discord-webhook-server`, `--discord-names off` and so on (a key's `_` becomes `-`). An address that isn't a Discord webhook stops the server at its start, and the logs name a webhook only by the last digits of its id. `--discord-bot-token`, `--discord-events-guild` and `--discord-events-poll` are the events' keys; the token is never logged. |
| `--allow-any-client` | off | Let in a `Start-Client.exe` of any release, also one from before the release check (for tests with mixed builds). Without it only the server's own release logs in. |
| `--client-package-name <name>` | `web_domain`, else `address` | With `client_package = on`: the `<name>` in the package's file name `OpenDawngate-<name>.zip` (letters, digits, `.`, `_` and `-`; anything else becomes `-`). |

### The store file (store.ini)

With the skin economy on, `store.ini` beside `Start-Server.exe` (or a file `--store-file` names) sets prices and states. `Start-Server.exe` reads it at every start; a line it can't read stops the start with the file's name and line, before the setup. Every line is a comment (starting with `#` or `;`, on its own line), the section `[custom]`, or `name = value`. Prices are whole Waypoints from 1 to 1000000.

```
# every sold shaper skin and ward without a line of its own
price.shaper_skin = 750
price.ward = 400
# every custom skin without a line of its own: held, default or a price
custom = held
# a shipped shaper skin or ward by its name or English title (any case): default, held or a price
Forgefire Desecrator = 1500
The Waystone = 600
Eastern Harmony = default
[custom]
# a custom skin by its name or title
myshaper_myskin = 900
```

- `default`: every account owns it. `held`: not for sale; the accounts an admin granted it to and the admins own it. A price: sold for that many Waypoints.
- Lines above `[custom]` name shipped shaper skins and wards. Shapers, perks, announcer packs, The Lantern and the skins of test shapers can't be set. Custom skins go under `[custom]`.
- `--skins-free` makes a custom skin everyone's, whatever the file says.
- Any mistake above `[custom]` (an unknown name, a name twice, a bad price) stops the server at its start with the file's line. A line under `[custom]` for a skin this server hasn't loaded is a note in the log and waits for the skin, so a skin package that fails to build never stops the server.

### The rules file (rules.txt)

With a `rules.txt` beside `Start-Server.exe` (on Linux beside `start-server`), players' launchers show the button *Rules* for your server, which opens your text. Without the file there is no button. The release has `rules.example.txt` as a start: copy it to `rules.txt` and edit it.

```
# Playing fair

**No cheating.** Don't use programs that give you an advantage.

**Be decent.** No harassment, threats, hate or spam.
```

- A line that starts with `# ` is a heading. Paragraphs are separated by an empty line. `**…**` makes text bold. Nothing else is read: HTML and links show as the text you typed.
- The file is UTF-8 text of at most 16 KB.
- The server reads the file each time a launcher asks, so a change counts without a restart. A launcher asks when a player selects the server and again at *Refresh*.
- If the file can't be used (too long, not UTF-8, empty), there are no rules and the server's log says why. The server still starts.
- `Start-Client.exe`'s *This PC* has no rules.

## The Dawngate-Data folder

| Folder | Contents |
|---|---|
| `data\` | `accounts.db` (with `-wal` and `-shm`), `content.json` (what accounts can own and the match items, built from your game files) with, beside it, `itemicons\` (the match items' icons at 64 pixels, which the match history page shows), `portraits\` (the shapers' portraits at 64 pixels), `loadoutart\` (the Spiritstone, Spark and socket pictures of the Loadouts screen, which the website serves to a Loadout editor) and `fonts\` (two fonts copied from your game's launcher; never served or shared), all made from your game files by the setup, `broadcast.txt`, your presets file (`rule_presets`), and `site\` (the website's certificates and your own pages). **Back this up.** While the server runs, `running.json` (its process id, start, version, and a time refreshed every minute): a clean stop deletes it, so finding it at the next start means the server stopped unexpectedly. With the Discord events on the website, `discord_events\` (the last list read from Discord and the events' cover pictures; safe to delete, it is read again). |
| `certs\<address>\` | The server's certificates and the tunnel key. Keep private. Hand out only the key's 64 hex digits the server's window shows (and, with `tunnel = off`, `ca_modulus.bin`). |
| `certs\tunnel-127.0.0.N\` | `Start-Client.exe`'s own certificates for the tunnel on this PC, per address it has used. |
| `logs\` | The server's logs, and `hosts\<match>\` for each match (with `match_record = on` also the match's recording). They contain login names and addresses. |
| `client\` | The game copy for playing, patched for the tunnel on this PC (with `--tunnel off`, for one server). `Start-Client.exe` makes it; `Start-Server.exe` only with `tunnel = off` and `dedicated = no`. |
| `servers\` | `Start-Client.exe`'s server list `bookmarks.json`, and per server `<address>\` the trusted tunnel key `gateway.pin` or the trusted certificate authority (This PC's: `127.0.1.11\`). |
| `host\` | The game copy the match hosts run, with `dgsim.dll`. `Start-Server.exe` makes it, or `Start-Client.exe` at the first login to This PC. |
| `agents\` | On a main server, each host machine's key `<name>.key` and its `<name>-Start-Server.ini`; on a host machine, its own key. Keep private. |
| `server.lock` | Which program runs the folder's server (`Start-Server.exe`, or `Start-Client.exe` for This PC), while it runs. |
| `update\` | An update's download while it is installed; after a failed one, the release zip if it arrived whole. |
| `editor\` | The map editor's working files: `cache\` (the 3-D view's models and pictures) and `out\` (Build's output, the ground bakes and exports). They are made from your game copy, so never share them; deleting the folder is safe while the editor is closed, the editor makes them again. `test\` is there only while a test runs. Your maps are in the `maps` folder beside the programs, not here. |
| `mod-editor\` | The mod editor's own files: `drafts\` (work that isn't saved yet), `deleted\` (the mods you deleted in the editor, never removed by itself), `to-send\` (the zips that *Upload* made, `<mod>.zip`; a new one replaces the old), `art\` (the shapers' portraits and the icons, made from your game copy: never share them), `work\` (only while the editor is open) and `test\` (only while a test runs). Your mods are in the `mods` folder beside the programs, not here. |

Never share the game copies: they are the game's files.

## Ports

With the tunnel (the default) the server listens for players on one port, on its address:

| Port | Protocol | What | Who needs it |
|---|---|---|---|
| 42128 | TCP and UDP | The encrypted tunnel: logins, menus, matchmaking, chat, the connection-quality test, web content, telemetry and the matches all travel inside it | Every player; from the internet: **forward this** |
| 443 | TCP | The website (with `web_proxy = on`: your reverse proxy, which forwards to `127.0.0.1:<web_port>`) | Internet players and Let's Encrypt: **forward this** |
| 10040 | TCP | The server's control channel to its match hosts | **Nobody. Never forward it.** It stays on 127.0.0.1 (on a server on a loopback address, that address). |
| 10042–10051 | UDP | Matches, one port per running match, on a loopback address of their own: `127.0.N.10` for a server on `127.0.0.N`, else `127.0.1.10` | Nobody: the tunnel reaches them inside the PC. |

Nothing else listens, so a `Start-Client.exe` on the same PC uses the game's own ports on `127.0.0.21` (TCP 42127, 10041, 10039, 17502, 18080 and 9988, UDP 17502 and 10042–10051; the next address up to `127.0.0.29` when one of them is taken) without a collision, also with another project's client on `127.0.0.1`. The server `Start-Client.exe` runs for This PC listens on `127.0.21.11` only: TCP and UDP 42128, TCP 10040 and its matches' UDP 10042–10051. The launcher serves its page on TCP 17880 on `127.0.0.1` (`--launcher-addr`; another free port when that one is taken), never on the network. While the mod editor is open, its page is on TCP 17892 on `127.0.0.1` (`--mod-editor-addr`), and while the map editor is open, its page is on TCP 17890 (`--editor-addr`); each takes another free port when its own is taken, and neither is ever on the network.

With `tunnel = off` (an option for developers) the server listens on its address on TCP 42127 (the redirector, the client's first contact), 10041 (logins, menus, matchmaking and chat), 17502 (the connection-quality test, also UDP), 18080 (web content and the login screen's links), 9988 (game telemetry) and 10039 (the game UI's own channel: the custom lobby's ready check and the rating on its tiles), and the matches on UDP 10042–10051 there too.

On Linux the matches listen on `127.0.0.1` (see [Linux](#linux)).

A host machine (`role = host-machine`) listens on its `address` (or `bind`) on TCP and UDP 42128 (its `gateway_port`, the players' match traffic) and nothing else on the network; its control channel (TCP 10040) and its matches (UDP 10042–10051) stay on `127.0.0.1`. It connects out to the main server's TCP 42128. The main server's ports don't change.

## Linux

The Linux release has one program, `start-server`, with `host/` beside it. It is `Start-Server.exe` for Linux: the same `Start-Server.ini`, options, account commands and `Dawngate-Data` folder. Setting it up is described in [Linux server](hosting.md#linux-server). The differences:

| What | On Linux |
|---|---|
| Match hosts | Each runs the game under Wine, which needs its 32-bit part. The first start checks Wine and makes the hosts' Wine prefix, `Dawngate-Data/wine`, in about half a minute. If the environment sets `WINEPREFIX`, that prefix is used instead. Without Wine, `start-server` says what to install and starts nothing. |
| Matches' ports | UDP 10042–10051 on `127.0.0.1`, whatever the address. Under Wine, `127.0.0.1` is the one loopback address a match host listens on exactly. |
| Copy for playing | None. The game runs on Windows, so a Linux server is always a dedicated server: `dedicated` is always `yes`. |
| `Dawngate-Data` | Readable by the server's user only. |
| Stopping | Ctrl+C, or SIGTERM (`systemctl stop`, `docker stop`). Either ends the running matches and their hosts. |
| `tunnel = off` | The matches listen on the server's address. Under Wine, that means every address of its network interface, so `address` must be the interface's main address. |

`start-server` needs about 3 GB of disk space: the match hosts' copy (1.5 GB), the Wine prefix (1.3 GB) and the logs; `Dawngate.zip` (1.3 GB) is needed again only for repairs. Each running match needs about 120 MB of memory and 10 % of one CPU core.

## Limits

These limits apply on public servers, or with `--limits on`.

| What | Limit |
|---|---|
| New connections per address | 1 a second, 30 at once |
| Open connections per address | 24 |
| The website's own requests per address | 300 at once, then 10 a second: its JSON (`/api/site/...`, `/status.json`), the account and admin pages. Files from `web_site_dir`, the Loadout pictures under `/api/site/loadoutart/` and requests with an API token don't count. A refusal is `429` with `Retry-After` (JSON under `/api`). Behind a reverse proxy each request also counts as an open connection while it runs |
| Tunnel sessions per address | 16 |
| Tunnel traffic per address | 400 datagrams a second (bursts of 1,200), 256 KB/s |
| Login attempts per address | 10 a minute |
| Failed logins | per account from one address: 5 free, then a wait from 30 seconds doubling up to 15 minutes; per address: 20 free, then 1 minute doubling up to 30 minutes. Wrong passwords from elsewhere don't lock you out of your own account |
| Games a player starts | 3 a minute, at most 2 running at once, and at most 4 running from one internet address |
| Queue joins per player | 6 a minute |
| Match traffic per connection | 200 game messages a second (bursts of 600); a connection that keeps exceeding it is closed |
| The server's log | at most 64 KB a message and 4 MB a second; a new file every 256 MB, the oldest deleted beyond 8 GB in all |

A player who hits a limit sees a *LOGIN ERROR* or "no game server" message and can try again shortly. A household fits within the limits easily. A LAN party of ten players behind one internet address may not.

These apply always, on every server:

| What | Limit |
|---|---|
| Request body on the game's HTTP port | 32 MiB for the game's crash and error reports, 1 MiB for everything else; a larger one is answered `413 Content Too Large` and the connection closed, a malformed request `400 Bad Request` |
| Request head on the game's HTTP port | 64 KiB |
| A lobby message before login | 4 KB; the game's own messages before login take a few hundred bytes, so only a login name or password thousands of characters long makes a bigger one, and the server then drops the connection instead of refusing the login |
| What works before login | logging in, and a few requests the game makes around a logout, which give nothing away. Everything else is refused |
| A client that stops reading | loses its connection after 15 seconds or 4 MB waiting; nobody else waits for it |
| A custom game's lobby | ends after an hour without a start |
| A skin package | 64 files and 64 MB, a JSON file 1 MB, a picture 4096 a side ([the format's limits](development/skin-packages.md#the-limits)); five skins a shaper, its own included |
| Skins a server hands out | 32, each at most 64 MB (`--serve-skins-max-mb`) |
| Downloaded skins a player keeps | from one server 32 packages and 1 GB; 96 packages and 3 GB in all (their own packages don't count) |
| A mod a server hands out | 1,024 files and 1 GB; `mod.json` 1 MB; `card.png` 512 KB and 1024 pixels a side; a bundled map's and skin's files their own limits; only `mod.json`, `card.png`, `maps/<map>/` and `skins/<skin>/` travel |
| A mod's build | 64 map records (its variants and its own maps), 64 MB of built files; a game copy holds 16 mods ([the format's limits](development/mod-packages.md#the-limits)) |
| Mods a server hands out | 16 |
| Downloaded mods a player keeps | from one server 16 and 2 GB; 32 and 4 GB in all (their own mods don't count) |
| An account's settings | 512 keys, 4 KB a value, 48 KB in all |
| A player's item sets | 5 for each shaper; in a set 16 items and 5 headings; a set's name 24 characters, a heading 18, without `<`, `>` and `^`; only items of the game's standard shop |
| Parties and practice groups | take the players their members invited, or who hold a join code |
| A private custom game | takes the players its owner's client gave its token, who enter the password as usual. A player the admin removed stays out |

**Item sets** (the players' own lists for the match's shop, [playing.md](playing.md#the-main-menu)) are stored on the server with the account, in `Dawngate-Data\data\accounts.db`. They are part of the account's data download (`itemSets`) and are deleted with the account. There is nothing to set up. The game reads them after the login and opens no connection for them during a match. A login needs the same release on both sides; if your server lets in other releases (`--allow-any-client`), this holds:

- The server's release is older than item sets: the Loadouts screen has no tab *Items*, and the shop shows only the recommended items, as before.
- The player's release is older than item sets: the same for this player. Sets saved before stay on the server.

An error while the server serves one connection closes only that connection; the server logs it with the details and goes on.

## The issue tracker's API

With `issues = on` the website serves a JSON API for a reviewer under `https://<server address>/api/`. Every request
sends a token made on the admin page's *API tokens*:

```
Authorization: Bearer <token>
```

The API reads no cookies. A request without a valid token (none, malformed, unknown or revoked) gets
`401 {"error": "a valid API token is needed (Authorization: Bearer <token>)"}`, the same answer whatever the reason.
After 5 invalid tokens from one address in a row, that address waits 5 minutes, doubling up to 24 hours, also with a
valid token (`429`, with `Retry-After`); a quiet day clears it. Each token may send 60 requests at once, then one a
second. Bodies are JSON (`Content-Type: application/json`), at most 8 KB. Errors are `{"error": "<text>"}`.

Each token has a scope, chosen when it is made: `issues` (the requests below), `accounts` (the requests under
[checking logins](#checking-logins)) or both (the default; tokens made by earlier releases have both). A request
outside the token's scope gets `403`, `{"error": "this token may not read issues or give verdicts (its scope is
accounts)"}` or `{"error": "this token may not check logins or read accounts (its scope is issues)"}`, and changes
nothing.

| Request | What |
|---|---|
| `GET /api/issues` | Every listed issue with its claims, and `now`, the server's time. `?state=open`, `confirmed`, `disproven` or `closed` filters by state; `?since=<RFC 3339 time>` returns only the issues changed at or after it (pass the last answer's `now`); `?withdrawn=1` adds the issues no longer listed. |
| `GET /api/issues/<id>` | One issue. |
| `POST /api/issues/<id>/verdict` | `{"verdict": "confirmed", "note": "...", "claims": [12, 15]}`. `verdict` is `confirmed`, `disproven` or `closed` (each needs a `note` of up to 2,000 characters, which players read on the closed issue) or `reopen` (the note is optional). `claims` names the issue's claims the verdict rests on. An issue that has a verdict must be reopened first (`409`). The answer is `{"done": "<what happened>", "issue": {…}}`. |

An issue has `id`, `area`, `title`, `assumed`, `lookFor`, `top`, `order`, `listed`, `state`, `status` (for an open
issue computed from its claims: `needs-verification`, `needs-video`, `leaning-correct`, `leaning-wrong`, `disputed`),
`statusLabel`, `verdict` (`note`, `at`, `by`: `api:<token name>` or `admin`), `updated`, `tally` (the visible
claims' weights and counts per side, the timestamped ones, videos, hidden claims) and `claims`, best evidence first.
A claim has `id`, `persona` (the player's display name), `stance` (`correct` or `wrong`), `note` (the player's plain
text), `videos` (each `url`, the canonical YouTube link, `video`, `seconds`, -1 without a time, and `timestamp`),
`weight` (1 a note, 2 a video, 3 a video with its time), `created`, `updated` and `hidden`. Times are RFC 3339 in
UTC. The issue requests never show login names, e-mail addresses or account numbers. Every verdict and reopening is
in the admin page's audit log under the token's name.

### Checking logins

Two more requests let another program on the server's machine check a game login and an account's status without
reading the account database. They need a token with the `accounts` scope, have the same limits and change nothing.

| Request | What |
|---|---|
| `POST /api/auth/check` | `{"name": "<login name>", "password": "..."}`. A right password of an active account: `{"ok": true, "account": <account number>, "display": "<the account's first display name>", "admin": <true or false>}`. Otherwise `{"ok": false, "reason": "<reason>"}`, also with status `200`: `credentials` (a wrong login name or password, the same answer in the same time whether the name exists or not), `disabled`, `banned` or `deleted` (only after the right password), or `locked` with `"retryAfter": <seconds>` (too many failed logins; the password wasn't checked). |
| `GET /api/accounts/<account number>` | `{"account": <account number>, "status": "active", "display": "...", "admin": false}`, where `status` is `active`, `disabled`, `banned` or `deleted`; `404 {"error": "no such account"}` for none. |

The check counts toward the same login limits as a game login: failures per address and per login name lock further
attempts for a while ([Limits](#limits); where those are off, the check keeps the same login limits of its own). The address
is the request's. Behind a reverse proxy (`web_proxy = on`) a program on the same machine connects from
`127.0.0.1`, so the server takes the player's address from the request's `X-Forwarded-For` header: send the player's
address there, or every player's attempts count as one address. Without `web_proxy` the header is ignored and all
checks count against the calling program's address together. No answer and no log line holds a login name, an e-mail
address or anything of the password.

## The website's public data

The website also serves the server's live data as JSON under `https://<server address>/api/site/`, for pages of your
own on the same site to read with `fetch()`. These requests need no login and no token, take `GET` (and `HEAD`) only
and are always on while the website runs. Each answer may be cached for a few seconds
(`Cache-Control: public, max-age=5`, `10` or `15`); the server keeps it that long too. A refusal is
`{"error": "<text>"}` with its status (`400` for a bad or unknown parameter, `404`, `403`, `405`, `503` on a server
without an account store). No answer holds a login name, an account number, an address or an e-mail address. Browsers
on another site can't read the answers.

| Request | What |
|---|---|
| `GET /api/site/home` | What the game's home page shows: players online, running matches, the queue, open custom games, the last results (each with its `matchId`; per team the humans' `shapers`, the number of `bots` and the bots' shapers in `botShapers`; right after a start they come from the stored match history), and `server` (`release`, `map`, `customMaps`, `discord`: the invite link, or `""` with `discord_invite = off`). |
| `GET /api/site/games` | The match history, newest first. `?n=` (1 to 50, default 20), `?before=<match id>` (the answer's `nextBefore` for the next page; `more` says whether there is one), `?type=practice`, `standard`, `draft` or `custom`, `?player=<display name>`. Each match has its map, kind, winner, reason, times and its `seats` (name, bot, shaper, role, win, kills, deaths, assists, `cs`, gold, level). |
| `GET /api/site/games/<id>` | One match: the seats with every statistic, damage and healing by source, the final items and the purchases (each item's name and icon name), the per-minute timeline and each item's tooltip (`itemInfo`). |
| `GET /api/site/leaderboard` | The game's Leaderboard: `?type=standard` (default), `draft`, `custom` or a mod's board `mod:<id>` from `mods` (only when ranking by rating), `?n=` (1 to 200, default 50), `?q=<part of a name>`. Each row has `rank`, `name`, `games`, `wins`, `losses`, `shaper` and, where players see ratings, `rating`; `ranking` says `rating` or `wins`, `minGames` the games a player needs, `activeGames` and `activeDays` the rated games a listed player has played in the last days (0 and 0 without that rule), `mods` the mods' boards there are (`id`, `title`; left out when there are none). |
| `GET /api/site/download` | The client package as the Download page shows it: `available`, `file`, `path`, `version`, `size` (0 until it is first built), `fingerprint`, or `unavailable` with the reason. |
| `GET /api/site/status` | The same fields as `/status.json`. |
| `GET /api/site/events` | Your Discord server's scheduled events, upcoming and running ([Discord events on the website](hosting.md#discord-events-on-the-website)): `v` (1), `on` (false on a server without `discord_bot_token` and `discord_events_guild`; the list is empty then), `updated` (when Discord last answered, or `null`), `stale` (the list is older than three reading intervals), and `events`, at most 25, the running ones first, then by start. Each event: `id`, `name`, `text` (its description, `""` for none), `start`, `end` (or `null`), `live` (running now), `kind` (`voice`, `stage` or `external`), `place` (an external event's location, else `null`), `interested` (members interested, or `null`), `repeats`, `cover` (the picture's address on this site, or `null`) and `link` (the event in Discord). Times are RFC 3339 in UTC. `name`, `text` and `place` are plain text: set them as text, never as HTML. |
| `GET /api/site/events/<id>/cover` | An event's cover picture, the server's own copy (PNG, JPEG or WebP). The list gives the address with `?h=<hash>`, which changes with the picture: that address may be cached for a day, the one without it for a minute. `404` for an event without a cover. |

With `match_history_names = off` the match history shows no human player's name (bots stay `Bot`) and refuses
`?player=`. The leaderboard shows names either way, as the game's Leaderboard does.

A player can hide their name from this data (on the account page of your site, through `privacy` below, or on the
server's own page `/account/privacy`; you can set it on the admin page's account list too). Their rows stay, named
`Hidden player`; `?player=` answers such a name as an unknown one and `?q=` doesn't find it. The game's own
Leaderboard and match history still show the name.

### Accounts

Your site's pages can also let players sign up, log in and look after their account, under
`https://<server address>/api/site/account/`. Each request is a `POST` with a JSON body and
`Content-Type: application/json` (anything else is `415`), sent from your site itself (a request a browser marks as
coming from another site is `403`). The answer is `{"ok": true, ...}`, or `{"ok": false, "error": "<text>",
"fields": {"<field>": "<text>"}}` with the same texts and statuses as the server's own forms (`400`, `401` for a wrong
login name or password, which never says which of the two, `403`, `429` with `Retry-After`). These requests count
toward the same per-address rate as the forms, and the ones that check a password toward the login limits. Logging in
sets the session cookie `__Host-dg_player` (at most 30 days; also the issue tracker's login), so call them with
`credentials: 'same-origin'`.

| Request | Body | What |
|---|---|---|
| `signup` | `name`, `display` (may be empty), `password`, `password2` (optional), `code` (an invite code, when the server asks for one) | Makes an account under the server's sign-up mode; answers `loginName` and `displayName`. Doesn't log in. |
| `login` | `name`, `password` | Logs in; answers `loginName` and `displayName`. |
| `logout` | `{}` | Logs out. |
| `me` | `{}` (or `GET`) | The logged-in player: `loginName`, `displayName`, `publicName` (whether the name shows in the public data), `ratings` (per game type: `type`, `games`, `wins`, and `rating` where players see ratings), `modRatings` (per mod's board the leaderboard lists: `id`, `title` and the same fields; left out when there are none) and `games` (the last 10, as `games` above, with the player's own name). Without a login `401 {"ok": false, ...}`. |
| `password` | `name` (optional when logged in), `password`, `new`, `new2` (optional) | Changes the password. Every login of the account ends, on the website and in the game. |
| `data` | `name` (optional when logged in), `password` | The account's data as JSON in `data`, and `file`, the name to save it as. |
| `delete` | `name` (optional when logged in), `password`, `confirm: true` | Deletes the account, as the server's own form does. |
| `privacy` | `publicName`: `true` or `false` | Shows or hides the player's name in the public data. Needs the login. |
| `loadouts` | `{}` (or `GET`) | Everything a Loadout editor needs: the player's shared perk pages as stored (`pages`, each with its statistics and `problems`), each shaper's own ones (`shapers`: `id`, `name` and `pages` in the same form; one nobody saved yet is empty at version 1; left out with `--shaper-pages 0`), `pageLimit`, `inGame` and `editable` (`readOnly` says why not: `inGame` while the account is logged in to the game, `noOutlines` while `content.json` is older than the Spiritstones' outlines, until the start's setup builds it again from your game files), the `board`, and the catalog of `spiritstones` and `sparks` with each one's `owned` count, outline and sockets. With the game's pictures (`loadoutart\` beside `content.json`) also `art` (`cellPixels` and each socket colour's empty socket) and, per Spiritstone, `icon` (its list picture) and `board` (its picture on the board), per Spark `icon` and `symbol`: addresses under `/api/site/loadoutart/` on the same site, cached for a day. Without the pictures these members are left out. Needs the login. Doesn't count toward the rate. |
| `savepage` | `id`, `version` (the one `loadouts` gave), `name`, `shapes` (each `id`, `cell`, `rotation`, `gems` with `id` and `socket`) | Stores one of the player's pages, a shared or a shaper's own one, checked as the game checks it, plus: every Spiritstone on the board and none overlapping, every Spark in a socket of its colour, nothing used more often than the player owns, a name of 1 to 24 characters. Answers the stored `page`. Refused while the player is logged in to the game (`409`), for a page changed since it was loaded (`409`), for a page the player doesn't have (`404`); a refused page lists every reason in `problems`. Needs the login. |

The pictures `loadouts` names are at `GET /api/site/loadoutart/<file>.png` (and `HEAD`): `image/png`, cached for a
day (`Cache-Control: public, max-age=86400`) with an `ETag` (`304` when it matches). They need no login and, like the
files of `web_site_dir`, don't count toward the per-address rate, so an editor may load all of them (about 140, 1.2 MB)
at once. A name `loadouts` doesn't give is `404`; other methods are `405`.

### Check the rules

With the issue tracker on (`issues = on`), your site can show *Check the rules* itself, under
`https://<server address>/api/site/rules`. Reading needs no login: anyone may read the list and the claims. With the
login of the accounts requests above (sent from your site itself), the answers also carry the player's own stance and
claim, and the player can make, change and delete it. Every answer starts with `ok`, `loggedIn`, `player`
(`loginName`, `displayName`, or `null`), `filter` and `filters` (each `id`, `label` and `count`); refusals are
`{"ok": false, "error": "<text>", "fields": {...}}` as above. A claim's author shows by display name, or as
`Hidden player` when they hid their name (to everyone but themselves). Answers are never cached.

| Request | What |
|---|---|
| `GET /api/site/rules` | The list: `?filter=` `needs-verification` (the default), `needs-video`, `disputed`, `leaning`, `closed` or `all` (anything else is `400`). `shown`, then `top` (the most important) and `areas` (each `name` and `rows`): each row `id`, `title`, `area`, `top`, `status`, `statusLabel`, `videos` and `own` (`correct`, `wrong`, or `""`). |
| `GET /api/site/rules/<id>` | One issue in `issue`: the row's fields, `assumed`, `lookFor` (what to look for in a video), `open` (takes claims), `listed`, `verdict` (`note` and `at`, or `null`), `tally` (`correctWeight`, `wrongWeight`, `correctPct`, `wrongPct` in steps of 5, `correctClaims`, `wrongClaims`, `videos`), `claims` best evidence first (each `name`, `stance`, `note` as typed (show it as text), `videos` with `url`, `video`, `seconds`, `timestamp`, `weight`, `created`, `updated`, `edited`, `own`, `hidden`), `ownClaim` (or `null`), and `prev` and `next` within the filter. `?filter=` as for the list. An unknown id is `404`. |
| `POST /api/site/rules/<id>/claim` | `{"stance": "correct" or "wrong", "note": "...", "links": [{"link": "<YouTube link>", "time": "1:23"}], "filter": "..."}`: makes or replaces the player's claim (a note of up to 1,000 characters, up to three links, each with an optional time that wins over the link's own). Needs the login (`401`); a refused field is named in `fields` (`stance`, `note`, `links`, `link1` to `link3`); a closed issue is `409`. Answers like `GET` with `done: "saved"`. |
| `POST /api/site/rules/<id>/claim/delete` | `{}` or `{"filter": "..."}`: deletes the player's claim; `done: "deleted"`. A closed issue is `409`. |

The `POST`s are JSON only and count toward the forms' per-address rate, as the accounts requests do. With
`web_pages = off` and `web_site_dir`, the old addresses `/issues` and `/issues/<id>` redirect to your `/rules` and
`/rules/?id=<id>`.
