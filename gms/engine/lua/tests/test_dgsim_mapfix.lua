-- MAPLUA: dgsim_mapfix.lua over the game's own MM_Map_v3 scripts, run in a stub world. The scripts are game content,
-- read from the gitignored re/out/serverdata_lua/lua at run time and never committed; this file is our own code.
--   java -cp luaj-jse-2.0.3.jar lua test_dgsim_mapfix.lua <scripts dir> <dgsim_mapfix.lua>
-- (re/scripts/bots_lua_check.py --callers runs it). Checks:
--   - before the fix-up the Flocklord's Blue and Orange buffs request the missing MM sub-modifiers;
--   - after it they request modifier_Jungle_BlueBuff_BonusHaste / _OrangeBuff_DamageReduction (a non-basic ability
--     used; damage dealt by a non-item), and still nothing for a basic attack or an item;
--   - the fix-up waits while a table is missing, keeps a missing name that a script defines after all, and is off with
--     dgsim_mapfix.wanted = false;
--   - modifier_MM_regenSpeed removes the handle its Activate got (never "modifier 0"), once;
--   - modifier_returntobase lets ward casts return true while other abilities still end the recall, waits while the
--     table is missing, and has its own switch (dgsim_mapfix.wardKeepsRecall, off unless true since WARDOFF): each
--     switch works without the other;
--   - KILLSTACK: Might, Strife and Decay give one stack per kill: a nested hit's event then the outer one on the same
--     dead target (one stack), a plain kill (one), two targets of one attack (two), the same id dead at a later time
--     (one more), a second run doesn't wrap twice, and dgsim_mapfix.killStackOnce = false leaves the scripts as
--     shipped (two stacks);
--   - ZERIBFLY: Zeri's W sends one butterfly: two casts that both passed CanUse before either Tick ran send one
--     projectile and pay one cooldown, the next cast after the landing goes through, a second run doesn't wrap twice,
--     it waits while the table is missing, and dgsim_mapfix.butterflyOnce = false leaves the script as shipped (two).
-- Prints "N checks, M failed".

local scriptsDir, fixFile = arg[1], arg[2]
local checks, failed = 0, 0
local function check(ok, msg)
  checks = checks + 1
  if not ok then
    failed = failed + 1
    print('FAIL ' .. msg)
  end
end

-- ---- the stub world ------------------------------------------------------------------------------------------------
local world = { requests = {}, removed = {}, nextMod = 6 }
kObjIDNone = 0
kZeroVector = { x = 0, y = 0, z = 0 }
nAbilityFns = { TranslateToken = 1, Activate = 2, Tick = 3, Deactivate = 4, OnAbilityUsed = 5, OnDealtDamage = 6,
                OnTookDamage = 7, OnStackModifier = 8, AbsorbDamage = 9, OnUtilityUsed = 10, OnHitTarget = 11,
                OnUnStackModifier = 12 }
nActivationType = { Unique = 1, Stacks = 2 }
nDeactivationType = { OnDuration = 1, OnAgentDeath = 2, OnAgentDestroyed = 4 }
nDescriptors = { IsBuff = 1, IsBasic = 2, IsItem = 4, DoesNotGenerateAbilityUsedCallback = 8 }
nAttributeType = { Haste = 1, PhysicalDamageReduction = 2, MovementSpeedPercentIncrease = 3, MovementSpeed = 4,
                   DamageReduction = 5, MaxHealth = 6, Power = 7 }
nAttributeOp = { kAdd = 1, kPercentChangeBest = 2 }
nBit = { Or = function(a, b) return (a or 0) + (b or 0) end }
nUtil = { SPID = function(s) return 'spid:' .. s end, GetAsset = function(s) return s end,
          ToGUID = function(s) return s end }
nAbility = {
  create = function() return {} end,
  RegisterAbility = function() end,
  GetRankedValue = function(v) return v[1] end,
  CheckDescriptors_AnyMatch = function(want, have) return have % (want * 2) >= want end,
}
nModifier = {
  RequestModifier = function(_, _, guid) world.requests[#world.requests + 1] = guid end,
  GetFirstModifierByGUID = function() return 1 end,
  GetStackCount = function() return 0 end,
  AgentHasModifierMatchingGUID = function() return true end,
  SetDuration = function() end,
}
nAttribute = {
  AddAttributeModifier = function() world.nextMod = world.nextMod + 1 return world.nextMod end,
  AddHealthModifierWithoutHealing = function() world.nextMod = world.nextMod + 1 return world.nextMod end,
  UpdateAttributeModifier = function() end,
  RemoveAttributeModifier = function(obj, h) world.removed[#world.removed + 1] = { obj = obj, h = h } end,
  AttributeInterpolate = function() return 'interp' end,
}
-- KILLSTACK's world: a target is alive unless world.alive[id] == false; the game time is world.time
world.alive, world.time = {}, 10
local vmeta = { __add = function(a, b) return a end }
nVector = { create = function(x, y, z) return setmetatable({ x = x, y = y, z = z }, vmeta) end }
nGameSimulator = { GetGameTime = function() return world.time end }
nGameObject = {
  IsAlive = function(id) return world.alive[id] ~= false end,
  IsStructure = function() return false end,
  GetMaxHitPoints = function() return 500 end,
  GetHitPoints = function() return 500 end,
  GetPosition = function() return nVector.create(0, 0, 0) end,
}
nPlayer = { IsPlayerControlledObject = function() return false end }
nTable = { CreateTable = function() return {} end, SetTableValue = function(t, k, v) t[k] = v end }
nProjectile = { SpawnHomingProjectile = function() return 1 end }
nTargetType = { Self = 1 }
nProjectileFlags = { Piercing = 1 }
-- the item scripts require their stack modifiers by 'Modifiers!<name>.lua'
require = function(name)
  local file = name:match('^Modifiers!(.+)$')
  assert(loadfile(scriptsDir .. '/Modifiers/' .. file))()
end
nEffect = { CreateEffect = function() return 'fx' end, DestroyEffect = function() world.fxDestroyed = true end }
nThread = { WaitForever = function() end, WaitForXSeconds = function() end }

local function load(name)
  local f = assert(loadfile(scriptsDir .. '/Modifiers/' .. name .. '.lua'))
  f()
end
-- ZERIBFLY's world: Zeri's W reads and writes her blackboard, pays its cooldown and sends projectiles
world.board, world.sent, world.paid = {}, {}, 0
nAbilityFns.OnProjectileEnd, nAbilityFns.CanUse = 13, 14
nAbilityCastType, nAbilityInterfaceType, nCooldownType = { Target = 1 }, { CreatureTarget = 1 }, { Manual = 1 }
nTargetType.AllyPlayers, nTargetType.AllyNPCs = 2, 4
nPlayerMessageSendType = { ThisPlayer = 1 }
kNullAsset = ''
nAbility.PayCooldownAndMana = function() world.paid = world.paid + 1 end
nAbility.ReleaseAgent = function() end
nModifier.MarkForDelete = function() end
nGameObject.IsMoving = function() return false end
nGameObject.SetAnimationState = function() end
nGameObject.ValidateFriendlyTarget = function() return true end
nThread.WaitForAllProjectilesToEnd = function() end
local function boardGet(_, key) return world.board[key] end
local function boardSet(_, key, value) world.board[key] = value end
nAgent = { GetBlackboardData_Bool = function(o, key) return boardGet(o, key) == true end,
           GetBlackboardData_GUID = boardGet, SetBlackboardData_Bool = boardSet, SetBlackboardData_GUID = boardSet }
local function loadW() assert(loadfile(scriptsDir .. '/Abilities/ability_Artist_W_Shred.lua'))() end
local function reset() world.requests = {} world.removed = {} end

local function blueUse(descriptors)
  reset()
  modifier_MM_BlueBuff[nAbilityFns.OnAbilityUsed]({ myObjectID = 77, snapshot = 1, rank = 1,
                                                    abilityUsedDescriptors = descriptors })
  return world.requests[1]
end
local function orangeHit(descriptors)
  reset()
  modifier_MM_OrangeBuff[nAbilityFns.OnDealtDamage]({ myObjectID = 77, snapshot = 1, rank = 1,
                                                      dealtDamageDescriptors = descriptors })
  return world.requests[1]
end
local function recallUse(ability)
  return modifier_returntobase[nAbilityFns.OnAbilityUsed]({
    abilityUsedAbility = ability and nUtil.SPID(ability) or nil,
  })
end

-- ---- 1. a missing sibling: the fix-up waits ------------------------------------------------------------------------
load('modifier_MM_BlueBuff')
load('modifier_MM_OrangeBuff')
load('modifier_MM_regenSpeed')
load('modifier_returntobase')
local KILL = { { 'modifier_Item_Legendary_OnLastHit_PermanentPowerHealthCapped', 'Might' },
               { 'modifier_Item_Legendary_OnLastHit_PermanentPowerHealth', 'Strife' },
               { 'modifier_Item_Legendary_OnLastHit_PermanentPowerHealthCapped_Decay', 'Decay' } }
for _, k in ipairs(KILL) do load(k[1]) end
loadW()
check(blueUse(0) == 'spid:modifier_MM_BlueBuff_BonusHaste', 'the script as shipped requests the missing name')
check(orangeHit(0) == 'spid:modifier_MM_OrangeBuff_DamageReduction', 'the Orange script as shipped')
check(recallUse('ability_Item_Ward') == false, 'recall as shipped ends on a ward')
dgsim_mapfix = { wardKeepsRecall = true }
local s = dofile(fixFile)
check(s:find('pending 2', 1, true) ~= nil, 'waits for both siblings: ' .. s)
check(modifier_MM_BlueBuff.bonusHasteMod == 'spid:modifier_MM_BlueBuff_BonusHaste', 'nothing changed while waiting')

-- ---- 2. the siblings loaded: applied ---------------------------------------------------------------------------------
load('modifier_Jungle_BlueBuff_BonusHaste')
load('modifier_Jungle_OrangeBuff_DamageReduction')
s = dgsim_mapfix.Apply()
check(s:find('pending', 1, true) == nil, 'nothing pending: ' .. s)
check(s:find('bonusHasteMod -> modifier_Jungle_BlueBuff_BonusHaste: applied', 1, true) ~= nil, 'Blue applied: ' .. s)
check(s:find('damageReductionMod -> modifier_Jungle_OrangeBuff_DamageReduction: applied', 1, true) ~= nil,
      'Orange applied: ' .. s)
check(s:find('modifier_MM_regenSpeed handle: applied', 1, true) ~= nil, 'regenSpeed applied: ' .. s)
check(s:find('modifier_returntobase ward: applied', 1, true) ~= nil, 'recallWard applied: ' .. s)
check(s:find('one stack per kill: Might applied, Strife applied, Decay applied', 1, true) ~= nil,
      'one stack per kill applied: ' .. s)
check(s:find('one butterfly: applied', 1, true) ~= nil, 'one butterfly applied: ' .. s)
check(s:find('dgsim_mapfix 4: ', 1, true) == 1, 'the state line names version 4: ' .. s)
check(blueUse(0) == 'spid:modifier_Jungle_BlueBuff_BonusHaste', 'an ability use requests the SM sibling')
check(blueUse(nDescriptors.IsBasic) == nil, 'a basic attack requests nothing')
check(blueUse(nDescriptors.IsItem) == nil, 'an item requests nothing')
check(orangeHit(0) == 'spid:modifier_Jungle_OrangeBuff_DamageReduction', 'damage dealt requests the SM sibling')
check(orangeHit(nDescriptors.IsItem) == nil, "an item's damage requests nothing")
-- the siblings read only their own tables: 3 s, +20 haste; 3 s, 1 % a stack, at most 10
check(modifier_Jungle_BlueBuff_BonusHaste.duration[1] == 3 and modifier_Jungle_BlueBuff_BonusHaste.bonusHaste == 20,
      'BonusHaste: 3 s, +20')
check(modifier_Jungle_OrangeBuff_DamageReduction.duration[1] == 3 and
      modifier_Jungle_OrangeBuff_DamageReduction.maxStackCount == 10, 'DamageReduction: 3 s, 10 stacks')
-- applying again changes nothing
local before = modifier_MM_BlueBuff.bonusHasteMod
local beforeRecall = modifier_returntobase[nAbilityFns.OnAbilityUsed]
dgsim_mapfix.Apply()
check(modifier_MM_BlueBuff.bonusHasteMod == before, 'idempotent')
check(modifier_returntobase[nAbilityFns.OnAbilityUsed] == beforeRecall, 'recallWard idempotent')

-- ---- 3. modifier_MM_regenSpeed's handle ------------------------------------------------------------------------------
local R = modifier_MM_regenSpeed
local p = { myObjectID = 55, myTeam = 1, snapshot = 1 }
reset()
R[nAbilityFns.Activate](p)
local h = p.dgsimSpeedMod
check(h ~= nil and h ~= 0, 'Activate keeps a handle')
R[nAbilityFns.Tick](p)
check(#world.removed == 1 and world.removed[1].obj == 55 and world.removed[1].h == h, 'Tick removes that handle')
R[nAbilityFns.OnDealtDamage](p)
R[nAbilityFns.OnTookDamage](p)
world.fxDestroyed = false
R[nAbilityFns.Deactivate](p)
check(#world.removed == 1, 'removed once only')
check(world.fxDestroyed, 'Deactivate still destroys the effect')
local q = { myObjectID = 56, myTeam = 1, snapshot = 1 }
reset()
R[nAbilityFns.Activate](q)
local hq = q.dgsimSpeedMod
R[nAbilityFns.OnTookDamage](q)
check(#world.removed == 1 and world.removed[1].obj == 56 and world.removed[1].h == hq,
      'taking damage removes the haste on the agent (not kObjIDNone)')
for _, r in ipairs(world.removed) do check(r.h ~= 0, 'never modifier 0') end

-- ---- 4. modifier_returntobase: ward casts ------------------------------------------------------------------------------
check(recallUse('ability_Item_Ward') == true, 'a ward keeps the recall')
check(recallUse('ability_Outlaw_Passive_Ward') == true, "Outlaw's ward keeps the recall")
check(recallUse('ability_WarlockKnight_E_Scream') == false, 'another ability still ends the recall')
check(recallUse(nil) == false, 'no ability named: the recall still ends')

-- ---- 5. a missing name defined after all; modifier_returntobase missing --------------------------------------------
dgsim_mapfix = nil
load('modifier_MM_BlueBuff')
load('modifier_returntobase')
modifier_MM_BlueBuff_BonusHaste = {}
s = dofile(fixFile)
check(s:find('kept (modifier_MM_BlueBuff_BonusHaste is defined)', 1, true) ~= nil, 'kept when defined: ' .. s)
check(modifier_MM_BlueBuff.bonusHasteMod == 'spid:modifier_MM_BlueBuff_BonusHaste', 'the field stays')
modifier_MM_BlueBuff_BonusHaste = nil
dgsim_mapfix = { wardKeepsRecall = true }
modifier_returntobase = nil
s = dofile(fixFile)
check(s:find('modifier_returntobase ward: waiting', 1, true) ~= nil and s:find('pending 1', 1, true) ~= nil,
      'waits while modifier_returntobase is missing: ' .. s)
load('modifier_returntobase')
s = dgsim_mapfix.Apply()
check(s:find('modifier_returntobase ward: applied', 1, true) ~= nil and s:find('pending', 1, true) == nil,
      'applies once modifier_returntobase is loaded: ' .. s)

-- ---- 6. the two switches, each on its own ----------------------------------------------------------------------------
-- MM's fix-ups off ([host] map_script_fixups=0), the ward on ([host] ward_keeps_recall=1): the ward keeps the recall
dgsim_mapfix = { wanted = false, wardKeepsRecall = true }
load('modifier_MM_BlueBuff')
load('modifier_returntobase')
s = dofile(fixFile)
check(s:find('MM_Map_v3 fix-ups off', 1, true) ~= nil, 'MM off: ' .. s)
check(s:find('modifier_returntobase ward: applied', 1, true) ~= nil, 'MM off, the ward on: ' .. s)
check(modifier_MM_BlueBuff.bonusHasteMod == 'spid:modifier_MM_BlueBuff_BonusHaste', 'MM off leaves the field')
check(recallUse('ability_Item_Ward') == true, 'MM off: a ward keeps the recall')
-- the ward off ([host] ward_keeps_recall=0): MM's fix-ups still run, the recall ends on a ward as shipped
dgsim_mapfix = { wardKeepsRecall = false }
load('modifier_MM_BlueBuff')
load('modifier_returntobase')
s = dofile(fixFile)
check(s:find('ward keeps recall off', 1, true) ~= nil, 'the ward off: ' .. s)
check(s:find('bonusHasteMod -> modifier_Jungle_BlueBuff_BonusHaste: applied', 1, true) ~= nil,
      'the ward off, MM on: ' .. s)
check(recallUse('ability_Item_Ward') == false, 'the ward off: the recall ends on a ward')
-- the default (WARDOFF): no ward switch set means off, MM's fix-ups on
dgsim_mapfix = nil
load('modifier_MM_BlueBuff')
load('modifier_returntobase')
s = dofile(fixFile)
check(s:find('ward keeps recall off', 1, true) ~= nil, 'the default: the ward off: ' .. s)
check(s:find('bonusHasteMod -> modifier_Jungle_BlueBuff_BonusHaste: applied', 1, true) ~= nil,
      'the default: MM on: ' .. s)
check(recallUse('ability_Item_Ward') == false, 'the default: the recall ends on a ward')
-- all four off
dgsim_mapfix = { wanted = false, wardKeepsRecall = false, killStackOnce = false, butterflyOnce = false }
load('modifier_MM_BlueBuff')
load('modifier_returntobase')
s = dofile(fixFile)
check(s == 'dgsim_mapfix 4: fix-ups off', 'all off: ' .. s)
check(modifier_MM_BlueBuff.bonusHasteMod == 'spid:modifier_MM_BlueBuff_BonusHaste', 'both off leave the field')
check(recallUse('ability_Item_Ward') == false, 'both off leave modifier_returntobase alone')

-- ---- 7. one stack per kill (KILLSTACK) -------------------------------------------------------------------------------
-- An item instance's private table `p` (one per instance; the scripts keep healthModRemoval in it). A hit dealt inside
-- another hit's OnDealtDamage that kills calls the handler twice for the same dead target at the same game time: first
-- in the nested hit's event, then when the outer event reaches the item.
local function stacks(t, fn)
  reset()
  fn()
  local n = 0
  for _, g in ipairs(world.requests) do if g == t.killCountMod then n = n + 1 end end
  return n
end
local function hit(t, p, target) p.dealtDamageTarget = target return t[nAbilityFns.OnDealtDamage](p) end
local function newP() return { myObjectID = 77, myTeam = 1, snapshot = 1, rank = 1 } end
local function killCases(label, wantNested)
  for _, k in ipairs(KILL) do
    local t, name = _G[k[1]], k[2]
    local p = newP()
    world.time = world.time + 1
    world.alive = { [501] = false }
    check(stacks(t, function() hit(t, p, 501) hit(t, p, 501) end) == wantNested,
          label .. ': ' .. name .. ': nested then outer on one kill gives ' .. wantNested)
    world.time = world.time + 1
    world.alive = { [502] = false }
    check(stacks(t, function() hit(t, p, 502) end) == 1, label .. ': ' .. name .. ': a plain kill gives 1')
    world.time = world.time + 1
    world.alive = { [503] = false, [504] = false }
    check(stacks(t, function() hit(t, p, 503) hit(t, p, 504) hit(t, p, 503) hit(t, p, 504) end) == 2 * wantNested,
          label .. ': ' .. name .. ': two targets of one attack give ' .. 2 * wantNested)
    world.time = world.time + 1
    world.alive = {}
    check(stacks(t, function() hit(t, p, 505) end) == 0, label .. ': ' .. name .. ': a live target gives none')
    check(hit(t, p, 505) == true, label .. ': ' .. name .. ': returns true')
    world.alive = { [501] = false }
    check(stacks(t, function() hit(t, p, 501) end) == 1,
          label .. ': ' .. name .. ': the same id dead at a later time (a reused id) gives 1')
    -- another instance (another shaper's item) has its own table
    world.alive = { [506] = false }
    local p2 = newP()
    check(stacks(t, function() hit(t, p, 506) hit(t, p2, 506) end) == 2,
          label .. ': ' .. name .. ': two instances, one stack each')
  end
end
-- the default: on
dgsim_mapfix = nil
for _, k in ipairs(KILL) do load(k[1]) end
s = dofile(fixFile)
check(s:find('one stack per kill: Might applied, Strife applied, Decay applied', 1, true) ~= nil, 'default on: ' .. s)
killCases('on', 1)
check(dgsim_mapfix.killSkips == 3 * 3, 'killSkips counts the skipped calls: ' .. tostring(dgsim_mapfix.killSkips))
-- a second run over the same tables (a new dgsim_mapfix table) wraps the script's own handler again, not the wrapper
dgsim_mapfix = nil
s = dofile(fixFile)
check(s:find('one stack per kill: Might applied, Strife applied, Decay applied', 1, true) ~= nil, 'second run: ' .. s)
killCases('second run', 1)
-- the tables not loaded yet: waiting, then applied
dgsim_mapfix = nil
for _, k in ipairs(KILL) do _G[k[1]] = nil end
load('modifier_MM_BlueBuff')
load('modifier_returntobase')
s = dofile(fixFile)
check(s:find('one stack per kill: Might waiting, Strife waiting, Decay waiting', 1, true) ~= nil and
      s:find('pending 3', 1, true) ~= nil, 'waits for the item tables: ' .. s)
for _, k in ipairs(KILL) do load(k[1]) end
s = dgsim_mapfix.Apply()
check(s:find('one stack per kill: Might applied, Strife applied, Decay applied', 1, true) ~= nil and
      s:find('pending', 1, true) == nil, 'applies once loaded: ' .. s)
killCases('loaded later', 1)
-- off ([host] kill_stack_once=0): the scripts as shipped, two stacks for one kill
dgsim_mapfix = { killStackOnce = false }
for _, k in ipairs(KILL) do load(k[1]) end
s = dofile(fixFile)
check(s:find('one stack per kill off', 1, true) ~= nil, 'off: ' .. s)
killCases('off', 2)
-- only the kill fix on: MM's, the ward's and the butterfly's off
dgsim_mapfix = { wanted = false, wardKeepsRecall = false, butterflyOnce = false }
for _, k in ipairs(KILL) do load(k[1]) end
s = dofile(fixFile)
check(s == 'dgsim_mapfix 4: MM_Map_v3 fix-ups off; ward keeps recall off; one stack per kill: Might applied, Strife '
      .. 'applied, Decay applied; one butterfly off', 'only the kill fix: ' .. s)
killCases('alone', 1)

-- ---- 8. one butterfly (ZERIBFLY) ---------------------------------------------------------------------------------------
-- The engine asks CanUse when the W is requested and runs the cast's Tick later, so two requests before the first Tick
-- both pass. Zeri is 77, her allies 81 and 82; the butterfly starts on her.
local HOLDER, OBJECT, FLIGHT = 'spid:wHolder', 'spid:wObject', 'spid:inFlight'
nProjectile.SpawnHomingProjectile = function(_, p) world.sent[#world.sent + 1] = p return 1 end
local function castOn(target) return { myObjectID = 77, myTeam = 1, myTargetID = target, snapshot = 1, rank = 1 } end
local function canUse(p) return ability_Artist_W_Shred[nAbilityFns.CanUse](p) == true end
local function tick(p) return ability_Artist_W_Shred[nAbilityFns.Tick](p) end
-- the projectile lands; modifier_Artist_W_StatShare's Activate on the new holder clears the flag
local function land(p)
  ability_Artist_W_Shred[nAbilityFns.OnProjectileEnd](p)
  world.board[FLIGHT] = false
end
local function butterflyCases(label, want)
  world.board = { [HOLDER] = 77, [OBJECT] = kObjIDNone, [FLIGHT] = false }
  world.sent, world.paid = {}, 0
  local far, near = castOn(81), castOn(82)  -- the end of a walk-up to 81, and a W clicked on 82
  check(canUse(far) and canUse(near), label .. ': both casts pass CanUse before either Tick ran')
  tick(far)
  tick(near)
  check(#world.sent == want and world.paid == want, label .. ': ' .. want .. ' butterflies sent and cooldowns paid, got ' ..
        #world.sent .. ' and ' .. world.paid)
  check(world.sent[1] == far, label .. ': the cast that ran first keeps its butterfly')
  check(not canUse(castOn(82)), label .. ': no W while the butterfly is in the air')
  for _, p in ipairs(world.sent) do land(p) end
  -- an ordinary cast afterwards goes through as shipped
  local to = world.board[HOLDER] == 81 and 82 or 81
  world.sent, world.paid = {}, 0
  local later = castOn(to)
  check(canUse(later), label .. ': the W is usable again after the landing')
  tick(later)
  check(#world.sent == 1 and world.sent[1] == later and world.paid == 1, label .. ': an ordinary cast sends its butterfly')
  land(later)
  check(world.board[HOLDER] == to, label .. ': the butterfly is on the new ally')
end
-- the default: on
dgsim_mapfix = nil
loadW()
s = dofile(fixFile)
check(s:find('one butterfly: applied', 1, true) ~= nil, 'butterfly, default on: ' .. s)
butterflyCases('butterfly on', 1)
check(dgsim_mapfix.butterflySkips == 1, 'butterflySkips counts the cast ended: ' .. tostring(dgsim_mapfix.butterflySkips))
-- a second run over the same table (a new dgsim_mapfix table) wraps the script's own Tick again, not the wrapper
dgsim_mapfix = nil
s = dofile(fixFile)
check(s:find('one butterfly: applied', 1, true) ~= nil, 'butterfly, second run: ' .. s)
butterflyCases('butterfly, second run', 1)
check(dgsim_mapfix.butterflySkips == 1, 'second run: one skip, not two: ' .. tostring(dgsim_mapfix.butterflySkips))
-- the table not loaded yet: waiting, then applied
dgsim_mapfix = nil
ability_Artist_W_Shred = nil
s = dofile(fixFile)
check(s:find('one butterfly: waiting', 1, true) ~= nil and s:find('pending 1', 1, true) ~= nil,
      'waits for ability_Artist_W_Shred: ' .. s)
loadW()
s = dgsim_mapfix.Apply()
check(s:find('one butterfly: applied', 1, true) ~= nil and s:find('pending', 1, true) == nil,
      'applies once ability_Artist_W_Shred is loaded: ' .. s)
butterflyCases('butterfly, loaded later', 1)
-- off ([host] butterfly_once=0): the script as shipped, two butterflies
dgsim_mapfix = { butterflyOnce = false }
loadW()
s = dofile(fixFile)
check(s:find('one butterfly off', 1, true) ~= nil, 'butterfly off: ' .. s)
butterflyCases('butterfly off', 2)

print(checks .. ' checks, ' .. failed .. ' failed')
