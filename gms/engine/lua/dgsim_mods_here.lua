-- MOD5b test probe ([host] test_lua=<s>:dgsim_mods_here.lua, a second before dgsim_d11_dummies.lua): the next batch of
-- D11's dummies appears beside the human's shaper (dgsim_d11_at = its position + (2, 2)), so an ability with a short
-- reach finds them where the shaper stands (Fenmore's wolves search 17.77 around him: MOD0 missed them at 19.5).
-- The shaper is the first player-controlled creature whose asset name starts with dgsim_mods_here_prefix (default
-- the human's of the session: 'alpha', 'doll'), else the first one of the human's team 1. Returns the report.
local out = {}
local ok, err = pcall(function()
  local prefix = string.lower(dgsim_mods_here_prefix or 'alpha')
  local creatures = nPlayer.GetPlayerControlledObjects()
  if type(creatures) ~= 'table' then
    out[#out + 1] = 'mods here: no creature list'
    return
  end
  local pick = nil
  for _, id in ipairs(creatures) do
    local okn, n = pcall(nGameObject.GetAssetName, id)
    if okn and type(n) == 'string' and string.sub(string.lower(n), 1, string.len(prefix)) == prefix then
      pick = id
      break
    end
  end
  if pick == nil then
    out[#out + 1] = 'mods here: no creature named ' .. prefix .. '*; the dummies stay at their default spot'
    return
  end
  local p = nGameObject.GetPosition(pick)
  dgsim_d11_at = {p.x + 2.0, p.y + 2.0}
  out[#out + 1] = string.format('mods here: %s %s at (%.1f %.1f): the next dummies from (%.1f %.1f) at match %.2f',
    tostring(nGameObject.GetAssetName(pick)), tostring(pick), p.x, p.y, dgsim_d11_at[1], dgsim_d11_at[2],
    nGameSimulator.GetMatchTime())
end)
if not ok then out[#out + 1] = 'mods here: ERROR ' .. tostring(err) end
return table.concat(out, '\n')
