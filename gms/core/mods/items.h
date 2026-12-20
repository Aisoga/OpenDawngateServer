// A mod's items block on the host: every stat item (Basic, Advanced, Legendary) has a variant beside it, linked to the
// other variants only (modc's items_build.go). The host plays the variants and, wherever it keeps or names an item for
// somebody (the match's statistics, the recording, the item pools), says the game's item: KeyMap::Base. The bots' builds
// go the other way, KeyMap::Variant.
#pragma once

#include <algorithm>
#include <cstddef>
#include <cstdint>
#include <functional>
#include <string>
#include <string_view>
#include <vector>

#include "core/mods/mods.h"
#include "core/rules/items.h"
#include "core/rules/shop.h"

namespace gms::mods {

struct ItemPairs {
  unsigned found = 0;                // the pairs added to the map
  unsigned expected = 0;             // the game's stat items (88)
  std::vector<std::string> missing;  // the variants `exists` doesn't know ("Basic_Power_mod_<id>.Item")
};

// Adds the variant -> item pair of every stat item whose variant `exists` (an asset of this id is loaded or loadable).
inline ItemPairs PairItems(KeyMap* keys, std::string_view id, const std::function<bool(std::uint32_t)>& exists) {
  ItemPairs out;
  std::size_t n = 0;
  const rules::ItemRow* rows = rules::ItemTable(&n);
  for (std::size_t i = 0; i < n; ++i) {
    if (!rules::IsStatKind(rows[i].kind)) continue;
    ++out.expected;
    const std::string variant = VariantName(rows[i].name, id) + ".Item";
    if (exists(KeyOf(variant)) && keys->AddVariant(variant, id)) {
      ++out.found;
    } else {
      out.missing.push_back(variant);
    }
  }
  return out;
}

// What the level's start finds: why a game with createGame's mod.items (`items`) can't be played on this copy, "" when
// it can (then keys holds all 88 pairs) or when the mod has none. Fail closed: a shop that is only partly the mod's
// would sell, or let a bot buy, the game's items at the game's prices, so the caller refuses the game.
//   set     the name of the level's ItemSet, "" when the level has none or it doesn't resolve
//   shop    the asset ids of the set's items (empty: the set has no data)
//   exists  an asset of this id is there, loaded from its file
//   permanent  createGame's mod sells permanent stats, for which the mod has a shop set without an items block too (the
//              set's entries are CheckPermanent's, core/mods/permanent.h); then that set holds none of the 88
inline std::string CheckItems(KeyMap* keys, std::string_view id, bool items, const std::string& set,
                              const std::vector<std::uint32_t>& shop, const std::function<bool(std::uint32_t)>& exists,
                              ItemPairs* pairs, bool permanent = false) {
  const bool variant = BaseName(set, id) != set;
  if (!items) {
    if (!variant) return std::string();
    if (!permanent) return "the level's shop set " + set + " is the mod's, but the server named no items";
    KeyMap none;
    const ItemPairs own = PairItems(&none, id, [&](std::uint32_t v) { return std::find(shop.begin(), shop.end(), v) != shop.end(); });
    if (!own.found) return std::string();
    return "the level's shop set " + set + " has " + std::to_string(own.found) + " of the mod's items, but the server named none";
  }
  if (!variant) return "the level's shop set is " + (set.empty() ? std::string("missing") : set + ", not the mod's");
  if (shop.empty()) return "the level's shop set " + set + " has no items";
  *pairs = PairItems(keys, id, [&](std::uint32_t v) {
    return std::find(shop.begin(), shop.end(), v) != shop.end() && exists(v);
  });
  if (pairs->missing.empty()) return std::string();
  std::string out = std::to_string(pairs->missing.size()) + " of its " + std::to_string(pairs->expected) +
                    " items missing: ";
  constexpr std::size_t kNamed = 5;  // the log has them all
  for (std::size_t i = 0; i < pairs->missing.size() && i < kNamed; ++i)
    out += (i ? ", " : "") + pairs->missing[i];
  return out + (pairs->missing.size() > kNamed ? ", ..." : "");
}

// The asset a bot buys for an item of its build (`items`: the game's mod has an items block): the item's variant; a
// consumable, a spell and a variant themselves; 0 = nothing, for a stat item without a pair or an item nobody knows.
inline std::uint32_t ShopKey(const KeyMap& keys, bool items, std::uint32_t id) {
  if (!items || !id) return id;
  const std::uint32_t v = keys.Variant(id);
  if (v != id || keys.Base(id) != id) return v;
  const rules::ItemKind kind = rules::KindOf(id);
  return kind == rules::ItemKind::kConsumable || kind == rules::ItemKind::kSpell ? id : 0;
}

}  // namespace gms::mods
