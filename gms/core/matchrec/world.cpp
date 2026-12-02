// The match recorder's world lines (format 2); see world.h.
#include "core/matchrec/world.h"

#include <algorithm>
#include <cmath>
#include <cstdio>

#include "core/bots/lanes.h"

namespace gms::matchrec {

namespace b2 = gms::bots2;

namespace {

// As matchrec.cpp's: `decimals` digits, -0 and non-finite values written as 0.
std::string Num(float v, int decimals) {
  if (!std::isfinite(v)) v = 0.f;
  char b[48];
  std::snprintf(b, sizeof b, "%.*f", decimals, static_cast<double>(v));
  if (b[0] == '-') {
    bool zero = true;
    for (const char* p = b + 1; *p; ++p)
      if (*p != '0' && *p != '.') zero = false;
    if (zero) return std::string(b + 1);
  }
  return b;
}

std::string Hex(std::uint32_t v) {
  char b[16];
  std::snprintf(b, sizeof b, "%08X", v);
  return b;
}

std::string Int(std::int64_t v) { return std::to_string(v); }

// Match seconds as ms, "-" when negative (none).
std::string MsOrNone(double s) {
  if (!(s >= 0.0) || !std::isfinite(s)) return "-";
  return Int(static_cast<std::int64_t>(std::llround(s * 1000.0)));
}

// A name as one field (as matchrec.cpp's Field).
std::string Text(const std::string& s) {
  if (s.empty()) return "-";
  std::string out = s;
  for (char& c : out)
    if (static_cast<unsigned char>(c) < 0x20 || c == 0x7F) c = ' ';
  return out;
}

class Fields {
 public:
  Fields& operator<<(const std::string& f) {
    if (!s_.empty()) s_ += '\t';
    s_ += f;
    return *this;
  }
  const std::string& str() const { return s_; }

 private:
  std::string s_;
};

char KindLetter(b2::Kind k) {
  switch (k) {
    case b2::Kind::kBinding: return 'B';
    case b2::Kind::kCore: return 'C';
    case b2::Kind::kGuardian: return 'G';
    case b2::Kind::kLocus: return 'L';
  }
  return '?';
}

std::uint64_t Key(char type, std::uint32_t id) { return (static_cast<std::uint64_t>(type) << 32) | id; }

std::string StructurePayload(const b2::Structure& s, bool alive) {
  Fields f;
  f << Hex(s.id) << Int(s.team) << std::string(1, KindLetter(s.kind)) << (alive ? "A" : "D") << Num(s.pos.x, 1)
    << Num(s.pos.y, 1) << Num(alive ? s.hp : 0.f, 0) << Num(s.maxHp, 0) << Num(s.reach, 1)
    << Hex(alive ? s.target : 0u) << (alive && s.shielded ? "1" : "0") << Int(s.seenBy & 6u);
  return f.str();
}

}  // namespace

std::vector<FrontLine> Fronts(const b2::World& w, float laneWidth) {
  std::vector<FrontLine> out;
  std::vector<gms::bots::Unit> units;
  units.reserve(w.minions.size());
  for (const b2::Unit& u : w.minions) {
    gms::bots::Unit v;
    v.team = u.team;
    v.pos = u.pos;
    units.push_back(v);
  }
  gms::bots::FrontConfig cfg;
  cfg.laneWidth = laneWidth;
  for (const gms::bots::LanePath& lane : w.lanes) {
    if (lane.knots.size() < 2) continue;
    const float len = lane.Length();
    for (int team = 1; team <= 2; ++team) {
      const gms::bots::Front fr = gms::bots::ComputeFront(lane, team, units, cfg);  // the brain's OwnFront
      FrontLine l;
      l.lane = lane.lane;
      l.team = team;
      l.front = fr.progress;
      l.x = fr.center.x;
      l.y = fr.center.y;
      for (const b2::Unit& u : w.minions) {
        if (u.team != 1 && u.team != 2) continue;
        float d = 0.f;
        const float s = lane.Project(u.pos, &d);
        if (d > laneWidth) continue;
        const float p = team == 1 ? s : len - s;
        if (u.team == team) {
          ++l.own;
          l.ownMax = std::max(l.ownMax, p);
          l.ownHp += u.hp;
        } else {
          ++l.enemy;
          l.enemyMin = l.enemyMin < 0.f ? p : std::min(l.enemyMin, p);
        }
      }
      out.push_back(l);
    }
  }
  return out;
}

void WorldRecorder::Emit(char type, std::int64_t ms, const std::string& payload, std::vector<std::string>* out) {
  std::string line(1, type);
  line += '\t';
  line += Int(ms);
  line += '\t';
  line += payload;
  line += '\n';
  ++counts_.lines;
  counts_.bytes += line.size();
  if (type >= 'A' && type <= 'Z') ++counts_.byType[type - 'A'];
  out->push_back(std::move(line));
}

void WorldRecorder::Put(char type, std::uint64_t key, std::int64_t ms, const std::string& payload, bool force,
                        std::vector<std::string>* out) {
  std::string& last = last_[key];
  if (!force && last == payload) return;
  last = payload;
  Emit(type, ms, payload, out);
}

void WorldRecorder::Sample(std::int64_t ms, const b2::World& w, const std::vector<CampState>& camps,
                           std::vector<std::string>* out) {
  ++counts_.samples;
  const bool key = first_ || ms >= nextKeyframe_;
  if (key) {
    ++counts_.keyframes;
    nextKeyframe_ = ms + cfg_.keyframeMs;
  }
  first_ = false;

  // the living creeps by id (the camps' members)
  std::map<std::uint32_t, const b2::Unit*> creeps;
  for (const b2::Unit& u : w.creeps) creeps[u.id] = &u;

  // V: the sample
  int minions[3] = {}, structures[3] = {}, wards[3] = {}, campsUp = 0;
  for (const b2::Unit& u : w.minions)
    if (u.team == 1 || u.team == 2) ++minions[u.team];
  for (const b2::Structure& s : w.structures)
    if (s.team == 1 || s.team == 2) ++structures[s.team];
  for (const b2::Unit& u : w.wards)
    if (u.team == 1 || u.team == 2) ++wards[u.team];
  for (const CampState& c : camps) campsUp += c.alive ? 1 : 0;
  {
    Fields f;
    f << Int(minions[1]) << Int(minions[2]) << Int(static_cast<std::int64_t>(w.creeps.size())) << Int(structures[1])
      << Int(structures[2]) << Int(campsUp) << Int(wards[1]) << Int(wards[2]);
    Emit('V', ms, f.str(), out);
  }

  // L: each lane's path, once
  for (const gms::bots::LanePath& lane : w.lanes) {
    if (lane.knots.size() < 2 || lanesWritten_[lane.lane]) continue;
    lanesWritten_[lane.lane] = true;
    std::string knots;
    for (const b2::Vec3& k : lane.knots) {
      if (!knots.empty()) knots += ';';
      knots += Num(k.x, 1) + "," + Num(k.y, 1);
    }
    Fields f;
    f << Int(lane.lane) << knots;
    Emit('L', ms, f.str(), out);
  }

  // W: the wave fronts
  for (const FrontLine& l : Fronts(w, cfg_.laneWidth)) {
    Fields f;
    f << Int(l.lane) << Int(l.team) << Num(l.front, 1) << Num(l.x, 1) << Num(l.y, 1) << Int(l.own)
      << (l.ownMax >= 0.f ? Num(l.ownMax, 1) : "-") << Int(l.enemy) << (l.enemyMin >= 0.f ? Num(l.enemyMin, 1) : "-")
      << Num(l.ownHp, 0);
    Emit('W', ms, f.str(), out);
  }

  // T: the structures (a known one missing from the living ones has died)
  std::map<std::uint32_t, bool> living;
  for (const b2::Structure& s : w.structures) {
    living[s.id] = true;
    structs_[s.id] = s;
    Put('T', Key('T', s.id), ms, StructurePayload(s, true), key, out);
  }
  for (auto& kv : structs_) {
    if (living.count(kv.first)) continue;
    Put('T', Key('T', kv.first), ms, StructurePayload(kv.second, false), key, out);
  }

  // K: the camps
  for (const CampState& c : camps) {
    int alive = 0;
    float hp = 0.f, hpMax = 0.f;
    unsigned seen = 0;
    for (std::uint32_t id : c.members) {
      const auto it = creeps.find(id);
      if (it == creeps.end()) continue;
      ++alive;
      hp += it->second->hp;
      hpMax += it->second->maxHp;
      seen |= it->second->seenBy;
    }
    const char* state = c.alive ? "A" : c.spawns > 0 ? "D" : "N";
    Fields f;
    f << Hex(c.marker) << Text(c.name) << Int(c.role) << state << Int(alive) << Num(hp, 0) << Num(hpMax, 0)
      << (c.alive ? "-" : MsOrNone(c.respawnAt)) << MsOrNone(c.knownRespawnAt[0]) << MsOrNone(c.knownRespawnAt[1])
      << (c.icons >= 0 ? Int(c.icons & 6) : "-") << Int(seen & 6u) << Num(c.pos[0], 1) << Num(c.pos[1], 1);
    Put('K', Key('K', c.marker), ms, f.str(), key, out);
  }

  // Q: the wells
  for (const b2::Well& wl : w.wells) {
    Fields f;
    f << Hex(wl.id) << Int(wl.owner) << (wl.locked ? "1" : "0") << Int(wl.workers) << Int(wl.capturers)
      << (wl.moving ? "1" : "0") << (wl.moving ? MsOrNone(wl.toCapture) : "-") << (wl.workerHit ? "1" : "0")
      << Num(wl.pos.x, 1) << Num(wl.pos.y, 1);
    Put('Q', Key('Q', wl.id), ms, f.str(), key, out);
  }

  // O: the parasite (written once it has been seen)
  if (w.hasParasite) {
    parasiteKnown_ = true;
    parasite_ = w.parasite;
  }
  if (parasiteKnown_) {
    const bool alive = w.hasParasite;
    const b2::Unit& p = parasite_;
    Fields f;
    f << "parasite" << (alive ? (w.parasiteHittable ? "A" : "U") : "D") << Hex(p.id) << Num(alive ? p.hp : 0.f, 0)
      << Num(p.maxHp, 0) << Num(p.pos.x, 1) << Num(p.pos.y, 1) << Int(alive ? (p.seenBy & 6u) : 0);
    Put('O', Key('O', 0), ms, f.str(), key, out);
  }

  // R: the wards placed and gone (not on keyframes: they're few and the A line stays the state)
  std::map<std::uint32_t, bool> wardNow;
  for (const b2::Unit& u : w.wards) {
    if (u.team != 1 && u.team != 2) continue;
    wardNow[u.id] = true;
    if (wards_.count(u.id)) continue;
    wards_[u.id] = u;
    Fields f;
    f << Hex(u.id) << Int(u.team) << "A" << Num(u.pos.x, 1) << Num(u.pos.y, 1);
    Emit('R', ms, f.str(), out);
  }
  for (auto it = wards_.begin(); it != wards_.end();) {
    if (wardNow.count(it->first)) {
      ++it;
      continue;
    }
    Fields f;
    f << Hex(it->first) << Int(it->second.team) << "D" << Num(it->second.pos.x, 1) << Num(it->second.pos.y, 1);
    Emit('R', ms, f.str(), out);
    it = wards_.erase(it);
  }

  if (cfg_.units) Units(ms, w, camps, out);
}

int LaneOf(const b2::World& w, const b2::Vec3& pos, float laneWidth) {
  int best = 0;
  float bestD = laneWidth;
  for (const gms::bots::LanePath& lane : w.lanes) {
    if (lane.knots.size() < 2) continue;
    float d = 0.f;
    lane.Project(pos, &d);
    if (d <= bestD) {
      bestD = d;
      best = lane.lane;
    }
  }
  return best;
}

void WorldRecorder::Units(std::int64_t ms, const b2::World& w, const std::vector<CampState>& camps,
                          std::vector<std::string>* out) {
  const std::uint64_t before = counts_.bytes;
  // M: the lane minions, with their lane; no seen-by (the snapshot doesn't read the minions')
  for (const b2::Unit& u : w.minions) {
    Fields f;
    f << "M" << Hex(u.id) << Int(u.team) << Int(u.npc) << Num(u.pos.x, 1) << Num(u.pos.y, 1) << Num(u.hp, 0)
      << Num(u.maxHp, 0) << Int(LaneOf(w, u.pos, cfg_.laneWidth)) << "-";
    Emit('U', ms, f.str(), out);
  }
  // C: the jungle's creatures, with their camp (its members)
  std::map<std::uint32_t, std::uint32_t> campOf;
  for (const CampState& c : camps)
    for (std::uint32_t id : c.members) campOf[id] = c.marker;
  for (const b2::Unit& u : w.creeps) {
    const auto it = campOf.find(u.id);
    Fields f;
    f << "C" << Hex(u.id) << Int(u.team) << Int(u.npc) << Num(u.pos.x, 1) << Num(u.pos.y, 1) << Num(u.hp, 0)
      << Num(u.maxHp, 0) << (it != campOf.end() ? Hex(it->second) : "-") << Int(u.seenBy & 6u);
    Emit('U', ms, f.str(), out);
  }
  // W: the wells' workers, with the nearest well
  for (const b2::Unit& u : w.workers) {
    const b2::Well* well = nullptr;
    float bestD = kWorkerWellReach;
    for (const b2::Well& wl : w.wells) {
      const float d = b2::Dist(u.pos, wl.pos);
      if (d <= bestD) {
        bestD = d;
        well = &wl;
      }
    }
    Fields f;
    f << "W" << Hex(u.id) << Int(u.team) << Int(u.npc) << Num(u.pos.x, 1) << Num(u.pos.y, 1) << Num(u.hp, 0)
      << Num(u.maxHp, 0) << (well ? Hex(well->id) : "-") << Int(u.seenBy & 6u);
    Emit('U', ms, f.str(), out);
  }
  counts_.unitBytes += counts_.bytes - before;
}

}  // namespace gms::matchrec
