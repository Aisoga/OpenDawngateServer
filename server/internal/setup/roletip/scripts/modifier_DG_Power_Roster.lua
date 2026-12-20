-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (C) 2026 the OpenDawngateServer contributors.
-- A carrier of the scoreboard's power levels: its stack count says who plays, 100000 times the carrying player's team
-- plus one base-3 digit per player index (index 0 the lowest; 0 nobody, 1 team 1, 2 team 2), set by the match host
-- (gms/core/mods/powerboard.h); 1 until it is set. No icon and no name, so it never shows on the buff bar; it lasts
-- the whole match and does nothing.
modifier_DG_Power_Roster = nAbility.create()
modifier_DG_Power_Roster.duration = { 0 }
modifier_DG_Power_Roster.activationType = nActivationType.Unique
modifier_DG_Power_Roster.deactivationType = 0
modifier_DG_Power_Roster.maxStackCount = 2000000
nAbility.RegisterAbility( "modifier_DG_Power_Roster" )
modifier_DG_Power_Roster[ nAbilityFns.Tick ] = function( p )
  nThread.WaitForever()
end
