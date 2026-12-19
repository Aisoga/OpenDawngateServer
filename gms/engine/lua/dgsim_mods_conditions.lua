-- MOD5b test probe ([host] test_lua=<s>:dgsim_mods_conditions.lua; the mods notes' *The host plays a mod (MOD5b)*, "The
-- outside references"): in a game with a mod (dgsim_mods.lua ran), the seven bot AI conditions that name a base
-- script (MOD3's report), each evaluated for every shaper creature of their shaper: what the condition compares (the
-- key it holds or asks for, through the wrapped nUtil.SPID, against the base's and the variant's key), the
-- creature's rank of the variant and
-- of the base, and the condition's own answer (its [1] function, under pcall). One line per creature and condition;
-- a condition whose shaper is in no creature gives one "no creature" line. Returns the report.
local out = {}
local function say(s) out[#out + 1] = 'mods conditions: ' .. s end
local ok, err = pcall(function()
  local M = dgsim_mods
  if type(M) ~= 'table' or type(M.id) ~= 'string' or not M.done then
    say('no mod (dgsim_mods.lua did not run): nothing to evaluate')
    return
  end
  local orig = M.origSPID or nUtil.SPID
  local suffix = '_mod_' .. M.id
  -- condition, the shaper's Noun prefix (lower case), the base script it names, how it names it
  local list = {
    {'condition_Warden_TooCloseForQ', 'warden', 'ability_Warden_Q_Spin', 'table'},
    {'condition_Artist_ButterflyControl', 'artist', 'modifier_Artist_W_StatShare', 'butterflyMod'},
    {'condition_Artist_NearestPlayerQ', 'artist', 'ability_Artist_Q_Spatter', 'SPID'},
    {'condition_Guardian_ShieldActive', 'guardian', 'modifier_Guardian_W_ConeShield', 'shieldMod'},
    {'condition_TidalQueen_IsSomeoneBubbled', 'tidalqueen', 'modifier_TidalQueen_W_Globe_Slow', 'eMod'},
    {'condition_TidalQueen_NearestPlayerE', 'tidalqueen', 'ability_TidalQueen_W_Globe', 'SPID'},
    {'condition_TidalQueen_QFatalDamage', 'tidalqueen', 'ability_TidalQueen_Q_Nuke', 'table'},
  }
  local creatures = nPlayer.GetPlayerControlledObjects()
  if type(creatures) ~= 'table' then
    say('no creature list')
    return
  end
  local t = nGameSimulator.GetMatchTime()
  for _, e in ipairs(list) do
    local cname, prefix, base, how = e[1], e[2], e[3], e[4]
    local c = rawget(_G, cname)
    local variant = base .. suffix
    local hasVariant = type(rawget(_G, variant)) == 'table'
    local held = ''
    if type(c) == 'table' and how ~= 'SPID' and how ~= 'table' and how ~= 'slot' then
      local v = c[how]
      held = string.format(', %s.%s is the %s key', cname, how,
        v == orig(variant) and 'VARIANT' or v == orig(base) and 'BASE' or 'other')
    end
    local seen = 0
    for _, id in ipairs(creatures) do
      local okn, n = pcall(nGameObject.GetAssetName, id)
      if okn and type(n) == 'string' and string.sub(string.lower(n), 1, string.len(prefix)) == prefix then
        seen = seen + 1
        local rb, rv = -1, -1
        pcall(function() rb = nAbility.GetAbilityRank(id, orig(base)) end)
        pcall(function() rv = nAbility.GetAbilityRank(id, orig(variant)) end)
        local rw = -1
        pcall(function() rw = nAbility.GetAbilityRank(id, nUtil.SPID(base)) end)
        local answer = 'not evaluated (no condition table)'
        if type(c) == 'table' and type(c[1]) == 'function' then
          local okc, res = pcall(c[1], id)
          answer = okc and tostring(res) or ('error ' .. tostring(res))
        end
        say(string.format('%.1f s %s for %s %s (team %s): names %s by %s%s; variant script %s; rank of the base %s, '
          .. 'of the variant %s, through nUtil.SPID(base) %s; answers %s', t, cname, n, tostring(id),
          tostring(nGameObject.GetTeam(id)), base, how, held, hasVariant and variant or 'none', tostring(rb),
          tostring(rv), tostring(rw), answer))
      end
    end
    if seen == 0 then say(string.format('%.1f s %s: no creature of %s*%s', t, cname, prefix, held)) end
  end
end)
if not ok then say('ERROR ' .. tostring(err)) end
return table.concat(out, '\n')
