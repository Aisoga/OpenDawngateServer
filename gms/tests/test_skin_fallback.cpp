// SKINFALL2: the match host's skin fallback filter (core/replication/skin_fallback.h). The golden bytes are the host's
// own sends of two live sessions with a custom Kindra skin, its ids replaced by made-up ones (the FNV-1 of
// fixture_ember.Noun 0x275567B6 and of fixture_ember_<event>.ServerEventDef; every other byte as sent):
//   - a two-client pick (shaper select, the reveal, the world): its C8 0B, C8 03, A9, the creature's 8E (the host's
//     world file for player 0, which holds whole messages) and its 92;
//   - a kills run: the A4 ServerEvents of the skin's own defs (the hit and the R's area effect), first of their kind;
// and, as the twins' proof, the same 92 and A4 of a session with the default skin (shadow_assassin.Noun 0x3BB11B9B):
// the filter's output for a lacking client must be those bytes exactly.
#include <chrono>
#include <map>
#include <set>
#include <string>
#include <thread>
#include <vector>

#include "core/common/bytes.h"
#include "core/common/log.h"
#include "core/damage/recap.h"
#include "core/protocol/messages.h"
#include "core/protocol/wire.h"
#include "core/replication/skin_fallback.h"
#include "core/session/gms_session.h"
#include "core/session/match.h"
#include "core/session/shaper_select.h"
#include "tests/check.h"

using gms::Bytes;
namespace sf = gms::skinfall;

namespace {

Bytes H(const char* hex) {
  Bytes b;
  gms::ParseHex(hex, b);
  return b;
}

constexpr uint32_t kSkinNoun = 0x275567B6u, kKindraNoun = 0x3BB11B9Bu;
constexpr uint32_t kSkinMantle = 0x1B04C79Eu, kKindraMantle = 0x4079AF29u;  // <skin>_mantle_smoke_effect.ServerEventDef
constexpr uint32_t kSkinHit = 0x5E332173u, kKindraHit = 0x2371CA8Au;        // <skin>_basic_hit_effect
constexpr uint32_t kSkinRAoe = 0xF10AE489u, kKindraRAoe = 0x94F604BCu;      // <skin>_R_aoe_effect

// the host's sends with the custom skin (the owner's bytes)
const char* const kC80B = "c80b049b1bb13b006313709c003c68699700b667552700";
const char* const kC803 = "c803009b1bb13bb6675527000100000003";
const char* const kA9 = "a90031620180010100000100000001000000b6675527";
const char* const k8E =
    "8e2e01777c21ffb667552799ee6ac3ccec65c30ed72a3d923f8635120e22b645ff33c20000803f01000000000333ffff02000000000000000000"
    "00000001000000803f00000000000000000000000001000000000000000000000000000000000000000001000000000000803f000000000100";
const char* const k92 = "922e01777c01007f9ec7041b00000000000000000000000000000000000000000000000000000000000100260000";
const char* const kA4Hit = "a4303383012c01797c7321335e2e01777c0000803f00000000000000000001";
const char* const kA4RAoe = "a430308901000086420000c2c20000000089e40af10001";
// what a lacking client must get: the default skin session's 92 and A4 (byte for byte), the others with the twin in place
const char* const kC80BTwin = "c80b039b1bb13b006313709c003c68699700";  // the skin's entry dropped: the default leads the list
const char* const kC803Twin = "c803009b1bb13b9b1bb13b000100000003";
const char* const kA9Twin = "a90031620180010100000100000001000000" "9b1bb13b";
const char* const k8ETwin =
    "8e2e01777c21ff9b1bb13b99ee6ac3ccec65c30ed72a3d923f8635120e22b645ff33c20000803f01000000000333ffff02000000000000000000"
    "00000001000000803f00000000000000000000000001000000000000000000000000000000000000000001000000000000803f000000000100";
const char* const k92Default = "922e01777c01007f29af794000000000000000000000000000000000000000000000000000000000000100260000";
const char* const kA4HitDefault = "a4303383012c01797c8aca71232e01777c0000803f00000000000000000001";
const char* const kA4RAoeTwin = "a430308901000086420000c2c200000000bc04f6940001";

std::vector<sf::Skin> SkinTable() {
  sf::Skin s;
  s.name = "custom";
  s.pairs = {{kSkinNoun, kKindraNoun}, {kSkinMantle, kKindraMantle}, {kSkinHit, kKindraHit}, {kSkinRAoe, kKindraRAoe}};
  return {s};
}

std::vector<std::string>& Lines() {
  static std::vector<std::string> lines;
  return lines;
}
void Sink(const std::string& line) { Lines().push_back(line); }
struct Capture {
  Capture() {
    Lines().clear();
    gms::SetLogSink(Sink);
  }
  ~Capture() {
    gms::SetLogSink(nullptr);
    if (gmstest::Failures() != failures)
      for (const std::string& l : Lines()) std::printf("  | %s\n", l.c_str());
  }
  int failures = gmstest::Failures();
  int Count(const std::string& text) const {
    int n = 0;
    for (const std::string& l : Lines()) n += l.find(text) != std::string::npos ? 1 : 0;
    return n;
  }
};

bool HoldsId(const Bytes& m, uint32_t id) {
  for (size_t i = 0; i + 4 <= m.size(); ++i)
    if (gms::GetU32LE(m.data() + i) == id) return true;
  return false;
}

constexpr sf::ConnId kOwner = 1, kLacking = 2, kUnknown = 3;

sf::SkinFallback Filter() {
  sf::SkinFallback f;
  f.SetTable(SkinTable());
  f.SetHeld(kOwner, {"custom"});
  f.SetHeld(kLacking, {});
  return f;
}

// The owner gets `owner` as it is (no copy); the lacking and the unknown connection get `twin`, same size; the
// session's buffer stays as it was.
void CheckGolden(const char* owner, const char* twin) {
  sf::SkinFallback f = Filter();
  const Bytes msg = H(owner), before = msg;
  Bytes scratch;
  CHECK(&f.Filter(kOwner, msg, &scratch) == &msg);
  const Bytes lacking = f.Filter(kLacking, msg, &scratch);
  CHECK_HEX(lacking, twin);
  CHECK_EQ(lacking.size(), msg.size() - (msg[0] == gms::kGmsShaperSelectMsgs && msg[1] == 0x0B ? 5u : 0u));
  CHECK_HEX(f.Filter(kUnknown, msg, &scratch), twin);
  CHECK(msg == before);
  for (uint32_t id : {kSkinNoun, kSkinMantle, kSkinHit, kSkinRAoe}) CHECK(!HoldsId(lacking, id));
  const sf::Stats s = f.Totals();
  CHECK_EQ(s.tripwire, 0u);
  CHECK_EQ(s.faults, 0u);
  CHECK_EQ(s.scanned, 2u);
  CHECK_EQ(s.passed, 1u);
}

}  // namespace

GMS_TEST(SkinFallTheLayoutsAreTheRegistrys) {
  // the type hashes are the FNV-1 of the type names (ReflectionRegistry_FindType), the member counts the registry's
  CHECK_EQ(gms::AssetIdOf("cGameObjectCreateData"), sf::LayoutOf(sf::kCreateData).hash);
  CHECK_EQ(gms::AssetIdOf("sporelabsObject"), sf::LayoutOf(sf::kSporelabsObject).hash);
  CHECK_EQ(gms::AssetIdOf("cAttachedEffectData"), sf::LayoutOf(sf::kAttachedEffect).hash);
  CHECK_EQ(gms::AssetIdOf("ServerEvent"), sf::LayoutOf(sf::kServerEvent).hash);
  CHECK_EQ(gms::AssetIdOf("ClientFeedbackEvent"), sf::LayoutOf(sf::kClientFeedback).hash);
  CHECK_EQ(gms::AssetIdOf("labsPlayerGlobalData"), sf::LayoutOf(sf::kPlayerGlobal).hash);
  CHECK_EQ(sf::LayoutOf(sf::kCreateData).widths.size(), 9u);
  CHECK_EQ(sf::LayoutOf(sf::kSporelabsObject).widths.size(), 18u);
  CHECK_EQ(sf::LayoutOf(sf::kAttachedEffect).widths.size(), 7u);
  CHECK_EQ(sf::LayoutOf(sf::kServerEvent).widths.size(), 17u);
  CHECK_EQ(sf::LayoutOf(sf::kClientFeedback).widths.size(), 7u);
  CHECK_EQ(sf::LayoutOf(sf::kPlayerGlobal).widths.size(), 18u);
  // the start check's comparison
  const sf::Layout& se = sf::LayoutOf(sf::kServerEvent);
  std::vector<unsigned> w(se.widths.begin(), se.widths.end());
  std::vector<bool> asset(w.size(), false);
  asset[7] = true;
  CHECK_EQ(sf::CheckLayout(se, w, asset), std::string());
  asset[7] = false;
  CHECK(sf::CheckLayout(se, w, asset).find("member 7 is no asset") != std::string::npos);
  asset[7] = true;
  w[11] = 12;
  CHECK(sf::CheckLayout(se, w, asset).find("member 11 has 12 bytes") != std::string::npos);
  w.pop_back();
  CHECK(sf::CheckLayout(se, w, asset).find("16 members in the registry, 17") != std::string::npos);
}

GMS_TEST(SkinFallGoldenC80B) { CheckGolden(kC80B, kC80BTwin); }
GMS_TEST(SkinFallGoldenC803) { CheckGolden(kC803, kC803Twin); }
GMS_TEST(SkinFallGoldenA9) { CheckGolden(kA9, kA9Twin); }
GMS_TEST(SkinFallGolden8E) { CheckGolden(k8E, k8ETwin); }
GMS_TEST(SkinFallGolden92IsTheDefaultSessions) { CheckGolden(k92, k92Default); }
GMS_TEST(SkinFallGoldenA4IsTheDefaultSessions) { CheckGolden(kA4Hit, kA4HitDefault); }
GMS_TEST(SkinFallGoldenA4OtherMembers) { CheckGolden(kA4RAoe, kA4RAoeTwin); }

// SKINFALL4: the death recap (C9) the host sent the lacking client in a live run (player 1 killed
// by a Kindra wearing a custom skin, one source in the physical list and one timeline entry, both naming the skin's
// Noun at offsets 26 and 57). Its tripwire fired there; now both entries carry the default Noun, the rest unchanged.
const char* const kC9Live =
    "c9926485438195c7400192648543000000000000000001000001b6675527ffffffff0192648543b6675527ffffffff019264854358486f5c05";
const char* const kC9LiveTwin =
    "c9926485438195c7400192648543000000000000000001000001" "9b1bb13b" "ffffffff0192648543" "9b1bb13b"
    "ffffffff019264854358486f5c05";

GMS_TEST(SkinFallGoldenC9) { CheckGolden(kC9Live, kC9LiveTwin); }

GMS_TEST(SkinFallC9EveryListAndTheTimeline) {
  // a recap the host's own builder makes: the skin's wearer (a player) and a minion hit with physical and magical
  // damage, so the skin's Noun stands in two type lists and two timeline entries, the minion's in its own entries; only the skin's
  // become the default, each at an entry's start
  constexpr uint32_t kMinion = 0x0DCEAADEu;
  std::vector<gms::damage::RecapHit> hits;
  auto hit = [&](uint64_t ms, float d, unsigned desc, uint32_t ability, uint32_t noun, int32_t npc) {
    gms::damage::RecapHit h;
    h.ms = ms;
    h.damage = d;
    h.descLo = desc;
    h.ability = ability;
    h.noun = noun;
    h.npcType = npc;
    h.team = 1;
    hits.push_back(h);
  };
  hit(1000, 50.f, gms::damage::kIsPhysical, 0x5C6F4858u, kSkinNoun, -1);
  hit(1500, 80.f, gms::damage::kIsMagical, 0xD8CDBA4Du, kSkinNoun, -1);
  hit(1700, 20.f, gms::damage::kIsPhysical, 0x11111111u, kMinion, 1);
  const Bytes msg = gms::damage::BuildDeathRecap(hits, 2000);
  CHECK_EQ(msg[0], gms::kGmsDeathRecap);
  CHECK(HoldsId(msg, kSkinNoun));
  sf::SkinFallback f = Filter();
  Bytes scratch;
  const Bytes out = f.Filter(kLacking, msg, &scratch);
  CHECK_EQ(out.size(), msg.size());
  CHECK(!HoldsId(out, kSkinNoun));
  CHECK(HoldsId(out, kMinion));
  int changed = 0;
  for (size_t i = 0; i < msg.size(); ++i) changed += msg[i] != out[i] ? 1 : 0;
  CHECK(changed > 0 && changed <= 4 * 4);  // only Noun bytes (two type entries, two timeline entries)
  const sf::Stats s = f.Totals();
  CHECK_EQ(s.messages[sf::kKindC9], 1u);
  CHECK_EQ(s.ids, 4u);
  CHECK_EQ(s.faults, 0u);
  CHECK_EQ(s.tripwire, 0u);
  CHECK(&f.Filter(kOwner, msg, &scratch) == &msg);
  // counts that don't fit the size: a fault, every lacking id replaced anyway
  Bytes bad = msg;
  bad.push_back(0);
  Capture log;
  const Bytes fixed = f.Filter(kLacking, bad, &scratch);
  CHECK(!HoldsId(fixed, kSkinNoun));
  CHECK_EQ(f.Totals().faults, 1u);
  CHECK_EQ(log.Count("its counts say"), 1);
}

GMS_TEST(SkinFallTheKindsAndTheirCounts) {
  Capture log;
  sf::SkinFallback f = Filter();
  Bytes scratch;
  for (const char* m : {kC80B, kC803, kA9, k8E, k92, kA4Hit, kA4RAoe}) f.Filter(kLacking, H(m), &scratch);
  const sf::Stats w = f.TakeWindow();
  CHECK_EQ(w.messages[sf::kKind8E], 1u);
  CHECK_EQ(w.messages[sf::kKind92], 1u);
  CHECK_EQ(w.messages[sf::kKindA4], 2u);
  CHECK_EQ(w.messages[sf::kKindA9], 1u);
  CHECK_EQ(w.messages[sf::kKindC8], 2u);
  CHECK_EQ(w.ids, 7u);
  CHECK_EQ(w.dropped, 1u);
  CHECK_EQ(w.scanned, 7u);
  CHECK(w.Describe().find("8E 1, 92 1, A4 2, A5 0, A9 1, C8 2, C9 0 (7 ids, 1 C8 0B entries dropped); faults 0; tripwire 0") ==
        0);
  CHECK_EQ(f.TakeWindow().scanned, 0u);
  CHECK_EQ(f.Totals().scanned, 7u);
  CHECK_EQ(log.Count("C8 0B to connection"), 1);  // the list's lacking entry is a server fault, logged
}

GMS_TEST(SkinFallC80BWithoutTheDefaultKeepsAnEntry) {
  // a list whose only entry the client lacks: the entry becomes the default (the client asserts on an empty list)
  sf::SkinFallback f = Filter();
  Bytes scratch;
  CHECK_HEX(f.Filter(kLacking, H("c80b01b667552700"), &scratch), "c80b019b1bb13b00");
  CHECK_EQ(f.Totals().dropped, 0u);
  // the default after the skin: the skin's entry goes, the default stays where it was
  CHECK_HEX(f.Filter(kLacking, H("c80b02b6675527009b1bb13b00"), &scratch), "c80b019b1bb13b00");
}

GMS_TEST(SkinFallA5MembersFiveAndSix) {
  // a live A5 (members 0, 1, 2, 5: eventId, objectId, targetId, eventDef) with a made-up pair for its eventDef: only
  // member 5 changes; member 0 holds the same four bytes, which the tripwire reports (log only)
  Capture log;
  sf::SkinFallback f;
  f.SetTable({sf::Skin{"made_up", {{0xD82A8AF7u, 0x11223344u}}}});
  Bytes scratch;
  const Bytes live = H("a527f78a2ad82e01777c2c01797cf78a2ad8");
  CHECK_HEX(f.Filter(kLacking, live, &scratch), "a527f78a2ad82e01777c2c01797c44332211");
  CHECK_EQ(f.Totals().messages[sf::kKindA5], 1u);
  CHECK_EQ(f.Totals().tripwire, 1u);
  CHECK_EQ(log.Count("skin fallback: TRIPWIRE to connection 0000000000000002: A5 (18 B) holds 0xD82A8AF7 (made_up) at "
                     "offset 2"),
           1);
  // member 6 (objectNoun), made up: mask 0x60, eventDef shipped, objectNoun the skin's Noun
  sf::SkinFallback g = Filter();
  CHECK_HEX(g.Filter(kLacking, H("a56001020304b6675527"), &scratch), "a560010203049b1bb13b");
  CHECK_EQ(g.Totals().tripwire, 0u);
}

GMS_TEST(SkinFallNoTableNoChange) {
  sf::SkinFallback f;
  f.SetHeld(kLacking, {});
  Bytes scratch;
  for (const char* m : {kC80B, kC803, kA9, k8E, k92, kA4Hit}) {
    const Bytes msg = H(m);
    CHECK(&f.Filter(kLacking, msg, &scratch) == &msg);
    CHECK(&f.Filter(kUnknown, msg, &scratch) == &msg);
  }
  CHECK(!f.Active());
  CHECK_EQ(f.Totals().scanned + f.Totals().passed, 0u);
  // [host] skin_fallback 0: the same with a table
  sf::SkinFallback off = Filter();
  off.SetEnabled(false);
  const Bytes msg = H(k8E);
  CHECK(&off.Filter(kLacking, msg, &scratch) == &msg);
}

GMS_TEST(SkinFallUnknownAndForgottenConnectionsHoldNone) {
  sf::SkinFallback f = Filter();
  CHECK(!f.Known(kUnknown));
  CHECK_EQ(f.LackingNames(kUnknown).size(), 1u);
  CHECK_EQ(f.LackingNames(kOwner).size(), 0u);
  Bytes scratch;
  const Bytes msg = H(kA9);
  CHECK(&f.Filter(kOwner, msg, &scratch) == &msg);
  f.Forget(kOwner);  // a new connection with the same GUID: nothing known
  CHECK_HEX(f.Filter(kOwner, msg, &scratch), kA9Twin);
  // a held name outside the table counts for nothing; a name twice once
  f.SetHeld(kOwner, {"other", "custom", "custom"});
  CHECK_EQ(f.HeldNames(kOwner).size(), 1u);
  CHECK(&f.Filter(kOwner, msg, &scratch) == &msg);
  f.SetHeld(kOwner, {"other"});
  CHECK_HEX(f.Filter(kOwner, msg, &scratch), kA9Twin);
}

GMS_TEST(SkinFallAFaultSendsNoLackingId) {
  // a message the walker can't parse to its end: every lacking id replaced at any offset, the size kept, logged
  Capture log;
  sf::SkinFallback f = Filter();
  Bytes scratch;
  struct Case {
    const char* in;
    const char* out;
  };
  const Case cases[] = {
      {"a4303383012c01797c7321335e2e01777c0000803f000000000000000000",  // A4 one byte short
       "a4303383012c01797c8aca71232e01777c0000803f000000000000000000"},
      {"a90031620180010100000100000001000000b667552700",  // A9 one byte too many
       "a90031620180010100000100000001000000" "9b1bb13b00"},
      {"a90001b6675527", "a900019b1bb13b"},  // A9 with a one-byte mask: N = 0 mask bytes
      {"922e01777c02007f9ec7041b", "922e01777c02007f29af7940"},  // 92: two slots announced, one short body
      {"921e01777c01107f9ec7041b", "921e01777c01107f29af7940"},  // 92: slot 16
      {"a580b6675527", "a5809b1bb13b"},                          // A5: a mask bit past its 7 members
      {"a500b6675527", "a5009b1bb13b"},                          // A5: an empty mask
      {"c80300b6675527", "c803009b1bb13b"},                      // C8 03 short
      {"c80b02b667552700", "c80b029b1bb13b00"},                  // C8 0B: two entries announced, one there
  };
  int n = 0;
  for (const Case& c : cases) {
    const Bytes in = H(c.in);
    const Bytes& out = f.Filter(kLacking, in, &scratch);
    CHECK_HEX(out, c.out);
    CHECK_EQ(out.size(), in.size());
    CHECK(!HoldsId(out, kSkinNoun) && !HoldsId(out, kSkinHit) && !HoldsId(out, kSkinMantle));
    ++n;
  }
  CHECK_EQ(f.Totals().faults, static_cast<uint64_t>(n));
  CHECK_EQ(f.Totals().tripwire, 0u);
  CHECK_EQ(log.Count("skin fallback: FAULT to connection"), n);
  CHECK_EQ(log.Count("A4 (30 B) doesn't parse (ServerEvent: member 13 past the end)"), 1);
  // after kLogLines faults only the counts grow
  for (int i = 0; i < 40; ++i) f.Filter(kLacking, H(cases[0].in), &scratch);
  CHECK_EQ(log.Count("skin fallback: FAULT to connection"), sf::SkinFallback::kLogLines);
  CHECK_EQ(f.Totals().faults, static_cast<uint64_t>(n + 40));
}

GMS_TEST(SkinFallTheTripwireWatchesEveryOtherMessage) {
  // a message kind that carries no asset member (an object update, a client ability message): passed unchanged, its
  // bytes scanned; a hit is logged, never dropped or changed
  Capture log;
  sf::SkinFallback f = Filter();
  Bytes scratch;
  const Bytes upd = H("902e01777c11b6675527");
  CHECK(&f.Filter(kLacking, upd, &scratch) == &upd);
  CHECK(&f.Filter(kOwner, upd, &scratch) == &upd);
  const Bytes clean = H("902e01777c1101");
  CHECK(&f.Filter(kLacking, clean, &scratch) == &clean);
  CHECK_EQ(f.Totals().tripwire, 1u);
  CHECK_EQ(log.Count("TRIPWIRE to connection 0000000000000002: 90 (10 B) holds 0x275567B6 (custom) at offset 6"), 1);
  // an unaligned id is found too
  int hits = 0;
  uint32_t id = 0;
  CHECK_EQ(sf::FindLackingId(H("00b667552700"), sf::LackSet({{kSkinNoun, kKindraNoun}}), &id, &hits), 1);
  CHECK_EQ(id, kSkinNoun);
  CHECK_EQ(hits, 1);
}

GMS_TEST(SkinFallTheTableChecks) {
  sf::SkinFallback f;
  f.SetTable({
      sf::Skin{"custom", {{kSkinNoun, kKindraNoun}, {kSkinNoun, kKindraNoun}}},  // the same pair twice: fine
      sf::Skin{"zero", {{0x1000u, 0}}},
      sf::Skin{"self", {{0x2000u, 0x2000u}}},
      sf::Skin{"chain", {{0x3000u, kSkinNoun}}},  // a twin that is a custom skin's asset
      sf::Skin{"twice", {{0x4000u, 0x4001u}, {0x4000u, 0x4002u}}},
      sf::Skin{"empty", {}},
  });
  CHECK(f.Failed().count("custom") == 0);
  for (const char* bad : {"zero", "self", "chain", "twice", "empty"}) CHECK(f.Failed().count(bad) == 1);
  CHECK(f.Failed().at("chain").find("is a custom skin's asset") != std::string::npos);
  // the valid pairs still filter (0x4000's first twin, the skin's noun)
  Bytes scratch;
  CHECK_HEX(f.Filter(kLacking, H(kA9), &scratch), kA9Twin);
  // member 0 is no asset: as it is (the tripwire logs it)
  CHECK_HEX(f.Filter(kLacking, H("a9001100400000"), &scratch), "a9001100400000");
  const std::vector<uint32_t> failed = f.FailedAssets();
  CHECK(std::find(failed.begin(), failed.end(), 0x3000u) != failed.end());
  CHECK(std::find(failed.begin(), failed.end(), kSkinNoun) == failed.end());
  f.MarkFailed("custom", "FindAssetById: no 0x275567B6");
  CHECK_EQ(f.Failed().size(), 6u);
}

GMS_TEST(SkinFallAFailedSkinLeavesTheLists) {
  gms::ShaperContent c;
  c.skins[kKindraNoun] = {0x9C701363u, kSkinNoun, 0x9769683Cu};
  c.savedSkins[kKindraNoun] = kSkinNoun;
  c.savedSkins[0xEF044AABu] = 0x12345678u;
  CHECK_EQ(sf::RemoveSkins({kSkinNoun, kSkinHit}, &c), 2);
  CHECK_EQ(c.skins[kKindraNoun].size(), 2u);
  CHECK(c.savedSkins.count(kKindraNoun) == 0);
  CHECK(c.savedSkins.count(0xEF044AABu) == 1);
  const std::vector<uint32_t> list = c.SkinsFor(kKindraNoun);
  CHECK(std::find(list.begin(), list.end(), kSkinNoun) == list.end());
  CHECK_EQ(sf::RemoveSkins({}, &c), 0);
}

// ---- a session with two connections: every byte to the lacking one scanned ----------------------------------------

namespace {

constexpr uint64_t kOwnerUser = 2000000001ull, kLackingUser = 2000000002ull;

struct Net final : gms::ITransport {
  std::map<gms::ConnId, std::vector<Bytes>> sent;
  bool Send(gms::ConnId conn, const Bytes& msg) override {
    sent[conn].push_back(msg);
    return true;
  }
  int Count(gms::ConnId conn, uint8_t wire) const {
    auto it = sent.find(conn);
    int n = 0;
    if (it != sent.end())
      for (const Bytes& m : it->second) n += m[0] == wire ? 1 : 0;
    return n;
  }
};

// TimedTransport's way out: the filter between the session and the endpoint.
struct FilteredNet final : gms::ITransport {
  gms::ITransport& inner;
  sf::SkinFallback& filter;
  Bytes scratch;
  FilteredNet(gms::ITransport& i, sf::SkinFallback& f) : inner(i), filter(f) {}
  bool Send(gms::ConnId conn, const Bytes& msg) override { return inner.Send(conn, filter.Filter(conn, msg, &scratch)); }
};

// Player 0 (the owner) wears the custom skin; once both are in, the match sends both the creature's world and its effects.
struct M final : gms::IMatch {
  std::map<uint64_t, uint8_t> roster{{kOwnerUser, uint8_t{0}}, {kLackingUser, uint8_t{1}}};
  std::set<gms::ConnId> seated;
  bool worldSent = false;
  gms::GameSetup Setup() override { return gms::GameSetup(); }
  bool AskHelloVerdict(gms::ConnId, const std::string&, const gms::HelloReq&) override { return true; }
  bool OnHelloReq(gms::ConnId conn, const gms::HelloReq& req, gms::PlayerSlot* slot) override {
    auto it = roster.find(req.userId);
    if (it == roster.end()) return false;
    slot->gameplayIndex = it->second;
    slot->noun = it->second == 0 ? kSkinNoun : kKindraNoun;  // mpNounDef in the session's own A9s
    seated.insert(conn);
    return true;
  }
  void OnPoint(gms::ConnId, gms::SessionPoint, gms::ISender&) override {}
  void Tick(gms::SteadyClock::time_point, gms::ISender& out) override {
    if (worldSent || seated.size() < 2) return;
    worldSent = true;
    for (gms::ConnId c : seated)
      for (const char* m : {kC803, kA9, k8E, k92, kA4Hit, kA4RAoe}) out.Send(c, H(m), "world");
  }
};

void Hello(gms::GmsSession& s, gms::ConnId c, uint64_t user) {
  Bytes m{gms::kGmsHelloReq};
  gms::PutU64LE(m, user);
  gms::PutU64LE(m, 0);
  s.OnMessage(c, m.data(), m.size());
}

template <class F>
bool TickUntil(gms::GmsSession& s, F done, int ms = 2000) {
  const auto end = gms::SteadyClock::now() + std::chrono::milliseconds(ms);
  while (gms::SteadyClock::now() < end) {
    s.Tick();
    if (done()) return true;
    std::this_thread::sleep_for(std::chrono::milliseconds(1));
  }
  return false;
}

// The engine's order (GmsHostPoll): the verdict's skins to the filter, then the verdict to the session.
void Verdict(gms::GmsSession& s, sf::SkinFallback& f, const std::string& addr, uint64_t user,
             const std::vector<std::string>& skins) {
  gms::ConnId c = 0;
  if (s.VerifyingConn(addr, user, &c)) f.SetHeld(c, skins);
  s.OnHelloVerdict(addr, user, true);
}

}  // namespace

GMS_TEST(SkinFallASessionWithAnOwnerAndALackingClient) {
  Capture log;
  Net net;
  sf::SkinFallback filter;
  filter.SetTable(SkinTable());
  FilteredNet out(net, filter);
  M match;
  gms::SessionOptions so;
  so.stepMs = 1;
  so.skipShaper = so.echoStatus = so.playerUpdate = true;
  so.loadTimeoutMs = 60000;
  gms::GmsSession s(out, match, so, gms::SteadyClock::now());
  s.OnConnected(11, "127.0.1.10|50001");
  filter.Forget(11);  // the engine's OnConnected
  s.OnConnected(12, "127.0.1.10|50002");
  filter.Forget(12);
  Hello(s, 11, kOwnerUser);
  Hello(s, 12, kLackingUser);
  gms::ConnId c = 0;
  CHECK(s.VerifyingConn("127.0.1.10:50001", kOwnerUser, &c) && c == 11);
  CHECK(!s.VerifyingConn("127.0.1.10:50001", kLackingUser, &c));
  Verdict(s, filter, "127.0.1.10:50001", kOwnerUser, {"custom"});
  Verdict(s, filter, "127.0.1.10:50002", kLackingUser, {});
  CHECK(TickUntil(s, [&] { return match.worldSent && net.Count(12, gms::kGmsLabsPlayerGlobalUpdate) >= 2; }));
  for (int i = 0; i < 20; ++i) {
    s.Tick();
    std::this_thread::sleep_for(std::chrono::milliseconds(1));
  }
  // the owner's client gets the skin everywhere; the lacking one never a byte of it, and as many messages of each kind
  CHECK_EQ(net.Count(11, gms::kGmsObjectCreateBegin), 1);
  CHECK_EQ(net.Count(12, gms::kGmsObjectCreateBegin), 1);
  CHECK_EQ(net.Count(11, gms::kGmsServerEvent), net.Count(12, gms::kGmsServerEvent));
  CHECK_EQ(net.Count(11, gms::kGmsLabsPlayerGlobalUpdate), net.Count(12, gms::kGmsLabsPlayerGlobalUpdate));
  bool ownerSeesSkin = false;
  for (const Bytes& m : net.sent[11]) ownerSeesSkin = ownerSeesSkin || HoldsId(m, kSkinNoun);
  CHECK(ownerSeesSkin);
  size_t bytes = 0;
  for (const Bytes& m : net.sent[12]) {
    bytes += m.size();
    for (uint32_t id : {kSkinNoun, kSkinMantle, kSkinHit, kSkinRAoe}) CHECK(!HoldsId(m, id));
  }
  CHECK(bytes > 300);
  bool sawDefault8E = false;
  for (const Bytes& m : net.sent[12]) sawDefault8E = sawDefault8E || m == H(k8ETwin);
  CHECK(sawDefault8E);
  const sf::Stats t = filter.Totals();
  CHECK(t.messages[sf::kKindA9] >= 2u);  // the session's own A9 with player 0's mpNounDef, and the world's
  CHECK_EQ(t.messages[sf::kKind8E], 1u);
  CHECK_EQ(t.messages[sf::kKind92], 1u);
  CHECK_EQ(t.messages[sf::kKindA4], 2u);
  CHECK_EQ(t.messages[sf::kKindC8], 1u);
  CHECK_EQ(t.tripwire, 0u);
  CHECK_EQ(t.faults, 0u);
  CHECK(t.scanned >= static_cast<uint64_t>(net.sent[12].size()));  // and the owner's before its verdict
}
