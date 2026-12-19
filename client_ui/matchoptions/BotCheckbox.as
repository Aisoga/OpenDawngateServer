// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// The CREATE GAME dialog's (Custom Game Setup) additions: the "Fill open seats with bots" check box and the map
// dropdown.
//
// The setup places this class on the dialog movie's root timeline with four added tags (the game's own bytecode stays
// as it is). It adds a check box from the movie's own library (CheckboxLabeled_new, the skin of Show Password) to the
// dialog, right-aligned on the line of "Map: The Dawngate". The box starts unticked: the game loads the movie anew for
// every CREATE GAME, and the class also unticks it whenever the dialog becomes the modal clip again.
//
// The map dropdown is the dialog's own (mcMapDropDown, which the game hides because it knows one map). The setup
// writes the maps this copy of the game has besides The Dawngate into the same added archive, as
// UI/Scaleform/Battlegrounds/dgmaps.json (a line format, read below). When the list names one, the class shows the
// dropdown on the map line with The Dawngate first and the listed maps after it; with none the dialog stays as the
// game made it (a click that leaves the list closed steps to the next map). The game's own code reads only the dropdown's first entry (it knows one map), so the class sets the
// dropdown back to that entry while the game reads the dialog and puts the pick back right after.
//
// Both tell the server through the game's name: when the player confirms (the Create button, or Enter in the name or
// password field) the name gets its markers at its end just before the game's own handler reads it (the game's C++
// reads the field at once, inside that handler), and the typed name is put back right after: the map's tag (~#sm for
// The Dawngate, ~#mm for Anshavar Pass; only while the dropdown shows) and ~#bots when the box is ticked. The server
// takes the markers off, shows the game as "[Pass] [Bots] <name>", plays it on that map (one it doesn't offer: its own)
// and fills the open seats with bots at the start. A name too long for the markers is cut so that name and markers
// fit the dialog's limit (the field's maxChars, which the game sets from its own maximum).
//
// The mod (MOD7, the UI contract notes' "The create dialog's mod (MOD7)"): the class opens the UI channel while the dialog
// shows (as the play screen's RegionPicker does) and asks custom.mods which mods this player may pick. With none, or
// no answer, nothing changes: the dialog looks as the game made it and its confirm goes straight to the game. With
// some, a "Mod:" line under the map line gets a dropdown of the dialog's own kind (None first, then the mods' titles),
// and the dialog's lower part (the button band, Create and Cancel) moves down by the line. A mod the picked map doesn't
// allow (the answer's maps, when it names them) is drawn grey with "(not on <map>)" and can't be picked. At confirm
// the class holds the game's confirm, names the pick with custom.setCreateOptions ("" for None, which clears a pick
// kept from before), waits for the server's echo of it and only then lets the game's confirm run; without an echo in
// MOD_ECHO_MS the dialog says the game is created without a mod and confirms after MOD_NOTE_MS. The server's texts are
// drawn with .text only (ui-channel.md "Security"); no name tag.
//
// A mod's own maps (MODMAPS): custom.mods names the maps a mod brings (ownMaps: {tag, name}). Such a mod is never
// greyed: picking it puts its maps into the map dropdown (after the maps it also allows; a mod played only on its own
// maps leaves only them) and picks its first map when the picked one isn't among them. Picking None or another mod
// takes them out again; when one of them was the picked map the dropdown goes back to The Dawngate with a note. A
// mod's map adds no tag to the name: the confirm names it with the mod (custom.setCreateOptions {mod, map}), and a map
// is only ever sent with its mod. When the copy lists no map besides The Dawngate the dropdown shows anyway once a
// mod brings maps (The Dawngate alone until one is picked).
//
// Build: re/scripts/build_picker.py build matchoptions (the Apache Flex SDK's mxmlc).
package {
    import flash.display.DisplayObject;
    import flash.display.DisplayObjectContainer;
    import flash.display.MovieClip;
    import flash.events.Event;
    import flash.events.IOErrorEvent;
    import flash.external.ExternalInterface;
    import flash.geom.Matrix;
    import flash.net.URLLoader;
    import flash.net.URLRequest;
    import flash.text.TextField;
    import flash.text.TextFieldAutoSize;
    import flash.text.TextFormat;
    import flash.utils.Dictionary;
    import flash.utils.getDefinitionByName;
    import flash.utils.getQualifiedClassName;
    import flash.utils.getTimer;

    import opendawngate.ServerChannel;

    public class BotCheckbox extends MovieClip {
        // The marker the server reads at the end of a custom game's name (the server's blaze.BotFillMarker).
        private static const MARKER:String = "~#bots";
        private static const LABEL:String = "Fill open seats with bots";
        // The game's GetMaxGameNameLength, should the field not tell.
        private static const MAX_NAME:int = 31;
        private static const PLACE_FRAMES:int = 12; // the box is placed again while its skin settles its size

        // The map list (the setup writes it into this movie's archive; the game's file opener keeps only .json):
        //     dawngate-maps	1
        //     map	<tag>	<label>       a map besides The Dawngate: its name tag (mm: ~#mm) and the dropdown's text
        //     end
        private static const MAPS_URL:String = "Battlegrounds/dgmaps.json";
        private static const MAPS_MAGIC:String = "dawngate-maps";
        // The Dawngate's tag, the dropdown's first entry.
        private static const FIRST_TAG:String = "sm";
        // The dialog's "Map:" (the game's own line, which it shows before the map's name).
        private static const MAP_KEY:String = "^FE_MatchOptions!0x0f31b981";
        private static const DROP_MIN_WIDTH:Number = 140;
        // The dropdown's own height (MOpt_DDMenu is 426 x 36): its label's text field is made for it, and the
        // component's constraints give the field what a lower box loses, which cut the label's lower part off.
        private static const DROP_HEIGHT:Number = 36;
        private static const DROP_GAP:Number = 8;
        private static const ROW_TEXT_SIZE:int = 13; // the list's rows (the renderer's own size is 12, the label's 14)
        private static const ARROW_FROM:Number = 0.5; // the dropdown's parts right of its middle are its arrow
        private static const BOX_WIDTH:Number = 165; // the bot box with its label, as it settles

        private var dlg:DisplayObjectContainer;
        private var nameIn:Object;
        private var pwIn:Object;
        private var okBtn:Object;
        private var box:Object;
        private var placeFrames:int = PLACE_FRAMES;
        private var wasModal:Boolean = false;
        private var saved:String = null; // the typed name while the field holds the marked one

        private var drop:Object;          // the dialog's mcMapDropDown, once the list names a map
        private var mapText:Object;       // the dialog's textFieldMap
        private var mapLabels:Array = null; // the dropdown's texts (null: the list not read yet, or no map in it)
        private var mapTags:Array = null;   // their tags, the same order (the list's maps)
        private var dropTags:Array = null;  // the dropdown's tags: The Dawngate's, then mapTags
        private var mapData:Object = null;  // the data provider the class gave the dropdown
        private var mapsRead:Boolean = false; // the list's load ended (read, or no list)
        private var baseItems:Array = null; // the dropdown's own rows (The Dawngate, the list's maps), without a mod's
        private var baseTags:Array = null;
        private var ownTags:Array = [];      // the picked mod's own maps' tags now in the dropdown (MODMAPS)
        private var savedIndex:int = -1;    // the pick while the dropdown shows the first entry for the game
        private var dropHooked:Boolean = false; // the click listeners are on the dropdown
        private var openAtPress:Boolean = false; // the list was open when the dropdown was pressed
        private var list:DisplayObjectContainer = null;            // the dropdown's open list (the game's popup)
        private var listHooked:Dictionary = new Dictionary(true);   // lists with our ADDED listener
        private var fixedTexts:Dictionary = new Dictionary(true);   // row text fields given the dialog's font
        private var arrowParts:Dictionary = new Dictionary(true);   // the arrow's parts: their own matrices
        private var dropRights:Dictionary = new Dictionary(true);   // each dropdown's right edge in its own coordinates (426)

        // ---- the mod (MOD7) ----
        private static const MOD_KEY:String = "Mod:";
        private static const MOD_NONE:String = "None";
        private static const MOD_ASK_MS:int = 8000;   // custom.mods' answer at most; later, the dialog stays as it is
        private static const MOD_ECHO_MS:int = 2000;  // custom.createOptions' echo at most (a round trip is 12-50 ms)
        private static const MOD_NOTE_MS:int = 1500;  // the no-answer note shows this long before the confirm
        private static const MOD_LINE:Number = 44;    // the mod line's height: the dialog's lower part moves down by it
        private static const NOTE_LINE:Number = 20;   // and by this while the note line under it holds a text
        private static const MAX_MODS:int = 16;
        private static const MAX_TITLE:int = 40;
        private static const MAX_OWN_MAPS:int = 16;
        private static const DIM:uint = 0x6E6E6E;     // a mod the picked map doesn't allow (the lobby's greyed look)
        private static const NOTE_COLOUR:uint = 0xA9A9A9;
        private var channel:ServerChannel = new ServerChannel();
        private var askSince:int = -1;      // the channel opened to ask custom.mods; -1 closed or answered
        private var mods:Array = null;      // the offered mods: {id, title, maps (Array of tags or null: every map)}
        private var modDrop:Object = null;  // our dropdown (MOpt_DDMenu, the map dropdown's kind)
        private var modData:Object = null;
        private var modLabel:TextField = null;
        private var modNote:TextField = null;
        private var modIndex:int = 0;       // the pick (0: None)
        private var modMapTag:String = null; // the map the rows were greyed for
        private var moved:Array = null;     // the dialog's parts below the map line: {o, y}
        private var grown:Array = null;     // its backgrounds: {o, h}
        private var shifted:Number = 0;
        private var pending:Boolean = false; // the confirm is held until the echo
        private var pendingMod:String = null;
        private var pendingMap:String = "";  // the mod's own map sent with it (MODMAPS; "" none)
        private var pendingSince:int = 0;
        private var confirmAt:int = -1;     // the held confirm goes on at this time (after the note)
        private var passing:Boolean = false; // our own confirm goes through the fold
        private var openList:Object = null;  // the dropdown whose list is open
        private var asserts:int = 0;
        private var quiet:Boolean = false;   // refreshRows sets the dropdown itself

        public function BotCheckbox() {
            super();
            mouseEnabled = false;
            mouseChildren = false;
            addEventListener(Event.ENTER_FRAME, onFrame);
            addEventListener(Event.REMOVED_FROM_STAGE, onGone);
            channel.on("hello", onHello);
            channel.on("custom.mods", onMods);
            channel.on("custom.createOptions", onEcho);
            loadMaps();
        }

        private function onFrame(e:Event):void {
            if (dlg == null && !hook()) {
                return;
            }
            if (saved != null || savedIndex >= 0) {
                restore(null); // a fold whose restore didn't run (the game's handler stopped the event)
            }
            feedMaps();
            modFrame();
            if (box == null) {
                return;
            }
            if (placeFrames > 0) {
                placeFrames--;
                place();
            }
            var modal:Boolean = isModal();
            if (modal && !wasModal) {
                box["selected"] = false;
            }
            wasModal = modal;
            var on:Boolean = Boolean(nameIn["enabled"]);
            if (Boolean(box["enabled"]) != on) {
                box["enabled"] = on;
            }
        }

        // hook finds the dialog's fields and buttons (root.mcMatchOptionsDialog) and adds the box and the listeners.
        private function hook():Boolean {
            var d:Object = null;
            try {
                d = root != null ? root["mcMatchOptionsDialog"] : null;
            } catch (err:Error) {
                d = null;
            }
            if (d == null || !(d is DisplayObjectContainer) || d["mcGameNameInput"] == null ||
                    d["mcPasswordInput"] == null || d["mcConfirmBtn"] == null) {
                return false;
            }
            dlg = DisplayObjectContainer(d);
            nameIn = d["mcGameNameInput"];
            pwIn = d["mcPasswordInput"];
            okBtn = d["mcConfirmBtn"];
            try {
                mapText = d["textFieldMap"];
            } catch (err:Error) {
                mapText = null;
            }
            try {
                var c:Class = getDefinitionByName("CheckboxLabeled_new") as Class;
                var b:Object = new c();
                b["label"] = LABEL;
                b["autoSize"] = "left";
                b["selected"] = false;
                dlg.addChild(DisplayObject(b));
                box = b;
                place();
            } catch (err:Error) {
                box = null; // no box: no bot marker (the map's tag still goes in)
            }
            // The game listens on the button and both fields at the target phase with priority 0: a capture-phase
            // listener on the dialog runs before it, one at priority -1000 on each target after it.
            dlg.addEventListener("buttonClick", foldBefore, true, 1000);
            dlg.addEventListener("IF_Submit", foldBefore, true, 1000);
            okBtn.addEventListener("buttonClick", restore, false, -1000);
            nameIn.addEventListener("IF_Submit", restore, false, -1000);
            pwIn.addEventListener("IF_Submit", restore, false, -1000);
            // the mod: ask the server which mods this player may pick (the channel stays open while the dialog shows)
            askSince = getTimer();
            channel.open(localName());
            try {
                d["mcCancelBtn"].addEventListener("buttonClick", onDialogEnd, false, -1000);
                d["mcCloseBtn"].addEventListener("buttonClick", onDialogEnd, false, -1000);
            } catch (err:Error) {
            }
            return true;
        }

        // place puts the box on the map line, its right end under the password field's.
        private function place():void {
            try {
                box["x"] = Number(pwIn["x"]) + Number(pwIn["width"]) - Number(box["width"]);
                box["y"] = mapText != null ? Number(mapText["y"]) : Number(pwIn["y"]) + Number(pwIn["height"]) + 8;
            } catch (err:Error) {
            }
        }

        private function isModal():Boolean {
            try {
                var fm:Object = getDefinitionByName("scaleform.gfx.FocusManager");
                return fm.getModalClip() == dlg;
            } catch (err:Error) {
            }
            return false;
        }

        // loadMaps reads the map list once (the setup writes it beside this movie, so it is always there).
        private function loadMaps():void {
            var l:URLLoader = new URLLoader();
            l.addEventListener(Event.COMPLETE, function (e:Event):void {
                parseMaps(String(l.data));
                mapsRead = true;
            });
            l.addEventListener(IOErrorEvent.IO_ERROR, function (e:Event):void {
                mapsRead = true;
            });
            try {
                l.load(new URLRequest(MAPS_URL));
            } catch (err:Error) {
            }
        }

        private function parseMaps(text:String):void {
            var lines:Array = text.split("\r").join("").split("\n");
            if (lines.length == 0 || String(lines[0]).split("\t")[0] != MAPS_MAGIC) {
                return;
            }
            var labels:Array = [];
            var tags:Array = [];
            var whole:Boolean = false;
            for (var i:int = 1; i < lines.length; i++) {
                var f:Array = String(lines[i]).split("\t");
                if (f[0] == "end") {
                    whole = true;
                    break;
                }
                if (f[0] == "map" && f.length >= 3 && String(f[1]).length > 0 && String(f[2]).length > 0) {
                    tags.push(String(f[1]));
                    labels.push(String(f[2]));
                }
            }
            if (whole && tags.length > 0) {
                mapTags = tags;
                mapLabels = labels;
            }
        }

        // feedMaps shows the dialog's dropdown with The Dawngate and the listed maps, once the game has filled it
        // (its OnShow gives it the game's own list and selects the first entry).
        private function feedMaps():void {
            if (mapLabels == null && mapsRead && bringsMaps()) {
                mapLabels = []; // MODMAPS: a mod brings maps, so the dropdown shows with The Dawngate alone
                mapTags = [];
            }
            if (mapLabels == null || dlg == null) {
                return;
            }
            if (drop == null) {
                try {
                    drop = dlg["mcMapDropDown"];
                } catch (err:Error) {
                    drop = null;
                }
                if (drop == null) {
                    mapLabels = null; // no dropdown: no map pick
                    return;
                }
            }
            try {
                var dp:Object = drop["dataProvider"];
                if (dp == null || dp == mapData) {
                    if (dp != null && Boolean(drop["enabled"]) != Boolean(nameIn["enabled"])) {
                        drop["enabled"] = Boolean(nameIn["enabled"]);
                    }
                    return; // not filled by the game yet, or ours already
                }
                var first:Object = dp.length > 0 ? dp[0] : null;
                if (first != null && !(first is String)) {
                    first = first.hasOwnProperty("label") ? first["label"] : null;
                }
                // objects, not strings: the game's list item renderer asks `"tooltip" in data`, which a string
                // fails ("Scaleform: Error: null")
                var items:Array = [{label: translate(first != null ? String(first) : "^labs_global!0x30000001")}];
                var tags:Array = [FIRST_TAG];
                for (var i:int = 0; i < mapLabels.length; i++) {
                    items.push({label: String(mapLabels[i])});
                    tags.push(String(mapTags[i]));
                }
                var dpc:Class = getDefinitionByName("scaleform.clik.data.DataProvider") as Class;
                var data:Object = new dpc(items);
                // the inspector's list linkages aren't in this movie; its own list and renderer are (no scroll bar:
                // every map shows)
                drop["dropdown"] = "MOpt_SList";
                drop["itemRenderer"] = "MOpt_ListItemSkinned";
                drop["scrollBar"] = "";
                drop["labelField"] = "label";
                drop["menuRowCount"] = items.length;
                drop["dataProvider"] = data;
                drop["selectedIndex"] = 0;
                mapData = data;
                dropTags = tags;
                baseItems = items.slice();
                baseTags = tags.slice();
                ownTags = [];
                if (mapText != null) {
                    mapText["text"] = translate(MAP_KEY);
                    // the map line's text field lies above the dropdown (the game placed it higher) and would take
                    // its clicks
                    mapText["mouseEnabled"] = false;
                }
                placeDrop();
                // above the dialog's other parts (its open list is the game's popup)
                dlg.setChildIndex(DisplayObject(drop), dlg.numChildren - 1);
                hookDrop();
                drop["visible"] = true;
            } catch (err:Error) {
                hideDrop();
            }
        }

        // placeDrop puts the dropdown on the map line after "Map:", up to the bot box (the game made it as wide as the
        // fields, 426 x 36: it is narrowed and keeps its height, centred on the line, which puts its label level with
        // "Map:"; keepArrow keeps the arrow at its own size).
        private function placeDrop():void {
            var x:Number = Number(pwIn["x"]) + 10;
            var mid:Number = Number(pwIn["y"]) + Number(pwIn["height"]) + 8 + DROP_HEIGHT / 2;
            if (mapText != null) {
                x = Number(mapText["x"]) + Number(mapText["textWidth"]) + DROP_GAP;
                mid = Number(mapText["y"]) + Number(mapText["height"]) / 2;
            }
            var right:Number = Number(pwIn["x"]) + Number(pwIn["width"]);
            if (box != null) {
                // the box's right end is the password field's; its width settles over a few frames (165 at the end)
                right -= Math.max(Number(box["width"]), BOX_WIDTH) + DROP_GAP;
            }
            drop["width"] = Math.max(right - x, DROP_MIN_WIDTH);
            drop["height"] = DROP_HEIGHT;
            drop["x"] = Math.round(x);
            drop["y"] = Math.round(mid - DROP_HEIGHT / 2);
        }

        // keepArrow keeps the dropdown's arrow (its button, the separator and the triangle at the right end) at its own
        // size: narrowing the component scales all of it in x, and the game's constraints counter-scale only the
        // label, which left the arrow at half its width. Each part right of the middle gets its own matrix scaled back
        // by 1 / scaleX about the component's right edge, so it looks as in the full-width dropdown. Run every frame:
        // the component applies its scale when it redraws, and a state change of its timeline may place a part anew.
        private function keepArrow(d:Object):void {
            try {
                var c:DisplayObjectContainer = DisplayObjectContainer(d);
                var sx:Number = Number(d["scaleX"]);
                if (!(sx > 0) || c.numChildren == 0) {
                    return;
                }
                if (dropRights[d] == undefined) {
                    var bg:DisplayObject = c.getChildAt(0); // the background, as wide as the component (426)
                    dropRights[d] = bg.getBounds(c).right;
                }
                var dropRight:Number = Number(dropRights[d]);
                for (var i:int = 1; i < c.numChildren; i++) {
                    var p:DisplayObject = c.getChildAt(i);
                    if (p is TextField) {
                        continue;
                    }
                    var own:Matrix = arrowParts[p] as Matrix;
                    if (own == null) {
                        own = p.transform.matrix; // a copy, as the timeline placed it
                        if (own.tx < dropRight * ARROW_FROM) {
                            continue;
                        }
                        arrowParts[p] = own;
                    }
                    var m:Matrix = own.clone();
                    m.a = own.a / sx;
                    m.c = own.c / sx;
                    m.tx = dropRight - (dropRight - own.tx) / sx;
                    var now:Matrix = p.transform.matrix;
                    if (Math.abs(now.a - m.a) > 0.0001 || Math.abs(now.c - m.c) > 0.0001 ||
                            Math.abs(now.tx - m.tx) > 0.01) {
                        p.transform.matrix = m;
                    }
                }
            } catch (err:Error) {
            }
        }

        // hookDrop adds the dropdown's click listeners once: should a click leave the list closed (the game couldn't
        // open it), the click steps to the next map instead, so the pick works without the list too.
        private function hookDrop():void {
            if (dropHooked) {
                return;
            }
            dropHooked = true;
            drop.addEventListener("mouseDown", onDropPress, false, 1000);
            drop.addEventListener("buttonClick", onDropClick, false, -1000);
            drop.addEventListener(Event.CHANGE, onMapChange, false, 0, true);
            try {
                drop["showDropdownSignal"].add(onListShown); // the game's DropdownMenu, at the end of its showDropdown
            } catch (err:Error) {
            }
            hookExitFrame();
        }

        private var exitHooked:Boolean = false;

        private function hookExitFrame():void {
            if (!exitHooked) {
                exitHooked = true;
                addEventListener(Event.EXIT_FRAME, onExitFrame);
            }
        }

        // The game's list item renderer (MOpt_ListItemSkinned) draws its rows in an "Arial" that this movie embeds
        // only for the glyphs of "textField": each row's text field gets the closed dropdown's own font instead (the
        // dialog's $Body2), before it draws. The renderer has a text field per state (up, over, down, ...), so every
        // text field added to the list is fixed as it comes (Event.ADDED), and once a frame while the list is open.
        private function onListShown(d:Object):void {
            openList = drop;
            listShown();
        }

        private function onModListShown(d:Object):void {
            openList = modDrop;
            listShown();
            greyRows();
        }

        private function listShown():void {
            list = findList();
            if (list == null) {
                return;
            }
            if (!listHooked[list]) {
                listHooked[list] = true;
                list.addEventListener(Event.ADDED, onListAdded);
            }
            try {
                list["validateNow"]();
            } catch (err:Error) {
            }
            fixTexts(DisplayObject(list));
        }

        private function onListAdded(e:Event):void {
            if (e.target is TextField) {
                fixText(TextField(e.target));
            }
        }

        private function onExitFrame(e:Event):void {
            if (dropShown()) {
                keepArrow(drop);
            }
            if (modShown()) {
                keepArrow(modDrop);
            }
            if (list != null && (dropOpen() || isOpen(modDrop))) {
                fixTexts(DisplayObject(list));
                if (openList == modDrop) {
                    greyRows();
                }
            }
        }

        // findList finds the open list: the game's popup of class MOpt_SList, below the stage.
        private function findList():DisplayObjectContainer {
            return stage != null ? findClass(stage, "MOpt_SList", 0) : null;
        }

        private function findClass(o:DisplayObjectContainer, name:String, depth:int):DisplayObjectContainer {
            if (depth > 12) {
                return null;
            }
            for (var i:int = o.numChildren - 1; i >= 0; i--) {
                var c:DisplayObject = null;
                try {
                    c = o.getChildAt(i);
                } catch (err:Error) {
                    c = null;
                }
                var cc:DisplayObjectContainer = c as DisplayObjectContainer;
                if (cc == null) {
                    continue;
                }
                if (cc.visible && getQualifiedClassName(cc) == name) {
                    return cc;
                }
                var hit:DisplayObjectContainer = findClass(cc, name, depth + 1);
                if (hit != null) {
                    return hit;
                }
            }
            return null;
        }

        private function fixTexts(o:DisplayObject):void {
            if (o is TextField) {
                fixText(TextField(o));
                return;
            }
            var c:DisplayObjectContainer = o as DisplayObjectContainer;
            if (c == null) {
                return;
            }
            for (var i:int = 0; i < c.numChildren; i++) {
                try {
                    fixTexts(c.getChildAt(i));
                } catch (err:Error) {
                }
            }
        }

        private function fixText(tf:TextField):void {
            if (fixedTexts[tf]) {
                return;
            }
            try {
                var src:Object = openList != null ? openList : (drop != null ? drop : modDrop);
                var fmt:TextFormat = TextField(src["textField"]).getTextFormat();
                fmt.size = ROW_TEXT_SIZE;
                tf.embedFonts = true;
                tf.defaultTextFormat = fmt;
                tf.setTextFormat(fmt);
                fixedTexts[tf] = true;
            } catch (err:Error) {
            }
        }

        private function dropOpen():Boolean {
            return isOpen(drop);
        }

        private static function isOpen(d:Object):Boolean {
            try {
                return d != null && Boolean(d.isOpen());
            } catch (err:Error) {
            }
            return false;
        }

        private function onDropPress(e:Event):void {
            openAtPress = dropShown() && dropOpen();
        }

        private function onDropClick(e:Event):void {
            if (!dropShown() || openAtPress || dropOpen() || !Boolean(drop["enabled"])) {
                return; // the list opened, or this click closed it
            }
            try {
                drop["selectedIndex"] = (int(drop["selectedIndex"]) + 1) % dropTags.length;
            } catch (err:Error) {
            }
        }

        private function hideDrop():void {
            try {
                if (drop != null) {
                    drop["visible"] = false;
                    drop["selectedIndex"] = 0;
                }
            } catch (err:Error) {
            }
            drop = null;
            mapLabels = null;
            mapData = null;
        }

        private function translate(key:String):String {
            if (key == null || key.charAt(0) != "^") {
                return key;
            }
            try {
                var common:Object = getDefinitionByName("maxis.constants.Common");
                var s:Object = common.LoadString(key, false);
                if (s != null && String(s).length > 0) {
                    return String(s);
                }
            } catch (err:Error) {
            }
            return key;
        }

        // dropShown is true while the dropdown shows our list.
        private function dropShown():Boolean {
            return drop != null && mapData != null && drop["dataProvider"] == mapData;
        }

        private function foldBefore(e:Event):void {
            if (e.target != okBtn && e.target != nameIn && e.target != pwIn) {
                return;
            }
            if (modShown() && !passing) {
                // the mod: the game's confirm waits until the server has the pick (holdConfirm lets it go on)
                e.stopImmediatePropagation();
                holdConfirm();
                return;
            }
            if (saved != null || savedIndex >= 0) {
                return;
            }
            var tag:String = "";
            if (dropShown()) {
                var i:int = int(drop["selectedIndex"]);
                if (i < 0 || i >= dropTags.length) {
                    i = 0;
                }
                // a mod's own map travels with the mod's pick (custom.setCreateOptions), never as a name tag
                tag = ownTags.indexOf(String(dropTags[i])) >= 0 ? "" : "~#" + String(dropTags[i]);
                if (i != 0) {
                    savedIndex = i;
                    drop["selectedIndex"] = 0; // the game knows one map: its index must be 0
                }
            }
            var t:String = String(nameIn["text"]);
            if (t.length == 0) {
                return; // nothing typed (the game's handler does nothing then)
            }
            var bots:String = "";
            if (box != null && box["selected"] && t.substr(t.length - MARKER.length) != MARKER) {
                bots = MARKER; // not when the marker was typed by hand
            }
            var add:String = tag + bots;
            if (add.length == 0) {
                return;
            }
            var max:int = int(nameIn["maxChars"]);
            if (max <= add.length) {
                max = MAX_NAME;
            }
            var keep:String = t;
            if (keep.length + add.length > max) {
                keep = keep.substr(0, max - add.length);
            }
            saved = t;
            nameIn["text"] = keep + add;
        }

        private function restore(e:Event):void {
            if (saved != null) {
                try {
                    nameIn["text"] = saved;
                } catch (err:Error) {
                }
                saved = null;
            }
            if (savedIndex >= 0) {
                try {
                    if (dropShown()) {
                        drop["selectedIndex"] = savedIndex;
                    }
                } catch (err:Error) {
                }
                savedIndex = -1;
            }
        }

        // ---- the mod (MOD7) ----

        private function say(s:String):void {
            if (asserts < 3) {
                asserts++;
                try {
                    ExternalInterface.call("Assert", "BotCheckbox: " + s);
                } catch (err:Error) {
                }
            }
        }

        // the local player's persona name, "" when unknown (RegionPicker's way: the chat's handler answers any movie)
        private function localName():String {
            try {
                var u:Object = ExternalInterface.call("MaxisChat.GetLocalUser");
                if (u != null && u.m_persona is String) {
                    var s:String = String(u.m_persona);
                    if (s.length == 0 || s.length > 64) {
                        return "";
                    }
                    for (var i:int = 0; i < s.length; i++) {
                        var c:int = s.charCodeAt(i);
                        if (!((c >= 48 && c <= 57) || (c >= 65 && c <= 90) || (c >= 97 && c <= 122) || c == 95 || c == 45)) {
                            return "";
                        }
                    }
                    return s;
                }
            } catch (err:Error) {
            }
            return "";
        }

        private function onHello(data:Object):void {
            if (askSince >= 0 && mods == null) {
                channel.call("custom.mods");
            }
        }

        private function onGone(e:Event):void {
            closeChannel();
        }

        private function onDialogEnd(e:Event):void {
            if (!pending && confirmAt < 0) {
                closeChannel();
            }
        }

        private function closeChannel():void {
            askSince = -1;
            channel.close();
        }

        // onMods takes custom.mods' answer: {mods: [{id, title, lines, maps}]}. Only the first answer counts.
        private function onMods(data:Object):void {
            if (mods != null || askSince < 0) {
                return;
            }
            askSince = -1;
            var got:Array = [];
            try {
                var list:Array = data != null ? data["mods"] as Array : null;
                for (var i:int = 0; list != null && i < list.length && got.length < MAX_MODS; i++) {
                    var m:Object = list[i];
                    if (m == null || !(m["id"] is String) || !(m["title"] is String) || String(m["id"]).length == 0) {
                        continue;
                    }
                    var maps:Array = null;
                    if (m["maps"] is Array) {
                        maps = [];
                        for (var j:int = 0; j < m["maps"].length; j++) {
                            if (m["maps"][j] is String) {
                                maps.push(String(m["maps"][j]));
                            }
                        }
                    }
                    var own:Array = [];
                    if (m["ownMaps"] is Array) {
                        for (var k:int = 0; k < m["ownMaps"].length && own.length < MAX_OWN_MAPS; k++) {
                            var o:Object = m["ownMaps"][k];
                            if (o != null && o["tag"] is String && o["name"] is String && String(o["tag"]).length > 0 &&
                                    String(o["name"]).length > 0) {
                                var n:String = String(o["name"]);
                                own.push({tag: String(o["tag"]), name: n.length > MAX_TITLE ? n.substr(0, MAX_TITLE) : n});
                            }
                        }
                    }
                    var t:String = String(m["title"]);
                    if (t.length == 0) {
                        t = String(m["id"]);
                    }
                    got.push({id: String(m["id"]), title: t.length > MAX_TITLE ? t.substr(0, MAX_TITLE) : t, maps: maps,
                        own: own});
                }
            } catch (err:Error) {
                got = [];
            }
            mods = got;
            if (got.length == 0) {
                closeChannel(); // nothing to offer: the dialog stays as the game made it
            }
        }

        // modFrame: the question's time limit, the mod line once the answer and the dialog are there, the held confirm
        private function modFrame():void {
            if (askSince >= 0 && mods == null && getTimer() - askSince > MOD_ASK_MS) {
                closeChannel();
                mods = [];
            }
            if (mods != null && mods.length > 0 && modDrop == null && !pending && confirmAt < 0) {
                buildMod();
            }
            if (modShown()) {
                placeMod();
                var tag:String = mapTag();
                if (tag != modMapTag) {
                    refreshRows(true);
                }
            }
            if (pending && getTimer() - pendingSince > MOD_ECHO_MS) {
                pending = false;
                setNote("No answer from the server: the game is created without a mod.");
                confirmAt = getTimer() + MOD_NOTE_MS;
            }
            if (confirmAt >= 0 && getTimer() >= confirmAt) {
                confirmAt = -1;
                passConfirm();
            }
        }

        private function modShown():Boolean {
            return modDrop != null && modData != null;
        }

        // buildMod adds the mod line: "Mod:" in the map line's own text style and a dropdown of the map dropdown's kind
        // (the movie's MOpt_DDMenu), and moves the dialog's lower part down by the line.
        private function buildMod():void {
            try {
                if (mapText == null) {
                    mods = [];
                    return;
                }
                // the parts below the map line (the button band, Create, Cancel) and the backgrounds behind all of it,
                // found before anything of ours is added
                var mapBottom:Number = Number(mapText["y"]) + Number(mapText["height"]);
                var okY:Number = Number(okBtn["y"]);
                moved = [];
                grown = [];
                for (var i:int = 0; i < dlg.numChildren; i++) {
                    var o:DisplayObject = dlg.getChildAt(i);
                    if (o == box || o == drop || o == mapText) {
                        continue;
                    }
                    if (o.y >= mapBottom) {
                        moved.push({o: o, y: o.y});
                    } else if (o.y <= 0 && o.y + o.height > okY) {
                        grown.push({o: o, h: o.height});
                    }
                }
                var c:Class = getDefinitionByName("MOpt_DDMenu") as Class;
                var d:Object = new c();
                d["dropdown"] = "MOpt_SList";
                d["itemRenderer"] = "MOpt_ListItemSkinned";
                d["scrollBar"] = "";
                d["labelField"] = "label";
                d["menuDirection"] = "down";
                var tf:TextFormat = TextField(mapText).getTextFormat();
                var lab:TextField = new TextField();
                lab.embedFonts = TextField(mapText).embedFonts;
                lab.antiAliasType = TextField(mapText).antiAliasType;
                lab.defaultTextFormat = tf;
                lab.selectable = false;
                lab.mouseEnabled = false;
                lab.autoSize = TextFieldAutoSize.LEFT;
                lab.text = MOD_KEY;
                var note:TextField = new TextField();
                note.embedFonts = lab.embedFonts;
                note.antiAliasType = lab.antiAliasType;
                var nf:TextFormat = TextField(mapText).getTextFormat();
                nf.color = NOTE_COLOUR;
                note.defaultTextFormat = nf;
                note.selectable = false;
                note.mouseEnabled = false;
                note.autoSize = TextFieldAutoSize.LEFT;
                note.text = "";
                dlg.addChild(lab);
                dlg.addChild(note);
                dlg.addChild(DisplayObject(d));
                modLabel = lab;
                modNote = note;
                modDrop = d;
                modIndex = 0;
                refreshRows(false);
                d["selectedIndex"] = 0;
                d.addEventListener(Event.CHANGE, onModChange, false, 0, true);
                try {
                    d["showDropdownSignal"].add(onModListShown);
                } catch (err:Error) {
                }
                hookExitFrame();
                shiftTo(MOD_LINE);
                placeMod();
                // the map dropdown above ours, ours above the rest (their open lists are the game's popups)
                dlg.setChildIndex(DisplayObject(d), dlg.numChildren - 1);
                if (dropShown()) {
                    dlg.setChildIndex(DisplayObject(drop), dlg.numChildren - 1);
                }
            } catch (err:Error) {
                say("mod line: " + err.message);
                dropMod();
            }
        }

        // dropMod takes the mod line away again (something failed): the dialog as the game made it
        private function dropMod():void {
            try {
                for each (var p:Object in [modLabel, modNote, modDrop]) {
                    if (p != null && DisplayObject(p).parent == dlg) {
                        dlg.removeChild(DisplayObject(p));
                    }
                }
            } catch (err:Error) {
            }
            shiftTo(0);
            modDrop = null;
            modData = null;
            modLabel = null;
            modNote = null;
            mods = [];
            closeChannel();
        }

        // shiftTo moves the dialog's lower part down by dy from where the game placed it and grows its backgrounds
        private function shiftTo(dy:Number):void {
            if (dy == shifted || moved == null) {
                return;
            }
            try {
                for each (var m:Object in moved) {
                    DisplayObject(m.o).y = Number(m.y) + dy;
                }
                for each (var g:Object in grown) {
                    DisplayObject(g.o).height = Number(g.h) + dy;
                }
                shifted = dy;
            } catch (err:Error) {
            }
        }

        // placeMod puts "Mod:" under "Map:" and the dropdown after it, as wide as up to the fields' right end (where the
        // map dropdown starts, when it shows, so the two line up); the note line under it.
        private function placeMod():void {
            var x:Number = Number(mapText["x"]);
            var y:Number = Number(mapText["y"]) + MOD_LINE;
            if (modLabel.x != x || modLabel.y != y) {
                modLabel.x = x;
                modLabel.y = y;
            }
            var dx:Number = x + modLabel.textWidth + DROP_GAP;
            if (dropShown()) {
                dx = Math.max(dx, Number(drop["x"]));
            }
            var right:Number = Number(pwIn["x"]) + Number(pwIn["width"]);
            var w:Number = Math.max(right - dx, DROP_MIN_WIDTH);
            var dy:Number = Math.round(y + modLabel.height / 2 - DROP_HEIGHT / 2);
            if (Number(modDrop["x"]) != Math.round(dx) || Number(modDrop["y"]) != dy || Math.abs(Number(modDrop["width"]) - w) > 0.5) {
                modDrop["width"] = w;
                modDrop["height"] = DROP_HEIGHT;
                modDrop["x"] = Math.round(dx);
                modDrop["y"] = dy;
            }
            var ny:Number = dy + DROP_HEIGHT + 2;
            if (modNote.x != x || modNote.y != ny) {
                modNote.x = x;
                modNote.y = ny;
            }
            var on:Boolean = Boolean(nameIn["enabled"]) && !pending && confirmAt < 0;
            if (Boolean(modDrop["enabled"]) != on) {
                modDrop["enabled"] = on;
            }
        }

        private function setNote(s:String):void {
            if (modNote == null) {
                return;
            }
            modNote.text = s;
            shiftTo(s.length > 0 ? MOD_LINE + NOTE_LINE : MOD_LINE);
        }

        // mapTag is the picked map's tag (The Dawngate's when the dialog shows no map dropdown)
        private function mapTag():String {
            if (dropShown()) {
                var i:int = int(drop["selectedIndex"]);
                if (i >= 0 && i < dropTags.length) {
                    return String(dropTags[i]);
                }
            }
            return FIRST_TAG;
        }

        private function mapName():String {
            try {
                if (dropShown()) {
                    var i:int = int(drop["selectedIndex"]);
                    return String(mapData[i]["label"]);
                }
            } catch (err:Error) {
            }
            return "this map";
        }

        // allowed: the mod may be played on the picked map (a server that names no maps allows every one); a mod that
        // brings maps always, while the map dropdown shows (picking it picks one of its maps when needed)
        private function allowed(m:Object, tag:String):Boolean {
            if (hasOwn(m) && dropShown()) {
                return true;
            }
            var maps:Array = m.maps as Array;
            return maps == null || maps.indexOf(tag) >= 0;
        }

        private static function hasOwn(m:Object):Boolean {
            return m != null && m.own is Array && (m.own as Array).length > 0;
        }

        // bringsMaps: one of the offered mods brings maps
        private function bringsMaps():Boolean {
            for each (var m:Object in mods) {
                if (hasOwn(m)) {
                    return true;
                }
            }
            return false;
        }

        // setMapRows gives the map dropdown its rows for the picked mod m (null: none; MODMAPS): a mod that brings maps
        // gets the dropdown's own rows it allows and then its maps; any other the dropdown's own rows. The picked map
        // stays when it is among the new rows, else the first row is picked: then a mod's map that was picked is named
        // in the note ("<map> is played only with <mod>"), unless m is the one that brings the new rows.
        private function setMapRows(m:Object):void {
            if (!dropShown() || baseItems == null) {
                return;
            }
            var items:Array = [];
            var tags:Array = [];
            var own:Array = [];
            var i:int;
            if (hasOwn(m)) {
                var maps:Array = m.maps as Array;
                for (i = 0; i < baseTags.length; i++) {
                    if (maps == null || maps.indexOf(String(baseTags[i])) >= 0) {
                        items.push({label: baseItems[i].label});
                        tags.push(baseTags[i]);
                    }
                }
                for each (var o:Object in m.own) {
                    if (tags.indexOf(o.tag) < 0) {
                        items.push({label: o.name});
                        tags.push(o.tag);
                        own.push(o.tag);
                    }
                }
            } else {
                for (i = 0; i < baseTags.length; i++) {
                    items.push({label: baseItems[i].label});
                    tags.push(baseTags[i]);
                }
            }
            if (tags.join("\t") == dropTags.join("\t")) {
                ownTags = own;
                return;
            }
            var was:String = mapTag();
            var wasName:String = mapName();
            var wasOwn:Boolean = ownTags.indexOf(was) >= 0;
            var whose:String = null;
            for each (var w:Object in mods) {
                if (hasOwn(w) && wasOwn) {
                    for each (var wo:Object in w.own) {
                        if (wo.tag == was) {
                            whose = w.title;
                        }
                    }
                }
            }
            var keep:int = tags.indexOf(was);
            quiet = true;
            try {
                var dpc:Class = getDefinitionByName("scaleform.clik.data.DataProvider") as Class;
                var data:Object = new dpc(items);
                drop["menuRowCount"] = items.length;
                drop["dataProvider"] = data;
                mapData = data;
                dropTags = tags;
                ownTags = own;
                drop["selectedIndex"] = keep >= 0 ? keep : 0;
            } catch (err:Error) {
                say("map rows: " + err.message);
            }
            quiet = false;
            if (keep < 0 && wasOwn && whose != null && !hasOwn(m)) {
                setNote(wasName + " is played only with " + whose + ": " + mapName() + " is picked.");
            }
        }

        // refreshRows gives the dropdown its rows for the picked map: None, then each mod, those the map doesn't allow
        // with "(not on <map>)" (and grey while the list shows). A pick the map no longer allows goes back to None.
        private function refreshRows(mapChanged:Boolean):void {
            var tag:String = mapTag();
            modMapTag = tag;
            var items:Array = [{label: MOD_NONE, off: false}];
            for each (var m:Object in mods) {
                var ok:Boolean = allowed(m, tag);
                items.push({label: ok ? m.title : m.title + " (not on " + mapName() + ")", off: !ok});
            }
            quiet = true;
            try {
                var dpc:Class = getDefinitionByName("scaleform.clik.data.DataProvider") as Class;
                var data:Object = new dpc(items);
                modDrop["menuRowCount"] = items.length;
                modDrop["dataProvider"] = data;
                modData = data;
                var keep:int = modIndex;
                if (keep > 0 && Boolean(items[keep].off)) {
                    setNote(String(mods[keep - 1].title) + " isn't played on " + mapName() + ": no mod picked.");
                    keep = 0;
                    modIndex = 0;
                    modDrop["selectedIndex"] = 0;
                    quiet = false;
                    setMapRows(null);
                    quiet = true;
                } else if (mapChanged) {
                    setNote("");
                }
                modIndex = keep;
                modDrop["selectedIndex"] = keep;
            } catch (err:Error) {
                say("mod rows: " + err.message);
            }
            quiet = false;
        }

        private function onMapChange(e:Event):void {
            if (quiet || savedIndex >= 0) {
                return; // our own change (setMapRows), or the fold showing the game its entry
            }
            if (modShown() && mapTag() != modMapTag) {
                refreshRows(true);
            }
        }

        private function onModChange(e:Event):void {
            if (!modShown() || quiet) {
                return;
            }
            var i:int = int(modDrop["selectedIndex"]);
            if (i < 0 || i >= modData.length) {
                return;
            }
            if (Boolean(modData[i].off)) {
                setNote(String(mods[i - 1].title) + " isn't played on " + mapName() + ".");
                modDrop["selectedIndex"] = modIndex; // a grey row can't be picked
                return;
            }
            modIndex = i;
            setNote("");
            setMapRows(i > 0 ? mods[i - 1] : null); // MODMAPS: its own maps in the map dropdown, or out again
            if (mapTag() != modMapTag) {
                refreshRows(false);
            }
        }

        // greyRows draws the open list's rows of mods the map doesn't allow in the dimmed grey (each row's renderer
        // holds its item as `data`; the renderer has a text field per state)
        private function greyRows():void {
            if (list == null) {
                return;
            }
            greyIn(DisplayObject(list), null, 0);
        }

        private function greyIn(o:DisplayObject, item:Object, depth:int):void {
            if (depth > 8) {
                return;
            }
            if (item == null) {
                try {
                    if (o.hasOwnProperty("data") && o["data"] != null && o["data"].hasOwnProperty("off")) {
                        item = o["data"];
                    }
                } catch (err:Error) {
                }
            }
            if (o is TextField) {
                if (item != null && Boolean(item.off) && TextField(o).textColor != DIM) {
                    TextField(o).textColor = DIM;
                }
                return;
            }
            var c:DisplayObjectContainer = o as DisplayObjectContainer;
            if (c == null) {
                return;
            }
            for (var i:int = 0; i < c.numChildren; i++) {
                try {
                    greyIn(c.getChildAt(i), item, depth + 1);
                } catch (err:Error) {
                }
            }
        }

        // holdConfirm names the pick to the server ("" for None: it also clears a pick kept from before) and waits for
        // the echo; the game's confirm goes on in onEcho, or after the note when no echo comes
        private function holdConfirm():void {
            if (pending || confirmAt >= 0) {
                return;
            }
            if (String(nameIn["text"]).length == 0 || !Boolean(okBtn["enabled"])) {
                return; // the game's confirm would do nothing either
            }
            var i:int = int(modDrop["selectedIndex"]);
            var id:String = i > 0 && i <= mods.length && !Boolean(modData[i].off) ? String(mods[i - 1].id) : "";
            // MODMAPS: the picked map when it is one of this mod's own; never a map without its mod
            var mp:String = id != "" && ownTags.indexOf(mapTag()) >= 0 ? mapTag() : "";
            pending = true;
            pendingMod = id;
            pendingMap = mp;
            pendingSince = getTimer();
            if (isOpen(modDrop)) {
                try {
                    modDrop.close();
                } catch (err:Error) {
                }
            }
            if (!channel.call("custom.setCreateOptions", {mod: id, map: mp})) {
                pendingSince = getTimer() - MOD_ECHO_MS - 1; // no channel: the note and the confirm at once
            }
        }

        // onEcho: the server keeps our pick; anything else (a refused pick: the state as it was) asks for none
        private function onEcho(data:Object):void {
            if (!pending) {
                return;
            }
            var got:String = data != null && data["mod"] is String ? String(data["mod"]) : null;
            var gotMap:String = data != null && data["map"] is String ? String(data["map"]) : "";
            if (got == pendingMod && gotMap == pendingMap) {
                pending = false;
                if (got == "" && modIndex > 0) {
                    setNote("The server refused the mod: the game is created without it.");
                    confirmAt = getTimer() + MOD_NOTE_MS;
                } else {
                    passConfirm();
                }
                return;
            }
            if (pendingMod != "") {
                pendingMod = "";
                pendingMap = "";
                pendingSince = getTimer();
                channel.call("custom.setCreateOptions", {mod: "", map: ""});
            }
        }

        // passConfirm lets the game's confirm run (through BOTBOX's fold for the name's markers): a click of Create
        private function passConfirm():void {
            closeChannel();
            passing = true;
            try {
                var be:Class = getDefinitionByName("scaleform.clik.events.ButtonEvent") as Class;
                okBtn.dispatchEvent(new be("buttonClick", true, false));
            } catch (err:Error) {
                say("confirm: " + err.message);
            }
            passing = false;
        }
    }
}
