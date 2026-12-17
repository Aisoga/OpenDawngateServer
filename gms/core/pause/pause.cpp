// A pause for custom and practice matches (PAUSE1): see pause.h.
#include "core/pause/pause.h"

#include <cmath>
#include <cstdio>

namespace gms {
namespace pause {

uint8_t CountdownCode(int n) {
  if (n < 1) n = 1;
  if (n > kMaxCountdownS) n = kMaxCountdownS;
  return static_cast<uint8_t>(kCodeResumeBase + n);
}

std::string CodeName(uint8_t code) {
  switch (code) {
    case kCodeRunning:
      return "running";
    case kCodePaused:
      return "paused";
    case kCodePausedTeam1:
      return "paused by team 1";
    case kCodePausedTeam2:
      return "paused by team 2";
    default:
      break;
  }
  if (code > kCodeResumeBase && code <= kCodeResumeBase + kMaxCountdownS)
    return "resuming in " + std::to_string(code - kCodeResumeBase) + " s";
  char buf[32];
  std::snprintf(buf, sizeof buf, "reserved 0x%02X", code);
  return buf;
}

Bytes BuildState(uint8_t code) { return Bytes{kWire, kKindState, code}; }

bool IsRequest(const uint8_t* body, size_t n) { return n >= 1 && body && body[0] == kKindRequest; }

const char* GameModeName(GameMode m) {
  switch (m) {
    case GameMode::kPractice:
      return "practice";
    case GameMode::kMatchmade:
      return "matchmade";
    default:
      return "custom";
  }
}

const char* RefusalName(Refusal r) {
  switch (r) {
    case Refusal::kOff:
      return "off";
    case Refusal::kMatchmade:
      return "matchmade";
    case Refusal::kSpectator:
      return "spectator";
    case Refusal::kNotRunning:
      return "notRunning";
    case Refusal::kNoPausesLeft:
      return "noPausesLeft";
    case Refusal::kTooEarly:
      return "tooEarly";
    case Refusal::kResuming:
      return "resuming";
    default:
      return "";
  }
}

const char* EventName(EventKind k) {
  switch (k) {
    case EventKind::kPaused:
      return "paused";
    case EventKind::kOtherMayResume:
      return "otherMayResume";
    case EventKind::kResuming:
      return "resuming";
    case EventKind::kAutoResume:
      return "autoResume";
    case EventKind::kCountdown:
      return "countdown";
    case EventKind::kResumed:
      return "resumed";
    default:
      return "refused";
  }
}

std::string Describe(const Event& e) {
  char buf[200];
  const std::string left = e.left < 0 ? std::string("no limit") : std::to_string(e.left) + " left";
  switch (e.kind) {
    case EventKind::kPaused:
      std::snprintf(buf, sizeof buf, "paused by player %d (team %d), %s; the other team may resume after %d s; "
                    "resumes by itself after %d s", e.index, e.team, left.c_str(), e.seconds, e.limit);
      break;
    case EventKind::kOtherMayResume:
      std::snprintf(buf, sizeof buf, "team %d may resume now", e.team);
      break;
    case EventKind::kResuming:
      std::snprintf(buf, sizeof buf, "player %d (team %d) resumes: countdown %d s", e.index, e.team, e.seconds);
      break;
    case EventKind::kAutoResume:
      std::snprintf(buf, sizeof buf, "the pause reached its limit of %d s: countdown %d s", e.limit, e.seconds);
      break;
    case EventKind::kCountdown:
      std::snprintf(buf, sizeof buf, "resuming in %d s", e.seconds);
      break;
    case EventKind::kResumed:
      std::snprintf(buf, sizeof buf, "resumed after %d s%s (team %d, %s)%s", e.seconds,
                    e.atEnd ? " by the match's end" : "", e.team, left.c_str(),
                    e.held ? "; a tip still holds the match" : "");
      break;
    default:
      std::snprintf(buf, sizeof buf, "player %d (team %d) refused: %s%s", e.index, e.team, RefusalName(e.reason),
                    e.reason == Refusal::kTooEarly ? (", " + std::to_string(e.seconds) + " s to wait").c_str() : "");
      break;
  }
  return buf;
}

const char* HoldKindName(HoldKind k) {
  switch (k) {
    case HoldKind::kHeld:
      return "held";
    case HoldKind::kReleased:
      return "released";
    default:
      return "ignored";
  }
}

const char* HoldWhyName(HoldWhy w) {
  switch (w) {
    case HoldWhy::kTipOpened:
      return "tip opened";
    case HoldWhy::kTipClosed:
      return "tip closed";
    case HoldWhy::kLimit:
      return "limit";
    case HoldWhy::kDisconnect:
      return "disconnect";
    case HoldWhy::kRejoin:
      return "rejoin";
    case HoldWhy::kEnd:
      return "end";
    case HoldWhy::kNotSolo:
      return "not a solo practice";
    case HoldWhy::kNotPlayer:
      return "not the solo player";
    case HoldWhy::kOff:
      return "off";
    case HoldWhy::kNotRunning:
      return "not running";
    case HoldWhy::kSpent:
      return "limit reached";
    default:
      return "";
  }
}

std::string Describe(const HoldEvent& e) {
  char buf[120];
  if (e.kind == HoldKind::kReleased)
    std::snprintf(buf, sizeof buf, "released: player %d, %s, after %d s", e.index, HoldWhyName(e.why), e.seconds);
  else
    std::snprintf(buf, sizeof buf, "%s: player %d, %s", HoldKindName(e.kind), e.index, HoldWhyName(e.why));
  return buf;
}

PauseRules::PauseRules(const Settings& s, GameMode mode) : s_(s), mode_(mode) {
  if (s_.perTeam < 0) s_.perTeam = 0;
  if (s_.otherAfterS < 0) s_.otherAfterS = 0;
  if (s_.maxS < 0) s_.maxS = 0;
  if (s_.countdownS < 0) s_.countdownS = 0;
  if (s_.countdownS > kMaxCountdownS) s_.countdownS = kMaxCountdownS;
}

void PauseRules::AddSeat(int index, int team, SeatKind kind) {
  if (index < 0) return;
  if (index >= kFirstSpectatorIndex) kind = SeatKind::kSpectator;
  Seat& seat = seats_[index];
  seat.team = kind == SeatKind::kSpectator ? 0 : team;
  seat.kind = kind;
  flags_.erase(index);  // a new client (a rejoin) starts with no tip open
  if (index == spentIndex_) spentIndex_ = -1;
  // GUIDED2: a held match is released at the next Tick (no output here): the holder's rejoin, or a second human
  if (held_ && holdPending_ == HoldWhy::kNone)
    holdPending_ = index == holdIndex_ ? HoldWhy::kRejoin : HoldWhy::kNotSolo;
}

int PauseRules::SoloIndex() const {
  if (mode_ != GameMode::kPractice) return -1;
  int index = -1, humans = 0;
  for (const auto& kv : seats_)
    if (kv.second.kind == SeatKind::kHuman) {
      index = kv.first;
      ++humans;
    }
  return humans == 1 ? index : -1;
}

bool PauseRules::TeamHasHumans(int team) const {
  for (const auto& kv : seats_)
    if (kv.second.kind == SeatKind::kHuman && kv.second.team == team) return true;
  return false;
}

bool PauseRules::Solo() const { return SoloIndex() >= 0; }

int PauseRules::PausesLeft(int team) const {
  if (Solo()) return -1;
  if (team != 1 && team != 2) return 0;
  const int left = s_.perTeam - used_[team];
  return left > 0 ? left : 0;
}

double PauseRules::PausedTotalS(double nowS) const {
  double t = pausedDoneS_;
  if (state_ != State::kRunning && nowS > pausedAt_) t += nowS - pausedAt_;
  return t;
}

double PauseRules::HeldTotalS(double nowS) const {
  double t = heldDoneS_;
  if (held_ && nowS > holdAt_) t += nowS - holdAt_;
  return t;
}

double PauseRules::FrozenTotalS(double nowS) const {
  double t = frozenDoneS_;
  if (frozen_ && nowS > frozenAt_) t += nowS - frozenAt_;
  return t;
}

void PauseRules::SetCode(double nowS, uint8_t code, Output* out) {
  playerCode_ = code;
  Sync(nowS, out);
}

void PauseRules::Sync(double nowS, Output* out) {
  const bool paused = state_ != State::kRunning;
  const uint8_t code = paused ? playerCode_ : held_ ? kCodePaused : kCodeRunning;
  if (code != code_) {
    code_ = code;
    if (out) out->codes.push_back(code);
  }
  const bool frozen = paused || held_;
  if (frozen == frozen_) return;
  frozen_ = frozen;
  if (frozen)
    frozenAt_ = nowS;
  else if (nowS > frozenAt_)
    frozenDoneS_ += nowS - frozenAt_;
  if (out) out->clock = frozen ? 1 : 0;
}

void PauseRules::UpdateHold(double nowS, HoldWhy why, Output* out) {
  const int index = SoloIndex();
  const auto f = index >= 0 ? flags_.find(index) : flags_.end();
  const bool open = f != flags_.end() && f->second != 0;
  const bool want = s_.tipHold && running_ && open && index != spentIndex_;  // not s_.on: see pause.h
  if (want == held_) return;
  HoldEvent e;
  if (want) {
    held_ = true;
    holdIndex_ = index;
    holdAt_ = nowS;
    ++holds_;
    e.kind = HoldKind::kHeld;
    e.index = index;
    e.why = why;
  } else {
    const double length = nowS > holdAt_ ? nowS - holdAt_ : 0;
    heldDoneS_ += length;
    held_ = false;
    e.kind = HoldKind::kReleased;
    e.index = holdIndex_;
    e.why = why;
    e.seconds = static_cast<int>(std::lround(length));
  }
  if (out) out->holds.push_back(e);
  Sync(nowS, out);
}

void PauseRules::OnDisconnect(double nowS, int index, Output* out) {
  flags_.erase(index);
  if (index == spentIndex_) spentIndex_ = -1;
  if (held_ && index == holdIndex_) UpdateHold(nowS, HoldWhy::kDisconnect, out);
}

void PauseRules::Refuse(int index, int team, Refusal why, int seconds, Output* out) const {
  if (!out) return;
  Event e;
  e.kind = EventKind::kRefused;
  e.index = index;
  e.team = team;
  e.left = team == 1 || team == 2 ? PausesLeft(team) : 0;
  e.reason = why;
  e.seconds = seconds;
  out->events.push_back(e);
}

void PauseRules::SetRunning(bool running, double nowS, Output* out) {
  if (running == running_) return;
  running_ = running;
  if (!running && state_ != State::kRunning) Resume(nowS, true, out);
  // GUIDED2: a tip still open when the match starts to run holds it then; the end releases a hold
  UpdateHold(nowS, running ? HoldWhy::kTipOpened : HoldWhy::kEnd, out);
}

bool PauseRules::OnMessage(double nowS, int index, uint8_t flags, Output* out) {
  uint8_t& last = flags_[index];
  if (flags != last) {  // the tips' request API: its flags changed
    last = flags;
    if (!flags && index == spentIndex_) spentIndex_ = -1;  // a closed tip arms the limit again
    const int solo = SoloIndex();
    if (index == solo) UpdateHold(nowS, flags ? HoldWhy::kTipOpened : HoldWhy::kTipClosed, out);
    if (flags && !held_ && out) {  // a tip opened and holds nothing: say why in the host's log
      HoldEvent e;
      e.kind = HoldKind::kIgnored;
      e.index = index;
      e.why = solo < 0         ? HoldWhy::kNotSolo
              : index != solo  ? HoldWhy::kNotPlayer
              : !s_.tipHold    ? HoldWhy::kOff
              : !running_      ? HoldWhy::kNotRunning
                               : HoldWhy::kSpent;
      out->holds.push_back(e);
    }
    return false;
  }
  OnRequest(nowS, index, out);
  return true;
}

void PauseRules::OnRequest(double nowS, int index, Output* out) {
  const auto it = seats_.find(index);
  const bool seated = it != seats_.end();
  const int team = seated ? it->second.team : 0;
  if (!seated || it->second.kind != SeatKind::kHuman || (team != 1 && team != 2)) {
    // a spectator (or a seat the host never added); a bot never asks
    Refuse(index, team, Refusal::kSpectator, 0, out);
    return;
  }
  if (mode_ == GameMode::kMatchmade) {
    Refuse(index, team, Refusal::kMatchmade, 0, out);
    return;
  }
  if (!s_.on) {
    Refuse(index, team, Refusal::kOff, 0, out);
    return;
  }
  if (!running_) {
    Refuse(index, team, Refusal::kNotRunning, 0, out);
    return;
  }
  if (state_ == State::kCountdown) {
    Refuse(index, team, Refusal::kResuming, 0, out);
    return;
  }
  if (state_ == State::kPaused) {
    const double paused = nowS - pausedAt_;
    if (team != pauseTeam_ && !Solo() && paused < s_.otherAfterS) {
      Refuse(index, team, Refusal::kTooEarly, static_cast<int>(std::ceil(s_.otherAfterS - paused)), out);
      return;
    }
    Event e;
    e.kind = EventKind::kResuming;
    e.index = index;
    e.team = team;
    e.left = PausesLeft(team);
    e.seconds = CountdownS();
    if (out) out->events.push_back(e);
    StartCountdown(nowS, out);
    return;
  }
  // running: a new pause
  const bool solo = Solo();
  if (!solo && used_[team] >= s_.perTeam) {
    Refuse(index, team, Refusal::kNoPausesLeft, 0, out);
    return;
  }
  state_ = State::kPaused;
  pausedAt_ = nowS;
  pauseTeam_ = team;
  otherNoticed_ = false;
  ++used_[team];
  ++pauses_;
  SetCode(nowS, solo ? kCodePaused : (team == 1 ? kCodePausedTeam1 : kCodePausedTeam2), out);  // frozen (if not held)
  if (!out) return;
  Event e;
  e.kind = EventKind::kPaused;
  e.index = index;
  e.team = team;
  e.left = PausesLeft(team);
  e.seconds = !solo && TeamHasHumans(3 - team) ? static_cast<int>(std::ceil(s_.otherAfterS)) : 0;
  e.limit = static_cast<int>(std::ceil(s_.maxS));
  out->events.push_back(e);
}

void PauseRules::StartCountdown(double nowS, Output* out) {
  state_ = State::kCountdown;
  countdownAt_ = nowS;
  if (CountdownS() <= 0) {  // none set, or a Game Tip holds the match (GUIDED2): nothing runs on after a countdown
    Resume(nowS, false, out);
    return;
  }
  countdownShown_ = s_.countdownS;
  SetCode(nowS, CountdownCode(s_.countdownS), out);
}

void PauseRules::Resume(double nowS, bool atEnd, Output* out) {
  const double length = nowS > pausedAt_ ? nowS - pausedAt_ : 0;
  pausedDoneS_ += length;
  state_ = State::kRunning;
  SetCode(nowS, kCodeRunning, out);  // runs again, or 0x01 while a tip holds (GUIDED2)
  if (!out) return;
  Event e;
  e.kind = EventKind::kResumed;
  e.team = pauseTeam_;
  e.left = PausesLeft(pauseTeam_);
  e.seconds = static_cast<int>(std::lround(length));
  e.atEnd = atEnd;
  e.held = held_ && !atEnd;
  out->events.push_back(e);
}

void PauseRules::Tick(double nowS, Output* out) {
  // GUIDED2: a hold that AddSeat ended (a rejoin, a second human), then the hold's safety limit
  if (holdPending_ != HoldWhy::kNone) {
    const HoldWhy why = holdPending_;
    holdPending_ = HoldWhy::kNone;
    UpdateHold(nowS, why, out);
  }
  if (held_ && nowS - holdAt_ >= HoldLimitS()) {
    spentIndex_ = holdIndex_;
    UpdateHold(nowS, HoldWhy::kLimit, out);
  }
  if (state_ == State::kPaused) {
    const double paused = nowS - pausedAt_;
    const int other = 3 - pauseTeam_;
    if (!otherNoticed_ && !Solo() && s_.otherAfterS > 0 && paused >= s_.otherAfterS && TeamHasHumans(other)) {
      otherNoticed_ = true;
      if (out) {
        Event e;
        e.kind = EventKind::kOtherMayResume;
        e.team = other;
        e.left = PausesLeft(other);
        out->events.push_back(e);
      }
    }
    if (s_.maxS > 0 && paused >= s_.maxS) {
      if (out) {
        Event e;
        e.kind = EventKind::kAutoResume;
        e.team = pauseTeam_;
        e.left = PausesLeft(pauseTeam_);
        e.seconds = CountdownS();
        e.limit = static_cast<int>(std::ceil(s_.maxS));
        out->events.push_back(e);
      }
      StartCountdown(nowS, out);
    }
    return;
  }
  if (state_ != State::kCountdown) return;
  const double since = nowS - countdownAt_;
  if (since >= s_.countdownS) {
    Resume(nowS, false, out);
    return;
  }
  const int left = s_.countdownS - static_cast<int>(std::floor(since));
  if (left != countdownShown_ && left >= 1) {
    countdownShown_ = left;
    SetCode(nowS, CountdownCode(left), out);
    if (out) {
      Event e;
      e.kind = EventKind::kCountdown;
      e.team = pauseTeam_;
      e.left = PausesLeft(pauseTeam_);
      e.seconds = left;
      out->events.push_back(e);
    }
  }
}

std::string PauseRules::Describe(double nowS) const {
  char buf[240];
  const char* state = state_ == State::kRunning ? "running" : state_ == State::kPaused ? "paused" : "counting down";
  auto used = [&](int team) {
    return Solo() ? std::to_string(used_[team]) + " used (no limit)"
                  : std::to_string(used_[team]) + "/" + std::to_string(s_.perTeam) + " used";
  };
  std::snprintf(buf, sizeof buf, "pause %s (%s game%s): %s%s; team 1 %s, team 2 %s; %d pause(s), %.1f s paused",
                s_.on ? "on" : "off", GameModeName(mode_), Solo() ? ", solo" : "", state,
                state_ == State::kRunning ? "" : (" by team " + std::to_string(pauseTeam_)).c_str(), used(1).c_str(),
                used(2).c_str(), pauses_, PausedTotalS(nowS));
  std::string line = buf;
  if (!s_.tipHold) line += "; tip hold off";
  if (holds_ > 0 || held_) {  // GUIDED2: the tips' holds, only once there was one
    std::snprintf(buf, sizeof buf, "; %s; %d tip hold(s), %.1f s held", held_ ? "a tip holds" : "no tip holds", holds_,
                  HeldTotalS(nowS));
    line += buf;
  }
  return line;
}

}  // namespace pause
}  // namespace gms
