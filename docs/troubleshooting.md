# Troubleshooting

- [Starting up](#starting-up)
- [Logging in](#logging-in)
- [Starting a match](#starting-a-match)
- [During a match](#during-a-match)
- [Playing over a network](#playing-over-a-network)
- [Making maps](#making-maps)
- [Custom skins](#custom-skins)
- [Mods](#mods)
- [Reporting a problem](#reporting-a-problem)

## Starting up

**"is not the Dawngate.zip of archive.org"**
The setup checks every file against build 1.0.903.854. Download the zip again from <https://archive.org/details/Dawngate>; the download may be incomplete.

**The download of Dawngate.zip fails, or archive.org is down**
The launcher (or the program's window) names each source and why it failed. Try again later: an interrupted download continues where it stopped (from `Dawngate.zip.part` next to the program). To use another source, type its address into the launcher's **Download from**, list a mirror of the same zip in `game_sources = <url>` in `Start-Client.ini` or `Start-Server.ini` (tried after archive.org), or download the zip yourself from anywhere and put it next to the program: it is used without asking. Every download is checked against the original build, so a mirror with another file is skipped (*... gave a file that isn't build 854's Dawngate.zip*) and never used.

**"not enough disk space" before the download**
The download wants room for the zip and the game copies made from it (about 5 GB in all). Free some space, or put the release on another drive.

**Start-Server or Start-Client can't find Dawngate.zip**
The launcher offers to download it, or click **I already have Dawngate.zip** and pick yours. Without the launcher, put the zip next to the program, or in your Downloads folder. You can also drag it onto the program's window when it asks, or set `zip = <path>` in `Start-Server.ini` or `Start-Client.ini`. The server on This PC sets itself up while the game runs and asks nothing then: if its `Dawngate.zip` isn't found, its login is refused (*The server on this PC didn't start*) and `Start-Client`'s window names the places it looked. Put the zip there and log in again.

**The setup stopped halfway**
Start the program again: it continues where it stopped. If the same step fails again, delete the folder the message names inside `Dawngate-Data`, and it will be made anew.

**"Another program holds the server's ports"**
A server is already running, probably another `Start-Server` window. Close it first. If no other server is running, some other program uses one of the [server's ports](reference.md#ports).

**"This folder's server already runs inside Start-Client.exe"**
`Start-Client.exe` runs the server of this folder for This PC, and a folder has one server at a time. Close the game and the launcher (the server stops with them), then start `Start-Server.exe` again. To run both at once, give `Start-Server.exe` a folder of its own (`folder =` in `Start-Server.ini`).

**This PC says "didn't start", or "The server on this PC didn't start"**
The server on your PC couldn't be set up or started. The launcher shows why, and the newest `front-*.log` in `Dawngate-Data\logs` has the details: usually `Dawngate.zip` wasn't found, the disk is full, or the release's `host` folder is missing (unpack the whole release zip). Fix that and press **Play** again (without the launcher: log in again).

**"The server on this PC is still being set up"**
Its first setup took longer than the login waits (50 seconds), on a slow disk for example. It goes on: wait until the server list says *online*, then log in again.

**"Start-Client is already running", or "The game is already running"**
`Start-Client.exe` and its game run only once at a time, the map editor included, from whichever folder. Close the other one, including any that's still open from an earlier session. Another project's Dawngate client doesn't count: it can stay open ([Playing beside another Dawngate client](playing.md#playing-beside-another-dawngate-client)).

**"The game's ports can't be used on any address from 127.0.0.21 to 127.0.0.29"**
`Start-Client.exe` talks to the game on an address of its own inside your PC and takes the next one when another program uses it. This message means that none of them works, and it names the port in the way. Usually Windows keeps that port for itself (Hyper-V, WSL or Docker reserve ranges of ports): restart the PC, then start `Start-Client.exe` again.

**"Could not create the Graphics Device"**
Usually another game is running in full-screen mode and keeps the display for itself. Set that game to a window or a borderless window in its options, or close it, then start this one again.

**The launcher opens in the browser, or in an Edge window with a title bar**
The launcher's own window uses the WebView2 runtime, a part of Windows 10 and 11. On a PC without it the same page opens in Microsoft Edge or your default browser and works the same. To get the window, install Microsoft's *Evergreen WebView2 Runtime* (<https://developer.microsoft.com/microsoft-edge/webview2/>) and start `Start-Client.exe` again.

**The launcher doesn't open, or you want the game without it**
Put `launcher = off` into `Start-Client.ini`, or start `Start-Client.exe --launcher off`: the game starts at once with the server list on its login screen, as before version 1.1. `Start-Client.exe --check` in a console shows what the setup thinks of your folder. If the launcher's window stays empty, please report it with the newest `front-*.log` from `Dawngate-Data\logs`.

**There is no console window any more**
That is how it should be since version 1.1: the launcher shows what the window used to say. The console appears by itself when something waits for your Enter, and when you start `Start-Client.exe` from a console its lines go there.

**My profile on This PC is gone after the update**
It isn't: This PC keeps one profile per name, and the launcher starts with your Windows user name. Select **This PC**, click **Change name** and type the login name you used before.

**"The update to v… failed"**
`Start-Client.exe` keeps the release you have and starts it; the message says why (no connection, a damaged download, a file in use). To update by hand, close every Dawngate program of the folder, unpack the release zip (the one the message names in `Dawngate-Data\update\`, or one downloaded from the project's releases page) over your folder and replace the files it asks about; your `Start-*.ini`, `Dawngate.zip` and `Dawngate-Data` aren't in the zip and stay. The next start brings the game copies up to date.

**"Start-Server.exe runs from this folder: close it … to update"**
An update replaces `Start-Server.exe` too, which Windows doesn't allow while it runs. Close the `Start-Server` window, then start `Start-Client.exe` again.

**`Start-Client.old.exe` in the folder**
The previous version, left by an update. The next start of `Start-Client.exe` deletes it (it can't while it still runs).

**The game's window is cut off at the bottom (a wide or ultrawide monitor)**
The game makes its window (login, home, lobby) 3/4 as wide as your main monitor, which on a wide monitor is taller than the screen. The setup's patched game fits the window into your main monitor's free area (above the taskbar) at 16:9, whatever size is saved in your preferences; a window that already fits keeps its size. If yours is still cut off, your game copy predates this fix: let `Start-Client.exe` update the release, or run the setup again.

**SmartScreen or antivirus warnings**
The programs of a numbered release are signed, the nightly builds aren't. SmartScreen may still call a new release unrecognized: click *More info*, then *Run anyway*.

## Logging in

With the launcher (the default since version 1.1) you log in there, and it says the reason when a login is refused. The entries that speak of the server list, **SERVER** or **LOGIN** are about the game's own login screen, which you see with `launcher = off` or when you test a map.

**The launcher says your saved login has ended**
A kept login ends 30 days after its last use (or sooner, if the server's operator set that), when you change your password, or when the operator ends it. Log in again with your password.

**The launcher says *Review key*, or that the server shows a key you haven't trusted yet**
That's your first visit to this server. Click **Review key**, compare the fingerprint with the one the server's operator gives you, and click **Trust this key** only if they match.

**You logged out in the game, and the game closed**
With the launcher that is how you change the account or the server: pick them in the launcher and press **Play** again. Logging out in the game ends the login in the launcher too, also a kept one (*Stay logged in on this PC*); quitting the game keeps it.

**The launcher says *Getting the game ready* for a long time, or Play takes long**
Normally that is a second or two. It builds your maps and skins anew when something they are made from changed: after an update of `Start-Client.exe`, when a server changed a map or skin, when you switched one on, or when a file of the game copy was replaced. That happens once, about half a minute with many maps, and the line under the bar names the map or the skins it is building. If it happens at every start, the record of what was built can't be written: check that `Dawngate-Data\cache` isn't read-only. Deleting that folder is harmless (the next start builds everything once).

**"The login name or password you entered is incorrect"**
Check the password. On a server with open sign-up, a new login name creates a new account, so a typo in the name logs you into a different, new account.

**"… No account on this server yet? Make one first: Sign up now! below."**
The server needs an account before the first login (its row in the server list says **invite only** or **closed**), and it doesn't know this login name, or the password is wrong (the server doesn't say which). Check both; if you have no account there yet, select the server and click **Sign up now!** below the login. An **invite only** server's page takes an invite code from its operator; on a **closed** server ask the operator for an account.

**Sign up now! opens a list of servers instead of the server's page**
The link of a server you have just added, before the list knows it, or of a game copy without the server list, goes to that list: click the server's *open its page*. The pages come from `Start-Client.exe` and work only while it runs.

**The sign-up page says "New server key"**
You haven't logged in to that server yet, so its key isn't trusted. Compare the fingerprint on the page with the one the server's operator gives you; only if they match, confirm. That trusts the key for your logins as well. "KEY CHANGED" on the page means the same as in the server list (below): don't continue until the operator confirms the new key.

**Another program can't reach the game's ports, or a page says "This port of Start-Client on this PC serves the game"**
Only the programs of your game copy may use `Start-Client.exe`'s ports on your PC, so that a web page or another program can't act for you. The login screen's links still open in your browser. If the game itself is refused, `Dawngate-Data\logs\front-*.log` says `refused a connection: not the game` with the program it saw: that happens when something other than your game copy connects, or when security software stands in between.

**This PC takes any password**
That is how the server `Start-Client.exe` runs for This PC works: only your PC reaches it, so it checks no password (`local_trust = on` in `Start-Client.ini`, the default; `off` makes it check them). While `Start-Server.exe` runs in the same folder, This PC is that server, and it checks passwords: the first login there from this PC gives an account you made without a password its password.

**Forgot your password**
The server's operator can print a new one with `Start-Server.exe --reset-password <name>`, or reset it on the admin page. If the server is your own, you are the operator.

**"Your account is disabled" or "banned"**
Contact the server's operator.

**A LOGIN ERROR with only a number**
Too many login attempts from your address in a short time. Wait a minute or two and try again.

**"New server key: check the fingerprint shown in the list, then log in again to trust it"**
That's your first login to this server: its key isn't trusted yet. Click OK, open the server list (SERVER above the login panel) and compare the fingerprint in the sentence under the list with the one the server's operator gives you (their server window shows it). Only if they match, press LOGIN again: that login trusts the key. If the operator handed you the whole key, `Start-Client.exe <address> --gateway-pin <key>` trusts it without this step.

**"The server's key has changed since you last played", or KEY CHANGED in the server list**
Every server has a tunnel key, and `Start-Client.exe` remembers the key of each server you have logged in to. A different key means that the operator made new keys or moved the server, or that someone else answers at its address. The launcher marks the server *Key changed* and doesn't play on it; the login screen's list shows the key you trusted and the one the server shows now. Ask the operator which fingerprint their server window shows. Only if they confirm a new key, delete the file `Dawngate-Data\servers\<server address>\gateway.pin`: the server then counts as new, and you compare its key and trust it as at the first visit. If it doesn't match, don't log in to that server.

For the project's public server `opendawngate.com` the release itself carries the key, so there is nobody to ask: *Key changed* there means that something else answers at its address, or that the server got a new key after your release was made. Don't log in. Look at the project's *Releases* page: a new key is announced there and comes with a new release. Update to it, then delete `Dawngate-Data\servers\opendawngate.com\gateway.pin`; the new release trusts the new key at its next start. (Deleting the file without an update changes nothing: your release puts its own key back.)

**"The server you picked doesn't answer", or offline in the server list**
The server is offline, or its address in your list is wrong. The list checks every server again every few seconds while the login screen is open, so the server turns green by itself when it is back. If it stays offline, check the address with its operator. An operator of a server on the internet forwards TCP and UDP 42128 to it. If the list shows the server online and only the login says this, your `Start-Client.exe` is older than the server's release: the server refuses a `Start-Client.exe` that can't name its release (its log says so). Get the release the server runs, as for *another version* below.

**"Something answers at that address, but no Dawngate server with the tunnel on"**
The server runs without its tunnel (`tunnel = off`, an option for developers), or it is an older release. Ask the operator to set `tunnel = auto` in `Start-Server.ini` and to use a current release; or play on it with `Start-Client.exe <address> --tunnel off`.

**"This server runs another version than your Start-Client, or doesn't tell its version", or other version / version unknown in the server list**
A server and your `Start-Client.exe` must be the same release; any difference refuses the login, by `Start-Client.exe` and by the server. Open the server list on the login screen: the sentence under it names the server's version and yours (`Start-Client.exe --version` prints yours). Ask the server's operator which release the server runs and use that release's `Start-Client.exe`; unpacking it into your folder over the old files keeps your game copy, server list and trusted keys. *version unknown* means the server runs a release from before this check: only its operator can fix that, by updating the server. If you run the server yourself, update `Start-Server.exe` and `Start-Client.exe` together (they come in the same release). This PC, the server in your own folder, is never refused.

**"That server isn't in your list"**
The login name had a `#` with a server that isn't in your list. Type only your login name and pick the server with SERVER above the login panel.

**"The server you picked answered, but couldn't take the login"**
The server's tunnel works, but its login service didn't answer in time, for example while it is starting. Try again in a moment.

**"That isn't a server address"**
The address typed in ADD SERVER (or after `#+` in the login name) is no IPv4 address or host name. Type it as `203.0.113.5` or `play.example.org`, with `:<port>` only if the operator's tunnel port isn't 42128.

**"The server was removed from your list"**
That is REMOVE's confirmation, not an error. Click OK and pick another server.

**"The server was added to your list"**
That is ADD's confirmation, not an error. Click OK; the list shows the new server within a few seconds.

**"This PC is always in the list: it can't be removed"**
A login typed as `<name>#-pc`. This PC is the server on your own PC and stays the first row of the list.

**There is no SERVER above the login panel**
The login screen shows the server list whenever the tunnel is used, which is the default. Without it (`--tunnel off` or `tunnel = off` in `Start-Client.ini`, or a `Start-Server.ini` with `tunnel = off` in the same folder) the game plays on one server directly, and `Start-Client.exe`'s window says so (*picker not used*). `picker = off` turns the list off too.

**Shift+Tab or Escape on the login screen does something else**
The server list is used with the mouse. Shift+Tab from the login name goes to the game's EXIT button, and Enter there asks whether to quit the game. Escape doesn't close the list; click DONE.

**Start-Client.exe says "the server ... runs version ..." and doesn't start the game**
You play without the tunnel (`--tunnel off`), and the server runs another release, or one that doesn't tell its version. Use the `Start-Client.exe` of the server's release, as above.

**The login screen can't connect, or stays at "Initializing"**
The game copy and the server don't match. This happens, for example, when the server's address or certificates changed. Start `Start-Client.exe` again: it checks the copy and patches it for the server.

## Starting a match

**Nothing happens after PRACTICE DAWNGATE, and the envelope at the bottom right shows "1"**
The server couldn't start a match. Click the envelope, then the notification: it says "Game creation failed - no servers available". Check the server window and its log in `Dawngate-Data\logs`. Ten matches at once is the default maximum.

**"Dawngate is unable to continue. Please close the client and re-run the launcher. Error Code: 01310004" when you join a game or queue**
The game is on the map Anshavar Pass, `MM_Map_v3` (the browser shows it as **[Pass] <name>**), and the server can't be sure your game has that map's files. The *System* line in the chat says why: your `Start-Client.exe` is another release than the server's, or you're connected without the tunnel. Close the game and start it with the `Start-Client.exe` release the server runs; it makes the files at its start. A game you create on such a server is played on The Dawngate instead, with a *System* line saying so. Operators: the server's log has a `map check` line for each refused player; `--trust-maps` names players connecting without the tunnel whose games have the files ([hosting.md](hosting.md#the-map)).

**The same error on a map from a `maps` folder (the browser shows its prefix, for example **[Ring] <name>**)**
Your game lacks that map, or has another version of it than the server's: the *System* line in the chat says which (with a short fingerprint of yours and of the server's), and a *System* line right after your login said so already (*Your game lacks the map …*). When the server hands out its maps, `Start-Client.exe` downloaded the map at your login (its window says so): close the game and start `Start-Client.exe` again to install it. If its window says the map was *not downloaded* or *not installed*, the line says why and what to do (for example, move your own package of that map out of the `maps` folder). Otherwise copy the server's version of the map's package (the folder with its `map.json`, from the server's operator) into the `maps` folder beside `Start-Client.exe`, replacing an older one, and start it again; it builds the map's files at its start. If its output says the map was *left out*, the package is broken or another map has the same name or tag: ask the operator for the package the server uses. A practice or custom game you create on that map is played on The Dawngate until then.

**"Failed to connect to game server" about 20 seconds after the click**
The match host ended before it was ready. Its log is in `Dawngate-Data\logs\hosts\<match>\dgsim.log`.

**A custom game's START is refused: "The game can't start: its player data is too large for the match host"**
The players' collections together are more than the match host takes in one message. The lobby stays open; please report it with the numbers the message shows. A player with a smaller collection taking the seat lets the game start meanwhile.

**Everyone is sent back to the main menu about 30 seconds after a custom game's START**
The match host didn't confirm the start, so the server ended the game instead of leaving everyone waiting. The server's log says `no answer to startGame within 30s`, and the host's log is in `Dawngate-Data\logs\hosts\<match>\dgsim.log`. Create the game again; if it happens again, report it with both logs.

## During a match

**The world freezes: nothing moves, and you can't attack or cast**
If a line under the score bar says the game is paused, it is: someone pressed Pause (the chat says who, and when the game runs again; see [Pausing](playing.md#controls)). Otherwise the server notices a stuck match after about 10 seconds and ends it, and you are back in the main menu. Start a new match. The match's folder under `Dawngate-Data\logs\hosts\` then has `watchdog.txt` and `watchdog.dmp`. Please include them in a report.

**The Pause key does nothing**
Only custom and practice matches can be paused, and spectators can't pause. In a matchmade game the chat answers that the game can't be paused; when your team has used its pauses, or the other team paused and it isn't your turn to resume yet, the chat says so too. A server can also turn pausing off.

**You were logged out in the middle of a match**
The game logs you out after five minutes without any input (never while the game is paused). Log in again.

**The game crashed**
A crash window may appear. Its report stays on your PC and is never sent. It's under `%LOCALAPPDATA%\CrashRpt\UnsentCrashReports\` and includes screenshots of your screens; delete it if you like. Start the game again, log in and click **Rejoin** to return to the match.

**The game stutters when many effects are on screen**
In big fights the frame rate drops while the server and your connection are fine. Set the window mode to **Fullscreen** in the game's video settings: a player on a fast PC (i9-13900K, RTX 4090, two monitors) had this stutter in windowed mode, and Fullscreen fixed it.

**The window's close button does nothing**
In a match the game ignores it. Leave the match from the gear menu above the minimap, then close the game.

**Messages in the game's log**
`%APPDATA%\DawngateData1\Application.log` contains many asserts. Most are harmless and come from the game itself, for example `GameSimulator.cpp` 7412 in every match.

## Playing over a network

**Other PCs can't reach your server**

- `address` in `Start-Server.ini` must be the server PC's LAN address, not `127.0.0.1`.
- When Windows asks whether `Start-Server.exe` may use the network, allow private networks. If you cancelled the question, allow it in the Windows Firewall settings: players need TCP and UDP 42128.

**"The server ... has another certificate authority" or another tunnel key**
With `--tunnel off` or `--picker off`, `Start-Client.exe` asks in its window when a server's fingerprint changed. That happens when its operator changed the address or made new keys. Ask the operator which fingerprint their window shows, and answer `y` only if it matches. For a server in the login screen's list, see *The server's key has changed* under [Logging in](#logging-in).

**"gateway unavailable"**
The server's tunnel refused the connection, usually because too many sessions come from your address. Close other game sessions and try again.

**A public server isn't reachable from outside**
Forward TCP and UDP 42128 and TCP 443 to the server PC, and check that `address` is your current internet address. Many home connections get a new address now and then.

## Making maps

**"The map editor isn't here: the folder ... is missing"**
The editor's zip isn't unpacked, or not beside `Start-Client.exe`. Unpack `Dawngate-Map-Editor-<version>.zip` into the folder with `Start-Client.exe`, so that the folder `editor` and `Map Editor.cmd` are next to it, and start `Map Editor.cmd` again. See [Making maps](playing.md#making-maps).

**"The map editor can't serve 127.0.0.1:17890"**
Another program uses the editor's port, most often a map editor that is already running: look for its console window and use that one, or close it. If another program needs the port, start the editor on another one from a console in the release folder: `Start-Client.exe --editor --editor-addr 127.0.0.1:<another port>`, then open `http://127.0.0.1:<that port>/`.

**The editor's page says it is made for another version**
The console shows a WARNING, and the page names both versions: *the map editor's page (version ...) is made for editor interface ..., but this program (release ...) has interface ...*. The editor's zip doesn't fit your release. Get the editor's zip made for your release (or update both: the release with `Start-Client.exe`'s update, the editor from the *Releases* page of [the map editor's repository](https://github.com/Aisoga/OpenDawngateMapEditor)) and unpack it over the old one.

**"This folder's Start-Server.exe ... is running, so This PC is that server"**
While `Start-Server.exe` runs in the same folder, This PC is that server, and the editor can't make it host your map, so the editor doesn't start (and *Test* refuses if it started meanwhile). Stop `Start-Server.exe` and start `Map Editor.cmd` again. Or, to play your map on that server, name it in its `Start-Server.ini` (`map = CM_<name>`) and start it again.

**"The map editor plays your map on This PC ... which needs the server picker"**
Your `Start-Client.ini` sets a `server`, `picker = off` or `tunnel = off`. *Test* plays on This PC, which only the login screen's server list has: leave `server =` empty and set `picker = auto` and `tunnel = auto`.

**"a game from an earlier start still runs on this PC"**
`Start-Client.exe` runs only one game at a time. Close that game, then press *Test* again.

**A map doesn't build**
- In the editor, *Test Map* checks the saved map first: a map that fails the check doesn't start, View > Messages shows its first error and Map > Check lists them all, each with the place in the map it concerns. Fix them and *Save*. `editor\docs\making-maps.md` explains every rule and what to do about it.
- Another package in the `maps` folder that can't be built doesn't stop a *Test*: it is left out of the game, with a line in View > Messages saying why.
- When you play normally, `Start-Client.exe` leaves out a package that doesn't read or breaks a rule, with a line in its window saying why. A package that reads but whose build fails stops it with *The game copy is not ready* and the package's error: fix the map in the editor, or move its folder out of `maps`, and start `Start-Client.exe` again.

**A map you got from a server opens read-only**
It came through map delivery (it has a `delivered.txt`), and that server would replace your changes at your next login there. Use File > *Save as My Own Copy*, which makes a package of your own under a new name.

## Custom skins

**A skin is left out at the start: a `[skipped] … skins` line**
The setup of `Start-Server.exe` (`host skins`) or `Start-Client.exe` (`client skins`) checks every skin package before it builds it, and leaves out one it can't use; the others are built all the same. The line names the package and why:

- *fails a rule: error textures.size kindra_example (knife.png): …*: the package breaks a rule of [the skin package format](development/skin-packages.md#the-rules). A finding reads `<severity> <rule> <skin> (<file>): <message>`; fix that file, or ask the skin's maker. `skinc check` (from the source code) shows every finding at once.
- *left out by the five-skin limit: Kindra shows at most 5 skins and has 3 of its own: 2 custom skin(s) fit, this is number 3 in the set's order*: the shaper has no room for another skin ([Custom skins](hosting.md#custom-skins)). Operators: name the skins to keep first in `custom_skins`.
- *custom_skins names it, but … has no such package* or *not named in custom_skins*: the `custom_skins` list and the `skins` folder disagree.
- *a delivered package (delivered.txt): a server offers only its operator's own packages*: the folder came from another server through a `Start-Client.exe` in the same folder. Delete its `delivered.txt` to make it yours.
- *its build gives version …, the server's is … (the game files or the compiler differ): left out, as the server would refuse it*: a downloaded skin doesn't come out as the server's on this game. The server runs another release, or a game file isn't the original: play with the server's release.
- *offered by …, not in … yet*: the server offers a skin that hasn't been downloaded; the next login fetches it.

If the line says a game file *is not the untouched build-854 file*, the game copy itself is damaged: delete the copy it names and start again, which makes it anew from `Dawngate.zip`.

**`Start-Client.exe` says a skin was *not installed***
The line after it says why:

- *the skins folder has your own kindra_example …*: a skin you made or copied in has the server's skin's name. `Start-Client.exe` never replaces it, and the server lets it into a game only in its own version. Move your folder out of `skins` to get the server's.
- *the compiler refuses it: …* or *it builds to version …, not the server's …*: the package doesn't build on your game as on the server's (another release, or other game files). Play with the server's release; tell the operator if it stays.
- *package … was refused before (start Start-Client again to try it once more)*: it was refused earlier in this run.
- *… more than a skin package may be* or a line about the kept packages: the package is too big, or your `skins` folder holds as many downloaded skins as it may keep. Delete downloaded skins you no longer need (folders with a `delivered.txt`).

*not downloaded: … (tried again at your next login to it)* means the transfer failed (a dropped connection, or the server was busy handing out skins); the next login tries again.

**The start says *the game starts now, tried again at the login***
Before the game starts, `Start-Client.exe` asks the server you played on last for its skins, maps and mods (*asking <server> for its skins, maps and mods before the game starts*; the line names only what it asks for). When that doesn't work, it says why on one line and starts the game as before; your login to that server then downloads what is missing (a *System* line in the game says so: *Your game lacks …*), and the next start installs it:

- *no answer from … within 2s*: the server doesn't run, or your connection to it is down. If it runs again later, just log in.
- *… presents another tunnel key …*: the server's key isn't the one you trusted. Nothing is downloaded from it; the login screen's list shows KEY CHANGED (*"The server's key has changed since you last played"* above).
- *… runs version …, this Start-Client is …*: the server runs another release. Update to its release (the login refuses another version too).
- *its skins, maps and mods took longer than 1m30s*: the downloads were too big or too slow for the start; what arrived in time is installed, the rest comes at the login.

Nothing is asked of a server whose key you haven't confirmed yet (your first visit) or of This PC. With both `skin_download = off` and `map_download = off` in `Start-Client.ini` it asks only for the mods.

**My skins are locked, or shaper select offers only a few**

The server runs the skin economy (the default): a new account owns each shaper's own look, The Lantern and every announcer pack, and buys other skins and wards with Waypoints, which every finished game of 10 minutes or more pays ([Waypoints and skins](playing.md#the-main-menu)). Open the Collection, click a locked skin and **Buy** it; it is yours at once. *Reward Only* on a skin means it isn't for sale: the server's admins grant it. If the Collection shows every skin unlocked but shaper select doesn't offer them, your game copy lacks the patch that draws the locks: start the game with this release's `Start-Client.exe`, whose setup adds it. On This PC you can switch it all off with `economy = off` in `Start-Client.ini`.

Operators: `economy = off` in `Start-Server.ini` makes every skin and ward everyone's ([The skin economy](hosting.md#the-skin-economy)); a `store.ini` line that stops the start names the file and its line (*the store file …\store.ini line 3: …*).

**You own a skin, but its card isn't on the skin page**

- You haven't restarted since the download: close the game and start `Start-Client.exe` again. Until then your game lacks the skin, and you see the shaper's default skin wherever someone else plays it.
- On a server whose match hosts can't show a player's game the default skin (an older release, or a host copy set up before its skins' tables existed), somebody else in the game who lacks the skin, or has another version, takes it from everyone in that game ([When a player's game lacks a skin](hosting.md#when-a-players-game-lacks-a-skin)). It comes back in a game where everyone has it.
- The shaper already has five skins: the server's start-up output has a *five-skin limit* line.
- Operators: a `skin fallback: game N: <skin> ("<title>") … shown as the default to …` line in the server's log names the players whose game lacks the skin and why, for example *its copy has no kindra_example (its Start-Client's tunnel hello names none)* or *its copy's kindra_example is …, not the server's version …*; a `… withheld from everyone in it: …` line says why nobody got it, and *… withheld from everyone in it: it may run on the host machine na1, and its copy has no …* means a host machine the game may run on lacks the skin or has another version: copy the main server's `skins` folder to it again and restart it ([Setting up a host machine](hosting.md#setting-up-a-host-machine)).

**"Error Code: 01310004" when you join a game, with a *System* line about a custom skin**
*You can't join "<game>": it uses the custom skin <title>, and your copy of Dawngate doesn't have it in this server's version.* (a running game on a server whose match hosts can't show you the default skin). Close the game and start `Start-Client.exe` again: it installs the skins it downloaded at your login. If the line says to copy the packages, the server doesn't hand them out: get them from its operator and put them into the `skins` folder beside `Start-Client.exe`. Operators: the log has `joinGame: game N: player P refused: …, and …: … (skin guard)`.

**A *System* line right after the login: "Your game lacks the custom skin … " (or "… the map …")**
The server offers skins or maps your game doesn't have yet, or has in another version: your first visit to it, another server than your last one, or a start whose early fetch (*… before the game starts*) didn't work. A returning player whose start fetched everything never sees this line. *Close the game and restart Start-Client.exe to install …*: it fetched them at this login and installs them at its next start; until then a custom skin's card is missing in your games (for everyone in them) and you can't join a game on that map. *Copy them into the skins folder …*: the server doesn't hand them out; get the packages from its operator, put them into the `skins` or `maps` folder beside `Start-Client.exe` and start it again. *… of this server's custom skins* (or *one other custom skin*) counts skins your account neither owns nor can buy; the server doesn't name those. A server with many missing skins or long names says *2 custom skins* instead of their names (they don't fit the notification's box); `Start-Client.exe`'s window names each one it downloads. The same text is in the notification (the envelope, bottom right). If it comes back after the restart, `Start-Client.exe`'s window says why the download wasn't installed (*`Start-Client.exe` says a skin was not installed* above). With `skin_download = off` the line never names skins (you chose to have none); it still names maps. Operators: the log has a `login notice for <id> "<name>": lacks …` line for each such login (for a player with skin downloads off: `skins not told (its Start-Client says skin downloads are off): lacks …`).

**The server doesn't hand out a skin**
Its start-up log has `WARNING: skin delivery: <name> isn't handed out: <why>`: for example a package bigger than `--serve-skins-max-mb`, more than 32 skins, a delivered package, or a package changed since the setup (start the server again). `skin delivery: hands out none: …` means the match hosts' copy has no record of its skins: start `Start-Server.exe` again so that its setup makes it.

**The Collection's new skin cards have no picture**
The first start after the skins changed rebuilds the game's picture cache (`Documents\Dawngate1\portraits.snap`), about half a minute after the game starts. Close the Collection and open it again after that.

## Mods

**A *System* line: "Your game is created without the mod …"**
You created a custom game with a mod, but the server made it without the mod; the lobby shows *Mod: none* with the same text. The end of the line says why and what to do:

- *… your game doesn't have it at this server's version. Close the game, switch the mod on in the launcher and press Play.* (or *… Switch the mod on in the launcher and restart the game.*): your game lacks the mod or holds another version of it. In the launcher, switch it on under *Mods* and click **Play**, which downloads and builds it. If its row says *Not available*, see below.
- *… your game lacks an update it needs. Start the game again with this server's Start-Client.exe, which adds it.*: the mod changes how ability ranks open, which needs a small patch of your game copy. `Start-Client.exe` of the server's release makes it.
- *… your game didn't report its mods for this session. Start the game again with this server's Start-Client.exe.*: your `Start-Client.exe` is from a release without mods, or it had no game copy at hand when it connected (for example during the map editor's *Test*).
- *… you are connected without the tunnel, so the server can't check your game. Start the game with this server's Start-Client.exe.*
- *… it isn't playable on <map>.*: the mod isn't played on that map. Pick one of its maps (the dialog greys the mod on the others).
- *… this server doesn't offer it.* or *… this server hasn't built it.*: the server's operator has to fix it.

Operators: the log has `game N: created without the mod <id> (…): … (mod check)`.

**"Error Code: 01310004" when you join a game, with a *System* line about a mod**
The line says why and what to do:

- *You can't join "<game>": your game lacks its mod <title>. Close the game, switch the mod on in the launcher and press Play.*: you started the game from the launcher, and your game lacks the mod or holds another version of it. When the line is too long for the box, it says *this game* instead of the name, or leaves out the mod's title. Switch the mod on under *Mods* and click **Play**, which downloads and builds it.
- *You can't join "<game>": it plays with the mod <title>, and your game doesn't have it at this server's version. Switch the mod on in the launcher and restart the game.*: the same without a choice made in the launcher.
- *… and your game lacks an update it needs. Start the game again with this server's Start-Client.exe, which adds it.*
- *… and your game didn't report its mods for this session. Start the game again with this server's Start-Client.exe.*
- *… and you are connected without the tunnel, so the server can't check your game. Start the game with this server's Start-Client.exe.*
- *You can't join "<game>": it plays with the mod <title>, which this server hasn't built.*: the server's operator has to fix it.

Do what it says, then join again. Operators: the log has `joinGame: game N: player P refused: the game plays with the mod <id> and … (mod check)`.

**The CREATE GAME dialog has no *Mod:* line, or a mod is missing from it**
The dialog lists the mods the server lets a custom game's creator pick that your game holds in the server's version; without any, it has no *Mod:* line. Switch the mod on in the launcher and click **Play**. A grey row, *<title> (not on <map>)*, is a mod the picked map doesn't allow: pick another map first. *No answer from the server: the game is created without a mod.* or *The server refused the mod: the game is created without it.* under the list means the server didn't take the pick; the game is created without a mod.

**A mod's row in the launcher says *Not available***
The row says why:

- *This mod doesn't build from your game's files on this PC.* or *This mod can't be built to match the server's on this PC.*: your game files or your release differ from the server's. Play with the server's release; tell the operator if it stays.
- *This mod is bigger than a mod may be, so it isn't downloaded.* or *The server sent this mod in a form Start-Client refuses, so it isn't kept.*: ask the server's operator.
- *Your mods folder has your own mod by this name. Move that folder out of the mods folder to get the server's.* or *A file in your mods folder has this mod's name. Move it out of the mods folder to get this mod.*: a folder or file you put into `mods` beside `Start-Client.exe` has the mod's id.
- *Your mods folder keeps as many downloaded mods as it may. Remove one you no longer play to get this one.*: delete a downloaded mod's folder from `mods`.
- *The download didn't finish. Play tries it again.*, *This mod was refused earlier since Start-Client started. Start Start-Client again to try it once more.* or *This mod couldn't be put into your mods folder. Close what uses that folder, then Play again.*: do what it says.
- *This mod breaks a rule of the mod format, so it isn't built into your game. Ask the mod's maker.*
- *Your game holds at most 16 mods at once. Switch one off to build this one.*
- *This mod clashes with another mod you switched on, so it isn't built into your game. Switch one of the two off.* or *This mod clashes with one of your custom skins, so it isn't built into your game. Switch that skin or this mod off.*
- *This mod wasn't built into your game this time. Play tries to build it again.*

`Start-Client.exe`'s output has the technical reason (for a refused download, with both versions). A row of your own mod that says *Your own mod, not in the server's version: its games refuse you.* has the server's id but other contents: move your folder out of `mods` to get the server's.

**A mod is left out at the start: a `[skipped] … mods` line**
The setup of `Start-Server.exe` (`host mods`) or `Start-Client.exe` (`client mods`) builds every mod it should and leaves out one it can't; the others are built all the same. The line says why:

- *the mods folder: left out: mod <id> (…): N rule(s) fail, first: <rule>: …*: the mod breaks a rule of [the mod package format](development/mod-packages.md#the-rules). `modc check` (from the source code) lists every finding.
- *<id>: its build fails N rule(s), first: …*: the mod doesn't build on the game's files, for example an edit names a shaper the game doesn't have (`shapers.unknown`).
- *<id>: a copy holds at most 16 mods*.
- *<id>: its variants' catalog ids collide: …* or *<id>: its bundled map … has the name of a map the mod … brings (rename the map)*: two mods clash; rename one.

**The server doesn't offer a mod, or doesn't hand it out**
Its start-up log says why, with a `WARNING` line: *mods folder …: mod <id> (…): N rule(s) fail, first: …* (fix the mod), *mod <id> ("…"): none of this server's maps (--map, --custom-maps) is one it allows …* (offer one of its maps), *… its map … has the name or tag of this server's map …* (rename the mod's map), *--custom-mods names <id>, which the mods folder … doesn't offer*, or *mod delivery: <id> isn't handed out: …*. A line *mod <id>: no host copy version …* means the match hosts' copy has no build of it: the `[skipped] host mods` line of the same start says why ([Mods](hosting.md#mods)).

**The lobby says "This game's match host lacks the update the mod … needs" or "… is an older build that can't play the mod …"**
The match host that would run the game comes from an older release than the server. Operators: update the server and its host machines to the same release.

## Reporting a problem

Please include:

- what you did and what happened, with the time;
- the game's log, `%APPDATA%\DawngateData1\Application.log`;
- for a problem in a match, the match's folder from `Dawngate-Data\logs\hosts\`, if you run the server.

Logs contain login names and addresses. Remove what you don't want to share.
