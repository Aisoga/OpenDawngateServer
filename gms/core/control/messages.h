// The control channel's messages (ADR-2 decision 6, roadmap C1; docs/HOST_CONTROL.md).
//
// One UTF-8 JSON object per line, its type in "t". These structs mirror server/internal/gmshost's
// (proto.go): same names, same fields, same order, so Encode writes the lines the Go side writes
// (docs/data/host_control_examples.jsonl pins both). Decode ignores unknown fields; a missing field
// keeps its default; a field of the wrong type is an error.
#pragma once

#include <cstddef>
#include <cstdint>
#include <map>
#include <optional>
#include <string>
#include <string_view>
#include <utility>
#include <variant>
#include <vector>

namespace dggms::control {

// MaxLine is the longest line either side accepts (bytes, without the newline). Go: gmshost.MaxLine. A custom game's
// startGame carries every player's collection (5 to 8 KB each with real content), so ten players need more than the
// 64 KiB of a host from before kFeatureLongLines (kLegacyMaxLine), which skipped such a line without a word; with every
// loadout of every shaper filled they come to about 3 MB (M45). dgserver sends a host without kFeatureShaperPages none
// over 1 MiB (gmshost.LongMaxLine), what such a host takes.
constexpr size_t kMaxLine = 4 * 1024 * 1024;
// The limit of a host without kFeatureLongLines (dgserver sends it no longer line) and of a server from before it.
constexpr size_t kLegacyMaxLine = 64 * 1024;

// host -> server: the first line. match and token come from DGGMS_MATCH and DGGMS_TOKEN.
struct Hello {
  int64_t match = 0;
  std::string token;
  int64_t pid = 0;
  std::string build;
  // RULES1: what the host understands beyond the messages every host reads (written only when not empty, Go's
  // omitempty); dgserver sends a field a host would ignore only to a host that names it here.
  std::vector<std::string> features;
};

// RULES1: the host feature for a custom game's rules (startGame's rules and fillTeams). Go: gmshost.FeatureRules.
inline constexpr const char* kFeatureRules = "rules";
// M30 (LIGHTNING1): the second set of rule options, which a host without it would misplay: the item pool "lightning"
// (an older host takes an unknown pool as "all items"), later the picks "army" and "clone". Go: gmshost.FeatureRules2;
// the server's rules catalog marks each such option as needing it.
inline constexpr const char* kFeatureRules2 = "rules2";

// MAPRULES4: a map's own victory rules and start level (createGame's mapRules). Go: gmshost.FeatureMapRules; dgserver
// strips the field for a host without it.
inline constexpr const char* kFeatureMapRules = "maprules";

// WINBIND-B: the Binding race (createGame's mapRules.bindings, finishGame's bindings and reason "bindings") and the
// lobby's win condition (startGame's victory). Go: gmshost.FeatureMapRules2; dgserver leaves bindings out for a host
// without it and refuses START for a lobby victory or a map's Binding race.
inline constexpr const char* kFeatureMapRules2 = "maprules2";

// CTLLINE: the host takes lines up to kMaxLine (dgserver sends a host without it none over kLegacyMaxLine). Go:
// gmshost.FeatureLongLines.
inline constexpr const char* kFeatureLongLines = "longlines";
// CTLLINE: the host confirms the start: once it has taken startGame, its reportGMSUpdate carries started, and one goes
// out at once (HostControl::Poll); dgserver ends a game whose start such a host doesn't confirm within 30 s. Go:
// gmshost.FeatureStartAck.
inline constexpr const char* kFeatureStartAck = "startack";
// SKINFALL2: the host shows a client that lacks a custom skin the shaper's default skin (createGame's skinFallback,
// helloVerdict's skins; gms/core/replication/skin_fallback.h). Go: gmshost.FeatureSkinFall; dgserver sends both
// fields only to a host that names it.
inline constexpr const char* kFeatureSkinFall = "skinfall";
// PAUSE1: the pause for custom and practice games (createGame's pause, the host's pauseEvent). Go:
// gmshost.FeaturePause; dgserver sends the settings only to a host that names it, and the host reports pauseEvent only
// when createGame carried them.
inline constexpr const char* kFeaturePause = "pause";
// MOD5b: the host plays createGame's mod (the control channel notes' *Mods on the match host (MOD4)*). Go:
// gmshost.FeatureMods; dgserver sends the field only to a host that names it.
inline constexpr const char* kFeatureMods = "mods";
// The host takes createGame's mod.economy (core/mods/economy.h). Go: gmshost.FeatureModEconomy; dgserver sends a mod
// with the block only to a host that names it.
inline constexpr const char* kFeatureModEconomy = "modeconomy";
// The host takes createGame's mod.items: it plays the mod's own items and refuses the game when its copy lacks any of
// them (core/mods/items.h). Go: gmshost.FeatureModItems; dgserver sends a mod with items only to a host that names it.
inline constexpr const char* kFeatureModItems = "moditems";
// The host plays the block's permanentStats (core/mods/permanent.h). Go: gmshost.FeatureModPermanent; dgserver sends a mod
// with that member only to a host that names it.
inline constexpr const char* kFeatureModPermanent = "modpermanent";
// M41: the host takes the block's xp.minions and xp.workers (the lane minions' and the well workers' experience
// factors; core/mods/economy_rules.h XpFactor). Go: gmshost.FeatureModXPKinds; dgserver sends a mod using xp.minions or
// xp.workers only to a host that names it.
inline constexpr const char* kFeatureModXpKinds = "modxpkinds";
// M45: the host lists each shaper's own perk pages with that shaper only (createGame's perkPages[].shaper), and takes
// lines up to kMaxLine. Go: gmshost.FeatureShaperPages; dgserver sends a host without it the shared pages only.
inline constexpr const char* kFeatureShaperPages = "shaperpages";
// MOD5b: the host's own exe has the rankgate patch (both sites and both caves; core/mods CheckRankGate). Not in
// HostFeatures(): host/control.cpp adds it only after the byte test. Go: gmshost.FeatureRankGate.
inline constexpr const char* kFeatureRankGate = "rankgate";

// The features this build's dgsim.dll names in its hello (host/control.cpp; "rankgate" is added there when the exe
// has the patch).
inline std::vector<std::string> HostFeatures() {
  return {kFeatureRules,     kFeatureRules2,   kFeatureMapRules, kFeatureMapRules2, kFeatureLongLines,
          kFeatureStartAck,  kFeatureSkinFall, kFeaturePause,    kFeatureMods,
          kFeatureModEconomy, kFeatureModItems, kFeatureModPermanent, kFeatureModXpKinds, kFeatureShaperPages};
}

// MAPRULES8's test aid ([host] features_off=<name>[,<name>...]): the features without the listed ones, so this build
// says hello as an older host would (features_off=maprules: a host from before MAPRULES4). Names are separated by
// commas, blanks around them ignored; an unknown name drops nothing; the order of the rest is kept.
inline std::vector<std::string> FeaturesWithout(const std::vector<std::string>& features, std::string_view off) {
  std::vector<std::string> drop;
  while (!off.empty()) {
    const size_t comma = off.find(',');
    std::string_view name = off.substr(0, comma);
    while (!name.empty() && (name.front() == ' ' || name.front() == '\t')) name.remove_prefix(1);
    while (!name.empty() && (name.back() == ' ' || name.back() == '\t')) name.remove_suffix(1);
    if (!name.empty()) drop.emplace_back(name);
    off = comma == std::string_view::npos ? std::string_view() : off.substr(comma + 1);
  }
  std::vector<std::string> out;
  for (const std::string& f : features) {
    bool keep = true;
    for (const std::string& d : drop) keep = keep && d != f;
    if (keep) out.push_back(f);
  }
  return out;
}

struct RosterEntry {
  int64_t user = 0;  // Blaze id; HelloReq's user id
  std::string name;
  int64_t index = 0;  // gameplay index (HelloPlayer)
  int64_t team = 0;   // 1 or 2
  std::string noun;   // the shaper's noun; "" = the host's choice
  bool bot = false;
  // D3-live step 4: shaper select's content for a human (only in a createGame with shaperSelect; each written
  // only when not empty). Nouns are asset names ("alpha.Noun"); the host takes their FNV-1.
  struct Shaper {
    std::string noun;   // the shaper's default skin
    int64_t flags = 0;  // 1 owned, 2 free rotation, 0x10 hidden, 0x20 available
    int64_t offer = 0;  // store offer id; written only when not 0
  };
  std::vector<Shaper> shapers;                              // the C8 02 list
  std::map<std::string, std::vector<std::string>> skins;    // default skin -> the other owned skins
  std::map<std::string, std::string> savedSkins;            // USET SKIN_0x*: default skin -> the saved skin
  std::vector<std::string> wards, announcers;               // owned vanity assets (C8 0E)
  // D3-perks: the account's perk pages with the stats each gives (gmshost.PerkPage): C8 09 lists the ids, the C8 0A
  // page becomes mLoadoutID/Version, its stats the pre-game loadout C0 02 and the server player's loadout.
  struct PerkAttribute {
    int64_t attribute = 0;  // AssetData attribute enum 0x012464B8 (0 Power, 2 MaxHealth, ...)
    int64_t op = 0;         // op enum 0x01419C70 (1 Add, 2 PercentChange, ...)
    int64_t milli = 0;      // the value in thousandths
  };
  struct PerkPage {
    int64_t id = 0;       // SUMM.PID (the loadout manager's page +8)
    int64_t version = 0;  // SUMM.VERS
    std::vector<PerkAttribute> attributes;  // written only when not empty
    std::vector<std::string> modifiers;     // the passive modifiers' Lua names; written only when not empty
    std::string shaper;  // M45: the shaper whose own page this is (its default skin's Noun); "" = shared, not written
  };
  std::vector<PerkPage> perkPages;  // written only when not empty
  // D8b: the PvP party (Blaze playgroup id) the player queued with, 0 = none (solo, practice, a bot); written only when
  // not 0. The post-game's karma tally counts a vote from the same party as a party vote (postgame::PostGame::SetParty).
  int64_t party = 0;
  // B15: an observer of a custom game (the Blaze spectator team): gameplay index 10-14, team 0; written only when true.
  bool spectator = false;
  // DRAFT3: the role the human declared before the match (gmshost.RosterEntry.Role: "gladiator", "tactician", "hunter",
  // "predator"; "" = none), preset in its shaper select record; written only when not empty.
  std::string role;
};

// server -> host: the match to load.
struct CreateGame {
  int64_t gameId = 0;
  std::string level;
  std::string mode;  // "practice", ...
  int64_t seed = 0;
  std::vector<RosterEntry> roster;
  std::map<std::string, int64_t> timers;  // milliseconds; written only when not empty
  // D8-live: the Blaze game's GameFlags attribute (nGameDescriptors; 0x50C = 1292 for the practice game); written only
  // when not 0, and 0 = not given (the host keeps [host] match_descriptors).
  int64_t descriptors = 0;
  // D3-live step 4: run shaper select with the roster's content (dgserver --shaper-select); written only when true.
  bool shaperSelect = false;
  // B10d: fill each team with bot players up to this many seats (a matchmade game that started with open seats:
  // dgserver sends the matchmaker's team size unless --mm-bots=false); written only when not 0, and 0 = not asked
  // (the host's [host] bots auto rule goes by the descriptors' BotsFillTeams).
  int64_t fillTeams = 0;
  // HOLIDAY1: the level flags the host loads the level with and sends in GamePrepareForStart (the client's level loader
  // loads a markerset whose condition names value c only when bit c is set; bit 0 = the Halloween decoration, dgserver
  // --halloween); written only when not 0, and 0 = not given (the host keeps dgsim.ini's [dgsim] flags).
  int64_t levelFlags = 0;
  // MAPRULES4: the map's own rules (gmshost.MapRules: dgserver reads them from the map's map.json): a kill race of
  // `kills`, a time limit of `minutes`, everyone's start level; each 0 = not set and written only when not 0, the
  // object written only when one is set (and only to a host that names kFeatureMapRules). The host clamps the values.
  // WINBIND-B: `bindings`, a Binding race (the first team to destroy that many enemy Bindings; only to a host that
  // names kFeatureMapRules2), written last.
  struct MapRules {
    int64_t kills = 0;
    int64_t minutes = 0;
    int64_t startLevel = 0;
    int64_t bindings = 0;
    bool Empty() const { return kills == 0 && minutes == 0 && startLevel == 0 && bindings == 0; }
  };
  MapRules mapRules;
  // SKINFALL2 (only to a host that names kFeatureSkinFall): per custom skin the server offers in this game, its name
  // (as helloVerdict's skins name it) and its asset ids, each with its twin, the shipped asset a client that lacks the
  // skin is shown instead (the skin's Noun -> the shaper's default Noun, a per-skin noun -> its variant, the ghost ->
  // the default's, each ServerEventDef -> the default skin's def of the same event). Each id 1-0xFFFFFFFF, written as
  // [asset, twin]; written last, only when not empty. None = the host passes every message unchanged.
  struct SkinFallback {
    std::string name;
    std::vector<std::pair<uint32_t, uint32_t>> pairs;
  };
  std::vector<SkinFallback> skinFallback;
  // MOD5b (MOD4's wire, only to a host that names kFeatureMods): the mod the game is played with, modc's host block
  // (gmshost.GameMod: id, title, version = the host copy's build, needsRankGate, levelling, omitted for a mod without
  // a levelling block; levels 1-20 at index 0-19) and level, the variant Level the host loads instead of `level` ("" =
  // the mod has none for the map). Absent = a classic game. Written after skinFallback, before pause.
  struct ModLevelling {
    int64_t maxAbilityRank = 0;
    int64_t maxUltimateRank = 0;
    int64_t abilityRankFrequency = 0;
    int64_t ultimateRankFrequency = 0;
    std::vector<int64_t> abilityCaps, ultimateCaps, points;
    int64_t startQ = 0, startW = 0, startE = 0, startR = 0;  // startRanks {q, w, e, r}
    std::vector<int64_t> ultimateLevels;
  };
  // The mod's economy block (modc.Economy, mod.json's names and shape; written after levelling, only when the mod has
  // the block). A member left out, here an empty optional, keeps classic's rule. The numbers' ranges and their meaning:
  // core/mods/economy.h.
  struct ModEconomy {
    struct Xp {
      std::optional<double> majorCamps, otherCamps, takedowns;
      std::optional<double> minions, workers;  // only to a host that names kFeatureModXpKinds
    };
    struct DeathTimer {
      std::optional<double> shorterBy, until, gone;
    };
    struct BaseSpeed {
      std::optional<double> bonus, fade, guardian;
    };
    struct PowerLevel {
      std::optional<int64_t> vim;
    };
    struct TakedownVim {
      std::optional<int64_t> base, perLevelAbove, perLevelBelow, min, max, shutdown;
    };
    struct PermanentStats {
      std::optional<int64_t> price;
    };
    std::optional<Xp> xp;
    std::optional<DeathTimer> deathTimer;
    std::optional<BaseSpeed> baseSpeed;
    std::optional<PowerLevel> powerLevel;
    std::optional<TakedownVim> takedownVim;
    std::optional<PermanentStats> permanentStats;  // only to a host that names kFeatureModPermanent
  };
  struct Mod {
    std::string id, title, version;
    bool needsRankGate = false;
    std::optional<ModLevelling> levelling;
    std::string level;
    std::optional<ModEconomy> economy;  // written after levelling, before level
    bool items = false;  // the mod has an items block; written after economy, only when true
  };
  std::optional<Mod> mod;
  // PAUSE1 (only to a host that names kFeaturePause): the pause's settings (gms/core/pause Settings): on (written only
  // when true; dgserver sends false for a matchmade game), the pauses per team, the other team's wait, the automatic
  // resume (0 = never) and the countdown, in seconds. Written last; absent = the host's [host] pause keys (off by
  // default) and no pauseEvent.
  struct Pause {
    bool on = false;
    int64_t perTeam = 3;
    int64_t otherAfterS = 60;
    int64_t maxS = 300;
    int64_t countdownS = 3;
  };
  std::optional<Pause> pause;
};

// host -> server: level loaded, GMS port bound.
struct GameReady {
  int64_t port = 0;
};

// host -> server: a HelloReq matched a roster entry.
struct AddPlayer {
  int64_t user = 0;
  int64_t index = 0;
};

// host -> server: a player's GMS connection ended.
struct DisconnectPlayer {
  int64_t user = 0;
  std::string reason;
};

// host -> server: heartbeat (every 5 s) and phase changes ("loading", "preGame", "inGame", "postGame").
struct GMSUpdate {
  std::string phase;
  int64_t elapsedMs = 0;
  std::vector<int64_t> players;
  // CTLLINE (kFeatureStartAck): the host has taken startGame; written last, only when true (Go: omitempty).
  bool started = false;
};

// One item of the post-game's C1 04: {catalogID, isDuplicate, duplicationAlternate (crafting currency)}.
struct RewardItem {
  int64_t catalogId = 0;
  bool duplicate = false;
  int64_t alternate = 0;
};

// D8c: C1 04's karma part as dgserver counted it into the bag score (+0x18 points, +0x1C/+0x20/+0x24 the votes from
// party, team and enemy). Go: gmshost.Karma.
struct Karma {
  int64_t points = 0;
  int64_t party = 0;
  int64_t team = 0;
  int64_t enemy = 0;
};

// B7c / D8-live: what a player gets for a game, as the post-game's C1 04 carries it (docs/MATCH_FLOW.md *Match end and
// post-game (D8-static)*): the LootBag asset id, Destiny, the bag points, at most 4 items, the FTUE byte, plus the
// crafting currency the duplicates give. Go: gmshost.Rewards (same fields, same order).
struct Rewards {
  int64_t lootBag = 0;
  int64_t destiny = 0;
  int64_t cc = 0;
  std::vector<RewardItem> items;  // written as [] when empty (Go writes null for none; both read both)
  bool ftue = false;
  int64_t baseRoll = 0;
  int64_t winPoints = 0;
  int64_t winAltPoints = 0;
  int64_t firstWinPoints = 0;
  // D8c: present in a matchmade game's playerRewards (dgserver decided the bag with the karma after playerKarma);
  // written only when present
  std::optional<Karma> karma;
};

// host -> server: one player's result.
struct PlayerFinish {
  int64_t user = 0;
  std::map<std::string, int64_t> stats;  // written only when not empty
  std::optional<Rewards> rewards;        // B7c: the host's own proposal; written only when present
};

// server -> host (B7c; the host's side since D8-live): the rewards dgserver decided and stored for one player, after
// finishGame; the host sends the player's C1 04 from them.
struct PlayerRewards {
  int64_t user = 0;
  Rewards rewards;
};

// host -> server (D8c): one player's karma votes in a matchmade game's post-game, once the vote has closed (after
// finishGame): the votes the other players' C1 03 masks gave it, by the voter's relation (postgame TallyKarma).
// dgserver decides the player's loot bag with them and answers playerRewards (with karma). Go: gmshost.PlayerKarma.
struct PlayerKarma {
  int64_t user = 0;
  int64_t party = 0;
  int64_t team = 0;
  int64_t enemy = 0;
};

// host -> server: the match result. WINBIND-B: `bindings` [team 1's, team 2's] destructions of enemy Bindings, only when
// a Binding race ran (written only when not empty; whatever ended the match); the reason "bindings" is that race's end.
struct FinishGame {
  int64_t winnerTeam = 0;
  int64_t durationMs = 0;
  std::string reason;
  std::vector<int64_t> bindings;
};

// host -> server: an error; fatal = the host gives up (since H5 dgserver then ends the match as aborted, unless
// finishGame came first, and kills the host if it hasn't exited within the exit timeout).
struct GMSError {
  int64_t code = 0;
  std::string text;
  bool fatal = false;
};

// reportGMSError's codes (H5; Go: gmshost.Err*, the same numbers and names; the control channel notes' *A frozen host (H5)*).
inline constexpr int64_t kErrGmsEndpoint = 1;    // the GMS port could not be bound (gms_script's host mode, and since
                                                 // PORTSTUCK the host DLL; fatal, exit code 2): dgserver quarantines
                                                 // the port and starts the game once more on another
inline constexpr int64_t kErrTickStalled = 2;    // the host's watchdog: no server tick for [host] watchdog_s (fatal;
                                                 // the host exits with code 6)
inline constexpr int64_t kErrStepFailing = 3;    // one step of the host's frame threw in every run for [host]
                                                 // step_fail_s (fatal; exit code 7)
inline constexpr int64_t kErrStepException = 4;  // a step of the host's frame threw: that run skipped, counted, the
                                                 // tick goes on (not fatal; the 1st, 10th, 100th, ... of a step)
inline constexpr int64_t kErrLevelLoad = 5;      // the host DLL's level did not load (PORTSTUCK; fatal, exit code 2:
                                                 // not the port's fault, so no retry)
// "GMS endpoint", "tick stalled", "step failing", "step exception", "level load"; "error" for any other code.
const char* ErrorCodeName(int64_t code);

// host -> server: the last line before the host exits.
struct LogoutGMS {};

// server -> host: a player left on the Blaze side (reason: a PlayerRemovedReason name).
struct RemovePlayer {
  int64_t user = 0;
  std::string reason;
};

// server -> host: end the match without a result and exit.
struct AbortGame {
  std::string reason;
};

// host -> server (SEATAUTH): who is behind this GMS connection? `addr` is the connection's address as the host sees it
// ("ip:port"), `user` the id its HelloReq claims. The host holds the HelloReq until the verdict. Go: gmshost.VerifyHello.
struct VerifyHello {
  std::string addr;
  int64_t user = 0;
};

// server -> host (SEATAUTH): the answer to verifyHello, echoing its addr and user. Go: gmshost.HelloVerdict.
struct HelloVerdict {
  std::string addr;
  int64_t user = 0;
  bool ok = false;
  // SKINFALL2 (only to a host that names kFeatureSkinFall): the custom skins of the game (createGame's skinFallback
  // names) this connection's client holds in the server's version; written last, only when not empty. Absent = none:
  // the host shows that client the default for every skin of the table.
  std::vector<std::string> skins;
};

// server -> host (B15): a custom game's lobby roster after a change (createGame's mode "custom"): every human who may
// connect, with a provisional gameplay index and team. The host lets them connect and holds their HelloReq until
// startGame. Go: gmshost.UpdateRoster.
struct UpdateRoster {
  std::vector<RosterEntry> roster;
};

// server -> host (B15): the custom game starts (its admin's Blaze advanceGameState IN_GAME) with the final roster: team
// 1 at gameplay indexes 0-4, team 2 at 5-9, the spectators at 10-14. Go: gmshost.StartGame.
struct StartGame {
  std::vector<RosterEntry> roster;
  // RULES1 (only to a host whose hello names kFeatureRules): the custom game's rules, checked by the server (absent for
  // the standard game), and the lobby's bots setting: the seats a team the host fills with bots, 0 = none (absent:
  // createGame's fillTeams stays). Go: gmshost.StartGame.Rules, FillTeams.
  struct Rules {
    std::string pick;
    std::string shaperPool;
    std::string shop;
    std::string itemPool;
    std::string victory;  // WINLOBBY: the lobby's win condition's id ("bind1"; "" = absent), for the log only
  };
  std::optional<Rules> rules;
  std::optional<int64_t> fillTeams;
  // RULES3: the shaper pool's PlayerClasses ("PC_Guardian"; empty: no pool), from which the bots draw. The humans' lists
  // in the roster hold only the pool already (or, with All Random, the rolled shaper). Go: gmshost.StartGame.PoolClasses.
  std::vector<std::string> poolClasses;
  // WINBIND-B (only to a host that names kFeatureMapRules2): the lobby's win condition in numbers, absent for Guardian
  // only; each member written only when not 0. The host's maprules::SetFromStart sets the victory and keeps
  // createGame's start level. Go: gmshost.StartGame.Victory.
  struct Victory {
    int64_t kills = 0;
    int64_t minutes = 0;
    int64_t bindings = 0;
  };
  std::optional<Victory> victory;
};

// createGame's mode of a custom game (B15; Go: gmshost.ModeCustom): its players gather in the client's custom lobby
// first, so the host holds their HelloReq until startGame.
inline constexpr const char* kModeCustom = "custom";

// M18 (MSTATS1; the control message seatStats, its sources array): one row of seatStats.sources, damage and
// heal by source. kind: basic, ability (slot 0-3 = Q/W/E/R, 4 = passive), item, perk, role, other. slot is written for
// an ability only; id, damage and heal always. Go: gmshost.StatSource.
struct StatSource {
  std::string kind;
  std::optional<int64_t> slot;
  int64_t id = 0;
  int64_t damage = 0;
  int64_t heal = 0;
};

// M32 (MITEMS1; seatStats.purchases): one shop transaction of a seat, in match order. kind: "buy" (a purchase, an
// upgrade or a consume-on-purchase), "sell", "undo" (the sale that undid the last purchase, REFUND1); id the item's
// asset id (FNV-1 of the lower-cased "<name>.item", as StatSource's). Go: gmshost.ItemEvent.
struct ItemEvent {
  int64_t ms = 0;
  std::string kind;
  int64_t id = 0;
};

// The item fields' limits (M32; Go: gmshost.MaxInventory, MaxPurchases): 11 inventory slots (0-5 items, 6-8 battle
// spells, 9-10 consumables), at most 150 purchases a seat (later ones dropped and counted in the stat
// purchasesDropped).
inline constexpr size_t kInventorySlots = 11;
inline constexpr size_t kMaxPurchases = 150;

// host -> server (M18): one seat's statistics at the match's end, every seat, bots included (user 0), before the
// playerFinish lines. stats and sources are written only when not empty; M32's inventory (item asset ids by slot,
// 0 = empty) only when a slot isn't empty, purchases only when not empty. Go: gmshost.SeatStats.
struct SeatStats {
  int64_t index = 0;  // the gameplay index 0-9
  int64_t user = 0;   // the Blaze user (persona) id, 0 for a bot
  bool bot = false;
  int64_t team = 0;
  int64_t noun = 0;
  int64_t role = 0;  // as playerFinish's role stat: 1 + mRole
  std::map<std::string, int64_t> stats;
  std::vector<StatSource> sources;
  std::vector<int64_t> inventory;    // M32: kInventorySlots item asset ids by slot, 0 = empty
  std::vector<ItemEvent> purchases;  // M32: in match order, at most kMaxPurchases
};

// matchTimeline's per-seat and per-team samples (each array written only when not empty) and its events.
struct TimelineSeat {
  int64_t index = 0;
  std::vector<int64_t> gold, xp, level, cs;
};
struct TimelineTeam {
  int64_t team = 0;
  std::vector<int64_t> gold, kills;
};
struct TimelineEvent {
  int64_t ms = 0;
  std::string kind;  // kill, structure, well, guardian, surrender (gms/core/stats/stats.h)
  int64_t a = 0;
  int64_t b = 0;
};

// host -> server (M18): the match's course, once, after the seatStats lines. stepSec always; sec, seats, teams and
// events only when not empty (a match under a minute has stepSec alone). Go: gmshost.MatchTimeline.
struct MatchTimeline {
  int64_t stepSec = 60;
  std::vector<int64_t> sec;
  std::vector<TimelineSeat> seats;
  std::vector<TimelineTeam> teams;
  std::vector<TimelineEvent> events;
};

// host -> server (PAUSE1; only when createGame carried pause): what the pause did, for dgserver's System chat lines and
// its log. kind and reason are gms/core/pause's EventName and RefusalName: paused, otherMayResume, resuming, autoResume,
// countdown, resumed, refused (reason off, matchmade, spectator, notRunning, noPausesLeft, tooEarly, resuming). user and
// index are the asking player's (0 and -1 for none), team the team the kind names, left that team's pauses left (-1 =
// no limit), seconds and limit as the kind says (pause.h EventKind); atEnd: a resume the match's end forced. Every
// field always written. Go: gmshost.PauseEvent; dgserver sends a refusal's line to the asking player only, the others to
// everyone in the game.
struct PauseEvent {
  std::string kind;
  int64_t user = 0;
  int64_t index = -1;
  int64_t team = 0;
  int64_t left = -1;
  int64_t seconds = 0;
  int64_t limit = 0;
  std::string reason;
  bool atEnd = false;
};

using Message = std::variant<Hello, CreateGame, GameReady, AddPlayer, DisconnectPlayer, GMSUpdate, PlayerFinish,
                             FinishGame, GMSError, LogoutGMS, RemovePlayer, AbortGame, PlayerRewards, PlayerKarma,
                             UpdateRoster, StartGame, SeatStats, MatchTimeline, VerifyHello, HelloVerdict, PauseEvent>;

// TypeName returns a message's "t".
const char* TypeName(const Message& m);

// Encode returns the message as one line, newline included.
std::string Encode(const Message& m);

// Decode parses one line (a trailing "\r\n" or "\n" is allowed). Unknown types are errors.
bool Decode(std::string_view line, Message& out, std::string* err = nullptr);

}  // namespace dggms::control
