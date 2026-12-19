package exepatch

import "bytes"

// rankpips: the ability bar's rank pips show the rank minus an offset when a map's LevelUpTuning has more ranks than
// the bar has pips (MOD7; the user's decision 7 in the mods notes: no new pips, "they don't have a pip at level 1").
// Options.NoRankPips leaves it out; patch_client.py's RANK_PIPS_*, rank_pips_patches() has the assembly.
//
// The HUD's ability panel update (FUN_00408130, a vtable entry at 0x011BA814) calls FUN_00407EB0 for the slots 3-6
// (Q, W, E, R) only while the local player and its abilities are there; that function hands the slot's rank to the
// pip helper FUN_00402E60 (proposed AbilityLevelUI_SetRank: visible = i < rank on its five clips; R's symbol stacks
// its 4th and 5th clip on the 3rd and 2nd, so it draws three). At 0x004080AD it pushes the rank and loads the helper:
//
//	004080ad  8b4c2440   mov ecx, [esp+0x40]   ; the rank (FUN_00911B50's, stored at 0x00408092)
//	004080b1  51         push ecx
//	004080b2  8b08       mov ecx, [eax]        ; the helper (eax: FUN_0048F920's slot of the panel's map)
//	004080b4  e8a7adffff call 0x00402e60
//
// The site becomes jmp rankpips; nop; nop (MOD7PIPS: the piece leaves every register, the flags and the stack as the
// three shipped instructions do; only the value pushed differs). The head (.dgx's room at 0xF50, 48 bytes, holds 45):
// push eax (the place of the value to push); pushfd; pushad; call LabsLevel_GetActiveLevelUpTuning (0x009106D0: it
// reads no register before writing it, and the shipped code called it 0x2B bytes earlier through
// LabsPlayer_GetMaxAbilityRank at 0x00408082 on every path to the site); offset 0; a null handle or a null data pointer
// (handle +0x68) keeps offset 0; else offset = maxAbilityRank (+8) - 5 for Q/W/E, maxUltimateRank (+0xC) - 3 for R
// (the slot, pushad's copy of esi, is 6; esi holds FUN_00407EB0's third argument, the slot, from 0x00407ECF on);
// jmp tail. The tail (room 0xFE0, 32 bytes, holds 29): offset below 1 (signed) is 0; the rank shown = the rank
// ([esp+0x68], the shipped [esp+0x40]) - offset, 0 when that borrows (unsigned), stored in the pushed place; popad;
// popfd; mov ecx,[eax]; jmp 0x004080B4. Classic's tuning (5, 3) gives offset 0, so every rank is pushed unchanged; a
// mod's (6, 4) gives 1 and 1: Q/W/E rank 6 shows five pips, R rank 4 three, rank 1 none.
//
// At 0x004080B4 eax, ebx, ecx (the helper), edx, esi, edi, ebp, esp and the flags are the shipped path's; the stack's
// words below esp (the scratch of pushfd, pushad and the call) are dead, as below any esp. The evidence (the listing
// of FUN_00407EB0 and of 0x009106D0, the scan for branches into the replaced bytes): the mods notes' *The mod in the
// client's UI (MOD7)*; the tests: rankpips_test.go.
const (
	rankPipsSite = 0x004080AD // mov ecx,[esp+0x40]; push ecx; mov ecx,[eax]
	rankPipsBack = 0x004080B4 // call 0x00402E60
	rankPipsTune = 0x009106D0 // LabsLevel_GetActiveLevelUpTuning
	rankPipsQWE  = 5          // the bar's Q/W/E pips (HUD_002 sprite 333's five clips)
	rankPipsR    = 3          // R's (sprite 336: five clips, the 4th and 5th on the 3rd and 2nd)
)

var rankPipsOrig = mustHex("8b4c2440" + "51" + "8b08")

// rankPipsCode is the rankpips piece (45 bytes): push eax; pushfd; pushad; call 0x009106D0; xor ecx,ecx;
// test eax,eax; jz .tail; mov eax,[eax+0x68]; test eax,eax; jz .tail; mov ecx,[eax+8]; sub ecx,5;
// cmp dword [esp+4],6 (pushad's esi: the slot); jne .tail; mov ecx,[eax+0xC]; sub ecx,3; .tail: jmp rankpips_tail.
func rankPipsCode() []byte {
	va, _, _ := dgxPieceAt("rankpips")
	tail, _, _ := dgxPieceAt("rankpips_tail")
	c := []byte{0x50, 0x9C, 0x60, 0xE8}
	c = append(c, rel32At(va+8, rankPipsTune)...)
	c = append(c, mustHex("31c9"+"85c0"+"741a"+"8b4068"+"85c0"+"7413"+"8b4808"+"83e905"+"837c240406"+"7506"+"8b480c"+"83e903")...)
	return append(append(c, 0xE9), rel32At(va+uint32(len(c))+5, tail)...)
}

// rankPipsTailCode is the rankpips_tail piece (29 bytes): test ecx,ecx; jg .rank; xor ecx,ecx; .rank:
// mov eax,[esp+0x68] (the rank: the site's [esp+0x40], 40 bytes deeper); sub eax,ecx; jae .keep; xor eax,eax;
// .keep: mov [esp+0x24],eax (the place push eax made); popad; popfd; mov ecx,[eax]; jmp 0x004080B4.
func rankPipsTailCode() []byte {
	va, _, _ := dgxPieceAt("rankpips_tail")
	c := mustHex("85c9" + "7f02" + "31c9" + "8b442468" + "2bc1" + "7302" + "31c0" + "89442424" + "61" + "9d" + "8b08")
	return append(append(c, 0xE9), rel32At(va+uint32(len(c))+5, rankPipsBack)...)
}

// rankPipsPatches are the two parts: the head with the site (jmp to it and two nops), the tail without one.
func rankPipsPatches() []pausePatch {
	va, _, _ := dgxPieceAt("rankpips")
	site := append(append([]byte{0xE9}, rel32At(rankPipsSite+5, va)...), bytes90(2)...)
	return []pausePatch{
		{name: "rankpips", code: rankPipsCode(), what: "the ability bar's rank pips (FUN_00407EB0)",
			sites: []dragGrabSite{{rankPipsSite, rankPipsOrig, site}}},
		{name: "rankpips_tail", code: rankPipsTailCode(), what: "the ability bar's rank pips, the piece's tail"},
	}
}

// describeRankPips is Description["rankpips"]: "on" (the site jumps to the head, and both parts hold this package's
// bytes), "as-shipped" (the site as shipped) or "unknown".
func describeRankPips(img *peImage, dgx string) string {
	ps := rankPipsPatches()
	switch st := describePause(img, dgx, ps[0]); st {
	case "on":
		va, _, _ := dgxPieceAt(ps[1].name)
		if tail, err := img.bytesAt(va, len(ps[1].code)); err == nil && bytes.Equal(tail, ps[1].code) {
			return "on"
		}
		return "unknown"
	default:
		return st
	}
}
