"""Compare a setup folder made by the release's Go setup (Start-Server.exe) with what setup_all.py's
Python tools make, file by file.

What setup_all.py would make for the same server address and the same CA (the CA is random per install, so the
references are computed with the Go setup's own ca_modulus.bin):
  client exe     patch_client.patch_bytes(untouched exe, CA, local or lan profile, the address)
  host exe       patch_client.patch_bytes(untouched exe, CA, "local", 127.0.0.1, fpscap=False,
                 pausekey=False, pausemenu=False, afkhold=False, pauseline=False, skinrow=False, monitor=False,
                 frontfit=False)  (setup_all.py's host exe step)
  client config  patch_config.patched_package(untouched package, --host <address>) for the three packages
  host config    the same with --host 127.0.0.1
  host DLL       PhysXLoader.dll = the release's dgsim.dll, PhysXLoader_orig.dll = the game's loader, dgsim.ini =
                 setup_server_copy.DEFAULT_INI (CRLF), every Lua script = the release's (setup_server_copy.py copies
                 them byte for byte)
  the rest       every other file of build 854 in both copies: the manifest's size and SHA-256 and, with --pristine,
                 the time extract_client.py gave it; every .orig the untouched file
  content        with --content-ref, data\\content.json byte for byte that file (e.g. the main checkout's
                 server\\data\\content.json, made by snap.py + assetdata.py + dgserver --make-content)
  certificates   certs\\<address>: the five files, the CA modulus = the CA certificate's, CN = the address
  client texts   the client copy's game\\Data\\Locale\\en-us\\AA_Server.package = patch_locale.build(its own
                 Locale.package, the address [, --web-domain]); the host copy has none
  bot profiles   both copies' game\\Data\\zz_BotProfiles.snap holds bot_profiles.py's profile files
                 (bot_profiles.files of its own AssetData.snap) byte for byte, a catalog and the match rules'
                 ClientFeedbackDefs (RULES_FEEDBACK_FILES; the catalog and those files are the Go setup's, its tests
                 check them); not compared when the release's maps folder holds a package
  maps folder    the release has maps\\README.txt; a package in it makes the client texts' lobby line
                 patch_locale.LOBBY_MAP_ANY and the create dialog's map list differ only in the list
  server picker  the client copy's game\\Data\\zz_ServerPicker.snap (Start-Client's picker mode) =
                 patch_login_movie.build(its own LoginScreen.snap), when it is there or with --picker (with --launcher: the spec
                 loginauto, the login's cover with its status off); the server
                 list's archive zz_ServerList.snap (written by Start-Client before each game start) isn't compared
  bot check box  the client copy's game\\Data\\zz_MatchOptions.snap = patch_login_movie.build(its own
                 Battlegrounds.snap, spec matchoptions); the host copy has none
  chat rooms     the client copy's game\\Data\\zz_Chat.snap = patch_login_movie.build(its own Global.snap, spec
                 chatrooms); the host copy has none
  review tabs    the client copy's game\\Data\\zz_AfterActionReview.snap = patch_login_movie.build(its own
                 Battlegrounds.snap, spec aftaction, the client copy's address: its web root); the host copy has none
  preferred region  the client copy's game\\Data\\zz_MatchType.snap = patch_login_movie.build(its own
                 Battlegrounds.snap, spec matchtype, the client copy's address: its UI channel); the host copy has none
  party region   the client copy's game\\Data\\zz_PVPLobby.snap = patch_login_movie.build(its own Battlegrounds.snap,
                 spec pvplobby, the client copy's address: its UI channel); the host copy has none
  shop refund    the client copy's game\\Data\\zz_ItemShop.snap = patch_login_movie.build(its own HUD.snap, spec
                 itemshop); the host copy has none
  shaper loadouts  the client copy's game\\Data\\zz_Loadouts.snap = patch_login_movie.build(its own
                 Battlegrounds.snap, spec loadouts); the host copy has none
  drag scroll option  the client copy's game\\Data\\zz_Options.snap = patch_login_movie.build(its own Options.snap,
                 spec options); the host copy has none
  paused line    the client copy's game\\Data\\zz_PauseLine.snap = patch_login_movie.build(its own HUD.snap, spec
                 pauseline); the host copy has none
  collection items  the client copy's game\\Data\\zz_CollectionItems.snap = patch_login_movie.build(its own
                 code.snap, spec collection, the release's data\\content.json); the host copy has none
  halloween     the client copy's game\\Data\\zz_Halloween.snap = halloween.build(its own AssetData.snap); the host
                 copy has none
  role vim tooltip  both copies' game\\Data\\DG_RoleVim.package = the Go setup's pinned scripts (ROLEVIM_PACKAGE_SHA256,
                 roletip.PackageSHA256: our Lua sources, no game input), and the client copy's game\\Data\\zz_RoleVim.snap
                 = patch_login_movie.role_vim_archive() (the HUD class's settings, "package 1"); the host copy has none
  MM_Map_v3      both copies' game\\Data\\zz_MM_Map_v3.snap = build 854's archive (MM_ARCHIVE_SHA256: the Go
                 setup's pin, which its Python twin makes too; the PhysX mesh is the cooked one the setup ships
                 as data), and the release has no host\\physcook.exe (no cooking at setup any more)

A Start-Server with the tunnel makes no client copy (Start-Client does), and a player's folder has no host copy and
no server certificates: the checks of a copy that isn't there are left out (one of the two must be there).

Usage (from the repository folder; it reads the game's files, so python -I):
    .venv\\Scripts\\python -I re\\scripts\\test_p3b.py <Dawngate-Data folder> --release <release folder>
        [--address 127.0.0.1] [--pristine client\\ia_Dawngate\\Dawngate] [--content-ref server\\data\\content.json]
        [--web-domain <D>] [--picker | --launcher [--tunnel-address <the client copy's tunnel address>] [--data-suffix X]]
Exit 0 when everything matches, 1 otherwise. Nothing is written.
"""
import argparse
import hashlib
import ipaddress
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)  # -I drops the script folder
import bot_profiles  # noqa: E402
import snap  # noqa: E402
import halloween  # noqa: E402

# the archive the setup makes from build 854's files (server/internal/setup/mapmm's pin)
MM_ARCHIVE = "zz_MM_Map_v3.snap"
# ROLETIP3: the role-vim tooltip's scripts, the same bytes in every copy (server/internal/setup/roletip's PackageSHA256)
ROLEVIM_PACKAGE = "DG_RoleVim.package"
ROLEVIM_PACKAGE_SHA256 = "40da623460f83da692f2dcef9485dc682f273cd504826ba06e9471af7b96d3c3"
# RULES0b: the match rules' ClientFeedbackDefs, which the Go setup adds to zz_BotProfiles.snap (botprofiles.RulesFeedback)
RULES_FEEDBACK_FILES = ("AssetData/Binary/Rules_ShopClosed.ClientFeedbackDef.bin",
                        "AssetData/Binary/Rules_ItemNotAllowed.ClientFeedbackDef.bin",
                        "AssetData/Binary/Rules_LightningOnly.ClientFeedbackDef.bin")  # LIGHTNING1
# MAPRULES4: a map's own rules' alerts (botprofiles.MapRulesFeedbackDefs)
MAP_RULES_ALERTS = ('Race10Ally', 'Race10Enemy', 'Race5Ally', 'Race5Enemy', 'Race3Ally', 'Race3Enemy', 'MatchPointAlly',
                    'MatchPointEnemy', 'RaceTo10', 'RaceTo15', 'RaceTo20', 'RaceTo25', 'RaceTo30', 'RaceTo50',
                    'RaceToTarget', 'TimeLimit', 'LeadAlly', 'LeadEnemy', 'Left10Min', 'Left5Min', 'Left1Min',
                    'Left30Sec', 'SuddenDeath',
                    # WINBIND-B: the Binding race's
                    'BindRaceTo1', 'BindRaceTo2', 'BindRaceTo3', 'BindRaceTo6', 'BindRaceToTarget', 'BindMatchPointAlly',
                    'BindMatchPointEnemy', 'BindTimeLimit', 'BindSuddenDeath')
RULES_FEEDBACK_FILES += tuple(f"AssetData/Binary/Rules_{n}.ClientFeedbackDef.bin" for n in MAP_RULES_ALERTS)
# the Locus zap's sound (botprofiles.LocusZapDefs): two ServerEventDefs in the same archive
RULES_FEEDBACK_FILES += tuple(f"AssetData/Binary/base_megaZap_impact_{c}_effect.ServerEventDef.bin" for c in ("red", "blue"))
MM_ARCHIVE_SHA256 = "eed1e14c861eb5a68e315410aedc994d99a11079bfdf16ace1c23e0702b98bbf"
import patch_client  # noqa: E402
import patch_config  # noqa: E402
import patch_locale  # noqa: E402
import patch_login_movie  # noqa: E402
import setup_all  # noqa: E402
import setup_server_copy  # noqa: E402

LOCAL = "127.0.0.1"
EXE = "game/Dawngate.exe"
CONFIGS = ("game/Data/Config.package", "game/Data/Config_Ship.package", "game/Data/Config_Pack.package")
LOADER = "game/PhysXLoader.dll"
LIST_ARCHIVE = "game/Data/zz_ServerList.snap"  # the server picker's list (Start-Client writes it before each start)


def sha(b):
    return hashlib.sha256(b).hexdigest()


def read(p):
    with open(p, "rb") as f:
        return f.read()


class Report:
    def __init__(self):
        self.bad = 0
        self.good = 0

    def check(self, ok, what, detail=""):
        if ok:
            self.good += 1
        else:
            self.bad += 1
            print(f"  DIFFERS  {what}{': ' + detail if detail else ''}")
        return ok

    def line(self, text):
        print(f"  {text}")


def config_args(host):
    return argparse.Namespace(host=host, http_port=18080, telemetry_port=9988, afk_minutes=None,
                              afk_disconnect_minutes=None, dry_run=False, restore=False, afk_hits=[])


def main(argv):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("root", help="the Go setup's folder (Dawngate-Data)")
    ap.add_argument("--release", required=True, help="the release folder (host\\dgsim.dll, host\\lua)")
    ap.add_argument("--address", default=LOCAL, help="the server address the setup was made for")
    ap.add_argument("--pristine", help="client\\ia_Dawngate\\Dawngate: compare the files' times too")
    ap.add_argument("--content-ref", help="a content.json made by the Python pipeline")
    ap.add_argument("--web-domain", help="the web domain the client copy's links were made for (default none)")
    ap.add_argument("--picker", action="store_true", help="the client copy was set up in picker mode (Start-Client "
                    "--picker on): its server picker must be there and its exe uses certs\\tunnel-<address>'s CA")
    ap.add_argument("--launcher", action="store_true", help="the client copy was set up by Start-Client's launcher "
                    "(LAUNCH1, LAUNCH4b): patched as in picker mode, with the login's cover instead of the picker's movie")
    ap.add_argument("--tunnel-address", help="with --picker: the tunnel address the client copy is patched for "
                    "(Start-Client --tunnel-address; default --address)")
    ap.add_argument("--data-suffix", help="the client copy's per-user folder letter (Start-Client --test-lane X; 1 for a player's copy)")
    a = ap.parse_args(argv[1:])
    tunnel_set = a.picker or a.launcher
    if not sys.flags.isolated:
        sys.exit("run this with python -I: it reads the game's files")
    manifest = setup_all.load_manifest(os.path.join(HERE, "..", "..", "docs", "file_manifest.csv"))
    untouched = {setup_all.in_copy(k): v for k, v in manifest.items()}
    j = os.path.join
    client, host = j(a.root, "client", "Dawngate"), j(a.root, "host", "Dawngate")
    certs = j(a.root, "certs", a.address)
    r = Report()
    # the copies there: a server with the tunnel leaves the player copy to Start-Client; a player's folder has only it
    have_client, have_host = os.path.isdir(client), os.path.isdir(host)
    r.check(have_client or have_host, "a client or host copy in the folder")
    tun = a.tunnel_address or a.address
    client_host = tun if tunnel_set else a.address
    lan = not ipaddress.IPv4Address(client_host).is_loopback

    modulus = None
    if os.path.isdir(certs):
        print(f"certificates ({certs})")
        from cryptography import x509
        from cryptography.x509.oid import NameOID
        modulus = read(j(certs, "ca_modulus.bin"))
        ca = x509.load_pem_x509_certificate(read(j(certs, "ca_cert.pem")))
        srv = x509.load_pem_x509_certificate(read(j(certs, "server_cert.pem")))
        r.check(ca.public_key().public_numbers().n.to_bytes(128, "big") == modulus, "ca_modulus.bin is the CA's modulus")
        r.check(srv.issuer == ca.subject, "server_cert.pem is issued by ca_cert.pem")
        cn = [x.value for x in srv.subject.get_attributes_for_oid(NameOID.COMMON_NAME)]
        r.check(cn == [a.address], "the server certificate's CN", f"{cn}")
        r.line(f"CA {sha(modulus)[:16]}")
    else:
        r.check(not have_host, f"the server's certificates ({certs})", "missing beside a host copy")
        r.line(f"no server certificates ({certs}): a player's folder")
    if not have_client:
        r.line("no client copy: Start-Client makes it (a server with the tunnel)")
    if not have_host:
        r.line("no host copy: a player's folder")

    orig_exe = read(j(client if have_client else host, EXE + ".orig"))
    r.check(sha(orig_exe) == untouched[EXE][1], "Dawngate.exe.orig is the untouched exe")
    profile = "lan" if lan else "local"
    # picker mode patches the client copy for the tunnel address with Start-Client's own certificate set
    client_ca = read(j(a.root, "certs", "tunnel-" + tun, "ca_modulus.bin")) if tunnel_set else modulus
    exes = []
    if have_client:
        exes.append(("client exe", client, profile, client_host, client_ca, a.data_suffix, True))
    if have_host:  # FPSCAP: the host copy without the frame rate limit (setup's host options)
        exes.append(("host exe", host, "local", LOCAL, modulus, None, False))
    for name, copy, prof, srv_host, ca_mod, suffix, fpscap in exes:
        want, _ = patch_client.patch_bytes(orig_exe, ca_mod, prof, None, srv_host, None, suffix, fpscap=fpscap,
                                           pausekey=fpscap, pausemenu=fpscap, afkhold=fpscap,
                                           pauseline=fpscap, skinrow=fpscap, monitor=fpscap,
                                           frontfit=fpscap, allshapers=fpscap, shopsets=fpscap)
        got = read(j(copy, EXE))
        r.check(got == want, f"{name} = patch_client.py {prof} {srv_host}", f"{sha(got)[:16]} vs {sha(want)[:16]}")
        print(f"{name}: {sha(got)}  ({'equal' if got == want else 'DIFFERENT'})")

    configs = []
    if have_client:
        configs.append(("client config", client, client_host))
    if have_host:
        configs.append(("host config", host, LOCAL))
    for name, copy, cfg_host in configs:
        for rel in CONFIGS:
            base = j(copy, rel + ".orig")
            if not os.path.isfile(base):
                base = j(copy, rel)
            r.check(sha(read(base)) == untouched[rel][1], f"{name}: the untouched {os.path.basename(rel)}")
            want, _, _ = patch_config.patched_package(base, config_args(cfg_host), os.path.basename(rel))
            if want is None:
                want = read(base)
            got = read(j(copy, rel))
            r.check(got == want, f"{name} {os.path.basename(rel)} = patch_config.py --host {cfg_host}")
            print(f"{name} {os.path.basename(rel)}: {sha(got)}  ({'equal' if got == want else 'DIFFERENT'})")

    print("maps folder (MAPED2b)")
    maps = j(a.release, "maps")
    lobby = patch_locale.lobby_map_for(maps)
    r.check(os.path.isfile(j(maps, "README.txt")), "the release has maps\\README.txt")
    r.line(f"map packages in {maps}: {'yes (the lobby line ' + repr(lobby) + ')' if lobby else 'none'}")
    r.check(os.path.isfile(j(a.release, "skins", "README.txt")), "the release has skins\\README.txt (SKINDIST2)")
    r.check(os.path.isfile(j(a.release, "rules.example.txt")), "the release has rules.example.txt (NP7)")

    print("client texts (PH2b)")
    added = j(client, *patch_locale.REL.split("/"))
    if have_client:
        src = j(client, *patch_locale.SOURCE.split("/"))
        want = patch_locale.build(src, client_host, web_domain=a.web_domain, lobby_map=lobby,
                                  maps=patch_locale.folder_maps(maps))
        got = read(added) if os.path.isfile(added) else b""
        r.check(got == want, f"client {patch_locale.PACKAGE} = patch_locale.py --host {client_host}",
                f"{sha(got)[:16]} vs {sha(want)[:16]}")
        print(f"client {patch_locale.PACKAGE}: {sha(got)}  ({'equal' if got == want else 'DIFFERENT'})")
    r.check(not os.path.isfile(j(host, *patch_locale.REL.split("/"))), f"the host copy has no {patch_locale.PACKAGE}")

    print("bot profiles")
    for label, copy, there in (("client", client, have_client), ("host", host, have_host)):
        if not there:
            continue
        if lobby:  # the maps' catalog entries are the Go setup's only (server/internal/setup's TestFolderMapsStep)
            r.line(f"{label} {bot_profiles.ARCHIVE}: not compared (it carries the maps folder's catalog entries)")
            continue
        want = dict(bot_profiles.files(j(copy, *bot_profiles.SOURCE.split("/"))))
        p = j(copy, *bot_profiles.REL.split("/"))
        got = {}
        if os.path.isfile(p):
            arch = snap.Snap(p)
            got = {e.name: arch.read(e) for e in arch.entries}
        same = [n for n, b in want.items() if n != bot_profiles.CATALOG and got.get(n) == b]
        extra = sorted(set(got) - set(want))
        ok = len(same) == len(want) - 1 and bot_profiles.CATALOG in got and extra == sorted(RULES_FEEDBACK_FILES)
        r.check(ok, f"{label} {bot_profiles.ARCHIVE} = bot_profiles.py's profiles + the match rules' defs",
                f"{len(same)} of {len(want) - 1} profile files equal, catalog "
                f"{'there' if bot_profiles.CATALOG in got else 'MISSING'}, other files {extra}")
        print(f"{label} {bot_profiles.ARCHIVE}: {sha(read(p)) if os.path.isfile(p) else 'missing'}  "
              f"({'as expected' if ok else 'DIFFERENT'})")

    print("server picker")
    picker = j(client, *patch_login_movie.REL.split("/"))
    if not have_client:
        r.line("no client copy")
    elif a.launcher:
        # the launcher's copy has the login's cover in the picker's archive instead (LAUNCH4b: Setup.LoginAuto), its
        # status file off as the setup writes it (Start-Client turns it on for a game and off again at its end)
        want = patch_login_movie.build(j(client, *patch_login_movie.SOURCE.split("/")), spec=patch_login_movie.SPECS["loginauto"])
        got = read(picker) if os.path.isfile(picker) else b""
        r.check(got == want, "client zz_ServerPicker.snap = patch_login_movie.py --spec loginauto (the cover, its status off)",
                f"{sha(got)[:16]} vs {sha(want)[:16]}")
        print(f"client zz_ServerPicker.snap (the cover): {sha(got)}  ({'equal' if got == want else 'DIFFERENT'})")
    elif os.path.isfile(picker) or a.picker:
        want = patch_login_movie.build(j(client, *patch_login_movie.SOURCE.split("/")))
        got = read(picker) if os.path.isfile(picker) else b""
        r.check(got == want, "client zz_ServerPicker.snap = patch_login_movie.py", f"{sha(got)[:16]} vs {sha(want)[:16]}")
        r.check(not os.path.isfile(j(host, *patch_login_movie.REL.split("/"))), "the host copy has no server picker")
        print(f"client zz_ServerPicker.snap: {sha(got)}  ({'equal' if got == want else 'DIFFERENT'})")
    else:
        r.line("client: no server picker (not set up in picker mode)")

    for title, name, what in (("bot check box", "matchoptions", "bot check box"),
                              ("chat rooms", "chatrooms", "chat rooms class"),
                              ("review tabs", "aftaction", "After Action Review tabs"),
                              ("preferred region", "matchtype", "Preferred Region class"),
                              ("party region", "pvplobby", "party lobby's Preferred Region class"),
                              ("shop refund", "itemshop", "shop refund class"),
                              ("shaper loadouts", "loadouts", "shaper dropdown class"),
                              ("drag scroll option", "options", "Options menu's drag scroll check box"),
                              ("paused line", "pauseline", "paused line class")):
        print(title)
        mo = patch_login_movie.SPECS[name]
        base = mo.rel.split("/")[-1]
        if not have_client:
            r.line("no client copy")
            continue
        want = patch_login_movie.build(j(client, *mo.source.split("/")), spec=mo, host=client_host)
        p = j(client, *mo.rel.split("/"))
        got = read(p) if os.path.isfile(p) else b""
        # the front writes the maps of the server a login went to into the map list (MAPDROP-server): the rest equal
        front = mo.map_list and patch_login_movie.map_list_only(got, want)
        r.check(got == want or front, f"client {base} = patch_login_movie.py --spec {name}"
                f"{' (but the map list, which the front wrote for the last login)' if front else ''}",
                f"{sha(got)[:16]} vs {sha(want)[:16]}")
        r.check(not os.path.isfile(j(host, *mo.rel.split("/"))), f"the host copy has no {what}")
        print(f"client {base}: {sha(got)}  ({'equal' if got == want else 'equal but the map list' if front else 'DIFFERENT'})")

    print("collection items")
    cs = patch_login_movie.SPECS["collection"]
    content_file = j(a.root, "data", "content.json")
    if not have_client:
        r.line("no client copy")
    elif not os.path.isfile(content_file):
        r.line(f"no {content_file}: the item list isn't compared")
    else:
        # Start-Client's setup makes the list from the copy's own game data, the server's setup the content file from
        # the same files: the same items
        want = patch_login_movie.build(j(client, *cs.source.split("/")), spec=cs, content=content_file)
        p = j(client, *cs.rel.split("/"))
        got = read(p) if os.path.isfile(p) else b""
        r.check(got == want, "client zz_CollectionItems.snap = patch_login_movie.py --spec collection --content "
                "<the release's content.json>", f"{sha(got)[:16]} vs {sha(want)[:16]}")
        r.check(not os.path.isfile(j(host, *cs.rel.split("/"))), "the host copy has no Collection items")
        print(f"client zz_CollectionItems.snap: {sha(got)}  ({'equal' if got == want else 'DIFFERENT'})")

    print("halloween")
    hw_rel = "game/Data/" + halloween.ARCHIVE
    if not have_client:
        r.line("no client copy")
    else:
        want = halloween.build(j(client, "game", "Data", "AssetData.snap"))
        p = j(client, *hw_rel.split("/"))
        got = read(p) if os.path.isfile(p) else b""
        r.check(got == want, f"client {halloween.ARCHIVE} = halloween.py", f"{sha(got)[:16]} vs {sha(want)[:16]}")
        r.check(not os.path.isfile(j(host, *hw_rel.split("/"))), "the host copy has no Halloween archive")
        print(f"client {halloween.ARCHIVE}: {sha(got)}  ({'equal' if got == want else 'DIFFERENT'})")

    print("role vim tooltip")
    for name, have, copy in (("client", have_client, client), ("host", have_host, host)):
        if not have:
            r.line(f"no {name} copy")
            continue
        p = j(copy, "game", "Data", ROLEVIM_PACKAGE)
        got = sha(read(p)) if os.path.isfile(p) else "(missing)"
        r.check(got == ROLEVIM_PACKAGE_SHA256, f"{name} {ROLEVIM_PACKAGE} = the pinned scripts",
                f"{got[:16]} vs {ROLEVIM_PACKAGE_SHA256[:16]}")
        print(f"{name} {ROLEVIM_PACKAGE}: {got}  ({'equal' if got == ROLEVIM_PACKAGE_SHA256 else 'DIFFERENT'})")
    rv_rel = "game/Data/" + patch_login_movie.ROLEVIM_ARCHIVE
    if have_client:
        want = patch_login_movie.role_vim_archive()
        p = j(client, *rv_rel.split("/"))
        got = read(p) if os.path.isfile(p) else b""
        r.check(got == want, f"client {patch_login_movie.ROLEVIM_ARCHIVE} = patch_login_movie.role_vim_archive()",
                f"{sha(got)[:16]} vs {sha(want)[:16]}")
        print(f"client {patch_login_movie.ROLEVIM_ARCHIVE}: {sha(got)}  ({'equal' if got == want else 'DIFFERENT'})")
    if have_host:
        r.check(not os.path.isfile(j(host, *rv_rel.split("/"))), "the host copy has no role-vim settings")

    print("MM_Map_v3")
    mm_rel = "game/Data/" + MM_ARCHIVE
    r.check(not os.path.exists(j(a.release, "host", "physcook.exe")), "the release has no host\\physcook.exe")
    for name, have, copy in (("client", have_client, client), ("host", have_host, host)):
        if not have:
            r.line(f"no {name} copy")
            continue
        p = j(copy, *mm_rel.split("/"))
        got = sha(read(p)) if os.path.isfile(p) else "(missing)"
        r.check(got == MM_ARCHIVE_SHA256, f"{name} {MM_ARCHIVE} = build 854's",
                f"{got[:16]} vs {MM_ARCHIVE_SHA256[:16]}")
        print(f"{name} {MM_ARCHIVE}: {got}  ({'equal' if got == MM_ARCHIVE_SHA256 else 'DIFFERENT'})")

    if have_host:
        print("host DLL")
        game = j(host, "game")
        dll = read(j(a.release, "host", "dgsim.dll"))
        r.check(read(j(game, "PhysXLoader.dll")) == dll, "host PhysXLoader.dll = the release's dgsim.dll")
        r.check(sha(read(j(game, "PhysXLoader_orig.dll"))) == untouched[LOADER][1], "PhysXLoader_orig.dll = the game's loader")
        ini = setup_server_copy.DEFAULT_INI.replace("\r\n", "\n").replace("\n", "\r\n").encode("ascii")
        r.check(read(j(game, "dgsim.ini")) == ini, "dgsim.ini = setup_server_copy.py's DEFAULT_INI")
        lua_dir = j(a.release, "host", "lua")
        luas = sorted(n for n in os.listdir(lua_dir) if n.endswith(".lua"))
        lua_ok = sum(read(j(game, n)) == read(j(lua_dir, n)) for n in luas if os.path.isfile(j(game, n)))
        r.check(lua_ok == len(luas), "the Lua scripts", f"{lua_ok} of {len(luas)} equal")
        r.line(f"dgsim.dll {sha(dll)[:16]}, {len(luas)} Lua scripts, dgsim.ini")

    print("the other files of build 854 in the copies")
    for label, copy, own in (("client", client, set(CONFIGS) | {EXE}), ("host", host, set(CONFIGS) | {EXE, LOADER})):
        if not os.path.isdir(copy):
            continue
        n = 0
        for rel, (size, digest) in sorted(untouched.items()):
            if rel in own:
                continue
            p = j(copy, *rel.split("/"))
            ok = os.path.isfile(p) and os.path.getsize(p) == size and setup_all.sha256(p) == digest
            if a.pristine and ok:
                q = j(a.pristine, *rel.split("/"))
                ok = int(os.path.getmtime(p)) == int(os.path.getmtime(q))
            r.check(ok, f"{label} {rel}")
            n += ok
        r.line(f"{label}: {n} files equal to the manifest{' and with extract_client.py' + chr(39) + 's times' if a.pristine else ''}")
        extra = []
        for dp, _dn, fn in os.walk(copy):
            for f in fn:
                rel = os.path.relpath(j(dp, f), copy).replace("\\", "/")
                if rel not in untouched and not rel.endswith(".orig") and rel != bot_profiles.REL and not (
                        label == "host" and (rel.startswith("game/dgsim") or rel == "game/PhysXLoader_orig.dll")) and not (
                        label == "client" and rel in (patch_locale.REL, patch_login_movie.REL, LIST_ARCHIVE,
                                                      patch_login_movie.SPECS["matchoptions"].rel,
                                                      patch_login_movie.SPECS["chatrooms"].rel,
                                                      patch_login_movie.SPECS["aftaction"].rel,
                                                      patch_login_movie.SPECS["matchtype"].rel,
                                                      patch_login_movie.SPECS["pvplobby"].rel,
                                                      patch_login_movie.SPECS["itemshop"].rel,
                                                      patch_login_movie.SPECS["loadouts"].rel,
                                                      patch_login_movie.SPECS["options"].rel,
                                                      patch_login_movie.SPECS["pauseline"].rel,
                                                      patch_login_movie.SPECS["collection"].rel, hw_rel)):
                    extra.append(rel)
        r.line(f"{label}: extra files {extra[:5] if extra else 'none'}")

    if a.content_ref:
        got, want = read(j(a.root, "data", "content.json")), read(a.content_ref)
        r.check(got == want, "content.json = the reference", f"{sha(got)[:16]} vs {sha(want)[:16]}")
        print(f"content.json: {sha(got)}  ({'equal' if got == want else 'DIFFERENT'})")

    print(f"\n{r.good} checks equal, {r.bad} different")
    return 1 if r.bad else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
