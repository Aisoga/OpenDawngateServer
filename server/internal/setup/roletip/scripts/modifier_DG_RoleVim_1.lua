-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (C) 2026 the OpenDawngateServer contributors.
-- A carrier of the role-vim tooltip: its stack count is the role's first vim part in whole vim (Gladiator: killing
-- blows on lane minions; Tactician: near minions and creatures when they die; Hunter: the bonus from jungle
-- creatures; Predator: kills), set by the match host. No icon and no name, so it never shows on the buff bar; it
-- lasts the whole match (deactivationType 0: not even a death ends it) and does nothing.
modifier_DG_RoleVim_1 = nAbility.create()
modifier_DG_RoleVim_1.duration = { 0 }
modifier_DG_RoleVim_1.activationType = nActivationType.Unique
modifier_DG_RoleVim_1.deactivationType = 0
modifier_DG_RoleVim_1.maxStackCount = 8000000
nAbility.RegisterAbility( "modifier_DG_RoleVim_1" )
modifier_DG_RoleVim_1[ nAbilityFns.Tick ] = function( p )
  nThread.WaitForever()
end
