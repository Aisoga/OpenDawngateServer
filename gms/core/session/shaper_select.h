// ShaperSelect (gms/core/session, D3-core): the match-wide shaper select the GMS drives between EnterPreGameFlow and
// C0 01, as docs/GMS_PROTOCOL.md *Shaper select (D2c, D3-static)* specifies it (the GMS's handling and validation of
// every client message, the phases and timers, the order rules, 1 to 10 players) and *Script B (final)* plays it.
// Owned by GmsSession (one per match); engine-free and transport-free: it sends through ISender and takes the server
// clock (the ClockSync clock, ms) as an argument, so tests drive it with synthetic times.
//
// The sequence (GMS_PROTOCOL.md *Phases, timers and the GMS's sequence*):
//   C8 02 from a client   -> its list (C8 02), its team's current records (C8 03), its perk pages (C8 09, if any), the
//                            current phase (C8 01). The first C8 02 starts phase 1.
//   phase 1 (pick)        ends when every record is locked, or at the timer: the GMS then locks every unlocked record
//                            (0 = the first selectable entry no teammate holds, -1 = a random one) and sends C8 0B to
//                            each such human (no C8 05: it didn't ask).
//   phase 2 (role, perks) ends when every record has its role locked, or at the timer. Scripted players (and humans
//                            without a connection) lock their role once every connected human has locked its own.
//   phase 3 (skin)        ends when every connected human has sent C8 0D, or at the timer: a player's skin is then its
//                            last C8 0C/0D, else its saved skin (if owned), else the shaper's default skin.
//   phase 4 (reveal)      at once: C8 01 ... 04 to all, then each client gets the other team's records. Revealed();
//                            the picks are final. Done() after RevealTime.
// A timer-ended phase's successor starts at the old end (not at the tick that noticed it), so the ends are exact.
// Records go to the player's team in phases 1-3 and to everyone in phase 4; a shaper is unique within a team only.
// Every C8 04 is answered (00 when refused: the client's UI waits for it); C8 05 is answered 01 only (00 asserts in the
// client); the current C8 01 is repeated every second to every client in shaper select, except to a client that moved
// ahead by itself (its lock-in answered, or its C8 08 sent, while the others still choose): a C8 01 of an earlier
// phase would take it back there. Messages in the wrong phase or for a locked part are ignored and logged.
// Several humans (G3a): a client has a record only for the players its simulator had when it opened shaper select
// (HelloPlayer and PlayerJoined before B6); a record or role toggle for any other index asserts in the client
// ("Using invalid player index"). So with SetKnown a client gets records and toggles only of the indices it knows.
// Players are kept by gameplay index: a human whose connection ended keeps its record and gets the automatic picks,
// and the same index on a new connection (the session's RejoinMap keeps a returning user's index) continues it.
// Observers (B15b; docs/GMS_PROTOCOL.md *Spectators on the match host (B15b)*): a spectator's connection has no record
// and picks nothing. Its client creates the players' records like any client, sends C8 01 but no C8 02
// (ShaperSelect_Init 0x00524620 skips GameClient_SendShaperSelectReady for an observer) and draws both teams in every
// phase (ShaperSelect_RefreshPlayerSlots 0x0051F050: no blind pick for an observer), so from its C8 01 it gets every
// record it knows, every change of any team, the phases and their repeats, and the role toggles.
#pragma once

#include <cstdint>
#include <functional>
#include <map>
#include <random>
#include <set>
#include <string>
#include <vector>

#include "core/net/endpoint.h"
#include "core/protocol/messages.h"
#include "core/protocol/shaper_select.h"

namespace gms {

class ISender;  // core/session/match.h

// What a GMS-scripted player (or bot) does in shaper select. Times count from the start of phase 1.
struct ShaperPickPlan {
  uint32_t noun = 0;   // its pick (C8 03 to its team at pickMs); 0 = none (the lock takes the first free entry),
                       // kNounRandom = random at the lock
  int pickMs = 2000;
  int lockMs = 4000;   // locked at max(pickMs, lockMs)
  uint8_t role = 0;    // its intention: shown from the start (record, and a preferred-role toggle when phase 2 begins);
                       // locked once every connected human has locked its role, or at the phase-2 timer
  uint8_t altRoles = 0;  // roles (bit per role) it may take instead when its teammates already fill `role`
  // BOTDRAFT: no pick of its own yet: its record stays empty ("selecting", no role) until the match's draft
  // (ShaperSelectConfig::draft) gives it its noun, role and altRoles; pickMs/lockMs then count from the draft
  bool draft = false;
};

// BOTDRAFT: what the draft learns of a human (any player that isn't scripted): its record's shaper (0 = none yet), its
// preferred-role toggles (C8 06, bit per role) and the role card it chose on its own role page (-1 = none: a C8 07
// that changed its record's role, or any C8 07 after the first one, which the client sends by itself).
struct ShaperDraftHuman {
  uint8_t gameplayIndex = 0;
  uint8_t team = 0;
  uint32_t shaper = 0;
  uint8_t preferredRoles = 0;
  int roleCard = -1;
};
struct ShaperDraftBot {
  uint8_t gameplayIndex = 0;
  uint8_t team = 0;
};
// The draft's answer per bot: its shaper (a default-skin Noun) and its role; a bot without an answer takes the first
// free entry at its lock.
struct ShaperDraftPick {
  uint8_t gameplayIndex = 0;
  uint32_t noun = 0;
  uint8_t role = 0;
  uint8_t altRoles = 0;
};
using ShaperDraftFn =
    std::function<std::vector<ShaperDraftPick>(const std::vector<ShaperDraftHuman>&, const std::vector<ShaperDraftBot>&)>;

struct PerkPage {
  uint32_t id = 0;       // the loadout manager's page id (page +8): the store's SUMM.PID
  uint32_t version = 0;  // its Blaze VERS: mLoadoutVersion
  // D3-perks: the stats the page gives (createGame's perkPages, summed by dgserver as LoadoutManager_ComputePageStats
  // does): the pre-game loadout C0 02's entries and the server player's loadout
  std::vector<LoadoutAttribute> attributes;
  std::vector<uint32_t> modifiers;  // the passive modifiers' ability ids (SPID: FNV-1 of the lower-cased Lua name)
  uint32_t shaper = 0;  // M45: the shaper (its default-skin Noun) whose own page this is; 0 = every shaper's
};

// What one player may choose from (createGame's content later, D3-live step 4; gms_script's options now).
struct ShaperContent {
  std::vector<ShaperListEntry> list;                // C8 02; a human's must not be empty (the client asserts n > 0)
  std::map<uint32_t, std::vector<uint32_t>> skins;   // default-skin Noun -> its owned skins; C8 0B = the default
                                                     // skin first, then these (an absent shaper: the default only)
  std::vector<PerkPage> pages;                       // C8 09 (B7c), PagesFor's; none = no C8 09
  std::vector<uint32_t> wards, announcers;           // owned vanity assets; an empty list accepts any (C8 0E)
  std::map<uint32_t, uint32_t> savedSkins;           // USET SKIN_0x<catalogID>, keyed by the default-skin Noun

  // The C8 0B list for a shaper: the shaper (its default skin) first, then its other owned skins.
  std::vector<uint32_t> SkinsFor(uint32_t shaper) const;
  // M45: the C8 09 list while the player has this shaper (0 or Random: none yet): the shaper's own pages, then the ones
  // for every shaper; at most the 255 its count byte holds.
  std::vector<uint32_t> PagesFor(uint32_t shaper) const;
  bool HasOwnPages() const;  // M45: some page is one shaper's own, so the list depends on the shaper
};

struct ShaperSelectPlayer {
  uint8_t gameplayIndex = 0;
  uint8_t team = kTeamBlue;
  bool scripted = false;  // no connection: picks by `plan`; a human otherwise (bound by index at HelloReq)
  ShaperPickPlan plan;
  ShaperContent content;  // a scripted player with an empty list may take any shaper no teammate holds
  // RULES3 (All Random): a human whose list is the shaper the server rolled for it: its record is locked to that shaper
  // as soon as its client's shaper select UI is up (ShaperSelectConfig::lockAtOnceAnswer says how), not at its lock-in.
  bool lockAtOnce = false;
  // DRAFT3: a human's declared role (startGame's roster `role`, the draft's), 0-3; -1 = none. It is the human's record
  // role from the start (C8 03 byte 9, in its team's records at its C8 02), so its client opens the role page with that
  // role card selected: on entering phase 2 ShaperSelect_SetPhase 0x005201B0 selects (SetActiveRole) and sends (C8 07)
  // the first of the slot's preferred roles, or the record's role when the player ticked none. The player can still
  // pick another role card (C8 07), as always until its role lock. The bots' draft counts it as the role the human
  // said (ShaperDraftHuman::roleCard). Ignored for a scripted player (its plan has its role).
  int presetRole = -1;
};

// IMatch::ShaperSelectSetup fills this in.
struct ShaperSelectConfig {
  ShaperSelectTimers timers;
  uint32_t seed = 1;            // the Random picks' generator (std::mt19937)
  ShaperContent humanDefault;   // for a human whose gameplay index has no entry in `players`
  std::vector<ShaperSelectPlayer> players;
  // No C8 01 of an earlier phase to a client that moved ahead by itself (Player::clientPhase); false = every repeat to
  // everyone, as before (the host's [host] shaper_phase_guard=0, to see the old behaviour).
  bool clientPhaseGuard = true;
  // REJOINSS: how long a late client's skins (C8 0B: a returning player's or a late C8 02's, its shaper locked already)
  // wait for its shaper select movie. ShaperSelect_HandleGmsMessage 0x00521B50 hands C8 0B to ShaperSelect_RefreshSkins
  // 0x0051E070, which calls through the movie's SkinData object (+0x16F8) without a check; that object exists only once
  // ShaperSelect_OnMovieLoaded 0x00523850 has run, after the client's C8 01/02 (ShaperSelect_Init sends them at once).
  // So the skins (and the phase, which needs them in phase 3) wait until the client's first other C8 message (its UI is
  // up) or this many ms after its C8 02; from phase 4 on none are sent (no skin page follows). 0 = the old behaviour:
  // at once at its C8 02 (a C8 0B there crashed a rejoining client).
  int lateSkinsHoldMs = 3000;
  // M45: how long after a new C8 09 the client may enter phase 2. Its shaper select takes the list into the drop-down on
  // its next frame (0x00519800), and on entering phase 2 it looks the shaper's saved loadout up there; so a lock that
  // brings another list (Random, the phase-1 timer) holds its answer and the phase back this long. 0 = no hold.
  int pagesHoldMs = 200;
  // BOTDRAFT (a custom game's bots pick after the humans): called once in phase 1 for the scripted players whose plan
  // says `draft`, when every connected human has locked its shaper and has said its role (preferred-role toggles or a
  // role card) or draftGraceMs passed since the last of those locks; at the phase-1 timer at the latest (after the
  // timer's locks of the humans). Unset: such players pick nothing (the lock takes the first free entry).
  ShaperDraftFn draft;
  int draftGraceMs = 10000;
  // RULES3: a lockAtOnce human's lock is a lock-in the GMS made for it: the record (C8 03, locked) to its team, its skins
  // (C8 0B), and with this the lock answer (C8 05 <shaper> 01, which takes its client into phase 2 as its own lock-in
  // would); false = no answer, the client stays in phase 1 until the match's phase 2. It waits for the client's UI (its
  // first C8 after C8 02, or lateSkinsHoldMs, at least kLockAtOnceWaitMs, after its C8 02): before the movie has loaded
  // the client drops a phase change and the skins would crash it (REJOINSS).
  bool lockAtOnceAnswer = true;
  // DRAFT3: and never before this many ms after its C8 02, even with its UI up. A lock answer that comes too soon (its
  // first C8 0A follows its C8 02 by 0.2-0.3 s) races the client's first slot refresh: entering phase 2,
  // ShaperSelect_SetPhase 0x005201B0 finds no slot of its own player yet, so it selects no role card (an empty role
  // page, no card lit) and sends no C8 07 (about half of the lock-at-once runs before DRAFT3). Its own lock-in, seconds
  // later, never missed. 0 = the old behaviour (at its first C8 after C8 02).
  int lockAtOnceMinMs = 2000;
  // MODES0 (for Army and Clone Pick, M30): one shaper may be held by several players of a team. EA's game never allowed
  // it (the client greys out a teammate's shaper itself, 0x0051A872); with this the host doesn't either refuse a click
  // on a teammate's shaper (C8 04 "a teammate holds it"), skip it in a lock's free entries or move a lock off it.
  bool teamDuplicates = false;
};
constexpr int kLockAtOnceWaitMs = 3000;

// A player's result (phase 4), in gameplay-index order.
struct ShaperPick {
  uint8_t gameplayIndex = 0;
  uint8_t team = 0;
  bool scripted = false;
  uint32_t shaper = 0;  // the shaper (its default skin Noun)
  uint32_t skin = 0;    // the chosen skin Noun: mpNounDef
  uint8_t role = 0;
  uint32_t page = 0, pageVersion = 0;  // mLoadoutID / mLoadoutVersion (0 = no perk page)
  uint32_t ward = 0, announcer = 0;    // 0 = the default
  uint32_t status = 0;  // the player's mStatus, 0x100 included: filled in by GmsSession before IMatch::OnShaperPicks
  // D3-perks: the page's stats (its PerkPage's attributes and modifiers; empty without a page)
  std::vector<LoadoutAttribute> loadout;
  std::vector<uint32_t> modifiers;
};
// D3-perks: the pre-game loadout C0 02 of a pick with a perk page (its stats; GMS_PROTOCOL.md *Pre-game `02`*), sent
// to every client that has the player, after the reveal's update and before C0 01. Empty Bytes without a page.
Bytes RevealLoadout(const ShaperPick& p);
// D3-perks: the page's server-side effect (GMS_PROTOCOL.md *Perk pages in shaper select (D3-perks)*). The shared
// attribute code adds the server player's loadout entries of op Add to its creature's attributes
// (AttributeData_ComputePlayerAttribute 0x008D8180 asks LabsPlayer_GetLoadoutAttribute 0x00914890 for op 1 only), so the
// host writes every entry into the player's loadout as the client's C0 02 handler does; nothing reads the other ops, so
// those the host adds to the creature as attribute modifiers with their op [assumed: the stripped server applied them].
constexpr uint8_t kLoadoutOpReadByPlayer = 1;  // nAttributeOp.kAdd
std::vector<LoadoutAttribute> LoadoutCreatureModifiers(const std::vector<LoadoutAttribute>& attributes);
// D3c: the page's modifiers a respawn activates again: those of the page
// (in its order, each once) that the creature no longer holds. 17 of the 18 perk modifiers end OnAgentDestroyed and
// survive a death (their own OnRevive restarts their children), so they are still `active` and stay as they are;
// modifier_PerkHandler_ProtectDistantAllies ends OnAgentDeath (its aura stops while its holder is dead) and comes back,
// as the host's passives do (passives.h) [assumed: the stripped player hook 0x009A3F00 that GameObject_OnRevived calls].
std::vector<uint32_t> PageModifiersToRenew(const std::vector<uint32_t>& page, const std::vector<uint32_t>& active);
// WARDSKIN: whether an asset of that name may be a player's vanity asset of `kind` (C8 0E): a ward skin is a Noun named
// wardskin_* (the 28 of build 854, wardskin_default.Noun the default; ability_Item_Ward creates the object
// nPlayer.GetWardAsset gives it, so anything else would put another object into the world), an announcer pack an
// AnnouncerPack asset. Case-insensitive ("wardSkin_fish.Noun"). The host writes only fitting assets into the server
// player.
bool VanityAssetNameFits(uint8_t kind, const std::string& name);
// The reveal's LabsPlayerGlobalUpdate members for a pick: mStatus, mRole, mpNounDef, plus mLoadoutID/Version with a
// perk page (GMS_PROTOCOL.md *Into the game*, step 1), and their values.
std::vector<int> RevealMembers(const ShaperPick& p);
PlayerGlobalValues RevealValues(const ShaperPick& p);

class ShaperSelect {
 public:
  explicit ShaperSelect(const ShaperSelectConfig& config);

  // A human's connection (HelloReq): its gameplay index and team. Its content is its entry in the config, or the
  // config's humanDefault (a fallback list of alpha.Noun when that is empty: the client asserts on an empty list).
  // An index that has a player already is that player on a new connection (a rejoin): its record stays. G3a: a player
  // new to shaper select after phase 1 gets what the timers gave the others (its shaper locked, from phase 3 its role,
  // at the reveal its skin), without a send: its own client gets the records at its C8 02.
  void AddHuman(ConnId conn, uint8_t gameplayIndex, uint8_t team);
  // The connection ended: the player keeps its record and gets the automatic picks (an observer is forgotten).
  void RemoveHuman(ConnId conn);
  // B15b: a spectator's connection (gameplay index 10-14): an observer, with no record. Nothing goes to it before its
  // C8 01 (OnObserverReady); from then on every record it knows (SetKnown) in every phase, every record change and
  // role toggle of any team, the phases and their one-second repeats, until Close.
  void AddObserver(ConnId conn);
  void OnObserverReady(ConnId conn, int64_t serverMs, ISender& out);
  bool HasObserver(ConnId conn) const;
  // G3a: the gameplay indices the connection's client has records for: its players when it opened shaper select (the
  // session's snapshot at B6). Records (C8 03) and role toggles (C8 06) of other indices don't go to it. Without a
  // call (or after AddHuman) the connection counts as knowing every index, as before G3a.
  void SetKnown(ConnId conn, const std::vector<uint8_t>& indices);
  // The client's C8 02 (its records exist): its list, its team's records, its perk pages, its skins if its shaper is
  // locked already (a late C8 02 or a returning player, Q2), the current phase. Nothing goes to a connection before it.
  // REJOINSS: such skins, and the phase with them, wait for the client's UI (ShaperSelectConfig::lateSkinsHoldMs);
  // from phase 4 on (a rejoin into a running game) no skins go at all.
  void OnReady(ConnId conn, int64_t serverMs, ISender& out);
  // Any other client ShaperSelectMsgs body (after the wire byte).
  void OnMessage(ConnId conn, const uint8_t* body, size_t n, int64_t serverMs, ISender& out);
  // Timers, the scripted players' plans and the one-second repeat.
  void Tick(int64_t serverMs, ISender& out);
  // C0 01 went to this connection: its shaper select is gone; nothing more is sent to it.
  void Close(ConnId conn);

  int Phase() const { return phase_; }  // 0 until the first C8 02, then 1-4
  uint64_t PhaseEnd() const { return phaseEnd_; }
  bool Revealed() const { return phase_ == 4; }
  bool Done(int64_t serverMs) const { return phase_ == 4 && static_cast<uint64_t>(serverMs) >= phaseEnd_; }
  std::vector<ShaperPick> Picks() const;
  const ShaperRecord* Record(uint8_t gameplayIndex) const;  // nullptr for an unknown index
  bool HasHuman(ConnId conn) const;
  // "shaper select phase N", and from phase 4 "; picks 0=<shaper>/<skin> r<role> ..." (the session's state line);
  // B15b: "; N observer(s)" when there are any.
  std::string Describe() const;

 private:
  // B15b: a spectator's connection.
  struct Observer {
    bool ready = false;  // its C8 01 arrived
    bool open = true;    // not closed by C0 01
    bool knowsAll = true;
    std::set<uint8_t> knows;
    bool Receives() const { return ready && open; }
    bool Knows(uint8_t index) const { return knowsAll || knows.count(index) != 0; }
  };
  std::map<ConnId, Observer> observers_;

  struct Player {
    uint8_t team = kTeamBlue;
    bool scripted = false;
    ShaperPickPlan plan;
    ShaperContent content;
    ShaperRecord rec;
    ConnId conn = 0;
    bool bound = false;  // a human with a connection
    bool ready = false;  // its C8 02 arrived
    bool open = true;    // not closed by C0 01
    bool gone = false;   // its connection ended
    bool planPicked = false;
    bool skinChosen = false;
    bool skinFinal = false;
    uint8_t preferredRoles = 0;  // C8 06 toggles, one bit per role
    int roleCards = 0;           // BOTDRAFT: its C8 07s so far
    int roleCard = -1;           // BOTDRAFT: the role card it chose (ShaperDraftHuman::roleCard)
    uint32_t pageVersion = 0;
    uint32_t ward = 0, announcer = 0;
    bool knowsAll = true;        // G3a: no SetKnown yet: every index counts as known
    std::set<uint8_t> knows;     // G3a: the indices its client has records for (SetKnown)
    // The phase its client shows by itself: the client enters phase 2 on our C8 05 ... 01 and phase 3 when it sends
    // C8 08, before the match's phase follows (the other players haven't locked yet). ShaperSelect_HandleGmsMessage
    // 0x00521B50 takes any other phase in a C8 01 as a phase change, and ShaperSelect_SetPhase 0x005201B0 has no
    // guard against going back, so a phase-1 repeat would reopen the shaper list of a locked player (and a phase-2
    // repeat the role page of a role-locked one). Phase messages behind it are therefore not sent to it.
    int clientPhase = 1;
    const char* aheadWhy = "";
    int aheadLogged = 0;
    // REJOINSS (ShaperSelectConfig::lateSkinsHoldMs): its client's UI is up (a C8 other than 01/02 came since its C8
    // 02), when its C8 02 came, and whether its skins (and with them its phase messages) wait for that UI.
    bool uiUp = false;
    int64_t readyAt = 0;
    bool skinsHeld = false;
    // M45 (ShaperSelectConfig::pagesHoldMs): the C8 09 list its client has and when it went out; whether phase 2 waits
    // for the client's drop-down to take it, and whether the lock's answer is still owed then.
    std::vector<uint32_t> pagesSent;
    int64_t pagesAt = 0;
    bool pagesHeld = false;
    bool answerOwed = false;
    bool lockAtOnce = false;  // RULES3 (ShaperSelectPlayer::lockAtOnce)
    bool Acting() const { return !scripted && bound && !gone; }  // a connected human: acts for itself
    bool Receives() const { return Acting() && ready && open; }
    bool TakesPhase(int phase, bool guard) const {
      return Receives() && !skinsHeld && !pagesHeld && (!guard || clientPhase <= phase);
    }
    bool Knows(uint8_t index) const { return knowsAll || knows.count(index) != 0; }
  };

  Player* ByConn(ConnId conn);
  bool HeldByTeammate(uint8_t index, uint32_t noun) const;
  bool Selectable(uint8_t index, uint32_t noun) const;
  std::vector<uint32_t> FreeEntries(uint8_t index) const;
  uint32_t Resolve(uint8_t index);
  void Pick(uint8_t index, uint32_t noun, ISender& out);
  void Lock(uint8_t index, bool answer, ISender& out);
  void SendRecord(uint8_t index, ISender& out);
  static uint32_t PagesShaper(const Player& p);
  void SendPages(Player& p, ISender& out);
  void AnswerLock(Player& p, ISender& out);
  void ReleasePages(Player& p, ISender& out);
  void SendPhase(ConnId conn, bool quiet, ISender& out);
  void Enter(int phase, int64_t at, int64_t now, ISender& out);
  void Reveal(int64_t at, int64_t now, ISender& out);
  void LockFollowerRoles(ISender& out);
  void AnnounceFollowerRoles(ISender& out);
  void SendRoleToggle(uint8_t index, uint8_t role, ISender& out);
  void Advance(int64_t now, ISender& out);
  void Refuse(uint8_t index, const char* what, const char* why) const;
  void ClientAhead(Player& p, int phase, const char* why);
  void LogClientAhead(Player& p);
  void SendSkins(Player& p, bool mayHold, ISender& out);
  bool DraftReady(int64_t now) const;
  void RunDraft(int64_t now, ISender& out);
  void AnnounceDraftRole(uint8_t index, ISender& out);
  void ReleaseSkins(Player& p, const char* why, ISender& out);

  ShaperSelectTimers timers_;
  bool guard_ = true;  // ShaperSelectConfig::clientPhaseGuard
  int skinsHoldMs_ = 3000;  // ShaperSelectConfig::lateSkinsHoldMs
  int pagesHoldMs_ = 200;   // ShaperSelectConfig::pagesHoldMs
  int64_t now_ = 0;         // the server ms of the latest call (Lock's skins compare against a C8 02's time)
  ShaperContent humanDefault_;
  std::map<uint8_t, Player> players_;  // by gameplay index (the order of every pass)
  std::mt19937 rng_;
  int phase_ = 0;
  uint64_t phaseStart_ = 0, phaseEnd_ = 0;
  int64_t nextRepeat_ = 0;
  // BOTDRAFT
  ShaperDraftFn draftFn_;
  int draftGraceMs_ = 10000;
  bool draftPending_ = false;
  int64_t draftAt_ = 0;
  int64_t lastHumanLock_ = 0;
  bool lockAtOnceAnswer_ = true;  // RULES3
  int lockAtOnceMinMs_ = 2000;     // DRAFT3
  bool teamDuplicates_ = false;    // MODES0
  void LockAtOnce(int64_t now, ISender& out);
};

}  // namespace gms
