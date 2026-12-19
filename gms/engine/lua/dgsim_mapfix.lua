-- MAPLUA: the host's fix-ups of MM_Map_v3's own scripts, over their tables after the level's scripts are loaded; the
-- game's data stays as it is (gms/core/matchflow/mapfix.h). gms/engine/mapfix.cpp runs this
-- chunk on the server's lua_State at the level start (and again once a second until everything is in), after its
-- switches: dgsim_mapfix.wanted (false: [host] map_script_fixups=0) for points 1 and 2,
-- dgsim_mapfix.wardKeepsRecall (true only with [host] ward_keeps_recall=1; off by default since WARDOFF) for point 3,
-- a change on every level, dgsim_mapfix.killStackOnce (false only with [host] kill_stack_once=0) for point 4 and
-- dgsim_mapfix.butterflyOnce (false only with [host] butterfly_once=0) for point 5, corrections on every level.
-- Returns a one-line state.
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
--   4. On every level, under its own switch dgsim_mapfix.killStackOnce (on unless false: [host] kill_stack_once=0;
--      KILLSTACK 2026-12-15), a deliberate correction towards the items' text ("Killing a minion, creature, or worker
--      permanently grants ..."): Might, Strife and Decay give one stack per kill. Their OnDealtDamage tests only
--      `not IsAlive(dealtDamageTarget)`, so a hit dealt inside another hit's OnDealtDamage that kills (Kensu's Q bonus,
--      Energy's zap, ...) stacks in its own event and again when the outer event reaches the item (the engine calls
--      a shaper's untimed modifiers oldest first, so this happens when the dealer of the nested hit is older than
--      the item). The wrapper skips a call whose target is dead and is one
--      this instance has already seen dead at the same game time (nGameSimulator.GetGameTime; the instance's private
--      table keeps the set, as the scripts keep healthModRemoval there); every other call goes to the script's own
--      handler. So the first event that sees the death stacks; two targets killed by one attack give two stacks.
--      dgsim_mapfix.killSkips counts the calls skipped.
--   5. On every level, under its own switch dgsim_mapfix.butterflyOnce (on unless false: [host] butterfly_once=0;
--      ZERIBFLY 2026-12-18): Zeri's W (ability_Artist_W_Shred) never sends a second butterfly while one is in the air.
--      Its CanUse refuses that (`inFlight`), but the flag is set by the cast's own Tick, which first runs later than the
--      request: a W whose walk-up ends in one tick and a W clicked on another ally before that Tick ran both pass
--      CanUse, and both Ticks send a butterfly. The second one is stray: once it returns to a Zeri who already holds the
--      first, its projectile has her as owner and target and target types without Self, hits nobody, and `inFlight`
--      stays set, so the W is refused until her next respawn. The wrapper asks the script's own question again when a
--      cast begins: a cast that finds `inFlight` set ends at once and pays no cooldown; every other one is the script's.
--      dgsim_mapfix.butterflySkips counts the casts ended.
-- Test: gms/engine/lua/tests/test_dgsim_mapfix.lua (re/scripts/bots_lua_check.py --callers).

dgsim_mapfix = dgsim_mapfix or {}
local M = dgsim_mapfix
M.version = '4'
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

-- The three items whose OnDealtDamage gives a stack per dead target (point 4): Might, Strife, Decay.
M.killItems = {
  { name = 'modifier_Item_Legendary_OnLastHit_PermanentPowerHealthCapped', item = 'Might' },
  { name = 'modifier_Item_Legendary_OnLastHit_PermanentPowerHealth', item = 'Strife' },
  { name = 'modifier_Item_Legendary_OnLastHit_PermanentPowerHealthCapped_Decay', item = 'Decay' },
}

-- One stack per kill: a call for a target this instance has already seen dead at the same game time is skipped.
local function fixKillStack(t)
  local F = nAbilityFns
  -- the script's own handler, also when a new dgsim_mapfix table (a second run) finds the wrapper already in place
  local onDealt = rawget(t, 'dgsimKillStackOrig') or t[F.OnDealtDamage]
  if type(onDealt) ~= 'function' then return 'skipped (no OnDealtDamage)' end
  if not (type(nGameSimulator) == 'table' and nGameSimulator.GetGameTime and type(nGameObject) == 'table' and
          nGameObject.IsAlive) then
    return 'skipped (no nGameSimulator.GetGameTime or nGameObject.IsAlive)'
  end
  t.dgsimKillStackOrig = onDealt
  t[F.OnDealtDamage] = function(p)
    local target = p and p.dealtDamageTarget
    if target ~= nil and not nGameObject.IsAlive(target) then
      local now = nGameSimulator.GetGameTime()
      local seen = p.dgsimDeadSeen
      if seen == nil or seen.time ~= now then
        seen = { time = now, ids = {} }
        p.dgsimDeadSeen = seen
      elseif seen.ids[target] then
        M.killSkips = (M.killSkips or 0) + 1
        return true  -- what the script's own handler returns
      end
      seen.ids[target] = true
    end
    return onDealt(p)
  end
  return 'applied'
end

-- One stack per kill (point 4): adds its part, returns how many of the three tables aren't loaded yet.
local function applyKillStack(parts)
  M.done.killStack = M.done.killStack or {}
  local pending, states = 0, {}
  for _, k in ipairs(M.killItems) do
    if not M.done.killStack[k.name] then
      local t = global(k.name)
      if type(t) == 'table' and type(nAbilityFns) == 'table' then M.done.killStack[k.name] = fixKillStack(t) end
    end
    local s = M.done.killStack[k.name]
    if not s then pending = pending + 1 end
    states[#states + 1] = k.item .. ' ' .. (s or 'waiting')
  end
  parts[#parts + 1] = 'one stack per kill: ' .. table.concat(states, ', ')
  return pending
end

-- Zeri's W sends no second butterfly while one is in the air (point 5): a cast that begins with the script's own
-- `inFlight` flag set ends at once.
local function fixButterfly(t)
  local F = nAbilityFns
  -- the script's own Tick, also when a new dgsim_mapfix table (a second run) finds the wrapper already in place
  local tick = rawget(t, 'dgsimButterflyOrig') or t[F.Tick]
  if type(tick) ~= 'function' then return 'skipped (no Tick)' end
  local flag = t.inFlightBool
  if flag == nil then return 'skipped (no inFlightBool)' end
  if not (type(nAgent) == 'table' and nAgent.GetBlackboardData_Bool) then
    return 'skipped (no nAgent.GetBlackboardData_Bool)'
  end
  t.dgsimButterflyOrig = tick
  t[F.Tick] = function(p)
    if nAgent.GetBlackboardData_Bool(p.myObjectID, flag) then
      M.butterflySkips = (M.butterflySkips or 0) + 1
      return
    end
    return tick(p)
  end
  return 'applied'
end

-- One butterfly (point 5): adds its part, returns 1 while ability_Artist_W_Shred isn't loaded.
local function applyButterfly(parts)
  if not M.done.butterfly then
    local t = global('ability_Artist_W_Shred')
    if type(t) == 'table' and type(nAbilityFns) == 'table' then M.done.butterfly = fixButterfly(t) end
  end
  -- MOD5b: in a game with a mod (dgsim_mods.lua ran first and set dgsim_mods.id) Zeri plays the variant script
  -- ability_Artist_W_Shred_mod_<id> when the mod has one: its Tick gets the same fix
  local mods = global('dgsim_mods')
  if type(mods) == 'table' and type(mods.id) == 'string' and not M.done.butterflyMod then
    local v = global('ability_Artist_W_Shred_mod_' .. mods.id)
    if type(v) == 'table' and type(nAbilityFns) == 'table' then
      M.done.butterflyMod = fixButterfly(v)
    else
      M.done.butterflyMod = 'no variant (the base\'s script plays)'
    end
  end
  parts[#parts + 1] = 'one butterfly: ' .. (M.done.butterfly or 'waiting') ..
                      (M.done.butterflyMod and ('; its variant: ' .. M.done.butterflyMod) or '')
  return M.done.butterfly and 0 or 1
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

-- Applies what isn't applied yet; returns the state line. MM's fix-ups, one stack per kill and one butterfly are on
-- unless set to false; the ward that keeps a recall is off unless set to true (WARDOFF).
function M.Apply()
  local mm, ward, kill = M.wanted ~= false, M.wardKeepsRecall == true, M.killStackOnce ~= false
  local butterfly = M.butterflyOnce ~= false
  if not mm and not ward and not kill and not butterfly then return 'dgsim_mapfix ' .. M.version .. ': fix-ups off' end
  local parts, pending = {}, 0
  if mm then pending = pending + applyMm(parts) else parts[#parts + 1] = 'MM_Map_v3 fix-ups off' end
  if ward then pending = pending + applyRecallWard(parts) else parts[#parts + 1] = 'ward keeps recall off' end
  if kill then pending = pending + applyKillStack(parts) else parts[#parts + 1] = 'one stack per kill off' end
  if butterfly then pending = pending + applyButterfly(parts) else parts[#parts + 1] = 'one butterfly off' end
  M.pending = pending
  return 'dgsim_mapfix ' .. M.version .. ': ' .. table.concat(parts, '; ') .. (pending > 0 and ' (pending ' .. pending .. ')' or '')
end

return M.Apply()
