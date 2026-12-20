-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (C) 2026 the OpenDawngateServer contributors.
-- A mod's permanent stats on the buff bar: its stack count is how many the player bought, its tooltip the count of
-- each of the six entries, read from their three carriers (count.lua); a full count shows as "2047+". The match host
-- applies it at the first purchase and keeps its stack count; it lasts the whole match (deactivationType 0: not even a
-- death ends it) and does nothing itself: the host adds the stats. The setup writes the script's name with the mod's
-- suffix.
modifier_Permanent@MOD@ = nAbility.create()
modifier_Permanent@MOD@.duration = { 0 }
modifier_Permanent@MOD@.activationType = nActivationType.Unique
modifier_Permanent@MOD@.deactivationType = 0
modifier_Permanent@MOD@.maxStackCount = @MAX@
modifier_Permanent@MOD@.icon = "UI/Icons/ShopIcons/textures/Basic_Power.dds"
modifier_Permanent@MOD@.localizedGroup = nUtil.SPID( "HUD" )
modifier_Permanent@MOD@.localizedName = nUtil.ToGUID( "0x5e70c122" )
modifier_Permanent@MOD@.localizedDescription = nUtil.ToGUID( "0x5e70c123" )
modifier_Permanent@MOD@.localizedMany = nUtil.ToGUID( "0x5e70c124" )
modifier_Permanent@MOD@.firstMod = nUtil.SPID( "modifier_Permanent_LifeResilience@MOD@" )
modifier_Permanent@MOD@.secondMod = nUtil.SPID( "modifier_Permanent_WillPower@MOD@" )
modifier_Permanent@MOD@.thirdMod = nUtil.SPID( "modifier_Permanent_TimeHunger@MOD@" )
nAbility.RegisterAbility( "modifier_Permanent@MOD@" )
modifier_Permanent@MOD@[ nAbilityFns.TranslateToken ] = function( p )
  local self = modifier_Permanent@MOD@
  p.translatedToken = 0
  p.countMod = nil
  if p.token == "permLife" or p.token == "permResilience" then
    p.countMod = self.firstMod
  elseif p.token == "permWill" or p.token == "permPower" then
    p.countMod = self.secondMod
  elseif p.token == "permTime" or p.token == "permHunger" then
    p.countMod = self.thirdMod
  end
  if p.countMod ~= nil then
    p.modID = nModifier.GetFirstModifierByGUID( p.myObjectID, p.countMod )
    if p.modID ~= nil and p.modID ~= kObjIDNone then
      p.stacks = nModifier.GetStackCount( p.modID ) or 0
      p.translatedToken = p.stacks % 2048
      if p.token == "permResilience" or p.token == "permPower" or p.token == "permHunger" then
        p.translatedToken = ( p.stacks - p.translatedToken ) / 2048
      end
      if p.translatedToken >= 2047 then
        p.translatedToken = self.localizedMany
      end
    end
  end
  return p.translatedToken
end
modifier_Permanent@MOD@[ nAbilityFns.Tick ] = function( p )
  nThread.WaitForever()
end
