-- Test probe: one step of a mod economy's live test. ECONOMY_STEP (a global set just before) names it:
--   home                  the human teleported to its base's middle
--   hit_human             50 true damage to the human by an enemy player
--   shield_human          a shield on the human, then 20 true damage by an enemy player that it absorbs whole
--   hit_guardian          the human's own Guardian hit by an enemy player (immune while its cores stand)
--   kill_human            the human killed by an enemy player
--   kill_human_assisted   the same, hit by another enemy player first
--   kill_foe              an enemy player beside the human, hit by an ally, killed by the human
--   camp_major, camp_other  the human teleported beside the nearest living major / minor jungle creature
--   camp_hit              the human kills that creature
--   faster, plain         +0.4 more MovementSpeedPercentIncrease on the human (a second bonus), off again
--   lifedrain             an enemy player beside the human, 300 true damage by it, then 300 by the human; what that heals
--   end_match             the enemy Guardian killed
-- Returns a report line.
local step = ECONOMY_STEP
ECONOMY_STEP = nil
local line
local ok, err = pcall(function()
  local human
  local foes, allies = {}, {}
  for _, pid in ipairs(nPlayer.GetPlayerIds() or {}) do
    local c = nPlayer.GetPlayerControlledObjectID(pid)
    if c ~= nil and c ~= kObjIDNone and not human and not nPlayer.IsBot(c) then human = c end
  end
  if not human then line = 'no human player creature' return end
  local team = nGameObject.GetTeam(human)
  for _, pid in ipairs(nPlayer.GetPlayerIds() or {}) do
    local c = nPlayer.GetPlayerControlledObjectID(pid)
    if c ~= nil and c ~= kObjIDNone and c ~= human and nGameObject.IsAlive(c) then
      local list = nGameObject.GetTeam(c) == team and allies or foes
      list[#list + 1] = c
    end
  end
  local function hit(by, target, amount)
    local snap = nAttribute.CreateAttributeSnapshot_FromObject(by, kObjIDNone)
    local hp = nGameObject.GetHitPoints(target)
    local s, dealt, _, absorbed = nGameObject.TakeDamage(snap, target, amount, 0, nDescriptors.IsTrueDamage, kZeroVector)
    nAttribute.RemoveAttributeSnapshot(snap)
    return string.format('%s -> %s: %g true, success %s, dealt %s, absorbed %s, hp %.1f -> %.1f', tostring(by),
      tostring(target), amount, tostring(s), tostring(dealt), tostring(absorbed), hp, nGameObject.GetHitPoints(target))
  end
  local function go(o, x, y)
    nLocomotion.TeleportToPositionAndFacing(o, nVector.create(x, y, 0), nVector.create(1, 0, 0))
    local p = nGameObject.GetPosition(o)
    return string.format('teleported to (%.1f, %.1f)', p.x, p.y)
  end
  local function nearest(pattern)
    local at, best, d = nGameObject.GetPosition(human), nil, 1e9
    for i = 0, 1023 do
      local id = nObjectManager.GetObjectIdByIndex(i)
      if id == nil or id == kObjIDNone then break end
      if string.find(nGameObject.GetAssetName(id) or '', pattern) and nGameObject.IsAlive(id) then
        local p = nGameObject.GetPosition(id)
        local e = (p.x - at.x) ^ 2 + (p.y - at.y) ^ 2
        if e < d then best, d = id, e end
      end
    end
    return best
  end
  if step == 'home' then
    local home = team == nTeamID.Mortal and -250 or 250  -- SM_Map_v5: the human of a practice game is Mortal
    line = go(human, home, home)
  elseif step == 'hit_human' then
    line = hit(foes[1], human, 50)
  elseif step == 'shield_human' then
    local snap = nAttribute.CreateAttributeSnapshot_FromObject(human, kObjIDNone)
    nModifier.RequestModifier(human, human, nUtil.SPID('modifier_Alpha_Q_Shield'), snap, 1, kZeroVector, nil)
    nAttribute.RemoveAttributeSnapshot(snap)
    line = hit(foes[1], human, 20)
  elseif step == 'hit_guardian' then
    line = hit(foes[1], nBattlegrounds.GetGuardianOnTeam(team), 50)
  elseif step == 'kill_human' then
    line = hit(foes[1], human, 50000)
  elseif step == 'kill_human_assisted' then
    line = hit(foes[2], human, 1) .. '; ' .. hit(foes[1], human, 50000)
  elseif step == 'kill_foe' then
    local p = nGameObject.GetPosition(human)
    go(foes[1], p.x + 5, p.y)
    line = hit(allies[1], foes[1], 1) .. '; ' .. hit(human, foes[1], 50000)
  elseif step == 'lifedrain' then
    local p = nGameObject.GetPosition(human)
    go(foes[1], p.x + 5, p.y)
    line = hit(foes[1], human, 300)
    local hp = nGameObject.GetHitPoints(human)
    line = line .. '; ' .. hit(human, foes[1], 300) .. string.format('; the human heals %.2f', nGameObject.GetHitPoints(human) - hp)
  elseif step == 'camp_major' or step == 'camp_other' then
    local c = nearest(step == 'camp_major' and '^Creep_Jungle_.*_Major' or '^Creep_Jungle_.*_Minor')
    dgsim_economy_camp = c
    if c then
      local p = nGameObject.GetPosition(c)
      line = nGameObject.GetAssetName(c) .. ' ' .. tostring(c) .. ', ' .. go(human, p.x + 4, p.y)
    else
      line = 'no such creature lives'
    end
  elseif step == 'camp_hit' then
    line = hit(human, dgsim_economy_camp, 50000)
  elseif step == 'faster' then
    dgsim_economy_faster = nAttribute.AddAttributeModifier(human, nAttributeType.MovementSpeedPercentIncrease, 0.4,
      nAttributeOp.kAdd)
    line = 'handle ' .. tostring(dgsim_economy_faster)
  elseif step == 'plain' then
    nAttribute.RemoveAttributeModifier(human, dgsim_economy_faster)
    line = 'handle ' .. tostring(dgsim_economy_faster) .. ' removed'
  elseif step == 'end_match' then
    local g = nBattlegrounds.GetGuardianOnTeam(team == nTeamID.Mortal and nTeamID.Spirit or nTeamID.Mortal)
    nGameObject.KillObject(g)
    line = 'Guardian ' .. tostring(g) .. ' killed'
  else
    line = 'unknown step'
  end
end)
if not ok then line = 'ERROR ' .. tostring(err) end
return string.format('economy step %s: match %.2f: %s', tostring(step), nGameSimulator.GetMatchTime(), tostring(line))
