-- BUFFICONS probe: the jungle, Parasite and MM buffs on the human's buff bar, granted directly (no camp, no wait for
-- the 90-s spawn), so the client's buff bar shows each buff's icon (game_peek.py --mods: the "buff bar" line; pshot).
-- Each call is the next part:
--   part 1: the human's Power, then modifier_Jungle_GreenBuff (+15 Power, +10 %) and modifier_Jungle_BlueBuff;
--           Power again (the Green buff's Activate adds its modifiers at once)
--   part 2: Power and Haste (expected: Green's bonus held), then modifier_Jungle_OrangeBuff and
--           modifier_Parasite_MinorBuff
--   part 3: modifier_Parasite_MajorBuff, the 3-s procs modifier_Jungle_BlueBuff_BonusHaste and
--           modifier_Jungle_OrangeBuff_DamageReduction (three requests: 3 stacks)
--   part 4: the MM buffs (their scripts are loaded on every level): modifier_MM_GreenBuff, _BlueBuff, _OrangeBuff,
--           _Deer_MajorBuff
--   part 5 and later: each buff's state (instance, remaining seconds, stacks)
-- test_lua=20:dgsim_bufficons.lua,40:dgsim_bufficons.lua,60:dgsim_bufficons.lua,80:dgsim_bufficons.lua,100:...
-- Returns a report.
local out = {}
local function p(...)
  local t = {}
  for i = 1, select('#', ...) do t[#t + 1] = tostring((select(i, ...))) end
  out[#out + 1] = table.concat(t, ' ')
end

local BUFFS = {
  'modifier_Jungle_GreenBuff', 'modifier_Jungle_BlueBuff', 'modifier_Jungle_OrangeBuff', 'modifier_Parasite_MinorBuff',
  'modifier_Parasite_MajorBuff', 'modifier_Jungle_BlueBuff_BonusHaste', 'modifier_Jungle_OrangeBuff_DamageReduction',
  'modifier_MM_GreenBuff', 'modifier_MM_BlueBuff', 'modifier_MM_OrangeBuff', 'modifier_MM_Deer_MajorBuff',
}

local ok, err = pcall(function()
  local human
  for _, pid in ipairs(nPlayer.GetPlayerIds() or {}) do
    local c = nPlayer.GetPlayerControlledObjectID(pid)
    if c ~= nil and c ~= kObjIDNone and not human and not nPlayer.IsBot(c) then human = c end
  end
  if not human then
    p('bufficons: no human player creature')
    return
  end
  dgsim_bufficons_part = (dgsim_bufficons_part or 0) + 1
  local part = dgsim_bufficons_part
  local function attr(name)
    local okv, v = pcall(nAttribute.GetAttributeValue, human, nAttributeType[name])
    return okv and string.format('%.2f', v) or ('?' .. tostring(v))
  end
  local function state(name)
    local id = nModifier.GetFirstModifierByGUID(human, nUtil.SPID(name))
    if id == nil or id == kObjIDNone then return 'none' end
    return string.format('%s %.1fs x%s', tostring(id), nModifier.GetRemainingDuration(id) or -1,
      tostring(nModifier.GetStackCount(id)))
  end
  local function grant(name, times)
    for _ = 1, times or 1 do
      local snap = nAttribute.CreateAttributeSnapshot_FromObject(human, kObjIDNone)
      nModifier.RequestModifier(human, human, nUtil.SPID(name), snap, 1, kZeroVector, nil)
      nAttribute.RemoveAttributeSnapshot(snap)
    end
    p(string.format('bufficons part %d: granted %s%s -> %s', part, name, times and (' x' .. times) or '', state(name)))
  end
  p(string.format('bufficons part %d: human %s %s alive %s, Power %s, Haste %s', part, tostring(human),
    nGameObject.GetAssetName(human), tostring(nGameObject.IsAlive(human)), attr('Power'), attr('Haste')))
  if part == 1 then
    grant('modifier_Jungle_GreenBuff')
    p(string.format('bufficons part 1: Power after Green %s (expected +15, then +10 %%)', attr('Power')))
    grant('modifier_Jungle_BlueBuff')
  elseif part == 2 then
    grant('modifier_Jungle_OrangeBuff')
    grant('modifier_Parasite_MinorBuff')
  elseif part == 3 then
    grant('modifier_Parasite_MajorBuff')
    grant('modifier_Jungle_BlueBuff_BonusHaste')
    grant('modifier_Jungle_OrangeBuff_DamageReduction', 3)
  elseif part == 4 then
    grant('modifier_MM_GreenBuff')
    grant('modifier_MM_BlueBuff')
    grant('modifier_MM_OrangeBuff')
    grant('modifier_MM_Deer_MajorBuff')
  end
  for _, name in ipairs(BUFFS) do p(string.format('bufficons part %d: %s %s', part, name, state(name))) end
end)
if not ok then p('bufficons error: ' .. tostring(err)) end
return table.concat(out, '\n')
