// The role's vim in the HUD's role tooltip: the slot model; see rolevim.h.
#include "core/stats/rolevim.h"

#include <cmath>
#include <cstdio>
#include <cstdlib>
#include <cstring>

namespace gms::stats::rolevim {
namespace {

bool ValidSeat(int seat) { return seat >= 0 && seat < kSeats; }

constexpr unsigned kAllSlots = (1u << kSlots) - 1u;

}  // namespace

const char* const kSlotScripts[kSlots] = {"modifier_DG_RoleVim_Role", "modifier_DG_RoleVim_1", "modifier_DG_RoleVim_2",
                                          "modifier_DG_RoleVim_3"};

std::uint32_t WholeVim(double vim) {
  if (!(vim >= 0.5)) return 0;
  if (vim >= static_cast<double>(kMaxStacks)) return kMaxStacks;
  return static_cast<std::uint32_t>(std::llround(vim));
}

SlotValues Slots(int role, const RoleLedger& ledger, int seat) {
  SlotValues s;
  if (!ValidSeat(seat) || role < kRoleGladiator || role > kRolePredator) return s;
  s.v[kSlotRole] = static_cast<std::uint32_t>(role + 1);
  auto part = [&](RolePart p) { return WholeVim(ledger.Part(seat, p)); };
  switch (role) {
    case kRoleGladiator:
      s.v[1] = part(RolePart::GladiatorLastHit);
      s.v[2] = part(RolePart::GladiatorStored);
      break;
    case kRoleTactician:
      s.v[1] = part(RolePart::TacticianProximity);
      s.v[2] = WholeVim(ledger.TacticianRanged(seat));
      s.v[3] = WholeVim(ledger.TacticianMelee(seat));
      break;
    case kRoleHunter:
      s.v[1] = part(RolePart::HunterProc);
      break;
    default:  // kRolePredator
      s.v[1] = part(RolePart::PredatorKill);
      s.v[2] = part(RolePart::PredatorAssist);
      s.v[3] = part(RolePart::PredatorWorkers);
      break;
  }
  return s;
}

bool CarriesRoleVim(bool on, int index, bool bot, bool hasCreature) {
  return on && ValidSeat(index) && !bot && hasCreature;
}

unsigned ChangeFilter::Changed(int seat, const SlotValues& now) const {
  if (!ValidSeat(seat)) return 0;
  unsigned mask = 0;
  for (int i = 0; i < kSlots; ++i)
    if (!((known_[seat] >> i) & 1u) || sent_[seat].v[i] != now.v[i]) mask |= 1u << i;
  return mask;
}

void ChangeFilter::Sent(int seat, const SlotValues& now, unsigned mask) {
  if (!ValidSeat(seat)) return;
  for (int i = 0; i < kSlots; ++i)
    if ((mask >> i) & 1u) sent_[seat].v[i] = now.v[i];
  known_[seat] |= mask & kAllSlots;
}

void ChangeFilter::Forget(int seat, unsigned mask) {
  if (ValidSeat(seat)) known_[seat] &= ~mask;
}

std::string SetStacksChunk(const std::vector<SeatUpdate>& updates) {
  std::string c =
      "local r = {} "
      "local function s(o, n, v) "
      "local m = nModifier.GetFirstModifierByGUID(o, nUtil.SPID(n)) "
      "if m == nil or m == kObjIDNone then return 1 end "
      "nModifier.SetStackCount(m, v) return 0 end ";
  char b[160];
  for (const SeatUpdate& u : updates) {
    if (!ValidSeat(u.seat) || !u.creature || !(u.mask & kAllSlots)) continue;
    std::snprintf(b, sizeof b, "do local ok, e = pcall(function() local o = nUtil.ToGUID('0x%08X') return 0", u.creature);
    c += b;
    for (int i = 0; i < kSlots; ++i) {
      if (!((u.mask >> i) & 1u)) continue;
      std::snprintf(b, sizeof b, " + s(o, '%s', %u)", kSlotScripts[i], static_cast<unsigned>(u.values.v[i]));
      c += b;
    }
    std::snprintf(b, sizeof b,
                  " end) r[#r + 1] = '%d=' .. (ok and (e == 0 and 'ok' or ('missing ' .. tostring(e))) or ('error ' "
                  ".. tostring(e))) end ",
                  u.seat);
    c += b;
  }
  c += "return table.concat(r, ';')";
  return c;
}

unsigned SeatsSet(const std::string& result) {
  unsigned mask = 0;
  std::size_t at = 0;
  while (at <= result.size()) {
    std::size_t end = result.find(';', at);
    if (end == std::string::npos) end = result.size();
    const std::string part = result.substr(at, end - at);
    const std::size_t eq = part.find('=');
    if (eq != std::string::npos && eq > 0 && eq <= 2 && part.compare(eq + 1, std::string::npos, "ok") == 0) {
      bool digits = true;
      for (std::size_t k = 0; k < eq; ++k) digits = digits && part[k] >= '0' && part[k] <= '9';
      const int seat = digits ? std::atoi(part.substr(0, eq).c_str()) : -1;
      if (ValidSeat(seat)) mask |= 1u << seat;
    }
    at = end + 1;
  }
  return mask;
}

std::string FormatSlots(const SlotValues& s) {
  char b[96];
  std::snprintf(b, sizeof b, "role %u, a %u, b %u, c %u", static_cast<unsigned>(s.v[0]), static_cast<unsigned>(s.v[1]),
                static_cast<unsigned>(s.v[2]), static_cast<unsigned>(s.v[3]));
  return b;
}

}  // namespace gms::stats::rolevim
