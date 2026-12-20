-- Test probe: one step of the scoreboard's power level test. POWER_STEP (a global set just before) names it:
--   visit      player index 5 out of its base to (138, 186) and player index 0 32 units from it (an enemy dies in
--              the base, and two that stand closer fight): what the one sees of the other's base speed while it fades
--   back       player index 0 back to its base's middle
--   walk       player index 5 walks to the other of two places 12 units apart in its base
--   speeds     where player index 5 is, its speed since the last call, its MovementSpeedPercentIncrease
--   end_match  the second team's Guardian killed
-- Returns a report line.
local step = POWER_STEP
POWER_STEP = nil
local line
local ok, err = pcall(function()
  local humans = {}
  for _, pid in ipairs(nPlayer.GetPlayerIds() or {}) do
    local c = nPlayer.GetPlayerControlledObjectID(pid)
    if c ~= nil and c ~= kObjIDNone and not nPlayer.IsBot(c) then
      humans[nGameObject.GetTeam(c) == nTeamID.Mortal and 1 or 2] = c
    end
  end
  local function go(o, x, y)
    nLocomotion.TeleportToPositionAndFacing(o, nVector.create(x, y, 0), nVector.create(1, 0, 0))
    local p = nGameObject.GetPosition(o)
    return string.format('%s teleported to (%.1f, %.1f)', tostring(o), p.x, p.y)
  end
  if step == 'visit' then
    line = go(humans[2], 138, 186) .. ', ' .. go(humans[1], 105, 180)
  elseif step == 'back' then
    line = go(humans[1], -250, -250)
  elseif step == 'walk' then
    local c = humans[2]
    if c then
      dgsim_power_walk = not dgsim_power_walk
      local x = dgsim_power_walk and 240 or 252
      nLocomotion.MoveToPointExact(c, nVector.create(x, 250, 0))
      line = tostring(c) .. ' walks to x ' .. x
    else
      line = 'no player on the second team'
    end
  elseif step == 'speeds' then
    local c = humans[2]
    if c then
      local pos, t, last = nGameObject.GetPosition(c), nGameSimulator.GetMatchTime(), dgsim_power_last
      dgsim_power_last = {x = pos.x, y = pos.y, t = t}
      local v = last and t > last.t and math.sqrt((pos.x - last.x) ^ 2 + (pos.y - last.y) ^ 2) / (t - last.t) or 0
      line = string.format('%s at (%.1f, %.1f), speed %.2f, bonus %.3f', tostring(c), pos.x, pos.y, v,
        nAttribute.GetAttributeValue(c, nAttributeType.MovementSpeedPercentIncrease))
    else
      line = 'no player on the second team'
    end
  elseif step == 'end_match' then
    local g = nBattlegrounds.GetGuardianOnTeam(nTeamID.Spirit)
    nGameObject.KillObject(g)
    line = 'Guardian ' .. tostring(g) .. ' killed'
  else
    line = 'unknown step'
  end
end)
if not ok then line = 'ERROR ' .. tostring(err) end
return string.format('power step %s: match %.2f: %s', tostring(step), nGameSimulator.GetMatchTime(), tostring(line))
