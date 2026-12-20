// The role's vim in the HUD's role tooltip, on the match host ([host] role_vim_tip, 1). The slot model is
// gms/core/stats/rolevim.h (engine-free); the routing of the carriers' messages gms/core/replication/owner_only.h.
//
// Once a second while the match runs (match.cpp EverySecond):
//   - every human player's creature (not a bot, not a spectator) gets the four carriers modifier_DG_RoleVim_Role, _1,
//     _2, _3 (LabsAbilities_ActivateFromDefinition, as the role passives; rank 1), at its first second and again
//     whenever one is missing;
//   - the slots that changed (the role, then the role's parts from matchstats::gold's RoleLedger, in whole vim) are set
//     through one Lua chunk on the server simulator (nModifier.SetStackCount), which sends their ModifierUpdated.
// The carriers' scripts must be registered in the host's serverdata (found by LabsAbilities_FindStaticAbility of
// their GUIDs); if one isn't, the step logs it once and stays off for the match. At the match's end, one line per seat
// with carriers: its last slots and the Tactician's hits against the harass derived from the telemetry.
// Every engine call under SEH, on the engine thread with the server simulator bound.
#pragma once

#include <cstddef>
#include <cstdint>
#include <vector>

namespace rolevim {

// [host] role_vim_tip (1), read at the first call.
bool Enabled();
// Every carrier's static GUID for the owner-only routing: the role-vim ones while Enabled, and the power board's
// (powerboard.h).
std::vector<std::uint32_t> OwnerOnlyGuids();
// The player mask (one bit, the seat) of the creature `carrier` either step gave carriers; 0 for any other object.
std::uint16_t OwnerBitsOf(std::uint32_t carrier);
// A ModifierCreated's body as the host drains it: a Tactician's marker is counted (matchstats::gold::OnTacticianHit).
void OnModifierCreated(const std::uint8_t* body, std::size_t n);
// match.cpp EverySecond while the match runs (not after its end).
void EverySecond(void* sim, double matchSeconds);
// After matchstats::AtMatchEnd: the end lines.
void AtMatchEnd();

}  // namespace rolevim
