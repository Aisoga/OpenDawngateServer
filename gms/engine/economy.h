// A mod's economy block on the match host (the rules: core/mods/economy_rules.h, engine-free): experience factors, the
// shorter death timer, the base speed, the power level, takedown vim and the shutdown line.
//
// Start arms it (mods::Start, only for a mod with the block). Every hook in death.cpp, damage.cpp and match.cpp tests
// Active() first, so any other game runs the classic code alone.
//   - death.cpp asks XpFactor, DeathTimer, and for a player kill JudgeKill (the levels once, at the killing blow) and
//     KillRule;
//   - damage.cpp reports every hit (OnHit, also one an immune Guardian takes: the game's own combat tracker never sees
//     those) and what a shaper took (OnDamaged);
//   - match.cpp ticks: the power levels once a second (logged on a change), the base speed every tick.
// The base speed is held by the host itself: a MovementSpeedPercentIncrease attribute modifier and the attached effect
// on the creature (economy_rules.h SpeedEffect), through one Lua chunk; no ability modifier, so no script or record a
// client could lack. The effect is seen on the player's own client, standing and walking; that other players and a client that rejoins get them like any other
// attribute and effect slot is expected, not tested.
#pragma once

#include <cstddef>
#include <cstdint>
#include <string>

#include "core/damage/kills.h"
#include "core/mods/economy.h"

namespace economy {

extern bool g_active;
inline bool Active() { return g_active; }

// createGame's mod has the block (range-checked): its rules from now on.
void Start(const gms::mods::Economy& rules);

// The factor on an NPC's XP by its type (nNPCType) and its Noun name (core/mods/economy_rules.h XpFactor; "?" or null: by
// the type alone); counts the lane minions, workers and camp creatures for the match's stats line.
float XpFactor(int npcType, const char* noun);
// The death timer with the mod's seconds off; `line` gets the log's note.
float DeathTimer(float seconds, double matchSeconds, std::string* line);

// A player's power level now (0 without the rule or the player).
int PowerLevel(int player);

// What a player kill is judged by, read once, so that the shutdown line and the vim agree.
struct KillJudgement {
  bool read = false;
  int level[gms::damage::kMaxPlayers] = {};
  bool shutdown = false;
};
// The mod pays takedowns by power level, so the levels decide the shutdown line too.
bool JudgesShutdowns();
KillJudgement JudgeKill(const gms::damage::KillOutcome& o);
// The rule for ComputePlayerKillRewards. `firstKillStreakGold`: playerKillStreakGold's first entry (gold.kills), negative for
// an empty list.
gms::damage::TakedownRule KillRule(const gms::damage::KillOutcome& o, const KillJudgement& j, float firstKillStreakGold);
// One log line per receiver: both levels, the bounty, the vim paid (role bonus included, first blood not).
void LogKill(const gms::damage::KillOutcome& o, const KillJudgement& j, const gms::damage::TakedownRule& rule,
             const gms::damage::PlayerKillRewards& r);

// Every hit before the Immune test: the Guardians' fights.
void OnHit(std::uint32_t attackerId, std::uint32_t targetId, bool sameTeam);
// A hit that took health or shield from `target` (not a self-inflicted one, not a teammate's).
void OnDamaged(void* target);

// Every tick of a running match, and once more after its end (`ended`: the bonus comes off everyone).
void Tick(void* sim, double matchSeconds, bool ended);

// False without the block.
bool FormatStats(char* buf, std::size_t size);

}  // namespace economy
