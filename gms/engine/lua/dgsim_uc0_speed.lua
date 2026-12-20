-- UC0 probe: the host requests the game's own modifier_Base_Movespeed
-- (declared by modifier_base_regen, requested by no script of build 854) on the human, who stands in the base.
-- test_lua=<s>:dgsim_uc0_speed.lua; dgsim_uc0_sample.lua reads the speed.
local human
for _, pid in ipairs(nPlayer.GetPlayerIds() or {}) do
  local c = nPlayer.GetPlayerControlledObjectID(pid)
  if c ~= nil and c ~= kObjIDNone and not human and not nPlayer.IsBot(c) then human = c end
end
if not human then return 'uc0 speed: no human player creature' end
local guid = nUtil.SPID('modifier_Base_Movespeed')
local before = nAttribute.GetAttributeValue(human, nAttributeType.MovementSpeedPercentIncrease)
local snap = nAttribute.CreateAttributeSnapshot_FromObject(human, kObjIDNone)
local ok, id = pcall(nModifier.RequestModifier, human, human, guid, snap, 1, kZeroVector, nil)
nAttribute.RemoveAttributeSnapshot(snap)
local inst = nModifier.GetFirstModifierByGUID(human, guid)
local pos = nGameObject.GetPosition(human)
return string.format('uc0 speed: match %.2f human %s at (%.1f, %.1f): request ok %s -> %s, instance %s, speed bonus before %.3f',
  nGameSimulator.GetMatchTime(), tostring(human), pos.x, pos.y, tostring(ok), tostring(id), tostring(inst), before)
