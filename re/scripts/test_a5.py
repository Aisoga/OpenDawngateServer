"""Tests for roadmap A5's client-side tools: patch_client.py's profiles and egress_report.py --allow-host.

patch_client.py is tested on byte buffers of the untouched build-854 exe, plus one run of its main() on a
temporary copy (in the system temp folder). The exe is read only: from --exe, the environment variable
DG_PATCH_EXE, <repo>/re/out/a5/Dawngate.exe or <repo>/client/run_854/Dawngate/game/Dawngate.exe.orig
(the first that exists); it must have build 854's SHA-256 (docs/file_manifest.csv). Without it the
patcher tests are skipped. Nothing here touches client/ia_* or a working copy.

What is pinned:
  - the local profile with --laa off --preload off writes exactly what the A4 version of patch_client.py wrote
    (SHA-256 of its output for a fixed CA modulus, taken from that version before A5 changed it); Q3b added only the
    LARGE_ADDRESS_AWARE bit, SNDBANK only the preload call (5 bytes), MAPTABLE only the map-name cave (its jmp, the
    cave, the key, two VirtualSizes), RATINGSHOW1 only the rating cave (its two call sites, the cave, the label),
    and so on up to FADE1; EXESECT appends the section .dgx (five header fields and the appended bytes; the synthetic
    exe's outputs, shared with the Go port, are pinned by the section's own tests); DRAGGRAB1 adds only its piece in .dgx and its
    three sites; each output is pinned;
  - the lan profile changes only the CA, the redirector host and UPnP, and leaves every bind site, the
    cave slack and .text's VirtualSize as shipped; with --client-bind it narrows to that address;
  - the refusals (non-loopback host in the local profile, loopback/public/wildcard hosts in lan, a
    wrong build, client/ia_* paths);
  - egress_report.py: only our own network's addresses can be allowed, an allowed address is not
    flagged for Dawngate.exe ports, and every other rule still flags; a capture whose last packet was cut
    short (P1's play mode stops dumpcap) is read, any other tshark error is not.

Usage:
    .venv/Scripts/python -I re/scripts/test_a5.py [--exe <untouched Dawngate.exe>] [-v]
"""
import hashlib
import os
import shutil
import struct
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))  # -I drops the script folder
import egress_report  # noqa: E402
import patch_client as pc  # noqa: E402

REPO = os.path.normpath(os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", ".."))
BUILD_854_SHA256 = "6f7c8e8243bd7a820699535cd84b64017d5a843db12a51be7c9a2e759dde0e2c"
MODULUS = bytes([0x5A]) * 128
# patch_client.py as of commit c08d872 (A4), run on build 854 with MODULUS and host 127.0.0.1
A4_OUTPUT_SHA256 = "a15dd7ad91326f3114a054fd72ef20248a833a253e0c86a7d63fc13a0ecef027"
A4_SUMMARY = ("redirector host -> 127.0.0.1; UPnP off (-noupnp forced, discovery refused); "
              "sockets loopback-only (bind cave at 0x011ab100, 6 sites)")
# Q3b: the default since then, the A4 output plus IMAGE_FILE_LARGE_ADDRESS_AWARE (characteristics 0x0103 -> 0x0123)
Q3B_OUTPUT_SHA256 = "237512dc68b4135e220b410d92a6579cd602188079bd093b365871e38d214613"
Q3B_SUMMARY = A4_SUMMARY + "; LARGE_ADDRESS_AWARE (4 GB of address space)"
# SNDBANK: the default since then, the Q3b output plus the preload call (0x0066BD1F: call CountPlayers -> mov eax,15)
SNDBANK_OUTPUT_SHA256 = "a6ca0ae63b8815bf38aeb4575f61a951e4c92f5a159f0c1465f4a47cfe57267e"
SNDBANK_SUMMARY = Q3B_SUMMARY + "; every player's shaper preloaded (player indexes 0-14)"
# MAPTABLE: the default since then, the SNDBANK output plus the map-name cave (0x006843D2 -> jmp 0x011AB140, the cave,
# the key in .tls's slack, .text's and .tls's VirtualSize raised to their SizeOfRawData)
MAPTABLE_OUTPUT_SHA256 = "d81339e8e44cc4a6781c92db73488f20897e24ead406c7622a683dd9768a4543"
MAPTABLE_SUMMARY = (SNDBANK_SUMMARY + "; every map named by its LevelId's line in FE_CustomGameLobby "
                    "(map-name cave at 0x011ab140)")
# RATINGSHOW1: the default since then, the MAPTABLE output plus the rating cave (0x004DE1C9 and 0x004E0661 call
# 0x011AB170, the cave, the label L"Rating " in .tls's slack)
RATING_OUTPUT_SHA256 = "75974aeadff4f99f2a5f028126d5257f993e06953d661021c7f8a42addbe61be"
# UICHAN: RATING_OUTPUT with every Scaleform heap taking its lock (two sites)
HEAPLOCKS_OUTPUT_SHA256 = "b7254e054218a1e7a44be37a9e32c714317413c01853f15c93fd888952e7eeaf"
# NUMFMT: HEAPLOCKS_OUTPUT with the UI's numbers at 15 digits (two sites)
NUMFMT_OUTPUT_SHA256 = "1ec27470fb246a4d81820a96929a670f8cf27476fdca2f2417c5848d59e1255d"
# AVGPREC: NUMFMT_OUTPUT with the profile's averages at full precision (one block)
AVERAGES_OUTPUT_SHA256 = "73feaac8ca6b72ce79cbfe07205530f94ee583389c2e5ae991f1075f72b05a20"
# FADE1 (FADE1b, FADE1c): AVERAGES_OUTPUT with the fade at the fog's edge (five sites, in place)
FADE_OUTPUT_SHA256 = "30c36547e0b64b30dfaf3aad85d2d5e0f61b90a5480fee70218cd5e0fe647cf1"
# EXESECT: the default output, FADE_OUTPUT with the section .dgx appended (five header fields, 0x10F0 bytes more)
DGX_OUTPUT_SHA256 = "38060cc4855556502cf00e52abf27ad010de8ba9fd06c808205bf364c6d578f4"
# DRAGGRAB1: the default output, DGX_OUTPUT with the drag grab (its piece in .dgx and its three sites; .tls's
# VirtualSize was already raised by MAPTABLE); since DRAGGRAB2b also the options piece and its six sites
# (since FPSCAP the options piece has 16 entries and the bounds are cmp 0x7F; jbe; since HUDSCALE2 the 19-entry
# options2 piece and eight sites: the loops run from -152 up to 0; 9accd71e... before)
DRAGGRAB_OUTPUT_SHA256 = "69275e47ede0a96a9fd78206f45ee28e44b7c09fc5c087c44dda462407a7a5b4"
# PROFILE2: the default output, DRAGGRAB_OUTPUT with the Profile's same-player check jumped over (one byte)
PROFILE_RELOAD_OUTPUT_SHA256 = "dbf435e89bbe4e23489a890db29e0084eed91dc0f28fe0ad787f2de373daf956"
# ECONC1: the default output, PROFILE_RELOAD_OUTPUT with skins and wards owned by the inventory (13 sites in place)
OWNERSHIP_OUTPUT_SHA256 = "a15d593b64074980e2bb59998012d4cc3746606ec7f0899ef757307f46a0d048"
# FPSCAP, FPSCAP2: OWNERSHIP_OUTPUT with the frame rate limit's two sites (5 bytes each) and its pieces in .dgx
# (fpscap, framepace); the match host's copy (the Go setup's host options) is OWNERSHIP_OUTPUT
# (CLOCKFIX_OUTPUT 3fae9afc..., OWNERSHIP_OUTPUT with the frame clock's fix, was the step between until FPSCAP2)
FPSCAP_OUTPUT_SHA256 = "7466ab073581b6cb771ae5141c1bc6d49a5228a2cb0a5e36a03d630f88f84945"
# PAUSE2, PAUSE2c: FPSCAP_OUTPUT with the pause's four patches (six sites, four pieces in .dgx; 12eed573... before
# PAUSE2c)
PAUSE_OUTPUT_SHA256 = "472176bedff5c8529ac44ea41318878c0c9f5f77ab6203ebbb216837206e0c08"
# COLLBASE: PAUSE_OUTPUT with the default skin in the Collection's row of skins (one site)
SKINROW_OUTPUT_SHA256 = "ee752608a0c4330ee671e7aa006c8b50c2d5f4ae0b6b73824c26ede450637ae8"
# MONITORSEL: SKINROW_OUTPUT with the monitor piece in .dgx and its five sites (.tls's VirtualSize was already raised
# by MAPTABLE)
MONITOR_OUTPUT_SHA256 = "8f4c99e4d832d24673194547dfaf074d12d772e53363f5672391b16b8224858a"
# FRONTFIT: MONITOR_OUTPUT with the frontfit piece in .dgx and its site (the chooser's exit)
FRONTFIT_OUTPUT_SHA256 = "36d27c3b0539e296c3f931f29e656b8985a7f4d3ee92b659bfa2cdd37e2926a3"
# MOD5a: FRONTFIT_OUTPUT with the two rankgate pieces in .dgx and their two sites (the rank caps)
RANKGATE_OUTPUT_SHA256 = "0b6c42e29364f1f86283a96f7828c8c6eed8d995588e29fd3d3535545ba19fe3"
# MOD7 (MOD7PIPS: the cave that restores every register): RANKGATE_OUTPUT with the rankpips
# piece's two parts in .dgx and its site (the bar's pips)
RANKPIPS_OUTPUT_SHA256 = "0d3e2999bd975a625b2d92df81eefa5bf8ade0973a9d2b0dfa4cebb5f4213629"
# PROFILE4: RANKPIPS_OUTPUT with the two compares of the Profile's most played shapers
ALLSHAPERS_OUTPUT_SHA256 = "da0f5d70304a9dff7f81318878133570c7e92aa1fb66a4bbdb7169afa0b65b4d"
# ITEMSETS4: ALLSHAPERS_OUTPUT with .dgx's second page (the shop's three pieces) and the two entries
# of the shop's handler table that reach them
SHOPSETS_OUTPUT_SHA256 = "350cd05186577277d4ac17f31fa0822a1cbb4a9e2630c328f414b81404084dcc"
# NP5: the default output, SHOPSETS_OUTPUT plus the jump over the client's own Waypoints notification
LOCAL_OUTPUT_SHA256 = "11738c90edceb1c449a19390a5e069956c25a9589a6e0ec822bf561589c75a4e"
NO_PAUSE = ["--pause-key", "off", "--pause-menu", "off", "--afk-hold", "off", "--pause-line", "off",
            "--skin-row", "off", "--monitor", "off", "--front-fit", "off",
            "--rank-gate", "off", "--rank-pips", "off",
            "--all-shapers", "off", "--shop-sets", "off", "--quiet-balance", "off"]  # PAUSE2, PAUSE2c, COLLBASE, MONITORSEL, FRONTFIT, MOD5a, MOD7, PROFILE4, ITEMSETS4, NP5
RATING_SUMMARY = MAPTABLE_SUMMARY + "; the profile box shows the rating the server sends (rating cave at 0x011ab170)"
EXE = None  # set in __main__


def find_exe(explicit):
    for path in [explicit, os.environ.get("DG_PATCH_EXE"), os.path.join(REPO, "re", "out", "a5", "Dawngate.exe"),
                 os.path.join(REPO, "client", "run_854", "Dawngate", "game", "Dawngate.exe.orig")]:
        if path and os.path.isfile(path):
            return path
    return None


def read(path):
    with open(path, "rb") as f:
        return f.read()


def sha256(b):
    return hashlib.sha256(b).hexdigest()


def diff_ranges(a, b):
    """[(start, end)] of the byte ranges where a and b differ (same length)."""
    out, start = [], None
    for i, (x, y) in enumerate(zip(a, b)):
        if x != y and start is None:
            start = i
        elif x == y and start is not None:
            out.append((start, i))
            start = None
    if start is not None:
        out.append((start, len(a)))
    return out


class PatchClientTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        if not EXE:
            raise unittest.SkipTest("no untouched Dawngate.exe (use --exe or DG_PATCH_EXE)")
        cls.orig = read(EXE)
        if sha256(cls.orig) != BUILD_854_SHA256:
            raise unittest.SkipTest(f"{EXE} is not the untouched build 854")
        import pefile
        pe = pefile.PE(data=cls.orig, fast_load=True)
        cls.off = staticmethod(lambda va: pe.get_offset_from_rva(va - pc.IMAGE_BASE))
        cls.vsize_at = pe.sections[0].get_file_offset() + 8
        cls.local, cls.local_summary = pc.patch_bytes(cls.orig, MODULUS)
        cls.a4, cls.a4_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, laa=False, preload=False, maptable=False,
                                                rating=False, heaplocks=False, numfmt=False, averages=False, fade=False, dgx=False, profilereload=False, ownership=False, skinrow=False)
        cls.q3b, cls.q3b_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, preload=False, maptable=False, rating=False,
                                                  heaplocks=False, numfmt=False, averages=False, fade=False, dgx=False, profilereload=False, ownership=False, skinrow=False)
        cls.sndbank, cls.sndbank_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, maptable=False, rating=False,
                                                          heaplocks=False, numfmt=False, averages=False, fade=False, dgx=False, profilereload=False, ownership=False, skinrow=False)
        cls.maptable, cls.maptable_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, rating=False, heaplocks=False,
                                                            numfmt=False, averages=False, fade=False, dgx=False, profilereload=False, ownership=False, skinrow=False)
        cls.rating, cls.rating_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, heaplocks=False, numfmt=False, averages=False,
                                                        fade=False, dgx=False, profilereload=False, ownership=False, skinrow=False)
        cls.heaplocks, cls.heaplocks_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, numfmt=False, averages=False, fade=False, dgx=False, profilereload=False, ownership=False, skinrow=False)
        cls.numfmt, cls.numfmt_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, averages=False, fade=False, dgx=False, profilereload=False, ownership=False, skinrow=False)
        cls.averages, cls.averages_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, fade=False, dgx=False, profilereload=False, ownership=False, skinrow=False)
        cls.fade, cls.fade_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, dgx=False, profilereload=False, ownership=False, skinrow=False)
        cls.dgx, cls.dgx_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, draggrab=False, profilereload=False, ownership=False, skinrow=False,
                                                  fpscap=False, pausekey=False, pausemenu=False, afkhold=False, pauseline=False, monitor=False, frontfit=False, rankgate=False, rankpips=False)
        cls.draggrab, cls.draggrab_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, profilereload=False, ownership=False, skinrow=False,
                                                            fpscap=False, pausekey=False, pausemenu=False, afkhold=False, pauseline=False, monitor=False, frontfit=False, rankgate=False, rankpips=False)
        cls.profilereload, cls.profilereload_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, ownership=False, skinrow=False, fpscap=False, pausekey=False, pausemenu=False, afkhold=False, pauseline=False, monitor=False, frontfit=False, rankgate=False, rankpips=False)
        cls.ownership, cls.ownership_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, skinrow=False, fpscap=False, pausekey=False, pausemenu=False, afkhold=False, pauseline=False, monitor=False, frontfit=False, rankgate=False, rankpips=False)
        cls.fpscap, cls.fpscap_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, pausekey=False, pausemenu=False,
                                                        afkhold=False, pauseline=False, skinrow=False, monitor=False, frontfit=False,
                                                        rankgate=False, rankpips=False)
        cls.pause, cls.pause_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, skinrow=False, monitor=False, frontfit=False, rankgate=False, rankpips=False)
        cls.skinrow, cls.skinrow_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, monitor=False, frontfit=False, rankgate=False, rankpips=False)
        cls.monitor, cls.monitor_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, frontfit=False, rankgate=False, rankpips=False)
        cls.frontfit, cls.frontfit_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, rankgate=False, rankpips=False)
        cls.rankgate, cls.rankgate_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False, rankpips=False)
        cls.rankpips, cls.rankpips_summary = pc.patch_bytes(cls.orig, MODULUS, allshapers=False, shopsets=False, quietbalance=False)
        cls.allshapers, cls.allshapers_summary = pc.patch_bytes(cls.orig, MODULUS, shopsets=False, quietbalance=False)
        cls.shopsets, cls.shopsets_summary = pc.patch_bytes(cls.orig, MODULUS, quietbalance=False)

    def at(self, data, va, n):
        return data[self.off(va):self.off(va) + n]

    def test_local_without_laa_is_a4_output(self):
        self.assertEqual(sha256(self.a4), A4_OUTPUT_SHA256)
        self.assertEqual(self.a4_summary, A4_SUMMARY)

    def test_local_without_preload_is_a4_output_plus_laa(self):
        self.assertEqual(sha256(self.q3b), Q3B_OUTPUT_SHA256)
        self.assertEqual(self.q3b_summary, Q3B_SUMMARY)

    def test_sndbank_is_q3b_output_plus_preload(self):
        self.assertEqual(sha256(self.sndbank), SNDBANK_OUTPUT_SHA256)
        self.assertEqual(self.sndbank_summary, SNDBANK_SUMMARY)
        at = self.off(pc.PRELOAD_COUNT)
        self.assertEqual(diff_ranges(self.q3b, self.sndbank), [(at, at + 4)])  # the fifth byte is 00 in both
        self.assertEqual(self.sndbank[at:at + 5], bytes.fromhex("b80f000000"))
        self.assertEqual((pc.describe(self.q3b)["preload"], pc.describe(self.sndbank)["preload"]), ("as-shipped", "all"))
        self.assertEqual(pc.describe(self.orig)["preload"], "as-shipped")

    def test_maptable_is_sndbank_output_plus_map_cave(self):
        self.assertEqual(sha256(self.maptable), MAPTABLE_OUTPUT_SHA256)
        self.assertEqual(self.maptable_summary, MAPTABLE_SUMMARY)
        pe = pc.pefile.PE(data=self.orig, fast_load=True)
        tls_vsize_at = next(s for s in pe.sections if s.Name.startswith(b".tls")).get_file_offset() + 8
        allowed = [(self.off(pc.MAP_MISS), 5), (self.off(pc.MAP_CAVE), len(pc.MAP_CAVE_CODE)),
                   (self.off(pc.MAP_KEY), pc.MAP_KEY_ROOM), (self.vsize_at, 4), (tls_vsize_at, 4)]
        for start, end in diff_ranges(self.sndbank, self.maptable):
            self.assertTrue(any(s <= start and end <= s + n for s, n in allowed), hex(start))
        self.assertEqual(self.at(self.maptable, pc.MAP_MISS, 5), bytes.fromhex("e9696db200"))  # jmp 0x011AB140
        self.assertEqual(self.at(self.maptable, pc.MAP_KEY, 62), pc.wide("^FE_CustomGameLobby!0x00000000"))
        self.assertEqual(self.maptable[tls_vsize_at:tls_vsize_at + 4], (0x200).to_bytes(4, "little"))
        self.assertEqual(self.maptable[self.vsize_at:self.vsize_at + 4], (0xDAA200).to_bytes(4, "little"))
        # the cave ends in jmp 0x006843EF (the found path after its push esi; mov esi,<key>)
        cave = pc.MAP_CAVE_CODE
        self.assertEqual(pc.MAP_CAVE + len(cave) + int.from_bytes(cave[-4:], "little", signed=True), pc.MAP_RESUME)
        self.assertEqual(cave[-10:-5], bytes([0xBE]) + pc.MAP_KEY.to_bytes(4, "little"))  # mov esi,<key>
        self.assertEqual([pc.describe(d)["maptable"] for d in (self.orig, self.sndbank, self.maptable)],
                         ["as-shipped", "as-shipped", "on"])

    def test_averages_output_is_number_format_output_plus_averages(self):
        self.assertEqual(sha256(self.averages), AVERAGES_OUTPUT_SHA256)
        at_block = self.off(pc.AVERAGES_BLOCK)
        for start, end in diff_ranges(self.numfmt, self.averages):
            self.assertTrue(at_block <= start and end <= at_block + len(pc.AVERAGES_NEW), hex(start))
        self.assertEqual(len(pc.AVERAGES_NEW), len(pc.AVERAGES_ORIG))
        self.assertEqual(self.at(self.orig, pc.AVERAGES_BLOCK, len(pc.AVERAGES_ORIG)), pc.AVERAGES_ORIG)
        self.assertEqual(self.at(self.averages, pc.AVERAGES_BLOCK, len(pc.AVERAGES_NEW)), pc.AVERAGES_NEW)
        # what the block's code does: the instructions, the stack, and that what the code after it reads is kept
        import capstone
        md = capstone.Cs(capstone.CS_ARCH_X86, capstone.CS_MODE_32)
        ins = list(md.disasm(pc.AVERAGES_NEW, pc.AVERAGES_BLOCK))
        self.assertEqual(ins[-1].address + ins[-1].size, pc.AVERAGES_BLOCK + len(pc.AVERAGES_NEW))
        code = [(x.mnemonic, x.op_str) for x in ins if x.mnemonic != "nop"]
        self.assertEqual(sum({"push": 1, "pop": -1}.get(m, 0) for m, _ in code), 0)
        self.assertEqual([m for m, _ in code if m.startswith("f")],
                         ["fnstcw", "fldcw", "fld", "fdiv", "fstp", "fstp", "fldcw"])
        self.assertEqual(code[-9:], [
            ("mov", "eax, dword ptr [esp + 0x90]"), ("xor", "edx, edx"), ("div", "ecx"),
            ("mov", "dword ptr [esp + 0x90], eax"), ("mov", "ebx, dword ptr [esp + 0x14]"), ("add", "ebx, 0x78"),
            ("mov", "eax, dword ptr [ebx]"), ("mov", "esi, eax"), ("mov", "dword ptr [esp + 0x10], esi")])
        self.assertEqual([pc.describe(d)["averages"] for d in (self.orig, self.numfmt, self.averages)],
                         ["as-shipped", "as-shipped", "on"])
        self.assertEqual(self.averages_summary, self.numfmt_summary + "; the profile's averages at full precision "
                         "(8.7, not 8.6)")

    def test_fade_output_is_averages_output_plus_fade(self):
        self.assertEqual(sha256(self.fade), FADE_OUTPUT_SHA256)
        sites = [(va, orig, new) for va, orig, new, _what in pc.FADE_SITES]
        for start, end in diff_ranges(self.averages, self.fade):
            self.assertTrue(any(self.off(va) <= start and end <= self.off(va) + len(n) for va, _, n in sites), hex(start))
        for va, orig, new in sites:
            self.assertEqual(len(new), len(orig), hex(va))
            self.assertEqual(self.at(self.orig, va, len(orig)), orig, hex(va))
            self.assertEqual(self.at(self.fade, va, len(new)), new, hex(va))
        # the room: ApplyCreatureOpacity's body and padding up to the next function, which nothing else jumps into
        self.assertEqual(pc.FADE_APPLY + len(pc.FADE_APPLY_ORIG), 0x0056E830)
        self.assertEqual(pc.FADE_APPLY_ORIG[-9:], b"\xcc" * 9)
        # FadeTarget's room: the first assert block, whose only lasting effect is the store the new code keeps
        self.assertEqual(pc.FADE_TARGET_ORIG[:7], bytes.fromhex("33c085f60f95c0"))
        import capstone
        md = capstone.Cs(capstone.CS_ARCH_X86, capstone.CS_MODE_32)
        md.detail = True
        step, target = 0x0056E76A, 0x0056E453
        code = {va: new.rstrip(b"\xcc") for va, _orig, new in sites}  # the int3 padding left as shipped
        blocks = {va: va + len(c) for va, c in code.items()}
        calls, targets, reads = [], set(), set()
        for base, data in code.items():
            ins = list(md.disasm(data, base))
            self.assertEqual(ins[-1].address + ins[-1].size, blocks[base], hex(base))  # decodes to the block's end
            for x in ins:
                if x.mnemonic == "call":
                    calls.append(int(x.op_str, 16))
                elif x.mnemonic.startswith("j"):
                    targets.add(int(x.op_str, 16))
                for op in x.operands:
                    if op.type == capstone.x86.X86_OP_MEM and op.mem.base == 0 and op.mem.index == 0:
                        reads.add(op.mem.disp)
        # the functions called: LocalViewAsShipped, the local team mask, FadeTarget, the simulator, the frame's seconds;
        # in LocalViewAsShipped (COLL3D) the local player (no assert without one) and the observer bit; FadeStep
        local_view = 0x0056E470
        self.assertEqual(calls, [local_view, 0x0066CE20, target, 0x008EF090, 0x008F99C0, 0x0066CD30, 0x00912040, step])
        # every jump stays in its block or goes to the shipped paths: not drawn (0x0057634E), the normal and the glass
        # materials (0x0056E568, 0x0056E5C6), and the second assert after FadeTarget's room (0x0056E48B)
        for t in targets:
            self.assertTrue(any(b <= t < e for b, e in blocks.items()) or
                            t in (0x0057634E, 0x0056E568, 0x0056E5C6, 0x0056E48B),
                            hex(t))
        # the constants read: 1.0, -1.0, 4.0, 0.5, 0.25, 0.375 in .rdata, and the GameGraphics pointer
        floats = {va: struct.unpack("<f", self.at(self.orig, va, 4))[0] for va in reads if va != 0x0159A038}
        self.assertEqual(sorted(set(floats.values())), [-1.0, 0.25, 0.375, 0.5, 1.0, 4.0])
        self.assertEqual(set(reads) - set(floats), {0x0159A038})
        # FadeStep's stack: each path to a ret pops what it pushed (push ecx, push esi; the delta's argument)
        ins = list(md.disasm(code[pc.FADE_APPLY][step - pc.FADE_APPLY:], step))
        self.assertEqual([x.mnemonic for x in ins if x.mnemonic in ("push", "pop")],
                         ["pop", "pop", "push", "push", "push", "pop", "push", "pop", "pop", "pop"])
        self.assertEqual(sum(1 for x in ins if x.mnemonic == "ret"), 3)
        # FadeTarget: the bit, then the fog query's value against 160 (clearly lit, FADE1c), no stack use
        ins = list(md.disasm(code[pc.FADE_TARGET], pc.FADE_TARGET))
        self.assertEqual([(x.mnemonic, x.op_str) for x in ins][2:10], [
            ("and", "al, byte ptr [edi + 0x888]"), ("movzx", "esi, al"), ("mov", "ecx, dword ptr [edi + 0x860]"),
            ("jecxz", hex(target + 0x1C)), ("cmp", "dword ptr [ecx + 0x5c], 0xa0"), ("cmc", ""), ("adc", "esi, 0"),
            ("ret", "")])
        self.assertEqual(ins[1].op_str, "0x56e48b")
        # LocalViewAsShipped (COLL3D), right after it in the same room: al = 1 without a local player (the front end's
        # shaper models, which the fade hid), else the observer bit; its stack balanced on both ways
        self.assertEqual(ins[10].address, local_view)
        self.assertEqual([(x.mnemonic, x.op_str) for x in ins][10:], [
            ("push", "0"), ("call", "0x66cd30"), ("pop", "ecx"), ("test", "eax, eax"), ("je", "0x56e484"),
            ("push", "eax"), ("call", "0x912040"), ("pop", "ecx"), ("ret", ""), ("mov", "al, 1"), ("ret", "")])
        self.assertEqual(pc.FADE_TARGET_NEW[-4:], b"\xcc" * 4)
        # UpdateCreatureOpacity's front: one push edi on both ways to the materials, as shipped
        ins = list(md.disasm(pc.FADE_FRONT_NEW, pc.FADE_FRONT))
        self.assertEqual([x.op_str for x in ins if x.mnemonic == "push"], ["edi", "edi"])
        self.assertEqual([pc.describe(d)["fade"] for d in (self.orig, self.averages, self.fade)],
                         ["as-shipped", "as-shipped", "on"])
        self.assertEqual(self.fade_summary, self.averages_summary + "; enemy creatures fade in and out by their "
                         "team's sight and the fog (0.25 s)")

    def test_dgx_output_is_fade_output_plus_dgx(self):
        # EXESECT: the section .dgx appended; the first bytes differ from FADE_OUTPUT only in five header fields
        self.assertEqual(sha256(self.dgx), DGX_OUTPUT_SHA256)
        pe = pc.pefile.PE(data=self.orig, fast_load=True)
        fh, opt = pe.FILE_HEADER.get_file_offset(), pe.OPTIONAL_HEADER.get_file_offset()
        slot = pe.sections[-1].get_file_offset() + 40
        self.assertEqual(slot, 0x2E0)
        fields = [(fh + 2, 2), (opt + 4, 4), (opt + 56, 4), (opt + 128, 8), (slot, 40)]
        n = len(self.orig)
        for start, end in diff_ranges(self.fade, self.dgx[:n]):
            self.assertTrue(any(f <= start and end <= f + k for f, k in fields), hex(start))
        self.assertEqual(len(self.dgx), 0x0110A800 + pc.DGX_SIZE)
        self.assertEqual(self.dgx[n:0x0110A800], bytes(0x0110A800 - n))
        self.assertEqual(self.dgx[0x0110A800:], pc.DGX_MAGIC + bytes(pc.DGX_SIZE - len(pc.DGX_MAGIC)))
        new = pc.pefile.PE(data=self.dgx, fast_load=True)
        self.assertEqual([s.Name.rstrip(b"\0") for s in new.sections][-1], b".dgx")
        self.assertEqual((new.OPTIONAL_HEADER.SizeOfImage, new.OPTIONAL_HEADER.SizeOfCode),
                         (0x01885000, pe.OPTIONAL_HEADER.SizeOfCode + 0x1000))
        self.assertEqual((new.OPTIONAL_HEADER.DATA_DIRECTORY[4].VirtualAddress, new.OPTIONAL_HEADER.DATA_DIRECTORY[4].Size),
                         (0, 0))
        self.assertEqual(new.OPTIONAL_HEADER.CheckSum, pe.OPTIONAL_HEADER.CheckSum)
        self.assertEqual(new.get_offset_from_rva(pc.DGX_VA - pc.IMAGE_BASE), 0x0110A800)
        self.assertEqual([pc.describe(d)["dgx"] for d in (self.orig, self.fade, self.dgx)], ["as-shipped", "as-shipped", "on"])
        self.assertEqual(self.dgx_summary, self.fade_summary + "; an executable section .dgx at 0x01c84000 (4096 bytes) "
                         "for later patches")

    def test_draggrab_output_is_dgx_output_plus_draggrab(self):
        # DRAGGRAB1: the piece in .dgx and the three sites; .tls's VirtualSize was already raised by MAPTABLE
        self.assertEqual(sha256(self.draggrab), DRAGGRAB_OUTPUT_SHA256)
        piece = 0x0110A800 + pc.dgx_piece("draggrab")[0] - pc.DGX_VA  # .dgx's raw data (self.off knows the untouched exe)
        code = pc.drag_grab_code()
        opts = 0x0110A800 + pc.dgx_piece("options2")[0] - pc.DGX_VA
        table = self.at(self.orig, pc.OPT_TABLE, pc.OPT_TABLE_SIZE)
        allowed = [(piece, len(code)), (opts, pc.OPT_PIECE_SIZE)] + [
            (self.off(va), len(n)) for va, _o, n in pc.drag_grab_sites() + pc.drag_options_sites()]
        ranges = diff_ranges(self.dgx, self.draggrab)
        for start, end in ranges:
            self.assertTrue(any(a <= start and end <= a + k for a, k in allowed), hex(start))
        self.assertEqual(self.draggrab[piece:piece + len(code)], code)
        # DRAGGRAB2b: EA's 12 gameplay entries (OptionFilterProfanity first) and ours as the 13th to 19th (FPSCAP,
        # HUDSCALE2: the options2 piece)
        self.assertEqual(table[:4], pc.OPT_TABLE_FIRST)
        self.assertEqual(self.draggrab[opts:opts + pc.OPT_PIECE_SIZE], pc.drag_options_piece(table))
        self.assertEqual(self.at(self.draggrab, pc.DRAG_STATE, pc.DRAG_STATE_ROOM), bytes(pc.DRAG_STATE_ROOM))
        self.assertEqual([(pc.describe(d)["draggrab"], pc.describe(d)["optiontable"])
                          for d in (self.orig, self.fade, self.dgx, self.draggrab)],
                         [("as-shipped", "as-shipped")] * 3 + [("on", "on")])
        self.assertEqual(self.draggrab_summary, self.dgx_summary.replace(
            "; an executable section", "; the middle-mouse drag grabs the ground when the preference OptionDragGrab "
            "is on (cave at 0x01c84010, the Options menu's 19-entry gameplay table at 0x01c849d0); an executable section"))

    def test_profile_reload_output_is_draggrab_output_plus_profile_reload(self):
        # PROFILE2: one byte, the jnz past the same player's id (75 08) becomes a jmp (EB 08)
        self.assertEqual(sha256(self.profilereload), PROFILE_RELOAD_OUTPUT_SHA256)
        self.assertEqual(diff_ranges(self.draggrab, self.profilereload),
                         [(self.off(pc.PROFILE_RELOAD_SITE), self.off(pc.PROFILE_RELOAD_SITE) + 1)])
        self.assertEqual(self.at(self.orig, pc.PROFILE_RELOAD_SITE, 2), pc.PROFILE_RELOAD_ORIG)
        self.assertEqual(self.at(self.profilereload, pc.PROFILE_RELOAD_SITE, 2), pc.PROFILE_RELOAD_NEW)
        # what it jumps over: cmp [esi+0x46c8],edi before it; cmp [esi+0x46cc],ebx and jz (the same id: no load) after
        # it, then the store of the new id that it jumps to
        self.assertEqual(self.at(self.orig, pc.PROFILE_RELOAD_SITE - 6, 6), bytes.fromhex("39bec8460000"))
        self.assertEqual(self.at(self.orig, pc.PROFILE_RELOAD_SITE + 2, 8), bytes.fromhex("399ecc460000742b"))
        self.assertEqual(self.at(self.orig, pc.PROFILE_RELOAD_SITE + 10, 6), bytes.fromhex("89bec8460000"))
        self.assertEqual([pc.describe(d)["profilereload"] for d in (self.orig, self.draggrab, self.profilereload)],
                         ["as-shipped", "as-shipped", "on"])
        self.assertEqual(self.profilereload_summary, self.draggrab_summary + "; the Profile loads its player again when asked "
                         "(its mode tabs)")

    def test_rank_gate_output_is_front_fit_output_plus_rank_gate(self):
        # MOD5a: the two rank-cap sites and the two rankgate pieces in .dgx; nothing else changes
        self.assertEqual(sha256(self.rankgate), RANKGATE_OUTPUT_SHA256)
        spans = []
        for name, code, sites, _what in pc.rank_gate_patches():
            piece = 0x0110A800 + pc.dgx_piece(name)[0] - pc.DGX_VA
            self.assertEqual(self.rankgate[piece:piece + len(code)], code)
            spans.append((piece, len(code)))
            for va, orig, new in sites:
                self.assertEqual(self.at(self.orig, va, len(orig)), orig)
                self.assertEqual(self.at(self.rankgate, va, len(new)), new)
                spans.append((self.off(va), len(new)))
        for start, end in diff_ranges(self.frontfit, self.rankgate):
            self.assertTrue(any(s <= start and end <= s + n for s, n in spans), hex(start))
        self.assertEqual([pc.describe(d)["rankgate"] for d in (self.orig, self.frontfit, self.rankgate)],
                         ["as-shipped", "as-shipped", "on"])
        self.assertEqual(self.rankgate_summary.replace(
            "; ability ranks open at the levels a map's LevelUpTuning asks for, classic's as shipped (caves at "
            "0x01c84fc0 and 0x01c84f80)", ""), self.frontfit_summary)

    def test_rank_pips_output_is_rank_gate_output_plus_rank_pips(self):
        # MOD7: the pips' site and the rankpips piece's two parts in .dgx; nothing else changes
        self.assertEqual(sha256(self.rankpips), RANKPIPS_OUTPUT_SHA256)
        spans = []
        for name, code, sites, _what in pc.rank_pips_patches():
            piece = 0x0110A800 + pc.dgx_piece(name)[0] - pc.DGX_VA
            self.assertEqual(self.rankpips[piece:piece + len(code)], code)
            spans.append((piece, len(code)))
            for va, orig, new in sites:
                self.assertEqual(self.at(self.orig, va, len(orig)), orig)
                self.assertEqual(self.at(self.rankpips, va, len(new)), new)
                spans.append((self.off(va), len(new)))
        for start, end in diff_ranges(self.rankgate, self.rankpips):
            self.assertTrue(any(s <= start and end <= s + n for s, n in spans), hex(start))
        self.assertEqual([pc.describe(d)["rankpips"] for d in (self.orig, self.rankgate, self.rankpips)],
                         ["as-shipped", "as-shipped", "on"])
        self.assertEqual(self.rankpips_summary.replace(
            "; the ability bar's pips show a rank beyond the bar's pips as the rank minus the extra ranks, classic's "
            "as shipped (caves at 0x01c84f50 and 0x01c84fe0)", ""), self.rankgate_summary)

    def test_shop_sets_output_is_all_shapers_output_plus_shop_sets(self):
        # ITEMSETS4: .dgx's second page and the shop's two handler entries
        self.assertEqual(sha256(self.shopsets), SHOPSETS_OUTPUT_SHA256)
        self.assertEqual(len(self.shopsets), len(self.allshapers) + 0x1000)
        self.assertEqual([pc.describe(d)["shopsets"] for d in (self.orig, self.allshapers, self.shopsets)],
                         ["as-shipped", "as-shipped", "on"])
        self.assertEqual(self.shopsets_summary.replace("; the shop's list of builds takes added sets (pieces at 0x01c85040 "
                                                    "and 0x01c852c0)", "").replace("(8192 bytes)", "(4096 bytes)"),
                         self.allshapers_summary)

    def test_local_default_is_shop_sets_output_plus_quiet_balance(self):
        # NP5: two bytes, the jbe over the client's own Waypoints notification made a jmp; nothing else changes
        self.assertEqual(sha256(self.local), LOCAL_OUTPUT_SHA256)
        site = pc.QUIET_BALANCE_SITE
        self.assertEqual(diff_ranges(self.shopsets, self.local), [(self.off(site) + 2, self.off(site) + 4)])
        self.assertEqual((self.at(self.orig, site, 8), self.at(self.local, site, 8)),
                         (pc.QUIET_BALANCE_ORIG, pc.QUIET_BALANCE_NEW))
        self.assertEqual([pc.describe(d)["quietbalance"] for d in (self.orig, self.shopsets, self.local)],
                         ["as-shipped", "as-shipped", "on"])
        half = bytearray(self.local)
        half[self.off(site) + 2] = 0x0F
        self.assertEqual(pc.describe(bytes(half))["quietbalance"], "unknown")
        self.assertEqual(self.local_summary, self.shopsets_summary + "; no Waypoints notification of the client's own "
                         "(the server says where they came from)")
        wrong = bytearray(self.orig)
        wrong[self.off(site) + 3] = 0x87
        for quiet in (True, False):  # another exe is refused whether the patch is on or off
            with self.assertRaisesRegex(pc.PatchError, "the client's own Waypoints notification at 0x00547267"):
                pc.patch_bytes(bytes(wrong), MODULUS, quietbalance=quiet)

    def test_all_shapers_output_is_rank_pips_output_plus_all_shapers(self):
        # PROFILE4: two bytes, the 5 of the two compares in StatsManager_OnShaperStatsResult; nothing else changes
        self.assertEqual(sha256(self.allshapers), ALLSHAPERS_OUTPUT_SHA256)
        self.assertEqual(diff_ranges(self.rankpips, self.allshapers),
                         [(self.off(va) + 2, self.off(va) + 3) for va, _orig, _new in pc.ALL_SHAPERS_SITES])
        for va, orig, new in pc.ALL_SHAPERS_SITES:
            self.assertEqual((self.at(self.orig, va, 5), self.at(self.allshapers, va, 5)), (orig, new))
            self.assertEqual((orig[2], new[2]), (5, 127))  # sign-extended, compared unsigned (jae, jbe): 127 the most
        self.assertEqual([pc.describe(d)["allshapers"] for d in (self.orig, self.rankpips, self.allshapers)],
                         ["as-shipped", "as-shipped", "on"])
        half = bytearray(self.allshapers)
        half[self.off(pc.ALL_SHAPERS_SITES[1][0]) + 2] = 5
        self.assertEqual(pc.describe(bytes(half))["allshapers"], "unknown")
        self.assertEqual(self.allshapers_summary, self.rankpips_summary + "; the Profile's Career keeps every shaper with "
                         "games, not the five most played")

    def test_front_fit_output_is_monitor_output_plus_front_fit(self):
        # FRONTFIT: the chooser's exit and the frontfit piece in .dgx; nothing else changes
        self.local, self.local_summary = self.frontfit, self.frontfit_summary  # the checks below, as before MOD5a
        self.assertEqual(sha256(self.local), FRONTFIT_OUTPUT_SHA256)
        code = pc.front_fit_code()
        piece = 0x0110A800 + pc.dgx_piece("frontfit")[0] - pc.DGX_VA
        self.assertEqual(self.local[piece:piece + len(code)], code)
        va, orig, new = pc.front_fit_site()
        self.assertEqual(self.at(self.orig, va, len(orig)), orig)
        self.assertEqual(self.at(self.local, va, len(new)), new)
        spans = [(piece, len(code)), (self.off(va), len(new))]
        for start, end in diff_ranges(self.monitor, self.local):
            self.assertTrue(any(s <= start and end <= s + n for s, n in spans), hex(start))
        self.assertEqual([pc.describe(d)["frontfit"] for d in (self.orig, self.monitor, self.local)],
                         ["as-shipped", "as-shipped", "on"])
        self.assertEqual(self.local_summary.replace(
            "; the front end's window fits the screen's work area, 16:9 (cave at 0x01c84e50)", ""), self.monitor_summary)

    def test_monitor_output_is_skin_row_output_plus_monitor(self):
        # MONITORSEL: the five sites and the monitor piece in .dgx; nothing else changes
        self.local, self.local_summary = self.monitor, self.monitor_summary  # the checks below, as before FRONTFIT
        self.assertEqual(sha256(self.local), MONITOR_OUTPUT_SHA256)
        code, entry = pc.monitor_code()
        piece = 0x0110A800 + pc.dgx_piece("monitor")[0] - pc.DGX_VA
        self.assertEqual(self.local[piece:piece + len(code)], code)
        spans = [(piece, len(code))]
        for va, orig, new in pc.monitor_sites():
            self.assertEqual(self.at(self.orig, va, len(orig)), orig)
            self.assertEqual(self.at(self.local, va, len(new)), new)
            spans.append((self.off(va), len(new)))
        for start, end in diff_ranges(self.skinrow, self.local):
            self.assertTrue(any(s <= start and end <= s + n for s, n in spans), hex(start))
        self.assertEqual([pc.describe(d)["monitor"] for d in (self.orig, self.skinrow, self.local)],
                         ["as-shipped", "as-shipped", "on"])
        self.assertEqual(self.local_summary.replace(
            "; the match's window on the monitor the game's window is on: Borderless there, Fullscreen borderless there "
            "when it isn't the device's monitor, back to windowed there (cave at 0x01c84c50)", ""), self.skinrow_summary)

    def test_skin_row_output_is_pause_output_plus_skin_row(self):
        # COLLBASE: the 29 bytes after Collection_IsOwned's call in CollectionUI_GetShaperOverviewData, nothing else
        self.local, self.local_summary = self.skinrow, self.skinrow_summary  # the checks below, as before MONITORSEL
        self.assertEqual(sha256(self.local), SKINROW_OUTPUT_SHA256)
        site, n = pc.SKIN_ROW_SITE, 29
        self.assertEqual((len(pc.SKIN_ROW_ORIG), len(pc.SKIN_ROW_NEW)), (n, n))
        self.assertEqual(self.at(self.orig, site, n), pc.SKIN_ROW_ORIG)
        self.assertEqual(self.at(self.local, site, n), pc.SKIN_ROW_NEW)
        for start, end in diff_ranges(self.pause, self.local):
            self.assertTrue(self.off(site) <= start and end <= self.off(site) + n, hex(start))
        # the jump lands on the store of the offer, mov [esp+0x10],eax
        self.assertEqual(site + 12 + pc.SKIN_ROW_NEW[11], 0x0041F35F)
        self.assertEqual(self.at(self.orig, 0x0041F35F, 4), bytes.fromhex("89442410"))
        # an owned entry (cmp [esp+0x33],bl; jnz 0x0041F6C9) only tests the offer against null (mov eax,[esp+0x10];
        # cmp eax,ebx; jz 0x0041FD05)
        self.assertEqual(self.at(self.orig, 0x0041F3EE, 10), bytes.fromhex("385c2433" "0f85d1020000"))
        self.assertEqual(self.at(self.orig, 0x0041F6FD, 12), bytes.fromhex("8b442410" "3bc3" "0f84fc050000"))
        self.assertEqual([pc.describe(d)["skinrow"] for d in (self.orig, self.pause, self.local)],
                         ["as-shipped", "as-shipped", "on"])
        self.assertEqual(self.local_summary, self.pause_summary + "; the Collection's row of skins shows a shaper's "
                         "default skin too")

    def test_pause_output_is_fpscap_output_plus_pause(self):
        # PAUSE2: the five sites and the three pieces in .dgx; nothing else changes
        self.local, self.local_summary = self.pause, self.pause_summary  # the checks below, as before COLLBASE
        self.assertEqual(sha256(self.local), PAUSE_OUTPUT_SHA256)
        spans = []
        for name, code, sites, _what in pc.pause_patches():
            piece = 0x0110A800 + pc.dgx_piece(name)[0] - pc.DGX_VA
            spans.append((piece, piece + len(code)))
            self.assertEqual(self.local[piece:piece + len(code)], code)
            for va, want, new in sites:
                spans.append((self.off(va), self.off(va) + len(new)))
                self.assertEqual(self.at(self.orig, va, len(want)), want)
                self.assertEqual(self.at(self.local, va, len(new)), new)
            self.assertEqual([pc.describe(d)[name] for d in (self.orig, self.fpscap, self.local)],
                             ["as-shipped", "as-shipped", "on"])
        for start, end in diff_ranges(self.fpscap, self.local):
            self.assertTrue(any(a <= start and end <= b for a, b in spans), hex(start))
        self.assertEqual(self.local_summary, self.fpscap_summary.replace(
            "; an executable section", "; the Pause key asks the server for a pause (cave at 0x01c84790); the ESC "
            "menu's action 6 asks for a pause (cave at 0x01c847f0); no AFK warning or kick while the game is paused "
            "(cave at 0x01c84850); the HUD's paused line follows the pause state (cave at 0x01c84890); an executable "
            "section"))

    def test_fpscap_output_is_ownership_output_plus_fpscap(self):
        # FPSCAP, FPSCAP2: the two 5-byte call sites and the fpscap and framepace pieces in .dgx; nothing else changes
        # (CLOCKFIX's frame clock site, in the default from CLOCKFIX to FPSCAP2, is as shipped again)
        self.assertEqual(sha256(self.fpscap), FPSCAP_OUTPUT_SHA256)
        self.local, self.local_summary = self.fpscap, self.fpscap_summary  # the checks below, as before PAUSE2
        spans = []
        for (site_va, site_orig, site_new), name, code in ((pc.fps_cap_site(), "fpscap", pc.fps_cap_code()),
                                                          (pc.frame_pace_site(), "framepace", pc.frame_pace_code())):
            piece = 0x0110A800 + pc.dgx_piece(name)[0] - pc.DGX_VA  # .dgx's raw data
            spans += [(self.off(site_va), self.off(site_va) + 5), (piece, piece + len(code))]
            self.assertEqual(self.at(self.orig, site_va, 5), site_orig)
            self.assertEqual(self.at(self.local, site_va, 5), site_new)
            self.assertEqual(self.local[piece:piece + len(code)], code)
        for start, end in diff_ranges(self.ownership, self.local):
            self.assertTrue(any(a <= start and end <= b for a, b in spans), hex(start))
        # the frame's steps around the sites: the QPC read after the limiter, the frame clock's site as shipped
        self.assertEqual(self.at(self.local, 0x006B1BDA, 7), bytes.fromhex("8d542410" "52" "ffd7"))
        self.assertEqual(self.at(self.local, 0x006B1BF7, 8), bytes.fromhex("df6c2410" "d84e18" "d9"))
        self.assertEqual([pc.describe(d)["fpscap"] for d in (self.orig, self.ownership, self.local)],
                         ["as-shipped", "as-shipped", "on"])
        self.assertEqual(self.local_summary, self.ownership_summary.replace(
            "; an executable section", "; the frame rate limit follows the Options menu's choice (cave at 0x01c84580) "
            "and holds the frames at a fixed length (cave at 0x01c84680); an executable section"))
    def test_ownership_output_is_profile_reload_output_plus_ownership(self):
        # ECONC1: 11 type guards and two dead tests, in place; nothing else changes
        self.assertEqual(sha256(self.ownership), OWNERSHIP_OUTPUT_SHA256)
        sites = pc.ownership_sites()
        self.assertEqual(len(sites), 13)
        spans = [(self.off(va), self.off(va) + len(new)) for va, _o, new, _w in sites]
        for start, end in diff_ranges(self.profilereload, self.ownership):
            self.assertTrue(any(a <= start and end <= b for a, b in spans), hex(start))
        for va, orig, new, what in sites:
            self.assertEqual(len(orig), len(new), what)
            self.assertEqual(self.at(self.orig, va, len(orig)), orig, what)
            self.assertEqual(self.at(self.ownership, va, len(new)), new, what)
        # the guards: mov edx,0x2E; bt edx,eax; jc/jnc with the shipped displacement; mov eax,[esi] (the type) before
        for va, orig, form, what in pc.OWNERSHIP_GUARDS:
            orig = bytes.fromhex(orig)
            self.assertEqual(self.at(self.orig, va - 2, 2), bytes.fromhex("8b06"), what)
            self.assertEqual(self.at(self.ownership, va, 10),
                             bytes.fromhex("ba2e0000000fa3c2") + (b"\x72" if form == "A" else b"\x73") + orig[9:], what)
            if form == "A":  # both jumps went to the inventory path
                self.assertEqual(va + 5 + orig[4], va + 10 + orig[9], what)
            else:  # the first fell into it
                self.assertEqual(va + 5 + orig[4], va + 10, what)
        self.assertEqual(pc.OWNERSHIP_MASK & 1, 0)  # shapers stay owned (the user's rule)
        self.assertEqual(pc.OWNERSHIP_MASK & 0x0C, 0x0C)  # perks and gems as shipped
        # the two rewrites, as written out by hand: call Collection_IsOwned 0x00878840 with the asset they hold
        self.assertEqual(self.at(self.ownership, pc.OWNERSHIP_SKINS_SITE, 20),
                         bytes.fromhex("894424486a0056e8d9a4350083c4089090909090"))
        self.assertEqual(self.at(self.ownership, pc.OWNERSHIP_WARDS_SITE, 16),
                         bytes.fromhex("506a0057e8b7d1350083c4088ac85890"))
        # around them: GetBestOffer's call before, the owned byte's store and the offer's test after
        self.assertEqual(self.at(self.orig, pc.OWNERSHIP_SKINS_SITE - 5, 5), bytes.fromhex("e8e5b45900"))
        self.assertEqual(self.at(self.orig, pc.OWNERSHIP_SKINS_SITE + 20, 13), bytes.fromhex("8b97e81f00008b4c242c880411"))
        self.assertEqual(self.at(self.orig, pc.OWNERSHIP_WARDS_SITE - 5, 5), bytes.fromhex("e8c0e15900"))
        self.assertEqual(self.at(self.orig, pc.OWNERSHIP_WARDS_SITE + 16, 4), bytes.fromhex("3bc37409"))
        # the Shaper Gallery's details (ShaperDetails_Refresh) stay as shipped on purpose (ECON-R2 4)
        self.assertEqual(self.at(self.ownership, 0x0050E7AF, 31), self.at(self.orig, 0x0050E7AF, 31))
        self.assertEqual([pc.describe(d)["ownership"] for d in (self.orig, self.profilereload, self.ownership)],
                         ["as-shipped", "as-shipped", "on"])
        half = bytearray(self.ownership)
        half[self.off(pc.OWNERSHIP_WARDS_SITE):self.off(pc.OWNERSHIP_WARDS_SITE) + 16] = pc.OWNERSHIP_WARDS_ORIG
        self.assertEqual(pc.describe(bytes(half))["ownership"], "unknown")
        self.assertEqual(self.ownership_summary, self.profilereload_summary + "; skins and wards owned by the inventory "
                         "(the Collection's locks, shaper select), shapers always")

    def test_number_format_output_is_heap_locks_output_plus_number_format(self):
        self.assertEqual(sha256(self.numfmt), NUMFMT_OUTPUT_SHA256)
        at_format, at_step = self.off(pc.NUMFMT_FORMAT), self.off(pc.NUMFMT_STEP)
        self.assertEqual(sorted(diff_ranges(self.heaplocks, self.numfmt)),
                         sorted([(at_format + 3, at_format + 4), (at_step + 2, at_step + 5)]))
        self.assertEqual(self.at(self.orig, pc.NUMFMT_FORMAT, 6), b"%.16g\0")
        self.assertEqual(self.at(self.numfmt, pc.NUMFMT_FORMAT, 6), b"%.15g\0")
        self.assertEqual(self.at(self.orig, pc.NUMFMT_STEP, 6), bytes.fromhex("dd05d87b3001"))  # fld [0x01307BD8]
        self.assertEqual(self.at(self.numfmt, pc.NUMFMT_STEP, 6), bytes.fromhex("dd0540d13501"))  # fld [0x0135D140]
        self.assertEqual(self.at(self.orig, 0x01307BD8, 8), struct.pack("<d", 1e16))
        self.assertEqual(self.at(self.numfmt, pc.NUMFMT_1E15, 8), struct.pack("<d", 1e15))
        self.assertEqual([pc.describe(d)["numfmt"] for d in (self.orig, self.heaplocks, self.numfmt)],
                         ["as-shipped", "as-shipped", "on"])
        self.assertEqual(self.numfmt_summary, self.heaplocks_summary + "; the UI's numbers print with 15 digits "
                         "(8.2, not 8.199999999999999)")

    def test_heap_locks_output_is_rating_output_plus_heap_locks(self):
        self.assertEqual(sha256(self.heaplocks), HEAPLOCKS_OUTPUT_SHA256)
        allowed = [(self.off(va), len(pc.HEAP_LOCKS_NEW)) for va in pc.HEAP_LOCKS]
        ranges = list(diff_ranges(self.rating, self.heaplocks))
        self.assertTrue(ranges)
        for start, end in ranges:
            self.assertTrue(any(s <= start and end <= s + n for s, n in allowed), hex(start))
        for va in pc.HEAP_LOCKS:
            self.assertEqual(self.at(self.orig, va, 5), bytes.fromhex("f6d280e201"))  # not dl; and dl,1
            self.assertEqual(self.at(self.heaplocks, va, 5), bytes.fromhex("b201909090"))  # mov dl,1; nops
            self.assertEqual(self.at(self.orig, va + 5, 3), bytes.fromhex("885364"))  # mov [ebx+0x64],dl: UseLocks
        self.assertEqual([pc.describe(d)["heaplocks"] for d in (self.orig, self.rating, self.heaplocks)],
                         ["as-shipped", "as-shipped", "on"])

    def test_rating_output_is_maptable_output_plus_rating_cave(self):
        self.assertEqual(sha256(self.rating), RATING_OUTPUT_SHA256)
        self.assertEqual(self.rating_summary, RATING_SUMMARY)
        allowed = [(self.off(pc.RATING_SITE1), 16), (self.off(pc.RATING_SITE2), 5),
                   (self.off(pc.RATING_CAVE), len(pc.RATING_CAVE_CODE)), (self.off(pc.RATING_LABEL_VA), 14)]
        for start, end in diff_ranges(self.maptable, self.rating):
            self.assertTrue(any(s <= start and end <= s + n for s, n in allowed), hex(start))
        # the first site calls the text routine (cave + 5) and stores ebx and type 7; the second calls mov ebp,7
        self.assertEqual(self.at(self.local, pc.RATING_SITE1, 16), bytes.fromhex("e8a7cfcc00895c245c6a0759894c2458"))
        self.assertEqual(self.at(self.local, pc.RATING_SITE2, 5), bytes.fromhex("e80aabcc00"))
        cave = pc.RATING_CAVE_CODE
        self.assertEqual((len(cave), cave[:5], cave[-1:]), (129, bytes.fromhex("bd07000000"), b"\xc3"))
        self.assertLessEqual(pc.RATING_CAVE + len(cave), 0x011AB200)  # .text's slack ends there
        self.assertEqual(self.at(self.local, pc.RATING_LABEL_VA, 14), "Rating ".encode("utf-16-le"))
        self.assertEqual([pc.describe(d)["rating"] for d in (self.orig, self.maptable, self.local)],
                         ["as-shipped", "as-shipped", "on"])

    def test_laa_sets_only_the_header_bit(self):
        # Q3b: LARGE_ADDRESS_AWARE changes IMAGE_FILE_HEADER.Characteristics 0x0103 -> 0x0123 and nothing else
        for profile, kw in (("local", {}), ("lan", {"server_host": "192.168.1.20"})):
            base, _ = pc.patch_bytes(self.orig, MODULUS, profile, laa=False, **kw)
            laa, summary = pc.patch_bytes(self.orig, MODULUS, profile, **kw)  # the default since Q3b
            at = pc.pefile.PE(data=self.orig, fast_load=True).FILE_HEADER.get_file_offset() + 0x12
            self.assertEqual(diff_ranges(base, laa), [(at, at + 1)])
            self.assertEqual(laa[at:at + 2], (0x0123).to_bytes(2, "little"))
            self.assertEqual((pc.describe(base)["laa"], pc.describe(laa)["laa"]), ("off", "on"))
            self.assertIn("LARGE_ADDRESS_AWARE", summary)

    def test_local_explicit_host_is_the_same(self):
        for kw in ({"host": "127.0.0.1"}, {"server_host": "127.0.0.1"}, {"profile": "local", "host": "127.0.0.1",
                                                                           "server_host": "127.0.0.1"}):
            self.assertEqual(pc.patch_bytes(self.orig, MODULUS, **kw)[0], self.local, kw)

    def test_lan_leaves_the_sockets_as_shipped(self):
        # (the map-name and rating caves left out: they use .text's slack after the bind cave in every profile)
        lan, summary = pc.patch_bytes(self.orig, MODULUS, "lan", server_host="192.168.1.20", maptable=False,
                                     rating=False, dgx=False)
        self.assertEqual(self.at(lan, pc.REDIRECTOR_HOST, 21), b"192.168.1.20".ljust(21, b"\0"))
        for va in pc.BIND_CALLS:
            self.assertEqual(self.at(lan, va, 6), pc.CALL_BIND)
        self.assertEqual(self.at(lan, pc.BIND_THUNK, 6), pc.JMP_BIND)
        self.assertEqual(self.at(lan, pc.LOOPBACK_CAVE, 0x100), bytes(0x100))
        self.assertEqual(lan[self.vsize_at:self.vsize_at + 4], pc.TEXT_VSIZE.to_bytes(4, "little"))
        # what the lan profile changes at all: modulus, flags, redirector host, the two UPnP patches (since Q3b also
        # the LARGE_ADDRESS_AWARE bit in IMAGE_FILE_HEADER.Characteristics, since SNDBANK the preload call)
        chars = pc.pefile.PE(data=self.orig, fast_load=True).FILE_HEADER.get_file_offset() + 0x12
        changed = {(self.off(pc.OTG3_MODULUS), 128), (self.off(pc.OTG3_FLAGS), 4),
                   (self.off(pc.REDIRECTOR_HOST), 21), (self.off(pc.NOUPNP_JNZ), 1),
                   (self.off(pc.UPNP_DISC), len(pc.UPNP_DISC_NEW)), (chars, 2),
                   (self.off(pc.PRELOAD_COUNT), len(pc.PRELOAD_COUNT_NEW))}
        changed |= {(self.off(va), len(pc.HEAP_LOCKS_NEW)) for va in pc.HEAP_LOCKS}  # since UICHAN the heap locks
        changed |= {(self.off(pc.NUMFMT_FORMAT), 6), (self.off(pc.NUMFMT_STEP), 6)}  # since NUMFMT the number format
        changed |= {(self.off(pc.AVERAGES_BLOCK), len(pc.AVERAGES_NEW))}  # since AVGPREC the averages
        changed |= {(self.off(va), len(n)) for va, _o, n, _w in pc.FADE_SITES}  # since FADE1 the fade
        changed |= {(self.off(pc.PROFILE_RELOAD_SITE), 2)}  # since PROFILE2 the Profile's reload
        changed |= {(self.off(va), len(n)) for va, _o, n, _w in pc.ownership_sites()}  # since ECONC1 the ownership
        changed |= {(self.off(pc.SKIN_ROW_SITE), len(pc.SKIN_ROW_NEW))}  # since COLLBASE the Collection's row of skins
        changed |= {(self.off(va), len(new)) for va, _orig, new in pc.ALL_SHAPERS_SITES}  # since PROFILE4
        changed |= {(self.off(pc.QUIET_BALANCE_SITE), len(pc.QUIET_BALANCE_NEW))}  # since NP5
        changed |= {(self.off(va), len(n)) for va, _o, n in pc.monitor_sites()}  # since MONITORSEL the monitor's sites
        changed |= {(self.off(pc.FIT_SITE), len(pc.FIT_ORIG))}  # since FRONTFIT the chooser's exit
        for start, end in diff_ranges(self.orig, lan):
            self.assertTrue(any(s <= start and end <= s + n for s, n in changed), hex(start))
        self.assertIn("sockets as shipped", summary)
        self.assertIn("redirector host -> 192.168.1.20", summary)

    def test_lan_client_bind_narrows_to_that_address(self):
        lan, summary = pc.patch_bytes(self.orig, MODULUS, "lan", server_host="192.168.1.20", client_bind="192.168.1.30")
        cave = self.at(lan, pc.LOOPBACK_CAVE, len(pc.LOOPBACK_CAVE_CODE))
        self.assertEqual(cave, pc.bind_cave_code("192.168.1.30"))
        self.assertEqual(cave[-10:-6], bytes([192, 168, 1, 30]))
        # identical to the local profile except the redirector host, the cave's address and (A5b) RakNet's
        # IPV4_LOOPBACK pointer to a copy of the bound address in the cave's slack
        ranges = diff_ranges(self.local, lan)
        allowed = [(self.off(pc.REDIRECTOR_HOST), 21), (self.off(pc.LOOPBACK_CAVE) + len(pc.LOOPBACK_CAVE_CODE) - 10, 4),
                   (self.off(pc.LAN_LOOPBACK_STRING), pc.LAN_LOOPBACK_ROOM), (self.off(pc.RAKNET_LOOPBACK_PTR), 4)]
        for start, end in ranges:
            self.assertTrue(any(s <= start and end <= s + n for s, n in allowed), hex(start))
        self.assertIn("sockets narrowed to 192.168.1.30", summary)

    def test_lan_client_bind_points_raknets_send_test_at_that_address(self):
        # A5b: RakPeer::Startup (0x006D0060) sends 4 bytes to SetToLoopback(4)'s address and fails (result 7) when the
        # send fails; Windows refuses a LAN-bound socket's send to 127.0.0.1 (10049). So the pointer names the bound
        # address; the literal keeps 127.0.0.1 for "localhost" and the is-local compare.
        lan, summary = pc.patch_bytes(self.orig, MODULUS, "lan", server_host="192.168.20.40",
                                      client_bind="192.168.20.40")
        self.assertEqual(self.at(lan, pc.RAKNET_LOOPBACK_PTR, 4), pc.LAN_LOOPBACK_STRING.to_bytes(4, "little"))
        self.assertEqual(self.at(lan, pc.LAN_LOOPBACK_STRING, pc.LAN_LOOPBACK_ROOM), b"192.168.20.40".ljust(16, b"\0"))
        self.assertEqual(self.at(lan, pc.RAKNET_LOOPBACK, pc.RAKNET_LOOPBACK_ROOM), b"127.0.0.1".ljust(12, b"\0"))
        self.assertEqual(pc.describe(lan)["raknet_loopback"], "192.168.20.40")
        self.assertIn("RakNet's own-socket test to 192.168.20.40", summary)
        # the string lies after the cave, inside the slack the loopback patch maps (VirtualSize raised to the raw size)
        self.assertLessEqual(pc.LOOPBACK_CAVE + len(pc.LOOPBACK_CAVE_CODE), pc.LAN_LOOPBACK_STRING)
        self.assertEqual(lan[self.vsize_at:self.vsize_at + 4], (0xDAA200).to_bytes(4, "little"))
        # without --client-bind (wildcard binds) the send test reaches its own socket through 127.0.0.1: unchanged
        wide, _ = pc.patch_bytes(self.orig, MODULUS, "lan", server_host="192.168.20.40")
        self.assertEqual(self.at(wide, pc.RAKNET_LOOPBACK_PTR, 4), pc.RAKNET_LOOPBACK.to_bytes(4, "little"))
        self.assertEqual(pc.describe(wide)["raknet_loopback"], "127.0.0.1")

    def test_refusals(self):
        for profile, kw in [
            ("local", {"host": "192.168.1.20"}),
            ("local", {"server_host": "10.0.0.2"}),
            ("local", {"client_bind": "192.168.1.30"}),  # A6: the local profile binds loopback addresses only
            ("local", {"host": "127.0.0.1", "server_host": "127.0.0.2"}),
            ("lan", {}),
            ("lan", {"server_host": "127.0.0.1"}),
            ("lan", {"server_host": "0.0.0.0"}),
            ("lan", {"server_host": "224.0.0.251"}),
            ("lan", {"server_host": "myserver.lan"}),
            ("lan", {"server_host": "192.168.1.20", "client_bind": "127.0.0.1"}),
            ("lan", {"server_host": "192.168.1.20", "client_bind": "0.0.0.0"}),
            ("wan", {"server_host": "192.168.1.20"}),
        ]:
            with self.assertRaises(pc.PatchError, msg=(profile, kw)):
                pc.patch_bytes(self.orig, MODULUS, profile, **kw)
        with self.assertRaises(pc.PatchError):
            pc.patch_bytes(self.orig, MODULUS[:64])

    def test_wrong_build_is_refused_in_every_profile(self):
        for va in (pc.BIND_CALLS[0], pc.BIND_THUNK, pc.REDIRECTOR_HOST, pc.NOUPNP_JNZ, pc.PRELOAD_COUNT, pc.MAP_MISS,
                   pc.MAP_RESUME, pc.NUMFMT_FORMAT, pc.NUMFMT_STEP, pc.NUMFMT_1E15, pc.AVERAGES_BLOCK,
                   pc.FADE_APPLY + 0xDF, pc.FADE_TARGET + 0x3D, pc.FADE_HOOK, pc.FADE_FRONT + 0x8C,
                   pc.FADE_PARAM, pc.DRAG_HOOK, pc.DRAG_SPEC_SITES[0][0], pc.DRAG_SPEC_SITES[1][0],
                   pc.OWNERSHIP_GUARDS[0][0], pc.OWNERSHIP_GUARDS[-1][0], pc.OWNERSHIP_SKINS_SITE, pc.OWNERSHIP_WARDS_SITE,
                   pc.SKIN_ROW_SITE):
            bad = bytearray(self.orig)
            bad[self.off(va)] ^= 0xFF
            for profile, kw in [("local", {}), ("lan", {"server_host": "192.168.1.20"})]:
                with self.assertRaises(pc.PatchError, msg=(hex(va), profile)):
                    pc.patch_bytes(bytes(bad), MODULUS, profile, **kw)

    def test_main_switches_profiles_from_the_backup(self):
        with tempfile.TemporaryDirectory() as tmp:
            exe = os.path.join(tmp, "Dawngate.exe")
            mod = os.path.join(tmp, "ca_modulus.bin")
            shutil.copyfile(EXE, exe)
            with open(mod, "wb") as f:
                f.write(MODULUS)
            pc.main(["patch_client.py", exe, mod])
            self.assertEqual(sha256(read(exe)), LOCAL_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--quiet-balance", "off"])
            self.assertEqual(sha256(read(exe)), SHOPSETS_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--shop-sets", "off", "--quiet-balance", "off"])
            self.assertEqual(sha256(read(exe)), ALLSHAPERS_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--all-shapers", "off", "--shop-sets", "off", "--quiet-balance", "off"])
            self.assertEqual(sha256(read(exe)), RANKPIPS_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--all-shapers", "off", "--shop-sets", "off", "--quiet-balance", "off", "--rank-pips", "off"])
            self.assertEqual(sha256(read(exe)), RANKGATE_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--all-shapers", "off", "--shop-sets", "off", "--quiet-balance", "off", "--rank-gate", "off", "--rank-pips", "off"])
            self.assertEqual(sha256(read(exe)), FRONTFIT_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--all-shapers", "off", "--shop-sets", "off", "--quiet-balance", "off", "--front-fit", "off", "--rank-gate", "off", "--rank-pips", "off"])
            self.assertEqual(sha256(read(exe)), MONITOR_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--all-shapers", "off", "--shop-sets", "off", "--quiet-balance", "off", "--monitor", "off", "--front-fit", "off", "--rank-gate", "off", "--rank-pips", "off"])
            self.assertEqual(sha256(read(exe)), SKINROW_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod] + NO_PAUSE)
            self.assertEqual(sha256(read(exe)), FPSCAP_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--fps-cap", "off"] + NO_PAUSE)
            self.assertEqual(sha256(read(exe)), OWNERSHIP_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--fps-cap", "off", "--ownership", "off"] + NO_PAUSE)
            self.assertEqual(sha256(read(exe)), PROFILE_RELOAD_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--fps-cap", "off", "--ownership", "off", "--profile-reload", "off"] + NO_PAUSE)
            self.assertEqual(sha256(read(exe)), DRAGGRAB_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--fps-cap", "off", "--ownership", "off", "--profile-reload", "off", "--drag-grab", "off"] + NO_PAUSE)
            self.assertEqual(sha256(read(exe)), DGX_OUTPUT_SHA256)
            with self.assertRaises(SystemExit):  # the drag grab lives in .dgx
                pc.main(["patch_client.py", exe, mod, "--ownership", "off", "--all-shapers", "off", "--shop-sets", "off", "--quiet-balance", "off", "--skin-row", "off", "--profile-reload", "off", "--dgx", "off", "--drag-grab", "on"])
            pc.main(["patch_client.py", exe, mod, "--ownership", "off", "--all-shapers", "off", "--shop-sets", "off", "--quiet-balance", "off", "--skin-row", "off", "--profile-reload", "off", "--dgx", "off"])
            self.assertEqual(sha256(read(exe)), FADE_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--ownership", "off", "--all-shapers", "off", "--shop-sets", "off", "--quiet-balance", "off", "--skin-row", "off", "--profile-reload", "off", "--dgx", "off", "--fade", "off"])
            self.assertEqual(sha256(read(exe)), AVERAGES_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--ownership", "off", "--all-shapers", "off", "--shop-sets", "off", "--quiet-balance", "off", "--skin-row", "off", "--profile-reload", "off", "--dgx", "off", "--fade", "off", "--averages", "off"])
            self.assertEqual(sha256(read(exe)), NUMFMT_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--ownership", "off", "--all-shapers", "off", "--shop-sets", "off", "--quiet-balance", "off", "--skin-row", "off", "--profile-reload", "off", "--dgx", "off", "--fade", "off", "--averages", "off", "--number-format", "off"])
            self.assertEqual(sha256(read(exe)), HEAPLOCKS_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--ownership", "off", "--all-shapers", "off", "--shop-sets", "off", "--quiet-balance", "off", "--skin-row", "off", "--profile-reload", "off", "--dgx", "off", "--fade", "off", "--averages", "off", "--number-format", "off", "--heap-locks", "off"])
            self.assertEqual(sha256(read(exe)), RATING_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--ownership", "off", "--all-shapers", "off", "--shop-sets", "off", "--quiet-balance", "off", "--skin-row", "off", "--profile-reload", "off", "--dgx", "off", "--fade", "off", "--averages", "off", "--number-format", "off", "--heap-locks", "off", "--rating", "off"])
            self.assertEqual(sha256(read(exe)), MAPTABLE_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--ownership", "off", "--all-shapers", "off", "--shop-sets", "off", "--quiet-balance", "off", "--skin-row", "off", "--profile-reload", "off", "--dgx", "off", "--fade", "off", "--averages", "off", "--number-format", "off", "--heap-locks", "off", "--maptable", "off",
                     "--rating", "off"])
            self.assertEqual(sha256(read(exe)), SNDBANK_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--ownership", "off", "--all-shapers", "off", "--shop-sets", "off", "--quiet-balance", "off", "--skin-row", "off", "--profile-reload", "off", "--dgx", "off", "--fade", "off", "--averages", "off", "--number-format", "off", "--heap-locks", "off", "--preload", "off",
                     "--maptable", "off", "--rating", "off"])
            self.assertEqual(sha256(read(exe)), Q3B_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--ownership", "off", "--all-shapers", "off", "--shop-sets", "off", "--quiet-balance", "off", "--skin-row", "off", "--profile-reload", "off", "--dgx", "off", "--fade", "off", "--averages", "off", "--number-format", "off", "--heap-locks", "off", "--laa", "off", "--preload",
                     "off", "--maptable", "off",
                     "--rating", "off"])
            self.assertEqual(sha256(read(exe)), A4_OUTPUT_SHA256)
            pc.main(["patch_client.py", exe, mod, "--ownership", "off", "--profile-reload", "off", "--profile", "lan", "--server-host", "192.168.1.20"])
            lan = read(exe)
            self.assertEqual(self.at(lan, pc.REDIRECTOR_HOST, 12), b"192.168.1.20")
            self.assertEqual(self.at(lan, pc.BIND_THUNK, 6), pc.JMP_BIND)
            self.assertEqual(sha256(read(exe + ".orig")), BUILD_854_SHA256)
            pc.main(["patch_client.py", exe, mod, "127.0.0.1"])  # the A4 command line, back to local
            self.assertEqual(sha256(read(exe)), LOCAL_OUTPUT_SHA256)
            with self.assertRaises(SystemExit):  # refused before anything is written
                pc.main(["patch_client.py", exe, mod, "--ownership", "off", "--profile-reload", "off", "--profile", "lan"])
            self.assertEqual(sha256(read(exe)), LOCAL_OUTPUT_SHA256)


class RefusalWithoutExeTest(unittest.TestCase):
    def test_main_refuses_pristine_extractions(self):
        for path in [os.path.join("client", "ia_Dawngate", "Dawngate", "game", "Dawngate.exe"),
                     "D:/x/client/ia_dawngate_1-0-2/Dawngate.exe"]:
            with self.assertRaises(SystemExit) as cm:
                pc.main(["patch_client.py", path, "nonexistent.bin"])
            self.assertIn("pristine", str(cm.exception.code))


class EgressAllowHostTest(unittest.TestCase):
    def test_only_our_own_network_can_be_allowed(self):
        for ok in ["192.168.1.20", "10.0.0.2", "172.16.5.4", "169.254.10.1", "100.64.0.7",
                   "8.8.8.8"]:  # a public server is allowed too (at the operator's own risk)
            self.assertEqual(egress_report.lan_host(ok), ok)
        for bad in ["127.0.0.1", "0.0.0.0", "224.0.0.251", "255.255.255.255",
                    "gosredirector.ea.com", "192.168.1"]:
            with self.assertRaises(Exception, msg=bad):
                egress_report.lan_host(bad)

    def test_allowed_lan_machine_is_not_flagged(self):
        dg = {3659, 57955}
        r = egress_report.outbound_reasons
        self.assertEqual(r("192.168.1.20", "", {57955}, dg), ["Dawngate.exe port [57955]"])
        self.assertEqual(r("192.168.1.20", "", {57955}, dg, ["192.168.1.20"]), [])
        self.assertEqual(r("192.168.1.21", "", {3659}, dg, ["192.168.1.20"]), ["Dawngate.exe port [3659]"])
        self.assertEqual(r("192.168.1.21", "", {51000}, dg, ["192.168.1.20"]), [])  # not the game
        # the EA rules apply to every address, allowed or not
        self.assertEqual(r("159.153.51.18", "", {3659}, dg, ["159.153.51.18"]), ["EA address range"])
        self.assertEqual(r("192.168.1.20", "gosredirector.ea.com", {3659}, dg, ["192.168.1.20"]),
                         ["EA-related name"])

    def test_own_server_name_can_be_allowed(self):
        # VPSLIVE: our public server's name holds the word "dawngate"; only that exact name is exempt from the name rule
        self.assertEqual(egress_report.allowed_name("Dawngate.Example.org."), "dawngate.example.org")
        for bad in ["dawngate.com", "www.dawngate.com", "gosredirector.ea.com", "x.easports.com", "play.waystone.net",
                    "example.org", "dawngate", "bad_name.example.org", "127.0.0.1"]:
            with self.assertRaises(Exception, msg=bad):
                egress_report.allowed_name(bad)
        own = ["dawngate.example.org"]
        self.assertFalse(egress_report.name_flagged("dawngate.example.org", own))
        self.assertTrue(egress_report.name_flagged("dawngate.example.org"))
        self.assertTrue(egress_report.name_flagged("www.dawngate.example.org", own))  # exact names only
        self.assertTrue(egress_report.name_flagged("gosredirector.ea.com", own))
        self.assertFalse(egress_report.name_flagged("example.org", own))
        r = egress_report.outbound_reasons
        self.assertEqual(r("203.0.113.5", "dawngate.example.org", {51000}, {3659}, [], own), [])
        self.assertEqual(r("203.0.113.5", "dawngate.example.org", {51000}, {3659}), ["EA-related name"])
        # the game's own ports to that address still need --allow-host
        self.assertEqual(r("203.0.113.5", "dawngate.example.org", {3659}, {3659}, [], own), ["Dawngate.exe port [3659]"])

    def test_ports_per_protocol(self):
        # C1b (c1b_run7): the game's UDP port number on 127.0.0.1 doesn't make another program's TCP flow its own
        with tempfile.TemporaryDirectory() as d:
            mon = os.path.join(d, "monitor.log")
            with open(mon, "w", encoding="utf-8") as f:
                f.write("14:27:25.794 t=12s UDP bound 127.0.0.1:60576\n"
                        "14:27:26.000 t=13s TCP 127.0.0.1:60577 -> 127.0.0.1:10041\n")
            by = egress_report.dawngate_ports_by_proto(mon)
            self.assertEqual(by, {"TCP": {60577}, "UDP": {60576}})
            self.assertEqual(egress_report.dawngate_ports(mon), {60576, 60577})

    def test_cut_short_capture_is_read(self):
        # P1: play mode stops dumpcap at the end, which can cut the last packet; tshark 4.6.8 then exits 14
        r = egress_report.tshark_result
        self.assertEqual(r(0, ""), (True, ""))
        ok, note = r(14, 'tshark: The file "x.pcapng" appears to have been cut short in the middle of a packet.\n')
        self.assertTrue(ok)
        self.assertIn("cut short", note)
        self.assertEqual(r(2, 'tshark: The file "x.pcapng" doesn\'t exist.'), (False, ""))


if __name__ == "__main__":
    args = sys.argv[1:]
    explicit = None
    if "--exe" in args:
        i = args.index("--exe")
        explicit = args[i + 1]
        del args[i:i + 2]
    EXE = find_exe(explicit)
    print(f"exe: {EXE or 'none (patcher tests skipped)'}")
    unittest.main(argv=[sys.argv[0]] + args)
