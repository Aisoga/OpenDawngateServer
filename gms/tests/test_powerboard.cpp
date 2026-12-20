// gms/core/mods/powerboard: the ten power levels as six stack counts for the Tab scoreboard, and the Lua that sets them.
#include <cmath>
#include <cstdint>
#include <string>
#include <vector>

#include "core/matchflow/mapfix.h"
#include "core/mods/powerboard.h"
#include "core/replication/owner_only.h"
#include "core/stats/rolevim.h"
#include "tests/check.h"

namespace pb = gms::mods::powerboard;

namespace {

void Teams(pb::Seat (&s)[pb::kSeats]) {
  for (int i = 0; i < pb::kSeats; ++i) s[i].team = i < 5 ? 1 : 2;
}

}  // namespace

GMS_TEST(PowerBoardNames) {
  for (int i = 0; i < pb::kSlots; ++i) CHECK_EQ(gms::mapfix::ModifierGuid(pb::kSlotScripts[i]), pb::kSlotGuids[i]);
  CHECK_EQ(gms::mapfix::ModifierGuid("modifier_DG_Power"), 0x2CA39B6Cu);  // the text script the client's class asks for
}

GMS_TEST(PowerBoardCounts) {
  pb::Seat s[pb::kSeats];
  Teams(s);
  const int levels[pb::kSeats] = {0, 1, 99, 100, 999, 1000, 123456, 7, 0, 42};
  for (int i = 0; i < pb::kSeats; ++i) s[i].level = levels[i];
  const pb::Slots v = pb::Encode(s, 2);
  // 1,1,1,1,1,2,2,2,2,2 from seat 0 up: 121 + 2 * (243 + 729 + 2187 + 6561 + 19683)
  CHECK_EQ(v.v[pb::kRoster], 200000u + 121u + 58806u);
  CHECK_EQ(v.v[1], 2u + 0u + 1000u * 1u);
  CHECK_EQ(v.v[2], 2u + 99u + 1000u * 100u);
  CHECK_EQ(v.v[3], 2u + 999u + 1000u * 999u);  // 1000 is sent as 999
  CHECK_EQ(v.v[4], 2u + 999u + 1000u * 7u);    // 123456 too
  CHECK_EQ(v.v[5], 2u + 0u + 1000u * 42u);
  int own = 0;
  pb::Seat back[pb::kSeats];
  CHECK(pb::Decode(v, &own, back));
  CHECK_EQ(own, 2);
  for (int i = 0; i < pb::kSeats; ++i) {
    CHECK_EQ(back[i].team, s[i].team);
    CHECK_EQ(back[i].level, levels[i] > 999 ? 999 : levels[i]);
  }
}

GMS_TEST(PowerBoardLimits) {
  pb::Seat s[pb::kSeats];
  Teams(s);
  for (auto& p : s) p.team = 2, p.level = 1 << 30;
  const pb::Slots v = pb::Encode(s, 2);
  for (std::uint32_t c : v.v) {
    CHECK(c <= pb::kMaxStacks);
    CHECK(static_cast<std::uint32_t>(static_cast<float>(c)) == c);  // exact in the game's Lua numbers
  }
}

GMS_TEST(PowerBoardEverySeatAndLevel) {
  // each seat's number comes back alone, whatever the other seats have
  const int levels[] = {0, 1, 9, 10, 99, 100, 101, 998, 999};
  for (int seat = 0; seat < pb::kSeats; ++seat)
    for (int level : levels) {
      pb::Seat s[pb::kSeats], back[pb::kSeats];
      Teams(s);
      s[seat].level = level;
      int own = 0;
      CHECK(pb::Decode(pb::Encode(s, 1), &own, back));
      for (int i = 0; i < pb::kSeats; ++i) CHECK_EQ(back[i].level, i == seat ? level : 0);
    }
}

GMS_TEST(PowerBoardExactInTheScript) {
  // modifier_DG_Power.lua's arithmetic in the game's 4-byte Lua numbers (a % b is a - floor(a / b) * b): every pair
  const auto mod = [](float a, float b) { return a - std::floor(a / b) * b; };
  unsigned bad = 0;
  for (int a = 0; a <= pb::kMaxLevel; ++a)
    for (int b = 0; b <= pb::kMaxLevel; ++b) {
      const float pair = static_cast<float>(2 + a + 1000 * b);
      const float low = mod(pair - 2.f, 1000.f);
      const float high = (pair - 2.f - low) / 1000.f;
      bad += low != static_cast<float>(a) || high != static_cast<float>(b);
    }
  for (std::uint32_t d = 0; d < 59049u; ++d)
    for (std::uint32_t own = 1; own <= 2; ++own) {
      const float roster = static_cast<float>(own * pb::kTeamUnit + d);
      float digits = mod(roster, 100000.f);
      bad += (roster - digits) / 100000.f != static_cast<float>(own);
      std::uint32_t want = d;
      for (int i = 0; i < pb::kSeats; ++i, want /= 3) {
        bad += mod(digits, 3.f) != static_cast<float>(want % 3);
        digits = (digits - mod(digits, 3.f)) / 3.f;
      }
    }
  CHECK_EQ(bad, 0u);
}

GMS_TEST(PowerBoardNobodyAndNotSetYet) {
  // a game with three players: the empty seats stay empty
  pb::Seat s[pb::kSeats], back[pb::kSeats];
  s[0] = {1, 12};
  s[6] = {2, 3};
  s[9] = {2, 0};
  int own = 0;
  pb::Slots v = pb::Encode(s, 1);
  CHECK(pb::Decode(v, &own, back));
  for (int i = 0; i < pb::kSeats; ++i) CHECK_EQ(back[i].team, s[i].team);
  CHECK_EQ(back[6].level, 3);
  // no team: nothing at all
  for (std::uint32_t c : pb::Encode(s, 0).v) CHECK_EQ(c, 0u);
  // a carrier made a moment ago holds 1: no roster, and no level for its pair
  v.v[4] = 1;
  CHECK(pb::Decode(v, &own, back));
  CHECK_EQ(back[6].level, -1);
  CHECK_EQ(back[7].level, -1);
  CHECK_EQ(back[0].level, 12);
  v.v[pb::kRoster] = 1;
  CHECK(!pb::Decode(v, &own, back));
  v.v[pb::kRoster] = 0;
  CHECK(!pb::Decode(v, &own, back));
  v.v[pb::kRoster] = 100000u + 59049u;
  CHECK(!pb::Decode(v, &own, back));
}

GMS_TEST(PowerBoardChangedAndLua) {
  pb::Seat s[pb::kSeats];
  Teams(s);
  const pb::Slots a = pb::Encode(s, 1);
  CHECK_EQ(pb::Changed(a, pb::Slots(), 0), 0x3Fu);  // nothing confirmed yet: all six
  CHECK_EQ(pb::Changed(a, a, 0x3F), 0u);
  s[3].level = 4;
  const pb::Slots b = pb::Encode(s, 1);
  CHECK_EQ(pb::Changed(b, a, 0x3F), 1u << 2);          // one purchase: one count
  CHECK_EQ(pb::Changed(b, a, 0x3F & ~1u), 1u << 2 | 1u);  // and a carrier made again
  const std::string st = pb::SetStacksStatement(7, 0x0200002Au, b, 1u << 2);
  CHECK(st.find("nUtil.ToGUID('0x0200002A') return 0 + s(o, 'modifier_DG_Power_2', 4002) end)") != std::string::npos);
  CHECK(st.find("r[#r + 1] = '7=' ..") != std::string::npos);
  CHECK(st.find("Roster") == std::string::npos);
  CHECK_EQ(gms::stats::rolevim::SeatsSet("7=ok;8=missing 1;9=ok"), 1u << 7 | 1u << 9);
}

GMS_TEST(PowerBoardFormat) {
  pb::Seat s[pb::kSeats];
  s[0] = {1, 0};
  s[9] = {2, 120};
  CHECK_EQ(pb::Format(s), std::string("1:0 - - - - - - - - 2:120"));
}

GMS_TEST(PowerBoardOwnerOnly) {
  // every carrier's creation goes to its owner alone
  gms::OwnerOnlyModifiers o;
  o.Set(std::vector<std::uint32_t>(pb::kSlotGuids, pb::kSlotGuids + pb::kSlots));
  for (std::uint32_t g : pb::kSlotGuids) CHECK(o.IsOwnerOnly(g));
  CHECK(!o.IsOwnerOnly(0x2CA39B6Cu));
}
