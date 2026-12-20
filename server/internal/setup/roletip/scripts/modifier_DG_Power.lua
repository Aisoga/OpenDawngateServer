-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (C) 2026 the OpenDawngateServer contributors.
-- The scoreboard's power levels as text: never applied to anyone. The HUD's class asks Global.GetAbilityDescription
-- for it, which runs TranslateToken for each token of its line (the HUD table's "dgpower ~t~ ~p0~ ... ~p9~") on the
-- local player's creature, where the match host keeps six carriers whose stack counts hold the numbers
-- (gms/core/mods/powerboard.h). t is the player's own team, 0 without the carriers. p0 to p9 is the player of that
-- index: 0 nobody, else 10000 times the team, plus 1 and the power level once it is known.
local rosterMod = nUtil.SPID( "modifier_DG_Power_Roster" )
local pairMods = {
  nUtil.SPID( "modifier_DG_Power_1" ), nUtil.SPID( "modifier_DG_Power_2" ), nUtil.SPID( "modifier_DG_Power_3" ),
  nUtil.SPID( "modifier_DG_Power_4" ), nUtil.SPID( "modifier_DG_Power_5" )
}
local seats = { p0 = 0, p1 = 1, p2 = 2, p3 = 3, p4 = 4, p5 = 5, p6 = 6, p7 = 7, p8 = 8, p9 = 9 }
local stacksOf = function( objID, guid )
  local modID = nModifier.GetFirstModifierByGUID( objID, guid )
  if modID == nil or modID == kObjIDNone then
    return 0
  end
  return nModifier.GetStackCount( modID ) or 0
end
modifier_DG_Power = nAbility.create()
modifier_DG_Power.duration = { 0 }
modifier_DG_Power.activationType = nActivationType.Unique
modifier_DG_Power.deactivationType = 0
modifier_DG_Power.localizedGroup = nUtil.SPID( "HUD" )
modifier_DG_Power.localizedDescription = nUtil.ToGUID( "0x5e70c10f" )
nAbility.RegisterAbility( "modifier_DG_Power" )
modifier_DG_Power[ nAbilityFns.TranslateToken ] = function( p )
  p.translatedToken = 0
  local seat = seats[ p.token ]
  if seat == nil and p.token ~= "t" then
    return p.translatedToken
  end
  local roster = stacksOf( p.myObjectID, rosterMod )
  local digits = roster % 100000
  local own = ( roster - digits ) / 100000
  if ( own ~= 1 and own ~= 2 ) or digits >= 59049 then
    return p.translatedToken
  end
  if seat == nil then
    p.translatedToken = own
    return p.translatedToken
  end
  for i = 1, seat do
    digits = ( digits - digits % 3 ) / 3
  end
  local team = digits % 3
  if team == 0 then
    return p.translatedToken
  end
  p.translatedToken = team * 10000
  local low = seat % 2
  local pair = stacksOf( p.myObjectID, pairMods[ ( seat - low ) / 2 + 1 ] )
  if pair >= 2 then
    local level = ( pair - 2 ) % 1000
    if low == 1 then
      level = ( pair - 2 - level ) / 1000
    end
    p.translatedToken = team * 10000 + 1 + level
  end
  return p.translatedToken
end
