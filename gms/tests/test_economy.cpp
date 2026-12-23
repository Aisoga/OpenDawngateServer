// A mod's economy rules (core/mods/economy_rules.h) and their place in a player kill's rewards (core/damage/kills.h
// TakedownRule). The numbers are the test mod tm_economy's, worked out in the comments.
#include <cmath>
#include <string>
#include <vector>

#include "core/damage/kills.h"
#include "core/damage/rules.h"
#include "core/mods/economy_rules.h"
#include "tests/check.h"

using namespace gms::mods;
using gms::damage::ComputePlayerKillRewards;
using gms::damage::DeathSeconds;
using gms::damage::FloatArray;
using gms::damage::KillOutcome;
using gms::damage::KillReceiver;
using gms::damage::PlayerKillRewards;
using gms::damage::PlayerKillTuning;
using gms::damage::TakedownRule;

namespace {
bool Near(double a, double b, double eps = 1e-3) { return std::fabs(a - b) <= eps; }

// server/testdata/mods/interface2/tm_economy, with lane minion and well worker factors of its own (interface 3, like
// interface3/tm_xpkinds: 1.25 and 0.75)
Economy Rules() {
  Economy e;
  e.majorCampXp = 0.7, e.otherCampXp = 0.9, e.takedownXp = 0.4;
  e.minionXp = 1.25, e.workerXp = 0.75;
  e.deathTimer = true, e.shorterBy = 6, e.shorterUntil = 4, e.shorterGone = 15;
  e.baseSpeed = true, e.speedBonus = 0.6, e.speedFade = 5, e.guardianFight = 3;
  e.vimPerLevel = 150;
  e.takedownVim = true, e.vimBase = 240, e.vimPerLevelAbove = 12, e.vimPerLevelBelow = 6, e.vimMin = 90, e.vimMax = 480;
  e.shutdownLevels = 9;
  return e;
}

// The game's RewardsTuning (the level multipliers for gold are 1.0 at every level difference).
const float kKillStreakGold[] = {300.f, 350.f, 400.f, 450.f, 500.f};
const float kDeathStreakGold[] = {300.f, 270.f, 189.f};
const float kOne[] = {1.f};
const float kLowerXp[] = {1.f, 0.9f, 0.675f, 0.506f, 0.38f};
const float kHigherXp[] = {1.f, 1.1f, 1.375f, 1.718f, 2.148f};
const float kXpShare[] = {1.f, 0.65f, 0.4333f, 0.325f, 0.26f};
const float kAssistShare[] = {0.7f};

PlayerKillTuning DataTuning() {
  PlayerKillTuning t;
  t.killStreakGold = {kKillStreakGold, 5};
  t.deathStreakGold = {kDeathStreakGold, 3};
  t.lowerLevelGold = {kOne, 1};
  t.higherLevelGold = {kOne, 1};
  t.lowerLevelXp = {kLowerXp, 5};
  t.higherLevelXp = {kHigherXp, 5};
  t.xpNearbyShare = {kXpShare, 5};
  t.assistShare = {kAssistShare, 1};
  t.firstBloodGold = 100.f;
  t.killXpPercent = 0.6f;
  return t;
}

// Player 5's death by player 0 with the assisters 1 and 2; all three at shaper level 3 as the victim.
KillOutcome Outcome(bool firstBlood) {
  KillOutcome o;
  o.victim = 5;
  o.killer = 0;
  o.assisters = {1, 2};
  o.victimKillStreak = 4;  // classic would pay 500
  o.firstBlood = firstBlood;
  return o;
}
std::vector<KillReceiver> Receivers() {
  std::vector<KillReceiver> rc(3);
  for (int i = 0; i < 3; ++i) rc[i].player = i, rc[i].level = 3;
  return rc;
}
}  // namespace

// M41: the factor by the victim's Noun name and NPC type, in XpFactor's order: a lane minion (Minion_*, whatever its
// type), a well worker (12), a major camp creature (7), any other camp creature (3), else classic's 1.
GMS_TEST(EconomyXpFactor) {
  const Economy e = Rules();
  const Economy classic;
  struct Case {
    int type;
    const char* noun;
    double want;  // with Rules()
  };
  const Case cases[] = {
      // SM_Map_v5's lane minions (types 0 and 1), with and without the asset's ".Noun"
      {0, "Minion_Mortal_Melee", 1.25},
      {1, "Minion_Mortal_Ranged", 1.25},
      {0, "Minion_Spirit_Melee", 1.25},
      {1, "Minion_Spirit_Ranged", 1.25},
      {1, "Minion_Spirit_Ranged.Noun", 1.25},
      {0, "Minion_Mortal_Melee.Noun", 1.25},
      // a Minion_ noun with a type nobody expects still counts as a lane minion
      {2, "Minion_Mortal_Melee", 1.25},
      {7, "Minion_Spirit_Melee", 1.25},
      {12, "Minion_Mortal_Ranged", 1.25},
      // the other lane agents, type 2: classic's (the user's "lane minions only")
      {2, "Strider_Mortal_Small", 1.0},
      {2, "Strider_Mortal_Large.Noun", 1.0},
      {2, "Strider_Spirit_Large", 1.0},
      {2, "Boar", 1.0},
      {2, "Flocklord", 1.0},
      {2, "Deer", 1.0},
      // a well worker, also when its noun couldn't be read
      {12, "Titan_Node_Follower", 0.75},
      {12, "Titan_Node_Follower.Noun", 0.75},
      {12, "?", 0.75},
      // the camps by type
      {7, "Fish_Major", 0.7},
      {7, "?", 0.7},
      {3, "Fish_Minor", 0.9},
      {3, "?", 0.9},
      // no rule: classic's; "Minion" without the underscore, a lower-case one, and an empty noun are no lane minions
      {0, "?", 1.0},
      {1, "", 1.0},
      {0, "Minion", 1.0},
      {0, "minion_Mortal_Melee", 1.0},
      {8, "?", 1.0},
  };
  for (const Case& c : cases) {
    CHECK_EQ(XpFactor(e, c.type, c.noun), c.want);
    CHECK_EQ(XpFactor(classic, c.type, c.noun), 1.0);  // without the block's numbers every case is classic's
  }
  for (int npc : {-1, 0, 1, 2, 4, 5, 6, 8, 9, 10, 11, 13, 14, 15, 16}) CHECK_EQ(XpFactor(e, npc, "?"), 1.0);
  for (int npc : {-1, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}) {
    CHECK_EQ(XpFactor(classic, npc, "?"), 1.0);
    CHECK_EQ(XpFactor(classic, npc, "Minion_Mortal_Melee"), 1.0);
  }
  // a Fish major's 240 XP alone: 168; shared by two of the area (0.65 each) 109.2
  const std::vector<gms::damage::Grant> g = gms::damage::SplitReward(
      gms::damage::kRewardArea, static_cast<float>(240 * XpFactor(e, 7, "?")), {0, 1}, 0, {0, 1}, kXpShare, 5, 0.f);
  CHECK_EQ(g.size(), static_cast<size_t>(2));
  CHECK(Near(g[0].amount, 109.2));
}

// M41: a lane minion's experience scaled before the split: every area share and the last hitter's part equal classic's
// split times the factor, whatever the reward type; with Economy() the split is classic's to the bit.
GMS_TEST(EconomyMinionSplit) {
  const Economy e = Rules();
  const double f = XpFactor(e, 0, "Minion_Mortal_Melee");
  CHECK_EQ(f, 1.25);
  const float classicXp = 60.f;  // an amount; the split doesn't care which
  const std::vector<int> area = {0, 1, 2}, team = {0, 1, 2, 3, 4};
  for (int type : {gms::damage::kRewardLastHit, gms::damage::kRewardArea, gms::damage::kRewardAreaAndLastHit,
                   gms::damage::kRewardTeam}) {
    for (float ratio : {0.f, 0.5f}) {
      const std::vector<gms::damage::Grant> base =
          gms::damage::SplitReward(type, classicXp, area, 1, team, kXpShare, 5, ratio);
      const std::vector<gms::damage::Grant> scaled =
          gms::damage::SplitReward(type, static_cast<float>(classicXp * f), area, 1, team, kXpShare, 5, ratio);
      const std::vector<gms::damage::Grant> same = gms::damage::SplitReward(
          type, static_cast<float>(classicXp * XpFactor(Economy(), 0, "Minion_Mortal_Melee")), area, 1, team, kXpShare, 5,
          ratio);
      CHECK(!base.empty());
      CHECK_EQ(scaled.size(), base.size());
      CHECK_EQ(same.size(), base.size());
      for (size_t i = 0; i < base.size() && i < scaled.size() && i < same.size(); ++i) {
        CHECK_EQ(scaled[i].player, base[i].player);
        CHECK_EQ(scaled[i].lastHit, base[i].lastHit);
        CHECK(Near(scaled[i].amount, base[i].amount * f, 1e-4));
        CHECK_EQ(same[i].amount, base[i].amount);
      }
    }
  }
  // the area with the last hit (ratio 0.5): three nearby share 0.4333 each, the last hitter 1 gets 0.5 in place of its
  // share: 60 x 1.25 = 75 -> 32.5 for players 0 and 2, 37.5 for the last hitter
  const std::vector<gms::damage::Grant> g = gms::damage::SplitReward(gms::damage::kRewardAreaAndLastHit,
                                                                     static_cast<float>(classicXp * f), area, 1, team,
                                                                     kXpShare, 5, 0.5f);
  CHECK_EQ(g.size(), static_cast<size_t>(3));
  if (g.size() == 3) {
    CHECK(Near(g[0].amount, 32.4975) && g[0].player == 0 && !g[0].lastHit);
    CHECK(Near(g[1].amount, 32.4975) && g[1].player == 2 && !g[1].lastHit);
    CHECK(Near(g[2].amount, 37.5) && g[2].player == 1 && g[2].lastHit);
  }
  // a well worker's 44 XP alone at 0.75: 33
  const std::vector<gms::damage::Grant> w = gms::damage::SplitReward(
      gms::damage::kRewardArea, static_cast<float>(44 * XpFactor(e, kNpcWorker, "Titan_Node_Follower")), {3}, 3, team,
      kXpShare, 5, 0.f);
  CHECK(w.size() == 1 && Near(w[0].amount, 33.0));
}

// The log's experience part: classic's factors, then Rules()'.
GMS_TEST(EconomyTextXp) {
  const std::string classic = EconomyText(Economy());
  CHECK(classic.rfind("xp major camps x1, other camps x1, minions x1, workers x1, takedowns x1; death timer classic", 0) == 0);
  const std::string rules = EconomyText(Rules());
  CHECK(rules.rfind("xp major camps x0.7, other camps x0.9, minions x1.25, workers x0.75, takedowns x0.4; death timer -6 s",
                    0) == 0);
}

GMS_TEST(EconomyDeathTimer) {
  const Economy e = Rules();
  CHECK_EQ(DeathTimerOff(e, -5), 6.0);       // before the match clock
  CHECK_EQ(DeathTimerOff(e, 0), 6.0);
  CHECK_EQ(DeathTimerOff(e, 4 * 60), 6.0);   // minute `until` still has it all
  CHECK(Near(DeathTimerOff(e, 9.5 * 60), 3.0, 1e-9));  // halfway from 4 to 15
  CHECK(Near(DeathTimerOff(e, 14 * 60), 6.0 / 11, 1e-9));
  CHECK_EQ(DeathTimerOff(e, 15 * 60), 0.0);  // minute `gone`
  CHECK_EQ(DeathTimerOff(e, 40 * 60), 0.0);
  // level 4 at minute 4: 15 + 2 + 5 = 22, less 6 = 16; at minute 9.5: 15 + 2 + 11.875 = 28.875, less 3
  CHECK(Near(DeathTimer(e, DeathSeconds(15.f, 0.5f, 1.25f, 4, 240), 240), 16.0));
  CHECK(Near(DeathTimer(e, DeathSeconds(15.f, 0.5f, 1.25f, 4, 570), 570), 25.875));
  // from `gone` on the game's own number, bit for bit
  const float classic = DeathSeconds(15.f, 0.5f, 1.25f, 4, 900);
  CHECK_EQ(DeathTimer(e, classic, 900), classic);
  // the floor: 6.5 - 6 = 0.5 and 3 - 6 both end at 1 s; exactly 7 - 6 = 1
  CHECK_EQ(DeathTimer(e, 6.5f, 0), 1.f);
  CHECK_EQ(DeathTimer(e, 3.f, 0), 1.f);
  CHECK_EQ(DeathTimer(e, 7.f, 0), 1.f);
  // until = gone: all of it before that minute, nothing from it on
  Economy step = e;
  step.shorterUntil = step.shorterGone = 10;
  CHECK_EQ(DeathTimerOff(step, 599.9), 6.0);
  CHECK_EQ(DeathTimerOff(step, 600), 0.0);
  CHECK_EQ(DeathTimer(Economy(), 22.f, 0), 22.f);  // no such rule
}

GMS_TEST(EconomyPowerLevel) {
  PowerItem bag[kPowerSlots];
  CHECK_EQ(PowerVim(bag, kPowerSlots), 0);  // no items
  CHECK_EQ(PowerLevel(0, 150), 0);
  bag[0].price = 380;   // a Basic
  bag[1].price = 1500;  // an Advanced: its whole price, the Basic in it included
  bag[3].price = 2700;  // a Legendary
  CHECK_EQ(PowerVim(bag, kPowerSlots), 4580);
  CHECK_EQ(PowerLevel(4580, 150), 30);  // 30.53, rounded down
  bag[4].price = 40, bag[4].category = 2, bag[4].consumable = true;  // a potion
  bag[5].price = 900, bag[5].category = 1;                           // a spell
  CHECK_EQ(PowerVim(bag, kPowerSlots), 4580);
  CHECK_EQ(PowerLevel(149, 150), 0);
  CHECK_EQ(PowerLevel(150, 150), 1);
  CHECK_EQ(PowerLevel(299, 150), 1);
  CHECK_EQ(PowerLevel(-1, 150), 0);   // no such player
  CHECK_EQ(PowerLevel(4580, 0), 0);   // no such rule
}

GMS_TEST(EconomyTakedownVim) {
  const Economy e = Rules();
  CHECK_EQ(TakedownVim(e, 10, 10), 240);
  CHECK_EQ(TakedownVim(e, 10, 14), 288);  // 4 above: 240 + 4 x 12
  CHECK_EQ(TakedownVim(e, 14, 10), 216);  // 4 below: 240 - 4 x 6
  CHECK_EQ(TakedownVim(e, 0, 20), 480);   // 240 + 240, exactly the maximum
  CHECK_EQ(TakedownVim(e, 0, 21), 480);   // 492 kept at the maximum
  CHECK_EQ(TakedownVim(e, 25, 0), 90);    // 240 - 150, exactly the minimum; a victim with no items
  CHECK_EQ(TakedownVim(e, 26, 0), 90);    // 84 kept at the minimum
  bool known = false;
  CHECK_EQ(KillVimFactor(300.f, &known), 1.f);
  CHECK(known);
  CHECK_EQ(KillVimFactor(450.f, &known), 1.5f);  // gold.kills 1.5
  CHECK_EQ(KillVimFactor(0.f, &known), 0.f);     // gold.kills 0: takedowns pay nothing
  CHECK(known);
  const float none = -1.f;
  CHECK_EQ(FloatArray().At(0, none), none);
  CHECK_EQ(KillVimFactor(none, &known), 1.f);  // an empty list says nothing: 1, and the host says so
  CHECK(!known);
}

GMS_TEST(EconomyShutdown) {
  const Economy e = Rules();
  CHECK(IsShutdown(e, 19, {10}));   // exactly 9 above
  CHECK(!IsShutdown(e, 18, {10}));
  // 10, 10 and 11: the average 10.33 isn't rounded, so 19 is 8.67 above and 20 is 9.67
  CHECK(!IsShutdown(e, 19, {10, 10, 11}));
  CHECK(IsShutdown(e, 20, {10, 10, 11}));
  CHECK(IsShutdown(e, 19, {8, 12}));  // the average 10, exactly 9 above
  CHECK(!IsShutdown(e, 0, {0}));      // nobody has items
  CHECK(!IsShutdown(e, 50, {}));      // no credited killer
  Economy none = e;
  none.takedownVim = false;
  CHECK(!IsShutdown(none, 50, {0}));
}

// The rule inside a player kill: each receiver's own bounty, the assisters' split, the role bonus and first blood as ever.
GMS_TEST(EconomyKillRewards) {
  const Economy e = Rules();
  const PlayerKillTuning t = DataTuning();
  std::vector<KillReceiver> rc = Receivers();
  rc[0].killGoldModifier = 1.5f;  // a Predator
  // power levels: the victim 14, the killer 10, the assisters 20 and 0
  const int level[] = {10, 20, 0};
  TakedownRule rule;
  rule.xpFactor = 0.4f;
  rule.vim = true;
  for (int i = 0; i < 3; ++i) rule.bounty[i] = static_cast<float>(TakedownVim(e, level[i], 14));
  // killer 240 + 48 = 288 and the role's half 144; assister 1: 240 - 36 = 204 x 0.7 / 2 = 71.4; assister 2: 240 + 168 = 408
  // x 0.7 / 2 = 142.8
  const PlayerKillRewards r = ComputePlayerKillRewards(t, Outcome(true), 3, 440.f, rc, &rule);
  CHECK_EQ(r.gold.size(), static_cast<size_t>(4));
  CHECK(Near(r.gold[0].amount, 288) && r.gold[0].lastHit && !r.gold[0].role);
  CHECK(Near(r.gold[1].amount, 144) && r.gold[1].role);
  CHECK(Near(r.gold[2].amount, 71.4) && r.gold[2].player == 1);
  CHECK(Near(r.gold[3].amount, 142.8) && r.gold[3].player == 2);
  CHECK_EQ(r.firstBloodGold, 100.f);
  // XP: 440 x 0.6 x 0.4 = 105.6, three takers at 0.4333 each, even levels: 45.756
  CHECK(Near(r.xpBase, 105.6));
  CHECK_EQ(r.xp.size(), static_cast<size_t>(3));
  for (const gms::damage::Grant& g : r.xp) CHECK(Near(g.amount, 45.756));
  // only the XP factor: the streak bounty (a streak of 4: 500) stays
  TakedownRule xpOnly;
  xpOnly.xpFactor = 0.4f;
  const PlayerKillRewards x = ComputePlayerKillRewards(t, Outcome(false), 3, 440.f, rc, &xpOnly);
  CHECK(Near(x.gold[0].amount, 500));
  CHECK(Near(x.gold[2].amount, 175));  // 500 x 0.7 / 2
  CHECK(Near(x.xpBase, 105.6));
  CHECK_EQ(x.firstBloodGold, 0.f);
  // gold.kills 0: a bounty of 0 for everybody, no grant at all (first blood's own list entry is 0 then too)
  TakedownRule free = rule;
  for (float& b : free.bounty) b = 0.f;
  CHECK(ComputePlayerKillRewards(t, Outcome(false), 3, 440.f, rc, &free).gold.empty());
  // takedowns 0: no XP at all, the vim stays
  rule.xpFactor = 0.f;
  CHECK(ComputePlayerKillRewards(t, Outcome(false), 3, 440.f, rc, &rule).xp.empty());
}

// The game's shaper-level multipliers for gold are 1.0 at every difference, so min and max hold for the killer's vim.
GMS_TEST(EconomyKillVimKeepsItsRange) {
  const Economy e = Rules();
  const PlayerKillTuning t = DataTuning();
  for (int killerLevel = 1; killerLevel <= 20; ++killerLevel)
    for (int victimLevel = 1; victimLevel <= 20; ++victimLevel)
      for (int power : {0, 60}) {  // the victim's power level 30: the maximum (480) and the minimum (90)
        TakedownRule rule;
        rule.vim = true;
        rule.bounty[0] = static_cast<float>(TakedownVim(e, power, 30));
        KillOutcome o = Outcome(false);
        o.assisters.clear();
        std::vector<KillReceiver> rc(1);
        rc[0].player = 0;
        rc[0].level = killerLevel;
        const PlayerKillRewards r = ComputePlayerKillRewards(t, o, victimLevel, 440.f, rc, &rule);
        CHECK_EQ(r.gold.size(), static_cast<size_t>(1));
        CHECK_EQ(r.gold[0].amount, power ? 90.f : 480.f);
      }
}

// Without a rule, and with one that says nothing, a kill pays the classic numbers.
GMS_TEST(EconomyNoRuleIsClassic) {
  const PlayerKillTuning t = DataTuning();
  const TakedownRule nothing;
  const PlayerKillRewards a = ComputePlayerKillRewards(t, Outcome(true), 3, 440.f, Receivers());
  const PlayerKillRewards b = ComputePlayerKillRewards(t, Outcome(true), 3, 440.f, Receivers(), &nothing);
  CHECK_EQ(a.gold.size(), b.gold.size());
  CHECK_EQ(a.xp.size(), b.xp.size());
  for (size_t i = 0; i < a.gold.size() && i < b.gold.size(); ++i) CHECK_EQ(a.gold[i].amount, b.gold[i].amount);
  for (size_t i = 0; i < a.xp.size() && i < b.xp.size(); ++i) CHECK_EQ(a.xp[i].amount, b.xp[i].amount);
  CHECK(Near(a.gold[0].amount, 500));
}

GMS_TEST(EconomyBaseSpeedFades) {
  const Economy e = Rules();
  BaseSpeed s;
  CHECK_EQ(s.Step(e, 0, true, false, false), 0.0);   // never in the zone
  CHECK_EQ(s.Step(e, 10, true, true, false), 0.6);   // in it: the full bonus, as long as it stays
  CHECK_EQ(s.Step(e, 90, true, true, false), 0.6);
  CHECK_EQ(s.Step(e, 100, true, false, false), 0.6);  // the tick it left
  CHECK(Near(s.Step(e, 101, true, false, false), 0.48, 1e-9));   // 1 of 5 s: 0.6 x 0.8
  CHECK(Near(s.Step(e, 102.5, true, false, false), 0.3, 1e-9));
  CHECK_EQ(s.Step(e, 103, true, true, false), 0.6);   // back in: full again
  CHECK_EQ(s.Step(e, 104, true, false, false), 0.6);
  CHECK_EQ(s.Step(e, 109, true, false, false), 0.0);  // 5 s later
  CHECK_EQ(s.Step(e, 109.1, true, false, false), 0.0);
  // fade 0 ends at the edge; no rule, no bonus
  Economy edge = e;
  edge.speedFade = 0;
  BaseSpeed s2;
  CHECK_EQ(s2.Step(edge, 1, true, true, false), 0.6);
  CHECK_EQ(s2.Step(edge, 2, true, false, false), 0.0);
  BaseSpeed s3;
  CHECK_EQ(s3.Step(Economy(), 1, true, true, false), 0.0);
}

GMS_TEST(EconomyBaseSpeedDamage) {
  const Economy e = Rules();
  // outside: gone until the next visit, also when the fade would still run
  BaseSpeed s;
  s.Step(e, 10, true, true, false);
  s.Step(e, 11, true, false, false);
  s.Hurt(12);
  CHECK_EQ(s.Step(e, 12, true, false, false), 0.0);
  CHECK_EQ(s.Step(e, 15.5, true, false, false), 0.0);  // calm for 3.5 s, but outside
  CHECK_EQ(s.Step(e, 16, true, true, false), 0.6);     // the next visit
  // inside: back after 3 s without damage; a burn's every tick starts the 3 s again
  s.Hurt(20);
  CHECK_EQ(s.Step(e, 20, true, true, false), 0.0);
  CHECK_EQ(s.Step(e, 21, true, true, false), 0.0);
  s.Hurt(22);
  CHECK_EQ(s.Step(e, 23.5, true, true, false), 0.0);  // 3.5 s after the first hit, 1.5 after the second
  CHECK_EQ(s.Step(e, 24.9, true, true, false), 0.0);
  CHECK_EQ(s.Step(e, 25, true, true, false), 0.6);    // 3 s after the second
  // hit inside and gone before the 3 s: nothing to take along
  s.Hurt(30);
  s.Step(e, 30, true, true, false);
  CHECK_EQ(s.Step(e, 31, true, false, false), 0.0);
  CHECK_EQ(s.Step(e, 34, true, false, false), 0.0);
}

// What the host does, tick by tick (30 a second), as in a live session: the player leaves at 47.95 s, the last step of the
// fade is set at 49.98 s, the hit lands at 50.03 s. The bonus comes off in the next tick, for that reason. The host used to
// hold it frozen until a second after the last step and then call it faded out.
GMS_TEST(EconomyHeldSpeedComesOffAtOnce) {
  using Do = HeldSpeed::Do;
  using End = BaseSpeed::End;
  const Economy e = Rules();
  HeldSpeed s;
  double v = 0.0;
  bool fx = false;
  const auto tick = [&](double t, bool alive, bool zone, bool guardian, bool hurt) {
    const Do d = s.Step(e, t, alive, zone, guardian, hurt, true, &v, &fx);
    if (d == Do::kSet) s.Set(t, v, true);
    if (d == Do::kTakeOff) s.TakenOff();
    return d;
  };
  CHECK(tick(44.05, true, true, false, false) == Do::kSet);
  CHECK_EQ(v, 0.6);
  CHECK(tick(44.08, true, true, false, false) == Do::kNothing);  // nothing to change while it stands there
  CHECK(tick(47.95, true, false, false, false) == Do::kSet);     // the first tick outside
  CHECK(s.JustLeft());
  CHECK(tick(48.05, true, false, false, false) == Do::kNothing);  // not every tick
  CHECK(tick(48.2, true, false, false, false) == Do::kSet);       // 0.25 s later: 0.6 x 4.75 / 5
  CHECK(Near(v, 0.57, 1e-9));
  CHECK(tick(49.98, true, false, false, false) == Do::kSet);
  CHECK(tick(50.06, true, false, false, true) == Do::kTakeOff);  // 0.08 s after the last step
  CHECK(s.Why() == End::kDamage);
  CHECK(!s.Held());
  CHECK(tick(50.10, true, false, false, false) == Do::kNothing);
  // each other end, also right after a step
  tick(60, true, true, false, false);
  tick(61, true, false, false, false);
  CHECK(tick(61.05, true, false, true, false) == Do::kTakeOff);
  CHECK(s.Why() == End::kGuardian);
  tick(70, true, true, false, false);
  CHECK(tick(70.03, false, true, false, true) == Do::kTakeOff);  // killed: the hit and the death in one tick
  CHECK(s.Why() == End::kDeath);
  tick(80, true, true, false, false);
  CHECK(tick(80.03, false, true, false, false) == Do::kTakeOff);
  CHECK(s.Why() == End::kDeath);
  tick(90, true, true, false, false);
  tick(91, true, false, false, false);
  tick(95.9, true, false, false, false);
  CHECK(tick(96, true, false, false, false) == Do::kTakeOff);
  CHECK(s.Why() == End::kFaded);
  // one that couldn't be taken off: again after a second
  CHECK(tick(100, true, true, false, false) == Do::kSet);
  CHECK(s.Step(e, 101, true, true, false, true, true, &v, &fx) == Do::kTakeOff);
  s.NotTakenOff(101);
  CHECK(s.Step(e, 101.5, true, true, false, false, true, &v, &fx) == Do::kNothing);
  CHECK(s.Held());
  CHECK(s.Step(e, 102, true, true, false, false, true, &v, &fx) == Do::kTakeOff);
}

// The effect belongs to the bonus: tried at every start, whenever the last try was. The host used to stamp the try at every
// set, so a bonus back within 5 s of the last one ran without the effect, and its whole fade too.
GMS_TEST(EconomyEffectComesWithEveryBonus) {
  using Do = HeldSpeed::Do;
  using Look = HeldEffect::Look;
  const Economy e = Rules();
  HeldSpeed s;
  double v = 0.0;
  bool fx = false;
  // `made`: the game attaches the effect when asked
  const auto tick = [&](double t, bool zone, bool hurt, bool slot, bool made) {
    const Do d = s.Step(e, t, true, zone, false, hurt, slot, &v, &fx);
    if (d == Do::kSet) s.Set(t, v, s.Effect() == Look::kOn || (fx && made));
    if (d == Do::kTakeOff) s.TakenOff();
    return d;
  };
  // in, hit half a second later, back after 3 s without damage, out at once: on all the time
  CHECK(tick(10, true, false, true, true) == Do::kSet);
  CHECK(fx);
  CHECK(s.Effect() == Look::kOn);
  CHECK(tick(10.5, true, true, true, true) == Do::kTakeOff);
  CHECK(s.Effect() == Look::kNotTried);
  CHECK(tick(13.4, true, false, true, true) == Do::kNothing);
  CHECK(tick(13.5, true, false, true, true) == Do::kSet);
  CHECK(fx);
  CHECK(s.Effect() == Look::kOn);
  for (double t = 13.6; t < 18.5; t += 0.1) {
    tick(t, false, false, true, true);
    CHECK(s.Effect() == Look::kOn);
    CHECK(!fx);  // attached once
  }
  CHECK(tick(18.7, false, false, true, true) == Do::kTakeOff);
  // no free slot at the start; one is free during the fade: tried 5 s after the refusal, not at each step
  CHECK(tick(30, true, false, false, true) == Do::kSet);  // the bonus runs without it
  CHECK(!fx);
  CHECK(s.Held());
  CHECK(s.Effect() == Look::kNoSlot);
  CHECK(tick(31, false, false, true, true) == Do::kSet);
  CHECK(!fx);
  CHECK(tick(34.9, false, false, true, true) == Do::kSet);
  CHECK(!fx);
  CHECK(s.Effect() == Look::kNoSlot);
  CHECK(tick(35, false, false, true, true) == Do::kSet);  // 0.1 s after the last step of the fade: for the effect
  CHECK(fx);
  CHECK(s.Effect() == Look::kOn);
  CHECK(tick(36, false, false, true, true) == Do::kTakeOff);
  // refused by the game: again every 5 s while the bonus stands still
  CHECK(tick(40, true, false, true, false) == Do::kSet);
  CHECK(s.Effect() == Look::kRefused);
  CHECK(tick(44.9, true, false, true, true) == Do::kNothing);
  CHECK(tick(45, true, false, true, false) == Do::kSet);
  CHECK_EQ(v, 0.6);
  CHECK(tick(49, true, false, true, true) == Do::kNothing);
  CHECK(tick(50, true, false, true, true) == Do::kSet);
  CHECK(s.Effect() == Look::kOn);
}

GMS_TEST(EconomySpeedEffectByShaper) {
  const std::string feet = kSpeedEffect, streaks = "status_hasted.ServerEventDef";
  CHECK(feet != streaks);
  for (const char* n : {"creature", "creature.Noun", "Creature.Noun", "creature_battle.Noun", "creature_infernal", "creature_mod_tm_x.Noun"})
    CHECK_EQ(std::string(SpeedEffect(n)), streaks);  // Vex: no leg_3_R_1 and leg_3_L_1
  for (const char* n : {"alpha.Noun", "shadow_assassin.Noun", "shadowassassin_other", "creatures.Noun", "creatur", ""})
    CHECK_EQ(std::string(SpeedEffect(n)), feet);
}

GMS_TEST(EconomyFailedSetLeavesNothing) {
  using Do = HeldSpeed::Do;
  using Look = HeldEffect::Look;
  const Economy e = Rules();
  double v = 0.0;
  bool fx = false;
  // nothing left on the creature: not held, tried again a second later as a new start, with the effect
  HeldSpeed s;
  CHECK(s.Step(e, 10, true, true, false, false, true, &v, &fx) == Do::kSet);
  s.NotSet(10, false);
  CHECK(!s.Held());
  CHECK(s.Effect() == Look::kNotTried);
  CHECK(s.Step(e, 10.9, true, true, false, false, true, &v, &fx) == Do::kNothing);
  CHECK(s.Step(e, 11, true, true, false, false, true, &v, &fx) == Do::kSet);
  CHECK(fx);
  // something may be left: held, so that the bonus's end takes it off
  s.NotSet(11, true);
  CHECK(s.Held());
  CHECK(s.Step(e, 11.5, true, true, false, true, true, &v, &fx) == Do::kNothing);  // hit meanwhile
  CHECK(s.Step(e, 12, true, true, false, false, true, &v, &fx) == Do::kTakeOff);
  CHECK(s.Why() == BaseSpeed::End::kDamage);
  s.TakenOff();
  // and one still due is set again, also at an unchanged value
  CHECK(s.Step(e, 20, true, true, false, false, true, &v, &fx) == Do::kSet);
  s.Set(20, v, true);
  CHECK(s.Step(e, 21, true, false, false, false, true, &v, &fx) == Do::kSet);
  s.NotSet(21, true);
  CHECK(s.Step(e, 21.5, true, true, false, false, true, &v, &fx) == Do::kNothing);
  CHECK(s.Step(e, 22, true, true, false, false, true, &v, &fx) == Do::kSet);
  CHECK_EQ(v, 0.6);
  // a tick that fails for ten players counts once; the third failure, each a second apart, is the last
  SpeedFailures f;
  for (int i = 0; i < 10; ++i) f.Failed(5);
  CHECK_EQ(f.Count(), 1);
  f.Failed(5.5);
  CHECK_EQ(f.Count(), 1);
  f.Failed(6);
  CHECK(!f.Off());
  f.Failed(6.9);
  CHECK(!f.Off());
  f.Failed(7);
  CHECK(f.Off());
}

GMS_TEST(EconomyBaseSpeedGuardianAndDeath) {
  const Economy e = Rules();
  GuardianFight g;
  CHECK(!g.Fighting(e, 0));  // it never fought
  g.Note(50);
  CHECK(g.Fighting(e, 50));
  CHECK(g.Fighting(e, 53));  // exactly `guardian` seconds later
  CHECK(!g.Fighting(e, 53.1));
  Economy never = e;
  never.guardianFight = 0;
  CHECK(!g.Fighting(never, 50));
  // it ends a fade for good, refuses the zone while it lasts, and gives it back to who still stands there
  BaseSpeed s;
  s.Step(e, 49, true, true, false);
  CHECK_EQ(s.Step(e, 50, true, true, true), 0.0);
  CHECK_EQ(s.Step(e, 53.1, true, true, false), 0.6);
  CHECK_EQ(s.Step(e, 54, true, false, false), 0.6);
  CHECK_EQ(s.Step(e, 55, true, false, true), 0.0);
  CHECK_EQ(s.Step(e, 56, true, false, false), 0.0);
  // a death ends it; the respawn in the zone is a new visit, whatever hit before
  BaseSpeed d;
  d.Step(e, 60, true, true, false);
  d.Hurt(61);
  CHECK_EQ(d.Step(e, 61, false, true, false), 0.0);
  CHECK_EQ(d.Step(e, 62, true, true, false), 0.6);
  CHECK_EQ(d.Step(e, 63, false, false, false), 0.0);
  CHECK_EQ(d.Step(e, 64, true, false, false), 0.0);
}
