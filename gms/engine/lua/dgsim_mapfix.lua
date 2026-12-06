-- MAPLUA: the host's fix-ups of MM_Map_v3's own scripts, over their tables after the level's scripts are loaded; the
-- game's data stays as it is (gms/core/matchflow/mapfix.h). gms/engine/mapfix.cpp runs this
-- chunk on the server's lua_State at the level start (and again once a second until everything is in), after its
-- switches: dgsim_mapfix.wanted (false: [host] map_script_fixups=0) for points 1 and 2, and
-- dgsim_mapfix.wardKeepsRecall (true only with [host] ward_keeps_recall=1; off by default since WARDOFF) for point 3,
-- a change on every level. Returns a one-line state.
--   1. modifier_MM_BlueBuff.bonusHasteMod and modifier_MM_OrangeBuff.damageReductionMod name modifiers no script
--      defines (modifier_MM_BlueBuff_BonusHaste, modifier_MM_OrangeBuff_DamageReduction): each request asserted
--      LabsAbilities.cpp 2346 and gave nothing. They are pointed at the SM siblings' GUIDs
--      (modifier_Jungle_BlueBuff_BonusHaste, modifier_Jungle_OrangeBuff_DamageReduction), which the client knows too.
--      Skipped when a script defines the missing name after all, or the sibling isn't loaded.
--   2. modifier_MM_regenSpeed removes "modifier 0" (its Tick, Deactivate, OnDealtDamage; OnTookDamage on kObjIDNone):
--      the project's own functions (written from the script's evident intent, not taken from the game) keep the
--      handle its Activate returned and remove that, once. OnTookDamage removes it too [assumed: the twin of
--      OnDealtDamage; the original passes kObjIDNone, which removes nothing].
--   3. On every level, under its own switch dgsim_mapfix.wardKeepsRecall (true: [host] ward_keeps_recall=1; off unless
--      set to true, WARDOFF 2026-12-03), not a fix but a deliberate change: modifier_returntobase.OnAbilityUsed ends the recall on any ability cast, including
--      a ward placed inside its cast range (requiresAgent = false, so the cast itself doesn't interrupt the recall).
--      ability_Item_Ward and ability_Outlaw_Passive_Ward return true, so a ward in range keeps the recall; every other
--      ability still goes to the script's own handler (false). A ward out of range still ends the recall: the command
--      queue interrupts it when the ward is queued, and the shaper walks.
-- Test: gms/engine/lua/tests/test_dgsim_mapfix.lua (re/scripts/bots_lua_check.py --callers).

dgsim_mapfix = dgsim_mapfix or {}
local M = dgsim_mapfix
M.version = '2'
M.done = M.done or {}

local function global(name)
  if type(_G) == 'table' then return rawget(_G, name) end
  return nil
end

M.redirects = {
  { holder = 'modifier_MM_BlueBuff', field = 'bonusHasteMod', missing = 'modifier_MM_BlueBuff_BonusHaste',
    sibling = 'modifier_Jungle_BlueBuff_BonusHaste' },
  { holder = 'modifier_MM_OrangeBuff', field = 'damageReductionMod', missing = 'modifier_MM_OrangeBuff_DamageReduction',
    sibling = 'modifier_Jungle_OrangeBuff_DamageReduction' },
}

-- One redirect: 'applied', 'kept (defined)', 'waiting' (a table not loaded yet) or 'skipped (...)'.
local function redirect(r)
  local h = global(r.holder)
  if type(h) ~= 'table' then return 'waiting' end
  if type(global(r.missing)) == 'table' then return 'kept (' .. r.missing .. ' is defined)' end
  if type(global(r.sibling)) ~= 'table' then return 'waiting' end
  if not (nUtil and nUtil.SPID) then return 'skipped (no nUtil.SPID)' end
  local want = nUtil.SPID(r.sibling)
  local was = h[r.field]
  if was ~= nUtil.SPID(r.missing) and was ~= want then
    return 'skipped (' .. r.holder .. '.' .. r.field .. ' names something else)'
  end
  h[r.field] = want
  return 'applied'
end

-- The haste's handle: the one Activate kept, removed at most once.
local function removeSpeed(p)
  if p.dgsimSpeedMod ~= nil then
    nAttribute.RemoveAttributeModifier(p.myObjectID, p.dgsimSpeedMod)
    p.dgsimSpeedMod = nil
  end
end

local function fixRegenSpeed(t)
  local F = nAbilityFns
  local activate = t[F.Activate]
  if type(activate) ~= 'function' then return false end
  t[F.Activate] = function(p)
    local r = activate(p)  -- the script's own: p.translatedToken = the MovementSpeedPercentIncrease modifier
    p.dgsimSpeedMod = p.translatedToken
    return r
  end
  t[F.Tick] = function(p)
    nThread.WaitForXSeconds(2, p.snapshot)
    removeSpeed(p)
    p.translatedToken = nAttribute.AttributeInterpolate(p.myObjectID, p.snapshot, nAttributeType.MovementSpeed, 3, 0,
                                                        0.2, 20, nAttributeOp.kPercentChangeBest)
  end
  t[F.Deactivate] = function(p)
    removeSpeed(p)
    if p.effectToDestroy ~= nil then
      nEffect.DestroyEffect(p.myObjectID, false, p.effectToDestroy)
    end
  end
  t[F.OnDealtDamage] = function(p) removeSpeed(p) end
  t[F.OnTookDamage] = function(p) removeSpeed(p) end
  return true
end

-- A ward cast keeps the recall; every other ability goes to the script's own OnAbilityUsed.
local function fixRecallWard(t)
  local F = nAbilityFns
  local onUsed = t[F.OnAbilityUsed]
  if type(onUsed) ~= 'function' then return 'skipped (no OnAbilityUsed)' end
  if not (nUtil and nUtil.SPID) then return 'skipped (no nUtil.SPID)' end
  local ward = nUtil.SPID('ability_Item_Ward')
  local outlawWard = nUtil.SPID('ability_Outlaw_Passive_Ward')
  t[F.OnAbilityUsed] = function(p)
    local a = p and p.abilityUsedAbility
    if a ~= nil and (a == ward or a == outlawWard) then return true end
    return onUsed(p)
  end
  return 'applied'
end

-- MM_Map_v3's fix-ups (points 1 and 2): adds their parts to `parts`, returns how many still wait.
local function applyMm(parts)
  local pending = 0
  for _, r in ipairs(M.redirects) do
    local s = M.done[r.holder]
    if s == nil or s == 'waiting' then
      s = redirect(r)
      M.done[r.holder] = s
    end
    if s == 'waiting' then pending = pending + 1 end
    parts[#parts + 1] = r.holder .. '.' .. r.field .. ' -> ' .. r.sibling .. ': ' .. s
  end
  if not M.done.regenSpeed then
    local t = global('modifier_MM_regenSpeed')
    if type(t) == 'table' and type(nAbilityFns) == 'table' then
      M.done.regenSpeed = fixRegenSpeed(t) and 'applied' or 'skipped (no Activate)'
    end
  end
  if not M.done.regenSpeed then pending = pending + 1 end
  parts[#parts + 1] = 'modifier_MM_regenSpeed handle: ' .. (M.done.regenSpeed or 'waiting')
  return pending
end

-- The ward that keeps a recall (point 3): adds its part, returns 1 while modifier_returntobase isn't loaded.
local function applyRecallWard(parts)
  if not M.done.recallWard then
    local t = global('modifier_returntobase')
    if type(t) == 'table' and type(nAbilityFns) == 'table' then
      M.done.recallWard = fixRecallWard(t)
    end
  end
  parts[#parts + 1] = 'modifier_returntobase ward: ' .. (M.done.recallWard or 'waiting')
  return M.done.recallWard and 0 or 1
end

-- Applies what isn't applied yet; returns the state line. MM's fix-ups are on unless set to false; the ward that keeps
-- a recall is off unless set to true (WARDOFF).
function M.Apply()
  local mm, ward = M.wanted ~= false, M.wardKeepsRecall == true
  if not mm and not ward then return 'dgsim_mapfix ' .. M.version .. ': fix-ups off' end
  local parts, pending = {}, 0
  if mm then pending = pending + applyMm(parts) else parts[#parts + 1] = 'MM_Map_v3 fix-ups off' end
  if ward then pending = pending + applyRecallWard(parts) else parts[#parts + 1] = 'ward keeps recall off' end
  M.pending = pending
  return 'dgsim_mapfix ' .. M.version .. ': ' .. table.concat(parts, '; ') .. (pending > 0 and ' (pending ' .. pending .. ')' or '')
end

return M.Apply()
