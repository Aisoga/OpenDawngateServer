-- UC0 probe: one line of the human's movement, for a speed measured
-- from two calls: match time, position, the distance and the speed since the last call, the attributes
-- MovementSpeedPercentIncrease and MaxHealth, the base speed modifier's remaining seconds.
-- test_lua=<from>-<to>/<step>:dgsim_uc0_sample.lua. dgsim_uc0_speed.lua and dgsim_uc0_fx.lua are the actions.
local human
for _, pid in ipairs(nPlayer.GetPlayerIds() or {}) do
  local c = nPlayer.GetPlayerControlledObjectID(pid)
  if c ~= nil and c ~= kObjIDNone and not human and not nPlayer.IsBot(c) then human = c end
end
if not human then return 'uc0 sample: no human player creature' end
local pos, t = nGameObject.GetPosition(human), nGameSimulator.GetMatchTime()
local last, d, v = dgsim_uc0_last, 0, 0
if last then
  d = math.sqrt((pos.x - last.x) ^ 2 + (pos.y - last.y) ^ 2)
  if t > last.t then v = d / (t - last.t) end
end
dgsim_uc0_last = {x = pos.x, y = pos.y, t = t}
local function attr(name)
  local ok, a = pcall(nAttribute.GetAttributeValue, human, nAttributeType[name])
  return ok and string.format('%.3f', a) or '?'
end
local id = nModifier.GetFirstModifierByGUID(human, nUtil.SPID('modifier_Base_Movespeed'))
local left = 'none'
if id ~= nil and id ~= kObjIDNone then left = string.format('%.2f s left', nModifier.GetRemainingDuration(id) or -1) end
return string.format('uc0 sample: match %.2f at (%.1f, %.1f) moved %.2f, speed %.2f units/s, speed bonus %s, max health %s, base movespeed %s',
  t, pos.x, pos.y, d, v, attr('MovementSpeedPercentIncrease'), attr('MaxHealth'), left)
