package exepatch

import (
	"bytes"
	"encoding/binary"
)

// Skins and wards owned by the inventory again (Options.NoOwnership leaves it out). Build 754 asked the inventory
// whether an account owns a shaper skin or a ward; 854's hotfix made everything but perks and gems owned, so the
// Collection showed no lock, no price and no buy button for them, and shaper select's skin page and ward carousel
// called every entry owned. Shapers stay always owned.
//
// The 11 inlined guards "a perk or a gem asks the inventory, else owned", each right after
// Collection_GetCollectionItemFromAsset (0x008784F0) with eax the item's collection type, become a bit test of the type
// in ownershipMask: mov edx, mask; bt edx, eax; then the guard's second jump with its displacement kept, jc where both
// of its jumps went to the inventory path (form A), jnc where the first fell into it and the second skipped it (form
// B). bt takes the bit index mod 32, so the unknown type -1 (bit 31) stays owned. edx is dead at every guard. Shaper
// select's skin page and ward carousel kept a dead test of "client data exists" where 754 asked the item count; it
// becomes a call to Collection_IsOwned (0x00878840, cdecl (asset, offer out or 0)) with the asset they already hold.
// All in place, no cave. The Shaper Gallery's details panel (ShaperDetails_Refresh 0x0050D750) stays as shipped: with
// it restored the gallery could buy a skin during shaper select that the match's skin list can't hold.
const (
	// ownershipMask: skins (1), perks (2), gems (3) and wards (5) follow the inventory; shapers (0), the loadout page
	// (4), announcers (6), avatars (7) and the rest are always owned. Bits 2 and 3 are 854's own.
	ownershipMask     = 0x2E
	collectionIsOwned = 0x00878840 // Collection_IsOwned
	ownershipSkins    = 0x0051E35B // ShaperSelect_RefreshSkins: the skin card's owned byte (+0x1FE8[i])
	ownershipWards    = 0x0051B680 // ShaperSelectUI_FillWardData: a ward's owned flag (canBuy = offer && !owned)
)

// ownershipGuards are the 11 guards: their address, shipped bytes, form and what they decide.
var ownershipGuards = []struct {
	va    uint32
	orig  string
	formA bool
	what  string
}{
	{0x0087886A, "83f802740a83f8037405", true, "Collection_IsOwned's guard"},
	{0x00878914, "83f802740583f8037530", false, "Collection_IsOnSale's guard"},
	{0x00878B4A, "83f802740983f8037404", true, "the Owned tag predicate's guard"},
	{0x00878BB1, "83f802741083f803740b", true, "the Unowned tag predicate's guard"},
	{0x00879457, "83f802740983f8037404", true, "the first sort's guard (left item)"},
	{0x008794B7, "83f802740983f8037404", true, "the first sort's guard (right item)"},
	{0x00879617, "83f802740983f8037404", true, "the second sort's guard (left item)"},
	{0x0087967A, "83f802740983f8037404", true, "the second sort's guard (right item)"},
	{0x0087A3D3, "83f802740583f803755c", false, "Collection_GetDescription's guard"},
	{0x0087B3EE, "83f802740583f8037530", false, "the search filter's first guard"},
	{0x0087B5AF, "83f802740583f8037538", false, "the search filter's second guard"},
}

var (
	// the skin page: mov ecx,[esp+0x80] (the metagame manager); mov [esp+0x48],eax (the offer); xor al,al;
	// cmp [ecx+0x24],ebx; je +2; mov al,1
	ownershipSkinsOrig = mustHex("8b8c2480000000" + "89442448" + "32c0" + "395924" + "7402" + "b001")
	// the ward carousel: mov edx,[esp+0x88] (the metagame manager); xor cl,cl; cmp [edx+0x24],ebx; je +2; mov cl,1
	ownershipWardsOrig = mustHex("8b94248800000032c9395a247402b101")
)

// patchSite is one place of a patch: its shipped and new bytes (the same length).
type patchSite struct {
	va        uint32
	orig, new []byte
	what      string
}

// callRel is E8 rel32 at va to target.
func callRel(va, target uint32) []byte {
	return binary.LittleEndian.AppendUint32([]byte{0xE8}, target-(va+5))
}

// ownershipSites are the patch's 13 places in Patch's order (patch_client.py's ownership_sites).
func ownershipSites() []patchSite {
	var out []patchSite
	for _, g := range ownershipGuards {
		orig := mustHex(g.orig)
		jump := byte(0x73) // jnc
		if g.formA {
			jump = 0x72 // jc
		}
		n := append(append(append([]byte{0xBA}, le32(ownershipMask)...), 0x0F, 0xA3, 0xC2), jump, orig[9])
		out = append(out, patchSite{g.va, orig, n, g.what})
	}
	// mov [esp+0x48],eax; push 0; push esi (the skin asset); call Collection_IsOwned; add esp,8; 5 nops: al = owned
	skins := append(mustHex("894424486a0056"), callRel(ownershipSkins+7, collectionIsOwned)...)
	skins = append(append(skins, 0x83, 0xC4, 0x08), bytes.Repeat([]byte{0x90}, 5)...)
	out = append(out, patchSite{ownershipSkins, ownershipSkinsOrig, skins, "shaper select's skin page (owned byte)"})
	// push eax (the offer); push 0; push edi (the ward asset); call Collection_IsOwned; add esp,8; mov cl,al; pop eax; nop
	wards := append(mustHex("506a0057"), callRel(ownershipWards+4, collectionIsOwned)...)
	wards = append(wards, 0x83, 0xC4, 0x08, 0x8A, 0xC8, 0x58, 0x90)
	out = append(out, patchSite{ownershipWards, ownershipWardsOrig, wards, "shaper select's ward carousel (owned)"})
	return out
}
