// gms/core/matchrec/world.h's U lines (format 3, [host] match_record_units): every lane minion, jungle creature and
// well worker of each world sample, after the sample's format-2 lines; the format from the switches; the format-2 lines
// byte for byte the same with the units on or off; the size cap with the units; the bytes a match minute. Writes a whole
// format-3 file to GMS_MATCHREC_SAMPLE_UNITS when set (for the reader's check).
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <memory>
#include <string>
#include <vector>

#include "core/matchrec/matchrec.h"
#include "core/matchrec/world.h"
#include "tests/check.h"

using namespace gms::matchrec;
namespace b2 = gms::bots2;

namespace {

b2::Unit Unit(std::uint32_t id, int team, int npc, float x, float y, float hp, float maxHp, unsigned seen = 6) {
  b2::Unit u;
  u.id = id;
  u.team = team;
  u.npc = npc;
  u.pos = b2::V(x, y);
  u.hp = hp;
  u.maxHp = maxHp;
  u.seenBy = seen;
  return u;
}

// One lane (0,0)-(100,0) and a second (0,40)-(100,40); minions on each and one off both; a camp with two creatures and
// a stray creature; a well with a worker beside it and one far away; a Binding.
b2::World UnitWorld() {
  b2::World w;
  gms::bots::LanePath a, b;
  a.lane = 1;
  a.knots = {b2::V(0, 0), b2::V(50, 0), b2::V(100, 0)};
  b.lane = 2;
  b.knots = {b2::V(0, 40), b2::V(100, 40)};
  w.lanes = {a, b};
  w.minions = {Unit(0x101, 1, b2::kNpcMelee, 30, 1, 300, 400), Unit(0x102, 2, b2::kNpcRanged, 40, 25, 200, 250),
               Unit(0x103, 2, b2::kNpcSuper, 60, 90, 1200.4f, 1500)};
  w.creeps = {Unit(0xC1, 0, b2::kNpcCreep, 50, 50, 500, 500, 2), Unit(0xC2, 0, b2::kNpcObjectiveMinor, 52, 50, 300, 500, 0),
              Unit(0xC7, 0, b2::kNpcCreep, -5, -5, 80, 80, 7)};
  b2::Well wl;
  wl.id = 0xE1;
  wl.pos = b2::V(10, 60);
  wl.owner = 1;
  w.wells.push_back(wl);
  w.workers = {Unit(0x301, 1, b2::kNpcWorker, 14, 62, 100, 100, 6), Unit(0x302, 2, b2::kNpcWorker, 200, 200, 90, 100, 4)};
  b2::Structure s;
  s.id = 0xB1;
  s.team = 1;
  s.pos = b2::V(20, 5);
  s.hp = s.maxHp = 3000.f;
  s.seenBy = 6;
  w.structures.push_back(s);
  return w;
}

std::vector<CampState> UnitCamps() {
  CampState c;
  c.marker = 0xAA01;
  c.name = "Camp_Wolves";
  c.alive = true;
  c.spawns = 1;
  c.members = {0xC1, 0xC2};
  return {c};
}

WorldRecorder Recorder(bool units) {
  WorldConfig cfg;
  cfg.units = units;
  return WorldRecorder(cfg);
}

std::vector<std::string> Without(const std::vector<std::string>& lines, char t) {
  std::vector<std::string> out;
  for (const std::string& l : lines)
    if (l.empty() || l[0] != t) out.push_back(l);
  return out;
}

}  // namespace

GMS_TEST(MatchRecUnitsFormat) {
  CHECK_EQ(FormatFor(false, false), 1);
  CHECK_EQ(FormatFor(false, true), 1);  // the units need the world
  CHECK_EQ(FormatFor(true, false), 2);
  CHECK_EQ(FormatFor(true, true), 3);
  auto sink = std::make_unique<StringSink>();
  StringSink* raw = sink.get();
  Writer wr;
  CHECK(wr.Open(std::move(sink), 1u << 20, 4096, FormatFor(true, true)));
  wr.Close(0, "end");
  CHECK_EQ(raw->data.substr(0, 14), std::string("#dgmatchrec\t3\n"));
}

GMS_TEST(MatchRecUnitsLines) {
  WorldRecorder r = Recorder(true);
  std::vector<std::string> out;
  r.Sample(0, UnitWorld(), UnitCamps(), &out);
  // the U lines close the sample: 3 minions, 3 creatures, 2 workers
  CHECK(out.size() > 8u);
  const std::vector<std::string> u(out.end() - 8, out.end());
  CHECK_EQ(u[0], std::string("U\t0\tM\t00000101\t1\t0\t30.0\t1.0\t300\t400\t1\t-\n"));
  CHECK_EQ(u[1], std::string("U\t0\tM\t00000102\t2\t1\t40.0\t25.0\t200\t250\t2\t-\n"));  // 15 from lane 2, 25 from 1
  CHECK_EQ(u[2], std::string("U\t0\tM\t00000103\t2\t2\t60.0\t90.0\t1200\t1500\t0\t-\n"));  // off both lanes
  CHECK_EQ(u[3], std::string("U\t0\tC\t000000C1\t0\t3\t50.0\t50.0\t500\t500\t0000AA01\t2\n"));
  CHECK_EQ(u[4], std::string("U\t0\tC\t000000C2\t0\t6\t52.0\t50.0\t300\t500\t0000AA01\t0\n"));
  CHECK_EQ(u[5], std::string("U\t0\tC\t000000C7\t0\t3\t-5.0\t-5.0\t80\t80\t-\t6\n"));  // no camp; seen-by bits 1-2 only
  CHECK_EQ(u[6], std::string("U\t0\tW\t00000301\t1\t12\t14.0\t62.0\t100\t100\t000000E1\t6\n"));
  CHECK_EQ(u[7], std::string("U\t0\tW\t00000302\t2\t12\t200.0\t200.0\t90\t100\t-\t4\n"));  // no well within reach
  CHECK_EQ(r.Counts().byType['U' - 'A'], 8u);
  std::uint64_t ub = 0;
  for (const std::string& l : u) ub += l.size();
  CHECK_EQ(r.Counts().unitBytes, ub);
  // every sample, also when nothing changed (the units are the sample's, not change lines)
  out.clear();
  r.Sample(1000, UnitWorld(), UnitCamps(), &out);
  int n = 0;
  for (const std::string& l : out) n += l[0] == 'U';
  CHECK_EQ(n, 8);
}

// With the units off the recorder writes exactly format 2's lines; with them on, the same lines plus the U lines.
GMS_TEST(MatchRecUnitsOffIsFormat2) {
  WorldRecorder off = Recorder(false), on = Recorder(true), plain;
  b2::World w = UnitWorld();
  for (int s = 0; s <= 62; ++s) {
    if (s == 10) w.creeps.pop_back();
    if (s == 20) w.structures.clear();
    w.minions[0].pos.x += 1.f;
    std::vector<std::string> a, b, c;
    off.Sample(1000LL * s, w, UnitCamps(), &a);
    on.Sample(1000LL * s, w, UnitCamps(), &b);
    plain.Sample(1000LL * s, w, UnitCamps(), &c);
    CHECK(a == c);  // the default config is the units off
    CHECK(Without(b, 'U') == a);
    for (const std::string& l : a) CHECK(l[0] != 'U');
    CHECK_EQ(b.size() - a.size(), w.minions.size() + w.creeps.size() + w.workers.size());
  }
  CHECK_EQ(off.Counts().unitBytes, 0u);
  CHECK_EQ(off.Counts().keyframes, on.Counts().keyframes);
}

// A full map's units for an hour at a small cap: the file stays under the cap and ends with one X cap line.
GMS_TEST(MatchRecUnitsCap) {
  b2::World w = UnitWorld();
  for (int i = 0; i < 40; ++i) w.minions.push_back(Unit(0x1000 + i, 1 + i % 2, i % 3, 2.f * i, 0.5f, 400, 400));
  for (int i = 0; i < 30; ++i) w.creeps.push_back(Unit(0x2000 + i, 0, 3, 50.f, 50.f + i, 800, 800, 0));
  const std::size_t cap = 256u * 1024u;
  auto sink = std::make_unique<StringSink>();
  StringSink* raw = sink.get();
  Writer wr;
  CHECK(wr.Open(std::move(sink), cap, 16 * 1024, FormatFor(true, true)));
  WorldRecorder r = Recorder(true);
  for (int s = 0; s < 3600 && wr.Active(); ++s) {
    std::vector<std::string> lines;
    r.Sample(1000LL * s, w, UnitCamps(), &lines);
    for (const std::string& l : lines) wr.Line(1000LL * s, l);
  }
  wr.Close(3600000, "end");
  CHECK(wr.Stats().capped);
  CHECK(raw->data.size() <= cap);
  const std::size_t x = raw->data.rfind("\nX\t");
  CHECK(x != std::string::npos);
  CHECK_EQ(raw->data.substr(raw->data.size() - 4), std::string("cap\n"));
  CHECK_EQ(raw->data.find("\nX\t"), x);  // one X line only
}

// The plain once-a-second cost of the units at a busy moment of a two-lane match (as RECFMT2's bots session averaged:
// 38 minions, 29 creatures; and 20 workers): the bytes a match minute.
GMS_TEST(MatchRecUnitsSize) {
  b2::World w = UnitWorld();
  w.minions.clear();
  w.creeps.clear();
  w.workers.clear();
  for (int i = 0; i < 38; ++i)
    w.minions.push_back(Unit(0x7C710000u + i, 1 + i % 2, i % 3, -312.5f + 17.25f * i, -201.25f, 412, 455));
  for (int i = 0; i < 29; ++i) w.creeps.push_back(Unit(0x7C720000u + i, 0, 3, 105.5f + i, -55.25f, 820, 820, 2));
  for (int i = 0; i < 20; ++i) w.workers.push_back(Unit(0x7C730000u + i, 1 + i % 2, 12, 10.f, 61.f, 300, 300, 6));
  WorldRecorder r = Recorder(true);
  for (int s = 0; s < 60; ++s) {
    std::vector<std::string> out;
    r.Sample(1000LL * s + 123456, w, UnitCamps(), &out);
  }
  const double kb = static_cast<double>(r.Counts().unitBytes) / 1024.0;
  std::printf("  units: 87 a sample, %.1f KB a match minute (%.1f bytes a line)\n", kb,
              static_cast<double>(r.Counts().unitBytes) / static_cast<double>(r.Counts().byType['U' - 'A']));
  CHECK(kb < 400.0);
}

// A whole format-3 file as the host writes it, for the reader: written to GMS_MATCHREC_SAMPLE_UNITS when set, with the
// host's end lines beside it (<file>.log).
GMS_TEST(MatchRecUnitsFile) {
  auto sink = std::make_unique<StringSink>();
  StringSink* raw = sink.get();
  Writer wr;
  CHECK(wr.Open(std::move(sink), 1u << 20, 4096, FormatFor(true, true)));
  wr.Line(0, EncodeMeta("match", "8"));
  wr.Line(0, EncodeMeta("map", "SM_Map_v5.Level"));
  wr.Line(0, EncodeMeta("rate_hz", "5"));
  wr.Line(0, EncodeMeta("world_hz", "1"));
  wr.Line(0, EncodeMeta("keyframe_ms", "60000"));
  wr.Line(0, EncodeMeta("units", "1"));
  SeatInfo p0;
  p0.seat = 0;
  p0.team = 1;
  p0.user = 1000000001;
  p0.noun = 0xF60BF244u;
  p0.shaper = "savage.Noun";
  p0.role = 2;
  wr.Line(0, EncodeSeat(p0));
  WorldRecorder r = Recorder(true);
  b2::World w = UnitWorld();
  for (int s = 0; s <= 12; ++s) {
    const std::int64_t ms = 1000LL * s;
    Snapshot sn;
    sn.seat = 0;
    sn.state = kAlive;
    sn.hp = sn.hpMax = 500.f;
    sn.level = 1;
    sn.gold = sn.totalGold = 475.f;
    sn.seenBy = 6;
    wr.Line(ms, EncodeSnapshot(ms, sn));
    if (s == 5) w.minions.pop_back();  // a minion dies
    if (s == 8) w.creeps.erase(w.creeps.begin());  // a creature of the camp dies
    for (b2::Unit& m : w.minions) m.pos.x += 3.f;
    std::vector<std::string> lines;
    r.Sample(ms, w, UnitCamps(), &lines);
    for (const std::string& l : lines) wr.Line(ms, l);
  }
  wr.Line(12000, EncodeEvent(12000, "end", {"1", "0", "12000"}));
  Final f;
  f.seat = 0;
  f.level = 1;
  f.totalGold = 475;
  wr.Line(12000, EncodeFinal(12000, f));
  wr.Close(12000, "end");
  CHECK(raw->data.find("\nU\t12000\tW\t00000302\t") != std::string::npos);
  const char* path = std::getenv("GMS_MATCHREC_SAMPLE_UNITS");
  if (!path || !*path) return;
  std::FILE* out = std::fopen(path, "wb");
  CHECK(out != nullptr);
  if (!out) return;
  std::fwrite(raw->data.data(), 1, raw->data.size(), out);
  std::fclose(out);
  const std::string log = std::string(path) + ".log";
  std::FILE* lf = std::fopen(log.c_str(), "wb");
  CHECK(lf != nullptr);
  if (!lf) return;
  std::fputs("  1 [  1] match: playerFinish for player 0: {\"t\":\"playerFinish\",\"stats\":{\"kills\":0,\"deaths\":0,"
             "\"assists\":0,\"gold\":475}}\n",
             lf);
  std::fclose(lf);
  std::printf("  a format-3 file: %s (%zu bytes) and its log\n", path, raw->data.size());
}
