// SKINFALL2: the default skin for a client that lacks a custom one; see skin_fallback.h.
#include "core/replication/skin_fallback.h"

#include <algorithm>
#include <chrono>
#include <cstdio>
#include <set>
#include <utility>

#include "core/common/log.h"
#include "core/protocol/wire.h"
#include "core/session/shaper_select.h"

namespace gms {
namespace skinfall {
namespace {

// the member tables of Dawngate.exe 854's reflection registry (checked against it at the game's start)
const Layout kLayoutTable[kLayouts] = {
    {"cGameObjectCreateData", 0x37748BD7u, {4, 12, 4, 4, 4, 4, 1, 4, 1}, {0}},
    {"sporelabsObject", 0x258CF09Du, {1, 4, 4, 4, 1, 1, 4, 4, 8, 1, 4, 16, 1, 4, 4, 4, 1, 1}, {}},
    {"cAttachedEffectData", 0x2C41E42Bu, {4, 4, 12, 12, 1, 1, 4}, {0}},
    {"ServerEvent", 0x8619FF24u, {1, 4, 4, 12, 12, 1, 1, 4, 4, 12, 4, 8, 1, 1, 4, 8, 8}, {7}},
    {"ClientFeedbackEvent", 0xABDC6087u, {4, 4, 4, 4, 12, 4, 4}, {5, 6}},
    {"labsPlayerGlobalData", 0x7AA3CBABu, {4, 4, 4, 4, 4, 4, 8, 8, 1, 1, 1, 1, 4, 4, 4, 4, 4, 8}, {16}},
};

constexpr uint8_t kC8PlayerRecord = 0x03;  // 15-byte record: index, shaper (1-4), skin (5-8), role, page, flags
constexpr uint8_t kC8Skins = 0x0B;         // u8 n, n x {u32 Noun, u8}
constexpr size_t kC8RecordSize = 2 + 15;
constexpr size_t kC8SkinEntry = 5;

// DeathRecap (C9, built by the host: core/damage/recap.h): a 25-byte header (the three type lists' entry counts at body
// +0x15..+0x17, the timeline's at +0x18), then the type lists' 13-byte entries and the timeline's 18-byte entries, each
// starting with the source's Noun asset id (u32 noun, i32 NPC type, u8 team, f32 damage[, u32 ability, u8 hits]).
constexpr size_t kC9Header = 1 + 25;
constexpr size_t kC9TypeEntry = 13;
constexpr size_t kC9TimelineEntry = 18;

const char* const kKindNames[kKinds] = {"8E", "92", "A4", "A5", "A9", "C8", "C9"};

// One reflected body of `layout` at `at`: the mask (one byte for up to 8 members; else N mask bytes, N in the high nibble
// of the first, member i at bit (i & 7) of mask byte N - 1 - (i >> 3)), then the set members' bytes in member order. The
// offsets of the set rewrite members go to `targets`, the body's end to `end`. False if the mask is empty or names a
// member the type hasn't, or the values don't fit.
bool WalkBody(const uint8_t* p, size_t n, size_t at, const Layout& layout, std::vector<size_t>* targets, size_t* end,
              std::string* why) {
  const size_t count = layout.widths.size();
  if (at >= n) {
    *why = std::string(layout.name) + ": no mask";
    return false;
  }
  std::vector<bool> set(count, false);
  size_t off;
  bool any = false;
  if (count <= 8) {
    const uint8_t mask = p[at];
    for (size_t bit = 0; bit < 8; ++bit) {
      if (!((mask >> bit) & 1)) continue;
      if (bit >= count) {
        *why = std::string(layout.name) + ": mask names member " + std::to_string(bit);
        return false;
      }
      set[bit] = any = true;
    }
    off = at + 1;
  } else {
    const size_t masks = p[at] >> 4;
    if (masks == 0 || at + masks > n) {
      *why = std::string(layout.name) + ": " + std::to_string(masks) + " mask byte(s)";
      return false;
    }
    for (size_t k = 0; k < masks; ++k) {
      const uint8_t byte = k == 0 ? static_cast<uint8_t>(p[at] & 0x0F) : p[at + k];
      const size_t group = masks - 1 - k;
      for (size_t bit = 0; bit < 8; ++bit) {
        if (!((byte >> bit) & 1)) continue;
        const size_t member = group * 8 + bit;
        if (member >= count) {
          *why = std::string(layout.name) + ": mask names member " + std::to_string(member);
          return false;
        }
        set[member] = any = true;
      }
    }
    off = at + masks;
  }
  if (!any) {
    *why = std::string(layout.name) + ": empty mask";
    return false;
  }
  for (size_t i = 0; i < count; ++i) {
    if (!set[i]) continue;
    const size_t w = layout.widths[i];
    if (off + w > n) {
      *why = std::string(layout.name) + ": member " + std::to_string(i) + " past the end";
      return false;
    }
    if (std::find(layout.rewrite.begin(), layout.rewrite.end(), static_cast<int>(i)) != layout.rewrite.end())
      targets->push_back(off);
    off += w;
  }
  *end = off;
  return true;
}

bool EndsAt(size_t end, size_t n, const char* what, std::string* why) {
  if (end == n) return true;
  *why = std::string(what) + ": " + std::to_string(n - end) + " byte(s) after the body";
  return false;
}

// The offsets of the id fields in `msg`, by its wire byte. False (with `why`) if the message is one the filter reads
// and it doesn't parse to its end; true with no targets for every other message.
bool Targets(const Bytes& msg, int* kind, std::vector<size_t>* targets, std::string* why) {
  const uint8_t* p = msg.data();
  const size_t n = msg.size();
  size_t end = 0;
  switch (p[0]) {
    case kGmsObjectCreateBegin: {  // u32 id, cGameObjectCreateData, sporelabsObject to the end
      *kind = kKind8E;
      if (n < 5) return (*why = "8E: shorter than its id", false);
      size_t mid = 0;
      return WalkBody(p, n, 5, LayoutOf(kCreateData), targets, &mid, why) &&
             WalkBody(p, n, mid, LayoutOf(kSporelabsObject), targets, &end, why) && EndsAt(end, n, "8E", why);
    }
    case kGmsAttachedEffectUpdate: {  // u32 id, u8 n, n x {u8 slot 0-15, cAttachedEffectData}
      *kind = kKind92;
      if (n < 6) return (*why = "92: shorter than its head", false);
      size_t at = 6;
      for (unsigned s = 0; s < p[5]; ++s) {
        if (at >= n) return (*why = "92: slot " + std::to_string(s) + " past the end", false);
        if (p[at] > 15) return (*why = "92: slot index " + std::to_string(p[at]), false);
        if (!WalkBody(p, n, at + 1, LayoutOf(kAttachedEffect), targets, &at, why)) return false;
      }
      return EndsAt(at, n, "92", why);
    }
    case kGmsServerEvent:
      *kind = kKindA4;
      return WalkBody(p, n, 1, LayoutOf(kServerEvent), targets, &end, why) && EndsAt(end, n, "A4", why);
    case kGmsClientFeedbackEvent:
      *kind = kKindA5;
      return WalkBody(p, n, 1, LayoutOf(kClientFeedback), targets, &end, why) && EndsAt(end, n, "A5", why);
    case kGmsLabsPlayerGlobalUpdate:  // u8 gameplayIndex, labsPlayerGlobalData
      *kind = kKindA9;
      if (n < 2) return (*why = "A9: no player index", false);
      return WalkBody(p, n, 2, LayoutOf(kPlayerGlobal), targets, &end, why) && EndsAt(end, n, "A9", why);
    case kGmsShaperSelectMsgs:
      *kind = kKindC8;
      if (n < 2) return (*why = "C8: no subtype", false);
      if (p[1] == kC8PlayerRecord) {
        if (n != kC8RecordSize) return (*why = "C8 03: " + std::to_string(n) + " bytes", false);
        targets->push_back(3);  // the record's bytes 1-4: the shaper
        targets->push_back(7);  // bytes 5-8: the skin
      } else if (p[1] == kC8Skins) {
        if (n < 3 || p[2] == 0 || n != 3 + kC8SkinEntry * p[2])
          return (*why = "C8 0B: " + std::to_string(n) + " bytes", false);
        for (size_t e = 0; e < p[2]; ++e) targets->push_back(3 + kC8SkinEntry * e);
      }
      return true;
    case kGmsDeathRecap: {  // the header, then each entry's source Noun at its start
      *kind = kKindC9;
      if (n < kC9Header) return (*why = "C9: " + std::to_string(n) + " bytes, shorter than its header", false);
      const size_t types = size_t{p[1 + 0x15]} + p[1 + 0x16] + p[1 + 0x17], timeline = p[1 + 0x18];
      const size_t want = kC9Header + kC9TypeEntry * types + kC9TimelineEntry * timeline;
      if (n != want)
        return (*why = "C9: " + std::to_string(n) + " bytes, its counts say " + std::to_string(want), false);
      size_t at = kC9Header;
      for (size_t e = 0; e < types; ++e, at += kC9TypeEntry) targets->push_back(at);
      for (size_t e = 0; e < timeline; ++e, at += kC9TimelineEntry) targets->push_back(at);
      return true;
    }
    default:
      return true;
  }
}

// Every lacking id at any offset replaced (left to right; a replaced window isn't read again).
int ReplaceAnywhere(Bytes* m, const LackSet& lack) {
  int ids = 0;
  for (size_t i = 0; i + 4 <= m->size();) {
    const uint32_t twin = lack.TwinOf(GetU32LE(m->data() + i));
    if (!twin) {
      ++i;
      continue;
    }
    for (int k = 0; k < 4; ++k) (*m)[i + k] = static_cast<uint8_t>(twin >> (8 * k));
    ++ids;
    i += 4;
  }
  return ids;
}

void PutAt(Bytes* m, size_t at, uint32_t v) {
  for (int k = 0; k < 4; ++k) (*m)[at + k] = static_cast<uint8_t>(v >> (8 * k));
}

std::string Hex8(uint32_t v) {
  char b[16];
  std::snprintf(b, sizeof b, "0x%08X", v);
  return b;
}

}  // namespace

const Layout& LayoutOf(LayoutId id) { return kLayoutTable[id]; }

std::string CheckLayout(const Layout& layout, const std::vector<unsigned>& widths, const std::vector<bool>& isAsset) {
  if (widths.size() != layout.widths.size() || isAsset.size() != widths.size())
    return std::string(layout.name) + ": " + std::to_string(widths.size()) + " members in the registry, " +
           std::to_string(layout.widths.size()) + " in the filter's table";
  for (size_t i = 0; i < widths.size(); ++i)
    if (widths[i] != layout.widths[i])
      return std::string(layout.name) + ": member " + std::to_string(i) + " has " + std::to_string(widths[i]) +
             " bytes in the registry, " + std::to_string(layout.widths[i]) + " in the filter's table";
  for (int m : layout.rewrite)
    if (!isAsset[static_cast<size_t>(m)])
      return std::string(layout.name) + ": member " + std::to_string(m) + " is no asset in the registry";
  return std::string();
}

// ---- LackSet ---------------------------------------------------------------------------------------------------------

LackSet::LackSet(std::vector<Pair> pairs) : pairs_(std::move(pairs)) {
  std::sort(pairs_.begin(), pairs_.end(), [](const Pair& a, const Pair& b) { return a.asset < b.asset; });
}

uint32_t LackSet::TwinOf(uint32_t id) const {
  const auto it =
      std::lower_bound(pairs_.begin(), pairs_.end(), id, [](const Pair& a, uint32_t v) { return a.asset < v; });
  return it != pairs_.end() && it->asset == id ? it->twin : 0u;
}

// ---- one message -----------------------------------------------------------------------------------------------------

Rewrite RewriteMessage(const Bytes& msg, const LackSet& lack, Bytes* out) {
  Rewrite r;
  if (msg.empty() || lack.Empty()) return r;
  std::vector<size_t> targets;
  int kind = -1;
  if (!Targets(msg, &kind, &targets, &r.why)) {
    r.fault = true;
    r.kind = kind;
    *out = msg;
    r.ids = ReplaceAnywhere(out, lack);
    r.changed = r.ids != 0;
    return r;
  }
  if (msg[0] == kGmsShaperSelectMsgs && msg.size() > 2 && msg[1] == kC8Skins) {
    // the player's own list: a lacking entry is dropped, or becomes its twin while the twin isn't listed yet
    std::vector<uint32_t> kept;
    Bytes copy(msg.begin(), msg.begin() + 3);
    for (size_t t : targets) {
      const uint32_t id = GetU32LE(msg.data() + t);
      const uint32_t twin = lack.TwinOf(id);
      uint32_t put = id;
      if (twin) {
        ++r.ids;
        r.why += (r.why.empty() ? "" : ", ") + Hex8(id);
        bool listed = std::find(kept.begin(), kept.end(), twin) != kept.end();
        for (size_t u : targets) listed = listed || GetU32LE(msg.data() + u) == twin;
        if (listed) {
          ++r.dropped;
          continue;
        }
        put = twin;
      }
      kept.push_back(put);
      PutU32LE(copy, put);
      copy.push_back(msg[t + 4]);
    }
    if (!r.ids) return r;
    copy[2] = static_cast<uint8_t>(kept.size());
    *out = std::move(copy);
    r.changed = true;
    r.kind = kKindC8;
    return r;
  }
  for (size_t t : targets) {
    const uint32_t twin = lack.TwinOf(GetU32LE(msg.data() + t));
    if (!twin) continue;
    if (!r.changed) {
      *out = msg;
      r.changed = true;
      r.kind = kind;
    }
    PutAt(out, t, twin);
    ++r.ids;
  }
  return r;
}

int FindLackingId(const Bytes& msg, const LackSet& lack, uint32_t* id, int* count) {
  int first = -1;
  *count = 0;
  for (size_t i = 0; i + 4 <= msg.size(); ++i) {
    const uint32_t v = GetU32LE(msg.data() + i);
    if (!lack.TwinOf(v)) continue;
    if (first < 0) {
      first = static_cast<int>(i);
      *id = v;
    }
    ++*count;
  }
  return first;
}

// ---- Stats -----------------------------------------------------------------------------------------------------------

void Stats::Add(const Stats& o) {
  for (int k = 0; k < kKinds; ++k) messages[k] += o.messages[k];
  ids += o.ids;
  dropped += o.dropped;
  faults += o.faults;
  tripwire += o.tripwire;
  scanned += o.scanned;
  passed += o.passed;
  us += o.us;
}

std::string Stats::Describe() const {
  std::string s;
  for (int k = 0; k < kKinds; ++k)
    s += (k ? ", " : "") + std::string(kKindNames[k]) + " " + std::to_string(messages[k]);
  char b[200];
  std::snprintf(b, sizeof b, " (%llu ids, %llu C8 0B entries dropped); faults %llu; tripwire %llu; scanned %llu, passed "
                "%llu; %.0f us",
                static_cast<unsigned long long>(ids), static_cast<unsigned long long>(dropped),
                static_cast<unsigned long long>(faults), static_cast<unsigned long long>(tripwire),
                static_cast<unsigned long long>(scanned), static_cast<unsigned long long>(passed), us);
  return s + b;
}

// ---- SkinFallback ----------------------------------------------------------------------------------------------------

void SkinFallback::SetTable(const std::vector<Skin>& skins) {
  table_ = skins;
  skinOf_.clear();
  failed_.clear();
  conns_.clear();
  std::set<uint32_t> assets, twins;
  for (const Skin& s : skins)
    for (const Pair& p : s.pairs) {
      assets.insert(p.asset);
      twins.insert(p.twin);
    }
  std::vector<Pair> valid;
  std::map<uint32_t, uint32_t> twinOf;
  for (const Skin& s : skins) {
    if (s.pairs.empty()) MarkFailed(s.name, "no pairs");
    for (const Pair& p : s.pairs) {
      std::string why;
      if (!p.asset || !p.twin)
        why = "an id 0";
      else if (p.asset == p.twin)
        why = Hex8(p.asset) + " is its own twin";
      else if (assets.count(p.twin))
        why = "the twin " + Hex8(p.twin) + " is a custom skin's asset";
      else if (twinOf.count(p.asset) && twinOf[p.asset] != p.twin)
        why = Hex8(p.asset) + " named twice with different twins";
      if (!why.empty()) {
        MarkFailed(s.name, "a pair that doesn't check: " + why);
        continue;
      }
      if (twinOf.count(p.asset)) continue;  // the same pair again
      twinOf[p.asset] = p.twin;
      skinOf_[p.asset] = s.name;
      valid.push_back(p);
    }
  }
  all_ = LackSet(std::move(valid));
}

void SkinFallback::MarkFailed(const std::string& name, const std::string& why) {
  if (failed_.count(name)) return;
  failed_[name] = why;
}

std::vector<uint32_t> SkinFallback::FailedAssets() const {
  std::vector<uint32_t> out;
  for (const Skin& s : table_)
    if (failed_.count(s.name))
      for (const Pair& p : s.pairs)
        if (p.asset) out.push_back(p.asset);
  return out;
}

LackSet SkinFallback::LackFor(const std::vector<std::string>& held) const {
  std::vector<Pair> lack;
  for (const auto& kv : skinOf_)
    if (std::find(held.begin(), held.end(), kv.second) == held.end()) lack.push_back(Pair{kv.first, all_.TwinOf(kv.first)});
  return LackSet(std::move(lack));
}

void SkinFallback::SetHeld(ConnId conn, const std::vector<std::string>& names) {
  Conn c;
  for (const Skin& s : table_)
    if (std::find(names.begin(), names.end(), s.name) != names.end() &&
        std::find(c.held.begin(), c.held.end(), s.name) == c.held.end())
      c.held.push_back(s.name);
  c.lack = LackFor(c.held);
  conns_[conn] = std::move(c);
}

std::vector<std::string> SkinFallback::HeldNames(ConnId conn) const {
  const auto it = conns_.find(conn);
  return it != conns_.end() ? it->second.held : std::vector<std::string>();
}

std::vector<std::string> SkinFallback::LackingNames(ConnId conn) const {
  const std::vector<std::string> held = HeldNames(conn);
  std::vector<std::string> out;
  for (const Skin& s : table_)
    if (std::find(held.begin(), held.end(), s.name) == held.end() &&
        std::find(out.begin(), out.end(), s.name) == out.end())
      out.push_back(s.name);
  return out;
}

const LackSet& SkinFallback::LackOf(ConnId conn) const {
  const auto it = conns_.find(conn);
  return it != conns_.end() ? it->second.lack : all_;
}

std::string SkinFallback::NameOfAsset(uint32_t id) const {
  const auto it = skinOf_.find(id);
  return it != skinOf_.end() ? it->second : std::string("?");
}

const Bytes& SkinFallback::Filter(ConnId conn, const Bytes& msg, Bytes* scratch) {
  if (!Active() || msg.empty()) return msg;
  const LackSet& lack = LackOf(conn);
  if (lack.Empty()) {
    ++window_.passed;
    ++totals_.passed;
    return msg;
  }
  const auto t0 = std::chrono::steady_clock::now();
  Stats d;
  d.scanned = 1;
  const Rewrite r = RewriteMessage(msg, lack, scratch);
  const Bytes& out = r.changed ? *scratch : msg;
  if (r.changed && r.kind >= 0) {
    ++d.messages[r.kind];
    d.ids = static_cast<uint64_t>(r.ids);
    d.dropped = static_cast<uint64_t>(r.dropped);
  }
  if (r.fault) {
    d.faults = 1;
    if (faultLines_++ < kLogLines)
      Logf("%s skin fallback: FAULT to connection %016llx: %02X (%zu B) doesn't parse (%s); %d lacking id(s) replaced "
           "at any offset: %s",
           Clock().c_str(), static_cast<unsigned long long>(conn), msg[0], msg.size(), r.why.c_str(), r.ids,
           Hex(msg, 64).c_str());
  } else if (r.dropped || (r.kind == kKindC8 && msg.size() > 2 && msg[1] == kC8Skins)) {
    if (dropLines_++ < kLogLines)
      Logf("%s skin fallback: C8 0B to connection %016llx names skin(s) its client lacks (%s; a server fault): %d "
           "dropped, %d turned into the default",
           Clock().c_str(), static_cast<unsigned long long>(conn), r.why.c_str(), r.dropped, r.ids - r.dropped);
  }
  uint32_t hit = 0;
  int hits = 0;
  const int at = FindLackingId(out, lack, &hit, &hits);
  if (at >= 0) {
    d.tripwire = 1;
    if (tripLines_++ < kLogLines)
      Logf("%s skin fallback: TRIPWIRE to connection %016llx: %02X (%zu B) holds %s (%s) at offset %d (%d hit(s)): %s",
           Clock().c_str(), static_cast<unsigned long long>(conn), out[0], out.size(), Hex8(hit).c_str(),
           NameOfAsset(hit).c_str(), at, hits, Hex(out, 96).c_str());
  }
  d.us = std::chrono::duration<double, std::micro>(std::chrono::steady_clock::now() - t0).count();
  window_.Add(d);
  totals_.Add(d);
  return out;
}

Stats SkinFallback::TakeWindow() {
  Stats s = window_;
  window_ = Stats();
  return s;
}

// ---- the start check's list part ---------------------------------------------------------------------------------------

int RemoveSkins(const std::vector<uint32_t>& assets, ShaperContent* content) {
  if (assets.empty() || !content) return 0;
  auto failed = [&](uint32_t id) { return std::find(assets.begin(), assets.end(), id) != assets.end(); };
  int removed = 0;
  for (auto& kv : content->skins) {
    const size_t before = kv.second.size();
    kv.second.erase(std::remove_if(kv.second.begin(), kv.second.end(), failed), kv.second.end());
    removed += static_cast<int>(before - kv.second.size());
  }
  for (auto it = content->savedSkins.begin(); it != content->savedSkins.end();) {
    if (failed(it->second)) {
      it = content->savedSkins.erase(it);
      ++removed;
    } else {
      ++it;
    }
  }
  return removed;
}

}  // namespace skinfall
}  // namespace gms
