// Is the copy's build of a mod there? A listed record whose file didn't load still resolves to an asset with data: the
// game gives it a blank default object (engine/game.h asset::kStatus). So the host goes by the load status of the
// mod's records and by the game's table of registered scripts, and refuses the game when one is missing: a shaper without
// its numbers or its abilities is never played. gms/engine/mods.cpp reads the engine, this judges. What is checked:
//   - every listed record with the mod's suffix (a Noun, its ghost, a PlayerClass, a ClassAttributes, a variant Level
//     and its tunings, an item, ...), and that the manifest's variant Nouns are listed;
//   - the records of the maps the mod brings along, which keep the map's own names (CheckedMaps, MapRecordsOf);
//   - the scripts a variant PlayerClass starts in its base's place.
// What isn't, so it passes unnoticed: a record with the suffix that isn't listed at all, unless it is a manifest Noun; a
// map's optional record that isn't listed; a map the manifest gives no variant ("- - -"), unless it is the one played;
// a script only another script names; what isn't a record (effects, textures, models, sounds, texts).
#pragma once

#include <cstddef>
#include <cstdint>
#include <string>
#include <string_view>
#include <unordered_set>
#include <vector>

#include "core/mods/mods.h"

namespace gms::mods {

// A record of the copy's asset catalog: its name with its type ("alpha_mod_<id>.Noun"), and whether its own file loaded.
struct CatalogRecord {
  std::string name;
  bool loaded = false;
};
// A script a variant PlayerClass starts in its base's place, and whether the game has it registered.
struct ScriptUse {
  std::string owner;  // "PC_Alpha_mod_<id>.PlayerClass"
  std::uint32_t key = 0;
  bool registered = false;
};
// A record of a map the mod brings along: only some maps have an optional one.
struct MapRecord {
  std::string name;
  bool optional = false, listed = false, loaded = false;
};
struct RecordCheck {
  unsigned records = 0, nouns = 0, scripts = 0, maps = 0;  // what was asked for (maps: the maps' listed records)
  std::vector<std::string> missing;                        // all of it, for the log
};

// `name` is a record of the mod's build.
inline bool IsRecordOf(std::string_view name, std::string_view id) { return BaseName(name, id) != name; }

// The maps of the manifest whose own records are checked: the mod's own, whose line has the scope "mod" like the two
// shipped maps' lines, and the level being played when its line names no variant (it can't be told from a folder map's).
inline std::vector<std::string> CheckedMaps(const Installed& mod, std::string_view playedLevel) {
  std::vector<std::string> out;
  for (const LevelLine& l : mod.levels) {
    if (SameName(l.base, "SM_Map_v5") || SameName(l.base, "MM_Map_v3")) continue;
    if (l.variant.empty() ? SameName(l.base, StripType(playedLevel)) : l.scope == "mod") out.push_back(l.base);
  }
  return out;
}

// The records the map compiler makes of a map (server/internal/setup/mapc MapAssetNames; its TestHostMapRecords compares).
inline std::vector<MapRecord> MapRecordsOf(const std::string& map) {
  static const char* const kAlways[] = {
      ".Level", "_environment.Markerset", "_lights.Markerset", "_generated_grass.Markerset", "_design.Markerset",
      "_followers.Markerset", "_minion_blue.Markerset", "_minion_red.Markerset", "_titans.Markerset",
      "_towers.Markerset", "_nubs.Markerset", "_cameraMortal.Markerset", "_cameraSpirit.Markerset", "_terrain.Noun"};
  static const char* const kOptional[] = {"_props.Markerset", ".LevelGameplayTuning", ".RewardsTuning", ".LevelUpTuning"};
  std::vector<MapRecord> out;
  for (const char* s : kAlways) out.push_back({map + s, false});
  for (const char* s : kOptional) out.push_back({map + s, true});
  return out;
}

// The refusal of a mod's start check: from Arm on it stands, for every mod, until the check has answered; so a check that
// itself fails (an exception in the engine) refuses the game too.
struct StartCheck {
  std::string why;  // "" = the mod can be played
  void Arm(const std::string& id) { why = "mod " + id + ": its build can't be played: the check failed"; }
  void Answer(bool ok, const std::string& reason) {
    if (ok) why.clear();
    else if (!reason.empty()) why = reason;
  }
};

// Why the mod can't be played on this copy, "" when it can.
//   mod      the manifest's block: every variant Noun it lists must be in the catalog
//   records  the catalog's records of the mod (IsRecordOf); others are ignored
//   maps     the records of the maps CheckedMaps names
//   scripts  the keys of the variant PlayerClasses that differ from their bases'
inline std::string CheckRecords(const Installed& mod, const std::vector<CatalogRecord>& records,
                                const std::vector<MapRecord>& maps, const std::vector<ScriptUse>& scripts,
                                RecordCheck* out) {
  *out = RecordCheck();
  std::unordered_set<std::uint32_t> listed;
  for (const CatalogRecord& r : records) {
    if (!IsRecordOf(r.name, mod.id)) continue;
    ++out->records;
    listed.insert(KeyOf(r.name));
    if (!r.loaded) out->missing.push_back(r.name);
  }
  for (const NounLine& n : mod.nouns) {
    ++out->nouns;
    if (!listed.count(KeyOf(n.variant + ".Noun"))) out->missing.push_back(n.variant + ".Noun");
  }
  for (const MapRecord& r : maps) {
    if (r.listed) ++out->maps;
    if (r.listed ? !r.loaded : !r.optional) out->missing.push_back(r.name);
  }
  const std::size_t badRecords = out->missing.size();
  for (const ScriptUse& s : scripts) {
    ++out->scripts;
    if (s.registered) continue;
    static const char* kHex = "0123456789abcdef";
    std::string key = "0x";
    for (int shift = 28; shift >= 0; shift -= 4) key += kHex[(s.key >> shift) & 15];
    out->missing.push_back("the script " + key + " of " + s.owner);
  }
  if (out->missing.empty()) return std::string();
  std::string why;
  if (badRecords) why = std::to_string(badRecords) + " of its records not loaded";
  if (out->missing.size() > badRecords)
    why += (why.empty() ? "" : ", ") + std::to_string(out->missing.size() - badRecords) + " of its scripts not loaded";
  why += ": ";
  constexpr std::size_t kNamed = 5;  // the log has them all
  for (std::size_t i = 0; i < out->missing.size() && i < kNamed; ++i) why += (i ? ", " : "") + out->missing[i];
  return why + (out->missing.size() > kNamed ? ", ..." : "");
}

}  // namespace gms::mods
