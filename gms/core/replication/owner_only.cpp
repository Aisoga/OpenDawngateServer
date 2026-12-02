// Modifiers that only their carrier's owner gets; see owner_only.h.
#include "core/replication/owner_only.h"

#include <algorithm>
#include <utility>

#include "core/replication/modifiers.h"

namespace gms {
namespace {

constexpr size_t kAbilityAt = 8, kInstanceAt = 12;

}  // namespace

void OwnerOnlyModifiers::Set(const std::vector<uint32_t>& guids) {
  guids_.clear();
  for (uint32_t g : guids)
    if (g && std::find(guids_.begin(), guids_.end(), g) == guids_.end()) guids_.push_back(g);
}

bool OwnerOnlyModifiers::IsOwnerOnly(uint32_t ability) const {
  return ability && std::find(guids_.begin(), guids_.end(), ability) != guids_.end();
}

bool OwnerOnlyModifiers::NoteCreated(const uint8_t* body, size_t n) {
  if (guids_.empty() || !body || n < kModifierRecordSize) return false;
  if (!IsOwnerOnly(GetU32LE(body + kAbilityAt))) return false;
  const uint32_t instance = GetU32LE(body + kInstanceAt);
  if (instance) instances_[instance] = GetU32LE(body);
  return true;
}

uint32_t OwnerOnlyModifiers::CarrierOfInstance(uint32_t instance) const {
  const auto it = instances_.find(instance);
  return it != instances_.end() ? it->second : 0u;
}

bool OwnerOnlyModifiers::Split(const Bytes& msg, size_t recordsAt, uint16_t to, uint16_t owner, bool dropEmpty,
                               std::vector<RecordsView>* views) const {
  if (guids_.empty() || !to || msg.size() < recordsAt + kModifierRecordSize) return false;
  const uint16_t others = static_cast<uint16_t>(to & ~owner);
  if (!others) return false;  // only the owner gets it
  const size_t count = (msg.size() - recordsAt) / kModifierRecordSize;
  Bytes rest(msg.begin(), msg.begin() + static_cast<std::ptrdiff_t>(recordsAt));
  size_t kept = 0;
  bool any = false;
  for (size_t r = 0; r < count; ++r) {
    const size_t at = recordsAt + r * kModifierRecordSize;
    if (IsOwnerOnly(GetU32LE(msg.data() + at + kAbilityAt))) {
      any = true;
      continue;
    }
    rest.insert(rest.end(), msg.begin() + static_cast<std::ptrdiff_t>(at),
                msg.begin() + static_cast<std::ptrdiff_t>(at + kModifierRecordSize));
    ++kept;
  }
  if (!any) return false;
  // a tail shorter than a record (none in the client's messages) stays with the others' copy as it was
  const size_t tail = recordsAt + count * kModifierRecordSize;
  rest.insert(rest.end(), msg.begin() + static_cast<std::ptrdiff_t>(tail), msg.end());
  views->clear();
  const uint16_t mine = static_cast<uint16_t>(to & owner);
  if (mine) views->push_back(RecordsView{mine, msg});
  if (kept || !dropEmpty) views->push_back(RecordsView{others, std::move(rest)});
  return true;
}

}  // namespace gms
