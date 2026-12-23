"""Builds the compiled bytes of our UI classes from their ActionScript source, or checks the committed ones.

Our classes run inside the game's own UI movies, each placed there by four added SWF tags (the game's bytecode stays
as it is; re/scripts/patch_login_movie.py and its Go port, server/internal/setup/moviepatch, insert them):
    picker        client_ui/serverpicker/ServerPicker.as, the server picker on the login screen (Start-Client's
                  picker mode), in UI/Scaleform/LoginScreen/LoginScreen_BG.gfx
    matchoptions  client_ui/matchoptions/BotCheckbox.as, the "Fill open seats with bots" check box of the CREATE GAME
                  dialog, in UI/Scaleform/Battlegrounds/MatchOptionsUI.gfx
    chatrooms     client_ui/chatrooms/AutoRooms.as, which opens the chat rooms the server marks as open by default
                  once per login (minimised, without the focus), in UI/Scaleform/Global/Chat.gfx
    aftaction     client_ui/aftaction/AfterActionTabs.as, the After Action Review's tabs (Scoreboard, Match Stats,
                  Recent Games: the server's match history pages in a web view), in
                  UI/Scaleform/Battlegrounds/AfterActionReviewUI.gfx
    matchtype     client_ui/matchtype/RegionPicker.as, the play screen's Preferred Region dropdown (the server's regions
                  over the UI channel, in place of the game's region buttons), in UI/Scaleform/Battlegrounds/MatchTypeUI.gfx
    pvplobby      client_ui/pvplobby/PartyRegion.as, the party lobby's Preferred Region (the player's own, read-only,
                  in place of the game's region choice), in UI/Scaleform/Battlegrounds/PVPLobbyUI.gfx
    itemshop      client_ui/itemshop/ShopRefund.as, the item shop's inline refund (badges on the slots whose purchase
                  of this visit can be undone, the Refund texts and tooltip line), in UI/Scaleform/HUD/ItemShopUI.gfx
    shopsets      client_ui/itemshop/ShopSets.as, the player's own item sets in the shop's drop-down of recommended
                  items, in the same movie, after itemshop's tags (character and depth 2001)
    collection    client_ui/collection/CollectionItems.as, the Collection's Items category (the match items as the
                  Collection's own cards), in the front end's UI/Scaleform/CDN/swf/code/UIRuntime.gfx
    lobby         client_ui/lobby/LobbyReady.as, the custom game lobby's ready check (the READY toggle, the tiles'
                  marks, the host's START held until all are ready; in the same ABC the match rules, the draft board and
                  the new players' sprouts, prompt and scoreboard marks; it talks to the server over the UI channel,
                  client_ui/common/opendawngate/ServerChannel.as), in the same movie as collection, after its tags
                  (character and depth 2001)
    leaderboard   client_ui/leaderboard/LeaderboardRating.as, the Leaderboard's Rating column, in the same movie
                  as collection, after lobby's tags (character and depth 2002)
    profile       client_ui/profile/ProfileModes.as, the Profile screen's game-type tabs (the server answers its stats
                  in the chosen type; the tabs are client_ui/common/opendawngate/GameTabs.as, shared with the
                  Leaderboard's), in the same movie as collection, after leaderboard's tags (character and depth 2003)
    roletip       client_ui/roletip/RoleVimTip.as, the role's vim in the match HUD's role icon tooltip (the
                  role's bonuses read through the game's own GetAbilityDescription), in the same movie as collection,
                  after profile's tags (character and depth 2004)
    welcometip    client_ui/welcometip/WelcomeTip.as, which opens the Welcome tip by itself at the start of a guided
                  practice (the tips' own open call, once; told by the play screen's class, matchtype), in the same
                  movie as collection, after the HUD scale's tags (hudscale; character and depth 2006)
    options       client_ui/options/DragGrabOption.as, the Options menu's "Grab-style drag scroll (middle mouse)" check
                  box (one of the gameplay tab's own, OptionDragGrab), in UI/Scaleform/Options/Options_GameSettings.gfx
    loginauto     client_ui/loginauto/LoginAuto.as, the login without a form (Start-Client's launcher mode): a cover over
                  the login screen that presses the movie's own LOGIN once, in UI/Scaleform/LoginScreen/LoginScreen_BG.gfx
                  (instead of the picker; the same character and depth)
    loadouts      client_ui/loadouts/LoadoutShapers.as, the Loadouts screen's shaper dropdown (each shaper's own
                  loadouts beside the shared ones), in UI/Scaleform/Battlegrounds/Perks.gfx
    itemseteditor client_ui/loadouts/ItemSetEditor.as (with ItemSetData.as and ItemSetDoc.as), the same screen's tab
                  "Items", in the same movie, after loadouts' tags (character and depth 2001)
    itemsets      client_ui/itemsets/ItemSets.as, the player's item sets (over the UI channel, for the editor and the
                  match's shop), in the same movie as collection, after powerboard's tags (character and depth 2008)
    optionsmm     client_ui/options/PauseMenuButton.as (with PanelCorner.as, the panel's cut corner), the PAUSE / UNPAUSE
                  button of the menu a match's ESC opens, in
                  UI/Scaleform/Options/optionsMM.gfx (in the same added archive as options)
Their compiled form is committed (as hex text, 32 bytes a line), so the release and the setup need no compiler:
    client_ui/<folder>/<Class>.abc.hex                 the class as an ABC (ActionScript bytecode) file
    server/internal/setup/moviepatch/<name>_tags.hex   the four SWF tags the setup adds to the movie:
        DefineSprite  character 2000 (a second class of the same movie 2001, ...), one empty frame
        DoABC         the ABC above (lazy initialization, named after the class in lower case)
        SymbolClass   2000 -> the class (itemshop also binds the movie's own character 250, the vim symbol it
                      places as mcCoins, to ShopVim, so the class can make the game's flame)
        PlaceObject3  the character at its depth (2000, 2001, ...) on the root timeline, no instance name (the
                      movies' document classes are sealed: an instance name would make the player set a property
                      they don't have)

Compiling needs the Apache Flex SDK's mxmlc (4.16.1), a playerglobal.swc for Flash Player 11.1 and Java: by default
tools/flex_sdk_4.16.1, tools/ffdec_26.3.0/flashlib/playerglobal32_0.swc and tools/jdk-21.0.12.1+1 of this checkout (or
of a folder above it), else the environment variables FLEX_SDK, PLAYERGLOBAL and JAVA. mxmlc writes the same ABC for
the same source, so `check` can compare byte for byte.

Usage:
    python -I re/scripts/build_picker.py build [picker|matchoptions|chatrooms|aftaction|matchtype|pvplobby|itemshop|shopsets|collection|lobby|leaderboard|profile|roletip|options|optionsmm|loginauto|loadouts|itemseteditor|itemsets]   # compile and write both files (default: all)
    python -I re/scripts/build_picker.py check [picker|matchoptions|chatrooms|aftaction|matchtype|pvplobby|itemshop|shopsets|collection|lobby|leaderboard|profile|roletip|options|optionsmm|loginauto|loadouts|itemseteditor|itemsets]   # compile into a temporary folder; exit 1 if a
                                                                         file differs
    python -I re/scripts/build_picker.py tags <file.abc> <out.hex> [--spec picker|matchoptions|chatrooms|aftaction|matchtype|pvplobby|itemshop|shopsets|collection|lobby|leaderboard|profile|roletip|options|optionsmm|loginauto|loadouts|itemseteditor|itemsets]   # only the tags
    python -I re/scripts/build_picker.py compile <Source.as> <out_tags.hex>   # a throwaway class (a spike): its tags,
                                                     character 2000 at depth 2000, class = the file's name
"""
import os
import shutil
import struct
import subprocess
import sys
import tempfile
import zlib

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
MOVIEPATCH = os.path.join(REPO, "server", "internal", "setup", "moviepatch")
COMMON_SOURCE = os.path.join(REPO, "client_ui", "common")  # what our classes share (opendawngate.ServerChannel)
CHAR_ID = 2000
DEPTH = 2000


class Spec:
    """One class: its source, its committed files, its character id and depth in its movie."""

    def __init__(self, folder, class_name, tags_name, symbols=(), char_id=CHAR_ID, depth=DEPTH):
        self.source_dir = os.path.join(REPO, "client_ui", folder)
        self.class_name = class_name
        self.source = os.path.join(self.source_dir, class_name + ".as")
        self.abc_out = os.path.join(self.source_dir, class_name + ".abc.hex")
        self.tags_out = os.path.join(MOVIEPATCH, tags_name)
        self.abc_name = class_name.lower()
        self.char_id = char_id  # a second class in the same movie takes the next free id and depth (2001, ...)
        self.depth = depth
        self.symbols = tuple(symbols)  # more SymbolClass pairs: (a character of the movie, a class of ours)


SPECS = {
    "picker": Spec("serverpicker", "ServerPicker", "picker_tags.hex"),
    "matchoptions": Spec("matchoptions", "BotCheckbox", "matchoptions_tags.hex"),
    "chatrooms": Spec("chatrooms", "AutoRooms", "chatrooms_tags.hex"),
    "aftaction": Spec("aftaction", "AfterActionTabs", "aftaction_tags.hex"),
    "matchtype": Spec("matchtype", "RegionPicker", "matchtype_tags.hex"),
    "pvplobby": Spec("pvplobby", "PartyRegion", "pvplobby_tags.hex"),
    "itemshop": Spec("itemshop", "ShopRefund", "itemshop_tags.hex", symbols=((250, "ShopVim"),)),
    "shopsets": Spec("itemshop", "ShopSets", "shopsets_tags.hex", char_id=2001, depth=2001),
    "collection": Spec("collection", "CollectionItems", "collection_tags.hex"),
    "lobby": Spec("lobby", "LobbyReady", "lobby_tags.hex", char_id=2001, depth=2001),
    "leaderboard": Spec("leaderboard", "LeaderboardRating", "leaderboard_tags.hex", char_id=2002, depth=2002),
    "profile": Spec("profile", "ProfileModes", "profile_tags.hex", char_id=2003, depth=2003),
    "roletip": Spec("roletip", "RoleVimTip", "roletip_tags.hex", char_id=2004, depth=2004),
    "hudscale": Spec("hudscale", "HudScale", "hudscale_tags.hex", char_id=2005, depth=2005),
    "welcometip": Spec("welcometip", "WelcomeTip", "welcometip_tags.hex", char_id=2006, depth=2006),
    "powerboard": Spec("powerboard", "PowerBoard", "powerboard_tags.hex", char_id=2007, depth=2007),
    "options": Spec("options", "DragGrabOption", "options_tags.hex", symbols=((74, "OptPanelBody"), (77, "OptPanelBar"))),
    "optionsmm": Spec("options", "PauseMenuButton", "optionsmm_tags.hex"),
    "pauseline": Spec("pauseline", "PauseLine", "pauseline_tags.hex"),
    "loginauto": Spec("loginauto", "LoginAuto", "loginauto_tags.hex"),
    "itemsets": Spec("itemsets", "ItemSets", "itemsets_tags.hex", char_id=2008, depth=2008),
    "loadouts": Spec("loadouts", "LoadoutShapers", "loadouts_tags.hex"),
    "itemseteditor": Spec("loadouts", "ItemSetEditor", "itemseteditor_tags.hex", char_id=2001, depth=2001),
}
# The picker's names, as before the specs (the tests and older tools read them).
SOURCE_DIR = SPECS["picker"].source_dir
SOURCE = SPECS["picker"].source
ABC_OUT = SPECS["picker"].abc_out
TAGS_OUT = SPECS["picker"].tags_out
CLASS_NAME = SPECS["picker"].class_name
ABC_NAME = SPECS["picker"].abc_name


def find_tool(env, *rel):
    if os.environ.get(env):
        return os.environ[env]
    here = REPO
    for _ in range(5):
        p = os.path.join(here, "tools", *rel)
        if os.path.exists(p):
            return p
        here = os.path.dirname(here)
    raise SystemExit(f"{os.path.join('tools', *rel)} not found: set {env} (see the docstring)")


def compile_swf(out_swf, source=SOURCE):
    java = find_tool("JAVA", "jdk-21.0.12.1+1", "bin", "java.exe" if os.name == "nt" else "java")
    if os.path.isdir(java):
        java = os.path.join(java, "bin", "java.exe" if os.name == "nt" else "java")
    flex = find_tool("FLEX_SDK", "flex_sdk_4.16.1")
    pg = find_tool("PLAYERGLOBAL", "ffdec_26.3.0", "flashlib", "playerglobal32_0.swc")
    cmd = [java, "-Xmx512m", "-Dsun.io.useCanonCaches=false", "-Djava.util.Arrays.useLegacyMergeSort=true",
           "-jar", os.path.join(flex, "lib", "mxmlc.jar"), "+flexlib=" + os.path.join(flex, "frameworks"),
           "-load-config=", "-external-library-path=" + pg, "-source-path=" + os.path.dirname(os.path.abspath(source)),
           "-source-path+=" + COMMON_SOURCE,
           "-target-player=11.1", "-swf-version=13", "-debug=false", "-optimize=true", "-default-size=1,1",
           "-output=" + out_swf, source]
    r = subprocess.run(cmd, capture_output=True, text=True)
    if r.returncode != 0:
        sys.stdout.write(r.stdout)
        sys.stderr.write(r.stderr)
        raise SystemExit(f"mxmlc failed ({r.returncode})")
    warnings = [ln for ln in (r.stdout + r.stderr).splitlines() if "Warning" in ln]
    for ln in warnings:
        print(ln)


def swf_abc(path):
    """The only DoABC tag's abcFile bytes from a SWF (FWS or CWS)."""
    with open(path, "rb") as f:
        raw = f.read()
    if raw[:3] == b"CWS":
        body = zlib.decompress(raw[8:])
    elif raw[:3] == b"FWS":
        body = raw[8:]
    else:
        raise SystemExit(f"{path}: not a SWF")
    pos = (5 + 4 * (body[0] >> 3) + 7) // 8 + 4
    found = []
    while pos < len(body):
        (h,) = struct.unpack_from("<H", body, pos)
        code, ln, hdr = h >> 6, h & 0x3F, 2
        if ln == 0x3F:
            (ln,) = struct.unpack_from("<I", body, pos + 2)
            hdr = 6
        data = body[pos + hdr:pos + hdr + ln]
        if code == 82:
            name_end = data.index(b"\0", 4)
            found.append(data[name_end + 1:])
        elif code == 72:
            found.append(data)
        pos += hdr + ln
        if code == 0:
            break
    if len(found) != 1:
        raise SystemExit(f"{path}: {len(found)} DoABC tags, expected 1")
    return found[0]


def tag(code, data):
    if len(data) < 0x3F:
        return struct.pack("<H", (code << 6) | len(data)) + data
    return struct.pack("<HI", (code << 6) | 0x3F, len(data)) + data


def class_tags(abc, class_name, abc_name, char_id=CHAR_ID, depth=DEPTH, more=()):
    """DefineSprite, DoABC, SymbolClass (the class, then `more` pairs) and PlaceObject3 (no name) for one class."""
    sprite = tag(39, struct.pack("<HH", char_id, 1) + tag(1, b"") + tag(0, b""))
    doabc = tag(82, struct.pack("<I", 1) + abc_name.encode() + b"\0" + abc)
    pairs = [(char_id, class_name)] + list(more)
    symbols = tag(76, struct.pack("<H", len(pairs)) + b"".join(struct.pack("<H", c) + n.encode() + b"\0"
                                                                 for c, n in pairs))
    place = tag(70, bytes([0x06, 0x00]) + struct.pack("<HH", depth, char_id) + b"\0")  # HasCharacter|HasMatrix
    return sprite + doabc + symbols + place


def picker_tags(abc, spec=None):
    spec = spec or SPECS["picker"]
    return class_tags(abc, spec.class_name, spec.abc_name, spec.char_id, spec.depth, spec.symbols)


def compile_all(out_dir, spec=None):
    spec = spec or SPECS["picker"]
    swf = os.path.join(out_dir, spec.class_name + ".swf")
    compile_swf(swf, spec.source)
    abc = swf_abc(swf)
    return abc, picker_tags(abc, spec)


def to_hex(data):
    """The committed form of the bytes: lower-case hex, 32 bytes a line, LF (text, so the repository holds no binary)."""
    return "".join(data[i:i + 32].hex() + "\n" for i in range(0, len(data), 32)).encode("ascii")


def read(path):
    try:
        with open(path, "rb") as f:
            return f.read()
    except OSError:
        return None


def specs_of(names):
    for n in names:
        if n not in SPECS:
            raise SystemExit(f"unknown class '{n}': one of {', '.join(SPECS)}")
    return [SPECS[n] for n in (names or list(SPECS))]


def compiled(spec):
    tmp = tempfile.mkdtemp(prefix="build_picker_")
    try:
        return compile_all(tmp, spec)
    finally:
        shutil.rmtree(tmp, ignore_errors=True)


def main(argv):
    args = argv[1:]
    if args and args[0] == "build":
        for spec in specs_of(args[1:]):
            abc, tags = compiled(spec)
            for path, data in ((spec.abc_out, abc), (spec.tags_out, tags)):
                with open(path, "wb") as f:
                    f.write(to_hex(data))
                print(f"{os.path.relpath(path, REPO)}: {len(data)} bytes (as hex)")
        return 0
    if args and args[0] == "check":
        bad = 0
        for spec in specs_of(args[1:]):
            abc, tags = compiled(spec)
            for path, data in ((spec.abc_out, abc), (spec.tags_out, tags)):
                try:
                    same = bytes.fromhex(read(path).decode("ascii")) == data  # whatever the line ends
                except (AttributeError, ValueError):  # missing or not hex
                    same = False
                bad += not same
                print(f"{os.path.relpath(path, REPO)}: {'the source compiles to these bytes' if same else 'DIFFERS from the source (run build)'}")
        return 1 if bad else 0
    if len(args) in (3, 5) and args[0] == "tags":
        spec = SPECS["picker"]
        if len(args) == 5:
            if args[3] != "--spec":
                print(__doc__)
                return 2
            spec = specs_of([args[4]])[0]
        with open(args[1], "rb") as f:
            data = picker_tags(f.read(), spec)
        with open(args[2], "wb") as f:
            f.write(to_hex(data))
        print(f"{args[2]}: {len(data)} bytes")
        return 0
    if len(args) == 3 and args[0] == "compile":
        source = os.path.abspath(args[1])
        name = os.path.splitext(os.path.basename(source))[0]
        tmp = tempfile.mkdtemp(prefix="build_picker_")
        try:
            swf = os.path.join(tmp, name + ".swf")
            compile_swf(swf, source)
            data = class_tags(swf_abc(swf), name, name.lower())
        finally:
            shutil.rmtree(tmp, ignore_errors=True)
        with open(args[2], "wb") as f:
            f.write(to_hex(data))
        print(f"{args[2]}: {len(data)} bytes ({name}, character {CHAR_ID} at depth {DEPTH})")
        return 0
    print(__doc__)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv))
