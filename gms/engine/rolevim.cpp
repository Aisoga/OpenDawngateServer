// The role's vim in the HUD's role tooltip on the match host; see rolevim.h and gms/core/stats/rolevim.h.
#include "rolevim.h"

#include <windows.h>

#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <map>
#include <string>

#include "bots.h"
#include "core/stats/gold.h"
#include "core/stats/rolevim.h"
#include "game.h"
#include "host/host.h"
#include "log.h"
#include "matchstats_gold.h"
#include "passives.h"

using namespace game;
namespace st = gms::stats;
namespace rv = gms::stats::rolevim;

namespace rolevim {
namespace {

int g_enabled = -1;  // [host] role_vim_tip
int g_logLimit = 2000;  // [host] role_vim_log_limit: the per-second set lines
bool g_off;           // a carrier's script is missing, or the end has passed
bool g_ready;         // the statics and the Tactician's vim are read
void* g_static[rv::kSlots];
double g_vim[3] = {st::kTacticianHitVim, st::kTacticianHitVim, st::kTacticianHitVim};  // [hit]: None, Ranged, Melee
unsigned g_exceptions, g_logged, g_runs, g_runFailures;

struct Seat {
  bool used = false;
  std::uint32_t creature = 0;
  int role = -1;
  unsigned activated = 0, reactivated = 0, activateFailed = 0, sets = 0, setFailures = 0;
  rv::SlotValues last;  // the last slots confirmed set
};
Seat g_seats[st::kSeats];
rv::ChangeFilter g_filter;
std::map<std::uint32_t, int> g_carrierSeat;  // creature -> seat

DWORD SehNote(EXCEPTION_POINTERS* ep, const char* what) {
  if (++g_exceptions <= 20)
    Log("EXCEPTION in role vim (ROLETIP) (%s): code %08lX at %08lX", what, ep->ExceptionRecord->ExceptionCode,
        reinterpret_cast<DWORD>(ep->ExceptionRecord->ExceptionAddress));
  return EXCEPTION_EXECUTE_HANDLER;
}

// A Lua chunk on the server's lua_State under lua_pcall; its string result (or the error) in `out`.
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

void* SehStatic(std::uint32_t guid) {
  __try {
    return FindStaticAbility(guid);
  } __except (SehNote(GetExceptionInformation(), "FindStaticAbility")) {
    return nullptr;
  }
}

// The carriers' statics (all four, or the step goes off) and the Tactician's rangedVim / meleeVim from its script.
void Prepare(void* sim) {
  g_ready = true;
  for (int i = 0; i < rv::kSlots; ++i) {
    g_static[i] = SehStatic(rv::kSlotGuids[i]);
    if (!g_static[i]) {
      g_off = true;
      Log("role vim (ROLETIP): the script %s (%08X) is not in the host's serverdata; the role-vim tooltip's carriers "
          "stay off for this match",
          rv::kSlotScripts[i], rv::kSlotGuids[i]);
      return;
    }
  }
  static const char kRead[] =
      "local t = modifier_Role_Tactician "
      "if type(t) ~= 'table' then return 'none' end "
      "return tostring(t.rangedVim) .. ' ' .. tostring(t.meleeVim)";
  char out[128];
  const bool ok = SehRunLua(sim, kRead, sizeof kRead - 1, "dgsim role vim (read)", out, sizeof out);
  double ranged = 0.0, melee = 0.0;
  if (ok && std::sscanf(out, "%lf %lf", &ranged, &melee) == 2 && ranged > 0.0 && melee > 0.0) {
    g_vim[static_cast<int>(st::TacticianHit::Ranged)] = ranged;
    g_vim[static_cast<int>(st::TacticianHit::Melee)] = melee;
  }
  Log("role vim (ROLETIP): on ([host] role_vim_tip 1): carriers %08X %08X %08X %08X for every human player; the "
      "Tactician's hit vim ranged %.1f, melee %.1f (modifier_Role_Tactician: %s %s)",
      rv::kSlotGuids[0], rv::kSlotGuids[1], rv::kSlotGuids[2], rv::kSlotGuids[3],
      g_vim[static_cast<int>(st::TacticianHit::Ranged)], g_vim[static_cast<int>(st::TacticianHit::Melee)],
      ok ? "read" : "FAILED, the default", out);
}

struct SeatFacts {
  bool present = false;
  std::uint32_t creature = 0;
  int role = -1;
};

SeatFacts SehSeat(void* sim, int seat) {
  SeatFacts f;
  __try {
    void* p = GetPlayerByIndex(sim, static_cast<unsigned>(seat));
    if (!p) return f;
    f.present = true;
    f.role = Field<unsigned char>(p, player::kRole);
    f.creature = Field<std::uint32_t>(p, player::kCurrentCreature);
    if (f.creature && !GetObjectById(f.creature)) f.creature = 0;
  } __except (SehNote(GetExceptionInformation(), "the seat")) {
  }
  return f;
}

// The slots (a bit each) whose carrier the creature lacks; ~0u on an exception.
unsigned SehMissing(std::uint32_t creature) {
  __try {
    void* c = GetObjectById(creature);
    if (!c) return ~0u;
    unsigned mask = 0;
    for (int i = 0; i < rv::kSlots; ++i)
      if (!passives::CreatureHasLiveInstance(c, g_static[i])) mask |= 1u << i;
    return mask;
  } __except (SehNote(GetExceptionInformation(), "the carriers")) {
    return ~0u;
  }
}

std::uint32_t SehActivate(std::uint32_t guid, std::uint32_t creature) {
  __try {
    return ActivateFromDefinition(guid, creature, creature, 0, 1, 0.f, 0.f, 0.f, 0);
  } __except (SehNote(GetExceptionInformation(), "ActivateFromDefinition")) {
    return 0;
  }
}

// The seat's carriers: every missing one activated. False if one couldn't be (the seat waits for the next second).
bool EnsureCarriers(int seat, Seat& s, double t) {
  const unsigned missing = SehMissing(s.creature);
  if (missing == ~0u) return false;
  bool ok = true;
  for (int i = 0; i < rv::kSlots; ++i) {
    if (!((missing >> i) & 1u)) continue;
    const std::uint32_t inst = SehActivate(rv::kSlotGuids[i], s.creature);
    if (!inst) {
      ok = false;
      if (++s.activateFailed <= 5)
        Log("role vim (ROLETIP) at match %.0f s: seat %d's %s on %08X not activated (returned 0)", t, seat,
            rv::kSlotScripts[i], s.creature);
      continue;
    }
    g_filter.Forget(seat, 1u << i);  // a new carrier holds 1
    const bool first = s.activated < static_cast<unsigned>(rv::kSlots);
    ++(first ? s.activated : s.reactivated);
    if (first || s.reactivated <= 20)
      Log("role vim (ROLETIP) at match %.0f s: seat %d's %s on %08X %s: instance %08X", t, seat, rv::kSlotScripts[i],
          s.creature, first ? "activated" : "missing, activated again", inst);
  }
  return ok;
}

}  // namespace

bool Enabled() {
  if (g_enabled < 0) {
    g_enabled = HostOptionInt("role_vim_tip", 1) != 0 ? 1 : 0;
    g_logLimit = HostOptionInt("role_vim_log_limit", 2000);
    Log("role vim (ROLETIP): %s", g_enabled ? "the role-vim tooltip's carriers on human players ([host] role_vim_tip 1)"
                                            : "off ([host] role_vim_tip 0): no carriers, no Tactician hits counted");
  }
  return g_enabled == 1;
}

std::vector<std::uint32_t> OwnerOnlyGuids() {
  if (!Enabled()) return {};
  return std::vector<std::uint32_t>(rv::kSlotGuids, rv::kSlotGuids + rv::kSlots);
}

std::uint16_t OwnerBitsOf(std::uint32_t carrier) {
  const auto it = g_carrierSeat.find(carrier);
  return it != g_carrierSeat.end() ? static_cast<std::uint16_t>(1u << it->second) : static_cast<std::uint16_t>(0);
}

void OnModifierCreated(const std::uint8_t* body, std::size_t n) {
  if (!Enabled()) return;
  std::uint32_t carrier = 0;
  const st::TacticianHit hit = st::TacticianHitOfRecord(body, n, &carrier);
  if (hit != st::TacticianHit::None) matchstats::gold::OnTacticianHit(carrier, hit, g_vim[static_cast<int>(hit)]);
}

void EverySecond(void* sim, double t) {
  if (!sim || !Enabled() || g_off) return;
  if (!g_ready) Prepare(sim);
  if (g_off) return;
  std::vector<rv::SeatUpdate> updates;
  for (int seat = 0; seat < st::kSeats; ++seat) {
    const SeatFacts f = SehSeat(sim, seat);
    if (!rv::CarriesRoleVim(true, seat, bots::IsBotIndex(seat), f.present && f.creature != 0)) continue;
    Seat& s = g_seats[seat];
    if (s.creature != f.creature) {  // its first second, or a new creature
      if (s.creature) g_carrierSeat.erase(s.creature);
      s.used = true;
      s.creature = f.creature;
      g_carrierSeat[f.creature] = seat;
      g_filter.Forget(seat);
    }
    s.role = f.role;
    if (!EnsureCarriers(seat, s, t)) continue;
    const rv::SlotValues now = rv::Slots(f.role, matchstats::gold::Ledger(), seat);
    const unsigned mask = g_filter.Changed(seat, now);
    if (mask) updates.push_back(rv::SeatUpdate{seat, s.creature, mask, now});
  }
  if (updates.empty()) return;
  const std::string chunk = rv::SetStacksChunk(updates);
  char out[512];
  const bool ok = SehRunLua(sim, chunk.c_str(), static_cast<unsigned>(chunk.size()), "dgsim role vim", out, sizeof out);
  ++g_runs;
  const unsigned set = ok ? rv::SeatsSet(out) : 0u;
  if (!ok) ++g_runFailures;
  for (const rv::SeatUpdate& u : updates) {
    Seat& s = g_seats[u.seat];
    const bool done = (set >> u.seat) & 1u;
    if (done) {
      g_filter.Sent(u.seat, u.values, u.mask);
      s.last = u.values;
      ++s.sets;
    } else {
      ++s.setFailures;
    }
    if (!done || ++g_logged <= static_cast<unsigned>(g_logLimit))
      Log("role vim (ROLETIP) at match %.0f s: seat %d: %s (changed 0x%X)%s%s", t, u.seat,
          rv::FormatSlots(u.values).c_str(), u.mask, done ? "" : " NOT SET: ", done ? "" : (ok ? out : "the chunk failed"));
  }
}

void AtMatchEnd() {
  if (!Enabled()) return;
  const bool wasOff = g_off;
  g_off = true;  // nothing more after the end
  const st::RoleLedger& ledger = matchstats::gold::Ledger();
  int seats = 0;
  for (int seat = 0; seat < st::kSeats; ++seat) {
    const Seat& s = g_seats[seat];
    if (!s.used) continue;
    ++seats;
    const double ranged = ledger.TacticianRanged(seat), melee = ledger.TacticianMelee(seat);
    double harass = 0.0;
    char derived[64];
    if (matchstats::gold::DerivedHarass(seat, &harass))
      std::snprintf(derived, sizeof derived, "%.2f", harass);
    else
      std::snprintf(derived, sizeof derived, "unknown (no telemetry record or match_stats 0)");
    Log("role vim (ROLETIP) seat %d: slots %s (role %d, carrier %08X; activated %u, again %u, failed %u; sets %u, "
        "failed %u); tactician %.0fx(ranged %.0f + melee %.0f)=%.2f vs derived harass %s",
        seat, rv::FormatSlots(s.last).c_str(), s.role, s.creature, s.activated, s.reactivated, s.activateFailed, s.sets,
        s.setFailures, g_vim[static_cast<int>(st::TacticianHit::Ranged)],
        ranged / g_vim[static_cast<int>(st::TacticianHit::Ranged)],
        melee / g_vim[static_cast<int>(st::TacticianHit::Melee)], ranged + melee, derived);
  }
  Log("role vim (ROLETIP): the end: %d seat(s) with carriers%s; %u chunk run(s), %u failed, exceptions %u", seats,
      !g_ready ? " (never started)" : wasOff ? " (off: a carrier's script is missing)" : "", g_runs,
      g_runFailures, g_exceptions);
}

}  // namespace rolevim
