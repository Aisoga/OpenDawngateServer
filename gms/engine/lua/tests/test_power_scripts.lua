-- The scoreboard's power level scripts (server/internal/setup/roletip/scripts/modifier_DG_Power*.lua) in a stub world.
--   java -cp luaj-jse-2.0.3.jar lua test_power_scripts.lua <scripts dir>
-- (re/scripts/bots_lua_check.py runs it). Checks:
--   - each script registers its own name once, with duration { 0 }, Unique, deactivationType 0, no icon, no name;
--   - the six carriers: maxStackCount 2000000, a Tick that only waits forever, no other handler;
--   - the text script: the HUD table's line 0x5e70c10f, and its TranslateToken gives for t and p0 to p9 what the counts
--     of gms/tests/test_powerboard.cpp (PowerBoardCounts) mean: t the own team, p<i> 10000 times the team plus 1 and
--     the level; 0 for nobody, for a missing carrier, a carrier not set yet (1) and any other token.
-- Prints "N checks, M failed".

local scriptsDir = arg[1]
local checks, failed = 0, 0
local function check(ok, msg)
  checks = checks + 1
  if not ok then
    failed = failed + 1
    print('FAIL ' .. msg)
  end
end

-- ---- the stub world ------------------------------------------------------------------------------------------------
local NONE = 'none'
local PLAYER = 7
local stacks, none = {}, {}           -- guid -> the count of the player's carrier; guid -> true: kObjIDNone, not nil
local registered, waits, asked = {}, 0, 0
kObjIDNone = NONE
nActivationType = { Default = 0, Unique = 1, Stacks = 4 }
nAbilityFns = { Activate = 'Activate', Tick = 'Tick', Deactivate = 'Deactivate', TranslateToken = 'TranslateToken' }
nUtil = { SPID = function(s) return 'spid:' .. s end, ToGUID = function(s) return 'guid:' .. s end }
nAbility = {
  create = function() return {} end,
  RegisterAbility = function(name) registered[#registered + 1] = name end,
}
nThread = { WaitForever = function() waits = waits + 1 end }
nModifier = {
  GetFirstModifierByGUID = function(obj, guid)
    asked = asked + 1
    if none[guid] then return NONE end
    return obj == PLAYER and stacks[guid] ~= nil and 'mod:' .. guid or nil
  end,
  GetStackCount = function(id) return stacks[id:sub(5)] end,
}

local function load(name)
  registered = {}
  local f, err = loadfile(scriptsDir .. '/' .. name .. '.lua')
  check(f ~= nil, name .. ' loads: ' .. tostring(err))
  if f then f() end
  check(#registered == 1 and registered[1] == name, name .. ' registers itself once')
  local t = _G[name]
  check(type(t.duration) == 'table' and t.duration[1] == 0 and t.duration[2] == nil, name .. ' duration { 0 }')
  check(t.activationType == nActivationType.Unique and t.deactivationType == 0, name .. ' Unique, nothing ends it')
  check(t.icon == nil and t.localizedName == nil and t.descriptors == nil, name .. ' no icon, no name, no descriptors')
  return t
end

-- ---- the carriers ---------------------------------------------------------------------------------------------------
local names = { 'modifier_DG_Power_Roster', 'modifier_DG_Power_1', 'modifier_DG_Power_2', 'modifier_DG_Power_3',
                'modifier_DG_Power_4', 'modifier_DG_Power_5' }
for _, name in ipairs(names) do
  local t = load(name)
  check(t.maxStackCount == 2000000, name .. ' maxStackCount 2000000')
  local handlers = 0
  for _, v in pairs(t) do
    if type(v) == 'function' then handlers = handlers + 1 end
  end
  waits = 0
  t.Tick({})
  check(handlers == 1 and waits == 1 and t.localizedDescription == nil, name .. ' only waits')
end

-- ---- the text script ------------------------------------------------------------------------------------------------
local d = load('modifier_DG_Power')
check(d.localizedGroup == 'spid:HUD' and d.localizedDescription == 'guid:0x5e70c10f', 'the HUD table\'s line')
check(d.maxStackCount == nil and type(d.TranslateToken) == 'function', 'a TranslateToken, no count')

local function token(tok, obj)
  local p = { token = tok, myObjectID = obj or PLAYER }
  local r = d.TranslateToken(p)
  check(r == p.translatedToken, 'TranslateToken returns p.translatedToken for ' .. tok)
  return r
end
local function line()
  local out = { token('t') }
  for i = 0, 9 do out[#out + 1] = token('p' .. i) end
  return table.concat(out, ' ')
end
local function set(...)
  stacks = {}
  for i, v in ipairs({ ... }) do stacks['spid:' .. names[i]] = v end
end
local NOTHING = '0 0 0 0 0 0 0 0 0 0 0'

-- the counts of PowerBoardCounts: seats 0 to 4 team 1, 5 to 9 team 2, the levels 0 1 99 100 999 999 999 7 0 42
set(258927, 1002, 100101, 999 + 2 + 999000, 999 + 2 + 7000, 42002)
check(line() == '2 10001 10002 10100 10101 11000 21000 21000 20008 20001 20043', 'ten players: ' .. line())
set(158927, 2, 2, 2, 2, 2)
check(line() == '1 10001 10001 10001 10001 10001 20001 20001 20001 20001 20001', 'all 0, seen by team 1: ' .. line())
-- seat 0 team 1, seats 6 and 9 team 2, nobody else
set(100000 + 1 + 2 * 729 + 2 * 19683, 14, 2, 2, 5, 2)
check(line() == '1 10013 0 0 0 0 0 20004 0 0 20001', 'three players: ' .. line())
-- a pair not set yet (a fresh carrier's 1), and one that is missing
set(158927, 2, 1, 2, 2, 2)
check(line() == '1 10001 10001 10000 10000 10001 20001 20001 20001 20001 20001', 'a pair not set yet: ' .. line())
stacks['spid:modifier_DG_Power_2'] = nil
check(line() == '1 10001 10001 10000 10000 10001 20001 20001 20001 20001 20001', 'a pair missing: ' .. line())
none['spid:modifier_DG_Power_2'] = true
check(line() == '1 10001 10001 10000 10000 10001 20001 20001 20001 20001 20001', 'a pair kObjIDNone: ' .. line())
none = {}
-- no roster: none on the creature, not set yet, or no roster at all
set()
check(line() == NOTHING, 'no carriers (a classic game)')
for _, bad in ipairs({ 0, 1, 99999, 100000 + 59049, 300000 }) do
  set(bad, 2, 2, 2, 2, 2)
  check(line() == NOTHING, 'the roster ' .. bad)
end
set(158927, 2, 2, 2, 2, 2)
check(token('p0', 8) == 0 and token('t', 8) == 0, 'another object has no carriers')
asked = 0
for _, tok in ipairs({ 'x', 'T', 'p', 'p10', '', 'r' }) do
  check(token(tok) == 0, 'the token "' .. tok .. '" reads 0')
end
check(asked == 0, 'other tokens look nothing up')

print(checks .. ' checks, ' .. failed .. ' failed')
