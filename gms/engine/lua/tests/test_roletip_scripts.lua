-- ROLETIP1: the role-vim tooltip's scripts (server/internal/setup/roletip/scripts) in a stub world.
--   java -cp luaj-jse-2.0.3.jar lua test_roletip_scripts.lua <scripts dir>
-- (re/scripts/bots_lua_check.py runs it). Checks:
--   - each script registers its own name once, with duration { 0 }, Unique, deactivationType 0, no icon, no name;
--   - the four carriers: maxStackCount 8000000, a Tick that only waits forever, no other handler;
--   - the display script: the HUD table's line 0x5e70c101, and its TranslateToken gives for r, a, b, c the stack
--     counts of modifier_DG_RoleVim_Role, _1, _2, _3 on the asking object; 0 for a carrier the object lacks (nil or
--     kObjIDNone from GetFirstModifierByGUID), for a nil stack count and for any other token.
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
local NONE = 'none'                   -- the stubs' kObjIDNone
local world = { mods = {}, waits = 0, registered = {}, asked = {} }
kObjIDNone = NONE
nActivationType = { Default = 0, Unique = 1, Stacks = 4 }
nDeactivationType = { OnDuration = 1, OnAgentDestroyed = 2, OnAgentDeath = 4 }
nAbilityFns = { Activate = 'Activate', Tick = 'Tick', Deactivate = 'Deactivate', TranslateToken = 'TranslateToken' }
nUtil = { SPID = function(s) return 'spid:' .. s end, ToGUID = function(s) return 'guid:' .. s end }
nAbility = {
  create = function() return {} end,
  RegisterAbility = function(name) world.registered[#world.registered + 1] = name end,
}
nThread = { WaitForever = function() world.waits = world.waits + 1 end }
-- world.mods[object][guid] = { id = <modifier id>, stacks = <count or nil> }; world.none[object][guid]: the lookup
-- answers kObjIDNone instead of nil
nModifier = {
  GetFirstModifierByGUID = function(obj, guid)
    world.asked[#world.asked + 1] = { obj, guid }
    if world.none and world.none[obj] and world.none[obj][guid] then return NONE end
    local m = world.mods[obj] and world.mods[obj][guid]
    return m and m.id or nil
  end,
  GetStackCount = function(id)
    for _, byGuid in pairs(world.mods) do
      for _, m in pairs(byGuid) do
        if m.id == id then return m.stacks end
      end
    end
    error('GetStackCount of an id no object holds: ' .. tostring(id))
  end,
}

local function load(name)
  world.registered = {}
  local f, err = loadfile(scriptsDir .. '/' .. name .. '.lua')
  check(f ~= nil, name .. ' loads: ' .. tostring(err))
  if f then f() end
  check(#world.registered == 1 and world.registered[1] == name, name .. ' registers itself once')
  return _G[name]
end

local function common(name, t)
  check(type(t) == 'table', name .. ' is a table')
  check(type(t.duration) == 'table' and t.duration[1] == 0 and t.duration[2] == nil, name .. ' duration { 0 }')
  check(t.activationType == nActivationType.Unique, name .. ' Unique')
  check(t.deactivationType == 0, name .. ' deactivationType 0')
  check(t.icon == nil and t.localizedName == nil and t.descriptors == nil, name .. ' no icon, no name, no descriptors')
end

-- ---- the carriers ---------------------------------------------------------------------------------------------------
local carriers = { 'modifier_DG_RoleVim_Role', 'modifier_DG_RoleVim_1', 'modifier_DG_RoleVim_2', 'modifier_DG_RoleVim_3' }
for _, name in ipairs(carriers) do
  local t = load(name)
  common(name, t)
  check(t.maxStackCount == 8000000, name .. ' maxStackCount 8000000')
  local handlers = {}
  for k, v in pairs(t) do
    if type(v) == 'function' then handlers[#handlers + 1] = k end
  end
  check(#handlers == 1 and handlers[1] == 'Tick', name .. ' has only a Tick')
  world.waits = 0
  t.Tick({})
  check(world.waits == 1, name .. ' Tick waits forever')
  check(t.localizedDescription == nil, name .. ' has no text')
end

-- ---- the display script ---------------------------------------------------------------------------------------------
local d = load('modifier_DG_RoleVim')
common('modifier_DG_RoleVim', d)
check(d.localizedGroup == 'spid:HUD', 'the text is in the HUD table')
check(d.localizedDescription == 'guid:0x5e70c101', 'the text is the line 0x5e70c101')
check(d.maxStackCount == nil, 'the display script has no maxStackCount')
check(type(d.TranslateToken) == 'function', 'the display script has a TranslateToken')

local PLAYER, OTHER = 7, 8
local function token(tok, obj)
  local p = { token = tok, myObjectID = obj or PLAYER }
  local r = d.TranslateToken(p)
  check(r == p.translatedToken, 'TranslateToken returns p.translatedToken for ' .. tok)
  return r
end
local function guid(i) return 'spid:' .. carriers[i] end

-- all four carriers on the player, another player's on another object
world.mods[PLAYER] = {
  [guid(1)] = { id = 101, stacks = 2 },
  [guid(2)] = { id = 102, stacks = 620 },
  [guid(3)] = { id = 103, stacks = 560 },
  [guid(4)] = { id = 104, stacks = 320 },
}
world.mods[OTHER] = { [guid(1)] = { id = 201, stacks = 4 }, [guid(2)] = { id = 202, stacks = 7777777 } }
world.asked = {}
check(token('r') == 2, 'r = the role carrier')
check(token('a') == 620, 'a = carrier 1')
check(token('b') == 560, 'b = carrier 2')
check(token('c') == 320, 'c = carrier 3')
check(#world.asked == 4, 'one lookup per token')
for i, q in ipairs(world.asked) do
  check(q[1] == PLAYER and q[2] == guid(i), 'token ' .. i .. ' asks the player for ' .. carriers[i])
end
check(token('r', OTHER) == 4 and token('a', OTHER) == 7777777, 'another object reads its own carriers')
check(token('b', OTHER) == 0 and token('c', OTHER) == 0, 'a missing carrier (nil) reads 0')

-- other tokens: 0 without a lookup
world.asked = {}
for _, tok in ipairs({ 'x', 'R', 'ab', '', 'storedDamage' }) do
  check(token(tok) == 0, 'the token "' .. tok .. '" reads 0')
end
check(#world.asked == 0, 'other tokens look nothing up')

-- each carrier missing in turn, as nil and as kObjIDNone
for i = 1, 4 do
  local saved = world.mods[PLAYER][guid(i)]
  world.mods[PLAYER][guid(i)] = nil
  check(token(('rabc'):sub(i, i)) == 0, carriers[i] .. ' missing (nil) reads 0')
  world.none = { [PLAYER] = { [guid(i)] = true } }
  check(token(('rabc'):sub(i, i)) == 0, carriers[i] .. ' missing (kObjIDNone) reads 0')
  world.none = nil
  world.mods[PLAYER][guid(i)] = saved
end
-- a nil stack count, an object with nothing, no object at all
world.mods[PLAYER][guid(2)].stacks = nil
check(token('a') == 0, 'a nil stack count reads 0')
check(token('r', 99) == 0 and token('c', 99) == 0, 'an object without carriers reads 0')
check(token('r', NONE) == 0, 'kObjIDNone as the object reads 0')

-- the whole line as the client fills it: "dgrolevim ~r~ ~a~ ~b~ ~c~"
world.mods[PLAYER][guid(2)].stacks = 1920
local line = ('dgrolevim ~r~ ~a~ ~b~ ~c~'):gsub('~(%w+)~', function(tok) return tostring(token(tok)) end)
check(line == 'dgrolevim 2 1920 560 320', 'the filled line: ' .. line)

print(checks .. ' checks, ' .. failed .. ' failed')
