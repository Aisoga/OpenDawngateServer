// Modifiers that only their carrier's owner gets (gms/core, no game addresses).
//
// The role-vim tooltip's carriers (gms/core/stats/rolevim.h) hold one player's numbers as stack counts. Its own client
// reads them; nobody else needs them, so every message about such a modifier goes to the player whose creature carries
// it and to nobody else, spectators included:
//   - ModifierCreated (AB, one 41-byte record) and its ModifierUpdated (AC) and ModifierDeleted (AD): the recipients
//     limited to the owner (Recipients);
//   - the records of ObjectCreateComplete (8F) and ObjectExitFoW (95), which carry every modifier of their object: the
//     owner gets them as they are, everyone else without the owner-only records (Split). The client reads n records
//     to the message's end, so a record can simply be left out. An AB left without its record isn't sent at all.
// The engine side names the GUIDs (Set) and tells each carrier's owner as a player mask (one bit, 0 when unknown: then
// nobody gets the owner-only records).
#pragma once

#include <cstddef>
#include <cstdint>
#include <map>
#include <vector>

#include "core/common/bytes.h"

namespace gms {

struct RecordsView {
  uint16_t players = 0;
  Bytes msg;
};

class OwnerOnlyModifiers {
 public:
  // Replaces the set of owner-only static GUIDs; an empty set switches the routing off.
  void Set(const std::vector<uint32_t>& guids);
  bool Any() const { return !guids_.empty(); }
  bool IsOwnerOnly(uint32_t ability) const;

  // AB's body: an owner-only record's instance is remembered (with its carrier), so its AC and AD are routed without
  // the registry. True if the record is owner-only.
  bool NoteCreated(const uint8_t* body, size_t n);
  // The carrier of a remembered owner-only instance, 0 for any other.
  uint32_t CarrierOfInstance(uint32_t instance) const;
  // The instance ended (its AD was sent); forgotten.
  void Forget(uint32_t instance) { instances_.erase(instance); }

  // The recipients of a message about one owner-only instance: `to` & `owner`; `to` for any other message.
  static uint16_t Recipients(bool ownerOnly, uint16_t to, uint16_t owner) {
    return ownerOnly ? static_cast<uint16_t>(to & owner) : to;
  }

  // A message whose 41-byte records start at `recordsAt` (AB 1, 8F and 95 5), to `to`, its carrier's owner `owner`.
  // False (views untouched) when every recipient may have `msg` as it is: no owner-only record, or only the owner among
  // the recipients. Else true, and `views` gets the owner's copy (msg itself) and the others' copy without the
  // owner-only records; with `dropEmpty` (an AB) a copy without any record is left out, so `views` may be empty.
  bool Split(const Bytes& msg, size_t recordsAt, uint16_t to, uint16_t owner, bool dropEmpty,
             std::vector<RecordsView>* views) const;

 private:
  std::vector<uint32_t> guids_;
  std::map<uint32_t, uint32_t> instances_;  // owner-only instance -> carrier
};

}  // namespace gms
