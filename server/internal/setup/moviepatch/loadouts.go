package moviepatch

import (
	_ "embed"
)

// LoadoutsTags are the shaper dropdown's four tags (client_ui/loadouts, LoadoutShapers): DefineSprite 2000, DoABC (the
// class), SymbolClass 2000 -> LoadoutShapers, PlaceObject3 of 2000 at depth 2000 without an instance name.
var LoadoutsTags = mustHex(loadoutsTagsHex)

//go:embed loadouts_tags.hex
var loadoutsTagsHex string

// ItemSetEditorTags are the four tags of the screen's third tab, the item set editor (client_ui/loadouts, ItemSetEditor
// with ItemSetData and ItemSetDoc): DefineSprite 2001, DoABC (the classes), SymbolClass 2001 -> ItemSetEditor,
// PlaceObject3 of 2001 at depth 2001 without an instance name.
var ItemSetEditorTags = mustHex(itemSetEditorTagsHex)

//go:embed itemseteditor_tags.hex
var itemSetEditorTagsHex string

// Loadouts is the Loadouts screen's shaper dropdown: each shaper's own loadouts beside the shared ones (every player
// copy; re/scripts/patch_login_movie.py --spec loadouts). The screen's movie UI/Scaleform/Battlegrounds/Perks.gfx from
// game\Data\Battlegrounds.snap goes into game\Data\zz_Loadouts.snap. The class reads the shapers from the page ids the
// server sends (blaze/shaperpages.go); it opens no connection.
// The same movie carries the tab "Items" (ItemSetEditor), character and depth 2001: it reads the item list of the front
// end's archive (ItemsPath) and asks that movie's ItemSets for the player's sets, and opens no connection either.
var Loadouts = Spec{What: "the Loadouts screen's shaper dropdown", Source: "game/Data/Battlegrounds.snap",
	Rel: "game/Data/zz_Loadouts.snap", MoviePath: "UI/Scaleform/Battlegrounds/Perks.gfx",
	Class: "LoadoutShapers", CharID: 2000, Depth: 2000, Tags: LoadoutsTags,
	More: []Part{{Class: "ItemSetEditor", CharID: 2001, Depth: 2001, Tags: ItemSetEditorTags}}}
