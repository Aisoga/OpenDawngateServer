// A mod's permanent stats on the match host; see permanent.h and core/mods/permanent.h.
#include "permanent.h"

#include <windows.h>

#include <algorithm>
#include <cstdio>
#include <cstring>
#include <utility>
#include <vector>

#include "core/mods/mods.h"
#include "core/protocol/check.h"
#include "core/protocol/messages.h"
#include "core/rules/shop.h"
#include "core/timing/clock.h"
#include "bots.h"
#include "game.h"
#include "log.h"
#include "match.h"
#include "matchrec.h"
#include "mods.h"
#include "passives.h"

using namespace game;
namespace gm = gms::mods;
using Verdict = gm::PermanentVerdict;

namespace permanent {

bool g_active = false;

namespace {

constexpr int kSeats = gm::kPermanentSeats;
constexpr int kEntries = gm::kPermanentEntries;
constexpr int kScripts = gm::kPermanentCarriers + 1;  // the buff bar's, then the counts' carriers
constexpr int kMaxStats = 16;           // of one item: more than the ten kinds of stats an item can have

// AttributeData_UpdateModifier (0x008D9CC0, thiscall on the attribute data, (handle, value), ret 8): the value of an
// attribute modifier, then Recalculate. A handle is the modifier's place in the attribute data's list at +0x488 ({begin,
// end}, 8 bytes each: u8 op (0: free), u8 attribute, float +4), which no removal of another one moves.
using UpdateAttributeModifierFn = void(__thiscall*)(void* attributeData, int handle, float value);
const UpdateAttributeModifierFn UpdateAttributeModifier = At<UpdateAttributeModifierFn>(0x008D9CC0);
constexpr unsigned char kUpdateAttributeModifierBytes[] = {0xD9, 0x44, 0x24, 0x08, 0x8B, 0x44, 0x24, 0x04, 0x56, 0x51};
constexpr std::uintptr_t kModifierList = 0x488;
constexpr int kModifierSize = 8;
constexpr int kOpAdd = 1;
constexpr std::uintptr_t kItemStats = 0x70;     // Item.Attribute {pointer, count}: {u32 attribute, float value, u32 type}
constexpr std::uintptr_t kItemStatSize = 0xC;

std::string g_id;
int g_price;
std::array<gm::PermanentEntry, kEntries> g_entries;
std::string g_script[kScripts];
std::uint32_t g_scriptGuid[kScripts];
void* g_static[kScripts];
gm::PermanentLedger g_ledger;
gms::rules::TextPace g_pace[6];  // by PermanentVerdict
unsigned long long g_nextTick;
unsigned g_exceptions, g_sold, g_refused, g_reapplied, g_displayFailed, g_logged;

// What a seat's creature has of it.
struct Held {
  int attribute = -1, handle = -1;
  float value = 0.f;
};
struct Seat {
  std::uint32_t creature = 0;
  bool dead = false;
  std::vector<Held> held;
  int shown[kScripts] = {};  // the stack counts set; 0: the modifier isn't there
};
Seat g_seat[kSeats];

DWORD SehNote(EXCEPTION_POINTERS* ep, const char* what) {
  if (++g_exceptions <= 20)
    Log("EXCEPTION in permanent stats (%s): code %08lX at %08lX", what, ep->ExceptionRecord->ExceptionCode,
        reinterpret_cast<DWORD>(ep->ExceptionRecord->ExceptionAddress));
  return EXCEPTION_EXECUTE_HANDLER;
}

bool LogBudget() { return ++g_logged <= 1000 || g_logged % 100 == 0; }

// ---- reading the game (plain data only: SEH) ---------------------------------------------------------------------

bool SehCode() {
  __try {
    return std::memcmp(reinterpret_cast<const void*>(0x008D9CC0), kUpdateAttributeModifierBytes,
                       sizeof kUpdateAttributeModifierBytes) == 0 &&
           std::memcmp(reinterpret_cast<const void*>(0x008D9C70), kAddAttributeModifierBytes,
                       sizeof kAddAttributeModifierBytes) == 0 &&
           std::memcmp(reinterpret_cast<const void*>(0x009111C0), kSetAvailableGoldBytes, sizeof kSetAvailableGoldBytes) == 0;
  } __except (SehNote(GetExceptionInformation(), "the code")) {
    return false;
  }
}

// The asset's own file is loaded. An asset that is listed but whose file didn't load has a blank default object as its
// data (game.h asset::kStatus), so neither a lookup nor the data proves the record.
bool Loaded(void* asset) {  // under the caller's __try
  return asset && Field<int>(asset, asset::kStatus) == asset::kStatusLoaded && Field<void*>(asset, asset::kData) != nullptr;
}

struct RawStats {
  bool found = false;
  int cost = 0, n = 0;
  gm::PermanentStat stat[kMaxStats];
};

bool SehItem(void* asset, RawStats* out) {
  __try {
    if (!Loaded(asset)) return false;
    char* d = Field<char*>(asset, asset::kData);
    out->found = true;
    out->cost = Field<int>(d, itemdata::kCost);
    const char* a = Field<const char*>(d, kItemStats);
    const int n = Field<int>(d, kItemStats + 4);
    for (int i = 0; a && i < n && out->n < kMaxStats; ++i, a += kItemStatSize) {
      out->stat[out->n].attribute = *reinterpret_cast<const int*>(a);
      out->stat[out->n].value = *reinterpret_cast<const float*>(a + 4);
      ++out->n;
    }
    return true;
  } __except (SehNote(GetExceptionInformation(), "an item")) {
    return false;
  }
}

// The asset of this id, null when its file isn't loaded.
void* SehRecord(std::uint32_t id) {
  __try {
    void* a = FindAssetById(id);
    return Loaded(a) ? a : nullptr;
  } __except (SehNote(GetExceptionInformation(), "FindAssetById")) {
    return nullptr;
  }
}

// The static ability a loaded script registered (nAbilityModifier_Register alone fills the table: no default), or null.
void* SehStatic(std::uint32_t guid) {
  __try {
    return FindStaticAbility(guid);
  } __except (SehNote(GetExceptionInformation(), "FindStaticAbility")) {
    return nullptr;
  }
}

struct PlayerFacts {
  std::uint32_t creature = 0;
  bool alive = false, atShop = false;
  float vim = 0.f;
  void* item[gm::kPermanentSlots] = {};
  std::uint32_t id[gm::kPermanentSlots] = {};
};

bool SehPlayer(void* sim, unsigned index, PlayerFacts* f) {
  __try {
    char* p = static_cast<char*>(GetPlayerByIndex(sim, index));
    if (!p) return false;
    f->creature = Field<std::uint32_t>(p, player::kCurrentCreature);
    void* o = f->creature ? GetObjectById(f->creature) : nullptr;
    if (!o) f->creature = 0;
    void* c = o ? Field<void*>(o, combatant::kOfObject) : nullptr;
    f->alive = c && Field<float>(c, combatant::kHitPoints) > 0.f;
    // only with a creature: the game's check asserts without one (LabsPlayer.cpp 3780, 3829), each tick while players load
    f->atShop = o && CanUseItemShop(p);
    f->vim = Field<float>(p, player::kAvailableGold);
    for (unsigned i = 0; i < gm::kPermanentSlots; ++i) {
      f->item[i] = Field<void*>(p, player::kItems + i * player::kItemSize);
      f->id[i] = f->item[i] ? Field<std::uint32_t>(f->item[i], asset::kId) : 0;
    }
    return true;
  } __except (SehNote(GetExceptionInformation(), "a player")) {
    return false;
  }
}

// ---- writing it --------------------------------------------------------------------------------------------------

bool SehTakeVim(void* sim, unsigned index, float cost, float* after) {
  __try {
    void* p = GetPlayerByIndex(sim, index);
    const float have = p ? Field<float>(p, player::kAvailableGold) : 0.f;
    if (!p || have < cost) return false;
    SetAvailableGold(p, have - cost);
    *after = Field<float>(p, player::kAvailableGold);
    return true;
  } __except (SehNote(GetExceptionInformation(), "SetAvailableGold")) {
    return false;
  }
}

enum class Put { kFailed, kThere, kRaised, kAdded };

// The creature has exactly `value` of the attribute from the modifier *handle (last set to `last`): raised when it is
// still there, added when it isn't (a new creature, or a first purchase).
Put SehPut(std::uint32_t creature, int attribute, float value, float last, int* handle) {
  __try {
    void* o = GetObjectById(creature);
    char* ad = o ? Field<char*>(o, gobj::kAttributes) : nullptr;
    if (!ad) return Put::kFailed;
    const char* begin = Field<const char*>(ad, kModifierList);
    const char* end = Field<const char*>(ad, kModifierList + 4);
    const int n = begin ? static_cast<int>((end - begin) / kModifierSize) : 0;
    if (*handle >= 0 && *handle < n) {
      const unsigned char* m = reinterpret_cast<const unsigned char*>(begin + *handle * kModifierSize);
      if (m[0] == kOpAdd && m[1] == attribute && *reinterpret_cast<const float*>(m + 4) == last) {
        if (last == value) return Put::kThere;
        UpdateAttributeModifier(ad, *handle, value);
        return Put::kRaised;
      }
    }
    *handle = AddAttributeModifier(ad, attribute, kOpAdd, value);
    return Put::kAdded;
  } __except (SehNote(GetExceptionInformation(), "an attribute modifier")) {
    return Put::kFailed;
  }
}

float SehAttribute(std::uint32_t creature, int attribute) {
  __try {
    void* o = GetObjectById(creature);
    void* ad = o ? Field<void*>(o, gobj::kAttributes) : nullptr;
    return ad ? GetAttribute(ad, attribute, 1) : 0.f;
  } __except (SehNote(GetExceptionInformation(), "GetAttribute")) {
    return 0.f;
  }
}

// 1: the creature has a live instance of the script, 0: not, -1: unknown.
int SehHas(std::uint32_t creature, void* st) {
  __try {
    void* o = GetObjectById(creature);
    if (!o) return -1;
    return passives::CreatureHasLiveInstance(o, st) ? 1 : 0;
  } __except (SehNote(GetExceptionInformation(), "the display")) {
    return -1;
  }
}

bool SehLoad(std::uint32_t creature, gm::ModifierLoad* out) {
  __try {
    void* o = GetObjectById(creature);
    char* c = o ? Field<char*>(o, obj::kAbilityData) : nullptr;
    if (!c) return false;
    const std::uint32_t* end = Field<const std::uint32_t*>(c, container::kModifiersEnd);
    for (const std::uint32_t* p = Field<const std::uint32_t*>(c, container::kModifiersBegin); p && p != end; ++p) {
      void* in = GetInstance(*p);
      if (!in || Field<unsigned char>(in, inst::kEndPending)) continue;
      void* st = Field<void*>(in, inst::kStatic);
      bool mine = false;
      for (void* x : g_static) mine = mine || (x && x == st);
      out->Add(st ? *reinterpret_cast<const char* const*>(st) : nullptr, mine);
    }
    return true;
  } __except (SehNote(GetExceptionInformation(), "the modifiers of an agent")) {
    return false;
  }
}

std::uint32_t SehActivate(std::uint32_t guid, std::uint32_t creature) {
  __try {
    return ActivateFromDefinition(guid, creature, creature, 0, 1, 0.f, 0.f, 0.f, 0);
  } __except (SehNote(GetExceptionInformation(), "ActivateFromDefinition")) {
    return 0;
  }
}

bool SehRunLua(void* sim, const char* chunk, unsigned size, char* out, unsigned cap) {
  __try {
    out[0] = 0;
    void* L = Field<void*>(static_cast<char*>(sim) + sim::kLua, luasim::kLuaState);
    const int top = LuaGetTop(L);
    int rc = LuaLoadBuffer(L, chunk, size, "dgsim permanent stats");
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

// ---- the seats ---------------------------------------------------------------------------------------------------

// The stats the ledger gives the seat, on its creature. How many had to be added anew; -1 when one failed (the next
// second tries again).
int Apply(int seat, std::uint32_t creature) {
  Seat& s = g_seat[seat];
  if (s.creature != creature) {
    s.creature = creature;
    s.held.clear();
    for (int& n : s.shown) n = 0;
  }
  if (!creature) return 0;
  int added = 0;
  bool failed = false;
  for (const gm::PermanentStat& want : g_ledger.Sums(seat, g_entries)) {
    Held* h = nullptr;
    for (Held& x : s.held)
      if (x.attribute == want.attribute) h = &x;
    const bool first = !h;
    if (first) h = &s.held.emplace_back(Held{want.attribute, -1, 0.f});
    const Put put = SehPut(creature, want.attribute, want.value, h->value, &h->handle);
    if (put == Put::kFailed) {
      failed = true;
      continue;
    }
    if (put == Put::kAdded && !first) ++added;
    h->value = want.value;
  }
  return failed ? -1 : added;
}

// The buff bar's modifier and the counts its tooltip reads.
void Display(void* sim, int seat) {
  Seat& s = g_seat[seat];
  if (!s.creature) return;
  std::vector<std::pair<std::string, int>> set;
  int want[kScripts];
  for (int i = 0; i < kScripts; ++i) {
    want[i] = i ? gm::PermanentCarried(g_ledger, seat, i - 1) : std::min(g_ledger.Total(seat), gm::kPermanentMaxCount);
    if (!want[i]) continue;
    const int has = SehHas(s.creature, g_static[i]);
    if (has < 0) return;
    if (!has) {
      s.shown[i] = 0;
      if (!SehActivate(g_scriptGuid[i], s.creature)) {
        if (++g_displayFailed <= 20) Log("permanent: player %d's %s on %08X not activated", seat, g_script[i].c_str(), s.creature);
        continue;
      }
    }
    if (s.shown[i] != want[i]) set.emplace_back(g_script[i], want[i]);
  }
  if (set.empty()) return;
  const std::string chunk = gm::PermanentStacksChunk(s.creature, set);
  char out[512];
  if (SehRunLua(sim, chunk.c_str(), static_cast<unsigned>(chunk.size()), out, sizeof out) && std::strcmp(out, "ok") == 0) {
    for (int i = 0; i < kScripts; ++i)
      if (want[i]) s.shown[i] = want[i];
  } else if (++g_displayFailed <= 20) {
    Log("permanent: player %d's counts on %08X not set (%s)", seat, s.creature, out);
  }
}

// "attribute 0 +40.0 (now 96.0)" per attribute.
std::string SumsText(int seat) {
  std::string out;
  char b[96];
  for (const Held& h : g_seat[seat].held) {
    std::snprintf(b, sizeof b, "%sattribute %d %+.2f (now %.2f)", out.empty() ? "" : ", ", h.attribute, h.value,
                  SehAttribute(g_seat[seat].creature, h.attribute));
    out += b;
  }
  return out.empty() ? "none" : out;
}

std::string SeatText(int seat) {
  return "purchases " + std::to_string(g_ledger.Total(seat)) + " (" + gm::PermanentText(g_ledger, seat) + "), " +
         std::to_string(Vim(seat)) + " vim in them; stats " + SumsText(seat);
}

void BaseIds(const PlayerFacts& f, std::uint32_t* out) {
  for (int i = 0; i < gm::kPermanentSlots; ++i) out[i] = f.id[i] ? mods::BaseKey(f.id[i]) : 0;
}

int EntryOf(std::uint32_t item) {
  for (int i = 0; i < kEntries; ++i)
    if (item && g_entries[static_cast<std::size_t>(i)].id == item) return i;
  return -1;
}

}  // namespace

void Start(const std::string& id, int price) {
  g_id = id;
  g_price = price;
  g_active = price > 0;
}

bool CheckLevel(const std::string& id, const std::string& set, const std::vector<std::uint32_t>& shop, std::string* why) {
  g_id = id;
  for (int i = 0; i < kEntries; ++i) {
    gm::PermanentEntry& e = g_entries[static_cast<std::size_t>(i)];
    e = gm::PermanentEntry();
    e.id = gms::AssetIdOf(gm::PermanentItemName(i, g_id));
    e.inShop = std::find(shop.begin(), shop.end(), e.id) != shop.end();
    if (!g_active) continue;
    RawStats raw;
    if (!SehItem(SehRecord(e.id), &raw)) continue;
    e.found = raw.found;
    e.cost = raw.cost;
    e.stats.assign(raw.stat, raw.stat + raw.n);
  }
  std::vector<std::string> missing;
  for (int i = 0; g_active && i < kScripts; ++i) {
    g_script[i] = i ? gm::PermanentCarrierScript(i - 1, g_id) : gm::PermanentTotalScript(g_id);
    g_scriptGuid[i] = gms::AssetIdOf(g_script[i]);
    g_static[i] = SehStatic(g_scriptGuid[i]);
    if (!g_static[i]) missing.push_back(g_script[i]);
  }
  const std::string text = gm::PermanentTextScript(g_id);
  if (g_active && !SehStatic(gms::AssetIdOf(text))) missing.push_back(text);
  std::string bad = gm::CheckPermanent(g_id, g_active ? g_price : 0, set, shop.size(), g_entries, missing);
  for (const Verdict v : {Verdict::kNeedsLegendaries, Verdict::kNoVim, Verdict::kNotAtShop}) {
    const std::string refusal = gm::PermanentRefusalName(v, g_id);
    if (g_active && bad.empty() && !SehRecord(gms::AssetIdOf(refusal))) bad = refusal + " is missing";
  }
  if (g_active && bad.empty() && !SehCode()) bad = "the host's exe has other code (not build 854?)";
  if (!bad.empty()) {
    *why = "mod " + g_id + ": its permanent stats can't be played: " + bad;
    Log("permanent: ERROR: %s; nothing is played", why->c_str());
    return false;
  }
  if (!g_active) return true;
  std::vector<std::uint32_t> ids;
  for (const gm::PermanentEntry& e : g_entries) ids.push_back(e.id);
  gms::check::SetSlotlessItems(ids);
  Log("permanent: on: %d vim a purchase, with six Legendary items in the main slots", g_price);
  for (int i = 0; i < kEntries; ++i) {
    const gm::PermanentEntry& e = g_entries[static_cast<std::size_t>(i)];
    std::string stats;
    char b[64];
    for (const gm::PermanentStat& s : e.stats) {
      std::snprintf(b, sizeof b, "%sattribute %d %+g", stats.empty() ? "" : ", ", s.attribute, s.value);
      stats += b;
    }
    Log("permanent: entry %s (%08X): %s", gm::PermanentItemName(i, g_id).c_str(), e.id, stats.c_str());
  }
  return true;
}

bool IsEntry(std::uint32_t item) { return g_active && EntryOf(item) >= 0; }
int EntryIndex(std::uint32_t item) { return g_active ? EntryOf(item) : -1; }

Sale Buy(void* sim, unsigned index, std::uint32_t item, unsigned type) {
  Sale sale;
  const int entry = EntryOf(item), seat = static_cast<int>(index);
  PlayerFacts f;
  if (!g_active || entry < 0 || seat >= kSeats || !SehPlayer(sim, index, &f)) return sale;
  std::uint32_t items[gm::kPermanentSlots];
  BaseIds(f, items);
  sale.vimBefore = sale.vimAfter = f.vim;
  sale.verdict = gm::JudgePermanent(type, f.atShop, items, f.vim, g_price, 1, g_ledger.Count(seat, entry));
  if (sale.verdict == Verdict::kSold && !SehTakeVim(sim, index, static_cast<float>(g_price), &sale.vimAfter))
    sale.verdict = Verdict::kNoVim;
  if (sale.verdict != Verdict::kSold) {
    ++g_refused;
    return sale;
  }
  ++g_sold;
  g_ledger.Add(seat, entry, 1);
  Apply(seat, f.creature);
  Display(sim, seat);
  sale.text = SeatText(seat);
  return sale;
}

std::string RefusalText(unsigned index, Verdict verdict, bool* due) {
  std::string name = gm::PermanentRefusalName(verdict, g_id);
  *due = !name.empty() && g_pace[static_cast<std::size_t>(verdict)].Due(index, gms::timing::NowMs());
  return name;
}

int BuyForBot(void* sim, unsigned index) {
  const int seat = static_cast<int>(index);
  PlayerFacts f;
  if (!g_active || seat >= kSeats || !SehPlayer(sim, index, &f)) return 0;
  std::uint32_t items[gm::kPermanentSlots];
  BaseIds(f, items);
  if (gm::JudgePermanent(gms::kItemPurchase, f.atShop, items, f.vim, g_price) != Verdict::kSold) return 0;
  std::vector<gm::PermanentStat> stats;
  for (void* asset : f.item) {
    RawStats raw;
    if (SehItem(asset, &raw)) stats.insert(stats.end(), raw.stat, raw.stat + raw.n);
  }
  std::array<int, kEntries> have{};
  for (int e = 0; e < kEntries; ++e) have[static_cast<std::size_t>(e)] = g_ledger.Count(seat, e);
  const std::array<int, kEntries> plan = gm::PermanentPlan(gm::PermanentWeights(g_entries, stats), have, f.vim, g_price);
  int n = 0;
  for (int c : plan) n += c;
  float after = f.vim;
  if (!n || gm::JudgePermanent(gms::kItemPurchase, f.atShop, items, f.vim, g_price, n, g_ledger.Total(seat)) != Verdict::kSold ||
      !SehTakeVim(sim, index, static_cast<float>(g_price) * static_cast<float>(n), &after))
    return 0;
  g_sold += static_cast<unsigned>(n);
  float left = f.vim;
  for (int e = 0; e < kEntries; ++e) {
    const int k = plan[static_cast<std::size_t>(e)];
    if (!k) continue;
    g_ledger.Add(seat, e, k);
    const float before = left;
    left -= static_cast<float>(g_price) * static_cast<float>(k);
    matchrec::OnPermanent(index, "bot", e, k, true, before, left);  // MATCHREC
  }
  Apply(seat, f.creature);
  Display(sim, seat);
  if (LogBudget())
    Log("permanent: bot player %d buys %d at match %.1f s; vim %.0f -> %.0f; %s", seat, n, match::MatchSeconds(), f.vim, after,
        SeatText(seat).c_str());
  return n;
}

int Vim(int seat) { return g_active ? g_ledger.Vim(seat, g_price) : 0; }

namespace {

// The most live modifiers a seat's creature had at the end of a tick, against the 32 places of an agent's list
// (LabsAbilities.cpp 3089 asserts past them); one line when the match has ended.
struct Most {
  gm::ModifierLoad load;
  double at = 0;
};
Most g_most[kSeats];
bool g_mostLogged = false;

void WatchLoad(void* sim) {
  if (g_mostLogged) return;
  for (int seat = 0; seat < kSeats; ++seat) {
    PlayerFacts f;
    gm::ModifierLoad now;
    if (SehPlayer(sim, static_cast<unsigned>(seat), &f) && f.creature && SehLoad(f.creature, &now) &&
        now.live > g_most[seat].load.live)
      g_most[seat] = Most{now, match::MatchSeconds()};
  }
  if (!match::Ended()) return;
  g_mostLogged = true;
  std::string out;
  for (int seat = 0; seat < kSeats; ++seat) {
    const Most& m = g_most[seat];
    if (!m.load.live) continue;
    out += (out.empty() ? "" : "; ") + gm::ModifierLoadText(seat, bots::IsBotIndex(seat), m.load, m.at);
  }
  Log("permanent: the most live modifiers of 32: %s", out.empty() ? "none" : out.c_str());
}

}  // namespace

void Tick(void* sim) {
  if (!g_active || !sim) return;
  WatchLoad(sim);
  const unsigned long long now = GetTickCount64();
  if (now < g_nextTick) return;
  g_nextTick = now + 1000;
  for (int seat = 0; seat < kSeats; ++seat) {
    if (!g_ledger.Total(seat)) continue;
    PlayerFacts f;
    if (!SehPlayer(sim, static_cast<unsigned>(seat), &f) || !f.creature) continue;  // the seat's next creature gets them
    Seat& s = g_seat[seat];
    const std::uint32_t before = s.creature;
    const int added = Apply(seat, f.creature);
    Display(sim, seat);
    if (before != f.creature || added > 0) {
      ++g_reapplied;
      Log("permanent: player %d's stats put on %08X again at match %.1f s (%s); %s", seat, f.creature, match::MatchSeconds(),
          before != f.creature ? "a new creature" : "they were gone", SeatText(seat).c_str());
    } else if (added < 0 && LogBudget()) {
      Log("permanent: player %d's stats on %08X not set at match %.1f s, tried again", seat, f.creature, match::MatchSeconds());
    }
    if (s.dead && f.alive && LogBudget())
      Log("permanent: player %d is alive again at match %.1f s; %s", seat, match::MatchSeconds(), SeatText(seat).c_str());
    s.dead = !f.alive;
  }
}

void LogStats() {
  if (!g_active) return;
  std::string out = "sold " + std::to_string(g_sold) + ", refused " + std::to_string(g_refused) +
                    ", put on again " + std::to_string(g_reapplied) + ", display failures " + std::to_string(g_displayFailed) +
                    ", exceptions " + std::to_string(g_exceptions);
  for (int seat = 0; seat < kSeats; ++seat)
    if (g_ledger.Total(seat)) out += "; player " + std::to_string(seat) + " " + gm::PermanentText(g_ledger, seat);
  Log("stats permanent: %s", out.c_str());
}

}  // namespace permanent
