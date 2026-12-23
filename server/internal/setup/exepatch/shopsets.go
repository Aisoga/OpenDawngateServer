package exepatch

import "bytes"

// shopsets: the item shop's list of builds ("Recommended Items") takes more builds from the class ShopSets
// (client_ui/itemshop/ShopSets.as): the player's own item sets. Options.NoShopSets leaves it out, and .dgx has one page
// then as before. patch_client.py's shop_noun_code(), shop_sets_code() and shop_name_code() hold the assembly line by
// line; the bytes here are the same.
//
// Two entries of the shop's handler table (registered with the ItemShopUI at 0x004CB2E2) point to a bare ret as shipped
// and the movie never calls them; they point to pieces on .dgx's second page now. A handler is cdecl (object, ui, args,
// count), an argument 0x18 bytes (interface, type +4, value +8).
//
//   - MaxisItemShop.OnResultClicked(operation, value), both uint -> the piece shopsets:
//     1 a new build, 2 a new heading in the last added build, 3 the character value appended to that heading,
//     4 the item with the index value in the match's shop list (ItemShopUI +0x16D4..+0x16D8) appended to it: true when
//     done, false when refused (over 5 builds, 5 headings, 18 characters, 16 items; an index past the list; no player; a
//     build that isn't an added one). They use the game's own container functions, whose growth copies deeply and
//     frees the old block, so the game frees what was added like its own.
//     5 answers the name of the item with the index value ("Basic_Life.Item"), false past the end;
//     6 puts the row's selection frame where the game puts it for the selected item (0x004C3CF0).
//     Without the patch every call answers null, which is how the class tells.
//   - MaxisItemShop.OnSearchSubmit(object) -> the piece shopname: writes the played shaper's Noun name (the parent's for a
//     skin) into the object's member "shaper"; nothing without a player.
//   - shopnoun is their helper: the Noun asset, found as the shop's update 0x004C9E60 finds it.
const (
	shopSetsSite = 0x013E1198 // the handler table's entry of OnResultClicked
	shopNameSite = 0x013E1190 // and of OnSearchSubmit
)

// shopSetsOrig is what both entries hold as shipped: the address of a bare ret.
var shopSetsOrig = le32(0x009A3F00)

// shopNounCode is the shopnoun piece (51 bytes, at 0x01C85000).
var shopNounCode = mustHex("" +
	"833dc06897010074276a01e8207d9efe50e84ad1c8fe83c40885c074128b4868" +
	"85c9740c8b891403000085c90f45c1c331c0c3")

// shopSetsCode is the shopsets piece (557 bytes, at 0x01C85040).
var shopSetsCode = mustHex("" +
	"5553565783ec1831db837c2438020f85e80100008b44243485c00f84dc010000" +
	"8b480481e18f00000083f9040f85ca0100008b481c81e18f00000083f9040f85" +
	"b80100008b78088b68208b74242c85f60f84a601000083ff050f845401000083" +
	"ff060f8485010000e853ffffff85c00f84870100008b406885c00f847c010000" +
	"8b882003000085c90f846e0100003b4e200f85650100008b902403000081c6fc" +
	"0000008b4e042b0ec1f90529d10f8c490100004f0f848c00000085c90f843a01" +
	"00008b760483ee104f0f84910000008b46043b060f842201000083e8204f0f84" +
	"9b0000004f0f85110100008b54242c8b8ad41600008b92d816000029cac1fa02" +
	"39d50f83f40000008b2ca985ed0f84e90000008b0e31d20351142b511083c120" +
	"3b4e0475f283fa400f8dce000000892c2489e28d4810526a01ff7104e85fc283" +
	"fee9b500000083f9050f8dad0000008d4411015089f1e8e54184fee99b000000" +
	"8b46042b06c1f80583f8050f8d8b000000405089f1e8b63d84fee97c0000008d" +
	"4de081f9dfff00000f876e0000008b50042b1083fa240f8d60000000892c2489" +
	"e18d542402525189c1e8d2ca77fee9480000008b8ed41600008b96d816000029" +
	"cac1fa0239d50f83300000008b0ca985c90f84250000008b0985c90f841b0000" +
	"0089cbc744240406000000eb17ffb6b41600008d4e20e8b5ea83fe43c7442404" +
	"0200000083242400895c24086a00e8dd4282fe5985c0740d89e1518b1089c1ff" +
	"928000000083c4185f5e5b5dc3")

// shopNameCode is the shopname piece (127 bytes, at 0x01C852C0; the member's name "shaper" at +0x78).
var shopNameCode = mustHex("" +
	"5683ec18837c242c0175528b74242885f6744a8b460425cf00000083f848753d" +
	"833e007438e816fdffff85c0742f8b0085c07429803800742483242400c74424" +
	"04060000008944240889e28b0e6a0052683853c801ff76088b01ff501483c418" +
	"5ec30000000000000000000000000000000000000000000073686170657200")

// shopSetsPatches are the three pieces with the two entries that reach them.
func shopSetsPatches() []pausePatch {
	sets, _, _ := dgxPieceAt("shopsets")
	name, _, _ := dgxPieceAt("shopname")
	const what = "the shop's unused callbacks"
	return []pausePatch{
		{name: "shopnoun", what: what, code: shopNounCode},
		{name: "shopsets", what: what, code: shopSetsCode, sites: []dragGrabSite{{shopSetsSite, shopSetsOrig, le32(sets)}}},
		{name: "shopname", what: what, code: shopNameCode, sites: []dragGrabSite{{shopNameSite, shopSetsOrig, le32(name)}}},
	}
}

// describeShopSets is Description["shopsets"]: "on" (both entries point to the pieces, which hold this package's bytes, in
// a section of two pages), "as-shipped" (both entries as shipped) or "unknown".
func describeShopSets(img *peImage, dgx string) string {
	shipped, on := true, dgx == "on"
	for _, p := range shopSetsPatches() {
		for _, s := range p.sites {
			got, err := img.bytesAt(s.va, len(s.orig))
			shipped = shipped && err == nil && bytes.Equal(got, s.orig)
			on = on && err == nil && bytes.Equal(got, s.new)
		}
		va, _, _ := dgxPieceAt(p.name)
		code, err := img.bytesAt(va, len(p.code))
		on = on && err == nil && bytes.Equal(code, p.code)
	}
	switch {
	case shipped:
		return "as-shipped"
	case on:
		return "on"
	}
	return "unknown"
}
