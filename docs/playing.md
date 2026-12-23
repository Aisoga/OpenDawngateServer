# Playing Dawngate

This guide covers installing the game, playing your first match, and playing with other people. To run a server for others, see [hosting.md](hosting.md).

- [What you need](#what-you-need)
- [Installing](#installing)
- [The launcher](#the-launcher)
  - [The tray icon and notifications](#the-tray-icon-and-notifications)
- [Your first match](#your-first-match)
  - [Guided experience](#guided-experience)
- [Controls](#controls)
- [What's in a match](#whats-in-a-match)
- [The main menu](#the-main-menu)
- [Playing with other people](#playing-with-other-people)
  - [The project's public server](#the-projects-public-server)
- [Custom skins](#custom-skins)
- [Making maps](#making-maps)
- [Making mods](#making-mods)
- [Known limitations](#known-limitations)
- [Stopping and logs](#stopping-and-logs)

## What you need

- Windows 10 or 11, 64-bit, with a graphics card that runs DirectX 9 games.
- The release zip from this project's *Releases* page.
- An internet connection for the first start, which downloads the game: `Dawngate.zip` (1.3 GB, build 1.0.903.854) from <https://archive.org/details/Dawngate>. The project ships no game files; every player gets their own copy from that archive. If you already have the zip, the program uses it.
- About 5 GB of free disk space: the zip, plus two copies of the game. One copy is for playing, the other is used by the server on your PC to run matches. If you only ever play on other people's servers, the second copy is never made.

Nothing else needs to be installed.

## Installing

1. Unpack the release zip into a folder of its own, for example `C:\Games\Dawngate`.
2. Start **`Start-Client.exe`**. The launcher opens with *Install Dawngate*: it shows the folder the game goes to and the address it is downloaded from. Click **Install**. It downloads `Dawngate.zip` (1.3 GB, from archive.org), checks every file against the original build and makes your copy of the game in a folder called `Dawngate-Data` (about half a minute after the download). One bar shows how much is done, the speed and the time left. Later starts take a few seconds.
   - If you already have `Dawngate.zip`, put it next to `Start-Client.exe` before the first start, or leave it in your Downloads folder: it is used without asking. If it is somewhere else, click **I already have Dawngate.zip** and pick it.
   - If the download stops (you close the window, the connection drops), start `Start-Client.exe` again and click **Install**: it continues where it stopped.
   - If archive.org is down, see [troubleshooting.md](troubleshooting.md).
3. The launcher then shows your servers, with **`opendawngate.com`** selected: the project's public server, where you play with other people ([The project's public server](#the-projects-public-server)). To play alone instead, select **This PC**, the server on your own PC. The first **Play** there sets up the server's copy of the game (about half a minute); the bar shows it. From then on it starts within a second or two.

That's all you need to play alone or against bots. The server on your PC runs inside `Start-Client.exe` and stops with it. Your accounts stay in `Dawngate-Data`.

You don't need `Start-Server.exe` to play. It is for running a server that other people play on ([hosting.md](hosting.md)); if it runs in the same folder, **This PC** is that server. To join someone else's server, see [Playing on someone else's server](#playing-on-someone-elses-server).

**Windows warnings:** the programs of a numbered release are signed ([Code signing policy](../README.md#code-signing-policy)); the nightly builds aren't. SmartScreen may still call a program unrecognized: click *More info*, then *Run anyway*. Your antivirus may scan them the first time. The setup changes a few bytes in its own copy of the game (the address the game connects to on your PC and its certificate authority). It never modifies your `Dawngate.zip`.

## The launcher

`Start-Client.exe` opens the launcher, a window of its own: first its logo, then the window. While it says *Getting the game ready* it checks your game copy, which takes a second or two. After an update, or when your maps or skins changed, it builds them anew once; that can take half a minute, and the window shows each step.

- **Left: your servers.** Select the one to play on. **Add a server** takes an address; **Remove** (top right) takes the selected server out of the list. **This PC** is the server on your own PC and is always there. With the mod editor installed, **Mod editor** stands below the servers ([Making mods](#making-mods)).
- **Right: the selected server**, with its state (*Online*, *Not reachable*, *Other version*, ...), how many match host servers it has and in which regions, and its key.
- **Maps and skins:** what this server adds to your game, each with a switch. Everything starts switched on. What you switch off is never downloaded and stays out of your game. Each server has its own switches.
- **Mods:** a server's mods, each with its title, its description in one line, its picture when it has one, and a switch. A mod changes the game on top of a map; a custom game's creator picks it beside the map. Your PC builds a mod from your own game files, so the download is small and nothing of the game travels; a mod holds no program, only settings (and maps of its own). A row says whether the mod is *Installed*, to *Download*, *Building…* or *Not available*, with the reason in plain words ([troubleshooting.md](troubleshooting.md#mods)); what a mod changes in detail is in the lobby (below). Only what is built can be played: a game with a mod you switched off, or that could not be built, is closed to you, and the game tells you why. A mod you made or copied into the `mods` folder beside `Start-Client.exe` shows as *Your own*, with a switch too; the launcher never replaces it. When Play can't build it because it breaks a rule of the mod format, its row says *Your mod has a mistake:* with the first one. A mod can bring its own maps. Those maps come and go with the mod, and you play on them only with it: in the CREATE GAME dialog, pick the mod first, and its maps appear in the map list.
- **Bottom: who plays, what happens, and one button.** The button is **Log in**, **Review key**, **Play**, **Cancel** (while something is downloaded) or **Close game** (while the game runs).

**Log in** asks for your account on the selected server. On a server with open sign-up, a new name and a password make the account right there; **Create an account** opens the server's sign-up page in your browser, and **Forgot password** its page for that. With **Stay logged in on this PC** ticked you don't type the password again: the login is kept for 30 days from its last use (a server's operator can change that), and it ends when you click **Log out** (in the launcher or in the game) or change your password. Quitting the game does not end it. What is kept is not your password; it is encrypted for your Windows user and works only for that server. This PC needs no account, only a player name (**Change name** changes it).

**Play** downloads what is switched on and missing, gets your game copy ready for that server and starts the game, already logged in. The launcher's window closes once you are in the game's menu, and the launcher waits in the tray. When the game ends, the window comes back and you are still logged in: **Play** starts the next game without typing. If you log out inside the game, the game closes and you are back in the launcher, logged out, where you can pick another server or account.

**A new server's key.** The first time you select a server you added, the button says **Review key**. It shows the server's fingerprint, 16 hex digits such as `25edc74b8876bbbc`: compare it with the one the server's operator gives you, and click **Trust this key** only if they match. From then on every connection checks it.

**The music.** While the launcher shows, it plays the game's login music, taken from your own game files; it fades out when the game starts and comes back when the game ends. The speaker at the top right, beside the window's buttons, turns it off and on, and the launcher remembers that.

**Closing the window.** The first time you click the X, the launcher asks whether to keep running in the tray or to quit, and which notifications you want, and remembers the answer; you can change it in the settings (the gear at the top right). While a game runs, the X closes only the window. Starting `Start-Client.exe` again while it runs brings its window back.

**Without the launcher:** `launcher = off` in `Start-Client.ini` (or `Start-Client.exe --launcher off`) starts the game at once, and you pick the server and log in on the game's own login screen, as before version 1.1 ([The server list](#the-server-list)). The map editor's *Test* always works that way.

### The tray icon and notifications

While `Start-Client.exe` runs, its icon is in the tray, beside the clock. Windows may hide it behind the small arrow there; drag it out to always see it.

- **A click turns all notifications off, the next one on again.** While they are off or paused, the icon shows a small crossed-out loudspeaker.
- **A double click** opens the launcher.
- **A right-click** shows the menu:

  - **Play on ...**: starts the game on the selected server, or **Close the game** while one runs.
  - **Notifications**: on or off, as a click on the icon does.
  - **Pause notifications**: for an hour or until tomorrow (6 in the morning).
  - **Settings** and **Quit**. Quitting closes a running game too, since the game's connection goes through the launcher.
  - **Update to ...**, once a newer release is there. It is already downloaded then, and installed when you click.

There are three kinds of notifications. **The first two are off until you switch them on**, at the question of the first X or in the settings:

- **Players wanted for a custom game.** Somebody in a custom game's lobby clicked **Call players** (see *Custom games* under [Playing with other people](#playing-with-other-people)). **Click the notification to join:** the launcher gets the map and mod if they are missing, starts the game and logs you in, and the game shows you the invite at the bottom right; click **YES**. It goes away after a few seconds and comes again a little later. When the game runs already, the invite comes at once, or the launcher asks before it restarts the game for another server, map or mod. If the lobby is full, started or gone by then, it says so. You never get this for a map or mod you switched off.
- **Somebody waits in the PvP queue.** It says who, how many wait and when the match starts. **Click it** and the launcher starts the game and logs you in; then press **PLAY** and queue. When the match has started by then, it says so.
- **Your match is starting**, while the game is behind other windows. Click it to go to the game.

The first two come from every server where you ticked *Stay logged in on this PC*, together at most one every 5 minutes, and never during a match.

**The settings** (the gear) have a switch for each kind, one for each server, one for the sound and one for all notifications. They also decide what the X does and whether the launcher starts with Windows, which is off until you switch it on; it then starts in the tray, without a window. A server is asked only for what is switched on. Windows itself can hold notifications back too (*Focus assist* or *Do not disturb*).

While it waits in the tray, the launcher gets the last server's new maps, skins and mods ahead, so that the next **Play** is quick.

## Your first match

1. **Log in and press Play.** On **This PC** there is nothing to sign up for: the launcher plays with your Windows user name, and **Change name** picks another (3–32 letters, digits or `. _ - @`). The name is your profile on this PC: if you played on This PC before version 1.1, type the login name you used then to get that profile back. On another server, click **Log in** and type a login name and a password of 8 to 63 characters: on a server with open sign-up, the first login with a new name creates the account, and after that you use the same password (one you don't use anywhere else). Other servers need an account first ([Signing up](#signing-up)). Then click **Play**: the game opens in its main menu.
2. **The news overlay.** The first time you log in, a news overlay with three pages appears. Click its right arrow twice, then OK. Escape doesn't close it. It doesn't come back for that account.
3. **PLAY, then PRACTICE, then PRACTICE DAWNGATE.** The server starts a match for you ("Creating game, please wait."). Under the two practice buttons is the check box **Guided experience (solo)**, ticked for a new account: your first practice match then shows gameplay tips, stands still while you read one, and has the enemy bots go easier on you ([Guided experience](#guided-experience) below). Untick it if you'd rather play a normal practice match.
4. **Shaper select:**
   - **Select your Shaper:** click a shaper card, then **Choose <name>** at the bottom right. The **?** card at the end of the list picks a random shaper. To say which role you want, tick it under **Preferred Roles** before you choose, or click its role card on the next page. The bots wait for you (their rows show *BOT 1*, *BOT 2* and so on, still selecting), then pick shapers and roles around yours: no bot teammate takes your shaper or your role. The enemy team's picks stay hidden until the reveal.
   - **Loadout and role:** pick a loadout under *Choose your Loadout* (your shaper's own loadouts come first, then the shared ones) and a role card (Gladiator, Tactician, Hunter or Predator), then click **Finalize your selections!**
   - **Skin:** click one of your shaper's skins, and a ward or announcer pack if you like. This phase ends by itself after 15 seconds.

   If you don't pick in time, the game picks for you. The game remembers your skin and perk page for each shaper, and your ward and announcer pack for the next match. The ward you pick is the one you place in the match. You pick among the skins and wards you own (The Lantern always) and every announcer pack; others are bought in the Collection ([The main menu](#the-main-menu)).
5. **Play.** The match loads after about 30 seconds. It's five against five: you and four bot teammates against five bots.

### Guided experience

The check box **Guided experience (solo)** on the play screen's **PRACTICE** tab makes **PRACTICE DAWNGATE** a gentler match. It is the same map with the same bots; three things change:

- **Gameplay tips.** Tips queue up above the minimap as the match goes on (the shop, your role, your abilities, the lanes, the Bindings and so on). The first one, **Gameplay Tips**, opens by itself a moment after the match starts and explains how the tips work; every later tip opens when you click it. Arrows turn a tip's pages and a check mark on the last page closes it.
- **A tip pauses the match.** While a tip is open the world turns grey, a line under the score bar says "The game is paused", and nothing moves until you close the tip. A tip left open holds the match for five minutes at most, then the match runs on.
- **The enemy bots go easier on you.** They don't harass you in your lane, they attack you only when you are low on health, their jungler doesn't gank you, and their team doesn't gather for the parasite or group up to push against you. Minions and Bindings fight as always, and your own bots play as always.

How the box behaves:

- It is **ticked for a new account** and **unticks itself after your first finished match** of any kind (practice, custom or PvP; a match you leave early doesn't count). You can tick it again whenever you like, and from then on it stays as you set it.
- It belongs to your account on that server, not to your PC.
- It is for **solo practice** only. A practice group, a custom game and a PvP match have no tips and no softer bots.
- **It decides the tips of a solo practice.** The Options menu's **Game Tips** switch no longer does: whenever the PRACTICE tab shows, the game's tips are set to what the box says. Tips without the softer bots aren't offered.
- Your first win with the box ticked pays the game's first-time loot bag (a Platinum bag with a perk shape and two gems; what you own already becomes crafting currency), once per account. Later guided wins pay the normal practice bag.

A server from before this feature has no such box: there the same check box reads *Show Gameplay Tips* and only switches the tips, and every tip waits for your click.

## Controls

| Key | Action |
|---|---|
| Right-click | move, or attack what you click |
| A, then left-click | attack-move |
| Q, W, E, R | cast an ability at the cursor |
| Ctrl + Q/W/E/R | spend an ability point on that ability |
| 1, 2, 3 | battle spells |
| 4, 5 | potions and other consumables |
| B | recall to your base |
| S | stop |
| P | open the shop |
| Tab | scoreboard |
| Shift + Enter | open the match chat |
| Pause | pause or resume a custom or practice match (see below) |
| `/dance`, `/taunt` | emotes, typed in the chat |
| Middle mouse button, held | scroll the camera (see below) |

The gear icon above the minimap opens the Options menu (Escape doesn't). It has *Surrender game* and *Leave current match*.

**Pausing.** In a custom or practice match, press the keyboard's **Pause** key to pause the game, and press it again to resume. The in-match menu (the gear icon above the minimap) has a **PAUSE / UNPAUSE** button at the bottom that does the same: it closes the menu and pauses a running game or resumes a paused one. The button is there in every match except for spectators; in a matchmade game the chat answers that the game can't be paused. While the game is paused everything stands still: the shapers, the minions, the match clock and the cooldowns. You can still chat, look at the shop and zoom the camera, but no orders are carried out. The chat says who paused, how many pauses each team has left and when the game runs again, and the game counts down a few seconds before it moves again. The team that paused may resume at once, the other team after a minute, and a pause ends by itself after five minutes; each team has three pauses per match, and a player alone in a practice match may pause as often as they like (a server's operator can change these numbers). Matchmade games can't be paused, and spectators can't pause. Nobody is disconnected for being idle while the game is paused. In a practice match you play alone, an open gameplay tip pauses the game too, without a chat line or a countdown, whether or not the server allows the Pause key ([Guided experience](#guided-experience)). While the game is paused a line under the score bar says so ("The game is paused", or which team paused), and during the countdown it says "Resuming in 3", "2", "1"; it disappears the moment the game runs again.

**Recall and wards.** Placing a ward while you recall ends the recall, as in the original game. A server can change that: with its match host option `ward_keeps_recall=1`, a ward within reach doesn't interrupt the recall (one farther away still makes your shaper walk to it, which ends the recall).

**Scrolling with the middle mouse button.** By default it works as in the original game: hold the button and move the mouse a little away from where you pressed it, and the camera glides in that direction at a steady speed until you let go. If you prefer the camera to follow your hand, tick **Grab-style drag scroll (middle mouse)** in the Options menu's **GAME** tab (the gear icon in the main menu's top bar) and click **SAVE**: then the spot of ground you grabbed stays under the cursor while you drag, and the camera stops as soon as the mouse stops, as in a map app. The setting is kept for your next games; **RESET TO DEFAULTS** turns it off again.

**Frame rate limit.** The **GRAPHICS** tab has a **Frame Rate Limit** panel under **Mode**: 60, 100, 120, 144, 165 or 240 frames a second. (Don't confuse it with the second dropdown in the **Screen Size** panel: that one is the monitor's refresh rate the game asks for in fullscreen, how often the screen itself redraws; the frame rate limit is how many pictures the game draws a second, in every mode.) 100 is the game's own limit and the default; pick another value and click **SAVE**, and the game keeps to it from then on (the choice is kept for your next games; that tab's **RESET TO DEFAULTS** sets 100 again, the **GAME** tab's leaves it alone). Each choice is a fixed frame time (165 means a frame every 6.06 ms, so the counter reads 165), and it applies while the game's window is in front: behind other windows the game still runs at 30 frames a second. A limit never adds frames: if your computer can't draw a busy fight that fast, the game runs under it there. Keeping the frames steady costs a little processor time (about a tenth to a quarter of one core in the menus). With **Vertical Sync** on (the same tab), your monitor's refresh rate caps the frame rate as well: a limit above your monitor's rate then changes nothing, so pick your monitor's rate or less, or turn vertical sync off to use a higher limit. You can also change it during a match (the gear icon above the minimap, then **CHANGE SETTINGS**); a new limit applies within a second.

**Several monitors.** A match plays on the monitor the game's window is on when the match starts: move the window to the monitor you want before you start (the game opens on your main monitor). In **Borderless Window**, the default **Mode**, the match covers that monitor at its own size. In **Fullscreen** the match uses the main monitor's fullscreen mode when the window is on the main monitor; on any other monitor it becomes a borderless window covering that monitor (the **Screen Size** setting is then not used, and the monitor keeps its own refresh rate). After the match the window comes back to the middle of the same monitor. Outside a match the window always fits your main monitor's free area at 16:9, also on a wide or ultrawide monitor.

**HUD scale.** The **GAME** tab has a **HUD Scale** panel of its own, under **Screen Edge Scroll Speed**: Auto, 80 %, 90 %, 100 %, 110 %, 125 % or 150 %. Auto is the default: on screens up to 1080 lines the HUD stays as the original game drew it, and on taller screens it grows so that it keeps the proportions it has at 1920 × 1080 (the original game stops growing the HUD there, so on a 1440p or 4K screen it looks small). 100 % is the original game's HUD; the other values make it smaller or larger than that, on any screen. The setting reaches the bottom bars (your portrait, stats and items, the ability bar), the minimap, both teams' portraits, the score bar at the top with the clock, the target panel, the buffs, the cast bar, the announcer line and the paused line, the chat, the spell book, the surrender vote, the item shop and the scoreboard; every part stays at the screen edge it belongs to. A few parts stop a little short of the chosen size where they would otherwise run into each other or off the screen: at 150 % the score bar, the target panel and the bottom bars, the item shop (so that it fits on a 1080-line screen) and, on small screens, the team portraits, the scoreboard and the chat. It doesn't change the health bars and names over the units, the tooltips (they still open at the button you point at), the in-match menu and the Options menu, or the death recap. You can change it during a match too (the gear icon above the minimap, then **CHANGE SETTINGS**): the new size applies as soon as the Options menu closes. The choice is saved with the other options, and the GAME tab's **RESET TO DEFAULTS** sets Auto again. At the large sizes (150 %, or Auto on a 4K screen) the HUD's pictures, such as the portraits and ability icons, look a little soft: they were drawn for 1920 × 1080 and are magnified.

## What's in a match

The match runs as in the original game. The server uses the game's own data and scripts for every shaper, ability, item and creature.

**The map.** There is one map, with two lanes and a jungle.

- **Minion waves** appear every 30 seconds from 1:00. Six minions spawn one after another and walk their lane in a line.
- **Minions fight minions and towers first.** They attack a shaper only when nothing else is near them, or when that shaper hits a shaper of their team. They follow a shaper who walks away only a short way (about 20 units, or 3 seconds of chasing), never far into the jungle, then return to their lane and leave that shaper alone for a few seconds. A minion that loses sight of you, for example in grass, turns back at once.
- **Jungle camps** ignore you until you hit one; then the whole camp fights you. A camp follows you only a short way: a creature turns back about 18 units from its spot, together with the rest of its camp, walks home untouchable and heals to full. While you stand in the camp, or a creature is still hitting you, it keeps fighting you. A camp's big creature walks through its small camp-mates to reach you. Hits from far outside the camp don't pull it.
- **Spirit well workers** fight back when hit but never leave their well's platform; step off it and they go back to mining.
- **Towers (Bindings)** shoot minions first, before any shaper, even one they were already shooting when the minions arrived. A tower keeps shooting a minion until that minion dies or leaves its range, so you can time your last hits under it. They switch to an enemy shaper who damages a shaper of their team within their range, and keep shooting that shaper until it leaves their range.
- The **Locus** (the big tower) guards each base. It zaps an enemy in its range once a second, and each zap sounds like the Guardian's laser blast hitting. The original game borrowed the sound of Salous's ultimate for the zap, so it was heard only when a Salous was in the match; this server gives the zap a sound of its own, from the game's own sounds.
- Units collide and push each other a little. The item *Fluidity* lets you walk through them.

**Winning.** A team wins when the enemy **Guardian** dies. The Guardian has a shield while any of its five **cores** stands, so destroy the cores first.

- A destroyed core makes your minions stronger.
- A core grows back after eight minutes, and the Guardian's shield comes back with it.
- Each core powers one of the Guardian's special attacks: the front core its health packs for the defenders, front left its orb barrage, front right its fire fissure, rear left its knock-up orbs, rear right its laser. A destroyed core's attack is gone until the core grows back, and with fewer cores the Guardian uses its specials less often.
- The Guardian defends its base: its attacks go at enemy shapers in its reach before minions, and its special attacks (orbs, laser, fire wall) at shapers.

**Bots.** The bots take their lanes after about a minute, their Gladiators and their Tacticians divided between the two lanes (with you counted in your role), and they keep that split for the match. They last-hit minions, cast their abilities, buy items, drink potions, place wards, push towers and fight. They also play as a team: they defend towers, gather for the parasite, capture spirit wells, and join an ally going for a kill. Their Tacticians and jungler come to a well of theirs you are capturing near them and fight you in its ring, unless you outnumber them or they would arrive too late. When they have the advantage, after won fights or with the parasite's buff, they group up in one lane and push with their minions until they lose the fight; from about 20 minutes, and whenever enemy cores are down, they siege the enemy base to end the match. Their jungler (Petrus or Freia, a different one on each team) clears the camps on its own half of the map first, takes a lane wave near it when its camps are cleared, and leaves them to gank a lane where an ally is fighting, to defend the base near it, and to join pushes, well captures and the parasite; it uses its ultimate on a weakened enemy shaper. One of their Tacticians can be Desecrator, who plays like the other Tactician bots with his own abilities (his frost aura only when an enemy is close); he is still reckless in early fights. The bots follow your minimap pings: ping an enemy Binding to push its lane, the parasite to take it together, an enemy spirit well to capture it, or "retreat" to call a push or an objective off; ping one of your own Bindings or wells, an enemy shaper or a spot on the map and the jungler comes, answering with an "on my way" ping. In a practice match they go easier on you, as the original's first-time rules did.

**Gold and experience.** You start with 500 gold and earn 100 gold a minute from 1:00. Last hits and kills give gold and experience. A lane minion pays its last hitter three times its gold (12 for a melee minion at the start), and every other shaper of the team nearby its gold once (4). A role's extra gold arrives as its own gold event. Each level gives you an ability point to spend with Ctrl + Q/W/E/R:

- Q, W and E go up to rank 5.
- R ranks up at levels 6, 11 and 16.
- Level 10 gives you a battle spell point instead of an ability point.

**The shop (P).** You can buy and sell items while you stand in your base or while you are dead. To buy, click an item, then **Purchase**. Selling pays half the price back.

**Recommended items and your own item sets.** The row at the top of the shop shows your shaper's recommended items under their headings. The list above the row says *Recommended Items*. It stays grey until you have made an item set for this shaper on the **Loadouts** screen (see *Item sets* under [The main menu](#the-main-menu)). Without one, the shop is the one it always was. With one or more:

- The list has *Recommended Items* first, then your sets by their numbers. Pick one, and the row shows its headings and items. You buy from the row as before: click an item and then **Purchase**, or double-click or right-click it.
- The shop opens with the set you marked with the star, or with *Recommended Items* when none is marked. What you pick in the list stays for the rest of the match.
- An item the match doesn't have, because of its map or its mod, is left out. A heading or a set with no item left is left out too.
- When the headings are too wide for the shop, the widest ones are shortened and end in *...*.
- In a custom game with an item pool (such as *Lightning items only*) your set still shows the items the rules don't allow, as the rest of the shop does. You can't buy them: the chat says *That item is not allowed in this match.*

**Taking a purchase back.** Until you leave your base, you can take back what you bought there.
- In the shop, an item you can take back wears a small vim flame at the bottom left of its icon. Click the item: the shop's **Sell** becomes **Refund**, with the full price under the coin, and its tooltip says *Refunds for*. Click **Refund**.
- You get back everything you paid.
- An upgrade turns back into the item you upgraded, and the flame stays for the purchase before it. The shop says so: *Refund for Time and 480 vim?*, with Time's icon above the coin. *Might* gets back the kills it had counted.
- A stack of potions has one flame; each click takes back one potion.
- Once you walk out of the base, the flames disappear and every sale pays half again.
- The shop marks only what it saw you buy while it was open. After it was closed for a few seconds it drops its flames, since it can't tell whether you left the base meanwhile. A **Sell** of an item you bought on this visit still pays the full price.
- Purchases you make while dead stay refundable until you have respawned and left the base.
- Battle spells, an elixir drunk on purchase and a potion you have already drunk can't be taken back.

**Battle spells.** Click **SPELL BOOK** under the spell slots to learn one of twelve spells. You can only learn spells at your base. You get one spell point at level 1, another at level 10 and a third at level 20. Use spells with keys 1–3.

**Spirit wells.** Each team starts with two wells.

- Workers gather at your wells and earn gold for your whole team. The panel at the top shows each team's well income.
- From 15:00 you can capture an enemy well: stand in its central ring for 16 seconds.
- Only enemy shapers can interrupt a capture, by hitting you or by standing in the ring.
- A captured well pays your team, then locks for four minutes.
- On Anshavar Pass (`MM_Map_v3`), the one-lane map, each team has one gold mine instead, on an island behind its base: it is full of workers from the start, pays your team from the first minute, and no shaper can reach it, so it is never captured.

**Jungle.** Creep camps respawn after you clear them.

- Killing the big creature of a buff camp gives you its buff for 150 seconds: Green for Power, Blue for Haste or Orange for armor.
- **Each buff has its own icon** on your buff bar, with its seconds left: the same icon tinted green for Green, blue for Blue, orange for Orange and violet for the parasite's buff. Blue's short haste after a cast and Orange's damage reduction stacks show as paler versions of their buff's icon. (The original game gave all of them the same icon.)
- **Camp icons on the minimap** show what your team knows. Every camp gets its icon when it first spawns. When your team kills a camp or sees its last creature die, its icon goes away for your team and comes back when the camp respawns. A camp the enemy cleared out of your sight keeps its icon until your team sees it empty, so an icon can be out of date. Spectators see every camp as it really is.
- The **parasite** in the middle of the map becomes attackable at 5:00 and only fights players who attack it. Once it fights, it attacks the shaper next to it, or else the nearest within its reach; from 15:00 every fifth attack is a fire breath, and from 25:00 a fire breath or a barrage of orbs in turn. While it lives, its red mark shows in the middle of the minimap.
- Killing the parasite pays your team. A kill at its later stages gives your team a big buff and strong Strider minions in your waves for a few minutes.

**Fog of war.** You see what your team's units, towers and wards see.

- Walls block vision.
- Tall grass hides whoever stands in it from anyone outside it, until they use an ability. This holds for the bots too: a bot doesn't attack, chase or run from a shaper it can't see in grass or in the fog of war; it walks to where it last saw you.
- Stealthed enemies stay hidden even right next to you.
- An enemy fades in over a quarter of a second when your team starts to see it, and fades out when your team loses sight of it.
- An enemy's level and items show while your team can see that enemy.

**Death and respawn.** When you die the screen turns grey and your portrait counts down to your respawn. **View Death Recap** shows who hurt you. While you are dead your items' auras and heals stop (no ally gets Purity's heal or a Legendary aura from your body); they start again at once when you respawn. Effects that keep a count, such as Might's, carry on through a death.

**Passives.** Your shaper's passive ability and your role's bonus are always active:

- **Gladiator:** double gold for a last hit on a lane minion (12 + 12 for a melee minion at the start); a melee Gladiator also stores half the gold of nearby minions it didn't kill and gets it with its next last hit.
- **Hunter:** bonuses against jungle creeps.
- **Predator:** more gold and experience for kills and assists on enemy shapers, double gold from well workers.
- **Tactician:** double gold for being near lane minions when another player or a minion gets the last hit (4 + 4), and 20 gold for hitting an enemy shaper (once every 5 seconds for ranged and for melee hits).
- **How much your role has earned you:** hover your role icon at the bottom left of the HUD. Above the game's description of your role, its tooltip shows *Total Vim gained from <your role>* and, in green, the vim from each of the role's bonuses so far (a Tactician's ranged and melee hits apart), with a line under them. The numbers update while you hover. Only you see your own; other players don't, and a spectator's HUD has no role icon.

**Voice lines.** The shapers speak their kill, assist and banter lines as in the original. Emotes and quick-chat lines play for your team or for everyone.

**The end.** When a Guardian dies, the post-game screen comes up.

- **After a win**, click the loot bag to open it. The game then returns to the main menu by itself.
- **After a loss**, the game returns to the main menu after about 10 seconds and shows your After Action Review.
- Your win, Destiny, rewards and statistics are saved to your account.

**Idle kick.** After five minutes without any input in a match, the game warns you and then logs you out. Log in again to continue.

## After a match

When the game is back in the main menu it shows the **After Action Review**. Three tabs sit above it:

- **SCOREBOARD:** the game's own table of the match: every player's shaper, level, kills, deaths, assists, creeps, gold and items.
- **MATCH STATS:** the server's page of the match you just played, with more numbers than the scoreboard, or of the match you just watched as a spectator (titled *Watched match*). A match you watched isn't one of your matches: it isn't in your recent games or your profile.
- **RECENT GAMES:** your latest matches on this server. Click a match to see its page; click **RECENT GAMES** again (or *← Recent games* on the page) to get back to the list. The pages are the same as the home page's *Recent games* (below), in a smaller layout.

The two pages come from the server you are playing on, so they show the matches of that server only. Scroll them with the mouse wheel. The review stays until you go to another screen of the main menu; it can't be opened again later, but the home page's *Recent games* link shows the same list.

## The main menu

- **Your account** keeps everything between sessions: currencies, collection, perk pages, settings and match history. A new account starts with 10,000 Destiny and 100 Waypoints, and owns every shaper with its own look, the ward The Lantern and every announcer pack. Both currencies grow with every finished game. Other shaper skins and wards are bought with Waypoints (see *Waypoints and skins* below); a server whose operator switched that off gives every account every skin and ward, and 1,000 Waypoints to start.
- **Waypoints and skins.** A finished game pays Waypoints: 2.5 for each minute of the match (up to 45 minutes), 25 more for a win and 60 more for your first win of the day (UTC). A game without players on both teams pays half: practice, games against bots, and games that don't count for the Leaderboard. A game shorter than 10 minutes pays nothing, and neither does one you left before the end. So a 25-minute game against other players pays 62 lost and 87 won, and about ten games buy a skin (a shaper skin costs 750 Waypoints, a ward 400, unless the server sets other prices). Your balance in the main menu grows when you come back from the game. Such a game also has a small chance (one in 50 against other players, one in 100 in practice and against bots, unless the server sets another) to put a **ward skin** you don't own into your loot bag: it is yours at once and shows unlocked in the Collection when you are back in the menus (shaper skins don't drop). To buy, open the **Collection**: a skin or ward you don't own shows a lock and its price; click it and **Buy** it with Waypoints, and it is yours at once, also in your next shaper select. The locks and the Buy button need a game set up by this release's `Start-Client.exe`; in a game without them every skin looks unlocked, but shaper select still offers only the ones you own. A skin the server holds back (a reward or an operator's test skin) can't be bought and stays hidden unless you own it. Destiny can't buy skins, and Waypoints can't be bought with money. The same holds on **This PC**, where your games pay Waypoints too (games against bots at half the rate); the custom skins there are all yours.
- **Home** (the page you see after logging in, and again when you click the Dawngate logo) shows what the server is doing right now and offers one way into a match: when players are queuing for PvP it says how many and when their match starts (bots fill the empty seats), and **Play >** takes you to the queue; when someone has an open custom game with free seats, it shows that game and **Browse games >** opens the game browser; otherwise **Play >** leads to a practice match against bots. Below that: how many players are online and in matches, the matches running now, the open custom games, the last five results with their shapers, notes about the server (such as Halloween decorations or Anshavar Pass in custom games) and links to your Collection, Profile, the Leaderboard, Lore, Help and your recent games. The two boxes on the left open the project's GitHub page and a Discord server in your own browser. It updates itself every 10 seconds.
- **Recent games** (on Home: *Recent games* above the last results or at the bottom left, or click a result's *Read More* to open that match): every match played on the server, newest first: practice matches (alone or with a group), PvP matches and custom games of every kind. A custom game its creator made *Unrated* in the lobby is marked *unrated*. A match that ended before anyone won isn't listed, unless it had run at least 15 minutes when its players left it (see *Profile* below).
  - The tabs at the top choose the mode: **Practice** (practice matches alone or with a group), **Standard** (PvP matches and custom games with the standard rules), **Draft** (custom games with the Draft rules), **Custom** (custom games with any other rules) and **All Modes** (the default). A custom game's row names its type after *Custom game*.
  - *My games* lists yours, *All games* everyone's; each row shows the result, the mode, the map, the length, how long ago it ended, your shaper and role, your kills, deaths and assists, creeps, level and gold, and both teams' shapers. Narrow the list further by win or loss, or by shaper (both among the games loaded so far); **Load more** fetches older games of the chosen mode.
  - Click a game for its statistics, in tabs: **Overview** (both teams' scoreboard, with each player's items), **Items** (each player's items at the end and the purchases), **Damage** (dealt by type and by target, taken, and by source: basic attacks, each ability, items, battle spells, Spiritstones), **Healing**, **Vim & XP** (by source, and each role's bonuses), **Crowd control** (caused and endured, by kind), **Vision & objectives** (wards, wells, structures) and **Timeline** (the gold lead, each player's gold, experience, creeps and level by minute, and the kills and objectives in order). Hover an item's icon for its tooltip, as in the game's shop: its cost, stats, passives and active. A statistic the server didn't record for a match says *Not recorded for this match*: older matches, and matches from a server without the detailed statistics, show only the scoreboard.
  - *< Recent games* goes back to the list, *Home* (at the top right) back to the home page; the Dawngate logo doesn't leave this page. Players' names show unless the server's operator turned them off; then you see your own name, and only your own list or everyone's games without names.
- **Collection:** your shapers, skins and so on. A shaper's details show all its skins in a row, the default one first. You buy Spiritstones (perk shapes) and Sparks (gems) here with Destiny. Its category **Items** (near the bottom of the menu) shows the match items, to plan a build before a match. It has check boxes: *Basic*, *Advanced*, *Legendary* and *Consumables* choose the kinds shown (none of them checked shows all four), and the item shop's filters below them (Power, Haste, Armor and so on) grey the items without every checked filter; unchecking the last box brings back the Collection's welcome page. Each item is a card like the Collection's others, six to a row, cheapest first, with its icon, name, kind and group (Offense, Defense or Utility); point at a card to see its price in vim (the item shop's vim flame and the number). Click a card for the item's details: its stats, its passive and active effects as the shop describes them, and its route, the items it builds from and into, drawn as in the item shop; click one of them to open it in turn, and click outside the panel or its close button to close it. While items are shown, the search field greys every item that doesn't match what you type (its name, kind, group, stats or passive names), and *Sort by* sorts them by kind and cost, name or cost. The category **Spells** below *Items* shows the battle spells on tall cards, like the Spiritstones: *All spells*, *Utility*, *Offense* and *Defense*, each spell's icon as large as in the Spell Book; point at a card to see that it is a spell and its group, click it for its description and cooldown. The search and *Sort by* work for spells too; the item filters don't apply to them. Greyed items stay in their place and still open their details. The Collection's own *Filters* category applies only to your collection. Picking one of the Collection's own options (such as *Shapers*) shows your collection again.
- **Loadouts:** your perk pages. Drag a Spiritstone onto the grid, then fill its sockets with Sparks from the *Sparks* tab, and click **Save**. The list above the board says whose loadouts the numbers 1 to 10 are: **All shapers** has the ten you can use with every shaper, and each shaper has ten more that only that shaper can use. In shaper select a shaper's own loadouts are listed once they have a Spiritstone on them. (A server can turn the shapers' own loadouts off; the list isn't there then.)
  - A page only counts in a match when every socket of its Spiritstone holds a matching Spark.
  - Your first page, **Starter**, comes filled: the Blue Spiritstone of Vigor on the left half of the grid, the Green Spiritstone of Bravery at the top right and two Red Spiritstones of Fervor sharing the bottom-right square, with a Spark in every socket (Health +108, Power +9, Haste +4, Armor +4). Every account owns these Spiritstones and Sparks, also on a server where new accounts start with only the basics. Change or clear the page as you like; once you have saved a page, the server leaves your pages alone. An account from before this page existed gets it at its next login, but only if it has never saved a page.
  - You have all 10 pages from the start: the tabs **1** to **10** beside the page's name. Pages 2 to 10 are empty until you fill them; an account from before this gets the missing pages at its next login and keeps its own. (On a server whose operator set fewer, a **+** after the tabs buys another page, up to 10.)
  - Six Spiritstones that were never in the live game (Vanguard, Savant, Piledriver, Colossus, Spellweaver, Marauder) aren't offered, and a few unfinished or duplicate skins and two ward skins can't be picked. If one of your pages used such a Spiritstone, it leaves the page at your next login; its Sparks go back to your collection.
- **Item sets:** your own lists of items for the shop in a match, up to five for each shaper. They are on the **Loadouts** screen, in the tab **Items** beside *Spiritstones* and *Sparks*.
  - Pick the shaper in the list above the set, and one of the five sets with the tabs **1** to **5**. A tab you haven't used shows a copy of the shaper's recommended items to start from. Nothing is stored before you click **Save**.
  - The list on the left holds the shop's items with their prices. Drag an item onto a heading, or double-click it to add it to the heading you used last. **Filters** opens the shop's filters: they grey the items without every checked one.
  - In the set, drag an item to another place to move it. Right-click it, or drag it out of the set, to remove it.
  - Click a heading to rename it. **Add heading** adds one; right-click an empty heading to remove it. The set's own name is in the field above it.
  - A set holds up to 16 items under up to 5 headings, and the same item may be in it more than once. A name has up to 24 characters, a heading up to 18. The number of items stands below the set, and what they cost together on the right, under the details of the item you clicked last.
  - The star **Opens in the shop** marks the set the shop opens with, one for each shaper. Save the set first; a click on the star then counts at once, and a second click takes the mark away.
  - **Save** stores the set. **Clear** takes all items out; saving a set without items deletes it. **Undo** and **Redo** go back and forth through your changes. When you go to another set or shaper with unsaved changes, the game asks whether to save them.
- **Leaderboard:** the server's top 200 players by skill rating, among those with at least 10 rated games who played at least 3 rated games in the last 28 days (the server's operator can change the numbers). Rated games of every type count for those 3, on every tab. If you stop playing for a while you drop off the list, keeping your rating, and you are back once you have played 3 rated games within 28 days again. A game is rated when it is a PvP game (queued alone or as a group) or a custom game, it ended with a winner, and both teams had the same number of human players, at least one each; bots filling the other seats don't count, so a 2 v 2 of players with bots is rated, a 2 v 3 isn't, and a game of players against bots only isn't either. Practice games (alone or with a group) are never rated. A game on a map with its own kill race or time limit, or with a win condition chosen in the lobby, is never rated either and doesn't count for the wins (a map that only changes balance values, such as gold or the death timer, is rated as usual); it still shows in Recent games, with the map's rules as a small tag on its row. Every player starts at 1500; a win against a stronger team gains more than one against a weaker team, and a new player's rating moves faster than a settled one's. If you leave a match early, you keep your team's result. The games column shows your rated games and wins, and the **Rating** column at the right each player's rating (empty for a player with fewer than 10 rated games; no such column on a server that shows no ratings). Your profile counts every finished game but custom games set to *Unrated*. The arrows show how a rank changed since the start of the day (UTC). Each game type has its own rating and its own tab, directly above the table: **Standard** (PvP games and custom games with the standard rules), **Draft** (custom games with the Draft rules) and **Custom** (custom games with any other rules); a rated game changes only its type's rating, and the 10 rated games count per tab. On a server whose mods have rated games, a fourth tab, **Mods**, shows the board of one mod at a time (a custom game with a mod is rated only on its mod's board); with two or more mods, the arrows beside the mod's title step through them. Point at the small (i) beside the title, or click it, to read which games the shown tab ranks. The Leaderboard opens on Standard after each login; your profile box always shows your Standard rating. A server can also rank by wins instead (the operator's choice): then every PvP and custom game counts, whatever the teams, and the screen's text still describes the rating.
- **Profile:** your career, recent history and all-time statistics, or another player's (search for a name). *Career* lists every shaper with its games, wins, losses and win rate: scroll with the mouse wheel or the bar, and sort with **Most played** and **Win rate** (the pure percentage, so a shaper with one game that was won stands at the top). A row of tabs above the panels picks the games they count: **Practice** (practice matches, alone or as a group), **Standard** (PvP games and custom games with the standard rules), **Draft** (custom games with the Draft rules), **Custom** (custom games with any other rules) and **All Modes**, which the Profile shows after each login. Every finished game counts, rated or not, also a custom game its creator set to *Unrated* (games played before this was changed were added). A game you leave before its end (you close the game, lose the connection or leave the match) counts as a loss for you, even if your team wins later, when the match ends by a surrender or the Guardian's death or has run at least 15 minutes. A practice match or a custom game against bots ends when you leave it: after 15 minutes it counts as a loss too, with no rewards and no account XP (in the statistics; the server usually doesn't learn which shaper you played in it, so career and recent history leave it out); before that it counts nowhere. A game all its players leave within about a minute of each other (say to restart after a crash) counts for nobody. Leaving before the match itself begins (in the lobby, while loading or in shaper select) counts nowhere, and a match you only watch never counts. A rated game's skill rating still follows your team's result. The type tabs count the games the server has kept in its match history; All Modes counts every game since your account began, so on a server that is older than its match history it can show more games than the four types together.
- **Wins** show on the trophy at the top right.
- **Your rating** shows in the profile box at the top right, above your name ("Rating 1532"), once you have 10 rated games (the same number the Leaderboard needs). Before that the box shows none, and a server may choose to show no ratings at all. It updates when you come back to the main menu after a rated game. In a custom game's lobby each player on the Mortal or Spirit team shows their rating the same way, after their wins ("Rating 1532"; spectators show no wins and no rating): the rating of the lobby's game type, which changes when the creator changes the rules.

## Playing with other people

Everyone on a server needs their own account. The ways to play together:

- **The solo queue:** on the **VERSUS** tab, click **QUEUE SOLO**. The server waits 90 seconds for other players, and at least 30 seconds after the last one joined, then starts a match (at once when all ten seats are taken; at most about five and a half minutes). Bots fill any empty seats, and they don't go easier on you here. **CANCEL MATCHMAKING** takes you out of the queue.
- **A party:**
  1. The leader clicks **CREATE A GROUP**, then the add-players icon below the team list.
  2. The leader types the other player's name (shown at the top right of their main menu) and clicks the small person-plus icon.
  3. The invited player gets a **Matchmaking Invite** at the bottom right and clicks **YES**.
  4. The lobby has its own chat. **QUEUE AS GROUP** (leader only) puts the whole party on the same team.
- **Preferred Region:** on a server with matches in more than one region (for example *Europe* and *NA (Virginia)*), the play screen shows **PREFERRED REGION** at the bottom left with a list of the server's regions; click it and pick yours. Every account starts on the server's own region, and your choice stays with your account. A custom game you create and your solo practice run in your region; a practice group and a queue match run in the region most of their players prefer (a tie goes to the server's own region), and everyone queues together whatever their region. The choice can't change while you are in the queue. A group lobby shows each member their own Preferred Region at the bottom left; it is changed on the play screen, not in the lobby. A custom game's lobby says where it runs (*Server: NA (Virginia)*), and the game list's Region column names it too. If that region's server is down when you create the game, it runs in the server's own region and the lobby says so (*NA (Virginia)'s server isn't available right now, so this game runs in Europe.*). A server with one region shows no choice.
- **Chat rooms:** the speech-bubble icon at the bottom right of the main menu lists the server's public rooms (for example *General*, *Looking for group*, *Matchmaking*). Double-click a room to join it; its window waits as a tab in the bottom bar: click the tab to open it, the X to leave. A tab lights up when a new line arrives and goes dark again once you open it. You join *Matchmaking* (and any other room the server opens by default) by yourself at the login. In *Matchmaking* the server posts who is queuing for PvP and when the match starts, and each new line there plays the game's notification sound (also while the game is in the background), so you can wait in another window and hear when someone queues; your own lines and the lines shown when you join stay silent. To silence it, close the *Matchmaking* tab (until your next login) or use the game's sound options. Room lines don't show during a match.
- **Messages from the server:** the server's admins can send everyone online a short message, for example about an upcoming update. It comes from *System*: in the menus and lobbies in the chat's *System* tab and as a notification at the bottom right, during a match in the match chat, and then as a notification when you are back in the main menu. *System* lines that come during a match (such as the rules line) show only in the match chat; no *System* tab from the match is left in the bottom bar afterwards.
- **In the match:** everyone sees and fights each other as in the original. Press **Shift + Enter** to chat.
- **Surrender** (queue and custom matches, not practice): from 20 minutes on, choose **SURRENDER GAME** in the gear menu or type `/surrender`.
  - Teammates vote with **Yes**/**No** or `/surrender`/`/nosurrender`.
  - Two thirds of the team must agree.
  - After a failed vote, your team must wait five minutes before the next one.
- **Karma:** after a queue match, give karma to other players with the green button next to their name. Each karma vote you receive adds to your loot bag.
- **If your game crashes or you close it** during a match, your shaper stays in the match. Start the game again and log in, then click **Rejoin** in the main menu.
  - **LEAVE CURRENT MATCH** in the gear menu works the same way: you can rejoin later.
  - If every player of a team stays away for 60 seconds, that team surrenders.
- **Custom games:** under **CUSTOM**, **CREATE GAME** makes a lobby with a name and an optional password; **BROWSE GAMES** lists the server's games (a padlock marks a password), with **JOIN GAME** and **SPECTATE GAME**.
  - In the lobby, **Join Mortal Team**/**Join Spirit Team** and **Join as Spectator** switch your side. The game's creator (the crown) can kick a player with a right-click on their slot and starts the game with **Start Game**. The creator's **balance** button (at the bottom, beside the add-players button) splits the players into the two teams with the closest average skill rating (the Leaderboard's rating; a player without rated games counts as 1500); spectators stay spectators. Known issue: the lobby doesn't redraw after it yet and keeps showing the old teams.
  - **Ready check:** every player on the Mortal or Spirit team except the creator has a **READY** button where the creator has Start Game; a click marks you ready (the button then reads **NOT READY**, to take it back). Every player's slot shows a check box and *READY* or *NOT READY*. The creator's **Start Game** stays greyed, with the count beside it (for example *1/3 ready*), until everyone on the teams is ready; it starts the game as before then. Spectators never need to be ready, the creator is ready by starting, and a lobby with only the creator starts at once (bots fill the seats as before). Moving to the other team, to the spectators, or leaving and rejoining sets you back to not ready. A player whose game was set up before the ready check (or with another setup) has no button, no marks and doesn't hold up the start.
  - **Match rules:** above the Spirit team the lobby shows the game's rules under **MATCH RULES**: its type, *Standard*, *Draft* or *Custom* with its rules in words (such as *Custom: All Random, Shop on Death*), whether the game is *Rated* or *Unrated*, and whether bots fill the open seats. The creator's **CHANGE** opens the rules over the teams: choose **Standard**, **Draft** or **Custom** at the top. Standard has the **Fill open seats with bots** and **Rated** boxes, Draft only **Rated** (a draft has no bots), and Custom one column of choices per category (shaper pick, shaper pool, shop access, item pool, win condition) plus both boxes; **DONE** closes it. A game is rated unless its creator unticks **Rated**; an unrated game changes nobody's rating and shows as **[Unrated] <name>** in the browser. Everyone sees a change at once, and it sets every player back to not ready. A choice the server can't play (for example an option the bots can't play yet while bots fill the seats; such options are dimmed) shows in red with the reason in the rules, the summary says *Incompatible match rules!* in red, and **Start Game** stays greyed (*See the rules*) until it is changed. Once the game starts, the rules can't change any more. In the match, the shop refuses what the rules don't allow (Shop on Death, an item pool such as *Lightning items only*: Time, Energy, Chaos, Potency and Resonance; potions, flasks and battle spells are always allowed), and says why above your shaper and in your chat window. The browser shows such a game as **[Draft] <name>** or **[Custom rules] <name>** (or by the name of another preset of the server, such as **[ARAM]**), and as **[Bots] …** whenever bots fill the open seats; on a server that fills every custom game with bots, a new game starts with the bots on (and **[Bots]**), and CHANGE can turn them off. About 10 seconds into the match, everyone in it gets one *System* line in the chat with the rules, such as *Rules: All Random, Shop on Death*, with *(Unrated)* after it in an unrated game (none in a rated standard game). A rated game counts in its type's rating: Standard, Draft or Custom (a Custom game whose choices are exactly the standard or the draft game counts as that type). **A map's own rules:** a map can bring rules of its own, which nobody can change in the lobby: a kill race (the first team to that many kills wins), a time limit (the team with more kills when time runs out wins; a tie goes to sudden death, where the next kill wins), a starting level for everyone, and its own balance values. The browser shows a kill race or a time limit before the game's name (**[Race 20]**, **[15 min]**, **[Race 20/15m]**), the lobby's rules show the map's rules, and **Rated** is off with the reason when the map has a kill race or a time limit. The *System* line then also names the map's rules (*Rules: Draft · Map: First to 20 kills wins; everyone starts at level 6 (Unrated)*), in practice and PvP games on such a map too. A game can't start on such a map when its match host is too old to play these rules (the lobby says so); a practice or PvP game there is played without them, and the System line says so. Results name such an end: *Team 2 won the kill race 20–17*, *won on time 12–9*, *won in sudden death*; leaving before such an end counts as a loss, as with the Guardian or a surrender. **The lobby's win condition:** on a map without a victory of its own (the standard map included), Custom's **Win condition** column chooses how the match is won: *Guardian only* (the usual game), *Kill race 10*, *20* or *30* (the first team to that many kills wins), *Most kills after 15 min*, *Race 20 or 20 min* (the first to 20 kills, or the team with more kills after 20 minutes), *First Binding* (the first team to destroy an enemy Binding wins) or *First to 3 Bindings*. Destroying the enemy Guardian or a surrender still ends the match as always. Any choice but *Guardian only* makes the game unrated (**Rated** is greyed with the reason; the game still shows in the match history) and puts its short form before the game's name in the browser (**[Race 20]**, **[15 min]**, **[Race 20/20m]**, **[Bind 1]**, **[Bind 3]**); the *System* line names it (*Rules: First Binding (Unrated)*). On a map with its own kill race, time limit or Binding race the map decides: the column is greyed, with the reason in the editor's last line. **A suggested setup:** a map can suggest the rules its custom games start with (for example *Custom: All Random, First Binding*), and a server can start every lobby with rules of its own choice; the lobby then opens with them instead of Standard, and its creator can still change them. **Your last settings:** a custom game you create opens with the settings of the last custom game you created and started: its rules (Standard, Draft or your Custom choices with the win condition) and **Rated** or **Unrated**, on any PC you log in from. A map's suggested setup still wins for the rules; a setting that can't be played in the new game (for example an option the bots can't play yet, or a win condition on a map with its own) goes back to its default, and the others stay. The bots aren't remembered: the create dialog's checkbox decides them each time. A lobby you left without starting changes nothing. A server may also have presets of its own: the browser shows a game whose rules are exactly one of them by its name (**[Bind Brawl] <name>**), while the lobby's rules show it as Custom with its choices.
  - **Draft** (the shaper pick *Draft*, without bots): the creator's **Start Game** opens the draft board over the teams. It runs in four phases:
    - **Roles** (20 seconds): every player chooses a role, Gladiator, Tactician, Hunter or Predator, from the four role icons. Your team sees your role on your row; the enemy never does. You can change it until the draft ends, but you need one before you can select, ban or pick a shaper. Click the role tag on your own row to choose again.
    - **Who starts:** when the draft begins, a coin flip decides which team starts. That team has the first ban and the first pick.
    - **Bans:** each team's top player in the lobby bans two shapers, the teams taking turns from the starting team.
    - **Picks:** the teams pick in the order 1, 2, 2, 1, 1, 2, 2, 1, 1, 2, where 1 is the starting team. Each team's pick order is shuffled when the draft begins: the board lists your team in that order, so the player on top picks first. **SWAP** (below) changes it. When a team has two picks in a row, both players choose and lock in at the same time.
    - **Trade** (up to 30 seconds, only for a team with at least two players): **TRADE** on a teammate's row offers to swap your drafted shapers. They accept or decline with **ACCEPT** / **DECLINE**. **READY** says you're done; the phase ends as soon as everyone is ready. Ready can't be taken back, and a ready player can't trade any more.
    - **The board:** it shows every shaper of the pool as a card, the bans and picks of both teams, and whose turn it is: the team on turn glows in its colour, and your own turn is marked in orange. The time left shows large in the middle, 45 seconds a turn.
    - **Selecting a shaper:** clicking a card selects it (your *hover*), on your turn or before it. Your teammates see your selection faintly on your row ("Basko?"), and you see theirs; the enemy sees none of it. On your turn click **BAN** or **LOCK IN**. A shaper you selected earlier is still selected when your turn comes, so one click locks it in.
    - **When the time runs out:** in your turn's last 10 seconds the board tells you what will happen. Your selected shaper is banned or picked for you if it is still free; without one, the ban is skipped and the pick takes a random free shaper.
    - **Swapping pick turns:** in the role, ban and pick phases **SWAP** on a teammate's row asks them to swap your places in the pick order; they get **ACCEPT** / **DECLINE**. A declined request can't be sent again to the same teammate in that draft.
    - **The board fits the window:** at 1024 × 768 and 1280 × 720 the cards become small square portraits, and BAN / LOCK IN stay inside the board.
    - **Music, sounds and chat:** the draft plays the shaper-select music for everyone in the lobby, from its start to its end. It doesn't follow the game's setting that mutes the shaper-select music (the lobby can't read it), and the draft has no switch of its own. You hear a notification when your turn (or your shared double pick) starts and a tick each second in its last 5 seconds; nothing plays on other players' turns. While you draft, the lobby chat switches to your team's channel by itself ("Switched to team"), so what you type reaches only your team. It switches back when the draft ends.
    - **Spectators** see the bans and picks as they happen, but no roles, selections or team messages.
    - **If a player leaves:** if a player on a team leaves in any phase, the draft is cancelled (the board says why) and the lobby opens again.
    - **After the draft:** the game starts by itself after the last pick (or the trade phase). Shaper select opens with your drafted shaper already locked in and your draft role already chosen (you can still change it); you pick your loadout and skin as usual.
  - **Call players:** the lobby's creator has this button at the bottom left. It tells players who are waiting for a game: with a notification when their launcher is in the tray, with a line in the *Matchmaking* chat room when they are in the game's menu. The number on it says how many it reaches, from 3 players up. When somebody follows, everyone in the lobby sees "Kara is on the way". It works while others can join (not in a private or full lobby) and once every 10 minutes. The message names you, the map, the mod and the seats, not the lobby's title. A server can have it switched off.
  - If the creator leaves the lobby, the game closes for everyone.
  - **Fill open seats with bots**, a check box in the CREATE GAME dialog (under the password field), has bots take every seat no player holds when the game starts. The browser and the lobby then show the game as **[Bots] <name>**. The box starts unticked each time the dialog opens. A name too long for the markers the dialog adds is shortened: to 25 characters with the box ticked; when the dialog has a map list (below), to 27 without the box and 21 with it.
  - Without the check box, empty seats stay empty unless the server's operator has bots fill them in every custom game.
  - **Another map:** when your game has the files of **Anshavar Pass** (`MM_Map_v3`, the unfinished one-lane map), the CREATE GAME dialog's *Map:* line is a list: **The Dawngate** or **Anshavar Pass**. Pick the map there; the browser and the lobby then show an Anshavar Pass game as **[Pass] <name>** (with bots **[Pass] [Bots] <name>**), and the lobby's map line and the browser's Map column say **Anshavar Pass**. The list shows Anshavar Pass when your game has its files and the server you logged in to offers it; on a server that doesn't, the dialog says *Map: The Dawngate*. (A server of an older release doesn't tell its maps: there the list shows Anshavar Pass whenever your game has its files, and a pick the server doesn't offer is played on the server's map, without **[Pass]**.) Picking **The Dawngate** plays The Dawngate even on a server whose own map is MM_Map_v3. Without the map's files the dialog says *Map: The Dawngate*, as the game always did. (Ending the game's name with `~#mm` or `~#sm` picks the map too, and a tag you type beats the list's pick; the list does that for you.) Every player of such a game needs the map's files in their game (`game\Data\zz_MM_Map_v3.snap`): `Start-Client.exe` makes them from your game's own files at its first start, so play with the release your server runs. The server keeps a game it can't be sure has them (an older release) out of such games: joining one shows *Dawngate is unable to continue. Please close the client and re-run the launcher. Error Code: 01310004*, with the reason as a *System* line in the chat, and a game you create plays on The Dawngate instead. Restart the game with the server's release of `Start-Client.exe`. On Anshavar Pass each team's waves are joined, from the fourth minute and then every two and a half minutes, by one big creature that walks the lane: first a boar, then a flocklord, then deer. They hit hard and pay well; the flocklord's and the deer's killer also gets a buff.
  - **New maps:** a server can offer maps made for the project, such as *Test Ring*. Each comes as a map package, a folder with a `map.json` (for example `CM_Ring`); the release comes without any. **The server hands you its maps:** the launcher lists them, and **Play** downloads the ones that are switched on and missing (or have another version), checks them, puts them into the `maps` folder beside `Start-Client.exe` and builds them into your game before it starts. Your game has room for a few maps at a time; when the maps you switched on don't fit, the launcher says how many to switch off. **Without the launcher** the download happens at your login: `Start-Client.exe` downloads the package from that server, checks it and puts it into the `maps` folder. Its window says so: *Test Ring from <server>: downloaded and checked …; close the game and start Start-Client.exe again to install it*. The game can't take a new map while it runs, so close it and start `Start-Client.exe` again: it builds the map's files into your game (about a second per map), and the CREATE GAME dialog's map list then shows the map on a server that offers it. On a server you played on last, that restart isn't needed: each start of `Start-Client.exe` first asks that server for its maps (and skins) and builds what it downloads into your game before the game starts (*Coming back to a server needs no restart* under [Custom skins](#custom-skins)). Maps come only from a server whose key you trusted at your first login to it, and only what that server offers. `map_download = off` in `Start-Client.ini` turns the downloads off; then, or for a server that doesn't hand out its maps, get the packages from the server's operator and copy each into the `maps` folder yourself. A map you made or copied in yourself is never replaced: when a server has another version of it, the window says to move your folder out of `maps` to get the server's. A downloaded map stays in `maps` when a server stops offering it; delete its folder to remove it. The browser and the lobby's title show such a game with the map's prefix, for example **[Ring] <name>**. The lobby's map line and the browser's Map column name the map (for example **Test Ring**); a map whose package you don't have has an empty Map column. Without the package, or with another version of it than the server's, you can't join a game on that map or queue for it (the same *Error Code: 01310004* as for Anshavar Pass), and a game you create on it is played on The Dawngate; a *System* line in the chat says which. With another version, the CREATE GAME dialog leaves the map out of its list (a server of an older release can't tell it the version, and there it is still listed).
  - **Mods:** on a server that offers mods, the CREATE GAME dialog has a **Mod:** line under the map: **None** and the server's mods that your game holds (the launcher's *Mods*). A mod changes the game on top of the map: its rules, how abilities rank up, the shapers' health, the maps it is played on. A mod the picked map doesn't allow is grey, *<title> (not on <map>)*, and can't be picked. A mod that brings its own maps adds them to the map list while it is picked. When you click **Create**, the dialog tells the server your pick first; if no answer comes within two seconds, it says *No answer from the server: the game is created without a mod.* and creates the game without one.
    - The browser shows the game as **[<mod>] <name>** (after a map's prefix, such as **[Pass]**), and the lobby's **MATCH RULES** show **Mod: <title>**, with its description when you point at it (the creator's **CHANGE** shows it in full).
    - If the server can't play the mod in your game (your game lacks it or has another version, or lacks the game update the mod needs), the game is created without it: a *System* line says why and what to do, and the lobby shows **Mod: none**. A player whose game lacks the mod can't join the game ([troubleshooting.md](troubleshooting.md#mods)).
    - Early in the match the chat shows one *System* line for the mod: *Mod: <title>*, with *(Unrated)* when the game doesn't count on the mod's own board: when it was made unrated, plays a kill race, a Binding race or a time limit, or has more players on one team than on the other (bots filling the open seats don't change that). What the mod changes is in the lobby.
    - When an ability has more ranks than the ability bar has pips (five for Q, W and E, three for the ultimate), the bar shows one pip less for each extra rank: an ability with one rank more than usual shows no pip at rank 1 and five at its top rank.
  - **In shaper select the bots wait for the players**, in custom games as in practice games and in queue matches with bots. Their rows show *BOT 1*, *BOT 2* and so on, still selecting, so every shaper is free for you. Pick and lock in your shaper and say which role you want: tick it under **Preferred Roles** before you lock in, or click its role card on the next page. Once every player has locked in and said a role (or 10 seconds after the last lock-in), the bots draw their shapers and roles around you: none takes a shaper a player of its team picked, and none takes your role. For example, if you play Petrus as the Hunter, your team gets no bot Hunter. If you don't say a role, the bots guess it from your shaper's usual role. The bots then pick one after another and show their roles, and the enemy team's picks stay hidden until the match starts.
- **Spectating:** a spectator sees both teams and the whole map, and can also join a game that is already running. If a spectator's game closes, **Rejoin** in the main menu brings them back. Spectators don't keep a game going: once the last player on the Mortal and Spirit teams has left a running custom game, it ends for its spectators too (bots or not), and they are back in the main menu.

### The project's public server

`opendawngate.com` is the project's own server, run by its maintainer for everyone. A release's `Start-Client.exe` puts it into your server list at its first start and selects it, so you can play there without typing an address:

1. Click **Log in** and type a new login name and a password of 8 or more characters that you use nowhere else: that makes your account. Then click **Play**.
2. If the launcher says *Not reachable* (you have no internet connection, or the server is down), nothing is broken: try again later, or select **This PC** or add another server.

There is no key to review for it: the release carries this server's key and trusts it from the first start, unless you trusted a key for `opendawngate.com` before. If the launcher ever says *Key changed* for it, don't log in: see [troubleshooting.md](troubleshooting.md).

It is put into your list only once, and only into a list without servers of your own: a list you already have stays as it is, and if you remove it, it doesn't come back (add it again with **Add a server** and `opendawngate.com`). A `Start-Client.ini` that names a server, such as the one in a server's ready package ([hosting.md](hosting.md#hand-out-a-ready-package)), keeps its server instead.

### Playing on someone else's server

Ask the server's operator for its address. You don't need to run `Start-Server.exe`.

Every server, on the internet or on your home network, is reached through its encrypted tunnel, and you pick it in [the launcher](#the-launcher):

1. Click **Add a server**, type the address (an IPv4 address such as `203.0.113.5` or a host name, with `:<port>` if the operator's tunnel port isn't 42128) and, if you like, a name, then click **Add**. The server is added once it answers. `Start-Client.exe 203.0.113.5` adds it too.
2. Click **Review key** and compare the fingerprint with the one its operator gives you. Only if they match, click **Trust this key**.
3. Click **Log in**, then **Play**. The launcher opens with this server selected from then on.

If the operator hands you the whole key (64 hex digits, shown in the server's window), start `Start-Client.exe <address> --gateway-pin <key>` once instead: the key is trusted without the question.

#### Signing up

Each server has its own way to make accounts (the launcher's *Log in* shows what the selected server offers):

| Sign-up | Meaning |
|---|---|
| **open** | Your first login with a new name makes the account, with the password you type. |
| **invite only** | Sign up first, with an invite code from the operator, on the server's sign-up page. |
| **closed** | Only the operator makes accounts: ask them for one. |
| **no password** (This PC) | Any login name logs in with any password. |

To sign up, select the server in the launcher, click **Log in**, then **Create an account**: your browser opens that server's sign-up page, before you have ever logged in there. **Forgot password** opens the server's own page the same way. (On the game's login screen, without the launcher, they are *Sign up now!* and *Forgot Password?*.) For a server whose key you haven't trusted yet, the page shows its key first: compare the fingerprint with the one its operator gives you, and only if they match, click **Trust … and open the page**. That trusts the key for your logins too. The links' pages come from `Start-Client.exe` on your PC, which reaches the server through its tunnel; they work only while it runs.

A login with a name the server doesn't know, on a server that needs a sign-up first, says *The login name or password you entered is incorrect. No account on this server yet? Make one first: Sign up now! below.* (A wrong password says the same: the server doesn't tell which names exist.)

- On a server's website you can also change your password, download your data or delete your account.
- If you forget your password, ask the operator: the server doesn't send e-mail.

#### Help check the rules

Nobody has the original game's rules any more: much of how this server plays is our best guess. If a server's website
has a **Check the rules** link, log in there with your game account. Each guess says what we assumed and what to look
for; watch a video of the original game (2014 to 2015, on YouTube) and say whether the guess looks correct or wrong,
with a note and up to three links, each with the time where it shows (a link with a time counts most). Other players
logged in there see your claim with your display name; you can change or delete it while the guess is open, and it
is deleted with your account. Once the evidence is clear, a guess is confirmed, or found wrong and fixed.

#### The server list

This is the list on the game's own login screen. You see it when you play without the launcher (`launcher = off`); the servers and their trusted keys are the same as in the launcher. **SERVER** above the login panel shows the server you are about to log in to: click it to open the list (**SELECT A SERVER**), click a server, then **DONE**, and log in. The first login to a new server stops with *New server key: check the fingerprint shown in the list, then log in again to trust it.*: compare the key, and only if it matches, press **LOGIN** again.

Each row shows a server's name, its address, its sign-up ([Signing up](#signing-up)) and its status. The status is checked again every few seconds while the login screen is open, so a server that goes down or comes back shows without a restart.

The first row is always **This PC**, the server on your own PC. It can't be removed. Logging in to it starts the server inside `Start-Client.exe` (or uses `Start-Server.exe`'s server when that runs in the same folder), and its key is never asked for: it is in your own folder. The server that `Start-Client.exe` runs has no passwords: any login name logs in with any password, and only your PC reaches it. Set `local_trust = off` in `Start-Client.ini` to have it check passwords like any server. While `Start-Server.exe` runs in the same folder, This PC is that server, which may have other players, so it checks passwords: an account you made on This PC without a password takes the password of your first login there from this PC (a login from elsewhere is refused).

| Status | Meaning |
|---|---|
| **starts at login** (This PC) | The server on your PC isn't running yet. Your login starts it; the first time it also sets up its copy of the game. |
| **setting up, 45 %** (This PC) | The server's copy of the game is being made. Your login waits for it. |
| **starting** (This PC) | The server on your PC is starting. |
| **didn't start** (This PC, red) | The server on your PC couldn't be set up or started: the `Start-Client` window says why. The next login tries again. |
| **online, 23 ms** (green) | The server answers with the key you trusted, in that many milliseconds. |
| **online, new key** | The server answers, and you haven't logged in there yet. Your first login shows its key, the second trusts it. |
| **KEY CHANGED** (red) | The server shows another key than the one you trusted. Logins are refused: see [troubleshooting.md](troubleshooting.md#logging-in). |
| **offline** (red) | Nothing answers: the server is down, or its address is wrong. |
| **no tunnel** | Something answers at that address, but not a Dawngate server with its tunnel on. |
| **added at login** | A server you added that couldn't be checked yet. Your next login to it checks it and adds it. |
| **not checked** | Not checked yet. |
| **other version** (red) | The server runs another release than your `Start-Client.exe`. Logins there are refused: see [Versions](#versions). |
| **version unknown** (red) | The server doesn't tell its version: it runs a release from before the version check. Logins there are refused. |

The sentence under the list says more about the selected server, its sign-up included (for a server of another version it names both versions instead). For an online server it names the server's version and key, a fingerprint of 16 hex digits such as `25edc74b8876bbbc`. For a new server, compare that fingerprint with the one its operator publishes: your first login there stops so that you can, and the next one trusts the key; every later login checks it. For a changed key, the sentence names both the key you trusted and the one the server shows now.

**Adding a server:** open the list, click **ADD SERVER**, type the address (an IPv4 address such as `203.0.113.5` or a host name, with `:<port>` if the operator's tunnel port isn't 42128) and, if you like, a name, then click **ADD**. ADD checks the server at once and adds it to your list without logging in: the login screen confirms with *The server was added to your list*, and a moment later the list shows its status, key and sign-up. Then sign up there, or log in: your first login stops with *New server key* while the list shows its key; compare it, and **LOGIN** again trusts it and logs you in. If the server doesn't answer, ADD says *The server you picked doesn't answer*: nothing is added, and the row stays marked **added at login** until a login to it succeeds. `Start-Client.exe <address>` adds a server too.

**Removing a server:** select it in the list and click **REMOVE**. The login screen confirms with *The server was removed from your list.* Its key stays remembered, so a server you add again is still checked against it. **This PC** has no **REMOVE**.

**Typing it instead:** the list puts the pick into your login name, and you can type it yourself. Each server has a tag (`a`, `b`, …; `Start-Client.exe` lists them in its window):

| Login name | Effect |
|---|---|
| `alex#b` | Log in as `alex` on the server with tag `b`. |
| `alex#pc` | Log in as `alex` on This PC. |
| `alex#+203.0.113.5` | Add that server (optionally `alex#+203.0.113.5=Friends` with a name) and log in there. |
| `alex#*203.0.113.5` | Add that server without logging in (what **ADD** does). |
| `alex#-b` | Remove the server with tag `b`. |

The server only ever sees `alex`.

**The list works with the mouse.** Tab moves between the login name and the password as usual, but doesn't reach **SERVER**: Shift+Tab from the login name goes to the game's **EXIT** button (Enter there asks whether to quit). Escape doesn't close the list; use **DONE**. With the list open, the arrow keys move the selection.

**Switching servers:** log out, or wait for the game's idle logout. You are back at the login screen with the list, and you can pick another server.

**The key check** makes sure you are talking to that server and not to someone else at the same address; a sign-up page asks for it too. This PC needs none (`Start-Client.exe` reads its key from your own folder), nor does a server whose key you got with `--gateway-pin`.

**A server without the tunnel** (its operator set `tunnel = off`, an option for developers) can't be in the list: start `Start-Client.exe <address> --tunnel off`, which plays on that one server directly and asks once whether the server's certificate fingerprint matches the one in its window.

#### Versions

Your `Start-Client.exe` and the server must be the same release: **any difference refuses the login**, and so does a server that doesn't tell its version (a release from before this check). The launcher marks such a server *Other version* and doesn't play on it. The login screen's list marks it **other version** or **version unknown**, and the sentence under the list names the server's version and yours. A refused login says *This server runs another version than your Start-Client, or doesn't tell its version*. The server checks it as well: it lets in only `Start-Client.exe` of its own release, and a `Start-Client.exe` from before that check gets *The server you picked doesn't answer* there.

- `Start-Client.exe --version` prints your version; its window shows it at the start too. A release's version is its name, such as `v0.6`.
- **Updates:** at each start a numbered release asks the project's GitHub page once whether a newer release is out, and if so the launcher says so before it opens: *Version v1.2 is available. You have v1.1.* Click **Update now** and it downloads the new release, checks every file, puts it in place of the old one and starts again by itself, with your folder, server list, keys, kept logins and settings kept. **Not now** goes on with your version this time. (Without the launcher, the question stands in `Start-Client.exe`'s console window.) Close `Start-Server.exe` first if it runs from the same folder. `update_check = off` in `Start-Client.ini` stops the question; without an internet connection `Start-Client.exe` just starts.
- To play on a server of another version, get the release it runs (ask its operator) and use that release's `Start-Client.exe`. You can unpack it into the same folder over the old files: `Dawngate-Data`, your server list and the trusted keys stay.
- **This PC** is never refused: it is the server in your own folder.
- Without the tunnel (`--tunnel off`), `Start-Client.exe` asks the server's version when it starts and doesn't start the game on a server of another version.

## Discord status

If the Discord app runs on the same PC, your friends on Discord see *Playing OpenDawngate* on your profile while the game runs, with what you do: *In the menu*, *In the lobby · PvP*, *In queue · PvP* with the time in the queue, *Shaper select · Practice vs bots*, *In match · PvP* with the match's time, *Post-game*, and *In a party (3 of 5)* when you are in a party. It never shows your name, your shaper or the server (with Join on, the button carries the server's address and key to the friend who clicks it, see below). A click on the logo opens the project's page on GitHub, a click on the status text the [community's Discord](https://discord.gg/Yhptg3QJUH). It clears when the game ends, and it follows Discord if you start or restart Discord while you play.

- To switch it off, put `discord = off` into `Start-Client.ini` (or start `Start-Client.exe --discord off`).
- Discord shows it only while *Display current activity as a status message* is on in Discord's *Activity Privacy* settings.
- The full list of what it shows: [reference.md](reference.md#start-clientexe-and-start-clientini).

### Join from Discord

A server you have never played on stops at the usual new-key message when you log in after clicking *Join*: anyone can publish a Discord status, so a click isn't enough to trust a server. Compare the fingerprint if you can, then log in again.

While you are in a party, a practice group or a custom game's lobby with a free seat and no password, your Discord friends see a *Join* button on your profile. A friend who clicks it gets the game's usual invite in your name (the leader's or the lobby owner's) and joins with *YES*:

- If the friend's game isn't running, Discord starts `Start-Client.exe` for them (after they started it once themselves).
- If your server isn't in the friend's list yet, it is added with its key and preselected; the friend logs in (or signs up) there, and the invite follows.
- If the friend is logged in on another server, a line in the game's chat asks them to log out and log in on yours.
- You can also post Discord's own *Invite to join* (the + button beside a channel's or a direct message's text field): anyone who sees it can join the same way while your party or lobby is open.
- The *Join* goes away when the party or lobby is full, while your party is in the queue and when the match starts (friends can still watch a custom game through its list).
- To switch Join off, put `discord_join = off` into `Start-Client.ini` (or start `Start-Client.exe --discord-join off`). Details: [reference.md](reference.md#start-clientexe-and-start-clientini).

## Custom skins

A server may offer **custom skins**: new looks for some shapers, made by the people who run it, beside the game's own skins. The project itself ships none.

- **The server hands you its skins.** The launcher lists them under the server (*A custom skin*, with a switch each), and **Play** downloads the ones that are switched on and missing, checks each against your own game files and installs them before the game starts: no restart. Skins come only from a server whose key you trusted, and only what that server offers.
- **Without the launcher,** the downloads happen at the login. When you log in to a server that offers skins your game lacks (or has in another version), `Start-Client.exe` downloads them through the tunnel, checks each against your own game files and keeps it only when it comes out exactly as the server's. Its window says so: *Kindra Example (kindra_example) from <server>: downloaded and checked into …\skins\kindra_example; close the game and start Start-Client.exe again to install it*. The game takes new skins only when it starts, so close it and start `Start-Client.exe` again: **one restart**. The game reminds you too: right after you log in, a *System* line in the chat and a notification (the envelope at the bottom right; click its row to read it) name the skins and maps your game lacks, for example *Your game lacks the custom skin Kindra Example. Close the game and restart Start-Client.exe to install it.* Skins your account neither owns nor can buy are counted, not named (*2 of this server's custom skins*). Skins come only from a server whose key you trusted, and only what that server offers.
- **Coming back to a server needs no restart,** also without the launcher. Each start of `Start-Client.exe` first asks the server you played on last (the one the login screen preselects) for its skins and maps, before the game starts: *asking <server> for its skins and maps before the game starts*, then the downloads, each ending *installing it now, before the game starts*. So when the server added or changed a skin since your last game, you have it in your next game. It waits at most 90 seconds; when the server doesn't answer, or runs another version, the window says so and the game starts as before (the login then tries again). Only the first visit to a server, or a server other than your last one, costs the one restart.
- **The skin page shows the skins your account owns.** On someone else's server that is up to its operator: a custom skin is for sale in the Collection when the operator priced it, granted to your account on the server's admin page, or free for everyone. A new account owns none unless it is free. On **This PC** every custom skin is yours.
- **A missing card** on the skin page means your account doesn't own that skin, or your game doesn't have it in the server's version (you didn't restart after the download, for example). Your saved choice stays for the next game.
- **A skin your game lacks** shows as the shaper's default skin: when someone else plays it, your game draws that shaper's own look, effects and name instead, so it never meets files it doesn't have. Everyone whose game has the skin sees it as usual, and its owner plays it. (On a server whose match hosts are of an older release, a skin one player's game lacks is offered to nobody in that game instead.)
- **The Collection shows a lock** on a skin your account doesn't own, with its price when it is for sale, in a game set up by this release's `Start-Client.exe` (which patches the game for the locks). A game without that patch shows every skin as *Unlocked*, as the 2014 game did; what you own still decides the skin page in shaper select.
- **The first start after the skins changed** rebuilds the game's cache of the Collection's pictures (`Documents\Dawngate1\portraits.snap`), which takes about half a minute in the background; the new skins' cards in the Collection get their pictures once it is done.
- **Joining a running game** or spectating one works whatever skins your game holds; a skin you lack shows as the default. Only on a server whose match hosts can't show the default is a join into a game that uses a skin your game lacks refused, with *Error Code: 01310004* and a *System* line in the chat that says which skin and what to do (usually: start `Start-Client.exe` again).
- **Turning one off:** switch it off in the launcher: it is never downloaded, and your game leaves it out on that server. Another player who wears it shows as the shaper's default skin in your game.
- **Turning all downloads off:** `skin_download = off` in `Start-Client.ini` (or `Start-Client.exe --skin-download off`), when you want no server's custom skins at all. `Start-Client.exe` then downloads none, and from its next start your game holds none of the skins a server handed you before: they stay in the `skins` folder, unused, for the day you turn downloads on again (no new download needed then). Skin packages you made or copied there yourself (folders without a `delivered.txt`) stay in your game. Every other custom skin shows as its shaper's default skin in your game, also on another player who wears it, and you can't pick one yourself, even one you bought. The login's notice then says nothing about skins (maps as before). **Other players aren't affected:** they still see and play their own skins.
- **Disk space:** a skin package is at most 64 MB. `Start-Client.exe` keeps at most 32 downloaded packages and 1 GB from one server, and 96 packages and 3 GB in all, in the `skins` folder beside it. Your game holds the skins of the server you play on, plus your own; the launcher changes them at **Play** (without it, switching between two servers with different skins costs a restart each time). A downloaded skin stays in the `skins` folder when a server stops offering it; delete its folder to remove it.

**Making your own skins.** A skin is a **skin package**: a folder named `<shaper>_<skin>` (for example `kindra_example`) in the `skins` folder beside `Start-Client.exe`. An empty folder is already a skin, a copy of the shaper's base skin under its own name; files in it change textures, colours, texts, the card, effect colours, or add pieces to the model. Every file and rule is in [the skin package format](development/skin-packages.md). Each start of `Start-Client.exe` checks your packages and builds them into your game; one that breaks a rule is left out with a line in its window that names the rule. Play them on **This PC**, where every skin of your folder is yours. To share a skin, give the folder to a server's operator ([hosting.md](hosting.md#custom-skins)); their server then hands it to its players. A skin you got from a server has a `delivered.txt` in its folder: `Start-Client.exe` replaces it with the server's version whenever that changes; delete that file to keep the folder as your own. A skin you made or copied in yourself is never replaced by a download.

## Making maps

The map editor makes new maps for the game. It is a window that the launcher opens: you draw the map from above, see it in 3-D, and play it against bots on **This PC**, without a server of your own. A map is a **map package**, a folder with a `map.json` (the map as text) and, if you paint the ground with your own pictures, a `ground` folder of PNGs; it holds nothing of the game, since every player's game builds the map's files from its own copy.

### Installing the map editor

1. Install the release, start `Start-Client.exe` and let it install the game ([Installing](#installing)). Click **Play** on **This PC** once, to be sure that the game runs.
2. Download the editor's zip, `OpenDawngateMapEditor-<version>.zip`, from the *Releases* page of [the map editor's repository](https://github.com/Aisoga/OpenDawngateMapEditor).
3. Unpack it **into the folder with `Start-Client.exe`**: open the zip and drag its folder `map-editor` there. (Windows' *Extract All…* suggests a new folder named after the zip; remove that last part of the path.) There is no program in it.
4. The launcher now shows **Map editor** under your servers, on the left. If it was open already, the entry comes by itself after some seconds.

**To update it,** close the editor, delete the folder `map-editor` and unpack the new zip in its place. Your maps are in `maps`, so they stay. The editor must fit your release: when it doesn't, the launcher says so ([troubleshooting.md](troubleshooting.md#making-maps)).

**From an older version** (0.3.0 and before), delete its folder `editor` and `Map Editor.cmd` as well. Your maps stay.

### Making a map

1. Click **Map editor** in the launcher.
2. **File > New Map from Template...** (Ctrl+N) starts from a map that already plays. Pick a template:
   - **CM_Ring** (*Test Ring*): two lanes round a ring, one well a side, a few bushes: the smallest complete map;
   - **CM_Grove** (*Test Grove*): two lanes with jungle camps, the buff camps and the parasite, bushes and the bots' ward spots;
   - **CM_Marsh** (*Marsh*): reshaped lanes, a pond with water, props and a painted ground;
   - or one of your own packages in the `maps` folder.

   Then give the map a **name** (letters, digits and `_`, for example `CM_Lagoon`: the package folder's name), a **display name** of at most 13 characters (what the game's dialogs and the lobby show), a **tag** (lower-case letters and digits) and a **prefix** for the game browser (for example `[Lagoon] `).
3. Edit it. The editor checks the map after every change and marks what the game wouldn't take.
4. **File > Save Map** (Ctrl+S) writes the package into `maps\<name>\` beside `Start-Client.exe`. Back that folder up. Closing the editor asks when something isn't saved. If the launcher itself ends meanwhile, the unsaved changes are kept, and the editor offers them when you open that map again.

The editor is laid out like the Warcraft III World Editor: menus, a toolbar, the minimap, one main view (2-D or 3-D, Tab) and the palettes Terrain, Doodads, Units and Lanes (T, D, U, L) docked on the right; Help > Keys and Mouse (`F1`) lists every key. Its own guide, `map-editor\README.md`, walks through every tool; `map-editor\docs\making-maps.md` explains what a map needs and every rule the check applies.

### Testing a map

Press **Test Map** (`Ctrl+F9`, the green toolbar button). It plays the map as it is saved: with unsaved changes it asks, and **Save and test** goes on. The editor checks the map, builds it into your game and starts the game on **This PC** with your map. The status bar at the bottom shows each step; the first test takes longer, because it also sets up the server's copy of the game.

You are logged in. Choose PLAY, then PRACTICE, then PRACTICE DAWNGATE: the practice match is played on your map, five against five with bots.

While the game runs, the button says **Test Again**: it closes the game and starts it anew on the saved version (the game loads its maps only when it starts). **Stop** beside it closes the game. When a test fails, the Messages window opens and says why. A map that fails the check doesn't start: Map > Check lists everything that is wrong. Another package in the `maps` folder that can't be built is left out of the game; only the map you test must build.

When *Test Map* is grey, the reason is on the button: hold the mouse over it. Usually the game or a server is running already.

### Sharing a map

Give your package folder (`maps\<name>\`, with its `ground` folder if it has one) to the operator of a server, for example as a zip. They copy it into their server's `maps` folder and name it in their `Start-Server.ini` ([Maps from the maps folder](hosting.md#maps-from-the-maps-folder)). Their server then hands the map to every player who logs in (*New maps* under [Playing with other people](#playing-with-other-people)), so you don't need to send it to the players.

A map you got from a server this way has a `delivered.txt` in its folder and opens **read-only** in the editor: the server would replace your changes at your next login there. **File > Save as My Own Copy** makes a package of your own from it, under a new name, which you can edit and share like any other.

## Making mods

A **mod** changes the rules of a custom game: the shapers, their abilities, the items, how fast you level up. The normal game stays as it is. With the **mod editor** you make one yourself: you type new numbers into boxes, read what players will read, and try it in the game on your own PC. It is a window that the launcher opens.

### Installing the mod editor

1. Install the release, start `Start-Client.exe` and let it install the game ([Installing](#installing)). Click **Play** on **This PC** once, to be sure that the game runs.
2. Download the editor's zip, `OpenDawngateModEditor-<version>.zip`, from the *Releases* page of [the mod editor's repository](https://github.com/Aisoga/OpenDawngateModEditor).
3. Unpack it **into the folder with `Start-Client.exe`**: open the zip and drag its folder `mod-editor` there. (Windows' *Extract All…* suggests a new folder named after the zip; remove that last part of the path.) There is no program in it.

The launcher now shows **Mod editor** on the left, under your servers. If the launcher was open already, the entry comes by itself after some seconds. Without the folder there is no entry, and the launcher is as before.

### Your first mod

1. Click **Mod editor**. The editor opens in its own window. The launcher's window goes to the taskbar and comes back when you close the editor.
2. Click **New mod**, give it a name, and choose what to start from:
   - **Empty:** everything as in the normal game. You change what you like.
   - **Quick Games:** more vim at the start and more experience.
   - **Early Ranks:** the ranks of Q, W and E open one level earlier.
   - **Ultimate Five:** the ultimate has five ranks and ranks up by itself every four levels.

   Then click **Create**.
3. Click a shaper, then one of its abilities. Every number has a box, one for each rank. Type another number: the text on the right shows at once what players will read. **−10%** and **+10%** change all ranks together. **More numbers** has the rest, such as distances.
4. Click **Save**.

A number you changed is coloured. The arrow at the end of its row puts the normal numbers back. **Ctrl+Z** undoes your last change, **Ctrl+Y** brings it back. When a number can't work, the editor says so below it, often with a button that repairs it.

The other screens are on the left: **Items**, **Levelling**, **Experience and vim**, **Match rules**, **Where it's played** and **Changes**. **All shapers**, at the top of *Shapers*, changes everybody's health or speed at once. **Advanced** shows the mod's file, only to read.

You can't lose much: the editor keeps your unsaved work, also after a crash, and asks *Go on where you were?* the next time you open that mod. A mod you delete can be brought back with **Undo** right after.

### Testing a mod

1. In the launcher, log in to **This PC** once. It needs only a player name.
2. In the editor, click **Test**. You can choose the level and the vim to start with; that counts only for this test. Click **Save and start**.
3. The game starts, and you are logged in. Choose Play, then Practice. The practice match is played with your mod.
4. Quit the game, or click **Stop the test** in the editor. The editor comes back, and you can change the next number.

The first test takes longer, because the match host is set up: about half a minute, and 1.5 GB on the disk. A test doesn't change your results or your loadouts. After it, **Play** starts the normal game again, with your own mods and settings.

A test is a practice match. To play your mod in a custom game on This PC, see [Trying a mod on your own PC](development/mod-packages.md#trying-a-mod-on-your-own-pc).

### Giving a mod to others

1. In the editor, click **Upload** at the top. It saves your mod and packs it into one file, a zip. It sends nothing by itself.
2. Click **Show the file** and give the zip to somebody who runs a server.
3. They unpack it into the `mods` folder of their server and allow it for custom games ([hosting.md](hosting.md#mods)). Everybody who plays there gets it from the launcher; you don't send it to the players.

When you change the mod later, click **Upload** again and give them the new zip too. Until their server has it, your game and the server hold two different versions, and you can't join its games with that mod.

**A mod you got from a server** is under *From servers you played on*. You can **Look** at it. To change it, click **Make my own copy**: the copy is yours and has its own name.

### Where the files are

| Folder, beside `Start-Client.exe` | What is in it |
|---|---|
| `mods\` | Your mods, a folder each. **Copy this folder to keep a backup.** The mods you got from servers are here too |
| `mod-editor\` | The editor itself. None of your work is in it |
| `Dawngate-Data\mod-editor\to-send\` | The zips that **Upload** made, one for each mod |
| `Dawngate-Data\mod-editor\deleted\` | The mods you deleted in the editor. Nothing here is ever removed by itself |
| `Dawngate-Data\mod-editor\drafts\` | Your unsaved work |

### Updating the mod editor

Close the editor, delete the folder `mod-editor`, and unpack the new zip in its place. Your mods stay. If Windows says that the folder is in use, close the launcher too. The editor has to fit your release: when it doesn't, its entry in the launcher is grey and says which of the two needs the update.

To remove the editor, delete the folder `mod-editor`.

If something doesn't work, see [troubleshooting.md](troubleshooting.md#making-mods).

## Known limitations

- Surrender isn't available in practice matches.
- The bots follow rules partly reconstructed from the game's data, so their exact behaviour may differ from the original.
- Some details of the original server had to be guessed. If something works differently from how you remember it, a report helps, especially with a video of the original.

## Stopping and logs

- **To stop:** close the game in the main menu, then the launcher (**Quit** in the tray icon's menu, when its window only closes to the tray). In a match the game window's close button doesn't work, so leave the match first (the launcher's **Close game** ends the game at any time). The server on your PC ends with the launcher; without the launcher, `Start-Client.exe` ends with the game. If you run `Start-Server.exe`, press Ctrl+C in its window, or close it.
- **The game's own log** is `%APPDATA%\DawngateData1\Application.log`.
- **The server's logs** are in `Dawngate-Data\logs`, with one folder per match under `hosts`. `Start-Client.exe`'s own log is `front-<time>.log` there.

If something goes wrong, see [troubleshooting.md](troubleshooting.md).

## Playing beside another Dawngate client

Other projects have Dawngate clients of their own. This one runs beside them, in either order of starting:

- `Start-Client.exe` talks to the game on an address of its own inside your PC (`127.0.0.21`, or the next free one up to `127.0.0.29`), not on the `127.0.0.1` the others use.
- The game keeps its options, keys and log in folders of its own, `%APPDATA%\DawngateData1` and `Documents\Dawngate1`. The first start copies your options and keys from `%APPDATA%\DawngateData`, where every other client keeps them. After that, a change in one client's options doesn't reach the other's.
- `Start-Client.exe` itself and its game still run only once at a time.

Set both games to a window or a borderless window: a game in full-screen mode can stop the other one from starting.

## Uninstalling

The programs install nothing into Windows. If you switched on *Start with Windows* in the launcher's settings, switch it off first. To remove everything:

1. Close the game and `Start-Server.exe`.
2. Delete the folder you unpacked the release into. That removes the programs, your settings (`Start-Client.ini`, `Start-Server.ini`) and `Dawngate-Data`: both game copies, the server's accounts, certificates and logs, and your server list. Keep `Dawngate.zip` if you want to play again later; it is never changed. If `folder` in an `.ini` pointed elsewhere, delete that folder too.
3. Delete what the game itself writes:
   - `%APPDATA%\DawngateData1` (the game's settings and log),
   - `Documents\Dawngate1` (the game's cache of shaper portraits),
   - `%APPDATA%\DawngateData` and `Documents\Dawngate`, the same folders of earlier releases; keep them if you play with another project's client, which uses them too,
   - `%LOCALAPPDATA%\CrashRpt\UnsentCrashReports\Dawngate_1.0.903.854`, if the game ever crashed.
4. If you used the Discord status with Join, delete the registry key Discord uses to start `Start-Client.exe` (your own user's, no administrator needed): `reg delete HKCU\Software\Classes\discord-1561733580789514310 /f` in a command prompt.
5. If Windows asked whether `Start-Server.exe` or the game may use the network, it kept your answer as a firewall rule. *Windows Security* → *Firewall & network protection* → *Allow an app through firewall* lists them; remove the entries for `Start-Server.exe` and `Dawngate.exe` there (this needs an administrator).

A Linux server: [hosting.md](hosting.md#removing-a-linux-server).
