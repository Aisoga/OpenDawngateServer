// A mod's permanent stats on the match host (createGame's mod.economy.permanentStats), engine-free and header-only. While
// all six main slots of a player hold Legendary items, the player may buy the stats of a Basic item, again and again: a
// purchase takes no slot, can't be sold or undone, and its stats stay for the rest of the match. The rules here, the
// game's side in engine/permanent.cpp.
//
//   - Six entries stand in the shop's consumables list, one per Basic item; they are the mod's own records, and the names
//     below are modc's (server/internal/setup/modc/permanent.go).
//   - The host sells them itself and answers "no success": a client repeats a successful transaction on its own copy,
//     which would put the entry into a consumable slot there. The vim reaches the client like any other change of it.
//   - A client whose consumable slots are both full asks to consume the entry at the purchase (type 4) instead of buying
//     it (type 1): both are the same purchase here.
//   - The ledger goes by the player's seat, so it outlives a death, a respawn, a reconnect and a new creature.
#pragma once

#include <array>
#include <cstddef>
#include <cstdint>
#include <cstdio>
#include <string>
#include <string_view>
#include <utility>
#include <vector>

#include "core/matchflow/mapfix.h"
#include "core/mods/mods.h"
#include "core/protocol/commands.h"
#include "core/rules/items.h"

namespace gms::mods {

constexpr int kPermanentEntries = 6;
constexpr int kPermanentSeats = 10;
constexpr int kPermanentSlots = 6;            // item slots 0-5, the main ones
constexpr int kPermanentMaxCount = 1000000;   // the buff bar's script's maxStackCount: a float holds it exactly
constexpr int kPermanentCarriers = 3;         // modifiers that carry the six counts to the tooltip, two each
constexpr int kPermanentShown = 2047;         // the highest count a carrier holds; the tooltip shows it as "2047+"
constexpr int kPermanentPerVisit = 1000;      // a bot's purchases at one visit

// The Basic items with an entry, in the shop's order.
inline constexpr const char* kPermanentBasics[kPermanentEntries] = {"Life", "Resilience", "Will", "Power", "Time", "Hunger"};

inline std::string PermanentItemName(int entry, std::string_view id) {
  return VariantName(std::string("Basic_") + kPermanentBasics[entry] + "_permanent", id) + ".Item";
}
// The buff bar's script, whose stack count is the number of purchases, and a carrier of two entries' counts for its
// tooltip (PermanentCarried).
inline std::string PermanentTotalScript(std::string_view id) { return VariantName("modifier_Permanent", id); }
inline std::string PermanentCarrierScript(int carrier, std::string_view id) {
  return VariantName(std::string("modifier_Permanent_") + kPermanentBasics[2 * carrier] + kPermanentBasics[2 * carrier + 1], id);
}
inline std::string PermanentTextScript(std::string_view id) { return VariantName("modifier_Permanent_Text", id); }

struct PermanentStat {
  int attribute = -1;
  float value = 0.f;
};

// ---- the level's start -------------------------------------------------------------------------------------------

// What the host's copy has of one entry.
struct PermanentEntry {
  std::uint32_t id = 0;
  bool found = false;   // the item's record, loaded from its file
  bool inShop = false;  // in the level's shop set
  int cost = 0;         // Item.ItemCost: the price every client shows
  std::vector<PermanentStat> stats;
};

// Why a game with permanent stats (`price`, createGame's; 0: the server named none) can't be played on this copy; "" when
// it can. Fail closed: a level whose shop set (`set`, its name; "" without one) isn't the mod's or has no items
// (`shopItems`: a set whose file didn't load), an entry that is missing, costs something else than the host would take or
// has no stats, and a missing script, stop the game before it starts; so do entries in the shop of a game without
// permanent stats, where nobody would sell them right.
inline std::string CheckPermanent(std::string_view id, int price, const std::string& set, std::size_t shopItems,
                                  const std::array<PermanentEntry, kPermanentEntries>& entries,
                                  const std::vector<std::string>& missingScripts) {
  if (price < 1) {
    for (int i = 0; i < kPermanentEntries; ++i)
      if (entries[static_cast<std::size_t>(i)].inShop)
        return "the level's shop set " + set + " has " + PermanentItemName(i, id) + ", but the server named no permanent stats";
    return std::string();
  }
  if (BaseName(set, id) == set) return "the level's shop set is " + (set.empty() ? std::string("missing") : set + ", not the mod's");
  if (!shopItems) return "the level's shop set " + set + " has no items";
  for (int i = 0; i < kPermanentEntries; ++i) {
    const PermanentEntry& e = entries[static_cast<std::size_t>(i)];
    const std::string name = PermanentItemName(i, id);
    if (!e.found) return name + " is missing";
    if (!e.inShop) return name + " is not in the level's shop set";
    if (e.cost != price)
      return name + " costs " + std::to_string(e.cost) + ", the server said " + std::to_string(price);
    if (e.stats.empty()) return name + " has no stats";
    for (const PermanentStat& s : e.stats)
      if (s.attribute < 0 || s.attribute >= 72 || !(s.value > 0.f && s.value < 100000.f))
        return name + " has a stat the host can't add (attribute " + std::to_string(s.attribute) + ")";
  }
  if (!missingScripts.empty()) return "the script " + missingScripts.front() + " is missing";
  return std::string();
}

// ---- a purchase --------------------------------------------------------------------------------------------------

// Whether all six main slots hold a Legendary item. `items`: the slots' item ids as the game's (a mod's variant counts as
// its base: mods::BaseKey), 0 for an empty slot.
inline bool SixLegendaries(const std::uint32_t* items) {
  for (int i = 0; i < kPermanentSlots; ++i)
    if (!items[i] || rules::KindOf(items[i]) != rules::ItemKind::kLegendary) return false;
  return true;
}

enum class PermanentVerdict { kSold, kNotAPurchase, kNotAtShop, kNeedsLegendaries, kNoVim, kFull };

// `type`: the wire's transaction type; `atShop`: LabsPlayer_CanUseItemShop (dead, or alive within the shop's reach);
// `items` as SixLegendaries; `count`: how many at once (a bot's visit); `have`: how many of the entry the seat has.
inline PermanentVerdict JudgePermanent(unsigned type, bool atShop, const std::uint32_t* items, float vim, int price,
                                       int count = 1, int have = 0) {
  if ((type != kItemPurchase && type != kItemConsume) || count < 1 || price < 1) return PermanentVerdict::kNotAPurchase;
  if (!atShop) return PermanentVerdict::kNotAtShop;
  if (!SixLegendaries(items)) return PermanentVerdict::kNeedsLegendaries;
  if (static_cast<double>(vim) < static_cast<double>(price) * count) return PermanentVerdict::kNoVim;
  if (count > kPermanentMaxCount - have) return PermanentVerdict::kFull;
  return PermanentVerdict::kSold;
}

inline const char* Describe(PermanentVerdict v) {
  switch (v) {
    case PermanentVerdict::kSold: return "sold";
    case PermanentVerdict::kNotAPurchase: return "refused: no purchase";
    case PermanentVerdict::kNotAtShop: return "refused: not at the shop";
    case PermanentVerdict::kNeedsLegendaries: return "refused: the six main slots don't all hold Legendary items";
    case PermanentVerdict::kNoVim: return "refused: not enough vim";
    case PermanentVerdict::kFull: return "refused: the counter is full";
  }
  return "?";
}

// The ClientFeedbackDef whose line tells the player why, "" for a verdict a player's own client can't bring about.
inline std::string PermanentRefusalName(PermanentVerdict v, std::string_view id) {
  const char* n = v == PermanentVerdict::kNeedsLegendaries ? "Item_NeedsLegendaries"
                  : v == PermanentVerdict::kNoVim          ? "Item_NotEnoughVim"
                  : v == PermanentVerdict::kNotAtShop      ? "Item_NotAtShop"
                                                           : nullptr;
  return n ? VariantName(n, id) + ".ClientFeedbackDef" : std::string();
}

// ---- the match recorder ------------------------------------------------------------------------------------------

// The fields of the recorder's own event "permanent" (no "item" line: no slot and no item of the game's changes): seat, who
// (human, bot), the id of the Basic item whose stats were asked for, how many, done or refused, the vim before and after.
inline std::vector<std::string> PermanentEventFields(int seat, bool bot, int entry, int count, bool done, float before,
                                                     float after) {
  char id[16], a[32], b[32];
  std::snprintf(id, sizeof id, "%08X", AssetIdOf(std::string("Basic_") + kPermanentBasics[entry] + ".Item"));
  std::snprintf(a, sizeof a, "%.0f", static_cast<double>(before));
  std::snprintf(b, sizeof b, "%.0f", static_cast<double>(after));
  return {std::to_string(seat), bot ? "bot" : "human", id, std::to_string(count), done ? "done" : "refused", a, b};
}

// ---- what the seats have -----------------------------------------------------------------------------------------

class PermanentLedger {
 public:
  void Add(int seat, int entry, int n) {
    if (Valid(seat) && entry >= 0 && entry < kPermanentEntries && n > 0) count_[seat][entry] += n;
  }
  int Count(int seat, int entry) const {
    return Valid(seat) && entry >= 0 && entry < kPermanentEntries ? count_[seat][entry] : 0;
  }
  int Total(int seat) const {
    int n = 0;
    for (int e = 0; e < kPermanentEntries; ++e) n += Count(seat, e);
    return n;
  }
  // The vim the seat put into them, what its power level counts beside its items' prices.
  int Vim(int seat, int price) const {
    const std::int64_t v = static_cast<std::int64_t>(Total(seat)) * price;
    return v > kMaxVim ? static_cast<int>(kMaxVim) : static_cast<int>(v);
  }
  // The seat's sum per attribute, in the entries' order.
  std::vector<PermanentStat> Sums(int seat, const std::array<PermanentEntry, kPermanentEntries>& entries) const {
    std::vector<PermanentStat> out;
    for (int e = 0; e < kPermanentEntries; ++e) {
      const int n = Count(seat, e);
      if (!n) continue;
      for (const PermanentStat& s : entries[static_cast<std::size_t>(e)].stats) {
        PermanentStat* at = nullptr;
        for (PermanentStat& o : out)
          if (o.attribute == s.attribute) at = &o;
        if (!at) at = &out.emplace_back(PermanentStat{s.attribute, 0.f});
        at->value += s.value * static_cast<float>(n);
      }
    }
    return out;
  }

 private:
  static constexpr std::int64_t kMaxVim = 1000000000;
  static bool Valid(int seat) { return seat >= 0 && seat < kPermanentSeats; }
  int count_[kPermanentSeats][kPermanentEntries] = {};
};

// Two counts in one stack count, 11 bits each, the first one low: below 2^23, from where on the client's
// nModifier.GetStackCount (0x0067BFC0) asserts.
inline int PermanentPack(int low, int high) {
  const auto shown = [](int n) { return n < 0 ? 0 : n > kPermanentShown ? kPermanentShown : n; };
  return shown(low) + (kPermanentShown + 1) * shown(high);
}

// The stack count of the seat's carrier (its entries 2c and 2c + 1); 0: the carrier isn't needed.
inline int PermanentCarried(const PermanentLedger& l, int seat, int carrier) {
  return PermanentPack(l.Count(seat, 2 * carrier), l.Count(seat, 2 * carrier + 1));
}

// "Life 2, Power 1" for the log; "none".
inline std::string PermanentText(const PermanentLedger& l, int seat) {
  std::string out;
  for (int e = 0; e < kPermanentEntries; ++e)
    if (const int n = l.Count(seat, e)) out += (out.empty() ? "" : ", ") + std::string(kPermanentBasics[e]) + " " + std::to_string(n);
  return out.empty() ? "none" : out;
}

// ---- the bots ----------------------------------------------------------------------------------------------------

// How much a bot's six items favour each entry. Each of the items' stats is measured in purchases of the entry that gives
// most of it, and an entry that gives less of it counts for that part only: an entry of 4 Power beside one of 10
// has two fifths of its pull, not two and a half times it.
inline std::array<double, kPermanentEntries> PermanentWeights(const std::array<PermanentEntry, kPermanentEntries>& entries,
                                                              const std::vector<PermanentStat>& itemStats) {
  std::array<double, kPermanentEntries> w{};
  for (std::size_t e = 0; e < w.size(); ++e)
    for (const PermanentStat& s : entries[e].stats) {
      if (!(s.value > 0.f)) continue;
      double best = s.value;
      for (const PermanentEntry& o : entries)
        for (const PermanentStat& x : o.stats)
          if (x.attribute == s.attribute && x.value > best) best = x.value;
      for (const PermanentStat& i : itemStats)
        if (i.attribute == s.attribute && i.value > 0.f) w[e] += i.value / best * (s.value / best);
    }
  return w;
}

// What a bot with `vim` buys at one visit, per entry: as many as it can pay for, each next one the entry with the largest
// weight / (what it has + 1), so its purchases keep its items' mix. Items without any of these stats: the first entry.
inline std::array<int, kPermanentEntries> PermanentPlan(std::array<double, kPermanentEntries> weights,
                                                        const std::array<int, kPermanentEntries>& have, double vim, int price) {
  std::array<int, kPermanentEntries> plan{};
  if (price < 1 || !(vim >= price)) return plan;
  bool any = false;
  for (double w : weights) any = any || w > 0;
  if (!any) weights[0] = 1;
  const double can = vim / price;
  const int n = can < kPermanentPerVisit ? static_cast<int>(can) : kPermanentPerVisit;
  for (int k = 0; k < n; ++k) {
    std::size_t best = 0;
    double most = -1;
    for (std::size_t e = 0; e < plan.size(); ++e) {
      const double score = weights[e] / (have[e] + plan[e] + 1);
      if (score > most) {
        most = score;
        best = e;
      }
    }
    ++plan[best];
  }
  return plan;
}

// ---- the display -------------------------------------------------------------------------------------------------

// The Lua chunk that sets the stack counts of a creature's display modifiers (script name, count) on the server
// simulator. It returns "ok", or the names it didn't find, or the Lua error.
inline std::string PermanentStacksChunk(std::uint32_t creature, const std::vector<std::pair<std::string, int>>& stacks) {
  char b[32];
  std::snprintf(b, sizeof b, "'0x%08X'", creature);
  std::string c = std::string("local o, r = nUtil.ToGUID(") + b +
                  "), '' "
                  "local function s(n, v) local m = nModifier.GetFirstModifierByGUID(o, nUtil.SPID(n)) "
                  "if m == nil or m == kObjIDNone then r = r .. ' ' .. n else nModifier.SetStackCount(m, v) end end ";
  for (const auto& [name, count] : stacks) c += "s('" + name + "', " + std::to_string(count) + ") ";
  return c + "if r == '' then return 'ok' end return 'missing' .. r";
}

// ---- the agent's modifier list --------------------------------------------------------------------------------------

// The live modifiers of a player's creature, and those of them the host's own displays put there: these permanent stats,
// the scoreboard's power levels (powerboard.h) and the role icon's tooltip (stats/rolevim.h).
struct ModifierLoad {
  int live = 0, permanent = 0, powerBoard = 0, roleTip = 0;

  // One live modifier by its script's name; `ofPermanent`: it is one of the permanent stats'.
  void Add(const char* name, bool ofPermanent) {
    const std::string_view n = name ? name : "";
    ++live;
    if (ofPermanent)
      ++permanent;
    else if (n.rfind("modifier_DG_Power_", 0) == 0)
      ++powerBoard;
    else if (n.rfind("modifier_DG_RoleVim_", 0) == 0)
      ++roleTip;
  }
};

// "human 0: 21 (permanent stats 4, power levels 6, role tooltip 4) at 300 s".
inline std::string ModifierLoadText(int seat, bool bot, const ModifierLoad& l, double at) {
  char b[160];
  std::snprintf(b, sizeof b, "%s %d: %d (permanent stats %d, power levels %d, role tooltip %d) at %.0f s", bot ? "bot" : "human",
                seat, l.live, l.permanent, l.powerBoard, l.roleTip, at);
  return b;
}

}  // namespace gms::mods
