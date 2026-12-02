// The match recorder's format 2, what a bot sees. Once a second (world_hz) the host hands the recorder the
// second bot brain's own World snapshot (gms/core/bots2/world.h, built by gms/engine/bots2.cpp BuildWorld, the same code
// the brain decides from) and the director's camps; this encoder turns it into lines. Engine-free, in gms_tests.
//
// The lines (tab-separated, as format 1's; <ms> match time; ids hex; "-" none):
//   V  <ms> <minions t1> <minions t2> <creeps> <structures t1> <structures t2> <camps up> <wards t1> <wards t2>
//                                                    a world sample (every sample; the living counts)
//   W  <ms> <lane> <team> <front> <x> <y> <own> <own max> <enemy> <enemy min> <own hp>
//                                                    each lane's wave front for each team (every sample): the brain's
//                                                    rule (core/bots/lanes.h ComputeFront with the tuning's laneWidth):
//                                                    front = its progress from the team's base, (x, y) its point; own
//                                                    and enemy = the lane's minions of the team and of the other team,
//                                                    own max = the team's furthest minion, enemy min = the nearest enemy
//                                                    minion (progress from the team's base), own hp = the team's
//                                                    minions' HP on the lane
//   L  <ms> <lane> <x,y;x,y;...>                     a lane's path, once (team 1's base to team 2's)
//   T  <ms> <id> <team> <kind B|C|G|L> <state A|D> <x> <y> <hp> <hp max> <reach> <target> <shielded> <seen by>
//                                                    a structure (Binding, Core, Guardian, Locus)
//   K  <ms> <marker> <name> <role> <state N|A|D> <living> <hp> <hp max> <respawn ms> <known t1 ms> <known t2 ms>
//      <icons> <seen by> <x> <y>                     a jungle camp: N not up yet, A up, D cleared; role 0 small, 1 buff,
//                                                    2 big; respawn and each team's known respawn (CAMPICONS), icons =
//                                                    the teams whose minimap shows it (bits 1 << team; "-" not the
//                                                    knowledge mode); seen by = its living creatures' mVisibleToTeam
//   Q  <ms> <id> <owner> <locked> <workers> <capturers> <moving> <to capture ms> <worker hit> <x> <y>
//                                                    a spirit well (the wells module's state)
//   O  <ms> parasite <state A|U|D> <id> <hp> <hp max> <x> <y> <seen by>
//                                                    the parasite: A alive and hittable, U alive not hittable (not born,
//                                                    transforming), D none living
//   R  <ms> <id> <team> <state A|D> <x> <y>          a ward placed (A) or gone (D)
//   U  <ms> <kind M|C|W> <id> <team> <npc> <x> <y> <hp> <hp max> <where> <seen by>
//                                                    format 3 only ([host] match_record_units): every living lane
//                                                    minion (M), jungle creature (C) and well worker (W) of the
//                                                    sample, after its other lines; npc = nNPCType (0 melee, 1 ranged,
//                                                    2 super, 3 creep, 6/7 buff camp, 12 worker); where = a minion's
//                                                    lane (the nearest within laneWidth, 0 none), a creature's camp
//                                                    marker (its camp's members), a worker's well (the nearest within
//                                                    kWorkerWellReach, "-" none); seen by "-" for a minion (not read)
// Only V and W (and U) come every sample; L once; T, K, Q, O, R when the line's content (without <ms>) changes, and every
// keyframe (keyframe_ms, 60 s, and the first sample) for every structure (also the dead), camp, well and the parasite,
// so the state at any sample is the last line of each before it. Ground truth: <seen by> says which team sees the
// object (mVisibleToTeam: bit 1 team 1, bit 2 team 2; BOTBUSH: a bot knows only what its team sees).
#pragma once

#include <cstdint>
#include <map>
#include <string>
#include <vector>

#include "core/bots2/world.h"

namespace gms::matchrec {

constexpr int kWorldHz = 1;                 // the samples a second (H world_hz)
constexpr std::int64_t kKeyframeMs = 60000;  // every structure, camp, well and the parasite rewritten (H keyframe_ms)

constexpr int kMaxWorldFaults = 3;  // a match's faults in the world lines before there are no more of them

// Counts faults: Note is true for the one that reaches the limit, Off from then on.
class FaultGate {
 public:
  explicit FaultGate(int limit) : limit_(limit) {}
  bool Note() { return ++count_ == limit_; }
  bool Off() const { return count_ >= limit_; }

 private:
  int limit_, count_ = 0;
};

// A jungle camp as the director holds it (gms/engine/director.h CampView), engine-free.
struct CampState {
  std::uint32_t marker = 0;
  std::string name;
  int role = 0;                     // gms::flow::CampRole: 0 small, 1 buff, 2 big
  float pos[3] = {0.f, 0.f, 0.f};
  bool alive = false;               // spawned and not cleared
  int spawns = 0;                   // 0: not up yet
  double respawnAt = -1.0;          // match seconds of the next spawn while cleared (< 0 none)
  double knownRespawnAt[2] = {-1.0, -1.0};  // team 1, team 2 (< 0 unknown)
  int icons = -1;                   // bits 1 << team whose minimap shows the camp; -1 = not the knowledge mode
  std::vector<std::uint32_t> members;  // its creatures' ids (living or not)
};

constexpr float kWorkerWellReach = 36.f;  // a worker's well: the nearest within this (three capture rings)

struct WorldConfig {
  float laneWidth = 20.f;  // the brain's tuning (Tuning::laneWidth)
  std::int64_t keyframeMs = kKeyframeMs;
  bool units = false;      // the U lines (format 3, [host] match_record_units)
};

struct WorldCounts {
  std::uint64_t samples = 0, keyframes = 0, lines = 0, bytes = 0;
  std::uint64_t byType[26] = {};  // lines by record letter ('A' + i)
  std::uint64_t unitBytes = 0;    // the U lines' bytes (in `bytes` too)
};

// The lane a minion is on: the nearest lane path within laneWidth (0: none).
int LaneOf(const gms::bots2::World& w, const gms::bots2::Vec3& pos, float laneWidth);

// One team's wave front on one lane, as the W line holds it.
struct FrontLine {
  int lane = 0, team = 0;
  float front = 0.f, x = 0.f, y = 0.f;
  int own = 0, enemy = 0;
  float ownMax = -1.f, enemyMin = -1.f;  // < 0 none
  float ownHp = 0.f;
};
std::vector<FrontLine> Fronts(const gms::bots2::World& w, float laneWidth);

class WorldRecorder {
 public:
  explicit WorldRecorder(const WorldConfig& c = WorldConfig()) : cfg_(c) {}
  // The lines of one sample (appended to *out, each ending in '\n').
  void Sample(std::int64_t ms, const gms::bots2::World& w, const std::vector<CampState>& camps,
              std::vector<std::string>* out);
  const WorldCounts& Counts() const { return counts_; }

 private:
  // Emits `type <ms> <payload>` when the payload differs from the key's last (or always on a keyframe).
  void Put(char type, std::uint64_t key, std::int64_t ms, const std::string& payload, bool force,
           std::vector<std::string>* out);
  void Emit(char type, std::int64_t ms, const std::string& payload, std::vector<std::string>* out);
  // The U lines (format 3).
  void Units(std::int64_t ms, const gms::bots2::World& w, const std::vector<CampState>& camps,
             std::vector<std::string>* out);

  WorldConfig cfg_;
  WorldCounts counts_;
  std::int64_t nextKeyframe_ = 0;
  bool first_ = true;
  std::map<std::uint64_t, std::string> last_;     // (type << 32 | id) -> the payload last written
  std::map<std::uint32_t, gms::bots2::Structure> structs_;  // every structure seen, as last seen living
  std::map<int, bool> lanesWritten_;
  std::map<std::uint32_t, gms::bots2::Unit> wards_;  // the living wards
  bool parasiteKnown_ = false;
  gms::bots2::Unit parasite_;  // the parasite as last seen living
};

}  // namespace gms::matchrec
