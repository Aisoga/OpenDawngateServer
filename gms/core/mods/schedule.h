// MOD5b: a mod's levelling schedule on the match host, engine-free and header-only (the mods notes' *The host plays a
// mod (MOD5b)*). createGame's mod.levelling (modc.HostLevelling: the tables for levels 1-20 at index 0-19) says what
// the game's own rank rule gives with the rankgate patch; these functions compute the same from the tuning's words, so
// the host can check the block against them (dg_control_tests TestHostModVectors reads modc's vectors) and plan the
// ranks it gives itself: Q, W and E's start ranks at the deploy and the ultimate at its levels.
#pragma once

#include <array>
#include <cstdint>
#include <initializer_list>
#include <string>
#include <utility>
#include <vector>

namespace gms::mods {

// createGame's mod.levelling in plain numbers (the control channel's struct is converted to this one).
struct Levelling {
  int maxAbilityRank = 0;
  int maxUltimateRank = 0;
  std::uint32_t abilityRankFrequency = 0;   // low half: the frequency; high half: rankgate's k (Q/W/E)
  std::uint32_t ultimateRankFrequency = 0;  // low half: the frequency; high half: rankgate's kR (the ultimate)
  std::vector<int> abilityCaps;             // levels 1-20 at index 0-19
  std::vector<int> ultimateCaps;
  std::vector<int> points;                  // Level[1..20].abilityPointsGranted
  int startQ = 0, startW = 0, startE = 0, startR = 0;
  std::vector<int> ultimateLevels;          // the host ranks R to i + 1 at ultimateLevels[i]
};

inline constexpr int kLevels = 20;
inline constexpr int kMaxRank = 8;  // the engine's per-ability arrays hold 8 ranks (the mods notes' *MOD0: the spike*)

// The patched exe's Q/W/E cap (rankgate's Q/W/E piece, the mods notes' *The rank rule's patch in the release (MOD5a)*):
// min(maxRank, (level + 1 + hi) / lo) of abilityRankFrequency's halves; hi 0 is classic's (level + 1) / 2.
inline unsigned CapQwe(unsigned level, unsigned maxRank, std::uint32_t freqWord) {
  const unsigned lo = freqWord & 0xFFFFu, hi = freqWord >> 16;
  if (!lo) return 0;
  const unsigned c = (level + 1 + hi) / lo;
  return c < maxRank ? c : maxRank;
}

// The patched exe's ultimate cap with kR > 0 (rankgate's R piece, startWithAbility4 0): min(maxUltimateRank,
// (level - 1 + kR) / lo). kR 0 runs the shipped instructions, (level - 1) / lo, and the maximum from level 19 on (the
// shipped "level count - 2" case with the 21-entry Level[] every shipped level has; modc's ultimateCap, which writes
// ultimateCaps, models it the same way: a mod whose R ranks by points has kR 0).
inline unsigned CapR(unsigned level, unsigned maxRank, std::uint32_t freqWord) {
  const unsigned lo = freqWord & 0xFFFFu, kr = freqWord >> 16;
  if (!lo || level == 0) return 0;
  if (kr == 0 && level >= 19) return maxRank;
  const unsigned c = (level - 1 + kr) / lo;
  return c < maxRank ? c : maxRank;
}

// A rank's top for the host's own writes: the mod's maximum, never above the engine's 8 (0 for a maximum below 1).
inline unsigned RankTop(int maxRank) {
  return maxRank < 1 ? 0u : maxRank > kMaxRank ? static_cast<unsigned>(kMaxRank) : static_cast<unsigned>(maxRank);
}

// The ultimate's rank the host gives at a level: how many of the levels are reached.
inline unsigned UltimateRankAt(const std::vector<int>& levels, unsigned level) {
  unsigned r = 0;
  for (int l : levels)
    if (l >= 1 && level >= static_cast<unsigned>(l)) ++r;
  return r;
}

// "" when the block is one the host can play, else why not (the host refuses the mod's levelling then). Besides each
// number's range (MODFIX2 R1): the start ranks within the maxima, R's start plus its levels within maxUltimateRank, the
// tables equal to the caps the frequency words give (what the game will allow), Q/W/E's start ranks open at level 1 and
// the ultimate's rank the host plans within R's cap at every level (a rank the game would refuse is never planned).
inline std::string CheckLevelling(const Levelling& l) {
  if (l.maxAbilityRank < 1 || l.maxAbilityRank > kMaxRank) return "maxAbilityRank outside 1-8";
  if (l.maxUltimateRank < 1 || l.maxUltimateRank > kMaxRank) return "maxUltimateRank outside 1-8";
  if ((l.abilityRankFrequency & 0xFFFFu) == 0) return "abilityRankFrequency's frequency is 0";
  if ((l.ultimateRankFrequency & 0xFFFFu) == 0) return "ultimateRankFrequency's frequency is 0";
  if (l.abilityCaps.size() != kLevels || l.ultimateCaps.size() != kLevels || l.points.size() != kLevels)
    return "abilityCaps, ultimateCaps and points need 20 entries each";
  for (int p : l.points)
    if (p < 0 || p > 3) return "a level grants more than 3 points or fewer than 0";
  const int start[4] = {l.startQ, l.startW, l.startE, l.startR};
  for (int s : start)
    if (s < 0 || s > kMaxRank) return "a start rank outside 0-8";
  if (l.ultimateLevels.size() > static_cast<std::size_t>(kMaxRank)) return "more than 8 ultimate levels";
  int prev = 0;
  for (int v : l.ultimateLevels) {
    if (v < 1 || v > kLevels || v <= prev) return "ultimateLevels not rising within 1-20";
    prev = v;
  }
  for (int s = 0; s < 3; ++s)
    if (start[s] > l.maxAbilityRank) return "a Q/W/E start rank above maxAbilityRank";
  if (l.startR > l.maxUltimateRank) return "R's start rank above maxUltimateRank";
  if (static_cast<std::size_t>(l.startR) + l.ultimateLevels.size() > static_cast<std::size_t>(l.maxUltimateRank))
    return "R's start rank plus the ultimate's levels above maxUltimateRank";
  for (unsigned lv = 1; lv <= static_cast<unsigned>(kLevels); ++lv) {
    const std::string at = " at level " + std::to_string(lv);
    const int capQ = static_cast<int>(CapQwe(lv, static_cast<unsigned>(l.maxAbilityRank), l.abilityRankFrequency));
    const int capR = static_cast<int>(CapR(lv, static_cast<unsigned>(l.maxUltimateRank), l.ultimateRankFrequency));
    if (l.abilityCaps[lv - 1] != capQ) return "abilityCaps differ from abilityRankFrequency's cap" + at;
    if (l.ultimateCaps[lv - 1] != capR) return "ultimateCaps differ from ultimateRankFrequency's cap" + at;
    if (static_cast<int>(UltimateRankAt(l.ultimateLevels, lv)) + l.startR > capR)
      return "the ultimate's planned rank above its cap" + at + " (the game would refuse it)";
  }
  for (int s = 0; s < 3; ++s)
    if (start[s] > l.abilityCaps[0]) return "a Q/W/E start rank above the level-1 cap";
  return std::string();
}

// createGame's mod.levelling as the control channel decodes it (any struct with its members: int64 numbers and int64
// lists, dggms::control::CreateGame::ModLevelling) in plain numbers, every number range-checked BEFORE it is narrowed:
// a value that doesn't fit is refused, never truncated (maxAbilityRank 2^32 + 1 is no 1). "" with *out filled and
// passed by CheckLevelling, else why not.
template <class Wire>
std::string LevellingFromWire(const Wire& w, Levelling* out) {
  const auto in = [](std::int64_t v, std::int64_t lo, std::int64_t hi) { return v >= lo && v <= hi; };
  if (!in(w.maxAbilityRank, 1, kMaxRank)) return "maxAbilityRank outside 1-8";
  if (!in(w.maxUltimateRank, 1, kMaxRank)) return "maxUltimateRank outside 1-8";
  if (!in(w.abilityRankFrequency, 0, 0xFFFFFFFFll)) return "abilityRankFrequency outside 32 bits";
  if (!in(w.ultimateRankFrequency, 0, 0xFFFFFFFFll)) return "ultimateRankFrequency outside 32 bits";
  if (w.abilityCaps.size() != kLevels || w.ultimateCaps.size() != kLevels || w.points.size() != kLevels)
    return "abilityCaps, ultimateCaps and points need 20 entries each";
  for (std::size_t i = 0; i < static_cast<std::size_t>(kLevels); ++i)
    if (!in(w.abilityCaps[i], 0, kMaxRank) || !in(w.ultimateCaps[i], 0, kMaxRank)) return "a cap outside 0-8";
  for (std::int64_t p : w.points)
    if (!in(p, 0, 3)) return "a level grants more than 3 points or fewer than 0";
  for (std::int64_t s : {w.startQ, w.startW, w.startE, w.startR})
    if (!in(s, 0, kMaxRank)) return "a start rank outside 0-8";
  if (w.ultimateLevels.size() > static_cast<std::size_t>(kMaxRank)) return "more than 8 ultimate levels";
  for (std::int64_t v : w.ultimateLevels)
    if (!in(v, 1, kLevels)) return "ultimateLevels not rising within 1-20";
  Levelling l;
  l.maxAbilityRank = static_cast<int>(w.maxAbilityRank);
  l.maxUltimateRank = static_cast<int>(w.maxUltimateRank);
  l.abilityRankFrequency = static_cast<std::uint32_t>(w.abilityRankFrequency);
  l.ultimateRankFrequency = static_cast<std::uint32_t>(w.ultimateRankFrequency);
  for (std::int64_t v : w.abilityCaps) l.abilityCaps.push_back(static_cast<int>(v));
  for (std::int64_t v : w.ultimateCaps) l.ultimateCaps.push_back(static_cast<int>(v));
  for (std::int64_t v : w.points) l.points.push_back(static_cast<int>(v));
  for (std::int64_t v : w.ultimateLevels) l.ultimateLevels.push_back(static_cast<int>(v));
  l.startQ = static_cast<int>(w.startQ);
  l.startW = static_cast<int>(w.startW);
  l.startE = static_cast<int>(w.startE);
  l.startR = static_cast<int>(w.startR);
  const std::string bad = CheckLevelling(l);
  if (bad.empty()) *out = std::move(l);
  return bad;
}

// The host's own reading of the block for one level (1-20): the Q/W/E and R caps by the patched rule, and the
// ultimate's rank the host gives. Equal to the block's tables when modc wrote them (TestHostModVectors).
struct LevelPlan {
  unsigned capQwe = 0, capR = 0, ultimateRank = 0;
};
inline LevelPlan PlanLevel(const Levelling& l, unsigned level) {
  LevelPlan p;
  p.capQwe = CapQwe(level, static_cast<unsigned>(l.maxAbilityRank), l.abilityRankFrequency);
  p.capR = CapR(level, static_cast<unsigned>(l.maxUltimateRank), l.ultimateRankFrequency);
  p.ultimateRank = UltimateRankAt(l.ultimateLevels, level) + static_cast<unsigned>(l.startR);
  return p;
}

// One rank the host gives: slot 3-6 (Q, W, E, R) to `rank`.
struct RankWrite {
  int slot = 0;
  unsigned rank = 0;
};

// The ranks a player needs now: Q, W and E at their start ranks once (startRanks: the player's first plan, at its
// deploy), and R up to the ultimate's rank at its level (never down). ranks are slots 3-6's current ranks. Every rank
// is capped at the mod's maximum and at 8 (RankTop), whatever the block says (MODFIX2 R1: the writers are capped too).
inline std::vector<RankWrite> PlanRanks(const Levelling& l, bool startRanks, unsigned level, const unsigned ranks[4]) {
  std::vector<RankWrite> out;
  if (startRanks) {
    const unsigned top = RankTop(l.maxAbilityRank);
    const int start[3] = {l.startQ, l.startW, l.startE};
    for (int s = 0; s < 3; ++s) {
      const unsigned want = start[s] < 0 ? 0u : static_cast<unsigned>(start[s]) < top ? static_cast<unsigned>(start[s]) : top;
      if (want > 0 && ranks[s] < want) out.push_back({3 + s, want});
    }
  }
  const unsigned top = RankTop(l.maxUltimateRank);
  unsigned want = UltimateRankAt(l.ultimateLevels, level) + (l.startR < 0 ? 0u : static_cast<unsigned>(l.startR));
  if (want > top) want = top;
  if (want > ranks[3]) out.push_back({6, want});
  return out;
}

// R's rank the game refused at a level is tried again at the player's next level, not at every tick (MODFIX2 R1: one
// try and one log line per level, not a granted-and-taken point and two lines per tick per player). Players 0-15.
class UltimateRetry {
 public:
  UltimateRetry() {
    for (unsigned& v : refusedAt_) v = kNone;
  }
  bool ShouldTry(unsigned player, unsigned level) const { return player >= 16 || refusedAt_[player] != level; }
  void Refused(unsigned player, unsigned level) {
    if (player < 16) refusedAt_[player] = level;
  }

 private:
  static constexpr unsigned kNone = ~0u;
  unsigned refusedAt_[16];
};

// ---- the bots (MOD0b's rule, the mods notes' *Bots (R7)*) ----------------------------------------------------------------

// The index LabsPlayer_GrantXP (0x00914D80) reads skillOrder at for a bot at `level`: the ability points
// Level[1..level] grant, minus 1 (-1: none yet). levelPoints[i] is Level[i].abilityPointsGranted (index 0 = Level[0]).
inline int PointIndex(const std::vector<unsigned>& levelPoints, unsigned level) {
  int sum = 0;
  for (unsigned i = 1; i <= level && i < levelPoints.size(); ++i) sum += static_cast<int>(levelPoints[i]);
  return sum - 1;
}

// A bot's classic skillOrder without the ultimate's entries (the host ranks R itself); slots 3-5 only.
inline std::vector<int> WithoutUltimate(const std::vector<int>& order) {
  std::vector<int> out;
  for (int s : order)
    if (s >= 3 && s <= 5) out.push_back(s);
  return out;
}

// The slot (3-5) a bot ranks with its point number idx: orderNoR[idx] when its rank is below cap, else the
// lowest-ranked Q/W/E below cap (Q before W before E on a tie); 0 when none is below cap. ranks are Q, W, E's.
inline int BotSlot(const std::vector<int>& orderNoR, int idx, const unsigned ranks[3], unsigned cap) {
  if (idx >= 0 && static_cast<std::size_t>(idx) < orderNoR.size()) {
    const int s = orderNoR[static_cast<std::size_t>(idx)];
    if (s >= 3 && s <= 5 && ranks[s - 3] < cap) return s;
  }
  int best = 0;
  for (int s = 3; s <= 5; ++s)
    if (ranks[s - 3] < cap && (best == 0 || ranks[s - 3] < ranks[best - 3])) best = s;
  return best;
}

// MODFIX2 R2: the slot skillOrder[idx] must hold when bots share one BotClass (one skillOrder array in its data block;
// the same shaper on both teams, a Gladiator class twice, Clone Pick). readers are the Q/W/E ranks of every bot whose
// next level-up reads entry idx (the same next level, so the same cap), the lowest player index first. The slot is one
// below cap for every reader: orderNoR[idx] when it is, else the one with the lowest ranks summed (Q before W before E
// on a tie); with one reader exactly BotSlot. *forAll false when no slot is below cap for every reader: then the first
// reader's BotSlot (the others' level-up may meet a slot at its cap, LabsPlayer.cpp 1054, and leave the point, which
// the host spends; logged). 0 when the first reader has no slot below cap either.
inline int SharedBotSlot(const std::vector<int>& orderNoR, int idx, const std::vector<std::array<unsigned, 3>>& readers,
                         unsigned cap, bool* forAll) {
  *forAll = true;
  if (readers.empty()) return 0;
  const auto allBelow = [&](int s) {
    for (const auto& r : readers)
      if (r[static_cast<std::size_t>(s - 3)] >= cap) return false;
    return true;
  };
  const auto sum = [&](int s) {
    unsigned n = 0;
    for (const auto& r : readers) n += r[static_cast<std::size_t>(s - 3)];
    return n;
  };
  if (idx >= 0 && static_cast<std::size_t>(idx) < orderNoR.size()) {
    const int s = orderNoR[static_cast<std::size_t>(idx)];
    if (s >= 3 && s <= 5 && allBelow(s)) return s;
  }
  int best = 0;
  for (int s = 3; s <= 5; ++s)
    if (allBelow(s) && (best == 0 || sum(s) < sum(best))) best = s;
  if (best) return best;
  *forAll = readers.size() == 1;
  const unsigned first[3] = {readers[0][0], readers[0][1], readers[0][2]};
  return BotSlot(orderNoR, idx, first, cap);
}

}  // namespace gms::mods
