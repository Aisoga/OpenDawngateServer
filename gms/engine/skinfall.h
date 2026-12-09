// SKINFALL2: the match host's side of the skin fallback filter (gms/core/replication/skin_fallback.h, the rules; this
// module the game's parts). A custom skin's owner plays it whenever the owner's own copy holds it; every client that
// lacks the skin is shown the shaper's default skin, because no message names it an asset it lacks:
//   - Start (GmsHostStart): [host] skin_fallback (1; 0 passes everything, a test aid), createGame's skinFallback as the
//     table, then the start check: the filter's member tables against the client's reflection registry
//     (ReflectionRegistry_FindType: member count, each member's wire bytes, the rewritten members asset-typed) and every
//     pair through FindAssetById (the skin's asset and its twin both in the host's catalog). A skin whose pairs don't
//     check leaves every list (StripFailed in ShaperSelectSetup); a registry that doesn't match the tables takes every
//     skin of the table out.
//   - OnVerdict (GmsHostPoll, before the session takes the verdict): the connection's held skins, logged.
//   - OnConnected / OnDisconnected: the connection holds none (a RakNet GUID may come back on a new connection).
//   - Filter: TimedTransport::Send, the session's one way out, sends what it returns.
//   - FormatStats: the "stats skin fallback:" line, in every stats window in which the filter scanned a message.
#pragma once

#include <cstddef>
#include <cstdint>
#include <string>
#include <vector>

#include "core/common/bytes.h"
#include "core/replication/skin_fallback.h"

namespace gms {
struct ShaperContent;
}

namespace skinfallhost {

gms::skinfall::SkinFallback& Instance();

void Start();
void OnVerdict(std::uint64_t conn, const std::string& addr, std::int64_t user, bool ok,
               const std::vector<std::string>& skins);
void OnConnected(std::uint64_t conn);
void OnDisconnected(std::uint64_t conn);
// A player's shaper select content without the failed skins (logged with the player's index); the entries taken out.
int StripFailed(gms::ShaperContent* content, int index);
const gms::Bytes& Filter(std::uint64_t conn, const gms::Bytes& msg, gms::Bytes* scratch);
bool FormatStats(char* buf, std::size_t size);

}  // namespace skinfallhost
