-- Test probe: forced errors in the base speed's Lua part (the table dgsim_economy), and what every player holds.
-- ECONOMY_FAULT (a global set just before):
--   effect, add, remove   from now on the part's CreateEffect / AddAttributeModifier / RemoveAttributeModifier raises
--                         (its functions get an environment of their own; nothing else in the game sees it)
--   add_remove            the last two together
--   none                  the real functions again
--   team_away, team_home  the human's team teleported out of the base / to its middle
--   perk_on, perk_off     the Outrider perk's buff on the human (+10%, the same effect by the perk's own script) / off
--   beside                the human teleported beside an ally in the base, Vex (PC_Creature) if there is one
--   vex_walks             the allied Vex walks out of the base
--   all                   per player: the team, MovementSpeedPercentIncrease and the effect's handle in the part's table
-- Returns a report line.
local what = ECONOMY_FAULT
ECONOMY_FAULT = nil
local line
local ok, err = pcall(function()
  local human
  local players = {}
  for _, pid in ipairs(nPlayer.GetPlayerIds() or {}) do
    local c = nPlayer.GetPlayerControlledObjectID(pid)
    if c ~= nil and c ~= kObjIDNone then
      players[#players + 1] = c
      if not human and not nPlayer.IsBot(c) then human = c end
    end
  end
  if what == 'all' then
    local held = {}
    for _, s in pairs(dgsim_economy.s) do held[s.id] = s end
    local n, out = 0, {}
    for i, c in ipairs(players) do
      local v = nAttribute.GetAttributeValue(c, nAttributeType.MovementSpeedPercentIncrease)
      local s
      for id, e in pairs(held) do if nUtil.ToGUID(id) == c then s = e end end
      if v > 0.0005 then n = n + 1 end
      out[i] = string.format('%sT%s %.3f %s', c == human and 'human ' or '', tostring(nGameObject.GetTeam(c)), v,
        s and s.e and 'effect ' .. tostring(s.e) or '-')
    end
    line = string.format('%d of %d with a bonus: %s', n, #players, table.concat(out, ', '))
    return
  end
  if what == 'perk_on' then
    local snap = nAttribute.CreateAttributeSnapshot_FromObject(human, kObjIDNone)
    nModifier.RequestModifier(human, human, nUtil.SPID('modifier_PerkTriggered_SpeedWhenNotDamaging'), snap, 1, kZeroVector, nil)
    nAttribute.RemoveAttributeSnapshot(snap)
    line = 'requested'
    return
  elseif what == 'perk_off' then
    nAbility.MarkForDelete(human, nModifier.GetFirstModifierByGUID(human, nUtil.SPID('modifier_PerkTriggered_SpeedWhenNotDamaging')))
    line = 'ended'
    return
  end
  if what == 'vex_walks' then
    line = 'no allied Vex'
    for _, c in ipairs(players) do
      if c ~= human and nGameObject.GetTeam(c) == nGameObject.GetTeam(human) and
        string.find(nGameObject.GetAssetName(c) or '', '^creature') then
        nLocomotion.MoveToPointExact(c, nVector.create(-164, -209, 0))
        line = nGameObject.GetAssetName(c) .. ' ' .. tostring(c)
      end
    end
    return
  end
  if what == 'beside' then
    local by
    for _, c in ipairs(players) do
      if c ~= human and nGameObject.GetTeam(c) == nGameObject.GetTeam(human) and
        (not by or string.find(nGameObject.GetAssetName(c) or '', '^creature')) then by = c end
    end
    local p = nGameObject.GetPosition(by)
    nLocomotion.TeleportToPositionAndFacing(human, nVector.create(p.x + 6, p.y - 3, 0), nVector.create(1, 0, 0))
    line = string.format('beside %s at (%.1f, %.1f)', nGameObject.GetAssetName(by), p.x, p.y)
    return
  end
  if what == 'team_away' or what == 'team_home' then
    local n, team = 0, nGameObject.GetTeam(human)
    for _, c in ipairs(players) do
      if nGameObject.GetTeam(c) == team then
        local x, y = -250 + 3 * n, -250
        if what == 'team_away' then x, y = -120, -190 + 3 * n end
        nLocomotion.TeleportToPositionAndFacing(c, nVector.create(x, y, 0), nVector.create(1, 0, 0))
        n = n + 1
      end
    end
    line = n .. ' teleported'
    return
  end
  local env = _G
  local function raising(real, name)
    return setmetatable({[name] = function() error('forced by the test: ' .. name) end}, {__index = real})
  end
  if what ~= 'none' then
    env = setmetatable({}, {__index = _G})
    if what == 'effect' then env.nEffect = raising(nEffect, 'CreateEffect') end
    if what == 'add' or what == 'remove' then
      env.nAttribute = raising(nAttribute, what == 'add' and 'AddAttributeModifier' or 'RemoveAttributeModifier')
    elseif what == 'add_remove' then
      env.nAttribute = raising(raising(nAttribute, 'AddAttributeModifier'), 'RemoveAttributeModifier')
    end
  end
  setfenv(dgsim_economy.Set, env)
  setfenv(dgsim_economy.Clear, env)
  line = 'set'
end)
if not ok then line = 'ERROR ' .. tostring(err) end
return string.format('economy fault %s: match %.2f: %s', tostring(what), nGameSimulator.GetMatchTime(), tostring(line))
