// MOD5b: the match host plays createGame's mod (the mods notes' *The host plays a mod (MOD5b)*). The rules are
// engine-free in core/mods (mods.h, schedule.h; gms_tests Mods*); this module applies them in the host's process:
//   - Start (createGame, before the level loads): the copy's game\DG_Mods.txt must hold the mod at the version the
//     server asked for (else the create fails: a fatal reportGMSError, nothing is played); the variant Level replaces
//     createGame's level when mod.level names one;
//   - the Nouns: every shaper, human and bot, is deployed from the variant of the Noun chosen for it (MapNounId at the
//     HelloReq, MapPlayerNoun after a bot's creation, shaper select's picks and, last, right before
//     LabsPlayer_DeployCharacter); SKINFALL's table gets the variants' pairs;
//   - the levelling (AfterTick; maprules' start level per step): Q/W/E's start ranks at the deploy, the ultimate at its
//     levels by the game's own rank-up with one point granted first, each bot's next skillOrder entry kept rankable;
//   - OnLevelStarted: the outside references (scripts no PlayerClass starts that name a base script with a variant)
//     answered with the variant's (engine/lua/dgsim_mods.lua), and the script keys' base <-> variant map;
//   - CheckLevelItems: a mod is refused when the copy's build of it is seen to be broken: the shop of a mod with items or
//     permanent stats (and the items' base <-> variant map), its listed records not loaded, the scripts its
//     PlayerClasses start not registered (core/mods/records.h: exactly what is checked, and what isn't);
//   - BaseName / BaseKey: the base of a variant name or key for every by-name or by-key decision of the host.
// A game without a mod: Start leaves the module inactive (g_mod false) and every other entry point returns at its
// first line, giving its input back unchanged; no ini option is read.
#pragma once

#include <cstddef>
#include <cstdint>
#include <string>
#include <utility>
#include <vector>

namespace mods {

// The host's own exe holds the rankgate patch at both sites and both caves (core/mods CheckRankGate on this process's
// image); logged once. The hello names "rankgate" only then.
bool ExeHasRankGate();

// createGame arrived (C1b), before the level loads: without createGame.mod nothing happens and true. With one: checks
// the copy's manifest (the id at the version the server asked for; rankgate when the mod needs it; the levelling
// block), writes the variant Level into `level` ("<name>.Level", the host's level buffer) when mod.level names one,
// and arms the module. False with *why ("mod <id>: this host has version X, the server asked for Y", ...) when the
// host can't play it: the caller reports it as a fatal error and plays nothing.
bool Start(char* level, std::size_t size, std::string* why);
// A game with a mod is being played (Start armed the module).
bool Active();
// The mod's id ("" without one).
const std::string& Id();

// The variant of a chosen Noun asset id (the HelloReq's roster or [host] noun), or `id` (no mod, no variant, not
// found). `who` names the path in the log line.
std::uint32_t MapNounId(std::uint32_t id, unsigned index, const char* who);
// The server player's mpNounDef -> its variant, written in place (no mod: nothing). The server simulator `sim`.
void MapPlayerNoun(void* sim, unsigned index, const char* who);

// SKINFALL: for a custom skin's pairs [asset, twin], the pairs of their variants (the variant skin Noun -> the
// variant default Noun, the variant ghost -> the default's variant ghost) the filter needs, since the host deploys the
// variant (no mod: none).
std::vector<std::pair<std::uint32_t, std::uint32_t>> VariantPairs(
    const std::vector<std::pair<std::uint32_t, std::uint32_t>>& pairs);

// The game's mod has an items block (createGame's mod.items): the shop holds its variants only.
bool HasItems();
// The mod has a shop of its own: an items block, permanent stats (permanent.h), or both.
bool HasOwnShop();
// The level is loaded, before anything of the match starts: a mod's items are all there (the level's shop set is the
// mod's and holds all 88 variants, each loaded from its file) and paired with the game's (BaseKey, VariantKey); so its permanent
// stats' entries and scripts (permanent::CheckLevel). createGame says which of the two the mod has. Then, of every mod:
// each listed record with the mod's suffix and each record of the mod's own maps is loaded from its file, every variant
// Noun of the manifest is listed and each script its PlayerClasses start in their bases' place is registered; scripts
// that only another script names aren't looked at (core/mods/records.h has the whole list). False with *why
// when not: the caller reports it as a fatal error and plays nothing, as with Start (no mod: true).
bool CheckLevelItems(void* sim, std::string* why);
// The asset id a bot buys for an item of its build (core/mods/items.h ShopKey): 0 = nothing. No mod: the id.
std::uint32_t ShopKey(std::uint32_t id);

// The level and its scripts are loaded (MatchLevelStarted, before the bots' Lua and the first tick): the outside
// references and the script keys (no mod: nothing).
void OnLevelStarted(void* sim);

// Every server tick after the commands' AfterTick (the server simulator bound): the ranks the host gives.
void AfterTick(void* sim);
// maprules' start level (one level per grant): before and after each grant, so each step applies the schedule.
void BeforeLevelStep(void* sim, unsigned index);
void AfterLevelStep(void* sim, unsigned index);

// The base of a variant name (any record or script name of the mod's build), or `name` (no mod: `name`).
std::string BaseName(const char* name);
// `name` is `base` or, in a game with a mod, its variant "<base>_mod_<id>" (for a caller under SEH: no allocation
// there).
bool NameIs(const char* name, const char* base);
// The base key of a variant key (a Noun, an ability or modifier script, an item), or `key` (no mod: `key`).
std::uint32_t BaseKey(std::uint32_t key);
// The variant key of a base key the mod has a variant of (a script the host requests itself, an item of a
// bot's build), or `key`.
std::uint32_t VariantKey(std::uint32_t key);

// "mod tm_ranks (version 756c324b...), level ..., nouns mapped 10, start ranks 30, R ranks by the game 40, ..."; false
// without a mod.
bool FormatStats(char* buf, std::size_t size);

}  // namespace mods
