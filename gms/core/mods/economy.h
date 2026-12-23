// A mod's economy block on the match host, engine-free and header-only: createGame's mod.economy (modc.Economy, mod.json's
// economy block with its names) range-checked into plain numbers, with the meaning each number has for the host's
// rules, and the log's text. A part a mod leaves out keeps classic's rule.
//
//   xp           factors on classic's experience: a major jungle creature's (NPC type objective medium: the buff camps'
//                large one and the large Gold Pig), every other jungle creature's (type creep), a lane minion's (by
//                its Noun, Minion_*), a well worker's (NPC type 12, Titan_Node_Follower), a player kill's. 1 = classic.
//                MM_Map_v3's camp majors are of the heralds' type and stay classic's, as do the striders.
//   deathTimer   the seconds taken off the death timer the game has (after its rules' respawn): all of shorterBy until
//                match minute until, then linearly less, 0 from minute gone on. The result is never below 1 second.
//   baseSpeed    a movement speed bonus (0.5 = +50%): the full bonus while a player stands in their own base zone; on
//                leaving it falls linearly to 0 over fade seconds (0: it ends at the zone's edge). Damage taken, also a hit
//                a shield absorbs whole, ends it: outside the zone until the next visit, inside it until 3 seconds
//                without damage (economy_rules.h kBaseSpeedCalmSeconds). It is the attribute every speed item uses, so
//                the game dampens the speed it gives.
//                While the team's own Guardian counts as fighting (it attacked or was hit within the last guardian
//                seconds; 0: the Guardian never matters) nobody of that team gets it and a running one ends.
//   powerLevel   a player's power level = the total price of the items in slots 0-5 / vim, rounded down; consumables and
//                spells don't count.
//   takedownVim  a player kill's vim, in place of the kill-streak and death-streak bounty. Each receiver (the killer,
//                each assister) by their own difference to the victim: base, + perLevelAbove for each level the victim
//                is above the receiver, - perLevelBelow for each level below, kept within min and max; then the rules'
//                kill vim factor (gold.kills) multiplies it. A takedown is a shutdown when the victim is at least
//                shutdown levels above the average power level of those involved: the killer and the assisters, without
//                the victim, the average not rounded; without a credited killer there is none. First blood, the role bonuses and the
//                assisters' share stay classic's. Needs powerLevel.
//   permanentStats  the price of one purchase of permanent stats (core/mods/permanent.h): a player whose six main slots all
//                hold Legendary items may buy the stats of a Basic item, again and again, for the rest of the match; each
//                purchase adds its price to what the power level divides.
//
// The ranges are modc's (server/internal/setup/modc/economy.go): modc refuses such a mod first, so a refusal here means
// another sender or a broken line.
#pragma once

#include <cstdint>
#include <cstdio>
#include <optional>
#include <string>

namespace gms::mods {

// createGame's mod.economy in plain numbers. The flags say which rules the mod has; without one its numbers mean nothing.
struct Economy {
  double majorCampXp = 1, otherCampXp = 1, minionXp = 1, workerXp = 1, takedownXp = 1;  // 1 = classic's experience

  bool deathTimer = false;
  double shorterBy = 0, shorterUntil = 0, shorterGone = 0;  // seconds, match minutes

  bool baseSpeed = false;
  double speedBonus = 0, speedFade = 0, guardianFight = 0;  // a share, seconds, seconds

  int vimPerLevel = 0;  // 0 = no power level

  bool takedownVim = false;
  int vimBase = 0, vimPerLevelAbove = 0, vimPerLevelBelow = 0, vimMin = 0, vimMax = 0, shutdownLevels = 0;

  int permanentPrice = 0;  // 0 = no permanent stats
};

namespace economy_detail {

// v's value into *out: "" when it is given and within lo..hi, else why not. A whole number is compared as int64 before it
// is narrowed, so a value that doesn't fit is refused, never truncated.
template <class V, class Out>
std::string Take(const std::optional<V>& v, V lo, V hi, const char* name, Out* out) {
  if (!v) return std::string(name) + " is missing";
  if (!(*v >= lo && *v <= hi)) {
    char range[96];
    std::snprintf(range, sizeof range, " outside %g-%g", static_cast<double>(lo), static_cast<double>(hi));
    return std::string(name) + range;
  }
  *out = static_cast<Out>(*v);
  return std::string();
}

}  // namespace economy_detail

// createGame's mod.economy as the control channel decodes it (dggms::control::CreateGame::ModEconomy, or any struct with
// its members) in plain numbers: "" with *out filled, else why the host can't play it (*out untouched).
template <class Wire>
std::string EconomyFromWire(const Wire& w, Economy* out) {
  using economy_detail::Take;
  Economy e;
  std::string bad;
  const auto num = [&](const std::optional<double>& v, double lo, double hi, const char* name, double* to) {
    if (bad.empty()) bad = Take(v, lo, hi, name, to);
  };
  const auto whole = [&](const std::optional<std::int64_t>& v, std::int64_t lo, std::int64_t hi, const char* name, int* to) {
    if (bad.empty()) bad = Take(v, lo, hi, name, to);
  };
  if (w.xp) {
    if (w.xp->majorCamps) num(w.xp->majorCamps, 0, 10, "xp.majorCamps", &e.majorCampXp);
    if (w.xp->otherCamps) num(w.xp->otherCamps, 0, 10, "xp.otherCamps", &e.otherCampXp);
    if (w.xp->minions) num(w.xp->minions, 0, 10, "xp.minions", &e.minionXp);
    if (w.xp->workers) num(w.xp->workers, 0, 10, "xp.workers", &e.workerXp);
    if (w.xp->takedowns) num(w.xp->takedowns, 0, 10, "xp.takedowns", &e.takedownXp);
  }
  if (w.deathTimer) {
    e.deathTimer = true;
    num(w.deathTimer->shorterBy, 1, 120, "deathTimer.shorterBy", &e.shorterBy);
    num(w.deathTimer->until, 0, 90, "deathTimer.until", &e.shorterUntil);
    num(w.deathTimer->gone, 0, 90, "deathTimer.gone", &e.shorterGone);
    if (bad.empty() && e.shorterGone < e.shorterUntil) bad = "deathTimer.gone before deathTimer.until";
  }
  if (w.baseSpeed) {
    e.baseSpeed = true;
    num(w.baseSpeed->bonus, 0.01, 2, "baseSpeed.bonus", &e.speedBonus);
    num(w.baseSpeed->fade, 0, 60, "baseSpeed.fade", &e.speedFade);
    num(w.baseSpeed->guardian, 0, 60, "baseSpeed.guardian", &e.guardianFight);
  }
  if (w.powerLevel) whole(w.powerLevel->vim, 50, 5000, "powerLevel.vim", &e.vimPerLevel);
  if (w.takedownVim) {
    const auto& t = *w.takedownVim;
    e.takedownVim = true;
    whole(t.base, 0, 5000, "takedownVim.base", &e.vimBase);
    whole(t.perLevelAbove, 0, 500, "takedownVim.perLevelAbove", &e.vimPerLevelAbove);
    whole(t.perLevelBelow, 0, 500, "takedownVim.perLevelBelow", &e.vimPerLevelBelow);
    whole(t.min, 0, 5000, "takedownVim.min", &e.vimMin);
    whole(t.max, 0, 5000, "takedownVim.max", &e.vimMax);
    whole(t.shutdown, 1, 200, "takedownVim.shutdown", &e.shutdownLevels);
    if (bad.empty() && e.vimMin > e.vimMax) bad = "takedownVim.min above takedownVim.max";
    if (bad.empty() && !w.powerLevel) bad = "takedownVim without powerLevel";
  }
  if (w.permanentStats) whole(w.permanentStats->price, 1, 20000, "permanentStats.price", &e.permanentPrice);
  if (bad.empty()) *out = e;
  return bad;
}

// The block for the log, one text per rule, "classic" for a rule the mod doesn't have.
inline std::string EconomyText(const Economy& e) {
  char b[512];
  std::snprintf(b, sizeof b, "xp major camps x%g, other camps x%g, minions x%g, workers x%g, takedowns x%g", e.majorCampXp,
                e.otherCampXp, e.minionXp, e.workerXp, e.takedownXp);
  std::string out = b;
  out += "; death timer ";
  if (e.deathTimer) {
    std::snprintf(b, sizeof b, "-%g s until minute %g, gone at %g", e.shorterBy, e.shorterUntil, e.shorterGone);
    out += b;
  } else {
    out += "classic";
  }
  out += "; base speed ";
  if (e.baseSpeed) {
    std::snprintf(b, sizeof b, "+%g%% fading over %g s, Guardian fighting for %g s", e.speedBonus * 100, e.speedFade,
                  e.guardianFight);
    out += b;
  } else {
    out += "classic";
  }
  out += "; power level ";
  out += e.vimPerLevel ? std::to_string(e.vimPerLevel) + " vim" : std::string("none");
  out += "; takedown vim ";
  if (e.takedownVim) {
    std::snprintf(b, sizeof b, "%d, +%d / -%d a level, within %d-%d, shutdown from %d levels", e.vimBase, e.vimPerLevelAbove,
                  e.vimPerLevelBelow, e.vimMin, e.vimMax, e.shutdownLevels);
    out += b;
  } else {
    out += "classic";
  }
  if (e.permanentPrice) out += "; permanent stats " + std::to_string(e.permanentPrice) + " vim a purchase";
  return out;
}

}  // namespace gms::mods
