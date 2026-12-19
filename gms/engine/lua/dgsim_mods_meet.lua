-- MOD5b test probe ([host] test_lua=<s>:dgsim_mods_meet.lua): the human's shaper (asset name prefix
-- dgsim_mods_here_prefix, default 'doll') is teleported to an open spot in the middle jungle, (-36, -4), and the
-- first living enemy shaper (a bot of the team the human is not on) 8 units east of it, immobilized (D11b's way:
-- nAttributeType.Immobilized), so the human's ability aimed at it by the commands file ({nearest:@enemyplayer})
-- reaches it (MOD5c: met at Doll's start point, the Warden died to the base tower 0.8 s after the meet, mod5_3d and
-- mod5_6d); Doll's ultimate then makes the target's ghost by its asset name
-- (modifier_Doll_R_SeverSoulHandler: GetAssetName(target) .. "_DollGhost"), the variant ghost in a game with a mod.
-- Run again to free it (the modifier removed), a third time to meet again. Returns the report.
-- MOD8 (E5's pictures): until then the spot was D11's (-100, -104), out of every tower's reach but 2.5 m from a brush
-- patch, and the enemy's point 8 m east of it, (-92, -104), lies inside one of the level's fog wall polygons (tree
-- canopy): mod8p_e5c_d's pictures showed Doll half under a tree and neither the Warden nor its ghost. (-36, -4) and
-- (-28, -4) are outside every brush and wall polygon (50 m and 13 m from the nearest), 87 m and more from every
-- Binding, Core and Guardian, 74 m from the lanes' minion paths, 32 m from the fungus camp and 26-33 m from the
-- Parasite's spot, which wakes at 300 s (WIKIDATA3's map layers and positions, re/out/wiki_m/wiki.json).
local out = {}
local function vec(v) if v == nil then return 'nil' end return string.format('(%.1f %.1f %.1f)', v.x, v.y, v.z) end
local ok, err = pcall(function()
  if dgsim_mods_meet_mod ~= nil then
    nAttribute.RemoveAttributeModifier(dgsim_mods_meet_target, dgsim_mods_meet_mod)
    out[#out + 1] = 'mods meet: ' .. tostring(dgsim_mods_meet_target) .. ' free again'
    dgsim_mods_meet_mod = nil
    return
  end
  local prefix = string.lower(dgsim_mods_here_prefix or 'doll')
  local creatures = nPlayer.GetPlayerControlledObjects()
  if type(creatures) ~= 'table' then
    out[#out + 1] = 'mods meet: no creature list'
    return
  end
  local human = nil
  for _, id in ipairs(creatures) do
    local okn, n = pcall(nGameObject.GetAssetName, id)
    if okn and type(n) == 'string' and string.sub(string.lower(n), 1, string.len(prefix)) == prefix then human = id end
  end
  if human == nil then
    out[#out + 1] = 'mods meet: no creature named ' .. prefix .. '*'
    return
  end
  local team = nGameObject.GetTeam(human)
  local enemy = nil
  for _, id in ipairs(creatures) do
    if nGameObject.GetTeam(id) ~= team and nGameObject.IsAlive(id) then
      enemy = id
      break
    end
  end
  if enemy == nil then
    out[#out + 1] = 'mods meet: no living enemy shaper'
    return
  end
  local h = nGameObject.GetPosition(human)
  nLocomotion.TeleportToPositionAndFacing(human, nVector.create(-36.0, -4.0, h.z), nVector.create(1, 0, 0))
  local p = nGameObject.GetPosition(human)
  nLocomotion.TeleportToPositionAndFacing(enemy, nVector.create(p.x + 8.0, p.y, p.z), nVector.create(-1, 0, 0))
  dgsim_mods_meet_target = enemy
  dgsim_mods_meet_mod = nAttribute.AddAttributeModifier(enemy, nAttributeType.Immobilized, 1, nAttributeOp.kAdd)
  out[#out + 1] = string.format('mods meet: %s %s (team %s, hp %.0f) teleported beside %s %s (moved from %s) at %s, '
    .. 'now at %s, immobilized; match %.2f', tostring(nGameObject.GetAssetName(enemy)), tostring(enemy),
    tostring(nGameObject.GetTeam(enemy)), nGameObject.GetHitPoints(enemy), tostring(nGameObject.GetAssetName(human)),
    tostring(human), vec(h), vec(p), vec(nGameObject.GetPosition(enemy)), nGameSimulator.GetMatchTime())
end)
if not ok then out[#out + 1] = 'mods meet: ERROR ' .. tostring(err) end
return table.concat(out, '\n')
