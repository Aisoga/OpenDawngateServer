// gms/core/replication/owner_only.h (ROLETIP2): the role-vim tooltip's carriers only to their owner: AB/AC/AD by
// mask, the records of AB, 8F and 95 per recipient.
#include <cstdint>
#include <vector>

#include "core/common/bytes.h"
#include "core/replication/modifiers.h"
#include "core/replication/owner_only.h"
#include "tests/check.h"

using gms::Bytes;

namespace {

constexpr uint32_t kCarrierGuid = 0x76E89546u;   // modifier_DG_RoleVim_Role
constexpr uint32_t kCarrierGuid2 = 0x62B74F23u;  // modifier_DG_RoleVim_1
constexpr uint32_t kOtherGuid = 0x33B6C2B7u;     // modifier_Role_Gladiator
constexpr uint32_t kShaper = 0x7C77012Eu;

Bytes Record(uint32_t carrier, uint32_t ability, uint32_t instance) {
  gms::ModifierRecord r;
  r.carrier = carrier;
  r.caster = carrier;
  r.ability = ability;
  r.instance = instance;
  r.stacks = 1;
  return gms::BuildModifierRecord(r);
}

// wire byte + u32 object id + records (8F, 95), or wire byte + one record (AB)
Bytes WithRecords(uint8_t wire, bool objectHead, const std::vector<Bytes>& records) {
  Bytes m{wire};
  if (objectHead) {
    for (int k = 0; k < 4; ++k) m.push_back(static_cast<uint8_t>(kShaper >> (8 * k)));
  }
  for (const Bytes& r : records) m.insert(m.end(), r.begin(), r.end());
  return m;
}

gms::OwnerOnlyModifiers Routing() {
  gms::OwnerOnlyModifiers o;
  o.Set({kCarrierGuid, kCarrierGuid2, kCarrierGuid, 0u});
  return o;
}

}  // namespace

GMS_TEST(OwnerOnlySet) {
  gms::OwnerOnlyModifiers o;
  CHECK(!o.Any());
  CHECK(!o.IsOwnerOnly(kCarrierGuid));
  o = Routing();
  CHECK(o.Any());
  CHECK(o.IsOwnerOnly(kCarrierGuid));
  CHECK(o.IsOwnerOnly(kCarrierGuid2));
  CHECK(!o.IsOwnerOnly(kOtherGuid));
  CHECK(!o.IsOwnerOnly(0u));
  o.Set({});  // [host] role_vim_tip 0
  CHECK(!o.Any());
}

GMS_TEST(OwnerOnlyRecipients) {
  // AB, AC, AD of a carrier: the owner (player 0) of everyone (players 0, 1, 5 and the spectator 10)
  const uint16_t to = 0x0423;
  CHECK_EQ(gms::OwnerOnlyModifiers::Recipients(true, to, 0x0001), static_cast<uint16_t>(0x0001));
  // an owner without the world (not among the recipients): nobody
  CHECK_EQ(gms::OwnerOnlyModifiers::Recipients(true, 0x0422, 0x0001), static_cast<uint16_t>(0));
  // unknown owner: nobody
  CHECK_EQ(gms::OwnerOnlyModifiers::Recipients(true, to, 0), static_cast<uint16_t>(0));
  // any other modifier: as it was
  CHECK_EQ(gms::OwnerOnlyModifiers::Recipients(false, to, 0x0001), to);
}

GMS_TEST(OwnerOnlyInstances) {
  gms::OwnerOnlyModifiers o = Routing();
  const Bytes ours = Record(kShaper, kCarrierGuid, 0x84000010u);
  const Bytes theirs = Record(kShaper, kOtherGuid, 0x84000011u);
  CHECK(o.NoteCreated(ours.data(), ours.size()));
  CHECK(!o.NoteCreated(theirs.data(), theirs.size()));
  CHECK(!o.NoteCreated(ours.data(), ours.size() - 1));  // short
  CHECK_EQ(o.CarrierOfInstance(0x84000010u), kShaper);
  CHECK_EQ(o.CarrierOfInstance(0x84000011u), 0u);
  o.Forget(0x84000010u);
  CHECK_EQ(o.CarrierOfInstance(0x84000010u), 0u);
  // off: nothing remembered
  gms::OwnerOnlyModifiers off;
  CHECK(!off.NoteCreated(ours.data(), ours.size()));
}

GMS_TEST(OwnerOnlySplitRecords) {
  const gms::OwnerOnlyModifiers o = Routing();
  const Bytes a = Record(kShaper, kOtherGuid, 1), b = Record(kShaper, kCarrierGuid, 2), c = Record(kShaper, kOtherGuid, 3),
              d = Record(kShaper, kCarrierGuid2, 4);
  const Bytes create = WithRecords(0x8F, true, {a, b, c, d});
  std::vector<gms::RecordsView> v;
  // 8F to the owner (0) and two others (1 and the spectator 10): the owner's copy as it is, the others' without b and d
  CHECK(o.Split(create, 5, 0x0403, 0x0001, false, &v));
  CHECK_EQ(v.size(), static_cast<size_t>(2));
  if (v.size() == 2) {
    CHECK_EQ(v[0].players, static_cast<uint16_t>(0x0001));
    CHECK(v[0].msg == create);
    CHECK_EQ(v[1].players, static_cast<uint16_t>(0x0402));
    CHECK(v[1].msg == WithRecords(0x8F, true, {a, c}));
  }
  // only the owner: as it is (no copy)
  CHECK(!o.Split(create, 5, 0x0001, 0x0001, false, &v));
  // the owner not among the recipients (a world for player 1): only the others' copy
  CHECK(o.Split(create, 5, 0x0002, 0x0001, false, &v));
  CHECK_EQ(v.size(), static_cast<size_t>(1));
  if (v.size() == 1) CHECK(v[0].msg == WithRecords(0x8F, true, {a, c}));
  // an owner unknown to the host: nobody gets the carriers
  CHECK(o.Split(create, 5, 0x0003, 0, false, &v));
  CHECK_EQ(v.size(), static_cast<size_t>(1));
  if (v.size() == 1) {
    CHECK_EQ(v[0].players, static_cast<uint16_t>(0x0003));
    CHECK(v[0].msg == WithRecords(0x8F, true, {a, c}));
  }
  // no owner-only record: as it is
  const Bytes plain = WithRecords(0x95, true, {a, c});
  CHECK(!o.Split(plain, 5, 0x0403, 0x0001, false, &v));
  // a 95 holding only carriers: the others get the object without records (still sent: it enables the object)
  const Bytes exit = WithRecords(0x95, true, {b, d});
  CHECK(o.Split(exit, 5, 0x0003, 0x0001, false, &v));
  CHECK_EQ(v.size(), static_cast<size_t>(2));
  if (v.size() == 2) CHECK(v[1].msg == WithRecords(0x95, true, {}));
  // routing off: never split
  gms::OwnerOnlyModifiers off;
  CHECK(!off.Split(create, 5, 0x0403, 0x0001, false, &v));
  // no records at all: nothing to split
  CHECK(!o.Split(WithRecords(0x8F, true, {}), 5, 0x0003, 0x0001, false, &v));
}

GMS_TEST(OwnerOnlySplitAb) {
  const gms::OwnerOnlyModifiers o = Routing();
  const Bytes ab = WithRecords(0xAB, false, {Record(kShaper, kCarrierGuid, 7)});
  std::vector<gms::RecordsView> v;
  // an AB of a carrier: the owner's copy only; the others' would hold no record and is left out
  CHECK(o.Split(ab, 1, 0x0007, 0x0004, true, &v));
  CHECK_EQ(v.size(), static_cast<size_t>(1));
  if (v.size() == 1) {
    CHECK_EQ(v[0].players, static_cast<uint16_t>(0x0004));
    CHECK(v[0].msg == ab);
  }
  // the owner not a recipient: nobody (empty views, but split)
  CHECK(o.Split(ab, 1, 0x0003, 0x0004, true, &v));
  CHECK(v.empty());
  // any other modifier's AB: as it is
  const Bytes other = WithRecords(0xAB, false, {Record(kShaper, kOtherGuid, 8)});
  CHECK(!o.Split(other, 1, 0x0007, 0x0004, true, &v));
}
