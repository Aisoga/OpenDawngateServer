"""Tests of the movie patcher of the server picker, the bot check box, the chat rooms class and the review's tabs
(re/scripts/patch_login_movie.py) and their
committed bytes.

The made-up movie and its patched form have the SHA-256s that server/internal/setup/moviepatch's Go tests pin (the
Go port writes the same bytes); the encoder and archive writer the ones server/internal/setup/snap's tests pin. With
the game's files (client/ia_Dawngate/Dawngate, or DAWNGATE_GAME) the player's own LoginScreen.snap is patched too and
read back, and its Battlegrounds.snap with the bot check box (with DAWNGATE_MATCHOPTIONS_GO naming the file that Go's
TestBuildMatchOptions854 wrote with DAWNGATE_MATCHOPTIONS_OUT, compared byte for byte), and its Global.snap with the
class that opens the chat rooms the server marks as open by default (DAWNGATE_CHATROOMS_GO naming the file that
TestBuildChatRooms854 wrote with DAWNGATE_CHATROOMS_OUT), and its Battlegrounds.snap with the After Action Review's tabs
and the web root file (DAWNGATE_AFTERACTION_GO naming the file TestBuildAfterAction854 wrote with
DAWNGATE_AFTERACTION_OUT), and its HUD.snap with the item shop's inline refund and item sets (DAWNGATE_ITEMSHOP_GO naming the file
TestBuildItemShop854 wrote with DAWNGATE_ITEMSHOP_OUT), and its code.snap with the Collection's Items
(DAWNGATE_COLLECTION_GO naming the file TestBuildCollection854 wrote with DAWNGATE_COLLECTION_OUT, and the content
beside it), and its Options.snap with the Options menu's drag scroll check box (DAWNGATE_OPTIONS_GO naming
the file TestBuildOptions854 wrote with DAWNGATE_OPTIONS_OUT), and its HUD.snap with the paused line (DAWNGATE_PAUSELINE_GO
naming the file TestBuildPauseLine854 wrote with DAWNGATE_PAUSELINE_OUT), and its Battlegrounds.snap with the Loadouts
screen's shaper dropdown (DAWNGATE_LOADOUTS_GO naming the file TestBuildLoadouts854 wrote with DAWNGATE_LOADOUTS_OUT), and its LoginScreen.snap with the login
without a form's cover (DAWNGATE_LOGINAUTO_GO naming the file TestBuildLoginAuto854 wrote with DAWNGATE_LOGINAUTO_OUT). --compile also checks that the committed ABC and tags are what the source compiles to (build_picker.py
check; needs the Flex SDK and Java).

Usage:
    python -I re/scripts/test_picker.py [--compile]
"""
import hashlib
import os
import re
import struct
import sys
import tempfile
import zlib

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)  # -I drops the script folder
import patch_login_movie as plm  # noqa: E402
import snap  # noqa: E402

REPO = os.path.dirname(os.path.dirname(HERE))
# a made-up HUD.snap (the synth movie) with the tags b"OURTAGS" through the itemshop spec, as itemshop_test.go pins it
ITEMSHOP_SYNTH_SHA = "5094c226d16433e5616eaede8b29ea86fb503aa34bb508d9b2a017b9ccb80009"
# the item list of the made-up content (server/testdata/collection/content.json), and a made-up code.snap (the synth
# movie) with the tags b"OURTAGS" and that list through the collection spec, as collection_test.go pins them
COLLECTION_LIST_SHA = "60ed944ce678df5c0caea1bf3ff28d8f8f6ebce6f392082d3158fd1c78a5f9ea"
COLLECTION_SYNTH_SHA = "1285191cb22c588e30ece5118dd0dccd9722fc8884035446e36765454f20e955"
# the same with a second class's tags b"MORETAGS" after them (the lobby's ready check's Part), as collection_test.go
COLLECTION_SYNTH_TWO_SHA = "847d79f8cf761672d8e5ec55ef4ae69325502ed30e11f20bb59bcec6cc76e629"
# the role-vim tooltip's archive zz_RoleVim.snap (its settings saying "package 1"), as collection_test.go pins it
ROLEVIM_ARCHIVE_SHA = "08ba414990e837447e797e3cb44a5f748129e529e2ea0efa1884b9dcd5198380"


def sha(b):
    return hashlib.sha256(b).hexdigest()


def tag(code, data):
    if len(data) < 0x3F:
        return struct.pack("<H", (code << 6) | len(data)) + data
    return struct.pack("<HI", (code << 6) | 0x3F, len(data)) + data


def synth():
    """The made-up movie of moviepatch_test.go's synth(): an import, a sprite with a nested long tag, a symbol, a
    placed object at depth 3, two frames."""
    body = bytes([0x00]) + struct.pack("<HH", 24 << 8, 1)
    body += tag(69, struct.pack("<I", 8))
    body += tag(9, b"\x10\x20\x30")
    body += tag(71, b"lib.swf\0\x01\x00" + struct.pack("<HH", 1, 9) + b"Imp\0")
    body += tag(39, struct.pack("<HH", 5, 1) + tag(2, struct.pack("<H", 7) + bytes(70)) + tag(1, b"") + tag(0, b""))
    body += tag(76, struct.pack("<HH", 1, 5) + b"Foo\0")
    body += tag(26, bytes([0x02]) + struct.pack("<HH", 3, 5))
    body += tag(1, b"") + tag(1, b"") + tag(0, b"")
    return b"CFX\x0c" + struct.pack("<I", len(body) + 8 - 100) + plm.zlib_stored(body)


def lcg(n, mod):
    x, out = 1, bytearray()
    for _ in range(n):
        x = (x * 1103515245 + 12345) & 0x7FFFFFFF
        out.append((97 + (x >> 16) % mod) & 0xFF)
    return bytes(out)


def game_dir():
    if os.environ.get("DAWNGATE_GAME"):
        return os.environ["DAWNGATE_GAME"]
    here = REPO
    for _ in range(5):
        cand = os.path.join(here, "client", "ia_Dawngate", "Dawngate")
        if os.path.isfile(os.path.join(cand, "game", "Data", "LoginScreen.snap")):
            return cand
        here = os.path.dirname(here)
    return None


def main(argv):
    if not sys.flags.isolated:
        sys.exit("run this with python -I: it reads the game's files")
    bad = 0

    def check(ok, what):
        nonlocal bad
        print(f"  {'ok     ' if ok else 'FAILED '} {what}")
        bad += not ok

    m = synth()
    check(sha(m) == "28afbd4438f7fc9e187c6c81e86cecbaf714502fab19f24893a385d0386aab68" and len(m) == 170, "the made-up movie")
    out = plm.patch_movie(m, b"OURTAGS")
    check(sha(out) == "2de38d5f994b8b116ec59c105917d030e7e882e68e81afd747f876b30a689b4b" and len(out) == 177,
          "patched as moviepatch_test.go pins it")
    check(plm.zlib_stored(b"").hex() == "7801010000ffff00000001", "an empty stored zlib stream")
    for name, data, want in (
            ("zeros", bytes(70000), "ce16974b6d393c0283bfc283b34a1764d29bb6a9ccfe6f96669eb5e55a597a86"),
            ("lcg7", lcg(200000, 7), "eb802cfe0142a0359ee2c587dd9b17eabce0d9badd896ae64106ad29182e0d2f")):
        check(sha(snap.snappy_compress(data)) == want, f"snappy_compress({name}) as snap/encode_test.go pins it")
    arc = plm.pack_bytes([("a/one.txt", b"hello hello hello hello, said the snappy encoder to the hello"),
                          ("b/two.bin", lcg(200000, 7))])
    check(sha(arc) == "355e68850a27f0b05de2945b07d36d4739556355559093206c05194af1f4bd16", "pack_bytes as Pack pins it")
    for what, data in (("twice", plm.patch_movie(m, plm.read_tags())), ("not a movie", b"FWS\x0c\0\0\0\0")):
        try:
            plm.patch_movie(data, plm.read_tags())
            check(False, f"refused: {what}")
        except plm.MovieError:
            check(True, f"refused: {what}")

    # the class's English fallbacks are the locale package's lines (patch_locale.py, its Go twin localepatch)
    import patch_locale  # noqa: E402
    with open(os.path.join(REPO, "client_ui", "serverpicker", "ServerPicker.as"), encoding="utf-8") as f:
        source = f.read()
    fallbacks = {int(i, 16): t for i, t in re.findall(r'\[(0x5e70a1[0-9a-f]{2}), "((?:[^"\\]|\\.)*)"\]', source)}
    locale = {i: t for i, t in patch_locale.LOGIN_LINES.items() if i >> 8 == 0x5E70A1}
    check(fallbacks == locale and len(locale) == 49,
          f"the picker's {len(fallbacks)} texts are the locale package's {len(locale)} LoginScreen lines")

    tags = plm.read_tags()
    codes = [c for c, *_ in plm.tags_of(tags, 0, len(tags))]
    check(codes == [39, 82, 76, 70], f"picker_tags.hex: DefineSprite, DoABC, SymbolClass, PlaceObject3 ({codes})")

    # the CREATE GAME dialog's bot check box: the same patcher with its spec
    mo = plm.SPECS["matchoptions"]
    mtags = plm.read_tags(mo.tags)
    mt = plm.tags_of(mtags, 0, len(mtags))
    check([c for c, *_ in mt] == [39, 82, 76, 70] and mt[-1][3] == len(mtags),
          "matchoptions_tags.hex: DefineSprite, DoABC, SymbolClass, PlaceObject3")
    check(plm._pairs(mtags, mt[2][2], mt[2][3]) == [(2000, "BotCheckbox")], "its SymbolClass: 2000 -> BotCheckbox")
    check(mtags[mt[3][2]:mt[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2000, 2000) + b"\0",
          "its PlaceObject3: character 2000 at depth 2000, no name")
    once = plm.patch_movie(m, mtags, mo)
    check(plm.patch_movie(m, b"OURTAGS", mo) == out, "the spec patches as the picker's (the same bytes)")
    try:
        plm.patch_movie(once, mtags, mo)
        check(False, "refused: the bot check box twice")
    except plm.MovieError as e:
        check("the bot check box already" in str(e), f"refused: the bot check box twice ({e})")
    with open(os.path.join(REPO, "client_ui", "matchoptions", "BotCheckbox.as"), encoding="utf-8") as f:
        mo_as = f.read()
    check('MARKER:String = "~#bots"' in mo_as, "the class's marker is the server's ~#bots")
    # the map dropdown: the class reads the map list the archive holds, and sends ~#<tag> (the server's cutNameTags)
    check(f'MAPS_URL:String = "{plm.MAP_LIST_PATH[len("UI/Scaleform/"):]}"' in mo_as and
          f'MAPS_MAGIC:String = "{plm.MAP_LIST_MAGIC.split(chr(9))[0]}"' in mo_as and
          'FIRST_TAG:String = "sm"' in mo_as and 'tag = "~#" +' in mo_as,
          "the class reads the archive's map list and sends ~#sm or the listed map's tag")
    def pad(text):
        return text + b"\n" * (plm.MAP_LIST_SIZE - len(text))
    check(plm.map_list([]) == pad(b"dawngate-maps\t1\nend\n") and
          plm.map_list(plm.EXTRA_MAPS) == pad(b"dawngate-maps\t1\nmap\tmm\tAnshavar Pass\nend\n") and
          len(plm.map_list([("t", "", "a label of some twenty chars")] * 100)) == plm.MAP_LIST_SIZE,
          "the map list's bytes, padded to 1 KB, as moviepatch's MapList")
    check(plm.snappy_literals(b"") == b"\0" and plm.snappy_literals(b"ab") == b"\x02\x04ab" and
          plm.snappy_literals(bytes(300))[:5] == bytes([0xAC, 0x02, 61 << 2, 0x2B, 0x01]) and
          len(plm.snappy_literals(bytes(plm.MAP_LIST_SIZE))) == 1029 and
          snap.snappy_decompress(plm.snappy_literals(bytes(range(256)) * 300), 76800) == bytes(range(256)) * 300,
          "Snappy literals only, as snap.EncodeLiterals")
    check(plm.server_maps(plm.EXTRA_MAPS, ["mm"]) == list(plm.EXTRA_MAPS) and plm.server_maps(plm.EXTRA_MAPS, []) == []
          and plm.server_maps([], ["mm"]) == [], "server_maps: the copy's maps that the server offers")
    with tempfile.TemporaryDirectory() as d:
        bsnap = os.path.join(d, "Battlegrounds.snap")
        with open(bsnap, "wb") as f:
            f.write(plm.pack_bytes([(mo.movie_path, m)]))
        none = plm.build(bsnap, b"OURTAGS", mo)  # no map archive beside it
        check(sha(none) == "e4994e8df80b86886df2a24a92f90ab698bd91a572be6e0a66cff9ab3a881471" and len(none) == 1326,
              "a made-up dialog archive without maps as moviepatch_test.go pins it")
        with open(os.path.join(d, "zz_MM_Map_v3.snap"), "wb") as f:
            f.write(b"x")
        mm = plm.build(bsnap, b"OURTAGS", mo)  # the map's archive beside it
        check(sha(mm) == "4ecdc1bab98e4ace5f43e7a8711757aaf0da066d4a7f3ec264558bf6e1068105" and len(mm) == 1326,
              "with MM's archive in the copy: the list names MM, as moviepatch_test.go pins it")
        check(plm.build(bsnap, b"OURTAGS", mo, maps=[]) == none, "maps=[] lists none")
        # the front's in-place write (moviepatch.WriteMapList; TestWriteMapList pins the same)
        copy = os.path.join(d, "copy")
        os.makedirs(os.path.join(copy, "game", "Data"))
        arch = plm.map_list_archive(copy)
        with open(arch, "wb") as f:
            f.write(mm)
        changed = plm.write_map_list(copy, [])
        with open(arch, "rb") as f:
            after = f.read()
        check(changed and after == none and not plm.write_map_list(copy, []),
              "write_map_list: a server without MM, in place (the setup's archive without maps)")
        check(plm.map_list_only(after, mm) and not plm.map_list_only(mm, mm) and
              not plm.map_list_only(after[:40] + bytes([after[40] ^ 1]) + after[41:], mm),
              "map_list_only: the front's list, not a changed movie")
        check(plm.write_map_list(copy, plm.EXTRA_MAPS) and open(arch, "rb").read() == mm, "write_map_list: MM again")
        old = plm.pack_bytes([(mo.movie_path, m), (plm.MAP_LIST_PATH, b"dawngate-maps\t1\nend\n")])
        with open(arch, "wb") as f:
            f.write(old)
        try:
            plm.write_map_list(copy, [])
            check(False, "write_map_list refuses an older layout")
        except plm.MapListLayoutError:
            check(open(arch, "rb").read() == old and not plm.map_list_only(old, mm),
                  "write_map_list refuses an older layout, the file unchanged")

    # the Options menu's drag scroll check box (DRAGGRAB2a): the same patcher with its spec
    op = plm.SPECS["options"]
    otags = plm.read_tags(op.tags)
    ot = plm.tags_of(otags, 0, len(otags))
    check([c for c, *_ in ot] == [39, 82, 76, 70] and ot[-1][3] == len(otags),
          "options_tags.hex: DefineSprite, DoABC, SymbolClass, PlaceObject3")
    check(plm._pairs(otags, ot[2][2], ot[2][3]) == [(2000, "DragGrabOption"), (74, "OptPanelBody"), (77, "OptPanelBar")],
          "its SymbolClass: 2000 -> DragGrabOption, the tab's panel body 74 and header bar 77 -> ours (OPTLAYOUT)")
    check(otags[ot[3][2]:ot[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2000, 2000) + b"\0",
          "its PlaceObject3: character 2000 at depth 2000, no name")
    # the game's save stores every root child whose String() holds "CheckBox" as a check box: never our class
    check("CheckBox" not in op.class_name, "the class's name doesn't contain CheckBox (the save would cast it)")
    check(plm.patch_movie(m, b"OURTAGS", op) == out, "the options spec patches as the picker's (the same bytes)")
    try:
        plm.patch_movie(plm.patch_movie(m, otags, op), otags, op)
        check(False, "refused: the drag scroll class twice")
    except plm.MovieError as e:
        check("drag scroll check box already" in str(e), f"refused: the drag scroll class twice ({e})")
    with open(os.path.join(REPO, "client_ui", "options", "DragGrabOption.as"), encoding="utf-8") as f:
        src_as = f.read()
    import patch_locale  # noqa: E402
    label = patch_locale.OPTIONS_LINES[0x5E70F001]
    check('NAME:String = "OptionDragGrab"' in src_as and 'KEY:String = "^Options!0x5e70f001"' in src_as and
          f'LABEL:String = "{label}"' in src_as,
          "the class's key, locale line and fallback are the setup's (patch_locale.OPTIONS_LINES)")
    with open(os.path.join(REPO, "client_ui", "options", "FpsCapOption.as"), encoding="utf-8") as f:
        fps_as = f.read()
    check('KEY:String = "^Options!0x5e70f002"' in fps_as and
          f'LABEL:String = "{patch_locale.OPTIONS_LINES[0x5E70F002]}"' in fps_as and "FpsCapOption.make(" in src_as,
          "FPSCAP: the frame rate limit's key and fallback are the setup's; the drag scroll class makes it")
    import patch_client  # noqa: E402
    check('RATES:Array = [%s]' % ", ".join(str(patch_client.FPS_CHOICES[c]) for c in (1, 0, 2, 3, 4, 5)) in fps_as and
          "CODES:Array = [1, 0, 2, 3, 4, 5]" in fps_as and
          all(f'"OptionFpsCapBit{i}"' in fps_as for i in range(3)) and "CheckBox" not in "FpsCapOption",
          "FPSCAP: the dropdown's rates and codes are the exe's table (patch_client.FPS_CHOICES by code)")
    # HUDSCALE2: the HUD scale's dropdown, the same widget (OptionCodeDropdown.as) above the frame rate limit's
    with open(os.path.join(REPO, "client_ui", "options", "HudScaleOption.as"), encoding="utf-8") as f:
        hud_as = f.read()
    import patch_config  # noqa: E402
    check('KEY:String = "^Options!0x5e70f004"' in hud_as and
          f'LABEL:String = "{patch_locale.OPTIONS_LINES[0x5E70F004]}"' in hud_as and "HudScaleOption.make(" in src_as,
          "HUDSCALE2: the HUD scale's key and fallback are the setup's; the drag scroll class makes it")
    check('ROWS:Array = ["Auto", "80 %", "90 %", "100 %", "110 %", "125 %", "150 %"]' in hud_as and
          "CODES:Array = [0, 1, 2, 3, 4, 5, 6]" in hud_as and "FALLBACK:int = 0;" in hud_as and
          all(f'"OptionHudScaleBit{i}"' in hud_as and f"OptionHudScaleBit{i}" in patch_config.GAME_OPTIONS and
              b"OptionHudScaleBit%d" % i in patch_client.OPT_NAMES for i in range(3)) and
          not any("CheckBox" in n for n in ("HudScaleOption", "OptionCodeDropdown", "hudScaleMenu")),
          "HUDSCALE2: Auto first and the default (all bits off), the bits are the config's options and the exe table's")
    # PAUSE2b: the in-match menu's pause button, the second movie of the same archive
    check(len(op.also) == 1 and op.also[0].movie_path == "UI/Scaleform/Options/optionsMM.gfx",
          "the options archive also holds the in-match menu (optionsMM.gfx)")
    pm = op.also[0]
    ptags = plm.spec_tags(pm)
    pt = plm.tags_of(ptags, 0, len(ptags))
    check([c for c, *_ in pt] == [39, 82, 76, 70] and pt[-1][3] == len(ptags),
          "optionsmm_tags.hex: DefineSprite, DoABC, SymbolClass, PlaceObject3")
    check(plm._pairs(ptags, pt[2][2], pt[2][3]) == [(2000, "PauseMenuButton")], "its SymbolClass: 2000 -> PauseMenuButton")
    check(ptags[pt[3][2]:pt[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2000, 2000) + b"\0",
          "its PlaceObject3: character 2000 at depth 2000, no name")
    check(plm.patch_movie(m, b"OURTAGS", pm) == out, "the menu's movie patches as the picker's (the same bytes)")
    try:
        plm.patch_movie(plm.patch_movie(m, ptags, pm), ptags, pm)
        check(False, "refused: the pause button twice")
    except plm.MovieError as e:
        check("pause button already" in str(e), f"refused: the pause button twice ({e})")
    with open(os.path.join(REPO, "client_ui", "options", "PauseMenuButton.as"), encoding="utf-8") as f:
        pause_as = f.read()
    check('KEY:String = "^Options!0x5e70f003"' in pause_as and
          f'LABEL:String = "{patch_locale.OPTIONS_LINES[0x5E70F003]}"' in pause_as and
          "ACTION:Number = 6;" in pause_as and '"OptionsMM.Closed", ACTION' in pause_as,
          "PAUSE2b: the button's key and fallback are the setup's; it reports the action 6 (patch_client's pausemenu)")
    with tempfile.TemporaryDirectory() as td:
        two = os.path.join(td, "Options.snap")
        with open(two, "wb") as f:
            f.write(plm.pack_bytes([(op.movie_path, m), (pm.movie_path, m)]))
        built = os.path.join(td, "zz_Options.snap")
        with open(built, "wb") as f:
            f.write(plm.build(two, spec=op))
        back = snap.Snap(built)
        check([e.name for e in back.entries] == [op.movie_path, pm.movie_path] and
              back.read(back.entries[0]) == plm.patch_movie(m, otags, op) and
              back.read(back.entries[1]) == plm.patch_movie(m, ptags, pm),
              "the options archive: the gameplay tab's movie, then the menu's, each with its own class")
        one = os.path.join(td, "One.snap")
        with open(one, "wb") as f:
            f.write(plm.pack_bytes([(op.movie_path, m)]))
        try:
            plm.build(one, spec=op)
            check(False, "refused: an Options.snap without the menu's movie")
        except plm.MovieError as e:
            check(pm.movie_path in str(e), f"refused: an Options.snap without the menu's movie ({e})")
    game = game_dir()
    if game:
        osrc = os.path.join(game, "game", "Data", "Options.snap")
        obuilt = plm.build(osrc, spec=op)
        tmp = tempfile.NamedTemporaryFile(suffix=".snap", delete=False)
        tmp.write(obuilt)
        tmp.close()
        back = snap.Snap(tmp.name)
        oraw = back.read(back.entries[0])
        mraw = back.read(back.entries[1])
        os.remove(tmp.name)
        # PAUSEMENU-MASK: PanelCorner's CUT is the notch's first black column per row of the panel's own picture
        src = snap.Snap(osrc)
        dds = src.read(next(e for e in src.entries if e.name.endswith("optionsMM_I6.dds")))
        dw = struct.unpack_from("<I", dds, 16)[0]

        def grey(x, y):
            v = struct.unpack_from("<I", dds, 128 + 4 * (y * dw + x))[0]
            return ((v >> 16) & 255) + ((v >> 8) & 255) + (v & 255)
        with open(os.path.join(REPO, "client_ui", "options", "PanelCorner.as"), encoding="utf-8") as f:
            corner_as = f.read()
        cut = [int(n) for n in corner_as.split("CUT:Array = [", 1)[1].split("]", 1)[0].replace("\n", " ").split(",")]
        first = [next(x for x in range(380, 418) if grey(x, y) < 15) for y in range(3, 21)]
        check(len(cut) == 21 and cut[3:] == first and cut[0] == cut[1] == cut[2] == cut[3] - 1 and
              all(grey(x, y) < 15 for y in range(1, 3) for x in range(cut[0], 416)),
              f"PanelCorner's cut follows the notch's black in the player's optionsMM_I6.dds (rows 3-20: {first})")
        mids, mnames, mdepths, _ = plm.scan(zlib.decompress(mraw[8:]))
        check(back.entries[1].name == pm.movie_path and "PauseMenuButton" in mnames and "maxis.OptionsMM" in mnames and
              "OptMM_TaskButton" in mnames and 2000 in mids and 2000 in mdepths,
              "the player's own in-match menu patched (the pause button)")
        ids, names, depths, _ = plm.scan(zlib.decompress(oraw[8:]))
        check(back.entries[0].name == op.movie_path and "DragGrabOption" in names and
              "Options_GameSettings_fla.MainTimeline" in names and "Options_GameSetCheckBox" in names and
              2000 in ids and 2000 in depths,
              f"the player's own Options gameplay tab patched ({len(obuilt)} bytes, SHA-256 {sha(obuilt)[:16]})")
        if os.environ.get("DAWNGATE_OPTIONS_GO"):  # moviepatch's TestBuildOptions854 output
            with open(os.environ["DAWNGATE_OPTIONS_GO"], "rb") as f:
                check(f.read() == obuilt, "the Go setup's zz_Options.snap is the same")

    # the HUD's paused line (PAUSE2c): the same patcher with its spec
    pl_ = plm.SPECS["pauseline"]
    ptags = plm.read_tags(pl_.tags)
    pt = plm.tags_of(ptags, 0, len(ptags))
    check([c for c, *_ in pt] == [39, 82, 76, 70] and pt[-1][3] == len(ptags),
          "pauseline_tags.hex: DefineSprite, DoABC, SymbolClass, PlaceObject3")
    check(plm._pairs(ptags, pt[2][2], pt[2][3]) == [(2000, "PauseLine")], "its SymbolClass: 2000 -> PauseLine")
    check(ptags[pt[3][2]:pt[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2000, 2000) + b"\0",
          "its PlaceObject3: character 2000 at depth 2000, no name")
    check(plm.patch_movie(m, b"OURTAGS", pl_) == out, "the paused line's spec patches as the picker's (the same bytes)")
    pabc = ptags[pt[1][2]:pt[1][3]]
    import patch_client  # noqa: E402
    import patch_locale  # noqa: E402
    keys_ok = all(f"^LabsAlerts!0x{k:08x}".encode() in pabc and patch_locale.LABS_ALERTS_LINES[k].encode() in pabc
                  for k in range(0x5E70E030, 0x5E70E034))
    check(keys_ok and patch_client.PAUSE_LINE_NAME in pabc and b"Show" in pabc,
          "the class's name (patch_client.PAUSE_LINE_NAME), Show, keys and fallbacks are the setup's")
    check(not any(s in pabc for s in (b"Socket", b"ServerChannel", b"dgchannel.json", b"ChatManager", b"URLLoader")),
          "the paused line holds no socket, channel, chat or loader")
    game = game_dir()
    if game:
        built = plm.build(os.path.join(game, "game", "Data", "HUD.snap"), spec=pl_)
        tmp = tempfile.NamedTemporaryFile(suffix=".snap", delete=False)
        tmp.write(built)
        tmp.close()
        back = snap.Snap(tmp.name)
        praw = back.read(back.entries[0])
        os.remove(tmp.name)
        ids, names, depths, _ = plm.scan(zlib.decompress(praw[8:]))
        check(back.entries[0].name == pl_.movie_path and "PauseLine" in names and "maxis.HUDMessages" in names and
              2000 in ids and 2000 in depths,
              f"the player's own HUD alert movie patched ({len(built)} bytes, SHA-256 {sha(built)[:16]})")
        if os.environ.get("DAWNGATE_PAUSELINE_GO"):  # moviepatch's TestBuildPauseLine854 output
            with open(os.environ["DAWNGATE_PAUSELINE_GO"], "rb") as f:
                check(f.read() == built, "the Go setup's zz_PauseLine.snap is the same")

    # the Loadouts screen's shaper dropdown (LOADSHAPER4): the same patcher with its spec
    lo = plm.SPECS["loadouts"]
    ltags = plm.read_tags(lo.tags)
    lt = plm.tags_of(ltags, 0, len(ltags))
    check([c for c, *_ in lt] == [39, 82, 76, 70] and lt[-1][3] == len(ltags),
          "loadouts_tags.hex: DefineSprite, DoABC, SymbolClass, PlaceObject3")
    check(plm._pairs(ltags, lt[2][2], lt[2][3]) == [(2000, "LoadoutShapers")],
          "its SymbolClass: 2000 -> LoadoutShapers")
    check(ltags[lt[3][2]:lt[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2000, 2000) + b"\0",
          "its PlaceObject3: character 2000 at depth 2000, no name")
    check(not any(s in ltags for s in (b"Socket", b"ServerChannel", b"dgchannel.json", b"ChatManager", b"URLLoader")),
          "the shaper dropdown holds no socket, channel, chat or loader")
    # the screen's tab "Items": the second class (character and depth 2001); its sets come from the front end's class
    etags = plm.read_tags(lo.parts()[1].tags)
    et = plm.tags_of(etags, 0, len(etags))
    check(len(lo.parts()) == 2 and [c for c, *_ in et] == [39, 82, 76, 70] and et[-1][3] == len(etags) and
          plm._pairs(etags, et[2][2], et[2][3]) == [(2001, "ItemSetEditor")] and
          etags[et[3][2]:et[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2001, 2001) + b"\0" and
          plm.spec_tags(lo) == ltags + etags,
          "itemseteditor_tags.hex: DefineSprite, DoABC, SymbolClass 2001 -> ItemSetEditor, PlaceObject3 at 2001, after "
          "the dropdown's")
    check(not any(s in etags for s in (b"Socket", b"ServerChannel", b"dgchannel.json", b"ChatManager")),
          "the item set editor holds no socket, channel or chat")
    if game:
        built = plm.build(os.path.join(game, "game", "Data", "Battlegrounds.snap"), spec=lo)
        check(b"zz" not in lo.movie_path.encode() and len(built) > 1000,
              f"the player's own Loadouts movie patched ({len(built)} bytes, SHA-256 {sha(built)[:16]})")
        if os.environ.get("DAWNGATE_LOADOUTS_GO"):  # moviepatch's TestBuildLoadouts854 output
            with open(os.environ["DAWNGATE_LOADOUTS_GO"], "rb") as f:
                check(f.read() == built, "the Go setup's zz_Loadouts.snap is the same")

    # the chat rooms opened by default: the same patcher with its spec
    cr = plm.SPECS["chatrooms"]
    ctags = plm.read_tags(cr.tags)
    ct = plm.tags_of(ctags, 0, len(ctags))
    check([c for c, *_ in ct] == [39, 82, 76, 70] and ct[-1][3] == len(ctags),
          "chatrooms_tags.hex: DefineSprite, DoABC, SymbolClass, PlaceObject3")
    check(plm._pairs(ctags, ct[2][2], ct[2][3]) == [(2000, "AutoRooms")], "its SymbolClass: 2000 -> AutoRooms")
    check(ctags[ct[3][2]:ct[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2000, 2000) + b"\0",
          "its PlaceObject3: character 2000 at depth 2000, no name")
    check(plm.patch_movie(m, b"OURTAGS", cr) == out, "the chat rooms spec patches as the picker's (the same bytes)")
    try:
        plm.patch_movie(plm.patch_movie(m, ctags, cr), ctags, cr)
        check(False, "refused: the chat rooms class twice")
    except plm.MovieError as e:
        check("the chat rooms opened by default already" in str(e), f"refused: the chat rooms class twice ({e})")
    with open(os.path.join(REPO, "client_ui", "chatrooms", "AutoRooms.as"), encoding="utf-8") as f:
        src_as = f.read()
    check("AUTO_CATEGORY_MIN:Number = 1000;" in src_as, "the class's marked categories start at the server's 1000")
    # a new line's sound: the game's interact event 74 (CHAT_NOTIFY_SYS_MESSAGE), its table entry Play_UI_notification
    check("SOUND_EVENT:uint = 74;" in src_as and 'ExternalInterface.call("Global.OnInteractEvent", SOUND_EVENT)' in src_as,
          "the class rings with the game's interact event 74 (Play_UI_notification)")
    # the System window a match leaves (SYSCHAT): the game's own window "1" of type 7, closed by its own call
    check('SYSTEM_WINDOW_ID:String = "1";' in src_as and "CHAT_TYPE_SYSTEM:int = 7;" in src_as and
          'root["DestroyChatWindow"](SYSTEM_WINDOW_ID)' in src_as and "CHAT_CONTEXT_GAME_CHAT:int = 5;" in src_as and
          'if (!b["visible"]) {' in src_as,
          "the class closes the System window a match made (id 1, type 7, DestroyChatWindow; hidden bar or match context)")

    game = game_dir()
    if game:
        gsrc = os.path.join(game, "game", "Data", "Global.snap")
        gbuilt = plm.build(gsrc, spec=cr)
        tmp = tempfile.NamedTemporaryFile(suffix=".snap", delete=False)
        tmp.write(gbuilt)
        tmp.close()
        back = snap.Snap(tmp.name)
        graw = back.read(back.entries[0])
        os.remove(tmp.name)
        ids, names, depths, _ = plm.scan(zlib.decompress(graw[8:]))
        check(back.entries[0].name == cr.movie_path and "AutoRooms" in names and "maxis.chat.Chat" in names and
              2000 in ids and 2000 in depths,
              f"the player's own chat movie patched ({len(gbuilt)} bytes, SHA-256 {sha(gbuilt)[:16]})")
        if os.environ.get("DAWNGATE_CHATROOMS_GO"):  # moviepatch's TestBuildChatRooms854 output
            with open(os.environ["DAWNGATE_CHATROOMS_GO"], "rb") as f:
                check(f.read() == gbuilt, "the Go setup's zz_Chat.snap is the same")

    # the After Action Review's tabs: the same patcher with its spec, and the web root of the copy's server
    aa = plm.SPECS["aftaction"]
    atags = plm.read_tags(aa.tags)
    at = plm.tags_of(atags, 0, len(atags))
    check([c for c, *_ in at] == [39, 82, 76, 70] and at[-1][3] == len(atags),
          "aftaction_tags.hex: DefineSprite, DoABC, SymbolClass, PlaceObject3")
    check(plm._pairs(atags, at[2][2], at[2][3]) == [(2000, "AfterActionTabs")], "its SymbolClass: 2000 -> AfterActionTabs")
    check(atags[at[3][2]:at[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2000, 2000) + b"\0",
          "its PlaceObject3: character 2000 at depth 2000, no name")
    check(b"Battlegrounds/dgweb.json" in atags and b"dawngate-web\t1" in atags,
          "the class reads Battlegrounds/dgweb.json with its first line")
    check(plm.web_root_file("127.0.0.2") ==
          b"dawngate-web\t1\ncommon\thttp://127.0.0.2:18080/battlegrounds_test/live/www/client/1/common\nend\n",
          "web_root_file as moviepatch.WebRootFile")
    for bad_host in ("", "a b", 'a"b', "a<b", "hé", "a\tb"):
        try:
            plm.web_root_file(bad_host)
            check(False, f"web_root_file refuses {bad_host!r}")
        except ValueError:
            pass
    with tempfile.TemporaryDirectory() as d:
        bsnap = os.path.join(d, "Battlegrounds.snap")
        with open(bsnap, "wb") as f:
            f.write(plm.pack_bytes([(aa.movie_path, m)]))
        for host, want in ((None, "b397d4db173ebbcc86393a26fd73134d90f02d6bee39c08b4a028f6bda27d45c"),
                           ("192.168.1.20", "8a94e55eb9d5f6950880e9d2d06e3eb9c388ffb2994496fb38a40b1e1e6ffd7b")):
            arc = plm.build(bsnap, b"OURTAGS", aa, host=host)
            check(sha(arc) == want, f"a made-up review archive for {host or 'the default host'} as aftaction_test.go "
                                    f"pins it ({len(arc)} bytes)")
    with open(os.path.join(REPO, "client_ui", "aftaction", "AfterActionTabs.as"), encoding="utf-8") as f:
        src_as = f.read()
    check('PAGE:String = "/history.html?embed=1";' in src_as and '"&latest=1"' in src_as,
          "the class's pages: history.html?embed=1 (&latest=1 for Match Stats)")
    if game:
        asrc = os.path.join(game, "game", "Data", "Battlegrounds.snap")
        abuilt = plm.build(asrc, spec=aa)
        tmp = tempfile.NamedTemporaryFile(suffix=".snap", delete=False)
        tmp.write(abuilt)
        tmp.close()
        back = snap.Snap(tmp.name)
        araw = back.read(back.entries[0])
        aroot = back.read(back.entries[1])
        os.remove(tmp.name)
        ids, names, depths, _ = plm.scan(zlib.decompress(araw[8:]))
        check(back.entries[0].name == aa.movie_path and "AfterActionTabs" in names and
              "maxis.AfterActionReview" in names and "AARTabBtn" in names and 2000 in ids and 2000 in depths and
              back.entries[1].name == plm.WEB_ROOT_PATH and aroot == plm.web_root_file(),
              f"the player's own review movie patched ({len(abuilt)} bytes, SHA-256 {sha(abuilt)[:16]})")
        if os.environ.get("DAWNGATE_AFTERACTION_GO"):  # moviepatch's TestBuildAfterAction854 output
            with open(os.environ["DAWNGATE_AFTERACTION_GO"], "rb") as f:
                check(f.read() == abuilt, "the Go setup's zz_AfterActionReview.snap is the same")

    # the play screen's Preferred Region: the same patcher with its spec, and where the copy's server has its UI channel
    mt = plm.SPECS["matchtype"]
    mtags = plm.read_tags(mt.tags)
    mtt = plm.tags_of(mtags, 0, len(mtags))
    check([c for c, *_ in mtt] == [39, 82, 76, 70] and mtt[-1][3] == len(mtags),
          "matchtype_tags.hex: DefineSprite, DoABC, SymbolClass, PlaceObject3")
    check(plm._pairs(mtags, mtt[2][2], mtt[2][3]) == [(2000, "RegionPicker")], "its SymbolClass: 2000 -> RegionPicker")
    check(mtags[mtt[3][2]:mtt[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2000, 2000) + b"\0",
          "its PlaceObject3: character 2000 at depth 2000, no name")
    check(all(w in mtags for w in (b"Channel/dgchannel.json", b"region.state", b"region.set", b"PREFERRED REGION",
                                   b"MaxisChat.GetLocalUser", b"m_persona", b"guided.state", b"guided.set",
                                   b"Guided experience (solo)", b"SetGameTipsEnabled", b"tooltipText",
                                   b"dgWelcomeTip", b"getChildByName")),
          "the class reads Channel/dgchannel.json, speaks region.state, region.set, guided.state and guided.set, names "
          "its player by the chat's native, writes the Practice tab's box as Guided experience")
    with tempfile.TemporaryDirectory() as d:
        bsnap = os.path.join(d, "Battlegrounds.snap")
        with open(bsnap, "wb") as f:
            f.write(plm.pack_bytes([(mt.movie_path, m)]))
        for host, want in ((None, "d432e1c1475435e8ae6921c758de53ed0199f1c47e8c714a4c5ea2bbe6e45b2d"),
                           ("192.168.1.20", "47083ccb52f2ed95223668d87f85ce21f6421a1c2d6809a414ec962c294c2976")):
            arc = plm.build(bsnap, b"OURTAGS", mt, host=host)
            check(sha(arc) == want, f"a made-up play screen archive for {host or 'the default host'} as "
                                    f"matchtype_test.go pins it ({len(arc)} bytes)")
    if game:
        msrc = os.path.join(game, "game", "Data", "Battlegrounds.snap")
        mbuilt = plm.build(msrc, spec=mt)
        tmp = tempfile.NamedTemporaryFile(suffix=".snap", delete=False)
        tmp.write(mbuilt)
        tmp.close()
        back = snap.Snap(tmp.name)
        mraw = back.read(back.entries[0])
        mchan = back.read(back.entries[1])
        os.remove(tmp.name)
        ids, names, depths, _ = plm.scan(zlib.decompress(mraw[8:]))
        check(back.entries[0].name == mt.movie_path and "RegionPicker" in names and "maxis.MatchTypeUI" in names and
              2000 in ids and 2000 in depths and back.entries[1].name == plm.CHANNEL_PATH and
              mchan == plm.channel_file(),
              f"the player's own play screen movie patched ({len(mbuilt)} bytes, SHA-256 {sha(mbuilt)[:16]})")
        if os.environ.get("DAWNGATE_MATCHTYPE_GO"):  # moviepatch's TestBuildMatchType854 output
            with open(os.environ["DAWNGATE_MATCHTYPE_GO"], "rb") as f:
                check(f.read() == mbuilt, "the Go setup's zz_MatchType.snap is the same")

    # the party lobby's Preferred Region: the same patcher with its spec, and the channel file as for matchtype
    pl = plm.SPECS["pvplobby"]
    ptags = plm.read_tags(pl.tags)
    ptt = plm.tags_of(ptags, 0, len(ptags))
    check([c for c, *_ in ptt] == [39, 82, 76, 70] and ptt[-1][3] == len(ptags),
          "pvplobby_tags.hex: DefineSprite, DoABC, SymbolClass, PlaceObject3")
    check(plm._pairs(ptags, ptt[2][2], ptt[2][3]) == [(2000, "PartyRegion")], "its SymbolClass: 2000 -> PartyRegion")
    check(ptags[ptt[3][2]:ptt[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2000, 2000) + b"\0",
          "its PlaceObject3: character 2000 at depth 2000, no name")
    check(all(w in ptags for w in (b"Channel/dgchannel.json", b"region.state", b"PREFERRED REGION", b"mcMatchAllRegionsCb")),
          "the class reads Channel/dgchannel.json and region.state and hides the game's region choice")
    check(b"region.set" not in ptags and b"OnServerRegionChangeRequested" not in ptags,
          "the class only reads (no region.set, no region change in the game's lobby)")
    with tempfile.TemporaryDirectory() as d:
        lsnap = os.path.join(d, "Battlegrounds.snap")
        with open(lsnap, "wb") as f:
            f.write(plm.pack_bytes([(pl.movie_path, m)]))
        for host, want in ((None, "6c689c298fd196d9d9df1bbb53730caba55e87c61adf4cb3d83ed8330d705498"),
                           ("192.168.1.20", "b76ea4923c8b96d282e632adaab609965345a059d9a33f5017bcc166749bdf77")):
            arc = plm.build(lsnap, b"OURTAGS", pl, host=host)
            check(sha(arc) == want, f"a made-up party lobby archive for {host or 'the default host'} as "
                                    f"pvplobby_test.go pins it ({len(arc)} bytes)")
    if game:
        psrc = os.path.join(game, "game", "Data", "Battlegrounds.snap")
        pbuilt = plm.build(psrc, spec=pl)
        tmp = tempfile.NamedTemporaryFile(suffix=".snap", delete=False)
        tmp.write(pbuilt)
        tmp.close()
        back = snap.Snap(tmp.name)
        praw = back.read(back.entries[0])
        pchan = back.read(back.entries[1])
        os.remove(tmp.name)
        ids, names, depths, _ = plm.scan(zlib.decompress(praw[8:]))
        check(back.entries[0].name == pl.movie_path and "PartyRegion" in names and "maxis.PVPLobbyUI" in names and
              2000 in ids and 2000 in depths and back.entries[1].name == plm.CHANNEL_PATH and
              pchan == plm.channel_file(),
              f"the player's own party lobby movie patched ({len(pbuilt)} bytes, SHA-256 {sha(pbuilt)[:16]})")
        if os.environ.get("DAWNGATE_PVPLOBBY_GO"):  # moviepatch's TestBuildPVPLobby854 output
            with open(os.environ["DAWNGATE_PVPLOBBY_GO"], "rb") as f:
                check(f.read() == pbuilt, "the Go setup's zz_PVPLobby.snap is the same")

    # the item shop's inline refund: the same patcher with its spec
    rs = plm.SPECS["itemshop"]
    rtags = plm.read_tags(rs.tags)
    rt = plm.tags_of(rtags, 0, len(rtags))
    check([c for c, *_ in rt] == [39, 82, 76, 70] and rt[-1][3] == len(rtags),
          "itemshop_tags.hex: DefineSprite, DoABC, SymbolClass, PlaceObject3")
    check(plm._pairs(rtags, rt[2][2], rt[2][3]) == [(2000, "ShopRefund"), (250, "ShopVim")],
          "its SymbolClass: 2000 -> ShopRefund, the shop's own vim symbol 250 -> ShopVim")
    check(rtags[rt[3][2]:rt[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2000, 2000) + b"\0",
          "its PlaceObject3: character 2000 at depth 2000, no name")
    check(b"HUD/dgrefund.json" in rtags and b"dawngate-refund\t1" in rtags,
          "the class reads its optional settings, HUD/dgrefund.json")
    # the shop's second class, the player's item sets (character and depth 2001)
    stags = plm.read_tags(rs.parts()[1].tags)
    st = plm.tags_of(stags, 0, len(stags))
    check(len(rs.parts()) == 2 and [c for c, *_ in st] == [39, 82, 76, 70] and st[-1][3] == len(stags) and
          plm._pairs(stags, st[2][2], st[2][3]) == [(2001, "ShopSets")] and
          stags[st[3][2]:st[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2001, 2001) + b"\0" and
          plm.spec_tags(rs) == rtags + stags,
          "shopsets_tags.hex: DefineSprite, DoABC, SymbolClass 2001 -> ShopSets, PlaceObject3 at 2001, after the refund's")
    check(not any(s in stags for s in (b"Socket", b"ServerChannel", b"dgchannel.json", b"ChatManager", b"URLLoader", b"Assert")),
          "the shop's item sets hold no socket, channel, chat, loader or log line")
    with tempfile.TemporaryDirectory() as d:
        hsnap = os.path.join(d, "HUD.snap")
        with open(hsnap, "wb") as f:
            f.write(plm.pack_bytes([(rs.movie_path, m)]))
        arc = plm.build(hsnap, b"OURTAGS", rs)
        check(sha(arc) == ITEMSHOP_SYNTH_SHA, f"a made-up shop archive as itemshop_test.go pins it ({len(arc)} bytes)")
    with open(os.path.join(REPO, "client_ui", "itemshop", "ShopRefund.as"), encoding="utf-8") as f:
        src_as = f.read()
    check('new ShopVim()' in src_as and 'setText(shop.mcCostTxt, price);' in src_as,
          "the badge is the shop's vim symbol (ShopVim), the price under the coin without a plus")
    import patch_locale  # noqa: E402  (the class's texts: the HUD lines the locale patch adds)
    for key, line_id in (("LINE_LABEL", 0x5E70C001), ("LINE_WARN", 0x5E70C002), ("LINE_TIP", 0x5E70C003),
                         ("LINE_WARN_BACK", 0x5E70C004), ("LINE_TIP_BACK", 0x5E70C005)):
        check(f'{key}:String = "^HUD!0x{line_id:08x}";' in src_as and line_id in patch_locale.HUD_LINES,
              f"the class's {key} is the locale patch's HUD line 0x{line_id:08x}")
    if game:
        hsrc = os.path.join(game, "game", "Data", "HUD.snap")
        hbuilt = plm.build(hsrc, spec=rs)
        tmp = tempfile.NamedTemporaryFile(suffix=".snap", delete=False)
        tmp.write(hbuilt)
        tmp.close()
        back = snap.Snap(tmp.name)
        hraw = back.read(back.entries[0])
        os.remove(tmp.name)
        ids, names, depths, _ = plm.scan(zlib.decompress(hraw[8:]))
        check(len(back.entries) == 2 and back.entries[0].name == rs.movie_path and "ShopRefund" in names and
              back.entries[1].name == plm.REFUND_SETTINGS_PATH and back.read(back.entries[1]) == plm.REFUND_SETTINGS and
              "maxis.Hud.ItemShopUI" in names and "ShopVim" in names and 250 in ids and 2000 in ids and
              2000 in depths and "ShopSets" in names and 2001 in ids and 2001 in depths,
              f"the player's own shop movie patched ({len(hbuilt)} bytes, SHA-256 {sha(hbuilt)[:16]})")
        if os.environ.get("DAWNGATE_ITEMSHOP_GO"):  # moviepatch's TestBuildItemShop854 output
            with open(os.environ["DAWNGATE_ITEMSHOP_GO"], "rb") as f:
                check(f.read() == hbuilt, "the Go setup's zz_ItemShop.snap is the same")
    # the Collection's Items: the same patcher with its spec and the item list from a content.json
    cs = plm.SPECS["collection"]
    ctags = plm.read_tags(cs.tags)
    ct = plm.tags_of(ctags, 0, len(ctags))
    check([c for c, *_ in ct] == [39, 82, 76, 70] and ct[-1][3] == len(ctags),
          "collection_tags.hex: DefineSprite, DoABC, SymbolClass, PlaceObject3")
    check(plm._pairs(ctags, ct[2][2], ct[2][3]) == [(2000, "CollectionItems")],
          "its SymbolClass: 2000 -> CollectionItems")
    check(ctags[ct[3][2]:ct[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2000, 2000) + b"\0",
          "its PlaceObject3: character 2000 at depth 2000, no name")
    check(b"Collection/dgitems.json" in ctags and b"dawngate-collitems\t2" in ctags,
          "the class reads its item list, Collection/dgitems.json")
    made_up = os.path.join(REPO, "server", "testdata", "collection", "content.json")
    clist = plm.item_list(made_up)
    check(sha(clist) == COLLECTION_LIST_SHA and clist.count(b"\nitem\t") == 9 and b"Debug" not in clist and
          b"Cheat" not in clist and b"Zeta" not in clist and b"Io\tta" not in clist and
          clist.count(b"\nfilter\t") == 3 and b"\npassive\tunique\tSpark\t" in clist,
          f"the made-up content's item list as collection_test.go pins it ({len(clist)} bytes)")
    check(b"\tadvanced\t1200\tOffense / Defense\t" in clist and b"\tspell\t0\tUtility\t" in clist and
          b"\tGamma\tbasic\t350\t\t" in clist and b"\tconsumable\t50\t\t" in clist,
          "an item's group: the filter groups of its tags in their order, a spell's own (COLLITEMS10)")
    check(plm.item_list(made_up, debug=True) == clist.replace(b"\n", b"\ndebug\t1\n", 1),
          "--debug adds the class's log line switch")
    with tempfile.TemporaryDirectory() as d:
        csnap = os.path.join(d, "code.snap")
        with open(csnap, "wb") as f:
            f.write(plm.pack_bytes([(cs.movie_path, m)]))
        try:
            plm.build(csnap, b"OURTAGS", cs)
            check(False, "no archive without an item list")
        except ValueError:
            check(True, "no archive without an item list")
        arc = plm.build(csnap, b"OURTAGS", cs, content=made_up)
        check(sha(arc) == COLLECTION_SYNTH_SHA,
              f"a made-up Collection archive as collection_test.go pins it ({len(arc)} bytes)")
        two = plm.build(csnap, b"OURTAGS" + b"MORETAGS", cs, content=made_up)
        check(sha(two) == COLLECTION_SYNTH_TWO_SHA,
              f"a made-up two-class archive as collection_test.go pins it ({len(two)} bytes)")
    # the custom lobby's ready check: the collection spec's second class (character and depth 2001)
    parts = cs.parts()
    check(plm.channel_file("127.0.0.2") == b"dawngate-channel\t1\nhost\t127.0.0.2\nport\t10039\nend\n",
          "the channel file for a copy's server (moviepatch.ChannelFile)")
    check([(p.class_name, p.char_id, p.depth) for p in parts] == [("CollectionItems", 2000, 2000), ("LobbyReady", 2001, 2001),
                                                                  ("LeaderboardRating", 2002, 2002),
                                                                  ("ProfileModes", 2003, 2003),
                                                                  ("RoleVimTip", 2004, 2004),
                                                                  ("HudScale", 2005, 2005),
                                                                  ("WelcomeTip", 2006, 2006),
                                                                  ("PowerBoard", 2007, 2007),
                                                                  ("ItemSets", 2008, 2008)],
          "the collection spec's classes: CollectionItems 2000/2000, LobbyReady 2001/2001, LeaderboardRating 2002/2002, "
          "ProfileModes 2003/2003, RoleVimTip 2004/2004, HudScale 2005/2005, WelcomeTip 2006/2006, "
          "PowerBoard 2007/2007, ItemSets 2008/2008")
    ltags = plm.read_tags(parts[1].tags)
    lt = plm.tags_of(ltags, 0, len(ltags))
    check([c for c, *_ in lt] == [39, 82, 76, 70] and lt[-1][3] == len(ltags) and
          plm._pairs(ltags, lt[2][2], lt[2][3]) == [(2001, "LobbyReady")] and
          ltags[lt[3][2]:lt[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2001, 2001) + b"\0" and
          b"lobby.setReady" in ltags and b"customMatchLobby" in ltags and b"Channel/dgchannel.json" in ltags and
          b"~#" not in ltags,
          "lobby_tags.hex: DefineSprite, DoABC, SymbolClass 2001 -> LobbyReady, PlaceObject3 at 2001")
    # DRAFT2c's DraftSound (compiled into the same ABC): the music by name, the turn sounds, the chat switch; no speaker
    # button (removed at the user's word, 2026-11-11: no draft.music call, no musicOff). The chat manager is reached
    # only from the draft's events, i.e. while the lobby shows (READY2's rule: never before the screen that uses it shows).
    check(b"Play_Music_Shaper_Select" in ltags and b"Stop_Music_Shaper_Select" in ltags and
          b"Global.PlaySound" in ltags and b"Global.OnInteractEvent" in ltags and b"SwitchToChannel" in ltags and
          b"maxis.chat.manager.ChatManager" in ltags and b"draft.music" not in ltags and b"musicOff" not in ltags and
          b"UnMute_Shaper_Select_Music" not in ltags,
          "lobby_tags.hex: DraftSound's music, turn sounds and team chat, no speaker button (never an UnMute)")
    # The chat manager is allowed in the lobby's ABC for one thing only (the user's decision of 2026-11-11: a drafter's
    # lobby chat switches to the team channel by itself during the draft, DRAFT2c): customGameChatWindow's
    # SwitchToChannel("team"|"lobby"). The chat stays no data channel of ours: nothing that sends, writes, reads or joins.
    check(ltags.count(b"customGameChatWindow") == 1 and ltags.count(b"SwitchToChannel") == 1 and
          all(w not in ltags for w in (b"SendMessage", b"SendChat", b"AppendMessage", b"m_chatText", b"htmlText",
                                       b"JoinRoom", b"GetChatChannel", b"OnChatMemberMessage", b"m_currChannel",
                                       b"MaxisChat")),
          "lobby_tags.hex: the chat only switched between its team and lobby channels (no send, read or join)")
    # the Leaderboard's Rating column: the third class (character and depth 2002)
    rtags = plm.read_tags(parts[2].tags)
    rt = plm.tags_of(rtags, 0, len(rtags))
    check([c for c, *_ in rt] == [39, 82, 76, 70] and rt[-1][3] == len(rtags) and
          plm._pairs(rtags, rt[2][2], rt[2][3]) == [(2002, "LeaderboardRating")] and
          rtags[rt[3][2]:rt[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2002, 2002) + b"\0" and
          b"<dgr r='" in rtags and b"^FE_Leaderboard!0x5e70d001" in rtags,
          "leaderboard_tags.hex: DefineSprite, DoABC, SymbolClass 2002 -> LeaderboardRating, PlaceObject3 at 2002")
    # the Profile's game-type tabs: the fourth class (character and depth 2003; PROFILE2)
    ptags = plm.read_tags(parts[3].tags)
    pt = plm.tags_of(ptags, 0, len(ptags))
    check([c for c, *_ in pt] == [39, 82, 76, 70] and pt[-1][3] == len(ptags) and
          plm._pairs(ptags, pt[2][2], pt[2][3]) == [(2003, "ProfileModes")] and
          ptags[pt[3][2]:pt[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2003, 2003) + b"\0" and
          all(s in ptags for s in (b"profile.select", b"profile.state", b"playerProfile", b"Tab000", b"All Modes",
                                   b"gameStatsChartView", b"chartContent", b"Win rate", b"MSCScrollBar003")),
          "profile_tags.hex: DefineSprite, DoABC, SymbolClass 2003 -> ProfileModes, PlaceObject3 at 2003")
    # the role's vim in the match HUD's role icon tooltip: the fifth class (character and depth 2004; ROLETIP3)
    vtags = plm.read_tags(parts[4].tags)
    vt = plm.tags_of(vtags, 0, len(vtags))
    check([c for c, *_ in vt] == [39, 82, 76, 70] and vt[-1][3] == len(vtags) and
          plm._pairs(vtags, vt[2][2], vt[2][3]) == [(2004, "RoleVimTip")] and
          vtags[vt[3][2]:vt[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2004, 2004) + b"\0" and
          vtags[vt[1][2]:vt[1][2] + 15] == b"\x01\0\0\0rolevimtip\0" and
          all(s in vtags for s in (b"modifier_DG_RoleVim", b"Global.GetAbilityDescription", b"Collection/dgrolevim.json",
                                   b"dawngate-rolevim\t1", b"maxis.Hud.ShaperPanel", b"mcRole", b"applyData",
                                   b"REMOVED_FROM_STAGE", b"PositionToolTip", b"mTooltipAlign",
                                   b"com.greensock.TweenLite", b"killTweensOf")),
          "roletip_tags.hex: DefineSprite, DoABC, SymbolClass 2004 -> RoleVimTip, PlaceObject3 at 2004")
    # the user's rule for the match: nothing that can take the client down (no socket, no UI channel, no chat)
    check(all(w not in vtags for w in (b"Socket", b"ServerChannel", b"Channel/dgchannel.json", b"ChatManager")),
          "roletip_tags.hex: no socket, UI channel or chat")
    check(all(f"^HUD!0x{i:08x}".encode() in vtags and patch_locale.HUD_LINES[i].encode() in vtags
              for i in range(0x5E70C102, 0x5E70C10F)),
          "the role-vim class's texts: the locale step's HUD lines 0x5e70c102-0x5e70c10e, keys and English fallbacks")
    check(cs.extra[0] == (plm.ROLEVIM_SETTINGS_PATH, b"dawngate-rolevim\t1\npackage\t0\nend\n") and
          plm.ROLEVIM_SETTINGS_ON == b"dawngate-rolevim\t1\npackage\t1\npower\t1\nend\n",
          "the role-vim settings: package 0 in the front end's archive, package 1 and power 1 in the step's")
    rv = plm.role_vim_archive()
    check(sha(rv) == ROLEVIM_ARCHIVE_SHA and plm.ROLEVIM_ARCHIVE.lower() > os.path.basename(cs.rel).lower(),
          f"zz_RoleVim.snap as collection_test.go pins it ({len(rv)} bytes), sorting after zz_CollectionItems.snap")
    # the HUD scale: the sixth class (character and depth 2005; HUDSCALE3), its settings "on 1" in the archive
    htags = plm.read_tags(parts[5].tags)
    ht = plm.tags_of(htags, 0, len(htags))
    check([c for c, *_ in ht] == [39, 82, 76, 70] and ht[-1][3] == len(htags) and
          plm._pairs(htags, ht[2][2], ht[2][3]) == [(2005, "HudScale")] and
          htags[ht[3][2]:ht[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2005, 2005) + b"\0" and
          htags[ht[1][2]:ht[1][2] + 13] == b"\x01\0\0\0hudscale\0" and
          all(s in htags for s in (b"Options.GetGameSettings", b"Options.IsShown", b"OptionHudScaleBit0",
                                   b"OptionHudScaleBit2", b"Collection/dghudscale.json", b"saveResolution",
                                   b"currentStageResolution", b"mcRightSide", b"dgPauseLine", b"concatenatedMatrix")),
          "hudscale_tags.hex: DefineSprite, DoABC, SymbolClass 2005 -> HudScale, PlaceObject3 at 2005")
    check(all(w not in htags for w in (b"Socket", b"ServerChannel", b"Channel/dgchannel.json", b"ChatManager",
                                       b"PositionOnScreen", b"setSize")),
          "hudscale_tags.hex: no socket, UI channel or chat, no part's own layout call")
    check(cs.extra[1] == (plm.HUDSCALE_SETTINGS_PATH, b"dawngate-hudscale\t1\non\t1\nend\n") and len(cs.extra) == 3 and
          plm.HUDSCALE_SETTINGS_PATH == "UI/Scaleform/Collection/dghudscale.json",
          "the HUD scale's settings in the front end's archive: on 1 (moviepatch.HudScaleSettings)")
    # the Welcome tip's opener: the seventh class (character and depth 2006; GUIDED5), its settings "on 1" in the archive
    wtags = plm.read_tags(parts[6].tags)
    wt = plm.tags_of(wtags, 0, len(wtags))
    check([c for c, *_ in wt] == [39, 82, 76, 70] and wt[-1][3] == len(wtags) and
          plm._pairs(wtags, wt[2][2], wt[2][3]) == [(2006, "WelcomeTip")] and
          wtags[wt[3][2]:wt[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2006, 2006) + b"\0" and
          wtags[wt[1][2]:wt[1][2] + 15] == b"\x01\0\0\0welcometip\0" and
          all(s in wtags for s in (b"GameTips.OnTipSelected", b"maxis.Hud::GameTips", b"TipStackEntry", b"mcTipScreen",
                                   b"mcSelectButton", b"popups", b"Collection/dgwelcometip.json",
                                   b"dawngate-welcometip", b"dgWelcomeTip")),
          "welcometip_tags.hex: DefineSprite, DoABC, SymbolClass 2006 -> WelcomeTip, PlaceObject3 at 2006")
    # nothing that can take the client down, and nothing but the one open call: no socket, UI channel or chat, no
    # listener on a game object (addEventListener is named once: its own frame's and its settings loader's), no other
    # call into the tips, no synthetic click
    check(all(w not in wtags for w in (b"Socket", b"ServerChannel", b"Channel/dgchannel.json", b"ChatManager",
                                       b"OnNextCloseSelected", b"OnPrevSelected", b"OnTipStackClosed",
                                       b"OnTipScreenClosed", b"dispatchEvent", b"MouseEvent", b"ButtonEvent",
                                       b"REMOVED_FROM_STAGE")) and wtags.count(b"addEventListener") == 1,
          "welcometip_tags.hex: no socket, UI channel or chat, no listener on a game object, only the open call")
    check(cs.extra[2] == (plm.WELCOMETIP_SETTINGS_PATH, b"dawngate-welcometip\t1\non\t1\nend\n") and
          plm.WELCOMETIP_SETTINGS_PATH == "UI/Scaleform/Collection/dgwelcometip.json",
          "the Welcome tip opener's settings in the front end's archive: on 1 (moviepatch.WelcomeTipSettings)")
    check(b"dgWelcomeTip" in plm.read_tags(plm.SPECS["matchtype"].tags),
          "the play screen's class names the opener's marker (dgWelcomeTip)")
    # every player's power level on the scoreboard: the eighth class (character and depth 2007)
    btags = plm.read_tags(parts[7].tags)
    bt = plm.tags_of(btags, 0, len(btags))
    check([c for c, *_ in bt] == [39, 82, 76, 70] and bt[-1][3] == len(btags) and
          plm._pairs(btags, bt[2][2], bt[2][3]) == [(2007, "PowerBoard")] and
          btags[bt[3][2]:bt[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2007, 2007) + b"\0" and
          btags[bt[1][2]:bt[1][2] + 15] == b"\x01\0\0\0powerboard\0" and
          all(s in btags for s in (b"modifier_DG_Power", b"Global.GetAbilityDescription", b"dgpower",
                                   b"Collection/dgrolevim.json", b"maxis.Hud.Scoreboard", b"REMOVED_FROM_STAGE",
                                   b"^HUD!0x5e70c110", patch_locale.HUD_LINES[0x5E70C110].encode())),
          "powerboard_tags.hex: DefineSprite, DoABC, SymbolClass 2007 -> PowerBoard, PlaceObject3 at 2007")
    check(all(w not in btags for w in (b"Socket", b"ServerChannel", b"Channel/dgchannel.json", b"ChatManager")),
          "powerboard_tags.hex: no socket, UI channel or chat")
    # the player's item sets: the ninth class (character and depth 2008), with its UI channel
    itags = plm.read_tags(parts[8].tags)
    it = plm.tags_of(itags, 0, len(itags))
    check([c for c, *_ in it] == [39, 82, 76, 70] and it[-1][3] == len(itags) and
          plm._pairs(itags, it[2][2], it[2][3]) == [(2008, "ItemSets")] and
          itags[it[3][2]:it[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2008, 2008) + b"\0" and
          all(s in itags for s in (b"itemsets.get", b"itemsets.done", b"itemsets.state", b"LoadingScreen",
                                   b"Global.IsLocalUserPlayingGame", b"Channel/dgchannel.json")),
          "itemsets_tags.hex: DefineSprite, DoABC, SymbolClass 2008 -> ItemSets, PlaceObject3 at 2008")
    check(plm.spec_tags(cs) == ctags + ltags + rtags + ptags + vtags + htags + wtags + btags + itags,
          "the collection spec's tags: the Collection's, the lobby's, the Leaderboard's, the Profile's, the "
          "role-vim tooltip's, the HUD scale's, the Welcome tip opener's, the power board's, then the item sets'")
    if game and os.environ.get("DAWNGATE_COLLECTION_GO"):
        # moviepatch's TestBuildCollection854 output and the content it was made from (<file>.content.json)
        go_out = os.environ["DAWNGATE_COLLECTION_GO"]
        cbuilt = plm.build(os.path.join(game, "game", "Data", "code.snap"), spec=cs,
                           content=go_out + ".content.json")
        with open(go_out, "rb") as f:
            check(f.read() == cbuilt,
                  f"the Go setup's zz_CollectionItems.snap is the same ({len(cbuilt)} bytes, SHA-256 {sha(cbuilt)[:16]})")
    if game:
        bsrc = os.path.join(game, "game", "Data", "Battlegrounds.snap")
        bbuilt = plm.build(bsrc, spec=mo)
        tmp = tempfile.NamedTemporaryFile(suffix=".snap", delete=False)
        tmp.write(bbuilt)
        tmp.close()
        back = snap.Snap(tmp.name)
        braw = back.read(back.entries[0])
        os.remove(tmp.name)
        ids, names, depths, _ = plm.scan(zlib.decompress(braw[8:]))
        check(back.entries[0].name == mo.movie_path and "BotCheckbox" in names and "maxis.MatchOptionsUI" in names and
              2000 in ids and 2000 in depths,
              f"the player's own CREATE GAME movie patched ({len(bbuilt)} bytes, SHA-256 {sha(bbuilt)[:16]})")
        if os.environ.get("DAWNGATE_MATCHOPTIONS_GO"):  # moviepatch's TestBuildMatchOptions854 output
            with open(os.environ["DAWNGATE_MATCHOPTIONS_GO"], "rb") as f:
                check(f.read() == bbuilt, "the Go setup's zz_MatchOptions.snap is the same")
    if game:
        src = os.path.join(game, "game", "Data", "LoginScreen.snap")
        built = plm.build(src)
        tmp = tempfile.NamedTemporaryFile(suffix=".snap", delete=False)
        tmp.write(built)
        tmp.close()
        movie = snap.Snap(tmp.name)
        raw = movie.read(movie.entries[0])
        os.remove(tmp.name)
        ids, names, depths, _ = plm.scan(zlib.decompress(raw[8:]))
        check(plm.CLASS_NAME in names and "maxis.LoginScreen" in names and plm.CHAR_ID in ids and plm.DEPTH in depths,
              f"the player's own login movie patched ({len(built)} bytes, SHA-256 {sha(built)[:16]})")
        check(plm.build(src) == built, "deterministic")
    else:
        print("  skipped  the game's LoginScreen.snap (no client/ia_Dawngate)")

    # the login without a form (LAUNCH4a): the cover class in the picker's archive and place, its status file
    la = plm.SPECS["loginauto"]
    ltags = plm.read_tags(la.tags)
    lt = plm.tags_of(ltags, 0, len(ltags))
    check([c for c, *_ in lt] == [39, 82, 76, 70] and lt[-1][3] == len(ltags),
          "loginauto_tags.hex: DefineSprite, DoABC, SymbolClass, PlaceObject3")
    check(plm._pairs(ltags, lt[2][2], lt[2][3]) == [(2000, "LoginAuto")] and
          ltags[lt[3][2]:lt[3][3]] == bytes([0x06, 0]) + struct.pack("<HH", 2000, 2000) + b"\0" and
          (la.rel, la.movie_path, la.char_id, la.depth) == (plm.REL, plm.MOVIE_PATH, plm.CHAR_ID, plm.DEPTH),
          "its SymbolClass 2000 -> LoginAuto, PlaceObject3 at depth 2000 without a name: the picker's archive and place")
    labc = ltags[lt[1][2]:lt[1][3]]
    check(all(n.encode() in labc for n in ("GetCurrentState", "OnLoginClicked", "LoginScreen/dglogin.json", "dawngate-login")) and
          not any(n.encode() in labc for n in ("mcMaster", "loginPanelMC", "accountInput", "passwordInput", "btnLogin",
                                                 "EnableLogin", "SetReadyForLogin", "ResetLoginUI", "DisplayError",
                                                 "FillSavedLoginCredentials", "SetCurrentState", "Socket", "ExternalInterface")),
          "the cover calls the root's GetCurrentState and OnLoginClicked only, names no member of the form")
    with open(os.path.join(REPO, "client_ui", "loginauto", "LoginAuto.as"), encoding="utf-8") as f:
        la_as = f.read()
    check(f'STATUS_URL:String = "{plm.LOGIN_STATUS_PATH[len("UI/Scaleform/"):]}"' in la_as and
          'STATUS_MAGIC:String = "dawngate-login"' in la_as and "STATE_LOGIN:int = 2" in la_as and
          "STATE_ERROR:int = 4" in la_as, "the class reads the archive's status file and the movie's states 2 and 4")
    pad = lambda t: t + b"\n" * (plm.LOGIN_STATUS_SIZE - len(t))  # noqa: E731
    check(plm.login_status() == pad(b"dawngate-login\t1\nend\n") and
          plm.login_status(True, "Kara's\tServer\n", " kara\x00 ") ==
          pad(b"dawngate-login\t1\non\t1\nserver\tKara's Server\nname\tkara\nend\n") and
          plm.login_status(True, "\u00e4" * 200, "\u00e4" * 200).count("\u00e4".encode()) == 128,
          "the status file's bytes as moviepatch's LoginStatus (off, on, cleaned, capped at 64)")
    with tempfile.TemporaryDirectory() as d:
        lsnap = os.path.join(d, "LoginScreen.snap")
        with open(lsnap, "wb") as f:
            f.write(plm.pack_bytes([(la.movie_path, m)]))
        off = plm.build(lsnap, b"OURTAGS", la)
        check(sha(off) == "4e8f14b806403515ccf8af6e2679741b70c304647904984403a1014f75809047",
              "a made-up login archive with the cover as loginauto_test.go pins it")
        copy = os.path.join(d, "copy")
        os.makedirs(os.path.join(copy, "game", "Data"))
        arch = plm.login_status_archive(copy)
        with open(arch, "wb") as f:
            f.write(off)
        changed = plm.write_login_status(copy, True, "Kara's Server", "Kara")
        on = open(arch, "rb").read()
        check(changed and len(on) == len(off) and
              sha(on) == "691fa13915168a1c7bc57b01cf2415d65a345f6ddd9b4ea689268f888f2dbe4c" and
              not plm.write_login_status(copy, True, "Kara's Server", "Kara"),
              "write_login_status: on, in place, as loginauto_test.go pins it")
        check(plm.write_login_status(copy, False) and open(arch, "rb").read() == off, "write_login_status: off again")
        with open(arch, "wb") as f:
            f.write(plm.build(lsnap, b"OURTAGS"))
        try:
            plm.write_login_status(copy, True, "x", "y")
            check(False, "write_login_status refuses the picker's archive")
        except plm.MapListLayoutError:
            check(True, "write_login_status refuses the picker's archive")
    if game:
        lbuilt = plm.build(os.path.join(game, "game", "Data", "LoginScreen.snap"), spec=la)
        tmp = tempfile.NamedTemporaryFile(suffix=".snap", delete=False)
        tmp.write(lbuilt)
        tmp.close()
        back = snap.Snap(tmp.name)
        lraw = back.read(back.entries[0])
        status = back.read(back.entries[1])
        os.remove(tmp.name)
        ids, names, depths, _ = plm.scan(zlib.decompress(lraw[8:]))
        check("LoginAuto" in names and "ServerPicker" not in names and "maxis.LoginScreen" in names and 2000 in depths and
              status == plm.login_status(),
              f"the player's own login movie with the cover ({len(lbuilt)} bytes, SHA-256 {sha(lbuilt)[:16]})")
        if os.environ.get("DAWNGATE_LOGINAUTO_GO"):  # moviepatch's TestBuildLoginAuto854 output
            with open(os.environ["DAWNGATE_LOGINAUTO_GO"], "rb") as f:
                check(f.read() == lbuilt, "the Go setup's zz_ServerPicker.snap with the cover is the same")

    if "--compile" in argv:
        import subprocess
        r = subprocess.run([sys.executable, "-I", os.path.join(HERE, "build_picker.py"), "check"])
        check(r.returncode == 0, "build_picker.py check: the committed bytes are the source's")
    print(f"{'all passed' if not bad else str(bad) + ' FAILED'}")
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
