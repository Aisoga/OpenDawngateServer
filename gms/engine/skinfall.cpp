// SKINFALL2: the match host's side of the skin fallback filter; see skinfall.h.
#include "skinfall.h"

#include <windows.h>

#include <chrono>
#include <cstdio>
#include <cstring>
#include <string>
#include <vector>

#include "core/session/shaper_select.h"
#include "game.h"
#include "host/control.h"
#include "host/host.h"
#include "log.h"
#include "mods.h"

using namespace game;
namespace sf = gms::skinfall;

namespace skinfallhost {
namespace {

sf::SkinFallback g_filter;
bool g_layoutsOk = false;
std::vector<std::uint32_t> g_failedAssets;

std::string Join(const std::vector<std::string>& v) {
  if (v.empty()) return "none";
  std::string s;
  for (const std::string& x : v) s += (s.empty() ? "" : ", ") + x;
  return s;
}

bool SehCodeMatches(std::uintptr_t va, const unsigned char* bytes, std::size_t n) {
  __try {
    return std::memcmp(reinterpret_cast<const void*>(va), bytes, n) == 0;
  } __except (EXCEPTION_EXECUTE_HANDLER) {
    return false;
  }
}

std::uint32_t U32(const unsigned char* p) {
  std::uint32_t v;
  std::memcpy(&v, p, 4);
  return v;
}

// The registry's view of one type: each member's wire bytes (asset members: the catalog's asset size per element) and
// whether it is an asset. False if the type isn't registered or reading it faults.
bool SehReadType(std::uint32_t hash, std::vector<unsigned>* widths, std::vector<bool>* isAsset) {
  __try {
    void* t = FindType(hash);
    if (!t) return false;
    const unsigned char* records = Field<unsigned char*>(t, 8);
    const int n = Field<int>(t, 0xC);
    if (!records || n <= 0 || n > 128) return false;
    const unsigned assetSize = *At<const std::uint32_t*>(kAssetMemberSize);
    for (int i = 0; i < n; ++i) {
      const unsigned char* rec = records + 0x60 * i;
      const bool asset = U32(rec + 4) == kAssetTypeHash;
      widths->push_back((asset ? assetSize : U32(rec + 8)) * U32(rec + 0x18));
      isAsset->push_back(asset);
    }
    return true;
  } __except (EXCEPTION_EXECUTE_HANDLER) {
    return false;
  }
}

void* SehFindAsset(std::uint32_t id) {
  __try {
    return FindAssetById(id);
  } __except (EXCEPTION_EXECUTE_HANDLER) {
    return nullptr;
  }
}

std::string Hex8(std::uint32_t v) {
  char b[16];
  std::snprintf(b, sizeof b, "0x%08X", v);
  return b;
}

}  // namespace

sf::SkinFallback& Instance() { return g_filter; }

void Start() {
  const int option = HostOptionInt("skin_fallback", 1);
  g_filter.SetEnabled(option != 0);
  std::vector<sf::Skin> table;
  if (hostctl::Active() && hostctl::HasGame())
    for (const auto& s : hostctl::Game().skinFallback) {
      sf::Skin k;
      k.name = s.name;
      for (const auto& p : s.pairs) k.pairs.push_back(sf::Pair{p.first, p.second});
      // MOD5b: the host deploys the variants of the Nouns in a game with a mod, so their pairs too (no mod: none)
      for (const auto& p : mods::VariantPairs(s.pairs)) k.pairs.push_back(sf::Pair{p.first, p.second});
      table.push_back(std::move(k));
    }
  g_filter.SetTable(table);
  size_t pairs = 0;
  std::string names;
  for (const sf::Skin& s : table) {
    pairs += s.pairs.size();
    names += (names.empty() ? "" : ", ") + s.name + " (" + std::to_string(s.pairs.size()) + ")";
  }
  if (table.empty()) {
    Log("skin fallback: no table in createGame (a server from before SKINFALL, or no custom skin offered): every "
        "message passes unchanged");
    return;
  }
  Log("skin fallback: [host] skin_fallback %d%s; the game's table: %zu skin(s), %zu pair(s): %s", option,
      option ? "" : " (a test aid: every message passes unchanged)", table.size(), pairs, names.c_str());
  // the member tables against the client's registry
  const auto t0 = std::chrono::steady_clock::now();
  g_layoutsOk = SehCodeMatches(0x008B49B0, kFindTypeBytes, sizeof kFindTypeBytes);
  std::string why = g_layoutsOk ? std::string() : "ReflectionRegistry_FindType has other bytes";
  for (int i = 0; g_layoutsOk && i < sf::kLayouts; ++i) {
    const sf::Layout& l = sf::LayoutOf(static_cast<sf::LayoutId>(i));
    std::vector<unsigned> widths;
    std::vector<bool> isAsset;
    if (!SehReadType(l.hash, &widths, &isAsset)) {
      why = std::string(l.name) + " (" + Hex8(l.hash) + ") not in the registry";
      g_layoutsOk = false;
      break;
    }
    why = sf::CheckLayout(l, widths, isAsset);
    g_layoutsOk = why.empty();
    if (g_layoutsOk)
      Log("skin fallback: type %s (%s): %zu members, as the filter's table", l.name, Hex8(l.hash).c_str(),
          widths.size());
  }
  if (!g_layoutsOk) {
    Log("skin fallback: the member tables don't match the client's registry (%s): every custom skin of the table "
        "leaves every list",
        why.c_str());
    for (const sf::Skin& s : table) g_filter.MarkFailed(s.name, "the member tables don't match the registry");
  }
  // every pair through FindAssetById
  for (const sf::Skin& s : table)
    for (const sf::Pair& p : s.pairs) {
      const bool asset = p.asset && SehFindAsset(p.asset) != nullptr;
      const bool twin = p.twin && SehFindAsset(p.twin) != nullptr;
      if (!asset || !twin)
        g_filter.MarkFailed(s.name, std::string("FindAssetById: ") + (asset ? "" : "no asset " + Hex8(p.asset)) +
                                        (!asset && !twin ? ", " : "") + (twin ? "" : "no twin " + Hex8(p.twin)));
    }
  const double ms = std::chrono::duration<double, std::milli>(std::chrono::steady_clock::now() - t0).count();
  for (const auto& kv : g_filter.Failed())
    Log("skin fallback: %s fails the start check (%s): it leaves every list", kv.first.c_str(), kv.second.c_str());
  g_failedAssets = g_filter.FailedAssets();
  Log("skin fallback: start check in %.2f ms: %zu of %zu skin(s) pass", ms, table.size() - g_filter.Failed().size(),
      table.size());
}

void OnVerdict(std::uint64_t conn, const std::string& addr, std::int64_t user, bool ok,
               const std::vector<std::string>& skins) {
  if (!ok) return;
  g_filter.SetHeld(conn, skins);
  if (g_filter.Table().empty()) return;
  const std::vector<std::string> held = g_filter.HeldNames(conn), lacking = g_filter.LackingNames(conn);
  Log("skin fallback: connection %s (user %lld) holds %s; shown the default for %s", addr.c_str(),
      static_cast<long long>(user), Join(held).c_str(), Join(lacking).c_str());
}

void OnConnected(std::uint64_t conn) { g_filter.Forget(conn); }
void OnDisconnected(std::uint64_t conn) { g_filter.Forget(conn); }

int StripFailed(gms::ShaperContent* content, int index) {
  const int n = sf::RemoveSkins(g_failedAssets, content);
  if (n) Log("skin fallback: player %d: %d entry(ies) of failed skins taken out of its lists", index, n);
  return n;
}

const gms::Bytes& Filter(std::uint64_t conn, const gms::Bytes& msg, gms::Bytes* scratch) {
  return g_filter.Filter(conn, msg, scratch);
}

bool FormatStats(char* buf, std::size_t size) {
  const sf::Stats w = g_filter.TakeWindow();
  if (!w.Any()) return false;
  const sf::Stats& t = g_filter.Totals();
  std::snprintf(buf, size, "%s; totals: tripwire %llu, faults %llu, scanned %llu", w.Describe().c_str(),
                static_cast<unsigned long long>(t.tripwire), static_cast<unsigned long long>(t.faults),
                static_cast<unsigned long long>(t.scanned));
  return true;
}

}  // namespace skinfallhost
