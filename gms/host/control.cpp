// The match host's control channel (C1b): see control.h.
#include "control.h"

#include <windows.h>

#include <chrono>
#include <cstdint>
#include <cstdio>
#include <memory>
#include <string>
#include <vector>

#include "control/client.h"
#include "control/host_control.h"
#include "engine/bots.h"
#include "engine/gms_host.h"
#include "engine/log.h"
#include "engine/maprules.h"
#include "engine/mods.h"
#include "engine/shoprules.h"
#include "host.h"

namespace hostctl {

namespace {

using dggms::control::HostControl;

std::unique_ptr<HostControl> g_ctl;
const auto g_t0 = std::chrono::steady_clock::now();
std::int64_t g_createDeadline = 0;
std::int64_t g_finishedAt = 0;
std::string g_abortedWhy;  // G3b: EndAborted's reason; Poll exits
std::int64_t g_postGameCapMs = 105000;
bool g_warm;  // H1-live: started by dgserver's warm pool (DGGMS_WARM)
const dggms::control::CreateGame kNoGame{};
std::vector<Kick> g_kicks;  // SEATAUTH: until the next GmsHostPoll

// H5: the engine thread uses the channel; the watchdog's thread may too (GiveUp), so everything that polls or sends
// holds this lock (recursive on one thread: Poll may call Exit)
struct ChannelLock {
  CRITICAL_SECTION cs;
  ChannelLock() { InitializeCriticalSection(&cs); }
};
ChannelLock g_lock;
struct Locked {
  Locked() { EnterCriticalSection(&g_lock.cs); }
  ~Locked() { LeaveCriticalSection(&g_lock.cs); }
  Locked(const Locked&) = delete;
  Locked& operator=(const Locked&) = delete;
};

std::int64_t NowMs() {
  return std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::steady_clock::now() - g_t0).count();
}

// the channel's lines; LogTimed, as the watchdog's thread may write them while the engine thread holds the log
void ControlLog(const std::string& line) { LogTimed(5000, "%s", line.c_str()); }

int PhaseRank(const std::string& p) {
  if (p == dggms::control::kPhasePreGame) return 1;
  if (p == dggms::control::kPhaseInGame) return 2;
  if (p == dggms::control::kPhasePostGame) return 3;
  return 0;
}

}  // namespace

bool Start() {
  if (g_ctl || !HostGet().enabled) return Active();
  dggms::control::HostEnv env;
  std::string err;
  if (!dggms::control::ReadHostEnv(env, &err)) {
    if (!err.empty()) Log("control: not started: %s", err.c_str());
    return false;  // no DGGMS_CONTROL: run_session.ps1 -HostDir's hosts (D1d, G2)
  }
  g_postGameCapMs = static_cast<std::int64_t>(HostOptionInt("postgame_cap_s", 105)) * 1000;
  g_createDeadline = NowMs() + static_cast<std::int64_t>(HostOptionInt("create_timeout_s", 60)) * 1000;
  // H1-live: a host of dgserver's warm pool (DGGMS_WARM=1, gmshost.Config.Warm) waits for its game as long as it takes;
  // the control connection is its liveness either way
  char warm[8] = "";
  if (GetEnvironmentVariableA("DGGMS_WARM", warm, sizeof warm) && warm[0] == '1') {
    g_warm = true;
    g_createDeadline = INT64_MAX;
    Log("control: warm host (DGGMS_WARM): no create timeout; the level loads when createGame comes");
  }
  Locked lock;
  g_ctl.reset(new HostControl(ControlLog));
  // RULES1: this host applies startGame's rules (logs them; their behaviour comes with each rule) and its fillTeams;
  // M30: and the second set of options (rules2: the item pool "lightning"); MAPRULES4: createGame's mapRules (maprules)
  // MAPRULES8's test aid: [host] features_off=<name>[,...] leaves features out of the hello (features_off=maprules: an
  // older host, which dgserver sends no mapRules and a custom game's START refuses)
  char off[128] = "";
  HostOptionString("features_off", "", off, sizeof off);
  std::vector<std::string> features = dggms::control::HostFeatures();
  // MOD5b: "rankgate" only when this process's own exe holds the patch at both sites and both caves
  if (mods::ExeHasRankGate()) features.push_back(dggms::control::kFeatureRankGate);
  if (off[0]) {
    features = dggms::control::FeaturesWithout(features, off);
    std::string named;
    for (const std::string& f : features) named += (named.empty() ? "" : ",") + f;
    Log("control: TEST features_off=%s: the hello names [%s] (a test aid: an older host)", off, named.c_str());
  }
  g_ctl->SetFeatures(features);
  char build[64];
  std::snprintf(build, sizeof build, "dgsim %s", __DATE__);
  if (!g_ctl->Start(env, static_cast<std::int64_t>(GetCurrentProcessId()), build, NowMs(), &err)) {
    // nothing to report to: a host that can't reach its server has no match
    Exit(4, "the control channel could not be reached");
  }
  HostMark("control channel: hello sent");
  return true;
}

bool Active() { return g_ctl != nullptr; }

bool Warm() { return g_warm; }

void Poll() {
  if (!g_ctl) return;
  Locked lock;
  const std::int64_t now = NowMs();
  const bool hadGame = g_ctl->HasGame();
  const bool wasStarted = g_ctl->Started();
  g_ctl->Poll(now);
  if (!wasStarted && g_ctl->Started()) {
    // RULES1: a custom game's start. Its fillTeams (the lobby's bots setting) goes to the bots now, in the frame that
    // read it: the session answers the held HelloReqs at its next tick, and the first one plans the bots.
    const auto& r = g_ctl->StartRules();
    const auto& fill = g_ctl->StartFillTeams();
    if (r)
      Log("control: startGame: rules pick %s, shaperPool %s, shop %s, itemPool %s%s%s", r->pick.c_str(),
          r->shaperPool.c_str(), r->shop.c_str(), r->itemPool.c_str(), r->victory.empty() ? "" : ", victory ",
          r->victory.c_str());
    else
      Log("control: startGame: no rules (the standard game)");
    if (fill) {
      Log("control: startGame: fillTeams %lld (the lobby's bots setting, replacing createGame's)",
          static_cast<long long>(*fill));
      bots::SetFillTeams(static_cast<int>(*fill), "startGame");
    }
    // RULES4a: the shop rules (Shop on Death, the item pool) for every purchase from now on
    if (r) shoprules::SetFromStart(r->shop, r->itemPool);
    // RULES3: the shaper pool's classes go to the bots' draw (it runs in shaper select, after this frame)
    if (!g_ctl->StartPoolClasses().empty()) bots::SetDraftPool(g_ctl->StartPoolClasses(), "startGame");
    // WINBIND-B: the lobby's win condition (createGame's start level stays, whichever of the two came first)
    if (const auto& v = g_ctl->StartVictory()) {
      Log("control: startGame: victory kills %lld, minutes %lld, bindings %lld", static_cast<long long>(v->kills),
          static_cast<long long>(v->minutes), static_cast<long long>(v->bindings));
      maprules::SetFromStart(v->kills, v->minutes, v->bindings);
    }
  }
  if (!hadGame && g_ctl->HasGame()) {
    const auto& g = g_ctl->Game();
    Log("control: createGame: game %lld, %s, level %s, seed %lld, descriptors 0x%llX%s, fill teams %lld%s, %zu roster "
        "entr%s",
        static_cast<long long>(g.gameId), g.mode.c_str(), g.level.c_str(), static_cast<long long>(g.seed),
        static_cast<unsigned long long>(g.descriptors), g.descriptors ? "" : " (not given)",
        static_cast<long long>(g.fillTeams), g.fillTeams ? " (B10d: bots in the open seats)" : " (not asked)",
        g.roster.size(), g.roster.size() == 1 ? "y" : "ies");
    // MAPRULES4: the map's own rules (the host clamps them; [host] map_kills, map_minutes, start_level win where set)
    if (!g.mapRules.Empty()) {
      Log("control: createGame: mapRules kills %lld, minutes %lld, startLevel %lld, bindings %lld",
          static_cast<long long>(g.mapRules.kills), static_cast<long long>(g.mapRules.minutes),
          static_cast<long long>(g.mapRules.startLevel), static_cast<long long>(g.mapRules.bindings));
      maprules::SetFromCreate(g.mapRules.kills, g.mapRules.minutes, g.mapRules.startLevel, g.mapRules.bindings);
    }
    for (const auto& e : g.roster)
      Log("control:   roster: user %lld \"%s\", gameplay index %lld, team %lld, noun \"%s\"%s",
          static_cast<long long>(e.user), e.name.c_str(), static_cast<long long>(e.index),
          static_cast<long long>(e.team), e.noun.c_str(), e.bot ? ", bot" : "");
    HostMark("control channel: createGame");
  }
  for (const auto& r : g_ctl->TakeRemoved())
  {
    Log("control: removePlayer: user %lld left on the Blaze side (%s)", static_cast<long long>(r.user),
        r.reason.c_str());
    if (r.reason.find("KICKED") != std::string::npos) g_kicks.push_back(Kick{r.user, r.reason, !g_ctl->InLobby()});
  }
  if (g_ctl->AbortRequested()) Exit(0, ("abortGame: " + g_ctl->AbortReason()).c_str());
  if (g_ctl->Lost()) Exit(4, "the control connection ended");
  if (!g_abortedWhy.empty()) Exit(0, ("the game was aborted before its pre-game (G3b): " + g_abortedWhy).c_str());
  if (!g_ctl->HasGame() && now >= g_createDeadline) Exit(5, "no createGame in time ([host] create_timeout_s)");
  if (g_finishedAt) {
    const int conns = GmsHostConnections();
    if (conns == 0) Exit(0, "finished, and every GMS connection has ended");
    if (now >= g_finishedAt + g_postGameCapMs) Exit(0, "finished, and the post-game cap ([host] postgame_cap_s) is over");
  }
}

bool HasGame() { return g_ctl && g_ctl->HasGame(); }

const dggms::control::CreateGame& Game() { return g_ctl ? g_ctl->Game() : kNoGame; }

const dggms::control::RosterEntry* FindUser(std::int64_t user) { return g_ctl ? g_ctl->FindUser(user) : nullptr; }

bool InLobby() { return g_ctl && g_ctl->InLobby(); }

std::string StartPick() { return g_ctl && g_ctl->StartRules() ? g_ctl->StartRules()->pick : std::string(); }

void VerifyHello(const std::string& addr, std::int64_t user) {
  if (!g_ctl) return;
  Locked lock;
  g_ctl->SendVerifyHello(addr, user);
}

std::vector<dggms::control::HelloVerdict> TakeVerdicts() {
  if (!g_ctl) return std::vector<dggms::control::HelloVerdict>();
  Locked lock;
  return g_ctl->TakeVerdicts();
}

std::vector<Kick> TakeKicks() {
  std::vector<Kick> out;
  out.swap(g_kicks);
  return out;
}

void Ready(int port) {
  if (!g_ctl) return;
  Locked lock;
  g_ctl->Ready(port);
  HostMark("control channel: gameReady");
}

void PlayerAdded(std::int64_t user, int index) {
  if (!g_ctl) return;
  Locked lock;
  g_ctl->PlayerAdded(user, index);
}

void PlayerGone(std::int64_t user, const char* reason) {
  if (!g_ctl) return;
  Locked lock;
  g_ctl->PlayerGone(user, reason);
}

void Phase(const char* phase) {
  if (!g_ctl) return;
  Locked lock;
  if (PhaseRank(phase) <= PhaseRank(g_ctl->Phase())) return;
  g_ctl->SetPhase(phase, NowMs());
}

void PlayerFinish(const dggms::control::PlayerFinish& m) {
  if (!g_ctl) return;
  Locked lock;
  g_ctl->SendPlayerFinish(m);
}

void SeatStats(const dggms::control::SeatStats& m) {
  if (!g_ctl) return;
  Locked lock;
  g_ctl->SendSeatStats(m);
}

void MatchTimeline(const dggms::control::MatchTimeline& m) {
  if (!g_ctl) return;
  Locked lock;
  g_ctl->SendTimeline(m);
}

std::vector<dggms::control::PlayerRewards> TakeRewards() {
  if (!g_ctl) return std::vector<dggms::control::PlayerRewards>();
  Locked lock;
  return g_ctl->TakeRewards();
}

bool PlayerKarma(const dggms::control::PlayerKarma& m) {
  if (!g_ctl) return false;
  Locked lock;
  if (!g_ctl->Active()) return false;
  g_ctl->SendPlayerKarma(m);
  return true;
}

bool PauseEvent(const dggms::control::PauseEvent& m) {
  if (!g_ctl) return false;
  Locked lock;
  if (!g_ctl->Active()) return false;
  g_ctl->SendPauseEvent(m);
  return true;
}

void Finish(int winnerTeam, unsigned long long durationMs, const char* reason) {
  if (!g_ctl || g_finishedAt) return;
  Locked lock;
  dggms::control::FinishGame f;
  f.winnerTeam = winnerTeam;
  f.durationMs = static_cast<std::int64_t>(durationMs);
  f.reason = reason;
  int bindings[2] = {0, 0};
  if (maprules::Bindings(bindings)) f.bindings = {bindings[0], bindings[1]};  // WINBIND-B: a Binding race ran
  g_ctl->SendFinish(f);
  Phase(dggms::control::kPhasePostGame);
  g_finishedAt = NowMs();
  Log("control: finished; the host stays until every GMS connection has ended or for %lld s ([host] postgame_cap_s)",
      static_cast<long long>(g_postGameCapMs / 1000));
}

void EndAborted(const char* why) {
  if (!g_abortedWhy.empty()) return;
  g_abortedWhy = why && *why ? why : "aborted";
  if (g_ctl) {
    Locked lock;
    if (g_ctl->Active()) g_ctl->SendError(0, "game aborted before the pre-game: " + g_abortedWhy, false);
  }
  Log("control: the game is aborted (%s); the next frame exits without finishGame", g_abortedWhy.c_str());
}

bool ReportError(std::int64_t code, const std::string& text, bool fatal) {
  if (!g_ctl) return false;
  Locked lock;
  return g_ctl->Active() && g_ctl->SendError(code, text, fatal);
}

bool GiveUp(std::int64_t code, const std::string& text, unsigned waitMs, std::string* describe) {
  if (!g_ctl) return false;
  for (const DWORD start = GetTickCount(); !TryEnterCriticalSection(&g_lock.cs);) {
    if (GetTickCount() - start >= waitMs) return false;  // the engine thread holds it: stalled inside the channel
    Sleep(5);
  }
  const bool sent = g_ctl->Active() && g_ctl->SendError(code, text, true);
  if (g_ctl->Active()) g_ctl->Logout();
  if (describe) *describe = g_ctl->Describe();
  LeaveCriticalSection(&g_lock.cs);
  return sent;
}

void Exit(int code, const char* why) {
  Log("host: exiting (code %d): %s", code, why);
  GmsHostShutdown();  // the session's last state lines (run_session.ps1's 'host gms' line)
  if (g_ctl) {
    Locked lock;
    if (g_ctl->Active()) g_ctl->Logout();
    Log("host: %s", g_ctl->Describe().c_str());
  }
  HostMark("exit");
  TerminateProcess(GetCurrentProcess(), static_cast<UINT>(code));
  for (;;) Sleep(1000);  // TerminateProcess on the own process does not return
}

std::string Describe() {
  if (!g_ctl) return std::string();
  Locked lock;
  return g_ctl->Describe();
}

}  // namespace hostctl
