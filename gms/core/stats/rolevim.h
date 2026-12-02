// The role's vim in the HUD's role tooltip: the slot model, engine-free.
//
// The host carries a human player's role vim as the stack counts of four icon-less modifiers on its creature (the
// carriers, scripts modifier_DG_RoleVim_Role, _1, _2, _3); the client's HUD asks
// Global.GetAbilityDescription("modifier_DG_RoleVim"), whose TranslateToken reads those stacks from the client's own
// agent summary. The slots:
//   _Role  the role + 1 (1 Gladiator, 2 Tactician, 3 Hunter, 4 Predator; 0 = none)
//   _1..3  the role's parts in whole vim:
//          Gladiator: killing blows on lane minions, stored vim (melee only), -
//          Tactician: near minions and creatures when they die, ranged hits on enemy shapers, melee hits on them
//          Hunter:    bonus vim from jungle creatures, -, -
//          Predator:  kills, assists, spirit well workers
// The engine side (gms/engine/rolevim.cpp) makes the carriers, sends the changed slots once a second and keeps the
// carriers' modifier messages to their owner (gms/core/replication/owner_only.h).
#pragma once

#include <cstdint>
#include <string>
#include <vector>

#include "core/stats/gold.h"
#include "core/stats/stats.h"

namespace gms::stats::rolevim {

constexpr int kSlots = 4;
constexpr int kSlotRole = 0;
// The carriers' script names and static GUIDs (FNV-1 of the lower-case name, as nUtil.SPID).
extern const char* const kSlotScripts[kSlots];
constexpr std::uint32_t kSlotGuids[kSlots] = {0x76E89546u, 0x62B74F23u, 0x62B74F20u, 0x62B74F21u};
// SetStackCount clamps a count to the script's maxStackCount (the static's +0x3C4 table by rank); the carriers'
// scripts allow 8,000,000, so a slot never asks for more.
constexpr std::uint32_t kMaxStacks = 8000000u;
// The roles (the server player's mRole, RolesTuning's order).
constexpr int kRoleGladiator = 0, kRoleTactician = 1, kRoleHunter = 2, kRolePredator = 3;

struct SlotValues {
  std::uint32_t v[kSlots] = {};
  bool operator==(const SlotValues& o) const {
    for (int i = 0; i < kSlots; ++i)
      if (v[i] != o.v[i]) return false;
    return true;
  }
};

// Vim as a stack count: rounded to the nearest whole vim, 0 for anything below 0.5 (or NaN), at most kMaxStacks.
std::uint32_t WholeVim(double vim);

// The four slots of `seat` whose server player has role `role` (0-3; any other role: every slot 0).
SlotValues Slots(int role, const RoleLedger& ledger, int seat);

// Which seats get carriers: the option on, a player seat (gameplay index 0-9: no spectator), not a bot, with a
// creature.
bool CarriesRoleVim(bool on, int index, bool bot, bool hasCreature);

// What each seat's carriers hold, as last confirmed set: Changed() reports the slots that differ from it (all of them
// before the first Sent, and the Forget()ten ones).
class ChangeFilter {
 public:
  // A bit per slot (1 << slot) whose value differs from the last one sent, or was never sent.
  unsigned Changed(int seat, const SlotValues& now) const;
  // The slots in `mask` now hold `now`'s values.
  void Sent(int seat, const SlotValues& now, unsigned mask);
  // The slots in `mask` hold an unknown count (a carrier made again: its count is 1).
  void Forget(int seat, unsigned mask = (1u << kSlots) - 1u);

 private:
  SlotValues sent_[kSeats];
  unsigned known_[kSeats] = {};
};

// One seat's changed slots for the Lua chunk.
struct SeatUpdate {
  int seat = -1;
  std::uint32_t creature = 0;
  unsigned mask = 0;
  SlotValues values;
};

// One Lua chunk for the server simulator that sets every update's changed slots (nModifier.GetFirstModifierByGUID,
// nModifier.SetStackCount), each seat under its own pcall. It returns "<seat>=ok" per seat whose slots were all set,
// "<seat>=missing N" when N carriers weren't found, "<seat>=error <message>", joined by ';'.
std::string SetStacksChunk(const std::vector<SeatUpdate>& updates);
// The seats (a bit each) whose part of the chunk's result reads "<seat>=ok".
unsigned SeatsSet(const std::string& result);

// "role 2, a 125, b 40, c 0" for the host's log.
std::string FormatSlots(const SlotValues& s);

}  // namespace gms::stats::rolevim
