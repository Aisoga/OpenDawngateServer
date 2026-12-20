// Every player's power level for the Tab scoreboard, on the match host: in a match whose mod has a power level the
// creature of every human player carries six icon-less modifiers with all ten levels in their stack counts (the
// encoding: core/mods/powerboard.h); the client's HUD class reads them through the game's own modifier records.
//
// economy::Tick calls Tick only while the mod has the rule, so any other match gets no carrier. Twice a second: the
// teams and economy::PowerLevel of all ten seats, the missing carriers made, the changed counts set through one Lua
// chunk (nModifier.SetStackCount). A seat that was once seen keeps its team, and its last level if its player is gone.
// The carriers' messages go to their owner alone (rolevim::OwnerOnlyGuids and OwnerBitsOf ask here too). If the host's
// serverdata lacks a carrier's script, one log line and nothing for the match.
#pragma once

#include <cstdint>
#include <vector>

namespace powerboard {

std::vector<std::uint32_t> Guids();
// The player mask (one bit, the seat) of a creature that carries them; 0 for any other object.
std::uint16_t OwnerBitsOf(std::uint32_t carrier);

void Tick(void* sim, double matchSeconds);
void AtMatchEnd();  // one log line

}  // namespace powerboard
