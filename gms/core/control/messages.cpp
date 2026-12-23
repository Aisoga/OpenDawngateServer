#include "control/messages.h"

#include "control/json.h"

namespace dggms::control {

namespace {

// ------------------------------------------------------------------------------------- encoding

Json IntMap(const std::map<std::string, int64_t>& m) {  // std::map: keys sorted, as Go sorts map keys
  Json o = Json::Object();
  for (const auto& kv : m) o.Set(kv.first, Json::Int(kv.second));
  return o;
}

Json IntList(const std::vector<int64_t>& v) {
  Json a = Json::Array();
  for (int64_t x : v) a.Push(Json::Int(x));
  return a;
}

Json StrList(const std::vector<std::string>& v) {
  Json a = Json::Array();
  for (const std::string& s : v) a.Push(Json::Str(s));
  return a;
}

// gmshost.Rewards' field order
Json RewardsJson(const Rewards& r) {
  Json o = Json::Object();
  o.Set("lootBag", Json::Int(r.lootBag)).Set("destiny", Json::Int(r.destiny)).Set("cc", Json::Int(r.cc));
  Json items = Json::Array();
  for (const RewardItem& it : r.items) {
    Json e = Json::Object();
    e.Set("catalogId", Json::Int(it.catalogId)).Set("duplicate", Json::Bool(it.duplicate));
    e.Set("alternate", Json::Int(it.alternate));
    items.Push(std::move(e));
  }
  o.Set("items", std::move(items)).Set("ftue", Json::Bool(r.ftue)).Set("baseRoll", Json::Int(r.baseRoll));
  o.Set("winPoints", Json::Int(r.winPoints)).Set("winAltPoints", Json::Int(r.winAltPoints));
  o.Set("firstWinPoints", Json::Int(r.firstWinPoints));
  if (r.karma) {  // D8c: only where dgserver counted the karma (Go: omitempty)
    Json k = Json::Object();
    k.Set("points", Json::Int(r.karma->points)).Set("party", Json::Int(r.karma->party));
    k.Set("team", Json::Int(r.karma->team)).Set("enemy", Json::Int(r.karma->enemy));
    o.Set("karma", std::move(k));
  }
  return o;
}

// A roster as createGame, updateRoster and startGame carry it (gmshost.RosterEntry's fields in order; the content
// fields, party and spectator only when set: Go's omitempty).
Json RosterJson(const std::vector<RosterEntry>& entries) {
  Json roster = Json::Array();
  for (const RosterEntry& r : entries) {
    Json e = Json::Object();
    e.Set("user", Json::Int(r.user)).Set("name", Json::Str(r.name)).Set("index", Json::Int(r.index));
    e.Set("team", Json::Int(r.team)).Set("noun", Json::Str(r.noun)).Set("bot", Json::Bool(r.bot));
    // D3-live step 4: gmshost.RosterEntry's content fields, each only when not empty (Go: omitempty)
    if (!r.shapers.empty()) {
      Json list = Json::Array();
      for (const RosterEntry::Shaper& s : r.shapers) {
        Json se = Json::Object();
        se.Set("noun", Json::Str(s.noun)).Set("flags", Json::Int(s.flags));
        if (s.offer != 0) se.Set("offer", Json::Int(s.offer));
        list.Push(std::move(se));
      }
      e.Set("shapers", std::move(list));
    }
    if (!r.skins.empty()) {
      Json skins = Json::Object();
      for (const auto& kv : r.skins) skins.Set(kv.first, StrList(kv.second));
      e.Set("skins", std::move(skins));
    }
    if (!r.savedSkins.empty()) {
      Json saved = Json::Object();
      for (const auto& kv : r.savedSkins) saved.Set(kv.first, Json::Str(kv.second));
      e.Set("savedSkins", std::move(saved));
    }
    if (!r.wards.empty()) e.Set("wards", StrList(r.wards));
    if (!r.announcers.empty()) e.Set("announcers", StrList(r.announcers));
    if (!r.perkPages.empty()) {  // D3-perks
      Json pages = Json::Array();
      for (const RosterEntry::PerkPage& p : r.perkPages) {
        Json pe = Json::Object();
        pe.Set("id", Json::Int(p.id)).Set("version", Json::Int(p.version));
        if (!p.attributes.empty()) {
          Json attrs = Json::Array();
          for (const RosterEntry::PerkAttribute& a : p.attributes) {
            Json ae = Json::Object();
            ae.Set("attribute", Json::Int(a.attribute)).Set("op", Json::Int(a.op)).Set("milli", Json::Int(a.milli));
            attrs.Push(std::move(ae));
          }
          pe.Set("attributes", std::move(attrs));
        }
        if (!p.modifiers.empty()) pe.Set("modifiers", StrList(p.modifiers));
        if (!p.shaper.empty()) pe.Set("shaper", Json::Str(p.shaper));  // M45
        pages.Push(std::move(pe));
      }
      e.Set("perkPages", std::move(pages));
    }
    if (r.party != 0) e.Set("party", Json::Int(r.party));  // D8b: the PvP party (Go: omitempty)
    if (r.spectator) e.Set("spectator", Json::Bool(true));  // B15: an observer (Go: omitempty)
    if (!r.role.empty()) e.Set("role", Json::Str(r.role));  // DRAFT3: the declared role (Go: omitempty)
    roster.Push(std::move(e));
  }
  return roster;
}

// An optional number, left out when empty (Go: a nil pointer with omitempty).
void SetOpt(Json& o, const char* key, const std::optional<double>& v) {
  if (v) o.Set(key, Json::Double(*v));
}
void SetOpt(Json& o, const char* key, const std::optional<int64_t>& v) {
  if (v) o.Set(key, Json::Int(*v));
}

// createGame's mod.economy (modc.Economy's member order); an absent sub-block is left out.
Json ModEconomyJson(const CreateGame::ModEconomy& e) {
  Json o = Json::Object();
  if (e.xp) {
    Json j = Json::Object();
    SetOpt(j, "majorCamps", e.xp->majorCamps);
    SetOpt(j, "otherCamps", e.xp->otherCamps);
    SetOpt(j, "minions", e.xp->minions);
    SetOpt(j, "workers", e.xp->workers);
    SetOpt(j, "takedowns", e.xp->takedowns);
    o.Set("xp", std::move(j));
  }
  if (e.deathTimer) {
    Json j = Json::Object();
    SetOpt(j, "shorterBy", e.deathTimer->shorterBy);
    SetOpt(j, "until", e.deathTimer->until);
    SetOpt(j, "gone", e.deathTimer->gone);
    o.Set("deathTimer", std::move(j));
  }
  if (e.baseSpeed) {
    Json j = Json::Object();
    SetOpt(j, "bonus", e.baseSpeed->bonus);
    SetOpt(j, "fade", e.baseSpeed->fade);
    SetOpt(j, "guardian", e.baseSpeed->guardian);
    o.Set("baseSpeed", std::move(j));
  }
  if (e.powerLevel) {
    Json j = Json::Object();
    SetOpt(j, "vim", e.powerLevel->vim);
    o.Set("powerLevel", std::move(j));
  }
  if (e.takedownVim) {
    const CreateGame::ModEconomy::TakedownVim& t = *e.takedownVim;
    Json j = Json::Object();
    SetOpt(j, "base", t.base);
    SetOpt(j, "perLevelAbove", t.perLevelAbove);
    SetOpt(j, "perLevelBelow", t.perLevelBelow);
    SetOpt(j, "min", t.min);
    SetOpt(j, "max", t.max);
    SetOpt(j, "shutdown", t.shutdown);
    o.Set("takedownVim", std::move(j));
  }
  if (e.permanentStats) {
    Json j = Json::Object();
    SetOpt(j, "price", e.permanentStats->price);
    o.Set("permanentStats", std::move(j));
  }
  return o;
}

// MOD5b: createGame's mod in gmshost.GameMod's member order (modc.HostMod's, then level); levelling and economy omitted
// when nil, items when false.
Json ModJson(const CreateGame::Mod& m) {
  Json o = Json::Object();
  o.Set("id", Json::Str(m.id)).Set("title", Json::Str(m.title)).Set("version", Json::Str(m.version));
  o.Set("needsRankGate", Json::Bool(m.needsRankGate));
  if (m.levelling) {
    const CreateGame::ModLevelling& l = *m.levelling;
    Json j = Json::Object();
    j.Set("maxAbilityRank", Json::Int(l.maxAbilityRank)).Set("maxUltimateRank", Json::Int(l.maxUltimateRank));
    j.Set("abilityRankFrequency", Json::Int(l.abilityRankFrequency));
    j.Set("ultimateRankFrequency", Json::Int(l.ultimateRankFrequency));
    j.Set("abilityCaps", IntList(l.abilityCaps)).Set("ultimateCaps", IntList(l.ultimateCaps));
    j.Set("points", IntList(l.points));
    Json s = Json::Object();
    s.Set("q", Json::Int(l.startQ)).Set("w", Json::Int(l.startW)).Set("e", Json::Int(l.startE));
    s.Set("r", Json::Int(l.startR));
    j.Set("startRanks", std::move(s)).Set("ultimateLevels", IntList(l.ultimateLevels));
    o.Set("levelling", std::move(j));
  }
  if (m.economy) o.Set("economy", ModEconomyJson(*m.economy));
  if (m.items) o.Set("items", Json::Bool(true));
  o.Set("level", Json::Str(m.level));
  return o;
}

struct Encoder {
  Json& o;
  void operator()(const Hello& m) {
    o.Set("match", Json::Int(m.match)).Set("token", Json::Str(m.token)).Set("pid", Json::Int(m.pid));
    o.Set("build", Json::Str(m.build));
    if (!m.features.empty()) o.Set("features", StrList(m.features));  // RULES1 (Go: omitempty)
  }
  void operator()(const CreateGame& m) {
    o.Set("gameId", Json::Int(m.gameId)).Set("level", Json::Str(m.level)).Set("mode", Json::Str(m.mode));
    o.Set("seed", Json::Int(m.seed));
    o.Set("roster", RosterJson(m.roster));
    if (!m.timers.empty()) o.Set("timers", IntMap(m.timers));
    if (m.descriptors != 0) o.Set("descriptors", Json::Int(m.descriptors));
    if (m.shaperSelect) o.Set("shaperSelect", Json::Bool(true));
    if (m.fillTeams != 0) o.Set("fillTeams", Json::Int(m.fillTeams));  // B10d
    if (m.levelFlags != 0) o.Set("levelFlags", Json::Int(m.levelFlags));  // HOLIDAY1
    if (!m.mapRules.Empty()) {  // MAPRULES4 (Go: a pointer, omitempty; each member omitempty)
      Json r = Json::Object();
      if (m.mapRules.kills != 0) r.Set("kills", Json::Int(m.mapRules.kills));
      if (m.mapRules.minutes != 0) r.Set("minutes", Json::Int(m.mapRules.minutes));
      if (m.mapRules.startLevel != 0) r.Set("startLevel", Json::Int(m.mapRules.startLevel));
      if (m.mapRules.bindings != 0) r.Set("bindings", Json::Int(m.mapRules.bindings));  // WINBIND-B
      o.Set("mapRules", std::move(r));
    }
    if (!m.skinFallback.empty()) {  // SKINFALL2 (Go: omitempty): [{"name","pairs":[[asset, twin], ...]}]
      Json list = Json::Array();
      for (const CreateGame::SkinFallback& s : m.skinFallback) {
        Json pairs = Json::Array();
        for (const auto& p : s.pairs) {
          Json pair = Json::Array();
          pair.Push(Json::Int(p.first)).Push(Json::Int(p.second));
          pairs.Push(std::move(pair));
        }
        Json e = Json::Object();
        e.Set("name", Json::Str(s.name)).Set("pairs", std::move(pairs));
        list.Push(std::move(e));
      }
      o.Set("skinFallback", std::move(list));
    }
    if (m.mod) o.Set("mod", ModJson(*m.mod));  // MOD5b (MOD4's wire; Go: a pointer, omitempty)
    if (m.pause) {  // PAUSE1 (Go: a pointer, omitempty; on omitempty, the numbers always)
      Json p = Json::Object();
      if (m.pause->on) p.Set("on", Json::Bool(true));
      p.Set("perTeam", Json::Int(m.pause->perTeam)).Set("otherAfterS", Json::Int(m.pause->otherAfterS));
      p.Set("maxS", Json::Int(m.pause->maxS)).Set("countdownS", Json::Int(m.pause->countdownS));
      o.Set("pause", std::move(p));
    }
  }
  void operator()(const GameReady& m) { o.Set("port", Json::Int(m.port)); }
  void operator()(const AddPlayer& m) { o.Set("user", Json::Int(m.user)).Set("index", Json::Int(m.index)); }
  void operator()(const DisconnectPlayer& m) {
    o.Set("user", Json::Int(m.user)).Set("reason", Json::Str(m.reason));
  }
  void operator()(const GMSUpdate& m) {
    o.Set("phase", Json::Str(m.phase)).Set("elapsedMs", Json::Int(m.elapsedMs));
    Json players = Json::Array();
    for (int64_t p : m.players) players.Push(Json::Int(p));
    o.Set("players", std::move(players));
    if (m.started) o.Set("started", Json::Bool(true));  // CTLLINE (Go: omitempty)
  }
  void operator()(const PlayerFinish& m) {
    o.Set("user", Json::Int(m.user));
    if (!m.stats.empty()) o.Set("stats", IntMap(m.stats));
    if (m.rewards) o.Set("rewards", RewardsJson(*m.rewards));
  }
  void operator()(const PlayerRewards& m) {
    o.Set("user", Json::Int(m.user)).Set("rewards", RewardsJson(m.rewards));
  }
  void operator()(const PlayerKarma& m) {
    o.Set("user", Json::Int(m.user)).Set("party", Json::Int(m.party)).Set("team", Json::Int(m.team));
    o.Set("enemy", Json::Int(m.enemy));
  }
  void operator()(const FinishGame& m) {
    o.Set("winnerTeam", Json::Int(m.winnerTeam)).Set("durationMs", Json::Int(m.durationMs));
    o.Set("reason", Json::Str(m.reason));
    if (!m.bindings.empty()) o.Set("bindings", IntList(m.bindings));  // WINBIND-B (Go: omitempty)
  }
  void operator()(const GMSError& m) {
    o.Set("code", Json::Int(m.code)).Set("text", Json::Str(m.text)).Set("fatal", Json::Bool(m.fatal));
  }
  void operator()(const LogoutGMS&) {}
  void operator()(const RemovePlayer& m) {
    o.Set("user", Json::Int(m.user)).Set("reason", Json::Str(m.reason));
  }
  void operator()(const AbortGame& m) { o.Set("reason", Json::Str(m.reason)); }
  void operator()(const VerifyHello& m) { o.Set("addr", Json::Str(m.addr)).Set("user", Json::Int(m.user)); }  // SEATAUTH
  void operator()(const HelloVerdict& m) {
    o.Set("addr", Json::Str(m.addr)).Set("user", Json::Int(m.user)).Set("ok", Json::Bool(m.ok));
    if (!m.skins.empty()) o.Set("skins", StrList(m.skins));  // SKINFALL2 (Go: omitempty)
  }
  void operator()(const PauseEvent& m) {  // PAUSE1: every field always
    o.Set("kind", Json::Str(m.kind)).Set("user", Json::Int(m.user)).Set("index", Json::Int(m.index));
    o.Set("team", Json::Int(m.team)).Set("left", Json::Int(m.left)).Set("seconds", Json::Int(m.seconds));
    o.Set("limit", Json::Int(m.limit)).Set("reason", Json::Str(m.reason)).Set("atEnd", Json::Bool(m.atEnd));
  }
  void operator()(const UpdateRoster& m) { o.Set("roster", RosterJson(m.roster)); }  // B15
  void operator()(const StartGame& m) {  // B15
    o.Set("roster", RosterJson(m.roster));
    if (m.rules) {  // RULES1: gmshost.Rules' field order
      Json r = Json::Object();
      r.Set("pick", Json::Str(m.rules->pick)).Set("shaperPool", Json::Str(m.rules->shaperPool));
      r.Set("shop", Json::Str(m.rules->shop)).Set("itemPool", Json::Str(m.rules->itemPool));
      if (!m.rules->victory.empty()) r.Set("victory", Json::Str(m.rules->victory));  // WINLOBBY (Go: omitempty)
      o.Set("rules", std::move(r));
    }
    if (m.fillTeams) o.Set("fillTeams", Json::Int(*m.fillTeams));  // RULES1: 0 is written (no bots)
    if (!m.poolClasses.empty()) o.Set("poolClasses", StrList(m.poolClasses));  // RULES3 (Go: omitempty)
    if (m.victory) {  // WINBIND-B (Go: a pointer, omitempty; each member omitempty)
      Json v = Json::Object();
      if (m.victory->kills != 0) v.Set("kills", Json::Int(m.victory->kills));
      if (m.victory->minutes != 0) v.Set("minutes", Json::Int(m.victory->minutes));
      if (m.victory->bindings != 0) v.Set("bindings", Json::Int(m.victory->bindings));
      o.Set("victory", std::move(v));
    }
  }
  // M18: gmshost.SeatStats' fields in order; stats and sources only when not empty, slot only when set (omitempty)
  void operator()(const SeatStats& m) {
    o.Set("index", Json::Int(m.index)).Set("user", Json::Int(m.user)).Set("bot", Json::Bool(m.bot));
    o.Set("team", Json::Int(m.team)).Set("noun", Json::Int(m.noun)).Set("role", Json::Int(m.role));
    if (!m.stats.empty()) o.Set("stats", IntMap(m.stats));
    if (!m.sources.empty()) {
      Json list = Json::Array();
      for (const StatSource& s : m.sources) {
        Json e = Json::Object();
        e.Set("kind", Json::Str(s.kind));
        if (s.slot) e.Set("slot", Json::Int(*s.slot));
        e.Set("id", Json::Int(s.id)).Set("damage", Json::Int(s.damage)).Set("heal", Json::Int(s.heal));
        list.Push(std::move(e));
      }
      o.Set("sources", std::move(list));
    }
    // M32: after sources; an inventory of empty slots only is left out (Go: SeatStats.MarshalJSON)
    bool anyItem = false;
    for (int64_t id : m.inventory) anyItem = anyItem || id != 0;
    if (anyItem) o.Set("inventory", IntList(m.inventory));
    if (!m.purchases.empty()) {
      Json list = Json::Array();
      for (const ItemEvent& p : m.purchases) {
        Json e = Json::Object();
        e.Set("ms", Json::Int(p.ms)).Set("kind", Json::Str(p.kind)).Set("id", Json::Int(p.id));
        list.Push(std::move(e));
      }
      o.Set("purchases", std::move(list));
    }
  }
  // M18: gmshost.MatchTimeline; every list only when not empty
  void operator()(const MatchTimeline& m) {
    o.Set("stepSec", Json::Int(m.stepSec));
    if (!m.sec.empty()) o.Set("sec", IntList(m.sec));
    if (!m.seats.empty()) {
      Json list = Json::Array();
      for (const TimelineSeat& s : m.seats) {
        Json e = Json::Object();
        e.Set("index", Json::Int(s.index));
        if (!s.gold.empty()) e.Set("gold", IntList(s.gold));
        if (!s.xp.empty()) e.Set("xp", IntList(s.xp));
        if (!s.level.empty()) e.Set("level", IntList(s.level));
        if (!s.cs.empty()) e.Set("cs", IntList(s.cs));
        list.Push(std::move(e));
      }
      o.Set("seats", std::move(list));
    }
    if (!m.teams.empty()) {
      Json list = Json::Array();
      for (const TimelineTeam& t : m.teams) {
        Json e = Json::Object();
        e.Set("team", Json::Int(t.team));
        if (!t.gold.empty()) e.Set("gold", IntList(t.gold));
        if (!t.kills.empty()) e.Set("kills", IntList(t.kills));
        list.Push(std::move(e));
      }
      o.Set("teams", std::move(list));
    }
    if (!m.events.empty()) {
      Json list = Json::Array();
      for (const TimelineEvent& ev : m.events) {
        Json e = Json::Object();
        e.Set("ms", Json::Int(ev.ms)).Set("kind", Json::Str(ev.kind)).Set("a", Json::Int(ev.a));
        e.Set("b", Json::Int(ev.b));
        list.Push(std::move(e));
      }
      o.Set("events", std::move(list));
    }
  }
};

struct Namer {
  const char* operator()(const Hello&) { return "hello"; }
  const char* operator()(const CreateGame&) { return "createGame"; }
  const char* operator()(const GameReady&) { return "gameReady"; }
  const char* operator()(const AddPlayer&) { return "addPlayer"; }
  const char* operator()(const DisconnectPlayer&) { return "disconnectPlayer"; }
  const char* operator()(const GMSUpdate&) { return "reportGMSUpdate"; }
  const char* operator()(const PlayerFinish&) { return "playerFinish"; }
  const char* operator()(const FinishGame&) { return "finishGame"; }
  const char* operator()(const GMSError&) { return "reportGMSError"; }
  const char* operator()(const LogoutGMS&) { return "logoutGMS"; }
  const char* operator()(const RemovePlayer&) { return "removePlayer"; }
  const char* operator()(const AbortGame&) { return "abortGame"; }
  const char* operator()(const PlayerRewards&) { return "playerRewards"; }
  const char* operator()(const PlayerKarma&) { return "playerKarma"; }
  const char* operator()(const UpdateRoster&) { return "updateRoster"; }
  const char* operator()(const StartGame&) { return "startGame"; }
  const char* operator()(const SeatStats&) { return "seatStats"; }
  const char* operator()(const MatchTimeline&) { return "matchTimeline"; }
  const char* operator()(const VerifyHello&) { return "verifyHello"; }
  const char* operator()(const HelloVerdict&) { return "helloVerdict"; }
  const char* operator()(const PauseEvent&) { return "pauseEvent"; }
};

// ------------------------------------------------------------------------------------- decoding

// Fields reads typed members of one object; the first type error wins.
struct Fields {
  const Json& o;
  std::string err;

  bool Bad(std::string_view key, const char* want) {
    if (err.empty()) err = "field \"" + std::string(key) + "\": want " + want;
    return false;
  }

  // Each getter leaves out unchanged for a missing member or null.
  bool Int(std::string_view key, int64_t& out) {
    const Json* v = o.Find(key);
    if (!v || v->IsNull()) return true;
    if (!v->IsInt()) return Bad(key, "an integer");
    out = v->AsInt();
    return true;
  }
  bool OptInt(std::string_view key, std::optional<int64_t>& out) {
    const Json* v = o.Find(key);
    if (!v || v->IsNull()) return true;
    if (!v->IsInt()) return Bad(key, "an integer");
    out = v->AsInt();
    return true;
  }
  bool OptNum(std::string_view key, std::optional<double>& out) {
    const Json* v = o.Find(key);
    if (!v || v->IsNull()) return true;
    if (!v->IsInt() && v->type() != Json::Type::Double) return Bad(key, "a number");
    out = v->AsDouble();
    return true;
  }
  bool Str(std::string_view key, std::string& out) {
    const Json* v = o.Find(key);
    if (!v || v->IsNull()) return true;
    if (!v->IsString()) return Bad(key, "a string");
    out = v->AsString();
    return true;
  }
  bool Bool(std::string_view key, bool& out) {
    const Json* v = o.Find(key);
    if (!v || v->IsNull()) return true;
    if (v->type() != Json::Type::Bool) return Bad(key, "a boolean");
    out = v->AsBool();
    return true;
  }
  bool IntList(std::string_view key, std::vector<int64_t>& out) {
    const Json* v = o.Find(key);
    if (!v || v->IsNull()) return true;
    if (!v->IsArray()) return Bad(key, "an array");
    out.clear();
    for (const Json& item : v->Items()) {
      if (!item.IsInt()) return Bad(key, "an array of integers");
      out.push_back(item.AsInt());
    }
    return true;
  }
  bool IntMap(std::string_view key, std::map<std::string, int64_t>& out) {
    const Json* v = o.Find(key);
    if (!v || v->IsNull()) return true;
    if (!v->IsObject()) return Bad(key, "an object");
    out.clear();
    for (const Json::Member& m : v->Members()) {
      if (!m.second.IsInt()) return Bad(key, "an object of integers");
      out[m.first] = m.second.AsInt();
    }
    return true;
  }
  // D3-live step 4: the roster's content fields
  static bool ReadStrList(const Json& v, std::vector<std::string>& out) {
    if (!v.IsArray()) return false;
    out.clear();
    for (const Json& item : v.Items()) {
      if (!item.IsString()) return false;
      out.push_back(item.AsString());
    }
    return true;
  }
  bool StrList(std::string_view key, std::vector<std::string>& out) {
    const Json* v = o.Find(key);
    if (!v || v->IsNull()) return true;
    return ReadStrList(*v, out) || Bad(key, "an array of strings");
  }
  bool StrMap(std::string_view key, std::map<std::string, std::string>& out) {
    const Json* v = o.Find(key);
    if (!v || v->IsNull()) return true;
    if (!v->IsObject()) return Bad(key, "an object");
    out.clear();
    for (const Json::Member& m : v->Members()) {
      if (!m.second.IsString()) return Bad(key, "an object of strings");
      out[m.first] = m.second.AsString();
    }
    return true;
  }
  bool StrListMap(std::string_view key, std::map<std::string, std::vector<std::string>>& out) {
    const Json* v = o.Find(key);
    if (!v || v->IsNull()) return true;
    if (!v->IsObject()) return Bad(key, "an object");
    out.clear();
    for (const Json::Member& m : v->Members())
      if (!ReadStrList(m.second, out[m.first])) return Bad(key, "an object of string arrays");
    return true;
  }
};

// The rewards object under `key` (B7c, D8-live). `present` says whether it was there (not missing, not null).
bool DecodeRewards(Fields& f, std::string_view key, Rewards& out, bool* present) {
  *present = false;
  const Json* v = f.o.Find(key);
  if (!v || v->IsNull()) return true;
  if (!v->IsObject()) return f.Bad(key, "an object");
  Fields r{*v, {}};
  r.Int("lootBag", out.lootBag);
  r.Int("destiny", out.destiny);
  r.Int("cc", out.cc);
  const Json* items = v->Find("items");
  if (items && !items->IsNull()) {
    if (!items->IsArray()) {
      r.Bad("items", "an array");
    } else {
      for (const Json& item : items->Items()) {
        if (!item.IsObject()) {
          r.Bad("items", "an array of objects");
          break;
        }
        Fields e{item, {}};
        RewardItem it;
        e.Int("catalogId", it.catalogId);
        e.Bool("duplicate", it.duplicate);
        e.Int("alternate", it.alternate);
        if (!e.err.empty()) {
          if (r.err.empty()) r.err = "items: " + e.err;
          break;
        }
        out.items.push_back(it);
      }
    }
  }
  r.Bool("ftue", out.ftue);
  r.Int("baseRoll", out.baseRoll);
  r.Int("winPoints", out.winPoints);
  r.Int("winAltPoints", out.winAltPoints);
  r.Int("firstWinPoints", out.firstWinPoints);
  const Json* karma = v->Find("karma");  // D8c: optional; null = none
  if (karma && !karma->IsNull()) {
    if (!karma->IsObject()) {
      r.Bad("karma", "an object");
    } else {
      Fields k{*karma, {}};
      Karma kv;
      k.Int("points", kv.points);
      k.Int("party", kv.party);
      k.Int("team", kv.team);
      k.Int("enemy", kv.enemy);
      if (!k.err.empty()) {
        if (r.err.empty()) r.err = "karma: " + k.err;
      } else {
        out.karma = kv;
      }
    }
  }
  if (!r.err.empty()) {
    f.err = std::string(key) + ": " + r.err;
    return false;
  }
  *present = true;
  return true;
}

// One sub-block of createGame's mod.economy: absent or null leaves out empty; read fills it from the object's members.
// A wrong type refuses the line with the whole name ("mod.economy.xp: field \"takedowns\": want a number").
template <class T, class Read>
bool EconomyPart(Fields& f, const Json& economy, const char* key, std::optional<T>& out, Read read) {
  const Json* v = economy.Find(key);
  if (!v || v->IsNull()) return true;
  if (!v->IsObject()) {
    if (f.err.empty()) f.err = "mod.economy: field \"" + std::string(key) + "\": want an object";
    return false;
  }
  T part;
  Fields pf{*v, {}};
  read(pf, part);
  if (!pf.err.empty()) {
    if (f.err.empty()) f.err = "mod.economy." + std::string(key) + ": " + pf.err;
    return false;
  }
  out = part;
  return true;
}

// createGame's mod.economy: an object of optional sub-blocks with optional numbers; unknown members are ignored. The
// values are the engine's to check (core/mods/economy.h).
bool DecodeEconomy(Fields& f, const Json& v, std::optional<CreateGame::ModEconomy>& out) {
  if (!v.IsObject()) {
    if (f.err.empty()) f.err = "mod: field \"economy\": want an object";
    return false;
  }
  using E = CreateGame::ModEconomy;
  E e;
  const bool ok =
      EconomyPart(f, v, "xp", e.xp,
                  [](Fields& p, E::Xp& x) {
                    p.OptNum("majorCamps", x.majorCamps);
                    p.OptNum("otherCamps", x.otherCamps);
                    p.OptNum("minions", x.minions);
                    p.OptNum("workers", x.workers);
                    p.OptNum("takedowns", x.takedowns);
                  }) &&
      EconomyPart(f, v, "deathTimer", e.deathTimer,
                  [](Fields& p, E::DeathTimer& d) {
                    p.OptNum("shorterBy", d.shorterBy);
                    p.OptNum("until", d.until);
                    p.OptNum("gone", d.gone);
                  }) &&
      EconomyPart(f, v, "baseSpeed", e.baseSpeed,
                  [](Fields& p, E::BaseSpeed& b) {
                    p.OptNum("bonus", b.bonus);
                    p.OptNum("fade", b.fade);
                    p.OptNum("guardian", b.guardian);
                  }) &&
      EconomyPart(f, v, "powerLevel", e.powerLevel, [](Fields& p, E::PowerLevel& l) { p.OptInt("vim", l.vim); }) &&
      EconomyPart(f, v, "takedownVim", e.takedownVim, [](Fields& p, E::TakedownVim& t) {
        p.OptInt("base", t.base);
        p.OptInt("perLevelAbove", t.perLevelAbove);
        p.OptInt("perLevelBelow", t.perLevelBelow);
        p.OptInt("min", t.min);
        p.OptInt("max", t.max);
        p.OptInt("shutdown", t.shutdown);
      }) &&
      EconomyPart(f, v, "permanentStats", e.permanentStats,
                  [](Fields& p, E::PermanentStats& s) { p.OptInt("price", s.price); });
  if (ok) out = e;
  return ok;
}

// MOD5b: createGame's mod (MOD4's wire); absent or null = a classic game. An object with string id (not empty),
// title, version, level, a boolean needsRankGate and an optional levelling object (integers, integer arrays and the
// object startRanks of integers); a member of the wrong type refuses the line with its name ("mod.levelling: field
// \"points\": want an array of integers"); unknown members are ignored. The values are the engine's to check
// (gms/engine/mods.cpp: the manifest's version, core/mods CheckLevelling).
bool DecodeMod(Fields& f, std::optional<CreateGame::Mod>& out) {
  const Json* v = f.o.Find("mod");
  if (!v || v->IsNull()) return true;
  if (!v->IsObject()) return f.Bad("mod", "an object");
  CreateGame::Mod m;
  Fields mf{*v, {}};
  mf.Str("id", m.id);
  mf.Str("title", m.title);
  mf.Str("version", m.version);
  mf.Bool("needsRankGate", m.needsRankGate);
  mf.Bool("items", m.items);
  mf.Str("level", m.level);
  if (mf.err.empty() && m.id.empty()) mf.Bad("id", "a mod's id");
  if (!mf.err.empty()) {
    if (f.err.empty()) f.err = "mod: " + mf.err;
    return false;
  }
  const Json* lv = v->Find("levelling");
  if (lv && !lv->IsNull()) {
    if (!lv->IsObject()) {
      if (f.err.empty()) f.err = "mod: field \"levelling\": want an object";
      return false;
    }
    CreateGame::ModLevelling l;
    Fields lf{*lv, {}};
    lf.Int("maxAbilityRank", l.maxAbilityRank);
    lf.Int("maxUltimateRank", l.maxUltimateRank);
    lf.Int("abilityRankFrequency", l.abilityRankFrequency);
    lf.Int("ultimateRankFrequency", l.ultimateRankFrequency);
    lf.IntList("abilityCaps", l.abilityCaps);
    lf.IntList("ultimateCaps", l.ultimateCaps);
    lf.IntList("points", l.points);
    lf.IntList("ultimateLevels", l.ultimateLevels);
    const Json* sr = lv->Find("startRanks");
    if (lf.err.empty() && sr && !sr->IsNull()) {
      if (!sr->IsObject()) {
        lf.Bad("startRanks", "an object");
      } else {
        Fields sf{*sr, {}};
        sf.Int("q", l.startQ);
        sf.Int("w", l.startW);
        sf.Int("e", l.startE);
        sf.Int("r", l.startR);
        if (!sf.err.empty()) lf.err = "startRanks: " + sf.err;
      }
    }
    if (!lf.err.empty()) {
      if (f.err.empty()) f.err = "mod.levelling: " + lf.err;
      return false;
    }
    m.levelling = std::move(l);
  }
  const Json* ec = v->Find("economy");
  if (ec && !ec->IsNull() && !DecodeEconomy(f, *ec, m.economy)) return false;
  out = std::move(m);
  return true;
}

// SKINFALL2: createGame's skinFallback; absent or null = none. Every entry an object with a string "name" and "pairs",
// an array of [asset, twin] with both ids 1-0xFFFFFFFF; anything else refuses the line (the host would rather start no
// game than one whose filter it can't trust).
bool DecodeSkinFallback(Fields& f, std::vector<CreateGame::SkinFallback>& out) {
  const Json* v = f.o.Find("skinFallback");
  if (!v || v->IsNull()) return true;
  if (!v->IsArray()) return f.Bad("skinFallback", "an array");
  for (const Json& item : v->Items()) {
    if (!item.IsObject()) return f.Bad("skinFallback", "an array of objects");
    CreateGame::SkinFallback s;
    const Json* name = item.Find("name");
    if (!name || !name->IsString() || name->AsString().empty()) return f.Bad("skinFallback", "a name in every entry");
    s.name = name->AsString();
    const Json* pairs = item.Find("pairs");
    if (!pairs || !pairs->IsArray()) return f.Bad("skinFallback", "pairs in every entry");
    for (const Json& p : pairs->Items()) {
      if (!p.IsArray() || p.Items().size() != 2 || !p.Items()[0].IsInt() || !p.Items()[1].IsInt())
        return f.Bad("skinFallback", "pairs of two integers");
      const int64_t a = p.Items()[0].AsInt(), t = p.Items()[1].AsInt();
      if (a <= 0 || a > 0xFFFFFFFFll || t <= 0 || t > 0xFFFFFFFFll) return f.Bad("skinFallback", "ids 1-0xFFFFFFFF");
      s.pairs.emplace_back(static_cast<uint32_t>(a), static_cast<uint32_t>(t));
    }
    out.push_back(std::move(s));
  }
  return true;
}

bool DecodeRoster(Fields& f, std::vector<RosterEntry>& out) {
  const Json* v = f.o.Find("roster");
  if (!v || v->IsNull()) return true;
  if (!v->IsArray()) return f.Bad("roster", "an array");
  for (const Json& item : v->Items()) {
    if (!item.IsObject()) return f.Bad("roster", "an array of objects");
    Fields e{item, {}};
    RosterEntry r;
    e.Int("user", r.user);
    e.Str("name", r.name);
    e.Int("index", r.index);
    e.Int("team", r.team);
    e.Str("noun", r.noun);
    e.Bool("bot", r.bot);
    const Json* shapers = item.Find("shapers");  // D3-live step 4
    if (e.err.empty() && shapers && !shapers->IsNull()) {
      if (!shapers->IsArray()) {
        e.Bad("shapers", "an array");
      } else {
        for (const Json& s : shapers->Items()) {
          if (!s.IsObject()) {
            e.Bad("shapers", "an array of objects");
            break;
          }
          Fields se{s, {}};
          RosterEntry::Shaper sh;
          se.Str("noun", sh.noun);
          se.Int("flags", sh.flags);
          se.Int("offer", sh.offer);
          if (!se.err.empty()) {
            e.err = "shapers: " + se.err;
            break;
          }
          r.shapers.push_back(std::move(sh));
        }
      }
    }
    if (e.err.empty()) e.StrListMap("skins", r.skins);
    if (e.err.empty()) e.StrMap("savedSkins", r.savedSkins);
    if (e.err.empty()) e.StrList("wards", r.wards);
    if (e.err.empty()) e.StrList("announcers", r.announcers);
    const Json* pages = item.Find("perkPages");  // D3-perks
    if (e.err.empty() && pages && !pages->IsNull()) {
      if (!pages->IsArray()) {
        e.Bad("perkPages", "an array");
      } else {
        for (const Json& p : pages->Items()) {
          if (!p.IsObject()) {
            e.Bad("perkPages", "an array of objects");
            break;
          }
          Fields pf{p, {}};
          RosterEntry::PerkPage pg;
          pf.Int("id", pg.id);
          pf.Int("version", pg.version);
          const Json* attrs = p.Find("attributes");
          if (pf.err.empty() && attrs && !attrs->IsNull()) {
            if (!attrs->IsArray()) {
              pf.Bad("attributes", "an array");
            } else {
              for (const Json& a : attrs->Items()) {
                if (!a.IsObject()) {
                  pf.Bad("attributes", "an array of objects");
                  break;
                }
                Fields af{a, {}};
                RosterEntry::PerkAttribute at;
                af.Int("attribute", at.attribute);
                af.Int("op", at.op);
                af.Int("milli", at.milli);
                if (!af.err.empty()) {
                  pf.err = "attributes: " + af.err;
                  break;
                }
                pg.attributes.push_back(at);
              }
            }
          }
          if (pf.err.empty()) pf.StrList("modifiers", pg.modifiers);
          if (pf.err.empty()) pf.Str("shaper", pg.shaper);  // M45
          if (!pf.err.empty()) {
            e.err = "perkPages: " + pf.err;
            break;
          }
          r.perkPages.push_back(std::move(pg));
        }
      }
    }
    if (e.err.empty()) e.Int("party", r.party);  // D8b
    if (e.err.empty()) e.Bool("spectator", r.spectator);  // B15
    if (e.err.empty()) e.Str("role", r.role);  // DRAFT3
    if (!e.err.empty()) {
      f.err = "roster: " + e.err;
      return false;
    }
    out.push_back(std::move(r));
  }
  return true;
}

// M18: a list of objects under `key`, each read by `one` (which returns its own error text, "" = fine). A missing list
// or null leaves `out` empty.
template <class T, class Fn>
bool DecodeObjects(Fields& f, std::string_view key, std::vector<T>& out, Fn one) {
  const Json* v = f.o.Find(key);
  if (!v || v->IsNull()) return true;
  if (!v->IsArray()) return f.Bad(key, "an array");
  for (const Json& item : v->Items()) {
    if (!item.IsObject()) return f.Bad(key, "an array of objects");
    Fields e{item, {}};
    T x;
    one(e, x);
    if (!e.err.empty()) {
      f.err = std::string(key) + ": " + e.err;
      return false;
    }
    out.push_back(std::move(x));
  }
  return true;
}

void DecodeSeatStats(Fields& f, SeatStats& m) {
  f.Int("index", m.index); f.Int("user", m.user); f.Bool("bot", m.bot); f.Int("team", m.team);
  f.Int("noun", m.noun); f.Int("role", m.role);
  if (f.err.empty()) f.IntMap("stats", m.stats);
  if (f.err.empty())
    DecodeObjects(f, "sources", m.sources, [](Fields& e, StatSource& s) {
      e.Str("kind", s.kind);
      const Json* slot = e.o.Find("slot");
      if (slot && !slot->IsNull()) {
        int64_t v = 0;
        if (e.Int("slot", v)) s.slot = v;
      }
      e.Int("id", s.id); e.Int("damage", s.damage); e.Int("heal", s.heal);
    });
  if (f.err.empty()) f.IntList("inventory", m.inventory);  // M32
  if (f.err.empty())
    DecodeObjects(f, "purchases", m.purchases, [](Fields& e, ItemEvent& p) {
      e.Int("ms", p.ms); e.Str("kind", p.kind); e.Int("id", p.id);
    });
}

void DecodeTimeline(Fields& f, MatchTimeline& m) {
  f.Int("stepSec", m.stepSec);
  if (f.err.empty()) f.IntList("sec", m.sec);
  if (f.err.empty())
    DecodeObjects(f, "seats", m.seats, [](Fields& e, TimelineSeat& s) {
      e.Int("index", s.index); e.IntList("gold", s.gold); e.IntList("xp", s.xp); e.IntList("level", s.level);
      e.IntList("cs", s.cs);
    });
  if (f.err.empty())
    DecodeObjects(f, "teams", m.teams, [](Fields& e, TimelineTeam& t) {
      e.Int("team", t.team); e.IntList("gold", t.gold); e.IntList("kills", t.kills);
    });
  if (f.err.empty())
    DecodeObjects(f, "events", m.events, [](Fields& e, TimelineEvent& ev) {
      e.Int("ms", ev.ms); e.Str("kind", ev.kind); e.Int("a", ev.a); e.Int("b", ev.b);
    });
}

}  // namespace

const char* TypeName(const Message& m) { return std::visit(Namer{}, m); }

const char* ErrorCodeName(int64_t code) {
  switch (code) {
    case kErrGmsEndpoint: return "GMS endpoint";
    case kErrTickStalled: return "tick stalled";
    case kErrStepFailing: return "step failing";
    case kErrStepException: return "step exception";
    case kErrLevelLoad: return "level load";
    default: return "error";
  }
}

std::string Encode(const Message& m) {
  Json o = Json::Object();
  o.Set("t", Json::Str(TypeName(m)));
  std::visit(Encoder{o}, m);
  std::string line = WriteJson(o);
  line += '\n';
  return line;
}

bool Decode(std::string_view line, Message& out, std::string* err) {
  while (!line.empty() && (line.back() == '\n' || line.back() == '\r')) line.remove_suffix(1);
  auto fail = [&](const std::string& msg) {
    if (err) *err = msg;
    return false;
  };
  Json o;
  std::string jerr;
  if (!ParseJson(line, o, &jerr)) return fail("bad line: " + jerr);
  if (!o.IsObject()) return fail("bad line: not an object");
  const Json* t = o.Find("t");
  if (!t) return fail("line without \"t\"");
  if (!t->IsString()) return fail("bad line: \"t\" is not a string");
  const std::string& type = t->AsString();
  Fields f{o, {}};
  if (type == "hello") {
    Hello m;
    f.Int("match", m.match); f.Str("token", m.token); f.Int("pid", m.pid); f.Str("build", m.build);
    if (f.err.empty()) f.StrList("features", m.features);  // RULES1
    out = std::move(m);
  } else if (type == "createGame") {
    CreateGame m;
    f.Int("gameId", m.gameId); f.Str("level", m.level); f.Str("mode", m.mode); f.Int("seed", m.seed);
    if (f.err.empty()) DecodeRoster(f, m.roster);
    if (f.err.empty()) f.IntMap("timers", m.timers);
    if (f.err.empty()) f.Int("descriptors", m.descriptors);
    if (f.err.empty()) f.Bool("shaperSelect", m.shaperSelect);
    if (f.err.empty()) f.Int("fillTeams", m.fillTeams);  // B10d
    if (f.err.empty()) f.Int("levelFlags", m.levelFlags);  // HOLIDAY1
    const Json* mr = o.Find("mapRules");  // MAPRULES4: absent or null = no map rules
    if (f.err.empty() && mr && !mr->IsNull()) {
      if (!mr->IsObject()) {
        f.Bad("mapRules", "an object");
      } else {
        Fields rf{*mr, {}};
        rf.Int("kills", m.mapRules.kills);
        rf.Int("minutes", m.mapRules.minutes);
        rf.Int("startLevel", m.mapRules.startLevel);
        rf.Int("bindings", m.mapRules.bindings);  // WINBIND-B
        if (!rf.err.empty()) f.err = "mapRules: " + rf.err;
      }
    }
    if (f.err.empty()) DecodeSkinFallback(f, m.skinFallback);  // SKINFALL2
    if (f.err.empty()) DecodeMod(f, m.mod);                    // MOD5b
    const Json* pz = o.Find("pause");  // PAUSE1: absent or null = no settings
    if (f.err.empty() && pz && !pz->IsNull()) {
      if (!pz->IsObject()) {
        f.Bad("pause", "an object");
      } else {
        CreateGame::Pause p;
        Fields pf{*pz, {}};
        pf.Bool("on", p.on);
        pf.Int("perTeam", p.perTeam);
        pf.Int("otherAfterS", p.otherAfterS);
        pf.Int("maxS", p.maxS);
        pf.Int("countdownS", p.countdownS);
        if (!pf.err.empty()) f.err = "pause: " + pf.err;
        m.pause = p;
      }
    }
    out = std::move(m);
  } else if (type == "gameReady") {
    GameReady m;
    f.Int("port", m.port);
    out = m;
  } else if (type == "addPlayer") {
    AddPlayer m;
    f.Int("user", m.user); f.Int("index", m.index);
    out = m;
  } else if (type == "disconnectPlayer") {
    DisconnectPlayer m;
    f.Int("user", m.user); f.Str("reason", m.reason);
    out = std::move(m);
  } else if (type == "reportGMSUpdate") {
    GMSUpdate m;
    f.Str("phase", m.phase); f.Int("elapsedMs", m.elapsedMs); f.IntList("players", m.players);
    if (f.err.empty()) f.Bool("started", m.started);  // CTLLINE
    out = std::move(m);
  } else if (type == "playerFinish") {
    PlayerFinish m;
    f.Int("user", m.user); f.IntMap("stats", m.stats);
    Rewards r;
    bool present = false;
    if (f.err.empty() && DecodeRewards(f, "rewards", r, &present) && present) m.rewards = std::move(r);
    out = std::move(m);
  } else if (type == "finishGame") {
    FinishGame m;
    f.Int("winnerTeam", m.winnerTeam); f.Int("durationMs", m.durationMs); f.Str("reason", m.reason);
    if (f.err.empty()) f.IntList("bindings", m.bindings);  // WINBIND-B: absent or null = no Binding race
    out = std::move(m);
  } else if (type == "reportGMSError") {
    GMSError m;
    f.Int("code", m.code); f.Str("text", m.text); f.Bool("fatal", m.fatal);
    out = std::move(m);
  } else if (type == "logoutGMS") {
    out = LogoutGMS{};
  } else if (type == "removePlayer") {
    RemovePlayer m;
    f.Int("user", m.user); f.Str("reason", m.reason);
    out = std::move(m);
  } else if (type == "abortGame") {
    AbortGame m;
    f.Str("reason", m.reason);
    out = std::move(m);
  } else if (type == "verifyHello") {  // SEATAUTH
    VerifyHello m;
    f.Str("addr", m.addr); f.Int("user", m.user);
    out = std::move(m);
  } else if (type == "helloVerdict") {
    HelloVerdict m;
    f.Str("addr", m.addr); f.Int("user", m.user); f.Bool("ok", m.ok);
    if (f.err.empty()) f.StrList("skins", m.skins);  // SKINFALL2
    out = std::move(m);
  } else if (type == "pauseEvent") {  // PAUSE1
    PauseEvent m;
    f.Str("kind", m.kind); f.Int("user", m.user); f.Int("index", m.index); f.Int("team", m.team);
    f.Int("left", m.left); f.Int("seconds", m.seconds); f.Int("limit", m.limit); f.Str("reason", m.reason);
    f.Bool("atEnd", m.atEnd);
    out = std::move(m);
  } else if (type == "playerRewards") {
    PlayerRewards m;
    f.Int("user", m.user);
    bool present = false;
    if (f.err.empty()) DecodeRewards(f, "rewards", m.rewards, &present);
    out = std::move(m);
  } else if (type == "updateRoster") {  // B15
    UpdateRoster m;
    DecodeRoster(f, m.roster);
    out = std::move(m);
  } else if (type == "startGame") {  // B15
    StartGame m;
    DecodeRoster(f, m.roster);
    const Json* rules = o.Find("rules");  // RULES1: the custom game's rules (absent or null: the standard game)
    if (f.err.empty() && rules && !rules->IsNull()) {
      if (!rules->IsObject()) {
        f.Bad("rules", "an object");
      } else {
        Fields rf{*rules, {}};
        StartGame::Rules r;
        rf.Str("pick", r.pick);
        rf.Str("shaperPool", r.shaperPool);
        rf.Str("shop", r.shop);
        rf.Str("itemPool", r.itemPool);
        rf.Str("victory", r.victory);  // WINLOBBY: the win condition's id (the numbers are "victory" below)
        if (!rf.err.empty()) {
          f.err = "rules: " + rf.err;
        } else {
          m.rules = std::move(r);
        }
      }
    }
    const Json* fill = o.Find("fillTeams");  // RULES1: present (0 too) = the lobby's bots setting
    if (f.err.empty() && fill && !fill->IsNull()) {
      int64_t n = 0;
      if (f.Int("fillTeams", n)) m.fillTeams = n;
    }
    if (f.err.empty()) f.StrList("poolClasses", m.poolClasses);  // RULES3: absent or null = no pool
    const Json* vic = o.Find("victory");  // WINBIND-B: absent or null = Guardian only
    if (f.err.empty() && vic && !vic->IsNull()) {
      if (!vic->IsObject()) {
        f.Bad("victory", "an object");
      } else {
        Fields vf{*vic, {}};
        StartGame::Victory v;
        vf.Int("kills", v.kills);
        vf.Int("minutes", v.minutes);
        vf.Int("bindings", v.bindings);
        if (!vf.err.empty()) {
          f.err = "victory: " + vf.err;
        } else {
          m.victory = v;
        }
      }
    }
    out = std::move(m);
  } else if (type == "playerKarma") {
    PlayerKarma m;
    f.Int("user", m.user); f.Int("party", m.party); f.Int("team", m.team); f.Int("enemy", m.enemy);
    out = m;
  } else if (type == "seatStats") {  // M18
    SeatStats m;
    DecodeSeatStats(f, m);
    out = std::move(m);
  } else if (type == "matchTimeline") {  // M18
    MatchTimeline m;
    m.stepSec = 0;  // as Go: a missing stepSec reads 0
    DecodeTimeline(f, m);
    out = std::move(m);
  } else {
    return fail("unknown message type \"" + type + "\"");
  }
  if (!f.err.empty()) return fail("bad " + type + ": " + f.err);
  return true;
}

}  // namespace dggms::control
