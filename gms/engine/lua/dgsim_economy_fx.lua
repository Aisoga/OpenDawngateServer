-- Test probe: an effect held on the human, to look at it (the choice of a visible effect for a mod's base speed).
-- ECONOMY_FX (a global set just before): the name of a ServerEventDef to attach, or 'off' to take the last one off,
-- or 'place' to stand the human at the test's place. Returns a report line.
local name = ECONOMY_FX
ECONOMY_FX = nil
local line
local ok, err = pcall(function()
  local human
  for _, pid in ipairs(nPlayer.GetPlayerIds() or {}) do
    local c = nPlayer.GetPlayerControlledObjectID(pid)
    if c ~= nil and c ~= kObjIDNone and not human and not nPlayer.IsBot(c) then human = c end
  end
  if not human then line = 'no human player creature' return end
  if name == 'place' then
    nLocomotion.TeleportToPositionAndFacing(human, nVector.create(-120, -190, 0), nVector.create(1, 0, 0))
    line = 'the human at (-120, -190)'
    return
  end
  if dgsim_economy_fx then
    nEffect.DestroyEffect(human, false, dgsim_economy_fx)
    line = 'handle ' .. tostring(dgsim_economy_fx) .. ' taken off'
    dgsim_economy_fx = nil
  end
  if name ~= 'off' then
    local h = nEffect.CreateEffect(true, nUtil.GetAsset(name .. '.ServerEventDef'), human, kZeroVector, kZeroVector, human,
      nGameObject.GetTeam(human), 0, kObjIDNone, kZeroVector, 0)
    if h ~= nil and h ~= 0 then dgsim_economy_fx = h end
    line = (line and line .. '; ' or '') .. 'attached, handle ' .. tostring(h)
  end
end)
if not ok then line = 'ERROR ' .. tostring(err) end
return string.format('economy fx %s: match %.2f: %s', tostring(name), nGameSimulator.GetMatchTime(), tostring(line))
