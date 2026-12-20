-- Test probe: the human's movement and base speed, one line a call (test_lua=<from>-<to>/<step>:...): match time, place,
-- the distance to its base's middle (SM_Map_v5: 250 units on both axes), the speed since the last call,
-- MovementSpeedPercentIncrease, HP.
-- With ECONOMY_EDGE set just before ({first distance, step, calls}): each call then also teleports the human that far
-- from the base's middle and hurts it by its own hand (which doesn't end the bonus) down to half of a maximum health
-- raised by 5000, so that the next call's HP shows whether the base's regeneration reached it there; the call after the
-- last takes the added health off again.
local edge = ECONOMY_EDGE
ECONOMY_EDGE = nil
local human
for _, pid in ipairs(nPlayer.GetPlayerIds() or {}) do
  local c = nPlayer.GetPlayerControlledObjectID(pid)
  if c ~= nil and c ~= kObjIDNone and not human and not nPlayer.IsBot(c) then human = c end
end
if not human then return 'economy sample: no human player creature' end
local pos, t = nGameObject.GetPosition(human), nGameSimulator.GetMatchTime()
local s = pos.x < 0 and -1 or 1
local last, v = dgsim_economy_last, 0
if last and t > last.t then v = math.sqrt((pos.x - last.x) ^ 2 + (pos.y - last.y) ^ 2) / (t - last.t) end
local hp = nGameObject.GetHitPoints(human)
local line = string.format(
  'economy sample: match %.2f at (%.1f, %.1f), %.2f from the base, speed %.2f, bonus %.3f, hp %.0f (%+.0f)', t, pos.x, pos.y,
  math.sqrt((pos.x - s * 250) ^ 2 + (pos.y - s * 250) ^ 2), v,
  nAttribute.GetAttributeValue(human, nAttributeType.MovementSpeedPercentIncrease), hp, hp - (last and last.hp or hp))
if edge then
  local e = dgsim_economy_edge or {call = 0}
  dgsim_economy_edge = e
  if e.call < edge[3] then
    local d = edge[1] + e.call * edge[2]
    nLocomotion.TeleportToPositionAndFacing(human,
      nVector.create(s * 250 - s * d * 0.9, s * 250 - s * d * 0.43589, 0), nVector.create(-s, 0, 0))
    e.health = e.health or nAttribute.AddAttributeModifier(human, nAttributeType.MaxHealth, 5000, nAttributeOp.kAdd)
    local over = nGameObject.GetHitPoints(human) - nGameObject.GetMaxHitPoints(human) / 2
    if over > 0 then
      local snap = nAttribute.CreateAttributeSnapshot_FromObject(human, kObjIDNone)
      nGameObject.TakeDamage(snap, human, over, 0, nDescriptors.IsTrueDamage, kZeroVector)
      nAttribute.RemoveAttributeSnapshot(snap)
    end
    line = line .. string.format('; then to %g', d)
  else
    if e.health then nAttribute.RemoveAttributeModifier(human, e.health) end
    e.health = nil
    line = line .. '; the added health off'
  end
  e.call = e.call + 1
  pos = nGameObject.GetPosition(human)
end
dgsim_economy_last = {x = pos.x, y = pos.y, t = t, hp = nGameObject.GetHitPoints(human)}
return line
