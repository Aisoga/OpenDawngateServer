// gms/core/stats/rolevim (ROLETIP2): the role-vim tooltip's slots per role, whole vim, the change filter, who gets
// carriers, the Lua chunk and its result.
#include <cstdint>
#include <limits>
#include <string>
#include <vector>

#include "core/matchflow/mapfix.h"
#include "core/stats/gold.h"
#include "core/stats/rolevim.h"
#include "tests/check.h"

using namespace gms::stats;
namespace rv = gms::stats::rolevim;

namespace {

// A ledger with every kind of part for seat 2, and a Tactician's hits for seat 5.
RoleLedger SampleLedger() {
  RoleLedger l;
  l.OnRoleGold(2, GrantContext::Minion, true, 12.0, true);           // last hit 12
  l.OnRoleGold(2, GrantContext::Minion, true, 12.4, true);           // last hit 24.4
  l.OnHandlerChange(2, kGuidRoleGladiator, 48.0);                   // stored 48
  l.OnRoleGold(2, GrantContext::Minion, false, 4.0, true);          // proximity 4
  l.OnRoleGold(2, GrantContext::Creature, false, 6.6, true);        // proximity 10.6
  l.OnHandlerChange(2, kGuidRoleHunter, 30.0);                      // procs 30
  l.OnRoleGold(2, GrantContext::PlayerKill, true, 150.0, true);     // kill 150
  l.OnRoleGold(2, GrantContext::PlayerKill, false, 75.5, true);     // assist 75.5
  l.OnHandlerChange(2, kGuidRolePredator, 6.0);                     // workers 6
  l.OnTacticianHit(2, TacticianHit::Ranged, 20.0);                  // ranged 20
  l.OnTacticianHit(2, TacticianHit::Melee, 20.0);                   // melee 20
  l.OnTacticianHit(2, TacticianHit::Melee, 20.0);                   // melee 40
  l.OnTacticianHit(5, TacticianHit::Ranged, 20.0);
  return l;
}

rv::SlotValues Values(std::uint32_t r, std::uint32_t a, std::uint32_t b, std::uint32_t c) {
  rv::SlotValues s;
  s.v[0] = r;
  s.v[1] = a;
  s.v[2] = b;
  s.v[3] = c;
  return s;
}

}  // namespace

GMS_TEST(RoleVimGuidsAndNames) {
  // FNV-1 of the lower-case names (nUtil.SPID); the display script modifier_DG_RoleVim is 4105B103 (not a carrier)
  CHECK_EQ(rv::kSlotGuids[0], 0x76E89546u);
  CHECK_EQ(rv::kSlotGuids[1], 0x62B74F23u);
  CHECK_EQ(rv::kSlotGuids[2], 0x62B74F20u);
  CHECK_EQ(rv::kSlotGuids[3], 0x62B74F21u);
  CHECK_EQ(std::string(rv::kSlotScripts[0]), std::string("modifier_DG_RoleVim_Role"));
  CHECK_EQ(std::string(rv::kSlotScripts[3]), std::string("modifier_DG_RoleVim_3"));
  for (int i = 0; i < rv::kSlots; ++i) CHECK_EQ(gms::mapfix::ModifierGuid(rv::kSlotScripts[i]), rv::kSlotGuids[i]);
  CHECK_EQ(gms::mapfix::ModifierGuid("modifier_DG_RoleVim"), 0x4105B103u);
  CHECK_EQ(gms::mapfix::ModifierGuid("modifier_Role_Tactician_RangedMarker"), kGuidTacticianRangedMarker);
  CHECK_EQ(gms::mapfix::ModifierGuid("modifier_Role_Tactician_MeleeMarker"), kGuidTacticianMeleeMarker);
}

GMS_TEST(RoleVimWholeVim) {
  CHECK_EQ(rv::WholeVim(0.0), 0u);
  CHECK_EQ(rv::WholeVim(0.49), 0u);
  CHECK_EQ(rv::WholeVim(0.5), 1u);
  CHECK_EQ(rv::WholeVim(24.4), 24u);
  CHECK_EQ(rv::WholeVim(24.5), 25u);
  CHECK_EQ(rv::WholeVim(-30.0), 0u);  // a part never goes negative on the HUD
  CHECK_EQ(rv::WholeVim(1e12), rv::kMaxStacks);
  const double nan = std::numeric_limits<double>::quiet_NaN();
  CHECK_EQ(rv::WholeVim(nan), 0u);
}

GMS_TEST(RoleVimSlotsPerRole) {
  const RoleLedger l = SampleLedger();
  const rv::SlotValues glad = rv::Slots(rv::kRoleGladiator, l, 2);
  CHECK(glad == Values(1, 24, 48, 0));
  const rv::SlotValues tac = rv::Slots(rv::kRoleTactician, l, 2);
  CHECK(tac == Values(2, 11, 20, 40));
  const rv::SlotValues hunt = rv::Slots(rv::kRoleHunter, l, 2);
  CHECK(hunt == Values(3, 30, 0, 0));
  const rv::SlotValues pred = rv::Slots(rv::kRolePredator, l, 2);
  CHECK(pred == Values(4, 150, 76, 6));
  // an unknown role, a bad seat: every slot 0 (the display script then shows nothing of ours)
  CHECK(rv::Slots(4, l, 2) == Values(0, 0, 0, 0));
  CHECK(rv::Slots(-1, l, 2) == Values(0, 0, 0, 0));
  CHECK(rv::Slots(rv::kRoleTactician, l, kSeats) == Values(0, 0, 0, 0));
  // another seat's parts stay its own
  CHECK(rv::Slots(rv::kRoleTactician, l, 5) == Values(2, 0, 20, 0));
  CHECK(rv::Slots(rv::kRoleGladiator, l, 0) == Values(1, 0, 0, 0));
}

GMS_TEST(RoleVimChangeFilter) {
  rv::ChangeFilter f;
  const rv::SlotValues a = Values(2, 11, 20, 40);
  // nothing sent yet: every slot
  CHECK_EQ(f.Changed(3, a), 0xFu);
  f.Sent(3, a, 0xF);
  CHECK_EQ(f.Changed(3, a), 0u);  // no change, no send
  // one slot changed: one send of that slot
  const rv::SlotValues b = Values(2, 11, 40, 40);
  CHECK_EQ(f.Changed(3, b), 0x4u);
  // rounding: 11.4 and 11.0 are the same whole vim, 11.5 is not
  RoleLedger l;
  l.OnRoleGold(3, GrantContext::Minion, false, 11.4, true);
  CHECK_EQ(f.Changed(3, rv::Slots(rv::kRoleTactician, l, 3)) & 0x2u, 0u);
  l.OnRoleGold(3, GrantContext::Minion, false, 0.1, true);
  CHECK_EQ(f.Changed(3, rv::Slots(rv::kRoleTactician, l, 3)) & 0x2u, 0x2u);
  // a slot not confirmed (the Lua failed) stays changed
  f.Sent(3, b, 0x0);
  CHECK_EQ(f.Changed(3, b), 0x4u);
  f.Sent(3, b, 0x4);
  CHECK_EQ(f.Changed(3, b), 0u);
  // a carrier made again holds 1: its slot is sent again although the value is the same
  f.Forget(3, 0x2);
  CHECK_EQ(f.Changed(3, b), 0x2u);
  // seats are separate; a bad seat reports nothing
  CHECK_EQ(f.Changed(4, b), 0xFu);
  CHECK_EQ(f.Changed(-1, b), 0u);
  CHECK_EQ(f.Changed(kSeats, b), 0u);
  f.Forget(3);
  CHECK_EQ(f.Changed(3, b), 0xFu);
}

GMS_TEST(RoleVimWhoGetsCarriers) {
  CHECK(rv::CarriesRoleVim(true, 0, false, true));
  CHECK(rv::CarriesRoleVim(true, 9, false, true));
  CHECK(!rv::CarriesRoleVim(true, 3, true, true));    // a bot never
  CHECK(!rv::CarriesRoleVim(true, 10, false, true));  // a spectator's index (10-14) never
  CHECK(!rv::CarriesRoleVim(true, 14, false, false));
  CHECK(!rv::CarriesRoleVim(true, -1, false, true));
  CHECK(!rv::CarriesRoleVim(true, 2, false, false));  // no creature yet
  CHECK(!rv::CarriesRoleVim(false, 0, false, true));  // [host] role_vim_tip 0: nobody
}

GMS_TEST(RoleVimChunk) {
  std::vector<rv::SeatUpdate> u;
  u.push_back(rv::SeatUpdate{0, 0x7C77012Eu, 0x5u, Values(2, 11, 20, 40)});
  u.push_back(rv::SeatUpdate{4, 0x7C770131u, 0x8u, Values(4, 150, 76, 6)});
  u.push_back(rv::SeatUpdate{12, 0x7C770140u, 0xFu, Values(1, 1, 1, 1)});  // a bad seat: left out
  u.push_back(rv::SeatUpdate{5, 0u, 0xFu, Values(1, 1, 1, 1)});            // no creature: left out
  u.push_back(rv::SeatUpdate{6, 0x7C770150u, 0x0u, Values(1, 1, 1, 1)});   // nothing changed: left out
  const std::string c = rv::SetStacksChunk(u);
  const std::string want =
      "local r = {} local function s(o, n, v) local m = nModifier.GetFirstModifierByGUID(o, nUtil.SPID(n)) if m == "
      "nil or m == kObjIDNone then return 1 end nModifier.SetStackCount(m, v) return 0 end "
      "do local ok, e = pcall(function() local o = nUtil.ToGUID('0x7C77012E') return 0 + "
      "s(o, 'modifier_DG_RoleVim_Role', 2) + s(o, 'modifier_DG_RoleVim_2', 20) end) r[#r + 1] = '0=' .. (ok and "
      "(e == 0 and 'ok' or ('missing ' .. tostring(e))) or ('error ' .. tostring(e))) end "
      "do local ok, e = pcall(function() local o = nUtil.ToGUID('0x7C770131') return 0 + "
      "s(o, 'modifier_DG_RoleVim_3', 6) end) r[#r + 1] = '4=' .. (ok and (e == 0 and 'ok' or ('missing ' .. "
      "tostring(e))) or ('error ' .. tostring(e))) end "
      "return table.concat(r, ';')";
  CHECK_EQ(c, want);
  // nothing to set: the chunk still returns an empty string
  CHECK_EQ(rv::SetStacksChunk({}), std::string("local r = {} local function s(o, n, v) local m = "
                                               "nModifier.GetFirstModifierByGUID(o, nUtil.SPID(n)) if m == nil or m == "
                                               "kObjIDNone then return 1 end nModifier.SetStackCount(m, v) return 0 end "
                                               "return table.concat(r, ';')"));
}

GMS_TEST(RoleVimChunkResult) {
  CHECK_EQ(rv::SeatsSet("0=ok;4=ok"), 0x11u);
  CHECK_EQ(rv::SeatsSet("0=ok;4=missing 1;9=error x: attempt to call"), 0x1u);
  CHECK_EQ(rv::SeatsSet(""), 0u);
  CHECK_EQ(rv::SeatsSet("ok"), 0u);
  CHECK_EQ(rv::SeatsSet("=ok;10=ok;x=ok;1=okay"), 0u);  // no seat, a spectator's, not a number, not exactly ok
  CHECK_EQ(rv::SeatsSet("9=ok"), 0x200u);
}

GMS_TEST(RoleVimFormat) {
  CHECK_EQ(rv::FormatSlots(Values(2, 11, 20, 40)), std::string("role 2, a 11, b 20, c 40"));
}
