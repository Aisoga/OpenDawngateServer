// gms/core/pause (PAUSE1): the pause's bytes and rules: requests by
// player index and team, the three pauses, the other team's 60 s, the 5 minutes, the countdown, solo practice,
// spectators, bots, a matchmade game's refusal, the rules' clock.
#include <cstdint>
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
  CHECK(o.Empty());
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
