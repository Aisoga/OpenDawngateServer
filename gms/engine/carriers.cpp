// Icon-less modifiers that carry numbers to a player's own client; see carriers.h.
#include "carriers.h"

#include "game.h"
#include "log.h"
#include "passives.h"

using namespace game;

namespace carriers {

DWORD Note(Faults& faults, EXCEPTION_POINTERS* ep, const char* what) {
  if (++faults.count <= 20)
    Log("EXCEPTION in %s (%s): code %08lX at %08lX", faults.name, what, ep->ExceptionRecord->ExceptionCode,
        reinterpret_cast<DWORD>(ep->ExceptionRecord->ExceptionAddress));
  return EXCEPTION_EXECUTE_HANDLER;
}

bool RunLua(void* sim, const char* chunk, unsigned size, const char* name, char* out, unsigned cap, Faults& faults) {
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
  } __except (Note(faults, GetExceptionInformation(), "RunLua")) {
    return false;
  }
}

void* Static(std::uint32_t guid, Faults& faults) {
  __try {
    return FindStaticAbility(guid);
  } __except (Note(faults, GetExceptionInformation(), "FindStaticAbility")) {
    return nullptr;
  }
}

unsigned Missing(std::uint32_t creature, void* const* statics, int n, Faults& faults) {
  __try {
    void* c = GetObjectById(creature);
    if (!c) return ~0u;
    unsigned mask = 0;
    for (int i = 0; i < n; ++i)
      if (!passives::CreatureHasLiveInstance(c, statics[i])) mask |= 1u << i;
    return mask;
  } __except (Note(faults, GetExceptionInformation(), "the carriers")) {
    return ~0u;
  }
}

std::uint32_t Activate(std::uint32_t guid, std::uint32_t creature, Faults& faults) {
  __try {
    return ActivateFromDefinition(guid, creature, creature, 0, 1, 0.f, 0.f, 0.f, 0);
  } __except (Note(faults, GetExceptionInformation(), "ActivateFromDefinition")) {
    return 0;
  }
}

}  // namespace carriers
