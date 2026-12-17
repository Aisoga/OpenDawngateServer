// A pause for custom and practice matches (PAUSE1).
// Engine-free, like the surrender vote: the host (gms/engine, gms_host.cpp) feeds it the seats, the players' requests
// (CD 00 xx) and the time; it hands back the CD 01 codes to send to every connection, whether to freeze or release the
// server simulator's clock (GameTimeManager_SetSimTimePaused 0x008F9AE0), and the events dgserver turns into System
// chat lines (the control message pauseEvent).
//
// The message (PauseMsgs id 76, wire 0xCD):
//   client -> GMS   CD 00 <flags>   GameClient_SendPauseToggle 0x006B54D0 (flags unchanged: one toggle request) or the
//                                   Game Tips' request API (flags changed: a tip opened or closed; OnMessage)
//   GMS -> client   CD 01 <code>    the client stores the raw byte (sim +0x1F, FUN_008EEFB0) and pauses or resumes
//                                   only when `code != 0` changes (GameClient_SetPaused 0x006A3EA0): every non-zero
//                                   code keeps a stock client paused, 0 resumes it. The codes beyond 1 are for the
//                                   client patch's paused line (PAUSE2), read from the same byte.
//
// The codes (the table the host and the client patch share):
//   0x00 running            0x01 paused (no team named: a solo practice)
//   0x02 paused by team 1   0x03 paused by team 2 (team 1 = Mortal, team 2 = Spirit)
//   0x11..0x19 resuming in 1..9 s (0x10 + the seconds left), the clock still frozen; then 0x00
//   anything else: reserved (a stock client stays paused on it).
//
// The rules:
//   - custom and practice games only: a matchmade game refuses every request; a spectator (gameplay index 10 and up)
//     can't pause; a bot never asks; requests count only while the match runs (after the first EnterGame, before the
//     end);
//   - perTeam pauses per team per match (3; the operator's setting); a solo practice (a practice game with one human)
//     has no limit;
//   - while paused, a player of the pausing team may resume at once, a player of the other team after otherAfterS
//     (60 s) of the pause; a solo practice has no other team of players;
//   - a pause ends by itself after maxS (300 s; 0 = never);
//   - a resume (asked or by itself) counts down countdownS (3) seconds with the clock still frozen: CD 01 13, 12, 11
//     a second apart, then CD 01 00 and the clock runs; a request during the countdown is refused;
//   - the match's end while paused releases the clock at once.
// The rules' own clock (RuleClockS) is the host's wall time minus the frozen time (a pause or a tip's hold): the host
// gives it to the rules that count wall time (the surrender vote, the team-left watch), so a pause holds their timers.
//
// A Game Tip's hold (GUIDED2), the second reason to freeze the clock: in a solo practice (a practice game with exactly
// one human seat) an open tip holds the match, as the original server did. The client's tip API sends CD 00 <flags>
// when its request flags change (a tip opens: 01, it closes: 00) and greys its own screen meanwhile (PausedFX); a flags
// change to non-zero by the solo player holds the match, a change to 0 releases it. The hold is no pause: no event for
// dgserver (no chat line), no countdown (code 0x01 while held, 0x00 at once at the release), no pause counted. The
// clock is frozen while either the player's pause or the hold is on, and the code is the player's pause's while that
// runs (paused or counting down), else 0x01 while held, else 0x00: so tip open + Pause key + tip closed stays paused.
// The message with unchanged flags stays the player's toggle, also while a tip is open. A player's pause that ends
// while a tip holds ends without a countdown (the game doesn't run on after it: a countdown on the screen would be
// wrong), and its kResumed event says `held` (the host doesn't report it: "The game runs again" would be wrong too);
// one whose countdown a tip opens into counts on and ends in 0x01. The hold ends at the tip's close, after its limit
// (HoldLimitS: maxS, or kTipHoldMaxS where maxS is 0; always a limit, an abandoned tip must not hold a host for ever;
// that tip then holds no more until it closes), at a disconnect, a rejoin (its flags start at 0), the match's end, or
// when the game stops being a solo practice. The hold doesn't depend on `on`: pause = off switches off the players'
// own pause only (the game's Welcome tip says "While reading a Tip the game is paused", the client greys its screen
// either way, and nobody else is in a solo practice); `tipHold` false ([host] tip_hold=0) switches the hold off.
#pragma once

#include <cstdint>
#include <map>
#include <string>
#include <vector>

#include "core/common/bytes.h"

namespace gms {
namespace pause {

constexpr uint8_t kWire = 0xCD;       // PauseMsgs (id 76)
constexpr uint8_t kKindRequest = 0;   // client -> GMS: CD 00 <flags>
constexpr uint8_t kKindState = 1;     // GMS -> client: CD 01 <code>

// The CD 01 codes (shared with PAUSE2's client patch).
enum Code : uint8_t {
  kCodeRunning = 0x00,
  kCodePaused = 0x01,       // paused, no team named (a solo practice)
  kCodePausedTeam1 = 0x02,  // paused by team 1 (Mortal)
  kCodePausedTeam2 = 0x03,  // paused by team 2 (Spirit)
  kCodeResumeBase = 0x10,   // 0x10 + n: resuming in n seconds (n 1..9), the clock still frozen
};
constexpr int kMaxCountdownS = 9;
// The code of "resuming in n seconds" (n clamped to 1..9).
uint8_t CountdownCode(int n);
// "running", "paused", "paused by team 1", "resuming in 3 s", "reserved 0x05".
std::string CodeName(uint8_t code);

// CD 01 <code>, wire byte first.
Bytes BuildState(uint8_t code);
// True for a player's request: the body after the wire byte starts with kind 0 (CD 00, with or without its flags).
bool IsRequest(const uint8_t* body, size_t n);

enum class GameMode { kPractice, kCustom, kMatchmade };
const char* GameModeName(GameMode m);

// The operator's settings (dgserver --pause*, createGame's pause; [host] test keys over them).
struct Settings {
  bool on = false;          // pausing allowed in this game (dgserver sends false for a matchmade one too)
  int perTeam = 3;          // pauses per team per match (0 = none; a solo practice has no limit)
  double otherAfterS = 60;  // the other team may resume after this much of the pause
  double maxS = 300;        // the pause ends by itself after this long (0 = never)
  int countdownS = 3;       // the countdown before the game runs again (0 = none; at most 9)
  bool tipHold = true;      // GUIDED2: an open Game Tip holds a solo practice, whatever `on` says ([host] tip_hold)
};
// A Game Tip's hold ends by itself after maxS, and after this long where maxS is 0 (never).
constexpr double kTipHoldMaxS = 300;

enum class SeatKind { kHuman, kBot, kSpectator };
constexpr int kFirstSpectatorIndex = 10;  // gameplay indexes 10-14 are a custom game's spectators (B15)

// Why a request was refused (the control's pauseEvent reason, RefusalName).
enum class Refusal {
  kNone,
  kOff,           // "off": pausing is off on this server or in this game
  kMatchmade,     // "matchmade": a matchmade game
  kSpectator,     // "spectator": a spectator (or no seat)
  kNotRunning,    // "notRunning": before the match runs or after its end
  kNoPausesLeft,  // "noPausesLeft": the team has used its pauses
  kTooEarly,      // "tooEarly": the other team's player before otherAfterS (seconds = the wait left)
  kResuming,      // "resuming": the countdown runs already
};
const char* RefusalName(Refusal r);

// What happened (the control's pauseEvent kind, EventName).
enum class EventKind {
  kPaused,          // "paused": index/team paused; left; seconds = the other team's wait (0: may resume at once or
                    // no other team of players); limit = the automatic resume (0 = none)
  kOtherMayResume,  // "otherMayResume": team = the team that may resume now (the other team's wait is over)
  kResuming,        // "resuming": index/team asked to resume; seconds = the countdown (0: none, also while a Game
                    // Tip holds the match)
  kAutoResume,      // "autoResume": the pause reached its limit; seconds = the countdown, limit = the limit
  kCountdown,       // "countdown": seconds = the seconds left (after the first, which kResuming/kAutoResume carry)
  kResumed,         // "resumed": the clock runs; team = the pausing team, left its pauses left, seconds = the pause's
                    // length (rounded), reason "end" when the match's end released it
  kRefused,         // "refused": index/team asked; reason; seconds = the wait left (tooEarly)
};
const char* EventName(EventKind k);

struct Event {
  EventKind kind = EventKind::kPaused;
  int index = -1;   // the player who asked (-1: none)
  int team = 0;     // see EventKind
  int left = -1;    // the pausing (or asking) team's pauses left; -1 = no limit
  int seconds = 0;  // see EventKind
  int limit = 0;    // see EventKind
  Refusal reason = Refusal::kNone;
  bool atEnd = false;  // kResumed: released by the match's end
  bool held = false;   // kResumed: the player's pause is over but a Game Tip still holds the match (GUIDED2): the game
                       // doesn't run yet, so the host logs the event and doesn't report it
};
// "paused: player 0 (team 1), 2 left, other team after 60 s, resumes by itself after 300 s" for the host's log.
std::string Describe(const Event& e);

// A Game Tip's hold (GUIDED2): for the host's log only (never a pauseEvent, so no chat line).
enum class HoldKind {
  kHeld,      // the match is held: index = the solo player
  kReleased,  // the hold ended: why, seconds = its length (rounded)
  kIgnored,   // a tip opened but holds nothing: why
};
enum class HoldWhy {
  kNone,
  kTipOpened,   // "tip opened" (also: a tip open when the match starts to run)
  kTipClosed,   // "tip closed"
  kLimit,       // "limit": the hold reached maxS (the tip stays open on the client)
  kDisconnect,  // "disconnect"
  kRejoin,      // "rejoin": the player is back on a new client, its flags start at 0
  kEnd,         // "end": the match's end (or the match no longer runs)
  kNotSolo,     // "not a solo practice": a custom or matchmade game, two or more humans
  kNotPlayer,   // "not the solo player": a spectator's or a bot's index
  kOff,         // "off": the tips' hold is off ([host] tip_hold=0)
  kNotRunning,  // "not running": before the match runs (it holds once the match runs, if the tip is still open)
  kSpent,       // "limit reached": this tip held its maxS already
};
const char* HoldKindName(HoldKind k);
const char* HoldWhyName(HoldWhy w);
struct HoldEvent {
  HoldKind kind = HoldKind::kHeld;
  int index = -1;
  HoldWhy why = HoldWhy::kNone;
  int seconds = 0;
};
// "held: player 0, tip opened" / "released: player 0, tip closed, after 12 s" / "ignored: player 5, not a solo
// practice" for the host's log.
std::string Describe(const HoldEvent& e);

// What the host does after a call, in order: send each code as CD 01 <code> to every connection; freeze (clock 1) or
// release (clock 0) the server simulator's clock (-1: unchanged); report the events; log the holds.
struct Output {
  std::vector<uint8_t> codes;
  int clock = -1;
  std::vector<Event> events;
  std::vector<HoldEvent> holds;
  bool Empty() const { return codes.empty() && clock < 0 && events.empty() && holds.empty(); }
};

class PauseRules {
 public:
  explicit PauseRules(const Settings& s = Settings(), GameMode mode = GameMode::kPractice);

  // Every seat of the match: a human player (team 1 or 2), a bot, a spectator. Again for the same index (a rejoin)
  // replaces the entry.
  void AddSeat(int index, int team, SeatKind kind);
  // The match runs (the first EnterGame) or no longer (its end: a pause still on is released at once, *out gets the
  // codes and the clock).
  void SetRunning(bool running, double nowS, Output* out);
  // A player's CD 00 <flags>. The client sends it two ways: the Game Tips' request API
  // (FUN_006A3E70) sends it only when its request flags change (a tip opens: 01, it closes: 00; seen in an ordinary
  // practice game, about 1.5 s apart), GameClient_SendPauseToggle (0x006B54D0, PAUSE2's key and button) with the flags
  // unchanged. So a message whose flags equal the player's last ones (0 at the start) is one toggle request
  // (OnRequest): true. One that changes them is a tip's and no request: false; in a solo practice it holds (non-zero)
  // or releases (0) the match (GUIDED2), elsewhere it is logged as ignored (out->holds).
  bool OnMessage(double nowS, int index, uint8_t flags, Output* out);
  // One toggle request of the player with gameplay index `index`.
  void OnRequest(double nowS, int index, Output* out);
  // The player's connection ended (GUIDED2): its tip flags are gone, so its hold ends.
  void OnDisconnect(double nowS, int index, Output* out);
  // Every tick: the other team's wait, the automatic resume, the countdown; the tip hold's limit and a hold a rejoin
  // or a second human ended.
  void Tick(double nowS, Output* out);

  bool Paused() const { return state_ != State::kRunning; }  // the player's pause (paused or counting down)
  bool CountingDown() const { return state_ == State::kCountdown; }
  bool Held() const { return held_; }  // a Game Tip holds the match (GUIDED2)
  bool Frozen() const { return frozen_; }  // the clock is frozen: the player's pause or a tip's hold
  // The code a connection should hold now (a rejoiner's CD 01 after its EnterGame); 0 while running.
  uint8_t CodeNow() const { return code_; }
  // The seconds paused so far in this match (the current pause included; the player's pauses only).
  double PausedTotalS(double nowS) const;
  // The seconds tips held the match (the current hold included).
  double HeldTotalS(double nowS) const;
  int Holds() const { return holds_; }
  // A hold's limit in seconds: maxS, or kTipHoldMaxS where maxS is 0.
  double HoldLimitS() const { return s_.maxS > 0 ? s_.maxS : kTipHoldMaxS; }
  // The seconds the clock stood (a pause or a hold, overlaps once; the current one included).
  double FrozenTotalS(double nowS) const;
  // The rules' clock: nowS minus the frozen time; it stands while paused or held.
  double RuleClockS(double nowS) const { return nowS - FrozenTotalS(nowS); }
  int PausesUsed(int team) const { return team == 1 || team == 2 ? used_[team] : 0; }
  // The team's pauses left; -1 = no limit (a solo practice).
  int PausesLeft(int team) const;
  int Pauses() const { return pauses_; }
  bool Solo() const;
  const Settings& Config() const { return s_; }
  GameMode Mode() const { return mode_; }
  // "pause: running; team 1 1/3 used, team 2 0/3; 2 pause(s), 83.2 s paused" for the state lines.
  std::string Describe(double nowS) const;

 private:
  enum class State { kRunning, kPaused, kCountdown };
  struct Seat {
    int team = 0;
    SeatKind kind = SeatKind::kHuman;
  };
  bool TeamHasHumans(int team) const;
  void Refuse(int index, int team, Refusal why, int seconds, Output* out) const;
  // The countdown the next resume gets: countdownS, 0 while a Game Tip holds the match.
  int CountdownS() const { return held_ ? 0 : s_.countdownS; }
  void StartCountdown(double nowS, Output* out);
  void Resume(double nowS, bool atEnd, Output* out);
  // The player's pause's code; Sync then sends the combined one.
  void SetCode(double nowS, uint8_t code, Output* out);
  // The combined state: the code (the player's pause's, else 0x01 while held, else 0x00) and the clock (frozen while
  // either holds); each pushed to *out only when it changes.
  void Sync(double nowS, Output* out);
  // The solo practice's one human seat (-1: not a solo practice).
  int SoloIndex() const;
  // GUIDED2: hold or release by the solo player's flags, the settings and the match's state; `why` names the cause.
  void UpdateHold(double nowS, HoldWhy why, Output* out);

  Settings s_;
  GameMode mode_;
  std::map<int, Seat> seats_;
  std::map<int, uint8_t> flags_;  // each player's last CD 00 flags (OnMessage)
  bool running_ = false;
  State state_ = State::kRunning;
  uint8_t playerCode_ = kCodeRunning;  // the player's pause's code (0 while it runs)
  uint8_t code_ = kCodeRunning;        // the combined code the connections get
  // GUIDED2: the tip's hold
  bool held_ = false;
  int holdIndex_ = -1;
  double holdAt_ = 0;
  double heldDoneS_ = 0;
  int holds_ = 0;
  int spentIndex_ = -1;              // this player's open tip held its maxS: no hold until it closes (-1: none)
  HoldWhy holdPending_ = HoldWhy::kNone;  // AddSeat ended a hold (a rejoin, a second human): Tick releases it
  bool frozen_ = false;
  double frozenAt_ = 0;
  double frozenDoneS_ = 0;
  int pauseTeam_ = 0;
  double pausedAt_ = 0;
  double countdownAt_ = 0;
  int countdownShown_ = 0;
  bool otherNoticed_ = false;
  double pausedDoneS_ = 0;  // the finished pauses' seconds
  int used_[3] = {0, 0, 0};
  int pauses_ = 0;
};

}  // namespace pause
}  // namespace gms
