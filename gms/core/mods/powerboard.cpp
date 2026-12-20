// The power levels on the Tab scoreboard; see powerboard.h.
#include "core/mods/powerboard.h"

#include <cstdio>

namespace gms::mods::powerboard {

const char* const kSlotScripts[kSlots] = {"modifier_DG_Power_Roster", "modifier_DG_Power_1", "modifier_DG_Power_2",
                                          "modifier_DG_Power_3",      "modifier_DG_Power_4", "modifier_DG_Power_5"};

Slots Encode(const Seat (&seats)[kSeats], int ownTeam) {
  Slots s;
  if (ownTeam != 1 && ownTeam != 2) return s;
  std::uint32_t digit = 1;
  s.v[kRoster] = static_cast<std::uint32_t>(ownTeam) * kTeamUnit;
  for (int i = 0; i < kSeats; ++i, digit *= 3) {
    const Seat& p = seats[i];
    const bool there = p.team == 1 || p.team == 2;
    if (there) s.v[kRoster] += digit * static_cast<std::uint32_t>(p.team);
    const std::uint32_t level =
        !there || p.level < 0 ? 0u : static_cast<std::uint32_t>(p.level > kMaxLevel ? kMaxLevel : p.level);
    s.v[1 + i / 2] += i % 2 ? level * 1000u : 2u + level;
  }
  return s;
}

bool Decode(const Slots& s, int* ownTeam, Seat (&seats)[kSeats]) {
  const std::uint32_t own = s.v[kRoster] / kTeamUnit;
  std::uint32_t digits = s.v[kRoster] % kTeamUnit;
  if ((own != 1 && own != 2) || digits >= 59049u) return false;  // 3^10
  *ownTeam = static_cast<int>(own);
  for (int i = 0; i < kSeats; ++i, digits /= 3) {
    seats[i].team = static_cast<int>(digits % 3);
    const std::uint32_t pair = s.v[1 + i / 2];
    seats[i].level = pair < 2 ? -1 : static_cast<int>(i % 2 ? (pair - 2) / 1000 : (pair - 2) % 1000);
  }
  return true;
}

unsigned Changed(const Slots& now, const Slots& sent, unsigned known) {
  unsigned mask = 0;
  for (int i = 0; i < kSlots; ++i)
    if (!((known >> i) & 1u) || now.v[i] != sent.v[i]) mask |= 1u << i;
  return mask;
}

const char kSetStacksPrologue[] =
    "local r = {} "
    "local function s(o, n, v) "
    "local m = nModifier.GetFirstModifierByGUID(o, nUtil.SPID(n)) "
    "if m == nil or m == kObjIDNone then return 1 end "
    "nModifier.SetStackCount(m, v) return 0 end ";
const char kSetStacksEpilogue[] = "return table.concat(r, ';')";

std::string SetStacksStatement(int seat, std::uint32_t creature, const Slots& s, unsigned mask) {
  char b[200];
  std::snprintf(b, sizeof b, "do local ok, e = pcall(function() local o = nUtil.ToGUID('0x%08X') return 0",
                static_cast<unsigned>(creature));
  std::string c = b;
  for (int i = 0; i < kSlots; ++i) {
    if (!((mask >> i) & 1u)) continue;
    std::snprintf(b, sizeof b, " + s(o, '%s', %u)", kSlotScripts[i], static_cast<unsigned>(s.v[i]));
    c += b;
  }
  std::snprintf(b, sizeof b,
                " end) r[#r + 1] = '%d=' .. (ok and (e == 0 and 'ok' or ('missing ' .. tostring(e))) or ('error ' .. "
                "tostring(e))) end ",
                seat);
  return c + b;
}

std::string Format(const Seat (&seats)[kSeats]) {
  std::string out;
  char b[32];
  for (const Seat& p : seats) {
    if (!out.empty()) out += ' ';
    if (p.team == 1 || p.team == 2)
      std::snprintf(b, sizeof b, "%d:%d", p.team, p.level);
    else
      std::snprintf(b, sizeof b, "-");
    out += b;
  }
  return out;
}

}  // namespace gms::mods::powerboard
