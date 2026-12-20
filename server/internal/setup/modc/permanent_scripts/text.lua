-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (C) 2026 the OpenDawngateServer contributors.
-- The shop's description of a mod's permanent stats: the passive its six entries name. Never applied to anyone: a
-- purchase puts no item into a slot. The setup writes the script's name with the mod's suffix.
modifier_Permanent_Text@MOD@ = nAbility.create()
modifier_Permanent_Text@MOD@.duration = { 0 }
modifier_Permanent_Text@MOD@.activationType = nActivationType.Default
modifier_Permanent_Text@MOD@.deactivationType = 0
modifier_Permanent_Text@MOD@.localizedGroup = nUtil.SPID( "HUD" )
modifier_Permanent_Text@MOD@.localizedDescription = nUtil.ToGUID( "0x5e70c121" )
nAbility.RegisterAbility( "modifier_Permanent_Text@MOD@" )
modifier_Permanent_Text@MOD@[ nAbilityFns.Tick ] = function( p )
  nThread.WaitForever()
end
