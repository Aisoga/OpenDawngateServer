package modc

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// The abilities' single numbers (abilities.numbers, interface 4): the numbers a script holds once, not one a rank
// (`ability_Alpha_Q_SoulTear.damageCoefficient = 0.65`). Every one of the scripts the shapers reach is an amount a mod
// may change, or is refused with a reason. What decides is what the game does with the number, never its name: the
// flow analysis (scripts_flow.go) follows it from the script's table to the API arguments it ends in, and a number is
// an amount only when every use is one of amountUses or neutral, with at least one that isn't neutral; for a number the
// engine reads by name, engineNumbers says what it does with it. A few the analysis can't settle, or gets wrong, are
// settled by hand after reading their scripts (readNumbers).

// The kinds of a number that can be changed (AbilityNumber.Kind).
const (
	KindRatio      = "ratio"       // the share of Power added to damage, healing or a shield
	KindHasteRatio = "haste ratio" // how much Haste shortens the cooldown
	KindTime       = "time"        // seconds
	KindDistance   = "distance"    // metres: a radius, a range, a height
	KindSpeed      = "speed"       // metres a second
	KindDamage     = "damage"      // points of damage
	KindOther      = "other"       // healing, a shield, an attribute's amount, a factor, an angle, ...
)

// Why a number can't be changed (AbilityNumber.Refused).
const (
	RefusedZero      = "zero"      // classic has it at 0
	RefusedCount     = "count"     // it counts things, or the engine keeps it as a whole number
	RefusedSwitch    = "switch"    // it is compared for equality, or is a mode
	RefusedRewritten = "rewritten" // the scripts set it again in a match
	RefusedTooltip   = "tooltip"   // only a tooltip was found to use it
	RefusedUnread    = "unread"    // no use of it was found
	RefusedUndecided = "undecided" // what it does couldn't be shown
)

// AbilityNumber is one single number of a script the shapers reach: classic's value and either its range (Min to Max)
// or why it can't be changed.
type AbilityNumber struct {
	Script string  `json:"script"`
	Name   string  `json:"name"`
	Value  float64 `json:"value"` // classic's, in the decimals its float32 needs (0.65)

	Kind string  `json:"kind,omitempty"` // a Kind* constant; absent when it can't be changed
	Min  float64 `json:"min,omitempty"`  // the range, both ends allowed (Min is the lower one, for a negative number too);
	Max  float64 `json:"max,omitempty"`  // 0, 0 when it can't be changed

	Refused string `json:"refused,omitempty"` // a Refused* constant; "" when it can be changed
	Reason  string `json:"reason,omitempty"`  // why it can't, in words for a mod's maker

	Does    []string `json:"does,omitempty"` // what the game does with it ("a projectile's speed"), from its uses
	Readers []string `json:"readers"`        // the scripts that read it
	Shapers []string `json:"shapers"`        // the shapers that reach the script
}

// Allows tells whether v is in the number's range, compared as the float32 the scripts hold.
func (n AbilityNumber) Allows(v float64) bool {
	return n.Changeable() && float32(v) >= float32(n.Min) && float32(v) <= float32(n.Max)
}

// Changeable tells whether a mod may change the number.
func (n AbilityNumber) Changeable() bool { return n.Refused == "" }

// AbilityNumbers are the single numbers of every script the shapers reach, by script and name.
func (g *GameScripts) AbilityNumbers() []AbilityNumber {
	var out []AbilityNumber
	for _, n := range g.names {
		if !g.scope[n] {
			continue
		}
		xs := append([]SingleNumber(nil), g.scripts[n].singles...)
		sort.Slice(xs, func(i, j int) bool { return xs[i].Field < xs[j].Field })
		for _, x := range xs {
			out = append(out, g.judgeNumber(g.scripts[n], x))
		}
	}
	return out
}

// AbilityNumber is the single number name of script (in any case); ok is false when no script the shapers reach holds it.
func (g *GameScripts) AbilityNumber(script, name string) (n AbilityNumber, ok bool) {
	s := g.lower[strings.ToLower(script)]
	if s == "" || !g.scope[s] {
		return n, false
	}
	for _, x := range g.scripts[s].singles {
		if x.Field == name {
			return g.judgeNumber(g.scripts[s], x), true
		}
	}
	return n, false
}

// numberUse is what an API argument is: its kind and, in words, what a number passed there does.
type numberUse struct{ kind, what string }

// amountUses are the API arguments that take an amount, each read in the scripts and libraries that declare or call the
// function (Lua/ProjectileUtils.lua, AreaEffectUtils.lua, ConeUtils.lua, ChargeUtils.lua, MeleeUtils.lua, DoTUtils.lua,
// FogOfWarUtils.lua, TrapUtils.lua, TriggerVolumeUtils.lua).
var amountUses = map[string]numberUse{}

func init() {
	add := func(kind, what string, uses ...string) {
		for _, u := range uses {
			fn, args, _ := strings.Cut(u, " ")
			for _, a := range strings.Split(args, ",") {
				amountUses[fn+" argument "+a] = numberUse{kind, what}
			}
		}
	}
	add(KindTime, "a wait in the ability", "nThread.WaitForXSeconds 1", "nThread.WaitUntilTime 1")
	add(KindTime, "a modifier's duration", "nModifier.SetRemainingDuration 2", "nModifier.SetDuration 2")
	add(KindTime, "a cooldown", "nAbility.SetCooldownRemaining 2", "nAbility.AdjustCooldownTime 3",
		"nAbility.ResetAbilityTimer 3")
	add(KindTime, "the cast bar's length", "nAbility.ShowCastBar 2")
	add(KindTime, "the time between two ticks", "nAreaEffectUtils.DealDamageOverTimeInArea 10", "nDoTUtils.ApplyDoT 3",
		"nAuraUtils.ApplyAuraInArea 7")
	add(KindTime, "a projectile's flight time", "nProjectile.SpawnLobbedProjectile 9", "nProjectile.SpawnLerpProjectile 13")
	add(KindTime, "a jump's or a knock-up's time", "nLocomotion.KnockUp 2", "nLocomotion.JumpToPoint 3",
		"nLocomotion.JumpToTargetObject 5")
	add(KindTime, "how long the area is seen", "nFogOfWar.CreateVisionObjectWithDuration 4")
	add(KindTime, "a trap's lifetime", "nTrapUtils.SpawnTrap 10")

	add(KindDamage, "damage", "nGameObject.TakeDamage 3", "nMelee.HitTarget 5", "nAreaEffectUtils.DamageEnemiesInArea 6",
		"nAreaEffectUtils.DealDamageOverTimeInArea 11", "nConeUtils.DamageEnemiesInCone 10", "nDoTUtils.ApplyDoT 4")
	add(KindDamage, "a projectile's damage", "nProjectile.SpawnHomingProjectile 16", "nProjectile.SpawnProjectile 16",
		"nProjectile.SpawnDropProjectile 16", "nProjectile.SpawnConeOfProjectiles 16", "nProjectile.SpawnLobbedProjectile 16",
		"nProjectile.SpawnLerpProjectile 17")
	add(KindRatio, "damage's Power ratio", "nGameObject.TakeDamage 4", "nMelee.HitTarget 6",
		"nAreaEffectUtils.DamageEnemiesInArea 7", "nAreaEffectUtils.DealDamageOverTimeInArea 12",
		"nConeUtils.DamageEnemiesInCone 11", "nDoTUtils.ApplyDoT 5")
	add(KindRatio, "a projectile's Power ratio", "nProjectile.SpawnHomingProjectile 17", "nProjectile.SpawnProjectile 17",
		"nProjectile.SpawnDropProjectile 17", "nProjectile.SpawnConeOfProjectiles 17", "nProjectile.SpawnLobbedProjectile 17",
		"nProjectile.SpawnLerpProjectile 18")
	add(KindRatio, "healing's Power ratio", "nGameObject.HealDamage 4")
	add(KindOther, "the damage a projectile loses with each target it passes", "nProjectile.SpawnHomingProjectile 18",
		"nProjectile.SpawnProjectile 18", "nProjectile.SpawnConeOfProjectiles 18", "nProjectile.SpawnLerpProjectile 19")
	add(KindOther, "healing", "nGameObject.HealDamage 3")
	add(KindOther, "a shield's amount", "nGameObject.InitializeShieldValue 2")
	add(KindOther, "the points of the shaper's resource", "nGameObject.SetResourcePoints 2",
		"nGameObject.AdjustResourcePoints 2")
	add(KindOther, "max health", "nAttribute.AddHealthModifierWithoutHealing 2")
	add(KindOther, "an attribute's amount", "nAttribute.UpdateAttributeModifier 3", "nAttribute.AttributeInterpolate 5")
	add(KindTime, "the time between two steps of an attribute's change", "nAttribute.AttributeInterpolate 6")

	add(KindDistance, "the radius of the area hit", "nAreaEffectUtils.DamageEnemiesInArea 5",
		"nAreaEffectUtils.ApplyModifierToObjectsInArea 5", "nAreaEffectUtils.DealDamageOverTimeInArea 6",
		"nConeUtils.DamageEnemiesInCone 3")
	add(KindDistance, "the radius it looks for targets in", "nObjectManager.GetObjectsInRadius 2",
		"nConeUtils.GetObjectsInCone 2", "nAuraUtils.ApplyAuraToNearbyUnits 3")
	add(KindDistance, "the radius of a trigger area", "nTriggerVolumeUtils.Create_Sphere 5",
		"nTriggerVolumeUtils.AttachToObject_Sphere 5", "nTrapUtils.SpawnTrap 5")
	add(KindDistance, "how far a projectile flies", "nProjectile.SpawnHomingProjectile 8", "nProjectile.SpawnProjectile 8",
		"nProjectile.SpawnConeOfProjectiles 8", "nProjectile.SpawnLerpProjectile 8")
	add(KindDistance, "a projectile's height", "nProjectile.SpawnLobbedProjectile 8")
	add(KindDistance, "how far it can be aimed", "nAbility.ValidateRange 1")
	add(KindDistance, "how far a charge or a knock-back goes", "nCharge.ChargeInDirection 5",
		"nLocomotion.JumpInDirection 3,9")
	// nLocomotion_SlideToTargetObject (0x00932A10) starts nothing when the target is farther from the aimed spot
	add(KindDistance, "how far the target may have moved for the charge to go", "nCharge.ChargeToObject 8")
	add(KindDistance, "a jump's or a knock-up's height", "nLocomotion.JumpInDirection 7,8", "nLocomotion.KnockUp 3",
		"nLocomotion.JumpToPoint 6")
	add(KindDistance, "the radius seen", "nFogOfWar.CreateVisionObjectWithLocomotion 1", "nFogOfWar.CreateVisionObject 1",
		"nFogOfWar.CreateVisionObjectWithDuration 3", "nFogOfWar.CreateTerrainTransparentVisionObject 1",
		"nFogOfWar.CreateVisionProxyObject 4")

	add(KindSpeed, "a projectile's speed", "nProjectile.SpawnHomingProjectile 13", "nProjectile.SpawnProjectile 13",
		"nProjectile.SpawnDropProjectile 13", "nProjectile.SpawnConeOfProjectiles 13")
	add(KindSpeed, "a charge's speed", "nCharge.ChargeInDirection 6", "nCharge.ChargeToPosition 5",
		"nCharge.ChargeToObject 5", "nLocomotion.SlideToTargetObject 4", "nLocomotion.JumpInDirection 4")
	add(KindOther, "a projectile's acceleration", "nProjectile.SpawnHomingProjectile 14", "nProjectile.SpawnProjectile 14")
	add(KindOther, "how fast a projectile turns", "nProjectile.SpawnHomingProjectile 25")
	add(KindOther, "a cone's angle", "nConeUtils.GetObjectsInCone 4", "nConeUtils.DamageEnemiesInCone 5")
}

// countUses are the API arguments that count.
var countUses = map[string]bool{"nProjectile.SpawnHomingProjectile argument 19": true,
	"nProjectile.SpawnProjectile argument 19": true, "nProjectile.SpawnLerpProjectile argument 20": true,
	"nProjectile.SpawnConeOfProjectiles argument 19": true, "nAreaEffectUtils.DealDamageOverTimeInArea argument 9": true,
	"nModifier.StackModifier argument 2": true, "nModifier.SetStackCount argument 2": true,
	"nAttribute.AttributeInterpolate argument 7": true, "nPetUtils.GetSpawnPositionOffsetFromParent argument 2": true}

// numberAttributes are the attributes of the shapers' single numbers whose amount is one (beside
// continuousAttributes).
var numberAttributes = map[string]bool{
	"nAttributeType.Haste": true, "nAttributeType.LifeDrain": true, "nAttributeType.BasicRangeScale": true,
	"nAttributeType.ResourcePointPercentRegen": true, "nAttributeType.SlowEffectivenessReduction": true,
	"nAttributeType.MagicResistReductionFlatDecrease": true, "nAttributeType.ArmorReductionFlatDecrease": true,
	"nAttributeType.MovementSpeedCap": true,
}

// engineNumber is a field of a script's table that the engine reads by its name when the script registers
// (FUN_01104ea0 lists cStaticAbility's fields with their types and offsets; the names are compared without case).
type engineNumber struct {
	kind, what   string // an amount ("" kind: not one)
	castOnly     bool   // the engine's readers found are a cast's (an ability's script, not a modifier's)
	modifierOnly bool   // they are a modifier's
	refused      string // else why not
	reason       string
}

// engineNumbers are those of them that build 854's scripts set to a single number. A number fills every rank's slot
// (SporeLabsLua_ReadStaticArrays).
var engineNumbers = map[string]engineNumber{
	"hastecoefficient":            {kind: KindHasteRatio, what: "how much Haste shortens the cooldown", castOnly: true},
	"timetorelease":               {kind: KindTime, what: "how long the cast holds the shaper", castOnly: true},
	"reactivationtimetorelease":   {kind: KindTime, what: "how long the second cast holds the shaper", castOnly: true},
	"basicattackdelay":            {kind: KindTime, what: "how long after the cast the next basic attack waits", castOnly: true},
	"upkeepresourcepointtickrate": {kind: KindTime, what: "the time between two payments of the upkeep", castOnly: true},
	"duration":                    {kind: KindTime, what: "the modifier's duration", modifierOnly: true},
	"range":                       {kind: KindDistance, what: "the ability's range", castOnly: true},
	"radius":                      {kind: KindDistance, what: "the circle drawn while aiming", castOnly: true},
	"maxstackcount":               {refused: RefusedCount, reason: "the engine keeps it as a whole number, the most stacks"},
	"maxactivationcount":          {refused: RefusedCount, reason: "the engine keeps it as a whole number, the most casts in a row"},
	"descriptors":                 {refused: RefusedSwitch, reason: "it is a set of flags (magical, physical, a projectile, ...)"},
}

// readNumber is a number settled by reading its scripts.
type readNumber struct {
	kind, what string
	refused    string
	reason     string
}

// countsThings is the entry of the numbers whose scripts count with them.
var countsThings = readNumber{refused: RefusedCount, reason: "it counts things (shots, ticks, stacks, targets), so it is no amount"}

// readNumbers settles single numbers by hand, by "script.name": what the scripts do with each was read in build 854's
// scripts (TestReadNumbers: each is one of the game's).
var readNumbers = map[string]readNumber{
	"ability_Alpha_E_HealWolf.projectileSpeed":                   {kind: KindSpeed, what: "the speed of the second projectile, the way back"},
	"ability_Alpha_Q_SoulTear.projectileSpeed":                   {kind: KindSpeed, what: "the speed of the orb that flies back to the shaper"},
	"ability_BloodMage_Q_Atonement.healShots":                    countsThings,
	"ability_BloodMage_Q_Atonement.minionHealShots":              countsThings,
	"ability_BloodMage_Q_Atonement.projectileSpeed":              {kind: KindSpeed, what: "the shot's speed and that of the healing orbs it sets free"},
	"ability_BloodMage_R_ForceChoke.totalTicks":                  countsThings,
	"ability_Creature_Basic.lateralOffset":                       {kind: KindDistance, what: "how far to the side the shots start"},
	"ability_Creature_Basic.ultAngle":                            {kind: KindOther, what: "a cone's angle"},
	"ability_Creature_R_Shrapnel.splashRatio":                    {kind: KindOther, what: "the share of the damage the splash deals"},
	"ability_Dancer_E_Ranged_Spear.totalDamageIncrease":          {kind: KindOther, what: "what the full distance adds to the damage"},
	"ability_Dancer_Q_SiegeBlast.rangeDifference":                {kind: KindOther, what: "how much farther or nearer the empowered shot reaches"},
	"ability_Desecrator_Q_Graves.firstGraveRadius":               {kind: KindDistance, what: "how close to the first grave a target takes its damage"},
	"ability_Desecrator_Q_Graves.firstGraveSpacing":              {kind: KindDistance, what: "how far away the first grave lies"},
	"ability_Desecrator_Q_Graves.graveSpacing":                   {kind: KindDistance, what: "the distance between two graves"},
	"ability_Desecrator_Q_Graves.leftRightOffset":                {kind: KindDistance, what: "how far to the side the graves lie"},
	"ability_Destroyer_E_StunCone.bonusRangeFactor":              {kind: KindOther, what: "what a full charge adds to the range, as a share of it"},
	"ability_Destroyer_Q_Flare.bonusRadius":                      {kind: KindDistance, what: "what a full charge adds to the radius"},
	"ability_Druid_Q_Hookshot.treeChargeOffsetFactor":            {kind: KindDistance, what: "how far before the tree the charge ends"},
	"ability_Dreamer_R_Dreamzone.reactivationWindow":             {kind: KindTime, what: "how long the next cast stays open"},
	"ability_Enforcer_R_Hookshot.maxValueAtThisPercent":          {kind: KindOther, what: "the share of health at which the damage is highest"},
	"ability_Enforcer_R_Hookshot.reactivationWindow":             {kind: KindTime, what: "how long the next cast stays open"},
	"ability_Golem_R_Barrage.maxStacks":                          countsThings,
	"ability_Golem_W_Ranged_Sentinel.forwardOffset":              {kind: KindDistance, what: "how far in front the sentinel stands"},
	"ability_Golem_W_Ranged_Sentinel.totalTicks":                 countsThings,
	"ability_Guardian_E_ChainLightning.chainMax":                 countsThings,
	"ability_HighHuntress_Basic.maxRefreshes":                    countsThings,
	"ability_HighHuntress_Q_DoubleBlade.numTargetsToHit":         countsThings,
	"ability_HighHuntress_R_GiantBoomerang.speed":                {kind: KindSpeed, what: "the blade's speed, out and back"},
	"ability_HuTank_W_BeetleStorm.bonusTicksOnBasic":             countsThings,
	"ability_HuTank_W_BeetleStorm.maximumTicks":                  countsThings,
	"ability_HuTank_W_BeetleStorm.minTicks":                      countsThings,
	"ability_HuTank_W_BeetleStorm.projectileSpeed":               {kind: KindSpeed, what: "the speed of the projectile that flies back to the shaper"},
	"ability_KingOfMasks_E_Lob.fearActiveTime":                   {kind: KindTime, what: "how long after the first mine the next ones still fear"},
	"ability_KingOfMasks_E_Lob.numMines":                         countsThings,
	"ability_KingOfMasks_E_Lob.secondaryLobDistance":             {kind: KindDistance, what: "how far around the target the mines land"},
	"ability_MerchantPrincess_E_Spin.numProjectiles":             countsThings,
	"ability_MerchantPrincess_Q_Return.projectileSpeed":          {kind: KindSpeed, what: "the speed at which the projectile starts its way back"},
	"ability_MerchantPrincess_R_Barrage.numShots":                countsThings,
	"ability_Outlaw_E_FlaskShot.coneRadius":                      {kind: KindDistance, what: "the cone's length"},
	"ability_Penitent_Q_ChakraStrike.numProjectiles":             countsThings,
	"ability_Penitent_R_Absolution.baseSlowValue":                {kind: KindOther, what: "how much weaker the slow gets with the distance"},
	"ability_Penitent_R_Absolution.maxSlow":                      {kind: KindOther, what: "the strongest slow"},
	"ability_Penitent_R_Absolution.stunRadius":                   {kind: KindDistance, what: "the radius of the area hit and stunned"},
	"ability_Planeswalker_Q_MultiWisp.baseShots":                 countsThings,
	"ability_Planeswalker_R_SpiritBeam.numShots":                 countsThings,
	"ability_Raider_E_StackStunner.baseStun":                     {kind: KindTime, what: "the stun's length"},
	"ability_Raider_E_StackStunner.stunPerStack":                 {kind: KindTime, what: "what a stack adds to the stun"},
	"ability_Raider_R_HyperHook.firstBounceDistance":             {kind: KindDistance, what: "how far away the first bounce lands"},
	"ability_Raider_R_HyperHook.returnSpeed":                     {kind: KindSpeed, what: "the speed of the hook on its way back"},
	"ability_Raider_R_HyperHook.secondBounceDistance":            {kind: KindDistance, what: "how far away the second bounce lands"},
	"ability_Savage_Basic.secondShotCooldown":                    {kind: KindTime, what: "the shortest time between two basic attacks"},
	"ability_Savage_Basic.secondShotDamageMultiplier":            {kind: KindOther, what: "the second shot's share of the damage"},
	"ability_Savage_E_AimedShot.maxValueAtThisPercent":           {kind: KindOther, what: "the share of health at which the damage is highest"},
	"ability_Savage_R_StunArrow.maxFearDuration":                 {kind: KindTime, what: "the longest fear"},
	"ability_Savage_R_StunArrow.minFearDistance":                 {kind: KindDistance, what: "the distance from which the fear gets longer"},
	"ability_Savage_R_StunArrow.minFearDuration":                 {kind: KindTime, what: "the shortest fear"},
	"ability_Savage_R_StunArrow.triggerVolumeWidth":              {kind: KindDistance, what: "the width of a trigger area"},
	"ability_ShadowAssassin_Q_Volley.projectileSpeed":            {kind: KindSpeed, what: "the speed at which the projectiles start their way back"},
	"ability_SkyCaptain_R_AnchorDrag.triggerVolumeWidth":         {kind: KindDistance, what: "the width of a trigger area"},
	"ability_SkyCaptain_R_AnchorDrag.visionProxyObjectInterval":  countsThings,
	"ability_Sloth_E_DelayedAoE.timeToHit":                       {kind: KindTime, what: "a wait in the ability"},
	"ability_Sloth_E_DelayedAoE.timeToHitCoefficient":            {kind: KindOther, what: "how much Power shortens the wait"},
	"ability_Sloth_Q_PonderousSwing.timeCoefficient":             {kind: KindOther, what: "how much Power shortens the wait"},
	"ability_Sloth_Q_PonderousSwing.timeToCharge":                {kind: KindTime, what: "a wait in the ability"},
	"ability_Sloth_R_Bell.distanceToMaxTime":                     {kind: KindDistance, what: "the distance at which the bell's fall takes longest"},
	"ability_Sloth_R_Bell.maximumAdditionalTime":                 {kind: KindTime, what: "what the distance adds to the bell's fall"},
	"ability_Sloth_R_Bell.minimumBellDropTime":                   {kind: KindTime, what: "the shortest time the bell falls"},
	"ability_SnowQueen_W_Forcefield.iceShardGenerationRate":      {kind: KindTime, what: "the time until the next charge"},
	"ability_Warden_R_Execute.maxValueAtThisPercent":             {kind: KindOther, what: "the share of health at which the healing is highest"},
	"ability_WeaponMaster_R_UnlimitedBladeWorks.totalSwords":     countsThings,
	"ability_Weaver_E_KnifeShotgun.secondHitMultiplier":          {kind: KindOther, what: "the further knives' share of the damage"},
	"ability_Weaver_E_KnifeShotgun.totalKnives":                  countsThings,
	"ability_Weaver_W_KnifeTactics.maxValueAtThisPercent":        {kind: KindOther, what: "the share of health at which the damage is highest"},
	"modifier_Alpha_Q_Shield.damageCoefficient":                  {kind: KindRatio, what: "a shield's Power ratio"},
	"modifier_BloodMage_E_Shield.shieldCoefficient":              {kind: KindOther, what: "the share of bonus health added to the shield"},
	"modifier_BloodMage_R_StunHeal.totalTicks":                   countsThings,
	"modifier_BloodMage_W_FriendlyHealthChecker.healthThreshold": {kind: KindOther, what: "the share of health below which an ally counts as hurt"},
	"modifier_BloodMage_W_LowHealthMarker.healthThreshold":       {kind: KindOther, what: "the share of health above which the mark ends"},
	"modifier_BloodMage_W_OrbGenerator.hasteCoefficient": {refused: RefusedUndecided,
		reason: "it couldn't be shown that the game uses it for a modifier: the script works its cooldown out without it"},
	"modifier_DeepOne_Q_KnifeGenerator.hasteCoefficient": {refused: RefusedUndecided,
		reason: "it couldn't be shown that the game uses it for a modifier: the script works its cooldown out without it"},
	"modifier_Destroyer_R_ExterminationOfMankindHomingBlastAttack.shotsToFire": countsThings,
	"modifier_Destroyer_R_ExterminationOfMankindHomingBlastAttack.splashRatio": {kind: KindOther, what: "the share of the damage the splash deals"},
	"modifier_Doll_W_DamageHandler.damageTransferPercentage":                   {kind: KindOther, what: "the share of the damage passed on"},
	"modifier_Doll_W_GhostHandler.framesPerAnimE":                              countsThings,
	"modifier_Doll_W_GhostHandler.framesPerAnimKeyLock":                        countsThings,
	"modifier_Doll_W_GhostHandler.framesPerAnimQ":                              countsThings,
	"modifier_Doll_W_GhostHandler.framesPerAnimQCheer":                         countsThings,
	"modifier_Doll_W_GhostHandler.framesPerAnimQEgging":                        countsThings,
	"modifier_Doll_W_GhostHandler.framesPerAnimR":                              countsThings,
	"modifier_Doll_W_GhostHandler.targetDiedLoops":                             countsThings,
	"modifier_Doll_W_Shield.initialShieldValue":                                {kind: KindOther, what: "the share of the full shield it starts with"},
	"modifier_Doll_W_Shield.shieldCoefficient":                                 {kind: KindRatio, what: "a shield's Power ratio"},
	"modifier_Doll_W_Shield.tickingShieldValue":                                {kind: KindOther, what: "the share of the full shield a tick adds"},
	"modifier_Dreamer_W_Shield.shieldCoefficient":                              {kind: KindRatio, what: "a shield's Power ratio"},
	"modifier_Druid_P_Handler.projectileSpeed":                                 {kind: KindSpeed, what: "the speed of the seed that flies to the shaper"},
	"modifier_Enforcer_Passive.armorVimRatio": {refused: RefusedSwitch,
		reason: "it only weighs which attribute is the shaper's highest, and both of the passive's scripts must have the same"},
	"modifier_Enforcer_Passive.hasteVimRatio": {refused: RefusedSwitch,
		reason: "it only weighs which attribute is the shaper's highest, and both of the passive's scripts must have the same"},
	"modifier_Enforcer_Passive.healthThreshold": {kind: KindOther, what: "the share of health below which the passive answers"},
	"modifier_Enforcer_Passive.healthVimRatio": {refused: RefusedSwitch,
		reason: "it only weighs which attribute is the shaper's highest, and both of the passive's scripts must have the same"},
	"modifier_Enforcer_Passive.lifedrainVimRatio": {refused: RefusedSwitch,
		reason: "it only weighs which attribute is the shaper's highest, and both of the passive's scripts must have the same"},
	"modifier_Enforcer_Passive.mrVimRatio": {refused: RefusedSwitch,
		reason: "it only weighs which attribute is the shaper's highest, and both of the passive's scripts must have the same"},
	"modifier_Enforcer_Passive.powerVimRatio": {refused: RefusedSwitch,
		reason: "it only weighs which attribute is the shaper's highest, and both of the passive's scripts must have the same"},
	"modifier_Enforcer_Passive_Buff.armorVimRatio": {refused: RefusedSwitch,
		reason: "it only weighs which attribute is the shaper's highest, and both of the passive's scripts must have the same"},
	"modifier_Enforcer_Passive_Buff.hasteVimRatio": {refused: RefusedSwitch,
		reason: "it only weighs which attribute is the shaper's highest, and both of the passive's scripts must have the same"},
	"modifier_Enforcer_Passive_Buff.healthVimRatio": {refused: RefusedSwitch,
		reason: "it only weighs which attribute is the shaper's highest, and both of the passive's scripts must have the same"},
	"modifier_Enforcer_Passive_Buff.lifedrainVimRatio": {refused: RefusedSwitch,
		reason: "it only weighs which attribute is the shaper's highest, and both of the passive's scripts must have the same"},
	"modifier_Enforcer_Passive_Buff.mrVimRatio": {refused: RefusedSwitch,
		reason: "it only weighs which attribute is the shaper's highest, and both of the passive's scripts must have the same"},
	"modifier_Enforcer_Passive_Buff.powerVimRatio": {refused: RefusedSwitch,
		reason: "it only weighs which attribute is the shaper's highest, and both of the passive's scripts must have the same"},
	"modifier_Enforcer_Passive_Buff.statBonus": {kind: KindOther, what: "the share of the highest attribute that is added"},
	"modifier_Enforcer_W_Dot.tickDuration": {refused: RefusedSwitch,
		reason: "the game asks whether a tenth of a second is exactly a tick of it, so another number could stop the ticks"},
	"modifier_Enforcer_W_Dot.totalAbilityTicks": countsThings,
	"modifier_Enforcer_W_Dot.totalDuration": {refused: RefusedCount,
		reason: "only the number of ticks the damage is split into comes from it: how long it lasts is a count of its own (totalAbilityTicks)"},
	"modifier_Enforcer_W_Shield.maxTargets":                  countsThings,
	"modifier_Enforcer_W_Shield.maxTicks":                    countsThings,
	"modifier_Enforcer_W_Shield.nonShaperMultiplier":         {kind: KindOther, what: "the share of the shield a hit on others than shapers gives"},
	"modifier_Enforcer_W_Shield.shieldCoefficient":           {kind: KindRatio, what: "a shield's Power ratio"},
	"modifier_HuTank_Passive.reflectBonus":                   {kind: KindOther, what: "how much more than the blocked damage is dealt back"},
	"modifier_KingOfMasks_Q_MinionHandler.damageCoefficient": {kind: KindRatio, what: "damage's Power ratio"},
	"modifier_KingOfMasks_Q_MinionHandler.damageReduction": {refused: RefusedUndecided,
		reason: "only the choice of the targets was found to use it, not the damage dealt"},
	"modifier_LoreMaster_Q_DamageLink.fiveTargetDrop":        {kind: KindOther, what: "the share of the damage each of five targets takes"},
	"modifier_LoreMaster_Q_DamageLink.fourTargetDrop":        {kind: KindOther, what: "the share of the damage each of four targets takes"},
	"modifier_LoreMaster_Q_DamageLink.threeTargetDrop":       {kind: KindOther, what: "the share of the damage each of three targets takes"},
	"modifier_LoreMaster_Q_DamageLink.twoTargetDrop":         {kind: KindOther, what: "the share of the damage each of two targets takes"},
	"modifier_LoreMaster_R_VisionHandler.numVisionObjects":   countsThings,
	"modifier_LoreMaster_R_VisionHandler.objectSpacing":      {kind: KindDistance, what: "the distance between two seen spots"},
	"modifier_Paladin_E_MagicShield.shieldCoefficient":       {kind: KindRatio, what: "a shield's Power ratio, and with it the healing the shield turns into"},
	"modifier_Planeswalker_R_MRTear.projectileSpeed":         {kind: KindSpeed, what: "the speed of the projectile that flies back to the shaper"},
	"modifier_Raider_W_DynamicSlow.radius":                   {kind: KindDistance, what: "the distance from the middle at which the added slow is gone"},
	"modifier_Savage_W_Teleport_GhostHandler.maxGhosts":      countsThings,
	"modifier_Savage_W_Teleport_Marker.radius":               {kind: KindDistance, what: "the radius of the area around the marked target"},
	"modifier_Sculptor_W_Shield.shieldCoefficient":           {kind: KindRatio, what: "a shield's Power ratio"},
	"modifier_SkyCaptain_W_RocketBike.maxTriggerDelays":      countsThings,
	"modifier_Sloth_E_EffectHandler.distanceFromSloth":       {kind: KindDistance, what: "how far away the effect starts, and with it how fast it closes in"},
	"modifier_Sloth_Passive.powerPerMovespeedDifference":     {kind: KindOther, what: "the amount of Power"},
	"modifier_Sloth_Q_EffectHandler.distanceFromSloth":       {kind: KindDistance, what: "how far away the effect starts, and with it how fast it closes in"},
	"modifier_Sloth_R_EffectWarmupHandler.distanceFromSloth": {kind: KindDistance, what: "how far away the effect starts, and with it how fast it closes in"},
	"modifier_SnowQueen_Passive.resourceRegenDelay":          {kind: KindTime, what: "the time until the next charge"},
	"modifier_SnowQueen_W_Feedback.forcefieldRadius": {refused: RefusedUndecided,
		reason: "it was found to place the spot aimed at on the forcefield's edge, not to size the forcefield"},
	"modifier_SnowQueen_W_Handler.knockupDurationPerMeter": {kind: KindTime, what: "what a metre adds to a knock-up's time"},
	"modifier_StatusEffect_Fear.maxFleeDist":               {kind: KindDistance, what: "the longest step of a frightened unit"},
	"modifier_StatusEffect_Fear.minFleeDist":               {kind: KindDistance, what: "the shortest step of a frightened unit"},
	"modifier_WarlockKnight_Passive_DoT.npcMultiplier":     {kind: KindOther, what: "the share of the damage others than shapers take"},
	"modifier_WarlockKnight_Passive_DoT.tickPercent":       {kind: KindOther, what: "the share of max health a tick deals"},
	"modifier_Weaver_R_Pin.pinRadius":                      {kind: KindDistance, what: "how far the pinned target can move"},
}

// sortedUses are a number's uses by what they show.
type sortedUses struct {
	kinds, does map[string]bool // of its uses as an amount: the kinds, and what they do
	factors     []string        // what it is multiplied by

	counts, switches, others []string // the uses that are no plain amount: it counts, is asked for exactly, unknown ones
}

func sortUses(uses []string) sortedUses {
	s := sortedUses{kinds: map[string]bool{}, does: map[string]bool{}}
	for _, u := range uses {
		au, ok := amountUses[u]
		_, attribute, isAttr := strings.Cut(u, " (")
		attribute = strings.TrimSuffix(attribute, ")")
		against, isAgainst := strings.CutPrefix(u, usePrefixAgainst)
		switch {
		case ok:
			s.kinds[au.kind], s.does[au.what] = true, true
		case isAttr && (continuousAttributes[attribute] || numberAttributes[attribute]):
			s.kinds[KindOther], s.does["the amount of "+strings.TrimPrefix(attribute, "nAttributeType.")] = true, true
		case u == useTooltip, u == useCompared, neutralUses[u], u == useReturned: // a return is judged by its handler's use
		case strings.HasPrefix(u, usePrefixTimes):
			s.factors = append(s.factors, strings.TrimPrefix(u, usePrefixTimes))
		case isAgainst && comparedAmounts[against].kind != "":
			au := comparedAmounts[against]
			s.kinds[au.kind], s.does[au.what] = true, true
		case isAgainst && comparedNeutral[against]:
		case isAgainst && comparedCounts[against]:
			s.counts = append(s.counts, u)
		case strings.HasPrefix(u, usePrefixReturns) && returnedAmounts[strings.TrimPrefix(u, usePrefixReturns)].kind != "":
			au := returnedAmounts[strings.TrimPrefix(u, usePrefixReturns)]
			s.kinds[au.kind], s.does[au.what] = true, true
		case u == useLoop, countUses[u]:
			s.counts = append(s.counts, u)
		case u == useEqual:
			s.switches = append(s.switches, u)
		default:
			s.others = append(s.others, u)
		}
	}
	return s
}

// judgeNumber is what a mod may do with x, a single number of sc.
func (g *GameScripts) judgeNumber(sc *script, x SingleNumber) AbilityNumber {
	tk := tableKey{sc.name, x.Field}
	n := AbilityNumber{Script: sc.name, Name: x.Field, Value: shortNumber(x.Value), Readers: keys(g.singleReads[tk]),
		Shapers: g.shapers[sc.name]}
	refuse := func(why, reason string) AbilityNumber {
		n.Refused, n.Reason, n.Kind = why, reason, ""
		return n
	}
	uses := keys(g.uses[tk])
	engine, isEngine := engineNumbers[strings.ToLower(x.Field)]
	if ability := strings.HasPrefix(sc.name, "ability_"); engine.castOnly && !ability || engine.modifierOnly && ability {
		isEngine = false
	}
	read, isRead := readNumbers[sc.name+"."+x.Field]
	by := sortUses(uses)
	kinds, does := by.kinds, by.does
	if isEngine && engine.kind != "" {
		kinds[engine.kind], does[engine.what] = true, true
	}
	n.Does = keys(does)
	switch {
	case x.Value == 0:
		return refuse(RefusedZero, "the game has it at 0, and a new number is a quarter to four times the game's")
	case len(g.rewritten[tk]) > 0:
		return refuse(RefusedRewritten, "the game sets it again during a match, so another number wouldn't last")
	case isRead && read.refused != "":
		n.Does = nil
		return refuse(read.refused, read.reason)
	case isRead:
		n.Kind, n.Does = read.kind, []string{read.what}
	case isEngine && engine.refused != "":
		return refuse(engine.refused, engine.reason)
	case len(by.counts) > 0:
		return refuse(RefusedCount, "it counts things ("+strings.Join(by.counts, ", ")+"), so it is no amount")
	case len(by.switches) > 0:
		return refuse(RefusedSwitch, "the game asks whether it is exactly this number, so another one would switch "+
			"something off")
	case len(uses) == 0 && len(n.Readers) == 0 && !isEngine:
		return refuse(RefusedUnread, "no use of it was found in the game, so changing it would probably do nothing")
	case !isEngine && len(kinds) == 0 && len(by.others) == 0 && g.uses[tk][useTooltip] && !g.uses[tk][useCompared]:
		return refuse(RefusedTooltip, "only a tooltip was found to use it: the text would change and the ability wouldn't")
	case len(by.others) > 0:
		return refuse(RefusedUndecided, "it couldn't be shown what the game does with it ("+strings.Join(by.others, ", ")+")")
	case len(kinds) == 0 && len(uses) == 0:
		return refuse(RefusedUnread, "a script reads it, but no use of it was found, so changing it would probably do "+
			"nothing")
	case len(kinds) == 0:
		return refuse(RefusedUndecided, "it couldn't be shown what the game does with it (only "+
			strings.Join(uses, ", ")+")")
	default:
		n.Kind = kindOf(kinds, by.factors)
	}
	a, b := shortNumber(x.Value)/RangeFactor, shortNumber(x.Value)*RangeFactor
	n.Min, n.Max = math.Min(a, b), math.Max(a, b)
	return n
}

// returnedAmounts are the handlers whose result is an amount, with what it is.
var returnedAmounts = map[string]numberUse{
	"nAbilityFns.AbsorbDamage":          {KindOther, "a shield's amount"},
	"nAbilityFns.AbsorbDamageAvailable": {KindOther, "a shield's amount"},
	"nAbilityFns.GetDuration":           {KindTime, "a modifier's duration"},
	"nAbilityFns.GetRange":              {KindDistance, "the ability's range"},
	"nAbilityFns.OnInterrupt":           {KindTime, "how long the next cast stays open"},
	"nAbilityFns.ModifyDamageOutgoing":  {KindOther, "a factor on the damage dealt"},
	"nAbilityFns.ModifyDamageIncoming":  {KindOther, "a factor on the damage taken"},
	"nAbilityFns.ModifyDamageFinal":     {KindOther, "a factor on the damage dealt"},
}

// comparedAmounts are the API functions whose result is an amount: a number compared with one is of its kind.
var comparedAmounts = map[string]numberUse{
	"nVector.distance":              {KindDistance, "a distance it checks"},
	"nGameSimulator.GetGameTime":    {KindTime, "a time it checks"},
	"nThread.GetDurationElapsed":    {KindTime, "a time it checks"},
	"nAbility.GetCooldownRemaining": {KindTime, "a time it checks"},
	"nGameObject.GetResourcePoints": {KindOther, "how much of the shaper's resource it asks for"},
}

// comparedCounts are the functions whose result is a whole number of things: a number compared with one is a count.
var comparedCounts = map[string]bool{"nModifier.GetStackCount": true, "nUtil.GetGUIDArrayCount": true,
	"nTable.GetTableCount": true, "nBot.GetMinionAggroCount": true}

// comparedNeutral are those whose result is an amount that says nothing of the number's kind: damage or a shield, made
// of the number, against health or against what a shield holds.
var comparedNeutral = map[string]bool{"nGameObject.GetHitPoints": true, "nGameObject.InitializeShieldValue": true}

// neutralUses are the uses that show nothing about a number either way: a place (a distance ends in one, and so does
// a count that spreads things around a circle), and the bots' aim, which repeats the projectile's own speed.
var neutralUses = map[string]bool{"nEffect.CreateEffect argument 4": true, "nGameObject.SetPosition argument 2": true,
	"nProjectile.SpawnHomingProjectile argument 6": true, "nClient.IsValidTerrainTargetPosition argument 1": true,
	"nProjectile.SpawnLobbedProjectile argument 7": true,
	"nCharge.ChargeToPosition argument 4":          true, "nLocomotion.JumpToPoint argument 2": true,
	"nVector.distance argument 1": true, "nVector.direction argument 1": true, "nObjectManager.CreateObject argument 3": true,
	"nMathUtil.GetQuaternionFromFacingAndPosition argument 2": true, "nBot.GetSkillshotTarget argument 3": true}

// kindOf is the one kind of a number with these kinds of uses that is multiplied by these factors.
func kindOf(kinds map[string]bool, factors []string) string {
	power, other := false, false
	for _, f := range factors {
		if f == "nAttributeType.Power" {
			power = true
		} else {
			other = true
		}
	}
	ks := keys(kinds)
	switch {
	case power && !other && !kinds[KindTime] && !kinds[KindDistance] && !kinds[KindSpeed]:
		return KindRatio // damage, healing or a shield the script works out as Power x the number
	case len(ks) != 1:
		return KindOther
	case ks[0] == KindDamage && other && !(len(factors) == 1 && factors[0] == "the level"):
		return KindOther // a share of another attribute (max health, ...)
	}
	return ks[0]
}

// shortNumber is a chunk's float32 as the number its script was written with (0.65, not 0.6499999761581421).
func shortNumber(v float64) float64 {
	s, err := strconv.ParseFloat(strconv.FormatFloat(v, 'g', -1, 32), 64)
	if err != nil {
		return v
	}
	return s
}

// numberText writes a number as the report and the findings do.
func numberText(v float64) string { return strconv.FormatFloat(shortNumber(v), 'g', -1, 64) }

// ---------------------------------------------------------------- a mod's single numbers

// The rules only the build can check (the game's scripts decide); all are errors: the mod isn't built.
const (
	RuleNumberUnknown = "abilities.number-unknown" // no script of that name, none a shaper reaches, or no such number in it
	RuleNumberRange   = "abilities.number-range"   // outside a quarter to four times classic's
	RuleNumberRefused = "abilities.number-refused" // a number that can't be changed (AbilityNumber.Reason)
)

// NumberSet is one single number a mod sets: classic's and the mod's value.
type NumberSet struct {
	Script  string   `json:"script"`
	Name    string   `json:"name"`
	Old     float64  `json:"old"`
	New     float64  `json:"new"`
	Min     float64  `json:"min"`
	Max     float64  `json:"max"`
	Kind    string   `json:"kind"`
	Does    []string `json:"does"`
	Shapers []string `json:"shapers"`
}

// abilityNumbers checks abilities.numbers as far as it can be without the game's scripts.
func (c *checker) abilityNumbers(a *Abilities) {
	tables := map[string]int{}
	for i, e := range a.Exceptions {
		tables[strings.ToLower(e.Script)+"."+e.Table] = i
	}
	seen := map[string]int{}
	for i, n := range a.Numbers {
		p := fmt.Sprintf("abilities.numbers[%d]", i)
		switch {
		case !scriptRE.MatchString(n.Script) || len(n.Script) > MaxScriptLen:
			c.errorf(RuleNumberBad, p+".script", "script %q: an ability's or modifier's name (A-Z, a-z, 0-9, _, a letter "+
				"first, at most %d), not a file", n.Script, MaxScriptLen)
			continue
		case !fieldRE.MatchString(n.Name) || len(n.Name) > MaxScriptLen:
			c.errorf(RuleNumberBad, p+".name", "name %q: a number's name in the script (A-Z, a-z, 0-9, _)", n.Name)
			continue
		case n.Value == nil:
			c.errorf(RuleNumberBad, p+".value", "the value is missing")
		case *n.Value == 0:
			c.errorf(RuleNumberBad, p+".value", "0: a value is a quarter to %v times the game's, never 0", RangeFactor)
		}
		k := strings.ToLower(n.Script) + "." + n.Name
		if j, ok := seen[k]; ok {
			c.errorf(RuleNumberTwice, p, "%s.%s is set by abilities.numbers[%d] too", n.Script, n.Name, j)
		}
		if j, ok := tables[k]; ok {
			c.errorf(RuleNumberTable, p, "abilities.exceptions[%d] settles %s.%s as a table: a number for each rank goes there, "+
				"a number the script holds once here", j, n.Script, n.Name)
		}
		seen[k] = i
	}
}

// setNumbers settles the mod's single numbers: b.Numbers and the findings (errors), and by script the ones that differ
// from classic's.
func (g *GameScripts) setNumbers(ns []NumberChange, b *ScriptBuild) map[string][]NumberSet {
	out := map[string][]NumberSet{}
	for i, c := range ns {
		path := fmt.Sprintf("abilities.numbers[%d]", i)
		name := g.lower[strings.ToLower(c.Script)]
		n, ok := g.AbilityNumber(name, c.Name)
		switch {
		case name == "":
			b.Findings = append(b.Findings, Finding{RuleNumberUnknown, Error, path, "the game has no script " + c.Script})
		case g.tables[tableKey{name, c.Name}]:
			b.Findings = append(b.Findings, Finding{RuleNumberTable, Error, path,
				fmt.Sprintf("%s.%s is a table (a number for each rank): set it with "+
					"abilities.exceptions", name, c.Name)})
		case !g.scope[name]:
			b.Findings = append(b.Findings, Finding{RuleNumberUnknown, Error, path,
				fmt.Sprintf("no shaper reaches %s, so its numbers can't be set", name)})
		case !ok:
			b.Findings = append(b.Findings, Finding{RuleNumberUnknown, Error, path,
				fmt.Sprintf("%s has no single number %s", name, c.Name)})
		case !n.Changeable():
			b.Findings = append(b.Findings, Finding{RuleNumberRefused, Error, path,
				fmt.Sprintf("%s.%s (%s in the game) can't be changed: %s", name, c.Name, numberText(n.Value),
					n.Reason)})
		case c.Value == nil || !n.Allows(*c.Value):
			v := 0.0
			if c.Value != nil {
				v = *c.Value
			}
			b.Findings = append(b.Findings, Finding{RuleNumberRange, Error, path,
				fmt.Sprintf("%s.%s: %s is outside %s to %s (a quarter to four times the game's %s)", name, c.Name,
					numberText(v), numberText(n.Min), numberText(n.Max), numberText(n.Value))})
		default:
			x := NumberSet{Script: name, Name: c.Name, Old: n.Value, New: shortNumber(*c.Value), Min: n.Min, Max: n.Max,
				Kind: n.Kind, Does: n.Does, Shapers: n.Shapers}
			b.Numbers = append(b.Numbers, x)
			b.Totals.NumbersSet++
			if float32(x.New) != float32(x.Old) {
				out[name] = append(out[name], x)
			}
		}
	}
	sort.SliceStable(b.Numbers, func(i, j int) bool {
		x, y := b.Numbers[i], b.Numbers[j]
		return x.Script < y.Script || x.Script == y.Script && x.Name < y.Name
	})
	return out
}
