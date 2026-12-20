// Every player's power level for the Tab scoreboard on the match host; see powerboard.h.
#include "powerboard.h"

#include <windows.h>

#include <map>
#include <string>

#include "bots.h"
#include "carriers.h"
#include "core/mods/powerboard.h"
#include "core/stats/rolevim.h"
#include "economy.h"
#include "game.h"
#include "log.h"

using namespace game;
namespace pb = gms::mods::powerboard;

namespace powerboard {
namespace {

constexpr double kEvery = 0.5;        // seconds between two looks
constexpr unsigned kLogLimit = 2000;  // lines about set counts and remade carriers

carriers::Faults g_faults = {"the power board"};
void* g_static[pb::kSlots];
bool g_ready, g_off;
double g_at = -1.0;
pb::Seat g_seats[pb::kSeats];  // what the board shows
std::string g_shown;           // the last logged line of it

struct Owner {
  std::uint32_t creature = 0;
  pb::Slots sent;
  unsigned known = 0;  // the slots whose count is confirmed
  unsigned made = 0, failed = 0;
};
Owner g_owner[pb::kSeats];
std::map<std::uint32_t, int> g_carrierSeat;
unsigned g_logged, g_sets, g_setFailures;

bool Logging() { return ++g_logged <= kLogLimit; }

struct Facts {
  bool present = false;
  int team = 0;
  std::uint32_t creature = 0;
};

Facts SehSeat(void* sim, int seat) {
  Facts f;
  __try {
    void* p = GetPlayerByIndex(sim, static_cast<unsigned>(seat));
    if (!p) return f;
    f.present = true;
    f.team = Field<unsigned char>(p, player::kTeam);
    f.creature = Field<std::uint32_t>(p, player::kCurrentCreature);
    if (f.creature && !GetObjectById(f.creature)) f.creature = 0;
  } __except (carriers::Note(g_faults, GetExceptionInformation(), "the seat")) {
  }
  return f;
}

void Prepare() {
  g_ready = true;
  for (int i = 0; i < pb::kSlots; ++i) {
    g_static[i] = carriers::Static(pb::kSlotGuids[i], g_faults);
    if (g_static[i]) continue;
    g_off = true;
    Log("power board: the script %s (%08X) is not in the host's serverdata; no power levels on the scoreboard in this "
        "match", pb::kSlotScripts[i], pb::kSlotGuids[i]);
    return;
  }
  Log("power board: on, the carriers %08X and %08X to %08X for every human player", pb::kSlotGuids[0], pb::kSlotGuids[1],
      pb::kSlotGuids[5]);
}

// The missing carriers of one human's creature; false while one can't be made.
bool EnsureCarriers(int seat, Owner& o, double t) {
  const unsigned missing = carriers::Missing(o.creature, g_static, pb::kSlots, g_faults);
  if (missing == ~0u) return false;
  bool ok = true;
  for (int i = 0; i < pb::kSlots; ++i) {
    if (!((missing >> i) & 1u)) continue;
    const std::uint32_t inst = carriers::Activate(pb::kSlotGuids[i], o.creature, g_faults);
    o.known &= ~(1u << i);  // a new carrier holds 1
    ok = ok && inst;
    ++(inst ? o.made : o.failed);
    if (Logging())
      Log("power board at match %.1f s: seat %d's %s on %08X %s (instance %08X)", t, seat, pb::kSlotScripts[i], o.creature,
          inst ? "made" : "NOT made", inst);
  }
  return ok;
}

}  // namespace

std::vector<std::uint32_t> Guids() { return {pb::kSlotGuids, pb::kSlotGuids + pb::kSlots}; }

std::uint16_t OwnerBitsOf(std::uint32_t carrier) {
  const auto it = g_carrierSeat.find(carrier);
  return it != g_carrierSeat.end() ? static_cast<std::uint16_t>(1u << it->second) : static_cast<std::uint16_t>(0);
}

void Tick(void* sim, double t) {
  if (!sim || g_off || (g_at >= 0.0 && t - g_at < kEvery)) return;
  g_at = t;
  if (!g_ready) Prepare();
  if (g_off) return;
  Facts facts[pb::kSeats];
  for (int i = 0; i < pb::kSeats; ++i) {
    facts[i] = SehSeat(sim, i);
    if (!facts[i].present) continue;
    g_seats[i].team = facts[i].team;
    g_seats[i].level = economy::PowerLevel(i);
  }
  const std::string shown = pb::Format(g_seats);
  if (shown != g_shown && Logging()) Log("power board at match %.1f s: %s", t, shown.c_str());
  g_shown = shown;

  std::string chunk;
  unsigned masks[pb::kSeats] = {};
  pb::Slots now[pb::kSeats];
  for (int i = 0; i < pb::kSeats; ++i) {
    if (!facts[i].creature || bots::IsBotIndex(i)) continue;
    Owner& o = g_owner[i];
    if (o.creature != facts[i].creature) {
      if (o.creature) g_carrierSeat.erase(o.creature);
      o.creature = facts[i].creature;
      o.known = 0;
      g_carrierSeat[o.creature] = i;
    }
    if (!EnsureCarriers(i, o, t)) continue;
    now[i] = pb::Encode(g_seats, facts[i].team);
    masks[i] = pb::Changed(now[i], o.sent, o.known);
    if (masks[i]) chunk += pb::SetStacksStatement(i, o.creature, now[i], masks[i]);
  }
  if (chunk.empty()) return;
  chunk = pb::kSetStacksPrologue + chunk + pb::kSetStacksEpilogue;
  char out[512];
  const bool ran = carriers::RunLua(sim, chunk.c_str(), static_cast<unsigned>(chunk.size()), "dgsim power board", out,
                                    sizeof out, g_faults);
  const unsigned set = ran ? gms::stats::rolevim::SeatsSet(out) : 0u;
  for (int i = 0; i < pb::kSeats; ++i) {
    if (!masks[i]) continue;
    if ((set >> i) & 1u) {
      g_owner[i].sent = now[i];
      g_owner[i].known = (1u << pb::kSlots) - 1u;
      ++g_sets;
    } else {
      ++g_setFailures;
      if (Logging()) Log("power board at match %.1f s: seat %d NOT set: %s", t, i, out);
    }
  }
}

void AtMatchEnd() {
  if (!g_ready || g_off) return;
  unsigned made = 0, failed = 0;
  for (const Owner& o : g_owner) {
    made += o.made;
    failed += o.failed;
  }
  Log("power board: the end: %s; carriers made %u (failed %u), sets %u (failed %u), exceptions %u", g_shown.c_str(), made,
      failed, g_sets, g_setFailures, g_faults.count);
}

}  // namespace powerboard
