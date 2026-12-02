// gms/core/matchrec/world.h: the recorder's format-2 world lines from the second brain's World snapshot:
// the bytes of each line, the fronts by the brain's rule, change-only writing with keyframes, deaths of structures and
// wards, the camps' state from their members, the size of a full map's sample, and a whole format-2 file (written to
// GMS_MATCHREC_SAMPLE when set, with the host's end lines beside it, for a reader's check).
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

b2::Unit MakeUnit(std::uint32_t id, int team, int npc, float x, float y, float hp, float maxHp, unsigned seen = 6) {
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

b2::Structure MakeStructure(std::uint32_t id, int team, b2::Kind kind, float x, float y, float hp, float maxHp,
                            float reach) {
  b2::Structure s;
  s.id = id;
  s.team = team;
  s.kind = kind;
  s.pos = b2::V(x, y);
  s.hp = hp;
  s.maxHp = maxHp;
  s.reach = reach;
  s.seenBy = 6;
  return s;
}

// A small world: one straight lane (0,0)-(100,0), two minions of team 1 at 30 and 40, one of team 2 at 60, a Binding
// a team, a camp with two creatures, a well, the parasite, a ward.
b2::World SmallWorld() {
  b2::World w;
  gms::bots::LanePath lane;
  lane.lane = 1;
  lane.knots = {b2::V(0, 0), b2::V(50, 0), b2::V(100, 0)};
  w.lanes.push_back(lane);
  w.minions = {MakeUnit(0x101, 1, b2::kNpcMelee, 30, 1, 300, 400), MakeUnit(0x102, 1, b2::kNpcRanged, 40, -1, 200, 250),
               MakeUnit(0x201, 2, b2::kNpcMelee, 60, 0, 400, 400), MakeUnit(0x202, 2, b2::kNpcMelee, 60, 90, 400, 400)};
  w.structures = {MakeStructure(0xB1, 1, b2::Kind::kBinding, 20, 5, 3000, 3000, 14.5f),
                  MakeStructure(0xB2, 2, b2::Kind::kBinding, 80, 5, 2500, 3000, 14.5f)};
  w.creeps = {MakeUnit(0xC1, 0, b2::kNpcCreep, 50, 50, 500, 500, 2), MakeUnit(0xC2, 0, b2::kNpcCreep, 52, 50, 300, 500, 0)};
  b2::Well wl;
  wl.id = 0xE1;
  wl.pos = b2::V(10, 60);
  wl.owner = 1;
  wl.locked = false;
  wl.workers = 3;
  w.wells.push_back(wl);
  w.hasParasite = true;
  w.parasiteHittable = false;
  w.parasite = MakeUnit(0xF1, 0, b2::kNpcParasite, 0, -1, 9000, 9000, 6);
  w.wards = {MakeUnit(0xD1, 2, b2::kNpcWard, 70, 20, 1, 1, 4)};
  return w;
}

std::vector<CampState> SmallCamps() {
  CampState c;
  c.marker = 0xAA01;
  c.name = "Camp_Wolves";
  c.role = 0;
  c.pos[0] = 51.f;
  c.pos[1] = 50.f;
  c.alive = true;
  c.spawns = 1;
  c.icons = 6;
  c.members = {0xC1, 0xC2, 0xC9};  // 0xC9 died earlier
  CampState n;  // a camp not up yet
  n.marker = 0xAA02;
  n.name = "Camp_Boar";
  n.role = 1;
  n.icons = 0;
  return {c, n};
}

int CountType(const std::vector<std::string>& lines, char t) {
  int n = 0;
  for (const std::string& l : lines) n += !l.empty() && l[0] == t;
  return n;
}

std::string FirstOf(const std::vector<std::string>& lines, char t) {
  for (const std::string& l : lines)
    if (!l.empty() && l[0] == t) return l;
  return "";
}

}  // namespace

GMS_TEST(MatchRecWorldLines) {
  WorldRecorder r;
  std::vector<std::string> out;
  r.Sample(0, SmallWorld(), SmallCamps(), &out);
  CHECK_EQ(out[0], std::string("V\t0\t2\t2\t2\t1\t1\t1\t0\t1\n"));
  CHECK_EQ(FirstOf(out, 'L'), std::string("L\t0\t1\t0.0,0.0;50.0,0.0;100.0,0.0\n"));
  // the fronts: team 1's minions at 30 and 40, team 2's at 60 (the one at y 90 is off the lane): the midpoint 50
  CHECK_EQ(CountType(out, 'W'), 2);
  CHECK_EQ(out[2], std::string("W\t0\t1\t1\t50.0\t50.0\t0.0\t2\t40.0\t1\t60.0\t500\n"));
  CHECK_EQ(out[3], std::string("W\t0\t1\t2\t50.0\t50.0\t0.0\t1\t40.0\t2\t60.0\t400\n"));
  CHECK_EQ(FirstOf(out, 'T'), std::string("T\t0\t000000B1\t1\tB\tA\t20.0\t5.0\t3000\t3000\t14.5\t00000000\t0\t6\n"));
  CHECK_EQ(CountType(out, 'T'), 2);
  // the camp: two living members of three, their HP, seen by team 1 (0xC1's bit 2; 0xC2 unseen)
  CHECK_EQ(FirstOf(out, 'K'),
           std::string("K\t0\t0000AA01\tCamp_Wolves\t0\tA\t2\t800\t1000\t-\t-\t-\t6\t2\t51.0\t50.0\n"));
  CHECK_EQ(out[out.size() - 4], std::string("K\t0\t0000AA02\tCamp_Boar\t1\tN\t0\t0\t0\t-\t-\t-\t0\t0\t0.0\t0.0\n"));
  CHECK_EQ(FirstOf(out, 'Q'), std::string("Q\t0\t000000E1\t1\t0\t3\t0\t0\t-\t0\t10.0\t60.0\n"));
  CHECK_EQ(FirstOf(out, 'O'), std::string("O\t0\tparasite\tU\t000000F1\t9000\t9000\t0.0\t-1.0\t6\n"));
  CHECK_EQ(FirstOf(out, 'R'), std::string("R\t0\t000000D1\t2\tA\t70.0\t20.0\n"));
  CHECK_EQ(r.Counts().keyframes, 1u);

  // the same world a second later: the sample and the fronts only
  out.clear();
  r.Sample(1000, SmallWorld(), SmallCamps(), &out);
  CHECK_EQ(out.size(), 3u);
  CHECK_EQ(CountType(out, 'V') + CountType(out, 'W'), 3);

  // a hit Binding, a cleared camp with its respawn, a dead Binding, the ward gone, the parasite born
  b2::World w = SmallWorld();
  w.structures[0].hp = 2800.4f;
  w.structures[0].target = 0x201;
  w.structures.pop_back();
  w.wards.clear();
  w.parasiteHittable = true;
  w.creeps.clear();
  std::vector<CampState> camps = SmallCamps();
  camps[0].alive = false;
  camps[0].respawnAt = 95.5;
  camps[0].knownRespawnAt[1] = 95.5;
  camps[0].icons = 2;
  out.clear();
  r.Sample(2000, w, camps, &out);
  CHECK_EQ(CountType(out, 'T'), 2);
  CHECK_EQ(out[3], std::string("T\t2000\t000000B1\t1\tB\tA\t20.0\t5.0\t2800\t3000\t14.5\t00000201\t0\t6\n"));
  CHECK_EQ(out[4], std::string("T\t2000\t000000B2\t2\tB\tD\t80.0\t5.0\t0\t3000\t14.5\t00000000\t0\t6\n"));
  CHECK_EQ(FirstOf(out, 'K'),
           std::string("K\t2000\t0000AA01\tCamp_Wolves\t0\tD\t0\t0\t0\t95500\t-\t95500\t2\t0\t51.0\t50.0\n"));
  CHECK_EQ(FirstOf(out, 'O'), std::string("O\t2000\tparasite\tA\t000000F1\t9000\t9000\t0.0\t-1.0\t6\n"));
  CHECK_EQ(FirstOf(out, 'R'), std::string("R\t2000\t000000D1\t2\tD\t70.0\t20.0\n"));
  CHECK_EQ(CountType(out, 'Q'), 0);
  CHECK_EQ(out[0], std::string("V\t2000\t2\t2\t0\t1\t0\t0\t0\t0\n"));

  // the parasite gone; the keyframe at 60 s rewrites every structure (the dead one too), camp, well and the parasite
  w.hasParasite = false;
  out.clear();
  r.Sample(3000, w, camps, &out);
  CHECK_EQ(FirstOf(out, 'O'), std::string("O\t3000\tparasite\tD\t000000F1\t0\t9000\t0.0\t-1.0\t0\n"));
  out.clear();
  r.Sample(4000, w, camps, &out);
  CHECK_EQ(out.size(), 3u);  // V and the two W
  out.clear();
  r.Sample(60000, w, camps, &out);
  CHECK_EQ(CountType(out, 'T'), 2);
  CHECK_EQ(CountType(out, 'K'), 2);
  CHECK_EQ(CountType(out, 'Q'), 1);
  CHECK_EQ(CountType(out, 'O'), 1);
  CHECK_EQ(CountType(out, 'R'), 0);
  CHECK_EQ(CountType(out, 'L'), 0);  // once only
  CHECK_EQ(r.Counts().keyframes, 2u);
  CHECK_EQ(r.Counts().samples, 6u);
}

GMS_TEST(MatchRecWorldFrontsWithoutMinions) {
  b2::World w = SmallWorld();
  w.minions.clear();
  const std::vector<FrontLine> f = Fronts(w, 20.f);
  CHECK_EQ(f.size(), 2u);
  // ComputeFront's default: half the lane from the team's base
  CHECK(f[0].front > 49.9f && f[0].front < 50.1f);
  CHECK_EQ(f[0].own, 0);
  CHECK(f[0].ownMax < 0.f && f[0].enemyMin < 0.f);
  std::vector<std::string> out;
  WorldRecorder r;
  r.Sample(0, w, {}, &out);
  CHECK_EQ(out[2], std::string("W\t0\t1\t1\t50.0\t50.0\t0.0\t0\t-\t0\t-\t0\n"));
}

// The size of SM_Map_v5's world: 22 structures, 12 camps, 4 wells, 2 lanes; a minute of samples where a Binding is hit
// every second and a camp is fought for 10 s: the bytes a match minute (the live check measures the real ones).
GMS_TEST(MatchRecWorldSize) {
  b2::World w;
  for (int l = 1; l <= 2; ++l) {
    gms::bots::LanePath lane;
    lane.lane = l;
    for (int k = 0; k < 12; ++k) lane.knots.push_back(b2::V(-300.f + 50.f * k, l == 1 ? 200.f - 10.f * k : -200.f));
    w.lanes.push_back(lane);
  }
  for (int i = 0; i < 22; ++i)
    w.structures.push_back(MakeStructure(0x7C710000u + i, 1 + i % 2, i % 11 < 6 ? b2::Kind::kBinding : b2::Kind::kCore,
                                         -300.f + 25.f * i, 100.f, 4500.f, 4500.f, 14.5f));
  for (int i = 0; i < 12; ++i) w.minions.push_back(MakeUnit(0x100 + i, 1 + i % 2, 0, -100.f + 15.f * i, -200.f, 400, 400));
  std::vector<CampState> camps;
  for (int i = 0; i < 12; ++i) {
    CampState c;
    c.marker = 0x5A000000u + i;
    c.name = "Camp_Creeps_" + std::to_string(i);
    c.alive = true;
    c.spawns = 1;
    c.icons = 6;
    c.members = {0xC00u + 2 * i, 0xC01u + 2 * i};
    w.creeps.push_back(MakeUnit(0xC00u + 2 * i, 0, 3, 10.f * i, 50.f, 800, 800, 0));
    w.creeps.push_back(MakeUnit(0xC01u + 2 * i, 0, 3, 10.f * i + 2, 50.f, 800, 800, 0));
    camps.push_back(c);
  }
  for (int i = 0; i < 4; ++i) {
    b2::Well wl;
    wl.id = 0xE0 + i;
    wl.owner = 1 + i % 2;
    wl.workers = 3;
    wl.pos = b2::V(100.f * i, -50.f);
    w.wells.push_back(wl);
  }
  WorldRecorder r;
  std::vector<std::string> out;
  std::uint64_t first = 0;
  for (int s = 0; s <= 60; ++s) {
    w.structures[3].hp -= 50.f;
    w.structures[3].target = 0x100u + s % 3;
    if (s < 10) w.creeps[0].hp -= 60.f;
    out.clear();
    r.Sample(1000LL * s, w, camps, &out);
    if (s == 0)
      for (const std::string& l : out) first += l.size();
  }
  const double perMinute = static_cast<double>(r.Counts().bytes - first) / 1024.0;
  std::printf("  the world of a two-lane map: the first sample %llu bytes; then %.1f KB a match minute (one keyframe)\n",
              static_cast<unsigned long long>(first), perMinute);
  CHECK(perMinute < 40.0);  // well under format 1's 347 KB a minute
}

// A whole format-2 file as the host writes it (the writer, the H/P/S lines, the world, the end): written to
// GMS_MATCHREC_SAMPLE when set, with a log of the host's end lines beside it (<file>.log).
GMS_TEST(MatchRecWorldFile) {
  auto sink = std::make_unique<StringSink>();
  StringSink* raw = sink.get();
  Writer wr;
  CHECK(wr.Open(std::move(sink), 1u << 20, 4096));
  wr.Line(0, EncodeMeta("match", "7"));
  wr.Line(0, EncodeMeta("map", "SM_Map_v5.Level"));
  wr.Line(0, EncodeMeta("rate_hz", "5"));
  wr.Line(0, EncodeMeta("world_hz", "1"));
  wr.Line(0, EncodeMeta("keyframe_ms", "60000"));
  SeatInfo p0;
  p0.seat = 0;
  p0.team = 1;
  p0.user = 1000000001;
  p0.noun = 0xF60BF244u;
  p0.shaper = "savage.Noun";
  p0.role = 2;
  wr.Line(0, EncodeSeat(p0));
  SeatInfo p5 = p0;
  p5.seat = 5;
  p5.team = 2;
  p5.bot = true;
  p5.user = 6;
  p5.botClass = "PC_Warden";
  wr.Line(0, EncodeSeat(p5));
  WorldRecorder r;
  b2::World w = SmallWorld();
  std::vector<CampState> camps = SmallCamps();
  for (int s = 0; s <= 65; ++s) {
    const std::int64_t ms = 1000LL * s;
    Snapshot sn;
    sn.seat = 0;
    sn.state = kAlive;
    sn.hp = sn.hpMax = 500.f;
    sn.level = 1;
    sn.gold = sn.totalGold = 475.f;
    sn.seenBy = 6;
    wr.Line(ms, EncodeSnapshot(ms, sn));
    sn.seat = 5;
    wr.Line(ms, EncodeSnapshot(ms, sn));
    if (s == 30) {  // team 2's Binding falls
      w.structures.pop_back();
      wr.Line(ms, EncodeEvent(ms, "death", {"Structures", "9", "2", "0"}));
    }
    std::vector<std::string> lines;
    r.Sample(ms, w, camps, &lines);
    for (const std::string& l : lines) wr.Line(ms, l);
  }
  wr.Line(65000, EncodeEvent(65000, "end", {"1", "0", "65000"}));
  Final f;
  f.seat = 0;
  f.level = 1;
  f.totalGold = 475;
  wr.Line(65000, EncodeFinal(65000, f));
  f.seat = 5;
  wr.Line(65000, EncodeFinal(65000, f));
  wr.Close(65000, "end");
  CHECK_EQ(raw->data.substr(0, 14), std::string("#dgmatchrec\t2\n"));
  CHECK(raw->data.find("\nT\t30000\t000000B2\t2\tB\tD\t") != std::string::npos);
  const char* path = std::getenv("GMS_MATCHREC_SAMPLE");
  if (!path || !*path) return;
  std::FILE* out = std::fopen(path, "wb");
  CHECK(out != nullptr);
  if (!out) return;
  std::fwrite(raw->data.data(), 1, raw->data.size(), out);
  std::fclose(out);
  const std::string log = std::string(path) + ".log";  // the host's end lines a reader compares with
  std::FILE* lf = std::fopen(log.c_str(), "wb");
  CHECK(lf != nullptr);
  if (!lf) return;
  std::fputs("  1 [  1] match: playerFinish for player 0: {\"t\":\"playerFinish\",\"stats\":{\"kills\":0,\"deaths\":0,"
             "\"assists\":0,\"gold\":475}}\n  2 [  1] match: seatStats for player 5: {\"t\":\"seatStats\",\"stats\":{"
             "\"kills\":0,\"deaths\":0,\"gold\":475}}\n",
             lf);
  std::fclose(lf);
  std::printf("  a format-2 file: %s (%zu bytes) and its log\n", path, raw->data.size());
}

// Faults in the world lines: the third ends them.
GMS_TEST(MatchRecWorldFaultGate) {
  FaultGate g(kMaxWorldFaults);
  CHECK(!g.Off());
  CHECK(!g.Note());
  CHECK(!g.Note());
  CHECK(!g.Off());
  CHECK(g.Note());  // the one that reaches the limit
  CHECK(g.Off());
  CHECK(!g.Note());  // told once
  CHECK(g.Off());
}

// A map without lanes, camps, wells or structures: the V line alone, and a keyframe adds nothing.
GMS_TEST(MatchRecWorldEmptyMap) {
  WorldRecorder r;
  gms::bots2::World w;
  std::vector<std::string> out;
  r.Sample(0, w, {}, &out);
  CHECK_EQ(out.size(), std::size_t(1));
  CHECK_EQ(out[0], std::string("V\t0\t0\t0\t0\t0\t0\t0\t0\t0\n"));
  out.clear();
  r.Sample(60000, w, {}, &out);
  CHECK_EQ(out.size(), std::size_t(1));
}

// A Binding that comes back (a map's rules) with its id: A, D, A.
GMS_TEST(MatchRecWorldBindingComesBack) {
  WorldRecorder r;
  gms::bots2::World w, gone;
  gms::bots2::Structure b;
  b.id = 0xB1;
  b.team = 1;
  b.kind = gms::bots2::Kind::kBinding;
  b.hp = b.maxHp = 100.f;
  w.structures.push_back(b);
  std::string states;
  std::int64_t ms = 0;
  for (const gms::bots2::World* x : {&w, &gone, &gone, &w}) {
    std::vector<std::string> out;
    r.Sample(ms, *x, {}, &out);
    ms += 1000;
    for (const std::string& l : out)
      if (l[0] == 'T') states += l.find("\tB\tA\t") != std::string::npos ? 'A' : 'D';
  }
  CHECK_EQ(states, std::string("ADA"));
}
