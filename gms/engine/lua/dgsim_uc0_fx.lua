-- UC0 probe: status_hasted.ServerEventDef (Tailwind's speed effect) held
-- on the human without any modifier: the first call attaches it as modifier_Item_Tailwind does, the next removes it,
-- and so on. test_lua=<s>:dgsim_uc0_fx.lua,<s>:dgsim_uc0_fx.lua
local human
for _, pid in ipairs(nPlayer.GetPlayerIds() or {}) do
  local c = nPlayer.GetPlayerControlledObjectID(pid)
  if c ~= nil and c ~= kObjIDNone and not human and not nPlayer.IsBot(c) then human = c end
end
if not human then return 'uc0 fx: no human player creature' end
local t = nGameSimulator.GetMatchTime()
if dgsim_uc0_handle ~= nil then
  local h = dgsim_uc0_handle
  dgsim_uc0_handle = nil
  local ok, err = pcall(nEffect.DestroyEffect, human, false, h)
  return string.format('uc0 fx: match %.2f removed handle %s from %s: ok %s %s', t, tostring(h), tostring(human), tostring(ok), tostring(err))
end
local ok, h = pcall(nEffect.CreateEffect, true, nUtil.GetAsset('status_hasted.ServerEventDef'), human, kZeroVector, kZeroVector,
  human, nGameObject.GetTeam(human), 0, kObjIDNone, kZeroVector, 0)
if ok then dgsim_uc0_handle = h end
return string.format('uc0 fx: match %.2f status_hasted on %s: ok %s, handle %s', t, tostring(human), tostring(ok), tostring(h))
