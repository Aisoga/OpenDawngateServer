-- A mod's permanent stats: the display's scripts (server/internal/setup/modc/permanent_scripts) in a stub world.
--   java -cp luaj-jse-2.0.3.jar lua test_permanent_scripts.lua <scripts dir>
-- The templates get the suffix of a made-up mod, as the setup gives them. Checks: every script registers itself once,
-- lasts (duration { 0 }, deactivationType 0, a Tick that waits forever); the counts' carriers have no icon, name or text;
-- the buff bar's script has the icon and its TranslateToken gives each of the six counts on the asking object, 0 for a
-- count the object lacks and for any other token, the line "2047+" for a full one. Prints "N checks, M failed".
local scriptsDir = arg[1]
local checks, failed = 0, 0
local function check(ok, msg)
  checks = checks + 1
  if not ok then
    failed = failed + 1
    print('FAIL ' .. msg)
  end
end

local registered, waits, mods = {}, 0, {}
kObjIDNone = 'none'
nActivationType = { Default = 0, Unique = 1, Stacks = 4 }
nAbilityFns = { Tick = 'Tick', TranslateToken = 'TranslateToken' }
nUtil = { SPID = function(s) return 'spid:' .. s end, ToGUID = function(s) return 'guid:' .. s end }
nAbility = { create = function() return {} end, RegisterAbility = function(n) registered[#registered + 1] = n end }
nThread = { WaitForever = function() waits = waits + 1 end }
nModifier = {  -- mods[object][guid] = stack count, or 'none' for a lookup that answers kObjIDNone
  GetFirstModifierByGUID = function(o, g)
    local m = mods[o] and mods[o][g]
    if m == 'none' then return kObjIDNone end
    return m and { o, g } or nil
  end,
  GetStackCount = function(id) return mods[id[1]][id[2]] end,
}

local MOD = '_mod_tm_x'
local function load(file, name, pair)
  local f = assert(io.open(scriptsDir .. '/' .. file .. '.lua', 'rb'))
  local src = f:read('*a')
  f:close()
  src = src:gsub('@MOD@', MOD):gsub('@PAIR@', pair or ''):gsub('@MAX@', pair and '4194303' or '1000000')
  registered = {}
  local chunk, err = loadstring(src, name)
  check(chunk ~= nil, name .. ' compiles: ' .. tostring(err))
  chunk()
  check(#registered == 1 and registered[1] == name, name .. ' registers itself once')
  local t = _G[name]
  check(type(t) == 'table' and t.duration[1] == 0 and t.duration[2] == nil and t.deactivationType == 0, name .. ' lasts')
  waits = 0
  t.Tick({})
  check(waits == 1, name .. ' waits forever')
  return t
end

local basics = { 'Life', 'Resilience', 'Will', 'Power', 'Time', 'Hunger' }
local pairNames = { 'LifeResilience', 'WillPower', 'TimeHunger' }
for _, b in ipairs(pairNames) do
  local t = load('count', 'modifier_Permanent_' .. b .. MOD, b)
  check(t.activationType == 1 and t.maxStackCount == 4194303, b .. ': Unique, 22 bits of stacks')
  check(t.icon == nil and t.localizedName == nil and t.localizedDescription == nil, b .. ': no icon, no text')
end
local text = load('text', 'modifier_Permanent_Text' .. MOD)
check(text.activationType == 0 and text.localizedDescription == 'guid:0x5e70c121', 'the description')

local d = load('total', 'modifier_Permanent' .. MOD)
check(d.activationType == 1 and d.maxStackCount == 1000000, 'the total: Unique, a million stacks')
check(d.icon == 'UI/Icons/ShopIcons/textures/Basic_Power.dds', 'the icon')
check(d.localizedName == 'guid:0x5e70c122' and d.localizedDescription == 'guid:0x5e70c123', 'its texts')
local function token(t, o)
  local p = { token = t, myObjectID = o }
  local r = d.TranslateToken(p)
  check(r == p.translatedToken, 'translatedToken for ' .. t)
  return r
end
mods[7], mods[8] = {}, {}
for i, b in ipairs(pairNames) do mods[7]['spid:modifier_Permanent_' .. b .. MOD] = ( 9 + 2 * i ) + 2048 * ( 10 + 2 * i ) end
mods[8]['spid:modifier_Permanent_LifeResilience' .. MOD] = 3
mods[8]['spid:modifier_Permanent_WillPower' .. MOD] = 'none'
for i, b in ipairs(basics) do
  check(token('perm' .. b, 7) == 10 + i, 'the count of ' .. b)
  check(token('perm' .. b, 8) == (b == 'Life' and 3 or 0), 'another object\'s count of ' .. b)
end
local many = 'guid:0x5e70c124'
for _, low in ipairs({ 0, 1, 2046, 2047 }) do
  for _, high in ipairs({ 0, 1, 2046, 2047 }) do
    mods[7]['spid:modifier_Permanent_WillPower' .. MOD] = low + 2048 * high
    check(token('permWill', 7) == (low == 2047 and many or low), 'the first of ' .. low .. ', ' .. high)
    check(token('permPower', 7) == (high == 2047 and many or high), 'the second of ' .. low .. ', ' .. high)
  end
end
check(token('other', 7) == 0 and token('', 7) == 0, 'any other token')
print(string.format('%d checks, %d failed', checks, failed))
if failed > 0 then os.exit(1) end
