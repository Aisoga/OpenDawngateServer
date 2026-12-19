-- MOD5b: a game with a mod, on the match host's server lua_State (gms/engine/mods.cpp OnLevelStarted runs it once,
-- after the level loaded and before the bots' Lua, mapfix and the first tick; only in a game with a mod: the host sets
-- dgsim_mods = {id = '<mod id>'} first). the mods notes' *The host plays a mod (MOD5b)*, "The outside references".
--
-- A mod's ability script variants (MOD3) are loaded beside the classic scripts under "<base>_mod_<id>"; the shapers
-- of a modded game play only the variants. Scripts no PlayerClass starts (the bots' AI conditions, the items'
-- modifiers) still name the base scripts, so they would look for instances that never exist. This chunk answers them
-- with the variant's, in this process only (one match per host process, so a classic game never sees it):
--   1. every field of a script table that is neither a variant nor a variant's base and holds the SPID key of a base
--      with a variant (a key taken at load time: condition_Artist_ButterflyControl.butterflyMod, the legendary
--      items' zalgusMod / minaMod / loreMasterQ, ...) gets the variant's key (one nested array level too);
--   2. nUtil.SPID is wrapped: a base name with a variant in THIS mod gives the variant's key (the conditions' run-time
--      calls such as GetAbilityRank(p, nUtil.SPID('ability_Artist_Q_Spatter'))); every other name, a variant's own
--      name included, gives exactly what it gave before;
--   3. direct reads of a base's table (ability_Warden_Q_Spin.radius) are left as they are: classic's table read at
--      the variant's rank (GetRankedValue clamps), listed in the mods notes.
-- It returns lines for the host's log: "summary ...", "spid <n>", "field <script>.<field> -> <variant>" and
-- "names <variant> ..." (the variant script names, for the host's key map).
local M = dgsim_mods
if type(M) ~= 'table' or type(M.id) ~= 'string' or M.id == '' then return 'summary not run (no dgsim_mods.id)' end
if M.done then return 'summary already ran' end
if not (type(nUtil) == 'table' and type(nUtil.SPID) == 'function') then return 'summary not run (no nUtil.SPID)' end

local suffix = '_mod_' .. M.id
local slen = string.len(suffix)
local orig = nUtil.SPID
local G = _G

-- the variants: global tables named "<base>_mod_<id>" whose base global is a table too
local variantOf = {}  -- lower-cased base name -> variant name
local isBase, isVariant = {}, {}
local names, nVariants = {}, 0
for k, v in pairs(G) do
  if type(k) == 'string' and type(v) == 'table' and string.len(k) > slen and
     string.lower(string.sub(k, -slen)) == suffix then
    local base = string.sub(k, 1, string.len(k) - slen)
    if type(rawget(G, base)) == 'table' then
      variantOf[string.lower(base)] = k
      isBase[base] = true
      isVariant[k] = true
      nVariants = nVariants + 1
      names[#names + 1] = k
    end
  end
end

-- base key -> variant key (SPID keys are light userdata; equal keys are equal values)
local keyMap, keyName = {}, {}
for lb, vname in pairs(variantOf) do
  local bk, vk = orig(lb), orig(vname)
  if bk ~= nil and vk ~= nil then
    keyMap[bk] = vk
    keyName[bk] = vname
  end
end

-- 1. the load-time keys in every other script table (a nested plain table one level deep; never another global
-- table, so no base or variant script is touched through a reference)
local lines, fields = {}, 0
local globalTables = {}
for _, v in pairs(G) do
  if type(v) == 'table' then globalTables[v] = true end
end
local function rewrite(owner, label, t, depth)
  for f, v in pairs(t) do
    if type(v) == 'userdata' and keyMap[v] ~= nil then
      lines[#lines + 1] = 'field ' .. label .. '.' .. tostring(f) .. ' -> ' .. keyName[v]
      t[f] = keyMap[v]
      fields = fields + 1
    elseif depth < 1 and type(v) == 'table' and not globalTables[v] then
      rewrite(owner, label .. '.' .. tostring(f), v, depth + 1)
    end
  end
end
-- the script tables by their kinds' prefixes (ServerData.package's folders: Abilities, Modifiers, Conditions,
-- Behaviors, CombatEvents, CinematicScripts, FeedbackReplacementRules); the engine's namespaces stay untouched
local kinds = {'ability_', 'modifier_', 'condition_', 'behavior_', 'combatevent_', 'cinematic_', 'gameplay_',
               'feedbackreplacementrule_'}
local function isScript(k)
  local l = string.lower(k)
  for _, p in ipairs(kinds) do
    if string.sub(l, 1, string.len(p)) == p then return true end
  end
  return false
end
local pending = {}
for k, v in pairs(G) do
  if type(k) == 'string' and type(v) == 'table' and not isBase[k] and not isVariant[k] and isScript(k) then
    pending[#pending + 1] = k
  end
end
table.sort(pending)
for _, k in ipairs(pending) do rewrite(k, k, rawget(G, k), 0) end

-- 2. the run-time names
nUtil.SPID = function(s, ...)
  if type(s) == 'string' then
    local v = variantOf[string.lower(s)]
    if v ~= nil then return orig(v, ...) end
  end
  return orig(s, ...)
end
M.done = true
M.origSPID = orig

-- the wrap's self-test: a variant's own name and an unrelated name give what they gave before; a base its variant's
local test = 'no variant to test'
if names[1] then
  local v = names[1]
  local b = string.sub(v, 1, string.len(v) - slen)
  local okOwn = nUtil.SPID(v) == orig(v)
  local okBase = nUtil.SPID(b) == orig(v)
  local okOther = nUtil.SPID('ItemModifiers') == orig('ItemModifiers')
  test = (okOwn and okBase and okOther) and ('ok (' .. v .. ')') or
         ('FAILED own ' .. tostring(okOwn) .. ', base ' .. tostring(okBase) .. ', other ' .. tostring(okOther))
end

local out = {'summary ' .. nVariants .. ' variant scripts, ' .. fields .. ' fields, SPID self-test ' .. test,
             'spid ' .. nVariants}
for _, l in ipairs(lines) do out[#out + 1] = l end
out[#out + 1] = 'names ' .. table.concat(names, ' ')
return table.concat(out, '\n')
