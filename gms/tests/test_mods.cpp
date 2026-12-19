// gms/core/mods (MOD5b): the manifest, the names and keys, the schedule, the bots' order, rankgate's byte test.
#include <array>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <map>
#include <string>
#include <vector>

#include "core/mods/mods.h"
#include "tests/check.h"

using namespace gms::mods;

namespace {

std::string Replace(std::string s, const std::string& from, const std::string& to, bool all = false) {
  std::size_t pos = 0;
  while ((pos = s.find(from, pos)) != std::string::npos) {
    s.replace(pos, from.size(), to);
    pos += to.size();
    if (!all) break;
  }
  return s;
}

std::string Repeat(const std::string& s, int n) {
  std::string out;
  for (int i = 0; i < n; ++i) out += s;
  return out;
}

Levelling TmRanks() {  // server/testdata/modrules/hostmod.json's tm_ranks block
  Levelling l;
  l.maxAbilityRank = 6;
  l.maxUltimateRank = 4;
  l.abilityRankFrequency = 0x00020002;
  l.ultimateRankFrequency = 0x00010005;
  l.abilityCaps = {2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6};
  l.ultimateCaps = {0, 0, 0, 0, 1, 1, 1, 1, 1, 2, 2, 2, 2, 2, 3, 3, 3, 3, 3, 4};
  l.points = {0, 1, 1, 1, 0, 1, 1, 1, 1, 0, 1, 1, 1, 1, 0, 1, 1, 1, 1, 0};
  l.startQ = l.startW = l.startE = 1;
  l.ultimateLevels = {5, 10, 15, 20};
  return l;
}

}  // namespace

// modc's TestManifestStrict, case for case (server/internal/setup/modc/installed_test.go)
GMS_TEST(ModsManifestStrict) {
  const std::string v = Repeat("ab", 32);
  const std::string good = "# c\nformat 1\nmod tm_a " + v + " 1 A b\nlevel SM_Map_v5 SM_Map_v5_mod_tm_a 3269775439 mod\n" +
                           "level MM_Map_v3 - - -\nnoun alpha alpha_mod_tm_a " + v +
                           "\nfile game/Data/DG_Mod_tm_a-lua.package " + v + "\nend\n";
  CHECK(KeyOf("SM_Map_v5_mod_tm_a.Level") == 3269775439u);
  std::vector<Installed> mods;
  std::string err;
  CHECK(ParseManifest(good, &mods, &err));
  CHECK(err.empty());
  CHECK(mods.size() == 1);
  CHECK(mods[0].id == "tm_a" && mods[0].version == v && mods[0].rankGate && mods[0].title == "A b");
  CHECK(mods[0].levels.size() == 2 && mods[0].levels[0].variant == "SM_Map_v5_mod_tm_a" &&
        mods[0].levels[0].levelId == 3269775439u && mods[0].levels[1].variant.empty());
  CHECK(mods[0].nouns.size() == 1 && mods[0].nouns[0].scope == v);
  CHECK(mods[0].files.size() == 1);
  const std::string body = good.substr(std::strlen("# c\nformat 1\n"));
  const std::map<std::string, std::string> bad = {
      {"no line end", good.substr(0, good.size() - 1)},
      {"CRLF", Replace(good, "\n", "\r\n", true)},
      {"no format", "mod tm_a " + v + " 1 A\nend\n"},
      {"format 2", "format 2\n"},
      {"no end", good.substr(0, good.size() - 4)},
      {"bad id", Replace(good, "mod tm_a ", "mod Tm-a ")},
      {"bad version", Replace(good, "mod tm_a " + v, "mod tm_a abc")},
      {"rankgate 2", Replace(good, " 1 A b", " 2 A b")},
      {"no title", Replace(good, " 1 A b\n", " 1\n")},
      {"another variant", Replace(good, "SM_Map_v5_mod_tm_a 3269775439", "SM_Map_v5_mod_tm_b 3269775439")},
      {"another LevelId", Replace(good, "3269775439", "3269775438")},
      {"half a none", Replace(good, "level MM_Map_v3 - - -", "level MM_Map_v3 - - mod")},
      {"a bad scope", Replace(good, "3269775439 mod", "3269775439 all")},
      {"another noun", Replace(good, "noun alpha alpha_mod_tm_a", "noun alpha beta_mod_tm_a")},
      {"a file elsewhere", Replace(good, "game/Data/DG_Mod_tm_a-lua.package", "game/Data/AssetData.snap")},
      {"another mod's file", Replace(good, "DG_Mod_tm_a-lua", "DG_Mod_tm_b")},
      {"two spaces", Replace(good, "noun alpha", "noun  alpha")},
      {"a tab", Replace(good, "noun alpha", "noun\talpha")},
      {"twice", good + body},
      {"out of order", Replace(good, "tm_a", "tm_b", true) + body},
      {"a line outside", Replace(good, "format 1\n", "format 1\nnoun a a_mod_x mod\n")},
      {"an unknown line", Replace(good, "end\n", "skin x\nend\n")},
  };
  CHECK(bad.size() == 22);
  for (const auto& kv : bad) {
    std::vector<Installed> m;
    std::string e;
    const bool ok = ParseManifest(kv.second, &m, &e);
    if (ok) std::printf("    read: %s\n", kv.first.c_str());
    CHECK(!ok);
    CHECK(!e.empty());
  }
  // a title of 24 characters (multi-byte counted once) reads, 25 don't; a space at either end doesn't
  CHECK(ParseManifest(Replace(good, " 1 A b\n", " 1 " + Repeat("\xC3\xA9", 24) + "\n"), &mods, &err));
  CHECK(!ParseManifest(Replace(good, " 1 A b\n", " 1 " + Repeat("x", 25) + "\n"), &mods, &err));
  CHECK(!ParseManifest(Replace(good, " 1 A b\n", " 1 A b \n"), &mods, &err));
  CHECK(!ParseManifest(Replace(good, " A b", " A \xC3"), &mods, &err));  // not UTF-8
  // two mods in id order
  CHECK(ParseManifest(good + "mod tm_b " + v + " 0 B\nnoun alpha alpha_mod_tm_b mod\nend\n", &mods, &err));
  CHECK(mods.size() == 2 && FindMod(mods, "tm_b") && !FindMod(mods, "tm_c"));
}

GMS_TEST(ModsNames) {
  Installed m;
  m.id = "tm_ranks";
  m.levels.push_back(LevelLine{"SM_Map_v5", "SM_Map_v5_mod_tm_ranks", KeyOf("SM_Map_v5_mod_tm_ranks.Level"), "mod"});
  m.levels.push_back(LevelLine{"MM_Map_v3", "", 0, ""});
  m.nouns.push_back(NounLine{"alpha", "alpha_mod_tm_ranks", "mod"});
  m.nouns.push_back(NounLine{"Doll", "Doll_mod_tm_ranks", "mod"});
  CHECK(LevelVariantOf(m, "SM_Map_v5.Level") == "SM_Map_v5_mod_tm_ranks");
  CHECK(LevelVariantOf(m, "sm_map_v5") == "SM_Map_v5_mod_tm_ranks");
  CHECK(LevelVariantOf(m, "MM_Map_v3").empty());
  CHECK(NounVariantOf(m, "alpha.Noun") == "alpha_mod_tm_ranks");
  CHECK(NounVariantOf(m, "ALPHA") == "alpha_mod_tm_ranks");
  CHECK(NounVariantOf(m, "golem").empty());
  CHECK(NounBaseOf(m, "alpha_mod_tm_ranks.Noun") == "alpha");
  CHECK(NounBaseOf(m, "alpha").empty());
  // what the host deploys and the skin filter pairs: a Noun's variant, a ghost's (Doll's R by the target's name)
  CHECK(DeployVariantOf(m, "alpha.Noun") == "alpha_mod_tm_ranks");
  CHECK(DeployVariantOf(m, "Doll_DollGhost.Noun") == "Doll_mod_tm_ranks_DollGhost");
  CHECK(DeployVariantOf(m, "alpha_DollGhost.Noun") == "alpha_mod_tm_ranks_DollGhost");
  CHECK(DeployVariantOf(m, "golem_DollGhost.Noun").empty());
  CHECK(DeployVariantOf(m, "_DollGhost.Noun").empty());
  CHECK(DeployVariantOf(m, "golem.Noun").empty());
  CHECK(VariantName("alpha", "tm_ranks") == "alpha_mod_tm_ranks");
}

// R4's kinds: a Noun name, a ghost, a PlayerClass/BotClass name, a script name, a typed name; another id and no mod
GMS_TEST(ModsBaseName) {
  CHECK(BaseName("alpha_mod_tm_ranks.Noun", "tm_ranks") == "alpha.Noun");
  CHECK(BaseName("golem_mod_tm_ranks", "tm_ranks") == "golem");
  CHECK(BaseName("Doll_mod_tm_ranks_DollGhost.Noun", "tm_ranks") == "Doll_DollGhost.Noun");
  CHECK(BaseName("PC_Warden_mod_tm_ranks", "tm_ranks") == "PC_Warden");
  CHECK(BaseName("ability_Alpha_Q_SoulTear_MOD_TM_RANKS", "tm_ranks") == "ability_Alpha_Q_SoulTear");
  CHECK(BaseName("modifier_Desecrator_E_Root_mod_tm_ranks", "tm_ranks") == "modifier_Desecrator_E_Root");
  CHECK(BaseName("alpha_mod_other.Noun", "tm_ranks") == "alpha_mod_other.Noun");
  CHECK(BaseName("_mod_tm_ranks", "tm_ranks") == "_mod_tm_ranks");
  CHECK(BaseName("alpha.Noun", "tm_ranks") == "alpha.Noun");
  CHECK(BaseName("alpha_mod_tm_ranks.Noun", "") == "alpha_mod_tm_ranks.Noun");  // no mod: unchanged
  // a name's remainder against a base (agents.cpp's Desecrator modifiers: "E_Root" after "modifier_Desecrator_")
  CHECK(NameIs("E_Root", "E_Root", "tm_ranks"));
  CHECK(NameIs("E_Root_mod_tm_ranks", "E_Root", "tm_ranks"));
  CHECK(NameIs("E_Root_MOD_TM_RANKS", "E_Root", "tm_ranks"));
  CHECK(!NameIs("E_Root_mod_tm_ranks", "E_Root", ""));  // no mod: only the base's name
  CHECK(NameIs("E_Root", "E_Root", ""));
  CHECK(!NameIs("E_RootX", "E_Root", "tm_ranks"));
  CHECK(!NameIs("E_Root_mod_other", "E_Root", "tm_ranks"));
  CHECK(!NameIs("Q_Knockup", "E_Root", "tm_ranks"));
}

GMS_TEST(ModsKeys) {
  // MODGLUE's keys (the mods notes' *The whole build*: Fenmore's Q and R variants)
  CHECK(KeyOf("ability_Alpha_Q_SoulTear_mod_tm_ranks") == 0xA1D5F247u);
  CHECK(KeyOf("ability_Alpha_R_WolfPack_mod_tm_ranks") == 0xAF807936u);
  KeyMap k;
  CHECK(k.Empty());
  CHECK(k.Base(0x1234u) == 0x1234u && k.Variant(0x1234u) == 0x1234u);  // no mod: every key as it is
  CHECK(k.AddVariant("ability_Alpha_Q_SoulTear_mod_tm_ranks", "tm_ranks"));
  CHECK(!k.AddVariant("ability_Alpha_Q_SoulTear", "tm_ranks"));
  CHECK(k.Size() == 1);
  CHECK(k.Base(0xA1D5F247u) == KeyOf("ability_Alpha_Q_SoulTear"));
  CHECK(k.Variant(KeyOf("ability_Alpha_Q_SoulTear")) == 0xA1D5F247u);
  CHECK(k.Base(KeyOf("ability_Alpha_Q_SoulTear")) == KeyOf("ability_Alpha_Q_SoulTear"));
  // the host's own by-key fixes: Kensu's passive, Sakari's W
  CHECK(k.AddVariant("modifier_Savage_Passive_mod_tm_ranks", "tm_ranks"));
  CHECK(k.Base(KeyOf("modifier_Savage_Passive_mod_tm_ranks")) == 0xB499A7D4u);
}

GMS_TEST(ModsSchedule) {
  const Levelling l = TmRanks();
  CHECK(CheckLevelling(l).empty());
  for (unsigned lv = 1; lv <= 20; ++lv) {
    const LevelPlan p = PlanLevel(l, lv);
    CHECK(static_cast<int>(p.capQwe) == l.abilityCaps[lv - 1]);
    CHECK(static_cast<int>(p.capR) == l.ultimateCaps[lv - 1]);
    CHECK(static_cast<int>(p.ultimateRank) == l.ultimateCaps[lv - 1]);
  }
  // classic's words (5, 2; 3, 5): today's (level + 1) / 2 capped at 5 and (level - 1) / 5
  for (unsigned lv = 1; lv <= 20; ++lv) {
    CHECK(CapQwe(lv, 5, 2) == ((lv + 1) / 2 < 5 ? (lv + 1) / 2 : 5));
    CHECK(CapR(lv, 3, 5) == ((lv - 1) / 5 < 3 ? (lv - 1) / 5 : 3));
  }
  CHECK(CapQwe(5, 6, 0) == 0);
  Levelling b = l;
  b.points.pop_back();
  CHECK(!CheckLevelling(b).empty());
  b = l;
  b.ultimateLevels = {5, 5};
  CHECK(!CheckLevelling(b).empty());
  b = l;
  b.maxAbilityRank = 9;
  CHECK(!CheckLevelling(b).empty());
}

GMS_TEST(ModsPlanRanks) {
  const Levelling l = TmRanks();
  const unsigned none[4] = {0, 0, 0, 0};
  auto w = PlanRanks(l, true, 1, none);
  CHECK(w.size() == 3);
  CHECK(w[0].slot == 3 && w[0].rank == 1 && w[2].slot == 5);
  const unsigned started[4] = {1, 1, 1, 0};
  CHECK(PlanRanks(l, false, 4, started).empty());
  w = PlanRanks(l, false, 5, started);
  CHECK(w.size() == 1 && w[0].slot == 6 && w[0].rank == 1);
  const unsigned r1[4] = {2, 1, 1, 1};
  w = PlanRanks(l, false, 20, r1);  // a jump of several levels: the rank of the level reached, never down
  CHECK(w.size() == 1 && w[0].rank == 4);
  const unsigned r4[4] = {6, 6, 6, 4};
  CHECK(PlanRanks(l, true, 12, r4).empty());
}

GMS_TEST(ModsBotOrder) {
  std::vector<unsigned> pts(21, 1);  // Level[0..20]: a point at every level but 1, 5, 10, 15, 20
  pts[0] = pts[1] = pts[5] = pts[10] = pts[15] = pts[20] = 0;
  CHECK(PointIndex(pts, 1) == -1);
  CHECK(PointIndex(pts, 2) == 0);
  CHECK(PointIndex(pts, 20) == 14);
  CHECK((WithoutUltimate({3, 5, 4, 6, 3, 6}) == std::vector<int>{3, 5, 4, 3}));
  const unsigned r[3] = {3, 2, 2};
  CHECK(BotSlot({3, 4, 5}, 0, r, 4) == 3);
  CHECK(BotSlot({3, 4, 5}, 0, r, 3) == 4);  // Q at the cap: the lowest-ranked allowed, W before E
  CHECK(BotSlot({}, 5, r, 3) == 4);
  const unsigned full[3] = {6, 6, 6};
  CHECK(BotSlot({3}, 0, full, 6) == 0);
  // every bot's classic order (re/out/assetdata BotClass.json): 6/6/6 at level 20, a slot for every point
  const char* orders[] = {"543556545644436333", "354336353655546444", "545356545644436333", "534556535633346444",
                          "543446434633356555", "534336353655546444", "354336343644456555"};
  for (const char* o : orders) {
    std::vector<int> order;
    for (const char* c = o; *c; ++c) order.push_back(*c - '0');
    const std::vector<int> noR = WithoutUltimate(order);
    unsigned ranks[3] = {1, 1, 1};
    int refused = 0;
    for (unsigned lv = 2; lv <= 20; ++lv) {
      if (!pts[lv]) continue;
      const int s = BotSlot(noR, PointIndex(pts, lv), ranks, CapQwe(lv, 6, 0x20002));
      if (s == 0) {
        ++refused;
        continue;
      }
      ++ranks[s - 3];
    }
    CHECK(refused == 0);
    CHECK(ranks[0] == 6 && ranks[1] == 6 && ranks[2] == 6);
  }
}

GMS_TEST(ModsRankGate) {
  std::map<std::uint32_t, std::uint8_t> image;
  auto put = [&](std::uint32_t at, std::initializer_list<int> bytes) {
    for (int b : bytes) image[at++] = static_cast<std::uint8_t>(b);
  };
  const ReadImage read = [&](std::uint32_t at, std::uint8_t* out, std::size_t n) {
    for (std::size_t i = 0; i < n; ++i) {
      const auto it = image.find(at + static_cast<std::uint32_t>(i));
      if (it == image.end()) return false;
      out[i] = it->second;
    }
    return true;
  };
  put(0x0091378F, {0x33, 0xD2, 0x8D, 0x43, 0x01, 0xF7, 0x71, 0x10});
  put(0x00913723, {0x33, 0xD2, 0x8D, 0x43, 0xFF, 0xF7, 0x71, 0x14});
  CHECK(CheckRankGate(read) == RankGate::kShipped);  // no .dgx mapped at all
  put(0x0091378F, {0xE9, 0x2C, 0x18, 0x37, 0x01, 0x90, 0x90, 0x90});
  CHECK(CheckRankGate(read) == RankGate::kNeither);  // one site patched
  put(0x00913723, {0xE9, 0x58, 0x18, 0x37, 0x01, 0x90, 0x90, 0x90});
  CHECK(CheckRankGate(read) == RankGate::kNeither);  // both sites, no pieces
  put(0x01C84FC0, {0x0F, 0xB7, 0x41, 0x12, 0x8D, 0x44, 0x03, 0x01, 0x0F, 0xB7, 0x49,
                   0x10, 0x31, 0xD2, 0xF7, 0xF1, 0xE9, 0xC2, 0xE7, 0xC8, 0xFE});
  put(0x01C84F80, {0x0F, 0xB7, 0x41, 0x16, 0x85, 0xC0, 0x75, 0x0D, 0x33, 0xD2, 0x8D, 0x43, 0xFF, 0xF7, 0x71, 0x14,
                   0xE9, 0x96, 0xE7, 0xC8, 0xFE, 0x8D, 0x44, 0x03, 0xFF, 0x0F, 0xB7, 0x49, 0x14, 0x33, 0xD2, 0xF7,
                   0xF1, 0x03, 0xC7, 0x3B, 0xF0, 0x72, 0x02, 0x8B, 0xF0, 0xE9, 0xFB, 0xE7, 0xC8, 0xFE});
  CHECK(CheckRankGate(read) == RankGate::kPatched);
  image[0x01C84F80 + 45] = 0xFF;  // one byte of a piece changed
  CHECK(CheckRankGate(read) == RankGate::kNeither);
  CHECK(std::string(RankGateName(RankGate::kPatched)) == "on");
}

// a real copy's manifest (DG_MODS_MANIFEST=<copy>\game\DG_Mods.txt, e.g. lane d's after the live test's setup;
// skipped without it): it reads, every Noun line's variant is <base>_mod_<id>, and DeployVariantOf finds Fenmore's
GMS_TEST(ModsManifestOfCopy) {
  const char* path = std::getenv("DG_MODS_MANIFEST");
  if (!path || !*path) return;
  std::FILE* f = std::fopen(path, "rb");
  CHECK(f != nullptr);
  if (!f) return;
  std::string text;
  char buf[4096];
  for (std::size_t n; (n = std::fread(buf, 1, sizeof buf, f)) > 0;) text.append(buf, n);
  std::fclose(f);
  std::vector<Installed> mods;
  std::string err;
  CHECK(ParseManifest(text, &mods, &err));
  if (!err.empty()) std::printf("    %s\n", err.c_str());
  for (const Installed& m : mods) {
    std::printf("    %s %.16s: %zu level line(s), %zu noun(s), %zu file(s)\n", m.id.c_str(), m.version.c_str(),
                m.levels.size(), m.nouns.size(), m.files.size());
    for (const NounLine& n : m.nouns) CHECK(n.variant == VariantName(n.base, m.id));
    if (m.id == "tm_ranks") {
      CHECK(DeployVariantOf(m, "alpha.Noun") == "alpha_mod_tm_ranks");
      CHECK(DeployVariantOf(m, "Doll_DollGhost.Noun") == "Doll_mod_tm_ranks_DollGhost");
      CHECK(LevelVariantOf(m, "SM_Map_v5.Level") == "SM_Map_v5_mod_tm_ranks");
    }
  }
}

// ---- MODFIX2 ------------------------------------------------------------------------------------------------------

namespace {

// a block modc writes for a mod whose R ranks by points (no ultimateLevels): kR 0, so R's cap is 4 from level 19 on
Levelling ByPoints() {
  Levelling l;
  l.maxAbilityRank = 5;
  l.maxUltimateRank = 4;
  l.abilityRankFrequency = 2;   // k 1, every 2: classic's Q/W/E gate
  l.ultimateRankFrequency = 5;  // kR 0, every 5
  for (unsigned lv = 1; lv <= 20; ++lv) {
    l.abilityCaps.push_back(static_cast<int>((lv + 1) / 2 < 5 ? (lv + 1) / 2 : 5));
    l.ultimateCaps.push_back(lv >= 19 ? 4 : static_cast<int>((lv - 1) / 5));
    l.points.push_back(1);
  }
  return l;
}

// createGame.mod.levelling's shape as the control channel decodes it (int64 numbers and lists)
struct Wire {
  std::int64_t maxAbilityRank = 6, maxUltimateRank = 4, abilityRankFrequency = 0x20002, ultimateRankFrequency = 0x10005;
  std::vector<std::int64_t> abilityCaps, ultimateCaps, points, ultimateLevels;
  std::int64_t startQ = 1, startW = 1, startE = 1, startR = 0;
};
Wire TmRanksWire() {
  const Levelling l = TmRanks();
  Wire w;
  for (int v : l.abilityCaps) w.abilityCaps.push_back(v);
  for (int v : l.ultimateCaps) w.ultimateCaps.push_back(v);
  for (int v : l.points) w.points.push_back(v);
  for (int v : l.ultimateLevels) w.ultimateLevels.push_back(v);
  return w;
}

}  // namespace

// R1: every block the engine can't play is refused; the valid ones (tm_ranks, the private mod's shape, a mod whose R
// ranks by points) still pass
GMS_TEST(ModsLevellingRefusals) {
  CHECK_EQ(CheckLevelling(TmRanks()), std::string());
  CHECK_EQ(CheckLevelling(ByPoints()), std::string());
  // the reviewer's case (MODFIX2 F1): maxima 3/3, Q starts at 5, R at 2 with three levels; tables of 20
  Levelling r = TmRanks();
  r.maxAbilityRank = 3;
  r.maxUltimateRank = 3;
  r.startQ = 5;
  r.startR = 2;
  r.ultimateLevels = {6, 11, 16};
  CHECK(!CheckLevelling(r).empty());
  CHECK_EQ(CheckLevelling(r), std::string("a Q/W/E start rank above maxAbilityRank"));
  r.startQ = 1;  // then R: 2 + 3 levels above 3
  CHECK_EQ(CheckLevelling(r), std::string("R's start rank plus the ultimate's levels above maxUltimateRank"));
  Levelling b = TmRanks();
  b.startR = 5;
  CHECK_EQ(CheckLevelling(b), std::string("R's start rank above maxUltimateRank"));
  b = TmRanks();
  b.startW = 7;
  CHECK_EQ(CheckLevelling(b), std::string("a Q/W/E start rank above maxAbilityRank"));
  b = TmRanks();
  b.startE = 3;  // within 6, above level 1's cap 2
  CHECK_EQ(CheckLevelling(b), std::string("a Q/W/E start rank above the level-1 cap"));
  b = TmRanks();
  b.abilityCaps[7] = 6;  // the frequency word gives 5 at level 8
  CHECK_EQ(CheckLevelling(b), std::string("abilityCaps differ from abilityRankFrequency's cap at level 8"));
  b = TmRanks();
  b.ultimateCaps[19] = 3;
  CHECK_EQ(CheckLevelling(b), std::string("ultimateCaps differ from ultimateRankFrequency's cap at level 20"));
  b = TmRanks();
  b.ultimateLevels = {4, 10, 15, 20};  // R 1 at level 4, where the cap is 0
  CHECK_EQ(CheckLevelling(b),
           std::string("the ultimate's planned rank above its cap at level 4 (the game would refuse it)"));
  b = ByPoints();
  b.startR = 1;  // R by points from rank 1: the game's cap is 0 until level 6
  CHECK_EQ(CheckLevelling(b),
           std::string("the ultimate's planned rank above its cap at level 1 (the game would refuse it)"));
  b = TmRanks();
  b.ultimateLevels = {5, 10, 15, 20, 20};
  CHECK(!CheckLevelling(b).empty());
  b = TmRanks();
  b.ultimateCaps.push_back(4);  // table lengths exact
  CHECK(!CheckLevelling(b).empty());
  // R's cap with kR 0 (the shipped instructions): the maximum from level 19 on
  CHECK(CapR(18, 4, 5) == 3 && CapR(19, 4, 5) == 4 && CapR(20, 4, 5) == 4);
  CHECK(CapR(19, 4, 0x10005) == 3);  // kR > 0: the formula
}

// R1: the narrowing casts come after the range checks (a local struct of the wire's shape; dg_control_tests
// TestHostModLevellingWire runs the control channel's own)
GMS_TEST(ModsLevellingWire) {
  Levelling l;
  CHECK_EQ(LevellingFromWire(TmRanksWire(), &l), std::string());
  CHECK(l.maxAbilityRank == 6 && l.abilityCaps.size() == 20 && l.ultimateLevels.size() == 4 && l.startQ == 1);
  Wire w = TmRanksWire();
  w.maxAbilityRank = (std::int64_t{1} << 32) + 1;  // static_cast<int> gave 1
  Levelling none;
  CHECK_EQ(LevellingFromWire(w, &none), std::string("maxAbilityRank outside 1-8"));
  CHECK(none.abilityCaps.empty());
  w = TmRanksWire();
  w.maxUltimateRank = (std::int64_t{1} << 32) + 4;
  CHECK_EQ(LevellingFromWire(w, &none), std::string("maxUltimateRank outside 1-8"));
  w = TmRanksWire();
  w.ultimateRankFrequency = (std::int64_t{1} << 32) + 0x10005;
  CHECK_EQ(LevellingFromWire(w, &none), std::string("ultimateRankFrequency outside 32 bits"));
  w = TmRanksWire();
  w.ultimateCaps[4] = -1;
  CHECK_EQ(LevellingFromWire(w, &none), std::string("a cap outside 0-8"));
  w = TmRanksWire();
  w.startR = (std::int64_t{1} << 32);  // the cast made it 0
  CHECK_EQ(LevellingFromWire(w, &none), std::string("a start rank outside 0-8"));
  w = TmRanksWire();
  w.ultimateLevels = {5, 10, 15, 20, 21, 22, 23, 24, 25};
  CHECK_EQ(LevellingFromWire(w, &none), std::string("more than 8 ultimate levels"));
  w = TmRanksWire();
  w.abilityCaps.resize(1000, 6);
  CHECK_EQ(LevellingFromWire(w, &none), std::string("abilityCaps, ultimateCaps and points need 20 entries each"));
}

// R1: the host's own rank writes never go above the mod's maximum or 8, whatever the block (unchecked) says
GMS_TEST(ModsRankCap) {
  Levelling l = TmRanks();
  l.maxAbilityRank = 3;
  l.startQ = 5;
  l.startW = 12;
  l.maxUltimateRank = 3;
  l.startR = 2;
  l.ultimateLevels = {6, 11, 16};
  const unsigned none[4] = {0, 0, 0, 0};
  const auto w = PlanRanks(l, true, 20, none);
  CHECK(w.size() == 4);
  for (const RankWrite& x : w) CHECK(x.rank <= 3);
  CHECK(w[0].slot == 3 && w[0].rank == 3 && w[1].rank == 3 && w[2].rank == 1 && w[3].slot == 6 && w[3].rank == 3);
  l.maxAbilityRank = l.maxUltimateRank = 40;  // a maximum beyond the engine's arrays
  l.startQ = 30;
  l.startR = 30;
  for (const RankWrite& x : PlanRanks(l, true, 20, none)) CHECK(x.rank <= static_cast<unsigned>(kMaxRank));
  const unsigned full[4] = {1, 1, 1, 3};
  l.maxUltimateRank = 3;
  CHECK(PlanRanks(l, false, 20, full).empty());  // R at its maximum: nothing more planned
  CHECK(RankTop(0) == 0 && RankTop(-5) == 0 && RankTop(6) == 6 && RankTop(9) == 8);
  // valid blocks plan as before
  const unsigned started[4] = {1, 1, 1, 0};
  const auto t = PlanRanks(TmRanks(), false, 20, started);
  CHECK(t.size() == 1 && t[0].slot == 6 && t[0].rank == 4);
}

// R1: a refused R is tried once per level, not every tick
GMS_TEST(ModsUltimateRetry) {
  UltimateRetry r;
  CHECK(r.ShouldTry(3, 11));
  r.Refused(3, 11);
  CHECK(!r.ShouldTry(3, 11));  // the same level: the next ticks don't try again
  CHECK(r.ShouldTry(3, 12));   // the next level does
  CHECK(r.ShouldTry(4, 11));   // per player
  r.Refused(3, 12);
  CHECK(!r.ShouldTry(3, 12) && r.ShouldTry(3, 11));
  CHECK(r.ShouldTry(99, 1));  // out of range: no state, always tried
  r.Refused(99, 1);
}

// R2: one skillOrder entry read by several bots on one BotClass
GMS_TEST(ModsSharedBotSlot) {
  // one reader: exactly BotSlot, for every rank triple 0-6, cap 0-7 and order entry
  for (int e = 0; e <= 6; ++e)
    for (unsigned cap = 0; cap <= 7; ++cap)
      for (unsigned q = 0; q <= 6; ++q)
        for (unsigned w = 0; w <= 6; ++w)
          for (unsigned x = 0; x <= 6; ++x) {
            const std::vector<int> order = {e};
            const unsigned r[3] = {q, w, x};
            bool all = false;
            const int s = SharedBotSlot(order, 0, {{q, w, x}}, cap, &all);
            if (s != BotSlot(order, 0, r, cap) || !all) {
              CHECK(false);
              return;
            }
          }
  // two readers: bot A (Q 3, W 2, E 2) and bot B (Q 2, W 3, E 3) at the same next level, cap 3, the order says Q
  const std::vector<int> order = {3};
  const unsigned a[3] = {3, 2, 2}, bb[3] = {2, 3, 3};
  CHECK(BotSlot(order, 0, a, 3) == 4);   // A alone: W
  CHECK(BotSlot(order, 0, bb, 3) == 3);  // B alone: Q, at A's cap: the entry B writes last breaks A's level-up
  bool all = false;
  int s = SharedBotSlot(order, 0, {{3, 2, 2}, {2, 3, 3}}, 3, &all);
  CHECK(s == 4 && !all);  // no slot is below 3 for both (A: W, E; B: Q): A's own, W
  // with cap 4 every slot is open to both: the order's Q
  s = SharedBotSlot(order, 0, {{3, 2, 2}, {2, 3, 3}}, 4, &all);
  CHECK(s == 3 && all);
  // A (Q 3, W 2, E 1), B (Q 2, W 3, E 1), cap 3, the order says Q: Q is at A's cap, W at B's: E for both
  s = SharedBotSlot(order, 0, {{3, 2, 1}, {2, 3, 1}}, 3, &all);
  CHECK(s == 5 && all);
  const unsigned b2[3] = {2, 3, 1};
  CHECK(BotSlot(order, 0, b2, 3) == 3);  // B alone would write Q, at A's cap
  // no common slot: the first reader's BotSlot, *forAll false
  s = SharedBotSlot({4}, 0, {{3, 2, 3}, {2, 3, 3}}, 3, &all);
  CHECK(s == 4 && !all);
  // three readers, ties by the summed ranks, Q before W before E
  s = SharedBotSlot({}, 5, {{1, 1, 2}, {1, 1, 1}, {1, 2, 1}}, 4, &all);
  CHECK(s == 3 && all);
}

// R2: two bots on one BotClass levelling through one skillOrder array, as the engine does it: each server tick the
// host's pass (a point the game left: spent by BotSlot; else the entry of the next point for every bot that reads it,
// checked against its content; then the shared entries once more), between two passes the game's level-ups, each
// reading the shared entry (a slot at its cap: LabsPlayer.cpp 1054, the point left). `diverged`: bot 1 spent its
// level-2 point on W, bot 0 on Q; `lag`: bot 1 levels that many ticks after bot 0 (0: the same tick).
namespace {
struct SimResult {
  int refusals = 0;
  unsigned total[2] = {0, 0};
};
SimResult SimSharedOrder(bool diverged, int lag) {
  std::vector<unsigned> pts(21, 1);
  pts[0] = pts[1] = pts[5] = pts[10] = pts[15] = pts[20] = 0;
  std::vector<int> order;
  for (const char* c = "543556545644436333"; *c; ++c) order.push_back(*c - '0');
  const std::vector<int> noR = WithoutUltimate(order);
  std::vector<int> array = order;  // the shared skillOrder in the engine's memory
  unsigned ranks[2][3] = {{2, 1, 1}, {2, 1, 1}}, level[2] = {2, 2}, held[2] = {0, 0};
  if (diverged) ranks[1][0] = 1, ranks[1][1] = 2;
  SimResult r;
  const auto cap = [](unsigned lv) { return CapQwe(lv, 6, 0x20002); };
  const auto entry = [&](int b) {
    const unsigned next = level[b] + 1;
    if (next > 20 || !pts[next]) return;
    const int idx = PointIndex(pts, next);
    std::vector<std::array<unsigned, 3>> readers;
    for (int o = 0; o < 2; ++o) {
      const unsigned on = level[o] + 1;
      if (on <= 20 && pts[on] && PointIndex(pts, on) == idx) readers.push_back({ranks[o][0], ranks[o][1], ranks[o][2]});
    }
    bool all = false;
    const int s = SharedBotSlot(noR, idx, readers, cap(next), &all);
    if (s && array[static_cast<std::size_t>(idx)] != s) array[static_cast<std::size_t>(idx)] = s;
  };
  for (int tick = 0; tick < 60; ++tick) {
    for (int b = 0; b < 2; ++b) {
      if (held[b]) {
        const int s = BotSlot(noR, PointIndex(pts, level[b]), ranks[b], cap(level[b]));
        if (s) ++ranks[b][s - 3], --held[b];
        continue;
      }
      entry(b);
    }
    for (int b = 0; b < 2; ++b) entry(b);  // the shared entries once more
    for (int b = 0; b < 2; ++b) {
      if (level[b] >= 20 || (tick - (b ? lag : 0)) < 0 || (tick - (b ? lag : 0)) % 2) continue;  // a level every 2 ticks
      const unsigned next = ++level[b];
      if (!pts[next]) continue;
      const int s = array[static_cast<std::size_t>(PointIndex(pts, next))];
      if (s < 3 || s > 5 || ranks[b][s - 3] >= cap(next)) {
        ++r.refusals;
        ++held[b];
        continue;
      }
      ++ranks[b][s - 3];
    }
  }
  for (int b = 0; b < 2; ++b) r.total[b] = ranks[b][0] + ranks[b][1] + ranks[b][2];
  return r;
}
}  // namespace

GMS_TEST(ModsSharedBotOrderSim) {
  // the same ranks, levelling in the same tick: one slot serves both, never a refusal
  SimResult r = SimSharedOrder(false, 0);
  CHECK(r.refusals == 0 && r.total[0] == 18 && r.total[1] == 18);
  // ranks that differ, levelling in different ticks (any lag): each reads an entry chosen with its own ranks
  for (int lag = 1; lag <= 5; ++lag) {
    r = SimSharedOrder(true, lag);
    CHECK(r.refusals == 0 && r.total[0] == 18 && r.total[1] == 18);
  }
  // the one case no entry can serve: ranks that differ, both reading the same entry in the same tick with no slot
  // below cap for both (here at level 19): one refusal, logged by the host, and the point spent at the next pass
  r = SimSharedOrder(true, 0);
  CHECK(r.refusals == 1 && r.total[0] == 18 && r.total[1] == 18);
}

// R3: one match per process; a second Start is refused, classic or mod
GMS_TEST(ModsOneMatch) {
  OneMatch a;
  CHECK(a.Begin("tm_ranks").empty());
  CHECK(a.Starts() == 1);
  const std::string classic = a.Begin("");
  CHECK(!classic.empty());
  CHECK(classic.find("already started a game with mod tm_ranks") != std::string::npos);
  CHECK(classic.find("this classic game is refused") != std::string::npos);
  CHECK(!a.Begin("tm_ranks").empty());  // the same mod again too
  OneMatch b;
  CHECK(b.Begin("").empty());  // a classic first match: as before
  const std::string mod = b.Begin("tm_rules");
  CHECK(mod.find("already started a classic game") != std::string::npos &&
        mod.find("game with mod tm_rules is refused") != std::string::npos);
  OneMatch c;
  c.Begin(std::string(5000, 'x'));
  CHECK(c.Begin("").size() < 200);  // a long id stays short in the text
}

// R4: createGame's strings in the host's texts and buffers
GMS_TEST(ModsCreateGameStrings) {
  CHECK_EQ(Clip("tm_ranks", 32), std::string("tm_ranks"));
  CHECK_EQ(Clip(std::string(40, 'a'), 32), std::string(32, 'a') + "...");
  CHECK_EQ(Clip("", 4), std::string());
  // createGame's level buffer (experiment.cpp g_cfg.level, 96 bytes): 89 characters and ".Level" fit, 90 don't
  CHECK_EQ(VariantLevelName("SM_Map_v5_mod_tm_ranks", 96), std::string("SM_Map_v5_mod_tm_ranks.Level"));
  CHECK_EQ(VariantLevelName(std::string(89, 'a'), 96), std::string(89, 'a') + ".Level");
  CHECK_EQ(VariantLevelName(std::string(90, 'a'), 96), std::string());
  CHECK_EQ(VariantLevelName("", 96), std::string());
  // the manifest allows such a name: a 120-character base and its variant parse, so the host must refuse it there
  const std::string base(84, 'b');
  const std::string variant = VariantName(base, "tm_ranks");
  const std::string manifest = "format 1\nmod tm_ranks " + std::string(64, 'a') + " 1 Test Ranks\nlevel " + base + " " +
                               variant + " " + std::to_string(KeyOf(variant + ".Level")) + " mod\nend\n";
  std::vector<Installed> mods;
  std::string err;
  CHECK(ParseManifest(manifest, &mods, &err));
  CHECK(mods.size() == 1 && LevelVariantOf(mods[0], base) == variant);
  CHECK(variant.size() == 97 && VariantLevelName(variant, 96).empty());
}
