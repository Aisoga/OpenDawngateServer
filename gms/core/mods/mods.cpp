// MOD5b: the match host's mods, engine-free (mods.h).
#include "core/mods/mods.h"

#include <cstdio>
#include <cstring>

namespace gms::mods {
namespace {

char Lower(char c) { return (c >= 'A' && c <= 'Z') ? static_cast<char>(c - 'A' + 'a') : c; }

bool IsId(std::string_view s) {  // [a-z0-9_]{2,24}
  if (s.size() < 2 || s.size() > 24) return false;
  for (char c : s)
    if (!((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_')) return false;
  return true;
}

bool IsSum(std::string_view s) {  // [0-9a-f]{64}
  if (s.size() != 64) return false;
  for (char c : s)
    if (!((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f'))) return false;
  return true;
}

bool IsRecord(std::string_view s) {  // [A-Za-z0-9_]{1,120}
  if (s.empty() || s.size() > 120) return false;
  for (char c : s)
    if (!((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_')) return false;
  return true;
}

bool IsDecimal(std::string_view s) {  // (0|[1-9][0-9]{0,9})
  if (s.empty() || s.size() > 10) return false;
  if (s[0] == '0') return s.size() == 1;
  for (char c : s)
    if (c < '0' || c > '9') return false;
  return true;
}

bool IsScope(std::string_view s) { return s == "mod" || IsSum(s); }

// game/Data/DG_Mod_<id>[-<part>].package with <id> = id
bool IsExtraPath(std::string_view s, std::string_view id) {
  constexpr std::string_view kPre = "game/Data/DG_Mod_", kExt = ".package";
  if (s.size() <= kPre.size() + kExt.size() || s.substr(0, kPre.size()) != kPre ||
      s.substr(s.size() - kExt.size()) != kExt)
    return false;
  std::string_view mid = s.substr(kPre.size(), s.size() - kPre.size() - kExt.size());
  const std::size_t dash = mid.find('-');
  std::string_view own = mid.substr(0, dash);
  if (!IsId(own) || own != id) return false;
  if (dash == std::string_view::npos) return true;
  std::string_view part = mid.substr(dash + 1);
  if (part.empty() || part.size() > 24) return false;
  for (char c : part)
    if (!((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_')) return false;
  return true;
}

// UTF-8 well-formed (no overlong forms, no surrogates, at most U+10FFFF), as Go's utf8.Valid.
bool ValidUtf8(std::string_view s) {
  std::size_t i = 0;
  while (i < s.size()) {
    const unsigned char c = static_cast<unsigned char>(s[i]);
    if (c < 0x80) {
      ++i;
      continue;
    }
    int n = 0;
    unsigned cp = 0, min = 0;
    if ((c & 0xE0) == 0xC0) n = 1, cp = c & 0x1F, min = 0x80;
    else if ((c & 0xF0) == 0xE0) n = 2, cp = c & 0x0F, min = 0x800;
    else if ((c & 0xF8) == 0xF0) n = 3, cp = c & 0x07, min = 0x10000;
    else return false;
    if (i + static_cast<std::size_t>(n) >= s.size()) return false;
    for (int k = 1; k <= n; ++k) {
      const unsigned char d = static_cast<unsigned char>(s[i + static_cast<std::size_t>(k)]);
      if ((d & 0xC0) != 0x80) return false;
      cp = (cp << 6) | (d & 0x3F);
    }
    if (cp < min || cp > 0x10FFFF || (cp >= 0xD800 && cp <= 0xDFFF)) return false;
    i += static_cast<std::size_t>(n) + 1;
  }
  return true;
}

std::size_t Runes(std::string_view s) {
  std::size_t n = 0;
  for (char c : s)
    if ((static_cast<unsigned char>(c) & 0xC0) != 0x80) ++n;
  return n;
}

std::vector<std::string_view> Split(std::string_view s, char sep) {
  std::vector<std::string_view> out;
  std::size_t pos = 0;
  for (;;) {
    const std::size_t e = s.find(sep, pos);
    if (e == std::string_view::npos) {
      out.push_back(s.substr(pos));
      return out;
    }
    out.push_back(s.substr(pos, e - pos));
    pos = e + 1;
  }
}

bool Fail(std::string* err, std::size_t line, const std::string& why) {
  if (err) *err = "the manifest's line " + std::to_string(line + 1) + ": " + why;
  return false;
}

// Ends with suffix, case-insensitive.
bool EndsWithNoCase(std::string_view s, std::string_view suffix) {
  if (s.size() < suffix.size()) return false;
  return SameName(s.substr(s.size() - suffix.size()), suffix);
}

}  // namespace

bool SameName(std::string_view a, std::string_view b) {
  if (a.size() != b.size()) return false;
  for (std::size_t i = 0; i < a.size(); ++i)
    if (Lower(a[i]) != Lower(b[i])) return false;
  return true;
}

std::string_view StripType(std::string_view name) {
  const std::size_t dot = name.find('.');
  return dot == std::string_view::npos ? name : name.substr(0, dot);
}

std::string VariantName(std::string_view base, std::string_view id) {
  std::string s(base);
  s += "_mod_";
  s += id;
  return s;
}

std::uint32_t KeyOf(std::string_view name) {
  std::uint32_t h = 0x811C9DC5u;
  for (char c : name) {
    h *= 16777619u;
    h ^= static_cast<unsigned char>(Lower(c));
  }
  return h;
}

bool ParseManifest(std::string_view data, std::vector<Installed>* out, std::string* err) {
  out->clear();
  if (data.empty() || data.back() != '\n') {
    if (err) *err = "the manifest doesn't end with a line end";
    return false;
  }
  if (!ValidUtf8(data)) {
    if (err) *err = "the manifest isn't UTF-8";
    return false;
  }
  const std::vector<std::string_view> lines = Split(data.substr(0, data.size() - 1), '\n');
  bool seenFormat = false, open = false;
  Installed cur;
  for (std::size_t i = 0; i < lines.size(); ++i) {
    const std::string_view ln = lines[i];
    for (char c : ln) {
      const unsigned char u = static_cast<unsigned char>(c);
      if (u < 0x20 || u == 0x7F) return Fail(err, i, "a control character");
    }
    if (!seenFormat) {
      if (!ln.empty() && ln[0] == '#') continue;
      if (ln != "format 1") return Fail(err, i, "\"" + std::string(ln) + "\" isn't \"format 1\"");
      seenFormat = true;
      continue;
    }
    const std::vector<std::string_view> f = Split(ln, ' ');
    if (f[0] == "mod") {
      if (open) return Fail(err, i, "a mod line before the last mod's end");
      if (f.size() < 5 || !IsId(f[1]) || !IsSum(f[2]) || (f[3] != "0" && f[3] != "1"))
        return Fail(err, i, "not \"mod <id> <version> <0|1> <title>\"");
      const std::size_t at = static_cast<std::size_t>(f[4].data() - ln.data());
      const std::string_view title = ln.substr(at);
      if (title.empty() || title.front() == ' ' || title.back() == ' ' || Runes(title) > 24)
        return Fail(err, i, "the title \"" + std::string(title) + "\"");
      if (!out->empty() && !(out->back().id < f[1]))
        return Fail(err, i, "the mod " + std::string(f[1]) + " isn't after " + out->back().id + " (id order, each once)");
      cur = Installed{};
      cur.id = std::string(f[1]);
      cur.version = std::string(f[2]);
      cur.rankGate = f[3] == "1";
      cur.title = std::string(title);
      open = true;
    } else if (!open) {
      return Fail(err, i, "\"" + std::string(ln) + "\" outside a mod block");
    } else if (f[0] == "level") {
      if (f.size() != 5 || !IsRecord(f[1])) return Fail(err, i, "not \"level <base> <variant> <levelId> <scope>\"");
      LevelLine l;
      l.base = std::string(f[1]);
      if (f[2] == "-") {
        if (f[3] != "-" || f[4] != "-") return Fail(err, i, "a level without a variant has \"- - -\"");
      } else {
        const std::string want = VariantName(f[1], cur.id);
        if (f[2] != want) return Fail(err, i, "the variant " + std::string(f[2]) + " isn't " + want);
        const std::uint32_t id = KeyOf(want + ".Level");
        if (!IsDecimal(f[3]) || std::strtoull(std::string(f[3]).c_str(), nullptr, 10) != id)
          return Fail(err, i, "the LevelId " + std::string(f[3]) + " isn't " + want + "'s (" + std::to_string(id) + ")");
        if (!IsScope(f[4])) return Fail(err, i, "the scope \"" + std::string(f[4]) + "\"");
        l.variant = want;
        l.levelId = id;
        l.scope = std::string(f[4]);
      }
      cur.levels.push_back(std::move(l));
    } else if (f[0] == "noun") {
      if (f.size() != 4 || !IsRecord(f[1]) || f[2] != VariantName(f[1], cur.id) || !IsScope(f[3]))
        return Fail(err, i, "not \"noun <base> <base>_mod_" + cur.id + " <scope>\"");
      cur.nouns.push_back(NounLine{std::string(f[1]), std::string(f[2]), std::string(f[3])});
    } else if (f[0] == "file") {
      if (f.size() != 3 || !IsExtraPath(f[1], cur.id) || !IsSum(f[2]))
        return Fail(err, i, "not \"file game/Data/DG_Mod_" + cur.id + "[-<part>].package <sha256>\"");
      cur.files.push_back(FileLine{std::string(f[1]), std::string(f[2])});
    } else if (ln == "end") {
      out->push_back(std::move(cur));
      cur = Installed{};
      open = false;
    } else {
      return Fail(err, i, "\"" + std::string(ln) + "\"");
    }
  }
  if (!seenFormat) {
    if (err) *err = "the manifest has no format line";
    return false;
  }
  if (open) {
    if (err) *err = "the manifest's mod " + cur.id + " has no end";
    return false;
  }
  return true;
}

const Installed* FindMod(const std::vector<Installed>& mods, std::string_view id) {
  for (const Installed& m : mods)
    if (m.id == id) return &m;
  return nullptr;
}

std::string LevelVariantOf(const Installed& mod, std::string_view base) {
  base = StripType(base);
  for (const LevelLine& l : mod.levels)
    if (SameName(l.base, base)) return l.variant;
  return std::string();
}

std::string NounVariantOf(const Installed& mod, std::string_view base) {
  base = StripType(base);
  for (const NounLine& n : mod.nouns)
    if (SameName(n.base, base)) return n.variant;
  return std::string();
}

std::string NounBaseOf(const Installed& mod, std::string_view variant) {
  variant = StripType(variant);
  for (const NounLine& n : mod.nouns)
    if (SameName(n.variant, variant)) return n.base;
  return std::string();
}

std::string DeployVariantOf(const Installed& mod, std::string_view name) {
  const std::string_view stem = StripType(name);
  std::string v = NounVariantOf(mod, stem);
  if (!v.empty()) return v;
  constexpr std::string_view kGhost = "_DollGhost";
  if (stem.size() > kGhost.size() && SameName(stem.substr(stem.size() - kGhost.size()), kGhost)) {
    v = NounVariantOf(mod, stem.substr(0, stem.size() - kGhost.size()));
    if (!v.empty()) return v + std::string(stem.substr(stem.size() - kGhost.size()));
  }
  return std::string();
}

std::string BaseName(std::string_view name, std::string_view id) {
  if (id.empty()) return std::string(name);
  const std::size_t dot = name.find('.');
  std::string_view stem = dot == std::string_view::npos ? name : name.substr(0, dot);
  const std::string_view type = dot == std::string_view::npos ? std::string_view() : name.substr(dot);
  const std::string suffix = "_mod_" + std::string(id);
  constexpr std::string_view kGhost = "_DollGhost";
  std::string out;
  if (EndsWithNoCase(stem, suffix) && stem.size() > suffix.size()) {
    out = std::string(stem.substr(0, stem.size() - suffix.size()));
  } else if (EndsWithNoCase(stem, suffix + std::string(kGhost)) && stem.size() > suffix.size() + kGhost.size()) {
    out = std::string(stem.substr(0, stem.size() - suffix.size() - kGhost.size()));
    out += stem.substr(stem.size() - kGhost.size());
  } else {
    return std::string(name);
  }
  out += type;
  return out;
}

bool NameIs(std::string_view name, std::string_view base, std::string_view id) {
  if (name.size() < base.size() || name.substr(0, base.size()) != base) return false;
  if (name.size() == base.size()) return true;
  return !id.empty() && SameName(name.substr(base.size()), "_mod_" + std::string(id));
}

bool KeyMap::AddVariant(std::string_view variantName, std::string_view id) {
  const std::string base = BaseName(variantName, id);
  if (base.size() == variantName.size()) return false;
  const std::uint32_t v = KeyOf(variantName), b = KeyOf(base);
  toBase_[v] = b;
  toVariant_[b] = v;
  return true;
}

std::uint32_t KeyMap::Base(std::uint32_t key) const {
  const auto it = toBase_.find(key);
  return it == toBase_.end() ? key : it->second;
}

std::uint32_t KeyMap::Variant(std::uint32_t key) const {
  const auto it = toVariant_.find(key);
  return it == toVariant_.end() ? key : it->second;
}

std::string Clip(std::string_view s, std::size_t n) {
  if (s.size() <= n) return std::string(s);
  return std::string(s.substr(0, n)) + "...";
}

std::string VariantLevelName(std::string_view variant, std::size_t size) {
  constexpr std::string_view kType = ".Level";
  if (variant.empty() || variant.size() + kType.size() + 1 > size) return std::string();
  return std::string(variant) + std::string(kType);
}

std::string OneMatch::Begin(std::string_view modId) {
  if (starts_++ == 0) {
    first_ = Clip(modId, 32);
    return std::string();
  }
  return "one match per host process: this process already started a " +
         (first_.empty() ? std::string("classic game") : "game with mod " + first_) + ", so this " +
         (modId.empty() ? std::string("classic game") : "game with mod " + Clip(modId, 32)) +
         " is refused and nothing is played";
}

// The bytes MOD5a's patchers write (exepatch/rankgate.go, patch_client.py rank_gate_patches(); pinned by both suites).
namespace {
struct Site {
  std::uint32_t at;
  std::uint8_t shipped[8], patched[8];
};
constexpr Site kSites[2] = {
    {0x0091378Fu, {0x33, 0xD2, 0x8D, 0x43, 0x01, 0xF7, 0x71, 0x10}, {0xE9, 0x2C, 0x18, 0x37, 0x01, 0x90, 0x90, 0x90}},
    {0x00913723u, {0x33, 0xD2, 0x8D, 0x43, 0xFF, 0xF7, 0x71, 0x14}, {0xE9, 0x58, 0x18, 0x37, 0x01, 0x90, 0x90, 0x90}},
};
constexpr std::uint32_t kCaveQwe = 0x01C84FC0u, kCaveR = 0x01C84F80u;
constexpr std::uint8_t kPieceQwe[21] = {0x0F, 0xB7, 0x41, 0x12, 0x8D, 0x44, 0x03, 0x01, 0x0F, 0xB7, 0x49,
                                        0x10, 0x31, 0xD2, 0xF7, 0xF1, 0xE9, 0xC2, 0xE7, 0xC8, 0xFE};
constexpr std::uint8_t kPieceR[46] = {0x0F, 0xB7, 0x41, 0x16, 0x85, 0xC0, 0x75, 0x0D, 0x33, 0xD2, 0x8D, 0x43,
                                      0xFF, 0xF7, 0x71, 0x14, 0xE9, 0x96, 0xE7, 0xC8, 0xFE, 0x8D, 0x44, 0x03,
                                      0xFF, 0x0F, 0xB7, 0x49, 0x14, 0x33, 0xD2, 0xF7, 0xF1, 0x03, 0xC7, 0x3B,
                                      0xF0, 0x72, 0x02, 0x8B, 0xF0, 0xE9, 0xFB, 0xE7, 0xC8, 0xFE};

bool Holds(const ReadImage& read, std::uint32_t at, const std::uint8_t* want, std::size_t n) {
  std::uint8_t buf[64];
  if (n > sizeof buf || !read(at, buf, n)) return false;
  return std::memcmp(buf, want, n) == 0;
}
}  // namespace

RankGate CheckRankGate(const ReadImage& read) {
  bool patched = true, shipped = true;
  for (const Site& s : kSites) {
    patched = patched && Holds(read, s.at, s.patched, sizeof s.patched);
    shipped = shipped && Holds(read, s.at, s.shipped, sizeof s.shipped);
  }
  if (patched && Holds(read, kCaveQwe, kPieceQwe, sizeof kPieceQwe) && Holds(read, kCaveR, kPieceR, sizeof kPieceR))
    return RankGate::kPatched;
  return shipped ? RankGate::kShipped : RankGate::kNeither;
}

const char* RankGateName(RankGate g) {
  switch (g) {
    case RankGate::kPatched: return "on";
    case RankGate::kShipped: return "as shipped";
    default: return "neither (one piece without the other)";
  }
}

}  // namespace gms::mods
