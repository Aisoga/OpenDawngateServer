// MOD5b: the match host plays createGame's mod (mods.h). The rules are engine-free in core/mods (gms_tests Mods*).
#include "mods.h"

#include <windows.h>

#include <array>
#include <cstdio>
#include <cstring>
#include <fstream>
#include <iterator>
#include <map>
#include <sstream>
#include <string>
#include <utility>
#include <vector>

#include "bots.h"
#include "commands.h"
#include "core/mods/economy.h"
#include "core/mods/items.h"
#include "core/mods/mods.h"
#include "core/mods/records.h"
#include "core/protocol/check.h"
#include "core/protocol/messages.h"
#include "economy.h"
#include "game.h"
#include "host/control.h"
#include "log.h"
#include "permanent.h"

using namespace game;
namespace gm = gms::mods;

namespace mods {
namespace {

// ---- the game's state ------------------------------------------------------------------------------------------
bool g_mod = false;               // armed by Start for a game with a mod; nothing below runs without it
std::string g_id, g_title, g_version, g_level;
std::string g_baseLevel;          // createGame's level, before the variant replaced it
gm::Installed g_installed;        // the copy's manifest block of the mod
bool g_levelled = false;          // the mod has a levelling block
gm::Levelling g_lv;
bool g_hasEconomy = false;        // the mod has an economy block (its rules: engine/economy.cpp)
gm::Economy g_economy;
bool g_hasItems = false;          // the mod has an items block (createGame's mod.items)
gm::KeyMap g_keys;                // variant key -> base key (the Nouns, the scripts, the items)

struct Stats {
  unsigned nounsMapped = 0, nounsMissing = 0, startRanks = 0, startFailed = 0, ultByGame = 0, ultRefused = 0;
  unsigned orderWrites = 0, leftoverSpent = 0, skinPairs = 0, outsideFields = 0, spidNames = 0, scriptKeys = 0;
  unsigned itemPairs = 0;
  bool outsideRan = false, outsideOk = false;
} g_st;
bool g_started[16] = {};
int g_nextIdx[16], g_nextSlot[16];
bool g_nextInit = false;
gm::UltimateRetry g_retry;     // R refused at a level: tried again at the next level only (MODFIX2 R1)
gm::OneMatch g_once;           // one match per process, enforced by Start (MODFIX2 R3)
std::uintptr_t g_dataOf[16];   // each bot's BotClass data block, as its last BotTick read it (0: none yet)
bool g_shared[16];             // the bot shares its BotClass data with another bot of the match (MODFIX2 R2)
int g_conflictIdx[16];         // the entry whose "no slot for every reader" line this bot logged last

DWORD SehNote(EXCEPTION_POINTERS* ep, const char* what) {
  Log("EXCEPTION in mods (%s): code %08lX at %08lX", what, ep->ExceptionRecord->ExceptionCode,
      reinterpret_cast<DWORD>(ep->ExceptionRecord->ExceptionAddress));
  return EXCEPTION_EXECUTE_HANDLER;
}

std::string ExeDir() {
  char path[MAX_PATH];
  GetModuleFileNameA(nullptr, path, MAX_PATH);
  if (char* slash = std::strrchr(path, '\\')) *slash = 0;
  return path;
}

// ---- the exe's bytes (rankgate) ----------------------------------------------------------------------------------
bool SehReadImage(std::uint32_t at, std::uint8_t* out, std::size_t n) {
  __try {
    std::memcpy(out, reinterpret_cast<const void*>(static_cast<std::uintptr_t>(at)), n);
    return true;
  } __except (EXCEPTION_EXECUTE_HANDLER) {
    return false;
  }
}

bool ReadImage(std::uint32_t at, std::uint8_t* out, std::size_t n) {
  // only committed, readable pages of this process's image (a .dgx-less exe has no page at 0x01C84000)
  MEMORY_BASIC_INFORMATION mbi;
  if (!VirtualQuery(reinterpret_cast<const void*>(static_cast<std::uintptr_t>(at)), &mbi, sizeof mbi)) return false;
  if (mbi.State != MEM_COMMIT || (mbi.Protect & (PAGE_NOACCESS | PAGE_GUARD))) return false;
  const std::uintptr_t end = reinterpret_cast<std::uintptr_t>(mbi.BaseAddress) + mbi.RegionSize;
  if (static_cast<std::uintptr_t>(at) + n > end) return false;
  return SehReadImage(at, out, n);
}

// ---- assets ------------------------------------------------------------------------------------------------------
const char* SehName(void* asset) {
  __try {
    const char* s = asset ? Field<const char*>(asset, 0) : nullptr;
    return s ? s : "";
  } __except (EXCEPTION_EXECUTE_HANDLER) {
    return "";
  }
}

// The level's ItemSet: its name (empty when it has none) and its items' asset ids. PODs only (SEH).
constexpr int kMaxShop = 512;
struct RawShop {
  const char* set = "";
  int items = 0;
  std::uint32_t id[kMaxShop] = {};
};
bool SehReadShop(void* sim, RawShop* out) {
  __try {
    void* level = Field<void*>(sim, sim::kLevel);
    char* d = level ? Field<char*>(level, asset::kData) : nullptr;
    void* set = d ? Field<void*>(d, level::kActiveItems) : nullptr;
    if (!set) return true;
    out->set = SehName(set);
    char* sd = Field<char*>(set, asset::kData);
    void** arr = sd ? Field<void**>(sd, 0) : nullptr;
    const int n = sd ? Field<int>(sd, 4) : 0;
    for (int i = 0; arr && i < n && out->items < kMaxShop; ++i)
      if (arr[i]) out->id[out->items++] = Field<std::uint32_t>(arr[i], asset::kId);
    return true;
  } __except (EXCEPTION_EXECUTE_HANDLER) {
    return false;
  }
}

// The asset's own file is loaded: a listed asset without it has a default object as its data.
bool SehLoaded(void* a) {
  __try {
    return a && Field<int>(a, asset::kStatus) == asset::kStatusLoaded && Field<void*>(a, asset::kData) != nullptr;
  } __except (EXCEPTION_EXECUTE_HANDLER) {
    return false;
  }
}

// Every asset of the game's catalog (AssetCatalog_FindById 0x008CF2D0's hash table: {key, asset, next} nodes). The game
// loads every asset the catalog lists when it starts (AssetCatalog_Initialize 0x008D5010), so each has its final status.
constexpr std::uintptr_t kCatalogBuckets = 0x28, kCatalogBucketCount = 0x2C;  // of *kAssetGlobals
using AssetFn = void (*)(void* asset, void* ctx);
bool SehEachAsset(AssetFn fn, void* ctx) {
  __try {
    char* g = *reinterpret_cast<char**>(kAssetGlobals);
    if (!g) return false;
    void*** buckets = Field<void***>(g, kCatalogBuckets);
    const unsigned n = Field<unsigned>(g, kCatalogBucketCount);
    if (!buckets || !n) return false;
    for (unsigned i = 0; i < n; ++i)
      for (void** node = buckets[i]; node; node = static_cast<void**>(node[2]))
        if (node[1]) fn(node[1], ctx);
    return true;
  } __except (SehNote(GetExceptionInformation(), "the asset catalog")) {
    return false;
  }
}

// The script keys of a PlayerClass (modc's AbilityMembers; the offsets: LabsPlayer_GetAbilityInSlot 0x00911B80 and
// game.h kPlayerClassEmoteAbility). False when the asset isn't a loaded one.
constexpr std::uintptr_t kScriptKeys[] = {0x1C, 0x54, 0x64, 0x74, 0x84, 0x94, 0xA4,
                                          0xB4, 0xC4, 0xD4, 0xE4, 0xF4, kPlayerClassEmoteAbility};
constexpr int kScriptKeyCount = static_cast<int>(sizeof kScriptKeys / sizeof kScriptKeys[0]);
bool SehScriptKeys(void* playerClass, std::uint32_t* out) {
  __try {
    if (!playerClass || Field<int>(playerClass, asset::kStatus) != asset::kStatusLoaded) return false;
    char* d = Field<char*>(playerClass, asset::kData);
    if (!d) return false;
    for (int i = 0; i < kScriptKeyCount; ++i) out[i] = Field<std::uint32_t>(d, kScriptKeys[i]);
    return true;
  } __except (SehNote(GetExceptionInformation(), "a PlayerClass")) {
    return false;
  }
}

bool SehRegistered(std::uint32_t key) {
  __try {
    return FindStaticAbility(key) != nullptr;
  } __except (SehNote(GetExceptionInformation(), "FindStaticAbility")) {
    return false;
  }
}

void* SehFind(std::uint32_t id) {
  __try {
    return FindAssetById(id);
  } __except (EXCEPTION_EXECUTE_HANDLER) {
    return nullptr;
  }
}

// The variant record name of a Noun's name ("alpha.Noun" -> "alpha_mod_<id>", a ghost "<b>_DollGhost.Noun" ->
// "<b>_mod_<id>_DollGhost"), "" when the mod has none.
std::string VariantNounName(const std::string& name) { return gm::DeployVariantOf(g_installed, name); }

// The variant asset of a Noun asset (logged), else the asset itself.
void* VariantNoun(void* noun, unsigned index, const char* who) {
  if (!noun) return noun;
  const std::string name = SehName(noun);
  if (name.empty()) return noun;
  const std::string base(gm::StripType(name));
  if (!gm::NounBaseOf(g_installed, base).empty()) return noun;  // already the variant
  const std::string variant = VariantNounName(name);
  if (variant.empty()) {
    Log("mods: player %u (%s): %s has no variant in mod %s; it stays", index, who, name.c_str(), g_id.c_str());
    return noun;
  }
  const std::uint32_t id = gms::AssetIdOf(variant + ".Noun");
  void* v = SehFind(id);
  if (!SehLoaded(v)) {  // CheckLevelItems has refused a copy without it: only a Noun asked for before the level
    ++g_st.nounsMissing;
    Log("mods: player %u (%s): the variant %s.Noun of %s is not loaded on this host; the base stays", index, who,
        variant.c_str(), name.c_str());
    return noun;
  }
  ++g_st.nounsMapped;
  Log("mods: player %u (%s): %s -> %s (asset %p, id %08X)", index, who, name.c_str(), SehName(v), v, id);
  return v;
}

bool SehPlayerNoun(void* sim, unsigned index, void** noun) {
  __try {
    void* p = GetPlayerByIndex(sim, index);
    if (!p) return false;
    *noun = Field<void*>(p, player::kNounDef);
    return true;
  } __except (SehNote(GetExceptionInformation(), "player noun")) {
    return false;
  }
}

bool SehSetPlayerNoun(void* sim, unsigned index, void* noun) {
  __try {
    void* p = GetPlayerByIndex(sim, index);
    if (!p) return false;
    Field<void*>(p, player::kNounDef) = noun;
    return true;
  } __except (SehNote(GetExceptionInformation(), "set player noun")) {
    return false;
  }
}

// ---- Lua: the outside references ---------------------------------------------------------------------------------
char g_luaOut[65536];

bool SehRunLua(void* sim, const char* chunk, unsigned size, const char* name, char* out, unsigned cap) {
  __try {
    out[0] = 0;
    void* L = Field<void*>(static_cast<char*>(sim) + sim::kLua, luasim::kLuaState);
    const int top = LuaGetTop(L);
    int rc = LuaLoadBuffer(L, chunk, size, name);
    if (rc == 0) rc = LuaPcall(L, 0, 1, 0);
    const char* s = LuaToString(L, -1, nullptr);
    if (s) {
      unsigned k = 0;
      for (; s[k] && k + 1 < cap; ++k) out[k] = s[k];
      out[k] = 0;
    }
    LuaSetTop(L, top);
    return rc == 0;
  } __except (SehNote(GetExceptionInformation(), "RunLua")) {
    return false;
  }
}

// ---- the bots' skill order (the mods notes' *Bots (R7)*) -----------------------------------------------------------------
// LabsPlayer_GrantXP (0x00914D80) ranks a bot, per call, BotClass.skillOrder[the ability points granted at levels
// 1..level, minus 1] and asserts LabsPlayer.cpp 1054 when that slot is at its cap. Before each level-up the host writes
// the entry of the bot's next point into the BotClass's skillOrder in the host's memory (one match per host process;
// nothing on disk changes): the classic order without R, a slot at its cap replaced by the lowest-ranked allowed one
// (gm::BotSlot). A point the game left unspent the host spends the same way through LabsPlayer_RankUpAbility.
constexpr std::uintptr_t kSkillOrder = 0x0C;  // BotClass data: skillOrder {int* ptr, count}

struct Tuning {
  bool read = false, ok = false;
  std::vector<unsigned> points;  // Level[i].abilityPointsGranted of the level's own LevelUpTuning
  unsigned maxRank = 0;
  std::uint32_t freq = 0;
};
Tuning g_tu;
std::map<std::uintptr_t, std::vector<int>> g_orders;  // BotClass data -> its classic order without R (read once)

bool SehReadTuning(void* sim, Tuning* t) {
  __try {
    void* level = Field<void*>(sim, sim::kLevel);
    char* ld = level ? Field<char*>(level, noun::kData) : nullptr;
    void* lu = ld ? Field<void*>(ld, level::kLevelUpTuning) : nullptr;
    char* lud = lu ? Field<char*>(lu, noun::kData) : nullptr;
    if (!lud) return false;
    char* lv = Field<char*>(lud, 0);
    const int n = Field<int>(lud, 4);
    if (!lv || n <= 1 || n > 64) return false;
    for (int i = 0; i < n; ++i) t->points.push_back(Field<unsigned>(lv, static_cast<std::uintptr_t>(i) * 0xC + 4));
    t->maxRank = Field<unsigned>(lud, 8);
    t->freq = Field<std::uint32_t>(lud, 0x10);
    return true;
  } __except (SehNote(GetExceptionInformation(), "LevelUpTuning")) {
    t->points.clear();
    return false;
  }
}

bool SehBotOrder(void* sim, unsigned index, std::uintptr_t* data, int** ptr, int* count) {
  __try {
    void* p = GetPlayerByIndex(sim, index);
    if (!p || !Field<bool>(p, player::kIsBot)) return false;
    void* bc = Field<void*>(p, player::kBotData);
    char* d = bc ? Field<char*>(bc, noun::kData) : nullptr;
    if (!d) return false;
    *data = reinterpret_cast<std::uintptr_t>(d);
    *ptr = Field<int*>(d, kSkillOrder);
    *count = Field<int>(d, kSkillOrder + 4);
    return *ptr && *count > 0 && *count < 64;
  } __except (SehNote(GetExceptionInformation(), "bot order")) {
    return false;
  }
}

bool SehCopyOrder(const int* ptr, int count, std::vector<int>* out) {
  __try {
    for (int i = 0; i < count; ++i) out->push_back(ptr[i]);
    return true;
  } __except (SehNote(GetExceptionInformation(), "copy order")) {
    return false;
  }
}

bool SehWriteEntry(int* ptr, int idx, int slot) {
  __try {
    ptr[idx] = slot;
    return true;
  } __except (SehNote(GetExceptionInformation(), "write order")) {
    return false;
  }
}

bool SehReadEntry(const int* ptr, int idx, int* slot) {
  __try {
    *slot = ptr[idx];
    return true;
  } __except (SehNote(GetExceptionInformation(), "read order")) {
    return false;
  }
}

void ReadTuningOnce(void* sim) {
  if (g_tu.read) return;
  g_tu.read = true;
  g_tu.ok = SehReadTuning(sim, &g_tu);
  std::string diff;
  if (g_tu.ok)
    for (unsigned lv = 1; lv <= 20 && lv < g_tu.points.size(); ++lv)
      if (static_cast<int>(g_tu.points[lv]) != g_lv.points[lv - 1]) diff += " " + std::to_string(lv);
  Log("mods: the level's LevelUpTuning %s (%zu levels, maxAbilityRank %u, abilityRankFrequency %#x); its points per "
      "level %s",
      g_tu.ok ? "read" : "NOT read: the bots' order is left as it is", g_tu.points.size(), g_tu.maxRank, g_tu.freq,
      !g_tu.ok ? "unknown" : diff.empty() ? "equal createGame's levelling" : ("DIFFER from createGame's at levels" + diff).c_str());
}

// The skillOrder entry a bot at `level` reads at its next level-up; -1 when that level grants no point (or is past
// the tuning's levels).
int NextEntry(unsigned level) {
  const unsigned next = level + 1;
  if (next >= g_tu.points.size() || g_tu.points[next] == 0) return -1;
  return gm::PointIndex(g_tu.points, next);
}

// The entry of bot i's next point (MODFIX2 R2: chosen for every bot that reads it next). Two bots on one BotClass
// share its data block and so its one skillOrder array: the slot is gm::SharedBotSlot of every such bot whose next
// point reads the same entry, and the write is checked against the entry's current content, not only against what
// this bot wrote last. The host's tick is single-threaded and the game's level-ups (LabsPlayer_GrantXP, inside the
// server tick or a map rule's grant) never run between a pass's reads and writes, so after AfterTick's last pass every
// shared entry holds a slot below cap for each of its readers; until the next pass only a level-up changes a bot's
// Q/W/E ranks, and that bot then reads the next entry, leaving the others' choice valid.
void WriteNextEntry(void* sim, unsigned i, unsigned level, const unsigned ranks[4], std::uintptr_t data, int* ptr,
                    int count, const std::vector<int>& noR) {
  const int idx = NextEntry(level);
  if (idx < 0 || idx >= count) return;
  const unsigned next = level + 1;
  const unsigned cap = gm::CapQwe(next, static_cast<unsigned>(g_lv.maxAbilityRank), g_lv.abilityRankFrequency);
  std::vector<std::array<unsigned, 3>> readers;  // the lowest player index first
  std::string who;
  for (unsigned j = 0; j < 10; ++j) {
    if (j == i) {
      readers.push_back({ranks[0], ranks[1], ranks[2]});
      if (g_shared[i]) who += " " + std::to_string(j);
      continue;
    }
    if (!g_shared[i] || g_dataOf[j] != data || !bots::IsBotIndex(static_cast<int>(j))) continue;
    unsigned lj = 0, pj = 0, rj[4] = {};
    bool cj = false;
    if (!cmds::ReadRanks(sim, j, &lj, &pj, rj, &cj) || NextEntry(lj) != idx) continue;
    readers.push_back({rj[0], rj[1], rj[2]});
    who += " " + std::to_string(j);
  }
  bool forAll = true;
  const int slot = gm::SharedBotSlot(noR, idx, readers, cap, &forAll);
  if (!slot) return;
  if (!forAll && g_conflictIdx[i] != idx) {
    g_conflictIdx[i] = idx;
    Log("mods: bot player %u: skillOrder[%d] for level %u: no Q/W/E below cap %u for every bot that reads it next "
        "(players%s): %c, the first one's; another's level-up may meet its cap and leave the point, which the host "
        "spends",
        i, idx, next, cap, who.c_str(), "QWER"[slot - 3]);
  }
  int cur = 0;
  const bool read = SehReadEntry(ptr, idx, &cur);
  if (g_nextIdx[i] == idx && g_nextSlot[i] == slot && (!read || cur == slot)) return;
  if (!SehWriteEntry(ptr, idx, slot)) return;
  g_nextIdx[i] = idx;
  g_nextSlot[i] = slot;
  ++g_st.orderWrites;
  if (g_st.orderWrites <= 400)
    Log("mods: bot player %u: skillOrder[%d] = %c for level %u (ranks Q/W/E %u/%u/%u, cap %u; the classic order's "
        "entry without R %c)%s%s",
        i, idx, "QWER"[slot - 3], next, ranks[0], ranks[1], ranks[2], cap,
        idx < static_cast<int>(noR.size()) ? "QWER"[noR[static_cast<std::size_t>(idx)] - 3] : '-',
        readers.size() > 1 ? "; for the bots that read it next, players" : "", readers.size() > 1 ? who.c_str() : "");
}

// The BotClass data, its skillOrder and its classic order without R of bot i (read once per data block).
const std::vector<int>* BotOrder(void* sim, unsigned i, std::uintptr_t* data, int** ptr, int* count) {
  if (!SehBotOrder(sim, i, data, ptr, count)) return nullptr;
  auto it = g_orders.find(*data);
  if (it == g_orders.end()) {
    std::vector<int> classic;
    if (!SehCopyOrder(*ptr, *count, &classic)) return nullptr;
    it = g_orders.emplace(*data, gm::WithoutUltimate(classic)).first;
    std::string s;
    for (int v : classic) s += static_cast<char>('0' + (v >= 0 && v <= 9 ? v : 0));
    Log("mods: bot player %u: BotClass data %p, classic skillOrder %s (%d entries), %zu without R", i,
        reinterpret_cast<void*>(*data), s.c_str(), *count, it->second.size());
  }
  if (g_dataOf[i] != *data) {
    g_dataOf[i] = *data;
    for (unsigned j = 0; j < 16; ++j)
      if (j != i && g_dataOf[j] == *data) {
        if (!g_shared[i])
          Log("mods: bot player %u: BotClass data %p, shared with bot player %u: one skillOrder array, so each entry "
              "is chosen for every bot that reads it next",
              i, reinterpret_cast<void*>(*data), j);
        g_shared[i] = g_shared[j] = true;
      }
  }
  return &it->second;
}

void BotTick(void* sim, unsigned i, unsigned level, unsigned points, const unsigned ranks[4]) {
  ReadTuningOnce(sim);
  if (!g_tu.ok) return;
  std::uintptr_t data = 0;
  int* ptr = nullptr;
  int count = 0;
  const std::vector<int>* order = BotOrder(sim, i, &data, &ptr, &count);
  if (!order) return;
  const std::vector<int>& noR = *order;
  const unsigned qwe[3] = {ranks[0], ranks[1], ranks[2]};
  const unsigned maxRank = static_cast<unsigned>(g_lv.maxAbilityRank);
  // a point the game left unspent: the host spends it now
  if (points > 0) {
    const int slot = gm::BotSlot(noR, gm::PointIndex(g_tu.points, level), qwe, gm::CapQwe(level, maxRank, g_lv.abilityRankFrequency));
    if (slot) {
      ++g_st.leftoverSpent;
      if (cmds::RankUpByGameNow(sim, i, slot, false, "a bot's unspent point")) return;  // the next tick plans on
    }
  }
  // the entry of the next level's point
  WriteNextEntry(sim, i, level, ranks, data, ptr, count, noR);
}

// AfterTick's last pass (MODFIX2 R2): a bot sharing its BotClass, its entry chosen again from every reader's ranks
// after all of this tick's rank changes (a bot's unspent point spent after another bot chose their common entry).
void SharedEntryPass(void* sim) {
  if (!g_tu.ok) return;
  for (unsigned i = 0; i < 10; ++i) {
    if (!g_shared[i] || !bots::IsBotIndex(static_cast<int>(i))) continue;
    unsigned level = 0, points = 0, ranks[4] = {};
    bool creature = false;
    if (!cmds::ReadRanks(sim, i, &level, &points, ranks, &creature) || !creature) continue;
    std::uintptr_t data = 0;
    int* ptr = nullptr;
    int count = 0;
    const std::vector<int>* order = BotOrder(sim, i, &data, &ptr, &count);
    if (order) WriteNextEntry(sim, i, level, ranks, data, ptr, count, *order);
  }
}

// One player's ranks now: the start ranks once it has a creature, R up to its level, a bot's order.
void PlayerTick(void* sim, unsigned i) {
  if (!g_levelled || i >= 16) return;
  if (!g_nextInit) {
    g_nextInit = true;
    for (int& v : g_nextIdx) v = -2;
    for (int& v : g_nextSlot) v = 0;
    for (int& v : g_conflictIdx) v = -2;
  }
  unsigned level = 0, points = 0, ranks[4] = {};
  bool creature = false;
  if (!cmds::ReadRanks(sim, i, &level, &points, ranks, &creature) || !creature) return;
  const bool start = !g_started[i];
  g_started[i] = true;
  for (const gm::RankWrite& w : gm::PlanRanks(g_lv, start, level, ranks)) {
    char why[64];
    if (w.slot == 6) {
      // the game's own rank-up, one rank at a time, with a point granted for it (none of the player's is spent); a
      // rank the game refused is tried again at the next level, not every tick (MODFIX2 R1)
      if (!g_retry.ShouldTry(i, level)) continue;
      std::snprintf(why, sizeof why, "the ultimate's level %u", level);
      unsigned have = ranks[3];
      while (have < w.rank && cmds::RankUpByGameNow(sim, i, 6, true, why)) {
        ++have;
        ++g_st.ultByGame;
      }
      if (have < w.rank) {
        ++g_st.ultRefused;
        g_retry.Refused(i, level);
        Log("mods: player %u: R NOT ranked to %u at level %u (rank %u; the game refused: an exe without rankgate's R "
            "piece?); tried again at the player's next level",
            i, w.rank, level, have);
      }
      continue;
    }
    std::snprintf(why, sizeof why, "the start ranks");
    if (cmds::WriteRankNow(sim, i, w.slot, w.rank, why))
      ++g_st.startRanks;
    else
      ++g_st.startFailed;
  }
  if (bots::IsBotIndex(static_cast<int>(i)) && cmds::ReadRanks(sim, i, &level, &points, ranks, &creature))
    BotTick(sim, i, level, points, ranks);
}

}  // namespace

bool ExeHasRankGate() {
  static int known = -1;
  if (known < 0) {
    const gm::RankGate g = gm::CheckRankGate(ReadImage);
    known = g == gm::RankGate::kPatched;
    Log("mods: this exe's rankgate patch: %s (sites 0091378F and 00913723, caves 01C84FC0 and 01C84F80)%s",
        gm::RankGateName(g), known ? "; the hello names \"rankgate\"" : "");
  }
  return known == 1;
}

bool Start(char* level, std::size_t size, std::string* why) {
  // MODFIX2 R3: one match per host process, enforced here. Nothing resets a mod's state (the globals above, the
  // skillOrder entries written into the BotClasses in the engine's memory, dgsim_mods.lua's changes to the server's
  // Lua state), so every Start after the process's first is refused, a classic one too.
  const bool modGame = hostctl::Active() && hostctl::HasGame() && hostctl::Game().mod;
  const std::string twice = g_once.Begin(modGame ? std::string_view(hostctl::Game().mod->id) : std::string_view());
  if (!twice.empty()) {
    *why = twice;
    Log("mods: createGame REFUSED: %s", why->c_str());
    return false;
  }
  if (!modGame) return true;  // a classic game
  const dggms::control::CreateGame::Mod& m = *hostctl::Game().mod;
  const std::string mid = gm::Clip(m.id, 32);  // the server's strings, clipped in a refusal's text (MODFIX2 R4)
  const std::string path = ExeDir() + "\\DG_Mods.txt";
  std::ifstream in(path, std::ios::binary);
  const std::string text = in ? std::string((std::istreambuf_iterator<char>(in)), std::istreambuf_iterator<char>())
                              : std::string();
  std::vector<gm::Installed> installed;
  std::string err;
  if (!in) {
    err = "no " + path;
  } else if (!gm::ParseManifest(text, &installed, &err)) {
    err = "its DG_Mods.txt doesn't read (" + err + ")";
  }
  const gm::Installed* mine = err.empty() ? gm::FindMod(installed, m.id) : nullptr;
  const std::string have = mine ? mine->version : "none";
  if (!mine || mine->version != m.version) {
    *why = "mod " + mid + ": this host has version " + have + ", the server asked for " +
           (m.version.empty() ? std::string("none") : gm::Clip(m.version, 64));
    if (!err.empty()) *why += " (" + err + ")";
    Log("mods: createGame's mod REFUSED: %s; nothing is played", why->c_str());
    return false;
  }
  if (m.needsRankGate && !ExeHasRankGate()) {
    *why = "mod " + mid + ": it needs the rankgate patch, which this host's exe lacks";
    Log("mods: createGame's mod REFUSED: %s; nothing is played", why->c_str());
    return false;
  }
  if (m.levelling) {
    // every number range-checked before it is narrowed, then CheckLevelling (MODFIX2 R1)
    gm::Levelling l;
    const std::string bad = gm::LevellingFromWire(*m.levelling, &l);
    if (!bad.empty()) {
      *why = "mod " + mid + ": its levelling block can't be played (" + bad + ")";
      Log("mods: createGame's mod REFUSED: %s; nothing is played", why->c_str());
      return false;
    }
    g_lv = l;
    g_levelled = true;
  }
  if (m.economy) {
    const std::string bad = gm::EconomyFromWire(*m.economy, &g_economy);
    if (!bad.empty()) {
      *why = "mod " + mid + ": its economy block can't be played (" + bad + ")";
      Log("mods: createGame's mod REFUSED: %s; nothing is played", why->c_str());
      return false;
    }
    g_hasEconomy = true;
  }
  g_hasItems = m.items;
  const std::string base(gm::StripType(level));
  if (!m.level.empty()) {
    const std::string want = gm::LevelVariantOf(*mine, base);
    if (!gm::SameName(want, m.level)) {
      *why = "mod " + mid + ": the server named the level " + gm::Clip(m.level, 160) + ", this host's build has " +
             (want.empty() ? std::string("none") : want) + " for " + base;
      Log("mods: createGame's mod REFUSED: %s; nothing is played", why->c_str());
      return false;
    }
    if (gm::VariantLevelName(m.level, size).empty()) {  // MODFIX2 R4: it would be cut and name another level
      *why = "mod " + mid + ": the variant level " + gm::Clip(m.level, 160) + " is longer than the host's level " +
             "name holds (" + std::to_string(size > 7 ? size - 7 : 0) + " characters before \".Level\")";
      Log("mods: createGame's mod REFUSED: %s; nothing is played", why->c_str());
      return false;
    }
  }
  g_mod = true;
  g_id = m.id;
  g_title = m.title;
  g_version = m.version;
  g_installed = *mine;
  g_baseLevel = base;
  for (const gm::NounLine& n : g_installed.nouns) g_keys.AddVariant(n.variant + ".Noun", g_id);
  if (!m.level.empty()) {
    std::snprintf(level, size, "%s.Level", m.level.c_str());
    g_level = m.level;
  }
  Log("mods: createGame's mod %s \"%s\" version %.16s...: the host's build matches (%zu variant Noun(s), %zu "
      "level line(s), %zu file(s)); level %s%s; rankgate %s; levelling %s",
      g_id.c_str(), g_title.c_str(), g_version.c_str(), g_installed.nouns.size(), g_installed.levels.size(),
      g_installed.files.size(), level, m.level.empty() ? " (createGame's: the mod has no variant for it)" : " (the variant)",
      ExeHasRankGate() ? "on" : "off", g_levelled ? "" : "none (classic's rank rules)");
  if (g_levelled) {
    std::string ult;
    for (int v : g_lv.ultimateLevels) ult += (ult.empty() ? "" : ",") + std::to_string(v);
    Log("mods: levelling: Q/W/E up to %d (frequency word %#x), R up to %d (%#x), start ranks Q/W/E/R %d/%d/%d/%d, the "
        "ultimate at levels %s",
        g_lv.maxAbilityRank, g_lv.abilityRankFrequency, g_lv.maxUltimateRank, g_lv.ultimateRankFrequency, g_lv.startQ,
        g_lv.startW, g_lv.startE, g_lv.startR, ult.c_str());
  }
  if (g_hasEconomy) {
    economy::Start(g_economy);
    permanent::Start(g_id, g_economy.permanentPrice);
    Log("mods: economy: %s", gm::EconomyText(g_economy).c_str());
  }
  if (HasOwnShop()) gms::check::SetShopTable(false);  // the strict check's shop is the level's set or nothing
  return true;
}

bool Active() { return g_mod; }

const std::string& Id() { return g_id; }

std::uint32_t MapNounId(std::uint32_t id, unsigned index, const char* who) {
  if (!g_mod || !id) return id;
  void* base = SehFind(id);
  void* v = VariantNoun(base, index, who);
  if (!v || v == base) return id;
  return gms::AssetIdOf(std::string(SehName(v)));
}

void MapPlayerNoun(void* sim, unsigned index, const char* who) {
  if (!g_mod || !sim) return;
  void* noun = nullptr;
  if (!SehPlayerNoun(sim, index, &noun) || !noun) return;
  void* v = VariantNoun(noun, index, who);
  if (v != noun) SehSetPlayerNoun(sim, index, v);
}

std::vector<std::pair<std::uint32_t, std::uint32_t>> VariantPairs(
    const std::vector<std::pair<std::uint32_t, std::uint32_t>>& pairs) {
  std::vector<std::pair<std::uint32_t, std::uint32_t>> out;
  if (!g_mod) return out;
  for (const auto& p : pairs) {
    const std::string a = SehName(SehFind(p.first)), t = SehName(SehFind(p.second));
    if (a.empty() || t.empty()) continue;
    const std::string va = VariantNounName(a), vt = VariantNounName(t);
    if (va.empty() || vt.empty()) continue;
    out.emplace_back(gms::AssetIdOf(va + ".Noun"), gms::AssetIdOf(vt + ".Noun"));
    Log("mods: skin fallback: %s.Noun -> %s.Noun (the variants of %s -> %s)", va.c_str(), vt.c_str(), a.c_str(),
        t.c_str());
  }
  g_st.skinPairs += static_cast<unsigned>(out.size());
  return out;
}

bool HasItems() { return g_mod && g_hasItems; }
bool HasOwnShop() { return HasItems() || (g_mod && permanent::Active()); }

namespace {

struct ModAssets {
  std::vector<gm::CatalogRecord> records;
  std::vector<void*> classes;  // the variant PlayerClasses
};

void AddModAsset(void* a, void* ctx) {
  const char* name = SehName(a);
  if (!gm::IsRecordOf(name, g_id)) return;
  ModAssets* out = static_cast<ModAssets*>(ctx);
  out->records.push_back({name, SehLoaded(a)});
  const std::string_view n(name), type(".PlayerClass");
  if (n.size() > type.size() && gm::SameName(n.substr(n.size() - type.size()), type)) out->classes.push_back(a);
}

// The mod's records, its own maps' records and the scripts its PlayerClasses start are there (core/mods/records.h says
// what that covers).
bool CheckLevelRecords(std::string* why) {
  ModAssets mine;
  std::string bad;
  gm::RecordCheck c;
  if (!SehEachAsset(AddModAsset, &mine)) {
    bad = "the asset catalog isn't readable";
  } else {
    std::vector<gm::ScriptUse> scripts;
    std::vector<gm::MapRecord> maps;
    for (void* pc : mine.classes) {
      const std::string name = SehName(pc);
      std::uint32_t keys[kScriptKeyCount] = {}, base[kScriptKeyCount] = {};
      if (!SehScriptKeys(pc, keys)) continue;  // not loaded: named by its record
      SehScriptKeys(SehFind(gm::KeyOf(gm::BaseName(name, g_id))), base);
      for (int i = 0; i < kScriptKeyCount; ++i)
        if (keys[i] && keys[i] != base[i]) scripts.push_back({name, keys[i], SehRegistered(keys[i])});
    }
    for (const std::string& map : gm::CheckedMaps(g_installed, g_baseLevel))
      for (gm::MapRecord& r : gm::MapRecordsOf(map)) {
        void* a = SehFind(gm::KeyOf(r.name));
        r.listed = a != nullptr;
        r.loaded = a && SehLoaded(a);
        maps.push_back(std::move(r));
      }
    bad = gm::CheckRecords(g_installed, mine.records, maps, scripts, &c);
  }
  if (!bad.empty()) {
    for (const std::string& name : c.missing) Log("mods: records: missing %s", name.c_str());
    *why = "mod " + g_id + ": its build can't be played: " + bad;
    Log("mods: ERROR: %s; this copy's build of the mod is broken; nothing is played", why->c_str());
    return false;
  }
  Log("mods: records: all %u listed records named after the mod loaded, %u of its maps' own records, %u variant Nouns "
      "listed, %u script keys of its PlayerClasses registered",
      c.records, c.maps, c.nouns, c.scripts);
  return true;
}

}  // namespace

bool CheckLevelItems(void* sim, std::string* why) {
  if (!g_mod) return true;
  static RawShop shop;  // 2 KB: not on the stack
  shop = RawShop();
  gm::ItemPairs p;
  const bool read = sim && SehReadShop(sim, &shop);
  const std::vector<std::uint32_t> ids(shop.id, shop.id + shop.items);
  std::string bad = HasOwnShop() ? "the level's shop set isn't readable" : "";
  if (read)
    bad = gm::CheckItems(&g_keys, g_id, g_hasItems, shop.set, ids, [](std::uint32_t id) { return SehLoaded(SehFind(id)); }, &p,
                         permanent::Active());
  if (!bad.empty()) {
    for (const std::string& name : p.missing) Log("mods: items: missing %s", name.c_str());
    *why = "mod " + g_id + ": its items can't be played: " + bad;
    Log("mods: ERROR: %s; this copy's build of the mod is broken; nothing is played", why->c_str());
    return false;
  }
  if (read && !permanent::CheckLevel(g_id, shop.set, ids, why)) return false;
  if (g_hasItems) {
    g_st.itemPairs = p.found;
    Log("mods: items: %u of %u item pairs found (the level's shop set %s)", p.found, p.expected, shop.set);
  }
  return CheckLevelRecords(why);
}

std::uint32_t ShopKey(std::uint32_t id) { return gm::ShopKey(g_keys, HasItems(), id); }

void OnLevelStarted(void* sim) {
  if (!g_mod || !sim) return;
  const std::string path = ExeDir() + "\\dgsim_mods.lua";
  std::ifstream in(path, std::ios::binary);
  g_st.outsideRan = true;
  if (!in) {
    Log("mods: ERROR: %s not found (setup_server_copy.py installs gms/engine/lua/*.lua): the outside references keep "
        "the base names and the script keys have no base map; the match goes on",
        path.c_str());
    return;
  }
  const std::string chunk((std::istreambuf_iterator<char>(in)), std::istreambuf_iterator<char>());
  const std::string pre = "dgsim_mods = {id = '" + g_id + "'} return 'ok'";
  SehRunLua(sim, pre.c_str(), static_cast<unsigned>(pre.size()), "dgsim_mods_pre", g_luaOut, sizeof g_luaOut);
  const bool ok = SehRunLua(sim, chunk.c_str(), static_cast<unsigned>(chunk.size()), "dgsim_mods.lua", g_luaOut,
                            sizeof g_luaOut);
  g_st.outsideOk = ok;
  if (!ok) {
    Log("mods: ERROR: dgsim_mods.lua failed (%s): the outside references keep the base names; the match goes on",
        g_luaOut);
    return;
  }
  // the chunk's lines: "summary ...", "field <script>.<field> <variant>", "names <variant> ..."
  std::istringstream lines(g_luaOut);
  std::string line, summary;
  while (std::getline(lines, line)) {
    if (line.rfind("summary ", 0) == 0) {
      summary = line.substr(8);
    } else if (line.rfind("field ", 0) == 0) {
      ++g_st.outsideFields;
      Log("mods: outside reference: %s", line.substr(6).c_str());
    } else if (line.rfind("names ", 0) == 0) {
      std::istringstream ns(line.substr(6));
      std::string n;
      while (ns >> n)
        if (g_keys.AddVariant(n, g_id)) ++g_st.scriptKeys;
    } else if (line.rfind("spid ", 0) == 0) {
      g_st.spidNames = static_cast<unsigned>(std::strtoul(line.c_str() + 5, nullptr, 10));
    } else if (!line.empty()) {
      Log("mods: dgsim_mods.lua: %s", line.c_str());
    }
  }
  Log("mods: outside references: %u fields rewritten, SPID wrapped for %u names (%s); %u script keys mapped to their "
      "bases",
      g_st.outsideFields, g_st.spidNames, summary.c_str(), g_st.scriptKeys);
}

void AfterTick(void* sim) {
  permanent::Tick(sim);
  if (!g_mod || !g_levelled || !sim) return;
  for (unsigned i = 0; i < 10; ++i) PlayerTick(sim, i);
  SharedEntryPass(sim);  // MODFIX2 R2: only bots that share a BotClass
}

void BeforeLevelStep(void* sim, unsigned index) {
  if (!g_mod || !g_levelled || !sim) return;
  PlayerTick(sim, index);
}

void AfterLevelStep(void* sim, unsigned index) {
  if (!g_mod || !g_levelled || !sim) return;
  PlayerTick(sim, index);
}

std::string BaseName(const char* name) {
  if (!name) return std::string();
  if (!g_mod) return name;
  return gm::BaseName(name, g_id);
}

bool NameIs(const char* name, const char* base) {
  if (!name || !base) return false;
  return gm::NameIs(name, base, g_mod ? std::string_view(g_id) : std::string_view());
}

std::uint32_t BaseKey(std::uint32_t key) {
  if (!g_mod) return key;
  return g_keys.Base(key);
}

std::uint32_t VariantKey(std::uint32_t key) {
  if (!g_mod) return key;
  return g_keys.Variant(key);
}

bool FormatStats(char* buf, std::size_t size) {
  if (!g_mod) return false;
  std::snprintf(buf, size,
                "mod %s (version %.16s...), level %s, nouns mapped %u (missing %u), start ranks written %u (failed %u), "
                "R ranks by the game %u (refused %u), bot order entries written %u, bot points spent by the host %u, "
                "skin fallback pairs %u, outside references %s (%u fields, SPID %u names), script keys %u, item pairs %u",
                g_id.c_str(), g_version.c_str(), g_level.empty() ? "createGame's" : g_level.c_str(), g_st.nounsMapped,
                g_st.nounsMissing, g_st.startRanks, g_st.startFailed, g_st.ultByGame, g_st.ultRefused,
                g_st.orderWrites, g_st.leftoverSpent, g_st.skinPairs,
                !g_st.outsideRan ? "not run" : g_st.outsideOk ? "ok" : "FAILED", g_st.outsideFields, g_st.spidNames,
                g_st.scriptKeys, g_st.itemPairs);
  permanent::LogStats();  // a line of its own
  return true;
}

}  // namespace mods
