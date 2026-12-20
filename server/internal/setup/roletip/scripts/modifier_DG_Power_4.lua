-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (C) 2026 the OpenDawngateServer contributors.
-- A carrier of the scoreboard's power levels: its stack count is 2 + the level of player index 6 + 1000 times the
-- level of player index 7, set by the match host (gms/core/mods/powerboard.h); 1 until it is set. No icon and no
-- name, so it never shows on the buff bar; it lasts the whole match and does nothing.
modifier_DG_Power_4 = nAbility.create()
modifier_DG_Power_4.duration = { 0 }
modifier_DG_Power_4.activationType = nActivationType.Unique
modifier_DG_Power_4.deactivationType = 0
modifier_DG_Power_4.maxStackCount = 2000000
nAbility.RegisterAbility( "modifier_DG_Power_4" )
modifier_DG_Power_4[ nAbilityFns.Tick ] = function( p )
  nThread.WaitForever()
end
