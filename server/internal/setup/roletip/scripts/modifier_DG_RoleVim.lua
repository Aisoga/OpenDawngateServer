-- SPDX-License-Identifier: AGPL-3.0-only
-- Copyright (C) 2026 the OpenDawngateServer contributors.
-- The role-vim tooltip's text: never applied to anyone. The HUD's role icon asks Global.GetAbilityDescription for
-- it, which runs TranslateToken for each token of its line (the HUD table's "dgrolevim ~r~ ~a~ ~b~ ~c~") on the
-- local player's creature. Each token is the stack count of one carrier modifier the match host keeps on that
-- player: r the role (1 Gladiator, 2 Tactician, 3 Hunter, 4 Predator), a, b and c the role's vim parts. A missing
-- carrier reads 0.
modifier_DG_RoleVim = nAbility.create()
modifier_DG_RoleVim.duration = { 0 }
modifier_DG_RoleVim.activationType = nActivationType.Unique
modifier_DG_RoleVim.deactivationType = 0
modifier_DG_RoleVim.localizedGroup = nUtil.SPID( "HUD" )
modifier_DG_RoleVim.localizedDescription = nUtil.ToGUID( "0x5e70c101" )
modifier_DG_RoleVim.roleMod = nUtil.SPID( "modifier_DG_RoleVim_Role" )
modifier_DG_RoleVim.slot1Mod = nUtil.SPID( "modifier_DG_RoleVim_1" )
modifier_DG_RoleVim.slot2Mod = nUtil.SPID( "modifier_DG_RoleVim_2" )
modifier_DG_RoleVim.slot3Mod = nUtil.SPID( "modifier_DG_RoleVim_3" )
nAbility.RegisterAbility( "modifier_DG_RoleVim" )
modifier_DG_RoleVim[ nAbilityFns.TranslateToken ] = function( p )
  local self = modifier_DG_RoleVim
  p.translatedToken = 0
  p.slotMod = nil
  if p.token == "r" then
    p.slotMod = self.roleMod
  elseif p.token == "a" then
    p.slotMod = self.slot1Mod
  elseif p.token == "b" then
    p.slotMod = self.slot2Mod
  elseif p.token == "c" then
    p.slotMod = self.slot3Mod
  end
  if p.slotMod ~= nil then
    p.modID = nModifier.GetFirstModifierByGUID( p.myObjectID, p.slotMod )
    if p.modID ~= nil and p.modID ~= kObjIDNone then
      p.translatedToken = nModifier.GetStackCount( p.modID ) or 0
    end
  end
  return p.translatedToken
end
