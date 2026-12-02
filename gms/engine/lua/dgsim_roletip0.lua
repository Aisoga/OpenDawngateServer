-- ROLETIP0 probe: the role-vim tooltip's bridge with EA's own chain. The host carries a number as the stack count of
-- an icon-less modifier on the human (modifier_Item_Legendary_OnTookMagicalDamage_StoreDamage_Stacks: no icon, no
-- name, maxStackCount 100000, ends at the agent's death); a HUD class on the client asks
-- Global.GetAbilityDescription("modifier_Item_Legendary_OnTookMagicalDamage_StoreDamage"), whose TranslateToken
-- "storedDamage" reads that stack count from the client's agent summary.
-- Each call is the next part (global dgsim_roletip0 counts them):
--   part 1: the human, then RequestModifier of the Stacks modifier and SetStackCount 100
--   parts 2-4: SetStackCount 250, 4000, 77777
--   part 5: KillObject on the human (the Stacks modifier ends at its death: OnAgentDeath)
--   part 6 and later: the human's state; once it is alive again and the modifier is missing, it is requested again
--     with 12345, then each later part sets the next of 31337, 2, 64000 (and keeps 64000)
-- test_lua=20-140/10:dgsim_roletip0.lua (13 calls, every 10 s from 20 s after EnterGame)
-- Every line starts with "roletip0". Returns a report.
local out = {}
local function p(...)
  local t = {}
  for i = 1, select('#', ...) do t[#t + 1] = tostring((select(i, ...))) end
  out[#out + 1] = 'roletip0 ' .. table.concat(t, ' ')
end

local STACKS = 'modifier_Item_Legendary_OnTookMagicalDamage_StoreDamage_Stacks'
local S = dgsim_roletip0 or { part = 0, after = { 12345, 31337, 2, 64000 }, afterAt = 0 }
dgsim_roletip0 = S

local ok, err = pcall(function()
  local human
  for _, pid in ipairs(nPlayer.GetPlayerIds() or {}) do
    local c = nPlayer.GetPlayerControlledObjectID(pid)
    if c ~= nil and c ~= kObjIDNone and not human and not nPlayer.IsBot(c) then human = c end
  end
  if not human then
    p('no human player creature')
    return
  end
  S.part = S.part + 1
  local part = S.part
  local guid = nUtil.SPID(STACKS)
  local function inst()
    local id = nModifier.GetFirstModifierByGUID(human, guid)
    if id == nil or id == kObjIDNone then return nil end
    return id
  end
  local function state()
    local id = inst()
    if not id then return 'none' end
    return string.format('%s x%s', tostring(id), tostring(nModifier.GetStackCount(id)))
  end
  local function request()
    local snap = nAttribute.CreateAttributeSnapshot_FromObject(human, kObjIDNone)
    local id = nModifier.RequestModifier(human, human, guid, snap, 1, kZeroVector, nil)
    nAttribute.RemoveAttributeSnapshot(snap)
    return id
  end
  local function set(n)
    local id = inst()
    if not id then
      p(string.format('part %d: set %d: no instance', part, n))
      return
    end
    nModifier.SetStackCount(id, n)
    p(string.format('part %d: set %d -> %s', part, n, state()))
  end
  local alive = nGameObject.IsAlive(human)
  p(string.format('part %d: human %s %s alive %s, stacks modifier %s', part, tostring(human),
    nGameObject.GetAssetName(human), tostring(alive), state()))
  if part == 1 then
    local id = request()
    p(string.format('part 1: requested -> %s (returned %s)', state(), tostring(id)))
    set(100)
  elseif part == 2 then
    set(250)
  elseif part == 3 then
    set(4000)
  elseif part == 4 then
    set(77777)
  elseif part == 5 then
    nGameObject.KillObject(human)
    p(string.format('part 5: killed; alive %s, stacks modifier %s', tostring(nGameObject.IsAlive(human)), state()))
  elseif alive then
    if not inst() and S.afterAt == 0 then
      local id = request()
      p(string.format('part %d: respawned; requested again -> %s (returned %s)', part, state(), tostring(id)))
      S.afterAt = 1
      set(S.after[1])
    elseif S.afterAt > 0 and S.afterAt < #S.after then
      S.afterAt = S.afterAt + 1
      set(S.after[S.afterAt])
    end
  end
end)
if not ok then p('error: ' .. tostring(err)) end
return table.concat(out, '\n')
