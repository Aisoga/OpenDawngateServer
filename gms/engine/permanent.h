// A mod's permanent stats on the match host (the rules: core/mods/permanent.h, engine-free): a player whose six main
// slots all hold Legendary items buys a Basic item's stats, for the rest of the match.
//
// Start arms it (mods::Start, only for a mod with economy.permanentStats); every other entry point tests Active() first,
// so any other game runs none of it.
//   - CheckLevel, at the level's start: the six entries and the scripts are there and the prices agree, or the game isn't
//     played (fail closed).
//   - Buy: commands.cpp (a player's purchase, types 1 and 4) and bots.cpp (a bot's visit) sell through it: the vim off,
//     the seat's ledger, the stats, the display.
//   - The stats are attribute modifiers on the creature, one per attribute, whose value the host raises: they outlive a
//     death like a perk's, replicate like any attribute, and are put on a new creature of the same seat within a second.
//   - The display: the mod's modifier_Permanent on the buff bar, its stack count the number of purchases, and up to three
//     modifiers without an icon, each with two entries' counts in its stack count, which its tooltip reads. A carrier is
//     made at the first purchase of one of its two entries.
//   - Vim: what economy.cpp adds to the vim a power level is made of.
#pragma once

#include <array>
#include <cstddef>
#include <cstdint>
#include <string>

#include "core/mods/permanent.h"

namespace permanent {

extern bool g_active;
inline bool Active() { return g_active; }

// The mod `id` sells permanent stats at `price` each.
void Start(const std::string& id, int price);

// The server simulator bound, the level and its scripts loaded (mods::CheckLevelItems). `set`, `shop`: the level's ItemSet,
// its name and its items' ids. False with *why: the caller ends the game. Without permanent stats true, unless the mod's
// entries stand in that shop all the same.
bool CheckLevel(const std::string& id, const std::string& set, const std::vector<std::uint32_t>& shop, std::string* why);

// Whether the wire's item id is one of the six entries (false without permanent stats).
bool IsEntry(std::uint32_t item);
// Which of the six (0-5), -1 for none.
int EntryIndex(std::uint32_t item);

// What a purchase did, for the caller's log and answer.
struct Sale {
  gms::mods::PermanentVerdict verdict = gms::mods::PermanentVerdict::kNotAPurchase;
  float vimBefore = 0.f, vimAfter = 0.f;
  std::string text;  // the seat's purchases and sums after it
};
// Player `index` asks for one of `item` with the wire's transaction type. Nothing changes unless the verdict is kSold.
Sale Buy(void* sim, unsigned index, std::uint32_t item, unsigned type);
// The refusal's ClientFeedbackDef and whether it is due: not while the player's last line of the same reason, which stays
// for three seconds, is under two seconds old.
std::string RefusalText(unsigned index, gms::mods::PermanentVerdict verdict, bool* due);

// A bot at the shop: as many purchases as its vim pays for, by the stats its items favour. How many were made.
int BuyForBot(void* sim, unsigned index);

// The vim a seat put into permanent stats (0 without them).
int Vim(int seat);

// From mods::AfterTick: once a second every buyer's creature still has its stats and its display; every tick the live
// modifiers of each player's creature are counted, their most logged at the match's end.
void Tick(void* sim);

// The line "stats permanent: ..." beside the mod's; nothing without permanent stats.
void LogStats();

}  // namespace permanent
