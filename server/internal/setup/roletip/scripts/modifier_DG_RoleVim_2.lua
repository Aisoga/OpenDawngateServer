-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (C) 2026 the OpenDawngateServer contributors.
-- A carrier of the role-vim tooltip: its stack count is the role's second vim part in whole vim (Gladiator: stored
-- vim; Tactician: ranged hits on enemy shapers; Predator: assists; Hunter: none), set by the match host. No icon and
-- no name, so it never shows on the buff bar; it lasts the whole match (deactivationType 0: not even a death ends it)
-- and does nothing.
modifier_DG_RoleVim_2 = nAbility.create()
modifier_DG_RoleVim_2.duration = { 0 }
modifier_DG_RoleVim_2.activationType = nActivationType.Unique
modifier_DG_RoleVim_2.deactivationType = 0
modifier_DG_RoleVim_2.maxStackCount = 8000000
nAbility.RegisterAbility( "modifier_DG_RoleVim_2" )
modifier_DG_RoleVim_2[ nAbilityFns.Tick ] = function( p )
  nThread.WaitForever()
end
