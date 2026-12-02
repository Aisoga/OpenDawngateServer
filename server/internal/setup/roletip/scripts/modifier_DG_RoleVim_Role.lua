-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (C) 2026 the OpenDawngateServer contributors.
-- A carrier of the role-vim tooltip: its stack count is the player's role (1 Gladiator, 2 Tactician, 3 Hunter,
-- 4 Predator), set by the match host. No icon and no name, so it never shows on the buff bar; it lasts the whole
-- match (deactivationType 0: not even a death ends it) and does nothing.
modifier_DG_RoleVim_Role = nAbility.create()
modifier_DG_RoleVim_Role.duration = { 0 }
modifier_DG_RoleVim_Role.activationType = nActivationType.Unique
modifier_DG_RoleVim_Role.deactivationType = 0
modifier_DG_RoleVim_Role.maxStackCount = 8000000
nAbility.RegisterAbility( "modifier_DG_RoleVim_Role" )
modifier_DG_RoleVim_Role[ nAbilityFns.Tick ] = function( p )
  nThread.WaitForever()
end
