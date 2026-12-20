-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (C) 2026 the OpenDawngateServer contributors.
-- Two counts of a mod's permanent stats: its stack count is how often the player bought the first entry plus 2048 times
-- how often the second (each at most 2047), set by the match host. No icon and no name, so it never shows on the buff
-- bar; it lasts the whole match (deactivationType 0: not even a death ends it) and does nothing. The setup writes one
-- per pair of entries, with the mod's suffix.
modifier_Permanent_@PAIR@@MOD@ = nAbility.create()
modifier_Permanent_@PAIR@@MOD@.duration = { 0 }
modifier_Permanent_@PAIR@@MOD@.activationType = nActivationType.Unique
modifier_Permanent_@PAIR@@MOD@.deactivationType = 0
modifier_Permanent_@PAIR@@MOD@.maxStackCount = @MAX@
nAbility.RegisterAbility( "modifier_Permanent_@PAIR@@MOD@" )
modifier_Permanent_@PAIR@@MOD@[ nAbilityFns.Tick ] = function( p )
  nThread.WaitForever()
end
