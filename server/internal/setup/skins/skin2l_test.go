package skins

import "dawngate/server/internal/content"

// skin2lEmber is a test skin with the effects recipe of SKIN2l (her recipe until SKIN6 gave her the gold light and the steam,
// 2026-12-05): the mantle's smoke the shipped fire smokes as donors (SKIN2b; LookOwn's recolour beside it, SKIN2c),
// her abilities in fire colours (SKIN2h) with the Q's, W's, E's and R's dark keys a red flame (SKIN2k, SKIN2l). The
// tests of that machinery (the donor aliases, the own copies, the red-flame style, its textures and models) keep
// this recipe; her current one has its own tests (skin6_test.go).
func skin2lEmber() content.CustomSkin {
	return content.CustomSkin{
		Name: skin2lName, Shaper: "PC_ShadowAssassin", Base: "shadow_assassin", BaseSkin: "shadowassassin_default",
		BaseItem: "shadowassassin_thenine", CatalogID: content.SkinCatalogID(skin2lName), Tint: [3]float32{1, 1, 1},
		Title: "Test Kindra", Short: "Test", About: "A test skin: SKIN2l's fire recipe on an orange recolour.",
		// her art: SKIN2's orange recolour (the knives' blades too: the thrown Q knife model draws them)
		Art: &content.SkinArt{Folder: "skin2l", Archive: "ShadowAssassin.snap", Model: skin2lName + ".bmdl",
			Diffuse: orangeRecolor, Specular: content.Recolor{Hue: [2]float64{262, 335}, To: [2]float64{22, 44},
				Chroma: [2]float64{0.05, 0.12}, Feather: 10, SatScale: 1.1, SatAdd: 0.05, Lift: 1}},
		Events: skin2lEvents,
		Fire: &content.SkinFire{Hero: "Heroes/ShadowAssassin", Recolor: skin2lRecolor, Textures: skin2lTextures,
			Models: skin2lModels, RedFlameTextures: skin2lRedFlameOnly, RedFlameOnly: skin2lRedFlameOnly,
			ModelDark: content.DarkRedFlame},
	}
}

// skin2lName is the test skin's name (made up: no skin of a skins folder).
const skin2lName = "shadowassassin_skin2l"

// skin2lModels are the effect models whose textures carry the colour (SKIN2h).
var skin2lModels = []string{
	"Heroes/ShadowAssassin/shared/models/vfx_shadowassassin_e_swipe.bmdl",
	"Heroes/ShadowAssassin/shared/models/vfx_shadowassassin_q_spike.bmdl",
	"Heroes/ShadowAssassin/shared/models/vfx_shadowassassin_r_swipe_1.bmdl",
	"Heroes/ShadowAssassin/shared/models/vfx_shadowassassin_r_swipe_2.bmdl",
	"Heroes/ShadowAssassin/shared/models/vfx_shadowassassin_r_swipe_3.bmdl",
	"Heroes/ShadowAssassin/shared/models/vfx_shadowassassin_r_swipe_4.bmdl",
	"Heroes/ShadowAssassin/shared/models/vfx_shadowassassin_r_swipe_5.bmdl",
	"Heroes/ShadowAssassin/shared/models/vfx_shadowassassin_shield.bmdl",
}

// skin2lRecolor: the fire's colours (SKIN2h: red-orange 8 for the darkest key to yellow-orange 40) with SKIN2k's red
// flame for the dark keys.
var skin2lRecolor = content.FireRecolor{Hue: [2]float64{75, 345}, Feather: 10, Chroma: [2]float64{0.04, 0.10},
	Stops: []content.FireStop{{V: 0, Hue: 8}, {V: 0.3, Hue: 14}, {V: 0.55, Hue: 24}, {V: 0.8, Hue: 32}, {V: 1, Hue: 40}},
	Dark:  [2]float64{0.3, 0.42}, DarkSat: 0.25, MinSat: 0.75, PaleSat: 0.15,
	RedFlame: content.FireRedFlame{Hue: [2]float64{0, 12}, Sat: 0.97, Value: [2]float64{0.80, 0.95}}}

var skin2lTextures = []content.FxFile{
	{Archive: "ShadowAssassin.snap", Path: "heroes/ShadowAssassin/shared/textures/vfx_knife_spin.dds"},
	{Archive: "textures.snap", Path: "textures/effects/vfx_bubble.dds"},
	{Archive: "textures.snap", Path: "textures/effects/vfx_energytics_new.dds"},
	{Archive: "textures.snap", Path: "textures/effects/vfx_magic_orbs_01tga.dds"},
	{Archive: "textures.snap", Path: "textures/effects/vfx_SG_flare_halogen_rainbow2.dds"},
	{Archive: "textures.snap", Path: "textures/effects/vfx_EF_Waterlight.dds"},
	{Archive: "textures.snap", Path: "textures/effects/vfx_bg_redglow.dds"},
	{Archive: "textures.snap", Path: "textures/effects/Palettes/vfx_necro_pal.dds"},
	{Archive: "textures.snap", Path: "textures/effects/Palettes/vfx_spacetime_pal.dds"},
	{Archive: "textures.snap", Path: "textures/effects/Palettes/vfx_cyber_pal.dds"},
	{Archive: "textures.snap", Path: "textures/effects/vfx_desecrator_cloud.dds"},
}

var skin2lEvents = []content.SkinEvent{{
	Event: "shadow_assassin_mantle_smoke_effect",
	Def:   "shadowassassin_skin2l_mantle_smoke_effect",
	Look:  content.LookDonor,
	Recolor: &content.EffectRecolor{Hue: [2]float64{258, 300}, To: [2]float64{28, 10}, SatMin: 0.8, Value: 1.6,
		Black: 0.02, Dark: [3]float64{20, 0.85, 0.20}},
	Effects: []content.EffectAlias{
		{From: "shadow_assassin_mantle_head_effect", Name: "shadowassassin_skin2l_mantle_head_effect", Donor: "enforcer_fire_glow_weapons_smoke_effect"},
		{From: "shadow_assassin_mantle_orient_head_effect", Name: "shadowassassin_skin2l_mantle_orient_head_effect", Donor: "enforcer_fire_glow_weapons_smoke_effect"},
		{From: "shadow_assassin_mantle_orient_back_effect", Name: "shadowassassin_skin2l_mantle_orient_back_effect", Donor: "enforcer_fire_glow_weapons_smoke_effect"},
		{From: "shadow_assassin_mantle_smoke_effect", Name: "shadowassassin_skin2l_mantle_smoke_effect", Donor: "enforcer_passive_shoulder_fire_smoke_effect"},
		{From: "shadow_assassin_mantle_smoke_hands_effect", Name: "shadowassassin_skin2l_mantle_smoke_hands_effect", Donor: "survivor_fire_glow_axe_smoke_effect"},
		{From: "shadow_assassin_smoke_forearm_effect_orient", Name: "shadowassassin_skin2l_smoke_forearm_effect_orient", Donor: "enforcer_passive_weapons_embers_nonrigid_effect"},
		{From: "shadow_assassin_smoke_bicep_effect_orient", Name: "shadowassassin_skin2l_smoke_bicep_effect_orient", Donor: "enforcer_passive_weapons_embers_nonrigid_effect"},
		{From: "shadow_assassin_smoke_leg_effect_orient", Name: "shadowassassin_skin2l_smoke_leg_effect_orient", Donor: "enforcer_passive_weapons_embers_nonrigid_effect"},
	},
},
	// SKIN2h (the user, 2026-12-03: "Her abilities don't match the skin yet"): every ability effect in fire
	// colours, her own effects recoloured (content.LookFire, Fire below). Left as the default's: the mantle above (the
	// fire glow), shadow_assassin_heal_buff (the green heal on a Q hit, a heal's colour), offline_effect (the
	// mantle while disconnected), R_in_effect and R_out_effect (their defs name effects no directory exports:
	// nothing to draw), Ult_swing, auto_attack and auto_attack_prep (sounds only).
	skin2lFire(skin2lDarkBasic, "basic_slash_effect_1", "basic_slash_effect_1"),
	skin2lFire(skin2lDarkBasic, "basic_slash_effect_2", "basic_slash_effect_2"),
	skin2lFire(skin2lDarkBasic, "basic_hit_effect", "basic_hit_effect"),
	skin2lFire(skin2lDarkW, "W_minion_impact_effect", "basic_hit_effect"),
	skin2lFire(skin2lDarkQ, "spike_hit_effect", "basic_hit_effect"),
	skin2lFire(skin2lDarkQ, "spike_hit_player_effect", "basic_hit_effect"),
	skin2lFire(skin2lDarkQ, "forward_spike_effect", "forward_spike_effect"),
	skin2lFire(skin2lDarkQ, "return_spike_effect", "return_spike_effect"),
	skin2lFire(skin2lDarkQ, "spike_aoe", "spike_aoe"),
	skin2lFire(skin2lDarkQ, "Q_return_gatherFX", "Q_return_gatherFX"),
	skin2lFire(skin2lDarkQ, "absorb_effect", "absorb_effect"),
	skin2lFire(skin2lDarkW, "W_impact_effect", "W_impact_effect"),
	skin2lFire(skin2lDarkE, "E_hit_effect", "W_impact_effect"),
	skin2lFire(skin2lDarkW, "W_embers_muzzleFlash", "W_embers_muzzleFlash"),
	skin2lFire(skin2lDarkW, "W_shield_effect", "W_shield_effect"),
	skin2lFire(skin2lDarkE, "E_in_effect", "E_in_effect"),
	skin2lFire(skin2lDarkE, "E_out_effect", "E_out_effect"),
	skin2lFire(skin2lDarkE, "E_slash_effect", "E_slash_effect"),
	skin2lFire(skin2lDarkR, "R_ult_target_reticle_effect", "R_ult_target_reticle_effect"),
	skin2lFire(skin2lDarkR, "R1_effect", "R1_effect"),
	skin2lFire(skin2lDarkR, "R2_effect", "R2_effect"),
	skin2lFire(skin2lDarkR, "R3_effect", "R3_effect"),
	skin2lFire(skin2lDarkR, "R4_effect", "R4_effect"),
	skin2lFire(skin2lDarkR, "R5_effect", "R5_effect"),
	skin2lFire(skin2lDarkR, "R_dash_effect", "R_dash_effect"),
	skin2lFire(skin2lDarkR, "R_aoe_effect", "R_aoe_effect"),
	skin2lFire(skin2lDarkR, "R_impact_effect", "R_impact_effect"),
	skin2lFire(skin2lDarkR, "R_ult_hit_effect", "R_impact_effect"),
	skin2lFire(skin2lDarkR, "R_buff_effect", "R_buff_effect"),
	skin2lFire(skin2lDarkPassive, "powerup_effect", "powerup_effect"),
}

const (
	skin2lDarkBasic   = content.DarkCharcoal
	skin2lDarkQ       = content.DarkRedFlame
	skin2lDarkW       = content.DarkRedFlame
	skin2lDarkE       = content.DarkRedFlame
	skin2lDarkR       = content.DarkRedFlame
	skin2lDarkPassive = content.DarkCharcoal
)

// skin2lRedFlameOnly are Ember's fire textures with only a red-flame copy (SKIN2l): every one the effects draw, since only
// her basic attacks and her passive stay charcoal and neither draws one of them.
var skin2lRedFlameOnly = []string{
	"textures/effects/vfx_energytics_new.dds",
	"textures/effects/Palettes/vfx_necro_pal.dds",
	"heroes/ShadowAssassin/shared/textures/vfx_knife_spin.dds",
	"textures/effects/vfx_bubble.dds",
	"textures/effects/vfx_bg_redglow.dds",
	"textures/effects/vfx_desecrator_cloud.dds",
	"textures/effects/Palettes/vfx_cyber_pal.dds",
}

// skin2lFire is the test skin's fire def for one of Kindra's skinned events (SKIN2h): "shadow_assassin_<event>" gets
// "shadowassassin_skin2l_<event>", each effect "shadow_assassin_<effect>" of the default's def
// "shadowassassin_skin2l_<effect>", its dark keys in the style dark (SKIN2k); a red-flame copy is named
// "shadowassassin_skin2l_redflame_<effect>", so an effect two abilities share (the basic hit the Q's hit plays too)
// gets a copy per style.
func skin2lFire(dark, event string, effects ...string) content.SkinEvent {
	ev := content.SkinEvent{Event: "shadow_assassin_" + event, Def: "shadowassassin_skin2l_" + event, Look: content.LookFire, Dark: dark}
	prefix := "shadowassassin_skin2l_"
	if dark == content.DarkRedFlame {
		prefix += "redflame_"
	}
	for _, e := range effects {
		ev.Effects = append(ev.Effects, content.EffectAlias{From: "shadow_assassin_" + e, Name: prefix + e})
	}
	return ev
}
