package exepatch

// rankgate: ability ranks open at the levels a map's LevelUpTuning asks for, and classic's tuning opens them exactly as
// shipped (Options.NoRankGate leaves it out; patch_client.py's RANK_GATE_*, rank_gate_patches() has the assembly).
//
// LabsPlayer_GetMaxAbilityRank (0x009136A0) is the only reader of the tuning's abilityRankFrequency (+0x10) and
// ultimateRankFrequency (+0x14); every classic tuning holds 2 and 5 there, so both words' high halves are 0. Two pieces
// read those high halves, each a jump at a site to a cave in .dgx and back:
//
//   - Q/W/E (site 0x0091378F, cave rankgate_qwe): the cap min(maxAbilityRank, (level + 1) / abilityRankFrequency)
//     becomes min(maxAbilityRank, (level + 1 + hi) / lo) with lo, hi the word's low and high halves: hi = 0 is the
//     shipped quotient; a mod's 0x00020002 opens rank r at level 2r - 3.
//   - R (site 0x00913723, cave rankgate_r): with the high half kR of ultimateRankFrequency 0 the cave runs the three
//     shipped instructions and returns to the shipped path (the min, then the maximum from level count - 2 on); with kR
//     above 0 the cap is min(maxUltimateRank + s, (level - 1 + kR) / lo + s), s = 1 for a class with startWithAbility4,
//     without the level count - 2 case (a mod's 0x00010005: ranks 1-4 at levels 5, 10, 15, 20).
//
// ebx is the player's level, ecx the tuning's data, edi s, esi maxUltimateRank + s; ecx and edx are dead at both
// return points, and the stack is the same at the sites and the targets. A mod's tuning must never reach an exe
// without the patch: there a word with a high half divides by 65536 or more, cap 0.
const (
	rankGateQSite        = 0x0091378F // xor edx,edx; lea eax,[ebx+1]; div dword [ecx+0x10]
	rankGateQBack        = 0x00913797 // mov [esp+0xc],eax: the shipped path on
	rankGateRSite        = 0x00913723 // xor edx,edx; lea eax,[ebx-1]; div dword [ecx+0x14]
	rankGateRBackClassic = 0x0091372B // add eax,edi: the shipped path on (kR = 0)
	rankGateRBackDone    = 0x009137A9 // pop edi; mov eax,esi; ...; ret (kR > 0)
)

var (
	rankGateQOrig = mustHex("33d2" + "8d4301" + "f77110")
	rankGateROrig = mustHex("33d2" + "8d43ff" + "f77114")
)

// rankGateQCode is the rankgate_qwe piece (21 bytes): movzx eax,word [ecx+0x12] (hi); lea eax,[ebx+eax+1];
// movzx ecx,word [ecx+0x10] (lo); xor edx,edx; div ecx; jmp rankGateQBack.
func rankGateQCode() []byte {
	va, _, _ := dgxPieceAt("rankgate_qwe")
	c := mustHex("0fb74112" + "8d440301" + "0fb74910" + "31d2" + "f7f1")
	return append(append(c, 0xE9), rel32At(va+uint32(len(c))+5, rankGateQBack)...)
}

// rankGateRCode is the rankgate_r piece (46 bytes): movzx eax,word [ecx+0x16] (kR); test eax,eax; jne .mod; the three
// shipped instructions; jmp rankGateRBackClassic; .mod: lea eax,[ebx+eax-1]; movzx ecx,word [ecx+0x14] (lo);
// xor edx,edx; div ecx; add eax,edi; cmp esi,eax; jb .keep; mov esi,eax; .keep: jmp rankGateRBackDone.
func rankGateRCode() []byte {
	va, _, _ := dgxPieceAt("rankgate_r")
	c := append(mustHex("0fb74116"+"85c0"+"750d"), rankGateROrig...)
	c = append(append(c, 0xE9), rel32At(va+uint32(len(c))+5, rankGateRBackClassic)...)
	c = append(c, mustHex("8d4403ff"+"0fb74914"+"33d2"+"f7f1"+"03c7"+"3bf0"+"7202"+"8bf0")...)
	return append(append(c, 0xE9), rel32At(va+uint32(len(c))+5, rankGateRBackDone)...)
}

// rankGatePatches are the two pieces, each with its site: a jmp to the piece and three nops.
func rankGatePatches() []pausePatch {
	jmp := func(site uint32, piece string) []byte {
		va, _, _ := dgxPieceAt(piece)
		return append(append([]byte{0xE9}, rel32At(site+5, va)...), bytes90(3)...)
	}
	return []pausePatch{
		{name: "rankgate_qwe", code: rankGateQCode(), what: "Q/W/E's rank cap in LabsPlayer_GetMaxAbilityRank",
			sites: []dragGrabSite{{rankGateQSite, rankGateQOrig, jmp(rankGateQSite, "rankgate_qwe")}}},
		{name: "rankgate_r", code: rankGateRCode(), what: "R's rank cap in LabsPlayer_GetMaxAbilityRank",
			sites: []dragGrabSite{{rankGateRSite, rankGateROrig, jmp(rankGateRSite, "rankgate_r")}}},
	}
}

// describeRankGate is Description["rankgate"]: "on" (both pieces and both sites), "as-shipped" (both sites as
// shipped) or "unknown".
func describeRankGate(img *peImage, dgx string) string {
	on, shipped := true, true
	for _, p := range rankGatePatches() {
		st := describePause(img, dgx, p)
		on = on && st == "on"
		shipped = shipped && st == "as-shipped"
	}
	switch {
	case on:
		return "on"
	case shipped:
		return "as-shipped"
	}
	return "unknown"
}

// HasRankGate says whether an exe carries rankgate (both sites jump to their pieces in .dgx and both pieces hold this
// package's bytes): the one test for the setup's check (Describe's "rankgate") and for anything that must know
// whether a mod's LevelUpTuning may reach this exe. A file that isn't a PE image doesn't.
func HasRankGate(exe []byte) bool {
	img, err := parsePE(exe)
	if err != nil {
		return false
	}
	return describeRankGate(img, describeDgx(img)) == "on"
}
