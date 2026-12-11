package moviepatch

import (
	_ "embed"
)

// PauseLineTags are the paused line's four tags (client_ui/pauseline, PauseLine): DefineSprite 2000, DoABC (the class),
// SymbolClass 2000 -> PauseLine, PlaceObject3 of 2000 at depth 2000 without an instance name. The placed instance adds
// a second one named dgPauseLine to the movie's root; the client's patched exe (exepatch's pauseline) asks the root for
// that child and calls its Show(code) whenever the client's pause code changes.
var PauseLineTags = mustHex(pauseLineTagsHex)

//go:embed pauseline_tags.hex
var pauseLineTagsHex string

// PauseLine is the HUD's paused line ("The game is paused", "Paused by the Mortal team", "Resuming in 3", ...): the
// match HUD's alert movie UI/Scaleform/HUD/HUD_Messages.gfx from game\Data\HUD.snap into game\Data\zz_PauseLine.snap
// (every player copy; re/scripts/patch_login_movie.py --spec pauseline). Its texts are localepatch.LabsAlertsLines'
// 0x5E70E030-0x5E70E033.
var PauseLine = Spec{What: "the paused line", Source: "game/Data/HUD.snap",
	Rel: "game/Data/zz_PauseLine.snap", MoviePath: "UI/Scaleform/HUD/HUD_Messages.gfx",
	Class: "PauseLine", CharID: 2000, Depth: 2000, Tags: PauseLineTags}
