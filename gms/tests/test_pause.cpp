// gms/core/pause (PAUSE1): the pause's bytes and rules: requests by
// player index and team, the three pauses, the other team's 60 s, the 5 minutes, the countdown, solo practice,
// spectators, bots, a matchmade game's refusal, the rules' clock. GUIDED2: a Game Tip's hold in a solo practice (open
// and close, with the Pause key in every order, where it is ignored, what ends it).
#include <cstdint>
#include <cstdio>
#include <string>
#include <vector>

#include "core/common/bytes.h"
#include "core/pause/pause.h"
#include "tests/check.h"

using namespace gms::pause;

#define CHECK_STR(a, b) CHECK_EQ(std::string(a), std::string(b))

namespace {

// a custom 2 v 2 with bots: humans 0, 1 (team 1) and 5 (team 2); bots 2, 6; a spectator 10
PauseRules Custom(Settings s = Settings()) {
  s.on = true;
  PauseRules r(s, GameMode::kCustom);
  r.AddSeat(0, 1, SeatKind::kHuman);
  r.AddSeat(1, 1, SeatKind::kHuman);
  r.AddSeat(2, 1, SeatKind::kBot);
  r.AddSeat(5, 2, SeatKind::kHuman);
  r.AddSeat(6, 2, SeatKind::kBot);
  r.AddSeat(10, 0, SeatKind::kSpectator);
  Output o;
  r.SetRunning(true, 0, &o);
  return r;
}

const Event* Find(const Output& o, EventKind k) {
  for (const Event& e : o.events)
    if (e.kind == k) return &e;
  return nullptr;
}

Refusal Refused(PauseRules& r, double now, int index) {
  Output o;
  r.OnRequest(now, index, &o);
  const Event* e = Find(o, EventKind::kRefused);
  return e ? e->reason : Refusal::kNone;
}

}  // namespace

GMS_TEST(PauseBytes) {
  CHECK_HEX(BuildState(kCodeRunning), "cd0100");
  CHECK_HEX(BuildState(kCodePaused), "cd0101");
  CHECK_HEX(BuildState(kCodePausedTeam2), "cd0103");
  CHECK_HEX(BuildState(CountdownCode(3)), "cd0113");
  CHECK_EQ(CountdownCode(0), 0x11);
  CHECK_EQ(CountdownCode(12), 0x19);
  const uint8_t req[] = {0x00, 0x00}, req1[] = {0x00, 0x01}, state[] = {0x01, 0x01};
  CHECK(IsRequest(req, 2));
  CHECK(IsRequest(req1, 2));
  CHECK(IsRequest(req, 1));
  CHECK(!IsRequest(state, 2));
  CHECK(!IsRequest(req, 0));
  CHECK_STR(CodeName(0x02), "paused by team 1");
  CHECK_STR(CodeName(0x12), "resuming in 2 s");
  CHECK_STR(CodeName(0x05), "reserved 0x05");
}

GMS_TEST(PausePauseAndResumeBySameTeam) {
  PauseRules r = Custom();
  Output o;
  r.OnRequest(100, 1, &o);
  CHECK(r.Paused());
  CHECK_EQ(o.clock, 1);
  CHECK_EQ(o.codes.size(), 1u);
  CHECK_EQ(o.codes[0], kCodePausedTeam1);
  const Event* p = Find(o, EventKind::kPaused);
  CHECK(p != nullptr);
  if (p) {
    CHECK_EQ(p->index, 1);
    CHECK_EQ(p->team, 1);
    CHECK_EQ(p->left, 2);
    CHECK_EQ(p->seconds, 60);
    CHECK_EQ(p->limit, 300);
  }
  CHECK_EQ(r.CodeNow(), kCodePausedTeam1);
  // a teammate resumes at once: the countdown, the clock still frozen
  Output o2;
  r.OnRequest(105, 0, &o2);
  CHECK(r.CountingDown());
  CHECK(r.Paused());
  CHECK_EQ(o2.clock, -1);
  CHECK_EQ(o2.codes.size(), 1u);
  CHECK_EQ(o2.codes[0], 0x13);
  const Event* res = Find(o2, EventKind::kResuming);
  CHECK(res != nullptr);
  if (res) {
    CHECK_EQ(res->index, 0);
    CHECK_EQ(res->seconds, 3);
  }
  // 3, 2, 1, then running
  Output o3;
  r.Tick(105.5, &o3);
  CHECK(o3.Empty());
  r.Tick(106.0, &o3);
  CHECK_EQ(o3.codes.size(), 1u);
  CHECK_EQ(o3.codes[0], 0x12);
  r.Tick(107.0, &o3);
  CHECK_EQ(o3.codes.size(), 2u);
  CHECK_EQ(o3.codes[1], 0x11);
  CHECK_EQ(o3.events.size(), 2u);
  CHECK(o3.events[0].kind == EventKind::kCountdown);
  CHECK_EQ(o3.events[0].seconds, 2);
  CHECK_EQ(o3.events[1].seconds, 1);
  CHECK(r.Paused());
  Output o4;
  r.Tick(108.0, &o4);
  CHECK(!r.Paused());
  CHECK_EQ(o4.clock, 0);
  CHECK_EQ(o4.codes.size(), 1u);
  CHECK_EQ(o4.codes[0], kCodeRunning);
  const Event* done = Find(o4, EventKind::kResumed);
  CHECK(done != nullptr);
  if (done) {
    CHECK_EQ(done->seconds, 8);
    CHECK_EQ(done->team, 1);
    CHECK_EQ(done->left, 2);
    CHECK(!done->atEnd);
  }
  CHECK_EQ(r.CodeNow(), kCodeRunning);
  CHECK_EQ(r.PausedTotalS(200), 8.0);
}

GMS_TEST(PauseOtherTeamWaits) {
  PauseRules r = Custom();
  Output o;
  r.OnRequest(10, 0, &o);
  // the other team: refused for 60 s, with the wait left
  Output o2;
  r.OnRequest(30, 5, &o2);
  const Event* e = Find(o2, EventKind::kRefused);
  CHECK(e != nullptr);
  if (e) {
    CHECK(e->reason == Refusal::kTooEarly);
    CHECK_EQ(e->seconds, 40);
    CHECK_EQ(e->team, 2);
  }
  CHECK(!r.CountingDown());
  // at 60 s the notice, once
  Output o3;
  r.Tick(69.9, &o3);
  CHECK(Find(o3, EventKind::kOtherMayResume) == nullptr);
  r.Tick(70.0, &o3);
  const Event* n = Find(o3, EventKind::kOtherMayResume);
  CHECK(n != nullptr);
  if (n) CHECK_EQ(n->team, 2);
  Output o4;
  r.Tick(71, &o4);
  CHECK(o4.Empty());
  // now the other team may resume
  Output o5;
  r.OnRequest(72, 5, &o5);
  CHECK(r.CountingDown());
  CHECK(Find(o5, EventKind::kResuming) != nullptr);
  // a request during the countdown is refused
  CHECK(Refused(r, 73, 0) == Refusal::kResuming);
}

GMS_TEST(PauseThreePerTeam) {
  PauseRules r = Custom();
  double t = 0;
  for (int i = 0; i < 3; ++i) {
    Output o;
    r.OnRequest(t += 10, 0, &o);
    CHECK(r.Paused());
    const Event* p = Find(o, EventKind::kPaused);
    CHECK(p != nullptr);
    if (p) CHECK_EQ(p->left, 2 - i);
    r.OnRequest(t += 1, 1, &o);  // the teammate resumes
    r.Tick(t += 3, &o);
    CHECK(!r.Paused());
  }
  CHECK_EQ(r.PausesUsed(1), 3);
  CHECK_EQ(r.PausesLeft(1), 0);
  CHECK(Refused(r, t + 10, 1) == Refusal::kNoPausesLeft);
  CHECK(!r.Paused());
  // the other team still has its three
  CHECK_EQ(r.PausesLeft(2), 3);
  Output o;
  r.OnRequest(t + 20, 5, &o);
  CHECK(r.Paused());
  CHECK_EQ(r.CodeNow(), kCodePausedTeam2);
  CHECK_EQ(r.Pauses(), 4);
}

GMS_TEST(PauseEndsByItself) {
  Settings s;
  s.maxS = 300;
  PauseRules r = Custom(s);
  Output o;
  r.OnRequest(1000, 5, &o);
  Output o2;
  r.Tick(1299, &o2);
  CHECK(!r.CountingDown());
  r.Tick(1300, &o2);
  CHECK(r.CountingDown());
  const Event* a = Find(o2, EventKind::kAutoResume);
  CHECK(a != nullptr);
  if (a) {
    CHECK_EQ(a->limit, 300);
    CHECK_EQ(a->seconds, 3);
    CHECK_EQ(a->team, 2);
  }
  CHECK(Find(o2, EventKind::kOtherMayResume) != nullptr);  // the 60 s notice came first
  Output o3;
  r.Tick(1303, &o3);
  CHECK(!r.Paused());
  const Event* d = Find(o3, EventKind::kResumed);
  CHECK(d != nullptr);
  if (d) CHECK_EQ(d->seconds, 303);
  // maxS 0: never by itself
  Settings never;
  never.maxS = 0;
  PauseRules r2 = Custom(never);
  r2.OnRequest(0, 0, &o);
  r2.Tick(100000, &o);
  CHECK(r2.Paused());
  CHECK(!r2.CountingDown());
}

GMS_TEST(PauseNoCountdown) {
  Settings s;
  s.countdownS = 0;
  PauseRules r = Custom(s);
  Output o;
  r.OnRequest(5, 0, &o);
  Output o2;
  r.OnRequest(6, 0, &o2);
  CHECK(!r.Paused());
  CHECK_EQ(o2.clock, 0);
  CHECK_EQ(o2.codes.size(), 1u);
  CHECK_EQ(o2.codes[0], kCodeRunning);
  CHECK(Find(o2, EventKind::kResuming) != nullptr);
  CHECK(Find(o2, EventKind::kResumed) != nullptr);
}

GMS_TEST(PauseSoloPractice) {
  Settings s;
  s.on = true;
  s.perTeam = 1;
  PauseRules r(s, GameMode::kPractice);
  r.AddSeat(0, 1, SeatKind::kHuman);
  for (int i = 1; i < 10; ++i) r.AddSeat(i, i < 5 ? 1 : 2, SeatKind::kBot);
  Output o;
  r.SetRunning(true, 0, &o);
  CHECK(r.Solo());
  CHECK_EQ(r.PausesLeft(1), -1);
  double t = 0;
  for (int i = 0; i < 5; ++i) {  // no limit
    Output p;
    r.OnRequest(t += 10, 0, &p);
    CHECK(r.Paused());
    CHECK_EQ(r.CodeNow(), kCodePaused);
    const Event* e = Find(p, EventKind::kPaused);
    CHECK(e != nullptr);
    if (e) {
      CHECK_EQ(e->left, -1);
      CHECK_EQ(e->seconds, 0);  // no other team of players
    }
    r.OnRequest(t += 1, 0, &p);
    r.Tick(t += 3, &p);
    CHECK(!r.Paused());
  }
  // no 60 s notice in a solo game
  Output p;
  r.OnRequest(t += 10, 0, &p);
  Output q;
  r.Tick(t + 61, &q);
  CHECK(Find(q, EventKind::kOtherMayResume) == nullptr);
  // a group practice (two humans) has the limit
  PauseRules g(s, GameMode::kPractice);
  g.AddSeat(0, 1, SeatKind::kHuman);
  g.AddSeat(1, 1, SeatKind::kHuman);
  g.SetRunning(true, 0, &o);
  CHECK(!g.Solo());
  g.OnRequest(1, 0, &o);
  g.OnRequest(2, 1, &o);
  g.Tick(5, &o);
  CHECK(!g.Paused());
  CHECK(Refused(g, 6, 1) == Refusal::kNoPausesLeft);
}

GMS_TEST(PauseRefusals) {
  PauseRules r = Custom();
  CHECK(Refused(r, 1, 10) == Refusal::kSpectator);
  CHECK(Refused(r, 1, 2) == Refusal::kSpectator);   // a bot's index (a bot never asks)
  CHECK(Refused(r, 1, 7) == Refusal::kSpectator);   // no seat
  CHECK(!r.Paused());
  Settings s;
  s.on = true;
  PauseRules mm(s, GameMode::kMatchmade);
  mm.AddSeat(0, 1, SeatKind::kHuman);
  Output o;
  mm.SetRunning(true, 0, &o);
  CHECK(Refused(mm, 1, 0) == Refusal::kMatchmade);
  CHECK(!mm.Paused());
  Settings off;
  PauseRules o2(off, GameMode::kCustom);
  o2.AddSeat(0, 1, SeatKind::kHuman);
  o2.SetRunning(true, 0, &o);
  CHECK(Refused(o2, 1, 0) == Refusal::kOff);
  // before the match runs and after its end
  s.on = true;
  PauseRules pre(s, GameMode::kCustom);
  pre.AddSeat(0, 1, SeatKind::kHuman);
  CHECK(Refused(pre, 1, 0) == Refusal::kNotRunning);
  // an index >= 10 is a spectator whatever the caller says
  pre.AddSeat(11, 1, SeatKind::kHuman);
  pre.SetRunning(true, 0, &o);
  CHECK(Refused(pre, 2, 11) == Refusal::kSpectator);
  // a refusal changes nothing and sends no code
  Output none;
  pre.OnRequest(3, 11, &none);
  CHECK(none.codes.empty());
  CHECK_EQ(none.clock, -1);
}

GMS_TEST(PauseMatchEndReleases) {
  PauseRules r = Custom();
  Output o;
  r.OnRequest(50, 0, &o);
  CHECK(r.Paused());
  Output e;
  r.SetRunning(false, 70, &e);
  CHECK(!r.Paused());
  CHECK_EQ(e.clock, 0);
  CHECK_EQ(e.codes.size(), 1u);
  CHECK_EQ(e.codes[0], kCodeRunning);
  const Event* d = Find(e, EventKind::kResumed);
  CHECK(d != nullptr);
  if (d) {
    CHECK(d->atEnd);
    CHECK_EQ(d->seconds, 20);
  }
  CHECK(Refused(r, 80, 0) == Refusal::kNotRunning);
}

GMS_TEST(PauseRuleClockStands) {
  PauseRules r = Custom();
  CHECK_EQ(r.RuleClockS(100), 100.0);
  Output o;
  r.OnRequest(100, 0, &o);
  CHECK_EQ(r.RuleClockS(100), 100.0);
  CHECK_EQ(r.RuleClockS(150), 100.0);  // stands while paused
  r.OnRequest(150, 1, &o);
  CHECK_EQ(r.RuleClockS(152), 100.0);  // and through the countdown
  r.Tick(153, &o);
  CHECK(!r.Paused());
  CHECK_EQ(r.RuleClockS(160), 107.0);  // runs again, the 53 s left out
  CHECK_EQ(r.PausedTotalS(160), 53.0);
}

GMS_TEST(PauseRejoinKeepsSeat) {
  PauseRules r = Custom();
  r.AddSeat(5, 2, SeatKind::kHuman);  // the same player back on a new connection
  Output o;
  r.OnRequest(10, 5, &o);
  CHECK(r.Paused());
  CHECK_EQ(r.CodeNow(), kCodePausedTeam2);  // what the host sends a rejoiner after its EnterGame
  CHECK_EQ(r.PausesUsed(2), 1);
}

GMS_TEST(PauseTipsAreNoRequest) {
  // the Game Tips' API sends CD 00 01 when a tip opens and CD 00 00 when it closes (a user's practice game): neither is
  // a request; the toggle (PAUSE2) sends the flags unchanged
  PauseRules r = Custom();
  Output o;
  CHECK(!r.OnMessage(10, 0, 1, &o));  // a tip opens
  CHECK(!r.Paused());
  CHECK(!r.OnMessage(11.5, 0, 0, &o));  // it closes
  CHECK(!r.Paused());
  CHECK(o.codes.empty());
  CHECK_EQ(o.clock, -1);
  CHECK(o.events.empty());
  CHECK_EQ(o.holds.size(), 1u);  // a custom game: the open tip holds nothing, logged as ignored (GUIDED2)
  o.holds.clear();
  CHECK(r.OnMessage(20, 0, 0, &o));  // the toggle: flags as before
  CHECK(r.Paused());
  // a toggle while a tip is open carries the tip's flags
  CHECK(!r.OnMessage(21, 1, 1, &o));
  CHECK(r.OnMessage(22, 1, 1, &o));
  CHECK(r.CountingDown());
  // the flags are per player, and a rejoin (AddSeat again) starts from 0
  CHECK(r.OnMessage(23, 5, 0, &o));  // refused (counting down), but a request
  r.AddSeat(1, 1, SeatKind::kHuman);
  CHECK(r.OnMessage(24, 1, 0, &o));
}

GMS_TEST(PauseDescribe) {
  PauseRules r = Custom();
  Output o;
  r.OnRequest(10, 0, &o);
  CHECK_STR(r.Describe(12), "pause on (custom game): paused by team 1; team 1 1/3 used, team 2 0/3 used; 1 pause(s), "
                            "2.0 s paused");
  CHECK_STR(Describe(o.events[0]), "paused by player 0 (team 1), 2 left; the other team may resume after 60 s; "
                                   "resumes by itself after 300 s");
  CHECK_STR(EventName(EventKind::kOtherMayResume), "otherMayResume");
  CHECK_STR(RefusalName(Refusal::kNoPausesLeft), "noPausesLeft");
}

// GUIDED2: a Game Tip's hold in a solo practice
namespace {

// a solo practice: human 0 (team 1), bots 1-9; running from 0
PauseRules SoloGame(Settings s = Settings()) {
  s.on = true;
  PauseRules r(s, GameMode::kPractice);
  r.AddSeat(0, 1, SeatKind::kHuman);
  for (int i = 1; i < 10; ++i) r.AddSeat(i, i < 5 ? 1 : 2, SeatKind::kBot);
  Output o;
  r.SetRunning(true, 0, &o);
  return r;
}

const HoldEvent* FindHold(const Output& o, HoldKind k) {
  for (const HoldEvent& e : o.holds)
    if (e.kind == k) return &e;
  return nullptr;
}

// A solo practice driven step by step: every code the host would send ("01 13 12 11 00"), every clock change ("1 0"),
// the events dgserver would get and the holds, in order.
struct Run {
  PauseRules r = SoloGame();
  std::string codes, clocks;
  std::vector<Event> events;
  std::vector<HoldEvent> holds;
  void Take(const Output& o) {
    char b[8];
    for (uint8_t c : o.codes) {
      std::snprintf(b, sizeof b, "%s%02x", codes.empty() ? "" : " ", c);
      codes += b;
    }
    if (o.clock >= 0) clocks += std::string(clocks.empty() ? "" : " ") + (o.clock ? "1" : "0");
    events.insert(events.end(), o.events.begin(), o.events.end());
    holds.insert(holds.end(), o.holds.begin(), o.holds.end());
  }
  bool Msg(double t, uint8_t flags) {
    Output o;
    const bool toggle = r.OnMessage(t, 0, flags, &o);
    Take(o);
    return toggle;
  }
  void Open(double t) { CHECK(!Msg(t, 1)); }
  void Close(double t) { CHECK(!Msg(t, 0)); }
  // the Pause key: the flags as they are (1 while a tip is open)
  void Key(double t, uint8_t flags) { CHECK(Msg(t, flags)); }
  void Tick(double t) {
    Output o;
    r.Tick(t, &o);
    Take(o);
  }
  void Countdown(double from) {  // the 3 s countdown's ticks
    Tick(from + 1);
    Tick(from + 2);
    Tick(from + 3);
  }
  // the events dgserver would get, in order: "paused resuming countdown countdown resumed"; a resumed event the host
  // keeps to itself (a tip still holds) reads "resumed(held)"
  std::string Events() const {
    std::string line;
    for (const Event& e : events)
      line += std::string(line.empty() ? "" : " ") + EventName(e.kind) + (e.held ? "(held)" : "");
    return line;
  }
};

}  // namespace

GMS_TEST(PauseTipHoldsSolo) {
  PauseRules r = SoloGame();
  Output o;
  CHECK(!r.OnMessage(10, 0, 1, &o));  // a tip opens: no request, a hold
  CHECK(r.Held());
  CHECK(r.Frozen());
  CHECK(!r.Paused());
  CHECK_EQ(o.codes.size(), 1u);
  if (!o.codes.empty()) CHECK_EQ(o.codes[0], kCodePaused);
  CHECK_EQ(o.clock, 1);
  CHECK(o.events.empty());  // nothing for dgserver: no chat line
  const HoldEvent* h = FindHold(o, HoldKind::kHeld);
  CHECK(h != nullptr);
  if (h) {
    CHECK_EQ(h->index, 0);
    CHECK(h->why == HoldWhy::kTipOpened);
  }
  CHECK_EQ(r.CodeNow(), kCodePaused);
  CHECK_EQ(r.Pauses(), 0);  // no pause counted
  CHECK_EQ(r.RuleClockS(14), 10.0);
  Output t;
  r.Tick(14, &t);  // no countdown, no notice
  CHECK(t.Empty());
  Output c;
  CHECK(!r.OnMessage(15, 0, 0, &c));  // it closes: released at once
  CHECK(!r.Held());
  CHECK(!r.Frozen());
  CHECK_EQ(c.codes.size(), 1u);
  if (!c.codes.empty()) CHECK_EQ(c.codes[0], kCodeRunning);
  CHECK_EQ(c.clock, 0);
  CHECK(c.events.empty());
  const HoldEvent* rel = FindHold(c, HoldKind::kReleased);
  CHECK(rel != nullptr);
  if (rel) {
    CHECK(rel->why == HoldWhy::kTipClosed);
    CHECK_EQ(rel->seconds, 5);
  }
  CHECK_EQ(r.Holds(), 1);
  CHECK_EQ(r.HeldTotalS(20), 5.0);
  CHECK_EQ(r.PausedTotalS(20), 0.0);
  CHECK_EQ(r.RuleClockS(20), 15.0);
  CHECK_EQ(r.Pauses(), 0);
  Output d;
  r.OnMessage(30, 0, 1, &d);  // the next tip holds again
  CHECK(r.Held());
  CHECK_EQ(r.Holds(), 2);
}

GMS_TEST(PauseTipOpenKeyCloseKey) {
  // tip open, Pause key, tip closed: still paused; the Pause key resumes with the countdown
  Run x;
  x.Open(10);
  x.Key(12, 1);
  CHECK(x.r.Paused());
  x.Close(14);
  CHECK(!x.r.Held());
  CHECK(x.r.Frozen());
  CHECK_EQ(x.r.CodeNow(), kCodePaused);
  x.Key(16, 0);
  x.Countdown(16);
  CHECK(!x.r.Frozen());
  CHECK_STR(x.codes, "01 13 12 11 00");
  CHECK_STR(x.clocks, "1 0");
  CHECK_STR(x.Events(), "paused resuming countdown countdown resumed");  // the key's only
  CHECK_EQ(x.r.Pauses(), 1);
  CHECK_EQ(x.r.RuleClockS(29), 20.0);  // frozen 10..19 once
}

GMS_TEST(PauseTipOpenKeyKeyClose) {
  // tip open, Pause key, Pause key: the player's pause ends at once and without a countdown (nothing runs on after
  // it), the code stays 01 for the tip; the tip's close runs the game
  Run x;
  x.Open(10);
  x.Key(12, 1);
  x.Key(14, 1);
  CHECK(!x.r.Paused());
  CHECK(!x.r.CountingDown());
  CHECK(x.r.Held());
  CHECK(x.r.Frozen());
  x.Countdown(14);
  CHECK_STR(x.codes, "01");
  CHECK_STR(x.clocks, "1");
  CHECK_STR(x.Events(), "paused resuming resumed(held)");
  CHECK_EQ(x.events[1].seconds, 0);  // "resumes the game.", no "in 3..."
  CHECK_EQ(x.events[2].seconds, 2);
  x.Close(20);
  CHECK(!x.r.Frozen());
  CHECK_STR(x.codes, "01 00");
  CHECK_STR(x.clocks, "1 0");
  CHECK_EQ(x.r.RuleClockS(20), 10.0);
  CHECK_EQ(x.r.Pauses(), 1);
  CHECK_EQ(x.r.PausedTotalS(30), 2.0);
  // the Pause key again while the same tip is open: a new pause, and it outlives the tip
  Run y;
  y.Open(10);
  y.Key(11, 1);
  y.Key(12, 1);
  y.Key(13, 1);
  CHECK(y.r.Paused());
  y.Close(14);
  CHECK(y.r.Frozen());
  CHECK_STR(y.codes, "01");
  CHECK_STR(y.Events(), "paused resuming resumed(held) paused");
  CHECK_EQ(y.r.Pauses(), 2);
}

GMS_TEST(PauseKeyOpenCloseKey) {
  // Pause key, tip open, tip closed: no code and no clock change; the Pause key resumes
  Run x;
  x.Key(10, 0);
  x.Open(12);
  CHECK(x.r.Held());
  x.Close(14);
  CHECK(x.r.Paused());
  CHECK(x.r.Frozen());
  CHECK_STR(x.codes, "01");
  CHECK_STR(x.clocks, "1");
  x.Key(16, 0);
  x.Countdown(16);
  CHECK_STR(x.codes, "01 13 12 11 00");
  CHECK_STR(x.clocks, "1 0");
  CHECK_EQ(x.r.Holds(), 1);
  CHECK_EQ(x.r.HeldTotalS(30), 2.0);
  CHECK_EQ(x.r.PausedTotalS(30), 9.0);
}

GMS_TEST(PauseKeyOpenKeyClose) {
  // Pause key, tip open, Pause key (the flags as the tip left them): the pause ends without a countdown, 01 stays;
  // the close runs the game
  Run x;
  x.Key(10, 0);
  x.Open(12);
  x.Key(14, 1);
  x.Countdown(14);
  CHECK(!x.r.Paused());
  CHECK(x.r.Held());
  CHECK_STR(x.codes, "01");
  CHECK_STR(x.clocks, "1");
  x.Close(20);
  CHECK_STR(x.codes, "01 00");
  CHECK_STR(x.clocks, "1 0");
  CHECK_STR(x.Events(), "paused resuming resumed(held)");
  CHECK_EQ(x.r.RuleClockS(25), 15.0);
}

GMS_TEST(PauseTipOpensInTheCountdown) {
  // Pause key, Pause key, a tip opens during the countdown: it counts on, then 01 until the tip closes
  Run x;
  x.Key(10, 0);
  x.Key(12, 0);
  x.Open(12.5);
  x.Countdown(12);
  CHECK(x.r.Held());
  CHECK_STR(x.codes, "01 13 12 11 01");
  CHECK_STR(x.Events(), "paused resuming countdown countdown resumed(held)");
  CHECK_EQ(x.events[1].seconds, 3);
  x.Close(16);
  CHECK_STR(x.codes, "01 13 12 11 01 00");
  CHECK_STR(x.clocks, "1 0");
  // and a tip that opens and closes while the game runs: 01, 00
  x.Open(30);
  x.Close(31);
  CHECK_STR(x.codes, "01 13 12 11 01 00 01 00");
  CHECK_EQ(x.r.Pauses(), 1);
}

GMS_TEST(PauseTipIgnoredOutsideSoloPractice) {
  Settings s;
  s.on = true;
  auto ignored = [](PauseRules& r, int index, HoldWhy why) {
    Output o;
    CHECK(!r.OnMessage(5, index, 1, &o));
    CHECK(!r.Frozen());
    CHECK(o.codes.empty());
    CHECK_EQ(o.clock, -1);
    CHECK(o.events.empty());
    const HoldEvent* e = FindHold(o, HoldKind::kIgnored);
    CHECK(e != nullptr);
    if (e) CHECK_STR(HoldWhyName(e->why), HoldWhyName(why));
  };
  Output o;
  // two humans (a practice group)
  PauseRules g(s, GameMode::kPractice);
  g.AddSeat(0, 1, SeatKind::kHuman);
  g.AddSeat(1, 1, SeatKind::kHuman);
  g.SetRunning(true, 0, &o);
  ignored(g, 0, HoldWhy::kNotSolo);
  // a custom game with one human, a matchmade game
  PauseRules c(s, GameMode::kCustom);
  c.AddSeat(0, 1, SeatKind::kHuman);
  c.SetRunning(true, 0, &o);
  ignored(c, 0, HoldWhy::kNotSolo);
  PauseRules m(s, GameMode::kMatchmade);
  m.AddSeat(0, 1, SeatKind::kHuman);
  m.SetRunning(true, 0, &o);
  ignored(m, 0, HoldWhy::kNotSolo);
  // a spectator of a solo practice: its tip holds nothing, the player's does
  PauseRules r = SoloGame();
  r.AddSeat(10, 0, SeatKind::kSpectator);
  ignored(r, 10, HoldWhy::kNotPlayer);
  Output p;
  r.OnMessage(6, 0, 1, &p);
  CHECK(r.Held());
  // pause = off (also a createGame without pause): the player's own pause is off, a tip holds all the same
  PauseRules f(Settings(), GameMode::kPractice);
  f.AddSeat(0, 1, SeatKind::kHuman);
  f.SetRunning(true, 0, &o);
  Output fo;
  CHECK(!f.OnMessage(5, 0, 1, &fo));
  CHECK(f.Held());
  CHECK_EQ(fo.clock, 1);
  CHECK_EQ(fo.codes.size(), 1u);
  CHECK(fo.events.empty());
  Output fk;
  CHECK(f.OnMessage(6, 0, 1, &fk));  // the Pause key with the tip open: refused, pausing is off
  CHECK(!f.Paused());
  const Event* off = Find(fk, EventKind::kRefused);
  CHECK(off != nullptr);
  if (off) CHECK(off->reason == Refusal::kOff);
  Output fc;
  CHECK(!f.OnMessage(7, 0, 0, &fc));
  CHECK(!f.Frozen());
  CHECK_EQ(fc.clock, 0);
  // [host] tip_hold=0: no hold, with pausing on
  Settings th = s;
  th.tipHold = false;
  PauseRules t(th, GameMode::kPractice);
  t.AddSeat(0, 1, SeatKind::kHuman);
  t.SetRunning(true, 0, &o);
  ignored(t, 0, HoldWhy::kOff);
  CHECK(t.OnMessage(6, 0, 1, &o));  // the player's own pause still works
  CHECK(t.Paused());
  // before the match runs: ignored, and held once it runs with the tip still open
  PauseRules pre(s, GameMode::kPractice);
  pre.AddSeat(0, 1, SeatKind::kHuman);
  ignored(pre, 0, HoldWhy::kNotRunning);
  Output run;
  pre.SetRunning(true, 8, &run);
  CHECK(pre.Held());
  CHECK_EQ(run.clock, 1);
  CHECK_EQ(run.codes.size(), 1u);
}

GMS_TEST(PauseTipHoldEnds) {
  auto released = [](const Output& o, HoldWhy why) {
    CHECK_EQ(o.clock, 0);
    CHECK_EQ(o.codes.size(), 1u);
    if (!o.codes.empty()) CHECK_EQ(o.codes[0], kCodeRunning);
    const HoldEvent* e = FindHold(o, HoldKind::kReleased);
    CHECK(e != nullptr);
    if (e) CHECK_STR(HoldWhyName(e->why), HoldWhyName(why));
  };
  Output o;
  // a disconnect
  PauseRules d = SoloGame();
  d.OnMessage(10, 0, 1, &o);
  Output od;
  d.OnDisconnect(12, 0, &od);
  CHECK(!d.Frozen());
  released(od, HoldWhy::kDisconnect);
  // a rejoin: the new client's flags start at 0; the next Tick releases
  PauseRules j = SoloGame();
  j.OnMessage(10, 0, 1, &o);
  j.AddSeat(0, 1, SeatKind::kHuman);
  CHECK(j.Held());
  Output oj;
  j.Tick(12, &oj);
  CHECK(!j.Frozen());
  released(oj, HoldWhy::kRejoin);
  // a second human: no longer a solo practice
  PauseRules h = SoloGame();
  h.OnMessage(10, 0, 1, &o);
  h.AddSeat(1, 1, SeatKind::kHuman);
  Output oh;
  h.Tick(11, &oh);
  released(oh, HoldWhy::kNotSolo);
  // the match's end
  PauseRules e = SoloGame();
  e.OnMessage(10, 0, 1, &o);
  Output oe;
  e.SetRunning(false, 20, &oe);
  released(oe, HoldWhy::kEnd);
  CHECK(oe.events.empty());
  // the match's end while paused and held: one release, the pause's resumed event
  PauseRules b = SoloGame();
  b.OnMessage(10, 0, 1, &o);
  b.OnMessage(11, 0, 1, &o);
  CHECK(b.Paused());
  Output ob;
  b.SetRunning(false, 20, &ob);
  released(ob, HoldWhy::kEnd);
  const Event* res = Find(ob, EventKind::kResumed);
  CHECK(res != nullptr);
  if (res) {
    CHECK(res->atEnd);
    CHECK(!res->held);
  }
  // the limit (maxS 300): released; the same tip holds no more; closed and opened again it holds
  Settings s;
  s.maxS = 300;
  PauseRules l = SoloGame(s);
  l.OnMessage(10, 0, 1, &o);
  Output ol;
  l.Tick(309, &ol);
  CHECK(ol.Empty());
  l.Tick(310, &ol);
  released(ol, HoldWhy::kLimit);
  Output later;
  l.Tick(900, &later);
  CHECK(later.Empty());
  CHECK(!l.Frozen());
  Output cl;
  l.OnMessage(901, 0, 0, &cl);  // closed: nothing to release
  CHECK(cl.Empty());
  l.OnMessage(902, 0, 1, &cl);
  CHECK(l.Held());
  // a spent tip, then a disconnect and a rejoin: the new client's first tip holds
  PauseRules sp = SoloGame(s);
  sp.OnMessage(10, 0, 1, &o);
  Output osp;
  sp.Tick(310, &osp);
  released(osp, HoldWhy::kLimit);
  Output o2;
  sp.OnMessage(320, 0, 1, &o2);  // the Pause key with the spent tip open: the player's own pause, as ever
  CHECK(sp.Paused());
  sp.OnMessage(321, 0, 1, &o2);
  sp.Tick(325, &o2);
  CHECK(!sp.Frozen());
  sp.OnDisconnect(330, 0, &o2);
  sp.AddSeat(0, 1, SeatKind::kHuman);
  sp.Tick(340, &o2);
  CHECK(!sp.Frozen());
  sp.OnMessage(350, 0, 1, &o2);
  CHECK(sp.Held());
  // the player's pause reaches its limit while a later tip holds: no countdown, the hold goes on to its own limit
  PauseRules a = SoloGame(s);
  a.OnMessage(10, 0, 0, &o);
  a.OnMessage(100, 0, 1, &o);
  Output oa;
  a.Tick(310, &oa);
  CHECK(!a.Paused());
  CHECK(a.Held());
  CHECK(oa.codes.empty());
  CHECK_EQ(oa.clock, -1);
  const Event* au = Find(oa, EventKind::kAutoResume);
  CHECK(au != nullptr);
  if (au) CHECK_EQ(au->seconds, 0);
  const Event* ar = Find(oa, EventKind::kResumed);
  CHECK(ar != nullptr);
  if (ar) CHECK(ar->held);
  Output oa2;
  a.Tick(400, &oa2);
  released(oa2, HoldWhy::kLimit);
  // maxS 0 (a pause never ends by itself): the hold still has a limit, kTipHoldMaxS
  s.maxS = 0;
  PauseRules n = SoloGame(s);
  CHECK_EQ(n.HoldLimitS(), kTipHoldMaxS);
  n.OnMessage(10, 0, 1, &o);
  Output on;
  n.Tick(10 + kTipHoldMaxS - 1, &on);
  CHECK(n.Held());
  CHECK(on.Empty());
  n.Tick(10 + kTipHoldMaxS, &on);
  released(on, HoldWhy::kLimit);
}

GMS_TEST(PauseTipDescribe) {
  PauseRules r = SoloGame();
  Output o;
  r.OnMessage(10, 0, 1, &o);
  CHECK_STR(Describe(o.holds[0]), "held: player 0, tip opened");
  CHECK_STR(r.Describe(12), "pause on (practice game, solo): running; team 1 0 used (no limit), team 2 0 used (no "
                            "limit); 0 pause(s), 0.0 s paused; a tip holds; 1 tip hold(s), 2.0 s held");
  Output c;
  r.OnMessage(15, 0, 0, &c);
  CHECK_STR(Describe(c.holds[0]), "released: player 0, tip closed, after 5 s");
  CHECK_STR(HoldKindName(HoldKind::kIgnored), "ignored");
  Event e;
  e.kind = EventKind::kResumed;
  e.team = 1;
  e.seconds = 2;
  e.held = true;
  CHECK_STR(Describe(e), "resumed after 2 s (team 1, no limit); a tip still holds the match");
}
