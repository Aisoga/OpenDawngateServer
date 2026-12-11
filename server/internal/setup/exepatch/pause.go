package exepatch

import "bytes"

// The client's side of the pause (patch_client.py's PAUSE_*, pause_key_code, pause_menu_code, afk_hold_code,
// pause_request_code; their docstrings have the assembly). The host and the server take a player's CD 00 <flags> with
// its flags unchanged as one toggle request, which is what GameClient_SendPauseToggle sends. Three patches, each with
// its own switch:
//   - pausekey: the AFK listener's key-down slot (it gets every key, paused or not, and never consumes one) calls
//     .dgx's pausekey piece, which sends the request for the Pause key in a match, not for a spectator, then goes on
//     to the listener;
//   - pausemenu: the ESC menu's action switch takes action 6 (the Pause button closes the menu with it) to .dgx's
//     pausemenu piece: the same request, then the menu closes;
//   - afkhold: once the AFK deadline has passed in a match, .dgx's afkhold piece restarts the AFK stopwatch while the
//     client simulator's pause state is set, so a paused player is never warned or kicked.
const (
	pauseGameClient    = 0x019768C0 // the GameClient (+0x14 its state machine, whose +4 is 5 in a match)
	pauseSporeOnline   = 0x019768C4 // the GMS client object SendPauseToggle sends through
	pauseGetCurrentSim = 0x008EF090 // GameSimulator_GetCurrent
	pauseIsObserver    = 0x0066D010 // GameClient_IsLocalPlayerObserver
	pauseSendToggle    = 0x006B54D0 // GameClient_SendPauseToggle
	pauseVK            = 0x13       // VK_PAUSE
	pauseAFKOnKey      = 0x0066C280 // GameClientAFKListener_OnKey (thiscall (vk, mods), ret 8; ecx unused)
	pauseKeySlot       = 0x011F03E0 // the AFK listener's vtable (0x011F03DC) slot 1, key down
	pauseMenuBound     = 0x004EC8E5 // OptionsMenu_OnButtonClicked's `cmp eax,4` immediate (the action, dec'd)
	pauseMenuEntry     = 0x004EC9AC // the jump table's (0x004EC998) sixth entry: int3 padding as shipped
	pauseMenuClose     = 0x004EC984 // the switch's shared "close the menu" path
	pauseAFKSite       = 0x0066C72A // GameClient_UpdateClient: the AFK deadline passed, in a match (eax = GameClient)
	pauseAFKIdle       = 0x0066C790 // the path when the deadline hasn't passed
	pauseAFKResume     = 0x0066C730 // the instruction after the site
	pauseHelperOffset  = 0x20       // the request helper's offset in both pause pieces
)

var pauseAFKSiteOrig = mustHex("8b8828610000") // mov ecx,[eax+0x6128]

func rel32At(next, to uint32) []byte { return le32(to - next) }

// pauseRequestCode is the request helper both pause pieces carry at va (55 bytes): GameClient_SendPauseToggle only in
// a match (state 5) and never for a spectator.
func pauseRequestCode(va uint32) []byte {
	c := append([]byte{0xA1}, le32(pauseGameClient)...)
	c = append(c, mustHex("85c0"+"742d"+"8b4814"+"85c9"+"7426"+"83790405"+"7520"+"833d")...)
	c = append(c, le32(pauseSporeOnline)...)
	c = append(c, mustHex("00"+"7417")...)
	c = append(c, 0xE8)
	c = append(c, rel32At(va+uint32(len(c))+4, pauseGetCurrentSim)...)
	c = append(c, mustHex("85c0"+"740e")...)
	c = append(c, 0xE8)
	c = append(c, rel32At(va+uint32(len(c))+4, pauseIsObserver)...)
	c = append(c, mustHex("84c0"+"7505")...)
	c = append(c, 0xE8)
	c = append(c, rel32At(va+uint32(len(c))+4, pauseSendToggle)...)
	return append(c, 0xC3)
}

func padTo(c []byte, n int) []byte { return append(c, make([]byte, n-len(c))...) }

// pauseKeyCode is the pausekey piece: VK_PAUSE asks for a pause, every key goes on to the AFK listener.
func pauseKeyCode() []byte {
	va, _, _ := dgxPieceAt("pausekey")
	c := append(mustHex("837c2404"), pauseVK)
	c = append(c, mustHex("7507"+"51"+"e8")...)
	c = append(c, rel32At(va+13, va+pauseHelperOffset)...)
	c = append(c, 0x59, 0xE9)
	c = append(c, rel32At(va+uint32(len(c))+4, pauseAFKOnKey)...)
	return append(padTo(c, pauseHelperOffset), pauseRequestCode(va+pauseHelperOffset)...)
}

func pauseKeySites() []dragGrabSite {
	va, _, _ := dgxPieceAt("pausekey")
	return []dragGrabSite{{pauseKeySlot, le32(pauseAFKOnKey), le32(va)}}
}

// pauseMenuCode is the pausemenu piece: the request, then the menu's shared close path.
func pauseMenuCode() []byte {
	va, _, _ := dgxPieceAt("pausemenu")
	c := append([]byte{0xE8}, rel32At(va+5, va+pauseHelperOffset)...)
	c = append(c, 0xE9)
	c = append(c, rel32At(va+10, pauseMenuClose)...)
	return append(padTo(c, pauseHelperOffset), pauseRequestCode(va+pauseHelperOffset)...)
}

func pauseMenuSites() []dragGrabSite {
	va, _, _ := dgxPieceAt("pausemenu")
	return []dragGrabSite{{pauseMenuBound, []byte{0x04}, []byte{0x05}},
		{pauseMenuEntry, bytes.Repeat([]byte{0xCC}, 4), le32(va)}}
}

// afkHoldCode is the afkhold piece: while paused the AFK stopwatch restarts as at any input.
func afkHoldCode() []byte {
	va, _, _ := dgxPieceAt("afkhold")
	c := append([]byte{0x50, 0xE8}, rel32At(va+6, pauseGetCurrentSim)...)
	c = append(c, mustHex("85c0"+"7415"+"80781f00"+"740f"+"58"+"6a00"+"6a00"+"e8")...)
	c = append(c, rel32At(va+uint32(len(c))+4, pauseAFKOnKey)...)
	c = append(c, 0xE9)
	c = append(c, rel32At(va+uint32(len(c))+4, pauseAFKIdle)...)
	c = append(c, 0x58)
	c = append(c, pauseAFKSiteOrig...)
	c = append(c, 0xE9)
	return append(c, rel32At(va+uint32(len(c))+4, pauseAFKResume)...)
}

func afkHoldSites() []dragGrabSite {
	va, _, _ := dgxPieceAt("afkhold")
	return []dragGrabSite{{pauseAFKSite, pauseAFKSiteOrig, append(append([]byte{0xE9}, rel32At(pauseAFKSite+5, va)...), 0x90)}}
}

// The paused line (PAUSE2c; patch_client.py's PAUSE_LINE_*, pause_line_code): ClientFeedback_Update passes the client's
// pause code to the HUD alert movie's PauseLine class whenever it changes.
const (
	pauseLineSite      = 0x00669D04 // ClientFeedback_Update after GameTimeManager_IsPaused: add esp,4; test al,al; jnz
	pauseLineReturn    = 0x00669D15 // the function's ret (paused: no channel update)
	pauseLineRun       = 0x00669D0B // running: the instances' and the channels' update
	pauseLineGameUI    = 0x0148DDB4 // the GameUI (GameUI_GetTextAlerts(0) reads it); +0x1C its TextAlerts
	pauseLineValueDtor = 0x004014B0 // GFx::Value's destructor (fastcall ecx = the value)
	pauseLineState     = 0x01C001E0 // .tls slack: u32 the alert movie's object last called, u8 the code passed
	pauseLineName      = "dgPauseLine"
)

var pauseLineSiteOrig = mustHex("83c404" + "84c0" + "750a")

// pauseLineCode is the pauseline piece (the assembly is pause_line_code's docstring): every frame the client's pause
// code is compared with the last one passed on (and the alert movie's object with the last one called); on a change
// the movie's root is asked for its child dgPauseLine (getChildByName) and that child's Show(code) is called.
func pauseLineCode() []byte {
	va, _, _ := dgxPieceAt("pauseline")
	var c []byte
	fix := map[string][]int{} // label -> rel8 positions (negative: a rel32 at -pos)
	labels := map[string]int{}
	jcc := func(op byte, label string) {
		if label == "done" { // the near form: the early exits are far from the end
			c = append(c, 0x0F, op+0x10, 0, 0, 0, 0)
			fix[label] = append(fix[label], -(len(c) - 4))
			return
		}
		c = append(c, op, 0)
		fix[label] = append(fix[label], len(c)-1)
	}
	at := func() uint32 { return va + uint32(len(c)) }
	c = append(c, mustHex("83c404"+"50"+"e800000000")...)
	bodyCall := len(c) - 4
	c = append(c, mustHex("58"+"84c0"+"0f85")...)
	c = append(c, rel32At(at()+4, pauseLineReturn)...)
	c = append(c, 0xE9)
	c = append(c, rel32At(at()+4, pauseLineRun)...)
	copy(c[bodyCall:], rel32At(va+uint32(bodyCall)+4, at()))
	c = append(c, mustHex("53"+"56"+"57"+"e8")...)
	c = append(c, rel32At(at()+4, pauseGetCurrentSim)...)
	c = append(c, mustHex("85c0")...)
	jcc(0x74, "done")
	c = append(c, mustHex("0fb6581f"+"a1")...)
	c = append(c, le32(pauseLineGameUI)...)
	c = append(c, mustHex("85c0")...)
	jcc(0x74, "done")
	c = append(c, mustHex("8b701c"+"85f6")...)
	jcc(0x74, "done")
	c = append(c, mustHex("807e1800")...)
	jcc(0x74, "done")
	c = append(c, mustHex("8b4604"+"258f000000"+"83f80a")...)
	jcc(0x75, "done")
	c = append(c, mustHex("8b7e08"+"3b3d")...)
	c = append(c, le32(pauseLineState)...)
	jcc(0x75, "go")
	c = append(c, 0x3A, 0x1D)
	c = append(c, le32(pauseLineState+4)...)
	jcc(0x74, "done")
	labels["go"] = len(c)
	c = append(c, 0x89, 0x3D)
	c = append(c, le32(pauseLineState)...)
	c = append(c, 0x88, 0x1D)
	c = append(c, le32(pauseLineState+4)...)
	c = append(c, mustHex("83ec30"+"31c0"+"890424"+"89442404"+"89442418"+"c744241c06000000"+"c7442420"+"00000000")...)
	nameAt := len(c) - 4
	c = append(c, mustHex("6a01"+"6a01"+"8d442420"+"50"+"68"+"00000000")...)
	getChildAt := len(c) - 4
	c = append(c, mustHex("8d442410"+"50"+"57"+"8b0e"+"8b01"+"ff5018"+"84c0")...)
	jcc(0x74, "free")
	c = append(c, mustHex("8b442404"+"258f000000"+"83f80a")...)
	jcc(0x75, "free")
	c = append(c, mustHex("c744241c03000000"+"895c2420"+"6a01"+"6a01"+"8d442420"+"50"+"68"+"00000000")...)
	showAt := len(c) - 4
	c = append(c, mustHex("6a00"+"ff74241c"+"8b4c2418"+"8b01"+"ff5018")...)
	labels["free"] = len(c)
	c = append(c, mustHex("8bcc"+"e8")...)
	c = append(c, rel32At(at()+4, pauseLineValueDtor)...)
	c = append(c, mustHex("83c430")...)
	labels["done"] = len(c)
	c = append(c, mustHex("5f"+"5e"+"5b"+"c3")...)
	for label, places := range fix {
		for _, p := range places {
			if p < 0 {
				copy(c[-p:], le32(uint32(int32(labels[label]-(-p+4)))))
				continue
			}
			c[p] = byte(int8(labels[label] - (p + 1)))
		}
	}
	for _, s := range []struct {
		at   int
		text string
	}{{getChildAt, "getChildByName"}, {nameAt, pauseLineName}, {showAt, "Show"}} {
		copy(c[s.at:], le32(at()))
		c = append(append(c, s.text...), 0)
	}
	return c
}

func pauseLineSites() []dragGrabSite {
	va, _, _ := dgxPieceAt("pauseline")
	return []dragGrabSite{{pauseLineSite, pauseLineSiteOrig,
		append(append([]byte{0xE9}, rel32At(pauseLineSite+5, va)...), 0x90, 0x90)}}
}

// pausePatch is one of the four: its .dgx piece (also its Description key), the piece's bytes, its sites, what they
// are (for a wrong build's refusal) and its summary text.
type pausePatch struct {
	name  string
	code  []byte
	sites []dragGrabSite
	what  string
	text  string
}

func pausePatches() []pausePatch {
	return []pausePatch{
		{"pausekey", pauseKeyCode(), pauseKeySites(), "the AFK listener's key-down slot",
			"the Pause key asks the server for a pause (cave at 0x%08x)"},
		{"pausemenu", pauseMenuCode(), pauseMenuSites(), "the ESC menu's action switch",
			"the ESC menu's action 6 asks for a pause (cave at 0x%08x)"},
		{"afkhold", afkHoldCode(), afkHoldSites(), "the AFK check in GameClient_UpdateClient",
			"no AFK warning or kick while the game is paused (cave at 0x%08x)"},
		{"pauseline", pauseLineCode(), pauseLineSites(), "ClientFeedback_Update's paused test",
			"the HUD's paused line follows the pause state (cave at 0x%08x)"},
	}
}

// describePause is Description[p.name]: "on", "as-shipped" or "unknown".
func describePause(img *peImage, dgx string, p pausePatch) string {
	shipped, patched := true, true
	for _, s := range p.sites {
		got, err := img.bytesAt(s.va, len(s.orig))
		if err != nil {
			return "unknown"
		}
		shipped = shipped && bytes.Equal(got, s.orig)
		patched = patched && bytes.Equal(got, s.new)
	}
	switch {
	case shipped:
		return "as-shipped"
	case dgx == "on" && patched:
		va, _, _ := dgxPieceAt(p.name)
		if piece, err := img.bytesAt(va, len(p.code)); err == nil && bytes.Equal(piece, p.code) {
			return "on"
		}
	}
	return "unknown"
}
