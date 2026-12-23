#include "core/session/shaper_select.h"

#include <algorithm>
#include <array>
#include <cctype>
#include <cstdio>

#include "core/common/log.h"
#include "core/session/match.h"

namespace gms {
namespace {

std::string NounText(uint32_t n) {
  char b[16];
  std::snprintf(b, sizeof b, "0x%08x", n);
  return b;
}

bool Contains(const std::vector<uint32_t>& v, uint32_t x) { return std::find(v.begin(), v.end(), x) != v.end(); }

}  // namespace

std::vector<uint32_t> ShaperContent::SkinsFor(uint32_t shaper) const {
  std::vector<uint32_t> out{shaper};
  auto it = skins.find(shaper);
  if (it != skins.end())
    for (uint32_t s : it->second)
      if (s && !Contains(out, s)) out.push_back(s);
  return out;
}

std::vector<uint32_t> ShaperContent::PagesFor(uint32_t shaper) const {
  std::vector<uint32_t> own, shared;
  for (const PerkPage& pg : pages) {
    if (!pg.shaper) shared.push_back(pg.id);
    else if (pg.shaper == shaper) own.push_back(pg.id);
  }
  own.insert(own.end(), shared.begin(), shared.end());
  if (own.size() > 0xFF) own.resize(0xFF);
  return own;
}

bool ShaperContent::HasOwnPages() const {
  return std::any_of(pages.begin(), pages.end(), [](const PerkPage& pg) { return pg.shaper != 0; });
}

std::vector<int> RevealMembers(const ShaperPick& p) {
  if (p.page) return {kPlayerStatus, kPlayerRole, kPlayerLoadoutId, kPlayerLoadoutVersion, kPlayerNounDef};
  return {kPlayerStatus, kPlayerRole, kPlayerNounDef};
}

Bytes RevealLoadout(const ShaperPick& p) {
  if (!p.page) return {};
  return BuildPreGameLoadout(p.gameplayIndex, p.loadout, p.modifiers);
}

std::vector<LoadoutAttribute> LoadoutCreatureModifiers(const std::vector<LoadoutAttribute>& attributes) {
  std::vector<LoadoutAttribute> out;
  for (const LoadoutAttribute& a : attributes)
    if (a.op != kLoadoutOpReadByPlayer && a.op != 0) out.push_back(a);  // op 0 (NoOp) changes nothing
  return out;
}

std::vector<uint32_t> PageModifiersToRenew(const std::vector<uint32_t>& page, const std::vector<uint32_t>& active) {
  std::vector<uint32_t> out;
  for (uint32_t m : page) {
    if (!m) continue;
    if (std::find(active.begin(), active.end(), m) != active.end()) continue;
    if (std::find(out.begin(), out.end(), m) != out.end()) continue;
    out.push_back(m);
  }
  return out;
}

bool VanityAssetNameFits(uint8_t kind, const std::string& name) {
  std::string n(name);
  for (char& ch : n) ch = static_cast<char>(std::tolower(static_cast<unsigned char>(ch)));
  auto ends = [&n](const char* suffix) {
    const std::string s(suffix);
    return n.size() > s.size() && n.compare(n.size() - s.size(), s.size(), s) == 0;
  };
  if (kind == kVanityWard) return n.rfind("wardskin_", 0) == 0 && ends(".noun");
  if (kind == kVanityAnnouncer) return ends(".announcerpack");
  return false;
}

PlayerGlobalValues RevealValues(const ShaperPick& p) {
  PlayerGlobalValues v;
  v.status = p.status;
  v.role = p.role;
  v.loadoutId = p.page;
  v.loadoutVersion = p.pageVersion;
  v.noun = p.skin;
  return v;
}

ShaperSelect::ShaperSelect(const ShaperSelectConfig& config)
    : timers_(config.timers),
      guard_(config.clientPhaseGuard),
      skinsHoldMs_(config.lateSkinsHoldMs),
      pagesHoldMs_(config.pagesHoldMs),
      humanDefault_(config.humanDefault),
      rng_(config.seed),
      draftFn_(config.draft),
      draftGraceMs_(config.draftGraceMs),
      lockAtOnceAnswer_(config.lockAtOnceAnswer),
      lockAtOnceMinMs_(config.lockAtOnceMinMs),
      teamDuplicates_(config.teamDuplicates) {
  if (teamDuplicates_)
    Logf("%s    shaper select: team duplicates allowed (MODES0): a teammate's shaper is never refused or skipped",
         Clock().c_str());
  for (const ShaperSelectPlayer& sp : config.players) {
    Player& p = players_[sp.gameplayIndex];
    p.team = sp.team;
    p.scripted = sp.scripted;
    p.plan = sp.plan;
    p.lockAtOnce = sp.lockAtOnce && !sp.scripted;  // RULES3
    if (sp.scripted && sp.plan.draft) {
      // BOTDRAFT: nothing of its own until the draft (no pick, role 0: phase 1 draws an unlocked slot without a role)
      p.plan.noun = 0;
      if (draftFn_) draftPending_ = true;
      else p.plan.draft = false;
    } else if (sp.scripted && sp.plan.role < kNumRoles) {
      p.rec.role = sp.plan.role;  // its intention shows from the start
    } else if (!sp.scripted && sp.presetRole >= 0 && sp.presetRole < kNumRoles) {
      // DRAFT3: the human's declared role is its record's from the start: its client's role page opens with it
      // selected (unless the player ticks a preferred role first); still its to change until its role lock
      p.rec.role = static_cast<uint8_t>(sp.presetRole);
      p.roleCard = sp.presetRole;  // BOTDRAFT: the human has said its role
      Logf("%s    shaper select: player %u's role is preset to %u (DRAFT3: its declared role; it can still change it)",
           Clock().c_str(), sp.gameplayIndex, p.rec.role);
    }
    p.content = sp.content;
    p.rec.index = sp.gameplayIndex;
  }
}

void ShaperSelect::AddHuman(ConnId conn, uint8_t gameplayIndex, uint8_t team) {
  auto it = players_.find(gameplayIndex);
  if (it != players_.end() && it->second.scripted) {
    Logf("%s    shaper select: gameplay index %u was a scripted player's; it is the connection's now", Clock().c_str(),
         gameplayIndex);
    players_.erase(it);
    it = players_.end();
  }
  const bool fresh = it == players_.end();
  if (fresh) {
    Player& p = players_[gameplayIndex];
    p.content = humanDefault_;
    p.rec.index = gameplayIndex;
    it = players_.find(gameplayIndex);
  }
  Player& p = it->second;
  if (p.team != team && p.bound)
    Logf("%s    shaper select: player %u rejoins with team %u (was %u)", Clock().c_str(), gameplayIndex, team, p.team);
  p.team = team;
  p.conn = conn;
  p.bound = true;
  p.gone = false;
  p.open = true;
  p.ready = false;  // a returning player's new client has no shaper select until its C8 02 (Q2)
  p.clientPhase = 1;  // a new client starts in phase 1 and follows our C8 01
  p.uiUp = false;     // REJOINSS: a new client's shaper select movie isn't up before its C8 02
  p.skinsHeld = false;
  p.pagesSent.clear();  // M45: a new client has no list yet
  p.pagesHeld = p.answerOwed = false;
  p.knowsAll = true;  // until the session's SetKnown for the new client (G3a)
  p.knows.clear();
  if (p.content.list.empty()) {
    Logf("%s    shaper select: player %u has no shaper list; it gets alpha.Noun (owned)", Clock().c_str(),
         gameplayIndex);
    ShaperListEntry e;
    e.noun = kNounAlpha;
    e.flags = kShaperOwned;
    p.content.list.push_back(e);
  }
  // G3a: a player new to shaper select after phase 1 gets what the timers gave everyone else, so its pick is never 0
  // (mpNounDef 0 asserts at C0 01). A player that was there already (a rejoin) has its record as the phases left it.
  if (!fresh || phase_ < 2) return;
  p.rec.shaper = p.rec.skin = Resolve(gameplayIndex);
  p.rec.flags |= kRecordShaperLocked;
  if (phase_ >= 3) p.rec.flags |= kRecordRoleLocked;
  if (phase_ == 4) p.skinFinal = true;
  Logf("%s    shaper select: player %u joins in phase %d; its shaper is locked to %s", Clock().c_str(), gameplayIndex,
       phase_, NounText(p.rec.shaper).c_str());
}

void ShaperSelect::SetKnown(ConnId conn, const std::vector<uint8_t>& indices) {
  auto ob = observers_.find(conn);
  if (ob != observers_.end()) {  // B15b: an observer's client has records of the players it knew at B6
    ob->second.knowsAll = false;
    ob->second.knows = std::set<uint8_t>(indices.begin(), indices.end());
    return;
  }
  Player* p = ByConn(conn);
  if (!p) return;
  p->knowsAll = false;
  p->knows = std::set<uint8_t>(indices.begin(), indices.end());
  p->knows.insert(p->rec.index);  // HelloPlayer's own record (type 0)
}

void ShaperSelect::RemoveHuman(ConnId conn) {
  observers_.erase(conn);  // B15b
  if (Player* p = ByConn(conn)) {
    p->gone = true;
    p->open = false;
  }
}

void ShaperSelect::AddObserver(ConnId conn) {
  observers_[conn] = Observer();
  Logf("%s    shaper select: connection %llu is an observer (a spectator: no record, both teams' records)",
       Clock().c_str(), static_cast<unsigned long long>(conn));
}

bool ShaperSelect::HasObserver(ConnId conn) const { return observers_.count(conn) != 0; }

// B15b: the observer's C8 01 (its records exist then: ShaperSelect_Init creates them right after sending it): every
// record it knows, whatever the team and phase, then the current phase (none before the first player's C8 02).
void ShaperSelect::OnObserverReady(ConnId conn, int64_t serverMs, ISender& out) {
  auto it = observers_.find(conn);
  if (it == observers_.end()) {
    Logf("%s    shaper select: observer C8 01 from a connection without an observer; ignored", Clock().c_str());
    return;
  }
  Advance(serverMs, out);
  Observer& o = it->second;
  if (o.ready) return;
  o.ready = true;
  int sent = 0;
  for (const auto& kv : players_) {
    if (!o.Knows(kv.first)) continue;
    const ShaperRecord& r = kv.second.rec;
    char what[128];
    std::snprintf(what, sizeof what,
                  "shaper select: current record %u for an observer (shaper %s, skin %s, role %u, flags 0x%x)", r.index,
                  NounText(r.shaper).c_str(), NounText(r.skin).c_str(), r.role, r.flags);
    out.Send(conn, BuildShaperRecord(r), what);
    ++sent;
  }
  // without a human player (a game of bots that spectators watch) nobody sends C8 02: the first observer starts phase 1
  bool humans = false;
  for (const auto& kv : players_) humans = humans || !kv.second.scripted;
  if (phase_ == 0 && !humans) {
    Logf("%s    shaper select: no human player; observer %llu's C8 01 starts phase 1", Clock().c_str(),
         static_cast<unsigned long long>(conn));
    Enter(1, serverMs, serverMs, out);
  } else if (phase_ != 0) {
    SendPhase(conn, false, out);
  }
  Logf("%s    shaper select: observer %llu ready (its C8 01): %d record(s)%s", Clock().c_str(),
       static_cast<unsigned long long>(conn), sent, phase_ ? ", the current phase" : "; phase 1 not started yet");
  Advance(serverMs, out);
}

ShaperSelect::Player* ShaperSelect::ByConn(ConnId conn) {
  for (auto& kv : players_)
    if (!kv.second.scripted && kv.second.bound && kv.second.conn == conn) return &kv.second;
  return nullptr;
}

bool ShaperSelect::HasHuman(ConnId conn) const {
  for (const auto& kv : players_)
    if (!kv.second.scripted && kv.second.bound && kv.second.conn == conn) return true;
  return false;
}

const ShaperRecord* ShaperSelect::Record(uint8_t gameplayIndex) const {
  auto it = players_.find(gameplayIndex);
  return it == players_.end() ? nullptr : &it->second.rec;
}

// The one test of the team rule (Selectable, FreeEntries, Resolve and C8 04's refusal all ask here): never true with
// teamDuplicates (MODES0).
bool ShaperSelect::HeldByTeammate(uint8_t index, uint32_t noun) const {
  if (teamDuplicates_ || noun == 0 || noun == kNounRandom) return false;
  const Player& me = players_.at(index);
  for (const auto& kv : players_)
    if (kv.first != index && kv.second.team == me.team && kv.second.rec.shaper == noun) return true;
  return false;
}

bool ShaperSelect::Selectable(uint8_t index, uint32_t noun) const {
  if (noun == 0) return false;
  if (noun == kNounRandom) return true;
  if (HeldByTeammate(index, noun)) return false;
  const Player& p = players_.at(index);
  if (p.content.list.empty()) return p.scripted;
  for (const ShaperListEntry& e : p.content.list)
    if (e.noun == noun) return (e.flags & kShaperSelectableFlags) && !(e.flags & kShaperHidden);
  return false;
}

// The player's selectable list entries that no teammate holds, in list order; for a scripted player without a list,
// every selectable entry of every list in the match.
std::vector<uint32_t> ShaperSelect::FreeEntries(uint8_t index) const {
  const Player& me = players_.at(index);
  std::vector<uint32_t> out;
  auto take = [&](const std::vector<ShaperListEntry>& list) {
    for (const ShaperListEntry& e : list)
      if ((e.flags & kShaperSelectableFlags) && !(e.flags & kShaperHidden) && e.noun && e.noun != kNounRandom &&
          !HeldByTeammate(index, e.noun) && !Contains(out, e.noun))
        out.push_back(e.noun);
  };
  if (!me.content.list.empty()) {
    take(me.content.list);
  } else {
    for (const auto& kv : players_) take(kv.second.content.list);
    take(humanDefault_.list);
  }
  return out;
}

// The shaper a lock makes of the record: its pick if still free, a random free entry for Random, else the first free
// entry (GMS_PROTOCOL.md: C8 05 and the phase-1 timer).
uint32_t ShaperSelect::Resolve(uint8_t index) {
  const Player& p = players_.at(index);
  const uint32_t s = p.rec.shaper;
  if (s != 0 && s != kNounRandom && !HeldByTeammate(index, s)) return s;
  const std::vector<uint32_t> free = FreeEntries(index);
  if (!free.empty()) return s == kNounRandom ? free[rng_() % free.size()] : free.front();
  const uint32_t fallback = !p.content.list.empty() ? p.content.list.front().noun : kNounAlpha;
  Logf("%s    shaper select: player %u has no free shaper; it gets %s", Clock().c_str(), index,
       NounText(fallback).c_str());
  return fallback;
}

// The client went into `phase` by itself (logged by LogClientAhead once the message is handled: often the match
// follows at once, e.g. the last lock of a phase).
void ShaperSelect::ClientAhead(Player& p, int phase, const char* why) {
  if (phase <= p.clientPhase) return;
  p.clientPhase = phase;
  p.aheadWhy = why;
}

// After a client message: a client still ahead of the match's phase gets no message of the match's phase.
void ShaperSelect::LogClientAhead(Player& p) {
  if (phase_ == 0 || p.clientPhase <= phase_ || p.clientPhase == p.aheadLogged) return;
  p.aheadLogged = p.clientPhase;
  Logf("%s    shaper select: player %u's client is in phase %d by itself (%s) while the match is in phase %d; %s",
       Clock().c_str(), p.rec.index, p.clientPhase, p.aheadWhy, phase_,
       guard_ ? "no phase message behind it goes to it"
              : "the guard is off: the phase repeats still go to it and take it back");
}

void ShaperSelect::Refuse(uint8_t index, const char* what, const char* why) const {
  Logf("%s    shaper select: player %u: %s ignored (%s)", Clock().c_str(), index, what, why);
}

void ShaperSelect::SendRecord(uint8_t index, ISender& out) {
  const ShaperRecord& r = players_.at(index).rec;
  const uint8_t team = players_.at(index).team;
  char what[120];
  std::snprintf(what, sizeof what, "shaper select: record %u (shaper %s, skin %s, role %u, flags 0x%x)", r.index,
                NounText(r.shaper).c_str(), NounText(r.skin).c_str(), r.role, r.flags);
  const Bytes m = BuildShaperRecord(r);
  for (const auto& kv : players_)
    if (kv.second.Receives() && kv.second.Knows(index) && (phase_ == 4 || kv.second.team == team))
      out.Send(kv.second.conn, m, what);
  for (const auto& kv : observers_)  // B15b: an observer sees both teams in every phase
    if (kv.second.Receives() && kv.second.Knows(index)) out.Send(kv.first, m, what);
}

void ShaperSelect::SendPhase(ConnId conn, bool quiet, ISender& out) {
  const Bytes m = BuildShaperPhase(phaseEnd_, static_cast<uint32_t>(phase_));
  if (quiet) {
    out.SendQuiet(conn, m);
    return;
  }
  char what[80];
  std::snprintf(what, sizeof what, "shaper select: phase %d until server ms %llu", phase_,
                static_cast<unsigned long long>(phaseEnd_));
  out.Send(conn, m, what);
}

void ShaperSelect::Pick(uint8_t index, uint32_t noun, ISender& out) {
  Player& p = players_.at(index);
  if (!Selectable(index, noun)) {
    Refuse(index, ("scripted pick " + NounText(noun)).c_str(), "not selectable for it, or a teammate holds it");
    return;
  }
  p.rec.shaper = p.rec.skin = noun;
  SendRecord(index, out);
}

// M45: the shaper whose own pages the player's list has: its record's, or before the lock of a lockAtOnce player the
// only one it can get.
uint32_t ShaperSelect::PagesShaper(const Player& p) {
  if (p.lockAtOnce && !(p.rec.flags & kRecordShaperLocked) && p.content.list.size() == 1) return p.content.list[0].noun;
  return p.rec.shaper;
}

// M45: the player's perk pages for its shaper (C8 09), when its client has another list so far. The client replaces its
// list with it (0x0051E8F0) and answers with a C8 0A for the page its drop-down then selects. A page chosen before that
// isn't in the new list counts no more.
void ShaperSelect::SendPages(Player& p, ISender& out) {
  const uint32_t shaper = PagesShaper(p);
  const std::vector<uint32_t> ids = p.content.PagesFor(shaper);
  if (p.rec.page && !Contains(ids, p.rec.page)) p.rec.page = p.pageVersion = 0;
  if (!p.Receives() || ids == p.pagesSent) return;
  p.pagesSent = ids;
  p.pagesAt = now_;
  out.Send(p.conn, BuildPerkPages(ids),
           "shaper select: perk pages (" + std::to_string(ids.size()) + ")" +
               (p.content.HasOwnPages() ? " for " + NounText(shaper) : std::string()));
}

void ShaperSelect::AnswerLock(Player& p, ISender& out) {
  out.Send(p.conn, BuildShaperLockResult(p.rec.shaper), "shaper select: lock answer " + NounText(p.rec.shaper));
  ClientAhead(p, 2, "its lock-in answered");  // the answer takes the client into phase 2 by itself
}

// M45: the client has taken its new list: the lock's answer if it asked, and the match's phase if that has gone on.
void ShaperSelect::ReleasePages(Player& p, ISender& out) {
  p.pagesHeld = false;
  const bool answer = p.answerOwed;
  p.answerOwed = false;
  if (!p.Receives()) return;
  if (answer) AnswerLock(p, out);
  if (phase_ >= 2 && p.TakesPhase(phase_, guard_)) SendPhase(p.conn, false, out);
  LogClientAhead(p);
}

// Locks the record (C8 05, a scripted player's plan, the phase-1 timer): the record to the team, then for a human in
// shaper select its skins (C8 0B, before C8 05 01 and before phase 3) and, if it asked, the answer. M45: when the lock
// gave it another shaper than its page list is for, that list first, and the answer and the phase pagesHoldMs later.
void ShaperSelect::Lock(uint8_t index, bool answer, ISender& out) {
  Player& p = players_.at(index);
  const uint32_t s = Resolve(index);
  p.rec.shaper = p.rec.skin = s;
  p.rec.flags |= kRecordShaperLocked;
  if (!p.scripted) lastHumanLock_ = now_;  // BOTDRAFT: the grace counts from the last human's lock
  SendRecord(index, out);
  SendPages(p, out);
  if (!p.Receives()) return;
  SendSkins(p, false, out);  // its own lock-in, or a phase-1 timer seconds after its C8 02
  if (p.content.HasOwnPages() && now_ < p.pagesAt + pagesHoldMs_) {
    p.pagesHeld = true;
    p.answerOwed = answer;
    Logf("%s    shaper select: player %u's phase 2 waits %lld ms for its client to take the perk pages of %s",
         Clock().c_str(), index, static_cast<long long>(p.pagesAt + pagesHoldMs_ - now_), NounText(s).c_str());
    return;
  }
  if (answer) AnswerLock(p, out);
}

// The player's skins (C8 0B: its locked shaper's default skin and its owned skins). REJOINSS: not to a client whose
// shaper select movie may still be loading (its C8 02 came less than lateSkinsHoldMs ago and nothing else since):
// C8 0B goes straight to ShaperSelect_RefreshSkins 0x0051E070, which calls through the movie's SkinData object
// (ShaperSelect +0x16F8, set by ShaperSelect_OnMovieLoaded 0x00523850) unchecked, and crashed a rejoining client (access
// violation at 0x0051E0A5). Held, they go out with the phase when its UI shows (ReleaseSkins).
void ShaperSelect::SendSkins(Player& p, bool mayHold, ISender& out) {
  if (mayHold && skinsHoldMs_ > 0 && !p.uiUp && now_ < p.readyAt + skinsHoldMs_) {
    if (!p.skinsHeld)
      Logf("%s    shaper select: player %u's skins wait for its client's shaper select UI (its C8 02 came %lld ms ago, "
           "nothing since); no phase message to it until they go",
           Clock().c_str(), p.rec.index, static_cast<long long>(now_ - p.readyAt));
    p.skinsHeld = true;
    return;
  }
  const std::vector<uint32_t> skins = p.content.SkinsFor(p.rec.shaper);
  out.Send(p.conn, BuildSkins(skins),
           "shaper select: skins of " + NounText(p.rec.shaper) + " (" + std::to_string(skins.size()) + ")");
}

// REJOINSS: the held skins, then the current phase (none went to the client while they were held).
void ShaperSelect::ReleaseSkins(Player& p, const char* why, ISender& out) {
  if (!p.skinsHeld) return;
  p.skinsHeld = false;
  Logf("%s    shaper select: player %u's held skins go now (%s)", Clock().c_str(), p.rec.index, why);
  if (!p.Receives()) return;
  const std::vector<uint32_t> skins = p.content.SkinsFor(p.rec.shaper);
  out.Send(p.conn, BuildSkins(skins),
           "shaper select: skins of " + NounText(p.rec.shaper) + " (" + std::to_string(skins.size()) + ")");
  if (phase_ != 0 && p.TakesPhase(phase_, guard_)) SendPhase(p.conn, false, out);
}

void ShaperSelect::Enter(int phase, int64_t at, int64_t now, ISender& out) {
  phase_ = phase;
  phaseStart_ = static_cast<uint64_t>(at);
  phaseEnd_ = phaseStart_ + timers_.ForPhase(phase);
  for (const auto& kv : players_)
    if (kv.second.TakesPhase(phase, guard_)) SendPhase(kv.second.conn, false, out);
  for (const auto& kv : observers_)
    if (kv.second.Receives()) SendPhase(kv.first, false, out);
  nextRepeat_ = now + 1000;
  if (phase == 2) AnnounceFollowerRoles(out);
}

// Phase 3 -> 4: every skin settled (last C8 0C/0D, else the saved skin if owned, else the default), C8 01 ... 04 to
// all, then the other team's records to each client.
void ShaperSelect::Reveal(int64_t at, int64_t now, ISender& out) {
  for (auto& kv : players_) {
    Player& p = kv.second;
    if (p.skinFinal || p.skinChosen) continue;
    uint32_t skin = p.rec.shaper;
    auto saved = p.content.savedSkins.find(p.rec.shaper);
    if (saved != p.content.savedSkins.end() && Contains(p.content.SkinsFor(p.rec.shaper), saved->second))
      skin = saved->second;
    if (p.rec.skin != skin) {
      p.rec.skin = skin;
      SendRecord(kv.first, out);
    }
  }
  Enter(4, at, now, out);
  for (const auto& to : players_) {
    if (!to.second.Receives()) continue;
    for (const auto& kv : players_) {
      if (kv.second.team == to.second.team || !to.second.Knows(kv.first)) continue;
      const ShaperRecord& r = kv.second.rec;
      char what[120];
      std::snprintf(what, sizeof what, "shaper select: reveal, record %u (shaper %s, skin %s, role %u, flags 0x%x)",
                    r.index, NounText(r.shaper).c_str(), NounText(r.skin).c_str(), r.role, r.flags);
      out.Send(to.second.conn, BuildShaperRecord(r), what);
    }
  }
}

// A preferred-role toggle (C8 06) of player `index` to its team's connected clients and to the observers.
void ShaperSelect::SendRoleToggle(uint8_t index, uint8_t role, ISender& out) {
  const Player& p = players_.at(index);
  for (const auto& kv : players_)
    if (kv.second.Receives() && kv.second.team == p.team && kv.second.Knows(index))
      out.Send(kv.second.conn, BuildRoleToggle(index, role),
               "shaper select: preferred role " + std::to_string(role) + " of player " + std::to_string(index));
  for (const auto& kv : observers_)  // B15b [inferred: the observer's slots show both teams]
    if (kv.second.Receives() && kv.second.Knows(index))
      out.Send(kv.first, BuildRoleToggle(index, role),
               "shaper select: preferred role " + std::to_string(role) + " of player " + std::to_string(index) +
                   " for an observer");
}

// The scripted players say which role they intend to play (the humans' teammates see it as a preferred role) when the
// role phase begins; the humans still have everything ahead of them.
void ShaperSelect::AnnounceFollowerRoles(ISender& out) {
  for (auto& kv : players_) {
    Player& p = kv.second;
    if (!p.scripted || p.plan.role >= kNumRoles || (p.preferredRoles & (1u << p.plan.role))) continue;
    p.preferredRoles |= static_cast<uint8_t>(1u << p.plan.role);
    SendRoleToggle(kv.first, p.plan.role, out);
  }
}

// How many players a team wants in a role: the 5v5 setup has two Gladiators and one of each other role.
static int WantedInRole(int role) { return role == 0 ? 2 : 1; }

// Scripted players and humans without a connection lock their role. A scripted player takes its plan role unless the
// team (the humans' roles, as selected or locked, and the other scripted players') already has more of it than the
// setup wants; then it takes a role from `altRoles` that the team lacks, if its class can play one, and says so with
// a toggle of the old and the new role.
void ShaperSelect::LockFollowerRoles(ISender& out) {
  std::map<uint8_t, std::array<int, kNumRoles>> count;
  for (const auto& kv : players_) {
    const Player& p = kv.second;
    const uint8_t role = p.scripted ? p.plan.role : p.rec.role;
    if (role < kNumRoles) ++count[p.team][role];
  }
  for (auto& kv : players_) {
    Player& p = kv.second;
    if (p.Acting() || (p.rec.flags & kRecordRoleLocked)) continue;
    if (p.scripted) {
      p.rec.role = p.plan.role;
      std::array<int, kNumRoles>& n = count[p.team];
      if (p.plan.role < kNumRoles && n[p.plan.role] > WantedInRole(p.plan.role)) {
        for (uint8_t r = 0; r < kNumRoles; ++r) {
          if (!(p.plan.altRoles & (1u << r)) || r == p.plan.role || n[r] >= WantedInRole(r)) continue;
          Logf("%s    shaper select: scripted player %u adjusts its role %u -> %u (its team has %d of %u, wants %d)",
               Clock().c_str(), kv.first, p.plan.role, r, n[p.plan.role], p.plan.role, WantedInRole(p.plan.role));
          --n[p.plan.role];
          ++n[r];
          p.preferredRoles = static_cast<uint8_t>((p.preferredRoles & ~(1u << p.plan.role)) | (1u << r));
          SendRoleToggle(kv.first, p.plan.role, out);
          SendRoleToggle(kv.first, r, out);
          p.rec.role = r;
          break;
        }
      }
    }
    p.rec.flags |= kRecordRoleLocked;
    SendRecord(kv.first, out);
  }
}

// BOTDRAFT: the bots draw once every connected human has locked its shaper and either said its role (preferred-role
// toggles, a role card) or had draftGraceMs since the last of those locks to do so. A match without connected humans
// draws at once.
bool ShaperSelect::DraftReady(int64_t now) const {
  bool told = true;
  for (const auto& kv : players_) {
    const Player& p = kv.second;
    if (!p.Acting()) continue;
    if (!(p.rec.flags & kRecordShaperLocked)) return false;
    told = told && (p.preferredRoles != 0 || p.roleCard >= 0);
  }
  return told || now >= lastHumanLock_ + draftGraceMs_;
}

void ShaperSelect::RunDraft(int64_t now, ISender& out) {
  (void)out;
  draftPending_ = false;
  draftAt_ = now;
  std::vector<ShaperDraftHuman> humans;
  std::vector<ShaperDraftBot> bots;
  std::string hdesc;
  for (const auto& kv : players_) {
    const Player& p = kv.second;
    if (p.scripted) {
      if (p.plan.draft) bots.push_back(ShaperDraftBot{kv.first, p.team});
      continue;
    }
    ShaperDraftHuman h;
    h.gameplayIndex = kv.first;
    h.team = p.team;
    h.shaper = p.rec.shaper == kNounRandom ? 0 : p.rec.shaper;
    h.preferredRoles = p.preferredRoles;
    h.roleCard = p.roleCard;
    humans.push_back(h);
    char buf[96];
    std::snprintf(buf, sizeof buf, " [%u: team %u, %s%s, preferred 0x%x, role card %d]", kv.first, p.team,
                  NounText(h.shaper).c_str(), (p.rec.flags & kRecordShaperLocked) ? " locked" : "",
                  p.preferredRoles, p.roleCard);
    hdesc += buf;
  }
  Logf("%s    shaper select: BOTDRAFT: the bots draw now (%s): humans%s; %zu bot(s)", Clock().c_str(),
       phase_ == 1 && static_cast<uint64_t>(now) >= phaseEnd_ ? "the phase-1 timer" : "the humans have chosen",
       hdesc.empty() ? " none" : hdesc.c_str(), bots.size());
  if (bots.empty()) return;
  const std::vector<ShaperDraftPick> picks = draftFn_(humans, bots);
  for (const ShaperDraftBot& b : bots) {
    Player& p = players_.at(b.gameplayIndex);
    const ShaperDraftPick* k = nullptr;
    for (const ShaperDraftPick& x : picks)
      if (x.gameplayIndex == b.gameplayIndex) k = &x;
    if (!k || !k->noun || k->role >= kNumRoles) {
      Logf("%s    shaper select: BOTDRAFT: bot %u got no draw; its lock takes the first free entry", Clock().c_str(),
           b.gameplayIndex);
      continue;
    }
    p.plan.noun = k->noun;
    p.plan.role = k->role;
    p.plan.altRoles = k->altRoles;
    p.rec.role = k->role;
  }
}

// BOTDRAFT: a drafted bot says its role at its pick (the toggle a human's preferred-role box sends), so its slot shows
// it with the shaper; AnnounceFollowerRoles skips it at phase 2.
void ShaperSelect::AnnounceDraftRole(uint8_t index, ISender& out) {
  Player& p = players_.at(index);
  if (p.plan.role >= kNumRoles || (p.preferredRoles & (1u << p.plan.role))) return;
  p.preferredRoles |= static_cast<uint8_t>(1u << p.plan.role);
  SendRoleToggle(index, p.plan.role, out);
}

// RULES3 (All Random): a lockAtOnce human is locked to its list's shaper (the server's roll) once its client's shaper
// select UI is up: its first C8 after its C8 02, or max(lateSkinsHoldMs, kLockAtOnceWaitMs) after it, and at least
// lockAtOnceMinMs after its C8 02 (DRAFT3: its role page selects its role card only then). Lock sends the
// record to the team, the skins and, with lockAtOnceAnswer, the lock answer that takes the client into phase 2.
void ShaperSelect::LockAtOnce(int64_t now, ISender& out) {
  const int wait = std::max(skinsHoldMs_, kLockAtOnceWaitMs);
  for (auto& kv : players_) {
    Player& p = kv.second;
    if (!p.lockAtOnce || (p.rec.flags & kRecordShaperLocked) || !p.Receives() || p.skinsHeld) continue;
    if (!p.uiUp && now < p.readyAt + wait) continue;
    if (now < p.readyAt + lockAtOnceMinMs_) continue;  // DRAFT3: the client's slots need their first refresh
    Logf("%s    shaper select: player %u's shaper is locked at once (RULES3, All Random or the draft: its list is the "
         "server's roll or the drafted shaper; %s)%s",
         Clock().c_str(), kv.first,
         p.uiUp ? "its client's UI is up" : "its C8 02 came the wait ago, nothing since",
         lockAtOnceAnswer_ ? ", with the lock answer" : ", no lock answer: its client stays in phase 1");
    Lock(kv.first, lockAtOnceAnswer_, out);
    LogClientAhead(p);
  }
}

void ShaperSelect::Advance(int64_t now, ISender& out) {
  now_ = now;
  if (phase_ == 0) return;
  for (auto& kv : players_)  // REJOINSS: held skins whose client stayed silent go after lateSkinsHoldMs, before any
    if (kv.second.skinsHeld && now >= kv.second.readyAt + skinsHoldMs_)  // phase change
      ReleaseSkins(kv.second, "its C8 02 came lateSkinsHoldMs ago", out);
  for (auto& kv : players_)  // M45: its client has had the time to take its new page list
    if (kv.second.pagesHeld && now >= kv.second.pagesAt + pagesHoldMs_) ReleasePages(kv.second, out);
  const uint64_t t = static_cast<uint64_t>(now);
  for (bool again = true; again;) {
    again = false;
    if (phase_ == 1) {
      LockAtOnce(now, out);  // RULES3: All Random's humans, before the draft looks at their locks
      if (draftPending_ && DraftReady(now)) RunDraft(now, out);  // BOTDRAFT
      for (auto& kv : players_) {
        Player& p = kv.second;
        if (!p.scripted || (p.rec.flags & kRecordShaperLocked)) continue;
        if (p.plan.draft && draftPending_) continue;  // BOTDRAFT: waits for the humans
        const uint64_t base = p.plan.draft ? static_cast<uint64_t>(draftAt_) : phaseStart_;
        const uint64_t pickAt = base + static_cast<uint64_t>(std::max(0, p.plan.pickMs));
        const uint64_t lockAt = base + static_cast<uint64_t>(std::max(0, std::max(p.plan.pickMs, p.plan.lockMs)));
        if (!p.planPicked && p.plan.noun && t >= pickAt) {
          p.planPicked = true;
          Pick(kv.first, p.plan.noun, out);
          if (p.plan.draft) AnnounceDraftRole(kv.first, out);
        }
        if (t >= lockAt) Lock(kv.first, false, out);
      }
      bool all = true;
      for (const auto& kv : players_) all = all && (kv.second.rec.flags & kRecordShaperLocked);
      if (all) {
        Enter(2, now, now, out);
        again = true;
      } else if (t >= phaseEnd_) {
        // BOTDRAFT: the humans' records first, then the draft (it sees their shapers), then the drafted bots
        for (auto& kv : players_)
          if (!(kv.second.rec.flags & kRecordShaperLocked) && !(kv.second.scripted && kv.second.plan.draft))
            Lock(kv.first, false, out);
        if (draftPending_) RunDraft(now, out);
        for (auto& kv : players_) {
          Player& p = kv.second;
          if (p.rec.flags & kRecordShaperLocked) continue;
          if (p.plan.draft && !p.planPicked && p.plan.noun) {
            p.planPicked = true;
            Pick(kv.first, p.plan.noun, out);
            AnnounceDraftRole(kv.first, out);
          }
          Lock(kv.first, false, out);
        }
        Enter(2, static_cast<int64_t>(phaseEnd_), now, out);
        again = true;
      }
    } else if (phase_ == 2) {
      bool humans = true, all = true;
      for (const auto& kv : players_)
        if (kv.second.Acting()) humans = humans && (kv.second.rec.flags & kRecordRoleLocked);
      if (humans) LockFollowerRoles(out);
      for (const auto& kv : players_) all = all && (kv.second.rec.flags & kRecordRoleLocked);
      if (all) {
        Enter(3, now, now, out);
        again = true;
      } else if (t >= phaseEnd_) {
        LockFollowerRoles(out);
        Enter(3, static_cast<int64_t>(phaseEnd_), now, out);
        again = true;
      }
    } else if (phase_ == 3) {
      bool humans = true;
      for (const auto& kv : players_)
        if (kv.second.Acting()) humans = humans && kv.second.skinFinal;
      if (humans) {
        Reveal(now, now, out);
      } else if (t >= phaseEnd_) {
        Reveal(static_cast<int64_t>(phaseEnd_), now, out);
      }
    }
  }
  if (now >= nextRepeat_) {
    for (const auto& kv : players_)
      if (kv.second.TakesPhase(phase_, guard_)) SendPhase(kv.second.conn, true, out);
    for (const auto& kv : observers_)
      if (kv.second.Receives()) SendPhase(kv.first, true, out);
    nextRepeat_ = now + 1000;
  }
}

void ShaperSelect::OnReady(ConnId conn, int64_t serverMs, ISender& out) {
  Player* p = ByConn(conn);
  if (!p) {
    Logf("%s    shaper select: C8 02 from a connection without a player; ignored", Clock().c_str());
    return;
  }
  Advance(serverMs, out);
  p->ready = true;
  p->readyAt = serverMs;  // REJOINSS: its shaper select movie loads from now on
  p->uiUp = false;
  const uint8_t index = p->rec.index;
  out.Send(conn, BuildShaperList(p->content.list),
           "shaper select: list of player " + std::to_string(index) + " (" +
               std::to_string(p->content.list.size()) + " entries)");
  for (const auto& kv : players_) {
    if ((phase_ != 4 && kv.second.team != p->team) || !p->Knows(kv.first)) continue;
    const ShaperRecord& r = kv.second.rec;
    char what[120];
    std::snprintf(what, sizeof what, "shaper select: current record %u (shaper %s, skin %s, role %u, flags 0x%x)",
                  r.index, NounText(r.shaper).c_str(), NounText(r.skin).c_str(), r.role, r.flags);
    out.Send(conn, BuildShaperRecord(r), what);
  }
  p->pagesSent.clear();  // M45: this client's shaper select starts without a list
  SendPages(*p, out);
  if ((p->rec.flags & kRecordShaperLocked) && phase_ >= 4 && skinsHoldMs_ > 0) {
    // REJOINSS: a returning player's client after the reveal (a rejoin into the running game) gets no skins: no skin
    // page follows (ShaperSelect_SetPhase 0x005201B0 reads them in phase 3 only), and at this moment its movie isn't up
    Logf("%s    shaper select: player %u's client comes in phase %d: no skins (no skin page follows)", Clock().c_str(),
         index, phase_);
  } else if (p->rec.flags & kRecordShaperLocked) {
    // locked while this client had no shaper select (a late C8 02, a returning player): its skins before the phase,
    // as C8 0B must come before phase 3 (Q2); REJOINSS: held until its UI is up, and the phase with them
    SendSkins(*p, true, out);
  }
  if (phase_ == 0) {
    Enter(1, serverMs, serverMs, out);  // the first C8 02 starts phase 1 (and sends it to every ready client)
  } else if (!p->skinsHeld) {
    SendPhase(conn, false, out);
  }
  Advance(serverMs, out);
}

void ShaperSelect::OnMessage(ConnId conn, const uint8_t* body, size_t n, int64_t serverMs, ISender& out) {
  Advance(serverMs, out);  // a timer that ran out first decides
  Player* pp = ByConn(conn);
  ShaperSelectRequest r;
  if (!pp || !ParseShaperSelectRequest(body, n, &r)) {
    Logf("%s    shaper select: C8 %s from %s; ignored", Clock().c_str(), Hex(body, n).c_str(),
         pp ? "its player (unknown or short)" : "a connection without a player");
    return;
  }
  Player& p = *pp;
  const uint8_t index = p.rec.index;
  const std::string what = std::string(ShaperRequestName(r.sub)) + " " + NounText(r.id);
  if (r.sub != kShaperHello && r.sub != kShaperReady && !p.uiUp) {
    // REJOINSS: ShaperSelect_Init sends only C8 01 and 02 before the movie loads; anything else comes from its UI
    p.uiUp = true;
    ReleaseSkins(p, "its client's UI is up: its first C8 after its C8 02", out);
  }
  switch (r.sub) {
    case kShaperHello:
    case kShaperReady:  // the session hands C8 02 to OnReady
      break;
    case kShaperRequest: {
      const char* why = phase_ != 1                                ? "not in phase 1"
                        : (p.rec.flags & kRecordShaperLocked)      ? "the shaper is locked"
                        : HeldByTeammate(index, r.id)              ? "a teammate holds it"
                        : !Selectable(index, r.id)                 ? "not selectable (not in the list, unowned or hidden)"
                                                                   : nullptr;
      if (why) {
        out.Send(conn, BuildShaperRequestResult(r.id, false),
                 "shaper select: request " + NounText(r.id) + " refused (" + why + ")");
        break;
      }
      p.rec.shaper = p.rec.skin = r.id;
      SendRecord(index, out);
      out.Send(conn, BuildShaperRequestResult(r.id, true), "shaper select: request " + NounText(r.id) + " accepted");
      SendPages(p, out);  // M45: this shaper's own pages and the shared ones, long before its lock as a rule
      break;
    }
    case kShaperLockIn:
      if (phase_ == 1 && !(p.rec.flags & kRecordShaperLocked)) {
        if (r.id != p.rec.shaper)
          Logf("%s    shaper select: player %u locks %s; its record holds %s", Clock().c_str(), index,
               NounText(r.id).c_str(), NounText(p.rec.shaper).c_str());
        Lock(index, true, out);
      } else if (phase_ <= 2 && p.pagesHeld) {  // M45: locked just now by the timer: the answer comes with the phase
        p.answerOwed = true;
      } else if (phase_ <= 2) {  // locked meanwhile (the timer): the UI still waits for the answer, never 00
        out.Send(conn, BuildShaperLockResult(p.rec.shaper), "shaper select: lock answer (already locked) " +
                                                                NounText(p.rec.shaper));
        ClientAhead(p, 2, "its lock-in answered");
      } else {
        Refuse(index, what.c_str(), "after phase 2");
      }
      break;
    case kShaperPreferredRole:
      if (r.role >= kNumRoles || phase_ < 1 || phase_ > 3) {
        Refuse(index, "preferred role", r.role >= kNumRoles ? "no such role" : "wrong phase");
        break;
      }
      p.preferredRoles ^= static_cast<uint8_t>(1u << r.role);
      SendRoleToggle(index, r.role, out);
      break;
    case kShaperSelectRole:
      if (r.role >= kNumRoles || phase_ < 1 || phase_ > 2 || (p.rec.flags & kRecordRoleLocked)) {
        Refuse(index, "role", r.role >= kNumRoles ? "no such role" : "wrong phase or role locked");
        break;
      }
      // BOTDRAFT: the client sends one by itself on entering its phase 2 (the record's role); a change, or any later
      // one, is the player's own choice
      ++p.roleCards;
      if (p.rec.role != r.role || p.roleCards > 1) p.roleCard = r.role;
      if (p.rec.role != r.role) {
        p.rec.role = r.role;
        SendRecord(index, out);
      }
      break;
    case kShaperLockRole:
      // the client entered phase 3 when it sent this from its role page (ShaperSelect_LockInPerksAndRoles 0x00521140),
      // accepted or not
      if (phase_ >= 2 || p.clientPhase >= 2) ClientAhead(p, 3, "its C8 08 sent");
      if (r.role >= kNumRoles || phase_ < 2 || phase_ > 3 || (p.rec.flags & kRecordRoleLocked)) {
        Refuse(index, "lock role", r.role >= kNumRoles ? "no such role" : "wrong phase or role locked");
        break;
      }
      p.rec.role = r.role;
      p.rec.flags |= kRecordRoleLocked;
      SendRecord(index, out);
      break;
    case kShaperPerkPage: {
      auto pg = std::find_if(p.content.pages.begin(), p.content.pages.end(),
                             [&](const PerkPage& x) { return x.id == r.id; });
      // D3-perks (d3perks_run1): the client sends C8 0A whenever its loadout drop-down selects a page, also at once on
      // our C8 09 (phase 1: its preselection) and on entering phase 2, not only before 08: so phases 1-3, until the
      // role lock
      const bool listed = Contains(p.content.PagesFor(PagesShaper(p)), r.id);  // M45
      if (phase_ < 1 || phase_ > 3 || (p.rec.flags & kRecordRoleLocked) || !listed) {
        Refuse(index, what.c_str(),
               pg == p.content.pages.end() ? "not one of its pages"
               : !listed                   ? "another shaper's page"
                                           : "wrong phase or role locked");
        break;
      }
      p.rec.page = pg->id;  // record bytes 10-13 (read by nothing); goes out with the role lock that follows
      p.pageVersion = pg->version;
      break;
    }
    case kShaperSelectSkin:
    case kShaperLockSkin: {
      // phase 3, or already its client's own phase 3 (its role locked while the others still choose theirs): the
      // client sends its preselected skin on entering phase 3 and the player may click skins there
      const bool skinPhase = phase_ == 3 || (phase_ == 2 && guard_ && p.clientPhase >= 3);
      if (!skinPhase || p.skinFinal || !Contains(p.content.SkinsFor(p.rec.shaper), r.id)) {
        Refuse(index, what.c_str(), !skinPhase ? "not in phase 3" : p.skinFinal ? "skin locked" : "not in its skins");
        break;
      }
      p.skinChosen = true;
      if (r.sub == kShaperLockSkin) p.skinFinal = true;
      if (p.rec.skin != r.id) {
        p.rec.skin = r.id;
        SendRecord(index, out);
      }
      break;
    }
    case kShaperSelectVanity: {
      const std::vector<uint32_t>& owned = r.kind == kVanityWard ? p.content.wards : p.content.announcers;
      if (r.kind > kVanityAnnouncer || phase_ < 1 || phase_ > 3 || (!owned.empty() && !Contains(owned, r.id))) {
        Refuse(index, what.c_str(), r.kind > kVanityAnnouncer ? "no such kind" : "wrong phase or not owned");
        break;
      }
      (r.kind == kVanityWard ? p.ward : p.announcer) = r.id;
      out.Send(conn, BuildVanity(r.kind, r.id),
               std::string("shaper select: ") + (r.kind == kVanityWard ? "ward " : "announcer ") + NounText(r.id));
      break;
    }
    default:
      break;
  }
  Advance(serverMs, out);
  LogClientAhead(p);
}

void ShaperSelect::Tick(int64_t serverMs, ISender& out) { Advance(serverMs, out); }

void ShaperSelect::Close(ConnId conn) {
  auto ob = observers_.find(conn);
  if (ob != observers_.end()) ob->second.open = false;
  if (Player* p = ByConn(conn)) p->open = false;
}

std::vector<ShaperPick> ShaperSelect::Picks() const {
  std::vector<ShaperPick> out;
  for (const auto& kv : players_) {
    const Player& p = kv.second;
    ShaperPick k;
    k.gameplayIndex = kv.first;
    k.team = p.team;
    k.scripted = p.scripted;
    k.shaper = p.rec.shaper;
    k.skin = p.rec.skin ? p.rec.skin : p.rec.shaper;
    k.role = p.rec.role;
    k.page = p.rec.page;
    k.pageVersion = p.pageVersion;
    if (k.page)
      for (const PerkPage& pg : p.content.pages)
        if (pg.id == k.page) {
          k.loadout = pg.attributes;
          k.modifiers = pg.modifiers;
          break;
        }
    k.ward = p.ward;
    k.announcer = p.announcer;
    out.push_back(k);
  }
  return out;
}

std::string ShaperSelect::Describe() const {
  const std::string obs =
      observers_.empty() ? std::string() : "; " + std::to_string(observers_.size()) + " observer(s)";  // B15b
  if (phase_ == 0) return "shaper select waiting for C8 02" + obs;
  std::string s = "shaper select phase " + std::to_string(phase_) + obs;
  if (phase_ == 4) {
    s += "; picks";
    for (const ShaperPick& k : Picks()) {
      s += " " + std::to_string(k.gameplayIndex) + "=" + NounText(k.shaper) + "/" + NounText(k.skin) + " r" +
           std::to_string(k.role);
      if (k.page) s += " p" + NounText(k.page);
    }
  }
  return s;
}

}  // namespace gms
