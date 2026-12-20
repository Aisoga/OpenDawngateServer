// Icon-less modifiers that carry numbers to a player's own client as their stack counts: what rolevim.cpp and
// powerboard.cpp share. Every engine call under SEH, on the engine thread with the server simulator bound.
#pragma once

#include <windows.h>

#include <cstdint>

namespace carriers {

// One user's exceptions: its name in the log (at most 20 lines) and their number.
struct Faults {
  const char* name;
  unsigned count = 0;
};
// For a user's own __except: logs and counts, EXCEPTION_EXECUTE_HANDLER.
DWORD Note(Faults& faults, EXCEPTION_POINTERS* ep, const char* what);

// A Lua chunk on the server's lua_State under lua_pcall; its string result (or the error) in `out`.
bool RunLua(void* sim, const char* chunk, unsigned size, const char* name, char* out, unsigned cap, Faults& faults);
// A carrier script's static by its GUID; null if the host's serverdata lacks the script.
void* Static(std::uint32_t guid, Faults& faults);
// The carriers (a bit each) the creature lacks; ~0u without the creature or on an exception.
unsigned Missing(std::uint32_t creature, void* const* statics, int n, Faults& faults);
// The carrier on the creature by its own hand, rank 1: the instance's id, 0 if it wasn't made.
std::uint32_t Activate(std::uint32_t guid, std::uint32_t creature, Faults& faults);

}  // namespace carriers
