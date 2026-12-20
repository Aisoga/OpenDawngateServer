"""Add the server's login texts and links to a working copy: game/Data/Locale/en-us/AA_Server.package.

The client looks every string table up by {instance = FNV-1 of the table's name, type 0x02FAC0B6, group 0x02FABF01} in
every *.package of game/Data/Locale/en-us/, and the package whose name sorts first wins (an added
AA_*.package was seen winning over Locale.package live). So this script writes changed copies of twelve of the copy's own tables into an added package
beside the shipped Locale.package, which stays untouched (the game's text can't ship: the package is made from the
copy's own file at setup time):

  BlazeErrors  0x1E5BC096   the login panel's texts: "login name" instead of "email" (0x000b0001, 0x000c0001,
                            0x00160001), the name and password rules (0x00ca0001, which has no line in the build; also
                            0x400c0000), too many sign-ups or attempts (0x40720000, no line in the build; the cap and
                            the limits), banned / disabled / deleted without EA's help address (0x00200001,
                            0x002b0001, 0x00650001, 0x00290001), Start-Client's server picker refusing a login
                            before it reached a server (0x00e00001-0x00e60001: unknown server, no answer, the key
                            changed, no tunnel, the server failed, removed, not an address, This PC's, the version,
                            added: 0x00e00001-0x00ec0001); 0x000b0001 also points to Sign up now! (a server that
                            needs a sign-up first refuses an unknown name and a wrong password with it)
  LoginScreen  0x69E51800   the field label 0x0ac5be93 "Enter Login Name", the check box 0x0ac5be95, the server
                            picker's labels, status words and sentences (0x5e70a101-0x5e70a137)
  URLs         0x30B0670B   the links the login screen opens in the player's browser: Forgot Password? (line 3), Sign
                            up now! (line 6, also 4 and 5), the legal links (1, 2, 7), forum, survey and funds (0x100,
                            0x101, 0x103), all at the server's own pages instead of EA's and Waystone's dead (and
                            re-registrable) domains; 0x102 (Adobe's Flash download) stays; and the server picker's
                            own links, Sign up now! and Forgot Password? per server of its list (0x5e70b100 +
                            slot, 0x5e70b200 + slot, 64 slots: http://<host>:<http port>/dawngate/pick/<slot>/<page>,
                            which Start-Client's front answers)
  FE_Leaderboard 0xE3B520DE the Leaderboard screen: the title 0x100 "Top 200" (was "Solo Top 200") and the rule 0x101
                            as dgserver ranks by default: skill rating from balanced PvP and custom games, at least
                            LEADERBOARD_MIN_GAMES rated games (10, dgserver's default --leaderboard-min-games) and
                            LEADERBOARD_ACTIVE_GAMES rated games of any type in the last LEADERBOARD_ACTIVE_DAYS days
                            (3 and 28, the defaults of --leaderboard-active-games and --leaderboard-active-days; a
                            server that changes them, or runs --rating-leaderboard off, makes the text wrong)
  FE_MatchType 0xFF007FE0   the PLAY screen's lines that said a group's games don't count (0x0fd838a1, 0x0fd84a0a,
                            0x0ec1b32d): group PvP queue games count
  FE_CustomGameLobby 0x7BE32E1A the custom lobby's map line for a level the client's map table can't name: the
                            client falls back to ^FE_CustomGameLobby!0x0f2b57c5, which the build lacks (it showed
                            that key), so the line 0x0f2b57c5 "Anshavar Pass", the create dialog's label (MM_Map_v3
                            is the only such map a server hosts; test_ph2b.py checks the label against
                            patch_login_movie.EXTRA_MAPS)
  HUD          0x268AB804   the item shop's inline refund (client_ui/itemshop/ShopRefund.as): the button's "Refund"
                            (0x5e70c001), the line above it (0x5e70c002) and the tooltip's line (0x5e70c003), with
                            ~price~ for the price as the shop's own "Sell for ~price~ vim?" (0x0b5a6f63); the
                            role icon's vim tooltip (ROLETIP): 0x5e70c101 the text of the script
                            modifier_DG_RoleVim, "dgrolevim ~r~ ~a~ ~b~ ~c~", and 0x5e70c102-0x5e70c10e the
                            HUD class's labels (the total per role, the role's parts); the scoreboard's power
                            levels: 0x5e70c10f the text of the script modifier_DG_Power, 0x5e70c110 the
                            column icon's tooltip
  LabsAlerts   0xB6F72728   the match's alert line (ClientFeedbackDef text keys): the match rules' refusals,
                            0x5e70e001 "You can shop only after dying.", 0x5e70e002 "That item is not allowed in
                            this match." and 0x5e70e003 "Only Time, Energy, Chaos, Potency, Resonance." (LIGHTNING1),
                            shown by the defs Rules_ShopClosed, Rules_ItemNotAllowed and Rules_LightningOnly that the
                            Go setup adds to zz_BotProfiles.snap (the host sends them: cmds::SendPlayerText); from
                            0x5e70e010 a map's own rules' 32 alerts (kill race, time limit, sudden death; MAPRULES4;
                            the Binding race's from 0x5e70e027, WINBIND-B)
  GameServerRegion 0x1ADEE60A the built-in regions' names (AssetData GameServerRegionList's regionName): 0x2
                            "Europe (alpha)" -> "Europe", the fallback where the server's own names don't reach
  newFeatureNotify 0x2502B5EA the new-feature notice's EU item (0x3, 0x4): no more "alpha" servers, the Preferred
                            Region instead
  Options      0xF6D4A4B9   the Options menu's gameplay tab: the label of the grab-style drag scroll check box that
                            client_ui/options/DragGrabOption.as adds (0x5e70f001) and of the frame rate limit's
                            dropdown that client_ui/options/FpsCapOption.as adds (0x5e70f002); the in-match menu's
                            PAUSE / UNPAUSE button that client_ui/options/PauseMenuButton.as adds (0x5e70f003); the
                            HUD scale's dropdown that client_ui/options/HudScaleOption.as adds (0x5e70f004)
  FE_MM        0x5D39BDBB   the main menu: the Waypoints icon's tooltip 0x0fd84001 "Waypoints can be purchased with
                            real money." -> earned by playing, spent on skins in the Collection (the skin economy)

The links (SITE_PAGES): without a website, http://<host>:<http port>/dawngate/<page>, which dgserver's HTTP port
answers with a short page of its own (server/internal/web/sitepages.go: how sign-up works in its mode, ask the operator
for a password reset); with --web-domain <D> (the website), https://<D>/<page>. The pages are "" (the start
page), signup, password, terms and privacy. <host> is the address the copy is patched for (patch_config.py --host).

The text rule (server/internal/setup/localepatch is its Go twin, byte for byte; tests: test_ph2b.py and the Go
package's tests pin the same SHA-256s): a table is cut at "\\n"; a line whose text (after a UTF-8 BOM on the first
line, before a final "\\r") starts with "0x", 8 hex digits and a blank gets the new text after that prefix, the line's
ends kept; ids the table lacks are appended after the comment line ADDED_COMMENT, each as "0x<id, 8 lower-case hex
digits> <text>\\r\\n" in id order (a table not ending in "\\n" gets "\\r\\n" first); a table missing from Locale.package
(only in a synthetic test build) is made of those appended lines alone. The package holds the twelve tables in instance
order, stored uncompressed (dbpf.py write_package).

The lobby's map line names one map; a copy set up with a maps folder that holds map packages (the repository's maps/,
set up by setup_lane.py, setup_all.py and play.ps1) has more maps than MM_Map_v3, so it gets LOBBY_MAP_ANY instead
(--maps <dir>; lobby_map_for, the Go setup's localepatch.LobbyMapFor).

Since MAPTABLE the client names every map by its own line: patch_client.py's maptable makes the client's map-name
method look up ^FE_CustomGameLobby!0x<LevelId> for every LevelId its one-entry table lacks (the lobby's map line, the
game browser's Map column), so FE_CustomGameLobby also gets the line 0x<LevelId> <display> for MM_Map_v3 (BUILT_IN_MAPS)
and for each package of the maps folder (folder_maps; LevelId = FNV-1 of the lower-cased "<name>.Level", level_id),
never over a line the shipped table has (without_lines_of). The fallback line 0x0f2b57c5 stays for an exe without
the patch.

Usage:
    .venv/Scripts/python -I re/scripts/patch_locale.py <working copy game/Data dir> [--host 127.0.0.1]
        [--http-port 18080] [--web-domain <D>] [--maps <dir>] [--check | --remove | --print]
--check exits 1 when the package isn't what this script makes now; --remove deletes it; --print shows the lines.
Refuses to touch the pristine extractions under client/ia_*.
"""
import argparse
import hashlib
import ipaddress
import json
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import dbpf  # noqa: E402

PACKAGE = "AA_Server.package"
LOCALE_DIR = ("Locale", "en-us")
SHIPPED = "Locale.package"
REL = "game/Data/Locale/en-us/" + PACKAGE  # in a copy (setup_all.py, test_p3b.py)
SOURCE = "game/Data/Locale/en-us/" + SHIPPED  # the copy's own tables it is made from
STRING_TYPE, STRING_GROUP = 0x02FAC0B6, 0x02FABF01
BLAZE_ERRORS, URLS, LOGIN_SCREEN = 0x1E5BC096, 0x30B0670B, 0x69E51800
FE_LEADERBOARD, FE_MATCH_TYPE = 0xE3B520DE, 0xFF007FE0  # FNV-1 of fe_leaderboard, fe_matchtype
FE_CUSTOM_GAME_LOBBY = 0x7BE32E1A  # FNV-1 of fe_customgamelobby
HUD = 0x268AB804  # FNV-1 of hud
LABS_ALERTS = 0xB6F72728  # FNV-1 of labsalerts
GAME_SERVER_REGION, NEW_FEATURE_NOTIFY = 0x1ADEE60A, 0x2502B5EA  # FNV-1 of gameserverregion, newfeaturenotify
OPTIONS = 0xF6D4A4B9  # FNV-1 of options
FE_MM = 0x5D39BDBB  # FNV-1 of fe_mm
LEADERBOARD_MIN_GAMES = 10  # dgserver's --leaderboard-min-games default (blaze.LeaderboardMinGames)
# dgserver's --leaderboard-active-games and --leaderboard-active-days defaults (blaze.LeaderboardActiveGamesDefault, ...)
LEADERBOARD_ACTIVE_GAMES, LEADERBOARD_ACTIVE_DAYS = 3, 28
HTTP_PORT = 18080
FALLBACK_PREFIX = "dawngate/"  # dgserver's own pages on its HTTP port (web.SitePrefix)
ADDED_COMMENT = "# PH2b: lines the build lacks, added by the server's setup"

# the pages a link opens (server/internal/sitelinks); "" is the start page
SITE_PAGES = ("", "signup", "password", "terms", "privacy")

ERROR_LINES = {
    # a server that needs a sign-up first (invite, closed) refuses an unknown name and a wrong password alike with it
    0x000B0001: "The login name or password you entered is incorrect. No account on this server yet? Make one first: "
                "Sign up now! below.",
    0x000C0001: "The login name or password you entered is incorrect.",
    0x00160001: "Your login name contains invalid characters. Use letters, digits and . _ - @ only.",
    0x00CA0001: "Too short: a login name needs at least 3 characters and a password at least 8.",
    0x00200001: "This account has been banned. Please contact the server's operator.",
    0x00290001: "This account has been deleted. Please contact the server's operator if this is a mistake.",
    0x002B0001: "This account has been banned. Please contact the server's operator.",
    0x00650001: "This account has been disabled. Please contact the server's operator.",
    0x400C0000: "Too long: a login name may have at most 32 characters and a password at most 63.",
    0x40720000: "Too many sign-ups or login attempts from your address. Please wait a while and try again.",
    # Start-Client's server picker (launcher.FrontErr*): the login refused before it reached a server
    0x00E00001: "That server isn't in your list. Pick one with SERVER above the login, or add it there.",
    0x00E10001: "The server you picked doesn't answer. It may be offline, or its address may be wrong. Try again later.",
    0x00E20001: "The server's key has changed since you last played, so the login was refused. Ask its operator: see the "
                "troubleshooting guide.",
    0x00E30001: "Something answers at that address, but no Dawngate server with the tunnel on. Ask its operator.",
    0x00E40001: "The server you picked answered, but couldn't take the login. Try again in a moment.",
    0x00E50001: "The server was removed from your list.",
    0x00E60001: "That isn't a server address. Use an IPv4 address such as 203.0.113.5, or a host name.",
    0x00E70001: "New server key: check the fingerprint shown in the list, then log in again to trust it.",
    0x00E80001: "This PC is always in the list: it can't be removed.",
    0x00E90001: "The server on this PC is still being set up. Log in again when the list says online.",
    0x00EA0001: "The server on this PC didn't start: Start-Client's window says why.",
    0x00EB0001: "This server runs another version than your Start-Client, or doesn't tell its version: both need the "
                "same one. SERVER above the login shows both versions; restart Start-Client to update.",
    0x00EC0001: "The server was added to your list. Pick it and log in, or use Sign up now! below to make an account "
                "there first.",
}
# the field label, the check box and the server picker's texts (client_ui/serverpicker/ServerPicker.as reads
# 0x5e70a1xx through Global.ForceTranslateString, with the same English as its fallback; {1} a ping, {2} the key a
# server shows, {3} the trusted key; in the version lines {1} the server's version, {2} Start-Client's)
LOGIN_LINES = {
    0x0AC5BE93: "Enter Login Name",
    0x0AC5BE95: "Remember Login Name",
    0x5E70A101: "SERVER",
    0x5E70A102: "SELECT A SERVER",
    0x5E70A103: "ADD SERVER",
    0x5E70A104: "REMOVE",
    0x5E70A105: "DONE",
    0x5E70A106: "ADD",
    0x5E70A107: "CANCEL",
    0x5E70A108: "Server address",
    0x5E70A109: "Name (optional)",
    0x5E70A10A: "ADD checks the server and adds it to your list. Then pick it: Sign up now! below the login opens its "
                "sign-up page.",
    0x5E70A10B: "Type the server's address: an IPv4 address such as 203.0.113.5, or a host name.",
    0x5E70A10C: "No servers yet: add one.",
    0x5E70A10D: "none: add a server",
    0x5E70A10E: "pick a server",
    0x5E70A10F: "This PC",
    0x5E70A110: "online, {1} ms",
    0x5E70A111: "online, new key",
    0x5E70A112: "KEY CHANGED",
    0x5E70A113: "offline",
    0x5E70A114: "no tunnel",
    0x5E70A115: "added at login",
    0x5E70A116: "not checked",
    0x5E70A117: "starts at login",
    0x5E70A118: "setting up, {1} %",
    0x5E70A119: "starting",
    0x5E70A11A: "didn't start",
    0x5E70A11B: "other version",
    0x5E70A11C: "version unknown",
    0x5E70A120: "Online, {1} ms. Its key: {2}.",
    0x5E70A121: "New server key {2}: compare it with the fingerprint its operator gives you. The first login stops "
                "here; log in again to trust it.",
    0x5E70A122: "KEY CHANGED: you trusted {3}, the server now shows {2}. Don't log in until its operator confirms the "
                "new key: see the troubleshooting guide.",
    0x5E70A123: "No answer from this server. It may be offline, or its address may be wrong.",
    0x5E70A124: "Something answers at this address, but no Dawngate server with the tunnel on.",
    0x5E70A125: "Not checked yet.",
    0x5E70A126: "The server on this PC. It starts when you log in; the first time it sets up its match host first (about "
                "half a minute).",
    0x5E70A127: "Setting up the server on this PC: {1} %. Your login waits for it, or log in again when it says online.",
    0x5E70A128: "The server on this PC is starting.",
    0x5E70A129: "The server on this PC didn't start: Start-Client's window says why. Log in again to retry.",
    0x5E70A12A: "This server runs version {1}, your Start-Client is {2}. A login needs the same version: use the "
                "server's release.",
    0x5E70A12B: "This server doesn't tell its version (an older release). Your Start-Client is {2}: a login needs the "
                "same version.",
    0x5E70A12C: "Version {1}.",
    0x5E70A130: "open",
    0x5E70A131: "invite only",
    0x5E70A132: "closed",
    0x5E70A133: "no password",
    0x5E70A134: "Sign-up open: your first login with a new name makes the account.",
    0x5E70A135: "Sign up first: this server needs an invite code (Sign up now! below the login).",
    0x5E70A136: "Sign up first: only its operator makes accounts (Sign up now! below the login says how).",
    0x5E70A137: "No sign-up and no password here: any name logs in.",
}
# the main menu's Leaderboard screen: its title and the rule under it, as dgserver ranks by default (its skill
# rating from balanced PvP and custom games, --rating-leaderboard on; the number is dgserver's default
# --leaderboard-min-games; LBACTIVE's activity rule, --leaderboard-active-games and --leaderboard-active-days);
# 0x5e70d001 (ours, appended) the header of the Rating column the front end's class adds
# (client_ui/leaderboard/LeaderboardRating.as)


def _leaderboard_rule(games, any_type=""):
    """The end of a rule line (localepatch.leaderboardRule): the board's games and the activity rule."""
    return (f" Must have {LEADERBOARD_MIN_GAMES}+ {games} and {LEADERBOARD_ACTIVE_GAMES}+{any_type} "
            f"in the last {LEADERBOARD_ACTIVE_DAYS} days.")


LEADERBOARD_LINES = {
    0x00000100: "Top 200",
    0x00000101: ("Rank is based upon skill rating from balanced PvP and custom games."
                 + _leaderboard_rule("rated games")),
    0x5E70D001: "Rating",
    # the rule on the Leaderboard class's three tabs (MMR2)
    0x5E70D002: ("Standard: skill rating from balanced PvP and standard custom games."
                 + _leaderboard_rule("rated games", " of any type")),
    0x5E70D003: ("Draft: skill rating from balanced custom games in Draft."
                 + _leaderboard_rule("rated Draft games", " of any type")),
    0x5E70D004: ("Custom: skill rating from balanced custom games with other rules."
                 + _leaderboard_rule("rated Custom games", " of any type")),
}
# the PLAY screen's lines that said a group's games don't count for the Leaderboard (0x0fd84a0a keeps its 80 blanks,
# which break the line in the tile)
MATCH_TYPE_LINES = {
    0x0FD838A1: "Queue for a game with friends. Impacts Leaderboard ranking.",
    0x0FD84A0A: "Match with other players of similar skill." + " " * 80 + "Solo and group games impact Leaderboard ranking.",
    0x0EC1B32D: "Games queued as a group impact Leaderboard ranking too.",
}
# the custom lobby's map line for a LevelId the client's one-entry map table (0x013F3A78) can't name: CustomMatchLobbyUI
# asserts resultName and shows ^FE_CustomGameLobby!0x0f2b57c5, a line build 854 lacks. Of the maps a server hosts
# (blaze.PlayableLevels) only MM_Map_v3 gets there, so the create dialog's label for it (EXTRA_MAPS).
LOBBY_MAP_LINE = 0x0F2B57C5
LOBBY_LINES = {LOBBY_MAP_LINE: "Anshavar Pass"}
# the line in a copy with more such maps (a maps folder's packages besides MM_Map_v3): it can name only one, so none
LOBBY_MAP_ANY = "Custom map"
# the item shop's inline refund (client_ui/itemshop/ShopRefund.as's LINE_*): the Sell button's label for a purchase
# that can be undone, the line above it and the tooltip's line; the class puts the price in for ~price~
HUD_LINES = {
    0x5E70C001: "Refund",
    0x5E70C002: "Refund for ~price~ vim?",
    0x5E70C003: "Refunds for: ~price~",
    0x5E70C004: "Refund for ~item~ and ~price~ vim?",
    0x5E70C005: "Refunds for: ~item~ and ~price~",
    # the role icon's vim tooltip (ROLETIP): the text of server/internal/setup/roletip's modifier_DG_RoleVim, whose
    # tokens are its four carriers' stacks (the HUD class reads the numbers), then the class's own lines: the total
    # per role (1 Gladiator ... 4 Predator) and the role's parts
    0x5E70C101: "dgrolevim ~r~ ~a~ ~b~ ~c~",
    0x5E70C102: "Total Vim gained from Gladiator",
    0x5E70C103: "Total Vim gained from Tactician",
    0x5E70C104: "Total Vim gained from Hunter",
    0x5E70C105: "Total Vim gained from Predator",
    0x5E70C106: "Killing blows on lane minions",
    0x5E70C107: "Stored vim (melee only)",
    0x5E70C108: "Near minions and creatures when they die",
    0x5E70C109: "Ranged hits on enemy shapers",
    0x5E70C10A: "Melee hits on enemy shapers",
    0x5E70C10B: "Bonus vim from jungle creatures",
    0x5E70C10C: "Kills",
    0x5E70C10D: "Assists",
    0x5E70C10E: "Spirit well workers",
    # the scoreboard's power levels: the text of modifier_DG_Power, read the same way, and the column icon's tooltip
    0x5E70C10F: "dgpower ~t~ ~p0~ ~p1~ ~p2~ ~p3~ ~p4~ ~p5~ ~p6~ ~p7~ ~p8~ ~p9~",
    0x5E70C110: "Power Level",
    # a mod's permanent stats (Go modc/permanent.go): the shop entries' description, the buff bar icon's name and
    # tooltip (its tokens are the six counts) and a full count there, then the entries' names in the Basic items' order
    0x5E70C121: "Needs six Legendary items.<br>The stats last for the rest of the match, even after death. "
                "They can't be sold.",
    0x5E70C122: "Permanent Stats",
    0x5E70C123: "Life ~permLife~<br>Resilience ~permResilience~<br>"
                "Will ~permWill~<br>Power ~permPower~<br>Time ~permTime~<br>Hunger ~permHunger~",
    0x5E70C124: "2047+",
    0x5E70C131: "Extra Life",
    0x5E70C132: "Extra Resilience",
    0x5E70C133: "Extra Will",
    0x5E70C134: "Extra Power",
    0x5E70C135: "Extra Time",
    0x5E70C136: "Extra Hunger",
}
# the match rules' refusals in the HUD's alert line, the text keys of the ClientFeedbackDefs Rules_ShopClosed,
# Rules_ItemNotAllowed and Rules_LightningOnly (Go botprofiles.RulesFeedbackDefs); no ~token~ (only the client's
# twelve resolve)
LABS_ALERTS_LINES = {
    0x5E70E001: "You can shop only after dying.",
    0x5E70E002: "That item is not allowed in this match.",
    0x5E70E003: "Only Time, Energy, Chaos, Potency, Resonance.",
    0x5E70E004: "You need six Legendary items for that.",  # a mod's permanent stats (Go modc/permanent.go)
    0x5E70E005: "You don't have enough vim for that.",
    0x5E70E006: "You are too far from the shop.",
    # MAPRULES4: a map's own rules' alerts (Go botprofiles.MapRulesFeedbackDefs, in the same order)
    0x5E70E010: "Your team needs 10 more kills!",
    0x5E70E011: "The enemy needs 10 more kills!",
    0x5E70E012: "Your team needs 5 more kills!",
    0x5E70E013: "The enemy needs 5 more kills!",
    0x5E70E014: "Your team needs 3 more kills!",
    0x5E70E015: "The enemy needs 3 more kills!",
    0x5E70E016: "Match point: one more kill wins!",
    0x5E70E017: "The enemy is one kill from victory!",
    0x5E70E018: "First team to 10 kills wins!",
    0x5E70E019: "First team to 15 kills wins!",
    0x5E70E01A: "First team to 20 kills wins!",
    0x5E70E01B: "First team to 25 kills wins!",
    0x5E70E01C: "First team to 30 kills wins!",
    0x5E70E01D: "First team to 50 kills wins!",
    0x5E70E01E: "First team to the kill target wins!",
    0x5E70E01F: "Most kills when time runs out wins!",
    0x5E70E020: "Your team takes the lead!",
    0x5E70E021: "The enemy takes the lead!",
    0x5E70E022: "10 minutes left!",
    0x5E70E023: "5 minutes left!",
    0x5E70E024: "1 minute left!",
    0x5E70E025: "30 seconds left!",
    0x5E70E026: "Sudden death: the next kill wins!",
    # WINBIND-B: the Binding race's alerts (Go botprofiles.MapRulesFeedbackDefs, in the same order)
    0x5E70E027: "First team to destroy a Binding wins!",
    0x5E70E028: "First team to destroy 2 Bindings wins!",
    0x5E70E029: "First team to destroy 3 Bindings wins!",
    0x5E70E02A: "First team to destroy 6 Bindings wins!",
    0x5E70E02B: "First team to the Binding target wins!",
    0x5E70E02C: "Match point: one more Binding wins!",
    0x5E70E02D: "The enemy is one Binding from victory!",
    0x5E70E02E: "Most Bindings when time runs out wins!",
    0x5E70E02F: "Sudden death: next Binding or kill wins!",
    # PAUSE2c: the paused line (client_ui/pauseline/PauseLine.as's LINE_*; ~n~ the countdown's seconds)
    0x5E70E030: "The game is paused",
    0x5E70E031: "Paused by the Mortal team",
    0x5E70E032: "Paused by the Spirit team",
    0x5E70E033: "Resuming in ~n~",
}
# the Options menu's gameplay tab: the label of the check box client_ui/options/DragGrabOption.as adds (OptionDragGrab)
# and of the frame rate limit's dropdown client_ui/options/FpsCapOption.as adds (FPSCAP); and the in-match menu's pause
# button client_ui/options/PauseMenuButton.as adds (PAUSE2b); the HUD scale's dropdown client_ui/options/HudScaleOption.as
# adds (HUDSCALE2)
OPTIONS_LINES = {
    0x5E70F001: "Grab-style drag scroll (middle mouse)",
    0x5E70F002: "Frame Rate Limit",
    0x5E70F003: "PAUSE / UNPAUSE",
    0x5E70F004: "HUD Scale",
}
# the main menu's Waypoints icon's tooltip (ECON9; localepatch/economy.go): was "Waypoints can be purchased with real
# money."; 0x0fd84000 and 0x0fd84002 stay
FE_MM_LINES = {
    0x0FD84001: "Waypoints are earned by playing. Spend them on skins in the Collection.",
}
# the region texts (PREF3; localepatch/regions.go): Europe without "(alpha)", the new-feature notice's EU item
GAME_SERVER_REGION_LINES = {
    0x00000002: "Europe",
}
NEW_FEATURE_NOTIFY_LINES = {
    0x00000003: "Choose your Preferred Region!",
    0x00000004: "On a server with more than one region, pick your Preferred Region on the Play screen: your games "
                "are hosted there. In a group, every member's choice counts.",
}


def lobby_map_for(maps_dir):
    """The lobby's map line for a copy set up with the maps folder `maps_dir` (None: no folder): LOBBY_MAP_ANY when
    it holds a map package (a sub-folder with map.json), else None (LOBBY_LINES' own)."""
    if not maps_dir or not os.path.isdir(maps_dir):
        return None
    for name in os.listdir(maps_dir):
        if os.path.isfile(os.path.join(maps_dir, name, "map.json")):
            return LOBBY_MAP_ANY
    return None


# MAPTABLE: the maps a player copy may have besides The Dawngate (the client's own table names that one), and the
# client's map-name method (patched by patch_client.py's maptable) names every other LevelId by its line here
BUILT_IN_MAPS = [("MM_Map_v3", "Anshavar Pass")]


def level_id(name):
    """A map's LevelId: the AssetCatalog id of "<name>.Level" (FNV-1, 32 bit, of the lower-cased text)."""
    h = 0x811C9DC5
    for c in (name + ".Level").lower().encode("utf-8"):
        h = (h * 0x01000193) & 0xFFFFFFFF
        h ^= c
    return h


def map_lines(maps):
    """FE_CustomGameLobby's lines that name maps: {LevelId: display} for [(name, display)], the first of an id kept."""
    out = {}
    for name, display in maps:
        out.setdefault(level_id(name), display)
    return out


def folder_maps(maps_dir):
    """[(name, display)] of the maps folder's packages, in folder-name order: each sub-folder whose map.json reads and
    has both. The Go setup takes the packages it installs (those that pass mapc's rule check), so a broken package
    gets a line here only (a line nobody asks for)."""
    if not maps_dir or not os.path.isdir(maps_dir):
        return []
    out = []
    for sub in sorted(os.listdir(maps_dir)):
        path = os.path.join(maps_dir, sub, "map.json")
        try:
            with open(path, encoding="utf-8") as f:
                m = json.load(f)
        except (OSError, ValueError):
            continue
        if isinstance(m, dict) and isinstance(m.get("name"), str) and isinstance(m.get("display"), str) \
                and m["name"] and m["display"]:
            out.append((m["name"], m["display"]))
    return out
URL_PAGES = {  # line id -> page
    0x00000001: "terms", 0x00000002: "privacy", 0x00000003: "password", 0x00000004: "signup",
    0x00000005: "signup", 0x00000006: "signup", 0x00000007: "terms", 0x00000100: "", 0x00000101: "",
    0x00000103: "",
}

# the server picker's own links (server/internal/setup/localepatch's LinkSlots): Sign up now! and Forgot Password? of
# each server in the login screen's list, by its slot, always to the HTTP port of the address the copy is patched for
# (Start-Client's front answers them), also in a copy with a website
LINK_SLOTS = 64
SLOT_SIGNUP, SLOT_PASSWORD = 0x5E70B100, 0x5E70B200

_LINE = re.compile(rb"0[xX]([0-9A-Fa-f]{8}) ")
_DOMAIN = re.compile(r"[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)+"
                     r"(?::[0-9]{1,5})?")


class LocaleError(Exception):
    pass


def check_options(host, http_port=HTTP_PORT, web_domain=None):
    """The checked (host, port, domain): host an IPv4 address, the port 1..65535, the domain a DNS name with dots
    (ASCII letters, digits, '-'), optionally :port, lower-cased; None/'' = no website."""
    try:
        ipaddress.IPv4Address(host)
    except (ipaddress.AddressValueError, ValueError):
        raise LocaleError(f"the server address must be an IPv4 address, not {host!r}") from None
    if not isinstance(http_port, int) or not 1 <= http_port <= 65535:
        raise LocaleError(f"the HTTP port must be 1..65535, not {http_port!r}")
    if web_domain:
        if not web_domain.isascii() or not _DOMAIN.fullmatch(web_domain):
            raise LocaleError(f"the web domain must be a DNS name such as dawngate.example.org, not {web_domain!r}")
        _, _, port = web_domain.partition(":")
        if port and not 1 <= int(port) <= 65535:
            raise LocaleError(f"the web domain's port must be 1..65535, not {port}")
        web_domain = web_domain.lower()
    return host, http_port, web_domain or None


def site_base(host, http_port=HTTP_PORT, web_domain=None):
    """Where the links point: the website or dgserver's own pages on its HTTP port."""
    host, http_port, web_domain = check_options(host, http_port, web_domain)
    if web_domain:
        return f"https://{web_domain}/"
    return f"http://{host}:{http_port}/{FALLBACK_PREFIX}"


def tables(host, http_port=HTTP_PORT, web_domain=None, lobby_map=None, maps=()):
    """{table instance: {line id: new text}}; lobby_map replaces the lobby's map line (lobby_map_for), maps are the
    maps folder's ((name, display), folder_maps), whose lines follow BUILT_IN_MAPS' (map_lines)."""
    base = site_base(host, http_port, web_domain)
    urls = {i: base + p for i, p in URL_PAGES.items()}
    for slot in range(LINK_SLOTS):
        for first, page in ((SLOT_SIGNUP, "signup"), (SLOT_PASSWORD, "password")):
            urls[first + slot] = f"http://{host}:{http_port}/{FALLBACK_PREFIX}pick/{slot}/{page}"
    lobby = {LOBBY_MAP_LINE: lobby_map} if lobby_map else dict(LOBBY_LINES)
    for lid, text in map_lines(BUILT_IN_MAPS + list(maps)).items():
        lobby.setdefault(lid, text)
    return {BLAZE_ERRORS: dict(ERROR_LINES), URLS: urls, LOGIN_SCREEN: dict(LOGIN_LINES),
            FE_LEADERBOARD: dict(LEADERBOARD_LINES), FE_MATCH_TYPE: dict(MATCH_TYPE_LINES),
            FE_CUSTOM_GAME_LOBBY: lobby, HUD: dict(HUD_LINES), LABS_ALERTS: dict(LABS_ALERTS_LINES),
            GAME_SERVER_REGION: dict(GAME_SERVER_REGION_LINES), NEW_FEATURE_NOTIFY: dict(NEW_FEATURE_NOTIFY_LINES),
            OPTIONS: dict(OPTIONS_LINES), FE_MM: dict(FE_MM_LINES)}


def without_lines_of(text, lines):
    """`lines` without the ids the table `text` already has (FE_CustomGameLobby's lines are only appended)."""
    have = set()
    for part in text.split(b"\n"):
        m = _LINE.match(part[3:] if part.startswith(b"\xef\xbb\xbf") else part)
        if m:
            have.add(int(m.group(1), 16))
    return {lid: t for lid, t in lines.items() if lid not in have}


def patch_table(text, lines):
    """The table `text` (bytes) with `lines` ({id: str}) put in (the module docstring's rule)."""
    parts = text.split(b"\n")
    seen = set()
    for i, part in enumerate(parts):
        body, cr = (part[:-1], b"\r") if part.endswith(b"\r") else (part, b"")
        bom = b""
        if i == 0 and body.startswith(b"\xef\xbb\xbf"):
            bom, body = b"\xef\xbb\xbf", body[3:]
        m = _LINE.match(body)
        if not m:
            continue
        lid = int(m.group(1), 16)
        if lid in lines:
            seen.add(lid)
            parts[i] = bom + body[:m.end()] + lines[lid].encode("utf-8") + cr
    out = b"\n".join(parts)
    missing = sorted(set(lines) - seen)
    if missing:
        if out and not out.endswith(b"\n"):
            out += b"\r\n"
        out += (ADDED_COMMENT + "\r\n").encode("utf-8")
        for lid in missing:
            out += f"0x{lid:08x} {lines[lid]}\r\n".encode("utf-8")
    return out


def find_table(pkg, instance):
    for e in pkg.entries:
        if e.type == STRING_TYPE and e.group == STRING_GROUP and e.instance == instance:
            return pkg.read(e)
    return b""


def build(locale_path, host, http_port=HTTP_PORT, web_domain=None, lobby_map=None, maps=()):
    """The bytes of AA_Server.package made from the copy's Locale.package at `locale_path`."""
    pkg = dbpf.Package(locale_path)
    want = tables(host, http_port, web_domain, lobby_map, maps)
    out = []
    for inst in sorted(want):
        text, lines = find_table(pkg, inst), want[inst]
        if inst == FE_CUSTOM_GAME_LOBBY:  # a map whose LevelId is a shipped line's id is left out
            lines = without_lines_of(text, lines)
        out.append((STRING_TYPE, STRING_GROUP, inst, patch_table(text, lines)))
    return dbpf.write_package(out)


def paths(data_dir):
    loc = os.path.join(data_dir, *LOCALE_DIR)
    return os.path.join(loc, SHIPPED), os.path.join(loc, PACKAGE)


def main(argv):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("data_dir", help="working copy game/Data directory")
    ap.add_argument("--host", default="127.0.0.1", help="the server address the copy is patched for")
    ap.add_argument("--http-port", type=int, default=HTTP_PORT, help="dgserver's HTTP port (its fallback pages)")
    ap.add_argument("--web-domain", help="the server's website: the links go to https://<D>/<page>")
    ap.add_argument("--maps", help="the maps folder the copy is set up with (the lobby's map lines: lobby_map_for, "
                                     "folder_maps)")
    mode = ap.add_mutually_exclusive_group()
    mode.add_argument("--check", action="store_true", help="exit 1 when the package isn't current")
    mode.add_argument("--remove", action="store_true", help="delete the package")
    mode.add_argument("--print", action="store_true", help="print the lines put in and where the links go")
    a = ap.parse_args(argv[1:])
    if not sys.flags.isolated:
        sys.exit("run this with python -I: it reads the game's files")
    data_dir = os.path.abspath(a.data_dir)
    if os.sep + "ia_" in data_dir or "/ia_" in data_dir:
        sys.exit("refusing to patch a pristine extraction (client/ia_*); use a working copy")
    shipped, added = paths(data_dir)
    try:
        if a.print:
            for inst, lines in tables(a.host, a.http_port, a.web_domain, lobby_map_for(a.maps),
                                      folder_maps(a.maps)).items():
                for lid, text in sorted(lines.items()):
                    print(f"{inst:08X} 0x{lid:08x} {text}")
            return 0
        if a.remove:
            if os.path.isfile(added):
                os.remove(added)
                print(f"removed {added}")
            return 0
        want = build(shipped, a.host, a.http_port, a.web_domain, lobby_map_for(a.maps), folder_maps(a.maps))
    except (LocaleError, OSError, ValueError) as e:
        sys.exit(f"patch_locale: {e}")
    digest = hashlib.sha256(want).hexdigest()[:16]
    have = open(added, "rb").read() if os.path.isfile(added) else None
    if have == want:
        print(f"{added}: current ({digest}, links {site_base(a.host, a.http_port, a.web_domain)})")
        return 0
    if a.check:
        print(f"{added}: {'missing' if have is None else 'not current'} (want {digest})")
        return 1
    tmp = added + ".partial"
    with open(tmp, "wb") as f:
        f.write(want)
    os.replace(tmp, added)
    print(f"{added}: written ({len(want)} bytes, {digest}, links {site_base(a.host, a.http_port, a.web_domain)})")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
