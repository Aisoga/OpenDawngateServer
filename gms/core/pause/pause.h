// A pause for custom and practice matches (PAUSE1).
// Engine-free, like the surrender vote: the host (gms/engine, gms_host.cpp) feeds it the seats, the players' requests
// (CD 00 xx) and the time; it hands back the CD 01 codes to send to every connection, whether to freeze or release the
// server simulator's clock (GameTimeManager_SetSimTimePaused 0x008F9AE0), and the events dgserver turns into System
// chat lines (the control message pauseEvent).
//
// The message (PauseMsgs id 76, wire 0xCD):
//   client -> GMS   CD 00 <flags>   GameClient_SendPauseToggle 0x006B54D0; the host takes any CD 00 xx from a player
//                                   as one toggle request and ignores xx (the client's request flags are its own)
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
// The rules' own clock (RuleClockS) is the host's wall time minus the paused time: the host gives it to the rules that
// count wall time (the surrender vote, the team-left watch), so a pause holds their timers.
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
};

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
  kResuming,        // "resuming": index/team asked to resume; seconds = the countdown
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
};
// "paused: player 0 (team 1), 2 left, other team after 60 s, resumes by itself after 300 s" for the host's log.
std::string Describe(const Event& e);

// What the host does after a call, in order: send each code as CD 01 <code> to every connection; freeze (clock 1) or
// release (clock 0) the server simulator's clock (-1: unchanged); report the events.
struct Output {
  std::vector<uint8_t> codes;
  int clock = -1;
  std::vector<Event> events;
  bool Empty() const { return codes.empty() && clock < 0 && events.empty(); }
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
  // (OnRequest), and one that changes them is a tip's and no request: false, nothing happens.
  bool OnMessage(double nowS, int index, uint8_t flags, Output* out);
  // One toggle request of the player with gameplay index `index`.
  void OnRequest(double nowS, int index, Output* out);
  // Every tick: the other team's wait, the automatic resume, the countdown.
  void Tick(double nowS, Output* out);

  bool Paused() const { return state_ != State::kRunning; }  // the clock is frozen (paused or counting down)
  bool CountingDown() const { return state_ == State::kCountdown; }
  // The code a connection should hold now (a rejoiner's CD 01 after its EnterGame); 0 while running.
  uint8_t CodeNow() const { return code_; }
  // The seconds paused so far in this match (the current pause included).
  double PausedTotalS(double nowS) const;
  // The rules' clock: nowS minus the paused time; it stands while paused.
  double RuleClockS(double nowS) const { return nowS - PausedTotalS(nowS); }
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
  void StartCountdown(double nowS, Output* out);
  void Resume(double nowS, bool atEnd, Output* out);
  void SetCode(uint8_t code, Output* out);

  Settings s_;
  GameMode mode_;
  std::map<int, Seat> seats_;
  std::map<int, uint8_t> flags_;  // each player's last CD 00 flags (OnMessage)
  bool running_ = false;
  State state_ = State::kRunning;
  uint8_t code_ = kCodeRunning;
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
