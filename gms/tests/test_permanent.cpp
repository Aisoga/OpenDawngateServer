// A mod's permanent stats (core/mods/permanent.h), with the undo (core/commands/refund.h) and the power level
// (core/mods/economy_rules.h) they meet. The numbers are the test mod tm_permanent's and made up.
#include <algorithm>
#include <cmath>
#include <string>
#include <vector>

#include "core/commands/refund.h"
#include "core/mods/economy_rules.h"
#include "core/mods/items.h"
#include "core/matchrec/matchrec.h"
#include "core/mods/permanent.h"
#include "core/mods/powerboard.h"
#include "core/protocol/check.h"
#include "core/protocol/messages.h"
#include "core/protocol/wire.h"
#include "core/replication/modifiers.h"
#include "core/replication/owner_only.h"
#include "core/rules/shop.h"
#include "core/stats/rolevim.h"
#include "tests/check.h"

using namespace gms::mods;

namespace {
constexpr int kPrice = 240;  // server/testdata/mods/permanent/tm_permanent
constexpr std::uint32_t kAdamance = 0xEAB6BFD2, kChaos = 0x97AF2200, kBasicPower = 0x595ED4FA, kAdvancedEnergy = 0xF485EF39;
const std::uint32_t kSix[6] = {kAdamance, kChaos, 0xA4593C15, 0x63C3F8AA, 0x79333B14, 0x4DF411E3};

std::array<PermanentEntry, kPermanentEntries> Entries() {
  std::array<PermanentEntry, kPermanentEntries> e;
  const PermanentStat stat[kPermanentEntries] = {{2, 100.f}, {10, 15.f}, {11, 23.f}, {0, 10.f}, {16, 8.f}, {30, 0.05f}};
  for (int i = 0; i < kPermanentEntries; ++i)
    e[i] = PermanentEntry{0x1000u + i, true, true, kPrice, {stat[i]}};
  return e;
}
int Sum(const std::array<int, kPermanentEntries>& a) {
  int n = 0;
  for (int v : a) n += v;
  return n;
}
}  // namespace

// The names modc writes (server/internal/setup/modc/permanent_test.go has the same).
GMS_TEST(PermanentNames) {
  CHECK_EQ(PermanentItemName(0, "tm_permanent"), std::string("Basic_Life_permanent_mod_tm_permanent.Item"));
  CHECK_EQ(PermanentItemName(5, "tm_permanent"), std::string("Basic_Hunger_permanent_mod_tm_permanent.Item"));
  CHECK_EQ(PermanentTotalScript("tm_permanent"), std::string("modifier_Permanent_mod_tm_permanent"));
  CHECK_EQ(PermanentCarrierScript(0, "tm_permanent"), std::string("modifier_Permanent_LifeResilience_mod_tm_permanent"));
  CHECK_EQ(PermanentCarrierScript(1, "tm_permanent"), std::string("modifier_Permanent_WillPower_mod_tm_permanent"));
  CHECK_EQ(PermanentCarrierScript(2, "tm_permanent"), std::string("modifier_Permanent_TimeHunger_mod_tm_permanent"));
  CHECK_EQ(PermanentTextScript("tm_permanent"), std::string("modifier_Permanent_Text_mod_tm_permanent"));
}

// Every refusal a player's own click can meet has its line.
GMS_TEST(PermanentRefusalLines) {
  using V = PermanentVerdict;
  CHECK_EQ(PermanentRefusalName(V::kNeedsLegendaries, "tm_x"), std::string("Item_NeedsLegendaries_mod_tm_x.ClientFeedbackDef"));
  CHECK_EQ(PermanentRefusalName(V::kNoVim, "tm_x"), std::string("Item_NotEnoughVim_mod_tm_x.ClientFeedbackDef"));
  CHECK_EQ(PermanentRefusalName(V::kNotAtShop, "tm_x"), std::string("Item_NotAtShop_mod_tm_x.ClientFeedbackDef"));
  for (V v : {V::kSold, V::kNotAPurchase, V::kFull}) CHECK_EQ(PermanentRefusalName(v, "tm_x"), std::string());
}

// The match recorder's own event: the Basic item's id, which the game's catalog knows, never the entry's.
GMS_TEST(PermanentRecorded) {
  char basic[16];
  for (int e = 0; e < kPermanentEntries; ++e) {
    const std::uint32_t id = gms::AssetIdOf(std::string("Basic_") + kPermanentBasics[e] + ".Item");
    CHECK(gms::rules::KindOf(id) == gms::rules::ItemKind::kBasic);
    std::snprintf(basic, sizeof basic, "%08X", id);
    CHECK_EQ(gms::matchrec::EncodeEvent(90000, "permanent", PermanentEventFields(3, false, e, 1, true, 500.4f, 260.4f)),
             std::string("E\t90000\tpermanent\t3\thuman\t") + basic + "\t1\tdone\t500\t260\n");
  }
  CHECK_EQ(gms::matchrec::EncodeEvent(1, "permanent", PermanentEventFields(7, true, 0, 41, false, 20.f, 20.f)),
           std::string("E\t1\tpermanent\t7\tbot\tB22758B1\t41\trefused\t20\t20\n"));
}

const std::string kSet = "ActiveItems_SM_Map_V5_mod_tm_x.ItemSet";

GMS_TEST(PermanentCheckFailsClosed) {
  const auto good = Entries();
  CHECK_EQ(CheckPermanent("tm_x", kPrice, kSet, 118, good, {}), std::string());
  const auto with = [&](auto change) {
    auto e = good;
    change(e[2]);
    return CheckPermanent("tm_x", kPrice, kSet, 118, e, {});
  };
  const std::string name = "Basic_Will_permanent_mod_tm_x.Item";
  CHECK_EQ(with([](PermanentEntry& e) { e.found = false; }), name + " is missing");
  CHECK_EQ(with([](PermanentEntry& e) { e.inShop = false; }), name + " is not in the level's shop set");
  CHECK_EQ(with([](PermanentEntry& e) { e.cost = 239; }), name + " costs 239, the server said 240");
  CHECK_EQ(with([](PermanentEntry& e) { e.stats.clear(); }), name + " has no stats");
  // the blank default object of a record whose file didn't load, should its status ever not tell
  CHECK_EQ(with([](PermanentEntry& e) { e.cost = 0, e.stats.clear(); }), name + " costs 0, the server said 240");
  CHECK_EQ(CheckPermanent("tm_x", kPrice, kSet, 0, good, {}), "the level's shop set " + kSet + " has no items");
  CHECK(!with([](PermanentEntry& e) { e.stats[0].attribute = 72; }).empty());
  CHECK(!with([](PermanentEntry& e) { e.stats[0].value = 0.f; }).empty());
  CHECK_EQ(CheckPermanent("tm_x", kPrice, kSet, 118, good, {"modifier_Permanent_mod_tm_x"}),
           std::string("the script modifier_Permanent_mod_tm_x is missing"));
}

// The level's start for a mod with items, permanent stats, both or neither, as engine/mods.cpp CheckLevelItems asks: the
// server says which, and each refuses the game for its own part alone.
GMS_TEST(PermanentAndItemsLevelCheck) {
  const std::string classic = "ActiveItems_SM_Map_V5.ItemSet", script = "modifier_Permanent_mod_tm_x";
  const std::uint32_t power = gms::AssetIdOf("Basic_Power_mod_tm_x.Item"), life = gms::AssetIdOf("Basic_Life_permanent_mod_tm_x.Item");
  std::vector<std::uint32_t> own, sold;
  std::size_t n = 0;
  const gms::rules::ItemRow* rows = gms::rules::ItemTable(&n);
  for (std::size_t i = 0; i < n; ++i)
    if (gms::rules::IsStatKind(rows[i].kind)) own.push_back(gms::AssetIdOf(std::string(rows[i].name) + "_mod_tm_x.Item"));
  for (int i = 0; i < kPermanentEntries; ++i) sold.push_back(gms::AssetIdOf(PermanentItemName(i, "tm_x")));
  const std::string noItem = "1 of its 88 items missing: Basic_Power_mod_tm_x.Item";
  const std::string noEntry = "Basic_Life_permanent_mod_tm_x.Item is not in the level's shop set";
  const std::string noSet = "the level's shop set is missing", notOwn = "the level's shop set is " + classic + ", not the mod's";
  struct Why {
    std::string items, permanent;
  };
  for (const bool items : {false, true})
    for (const bool permanent : {false, true}) {
      // what the copy holds: `set`, the records of `hasItems` and `hasEntries` without the record `gone`, the scripts
      const auto check = [&](const std::string& set, bool hasItems, bool hasEntries, std::uint32_t gone = 0, bool scripts = true) {
        std::vector<std::uint32_t> shop{gms::AssetIdOf("Consumable_Potion_HealingPotion.Item")};
        if (hasItems) shop.insert(shop.end(), own.begin(), own.end());
        if (hasEntries) shop.insert(shop.end(), sold.begin(), sold.end());
        shop.erase(std::remove(shop.begin(), shop.end(), gone), shop.end());
        const auto in = [&](std::uint32_t id) { return std::find(shop.begin(), shop.end(), id) != shop.end(); };
        auto entries = Entries();
        for (std::size_t i = 0; i < entries.size(); ++i) {
          entries[i].id = sold[i];
          entries[i].inShop = in(sold[i]);
        }
        KeyMap keys;
        ItemPairs p;
        Why w;
        w.items = CheckItems(&keys, "tm_x", items, set, shop, in, &p, permanent);
        w.permanent = CheckPermanent("tm_x", permanent ? kPrice : 0, set, shop.size(), entries,
                                     scripts ? std::vector<std::string>{} : std::vector<std::string>{script});
        if (w.items.empty()) CHECK_EQ(p.found, items ? 88u : 0u);
        return w;
      };
      const auto is = [&](const Why& w, const std::string& i, const std::string& p) {
        CHECK_EQ(w.items, i);
        CHECK_EQ(w.permanent, p);
      };
      const std::string none;
      // its own build: played
      is(check(items || permanent ? kSet : classic, items, permanent), none, none);
      // the set missing, and the game's in its place
      is(check("", false, false), items ? noSet : none, permanent ? noSet : none);
      is(check(classic, false, false), items ? notOwn : none, permanent ? notOwn : none);
      if (!items && !permanent) {
        CHECK(!check(kSet, true, false).items.empty() && !check(kSet, false, true).items.empty());
        continue;
      }
      // one record missing: the part it belongs to, the other is whole
      if (items) is(check(kSet, true, permanent, power), noItem, none);
      if (permanent) is(check(kSet, items, true, life), none, noEntry);
      is(check(kSet, items, permanent, 0, false), none, permanent ? "the script " + script + " is missing" : none);
      // the copy holds what the server didn't name
      if (!items)
        is(check(kSet, true, true), "the level's shop set " + kSet + " has 88 of the mod's items, but the server named none", none);
      if (!permanent)
        is(check(kSet, true, true), none,
           "the level's shop set " + kSet + " has Basic_Life_permanent_mod_tm_x.Item, but the server named no permanent stats");
    }
}

GMS_TEST(PermanentNeedsSixLegendaries) {
  using V = PermanentVerdict;
  CHECK(SixLegendaries(kSix));
  // five and an empty slot, an Advanced, a Basic, an unknown item; six of the same Legendary count
  for (std::uint32_t last : {0u, kAdvancedEnergy, kBasicPower, 0x12345678u}) {
    for (int slot = 0; slot < 6; ++slot) {
      std::uint32_t items[6];
      for (int i = 0; i < 6; ++i) items[i] = i == slot ? last : kSix[i];
      CHECK(!SixLegendaries(items));
      CHECK(JudgePermanent(gms::kItemPurchase, true, items, 9999.f, kPrice) == V::kNeedsLegendaries);
    }
  }
  const std::uint32_t same[6] = {kChaos, kChaos, kChaos, kChaos, kChaos, kChaos};
  CHECK(SixLegendaries(same));
  // a mod's variants count as the game's Legendaries, as engine/permanent.cpp asks (mods::BaseKey)
  KeyMap keys;
  keys.AddVariant("Legendary_Chaos_mod_tm_x.Item", "tm_x");
  std::uint32_t variants[6];
  const std::uint32_t wire = gms::AssetIdOf("Legendary_Chaos_mod_tm_x.Item");
  for (std::uint32_t& v : variants) v = wire;
  CHECK(!SixLegendaries(variants));
  for (std::uint32_t& v : variants) v = keys.Base(v);
  CHECK(SixLegendaries(variants));
}

// Types 1 and 4 are the same purchase (a client with both consumable slots full sends 4); no other type is one.
GMS_TEST(PermanentPurchaseVerdicts) {
  using V = PermanentVerdict;
  for (unsigned type : {1u, 4u}) {
    CHECK(JudgePermanent(type, true, kSix, 240.f, kPrice) == V::kSold);
    CHECK(JudgePermanent(type, true, kSix, 239.9f, kPrice) == V::kNoVim);
    CHECK(JudgePermanent(type, false, kSix, 240.f, kPrice) == V::kNotAtShop);
    CHECK(JudgePermanent(type, true, kSix, 720.f, kPrice, 3) == V::kSold);
    CHECK(JudgePermanent(type, true, kSix, 719.f, kPrice, 3) == V::kNoVim);
    CHECK(JudgePermanent(type, true, kSix, 1e6f, kPrice, 1, kPermanentMaxCount) == V::kFull);
    CHECK(JudgePermanent(type, true, kSix, 1e6f, kPrice, 1, kPermanentMaxCount - 1) == V::kSold);
    CHECK(JudgePermanent(type, true, kSix, 1e6f, 0) == V::kNotAPurchase);
    CHECK(JudgePermanent(type, true, kSix, 1e6f, kPrice, 0) == V::kNotAPurchase);
  }
  for (unsigned type : {0u, 2u, 3u, 5u, 6u}) CHECK(JudgePermanent(type, true, kSix, 1e6f, kPrice) == V::kNotAPurchase);
  // the match rules' item pools never refuse an entry: it is no stat item of the game
  for (auto pool : {gms::rules::ItemPool::kNoLegendary, gms::rules::ItemPool::kBasics, gms::rules::ItemPool::kLightning})
    CHECK(gms::rules::InPool(pool, gms::AssetIdOf("Basic_Power_permanent_mod_tm_x.Item")));
}

GMS_TEST(PermanentLedgerSumsAndVim) {
  auto entries = Entries();
  entries[5].stats.push_back({0, 2.f});  // an entry with two stats, one of them another entry's
  PermanentLedger l;
  CHECK_EQ(l.Total(3), 0);
  CHECK_EQ(l.Vim(3, kPrice), 0);
  CHECK(l.Sums(3, entries).empty());
  CHECK_EQ(PermanentText(l, 3), std::string("none"));
  for (int i = 0; i < 7; ++i) l.Add(3, 3, 1);
  l.Add(3, 0, 2);
  l.Add(3, 5, 1);
  l.Add(4, 1, 1);  // another seat
  CHECK_EQ(l.Total(3), 10);
  CHECK_EQ(l.Count(3, 3), 7);
  CHECK_EQ(l.Vim(3, kPrice), 2400);
  CHECK_EQ(PermanentText(l, 3), std::string("Life 2, Power 7, Hunger 1"));
  const std::vector<PermanentStat> s = l.Sums(3, entries);
  CHECK_EQ(s.size(), std::size_t(3));
  CHECK(s[0].attribute == 2 && s[0].value == 200.f);
  CHECK(s[1].attribute == 0 && s[1].value == 72.f);
  CHECK(s[2].attribute == 30 && s[2].value == 0.05f);
  CHECK_EQ(l.Total(4), 1);
  // nothing outside the seats and entries, nothing negative
  l.Add(-1, 0, 1), l.Add(10, 0, 1), l.Add(0, 6, 1), l.Add(0, -1, 1), l.Add(0, 0, -5);
  CHECK_EQ(l.Total(0), 0);
  CHECK_EQ(l.Total(10), 0);
  // a sum past an int stays one
  l.Add(9, 0, 1000000);
  CHECK_EQ(l.Vim(9, 20000), 1000000000);
}

// Every purchase adds its price to what the power level divides, and the items' part stays their own.
GMS_TEST(PermanentPowerLevel) {
  PowerItem items[kPowerSlots];
  for (PowerItem& i : items) i.price = 2000;
  PermanentLedger l;
  const auto level = [&](int vimPerLevel) {
    return PowerLevel(PowerVim(items, kPowerSlots) + l.Vim(0, kPrice), vimPerLevel);
  };
  CHECK_EQ(level(120), 100);
  for (int n = 1; n <= 10; ++n) {
    l.Add(0, n % 2, 1);
    CHECK_EQ(level(120), 100 + 2 * n);
    CHECK_EQ(level(240), 50 + n);  // a price of one level: one more each
  }
  items[5] = PowerItem();  // a main item sold: its price goes, the purchases stay
  CHECK_EQ(level(240), 41 + 10);
}

// A sixth Legendary's undo after a purchase of permanent stats: the host sells the entry itself, so no slot changes and
// the refund's history never hears of it; the undo gives the item's full price on the vim left, and the ledger keeps the
// purchase.
GMS_TEST(PermanentThenUndoOfALegendary) {
  namespace rf = gms::refund;
  rf::Inventory before, after;
  for (int i = 0; i < 5; ++i) before.slot[i] = after.slot[i] = rf::Slot{kSix[i], 1, {0, 0}};
  before.slot[5] = rf::Slot{kAdvancedEnergy, 1, {0x7FDF6F5A, 0}};
  after.slot[5] = rf::Slot{kSix[5], 1, {kAdvancedEnergy, 0}};
  rf::Ledger undo;
  PermanentLedger l;
  float vim = 1500.f;
  CHECK(undo.OnPurchase(0, 5, before, after, 900, rf::PurchaseFacts{}));
  vim -= 900.f;
  std::uint32_t items[6];
  for (int i = 0; i < 6; ++i) items[i] = after.slot[i].item;
  CHECK(JudgePermanent(gms::kItemPurchase, true, items, vim, kPrice) == PermanentVerdict::kSold);
  vim -= kPrice;
  l.Add(0, 3, 1);
  const rf::Entry* e = undo.UndoFor(0, 5, kSix[5], after.slot[5]);
  CHECK(e != nullptr);
  if (!e) return;
  const rf::Plan p = rf::PlanUndo(*e, after.slot[5]);
  CHECK(p.valid);
  CHECK_EQ(p.refund, 900);
  CHECK_EQ(p.readd, kAdvancedEnergy);
  CHECK(rf::UndoTookEffect(*e, before.slot[5], vim, vim + 900.f));
  CHECK_EQ(vim + p.refund, 1500.f - kPrice);
  CHECK_EQ(l.Vim(0, kPrice), kPrice);
  // without the sixth no further purchase
  for (int i = 0; i < 6; ++i) items[i] = before.slot[i].item;
  CHECK(JudgePermanent(gms::kItemPurchase, true, items, 9999.f, kPrice) == PermanentVerdict::kNeedsLegendaries);
  // and no entry is ever in a slot, so nothing of it can be sold or undone
  CHECK(undo.UndoFor(0, 9, gms::AssetIdOf("Basic_Power_permanent_mod_tm_x.Item"), rf::Slot{}) == nullptr);
}

GMS_TEST(PermanentBotsChoice) {
  const auto entries = Entries();
  // six items of a damage dealer: 180 Power, 24 Haste, 100 MaxHealth -> 18, 3 and 1 purchases' worth
  const std::vector<PermanentStat> items = {{0, 100.f}, {0, 80.f}, {16, 24.f}, {2, 100.f}, {55, 3.f}, {10, -5.f}};
  const auto w = PermanentWeights(entries, items);
  CHECK_EQ(w[3], 18.0);
  CHECK_EQ(w[4], 3.0);
  CHECK_EQ(w[0], 1.0);
  CHECK_EQ(w[1] + w[2] + w[5], 0.0);
  // as many as the vim pays for, none of what the items don't have
  CHECK_EQ(Sum(PermanentPlan(w, {}, 239.0, kPrice)), 0);
  const auto one = PermanentPlan(w, {}, 479.0, kPrice);
  CHECK_EQ(Sum(one), 1);
  CHECK_EQ(one[3], 1);
  const auto many = PermanentPlan(w, {}, 22.0 * kPrice, kPrice);
  CHECK_EQ(many[3], 18);
  CHECK_EQ(many[4], 3);
  CHECK_EQ(many[0], 1);
  // two visits give what one does
  std::array<int, kPermanentEntries> have{};
  for (int visit = 0; visit < 22; ++visit) {
    const auto p = PermanentPlan(w, have, kPrice, kPrice);
    for (int i = 0; i < kPermanentEntries; ++i) have[i] += p[i];
  }
  CHECK(have == many);
  // items without any of the stats, no price, and a purse nobody has
  CHECK_EQ(PermanentPlan({}, {}, 480.0, kPrice)[0], 2);
  CHECK_EQ(Sum(PermanentPlan(w, {}, 480.0, 0)), 0);
  CHECK_EQ(Sum(PermanentPlan(w, {}, 1e12, 1)), kPermanentPerVisit);
}

// An entry with its own stats: each purchase adds all of them, and a bot's weights see a weak second source of a stat as
// weak. Entry 5 gives 4 Power and 5% LifeDrain (64) beside entry 3's 10 Power.
GMS_TEST(PermanentOwnStats) {
  auto entries = Entries();
  entries[5].stats = {{0, 4.f}, {64, 0.05f}};
  PermanentLedger l;
  l.Add(2, 3, 3);
  for (const int n : {1, 9, 15, 25}) {
    l.Add(2, 5, n);
    const auto s = l.Sums(2, entries);
    CHECK_EQ(s.size(), 2u);
    CHECK_EQ(s[0].attribute, 0);
    CHECK_EQ(s[0].value, 30.f + 4.f * l.Count(2, 5));
    CHECK_EQ(s[1].attribute, 64);
    CHECK(std::fabs(s[1].value - 0.05f * l.Count(2, 5)) < 1e-5f);  // 10, 25 and 50 purchases: 0.5, 1.25, 2.5: no cap
  }
  CHECK_EQ(l.Count(2, 5), 50);

  // 200 Power and no lifedrain: 20 purchases' worth of entry 3, 8 of entry 5
  const auto power = PermanentWeights(entries, {{0, 200.f}});
  CHECK(std::fabs(power[3] - 20.0) < 1e-4);
  CHECK(std::fabs(power[5] - 8.0) < 1e-4);
  auto plan = PermanentPlan(power, {}, 28.0 * kPrice, kPrice);
  CHECK_EQ(plan[3], 20);
  CHECK_EQ(plan[5], 8);
  // one item's 0.1 is two purchases more; a build of lifedrain favours entry 5
  CHECK(std::fabs(PermanentWeights(entries, {{0, 200.f}, {64, 0.1f}})[5] - 10.0) < 1e-4);
  plan = PermanentPlan(PermanentWeights(entries, {{0, 50.f}, {64, 0.3f}, {64, 0.3f}}), {}, 10.0 * kPrice, kPrice);
  CHECK(plan[5] > plan[3]);
  // no lifedrain and no power among the items: none of entry 5
  CHECK_EQ(PermanentPlan(PermanentWeights(entries, {{2, 900.f}}), {}, 30.0 * kPrice, kPrice)[0], 30);
}

// Two counts in one carrier: each of 0, 1, 2047 and above comes back as the client's script reads it (a 4-byte float), a
// count above 2047 as 2047, and neither touches the other.
GMS_TEST(PermanentCountsPacked) {
  const int counts[] = {0, 1, 2, 321, 2046, 2047, 2048, 5000, kPermanentMaxCount};
  for (int low : counts)
    for (int high : counts) {
      const int packed = PermanentPack(low, high);
      CHECK(packed >= 0 && packed < (1 << 22));
      const float stacks = static_cast<float>(packed);
      CHECK_EQ(static_cast<int>(stacks), packed);
      const float first = stacks - std::floor(stacks / 2048.f) * 2048.f, second = (stacks - first) / 2048.f;
      CHECK_EQ(static_cast<int>(first), std::min(low, kPermanentShown));
      CHECK_EQ(static_cast<int>(second), std::min(high, kPermanentShown));
      CHECK((packed == 0) == (low == 0 && high == 0));  // no carrier without a purchase
    }
  CHECK_EQ(PermanentPack(-1, 1), 2048);
  PermanentLedger l;
  for (int c = 0; c < kPermanentCarriers; ++c) CHECK_EQ(PermanentCarried(l, 0, c), 0);
  l.Add(0, 0, 4);     // Life
  l.Add(0, 3, 5000);  // Power
  l.Add(0, 5, 1);     // Hunger
  CHECK_EQ(PermanentCarried(l, 0, 0), 4);
  CHECK_EQ(PermanentCarried(l, 0, 1), 2047 * 2048);
  CHECK_EQ(PermanentCarried(l, 0, 2), 2048);
  CHECK_EQ(PermanentCarried(l, 1, 1), 0);
  CHECK_EQ(l.Total(0), 5005);  // the icon's count and the stats know the whole number
}

GMS_TEST(PermanentStacksChunkText) {
  const std::string c = PermanentStacksChunk(0x8004ABCD, {{"modifier_Permanent_mod_tm_x", 3}, {"modifier_Permanent_WillPower_mod_tm_x", 8192}});
  CHECK(c.find("nUtil.ToGUID('0x8004ABCD')") != std::string::npos);
  CHECK(c.find("s('modifier_Permanent_mod_tm_x', 3) s('modifier_Permanent_WillPower_mod_tm_x', 8192)") != std::string::npos);
}

// The client's shop with both consumable slots full sends the purchase as a consume (type 4) from slot 11, "no slot"; the
// bytes are a real client's. The strict check lets it through for the six entries of a game that has them and for
// nothing else.
GMS_TEST(PermanentConsumeFromNoSlot) {
  namespace ck = gms::check;
  const std::vector<std::uint8_t> bought = {0x04, 0xd8, 0x8a, 0x08, 0x0a, 0x0b, 0, 0, 0, 0, 0xff};
  const std::uint32_t entry = 0x0A088AD8, potion = gms::AssetIdOf("Consumable_Health_Potion.Item"), other = 0x0A088AD9;
  const auto verdict = [](std::vector<std::uint8_t> b) {
    return ck::CheckFormat(gms::kGmsItemTransaction, b.data(), b.size(), ck::Bounds()).verdict;
  };
  const auto with = [&bought](std::size_t at, std::uint8_t v) {
    auto b = bought;
    b[at] = v;
    return b;
  };
  ck::SetLevelShopItems({entry, potion, other});
  CHECK(verdict(bought) == ck::Verdict::kInvalid);  // a game without the member
  ck::SetSlotlessItems({entry});
  CHECK(ck::IsSlotlessItem(entry) && !ck::IsSlotlessItem(other) && !ck::IsSlotlessItem(0));
  CHECK(verdict(bought) == ck::Verdict::kOk);
  CHECK(verdict(with(1, 0xd9)) == ck::Verdict::kInvalid);  // another shop item
  for (std::uint8_t slot : {std::uint8_t{12}, std::uint8_t{0xff}}) CHECK(verdict(with(5, slot)) == ck::Verdict::kInvalid);
  CHECK(verdict(with(5, 9)) == ck::Verdict::kOk);
  for (std::uint8_t type : {std::uint8_t{2}, std::uint8_t{3}}) CHECK(verdict(with(0, type)) == ck::Verdict::kInvalid);
  CHECK(verdict(with(0, 1)) == ck::Verdict::kOk);  // the purchase as before
  ck::SetLevelShopItems({potion});
  CHECK(verdict(bought) == ck::Verdict::kInvalid);  // and only while the shop has it
  ck::SetSlotlessItems({});
  ck::SetLevelShopItems({});
}

// The scoreboard's number (powerboard.h) follows the purchases: the seat's level rises by what they cost, nobody else's,
// and the client reads that level back.
GMS_TEST(PermanentRaisesTheBoard) {
  namespace pb = powerboard;
  PermanentLedger l;
  const int itemsVim = 18000, perLevel = 240;
  const auto board = [&](int seat) {
    pb::Seat seats[pb::kSeats], back[pb::kSeats];
    for (int i = 0; i < pb::kSeats; ++i) seats[i] = {i < 5 ? 1 : 2, PowerLevel(itemsVim + l.Vim(i, kPrice), perLevel)};
    int own = 0;
    CHECK(pb::Decode(pb::Encode(seats, 2), &own, back));
    return back[seat].level;
  };
  CHECK_EQ(board(0), 75);
  for (int n = 1; n <= 12; ++n) {
    l.Add(0, n % kPermanentEntries, 1);
    CHECK_EQ(board(0), 75 + n * kPrice / perLevel);
    CHECK_EQ(board(1), 75);
  }
  l.Add(0, 3, 100000);  // the board shows 999 at most; the ledger goes on
  CHECK_EQ(board(0), pb::kMaxLevel);
}

// The three displays on one creature: no script is another's, only the board's and the role tooltip's are the owner's
// alone, the strict check's slot rule knows none of them, and the log's line names each part.
GMS_TEST(PermanentBesideTheOtherDisplays) {
  namespace pb = powerboard;
  namespace rv = gms::stats::rolevim;
  std::vector<std::uint32_t> mine, theirs;
  mine.push_back(gms::AssetIdOf(PermanentTotalScript("tm_x")));
  for (int c = 0; c < kPermanentCarriers; ++c) mine.push_back(gms::AssetIdOf(PermanentCarrierScript(c, "tm_x")));
  theirs.insert(theirs.end(), rv::kSlotGuids, rv::kSlotGuids + rv::kSlots);
  theirs.insert(theirs.end(), pb::kSlotGuids, pb::kSlotGuids + pb::kSlots);
  CHECK_EQ(mine.size() + theirs.size(), static_cast<std::size_t>(14));
  gms::OwnerOnlyModifiers only;
  only.Set(theirs);
  std::vector<std::uint32_t> entries;
  for (int e = 0; e < kPermanentEntries; ++e) entries.push_back(gms::AssetIdOf(PermanentItemName(e, "tm_x")));
  gms::check::SetSlotlessItems(entries);
  for (std::uint32_t g : mine) CHECK(!only.IsOwnerOnly(g) && !gms::check::IsSlotlessItem(g));
  for (std::uint32_t g : theirs) CHECK(only.IsOwnerOnly(g) && !gms::check::IsSlotlessItem(g));
  for (std::uint32_t g : entries) CHECK(!only.IsOwnerOnly(g) && gms::check::IsSlotlessItem(g));
  gms::check::SetSlotlessItems({});

  // a creature's full state (8F) with all of them: the owner gets it whole, everybody else these four records
  const auto state = [](const std::vector<std::uint32_t>& guids) {
    gms::Bytes m{0x8F, 1, 2, 3, 4};
    std::uint32_t instance = 100;
    for (std::uint32_t g : guids) {
      gms::ModifierRecord r;
      r.carrier = r.caster = 0x04030201u;
      r.ability = g;
      r.instance = g ^ instance;
      r.stacks = 7;
      const gms::Bytes b = gms::BuildModifierRecord(r);
      m.insert(m.end(), b.begin(), b.end());
    }
    return m;
  };
  std::vector<std::uint32_t> mixed;
  for (std::size_t i = 0; i < theirs.size(); ++i) {
    mixed.push_back(theirs[i]);
    if (i < mine.size()) mixed.push_back(mine[i]);
  }
  std::vector<gms::RecordsView> views;
  CHECK(only.Split(state(mixed), 5, 0x3FF, 1u << 4, false, &views));
  CHECK_EQ(views.size(), static_cast<std::size_t>(2));
  for (const gms::RecordsView& v : views) {
    if (v.players == (1u << 4))
      CHECK(v.msg == state(mixed));
    else
      CHECK(v.players == (0x3FF & ~(1u << 4)) && v.msg == state(mine));
  }
  views.clear();
  CHECK(!only.Split(state(mine), 5, 0x3FF, 1u << 4, false, &views));  // these four alone: everybody as it is

  ModifierLoad load;
  for (int c = 0; c < kPermanentCarriers; ++c) load.Add(PermanentCarrierScript(c, "tm_x").c_str(), true);
  load.Add(PermanentTotalScript("tm_x").c_str(), true);
  for (const char* n : pb::kSlotScripts) load.Add(n, false);
  for (const char* n : rv::kSlotScripts) load.Add(n, false);
  load.Add("modifier_Role_Gladiator", false);
  load.Add(nullptr, false);
  CHECK_EQ(ModifierLoadText(0, false, load, 300.4),
           std::string("human 0: 16 (permanent stats 4, power levels 6, role tooltip 4) at 300 s"));
  CHECK_EQ(ModifierLoadText(7, true, ModifierLoad(), 0),
           std::string("bot 7: 0 (permanent stats 0, power levels 0, role tooltip 0) at 0 s"));
}

// A game without a mod, a mod without an economy and one without the two members have neither: the host's two switches
// (the price and the vim of a level) stay 0.
GMS_TEST(PermanentAndBoardOffWithoutTheirMembers) {
  const Economy none;
  CHECK(none.permanentPrice == 0 && none.vimPerLevel == 0);
  CHECK_EQ(PowerLevel(30000, none.vimPerLevel), 0);
  PermanentLedger l;
  CHECK_EQ(l.Vim(0, none.permanentPrice), 0);
  CHECK(!gms::check::IsSlotlessItem(gms::AssetIdOf(PermanentItemName(3, "tm_x"))));
}
