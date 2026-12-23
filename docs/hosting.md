# Hosting a server

This guide is for whoever runs the server that other people play on. It uses the release's `Start-Server.exe` on Windows, or `start-server` on Linux ([Linux server](#linux-server)). To only play on your own PC you don't need it: `Start-Client.exe` runs a server on your PC by itself (**This PC** in the login screen's server list; the quick start in the [README](../README.md#quick-start)).

- [What the server is](#what-the-server-is)
- [What you need](#what-you-need)
- [Setting it up](#setting-it-up)
- [Hosting on your home network](#hosting-on-your-home-network)
- [Hosting on the internet](#hosting-on-the-internet)
- [Accounts](#accounts)
- [The website and the admin page](#the-website-and-the-admin-page)
- [Announcements](#announcements)
- [Call players](#call-players)
- [Chat rooms](#chat-rooms)
- [The match history](#the-match-history)
- [Recording matches](#recording-matches)
- [Pausing](#pausing)
- [A new player's first practice match](#a-new-players-first-practice-match)
- [The skin economy](#the-skin-economy)
- [Custom skins](#custom-skins)
- [Discord channel posts](#discord-channel-posts)
- [Backups](#backups)
- [Logs](#logs)
- [Security: what is protected and what isn't](#security-what-is-protected-and-what-isnt)
- [Host machines in other regions](#host-machines-in-other-regions)
- [Linux server](#linux-server)

Every setting, command and port is listed in [reference.md](reference.md).

## What the server is

`Start-Server.exe` runs two kinds of programs:

- **The server**, inside `Start-Server.exe` itself. It handles logins, accounts, the menus, matchmaking, parties and chat, and the website.
- **One match host per running match.** A match host is a hidden copy of the game (from `Dawngate-Data\host`) with this project's `dgsim.dll`. It runs the match the way the original game server did. The server starts a host when a match begins and ends it afterwards.

A match host has no window, graphics or sound. It needs about 100 MB of memory and a few percent of one CPU core, and it doesn't need a graphics card. By default up to ten matches can run at once.

## What you need

- A Windows 10 or 11 PC, 64-bit, that stays on while people play. A Linux machine works too: see [Linux server](#linux-server).
- The release zip, and an internet connection for the first setup: `Start-Server.exe` downloads `Dawngate.zip` (1.3 GB) from <https://archive.org/details/Dawngate> itself. If you already have the zip, put it next to `Start-Server.exe` first.
- About 5 GB of free disk space (about 3 GB on a PC that only hosts, see [A server that only hosts](#a-server-that-only-hosts)).

## Setting it up

1. Unpack the release into a folder of its own. If you have `Dawngate.zip`, put it next to `Start-Server.exe` (or leave it in your Downloads folder).
2. Start `Start-Server.exe`. It asks who will play on the server:
   - **1, only this PC:** the server listens on `127.0.0.1` and nothing outside your PC can reach it.
   - **2, your home network:** it lists this PC's addresses in your network; pick the one your router connects to.
   - **3, the internet:** it asks the questions in [Hosting on the internet](#hosting-on-the-internet).
3. It writes your answers to `Start-Server.ini`, sets everything up in `Dawngate-Data` and starts the server. If it doesn't find `Dawngate.zip`, it first asks once whether to download it (see [Downloading the game](#downloading-the-game)). Leave the window open. Press Ctrl+C or close the window to stop the server and its running matches.

To change your answers later, run `Start-Server.exe --configure`, or edit `Start-Server.ini` and start the program again. The file explains each setting, and [reference.md](reference.md#start-serverini) lists them all.

Every start checks the setup and repairs anything missing, which usually takes a second or two. Map and skin packages are built only when something they are made from changed (the package, the game's files, the program itself after an update): `Dawngate-Data\cache` holds the record of what was built, and deleting it only makes the next start build everything once. `Start-Server.exe --check` only reports what's missing; it builds every package again to compare, so it takes longer than a start.

You can play on the same PC that runs the server: just start `Start-Client.exe` there too. **This PC**, the first row of the login screen's server list, is this server while it runs in the same folder, and `Start-Client.exe` knows its key. When `Start-Server.exe` isn't running, This PC is a server that `Start-Client.exe` runs itself on the same folder, with the same accounts and `Start-Server.ini`'s game options (`shaper_select`, `halloween`, `map`, `custom_maps`, `match_history_names`, `signup`, `server_flags`; never the website or the public settings), only for the player on this PC. A folder has one server at a time: `Start-Server.exe` refuses to start while `Start-Client.exe` runs the folder's server ("This folder's server already runs inside Start-Client.exe"); close the game first.

**Every server uses the encrypted tunnel.** Players reach it on one port, **42128, TCP and UDP**; everything else the server runs answers inside the tunnel. Its match hosts listen on a loopback address of their own, so a server and a player's game run side by side on one PC. (`tunnel = off` in `Start-Server.ini` turns the tunnel off; that's an option for developers, and players then need `Start-Client.exe --tunnel off`.)

### Downloading the game

The project ships no game files. When neither `Start-Server.exe` nor `Start-Client.exe` finds `Dawngate.zip` (next to the program, in the folder above it or in your Downloads folder), it asks *Dawngate isn't set up yet. Download Dawngate.zip (1.3 GB) from archive.org? [Y/n]* and downloads it next to the program:

- It checks the free disk space first (the zip plus the game copies), shows the progress, speed and time left, and checks every file of the download against the original build 1.0.903.854 before using it.
- An interrupted download continues at the next start (from `Dawngate.zip.part`).
- **Mirrors:** `game_sources = <url>, <url>` in `Start-Server.ini` or `Start-Client.ini` lists other places to download the same zip from, tried in turn after archive.org. A source that gives another file is skipped (*... gave a file that isn't build 854's Dawngate.zip*) and never used, so any mirror is safe to list.
- **Scripts and services:** without a console window (or with `--non-interactive`) nothing is downloaded unless the command line names the sources: `Start-Server.exe --non-interactive --game-source <url>` downloads from those only, without asking.
- A `zip =` path in the `.ini` turns the download off: the program uses that file or asks for it.
- If archive.org is down, see [troubleshooting.md](troubleshooting.md).

### A server that only hosts

The server itself needs only one copy of the game, `Dawngate-Data\host`, for its match hosts (about 1.5 GB). With the tunnel, `Start-Server.exe` makes no copy for playing; `Start-Client.exe` makes its own the first time someone plays on this PC.

For a PC that only hosts, set `dedicated = yes` in `Start-Server.ini`, or start `Start-Server.exe --dedicated`:

- `Start-Server.exe` never makes or checks a copy for playing, also with `tunnel = off`. A copy that `Start-Client.exe` made in the same folder stays as it is.
- The window shows `mode dedicated server` at the start, and `--check` reports the copy for playing as skipped.
- Once `Dawngate-Data` holds `host`, `certs` and `data`, the server starts without `Dawngate.zip`. You need the zip again only if the host copy has to be repaired, or on a new PC.

To move a dedicated server to another PC, copy the release folder with `Start-Server.ini` and `Dawngate-Data` (the `client` folder can stay behind).

If someone also plays on a dedicated server's PC with `Start-Client.exe` from the same folder, **This PC** in their list is the dedicated server while it runs; `Start-Client.exe` makes its own copy for playing in `Dawngate-Data\client` then.

## Hosting on your home network

1. Choose **2** at the first question, or set `address = <this PC's LAN address>` in `Start-Server.ini`, for example `address = 192.168.1.20`.
2. The server window shows the server's **key fingerprint**, for example `3ff46759dcb1ea30`, and the whole key (64 hex digits). Give your players the address, and tell them the fingerprint or show them your window.
3. If Windows asks whether `Start-Server.exe` may use the network, allow **private networks** only.
4. Each player unpacks the release (its first start downloads their own `Dawngate.zip`) and adds your address in the launcher (**Add a server**, or `Start-Client.exe <address>` once). **Review key** shows them the key's fingerprint: they compare it with yours and click **Trust this key**, then log in and play.

**Instead of comparing fingerprints**, you can hand out the whole key from your window. Players then start `Start-Client.exe <address> --gateway-pin <key>` once, and their first login goes straight through. Or put both into the `Start-Client.ini` you hand out next to `Start-Client.exe`:

```ini
server = 192.168.1.20
gateway_pin = <the whole key>
```

Its first start puts your server into the player's server list, preselects it and trusts the key. A player who already trusted another key for your server keeps that one: the key in the file is not taken over it. The key is public; never hand out any file from `Dawngate-Data\certs`.

Without such a file, a release's first start puts the project's public server `opendawngate.com` into a new server list and selects it; your players then pick your server with `Start-Client.exe <address>` or **ADD SERVER**, which selects yours from then on. A `Start-Client.ini` that names your server (this one, or the ready package's below) gets no public server: the list starts with yours.

If you change the server's address later, the server makes new certificates and a new key for it (in `Dawngate-Data\certs\<new address>`), so players add the new address and confirm its key once.

## Hosting on the internet

A public server is reachable by anyone. Run one only if you accept the risk described in [Security](#security-what-is-protected-and-what-isnt).

### What the public setup turns on

When the server's address is a public internet address, `Start-Server.exe` uses the **public profile**:

- **The encrypted tunnel**, as on every server: every player connection goes through one port (42128, TCP and UDP), encrypted with TLS 1.3 and AES-GCM, and the players' game only talks to `Start-Client.exe` on their own PC. A public server refuses `tunnel = off`.
- **Limits** on connections, logins, games and network traffic per address.
- **Checked passwords**, stored only as hashes and never written to a log, and a sign-up mode you choose.
- **A strict check** of everything a client sends in a match. This one is on for every server, not just public ones.

### Setting it up

Start `Start-Server.exe` and choose **3**, or run `Start-Server.exe --configure`. It asks for:

1. **Your internet address.** Your router shows it as its internet or WAN address. If this PC is behind a router, it also asks which of this PC's home-network addresses the router forwards to.
2. **Who may make accounts:**
   - `invite` (the default here): players register on the website with a code you make.
   - `closed`: only you create accounts.
   - `open`: anyone can make an account, at most 3 a day per internet address.
3. **A domain name for the website** (optional). If you have a name whose DNS record points at your internet address, the server gets a free certificate for it from Let's Encrypt by itself. Without one, the website uses its own certificate, and browsers warn about it once.
4. **An admin account** (optional) for the website's admin page. Its password is printed once.
5. **The risk notice.** The program prints what the setup protects and what remains your responsibility, and starts only after you accept (`i_accept_the_risk = yes` in `Start-Server.ini`).

### Router and firewall

On your router, forward only these ports to the server PC:

- **TCP and UDP 42128**: the tunnel.
- **TCP 443**: the website, and Let's Encrypt's check if you use a domain.

Forward nothing else. **Never forward TCP 10040**, the channel between the server and its match hosts, which has no login. `Start-Server.exe` never opens ports and never uses UPnP.

If the PC holds the public address itself, with no router in between (a rented server, for example), let the firewall in only TCP and UDP 42128 and TCP 443. Nothing else of the server listens on that address: the match hosts use a loopback address and the control channel `127.0.0.1`.

### Your server in the players' server lists

Players pick a server in the launcher, from a list that each player keeps on their own PC ([playing.md](playing.md#the-launcher)). Players add yours with **Add a server** or `Start-Client.exe <your address>`. Under your server's name the launcher shows its state, how many match host servers it has at the moment and, with more than one region, each region's name (`region_names`), and the maps and skins you offer, each with a switch: a player can leave any of them out of their game. If your tunnel port isn't 42128, give them the address as `<address>:<port>`.

### The server's key

The server window shows the **key's fingerprint**, 16 hex digits, and the whole key, 64 hex digits. Publish the fingerprint where your players can check it, for example in your community's channel. A player's launcher shows the fingerprint of a new server (**Review key**) and plays there only after they have clicked **Trust this key**. Every later login checks it. If you publish the whole key, players can start `Start-Client.exe <your address> --gateway-pin <key>` once instead, and nobody needs to compare.

The key is in `Dawngate-Data\certs\<address>\`. Keep it private, and keep it. If the key changes, for example because `Dawngate-Data\certs` was lost or made anew, every player's launcher shows *Key changed*, and their logins are refused. Each player then has to confirm the new fingerprint with you and delete their old copy of the key ([troubleshooting.md](troubleshooting.md#logging-in)). That is what protects them from a stranger at your address, so tell them in advance if you ever change it.

### Hand out a ready package

With `client_package = on` in `Start-Server.ini`, your server hands out the game client ready for your server: the Windows release of the server's own version, with a `Start-Client.ini` next to `Start-Client.exe` that names your address (and your tunnel port, if it isn't 42128) and trusts your server's key. A player downloads it from your website's **Download** page (`https://<your website>/download`), unzips it into a folder of its own, starts `Start-Client.exe` and logs in: your server is preselected (not the project's public server), and there is no key to compare. The page also shows your key's fingerprint and the three steps. The package never contains the game: `Start-Client.exe` sets the game up from `Dawngate.zip` as usual.

- The file is `OpenDawngate-<name>.zip`, where `<name>` is your `web_domain`, else your address. It is always the release of the version your server runs, so it fits your server; `Start-Server.exe` names the page when it starts.
- The package's `Start-Client.ini` names your `address`, which is an IPv4 address. To have it name your domain instead (so that your players' server list shows the name, and follows it if your server ever moves), add `--public-host <your domain>` to `server_flags`, for example `server_flags = --public-host play.example.org`. The domain must point at your `address` (an A record): the server looks it up at each start and doesn't start when the lookup fails. Players who already have your server in their list keep their entry and its key; a name is only a name in the player's list, so the key stays the same under every name your server is reached by.
- The server downloads that release from github.com once (from the project's releases page; the size and checksum GitHub gives and every file's checksum in the release's `BUILD.txt` are checked) and keeps the package in `Dawngate-Data\data\client-package\<version>\`. After an update of the server, the first start makes the package of the new version and deletes the old one. This download is the server's only outgoing connection besides the website's certificate, which is why the option is off by default.
- The programs in the package are the release's files byte for byte, so their signatures stay valid.
- A server you built yourself (not a numbered release) has no package; its Download page says so.
- The website must be on (`web_port`): with the tunnel, the website is the only place outside the tunnel that serves the package.

## Versions and updates

Every release has a version, its name, such as `OpenDawngateServer-20261016-905ef17f5f`. The server window shows it at the start and when the server runs (`Version …: players need Start-Client.exe of the same release`), and `Start-Server.exe --version` prints it. A player's `Start-Client.exe` logs in only on a server of exactly the same version: any difference refuses the login, and their server list shows your server as **other version**. A server of a release from before this check doesn't tell its version, and every current `Start-Client.exe` refuses it (**version unknown**).

Your server checks it too: each player's `Start-Client.exe` names its release when it connects, and the server lets in only its own release. A `Start-Client.exe` from before that check (or one changed to skip its own) can't name one and is refused; that player sees *The server you picked doesn't answer*, and your server's log says why (`session refused: its Start-Client names no release …` or `… is release X, this server is release Y …`). For tests with mixed builds, `server_flags = --allow-any-client` in `Start-Server.ini` lets every release in.

So when you update the server, tell your players which release it runs now, and publish it next to your key's fingerprint. To update:

1. Stop the server (Ctrl+C, or close its window). This ends running matches.
2. Back up `Dawngate-Data\data` ([Backups](#backups)). A new release may bring the accounts database up to a newer form at its first start, and an older release refuses a database in a form it doesn't know (`schema version … is newer than this dgserver's`), so going back to the old release means restoring this backup. That is also the way back from a release with Loadouts per shaper to one without: the old release can't tell those Loadouts from the shared ones, and a player with about 90 or more filled ones couldn't log in. To only switch them off, stay on the new release and set `server_flags = --shaper-pages 0` in `Start-Server.ini` (they stay stored).
3. Unpack the new release into the same folder, replacing the old files. `Start-Server.ini` and `Dawngate-Data` (accounts, keys, the match hosts' copy) stay.
4. Start `Start-Server.exe`. The start checks the setup and brings the match hosts' copy up to date. When a release reads more from the game files than the one before, this first start builds `Dawngate-Data\data\content.json` again from your game files, which takes a few seconds; a server started with `--check` only reports it (`content … stale`) until it runs the setup.

Players unpack the same release's `Start-Client.exe` into their folder the same way. Until they do, their logins to your server are refused, with a message that names both versions in their server list. **This PC**, the server in a player's own folder, is never refused.

### After updating from v0.8 or older

From v0.9 on, the Leaderboard counts only PvP and custom games, in counts of its own that start at 0 for every account: the older versions never stored a game's mode. Your server's log files did record it, so the server can count the older versions' PvP and custom games from them, once:

1. Stop the server.
2. Run the dry run. It changes nothing and prints, per log file, its version and whether it is read, and per account the games and wins it finds, per UTC day, next to the profile's totals (every game, practice included). An account marked `!` played more games than the logs show: games from before the oldest log (logs older than `log_days` are deleted) can't be told apart from practice games and aren't counted.

   ```
   Start-Server.exe --import-ranked-logs Dawngate-Data\logs
   ```

3. If the numbers look right, run it again with `--apply`. It writes everything at once, adds to the games played since the update, and notes in the database that it ran: a second `--apply` is refused (`--force` would count the same games twice).
4. Start the server.

Only log files written by v0.8 or older are read; a log of v0.9 or newer, whose games the server counted itself, is skipped. A developer build's log is read only when you name the file itself. On Linux, run it as the server's user: `sudo -u dawngate /srv/dawngate/start-server --import-ranked-logs /srv/dawngate/Dawngate-Data/logs` (and the same with `--apply`).

## Accounts

Players log in with a **login name** (3–32 of `A–Z a–z 0–9 . _ - @`, not case-sensitive) and a **password** (8–63 characters). The server stores only a hash of each password.

**Sign-up modes** (`signup` in `Start-Server.ini`):

| Mode | How accounts are made |
|---|---|
| `open` | The first login with a new name creates the account. This is the default for a home server. |
| `invite` | Players register on the website with an invite code you made. The default for a public server. |
| `closed` | Only you create accounts. |

The launcher's *Log in* follows the mode (a change on the admin page shows within seconds): its **Create an account** opens your server's sign-up page before a player ever logs in (under `closed` there is none). The game's own login screen says *open*, *invite only* or *closed* in its server list and has *Sign up now!*. Under `invite` and `closed` an unknown login name and a wrong password get the same answer, which points to *Sign up now!*, so it doesn't tell which names exist.

**Kept logins.** With *Stay logged in on this PC* a player's launcher keeps a login instead of asking for the password at each start. Your server stores only a hash of it, with the PC's name, at most 10 per account. A kept login ends 30 days after its last use (`server_flags = --login-token-days <days>`; `0` turns them off), at the player's *Log out*, with any change of the password, and when you disable or ban the account. **End kept logins** beside an account on the admin page ends all of that account's at once.

**This PC's accounts.** When a player plays on *This PC* without your server running, `Start-Client.exe` runs a server of its own on the same folder's accounts, without passwords (only that PC reaches it; `local_trust = off` in `Start-Client.ini` turns passwords on). Accounts it makes have no password. Your server checks passwords: such an account takes the password of its first login from this PC (one of this PC's own addresses), and a login to it from anywhere else is refused, so nobody else can take it over.

**Account commands.** They work while the server is running. Each one prints its result and exits.

```
Start-Server.exe --create-account <name>               creates an account and prints its password once
Start-Server.exe --reset-password <name>               prints a new password (the server sends no e-mail)
Start-Server.exe --account-status <name>=disabled      also banned, deleted or active
Start-Server.exe --make-invite --invite-uses 5 --invite-days 14 --invite-note "the club"
Start-Server.exe --list-invites
Start-Server.exe --revoke-invite <id>
Start-Server.exe --make-admin <name>                   lets the account use the admin page
Start-Server.exe --remove-admin <name>
```

- A disabled, banned or deleted player can no longer log in. If they are playing, they are taken out of the game within a few seconds.
- A changed or reset password ends the account's game session, and its logins on the website, at once.
- An account with no password at all (one made by a release from before passwords existed) can't log in until you give it one with `--reset-password`. Earlier it took the first password anyone tried, which let anyone claim it.
- An invite code is shown only once. The server keeps only its hash.
- Every change made by a command or on the admin page goes into an audit log, which the admin page shows.

## The website and the admin page

The server runs a small website at `https://<server address>/` (`web_port`, 443 by default). If another web server such as nginx already uses port 443 on the machine, it can serve the website instead: [The website behind nginx](#the-website-behind-nginx).

**Players** use it to:

- register (with an invite code under `invite`);
- change their password, download their data or delete their account. A deletion keeps match history, without the name.

`/status` shows how many players are online and how many matches are running, without names. The game's *Sign up now!* and *Forgot Password?* links lead to the website.

**The admin page**, `https://<server address>/admin`, is for accounts with the admin role (`--make-admin`). There you can:

- search accounts, and disable, ban, reset or delete them;
- give an account a **strike**, take one back, and see its history (below);
- open an account's **inventory**: its skins, wards and Waypoints, grant or take back any skin or ward, refund a
  purchase, add or take Waypoints, and read its ledger (below);
- see the **Store**: every skin and ward with its state and price, as the server read them at its start;
- make, list and revoke invite codes;
- change the sign-up mode while the server runs;
- see the running matches and end one;
- send a message to all players (below);
- read the audit log.

The admin login is limited strictly against password guessing. Sessions end after 30 idle minutes.

**Strikes.** In **Accounts**, search for the player and click **Strikes**. A strike has 1 to 3 points, a reason the
player gets to read, and the match it was about if you like. The points add up: 1 is a warning, 2 a ban for 3 days,
3 or more a ban without an end. The page first shows what the strike will do and does it only when you confirm.

- A 3-day ban ends by itself. The launcher tells a banned player the reason and until when, but only after the right
  password. A warning shows in the game at once if the player is online, and in the launcher until they click OK.
- *Record only* enters a strike that counts but doesn't warn or ban, for one you already dealt with.
- Strikes don't expire. When you take one back, a ban that came from strikes is worked out again from those left.
- A ban or a disabled account you set by hand stays as you set it, whatever strikes do.
- Everything goes into the audit log. Deleting an account deletes its strikes.

**Your rules in the launcher.** Put a `rules.txt` beside `Start-Server.exe`, and players' launchers show a *Rules* button
for your server that opens it. Start from `rules.example.txt`; a change counts at once, without a restart. The format:
[The rules file](reference.md#the-rules-file-rulestxt).

**An account's skins and Waypoints.** In **Accounts**, search for the player and click **Inventory**. The page shows
the account's Waypoints and Destiny and every shaper skin, ward, announcer pack and custom skin of the server, each
with its state (*default*: everyone's; *sold* with its price; *held*: not for sale; *withheld*: nobody's) and whether
the account owns it and why: *owned* (it has one of its own: bought or granted), *owned (default)*, *owned (admin)*,
*owned (free)*, or *not owned*.

- **Give a skin that is not for sale** (a held one: a reward, an admin's test skin): click **Grant** in its row. This
  is the only way a held skin reaches a player; nobody can buy it, and only its owners see it in the Collection.
  **Grant** works for a sold skin too, as a gift. A default or withheld item can't be granted (everyone or nobody
  owns it).
- **Take one back:** **Revoke**. It also ends the player's saved choice of a skin or ward they no longer own, so their
  next shaper select starts on the default. Something the account owns only because it is default, free or the
  account is an admin can't be revoked; the page says why.
- **Refund a purchase:** **Refund** (shown beside a bought skin) takes the skin back and returns what the player paid
  for it at the time, not today's price. Each purchase is refunded once.
- **Add or take Waypoints:** type an amount (`+500`, `-200`) and a reason and click **Adjust**. The balance never goes
  below zero. A player who is logged in sees the new balance when they next return to the main menu.
- **The ledger**, at the bottom of the page, lists every change of the account's Waypoints, Destiny and skins, newest
  first: purchases, the start balance, games' Waypoints, and every grant, revoke, refund and adjustment with its note
  or reason.

Each of these is in the audit log with your name (`item grant`, `item revoke`, `item refund`, `waypoints adjust`).
With the skin economy off every skin and ward of the game is everyone's: then only custom skins can be granted, and
the page says so. **Store** (`/admin/store`) shows every skin and ward with its state, price and where that comes
from (the server's own prices, a line of `store.ini`, `skins_free`), the notes `store.ini` produced at the start, and
the Waypoints income's numbers: check it after editing `store.ini` to see what the server made of it.

**A message to all players.** *Message* (`/admin/notice`) sends one line to every player who is logged into the game
now, for example "Server update at 20:00 UTC, about 10 minutes". Type it, tick *sure* and click *Send*; the page says
how many players got it. Players see it from *System*:

- in the main menu and the lobbies, in the chat's *System* window and as a notification at the bottom right;
- in a match, in the match's chat, and as a notification when they are back in the main menu (within 30 minutes). A
  message sent in the first seconds of a match doesn't reach the match's chat, only the later notification.

Players who log in afterwards don't get it: for a notice that should stay, use the [announcements](#announcements)
file. A message has at most 200 characters and can't contain `<`, `>`, `&` or `~` (the game's chat would read them as
formatting); line breaks become spaces. One message every 10 seconds at most. Each one is in the audit log with your
name and the text.

**The issue tracker** (`issues = on` in `Start-Server.ini`, off by default) adds the pages *Check the rules* at
`https://<server address>/issues`. The server's rules are partly guesses about how the original game played; there
players log in with their game account, read each guess and what to look for, and say whether it looks correct or
wrong in a video of the original game: a note and up to three YouTube links with a time. These pages need a login;
the same list and claims are also public data for your own site (`/api/site/rules`, in the
[reference](reference.md#check-the-rules)), readable by anyone, where a player who hid their name shows as
*Hidden player*. With your own site and `web_pages = off`, `/issues` sends players to your page `/rules` instead,
which builds *Check the rules* from that data. The server stores a link's video id and time only and never contacts YouTube; the pages
show plain links, no embedded videos. A player's claims are part of their data download and are deleted with their
account; mention them in your `privacy.html` if you have one (the default privacy text already does).

With the tracker on, the admin page has two more parts:

- **Issues** (`/admin/issues`): every guess with its status and claims, filtered (open, leaning, disputed, needing
  video proof or any claim, with a verdict, with hidden claims, no longer listed). On an issue you see each claim with
  the account behind it and can hide it (it no longer counts and only its player still sees it) or show it again.
  You close an issue with a verdict and a note that players read on its page: *confirmed* (the guess matches the
  original), *disproven* (it is wrong; a fix is planned) or *closed* (it can't be verified). A closed issue is
  read-only for players until you reopen it.
- **API tokens** (`/admin/tokens`): access for a reviewer, such as an AI assistant that reads the claims and gives
  verdicts through the server's API. Make a token with a name for whoever uses it; it is shown once, so copy it
  then (the server keeps only a fingerprint of it). Revoke it when it is no longer needed or may have leaked. A
  token is also what another program on your server's machine needs to check players' logins and account status
  through the API (for a site of your own where players sign in with their Dawngate login). When you make a token,
  choose what it may use: *issues only* for a reviewer, *accounts only* for a program that checks logins, or both
  (the default). Give each program its own token with only what it needs, and keep it on that machine.

**The review.** A reviewer with a token reads the open issues with their claims and closes those where the evidence
is clear. It can't watch the videos, so it judges by the claims' weights (a note, a video, a video with its time),
by whether several players agree independently, and by the notes and times. Its verdicts take effect at once, like
yours. Every verdict, reopening, hidden claim and token is in the audit log with who did it (a token's verdicts as
`api:<name>`), and you can reopen any issue. Give a token only to a reviewer you trust with closing issues, keep it
out of shared folders and repositories, and use the website's HTTPS address with it. The API's requests are in
the [reference](reference.md#the-issue-trackers-api), the login check under
[checking logins](reference.md#checking-logins).

**Your own pages:** put HTML fragments named `privacy.html`, `terms.html` and `about.html` into `Dawngate-Data\data\site`, and the website shows them. A public server should have a privacy page that says who runs it and what it keeps.

### Your own website

The server can serve a whole site of your own beside its endpoints: a folder of static files (HTML, CSS, scripts,
pictures), for example the output of a static site generator. In `Start-Server.ini`:

```ini
web_site_dir = D:\Sites\dawngate\current
web_pages = off
```

- `web_site_dir` is the folder, relative to `Start-Server.exe`'s folder or a full path. The server answers every
  address its own pages and endpoints leave free from it: `/` is `index.html`, `/news` is the file `news`, else
  `news.html`, else `news/index.html`, and an address without a file gets your `404.html` with the status 404.
- `web_pages = off` turns the server's own pages for players off (`/`, `/signup`, `/password`, `/account/...`,
  `/status`, `/privacy`, `/terms`, `/download`), so your files take those addresses. The game's login screen links to
  `/`, `/signup`, `/password`, `/terms` and `/privacy`: give your site a page at each (and `/download` if you hand out
  a package). `/status.json`, `/api/...`, `/admin` and the package's file
  `/dawngate/download/<file>.zip` stay as they are; with the issue tracker on, `/issues` and `/issues/<id>` redirect to
  your `/rules` and `/rules/?id=<id>` (give your site that page); your folder never answers under `/api`, `/admin`, `/issues`,
  `/status.json` or `/dawngate`.
- **Updating your site without a restart:** the server reads the folder at each request. Keep each version of your
  site in a folder of its own and point `web_site_dir` at a link (`current`) to the one in use; to switch, point the
  link at another folder (on Windows a junction: `mklink /J current site-2`; on Linux `ln -sfn site-2 current`).
- The rules your files get: only GET and HEAD; names starting with a dot (`.git`, `.env`) and anything outside the
  folder are never served. Your pages may load scripts, styles, pictures, fonts, audio and video from your own site only (no inline
  script, nothing from another site: the `Content-Security-Policy` is `default-src 'none'; script-src 'self';
  style-src 'self'; img-src 'self' data:; font-src 'self'; media-src 'self'; connect-src 'self'; form-action 'self';
  frame-ancestors 'none'; base-uri 'none'`). Files under `/assets/` are cached by browsers for a year, so give them a
  new name whenever their content changes (most site generators put a hash into the name); every other file is
  checked with the server at each visit.
- Your pages can read the server's numbers from `/status.json`. The admin page and the issue tracker keep their own
  look.
- A Loadout editor on your site can show the game's own pictures of the Spiritstones, Sparks and sockets: the
  server's setup makes them from your game files (`Dawngate-Data\data\loadoutart\`, about 140 small PNGs, 1.2 MB) and
  serves them under `/api/site/loadoutart/`, and the logged-in player's `loadouts` answer names each one
  ([reference](reference.md#accounts)). A server set up by an older release gets them at its first start after the update,
  when the start's setup builds `content.json` again; until then, and on a server without your game
  files' pictures, the answer has no picture members and the editor draws outlines. The server's log says at each
  start how many it serves (`loadout pictures: 142 of 142 …`).

## Announcements

Write messages into `Dawngate-Data\data\broadcast.txt`, one per line. The server reads the file every 2 seconds and shows the messages to everyone who is logged in. By default they appear in the main menu's scrolling status line and in shaper select.

To choose where a message shows, put `@<number>` in front of the line. Add up the places you want:

- `4`: the main menu's status line and shaper select;
- `2`: a "System" line in the chat, even during a match (for a one-off message to everyone online, the admin page's *Message* is simpler);
- `1`: the chat's notification list.

Lines starting with `#` are comments. Delete the file, or empty it, to take the messages down.

```text
# shown in the main menu
Welcome to our Dawngate server
@6 Server restart at 20:00 UTC
```

After your messages the status line also shows how many players are online, for example "14 players online, 3 in a match" (only in the status line and in shaper select, never in the chat). A player counts from the login on; "in a match" counts the players of the running matches, from the loading screen to the end, and a custom game once it has started. When players log in or out, the number updates at most every 30 seconds, so a burst of logins makes one update. To turn it off, set `online_count = off` in `Start-Server.ini`; `online_count_every` sets how often it may update (for example `1m`).

## Call players

Whoever creates a custom game can press **Call players** in its lobby. Players who may want to join then hear of it:

- players whose launcher waits in the tray and is logged in to your server get a notification;
- players in the chat room that gets the PvP queue's news (*Matchmaking*) get a line, for example "Kara is looking for players: custom game on Anshavar Pass, 4 of 10. Join it from the game browser."

Players in a match, players already in the lobby, and players who blocked the creator hear nothing. The button says how many players it reaches, from 3 up. It works only while others can join: not in a private or full lobby, and not once a draft or the game has started. After a call, the same player and the same internet address wait 10 minutes for the next one. When somebody follows a call, the lobby shows "Kara is on the way".

The messages name the creator, the map, the mod and the seats, but never the lobby's title, which players type freely. Launchers can listen only through the encrypted tunnel.

**The PvP queue** calls by itself: when somebody starts to queue, waiting launchers show who it is, how many wait and when the match starts. That is one call for a queue, at most one every 5 minutes, and none when the match starts in under 45 seconds. Players who are in the queue or in a match, and who blocked that player, hear nothing.

**Nobody is told anything they didn't ask for:** in the launcher both kinds are off until the player switches them on.

To turn all of it off, set `call_players = off` in `Start-Server.ini`.

## Chat rooms

Players find public chat rooms in the chat panel: the speech-bubble icon at the bottom right of the main menu opens the
room list. A double-click on a room (or right-click, *Join Chatroom*) joins it; its chat window then waits as a tab in
the bottom bar, where a click opens it and the X leaves the room. The window lists who is in the room, and every line
reaches everyone in it.

The server's rooms are set in `Start-Server.ini`:

```ini
chat_rooms = General, Looking for group, Matchmaking:queue:open
```

The rooms are separated by commas and listed in this order. A name may be followed by `:<capacity>` (2 to 1000
players, 50 if not given), `:queue` and `:open`, in any order. Into the `:queue` room (at most one) the server posts
the PvP queue's news, who is queuing, how many, when the match starts, and when it started or the queue closed, as
lines from *PvP queue*. Only players in the room see them. Every player joins an `:open` room by itself at each login:
its tab appears in the bottom bar, minimised, and the keyboard stays where it was. A player who closes it stays out
until the next login. So by default every player is in *Matchmaking* and sees the queue's news there; *General* and
*Looking for group* are joined by hand. This needs the game copies that Start-Client sets up (they carry the
`zz_Chat.snap` that does the joining); another copy lists an open room like any other. `chat_rooms = none` turns the
rooms off. Rooms have no passwords, nobody can create rooms in the game, and the rooms start empty with every server
start. A `Start-Server.ini` from before this setting keeps its own line (`…Matchmaking:queue`, no room opens); add
`:open` to the rooms you want opened.

## The Leaderboard

The main menu's Leaderboard ranks the players by a skill rating (Glicko-2, the system chess servers use). Every
account starts at 1500. A game is **rated** when it is a PvP or custom game, it ended with a winner, and both teams had
the same number of human players at its start, at least one each; bots and spectators don't count as players. So a
2 v 2 of players with bots filling the seats is rated, a 1 v 1 with bots too, a 2 v 3 isn't, nor is a game of players
against bots only; practice games never are. After a rated game each player's rating moves against the other team's
players taken together (their average rating), by the team's result: a player who left early keeps it. The Leaderboard
lists the players with at least 10 rated games (`--leaderboard-min-games`), highest rating first, with their rated games
and wins; the arrows compare with the ranking at the end of the day before (UTC). Each game type has its own rating and
its own tab on the screen: Standard (PvP games and custom games with the standard rules), Draft (custom games with the
Draft rules) and Custom (any other rules); a rated game changes only its type's rating, and the minimum holds per tab.
A custom game played with a mod rates only in that mod's own board, under the *Mods* tab ([Mods](#mods)).

The Leaderboard lists only active players: besides their 10 rated games, a player needs 3 rated games in the last 28
days (UTC, today included). Rated games of every type count together, on every tab, so a regular of Standard games stays
listed on the Draft tab too. A player who stops playing drops off the list and is back as soon as they have played
enough again; their rating is never lowered or changed by it. To change the numbers, or to list everyone with 10 rated
games (`0`):

```ini
leaderboard_active_games = 3
leaderboard_active_days = 28
```

The screen's text names 3 games in 28 days whatever these keys say (it is written into the players' game copies by
their setup).

To rank by wins instead, as earlier versions did (every PvP and custom game counts, whatever the teams):

```ini
rating_leaderboard = off
```

The ratings are still kept and updated, so turning it back on shows them at once; the custom lobby's balance button
splits the teams by the rating in both modes. The screen's text ("Rank is based
upon skill rating from balanced PvP and custom games. Must have 10+ rated games and 3+ in the last 28 days.") is written
into the players' game copies by their setup, so it stays the same with `rating_leaderboard = off`. The rule of active
players holds in both modes.

Each player also sees their own rating in the main menu's profile box, above their name ("Rating 1532"), once they
have played as many rated games as the Leaderboard needs (10, `--leaderboard-min-games`); before that, the box shows
none. The Leaderboard shows the same numbers in a Rating column at the right, and a custom game's lobby after each
team player's wins. To show no rating to anyone:

```ini
show_rating = off
```

This changes only what players see: the ratings are kept and updated either way, and the custom lobby's team
balancing uses them either way. The setting takes effect at each player's next login.

The first start of a server with the rating gives every account its rating from the matches the server has stored
(the match history below), replaying them in the order they were played, once; its log says how many matches it
replayed and how many were rated. Games played before the server kept a match history are not in it.

## The match history

The server keeps every finished match in its accounts database (`Dawngate-Data\data\accounts.db`, so a backup keeps
it too): mode, map, winner, length, and for each of the ten seats the player or bot, team, shaper, role, kills, deaths,
assists, creeps, gold, level and the match statistics the match host reports. A match that was cut short without an end
isn't kept. Players read it on the game's home page, newest first; names are the players' current names (a renamed
player shows the new name, a deleted account "Deleted player"), and bots show as "Bot".

By default every player sees everyone's games with the players' names. With

```ini
match_history_names = off
```

each player sees only their own name: everyone's games still show, with the other players' names left blank, and a
list of one player's games only for that player themselves. The game says who is asking and the server has no other
check, so this keeps names off the pages rather than hiding a known player's games.

## Recording matches

The match recorder writes down every match in detail, for studying how matches are played (for example to compare
players with the bots, or to tune the bots). It is off by default. To turn it on, set

```ini
match_record = on
```

in `Start-Server.ini` and start `Start-Server.exe` again. Every match that starts after that gets a file in its
match folder, `Dawngate-Data\logs\hosts\<match>\matchrec_<match>_<start time>.txt`, next to the match host's log.
It holds the map and every seat (team, shaper, role, human or bot, and the player's account number, not the name),
every command each player gave (the bots' too), every player's position and state five times a second (health,
resource, level, gold, alive, dead or recalling, current target, which teams see them) and the match's events
(kills and assists, objectives, purchases, wells, the end). Once a second it also notes the map as a bot sees it:
where each lane's minion wave stands, every tower's and base structure's health, every jungle camp (up or cleared,
its health, when it comes back), the spirit wells, the parasite and the wards.

- **Speed:** the recorder writes in large blocks and costs the match host about 0.03 ms per game tick (a tick has
  33 ms); players don't notice it.
- **Size:** about 350 KB per match minute with ten players, so about 10 MB for a 30-minute match. A file stops
  at 64 MB (about three hours of match); the match itself goes on. Twenty matches a day take about 200 MB a day.
- **How long they stay:** `log_days` deletes the match folders, and the files with them, after 30 days by default.
- **Collecting them:** copy the `matchrec_*.txt` files out of `Dawngate-Data\logs\hosts\` (on Linux the same
  folder in the server's data folder), for example with `robocopy Dawngate-Data\logs\hosts <target> matchrec_*.txt /S`
  on Windows or `rsync -a --include='*/' --include='matchrec_*.txt' --exclude='*' <data folder>/logs/hosts/ <target>/`
  from Linux, and zip them to move them to another PC. The files are plain text and compress to a fraction of
  their size. A file whose last line starts with `X` is complete; one without it is from a match host that
  stopped before the match ended.
- **Privacy:** the files hold account numbers and how each player played. Treat them like the logs; tell your
  players if you record their matches.

## The Halloween decoration

The game ships a Halloween decoration for its map that it never showed: candles, pumpkins, jack-o'-lanterns and a tomb
around the map. To show it in every match on your server, set this in `Start-Server.ini` and start `Start-Server.exe`
again:

```
halloween = on
```

`off` (the default) shows the map as it shipped. The server tells each match whether to show it, so a player who
plays on several servers sees it only on the ones that have it on. It needs the game copies that Start-Client sets up
(they carry `zz_Halloween.snap`, the decoration's list); another copy shows the plain map. The decoration is scenery
only: it doesn't block movement or sight.

## Pausing

Players in a custom or practice game can pause it: with the keyboard's **Pause** key, or the **PAUSE / UNPAUSE**
button of the in-match menu ([Controls](playing.md#controls)). A matchmade game is never paused, and spectators can't
pause. It is on by default; these `Start-Server.ini` lines change it (the values shown are the defaults, and a file
from an earlier release without them gets these):

```
pause = on
pause_per_team = 3
pause_other_after = 60s
pause_max = 5m
pause_countdown = 3
```

`pause = off` turns it off. Each team has `pause_per_team` pauses a match (a player alone in a practice game has no
limit); the team that paused may resume at once, the other team after `pause_other_after`; a pause ends by itself
after `pause_max` (`0` = never), and the game counts `pause_countdown` seconds down before it runs again. A System line
in the chat tells everyone who paused and when the game runs again, and nobody is disconnected for being idle while
the game is paused. The keys are listed in [reference.md](reference.md#start-serverini).

A practice match that one player plays alone also stands still while that player reads a gameplay tip
([Guided experience](playing.md#guided-experience)). That isn't a pause of the player's: it writes no chat line, counts
no pause, and `pause = off` doesn't switch it off. A tip left open holds its match for `pause_max` at most (5 minutes
with `0`), so no match host waits for ever.

## A new player's first practice match

A new account's play screen has **Guided experience (solo)** ticked on its PRACTICE tab: its practice match alone
against bots shows the game's gameplay tips, stands still while a tip is open, has the enemy bots go easier on the
player, and pays the game's first-time loot bag for the first win
([Guided experience](playing.md#guided-experience)). The box unticks itself after the account's first finished match
and stays the player's to tick. There is nothing to set up and no setting for it. The server decides it per account:
a practice group, a custom game and a matchmade game are never guided, whatever a client asks for. Accounts that
played on your server before have the box unticked and can tick it.

The tips were written for The Dawngate. With another `map` (below) some of them point the camera or a ping at places
of The Dawngate, and the tips about the Locus and the cores don't come.

## The map

Every match on your server is played on The Dawngate (`SM_Map_v5`), the game's map. The game also holds a cut
one-lane map, `MM_Map_v3`, shown to players as **Anshavar Pass**, which can be played for testing, unfinished: its navigation, physics, ground and fog are
rebuilt (its four bushes too, as ovals: their real shapes are lost), but its matches still follow The Dawngate's rules where the map has no rules of its own: each base has The
Dawngate's shop zone, shop keepers and healing, a match ends with The Dawngate's end screen (the victory view and the
loot bag), the bots have no jungler (the map has no camps) and all lane, and the map's super
minions don't spawn yet. Instead of spirit wells each team has one gold mine, on an island behind its base that no
shaper can reach: it starts with all 36 workers and pays every player of its team 36 gold a minute from the start,
and it can't be captured or raided. Every player's game and the match
hosts' copy need its files (`game\Data\zz_MM_Map_v3.snap`): `Start-Server.exe` and `Start-Client.exe` make them from
the game's own files at their first start (a few seconds). A match on a map the host copy lacks doesn't start
(the server's log warns about it at the start). Players need a release that makes these files, the one your server
runs: an older game without them would crash when it loads the map.

So your server lets only players it knows have the files into a match on `MM_Map_v3`: those whose `Start-Client.exe`
is your server's own release (it tells the server through the tunnel). Anyone else (an older `Start-Client.exe` let
in by `--allow-any-client`, or a game connected without the tunnel) can't join such a game from the browser, an
invite or a join code, and can't queue when `map = MM_Map_v3`: their game shows *Dawngate is unable to continue.
Please close the client and re-run the launcher. Error Code: 01310004* (as a notification, or a pop-up for the queue),
and the chat gets a *System* line with the reason. A practice or custom game such a player creates is played on
`SM_Map_v5` instead, with a *System* line saying so. The server's log names each refused player and why (`map
check`). Players connecting without the tunnel (`tunnel = off`, or on a LAN without `Start-Client.exe`) can't be
checked; if you know their games have the files, name them in `server_flags`: `--trust-maps all`, or their addresses
and networks (`--trust-maps 192.168.1.20,10.0.0.0/8`).

Two settings in `Start-Server.ini` choose the map:

```
map = SM_Map_v5
custom_maps = MM_Map_v3
```

- `map` is the map of every match: practice, the queue and custom games. `SM_Map_v5`, `MM_Map_v3` and the maps of
  your `maps` folder (below) are accepted, by their name or their tag; another name stops the server at its start.
- `custom_maps` lists the maps a custom game's creator may pick, comma-separated. Players pick in the CREATE GAME
  dialog's map list (The Dawngate or Anshavar Pass), which adds the map's tag to the game's name: `~#mm` for
  `MM_Map_v3`, `~#sm` for `SM_Map_v5` (always allowed, as is `map`); typing the tag at the end of the name does the
  same. The game browser and the lobby's title show such a game as `[Pass] <name>`, and the lobby's map line and the
  browser's Map column say *Anshavar Pass*. The dialog lists
  the maps your server offers (`map` and `custom_maps`) to players whose game has their files: `Start-Client.exe`
  learns them from the server when the player logs in. Without `MM_Map_v3` in either setting players see
  *Map: The Dawngate* only. A pick of a map that isn't offered (a typed tag) is dropped, and that game is played
  on `map`.

### Maps from the maps folder

New maps come as **map packages**: a folder with a `map.json` in it (for example `CM_Ring\map.json`, the test map
*Test Ring*). No map package comes with the release or the project's code; you get one from whoever made it. The
release has a `maps` folder beside `Start-Server.exe`; it comes empty, with only a `README.txt`. To offer a map:

1. Copy its package folder into `maps`.
2. Name the map in `Start-Server.ini`: `map = CM_Ring` (every match) or `custom_maps = CM_Ring` (custom games may
   pick it, by the dialog's list or the tag in the package, `~#ring` for Test Ring), then start `Start-Server.exe`
   again.

At its start the setup builds each package's files into the match hosts' copy (`game\Data\zz_<name>.snap`, about
a second per map, from the game's own files), and the server offers the maps of the folder by their names and tags.
A package that can't be built is left out with a line in the setup's output saying why. Every player who plays the
map needs the same package in the `maps` folder beside their `Start-Client.exe`: their setup builds the files into
their game, and the CREATE GAME dialog lists the map. The browser and the lobby's title show the map's prefix
(`[Ring] <name>`).

**Handing your maps to the players.** You don't have to send the packages around: the server hands them out. When a
player logs in and their game lacks a map your server offers (by `map` or `custom_maps`), or has another version of
it, their `Start-Client.exe` downloads the package from your server through the tunnel, checks it and puts it into
the `maps` folder beside it; their next start of `Start-Client.exe` builds it into their game, as for a package
copied by hand. A returning player's `Start-Client.exe` also asks the server they played on last when it starts,
before the game, and builds what it downloaded into their game right away (as for skins, *What players get, and
when* under *Custom skins*): after you add or change a map, they need no extra restart. Only these maps are handed out, read from your `maps` folder; nothing else of the server is reachable
this way. Each player's `Start-Client.exe` builds the package against their own game and keeps it only when the
result is exactly your version (the fingerprint in your start-up log), so a package that doesn't build, or builds to
something else, never reaches their game. The start-up log lists what is handed out (`map delivery: hands out …`)
and each download (`GET /dawngate/mappkg/<tag>`). At most four downloads run at a time; a fifth player gets theirs at
their next login. A package bigger than 512 MB isn't handed out (`--serve-maps-max-mb` in `server_flags` changes
that). `serve_maps = off` in `Start-Server.ini` turns this off; players then copy the packages by hand. A package
holds the map's `map.json` and the pictures it names, nothing of the game: each player's game makes the map's files
from its own. When you change a package, restart `Start-Server.exe`: players then get the new version at their next
start of `Start-Client.exe` (or their next login, when your server isn't the one they played on last).

**Who may play a map from the maps folder.** When a player logs in, `Start-Client.exe` tells the server which maps
the player's game has, with a fingerprint of each map's built file (its SHA-256). The server compares it with the
file in its match hosts' copy and lets the player into a game on that map only when both are the same. A player
whose game doesn't have the map, or has another version of it (a changed package, or an older copy of it), can't
join a game on it or queue for it, and a practice or custom game they create is played on The Dawngate instead; a
*System* line tells them which and that the fix is your version of the package in their `maps` folder (which their
`Start-Client.exe` downloads when your server hands the map out, above). The server
also tells `Start-Client.exe` its fingerprint of each map it offers, so a player's CREATE GAME dialog doesn't list a
map their game has in another version (with a server of an older release it still does). So when you
change a package, give every player the new one. The start-up log lists each map's fingerprint (`map check by
version`), and each refusal names the player's and yours. Players connecting without the tunnel can't report their
maps; they are checked as for Anshavar Pass (`--trust-maps`). The lobby's map line and the browser's Map column
name each map whose package the player has (its `display` name); a map the player lacks has an empty Map column.

### Mods

A mod changes how a custom game plays on top of its map: the match rules, how abilities rank up, the shapers' health
and other numbers, the ability tables that follow new ranks, and the maps it may be played on. A custom game's creator
picks at most one mod beside the map. A mod is a folder in the `mods` folder beside `Start-Server.exe` (for example
`mods\my_mod`, with its `mod.json`); it holds only settings and its maker's own maps, no program and no game files. Its
format is described in [mod-packages.md](development/mod-packages.md).

```ini
custom_mods = my_mod
```

- `custom_mods` lists the mods a custom game's creator may pick (their folders' names, comma-separated, or `all`;
  empty: none, the default). `Start-Server.exe` passes the `mods` folder to the server when there is one.
- **The setup builds every mod of the folder** into the match hosts' copy of the game at each start. Its window's
  `host mods` line names each mod built, with its version (`1 mod(s): my_mod (…)`). A mod that breaks a rule of the format, or whose
  build fails on the game's files, is left out with a `[skipped] host mods` line that names it and the first rule it
  breaks; the others are built all the same. A copy holds at most 16 mods.
- **The server's start-up log** lists the mods it offers: `mods folder …: my_mod "My Mod" (version 1a2b3c4d, maps
  SM_Map_v5, custom games); custom games may pick my_mod (--custom-mods)`. It names each mod it leaves out with a
  `WARNING` line: a mod that fails a check (with its first failed rule), a mod none of whose maps the server offers, a
  mod whose own map has the name or tag of one of your maps or of another mod's map, and an id in `custom_mods` that
  the folder doesn't offer. A mod the match hosts' copy has no build of has the line `mod my_mod: no host copy version
  …`: the create dialog lists it to nobody, and no game plays it until a start of `Start-Server.exe` has built it.
- A mod is offered on the maps that its `maps` allows: The Dawngate, the maps of `map` and `custom_maps`, and its own
  maps. On each, its rules are merged with the map's own (each rule the mod sets wins); a map on which the merged rules
  fail a check is left out of that mod's maps, with a line in the log.
- **What players see.** The CREATE GAME dialog gets a *Mod:* list under the map, with *None* and the mods the player's
  game holds in your server's version; a mod the picked map doesn't allow is greyed. The game browser shows the mod's
  title in front of the game's name (`[My Mod] Friday`), the lobby's rules show *Mod: My Mod* and its description, and
  early in the match the chat prints the mod's text as *System* lines. The match history, the website and the Discord
  result name the mod.
- When the creator's game can't play the mod (it lacks it, has another version of it, lacks the game update a mod with
  a levelling block needs, or didn't say which mods it has), or the map isn't one the mod allows, the game is created
  without the mod. A *System* line tells the creator why and what to do, and the lobby shows *Mod: none* with the same
  text. A player whose game doesn't hold the mod can't join a game with it; a *System* line names the mod and says
  what to do. The log has a `mod check` line for each.
- A player's game holds a mod only when it tells the server which mods it has, at your server's version: their
  `Start-Client.exe` does that at each login. A game that doesn't say holds none.
- Players connecting without the tunnel hold every mod you have built only when `--trust-maps` names their address
  (meant for testing); the others hold none.
- **A mod can bring its own maps** (map packages in its `maps` folder, for example `mods\my_mod\maps\My_Map`). Such a
  map is played only with its mod: it isn't one of the server's maps (`map` and `custom_maps` can't name it), and a
  game without the mod never gets it. In the create dialog, picking the mod adds its maps to the map list; a mod
  whose `maps` is `"own"` leaves only its own maps there. The map travels in the mod: it is built into the game copies
  with the mod, the mod's version covers it, and a player who holds the mod holds its maps. It needs no slot of its
  own in a game copy; the limits are the mod's (64 maps and variants, 64 MB of built files). A map whose name or tag is
  already one of your server's maps, or another mod's, keeps its mod from being offered, and the start-up log names
  the map. The browser, the lobby, the history and the website show the map's own name.
- **Players get your mods by themselves.** Each mod that a custom game may pick and that is built into your server's
  game copy is handed to the players' `Start-Client.exe` through the tunnel, before their game starts: in the launcher
  they see it under *Mods* with a switch. Their PC builds it from their own game files and keeps it only when the
  build gives your server's version, so nothing of the game is sent. The start-up log says `mod delivery: hands out
  my_mod (…)`. A mod whose folder holds anything a mod may not (any other file, or a bundled skin with a whole
  texture: pack it with `skinc pack`) is not handed out, with a `WARNING: mod delivery: my_mod isn't handed out: …`
  line. The server reads every mod's folder at its start: if you change a mod's folder, restart `Start-Server.exe`,
  which builds it again; players then get the new version at their next login or start. There is no setting to turn
  mod delivery off.
- **Host machines** use the `mods` folder beside their own `Start-Server.exe`: copy it from the main server, as the
  maps and skins folders. They never download it. A host machine tells the main server which mods its game copy holds,
  and a game with a mod goes only to a machine that holds it in your server's version.
- **Each mod has its own rating and its own board on the Leaderboard.** A custom game played with a mod is rated
  only there, by the same rule as any custom game (a winner, the same number of human players on both teams, the
  lobby's *Rated*, never with a kill race, a Binding race or a time limit); it never changes the Standard, Draft or
  Custom rating. Bots filling the open seats don't count as players, as in any custom game. The lobby's *Rated: My Mod*
  and the match's *System* line follow the same rule: *Mod: My Mod* when the game counts there once it has a winner,
  *Mod: My Mod (Unrated)* when it won't (for example with more players on one team). The Leaderboard gets a *Mods* tab once one of your offered mods has a rated game; the website's
  leaderboard data lists the same boards. A new version of a mod keeps its ratings. After changing a mod's balance you
  can clear its board, once per version of the mod, with `server_flags = --reset-mod-rating my_mod` (several ids
  comma-separated). The log says how many players lost their rating in it; the flag may stay, a later start at the same
  version clears nothing. Back up the database first ([Backups](#backups)).
- **Testing:** `server_flags = --test-mod my_mod` plays every custom and practice game with that mod, as far as its map
  and the creator's game allow; the mod must be built into the match hosts' copy, or the server doesn't start.

## The skin economy

Players earn **Waypoints** by playing and buy shaper skins and ward skins with them in the game's Collection. It is
on by default (`economy = on` in `Start-Server.ini`, also when the key is missing). Every account plays every shaper;
only skins and wards are bought, never with money.

**What a new account owns:** every shaper with its own look, The Lantern (the default ward) and every announcer pack,
plus 100 Waypoints (`start_waypoints`). Every other shaper skin and ward is bought; custom skins follow your
choice (below). **Admins** own every skin and ward.

**Accounts made before an update** keep what they owned: an account made while earlier releases gave every new
account every skin still has all of them. Only accounts made from now on start with the defaults, unless you reset
the older ones ([Resetting older accounts](#resetting-older-accounts)).

### Waypoints from games

Every finished game pays its players, decided by the server alone (the match host's report can't raise it):

```
(2.5 x the match's minutes, at most 45 minutes  +  25 for a win  +  60 for the first win of the day, UTC)
x 0.5 for a game without players on both teams, or one that doesn't count for the Leaderboard
rounded down
```

The half rate covers practice, a game whose teams are filled with bots, an unrated game, and games with match rules
or a map's or the lobby's own win condition. A game shorter than 10 minutes pays nothing, and a player who left
before the end gets nothing. For example, a 25-minute game against other players pays 62 Waypoints lost, 87 won and
147 for the day's first win; the same game against bots pays 31 lost and 43 won. With the first prices, about ten
games buy a shaper skin.

The numbers are keys in `Start-Server.ini`, empty for the defaults: `waypoints_per_minute` (2.5),
`waypoints_minutes_cap` (45), `waypoints_win` (25), `waypoints_first_win` (60), `waypoints_practice_factor` (0.5),
`waypoints_min_minutes` (10) and `waypoints_daily_cap` (0: no cap; otherwise the most Waypoints one account gets
from games in a UTC day). The server's start-up log has a line with the numbers in force (`Waypoints from games:
2.5 a minute up to 45 minutes, …`), and each paid game a line per player (`account 7: game 12 Waypoints: 87 (25.0
minutes paid, won, k 1; match 87)`). Back in the main menu, players get a message for each source: the match, the
first win of the day, the new-player bonus.

### New players

With `new_player_games` in `Start-Server.ini` above 0 (`5` is a good number; `0`, the default, switches it off), an
account that has played fewer full matches than that is **new**. A full match has ten players and no bots, and the
player stayed to the end; matches from before you set the key count too. In a custom game's lobby everyone sees a
sprout beside a new player's name, and the others agree not to target them on purpose before the game starts. A new
player can hide the sprout for that lobby.

A full match with a new player who showed the sprout and stayed to the end pays everyone a bonus:
`waypoints_new_player` times the match's own Waypoints (`1`, the default, doubles them; `0` gives none). The line of
a paid game then names it: `account 7: game 12 Waypoints: 174 (25.0 minutes paid, won, k 1; match 87, new-player
bonus 87)`.

### Ward skins in the loot bag

A game that pays a player Waypoints also has a small chance to put a **ward skin** into that player's loot bag: one
the store sells that the player doesn't own yet, picked at random. The chance is `skin_drop_chance` in
`Start-Server.ini` (empty: 0.02, one game in 50 against players), times `waypoints_practice_factor` in the games that
pay at the half rate (one in 100 in practice); `0` switches it off. At most one per game and player; never a ward
that is everyone's, held or already owned, so a player who owns every sold ward gets none. The ward comes as an
extra item of the bag, is the player's at once, and shows in the Collection when they are back in the menus.
**Shaper skins don't drop** (shipped or custom): the game's loot screen has no way to show one. Each drop has a line
in the server's log (`account 7: game 12 skin drop: wardskin_east "Eastern Harmony" (0x110229ba), one of 21 (chance
0.02 x k 1 = 0.02)`) and a row in the account's ledger on the admin page.

### Prices and store.ini

Without a store file a shaper skin costs 750 Waypoints and a ward 400. The wards the game hid unless owned (The
Waystone and the other promotional ones) are **held**: not for sale, owned only by admins and the accounts they were
granted to. To change that, put a `store.ini` beside `Start-Server.exe`; it is read at every start:

```
# the price of every shaper skin and ward without a line of its own
price.shaper_skin = 900
price.ward = 400
# custom skins without a line of their own: held (the default), default or a price
custom = held
# single skins and wards, by name or English title: a price, held or default
Forgefire Desecrator = 1500
Carrot Festival Dibs = 400
Sea Wolf Fenmore = held
Eastern Harmony = default
The Waystone = 600
[custom]
# a custom skin by its name
kindra_example = 900
```

This sells Forgefire Desecrator for 1500 and Carrot Festival Dibs for 400, takes Sea Wolf Fenmore off sale (held),
makes the ward Eastern Harmony everyone's (`default`), puts The Waystone on sale, and sells the custom skin
`kindra_example` for 900. The start-up output says what it uses: `skin economy: on: shaper skins and wards are
bought with Waypoints earned by playing; prices and states from …\store.ini`, and the log counts what is sold, held
and free. A line the server can't read stops the start with the file's name and line, before the setup; so does a
name above `[custom]` that is no skin or ward of the game. A line under `[custom]` for a skin your server doesn't
offer (its package left out, for example) is only a note in the log. Every rule is in
[reference.md](reference.md#the-store-file-storeini).

**Held skins** are for admin-only test skins and for rewards you hand out yourself: nobody can buy them, an admin
grants them, and a player who doesn't own one never sees it in the store. **Custom skins** are held until you give
them a price (a `[custom]` line, or `custom = <price>` for all of them) or make them everyone's (`default`, or
`skins_free`); see [Who owns a skin](#who-owns-a-skin).

### What players see

Players buy in the Collection: a skin or ward they don't own shows a lock, its details show the price, and *Buy* with
Waypoints unlocks it at once. The locks and the Buy button need a game set up by this release's `Start-Client.exe`, which
patches the player's game copy for them. In shaper select a player is offered only the skins and wards they own,
whatever their game shows, so nothing can be used without buying it.

### Resetting older accounts

Accounts made before the economy keep every skin and ward until you switch the reset on, so everyone can start
equal. With `economy_reset = on` in `Start-Server.ini` (it needs `economy = on`; otherwise the server doesn't
start), each such account is reset **once, at its next login**:

- its shaper skins and wards that aren't everyone's are taken away, also the held promotional wards; custom skins an
  admin granted stay, and so do shapers, Spiritstones, Sparks, perk pages, avatars, announcer packs and Destiny;
- a saved skin or ward choice falls back to the default;
- it gets a Waypoints gift on top of the balance it has: `economy_reset_gift` (1500) plus
  `economy_reset_gift_per_game` (30) for each game it finished in the match history, practice games included, at
  most `economy_reset_gift_games_cap` (3000) for the games. An account with 40 finished games and 200 Waypoints ends
  with 200 + 1500 + 1200 = 2900.

Accounts made while the economy is on are never reset, and nothing runs over all accounts at once: an account that
never logs in again keeps its skins until it comes back, and is reset then. An admin is reset like anyone and still owns every skin and ward as an admin.

1. **Back up the database first** ([Backups](#backups)): the reset can't be switched back for an account.
2. Set `economy_reset = on` (and the gift keys, if you want other numbers) and start the server. Its log says
   `economy reset: ON: …` with the gift, and each reset account gets one line:
   `account 7: economy reset: 31 skins and wards removed (…); saved choices dropped: …; Waypoints 200 + gift 2700 (40 finished games) = 2900`.
3. To check one account afterwards, open it on the admin page (**Accounts**, search the login name): it owns only
   the default skins and wards plus what it bought or was granted, and its balance includes the gift. Its record of
   Waypoints and items has a `reset` line for each removed item and one for the gift, so you can **Grant** a single
   item back.

Switching it off again (`economy_reset = off`) stops further resets but doesn't undo those already done.

### Switching it off

`economy = off` in `Start-Server.ini` makes every skin and ward everyone's again (as earlier releases did), pays no
Waypoints for games and gives new accounts 1000 Waypoints; a `store.ini` is then still checked, but not used.
`server_flags` can override any of these keys (`--economy`, `--waypoints-…`, `--start-pc`, `--store-file`,
`--economy-reset…`).

## Custom skins

A custom skin is a new look for a shaper that your server offers in shaper select beside the game's own skins:
other colours, painted patterns, extra pieces on the model, other colours for its ability effects, and its own name,
description and card. No custom skin comes with the release or the project's code. **Making your server's skins and
checking their quality is your own job as its operator.** The server checks each skin for what could break a game
(the files, their sizes, that it builds from the game's own files); it can't tell whether a skin looks good. Play
every new skin in a match on your own PC before you offer it to players.

### What a skin is

A skin comes as a **skin package**: a folder named `<shaper>_<skin>`, for example `kindra_example` (lower-case
letters, digits and `_`, beginning with the shaper's name). It holds only its maker's own work; everything else comes
from the game's own files, which each machine's setup builds the skin from. So a package holds no picture or model
of the game, and the same package gives the same skin on every machine. An **empty folder** is already a skin: a copy
of the shaper's base skin under its own name (*Kindra (kindra_example)*). Each file in it changes one thing:

- `skin.json`: its name in the Collection, the label on its card, its description and colour shifts;
- `<texture>.png`: one of the shaper's textures drawn over (named as the game names it; `diffuse.png` is the body);
- `paint\`: painted patterns; `parts\`: extra pieces (`.glb` models); `effects.json` and `effects\`: other colours
  for the ability effects;
- `card.png`: the card shown in shaper select and the Collection.

Every file kind, rule and limit, and which shapers can take a skin, are in [the skin package
format](development/skin-packages.md). A skin keeps its shaper's portrait, minimap icon and sounds.

### Adding a skin

The release has a `skins` folder beside `Start-Server.exe`; it comes empty, with only a `README.txt`.

1. Copy the package folder into `skins` (for example `skins\kindra_example\`).
2. Start `Start-Server.exe` again.

At every start the setup checks each package of the folder and builds it from the game's own files into the match
hosts' copy (`Dawngate-Data\host`). Its output has a line per copy, for example `host skins 1 custom skin(s):
kindra_example 1a2b3c4d5e6f7a8b` (the name and the first digits of the skin's version). A package that
breaks a rule or doesn't build is left out with a `[skipped]` line that names the rule
([troubleshooting.md](troubleshooting.md#custom-skins)); the others are offered all the same. Then the server says
what it offers: `custom skins: 1 offered (kindra_example); owned by admins and the accounts an admin granted them
(the website's admin page)`.

**Which packages:** `custom_skins` in `Start-Server.ini` decides.

```
custom_skins = on
```

- `on` (the default) offers every package of the `skins` folder.
- `off` offers none: the setup takes the skins out of the game copies again.
- A list of names, comma-separated (`custom_skins = kindra_example, fenmore_example`), offers only those packages,
  in that order. A name without a package and a package the list doesn't name are left out with a line saying so.

**Five skins a shaper.** Shaper select's skin page shows five cards and can't turn its page, so a shaper has at most
five skins in all, its own included. Kindra has three, so two custom Kindra skins fit; Petrus has four, so one fits;
Freia has five, so none ([the shapers' table](development/skin-packages.md#the-shapers)). The custom skins past
that are left out whole, in the order of your `custom_skins` list (with `on`, by name), each with a line such as
`[skipped] host skins kindra_example: left out by the five-skin limit: Kindra shows at most 5 skins and has 3 of
its own: 2 custom skin(s) fit, this is number 3 in the set's order`. List the skins you want first in
`custom_skins` to choose which ones stay.

### Who owns a skin

A player sees a custom skin's card on the skin page only for a skin their account owns. An account owns one when:

- it bought it: with the [skin economy](#the-skin-economy) on, a custom skin is for sale only when `store.ini` gives
  it a price (a `[custom]` line with its name, or `custom = <price>` for every custom skin without a line of its
  own); otherwise it is **held**, so nobody buys it;
- an admin granted it to the account on the admin page (below);
- the account is an admin (`--make-admin <name>`): admins own every custom skin, which is handy for trying them;
- it is everyone's: `skins_free` in `Start-Server.ini` lists such skins by name, comma-separated, or says `all`
  (empty, the default: none), whatever `store.ini` says; `default` in `store.ini` does the same for one skin, and
  `economy = off` makes the game's own skins and wards everyone's, but not the custom ones.

New accounts own no custom skin unless it is everyone's. **Granting a skin:**

1. Log in to the admin page, `https://<server address>/admin`, and open **Accounts**.
2. Search for the player's login name.
3. With custom skins on the server, the table has a column **Custom skins**: each of your skins with *granted* or
   *not granted* and a button. Click **Grant**. **Revoke** takes it away again; a revoke also ends the player's
   saved choice of that skin, so their next match starts on another one.

A change counts from the player's next shaper select. Each grant and revoke is in the audit log (`skin grant`,
`skin revoke`) with your name. A skin that is free for everyone shows *(free for everyone)*: a revoke doesn't take
it away while it stays free. An account's **Inventory** page ([the admin page](#the-website-and-the-admin-page))
grants, revokes and refunds custom skins as well as the game's own.

On **This PC** (a player's own server inside `Start-Client.exe`, with `local_trust` on, the default) every custom
skin is that player's: there is nobody else to own it, and a skin's maker can try it there without Waypoints. The
game's own skins and wards are bought there with Waypoints as on any server with the economy on.

### What players get, and when

Players don't need to fetch the skins themselves: the server hands them out. Their `Start-Client.exe` asks your
server for its skin list through the tunnel, downloads each skin their game lacks or has in another version, checks
it against their own game files with the same rules and keeps it only when it builds to exactly your version. With the
launcher that happens when the player presses **Play**, for every skin they haven't switched off, so they need no
restart. A player without the launcher gets them at two moments:

- **When it starts**, before the game: a returning player's `Start-Client.exe` asks the server they played on last
  (the one the login screen preselects), installs what it downloaded and then starts the game. After you add or
  change a skin and restart your server, a returning player has it in their next game with **no extra restart**, and
  the game says nothing about it.
  It asks only a server whose key the player has already confirmed, of the same version, and waits at most 90
  seconds; when your server doesn't answer, the game simply starts.
- **When a player logs in.** This covers a player's first visit, a server other than the last one, and a start whose
  early fetch was skipped or failed. The game takes new files only when it starts, so a skin downloaded at the login
  is installed at the player's next start of `Start-Client.exe`: **one restart**. Its window tells them so, and so
  does the game: right after the login a *System* line in the chat and a notification in the main menu say which
  skins and maps their game lacks and to restart `Start-Client.exe`, which installs what it downloaded (or, when you
  don't hand them out, to copy them into the `skins` and `maps` folders). Names that don't fit the notification's
  small box become counts (*Your game lacks 2 custom skins.*). A custom skin the player neither owns nor can buy
  (a held skin, for example) is only counted, never named: *Your game lacks 2 of this server's custom skins. Close
  the game and restart Start-Client.exe to install them.* A player who turned skin downloads off
  (`skin_download = off`: their game holds no server's skins) is told nothing about skins, only about maps; the log
  line then says `skins not told (its Start-Client says skin downloads are off): lacks …`. The notice comes only to
  a player who plays through `Start-Client.exe` (not on This PC), and the log has a line for it:

```
login notice for 2000000002 "alex": lacks kindra_example: its copy has no kindra_example (its Start-Client's tunnel hello names none) (handed out: yes); told "Your game lacks the custom skin Kindra Example. Close the game and restart Start-Client.exe to install it."
```

- The start-up log lists what is handed out: `skin delivery: hands out kindra_example (3.4 KB, package 1a2b3c4d,
  version 0123456789abcdef) to the players' Start-Clients (through the tunnel; packed and checked against the host
  copy's game files)`. A skin that isn't handed out has a `WARNING: skin delivery: kindra_example isn't handed
  out: …` line saying why.
- A drawn-over texture travels as its difference to the player's own texture, so nothing of the game's pictures
  leaves your server. Only the skins you offer are handed out, read from your `skins` folder.
- At most four skin downloads run at a time (apart from the maps' four); a player beyond that gets theirs at the
  next login. A package bigger than 64 MB isn't handed out (`--serve-skins-max-mb` in `server_flags` sets a lower
  cap).
- `serve_skins = off` in `Start-Server.ini` turns this off; players then copy the packages into the `skins` folder
  beside their `Start-Client.exe` by hand, and its next start builds them in.

### When a player's game lacks a skin

A game that draws a skin whose files it doesn't have could break, so the server makes sure no player's game is ever
asked to: **a player plays a custom skin only when their own game holds it in your version, and every game that lacks
it shows that shaper's default skin instead.** A player whose game lacks a skin (they haven't restarted since the
download, or play with `skin_download = off`) gets no card for it on their skin page, and their saved choice of it
starts them on the default skin this game while it stays saved on their account for the next one; everyone else in
the game still gets the skin they own and their game holds. Wherever someone plays the skin, the player who lacks it
sees the shaper's default look, effects and name on that unit; nothing else changes, and nobody is told. Spectators
and players who join a running game, or come back to one from another PC, are treated the same way: each game sees
only what it holds. The player who lacks the skin was told at their login (*What players get, and when* above). Bots
don't count. The log says it once per game, skin and player, followed by a count:

```
skin fallback: game 12: kindra_example ("Kindra Example") offered to 2000000001 "robin"; shown as the default to player 2000000002 "alex" (lack it: "alex": its copy has no kindra_example (its Start-Client's tunnel hello names none))
the skin fallback so far: 1 game(s) with a client shown a default, 0 game(s) with a skin withheld from everyone (0 for a host machine), 0 join(s) refused
```

and once per player's connection to the match, what their game holds (`match 3: verifyHello: … (player 2000000002,
its tunnel session's login): holds none; lacks kindra_example: …`). The match host's log shows how many messages it
changed for such a player (`stats skin fallback: …`).

The start-up log has the guard's own line (`skin guard: a custom skin enters a player's lists when its own client holds
the server's version; a client that lacks it is shown the shaper's default skin …; by version: kindra_example
0123456789abcdef …`). What to tell a player who never sees a skin they own: close the game and start
`Start-Client.exe` again, so that it installs the skins it downloaded.

**When the skin is offered to nobody in a game.** Showing the default needs two things: your match hosts must be of
this release, and your host copy must hold the skin's table of default parts, which its setup writes beside the
skins (a host copy set up by an older release gets it at its next setup; the start-up log names the skins it has
one for, `skin fallback table: kindra_example 33 pairs (…)`). Without them the server falls back to the stricter rule:
a skin that one player's or spectator's game lacks is offered to nobody in that game (the log says
`skin fallback: game 12: kindra_example ("Kindra Example") withheld from everyone in it: player 2000000002 "alex" lacks
it: …; and …`, naming which of the two was missing), and once such a game has started, a player whose game lacks one
of its skins can't join or spectate it: their game shows *Dawngate is unable to continue … Error Code: 01310004*, and
the chat a *System* line such as *You can't join "Custom 1": it uses the custom skin Kindra Example, and your copy of
Dawngate doesn't have it in this server's version. …* (the log has a `joinGame: … refused: … (skin guard)` line).

**Players connecting without the tunnel** (`tunnel = off`) can't tell the server what their game holds and count as
having no custom skin: they are shown the default for every one, and never get one in their own list. If you know
their games have your skins, name them in `server_flags`: `--trust-skins all`, or their addresses and networks
(`--trust-skins 192.168.1.20,10.0.0.0/8`).

**Host machines.** A host machine builds the custom skins of its own `skins` folder into its match hosts' copy
(it never downloads them from the main server), and each time it connects to the main server it says which skins it
holds, with their versions. A game that may run on a host machine offers a custom skin only when that machine holds it
in the main server's version, skin by skin: a practice group, solo practice or queue game counts every host machine it
may still land on (those of the region it is wanted in and of the main server's region), a custom game the machine its
match runs on. Otherwise nobody in that game gets that skin's card, whatever the players' games hold; games that run
only on the main server are not affected. How to give a host machine your skins: [Setting up a host
machine](#setting-up-a-host-machine). The log says it once per game and skin: `skin guard: game 12: kindra_example
("Kindra Example") withheld from everyone in it: it may run on the host machine na1, and its copy has no kindra_example
(its registration names none)` (or `its copy's kindra_example is …, not this server's version …`).

### Changing or removing a skin

- **To change a skin**, change its package and start `Start-Server.exe` again: its version changes (the start-up log
  shows the new one). With host machines, copy the folder to them again and restart them too. Each player's `Start-Client.exe` downloads the new version at their next login and installs it
  at their next start. Until then their game holds the old version, which counts as lacking the skin: they can't play
  it, and their game shows the shaper's default skin wherever someone else plays it.
- **To remove a skin**, delete its folder from `skins` (or leave it out of `custom_skins`) and start `Start-Server.exe`
  again. It is no longer offered, and grants and purchases of it stay on the accounts unused; they count again if you
  add the skin back. Players' games drop it at their next start after
  their next login, as long as your server still offers some skin (a server that offers none leaves the players'
  games as they are, which does no harm there). A downloaded package stays in the player's `skins` folder; they may
  delete it.
- A player's game holds the skins of the last server they logged in to that offers skins, plus their own; switching
  to a server with other skins costs them one restart, as for maps.

**On Linux** the folder is `skins/` beside `start-server` (the Linux archive has it, with its `README.txt`), and the
keys are the same.

## Custom games' starting rules

A new custom game's lobby starts on the standard rules unless you or its map choose others; its creator can change
them in the lobby as always (**CHANGE** under **MATCH RULES**).

**Your own presets.** Name sets of rules in a file in `Dawngate-Data\data`, for example `presets.txt`, one a line:

```
# id | Name | rules
brawl     | Bind Brawl | pick=random,shop=onDeath,victory=bind1
meleeOnly | Melee      | shaperPool=melee
```

and name the file in `Start-Server.ini`: `rule_presets = presets.txt`. The id is 1 to 24 letters, digits, `-` and
`_`, starting with a letter; the name at most 24 characters, shown in the game browser. The rules are
`category=option` pairs separated by commas; a category left out keeps its standard option:

| Category | Options (the first is the standard one) |
|---|---|
| `pick` | `blind`, `random` (All Random), `draft`, `army` (Army Pick), `clone` (Clone Pick) |
| `shaperPool` | `all`, `melee`, `ranged`, `tank`, `bruiser`, `carry`, `mage`, `support` |
| `shop` | `normal`, `onDeath` (Shop on Death) |
| `itemPool` | `all`, `noLegendary`, `basics`, `lightning` |
| `victory` | `guardian`, `race10`, `race20`, `race30`, `time15`, `race20time20`, `bind1`, `bind3` (the lobby's Win condition) |

A game whose rules are exactly one of your presets shows in the browser as `[Bind Brawl] <name>`; the lobby's rules
show it as Custom with its choices (the lobby itself offers Standard, Draft and Custom). The server reads the file at
its start and logs the presets it took (`lobby presets …`); a line it can't use is left out with the reason
(`WARNING: lobby presets …: line 3: …`): a line that isn't `id | Name | rules`, an unknown option, an id of a built-in
preset (`standard`, `draft`, `aram`, `allRandom`) or one used before, or the same rules as an earlier preset. The
server starts either way.

**The lobby's start.** `default_rules = brawl` (or a built-in id such as `draft`) starts every custom game's lobby
with that preset. A map can suggest its own start (its maker sets it in the map editor's **Map > Rules...**, under
*Lobby setup (suggested)*): a game on that map starts with the map's suggestion instead. A suggestion may name a
preset by its id; a server without that preset starts such lobbies as it starts the others (the log says so at the
start). Neither applies when the rules can't be played in that game: a shaper pool too small for the bots that fill
the seats, an option the game's match host can't play. The lobby then starts on the next choice (the map's suggestion, then `default_rules`, then Standard), and the log names the reason (`the map's
suggested lobby setup "…" isn't used: …`). Each game's start is logged (`the lobby starts with …`).

**A player's last settings.** When a custom game starts, the server keeps its rules and its Rated or Unrated for the
player who created it (in the account, so it follows them to any PC and across restarts; no setting of yours). That
player's next custom game opens with them: after a map's suggestion, before `default_rules` (which is then for players
who have nothing kept yet). A kept setting that can't be played in the new game goes back to its standard option
alone, logged (`the settings of its creator's last custom game … isn't used: …; the default instead`); the start is
logged as `the lobby starts with the settings of its creator's last custom game: …`, and the kept values as
`its settings kept for its creator's next custom game (account …): {…}`. The bots aren't kept (the create dialog's
checkbox decides them).

## Discord channel posts

The server can post to channels of your Discord server through webhooks. Nothing is posted until you set a webhook address in `Start-Server.ini`.

**To make a webhook** (you need the *Manage Webhooks* permission on the Discord server): in Discord open *Server Settings*, *Integrations*, *Webhooks*, click *New Webhook*, give it a name (for example *Dawngate*) and choose the channel, then *Copy Webhook URL*. Paste the address into `Start-Server.ini` and start `Start-Server.exe` again:

```ini
discord_webhook_server = https://discord.com/api/webhooks/1234567890/AbCdEf...
```

- **Keep the address secret.** Whoever has it can post to the channel. The server never writes it into its logs; it names a webhook only by the last digits of its id (`webhook id …7890`). If it leaks, delete the webhook in Discord and make a new one.

**The live message** goes to `discord_webhook_board` only. It is one message that always shows what is being played:

- how many players are online and in a match;
- who waits in the PvP queue, and when the match starts;
- the open custom games: the creator, the map, the mod, the seats, and whether a password is needed. A lobby's title is never shown, since players type it freely;
- the running matches with their map and mod, the number of players and bots, and since when they run. Practice matches are only counted.

The server edits this one message, at most every 10 seconds, so **it notifies nobody**, and the times count by themselves in each reader's Discord. Give it a channel of its own where nobody else can write; otherwise other messages push it up. After a restart the server goes on with the same message, and after a clean stop it says that the server is offline. If Discord allows no more edits of an old message for a while, the server posts a new one, without a notification, and deletes the old one. With `discord_names = off` it shows no names.

Players who want to be told when somebody queues or calls for players switch that on in their launcher ([The tray icon and notifications](playing.md#the-tray-icon-and-notifications)). Up to version 1.3 the server posted a queue message and could ping a role for that; both are gone. A `Start-Server.ini` that still has `discord_webhook_queue`, `discord_queue_ping`, `discord_ping_cooldown`, `discord_ping_min_wait` or `discord_queue_edit` works: the server ignores those keys and says so in its log.

**The server's status** goes to `discord_webhook_server` only:

- *Server online (version …)* when it has started;
- *Server going down (2 matches cut short)* when you stop it (Ctrl+C, closing its window, an update); the server waits up to 3 seconds for the post to go out;
- *Server back online (version …): it stopped unexpectedly around …* when the last run ended otherwise (a crash, a killed process, a power cut). The time is shown in each reader's own time zone and is accurate to about a minute.

**The match results** go to `discord_webhook_result` (else `discord_webhook`): one post per finished match of the modes in `discord_result_modes` (`pvp,custom`; add `practice` for practice games). They are posted without a notification. Each shows the winner, how and when it ended, and per team a line for every player and bot: name, shaper, kills/deaths/assists, CS and vim, and under it the final items and battle spells. A player who left is marked *(left)*; bots show as *Bot*. With `discord_names = off` players show as *a player*. A match that was cut short without a winner posts nothing. `discord_result_style` chooses the look: `text` (the default) as described; `image` posts the same title and summary with a picture of the scoreboard in the game's style instead of the lines: per team every player and bot with portrait, level, name, shaper, kills/deaths/assists, CS, vim, six item icons and three battle spell icons, a player who left dimmed. The server draws it from the item icons, shaper portraits and fonts that `Start-Server.exe`'s setup copies from your own game into the data folder, beside `content.json`. **The picture shows the game's art and text in its fonts in your Discord channel**, which is why it is off by default; choose it only if you are fine with that. Without that art the server posts the text and says so in its log. Items show only when the match host reports them (a host from an older release doesn't); a host that reports no per-seat statistics at all gets its players listed and its bots counted.

- **Which channel:** the live message posts only to `discord_webhook_board` and the server's status only to `discord_webhook_server`; the match results go to `discord_webhook_result`, or to `discord_webhook` when that is empty. A public server might use two channels: `#now-playing` for the live message, and `#matches` for the results and the server's status.
- **No pings:** no post pings `@everyone`, `@here`, a role or a member, and a player name such as `@everyone` shows as plain text.
- Only addresses at `discord.com` (or the older `discordapp.com`) are accepted; anything else stops the server at its start with a message that names the key.
- The server on a player's own PC (**This PC** in `Start-Client.exe`) never posts, whatever its folder's `Start-Server.ini` says.

All keys are in [reference.md](reference.md#start-serverini).

### Discord events on the website

The website can list your Discord server's scheduled events (the *Events* entry at the top of its channel list): the
upcoming ones and those running now. The server reads them from Discord with a bot of yours and serves them at
`/api/site/events`, for the pages of [your own website](#your-own-website) to show; the server's own pages don't show
them. It needs the website (`web_port`). The bot only reads: it posts nothing and needs no permission.

1. **Make the bot.** In Discord's Developer Portal (`https://discord.com/developers/applications`) click
   *New Application* and give it a name. On its *Bot* page click *Reset Token* and copy the token; turn *Public Bot*
   off, so that only you can add it to a server. It needs none of the *Privileged Gateway Intents*.
2. **Add it to your Discord server** (you need the *Manage Server* permission there). Open this address in your
   browser, with your application's id (*General Information*, *Application ID*) in place of the number, choose your
   server and confirm:
   `https://discord.com/oauth2/authorize?client_id=123456789012345678&scope=bot&permissions=0`
   The bot joins as a member without any permission of its own.
3. **Let it see the events' channels.** Discord lists an event in a voice or stage channel only to members who may
   see that channel. A channel that everyone sees needs nothing; for a private one give the bot *View Channel* there.
   Events "somewhere else" (with a location instead of a channel) are always listed.
4. **Copy your Discord server's id:** in Discord, *User Settings*, *Advanced*, *Developer Mode* on; then right-click
   the server's icon, *Copy Server ID*.
5. Put both into `Start-Server.ini` and start `Start-Server.exe` again:

```ini
discord_bot_token = <the token from step 1>
discord_events_guild = 123456789012345678
```

- **Keep the token secret.** It is the bot's password. The server sends it only to Discord's API and never writes it
  into its logs; the start-up line `discord events: server id … read every 2m0s with the bot token (not shown)` names
  only your Discord server's id. If it leaks, click *Reset Token* again and paste the new one.
- **What the list holds:** at most 25 events, the running ones first, then by start time. Each has its name,
  description, start and end time, whether it is running, its kind (voice, stage, or somewhere else with its
  location), how many members are interested, whether it repeats, its cover picture and a link. An event leaves the
  list when Discord ends or cancels it, and at the latest at its end time, or without one three hours after its
  start; one that Discord still reports as running stays. There is no archive of past events.
- **No names:** the list never holds who made an event or any member's name. Mentions in a description read `@member`,
  `@role` and `#channel`, a custom emoji `:name:`, and one of Discord's time stamps as a date and time in UTC. The
  texts are plain text; a page should set them as text, never as HTML.
- **The cover pictures** are the server's own copies (`/api/site/events/<id>/cover`), so your site's pages load
  nothing from Discord. A picture over 4 MB, or one that is no PNG, JPEG or WebP, is left out.
- **The link** opens the event in Discord. With `discord_invite` set to your server's own invite link it is that
  invite with the event (`https://discord.gg/<code>?event=<id>`), which also works for a visitor who isn't a member
  yet; otherwise it is `https://discord.com/events/…`, which opens only for members.
- **When Discord can't be reached** the last list stays, also over a restart of the server (it is kept with the
  covers in the data folder, `Dawngate-Data\data\discord_events`), and events still leave it at their end. The list
  says `"stale": true` once it is older than three reading intervals. The server tries again by itself, less often
  after repeated failures, and its log says once what is wrong (a refused token, a bot that isn't a member, Discord's
  rate limit) and once when it works again.
- `discord_events_poll` is the time between two readings (`2m`; at least `30s`). A change in Discord shows on your
  site within that time plus the answer's 15 seconds of caching.
- The server on a player's own PC (**This PC** in `Start-Client.exe`) never reads a Discord server's events.

The answer's fields are in [reference.md](reference.md#the-websites-public-data).

## Backups

Accounts live in one database, `Dawngate-Data\data\accounts.db`, with `accounts.db-wal` and `accounts.db-shm` beside it.

- **To back up:** stop the server, then copy all three files, or the whole `Dawngate-Data\data` folder, to another disk. Do this regularly, for example daily.
- **To restore:** stop the server and copy them back.
- Also keep `Dawngate-Data\certs`. It holds your certificates and the tunnel key, and new ones would make every player confirm a new fingerprint.

## Logs

- The server's logs and one folder per match are in `Dawngate-Data\logs`.
- They contain login names and players' addresses, never passwords. Keep them private.
- With `match_record = on` each match folder also holds the match's recording ([Recording matches](#recording-matches)).
- `log_days` in `Start-Server.ini` (30 by default) deletes logs older than that.
- On a public server a log file starts anew at 256 MB, and the oldest files go beyond 8 GB in all, so nobody can fill your disk through the log. A very busy moment may drop lines; the log then says how many.

## Security: what is protected and what isn't

**Protected on every server with the tunnel (the default):**

- Players' connections are encrypted end to end through the tunnel, and each player's `Start-Client.exe` checks the server's key.

**Also on a public server:**

- Passwords are hashed and never logged.
- Limits slow down floods and password guessing.
- Every message a client sends in a match is checked before the game logic sees it, and the network library is patched against known flaws.

**Your risk and your responsibility:**

- **Players trust your server.** The game is 2014 code without modern exploit protection (no ASLR). A server that is broken into could attack its players' games. Keep the server PC updated, don't use it for anything sensitive, and keep `Dawngate-Data\certs` private.
- **Shared addresses share limits.** Players behind one internet address share the limits. A household is fine, but a LAN party behind one address may be slowed down.
- **Personal data.** You keep login and display names, players' addresses in the logs, and match histories. Data-protection law, such as the GDPR in the EU, may apply to you. Publish a privacy page, keep `log_days` short and answer players' requests.
- **Backups** are up to you (see [Backups](#backups)).
- **The control port, TCP 10040, has no login.** Never forward it.

**With `tunnel = off`** (an option for developers), the game's own traffic isn't encrypted, including the password typed at login, and the server's plain ports listen on its address. Keep it to a network you trust.

## Host machines in other regions

A server in Europe plays badly for players in North America: every move crosses the ocean. A **host machine** is a second machine, in another region, that runs matches for your server and nothing else. Players still log in to your server (the **main server**): their accounts, friends, chat, matchmaking, the website and the match history stay there. Each player picks a **Preferred Region** on the play screen, and the matches run on a host machine of the region the players prefer; the players' games send their match traffic straight to it.

- **Which region a match runs in:** a custom game runs in its creator's Preferred Region, chosen when it is created; solo practice in its player's. A practice group and a matchmade PvP match run in the region most of their players prefer: one vote per player, none for bots, and a tie goes to your main server's region. Matchmaking has one queue for all regions. New players start on your main server's region.
- **Names:** players see the regions by the names in `region_names`, for example `region_names = eu=Europe; na=NA (Virginia)` (at most 32 characters each). A region without a name shows its letters in capitals (`NA`). With only one region (no host machines) the play screen shows no choice.
- **A player whose game can't reach host machines** (playing without the tunnel, or with an older Start-Client) keeps the whole match on the main server.

- The host machine keeps no accounts and has no website, sign-up or game package for players. Results, statistics, experience and ratings go to the main server as for any match.
- It keeps its matches' logs (and, with `match_record = on` on the main server, their recordings) in its own `Dawngate-Data/logs/hosts`, deleted after its own `log_days`. Fetch them from there if you want them.
- The matches follow the main server's rules: the host machine takes the main server's match options (recording, limits and the rest).
- When no host machine of the region is registered, or it can't take the game (it is down, full, lacks the map, or runs another release), the game plays on the main server, and the lobby says why.
- A host machine is trusted like your main server: it could report wrong results, and it sees its players' addresses. Run host machines only on machines you control.

### Setting up a host machine

On the **main server**:

1. Give it its own region in `Start-Server.ini`, for example `region = eu`. Without a region there are no regions.
2. Make the host machine's key and its `Start-Server.ini`, giving it a name and its region:

   ```
   Start-Server.exe --new-host-machine na1 na
   ```

   (on Linux `sudo -u dawngate ./start-server --new-host-machine na1 na`). This writes the machine's own key to `Dawngate-Data\agents\na1.key`, adds `na1=na` to `host_machines`, and writes the host machine's `Start-Server.ini` to `Dawngate-Data\agents\na1-Start-Server.ini`, with the main server's address and key pin and the machine's name and key. It also prints those lines, except the key, which stays in the files. On Linux it makes the `agents` folder and both files readable by their owner only. Running it again keeps the key and writes the file again. If the server has never started, its key doesn't exist yet: start it once, then run the command again so that the file holds the pin.
3. If the server's `address` isn't the one the host machine reaches it by (for example you use a domain name), change `main_server` in that file, for example `main_server = play.example.org:42128`.
4. Name the regions for your players in the main server's `Start-Server.ini`, for example `region_names = eu=Europe; na=NA (Virginia)`.
5. Restart the main server. It reads `host_machines` and `region_names` at its start and from then on takes the machines named there.

On the **host machine** (Windows or Linux, set up like any server: [Linux server](#linux-server)):

1. Unpack the **same release** as the main server's.
2. Copy `na1-Start-Server.ini` from the main server next to `Start-Server.exe` (`start-server` on Linux) as `Start-Server.ini`, for example with `scp`. It holds the machine's key: keep it private, and delete the copy you moved it with. On Linux the host machine makes the file readable by its owner only when it starts.
3. Set `address` in it to the host machine's public IPv4 address. Players' games connect to it there. Behind a cloud's NAT, also set `bind` to the address the machine holds.
4. Start it (on Linux: once in a terminal, then as a service, as for a server). It sets up only the match hosts' copy (and Wine on Linux), about 1.5 GB (3 GB on Linux), then connects to the main server and says `registered`. It needs `Dawngate.zip` for its first setup, like any server.

If the main server uses maps from its `maps` folder, copy the same map packages into the host machine's `maps` folder. A host machine without a map doesn't get that map's games; they play on the main server.

**Custom skins on a host machine.** A host machine builds its match hosts' custom skins from its own `skins` folder beside its `Start-Server.exe`, by its own `custom_skins` setting; it never downloads them from the main server. Copy the main server's `skins` folder to the host machine (as you copy the maps folder), give both the same `custom_skins` value (the host machine's `Start-Server.ini` has that key, `on` by default), and start the host machine again: its setup builds the skins, and the host machine tells the main server which skins it holds, with their versions, each time it connects. `skins_free` and `serve_skins` belong to the main server alone, which applies them to every game, also the ones on host machines; in a host machine's `Start-Server.ini` they are ignored with the note `<ini>: serve_skins, skins_free: the main server decides these for every game, also the ones that run here (ignored on a host machine; its custom_skins is read)`. Copy the folder again whenever you add, remove or change a skin on the main server, and update both machines to the same release together. A game that may run on the host machine offers a custom skin only when the host machine holds it in the main server's version ([When a player's game lacks a skin](#when-a-players-game-lacks-a-skin)). After a start, both logs say what the host machine holds: the main server's `host machine "na1": its host copy's custom skins: holds …; lacks …; another version: …`, and the host machine's `this host copy's custom skins: …; against the main server's: holds …`. *lacks* means the host machine's `skins` folder misses that package; *another version* (both versions are named) means the same package was built from other files or by another release: copy the main server's folder again and check that both machines run the same release.

**Mods on a host machine.** A host machine builds every mod of the `mods` folder beside its own `Start-Server.exe` into its match hosts' copy; it never downloads them. Copy the main server's `mods` folder to it and start it again. At each connection it tells the main server which mods it holds, with their versions (its log: `this host copy's mods named to the main server: …`). A game with a mod goes only to a host machine that holds it in the main server's version; the main server's log says `host machine na1 not chosen for a game with mod my_mod: …` otherwise, and the game runs elsewhere. Copy the folder again whenever a mod changes.

### Firewalls

- **Host machine:** let in **TCP and UDP 42128** (its `gateway_port`, the players' match traffic) and SSH, nothing else. It needs no port 443. It connects out to the main server's TCP 42128.
- **Main server:** nothing changes. The host machine connects to its tunnel port, TCP 42128, which is open already.

With ufw on a Linux host machine:

```sh
sudo ufw default deny incoming
sudo ufw allow OpenSSH
sudo ufw allow 42128
sudo ufw enable
```

### Updating with host machines

The main server and its host machines must run the same release: the main server refuses a host machine of another release, and the region's games then play on the main server until both match. Update all of them together, in any order: stop, unpack the new release, start. `Start-Server.ini` and `Dawngate-Data` stay on each, and so do the `maps` and `skins` folders when you unpack the new release over the old one.

### Removing a host machine

Remove its entry from `host_machines` on the main server and restart the main server: the machine's key no longer registers. Delete `Dawngate-Data\agents\<name>.key` too. To give a machine a new key (for example after it was compromised), delete that file, run `--new-host-machine` again, copy the new `Start-Server.ini` to the machine, and restart both.

## Linux server

The Linux release runs the same server on a 64-bit Linux machine, for example a rented server. Its match hosts run the game under Wine, so one Linux machine does everything; players still play with `Start-Client.exe` on Windows. Everything above applies, with `start-server` in place of `Start-Server.exe` and `/` in paths; this section covers what is different.

### What you need on Linux

- A 64-bit Linux machine with Wine and its 32-bit part. Debian 12 and Ubuntu 24.04 work with their own Wine packages.
- The release's Linux archive (`OpenDawngateServer-<version>-linux.tar.gz`). Its first start in a terminal downloads `Dawngate.zip` ([Downloading the game](#downloading-the-game)); if you have the zip already, copy it next to `start-server`.
- About 3 GB of free disk space, plus 1.3 GB while `Dawngate.zip` is there. Each running match needs about 120 MB of memory and a tenth of one CPU core.

Install Wine (Debian or Ubuntu):

```sh
sudo dpkg --add-architecture i386
sudo apt update
sudo apt install --no-install-recommends wine wine32 wine64
```

On other distributions, install Wine with its 32-bit (WoW64) support. The server needs no graphical desktop and no X server.

### Setting it up on Linux

1. Make a user for the server, and its folder:

   ```sh
   sudo useradd --system --create-home --home-dir /srv/dawngate --shell /usr/sbin/nologin dawngate
   ```

2. Unpack the archive into that folder, and give the folder to the user (copy `Dawngate.zip` next to `start-server` if you have it; otherwise the next step downloads it):

   ```sh
   sudo tar xzf OpenDawngateServer-<version>-linux.tar.gz -C /srv/dawngate --strip-components=1
   sudo cp Dawngate.zip /srv/dawngate/    # only if you have it
   sudo chown -R dawngate:dawngate /srv/dawngate
   ```

3. Start it once in a terminal:

   ```sh
   cd /srv/dawngate
   sudo -u dawngate ./start-server
   ```

   It asks who will play, as on Windows: **2** for your home network, **3** for the internet. It writes `Start-Server.ini`, checks Wine, makes the match hosts' Wine prefix (`Dawngate-Data/wine`, about half a minute), sets everything up in `Dawngate-Data` and starts the server. It shows the key fingerprint for your players. Press Ctrl+C to stop it.

4. Run it as a service from now on (below), so it starts with the machine.

If Wine or its 32-bit part is missing, `start-server` says what to install and starts nothing. `sudo -u dawngate ./start-server --check` reports what is missing without changing anything.

`Dawngate-Data` is readable by the `dawngate` user only: it holds the accounts, the server's keys and the logs.

### Running it as a service

The archive includes `dawngate.service`, a systemd unit for the folder `/srv/dawngate`:

```sh
sudo cp /srv/dawngate/dawngate.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now dawngate
```

- `systemctl status dawngate` shows whether it runs, and `journalctl -u dawngate -f` shows what the window would show, including the key fingerprint.
- `sudo systemctl stop dawngate` stops the server and ends its matches.
- The unit runs the server as `dawngate` and gives it the right to use port 443 for the website, without running as root (not needed when nginx serves the website).
- If your folder isn't `/srv/dawngate`, change the paths in the unit.

Account commands work while the service runs. Run them as the server's user, for example:

```sh
cd /srv/dawngate
sudo -u dawngate ./start-server --create-account alex
sudo -u dawngate ./start-server --make-invite --invite-uses 5
```

### Automatic updates restart the server

Ubuntu installs security updates by itself every day (`unattended-upgrades`). When a library the server uses changes, such as libc or zlib, the update's helper `needrestart` restarts every service that still uses the old one. That includes `dawngate`, so the update ends every match running at that moment, and on a main server it also logs everyone out. Tell needrestart to leave the server alone, on every Linux server and host machine:

```sh
echo '$nrconf{override_rc}{qr(^dawngate\.service$)} = 0;' | sudo tee /etc/needrestart/conf.d/dawngate.conf
```

- Security updates still install. The server takes the new libraries at its next restart, for example your next update. `sudo needrestart -r l` restarts nothing; it lists `dawngate.service` under *Service restarts being deferred* while the server waits for one. To catch up sooner, restart it at a quiet time with `sudo systemctl restart dawngate`.
- `sudo needrestart -r l -v 2>&1 | grep dawngate.conf` shows that needrestart reads the file.
- A machine without needrestart (no `/etc/needrestart` folder) doesn't need it.

### Ports and the firewall on Linux

Players need one port, **TCP and UDP 42128**, and the website **TCP 443**. Nothing else of the server listens on the network: the control channel uses `127.0.0.1:10040`, and the match hosts use UDP 10042–10051 on `127.0.0.1`. With the website behind nginx ([below](#the-website-behind-nginx)), ports 80 and 443 are nginx's, and the server's website listens only on `127.0.0.1`.

Allow only those ports in the machine's firewall, and keep SSH open for yourself. With ufw:

```sh
sudo ufw default deny incoming
sudo ufw allow OpenSSH
sudo ufw allow 42128
sudo ufw allow 443/tcp
sudo ufw enable
```

Or with nftables, in `/etc/nftables.conf`:

```
table inet filter {
  chain input {
    type filter hook input priority 0; policy drop;
    ct state established,related accept
    iif "lo" accept
    ip protocol icmp accept
    ip6 nexthdr icmpv6 accept
    tcp dport 22 accept
    tcp dport { 443, 42128 } accept
    udp dport 42128 accept
  }
}
```

**Never open TCP 10040 or UDP 10042–10051.** The control channel has no login, and the matches are meant to be reached only through the tunnel. If your firewall lists them as open, close them.

With `tunnel = off` (an option for developers), the matches listen on every address of the server's network interface. Keep such a server on a network you trust.

### The website behind nginx

On a machine where nginx already serves other sites, nginx holds ports 80 and 443, and the server can't run its website there itself. Let nginx serve it: the server's website then listens only on `127.0.0.1`, over plain HTTP, and nginx answers `https://<your domain>/` with its own Let's Encrypt certificate and passes each request on. This works with any reverse proxy; the example is nginx with certbot, on Debian or Ubuntu.

You need a domain name whose DNS record points at the machine, for example `dawngate.example.org` (an A record, and an AAAA record if the machine has IPv6).

1. In `Start-Server.ini`, set:

   ```ini
   web_port = 8095
   web_domain = dawngate.example.org
   web_proxy = on
   ```

   `web_port` is any free port above 1023: only nginx connects to it, on `127.0.0.1`. `web_email` isn't used, because the certificate is nginx's.

2. Get the certificate with certbot's nginx plugin. It checks the domain over port 80 through your running nginx and renews the certificate by itself:

   ```sh
   sudo certbot certonly --nginx -d dawngate.example.org
   ```

3. Add a server block for the domain, for example `/etc/nginx/sites-available/dawngate`:

   ```nginx
   server {
       listen 80;
       listen [::]:80;
       server_name dawngate.example.org;
       return 301 https://$host$request_uri;
   }

   server {
       listen 443 ssl;
       listen [::]:443 ssl;
       server_name dawngate.example.org;

       ssl_certificate     /etc/letsencrypt/live/dawngate.example.org/fullchain.pem;
       ssl_certificate_key /etc/letsencrypt/live/dawngate.example.org/privkey.pem;
       include             /etc/letsencrypt/options-ssl-nginx.conf;
       ssl_dhparam         /etc/letsencrypt/ssl-dhparams.pem;

       location / {
           proxy_pass http://127.0.0.1:8095;
           proxy_set_header Host $host;
           proxy_set_header X-Real-IP $remote_addr;
           proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
           proxy_set_header X-Forwarded-Proto https;
       }
   }
   ```

   The port in `proxy_pass` is your `web_port`. The `include` and `ssl_dhparam` lines are certbot's recommended TLS settings, the same your other sites use; if the two files don't exist on your machine, leave those lines out.

4. Turn the site on, check the configuration and reload nginx:

   ```sh
   sudo ln -s /etc/nginx/sites-available/dawngate /etc/nginx/sites-enabled/
   sudo nginx -t
   sudo systemctl reload nginx
   ```

5. Restart the server (`sudo systemctl restart dawngate`). Its window, or `journalctl -u dawngate`, shows:

   ```
   The website: https://dawngate.example.org/ (behind your reverse proxy on 127.0.0.1:8095).
   ```

How this differs from the server's own website:

- The server makes no certificate and never contacts Let's Encrypt; certbot renews nginx's certificate.
- The server's website listens only on a loopback address. It refuses to listen anywhere else in this mode, so it is never reachable without nginx.
- The server takes each player's address from the headers nginx sets (the last entry of `X-Forwarded-For`, or `X-Real-IP`), and only from connections that come from the machine itself. The limits, the sign-up limit per address and the logs use that address. Keep the four `proxy_set_header` lines: without them every player would seem to come from `127.0.0.1`.
- The server compresses the website's text itself (gzip, for browsers that accept it), so nginx's default settings are enough: `gzip on` alone compresses only HTML, and nginx never compresses an answer twice. Browsers keep the site's hashed files for a year and check its pages at each visit, which costs a short `304` answer.
- Requests larger than 1 MB get nginx's own `413` page (its `client_max_body_size`); the server's forms and JSON take far less.
- The game itself doesn't go through nginx: players still need **TCP and UDP 42128** open ([Ports and the firewall on Linux](#ports-and-the-firewall-on-linux)). Ports 80 and 443 are nginx's, and are usually open already for your other sites.
- The game's *Sign up now!* and *Forgot Password?* links lead to `https://<your domain>/` as before.

If nginx answers `502 Bad Gateway`, the server isn't running, or `proxy_pass` names another port than `web_port`. If `start-server` says another program holds the website's port, choose another `web_port` and change `proxy_pass` to match.

### Updating on Linux

1. `sudo systemctl stop dawngate`
2. Unpack the new archive over the folder and give it to the user again:

   ```sh
   sudo tar xzf OpenDawngateServer-<new version>-linux.tar.gz -C /srv/dawngate --strip-components=1
   sudo chown -R dawngate:dawngate /srv/dawngate
   ```

3. `sudo systemctl start dawngate`. The start checks the setup and brings the match hosts' copy up to date.

`Start-Server.ini` and `Dawngate-Data` stay. Tell your players the new version, as on Windows ([Versions and updates](#versions-and-updates)).

### Removing a Linux server

```sh
sudo systemctl disable --now dawngate
sudo rm /etc/systemd/system/dawngate.service
sudo rm -f /etc/needrestart/conf.d/dawngate.conf
sudo systemctl daemon-reload
sudo userdel --remove dawngate
```

`userdel --remove` deletes the user's home `/srv/dawngate` with everything in it (the programs, `Dawngate-Data` with the accounts and logs, the Wine prefix). Remove the firewall rules you added for ports 42128 and 443 (`sudo ufw delete allow 42128`, and so on), and the nginx site if you set one up. On Windows, see [Uninstalling](playing.md#uninstalling).

### Wine on Linux

- `start-server` uses `wine` from the `PATH`. For another Wine, for example WineHQ's packages in `/opt/wine-stable`, set `wine = /opt/wine-stable/bin/wine` in `Start-Server.ini`.
- The match hosts share one Wine prefix, `Dawngate-Data/wine`. If `WINEPREFIX` is set in the server's environment, that prefix is used instead. After a Wine upgrade, the next start checks the prefix again.
- Wine never downloads anything for the server. `start-server` turns off Wine's offer to fetch Mono and Gecko, which the match hosts don't need.

### In a container

`start-server` runs in a container too, with the same Wine packages installed. Two things matter:

- Start the container with host networking (`docker run --network host`). Behind Docker's port forwarding every player seems to come from one address, so the per-address limits and the sign-up limit would treat all players as one.
- Start it with `--init`, so that Ctrl+C and `docker stop` reach `start-server` and the processes Wine leaves behind are cleaned up.

Keep the server folder on the container's own file system or in a volume. Wine can't run the game from a folder shared from a Windows machine.
