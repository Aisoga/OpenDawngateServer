package moviepatch

import (
	_ "embed"
)

// OptionsTags are the Options menu's drag scroll check box's four tags (client_ui/options, DragGrabOption: one more of
// the gameplay tab's own check boxes, OptionDragGrab, which the game's Options code loads and saves by name; and,
// compiled with it, FpsCapOption and HudScaleOption: the frame rate limit's and the HUD scale's dropdowns, each kept in
// three hidden boxes, OptionFpsCapBit0..2 and OptionHudScaleBit0..2, by OptionCodeDropdown):
// DefineSprite 2000, DoABC (the class), SymbolClass 2000 -> DragGrabOption, PlaceObject3 of 2000 at depth 2000 without
// an instance name.
var OptionsTags = mustHex(optionsTagsHex)

//go:embed options_tags.hex
var optionsTagsHex string

// PauseMenuTags are the pause button's four tags (client_ui/options, PauseMenuButton: one more of the menu's own
// buttons in the in-game layout of the menu a match's ESC opens, which closes the menu with the action 6, the patched
// game's pause request): DefineSprite 2000, DoABC (the class), SymbolClass 2000 -> PauseMenuButton, PlaceObject3 of
// 2000 at depth 2000 without an instance name.
var PauseMenuTags = mustHex(pauseMenuTagsHex)

//go:embed optionsmm_tags.hex
var pauseMenuTagsHex string

// PauseMenu is the menu a match's ESC opens, UI/Scaleform/Options/optionsMM.gfx from the same Options.snap, with its
// pause button; Options' archive holds it after the gameplay tab. The menu's character ids end at 28 and its root
// depths at 3, so 2000 is free. Its label is localepatch.OptionsLines' line.
var PauseMenu = Movie{What: "the menu's pause button", Path: "UI/Scaleform/Options/optionsMM.gfx",
	Parts: []Part{{Class: "PauseMenuButton", CharID: 2000, Depth: 2000, Tags: PauseMenuTags}}}

// Options is the Options menu's "Grab-style drag scroll (middle mouse)" check box in the gameplay tab: the tab's movie
// UI/Scaleform/Options/Options_GameSettings.gfx from game\Data\Options.snap into game\Data\zz_Options.snap (every
// player copy; re/scripts/patch_login_movie.py --spec options), and in the same archive the in-match menu's pause
// button (PauseMenu). The tab's character ids end at 80 and its root depths at 99, so 2000 is free. Its label is
// localepatch.OptionsLines' line.
var Options = Spec{What: "the Options menu's drag scroll check box", Source: "game/Data/Options.snap",
	Rel: "game/Data/zz_Options.snap", MoviePath: "UI/Scaleform/Options/Options_GameSettings.gfx",
	Class: "DragGrabOption", CharID: 2000, Depth: 2000, Tags: OptionsTags, Also: []Movie{PauseMenu}}
