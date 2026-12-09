// SKINFALL2: the default skin for a client that lacks a custom one (gms/core, no game addresses).
//
// A custom skin's owner plays it whenever the owner's own copy holds it; every other client whose copy lacks the skin's
// files is shown the shaper's default skin. A client that is named an asset it lacks can crash, so the host never names
// one to it: every message leaves the host through one transport (the engine's TimedTransport::Send), and this filter
// sits there, per connection:
//   - The table (createGame's skinFallback): per offered custom skin its asset ids, each with its twin, the shipped
//     asset every client holds (the skin's Noun -> the shaper's default Noun, its per-skin nouns -> their variants, its
//     ghost -> the default's, each of its ServerEventDefs -> the default skin's def of the same event).
//   - Each connection's held skins (helloVerdict's skins). A connection the filter knows nothing of holds none.
//   - For a connection that lacks a skin of the table, the fields that can carry a skin's asset id are rewritten to the
//     twin, in a copy (the session sends one buffer to several connections; every size stays): 8E member 0 (the
//     object's noun), 92 each slot's member 0 (mEffectAsset), A4 member 7 (asset), A5 members 5 and 6 (eventDef,
//     objectNoun), A9 member 16 (mpNounDef), C8 03 record bytes 1-4 and 5-8 (shaper, skin). A C8 0B entry the client
//     lacks is a server fault (that list is the player's own): dropped, or turned into its twin when the twin isn't in
//     the list yet (so the list never ends empty), and logged.
//   - The reflected bodies are walked with the fixed member tables below (the client's registry's) to their exact
//     end. A message the walker can't parse (a mask or a size that doesn't fit) is a logged fault: every lacking
//     id in it is replaced by its twin at any offset, so it still goes out with its size and never with a lacking id.
//   - The tripwire (log only, never a drop): every message to such a connection, rewritten or not, is scanned for the
//     lacking ids' four bytes at any offset; a hit is logged with the wire byte and the bytes.
// A game without a table (a server from before SKINFALL) passes every message unchanged.
#pragma once

#include <cstddef>
#include <cstdint>
#include <map>
#include <string>
#include <vector>

#include "core/common/bytes.h"

namespace gms {

struct ShaperContent;

namespace skinfall {

using ConnId = uint64_t;  // gms::ConnId (core/net/endpoint.h)

// One asset of a custom skin and its twin.
struct Pair {
  uint32_t asset = 0, twin = 0;
};
// One offered custom skin (createGame's skinFallback entry).
struct Skin {
  std::string name;
  std::vector<Pair> pairs;
};

// ---- the reflected types the filter walks ----------------------------------------------------------------------------

// A type's member table as the client's reflection registry has it: each member's bytes on the wire, and the members the
// filter rewrites (asset members). Checked against the registry at the game's start (engine side, CheckLayout).
struct Layout {
  const char* name;
  uint32_t hash;                // FNV-1 of the type name (ReflectionRegistry_FindType)
  std::vector<uint8_t> widths;  // wire bytes of member i
  std::vector<int> rewrite;     // the asset members whose ids the filter rewrites
};

enum LayoutId { kCreateData, kSporelabsObject, kAttachedEffect, kServerEvent, kClientFeedback, kPlayerGlobal, kLayouts };
const Layout& LayoutOf(LayoutId id);

// What the registry says about a type, compared with the layout: the member count, each member's wire bytes and that
// every rewritten member is an asset. "" if they agree, else why not.
std::string CheckLayout(const Layout& layout, const std::vector<unsigned>& widths, const std::vector<bool>& isAsset);

// ---- one message -----------------------------------------------------------------------------------------------------

// The lacking pairs of one connection, sorted by asset.
class LackSet {
 public:
  LackSet() = default;
  explicit LackSet(std::vector<Pair> pairs);
  bool Empty() const { return pairs_.empty(); }
  size_t Size() const { return pairs_.size(); }
  // The twin of a lacking asset, 0 if `id` isn't one.
  uint32_t TwinOf(uint32_t id) const;

 private:
  std::vector<Pair> pairs_;
};

// The message kinds the filter rewrites (the stats' columns). SKINFALL4: C9, the host's own DeathRecap, whose source
// entries carry the attacker's Noun id (a player's creature, a pet's owner) to the dead player alone.
enum Kind { kKind8E, kKind92, kKindA4, kKindA5, kKindA9, kKindC8, kKindC9, kKinds };

struct Rewrite {
  bool changed = false;  // `out` holds the copy to send (else send the message itself)
  bool fault = false;    // the walker couldn't parse it: every lacking id replaced at any offset
  int kind = -1;         // Kind of a rewritten message
  int ids = 0;           // ids replaced
  int dropped = 0;       // C8 0B entries dropped
  std::string why;       // the fault's reason, or the C8 0B line
};

// The message as a connection that lacks `lack` may get it. `msg` is never changed; a copy goes to `out`.
Rewrite RewriteMessage(const Bytes& msg, const LackSet& lack, Bytes* out);

// The tripwire: the first offset at which a lacking id's four bytes stand in `msg` (any alignment), -1 if none; `count`
// gets the number of such offsets.
int FindLackingId(const Bytes& msg, const LackSet& lack, uint32_t* id, int* count);

// ---- the filter ------------------------------------------------------------------------------------------------------

struct Stats {
  uint64_t messages[kKinds] = {};  // messages with an id rewritten, per kind
  uint64_t ids = 0;                // ids rewritten
  uint64_t dropped = 0;            // C8 0B entries dropped
  uint64_t faults = 0;             // messages the walker couldn't parse
  uint64_t tripwire = 0;           // messages the tripwire hit (after the rewrite)
  uint64_t scanned = 0;            // messages to connections that lack a skin
  uint64_t passed = 0;             // messages to connections that lack none
  double us = 0;                   // time spent in Filter (microseconds)
  bool Any() const { return scanned != 0; }
  void Add(const Stats& o);
  // "8E a, 92 b, A4 c, A5 d, A9 e, C8 f (n ids, d C8 0B entries dropped); faults x; tripwire t; scanned s, passed p; u us"
  std::string Describe() const;
};

class SkinFallback {
 public:
  // The game's table. A pair with an id 0, an asset equal to its twin, an asset named twice, or a twin that is itself
  // an asset of the table is invalid, and its skin fails (Failed()); the valid pairs still filter. Replaces any table.
  void SetTable(const std::vector<Skin>& skins);
  // [host] skin_fallback 0 (a test aid): pass everything.
  void SetEnabled(bool on) { enabled_ = on; }
  bool Enabled() const { return enabled_; }
  // Whether the filter has anything to do: on, with a table.
  bool Active() const { return enabled_ && !all_.Empty(); }
  const std::vector<Skin>& Table() const { return table_; }

  // The game's start check (engine side): a skin taken out of every list (its pairs don't check). Idempotent.
  void MarkFailed(const std::string& name, const std::string& why);
  const std::map<std::string, std::string>& Failed() const { return failed_; }
  // The assets of the failed skins (a list's Noun among them is taken out).
  std::vector<uint32_t> FailedAssets() const;

  // A connection's held skins (its helloVerdict's skins; names outside the table are ignored). Replaces what it held.
  void SetHeld(ConnId conn, const std::vector<std::string>& names);
  // A new or closed connection: it holds none again.
  void Forget(ConnId conn) { conns_.erase(conn); }
  bool Known(ConnId conn) const { return conns_.count(conn) != 0; }
  std::vector<std::string> HeldNames(ConnId conn) const;     // the table's skins it holds
  std::vector<std::string> LackingNames(ConnId conn) const;  // the table's skins it lacks (all for an unknown one)

  // The message as `conn` may get it: `msg` itself, or `*scratch` with the rewritten copy. Logs faults, C8 0B drops
  // and tripwire hits (the first kLogLines of each kind, then only counts).
  const Bytes& Filter(ConnId conn, const Bytes& msg, Bytes* scratch);

  Stats TakeWindow();  // since the last call
  const Stats& Totals() const { return totals_; }

  static constexpr int kLogLines = 20;

 private:
  struct Conn {
    std::vector<std::string> held;
    LackSet lack;
  };
  const LackSet& LackOf(ConnId conn) const;
  LackSet LackFor(const std::vector<std::string>& held) const;
  std::string NameOfAsset(uint32_t id) const;

  bool enabled_ = true;
  std::vector<Skin> table_;
  std::map<uint32_t, std::string> skinOf_;  // a valid pair's asset -> its skin
  LackSet all_;                             // every valid pair: an unknown connection's
  std::map<std::string, std::string> failed_;
  std::map<ConnId, Conn> conns_;
  Stats window_, totals_;
  int faultLines_ = 0, tripLines_ = 0, dropLines_ = 0;
};

// The game's start check, its list part: every Noun of a failed skin out of a player's shaper select content (its C8 0B
// lists and its saved choices). The number of entries taken out.
int RemoveSkins(const std::vector<uint32_t>& assets, ShaperContent* content);

}  // namespace skinfall
}  // namespace gms
