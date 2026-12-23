// The rules of a mod's economy block (economy.h, the meaning of each number) as plain functions and one small state
// machine, engine-free and header-only. The match host (engine/economy.cpp, death.cpp, damage.cpp) calls them only in a
// game whose mod has the block; gms_tests Economy* pins the numbers.
#pragma once

#include <algorithm>
#include <string_view>
#include <vector>

#include "core/mods/economy.h"

namespace gms::mods {

// ---- experience -------------------------------------------------------------------------------------------------

// nNPCType: the major creature of a camp is "objective medium" (the buff camps' large one and the large Gold Pig), every
// other jungle creature a "creep", a spirit well's worker (Titan_Node_Follower) type 12. The parasite (objective major
// 8), the heralds (0-2) and structures keep classic's experience.
constexpr int kNpcCreep = 3;
constexpr int kNpcObjectiveMedium = 7;
constexpr int kNpcWorker = 12;

// The factor on classic's experience for an NPC victim of nNPCType npcType and Noun name noun, decided in this order: a
// lane minion, a well worker, a major camp creature, any other camp creature, else 1 (classic). The Noun, not the type,
// picks the lane minions (SM_Map_v5's Minion_Mortal_* and Minion_Spirit_*, types 0 and 1): the user's rule is "lane
// minions only" (2026-12-21), and the other lane agents, the striders (Strider_*) and MM_Map_v3's Boar, Flocklord and
// Deer, all NPC type 2, keep classic's experience; a rule by type alone couldn't be sure to tell them apart on every map.
// A noun the host couldn't read ("?") decides by the type alone.
inline double XpFactor(const Economy& e, int npcType, std::string_view noun) {
  if (noun.substr(0, 7) == "Minion_") return e.minionXp;
  if (npcType == kNpcWorker) return e.workerXp;
  if (npcType == kNpcObjectiveMedium) return e.majorCampXp;
  if (npcType == kNpcCreep) return e.otherCampXp;
  return 1.0;
}

// ---- the death timer --------------------------------------------------------------------------------------------

constexpr double kDeathTimerFloor = 1.0;  // seconds

// The seconds off at a match time: all of shorterBy up to minute shorterUntil, linearly less, 0 from shorterGone on.
inline double DeathTimerOff(const Economy& e, double matchSeconds) {
  if (!e.deathTimer) return 0.0;
  const double m = std::max(matchSeconds, 0.0) / 60.0;
  if (m >= e.shorterGone) return 0.0;
  if (m <= e.shorterUntil) return e.shorterBy;
  return e.shorterBy * (e.shorterGone - m) / (e.shorterGone - e.shorterUntil);
}

// The timer `seconds` (the game's, after its rules' respawn) with the mod's seconds off; unchanged when none come off.
inline float DeathTimer(const Economy& e, float seconds, double matchSeconds) {
  const double off = DeathTimerOff(e, matchSeconds);
  return off > 0.0 ? static_cast<float>(std::max(seconds - off, kDeathTimerFloor)) : seconds;
}

// ---- the power level --------------------------------------------------------------------------------------------

constexpr int kPowerSlots = 6;      // item slots 0-5, the stat items'
constexpr int kItemCategoryStat = 0;  // Item.Category: 0 Stat, 1 Ability (a spell), 2 Consumable

struct PowerItem {  // what one slot holds; an empty slot is the default
  int price = 0;    // Item.ItemCost: the item's whole price, its components included
  int category = kItemCategoryStat;
  bool consumable = false;
};

// The total price of the stat items in `n` slots.
inline int PowerVim(const PowerItem* items, int n) {
  int vim = 0;
  for (int i = 0; items && i < n; ++i)
    if (items[i].category == kItemCategoryStat && !items[i].consumable && items[i].price > 0) vim += items[i].price;
  return vim;
}

// The power level of `vim` invested, rounded down (0 without the rule).
inline int PowerLevel(int vim, int vimPerLevel) { return vimPerLevel > 0 && vim > 0 ? vim / vimPerLevel : 0; }

// ---- takedowns -------------------------------------------------------------------------------------------------

// One receiver's bounty by their own difference to the victim, within min and max, before the rules' kill vim factor.
inline int TakedownVim(const Economy& e, int receiverLevel, int victimLevel) {
  const int diff = victimLevel - receiverLevel;
  const int v = e.vimBase + (diff >= 0 ? e.vimPerLevelAbove : e.vimPerLevelBelow) * diff;
  return std::max(e.vimMin, std::min(v, e.vimMax));
}

// The rules' gold.kills isn't told to the host: the map compiler multiplies playerKillStreakGold by it, whose first
// entry is 300 in the game's data. A first entry of 0 is gold.kills 0: takedowns pay nothing. An empty array (the caller
// passes a negative number) says nothing: 1 (*known = false, the host logs it).
constexpr float kClassicKillGold = 300.f;
inline float KillVimFactor(float firstKillStreakGold, bool* known) {
  *known = firstKillStreakGold >= 0.f;
  return *known ? firstKillStreakGold / kClassicKillGold : 1.f;
}

// Whether a takedown is a shutdown: the victim is shutdownLevels or more above the average level of those involved (the
// killer and the assisters, without the victim). The average isn't rounded: compared as victim * n - sum. Nobody
// involved (no credited killer): no shutdown.
inline bool IsShutdown(const Economy& e, int victimLevel, const std::vector<int>& involvedLevels) {
  if (!e.takedownVim || involvedLevels.empty()) return false;
  long long sum = 0;
  for (int l : involvedLevels) sum += l;
  const long long n = static_cast<long long>(involvedLevels.size());
  return victimLevel * n - sum >= e.shutdownLevels * n;
}

// ---- the base speed --------------------------------------------------------------------------------------------

// Damage taken inside the own base zone holds the bonus back until this many seconds without damage (a player who
// recalled while burning gets it after the burn); damage taken outside ends it until the next visit.
constexpr double kBaseSpeedCalmSeconds = 3.0;

// A team's Guardian counts as fighting for guardianFight seconds after it attacked or was hit (0: never).
struct GuardianFight {
  double last = -1.0;  // match seconds, < 0: it hasn't fought
  void Note(double t) { last = t; }
  bool Fighting(const Economy& e, double t) const {
    return e.guardianFight > 0.0 && last >= 0.0 && t - last <= e.guardianFight;
  }
};

// One player's bonus. Step once a tick, Hurt at each hit. All times are match seconds, which stand still in a pause.
class BaseSpeed {
 public:
  enum class State { kOff, kZone, kFade };
  enum class End { kNone, kFaded, kDamage, kGuardian, kDeath };  // why the last bonus ended

  // Damage taken (a hit a shield absorbed whole counts).
  void Hurt(double t) {
    hurtAt_ = t;
    Off(End::kDamage);
  }

  // The bonus now, 0..e.speedBonus. `inZone`: alive players only; a death ends everything, the respawn is a new visit.
  double Step(const Economy& e, double t, bool alive, bool inZone, bool guardianFighting) {
    if (!e.baseSpeed || !alive) {
      Off(End::kDeath);
      const End why = why_;
      *this = BaseSpeed();
      why_ = why;
      return 0.0;
    }
    if (inZone) {
      if (!inZone_) hurtAt_ = -1.0;  // a new visit
      inZone_ = true;
      const bool calm = hurtAt_ < 0.0 || t - hurtAt_ >= kBaseSpeedCalmSeconds;
      if (!calm || guardianFighting) {
        Off(guardianFighting ? End::kGuardian : End::kDamage);
        return 0.0;
      }
      state_ = State::kZone;
      return e.speedBonus;
    }
    if (inZone_ && state_ == State::kZone) {  // just left with the bonus
      state_ = State::kFade;
      leftAt_ = t;
    }
    inZone_ = false;
    if (state_ != State::kFade) return 0.0;
    const double left = e.speedFade > 0.0 ? 1.0 - (t - leftAt_) / e.speedFade : 0.0;
    if (guardianFighting || left <= 0.0) {
      Off(guardianFighting ? End::kGuardian : End::kFaded);
      return 0.0;
    }
    return e.speedBonus * left;
  }

  State Now() const { return state_; }
  End Why() const { return why_; }

 private:
  void Off(End why) {
    if (state_ != State::kOff) why_ = why;
    state_ = State::kOff;
  }

  State state_ = State::kOff;
  End why_ = End::kNone;
  bool inZone_ = false;
  double leftAt_ = 0.0, hurtAt_ = -1.0;
};

// What a shaper shows as long as the bonus runs: glowing blue feet. The game uses the effect for the Outrider perk and
// Destroyer's passive, so one creature can hold it twice: each owner attaches its own and destroys it by its own handle.
constexpr char kSpeedEffect[] = "Perk_Outrider_effect.ServerEventDef";
// It hangs on the bones leg_3_R_1 and leg_3_L_1. On a shaper whose skeleton lacks them the client shows nothing and logs
// the missing bone again and again, so such a shaper gets another effect (white streaks while moving, on the creature's
// centre). `noun`: the start of the names of the shaper's Nouns, up to the first '_' (creature, creature_battle, ...).
struct SpeedEffectRow {
  const char* noun;
  const char* effect;
};
constexpr SpeedEffectRow kSpeedEffects[] = {
    {"creature", "status_hasted.ServerEventDef"},  // Vex, every skin: his legs are leg_1 to leg_4 with _2 at the end
};

// The effect for a shaper by its Noun's name (a mod's variant by its base name), with or without ".Noun".
inline const char* SpeedEffect(std::string_view noun) {
  const std::string_view shaper = noun.substr(0, noun.find_first_of("_."));
  for (const SpeedEffectRow& r : kSpeedEffects) {
    const std::string_view n = r.noun;
    bool same = n.size() == shaper.size();
    for (std::size_t i = 0; same && i < n.size(); ++i)
      same = n[i] == (shaper[i] >= 'A' && shaper[i] <= 'Z' ? static_cast<char>(shaper[i] - 'A' + 'a') : shaper[i]);
    if (same) return r.effect;
  }
  return kSpeedEffect;
}

// The visible effect of a player's bonus: tried at every start of a bonus; after a refusal (no free slot on the creature,
// or the game didn't make it) tried again every kRetry while the bonus runs.
class HeldEffect {
 public:
  static constexpr double kRetry = 5.0;  // match seconds
  enum class Look { kNotTried, kOn, kNoSlot, kRefused };

  // Whether to attach it now. `start`: the bonus starts with this tick.
  bool Want(double t, bool start, bool freeSlot) {
    if (look_ == Look::kOn) return false;
    if (!start && triedAt_ >= 0.0 && t - triedAt_ < kRetry) return false;
    triedAt_ = t;
    if (!freeSlot) look_ = Look::kNoSlot;
    return freeSlot;
  }
  void Tried(bool on) { look_ = on ? Look::kOn : Look::kRefused; }
  void Gone() { *this = HeldEffect(); }
  Look Now() const { return look_; }

 private:
  Look look_ = Look::kNotTried;
  double triedAt_ = -1.0;
};

// What the host does to the creature for a player's BaseSpeed: the bonus is set when it starts and every kFadeStep while
// it fades, and taken off in the very tick it ends, whatever ended it. A set or a take-off that failed is tried again
// after kRetry.
class HeldSpeed {
 public:
  static constexpr double kFadeStep = 0.2, kRetry = 1.0;  // match seconds
  enum class Do { kNothing, kSet, kTakeOff };

  // `hurt`: damage was taken since the last tick; `freeSlot`: the creature has room for the effect. With kSet, *value is
  // the bonus to set and *effect whether to attach the effect too. Answer kSet with Set or NotSet, kTakeOff with TakenOff
  // or NotTakenOff.
  Do Step(const Economy& e, double t, bool alive, bool inZone, bool guardianFighting, bool hurt, bool freeSlot,
          double* value, bool* effect) {
    if (hurt && alive) speed_.Hurt(t);  // a killing hit ends it as a death
    const BaseSpeed::State before = speed_.Now();
    const double v = speed_.Step(e, t, alive, inZone, guardianFighting);
    const BaseSpeed::State now = speed_.Now();
    left_ = held_ && before == BaseSpeed::State::kZone && now == BaseSpeed::State::kFade;
    *effect = false;
    const bool failed = failedAt_ >= 0.0;
    if (failed && t - failedAt_ < kRetry) return Do::kNothing;
    if (now == BaseSpeed::State::kOff) return held_ ? Do::kTakeOff : Do::kNothing;
    *value = v;
    const bool due = !held_ || left_ || failed ||
                     (now == BaseSpeed::State::kFade ? t - setAt_ >= kFadeStep : value_ != v);
    *effect = try_ = effect_.Want(t, !held_, freeSlot);
    return due || try_ ? Do::kSet : Do::kNothing;
  }

  // `on`: the creature has the effect.
  void Set(double t, double value, bool on) {
    held_ = true, value_ = value, setAt_ = t, failedAt_ = -1.0;
    if (try_ || on != (effect_.Now() == HeldEffect::Look::kOn)) effect_.Tried(on);
  }
  // `left`: some of it may still be on the creature.
  void NotSet(double t, bool left) { held_ = left, failedAt_ = t, effect_.Gone(); }
  void TakenOff() { held_ = false, value_ = 0.0, failedAt_ = -1.0, effect_.Gone(); }
  void NotTakenOff(double t) { failedAt_ = t, effect_.Gone(); }

  bool Held() const { return held_; }
  bool JustLeft() const { return left_; }  // the last Step was the first outside the zone with the bonus
  BaseSpeed::End Why() const { return speed_.Why(); }
  HeldEffect::Look Effect() const { return effect_.Now(); }

 private:
  BaseSpeed speed_;
  HeldEffect effect_;
  bool held_ = false, left_ = false, try_ = false;
  double value_ = 0.0, setAt_ = 0.0, failedAt_ = -1.0;
};

// When the base speed stays off for the match: after kMax failed sets at least kApart match seconds apart, so that one
// bad tick counts once, whatever number of players it hit.
class SpeedFailures {
 public:
  static constexpr int kMax = 3;
  static constexpr double kApart = 1.0;
  void Failed(double t) {
    if (count_ && t - at_ < kApart) return;
    ++count_;
    at_ = t;
  }
  int Count() const { return count_; }
  bool Off() const { return count_ >= kMax; }

 private:
  int count_ = 0;
  double at_ = 0.0;
};

}  // namespace gms::mods
