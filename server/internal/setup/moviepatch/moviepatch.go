// Package moviepatch makes the server picker's login movie (re/scripts/patch_login_movie.py, byte for byte): the
// player's own login movie, UI/Scaleform/LoginScreen/LoginScreen_BG.gfx from game\Data\LoginScreen.snap, with the
// picker's four SWF tags (picker_tags.hex: our compiled ActionScript class, client_ui/serverpicker, built by
// re/scripts/build_picker.py) before the root timeline's first ShowFrame, in an added archive
// game\Data\zz_ServerPicker.snap that replaces the movie's path. The game's own tags and bytecode are kept as they
// are; nothing of the game is shipped (the movie is made from the player's files).
//
// The CREATE GAME dialog's bot check box (client_ui/matchoptions, matchoptions_tags.hex) goes into its movie the same
// way: UI/Scaleform/Battlegrounds/MatchOptionsUI.gfx from game\Data\Battlegrounds.snap into game\Data\zz_MatchOptions.snap.
// The same class shows the dialog's map dropdown when the copy has a map besides The Dawngate, so that archive also
// holds the dialog's map list (MapListPath, MapList: the maps of ExtraMaps whose archives the copy has, CopyMaps).
// So does the class that opens the chat rooms the server marks as open by default (client_ui/chatrooms,
// chatrooms_tags.hex): UI/Scaleform/Global/Chat.gfx from game\Data\Global.snap into game\Data\zz_Chat.snap.
// So do the After Action Review's tabs (client_ui/aftaction, aftaction_tags.hex):
// UI/Scaleform/Battlegrounds/AfterActionReviewUI.gfx from game\Data\Battlegrounds.snap into
// game\Data\zz_AfterActionReview.snap, with the web root of the copy's server (WebRootPath, webroot.go).
// So does the play screen's Preferred Region (client_ui/matchtype, matchtype_tags.hex):
// UI/Scaleform/Battlegrounds/MatchTypeUI.gfx from game\Data\Battlegrounds.snap into game\Data\zz_MatchType.snap, with
// where the copy's server has its UI channel (ChannelPath).
// So does the party lobby's Preferred Region (client_ui/pvplobby, pvplobby_tags.hex):
// UI/Scaleform/Battlegrounds/PVPLobbyUI.gfx from game\Data\Battlegrounds.snap into game\Data\zz_PVPLobby.snap, with
// the channel file as for MatchType.
// So does the item shop's inline refund (client_ui/itemshop, itemshop_tags.hex): UI/Scaleform/HUD/ItemShopUI.gfx from
// game\Data\HUD.snap into game\Data\zz_ItemShop.snap, and with it the player's own item sets in the shop's drop-down
// (shopsets_tags.hex, one more Part).
// So does the Collection's Items category (client_ui/collection, collection_tags.hex; collection.go):
// UI/Scaleform/CDN/swf/code/UIRuntime.gfx from game\Data\code.snap into game\Data\zz_CollectionItems.snap, with the
// item list (ItemsPath, ItemList).
// So does the Options menu's drag scroll check box (client_ui/options, options_tags.hex; options.go):
// UI/Scaleform/Options/Options_GameSettings.gfx from game\Data\Options.snap into game\Data\zz_Options.snap, which
// also holds the menu a match's ESC opens with its pause button (optionsmm_tags.hex; a Spec's Also).
// A Spec names one such movie (Picker, MatchOptions, ChatRooms, AfterAction, MatchType, PVPLobby, ItemShop, Options,
// Collection).
//
// The output is deterministic: the movie keeps its CFX header (the version, the u32 length as stored plus the tags'
// size) and its body is a zlib stream of stored blocks (65,535 bytes each, the last one final), which the archive
// compresses (Snappy, snap.Encode). The class's character id and depth (2000 each; a spec's More classes the next ones)
// must be free in the movie.
package moviepatch

import (
	"bytes"
	"compress/zlib"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/adler32"
	"io"
	"os"
	"path/filepath"
	"strings"

	"dawngate/server/internal/setup/snap"
)

// PickerTags are the picker's four tags: DefineSprite 2000, DoABC (the class), SymbolClass 2000 -> ServerPicker,
// PlaceObject3 of 2000 at depth 2000 without an instance name.
//
// They are committed as hex text (re/scripts/build_picker.py), so the repository holds no binary.
var PickerTags = mustHex(pickerTagsHex)

//go:embed picker_tags.hex
var pickerTagsHex string

func mustHex(s string) []byte {
	b, err := hex.DecodeString(strings.Join(strings.Fields(s), ""))
	if err != nil {
		panic("moviepatch: picker_tags.hex: " + err.Error())
	}
	return b
}

const (
	// Source is the login screen's archive in a copy; Rel the added archive.
	Source = "game/Data/LoginScreen.snap"
	Rel    = "game/Data/zz_ServerPicker.snap"
	// MoviePath is the login movie's path in both archives.
	MoviePath = "UI/Scaleform/LoginScreen/LoginScreen_BG.gfx"
	// CharID and Depth are the picker sprite's character id and root depth; ClassName its class.
	CharID    = 2000
	Depth     = 2000
	ClassName = "ServerPicker"
)

// MatchOptionsTags are the bot check box's four tags: DefineSprite 2000, DoABC (the class), SymbolClass 2000 ->
// BotCheckbox, PlaceObject3 of 2000 at depth 2000 without an instance name.
var MatchOptionsTags = mustHex(matchOptionsTagsHex)

//go:embed matchoptions_tags.hex
var matchOptionsTagsHex string

// ChatRoomsTags are the chat rooms class's four tags: DefineSprite 2000, DoABC (the class), SymbolClass 2000 ->
// AutoRooms, PlaceObject3 of 2000 at depth 2000 without an instance name.
var ChatRoomsTags = mustHex(chatRoomsTagsHex)

//go:embed chatrooms_tags.hex
var chatRoomsTagsHex string

// AfterActionTags are the After Action Review tabs' four tags: DefineSprite 2000, DoABC (the class), SymbolClass
// 2000 -> AfterActionTabs, PlaceObject3 of 2000 at depth 2000 without an instance name.
var AfterActionTags = mustHex(afterActionTagsHex)

//go:embed aftaction_tags.hex
var afterActionTagsHex string

// MatchTypeTags are the play screen's Preferred Region's four tags: DefineSprite 2000, DoABC (the class), SymbolClass
// 2000 -> RegionPicker, PlaceObject3 of 2000 at depth 2000 without an instance name.
var MatchTypeTags = mustHex(matchTypeTagsHex)

//go:embed matchtype_tags.hex
var matchTypeTagsHex string

// PVPLobbyTags are the party lobby's Preferred Region's four tags: DefineSprite 2000, DoABC (the class), SymbolClass
// 2000 -> PartyRegion, PlaceObject3 of 2000 at depth 2000 without an instance name.
var PVPLobbyTags = mustHex(pvpLobbyTagsHex)

//go:embed pvplobby_tags.hex
var pvpLobbyTagsHex string

// ItemShopTags are the item shop's inline refund's four tags: DefineSprite 2000, DoABC (the class), SymbolClass 2000 ->
// ShopRefund and 250 (the shop's own vim symbol, mcCoins' character) -> ShopVim, PlaceObject3 of 2000 at depth 2000
// without an instance name.
var ItemShopTags = mustHex(itemShopTagsHex)

//go:embed itemshop_tags.hex
var itemShopTagsHex string

// ShopSetsTags are the four tags of the player's own item sets in the shop (client_ui/itemshop, ShopSets): DefineSprite
// 2001, DoABC (the class), SymbolClass 2001 -> ShopSets, PlaceObject3 of 2001 at depth 2001 without an instance name.
var ShopSetsTags = mustHex(shopSetsTagsHex)

//go:embed shopsets_tags.hex
var shopSetsTagsHex string

// Spec is one added class: the archive in a copy its movie comes from (Source), the added archive (Rel), the movie's
// path in both, the class's tags, its name, character id and root depth.
type Spec struct {
	What                          string // for messages: "the server picker"
	Source, Rel, MoviePath, Class string
	CharID, Depth                 int
	Tags                          []byte
	// MapList: the archive also holds the create dialog's map list (MapListPath; BuildMaps)
	MapList bool
	// WebRoot: the archive also holds the web root of the server WebHost (WebRootPath; DefaultWebHost when empty)
	WebRoot bool
	WebHost string
	// Channel: the archive also holds where the server WebHost has its UI channel (ChannelPath)
	Channel bool
	// Extra are more files of the archive, after the movie (the shop refund's default settings, RefundSettings)
	Extra []snap.File
	// Items: the archive also holds the Collection's item list (ItemsPath), ItemList's bytes, which the setup sets
	Items    bool
	ItemList []byte
	// More are further classes of ours in the same movie, their tags after the spec's own, each with its own character
	// id and root depth (the front end's movie: the Collection's class, then the lobby's ready check; Collection)
	More []Part
	// Also are more movies of the same Source archive that the added archive holds too, each patched with its own
	// classes, after the spec's own movie (the Options archive: the menu a match's ESC opens; Options)
	Also []Movie
}

// Movie is one more movie of a spec's archive: its path in both archives and its classes (in the order their tags go
// in).
type Movie struct {
	What, Path string
	Parts      []Part
}

// spec is the movie as a Spec of its own, for PatchMovie's checks and splice.
func (m Movie) spec() Spec {
	sp := Spec{What: m.What, MoviePath: m.Path}
	if len(m.Parts) > 0 {
		p := m.Parts[0]
		sp.Class, sp.CharID, sp.Depth, sp.Tags, sp.More = p.Class, p.CharID, p.Depth, p.Tags, m.Parts[1:]
	}
	return sp
}

// Part is one more class in a spec's movie: its name, character id, root depth and tags.
type Part struct {
	Class         string
	CharID, Depth int
	Tags          []byte
}

// Parts are every class of the spec's movie: its own, then More, in the order their tags go in.
func (sp Spec) Parts() []Part {
	return append([]Part{{Class: sp.Class, CharID: sp.CharID, Depth: sp.Depth, Tags: sp.Tags}}, sp.More...)
}

// RefundSettingsPath is the shop refund's settings file in zz_ItemShop.snap, which client_ui/itemshop/ShopRefund.as
// reads as HUD/dgrefund.json. The setup writes the default (no settings): the class always asks for the file, and a
// missing one costs the player's game a FileDepot.cpp 138 assert ("load failed") at every match start. A test writes
// its own.
const RefundSettingsPath = "UI/Scaleform/HUD/dgrefund.json"

// RefundSettings is that default: the file's first line, then its end.
var RefundSettings = []byte("dawngate-refund\t1\nend\n")

var (
	// Picker is the login screen's server picker (Start-Client's picker mode).
	Picker = Spec{What: "the server picker", Source: Source, Rel: Rel, MoviePath: MoviePath, Class: ClassName,
		CharID: CharID, Depth: Depth, Tags: PickerTags}
	// MatchOptions is the CREATE GAME dialog's "Fill open seats with bots" check box (every player copy).
	MatchOptions = Spec{What: "the bot check box", Source: "game/Data/Battlegrounds.snap",
		Rel: "game/Data/zz_MatchOptions.snap", MoviePath: "UI/Scaleform/Battlegrounds/MatchOptionsUI.gfx",
		Class: "BotCheckbox", CharID: 2000, Depth: 2000, Tags: MatchOptionsTags, MapList: true}
	// ChatRooms opens the chat rooms the server marks as open by default, once per login, minimised and without the
	// focus (every player copy).
	ChatRooms = Spec{What: "the chat rooms opened by default", Source: "game/Data/Global.snap",
		Rel: "game/Data/zz_Chat.snap", MoviePath: "UI/Scaleform/Global/Chat.gfx",
		Class: "AutoRooms", CharID: 2000, Depth: 2000, Tags: ChatRoomsTags}
	// AfterAction is the After Action Review's tabs: Scoreboard, Match Stats and Recent Games, the last two the
	// server's match history pages (every player copy; the setup sets WebHost to the copy's server).
	AfterAction = Spec{What: "the After Action Review's tabs", Source: "game/Data/Battlegrounds.snap",
		Rel: "game/Data/zz_AfterActionReview.snap", MoviePath: "UI/Scaleform/Battlegrounds/AfterActionReviewUI.gfx",
		Class: "AfterActionTabs", CharID: 2000, Depth: 2000, Tags: AfterActionTags, WebRoot: true}
	// MatchType is the play screen's Preferred Region: a dropdown of the server's regions (over the UI channel) in place
	// of the game's two region buttons and its "Match With All Regions" box (every player copy; the setup sets WebHost
	// to the copy's server, whose UI channel the archive names).
	MatchType = Spec{What: "the play screen's Preferred Region", Source: "game/Data/Battlegrounds.snap",
		Rel: "game/Data/zz_MatchType.snap", MoviePath: "UI/Scaleform/Battlegrounds/MatchTypeUI.gfx",
		Class: "RegionPicker", CharID: 2000, Depth: 2000, Tags: MatchTypeTags, Channel: true}
	// PVPLobby is the party lobby's Preferred Region: the player's own (over the UI channel, read-only) in place of the
	// game's region choice, whose pick the server doesn't read (every player copy; the setup sets WebHost to the
	// copy's server, whose UI channel the archive names).
	PVPLobby = Spec{What: "the party lobby's Preferred Region", Source: "game/Data/Battlegrounds.snap",
		Rel: "game/Data/zz_PVPLobby.snap", MoviePath: "UI/Scaleform/Battlegrounds/PVPLobbyUI.gfx",
		Class: "PartyRegion", CharID: 2000, Depth: 2000, Tags: PVPLobbyTags, Channel: true}
	// ItemShop is the item shop's inline refund: a badge on each slot whose purchase of this visit to the base can
	// be undone, and the shop's Sell turned into Refund for the full price there (every player copy; the server's
	// rule, the texts in localepatch.HUDLines). The same movie carries the class that puts the player's own item sets
	// into the shop's drop-down "Recommended Items" (ShopSets; it needs the exe patch shopsets and does nothing
	// without it).
	ItemShop = Spec{What: "the shop's inline refund", Source: "game/Data/HUD.snap",
		Rel: "game/Data/zz_ItemShop.snap", MoviePath: "UI/Scaleform/HUD/ItemShopUI.gfx",
		Class: "ShopRefund", CharID: 2000, Depth: 2000, Tags: ItemShopTags,
		More:  []Part{{Class: "ShopSets", CharID: 2001, Depth: 2001, Tags: ShopSetsTags}},
		Extra: []snap.File{{Name: RefundSettingsPath, Data: RefundSettings}}}
)

// defining are the tags whose first u16 is the character id they define (standard SWF and Scaleform's 1001-1009).
var defining = map[int]bool{2: true, 6: true, 7: true, 10: true, 11: true, 14: true, 20: true, 21: true, 22: true, 32: true,
	33: true, 34: true, 35: true, 36: true, 37: true, 39: true, 46: true, 48: true, 60: true, 75: true, 83: true, 84: true,
	87: true, 90: true, 91: true, 1001: true, 1003: true, 1005: true, 1006: true, 1007: true, 1008: true, 1009: true}

type tagPos struct{ code, at, start, end int }

var le = binary.LittleEndian

// tagsOf lists buf[pos:end]'s tags up to and including the first End tag.
func tagsOf(buf []byte, pos, end int) ([]tagPos, error) {
	var out []tagPos
	for pos < end {
		if pos+2 > end {
			return nil, fmt.Errorf("a tag header runs past its container at %#x", pos)
		}
		h := int(le.Uint16(buf[pos:]))
		code, ln, hdr := h>>6, h&0x3F, 2
		if ln == 0x3F {
			if pos+6 > end {
				return nil, fmt.Errorf("a long tag header runs past its container at %#x", pos)
			}
			ln, hdr = int(le.Uint32(buf[pos+2:])), 6
		}
		start := pos + hdr
		if ln < 0 || start+ln > end {
			return nil, fmt.Errorf("tag %d at %#x runs past its container", code, pos)
		}
		out = append(out, tagPos{code, pos, start, start + ln})
		pos = start + ln
		if code == 0 {
			break
		}
	}
	return out, nil
}

func cstringEnd(buf []byte, pos, end int) (int, error) {
	if pos > end {
		return 0, errors.New("a string past its tag")
	}
	i := bytes.IndexByte(buf[pos:end], 0)
	if i < 0 {
		return 0, errors.New("a string without its NUL")
	}
	return pos + i + 1, nil
}

type pair struct {
	id   int
	name string
}

// pairs reads a u16 count and (u16 id, NUL-terminated name) pairs.
func pairs(buf []byte, pos, end int) ([]pair, error) {
	if pos+2 > end {
		return nil, errors.New("a symbol list past its tag")
	}
	n := int(le.Uint16(buf[pos:]))
	pos += 2
	out := make([]pair, 0, n)
	for range n {
		if pos+2 > end {
			return nil, errors.New("a symbol list past its tag")
		}
		id := int(le.Uint16(buf[pos:]))
		next, err := cstringEnd(buf, pos+2, end)
		if err != nil {
			return nil, err
		}
		out = append(out, pair{id, string(buf[pos+2 : next-1])})
		pos = next
	}
	return out, nil
}

// scanned is what scan finds in a movie body.
type scanned struct {
	ids, depths map[int]bool
	names       map[string]bool
	firstShow   int // the root's first ShowFrame's offset, -1 for none
}

func scan(body []byte) (*scanned, error) {
	if len(body) < 1 {
		return nil, errors.New("an empty movie")
	}
	nbits := int(body[0] >> 3)
	pos := (5+4*nbits+7)/8 + 4
	if pos > len(body) {
		return nil, errors.New("the movie's header runs past its end")
	}
	s := &scanned{ids: map[int]bool{}, depths: map[int]bool{}, names: map[string]bool{}, firstShow: -1}
	var walk func(buf []byte, start, end int, root bool) error
	walk = func(buf []byte, start, end int, root bool) error {
		tags, err := tagsOf(buf, start, end)
		if err != nil {
			return err
		}
		for _, t := range tags {
			if defining[t.code] && t.end-t.start >= 2 {
				s.ids[int(le.Uint16(buf[t.start:]))] = true
			}
			switch t.code {
			case 39:
				if t.end-t.start >= 4 {
					if err := walk(buf, t.start+4, t.end, false); err != nil {
						return err
					}
				}
			case 56, 76: // ExportAssets, SymbolClass
				ps, err := pairs(buf, t.start, t.end)
				if err != nil {
					return err
				}
				for _, p := range ps {
					s.ids[p.id] = true
					s.names[p.name] = true
				}
			case 57, 71: // ImportAssets, ImportAssets2
				p, err := cstringEnd(buf, t.start, t.end)
				if err != nil {
					return err
				}
				if t.code == 71 {
					p += 2
				}
				ps, err := pairs(buf, p, t.end)
				if err != nil {
					return err
				}
				for _, q := range ps {
					s.ids[q.id] = true
				}
			}
			if root {
				switch {
				case t.code == 26 && t.end-t.start >= 3:
					s.depths[int(le.Uint16(buf[t.start+1:]))] = true
				case t.code == 70 && t.end-t.start >= 4:
					s.depths[int(le.Uint16(buf[t.start+2:]))] = true
				case t.code == 1 && s.firstShow < 0:
					s.firstShow = t.at
				}
			}
		}
		return nil
	}
	if err := walk(body, pos, len(body), true); err != nil {
		return nil, err
	}
	return s, nil
}

// ZlibStored is a zlib stream of stored deflate blocks (65,535 bytes each, the last one final), Adler-32 at the end.
func ZlibStored(data []byte) []byte {
	out := make([]byte, 0, len(data)+len(data)/0xFFFF*5+16)
	out = append(out, 0x78, 0x01)
	for i := 0; ; {
		n := min(len(data)-i, 0xFFFF)
		final := i+n >= len(data)
		var b byte
		if final {
			b = 1
		}
		out = append(out, b)
		out = le.AppendUint16(out, uint16(n))
		out = le.AppendUint16(out, uint16(n)^0xFFFF)
		out = append(out, data[i:i+n]...)
		i += n
		if final {
			break
		}
	}
	return binary.BigEndian.AppendUint32(out, adler32.Checksum(data))
}

// PatchMovie returns the login movie (a CFX file) with tags inserted before the root timeline's first ShowFrame (the
// server picker's checks; Spec.PatchMovie for another movie).
func PatchMovie(raw, tags []byte) ([]byte, error) {
	sp := Picker
	sp.Tags = tags
	return sp.PatchMovie(raw)
}

// PatchMovie returns the movie (a CFX file) with the spec's tags (every Part's, in order) inserted before the root
// timeline's first ShowFrame.
func (sp Spec) PatchMovie(raw []byte) ([]byte, error) {
	if len(raw) < 8 || (string(raw[:3]) != "CFX" && string(raw[:3]) != "CWS") {
		return nil, errors.New("not a compressed Scaleform movie (CFX)")
	}
	length := le.Uint32(raw[4:])
	zr, err := zlib.NewReader(bytes.NewReader(raw[8:]))
	if err != nil {
		return nil, fmt.Errorf("zlib: %v", err)
	}
	body, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("zlib: %v", err)
	}
	s, err := scan(body)
	if err != nil {
		return nil, err
	}
	var tags []byte
	for _, p := range sp.Parts() {
		switch {
		case s.names[p.Class]:
			return nil, fmt.Errorf("the movie has %s already (%s)", sp.What, p.Class)
		case s.ids[p.CharID]:
			return nil, fmt.Errorf("the movie uses character id %d", p.CharID)
		case s.depths[p.Depth]:
			return nil, fmt.Errorf("the movie uses depth %d on its root timeline", p.Depth)
		}
		tags = append(tags, p.Tags...)
	}
	if s.firstShow < 0 {
		return nil, errors.New("no ShowFrame on the root timeline")
	}
	nb := make([]byte, 0, len(body)+len(tags))
	nb = append(append(append(nb, body[:s.firstShow]...), tags...), body[s.firstShow:]...)
	out := append([]byte(nil), raw[:4]...)
	out = le.AppendUint32(out, length+uint32(len(tags)))
	return append(out, ZlibStored(nb)...), nil
}

// MapListPath is the create dialog's map list in zz_MatchOptions.snap, which client_ui/matchoptions/BotCheckbox.as
// reads as Battlegrounds/dgmaps.json (the game's file opener keeps only .json). The file (UTF-8, LF, tab-separated):
//
//	dawngate-maps	1
//	map	<tag>	<label>     a map besides The Dawngate that the copy has: its name tag, the dropdown's text
//	end
//
// Without a map line the dialog stays as the game made it (The Dawngate only). The text is padded with line ends to
// MapListSize and stored as Snappy literals only, so every list has the same layout and Start-Client's front can
// write the list of the server a login goes to into the archive in place while the game has it mounted
// (WriteMapList; maplist.go).
const MapListPath = "UI/Scaleform/Battlegrounds/dgmaps.json"

// Map is a map besides The Dawngate that a copy can have: its name tag (a custom game's name ends with ~#<Tag>,
// blaze.cutNameTags), its archive in game\Data, and the dropdown's text, the map's display name (the lobby's map line
// says the same, localepatch.LobbyLines; the browser and the lobby's title show the server's prefix, "[Pass] ").
type Map struct{ Tag, Archive, Label string }

// ExtraMaps are the maps the dialog can offer besides The Dawngate (re/scripts/patch_login_movie.py's EXTRA_MAPS).
// MM_Map_v3 is shown to players as Anshavar Pass; its tag, level and archive keep the internal name.
var ExtraMaps = []Map{{Tag: "mm", Archive: "zz_MM_Map_v3.snap", Label: "Anshavar Pass"}}

// CopyMaps returns the maps of ExtraMaps, then of folder (the maps folder's packages), whose archive is in the copy's
// game\Data folder dataDir.
func CopyMaps(dataDir string, folder ...Map) []Map {
	var out []Map
	for _, m := range append(append([]Map(nil), ExtraMaps...), folder...) {
		if fi, err := os.Stat(filepath.Join(dataDir, m.Archive)); err == nil && fi.Mode().IsRegular() {
			out = append(out, m)
		}
	}
	return out
}

// MapList returns the map list's bytes for maps: the text padded with line ends to MapListSize (maps that don't fit
// are left out; ExtraMaps' lines take a few dozen bytes).
func MapList(maps []Map) []byte {
	var b strings.Builder
	b.WriteString("dawngate-maps\t1\n")
	for _, m := range maps {
		line := "map\t" + m.Tag + "\t" + m.Label + "\n"
		if b.Len()+len(line)+len("end\n") > MapListSize {
			break
		}
		b.WriteString(line)
	}
	b.WriteString("end\n")
	return []byte(b.String() + strings.Repeat("\n", MapListSize-b.Len()))
}

// Build returns zz_ServerPicker.snap's bytes from the player's LoginScreen.snap.
func Build(loginSnap []byte) ([]byte, error) { return Picker.Build(loginSnap) }

// Build returns the added archive's bytes (Rel) from the player's own Source archive; a spec with a map list lists no
// map besides The Dawngate (BuildMaps).
func (sp Spec) Build(source []byte) ([]byte, error) { return sp.BuildMaps(source, nil) }

// BuildMaps returns the added archive's bytes (Rel) from the player's own Source archive, with the map list of maps
// when the spec has one (MapList; the setup passes CopyMaps of the copy) and the web root of WebHost when it has one.
func (sp Spec) BuildMaps(source []byte, maps []Map) ([]byte, error) {
	a, err := snap.Parse(source)
	if err != nil {
		return nil, err
	}
	for _, e := range a.Entries {
		if e.Name != sp.MoviePath {
			continue
		}
		raw, err := a.Read(e)
		if err != nil {
			return nil, err
		}
		movie, err := sp.PatchMovie(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", sp.MoviePath, err)
		}
		files := []snap.File{{Name: sp.MoviePath, Data: movie}}
		for _, m := range sp.Also {
			more, err := m.build(a)
			if err != nil {
				return nil, err
			}
			files = append(files, snap.File{Name: m.Path, Data: more})
		}
		if sp.MapList {
			files = append(files, snap.File{Name: MapListPath, Data: MapList(maps), Literals: true})
		}
		if sp.WebRoot {
			host := sp.WebHost
			if host == "" {
				host = DefaultWebHost
			}
			web, err := WebRootFile(host, WebPort)
			if err != nil {
				return nil, err
			}
			files = append(files, snap.File{Name: WebRootPath, Data: web})
		}
		if sp.Items {
			if sp.ItemList == nil {
				return nil, fmt.Errorf("%s: no item list", sp.What)
			}
			files = append(files, snap.File{Name: ItemsPath, Data: sp.ItemList})
		}
		if sp.Channel {
			host := sp.WebHost
			if host == "" {
				host = DefaultWebHost
			}
			channel, err := ChannelFile(host, ChannelPort)
			if err != nil {
				return nil, err
			}
			files = append(files, snap.File{Name: ChannelPath, Data: channel})
		}
		files = append(files, sp.Extra...)
		return snap.Pack(files), nil
	}
	return nil, fmt.Errorf("no %s in the archive", sp.MoviePath)
}

// build returns the movie of archive a patched with its classes.
func (m Movie) build(a *snap.Archive) ([]byte, error) {
	for _, e := range a.Entries {
		if e.Name != m.Path {
			continue
		}
		raw, err := a.Read(e)
		if err != nil {
			return nil, err
		}
		movie, err := m.spec().PatchMovie(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", m.Path, err)
		}
		return movie, nil
	}
	return nil, fmt.Errorf("no %s in the archive", m.Path)
}
