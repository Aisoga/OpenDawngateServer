// A mod's economy block on the match host; see economy.h and core/mods/economy_rules.h.
#include "economy.h"

#include <windows.h>

#include <cmath>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <vector>

#include "core/matchflow/mapfix.h"
#include "core/mods/economy_rules.h"
#include "game.h"
#include "log.h"
#include "match.h"
#include "mods.h"
#include "permanent.h"
#include "powerboard.h"

using namespace game;
namespace gm = gms::mods;
namespace dmg = gms::damage;

namespace economy {

bool g_active = false;

namespace {

constexpr int kSeats = dmg::kMaxPlayers;
constexpr double kNearbyZone = 40.0;      // a base without a regeneration zone: this far around its base object
constexpr int kZoneTries = 5;             // once a second, for the regeneration to start
constexpr int kSweepTicks = 30;           // between two tries to take off what is left at the base speed's end for everybody

gm::Economy g_rules;
void* g_sim;
double g_t = 0.0;

struct Seat {
  std::uint32_t creature = 0;
  const char* fx = gm::kSpeedEffect;  // the effect this shaper shows
  gm::HeldSpeed speed;      // the rule, and what of the bonus and its effect is on the creature
  int power = -1;           // the power level last logged
  bool hurt = false;        // a hit since the last tick
};
Seat g_seat[kSeats];
gm::GuardianFight g_fight[3];  // by team
bool g_fighting[3];

struct Zone {
  bool known = false;
  float x = 0.f, y = 0.f, radius = 0.f;
  std::uint32_t id = 0;
  const char* what = "none";
};
Zone g_zone[3];
bool g_zonesRead, g_loaded, g_endDone, g_factorLogged;
gm::SpeedFailures g_failures;
bool g_sweeping;       // the base speed has ended for everybody: the seats still to clear, why, the ticks to the next try
bool g_sweep[kSeats];
const char* g_sweepWhy = "";
int g_sweepWait;
int g_zoneTries;
double g_zoneTriedAt;
double g_powerAt = -1.0;

struct Stats {
  unsigned campMajor = 0, campOther = 0, minions = 0, workers = 0, timers = 0, takedowns = 0, shutdowns = 0, zoneStarts = 0, fades = 0, hurtEnds = 0,
           guardianEnds = 0, sets = 0, setFailures = 0, clearFailures = 0, effects = 0, effectsRefused = 0, exceptions = 0;
} g_st;

DWORD SehNote(EXCEPTION_POINTERS* ep, const char* what) {
  if (++g_st.exceptions <= 20)
    Log("EXCEPTION in economy (%s): code %08lX at %08lX", what, ep->ExceptionRecord->ExceptionCode,
        reinterpret_cast<DWORD>(ep->ExceptionRecord->ExceptionAddress));
  return EXCEPTION_EXECUTE_HANDLER;
}

// A Lua chunk on the server's lua_State under lua_pcall; its string result (or the error) in `out`.
bool SehRunLua(const char* chunk, const char* name, char* out, unsigned cap) {
  __try {
    out[0] = 0;
    void* L = Field<void*>(static_cast<char*>(g_sim) + sim::kLua, luasim::kLuaState);
    const int top = LuaGetTop(L);
    int rc = LuaLoadBuffer(L, chunk, static_cast<unsigned>(std::strlen(chunk)), name);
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

// ---- the players ------------------------------------------------------------------------------------------------

struct SeatFacts {
  bool present = false;
  std::uint32_t creature = 0;
  int team = 0;
  bool alive = false;
  float x = 0.f, y = 0.f, footprint = 0.f;
  bool freeSlot = false;  // an attached-effect slot is free
};

bool SehSeat(int seat, SeatFacts* f) {
  __try {
    void* p = GetPlayerByIndex(g_sim, static_cast<unsigned>(seat));
    if (!p) return false;
    f->present = true;
    f->team = Field<unsigned char>(p, player::kTeam);
    f->creature = Field<std::uint32_t>(p, player::kCurrentCreature);
    char* o = f->creature ? static_cast<char*>(GetObjectById(f->creature)) : nullptr;
    if (!o) {
      f->creature = 0;
      return true;
    }
    char* cd = Field<char*>(o, combatant::kOfObject);
    f->alive = cd && Field<float>(cd, combatant::kHitPoints) > 0.f;
    f->x = Field<float>(o, gobj::kPosition);
    f->y = Field<float>(o, gobj::kPosition + 4);
    f->footprint = FootprintRadius(o);
    for (int i = 0; i < kNumAttachedEffects && !f->freeSlot; ++i)
      f->freeSlot = !Field<void*>(o + kAttachedEffects + i * kAttachedEffectSize, kAttachedEffectAsset);
    return true;
  } __except (SehNote(GetExceptionInformation(), "a seat")) {
    return false;
  }
}

// The name of the creature's Noun; "" when it can't be read.
void SehNounName(std::uint32_t creature, char* out, unsigned cap) {
  out[0] = 0;
  __try {
    void* o = GetObjectById(creature);
    void* noun = o ? Field<void*>(o, gobj::kNoun) : nullptr;
    const char* s = noun ? *static_cast<const char**>(noun) : nullptr;
    unsigned k = 0;
    for (; s && s[k] && k + 1 < cap; ++k) out[k] = s[k];
    out[k] = 0;
  } __except (SehNote(GetExceptionInformation(), "a noun's name")) {
    out[0] = 0;
  }
}

bool SehItems(int seat, gm::PowerItem* out) {
  __try {
    char* p = static_cast<char*>(GetPlayerByIndex(g_sim, static_cast<unsigned>(seat)));
    if (!p) return false;
    for (int i = 0; i < gm::kPowerSlots; ++i) {
      void* a = Field<void*>(p, player::kItems + static_cast<unsigned>(i) * player::kItemSize);
      char* d = a ? Field<char*>(a, asset::kData) : nullptr;
      if (!d) continue;
      out[i].price = Field<int>(d, itemdata::kCost);
      out[i].category = Field<int>(d, itemdata::kCategory);
      out[i].consumable = Field<unsigned char>(d, itemdata::kConsumable) != 0;
    }
    return true;
  } __except (SehNote(GetExceptionInformation(), "the items")) {
    return false;
  }
}

// The vim a player has in slots 0-5 and put into permanent stats; -1 without the player.
int InvestedVim(int seat) {
  gm::PowerItem items[gm::kPowerSlots];
  return SehItems(seat, items) ? gm::PowerVim(items, gm::kPowerSlots) + permanent::Vim(seat) : -1;
}

void PowerLevels() {
  if (!g_rules.vimPerLevel || (g_powerAt >= 0.0 && g_t - g_powerAt < 1.0)) return;
  g_powerAt = g_t;
  for (int i = 0; i < kSeats; ++i) {
    const int vim = InvestedVim(i);
    if (vim < 0) continue;
    const int level = gm::PowerLevel(vim, g_rules.vimPerLevel);
    if (level == g_seat[i].power) continue;
    Log("economy: player %d's power level %d -> %d at match %.2f s (%d vim of items / %d)", i,
        g_seat[i].power < 0 ? 0 : g_seat[i].power, level, g_t, vim, g_rules.vimPerLevel);
    g_seat[i].power = level;
  }
}

// ---- the base zones ---------------------------------------------------------------------------------------------

// Whether the object has a live (not ending) instance of the modifier.
bool HasLive(void* object, std::uint32_t guid) {
  void* st = FindStaticAbility(guid);
  char* c = st ? Field<char*>(object, obj::kAbilityData) : nullptr;
  if (!c) return false;
  for (const std::uint32_t* p = Field<const std::uint32_t*>(c, container::kModifiersBegin);
       p && p != Field<const std::uint32_t*>(c, container::kModifiersEnd); ++p) {
    void* in = GetInstance(*p);
    if (in && Field<void*>(in, inst::kStatic) == st && !Field<unsigned char>(in, inst::kEndPending)) return true;
  }
  return false;
}

void SehPlace(void* object, Zone* z) {
  z->known = true;
  z->id = Field<std::uint32_t>(object, gobj::kId);
  z->x = Field<float>(object, gobj::kPosition);
  z->y = Field<float>(object, gobj::kPosition + 4);
}

// Each team's zone is where its regeneration runs: the object with modifier_base_regen (SM_Map_v5's and the swapped
// MM_Map_v3's, 40 units) or MM_Map_v3's own modifier_MM_base_regen (16 units); else the team's base object.
bool SehFindZones(std::uint32_t regen, std::uint32_t mmRegen, float radius, float mmRadius, bool fallback) {
  __try {
    void* om = Field<void*>(g_sim, sim::kObjectManager);
    int it = ObjMgrIterBegin(om);
    for (void* o = ObjMgrIterNext(om, &it); o; o = ObjMgrIterNext(om, &it)) {
      const int team = Field<unsigned char>(o, gobj::kTeam);
      if ((team != 1 && team != 2) || g_zone[team].known || Field<unsigned char>(o, gobj::kPendingDelete)) continue;
      const bool sm = HasLive(o, regen);
      if (!sm && !HasLive(o, mmRegen)) continue;
      SehPlace(o, &g_zone[team]);
      g_zone[team].radius = sm ? radius : mmRadius;
      g_zone[team].what = sm ? "modifier_base_regen" : "modifier_MM_base_regen";
    }
    for (unsigned team = 1; fallback && team <= 2; ++team) {
      void* base = g_zone[team].known ? nullptr : Field<void*>(g_sim, kSimBaseObjects + team * 4u);
      if (!base) continue;
      SehPlace(base, &g_zone[team]);
      g_zone[team].radius = static_cast<float>(kNearbyZone);
      g_zone[team].what = "no regeneration zone on this map: the base object";
    }
    return true;
  } __except (SehNote(GetExceptionInformation(), "the base zones")) {
    return false;
  }
}

// Once a second until both regenerations run, at most kZoneTries times; then a base without one gets the fallback.
void FindZones() {
  if (g_zoneTries && g_t - g_zoneTriedAt < 1.0) return;
  g_zoneTriedAt = g_t;
  const bool last = ++g_zoneTries >= kZoneTries;
  static const char kRadii[] =
      "local a, b = modifier_base_regen, modifier_MM_base_regen "
      "return tostring(a and a.regenRadius or 0) .. ' ' .. tostring(b and b.radius and b.radius[1] or 0)";
  char out[128];
  double r = 0.0, mm = 0.0;
  if (!SehRunLua(kRadii, "dgsim economy (radii)", out, sizeof out) || std::sscanf(out, "%lf %lf", &r, &mm) != 2)
    Log("economy: the base zones' radii not read (%s); 40 and 16 units", out);
  if (!(r > 0.0)) r = 40.0;
  if (!(mm > 0.0)) mm = 16.0;
  SehFindZones(gms::mapfix::ModifierGuid("modifier_base_regen"), gms::mapfix::ModifierGuid("modifier_MM_base_regen"),
               static_cast<float>(r), static_cast<float>(mm), last);
  g_zonesRead = last || (g_zone[1].known && g_zone[2].known);
  if (!g_zonesRead) return;
  for (int team = 1; team <= 2; ++team) {
    const Zone& z = g_zone[team];
    if (z.known)
      Log("economy: team %d's base zone: %.0f units around %08X at (%.1f, %.1f) (%s)", team, z.radius, z.id, z.x, z.y, z.what);
    else
      Log("economy: team %d has no base zone and no base object on this map: no base speed for it", team);
  }
}

// In the team's own zone, its edge at the creature's footprint, as a body meets the zone's trigger sphere.
bool InZone(const SeatFacts& f) {
  if (f.team != 1 && f.team != 2) return false;
  const Zone& z = g_zone[f.team];
  return z.known && std::hypot(f.x - z.x, f.y - z.y) <= z.radius + f.footprint;
}

// ---- the bonus on the creature ----------------------------------------------------------------------------------

// The host's side table dgsim_economy: per seat the creature, the attribute modifier's and the effect's handles.
//   Set(seat, creature, value, effect, name): the attribute modifier replaced (removed and added, as the game's
//     AttributeInterpolate does); effect true attaches the effect `name` when none is, and an error there only leaves the
//     bonus without it. Answers "ok <effect handle> <the effect's error>"; an error means the attribute part failed.
//   Clear(seat, creature): takes off whatever the table knows, each part on its own. Answers "ok" when nothing is left,
//     else the errors; what is left stays in the table for the next call.
const char kLibrary[] =
    "dgsim_economy = { s = {} } "
    "function dgsim_economy.Set(seat, id, v, fx, name) "
    "  local o, s, why = nUtil.ToGUID(id), dgsim_economy.s[seat], '' "
    "  if s == nil or s.id ~= id then s = { id = id } dgsim_economy.s[seat] = s end "
    "  if s.a ~= nil then nAttribute.RemoveAttributeModifier(o, s.a) s.a = nil end "
    "  s.a = nAttribute.AddAttributeModifier(o, nAttributeType.MovementSpeedPercentIncrease, v, nAttributeOp.kAdd) "
    "  if s.a == nil then error('no attribute modifier') end "
    "  if fx and s.e == nil then "
    "    local ok, e = pcall(function() return nEffect.CreateEffect(true, nUtil.GetAsset(name), o, kZeroVector, "
    "      kZeroVector, o, nGameObject.GetTeam(o), 0, kObjIDNone, kZeroVector, 0) end) "
    "    if not ok then why = tostring(e) elseif e ~= nil and e ~= 0 then s.e = e end "
    "  end "
    "  return 'ok ' .. tostring(s.e or 0) .. ' ' .. why "
    "end "
    "function dgsim_economy.Clear(seat, id) "
    "  local o, s, why = nUtil.ToGUID(id), dgsim_economy.s[seat], '' "
    "  if s ~= nil and s.id == id then "
    "    if s.a ~= nil then "
    "      local ok, e = pcall(function() nAttribute.RemoveAttributeModifier(o, s.a) end) "
    "      if ok then s.a = nil else why = why .. tostring(e) .. ' ' end "
    "    end "
    "    if s.e ~= nil then "
    "      local ok, e = pcall(function() nEffect.DestroyEffect(o, false, s.e) end) "
    "      if ok then s.e = nil else why = why .. tostring(e) .. ' ' end "
    "    end "
    "    if s.a ~= nil or s.e ~= nil then return 'left: ' .. why end "
    "  end "
    "  dgsim_economy.s[seat] = nil "
    "  return 'ok' "
    "end "
    "return 'ok'";

// Nothing of the bonus or its effect is on the creature any more; false (logged) when something may be.
bool Clear(int seat, std::uint32_t creature) {
  if (!g_loaded || !creature) return true;  // without the library nothing was ever set
  char chunk[96], out[256];
  std::snprintf(chunk, sizeof chunk, "return dgsim_economy.Clear(%d, '0x%08X')", seat, creature);
  if (SehRunLua(chunk, "dgsim economy clear", out, sizeof out) && std::strcmp(out, "ok") == 0) return true;
  if (++g_st.clearFailures <= 20)
    Log("economy: player %d's base speed on %08X not taken off, tried again (%s)", seat, creature, out);
  return false;
}

// The whole bonus or nothing: false (logged) after a failed attribute part, whose rest is cleared at once (*left: that
// failed too). *effect: the creature has the effect; without it `why` may hold the error.
bool Set(int seat, std::uint32_t creature, double value, bool wantEffect, bool* effect, bool* left, std::string* why) {
  char chunk[240], out[256];
  out[0] = 0;
  if (!g_loaded) {
    g_loaded = SehRunLua(kLibrary, "dgsim economy", out, sizeof out) && std::strcmp(out, "ok") == 0;
    if (!g_loaded) Log("economy: the base speed's Lua part did not load: %s", out);
  }
  if (g_loaded) {
    std::snprintf(chunk, sizeof chunk, "return dgsim_economy.Set(%d, '0x%08X', %.4f, %s, '%s')", seat, creature, value,
                  wantEffect ? "true" : "false", g_seat[seat].fx);
    if (SehRunLua(chunk, "dgsim economy set", out, sizeof out) && std::strncmp(out, "ok ", 3) == 0) {
      ++g_st.sets;
      *effect = std::strncmp(out + 3, "0 ", 2) != 0;
      const char* error = std::strchr(out + 3, ' ');
      *why = error ? error + 1 : "";
      return true;
    }
  }
  ++g_st.setFailures;
  const int before = g_failures.Count();
  g_failures.Failed(g_t);
  if (g_failures.Count() != before)
    Log("economy: player %d's base speed on %08X not set at match %.2f s, failure %d of %d (%s)", seat, creature, g_t,
        g_failures.Count(), gm::SpeedFailures::kMax, out);
  *left = !Clear(seat, creature);
  return false;
}

void Ended(int seat, const char* why) {
  Log("economy: player %d's base speed ends at match %.2f s: %s", seat, g_t, why);
  g_seat[seat].speed.TakenOff();
}

const char* EndText(gm::BaseSpeed::End why) {
  using End = gm::BaseSpeed::End;
  switch (why) {
    case End::kFaded: return "faded out";
    case End::kDamage: ++g_st.hurtEnds; return "damage taken";
    case End::kGuardian: ++g_st.guardianEnds; return "the own Guardian fights";
    case End::kDeath: return "dead";
    default: return "?";
  }
}

// The base speed ends for everybody (the match ended, or it keeps failing): whatever any seat's creature may hold comes
// off, known as held or not.
void StartSweep(const char* why) {
  g_sweeping = true;
  g_sweepWhy = why;
  g_sweepWait = 0;
  for (bool& s : g_sweep) s = true;
}

void Sweep() {
  if (!g_sweeping || g_sweepWait-- > 0) return;
  g_sweepWait = kSweepTicks;
  g_sweeping = false;
  for (int i = 0; i < kSeats; ++i) {
    if (!g_sweep[i]) continue;
    SeatFacts f;  // a creature that is gone took everything with it
    const bool read = SehSeat(i, &f);
    if (f.present && (!read || !Clear(i, f.creature))) {
      g_sweeping = true;
      continue;
    }
    g_sweep[i] = false;
    if (g_seat[i].speed.Held()) Ended(i, g_sweepWhy);
  }
}

std::string EffectText(gm::HeldEffect::Look look, const std::string& why) {
  using Look = gm::HeldEffect::Look;
  switch (look) {
    case Look::kOn: return "on";
    case Look::kNoSlot: return "off: no free slot";
    case Look::kRefused: return "off: refused (" + (why.empty() ? std::string("the game made none") : why) + ")";
    default: return "off: not tried yet";
  }
}

void StepSeat(int seat, const SeatFacts& f) {
  using Do = gm::HeldSpeed::Do;
  using Look = gm::HeldEffect::Look;
  Seat& s = g_seat[seat];
  if (s.creature != f.creature) {  // a new creature: the old one took its modifier and effect with it
    s.speed = gm::HeldSpeed();
    s.creature = f.creature;
    if (f.creature) {
      char noun[128];
      SehNounName(f.creature, noun, sizeof noun);
      s.fx = gm::SpeedEffect(mods::BaseName(noun));
    }
  }
  if (!f.creature) return;
  const bool hurt = s.hurt;
  s.hurt = false;
  double v = 0.0;
  bool wantEffect = false;
  const bool fighting = (f.team == 1 || f.team == 2) && g_fighting[f.team];
  const bool first = !s.speed.Held();
  const Look look = s.speed.Effect();
  const Do act = s.speed.Step(g_rules, g_t, f.alive, f.alive && InZone(f), fighting, hurt, f.freeSlot, &v, &wantEffect);
  if (s.speed.JustLeft()) {
    ++g_st.fades;
    Log("economy: player %d leaves its base zone at match %.2f s, at (%.1f, %.1f): +%.0f%% fading over %g s", seat, g_t, f.x,
        f.y, g_rules.speedBonus * 100, g_rules.speedFade);
  }
  if (act == Do::kTakeOff) {
    if (Clear(seat, f.creature))
      Ended(seat, EndText(s.speed.Why()));
    else
      s.speed.NotTakenOff(g_t);
    return;
  }
  if (act != Do::kSet) return;
  bool effect = false, left = false;
  std::string why;
  if (!Set(seat, f.creature, v, wantEffect, &effect, &left, &why)) {
    s.speed.NotSet(g_t, left);
    return;
  }
  s.speed.Set(g_t, v, effect);
  if (wantEffect) ++(effect ? g_st.effects : g_st.effectsRefused);
  if (first) ++g_st.zoneStarts;
  if (first || s.speed.Effect() != look)
    Log("economy: player %d (%08X) base speed +%.0f%% at match %.2f s, at (%.1f, %.1f) %s team %d's zone, effect %s (%s)", seat,
        f.creature, v * 100, g_t, f.x, f.y, InZone(f) ? "in" : "outside", f.team, EffectText(s.speed.Effect(), why).c_str(), s.fx);
}

void BaseSpeeds() {
  if (!g_rules.baseSpeed || g_failures.Off()) return;
  if (!g_zonesRead) FindZones();
  for (int team = 1; team <= 2; ++team) {
    const bool now = g_fight[team].Fighting(g_rules, g_t);
    if (now != g_fighting[team])
      Log("economy: team %d's Guardian %s at match %.2f s", team, now ? "fights: no base speed for its team" : "is calm again",
          g_t);
    g_fighting[team] = now;
  }
  for (int i = 0; i < kSeats; ++i) {
    SeatFacts f;
    if (!g_failures.Off() && SehSeat(i, &f) && f.present) StepSeat(i, f);
  }
  if (g_failures.Off()) {
    Log("economy: the base speed stays off for this match after %d failures", g_failures.Count());
    StartSweep("switched off");
  }
}

}  // namespace

void Start(const gm::Economy& rules) {
  g_rules = rules;
  g_active = true;
}

float XpFactor(int npcType, const char* noun) {
  const std::string_view n = noun ? noun : "?";
  if (n.substr(0, 7) == "Minion_") {
    ++g_st.minions;
  } else if (npcType == gm::kNpcWorker) {
    ++g_st.workers;
  } else if (npcType == gm::kNpcObjectiveMedium) {
    ++g_st.campMajor;
  } else if (npcType == gm::kNpcCreep) {
    ++g_st.campOther;
  }
  return static_cast<float>(gm::XpFactor(g_rules, npcType, n));
}

float DeathTimer(float seconds, double matchSeconds, std::string* line) {
  const float s = gm::DeathTimer(g_rules, seconds, matchSeconds);
  if (g_rules.deathTimer) {
    ++g_st.timers;
    char b[120];
    std::snprintf(b, sizeof b, "; economy: the game's %.3f s less %.3f s", seconds, seconds - s);
    *line = b;
  }
  return s;
}

int PowerLevel(int player) {
  if (!g_active || !g_rules.vimPerLevel || !g_sim || player < 0 || player >= kSeats) return 0;
  return gm::PowerLevel(InvestedVim(player), g_rules.vimPerLevel);
}

bool JudgesShutdowns() { return g_rules.takedownVim; }

KillJudgement JudgeKill(const dmg::KillOutcome& o) {
  KillJudgement j;
  j.read = true;
  if (!g_rules.takedownVim) return j;
  for (int i = 0; i < kSeats; ++i) j.level[i] = PowerLevel(i);
  if (o.killer < 0 || o.killer >= kSeats || o.victim < 0 || o.victim >= kSeats) return j;
  std::vector<int> involved(1, j.level[o.killer]);
  for (int a : o.assisters)
    if (a >= 0 && a < kSeats) involved.push_back(j.level[a]);
  j.shutdown = gm::IsShutdown(g_rules, j.level[o.victim], involved);
  return j;
}

dmg::TakedownRule KillRule(const dmg::KillOutcome& o, const KillJudgement& j, float firstKillStreakGold) {
  dmg::TakedownRule r;
  r.xpFactor = static_cast<float>(g_rules.takedownXp);
  if (!g_rules.takedownVim || o.victim < 0 || o.victim >= kSeats) return r;
  r.vim = true;
  bool known = false;
  const float factor = gm::KillVimFactor(firstKillStreakGold, &known);
  if (!g_factorLogged) {
    g_factorLogged = true;
    Log("economy: the rules' kill vim factor %g (playerKillStreakGold's first entry %g / %g%s)", factor,
        known ? firstKillStreakGold : 0.f, gm::kClassicKillGold, known ? "" : ": the list is empty, taken as 1");
  }
  for (int i = 0; i < kSeats; ++i)
    r.bounty[i] = static_cast<float>(gm::TakedownVim(g_rules, j.level[i], j.level[o.victim])) * factor;
  return r;
}

void LogKill(const dmg::KillOutcome& o, const KillJudgement& j, const dmg::TakedownRule& rule, const dmg::PlayerKillRewards& r) {
  if (!rule.vim || o.killer < 0 || o.killer >= kSeats || o.victim < 0 || o.victim >= kSeats) return;
  ++g_st.takedowns;
  if (j.shutdown) ++g_st.shutdowns;
  const auto receiver = [&](int p, const char* as) {
    if (p < 0 || p >= kSeats) return;
    float paid = 0.f;
    for (const dmg::Grant& g : r.gold)
      if (g.player == p) paid += g.amount;
    Log("economy: takedown of player %d (power level %d) at match %.2f s: player %d (%s, power level %d): bounty %.2f, paid "
        "%.2f vim",
        o.victim, j.level[o.victim], g_t, p, as, j.level[p], rule.bounty[p], paid);
  };
  receiver(o.killer, "killer");
  for (int a : o.assisters) receiver(a, "assister");
  if (j.shutdown) {
    double sum = j.level[o.killer];
    for (int a : o.assisters)
      if (a >= 0 && a < kSeats) sum += j.level[a];
    Log("economy: SHUTDOWN of player %d at match %.2f s: power level %d, %d or more above the average %.2f of the %zu involved",
        o.victim, g_t, j.level[o.victim], g_rules.shutdownLevels, sum / (1.0 + o.assisters.size()), 1 + o.assisters.size());
  }
}

void OnHit(std::uint32_t attackerId, std::uint32_t targetId, bool sameTeam) {
  if (!g_rules.baseSpeed || !attackerId || sameTeam) return;
  const int a = match::GuardianTeam(attackerId), t = match::GuardianTeam(targetId);
  if (a == 1 || a == 2) g_fight[a].Note(g_t);
  if (t == 1 || t == 2) g_fight[t].Note(g_t);
}

void OnDamaged(void* target) {
  if (!g_rules.baseSpeed || !target || !Field<unsigned char>(target, gobj::kPlayerControlled)) return;
  const unsigned seat = Field<unsigned char>(target, gobj::kPlayerIndex);
  if (seat < static_cast<unsigned>(kSeats) && g_seat[seat].creature == Field<std::uint32_t>(target, gobj::kId))
    g_seat[seat].hurt = true;
}

void Tick(void* sim, double matchSeconds, bool ended) {
  g_sim = sim;
  if (ended) {
    if (!g_endDone && g_rules.baseSpeed) StartSweep("the match ended");
    if (!g_endDone) powerboard::AtMatchEnd();
    g_endDone = true;
    Sweep();
    return;
  }
  g_t = matchSeconds;
  PowerLevels();
  if (g_rules.vimPerLevel) powerboard::Tick(sim, matchSeconds);
  BaseSpeeds();
  Sweep();
}

bool FormatStats(char* buf, std::size_t size) {
  if (!g_active) return false;
  int held = 0;
  for (const Seat& s : g_seat) held += s.speed.Held() ? 1 : 0;
  std::snprintf(buf, size,
                "camp XP major %u, other %u; minion XP %u, worker XP %u; death timers %u; takedowns %u, shutdowns %u; base speed held now %d, started %u, "
                "left the zone %u, ended by damage %u, by the Guardian %u, sets %u (failed %u), take-offs failed %u, effects %u (refused %u); "
                "exceptions %u",
                g_st.campMajor, g_st.campOther, g_st.minions, g_st.workers, g_st.timers, g_st.takedowns, g_st.shutdowns, held, g_st.zoneStarts, g_st.fades,
                g_st.hurtEnds, g_st.guardianEnds, g_st.sets, g_st.setFailures, g_st.clearFailures, g_st.effects, g_st.effectsRefused,
                g_st.exceptions);
  return true;
}

}  // namespace economy
