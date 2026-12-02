-- Test probe: makes the human's role vim grow through the game's own reward paths, so the role icon's tooltip has
-- numbers to show in a practice match where the human stands in its base. It only causes the events; the host's
-- role-vim step counts them as it counts a player's. The human's role is [host] test_roles=0:<role> (0 Gladiator, 1 Tactician, 2 Hunter,
-- 3 Predator; a melee shaper for the Gladiator's stored vim: [host] noun=0x1A0C443C, warden.Noun).
-- test_lua=<from>-<to>/<step>:dgsim_roletip4.lua (e.g. 30-450/30). Each call, by the human's role:
--   0 Gladiator: three enemy melee minions beside the human; two die by KillObject without a killer (the stored vim's
--     counter), then the human's lethal hit on the third (the last-hit bonus, and the stored vim paid out);
--   1 Tactician: an enemy melee minion beside the human dies by nobody (the proximity share), then 1 damage on a
--     living enemy shaper from the human's basic ability's snapshot without IsMelee (the ranged marker when the basic's
--     range is above 351 / 34, else the melee one) and one with IsMelee (the melee marker; 0 when already taken);
--   2 Hunter: four jungle creeps (Creep_Jungle_Fish_Minor, team NPC) beside the human, each killed by its lethal hit
--     (modifier_Role_Hunter's OnGrantGold adds 30 in about a quarter of the kills);
--   3 Predator: an enemy well worker (Titan_Node_Follower) beside the human killed by it (OnGrantGold doubles worker
--     gold); then on odd calls the human's lethal hit on a living enemy shaper (a kill), on even calls its 1-damage hit
--     and a living ally's lethal hit (an assist).
-- Call 6 kills the human instead (KillObject; the death and respawn edge case); calls while it is dead do nothing.
-- Returns one report line per call: the call, the role, the human's gold before and after, what was done.
local out = {}
local function p(...)
  local t = {}
  for i = 1, select('#', ...) do t[#t + 1] = tostring((select(i, ...))) end
  out[#out + 1] = table.concat(t, ' ')
end

local ok, err = pcall(function()
  local human, humanPid
  local players = {}
  for _, pid in ipairs(nPlayer.GetPlayerIds() or {}) do
    local c = nPlayer.GetPlayerControlledObjectID(pid)
    if c ~= nil and c ~= kObjIDNone then
      players[#players + 1] = {pid = pid, c = c}
      if not human and not nPlayer.IsBot(c) then human, humanPid = c, pid end
    end
  end
  if not human then
    p('roletip4: no human player creature')
    return
  end
  dgsim_roletip4_call = (dgsim_roletip4_call or 0) + 1
  local call = dgsim_roletip4_call
  local role = nPlayer.GetPlayerRole(humanPid)
  local function gold() return nPlayer.GetPlayerAvailableGold(humanPid) end
  local team = nGameObject.GetTeam(human)
  local enemy = team == nTeamID.Spirit and nTeamID.Mortal or nTeamID.Spirit
  local head = string.format('roletip4 call %d: human %s pid %s role %s', call, tostring(human), tostring(humanPid),
    tostring(role))
  if not nGameObject.IsAlive(human) then
    p(head .. ': the human is dead, nothing done')
    return
  end
  if call == 6 then
    nGameObject.KillObject(human)
    p(string.format('%s: killed the human (the death and respawn), alive now %s', head,
      tostring(nGameObject.IsAlive(human))))
    return
  end
  local at = nGameObject.GetPosition(human)
  local function spawn(noun, tm, i)
    return nObjectManager.CreateObject(nUtil.GetAsset(noun), tm, nVector.create(at.x + 6 + 2 * i, at.y + 4, 0),
      kZeroVector, 1)
  end
  local function minion(i)
    return spawn(enemy == nTeamID.Mortal and 'Minion_Mortal_Melee.Noun' or 'Minion_Spirit_Melee.Noun', enemy, i)
  end
  local function hit(by, target, amount, desc)
    local snap = nAttribute.CreateAttributeSnapshot_FromObject(by, kObjIDNone)
    local d = desc or nBit.Or(nBit.Or(nDescriptors.IsMelee, nDescriptors.IsBasic), nDescriptors.IsPhysicalDamage)
    local _, dealt = nGameObject.TakeDamage(snap, target, amount, 0, d, kZeroVector)
    nAttribute.RemoveAttributeSnapshot(snap)
    return dealt or -1
  end
  local function livingShaper(ofTeam, except)
    for _, e in ipairs(players) do
      if e.c ~= except and nGameObject.GetTeam(e.c) == ofTeam and nGameObject.IsAlive(e.c) then return e.c end
    end
    return nil
  end
  local g0 = gold()
  local did
  if role == 0 then
    local m = {minion(1), minion(2), minion(3)}
    for i = 1, 2 do nGameObject.KillObject(m[i], kObjIDNone, false) end
    local dealt = hit(human, m[3], 50000)
    did = string.format('Gladiator: two minions died by nobody, the last hit on the third (dealt %.2f)', dealt)
  elseif role == 1 then
    nGameObject.KillObject(minion(1), kObjIDNone, false)
    local g1 = gold()
    local victim = livingShaper(enemy)
    if not victim then
      did = string.format('Tactician: a minion died by nobody (+%.2f); no living enemy shaper', g1 - g0)
    else
      local basic = nAbility.GetAbilityGUIDFromSlot(human, nAbilitySlot.Basic, nAbilityGUIDLookupType.Current)
      local function tacHit(desc)
        local snap = nAttribute.CreateAttributeSnapshot_FromObject(human, basic)
        local g = gold()
        nGameObject.TakeDamage(snap, victim, 1, 0, desc, kZeroVector)
        nAttribute.RemoveAttributeSnapshot(snap)
        return gold() - g
      end
      local s = nAttribute.CreateAttributeSnapshot_FromObject(human, basic)
      local range = nAbility.GetEffectiveRange(human, s)
      nAttribute.RemoveAttributeSnapshot(s)
      local ranged = tacHit(nBit.Or(nBit.Or(nDescriptors.IsProjectile, nDescriptors.IsBasic), nDescriptors.IsPhysicalDamage))
      local melee = tacHit(nBit.Or(nBit.Or(nDescriptors.IsMelee, nDescriptors.IsBasic), nDescriptors.IsPhysicalDamage))
      did = string.format('Tactician: a minion died by nobody (+%.2f); on enemy shaper %s %s (basic range %.2f): a hit '
        .. 'without IsMelee +%.2f, with IsMelee +%.2f', g1 - g0, tostring(victim), nGameObject.GetAssetName(victim),
        range or -1, ranged, melee)
    end
  elseif role == 2 then
    local procs = 0
    for i = 1, 4 do
      local k = spawn('Creep_Jungle_Fish_Minor.Noun', nTeamID.NPC, i)
      local _, v = nGameObject.GetRewardForNPC(k)
      local g = gold()
      hit(human, k, 50000)
      if gold() - g > (v or 0) + 15 then procs = procs + 1 end
    end
    did = string.format('Hunter: four jungle creeps killed, +30 procs %d', procs)
  elseif role == 3 then
    local w = spawn('Titan_Node_Follower.Noun', enemy, 1)
    hit(human, w, 50000)
    local g1 = gold()
    local victim = livingShaper(enemy)
    local ally = livingShaper(team, human)
    if not victim then
      did = string.format('Predator: a well worker killed (+%.2f); no living enemy shaper', g1 - g0)
    elseif call % 2 == 1 or not ally then
      local dealt = hit(human, victim, 50000)
      did = string.format('Predator: a well worker killed (+%.2f); the kill of %s %s (dealt %.2f)', g1 - g0,
        tostring(victim), nGameObject.GetAssetName(victim), dealt)
    else
      hit(human, victim, 1)
      local dealt = hit(ally, victim, 50000)
      did = string.format('Predator: a well worker killed (+%.2f); an assist on %s %s (ally %s lethal, dealt %.2f)',
        g1 - g0, tostring(victim), nGameObject.GetAssetName(victim), tostring(ally), dealt)
    end
  else
    did = 'no role covered'
  end
  p(string.format('%s: gold %.2f -> %.2f (+%.2f); %s', head, g0, gold(), gold() - g0, did))
end)
if not ok then p('roletip4: ERROR', err) end
return table.concat(out, '\n')
