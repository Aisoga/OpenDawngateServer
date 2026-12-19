// MOD5b: the engine-free part of the match host's mods (the mods notes' *The host plays a mod (MOD5b)*): the copy's
// manifest game\DG_Mods.txt (MOD2's grammar, as strict as modc.ParseManifest), the base <-> variant names of Levels
// and Nouns, the base names and keys every by-name or by-key decision of the host goes through, and the test of the
// host's own exe for the rankgate patch. The schedule (caps, start ranks, the ultimate, the bots' order) is
// schedule.h. Nothing here knows the engine; gms/engine/mods.cpp applies it.
#pragma once

#include <cstdint>
#include <functional>
#include <string>
#include <string_view>
#include <unordered_map>
#include <vector>

#include "core/mods/schedule.h"

namespace gms::mods {

// ---- the manifest (the mods notes' *The variant compiler (MOD2)*, "The manifest") ----------------------------------------

struct LevelLine {
  std::string base, variant;  // variant "" for "level <base> - - -"
  std::uint32_t levelId = 0;
  std::string scope;
};
struct NounLine {
  std::string base, variant, scope;
};
struct FileLine {
  std::string path, sha256;
};
struct Installed {
  std::string id, version, title;
  bool rankGate = false;
  std::vector<LevelLine> levels;
  std::vector<NounLine> nouns;
  std::vector<FileLine> files;
};

// Parses the manifest's bytes; false with *err ("line N: ...") for anything modc.ParseManifest refuses.
bool ParseManifest(std::string_view data, std::vector<Installed>* out, std::string* err);
// The installed mod with this id, or null.
const Installed* FindMod(const std::vector<Installed>& mods, std::string_view id);

// ---- names -------------------------------------------------------------------------------------------------------

// "<base>_mod_<id>" (modc.VariantName).
std::string VariantName(std::string_view base, std::string_view id);
// Case-insensitive equality of two ASCII names.
bool SameName(std::string_view a, std::string_view b);
// A record's name without its type: "alpha.Noun" -> "alpha".
std::string_view StripType(std::string_view name);

// The manifest's variant of a base Level or Noun (by name, case-insensitive, a ".Level"/".Noun" type ignored), "" when
// the mod has none; and back from a variant to its base ("" when the name is no variant Noun of the mod).
std::string LevelVariantOf(const Installed& mod, std::string_view base);
std::string NounVariantOf(const Installed& mod, std::string_view base);
std::string NounBaseOf(const Installed& mod, std::string_view variant);
// The variant record name for a Noun asset's name the host deploys or the skin filter shows: a base Noun's variant
// ("alpha.Noun" -> "alpha_mod_<id>"), a ghost's ("<b>_DollGhost.Noun" -> "<b>_mod_<id>_DollGhost", MOD2 makes one per
// variant Noun), "" when the mod has none.
std::string DeployVariantOf(const Installed& mod, std::string_view name);

// The base name of any name the mod's build makes (a Noun, its ghost, a PlayerClass, a ClassAttributes, a Level, an
// ability or modifier script, a BotClass name read from a variant): "<b>_mod_<id>" -> "<b>",
// "<b>_mod_<id>_DollGhost" -> "<b>_DollGhost", either with a ".<type>" kept; any other name unchanged. Case-insensitive
// in the suffix, the base's own spelling kept. id "" = no mod: the name unchanged.
std::string BaseName(std::string_view name, std::string_view id);
// `name` is exactly `base`, or (id not "") its variant "<base>_mod_<id>" (the suffix case-insensitive).
bool NameIs(std::string_view name, std::string_view base, std::string_view id);

// ---- keys --------------------------------------------------------------------------------------------------------

// FNV-1 of the lower-cased name (gms::AssetIdOf, nUtil.SPID, a script's package key, modc.ScriptKey).
std::uint32_t KeyOf(std::string_view name);

// The variant key -> base key map of one mod: built from the variant names the host finds (the manifest's Nouns,
// the Lua state's script globals named "*_mod_<id>"). Empty = no mod: Base and Variant give their input back.
class KeyMap {
 public:
  // Adds the pair for a variant name (its base by BaseName); false when the name is no variant of `id`.
  bool AddVariant(std::string_view variantName, std::string_view id);
  // The base key of a variant key, else the key itself.
  std::uint32_t Base(std::uint32_t key) const;
  // The variant key of a base key, else the key itself.
  std::uint32_t Variant(std::uint32_t key) const;
  bool Empty() const { return toBase_.empty(); }
  std::size_t Size() const { return toBase_.size(); }

 private:
  std::unordered_map<std::uint32_t, std::uint32_t> toBase_, toVariant_;
};

// ---- createGame's strings and the one-match rule (MODFIX2 R3, R4) -------------------------------------------------------

// A string from createGame for a log line or a refusal's text: s itself up to n bytes, else its first n and "...".
// The server's fields are unbounded on the wire (a line holds up to 1 MiB); a refusal's text stays short.
std::string Clip(std::string_view s, std::size_t n);

// "<variant>.Level" when it fits a level buffer of `size` bytes with its NUL, else "" (createGame's level buffer
// holds 95 characters: a longer name would be cut and load another level).
std::string VariantLevelName(std::string_view variant, std::size_t size);

// One match per host process (the mods notes' *The host plays a mod (MOD5b)*, "One match per process"): no piece of
// a mod's state (the engine's g_mod and the rest, the BotClass skillOrder entries written into the engine's memory,
// dgsim_mods.lua's changes to the Lua state) is ever reset, so mods::Start refuses every Start after the process's
// first, classic or mod. Begin("" for a classic game, else the mod's id) at Start's first line: "" for the first
// match, else the refusal's text.
class OneMatch {
 public:
  std::string Begin(std::string_view modId);
  unsigned Starts() const { return starts_; }

 private:
  unsigned starts_ = 0;
  std::string first_;  // the first match's mod id (clipped), "" for a classic one
};

// ---- the host's exe: the rankgate patch (the mods notes' *The rank rule's patch in the release (MOD5a)*, R4) -------------

// read(address, out, n) copies n bytes of the host's own image at a virtual address; false where it can't (not
// mapped). The host names "rankgate" in its hello only when this says kPatched.
using ReadImage = std::function<bool(std::uint32_t address, std::uint8_t* out, std::size_t n)>;
enum class RankGate { kShipped, kPatched, kNeither };
RankGate CheckRankGate(const ReadImage& read);
const char* RankGateName(RankGate g);

}  // namespace gms::mods
