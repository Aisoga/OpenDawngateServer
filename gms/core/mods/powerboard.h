// The power levels on the Tab scoreboard: what the host sends a client, engine-free.
//
// In a match whose mod has a power level every human's own creature carries six icon-less modifiers (the scripts
// modifier_DG_Power_Roster and _1 to _5 of DG_RoleVim.package), whose stack counts hold all ten players' levels:
//   _Roster  the creature's own team x 100000, plus one base-3 digit per seat (seat 0 the lowest): 0 nobody, 1 team 1,
//            2 team 2
//   _1.._5   seats 0 and 1, 2 and 3, ... 8 and 9: 2 + the even seat's level + 1000 x the odd seat's
// A modifier made a moment ago holds 1 until its count is set; 1 is no valid value of either kind, so the client draws
// nothing for it. Levels above 999 are sent as 999. Every value stays below 2^24, exact in the game's 4-byte Lua
// numbers. The client's half is modifier_DG_Power.lua (decodes) and client_ui/powerboard/PowerBoard.as (draws).
// The engine's half is gms/engine/powerboard.cpp.
#pragma once

#include <cstdint>
#include <string>

#include "core/damage/kills.h"

namespace gms::mods::powerboard {

constexpr int kSeats = gms::damage::kMaxPlayers;
constexpr int kSlots = 6;
constexpr int kRoster = 0;
constexpr int kMaxLevel = 999;
constexpr std::uint32_t kTeamUnit = 100000;
constexpr std::uint32_t kMaxStacks = 2000000;  // the carriers' maxStackCount
extern const char* const kSlotScripts[kSlots];
constexpr std::uint32_t kSlotGuids[kSlots] = {0x50F18652u, 0xDD04C070u, 0xDD04C073u,
                                                 0xDD04C072u, 0xDD04C075u, 0xDD04C074u};

struct Seat {
  int team = 0;  // 1 or 2; 0 nobody
  int level = 0;
};

struct Slots {
  std::uint32_t v[kSlots] = {};
};

// The six counts for a creature of team `ownTeam` (1 or 2; any other: all 0, nothing to draw).
Slots Encode(const Seat (&seats)[kSeats], int ownTeam);
// The same numbers back (as the client's script reads them): false when the roster isn't one. A pair that isn't set yet
// gives level -1 for its two seats.
bool Decode(const Slots& s, int* ownTeam, Seat (&seats)[kSeats]);

// The slots (a bit each) that differ from `sent` or aren't in `known`.
unsigned Changed(const Slots& now, const Slots& sent, unsigned known);

// The Lua statement that sets the slots in `mask` on `creature`; its chunk needs SetStacksPrologue before it. It adds
// "<seat>=ok" or the reason to the table r (gms::stats::rolevim::SeatsSet reads the joined result).
std::string SetStacksStatement(int seat, std::uint32_t creature, const Slots& s, unsigned mask);
extern const char kSetStacksPrologue[];
extern const char kSetStacksEpilogue[];

// "1:0 1:12 ... 2:999" (team:level, - for nobody) for the host's log.
std::string Format(const Seat (&seats)[kSeats]);

}  // namespace gms::mods::powerboard
