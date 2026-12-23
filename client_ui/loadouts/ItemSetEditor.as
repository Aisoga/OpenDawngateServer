// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// The Loadouts screen's third tab, "Items": the player's own item sets for the in-match shop, up to five per shaper.
//
// The setup places this class on the Loadouts movie's root timeline beside LoadoutShapers (the game's own bytecode stays
// as it is). The movie's root is the screen itself (maxis.Perks); the game loads the movie anew each time the screen
// opens. The sets, the calls to the server and an unsaved set live in ItemSets (client_ui/itemsets/ItemSets.as, in the
// front end's code movie). Without it, without the sets (an older server doesn't answer) or without the item list the
// class adds no tab and changes nothing on the screen.
//
// How the tab sits in the screen: on it the screen's own list, board, summary and buttons are hidden (visible = false,
// held each frame, since the game shows some of them again by itself) and our layer stands in their place, built from
// the movie's own symbols at the places of the pictures the design was approved with. The game
// isn't told: a loadout that isn't saved stays as it is, and the game's own click on Spiritstones or Sparks fills its
// list again as it always does. Windows, list bar, board background and summary window stay the game's.
//
// The set itself with its limits and Undo is ItemSetDoc, the item list ItemSetData. A question or an error uses the
// game's own window, with the texts of its question about a loadout.
//
// The shaper: LoadoutShapers' choice is taken over when it changed since the tab last saw it, and a pick here is passed
// on to it unless it stands on "All shapers" or the loadout has unsaved changes (its click would ask about them).
package {
    import flash.display.Bitmap;
    import flash.display.DisplayObject;
    import flash.display.DisplayObjectContainer;
    import flash.display.Graphics;
    import flash.display.Loader;
    import flash.display.MovieClip;
    import flash.display.Shape;
    import flash.display.Sprite;
    import flash.display.Stage;
    import flash.events.Event;
    import flash.events.FocusEvent;
    import flash.events.IOErrorEvent;
    import flash.events.MouseEvent;
    import flash.external.ExternalInterface;
    import flash.filters.ColorMatrixFilter;
    import flash.filters.GlowFilter;
    import flash.geom.ColorTransform;
    import flash.geom.Rectangle;
    import flash.net.URLLoader;
    import flash.net.URLRequest;
    import flash.text.TextField;
    import flash.text.TextFieldAutoSize;
    import flash.text.TextFormat;
    import flash.utils.getDefinitionByName;
    import flash.utils.getQualifiedClassName;
    import flash.utils.getTimer;

    public class ItemSetEditor extends MovieClip {
        private static const SETS:String = "ItemSets";
        private static const SHAPERS_CLASS:String = "LoadoutShapers";
        private static const COMMON:String = "maxis.constants.Common";
        private static const HELPERS:String = "maxis.ToolTipHelpers";
        private static const FOCUS:String = "scaleform.clik.managers.FocusHandler";
        private static const CLICK:String = "buttonClick";   // scaleform.clik.events.ButtonEvent
        private static const PRESS:String = "buttonPress";
        private static const SUBMIT:String = "IF_Submit";    // maxis.controls.InputField
        private static const ESCAPE:String = "IF_Escape";
        private static const TEXTS:String = "^loadoutsUI!0x000001";  // 00 title, 01 text, 02 save, 03 discard

        private static const SLOTS:int = 5;
        private static const SETS_WAIT:int = 300;   // frames without ItemSets until the log says so
        private static const DOUBLE_MS:int = 400;
        private static const DRAG_FROM:Number = 4;
        private static const NOTE_FRAMES:int = 30;
        private static const MAX_ASSERTS:int = 6;

        private static const MISC:String = "UI/Icons/Misc/textures/";
        private static const VIM:String = "UI/Scaleform/HUD/ItemShopUI_I12.dds";
        private static const VIM_X:Number = 346, VIM_Y:Number = 978, VIM_SIZE:Number = 20;

        // the places, in the movie's units (1366 x 768)
        private static const TAB_X:Number = 9, TAB_Y:Number = 6, TAB_W:Number = 100, TAB_STEP:Number = 101;
        private static const MODE_X:Number = 315, MODE_Y:Number = 6;
        private static const LIST_X:Number = 12, LIST_Y:Number = 38.5, LIST_W:Number = 436, LIST_END:Number = 567.5;
        private static const LIST_TOP:Number = 40.8;    // the window's frame ends here
        private static const HEAD_H:Number = 30, ROW_H:Number = 44, BAR_H:Number = 31;
        private static const FILTER_H:Number = 132, COLUMN:Number = 145;
        private static const NAME_X:Number = 477, NAME_Y:Number = 2;
        private static const BOX_X:Number = 761, BOX_Y:Number = 3, BOX_W:Number = 264, BOX_H:Number = 26;
        private static const BOX_COLUMNS:int = 3, BOX_COL_W:Number = 194, BOX_ROW_H:Number = 27, BOX_PAD:Number = 10;
        private static const SETS_X:Number = 1041, SETS_Y:Number = 3, SET_W:Number = 26;
        private static const STAR_X:Number = 1183, STAR_Y:Number = 3;
        private static const MID_X:Number = 480, MID_Y:Number = 33, MID_W:Number = 536;
        private static const ROW_X:Number = 484, ROW_Y:Number = 37, ROW_W:Number = 528;
        private static const GROUP_H:Number = 88, SLOT_DY:Number = 33, SLOT:Number = 46, PITCH:Number = 48;
        private static const ICON:Number = 40, IN_ROW:int = 11;
        private static const HELD_X:Number = 6, HELD_Y:Number = 15; // the dragged icon's middle from the pointer: the place shows
        private static const FOOT_Y:Number = 535;
        private static const SIDE_X:Number = 1036, SIDE_W:Number = 290, SIDE_TOP:Number = 62, SIDE_END:Number = 446;
        private static const SIDE_ROW:Number = 38;      // the route's closest rows

        private static const WHITE:uint = 0xFFFFFF, GREY:uint = 0xBFBFBF, WARM:uint = 0xECDDCA, OFF:uint = 0x787878;
        private static const GREEN:uint = 0x5DB85D;

        // the screen's parts that are hidden on the tab; the game's own click on a tab sets the last three itself
        private static const HIDDEN:Array = ["mcPerksScrollContainer", "mcListScrollBar", "mcCb1", "mcStoreLabel",
            "mcSummary", "mcSummaryScrollBar", "mcLoadoutList", "mcLoadoutField", "mcSaveBtn", "mcEraseBtn",
            "mcUndoBtn", "mcRedoBtn", "mcCb0", "mcTopHeader", "mcBotHeader"];
        private static const GAME_SHOWS:int = 3;

        private var screen:Object = null;       // maxis.Perks
        private var api:Object = null;          // the class ItemSets
        private var data:ItemSetData = null;
        private var dataFailed:Boolean = false;
        private var frames:int = 0;
        private var asserts:int = 0;
        private var ended:Boolean = false;
        private var errors:int = 0;

        private var tab:Object = null;          // our PerksListToggle
        private var on:Boolean = false;         // the tab is open
        private var gameTab:Object = null;      // the toggle that was selected before
        private var hidden:Array = [];          // [{o, was}]
        private var oldTitle:String = "";
        private var layer:Sprite = null;

        // the set on show
        private var at:int = -1;                // the shaper, in ItemSetData.SHAPERS
        private var slot:int = 1;
        private var slotOf:Object = {};         // shaper -> the slot last open
        private var doc:ItemSetDoc = null;      // null until the server sent the recommended items
        private var base:Object = null;         // what the set is without the player's changes: the saved set, or the copy
        private var version:int = -1;
        private var sel:Object = null;          // {item, g, i}; g -1: an item of the list
        private var lastGroup:int = 0;
        private var noteIn:int = 0;
        private var save:Object = null;         // {id, set, then}: a save under way
        private var starId:int = 0;
        private var popup:Object = null;

        // the list
        private var filterBtn:Object = null;
        private var filterBox:Sprite = null;
        private var checks:Array = [];          // [{box, tag}]
        private var ticked:Array = [];
        private var listHit:Sprite = null;
        private var listBox:Sprite = null;
        private var listMask:Sprite = null;
        private var lines:Array = [];           // [{y, h, item | section, icon, sprite}]
        private var listH:Number = 0;
        private var topBar:Object = null;
        private var botBar:Object = null;
        private var barKey:String = "";
        private var bar:Object = null;          // the scroll bar
        private var pos:Number = 0;
        private var target:Number = 0;
        private var easing:Boolean = false;
        private var overList:Boolean = false;
        private var overLine:Object = null;
        private var lastPress:String = "";
        private var lastPressAt:int = 0;

        // the middle
        private var nameIn:Object = null;
        private var nameBefore:String = null;   // the name when the typing began; null: not typing
        private var nameNew:Boolean = false;    // no letter was typed yet
        private var tiles:Array = [];
        private var star:Sprite = null;
        private var starIcon:Sprite = null;
        private var starText:TextField = null;
        private var starTip:Object = null;
        private var boardHit:Sprite = null;
        private var boardBox:Sprite = null;
        private var bars:Array = [];            // [{bar, text, pencil}] per heading
        private var cells:Array = [];           // [{sprite, icon, path}]
        private var icons:Object = {};          // the board's icons not in use, by path
        private var selMark:Object = null;
        private var dropMark:Shape = null;
        private var addBtn:Object = null;
        private var countText:TextField = null;
        private var headIn:Object = null;       // the field that renames a heading, on the stage while headAt >= 0
        private var headAt:int = -1;
        private var headFocus:int = 0;
        private var drag:Object = null;         // {item, g, i, x, y, line, live, pic, to, place, ok}

        // the shaper drop-down
        private var box:Sprite = null;
        private var boxText:TextField = null;
        private var boxOver:Boolean = false;
        private var boxList:Sprite = null;

        // the right side
        private var side:Sprite = null;
        private var sideBar:Object = null;
        private var sideOver:Number = 0;        // how much of the details lies under the panel's end
        private var costNum:TextField = null;
        private var costVim:Sprite = null;
        private var buttons:Array = [];         // Save, Clear, Undo, Redo

        public function ItemSetEditor() {
            super();
            mouseEnabled = false;
            mouseChildren = false;
            addEventListener(Event.ENTER_FRAME, onFrame, false, 0, false);
            addEventListener(Event.REMOVED_FROM_STAGE, onGone, false, 0, false);
            var ld:URLLoader = new URLLoader();
            ld.addEventListener(Event.COMPLETE, function (e:Event):void {
                try {
                    data = ItemSetData.parse(String(ld.data));
                } catch (err:Error) {
                }
                dataFailed = data == null;
            }, false, 0, false);
            ld.addEventListener(IOErrorEvent.IO_ERROR, function (e:Event):void { dataFailed = true; }, false, 0, false);
            try {
                ld.load(new URLRequest(ItemSetData.FILE));
            } catch (err:Error) {
                dataFailed = true;
            }
        }

        // ---- the frame ----

        private function say(s:String):void {
            if (asserts >= MAX_ASSERTS) {
                return;
            }
            asserts++;
            try {
                ExternalInterface.call("Assert", "ItemSetEditor: " + s);
            } catch (e:Error) {
            }
        }

        // an error of ours: the first ones are only told; when they go on, the tab goes and the screen is the game's
        private function fail(where:String, err:Error):void {
            say(where + ": " + err.message);
            if (++errors < MAX_ASSERTS) {
                return;
            }
            ended = true;
            try {
                keepNote();
                if (on) {
                    leave();
                    gameTab.dispatchEvent(new (getDefinitionByName("scaleform.clik.events.ButtonEvent") as Class)(CLICK));
                }
                if (tab != null) {
                    tab.visible = false;
                }
            } catch (e:Error) {
            }
        }

        private function onFrame(e:Event):void {
            if (ended) {
                return;
            }
            try {
                if (tab == null) {
                    start();
                } else if (on) {
                    tick();
                }
            } catch (err:Error) {
                if (tab == null) {
                    ended = true; // no tab: the screen is as the game made it
                    say("start: " + err.message);
                } else {
                    fail("frame", err);
                }
            }
        }

        private function start():void {
            var r:Object = parent;
            if (dataFailed || r == null || r.mcGemsToggle == null || r.LoadoutsData == null || !("mcStoreLabel" in r) ||
                r.mcStoreLabel == null) {
                return; // the screen isn't ready, or there's no item list
            }
            frames++;
            if (api == null) {
                api = findSets();
                if (api == null) {
                    if (frames == SETS_WAIT) {
                        say("ItemSets not found");
                        ended = true;
                    }
                    return;
                }
                api.wake();
            }
            if (data == null || !api.known) {
                return;
            }
            api.debug = data.debug;
            screen = r;
            addTab();
        }

        // the class of the front end's code movie; the log says once in a login which way it was found
        private function findSets():Object {
            var c:Object = null;
            var way:String = "by its name";
            try {
                c = getDefinitionByName(SETS);
            } catch (err:Error) {
            }
            if (c == null && stage != null) {
                way = "on the stage";
                c = onStage(stage, 5);
            }
            if (c != null && c.kept("found") == null) {
                c.keep("found", true);
                say("ItemSets found " + way);
            }
            return c;
        }

        private static function onStage(o:DisplayObjectContainer, depth:int):Object {
            for (var i:int = 0; i < o.numChildren; i++) {
                var ch:DisplayObject = o.getChildAt(i);
                if (ch == null) {
                    continue;
                }
                if (getQualifiedClassName(ch) == SETS) {
                    return Object(ch).constructor;
                }
                if (depth > 1 && ch is DisplayObjectContainer) {
                    var r:Object = onStage(ch as DisplayObjectContainer, depth - 1);
                    if (r != null) {
                        return r;
                    }
                }
            }
            return null;
        }

        private function make(cls:String):Object {
            return new (getDefinitionByName(cls) as Class)();
        }

        private static function common():Object {
            return getDefinitionByName(COMMON);
        }

        private function addTab():void {
            var t:Object = make("PerksListToggle");
            t.x = TAB_X + 2 * TAB_STEP;
            t.y = TAB_Y;
            t.label = "Items";
            t.mIePress = 0;
            t.mIeRelease = 0;
            t.tooltipText = "Drag items onto a heading to build your item set.";
            t.addEventListener(CLICK, onTab, false, 0, false);
            build();
            // under the two toggles: nothing of the tab's can lie over them
            screen.addChildAt(layer, screen.getChildIndex(screen.mcShapesToggle));
            screen.addChild(t);
            t.width = TAB_W;
            screen.mcShapesToggle.width = TAB_W;
            screen.mcGemsToggle.width = TAB_W;
            screen.mcGemsToggle.x = TAB_X + TAB_STEP;
            // after the game's own handlers, which fill the list
            screen.mcShapesToggle.addEventListener(CLICK, onGameTab, false, -100, false);
            screen.mcGemsToggle.addEventListener(CLICK, onGameTab, false, -100, false);
            tab = t;
        }

        // ---- opening and leaving the tab ----

        private function onTab(e:Event):void {
            if (ended) {
                return;
            }
            try {
                if (!on) {
                    enter();
                }
            } catch (err:Error) {
                fail("open", err);
            }
        }

        private function onGameTab(e:Event):void {
            if (ended || !on) {
                return;
            }
            try {
                keepNote();
                leave();
            } catch (err:Error) {
                fail("leave", err);
            }
        }

        private function enter():void {
            gameTab = screen.mcGemsToggle.selected ? screen.mcGemsToggle : screen.mcShapesToggle;
            screen.mcShapesToggle.selected = false;
            screen.mcGemsToggle.selected = false;
            tab.selected = true;
            hidden = [];
            for (var i:int = 0; i < HIDDEN.length; i++) {
                var o:Object = HIDDEN[i] in screen ? screen[HIDDEN[i]] : null;
                if (o != null) {
                    hidden.push({o: o, was: o.visible, game: i >= HIDDEN.length - GAME_SHOWS});
                }
            }
            var grid:Object = screen.mcPerksGrid;
            for (i = 0; i < grid.numChildren; i++) {
                var ch:Object = grid.getChildAt(i);
                if (ch != grid.mcBg) {
                    hidden.push({o: ch, was: ch.visible, game: false});
                }
            }
            grid.mouseEnabled = false;
            grid.mouseChildren = false;
            grid.SetKeyboardRotationEnabled(false);
            var title:TextField = screen.mcSummaryWindow.mcTitle;
            oldTitle = title.htmlText;
            title.htmlText = title.text != "" ? oldTitle.split(title.text).join("Current Selection:") : "Current Selection:";
            shaperBox(false);
            on = true;
            layer.visible = true;
            hide();
            choose();
            tick();
        }

        private function leave():void {
            on = false;
            endTyping();
            endHeading(true);
            endDrag();
            closeBox();
            hideStarTip();
            save = null; // an answer still to come shows in the set itself, and a set that wasn't saved is kept
            starId = 0;
            layer.visible = false;
            tab.selected = false;
            for each (var h:Object in hidden) {
                if (!h.game && h.o.visible != h.was) {
                    h.o.visible = h.was;
                }
            }
            hidden = [];
            var grid:Object = screen.mcPerksGrid;
            grid.mouseEnabled = true;
            grid.mouseChildren = true;
            grid.SetKeyboardRotationEnabled(true);
            screen.mcSummaryWindow.mcTitle.htmlText = oldTitle;
            shaperBox(true);
        }

        private function hide():void {
            for each (var h:Object in hidden) {
                if (h.o.visible) {
                    h.o.visible = false;
                }
            }
        }

        // LoadoutShapers' own drop-down: ours has its place on this tab
        private function shaperBox(show:Boolean):void {
            var s:Object = shapers();
            if (s != null && "shown" in s) {
                s.shown = show;
            }
        }

        private function shapers():Object {
            try {
                return getDefinitionByName(SHAPERS_CLASS).me;
            } catch (err:Error) {
            }
            return null;
        }

        // which set the tab opens with
        private function choose():void {
            var s:Object = shapers();
            var shared:int = s != null ? int(s.shaperKey) : 0;
            var slots:Object = api.kept("slots");
            slotOf = slots != null ? slots : {};
            var draft:Object = api.kept("draft");
            if (draft != null) {
                show(ItemSetData.shaperAt(draft.shaper), int(draft.slot));
                doc = ItemSetDoc.fromNote(draft.doc);
                if (changed()) {
                    keepNote();
                    draw();
                    api.keep("seen", shared);
                    return;
                }
            }
            var seen:Object = api.kept("seen");
            var last:Object = api.kept("shaper");
            api.keep("seen", shared);
            var i:int = last != null ? ItemSetData.shaperAt(last) : -1;
            if (shared != 0 && (seen == null || int(seen) != shared) && ItemSetData.shaperAt(shared) >= 0) {
                i = ItemSetData.shaperAt(shared);
            }
            show(i >= 0 ? i : 0, 0);
        }

        private function get shaper():String {
            return ItemSetData.SHAPERS[at][1];
        }

        // shows a set: slot 0 is the one last open for this shaper, the first before
        private function show(i:int, n:int):void {
            endTyping();
            endHeading(false);
            at = i;
            slot = n > 0 ? n : slotOf[shaper] > 0 ? int(slotOf[shaper]) : 1;
            slotOf[shaper] = slot;
            api.keep("slots", slotOf);
            api.keep("shaper", shaper);
            api.keep("draft", null);
            doc = null;
            sel = null;
            lastGroup = 0;
            version = api.version;
            base = baseOf();
            if (base != null) {
                doc = new ItemSetDoc(base);
            }
            var empties:Object = kept();
            var mine:Object = empties[shaper + "/" + slot];
            if (mine != null) {
                delete empties[shaper + "/" + slot];
                api.keep("empties", empties);
                if (savedIn(slot) == null) {
                    doc = ItemSetDoc.fromNote(mine);
                    note();
                }
            }
            drawBox();
            draw();
            drawSide();
        }

        // ---- the set and the server ----

        private function state():Object {
            return api.state(shaper);
        }

        private function savedIn(n:int):Object {
            var s:Object = state();
            for (var i:int = 0; s != null && i < s.sets.length; i++) {
                if (int(s.sets[i].slot) == n) {
                    return s.sets[i];
                }
            }
            return null;
        }

        private function defaultName(n:int):String {
            return ItemSetDoc.defaultName(ItemSetData.SHAPERS[at][2], n);
        }

        // the set as it is without the player's changes; null while the recommended items are under way
        private function baseOf():Object {
            var s:Object = savedIn(slot);
            if (s != null) {
                return ItemSetDoc.copy(s);
            }
            var groups:Object = api.recommended(shaper);
            return groups != null ? ItemSetDoc.copy({name: defaultName(slot), groups: groups}) : null;
        }

        private function changed():Boolean {
            return doc != null && (base == null || !ItemSetDoc.same(doc.content, base));
        }

        private function canSave():Boolean {
            return doc != null && save == null && (savedIn(slot) != null ? changed() : doc.count > 0);
        }

        // The changed sets without an item in unused tabs that the player left: they can't be saved, so nothing is asked,
        // and they stand there again when the player comes back. The set on the screen is the "draft" instead.
        private function kept():Object {
            var o:Object = api.kept("empties");
            return o != null ? o : {};
        }

        private function keepEmpty():void {
            var empties:Object = kept();
            empties[shaper + "/" + slot] = doc.note;
            api.keep("empties", empties);
        }

        // ItemSets keeps a changed set until the logout, the screen and the tabs may come and go
        private function keepNote():void {
            noteIn = 0;
            endTyping();
            if (headAt >= 0 && doc != null) {
                doc.renameGroup(headAt, headNew()); // a heading being typed; the screen may be gone, nothing is drawn
            }
            note();
        }

        private function note():void {
            api.keep("draft", changed() ? {shaper: shaper, slot: slot, doc: doc.note} : null);
        }

        // the server's side moved: a set the player didn't change is shown as it is now, a changed one stays
        private function follow():void {
            if (version == api.version && doc != null) {
                return;
            }
            version = api.version;
            var now:Object = baseOf();
            if (now == null) {
                return;
            }
            var clean:Boolean = !changed();
            var moved:Boolean = base == null || !ItemSetDoc.same(now, base);
            base = now;
            if (doc == null || (clean && moved)) {
                doc = new ItemSetDoc(base);
                sel = sel != null && sel.g < 0 ? sel : null;
                drawSide();
            }
            draw();
        }

        private function store(then:Function):void {
            endTyping();
            endHeading(true);
            var set:Object = doc.content;
            set.name = ItemSetDoc.trimEnd(set.name);
            save = {set: doc.content, then: then};
            save.id = api.ask("itemsets.save", {shaper: shaper, slot: slot, name: set.name, groups: set.groups});
            draw();
        }

        private function hearSave():void {
            var a:Object = api.answer(save.id);
            if (a == null) {
                return;
            }
            var s:Object = save;
            save = null;
            if (!a.ok) {
                draw();
                if (a.reason != "match") { // the loading began: ItemSets reads the set again after the match
                    refused(String(a.reason));
                }
                return;
            }
            var now:Object = baseOf();
            version = api.version;
            if (now != null) {
                base = now;
            }
            // nothing changes a set while it is saved; if something did, the change stays, and the player with it
            var asSent:Boolean = ItemSetDoc.same(doc.content, s.set);
            if (asSent && savedIn(slot) == null) {
                doc = now != null ? new ItemSetDoc(now) : null; // saved without items: an unused tab again
                sel = null;
                drawSide();
            } else if (asSent) {
                doc.take(base);
            }
            keepNote();
            draw();
            if (s.then != null && asSent) {
                s.then();
            }
        }

        private function refused(reason:String):void {
            escape(false);
            popup = common().GetContainer().ShowOkPopup(reason == "name" || reason == "heading" ?
                "This name can't be used. Please choose another one." :
                "Your item set could not be saved. Please try again.", "Item Set Not Saved", "", onRefusedClosed);
        }

        private function onRefusedClosed(... rest):void {
            popup = null;
            escape(true);
        }

        private function escape(enabled:Boolean):void {
            if (screen.ext != null) {
                screen.ext.SetEnableEscape(enabled);
            }
        }

        // ---- the question ----

        // goes on at once, or after the game's own question about unsaved changes
        private function leaveSet(then:Function):void {
            if (save != null) {
                return;
            }
            endTyping();
            endHeading(true);
            if (!changed() || !canSave()) {
                if (changed()) {
                    keepEmpty();
                }
                then();
                return;
            }
            closePopup();
            escape(false);
            popup = common().GetContainer().ShowBinaryPopup(ours(text("01")), ours(text("00")), text("02"), text("03"), -1,
                "", function (result:int, unused:Object = null):void {
                    popup = null;
                    try {
                        escape(true);
                        if (result == common().kBinaryPopupYes) {
                            store(then);
                        } else {
                            then();
                        }
                    } catch (err:Error) {
                        fail("answer", err);
                    }
                }, null);
        }

        private static function text(line:String):String {
            return String(common().ForceTranslateString(TEXTS + line));
        }

        private static function ours(s:String):String {
            return s.split("Loadout").join("Item Set").split("loadout").join("item set");
        }

        private function closePopup():void {
            if (popup != null) {
                popup.Close();
                popup.RemoveAllOptions();
                popup = null;
            }
        }

        // ---- the frame on the tab ----

        private function tick():void {
            hide();
            if (save != null) {
                hearSave();
            }
            if (starId != 0) {
                var a:Object = api.answer(starId);
                if (a != null) {
                    starId = 0;
                    if (!a.ok && a.reason != "match") {
                        refused(String(a.reason));
                    }
                    draw();
                }
            }
            follow();
            if (noteIn > 0 && --noteIn == 0) {
                note(); // the player may still be typing
            }
            if (headFocus > 0 && --headFocus == 0 && headAt >= 0 && stage != null) {
                stage.focus = headIn.textField;
                headIn.textField.setSelection(0, headIn.textField.text.length);
            }
            scroll();
        }

        private function edited():void {
            noteIn = NOTE_FRAMES;
            draw();
        }

        // ---- building ----

        private function build():void {
            layer = new Sprite();
            layer.visible = false;
            // Scaleform gives the mouse on a part that takes none to the parent (0x00D4BA80): not to the whole tab
            layer.mouseEnabled = false;
            buildList();
            buildMiddle();
            buildSide();
            buildBox();
        }

        private function place(o:Object, x:Number, y:Number, into:DisplayObjectContainer = null):Object {
            o.x = x;
            o.y = y;
            (into != null ? into : layer).addChild(o as DisplayObject);
            return o;
        }

        private function buildList():void {
            filterBtn = make("PerksStoreModeButton");
            filterBtn.toggle = true;
            filterBtn.label = String(common().ForceTranslateString("^loadoutsUI!0x00000007"));
            filterBtn.addEventListener(CLICK, guard(function (e:Event):void {
                setFilters(filterBtn.selected);
            }), false, 0, false);
            place(filterBtn, MODE_X, MODE_Y);

            listHit = new Sprite();
            listHit.addEventListener(MouseEvent.MOUSE_DOWN, guard(onListDown), false, 0, false);
            listHit.addEventListener(MouseEvent.MOUSE_WHEEL, guard(function (e:MouseEvent):void {
                aim(target - e.delta * 42);
            }), false, 0, false);
            listHit.addEventListener(MouseEvent.ROLL_OVER, function (e:Event):void { overList = true; }, false, 0, false);
            listHit.addEventListener(MouseEvent.ROLL_OUT, function (e:Event):void { overList = false; }, false, 0, false);
            listBox = new Sprite();
            listBox.mouseEnabled = listBox.mouseChildren = false;
            // a Sprite: Scaleform gives the mouse on a Shape to its parent, also when the Shape is a mask (0x00EA7A20)
            listMask = new Sprite();
            layer.addChild(listBox);
            layer.addChild(listMask);
            listBox.mask = listMask;
            layer.addChild(listHit); // over all of it

            var y:Number = 0;
            for each (var s:Object in data.sections) {
                lines.push({y: y, h: HEAD_H, section: s, icon: s.items[0].icon, sprite: null});
                y += HEAD_H;
                for each (var it:Object in s.items) {
                    lines.push({y: y, h: ROW_H, item: it, sprite: null, grey: false});
                    y += ROW_H;
                }
            }
            listH = y;

            topBar = make("PerksListHeader");
            topBar.mcLabel.text = "";
            topBar.SetIconListener(onJump);
            place(topBar, LIST_X - 2, 39.1);
            botBar = make("PerksListHeader");
            botBar.mcLabel.text = "";
            botBar.SetIconListener(onJump);
            place(botBar, LIST_X - 2, 538);
            bar = make("PerksScrollBar");
            bar.trackMode = "scrollToCursor";
            bar.minThumbSize = 20;
            place(bar, 449, 38);
            bar.addEventListener(Event.SCROLL, guard(function (e:Event):void {
                if (!easing) {
                    pos = target = bar.position;
                }
            }), false, 0, false);

            filterBox = new Sprite();
            var head:Object = make("PerksCategoryHdr");
            head.mcLabel.text = "";
            place(head, LIST_X, LIST_Y, filterBox);
            var art:Array = ["ui_frontEnd_category_iconPower.dds", "ui_frontEnd_category_iconUtility.dds",
                "ui_frontEnd_category_iconMitigation.dds"];
            for (var i:int = 0; i < data.filters.length && i < art.length; i++) {
                var x:Number = LIST_X + i * COLUMN;
                place(pic(MISC + art[i], 24), x + 8, LIST_Y + 3, filterBox);
                var t:TextField = label(14, GREY, "$Body");
                t.text = data.filters[i].title;
                put(t, x + 36, LIST_Y + 5, COLUMN - 36, filterBox);
                for (var j:int = 0; j < data.filters[i].tags.length; j++) {
                    var c:Object = make("PerksListItemCheckBox");
                    c.label = "";
                    c.addEventListener(CLICK, guard(onCheck), false, 0, false);
                    place(c, x + 2, LIST_Y + HEAD_H + 2 + j * 24, filterBox);
                    var l:TextField = label(13, WHITE);
                    l.text = data.filters[i].tags[j].title;
                    put(l, x + 25, LIST_Y + HEAD_H + 6 + j * 24, COLUMN - 24, filterBox);
                    checks.push({box: c, tag: data.filters[i].tags[j].tag});
                }
            }
            filterBox.visible = false;
            layer.addChild(filterBox);
            setFilters(false);
        }

        private function buildMiddle():void {
            boardHit = new Sprite();
            boardHit.graphics.beginFill(0, 0);
            boardHit.graphics.drawRect(MID_X, MID_Y, MID_W, MID_W);
            boardHit.graphics.endFill();
            boardHit.addEventListener(MouseEvent.MOUSE_DOWN, guard(onBoardDown), false, 0, false);
            layer.addChild(boardHit);
            boardBox = new Sprite();
            boardBox.mouseEnabled = boardBox.mouseChildren = false;
            layer.addChild(boardBox);
            selMark = make("PerksLoadoutTileItem");
            selMark.label = "";
            selMark.selected = true;
            boardBox.addChild(selMark as DisplayObject);
            selMark.width = SLOT;
            selMark.height = SLOT;
            dropMark = new Shape();

            for (var i:int = 0; i < ItemSetDoc.MAX_GROUPS; i++) {
                var b:Object = make("PerksBlankListItem");
                b.label = "";
                b.name = "h" + i;
                b.tooltipAlign = "top";
                b.addEventListener(CLICK, guard(onHeading), false, 0, false);
                b.addEventListener(MouseEvent.MOUSE_DOWN, guard(onHeadingDown), false, 0, false);
                place(b, ROW_X, ROW_Y);
                // the symbol's own scaling grid (-613 to 659) lies outside its picture (0 to 436): a stretched bar would stand
                // 129 to the left at its old width (seen live)
                b.scale9Grid = new Rectangle(10, 8, 416, 14);
                b.width = ROW_W;
                var t:TextField = label(15, WARM);
                put(t, ROW_X + 10, ROW_Y + 6, 460, layer);
                var p:Sprite = pencil();
                layer.addChild(p);
                bars.push({bar: b, text: t, pencil: p});
            }
            headIn = make("PerksTextInput");
            headIn.maxChars = ItemSetDoc.HEADING_MAX;
            headIn.addEventListener(Event.CHANGE, guard(function (e:Event):void {
                retype(headIn, ItemSetDoc.HEADING_MAX);
            }), false, 0, false);
            headIn.addEventListener(SUBMIT, guard(function (e:Event):void { endHeading(true); }), false, 0, false);
            headIn.addEventListener(ESCAPE, guard(function (e:Event):void { endHeading(false); }), false, 0, false);

            addBtn = make("PerksStoreModeButton");
            addBtn.label = "Add heading";
            addBtn.addEventListener(CLICK, guard(function (e:Event):void {
                endHeading(true);
                if (doc != null && save == null && doc.addGroup("New heading")) {
                    lastGroup = doc.groups.length - 1;
                    edited();
                    beginHeading(lastGroup);
                }
            }), false, 0, false);
            place(addBtn, ROW_X, FOOT_Y);
            countText = label(14, WARM, "$Body2", "right");
            put(countText, 1008 - 200, FOOT_Y + 6, 200, layer);

            nameIn = make("PerksTextInput");
            nameIn.maxChars = ItemSetDoc.NAME_MAX;
            nameIn.addEventListener(Event.CHANGE, guard(onName), false, 0, false);
            nameIn.addEventListener(FocusEvent.FOCUS_IN, guard(function (e:Event):void { beginTyping(); }), false, 0, false);
            nameIn.addEventListener(FocusEvent.FOCUS_OUT, guard(function (e:Event):void { endTyping(); }), false, 0, false);
            nameIn.addEventListener(SUBMIT, guard(function (e:Event):void {
                endTyping();
                blur();
            }), false, 0, false);
            nameIn.addEventListener(ESCAPE, guard(function (e:Event):void {
                if (doc != null && nameBefore != null) {
                    doc.rename(nameBefore, false);
                }
                endTyping();
                blur();
            }), false, 0, false);
            place(nameIn, NAME_X, NAME_Y);

            for (i = 1; i <= SLOTS; i++) {
                var tile:Object = make("PerksLoadoutTileItem");
                tile.label = String(i);
                tile.name = "s" + i;
                tile.addEventListener(CLICK, guard(onTile), false, 0, false);
                place(tile, SETS_X + (i - 1) * SET_W, SETS_Y);
                tiles.push(tile);
            }
            star = new Sprite();
            star.mouseChildren = false;
            star.buttonMode = true;
            star.graphics.beginFill(0, 0);
            star.graphics.drawRect(0, 0, 160, 26);
            star.graphics.endFill();
            starIcon = pic(MISC + "ui_frontEnd_category_iconSpecial.dds", 24);
            star.addChild(starIcon);
            starText = label(14, WARM);
            put(starText, 28, 4, 134, star);
            place(star, STAR_X, STAR_Y);
            star.addEventListener(MouseEvent.CLICK, guard(onStar), false, 0, false);
            star.addEventListener(MouseEvent.ROLL_OVER, guard(onStarOver), false, 0, false);
            star.addEventListener(MouseEvent.ROLL_OUT, guard(function (e:Event):void { hideStarTip(); }), false, 0, false);
        }

        private function buildSide():void {
            side = new Sprite();
            side.mouseEnabled = side.mouseChildren = false;
            layer.addChild(side);
            var m:Sprite = new Sprite();
            m.graphics.beginFill(0);
            m.graphics.drawRect(SIDE_X - 4, SIDE_TOP, SIDE_W + 8, SIDE_END - SIDE_TOP);
            m.graphics.endFill();
            layer.addChild(m);
            side.mask = m;
            var wheel:Sprite = new Sprite();
            wheel.graphics.beginFill(0, 0);
            wheel.graphics.drawRect(SIDE_X - 4, SIDE_TOP, SIDE_W + 4, SIDE_END - SIDE_TOP);
            wheel.graphics.endFill();
            wheel.addEventListener(MouseEvent.MOUSE_WHEEL, guard(function (e:MouseEvent):void {
                sideTo(-side.y - e.delta * 16);
            }), false, 0, false);
            layer.addChild(wheel);
            place(pic(MISC + "divider.dds", 300, 4), SIDE_X - 5, 446);
            var t:TextField = label(15, WHITE);
            t.text = "Total cost:";
            put(t, SIDE_X, 456, 120, layer);
            costNum = gold(15, "right");
            put(costNum, SIDE_X + SIDE_W - 2 - 120, 456, 120, layer);
            costVim = vim(19);
            layer.addChild(costVim);
            sideBar = make("PerksScrollBar"); // off as long as the details fit, as every item's of 854 do
            sideBar.trackMode = "scrollToCursor";
            sideBar.minThumbSize = 20;
            place(sideBar, 1330, 58);
            sideBar.height = 428;
            sideBar.enabled = false;
            sideBar.addEventListener(Event.SCROLL, guard(function (e:Event):void { sideTo(sideBar.position); }), false, 0, false);
            for each (var b:Array in [["PerksSaveButton", 1035, 498, "1"], ["PerksEraseButton", 1190, 498, "4"],
                ["PerksUndoButton", 1035, 534, "2"], ["PerksRedoButton", 1190, 535, "3"]]) {
                var o:Object = make(b[0]);
                o.label = String(common().ForceTranslateString("^loadoutsUI!0x0000000" + b[3]));
                o.name = "b" + buttons.length;
                o.addEventListener(PRESS, guard(onButton), false, 0, false);
                place(o, b[1], b[2]);
                buttons.push(o);
            }
        }

        // a listener whose errors are caught
        private function guard(f:Function):Function {
            return function (e:Event):void {
                if (ended || !on) {
                    return;
                }
                try {
                    f(e);
                } catch (err:Error) {
                    fail(e.type, err);
                }
            };
        }

        // ---- parts ----

        private static function label(size:int, color:uint, font:String = "$Body2", align:String = "left"):TextField {
            var t:TextField = new TextField();
            t.embedFonts = true;
            t.selectable = false;
            t.mouseEnabled = false;
            t.multiline = false;
            t.wordWrap = false;
            paint(t, size, color, font, align);
            t.height = size + 10;
            return t;
        }

        private static function paint(t:TextField, size:int, color:uint, font:String = "$Body2", align:String = "left"):void {
            var f:TextFormat = new TextFormat(font, size, color);
            f.align = align;
            t.defaultTextFormat = f;
        }

        // a price as the shop writes it: white in a gold glow
        private static function gold(size:int, align:String):TextField {
            var t:TextField = label(size, WHITE, "$Body2", align);
            t.filters = [new GlowFilter(0xFFCC00, 1, 3, 3, 1)];
            return t;
        }

        // the place is the text's own: a field's text starts 2 units inside it
        private static function put(t:TextField, x:Number, y:Number, w:Number, into:DisplayObjectContainer):void {
            t.x = x - 2;
            t.y = y - 2;
            t.width = w + 4;
            into.addChild(t);
        }

        private static function html(size:int, inner:String, w:Number):TextField {
            var t:TextField = new TextField();
            t.embedFonts = true;
            t.selectable = false;
            t.mouseEnabled = false;
            t.multiline = true;
            t.wordWrap = true;
            t.width = w + 4;
            t.height = 400;
            // without a leading the font's own counts (0.3 of the size): lines 20.8 apart at 13 instead of 15.9
            t.htmlText = '<textformat leading="-1"><font face="$Body2" size="' + size + '" color="#FFFFFF">' + inner +
                "</font></textformat>";
            return t;
        }

        // a picture of the game's in a box of w x h
        private static function pic(path:String, w:Number, h:Number = 0):Sprite {
            var sp:Sprite = new Sprite();
            sp.mouseEnabled = sp.mouseChildren = false;
            var ld:Loader = new Loader();
            ld.contentLoaderInfo.addEventListener(Event.COMPLETE, function (e:Event):void {
                var bmp:Bitmap = ld.content as Bitmap;
                if (bmp != null) {
                    bmp.smoothing = true;
                }
                ld.width = w;
                ld.height = h > 0 ? h : w;
            }, false, 0, false);
            ld.contentLoaderInfo.addEventListener(IOErrorEvent.IO_ERROR, function (e:Event):void {}, false, 0, false);
            sp.addChild(ld);
            ld.load(new URLRequest("img://" + path));
            return sp;
        }

        // the shop's flame, cut out of the shop's own atlas
        private static function vim(size:Number):Sprite {
            var sp:Sprite = new Sprite();
            sp.mouseEnabled = sp.mouseChildren = false;
            var ld:Loader = new Loader();
            ld.x = -VIM_X;
            ld.y = -VIM_Y;
            var m:Shape = new Shape();
            m.graphics.beginFill(0);
            m.graphics.drawRect(0, 0, VIM_SIZE, VIM_SIZE);
            m.graphics.endFill();
            sp.addChild(ld);
            sp.addChild(m);
            ld.mask = m;
            ld.contentLoaderInfo.addEventListener(Event.COMPLETE, function (e:Event):void {
                var bmp:Bitmap = ld.content as Bitmap;
                if (bmp != null) {
                    bmp.smoothing = true;
                }
            }, false, 0, false);
            ld.contentLoaderInfo.addEventListener(IOErrorEvent.IO_ERROR, function (e:Event):void {
                sp.visible = false;
            }, false, 0, false);
            ld.load(new URLRequest("img://" + VIM));
            sp.scaleX = sp.scaleY = size / VIM_SIZE;
            return sp;
        }

        // the name field's own pencil, taken out of a field that is never shown (it has no name of its own)
        private function pencil():Sprite {
            var sp:Sprite = new Sprite();
            sp.mouseEnabled = sp.mouseChildren = false;
            var f:Object = make("PerksTextInput");
            f.stop();
            var n:int = 0;
            for (var i:int = 0; i < f.numChildren; i++) {
                var ch:DisplayObject = f.getChildAt(i);
                if (!(ch is TextField) && ++n == 2) {
                    ch.x -= 249; // the shape's drawing starts there
                    ch.y -= 8;
                    sp.addChild(ch);
                    break;
                }
            }
            return sp;
        }

        private static function desaturate(o:DisplayObject, yes:Boolean, alpha:Number):void {
            var r:Number = 0.3086, g:Number = 0.6094, b:Number = 0.082;
            o.filters = yes ? [new ColorMatrixFilter([r, g, b, 0, 0, r, g, b, 0, 0, r, g, b, 0, 0, 0, 0, 0, 1, 0])] : [];
            o.alpha = yes ? alpha : 1;
        }

        // ---- the list ----

        private function get listTop():Number {
            return filterBox.visible ? LIST_Y + FILTER_H : LIST_Y;
        }

        private function setFilters(open:Boolean):void {
            filterBox.visible = open;
            if (!open) {
                ticked = [];
                for each (var c:Object in checks) {
                    c.box.selected = false;
                }
            }
            var top:Number = listTop, edge:Number = Math.max(top, LIST_TOP);
            listMask.graphics.clear();
            listMask.graphics.beginFill(0);
            listMask.graphics.drawRect(LIST_X + 1, edge, LIST_W - 1, LIST_END - edge);
            listMask.graphics.endFill();
            listHit.graphics.clear();
            listHit.graphics.beginFill(0, 0);
            listHit.graphics.drawRect(LIST_X, edge, LIST_W, LIST_END - edge);
            listHit.graphics.endFill();
            topBar.y = top + (open ? 0 : 0.6);
            bar.y = open ? top : 38;
            bar.height = 569 - bar.y;
            bar.setScrollProperties(42, 0, maxPos, 42);
            aim(target);
            barKey = "";
        }

        private function get maxPos():Number {
            return Math.max(0, Math.ceil(listH - (LIST_END - listTop)));
        }

        private function onCheck(e:Event):void {
            ticked = [];
            for each (var c:Object in checks) {
                if (c.box.selected) {
                    ticked.push(c.tag);
                }
            }
        }

        private function aim(to:Number):void {
            target = Math.round(Math.max(0, Math.min(maxPos, to)));
        }

        // a click on a section's icon in one of the bars, as on the other tabs
        private function onJump(e:Event):void {
            if (!ended && on && e.currentTarget.data != null) {
                aim(Number(e.currentTarget.data.y) - (int(e.currentTarget.data.index) > 0 ? BAR_H : 0));
            }
        }

        private function scroll():void {
            if (pos != target) {
                pos += (target - pos) * 0.35;
                if (Math.abs(target - pos) < 1) {
                    pos = target;
                }
            }
            easing = true;
            bar.position = pos;
            easing = false;
            var top:Number = listTop;
            var over:Object = drag != null ? drag.line : overList ? lineAt(layer.mouseY) : null;
            var above:Array = [], below:Array = [];
            var n:int = 0;
            for (var i:int = 0; i < lines.length; i++) {
                var l:Object = lines[i];
                var y:Number = l.y - pos;
                var seen:Boolean = y + l.h > 0 && y < LIST_END - top;
                if (seen && l.sprite == null) {
                    l.sprite = l.item != null ? row(l) : header(l);
                    listBox.addChild(l.sprite);
                }
                if (l.sprite != null) {
                    l.sprite.visible = seen;
                    l.sprite.y = top + y;
                }
                if (l.item == null) {
                    var icon:Object = {icon: l.icon, label: l.section.title, y: l.y, index: n};
                    if (y < (n == 0 ? 0 : BAR_H)) {
                        above.unshift(icon);
                    } else if (y + BAR_H > LIST_END - top - (n == data.sections.length - 1 ? 0 : BAR_H)) {
                        below.push(icon);
                    }
                    n++;
                } else if (seen) {
                    var grey:Boolean = ItemSetData.greyed(l.item, ticked);
                    if (grey != l.grey) {
                        greyLine(l, grey);
                    }
                }
            }
            if (over != overLine) {
                glow(overLine, false);
                overLine = over;
                glow(overLine, true);
            }
            var key:String = above.length + "/" + below.length;
            if (key != barKey) {
                barKey = key;
                fillBar(topBar, above);
                fillBar(botBar, below);
            }
        }

        private static function fillBar(b:Object, icons:Array):void {
            b.ClearIcons();
            b.visible = icons.length > 0;
            for each (var i:Object in icons) {
                b.PushIcon(i);
            }
        }

        // the item line under a height, null for a section's title or none
        private function lineAt(y:Number):Object {
            if (y >= LIST_END || (topBar.visible && y < topBar.y + BAR_H) || (botBar.visible && y >= botBar.y)) {
                return null;
            }
            y += pos - listTop;
            for each (var l:Object in lines) {
                if (y >= l.y && y < l.y + l.h) {
                    return l.item != null ? l : null;
                }
            }
            return null;
        }

        private function header(l:Object):Sprite {
            var sp:Sprite = new Sprite();
            sp.x = LIST_X;
            var h:Object = make("PerksCategoryHdr");
            h.mcLabel.text = l.section.title;
            sp.addChild(h as DisplayObject);
            place(pic(l.icon, 24), 10, 3, sp);
            return sp;
        }

        private function row(l:Object):Sprite {
            var it:Object = l.item;
            var sp:Sprite = new Sprite();
            sp.x = LIST_X;
            l.slot = make("PerkSlot");
            l.slot.gotoAndStop("up");
            l.slot.scaleX = 6.646;
            l.slot.scaleY = 0.842;
            sp.addChild(l.slot as DisplayObject);
            l.pic = pic(it.icon, 36);
            place(l.pic, 22, 3, sp);
            l.name = label(15, ItemSetData.colour(it));
            l.name.text = it.title;
            put(l.name, 70, 10, 250, sp);
            l.cost = gold(14, "right");
            l.cost.text = ItemSetData.thousands(it.cost);
            put(l.cost, 412 - 90, 11, 90, sp);
            l.vim = vim(18);
            place(l.vim, 412 - l.cost.textWidth - 17, 10, sp);
            return sp;
        }

        private function greyLine(l:Object, grey:Boolean):void {
            l.grey = grey;
            desaturate(l.pic, grey, 0.4);
            desaturate(l.vim, grey, 0.4);
            paint(l.name, 15, grey ? OFF : ItemSetData.colour(l.item));
            l.name.text = l.item.title;
            paint(l.cost, 14, grey ? OFF : WHITE, "$Body2", "right");
            l.cost.text = ItemSetData.thousands(l.item.cost);
            l.cost.filters = grey ? [] : [new GlowFilter(0xFFCC00, 1, 3, 3, 1)];
        }

        private static function glow(l:Object, yes:Boolean):void {
            if (l != null && l.sprite != null) {
                l.slot.gotoAndStop(yes ? "over" : "up");
                l.sprite.transform.colorTransform = yes ? new ColorTransform(1, 1, 1, 1, 10, 10, 10) : new ColorTransform();
            }
        }

        private static function button(e:Event):int {
            return "buttonIdx" in e ? int(Object(e).buttonIdx) : 0; // scaleform.gfx.MouseEventEx: 1 is the right one
        }

        private function onListDown(e:MouseEvent):void {
            endFields();
            var l:Object = lineAt(layer.mouseY);
            if (button(e) != 0 || l == null) {
                return;
            }
            var now:int = getTimer();
            var twice:Boolean = lastPress == l.item.name && now - lastPressAt < DOUBLE_MS;
            lastPress = twice ? "" : l.item.name;
            lastPressAt = now;
            select(l.item, -1, -1);
            if (twice) {
                endDrag();
                if (doc != null && save == null && doc.add(Math.min(lastGroup, doc.groups.length - 1), ItemSetDoc.MAX_ITEMS, l.item.name)) {
                    edited();
                }
                return;
            }
            beginDrag(l.item, -1, -1);
        }

        // ---- the board ----

        private function heightOf(g:int, cellsIn:int):Number {
            return GROUP_H + (cellsIn > IN_ROW ? PITCH : 0);
        }

        // what stands in a heading's rows: item places, the drop place (null) and the empty place behind them ("")
        private function placesOf(g:int):Array {
            var out:Array = [];
            for (var i:int = 0; i < doc.groups[g].items.length; i++) {
                out.push(i);
            }
            if (drag != null && drag.live && drag.to == g) {
                out.splice(drag.place, 0, -1);
            }
            out.push(-2);
            return out;
        }

        private function draw():void {
            if (layer == null || at < 0) {
                return;
            }
            var saved:Object = savedIn(slot);
            var s:Object = state();
            for (var i:int = 0; i < SLOTS; i++) {
                var own:Object = savedIn(i + 1);
                tiles[i].selected = i + 1 == slot;
                var tip:String = i + 1 == slot && doc != null ? doc.name : own != null ? own.name : defaultName(i + 1);
                if (tiles[i].tooltipText != tip) {
                    tiles[i].tooltipText = tip;
                }
            }
            var marked:Boolean = saved != null && int(s.marked) == slot;
            desaturate(starIcon, !marked, 0.45);
            paint(starText, 14, marked ? WARM : 0x968F87);
            starText.text = "Opens in the shop";
            star.buttonMode = saved != null;
            if (nameBefore == null) {
                nameIn.text = doc != null ? doc.name : defaultName(slot);
            }
            drawBoard();
            var n:int = doc != null ? doc.count : 0;
            countText.text = n + " / " + ItemSetDoc.MAX_ITEMS + " items";
            costNum.text = ItemSetData.thousands(doc != null ? data.cost(doc.groups) : 0);
            costVim.x = SIDE_X + SIDE_W - 2 - costNum.textWidth - 18;
            costVim.y = 455;
            enable(addBtn, doc != null && doc.groups.length < ItemSetDoc.MAX_GROUPS);
            enable(buttons[0], canSave());
            enable(buttons[1], n > 0);
            enable(buttons[2], doc != null && doc.canUndo);
            enable(buttons[3], doc != null && doc.canRedo);
        }

        private static function enable(b:Object, yes:Boolean):void {
            if (b.enabled != yes) {
                b.enabled = yes;
            }
        }

        private function drawBoard():void {
            var used:Array = [];
            for each (var c:Object in cells) {
                if (c.icon != null) {
                    c.sprite.removeChild(c.icon);
                    if (icons[c.path] == null) {
                        icons[c.path] = [];
                    }
                    icons[c.path].push(c.icon);
                    c.icon = null;
                }
                c.sprite.visible = false;
            }
            if (dropMark.parent != null) {
                dropMark.parent.removeChild(dropMark);
            }
            selMark.visible = false;
            var y:Number = ROW_Y;
            var k:int = 0;
            for (var g:int = 0; g < bars.length; g++) {
                var there:Boolean = doc != null && g < doc.groups.length;
                var b:Object = bars[g];
                b.bar.visible = b.text.visible = b.pencil.visible = there;
                if (!there) {
                    continue;
                }
                b.top = y;
                b.bar.y = y;
                b.text.y = y + 4;
                b.text.text = headAt == g ? "" : doc.groups[g].name;
                b.pencil.x = ROW_X + ROW_W - 24;
                b.pencil.y = y + 8;
                b.pencil.visible = headAt != g;
                var tip:String = doc.canRemoveGroup(g) ? "Right-click to remove this heading." : "";
                if (b.bar.tooltipText != tip) {
                    b.bar.tooltipText = tip;
                }
                var places:Array = placesOf(g);
                for (var p:int = 0; p < places.length; p++) {
                    var x:Number = ROW_X + (p % IN_ROW) * PITCH;
                    cell(k++, x, y + SLOT_DY + int(p / IN_ROW) * PITCH, g, places[p]);
                }
                y += heightOf(g, places.length);
            }
        }

        private function cell(k:int, x:Number, y:Number, g:int, i:int):void {
            while (cells.length <= k) {
                var sp:Sprite = new Sprite();
                var s:Object = make("PerkSlot");
                s.gotoAndStop("up");
                s.scaleX = SLOT / 65;
                s.scaleY = SLOT / 50;
                sp.addChild(s as DisplayObject);
                var line:Shape = new Shape();
                line.graphics.lineStyle(1, 0x3A3A3A);
                line.graphics.drawRect(0.5, 0.5, SLOT - 1, SLOT - 1);
                sp.addChild(line);
                boardBox.addChild(sp);
                cells.push({sprite: sp, slot: s, line: line, icon: null, path: ""});
            }
            var c:Object = cells[k];
            c.sprite.x = x;
            c.sprite.y = y;
            c.sprite.visible = true;
            c.slot.visible = c.line.visible = true;
            if (i == -1) {
                dropMark.graphics.clear();
                dropMark.graphics.beginFill(drag.ok ? 0x00FF00 : 0xFF0000, 0.33);
                dropMark.graphics.drawRect(0, 0, SLOT, SLOT);
                dropMark.graphics.endFill();
                c.sprite.addChild(dropMark);
                return;
            }
            var it:Object = i >= 0 ? data.byName[doc.groups[g].items[i]] : null;
            if (it == null) {
                return;
            }
            if (sel != null && sel.g == g && sel.i == i) {
                selMark.x = x;
                selMark.y = y;
                selMark.visible = true;
                boardBox.setChildIndex(selMark as DisplayObject, 0);
                c.slot.visible = c.line.visible = false;
            }
            var free:Array = icons[it.icon] as Array;
            c.path = it.icon;
            c.icon = free != null && free.length > 0 ? free.pop() : pic(it.icon, ICON);
            c.icon.x = c.icon.y = 3;
            c.icon.alpha = drag != null && drag.live && drag.g == g && drag.i == i ? 0.33 : 1;
            c.sprite.addChild(c.icon);
        }

        // the heading and the place under the pointer, {g, i}; null outside the board
        private function under(x:Number, y:Number):Object {
            if (doc == null || doc.groups.length == 0 || x < MID_X || x >= MID_X + MID_W || y < MID_Y || y >= MID_Y + MID_W) {
                return null;
            }
            var g:int = 0;
            while (g + 1 < doc.groups.length && y >= bars[g + 1].top) {
                g++;
            }
            var col:int = int(Math.max(0, Math.min(IN_ROW - 1, (x - ROW_X) / PITCH)));
            var dy:Number = y - bars[g].top - SLOT_DY;
            return {g: g, i: col + (dy >= PITCH && placesOf(g).length > IN_ROW ? IN_ROW : 0),
                exact: dy >= 0 && x >= ROW_X && x < ROW_X + IN_ROW * PITCH};
        }

        private function onBoardDown(e:MouseEvent):void {
            endFields();
            endDrag();
            var u:Object = under(layer.mouseX, layer.mouseY);
            if (u == null || !u.exact || u.i >= doc.groups[u.g].items.length || save != null) {
                return;
            }
            var it:Object = data.byName[doc.groups[u.g].items[u.i]];
            if (button(e) == 1) {
                removeItem(u.g, u.i);
            } else if (button(e) == 0 && it != null) {
                lastGroup = u.g;
                select(it, u.g, u.i);
                beginDrag(it, u.g, u.i);
            }
        }

        private function removeItem(g:int, i:int):void {
            if (doc.remove(g, i)) {
                if (sel != null && sel.g == g && sel.i == i) {
                    select(null, -1, -1);
                } else if (sel != null && sel.g == g && sel.i > i) {
                    sel.i--;
                }
                edited();
            }
        }

        private function select(it:Object, g:int, i:int):void {
            sel = it != null ? {item: it, g: g, i: i} : null;
            drawBoard();
            drawSide();
        }

        // ---- dragging ----

        private var dragStage:Stage = null;

        private function beginDrag(it:Object, g:int, i:int):void {
            endDrag();
            if (doc == null || save != null || stage == null) {
                return;
            }
            drag = {item: it, g: g, i: i, x: layer.mouseX, y: layer.mouseY, line: g < 0 ? lineAt(layer.mouseY) : null, live: false, pic: null, to: -1, place: 0,
                ok: true};
            dragStage = stage;
            dragStage.addEventListener(MouseEvent.MOUSE_MOVE, onDragMove, false, 0, false);
            dragStage.addEventListener(MouseEvent.MOUSE_UP, onDragUp, false, 0, false);
        }

        private function onDragMove(e:MouseEvent):void {
            if (drag == null || ended || !on) {
                return;
            }
            try {
                var x:Number = layer.mouseX, y:Number = layer.mouseY;
                var first:Boolean = !drag.live;
                if (first) {
                    if (Math.abs(x - drag.x) + Math.abs(y - drag.y) < DRAG_FROM) {
                        return;
                    }
                    drag.live = true;
                    lastPress = ""; // not the first half of a double click
                    drag.pic = pic(drag.item.icon, ICON);
                    drag.pic.alpha = 0.75;
                    layer.addChild(drag.pic);
                }
                drag.pic.x = x - ICON / 2 + HELD_X;
                drag.pic.y = y - ICON / 2 + HELD_Y;
                var to:int = -1, p:int = 0;
                var u:Object = under(x, y);
                if (u != null) {
                    to = u.g;
                    p = Math.min(u.i, doc.groups[to].items.length);
                    if (to == drag.g && (p == drag.i || p == drag.i + 1)) {
                        to = -1; // it would stay where it is
                    }
                }
                var home:Boolean = u != null && to < 0;
                if (first || to != drag.to || p != drag.place || home != drag.home) {
                    drag.to = to;
                    drag.place = p;
                    drag.home = home;
                    drag.ok = drag.g >= 0 || doc.count < ItemSetDoc.MAX_ITEMS;
                    drawBoard();
                }
            } catch (err:Error) {
                fail("drag", err);
            }
        }

        private function onDragUp(e:MouseEvent):void {
            if (button(e) != 0 || drag == null) {
                return;
            }
            var d:Object = drag;
            endDrag();
            if (!d.live || ended || !on || doc == null || save != null) {
                return;
            }
            try {
                if (d.to >= 0) {
                    lastGroup = d.to;
                    if (d.g < 0) {
                        if (doc.add(d.to, d.place, d.item.name)) {
                            select(d.item, d.to, d.place);
                            edited();
                        }
                    } else if (doc.move(d.g, d.i, d.to, d.place)) {
                        select(d.item, d.to, d.g == d.to && d.place > d.i ? d.place - 1 : d.place);
                        edited();
                    }
                } else if (d.g >= 0 && !d.home) {
                    removeItem(d.g, d.i);
                }
            } catch (err:Error) {
                fail("drop", err);
            }
        }

        private function endDrag():void {
            if (dragStage != null) {
                dragStage.removeEventListener(MouseEvent.MOUSE_MOVE, onDragMove);
                dragStage.removeEventListener(MouseEvent.MOUSE_UP, onDragUp);
                dragStage = null;
            }
            if (drag == null) {
                return;
            }
            var live:Boolean = drag.live;
            if (drag.pic != null && drag.pic.parent != null) {
                drag.pic.parent.removeChild(drag.pic);
            }
            drag = null;
            if (live) {
                drawBoard();
            }
        }

        // ---- the headings ----

        private function onHeading(e:Event):void {
            endHeading(true);
            beginHeading(int(String(e.currentTarget.name).substr(1)));
        }

        private function onHeadingDown(e:MouseEvent):void {
            endFields();
            var g:int = int(String(e.currentTarget.name).substr(1));
            if (button(e) == 1 && doc != null && save == null && doc.removeGroup(g)) {
                lastGroup = Math.min(lastGroup, doc.groups.length - 1);
                if (sel != null && sel.g > g) {
                    sel.g--;
                }
                edited();
            }
        }

        // the field for the new name takes the bar's place
        private function beginHeading(g:int):void {
            if (doc == null || save != null || g >= doc.groups.length) {
                return;
            }
            headAt = g;
            lastGroup = g;
            headIn.text = doc.groups[g].name;
            place(headIn, ROW_X, bars[g].top);
            headFocus = 2; // the field is ready a frame after it stands
            drawBoard();
        }

        private function endHeading(take:Boolean):void {
            if (headAt < 0) {
                return;
            }
            var g:int = headAt;
            headAt = -1;
            headFocus = 0;
            var s:String = headNew();
            blur();
            if (headIn.parent != null) {
                headIn.parent.removeChild(headIn);
            }
            if (take && doc != null && doc.renameGroup(g, s)) {
                edited();
            } else {
                drawBoard();
            }
        }

        private function headNew():String {
            return ItemSetDoc.trimEnd(ItemSetDoc.clean(String(headIn.text), ItemSetDoc.HEADING_MAX));
        }

        // ---- the name ----

        private function retype(field:Object, max:int):String {
            var s:String = ItemSetDoc.clean(String(field.text), max);
            if (s != field.text) {
                field.text = s;
            }
            return s;
        }

        private function beginTyping():void {
            if (nameBefore == null && doc != null) {
                nameBefore = doc.name;
                nameNew = true;
            }
        }

        private function onName(e:Event):void {
            if (save != null) {
                nameIn.text = doc.name; // nothing changes while a set is saved
                return;
            }
            var s:String = retype(nameIn, ItemSetDoc.NAME_MAX);
            if (doc == null || s == doc.name) {
                return;
            }
            beginTyping(); // a save ends the typing, the field may still have the keys
            if (doc.rename(s, nameNew)) {
                nameNew = false;
                edited();
            }
        }

        private function endTyping():void {
            if (nameBefore == null || doc == null) {
                nameBefore = null;
                return;
            }
            var s:String = ItemSetDoc.trimEnd(doc.name);
            doc.rename(s != "" ? s : nameBefore, false);
            if (!nameNew) {
                doc.settle();
            }
            nameBefore = null;
            nameNew = false;
            if (on) {
                draw();
            }
        }

        // a press beside the fields ends the typing in them
        private function endFields():void {
            endHeading(true);
            if (nameBefore != null) {
                endTyping();
                blur();
            }
        }

        private function blur():void {
            try {
                getDefinitionByName(FOCUS).getInstance().setFocus(null);
            } catch (err:Error) {
                if (stage != null) {
                    stage.focus = null;
                }
            }
        }

        // ---- tabs, star, buttons ----

        private function onTile(e:Event):void {
            var n:int = int(String(e.currentTarget.name).substr(1));
            closeBox();
            if (n == slot) {
                return;
            }
            leaveSet(function ():void { show(at, n); });
        }

        private function onStar(e:MouseEvent):void {
            endFields();
            if (savedIn(slot) == null || starId != 0 || save != null) {
                return;
            }
            starId = api.ask("itemsets.setDefault", {shaper: shaper, slot: int(state().marked) == slot ? 0 : slot});
        }

        private function onStarOver(e:MouseEvent):void {
            hideStarTip();
            var c:Object = common();
            starTip = c.GetContainer().ShowToolTip(star, getDefinitionByName(HELPERS).BuildSimpleTooltip(
                "Open the shop with this set."), "dgItemSetStar", "dgItemSetStar", c.kToolTipAlign_TopCenter);
            if (starTip != null) {
                starTip.mouseEnabled = false;
                starTip.mouseChildren = false;
            }
        }

        private function hideStarTip():void {
            if (starTip != null) {
                common().GetContainer().HideToolTipMc(starTip);
                starTip = null;
            }
        }

        private function onButton(e:Event):void {
            endFields();
            endDrag();
            if (doc == null || save != null) {
                return;
            }
            switch (int(String(e.currentTarget.name).substr(1))) {
                case 0:
                    if (canSave()) {
                        store(null);
                    }
                    return;
                case 1:
                    doc.clear();
                    break;
                case 2:
                    doc.undo();
                    break;
                default:
                    doc.redo();
            }
            lastGroup = Math.max(0, Math.min(lastGroup, doc.groups.length - 1));
            if (sel != null && sel.g >= 0) {
                select(null, -1, -1); // its place may hold something else now
            }
            edited();
        }

        // ---- the shaper drop-down, with the look of LoadoutShapers' ----

        private function buildBox():void {
            box = new Sprite();
            box.x = BOX_X;
            box.y = BOX_Y;
            box.buttonMode = true;
            box.mouseChildren = false;
            boxText = boxField(0xD8D8D8);
            boxText.x = BOX_PAD;
            boxText.y = (BOX_H - boxText.height) / 2;
            boxText.width = BOX_W - 2 * BOX_PAD - 16;
            box.addChild(boxText);
            box.addEventListener(MouseEvent.CLICK, guard(function (e:Event):void {
                endFields();
                if (boxList != null) {
                    closeBox();
                } else {
                    openBox();
                }
            }), false, 0, false);
            box.addEventListener(MouseEvent.ROLL_OVER, guard(function (e:Event):void {
                boxOver = true;
                drawBox();
            }), false, 0, false);
            box.addEventListener(MouseEvent.ROLL_OUT, guard(function (e:Event):void {
                boxOver = false;
                drawBox();
            }), false, 0, false);
            layer.addChild(box);
        }

        private static function boxField(color:uint):TextField {
            var t:TextField = label(16, color, "$Body");
            t.height = 24;
            return t;
        }

        private function drawBox():void {
            var g:Graphics = box.graphics;
            g.clear();
            g.lineStyle(1, boxOver || boxList != null ? 0x9A9A9A : 0x5C5C5C);
            g.beginFill(0x000000, 0.55);
            g.drawRect(0, 0, BOX_W, BOX_H);
            g.endFill();
            g.lineStyle();
            g.beginFill(0xA9A9A9);
            var x:Number = BOX_W - BOX_PAD - 10, y:Number = BOX_H / 2 - 2;
            g.moveTo(x, y);
            g.lineTo(x + 10, y);
            g.lineTo(x + 5, y + 5);
            g.lineTo(x, y);
            g.endFill();
            boxText.text = at >= 0 ? ItemSetData.SHAPERS[at][2] : "";
        }

        private function openBox():void {
            var all:Array = ItemSetData.SHAPERS;
            var rows:int = Math.ceil(all.length / BOX_COLUMNS);
            boxList = new Sprite();
            boxList.x = BOX_X;
            boxList.y = BOX_Y + BOX_H;
            boxList.graphics.lineStyle(1, 0x9A9A9A);
            boxList.graphics.beginFill(0x0E0E0E, 0.97);
            boxList.graphics.drawRect(0, 0, BOX_COLUMNS * BOX_COL_W, rows * BOX_ROW_H);
            boxList.graphics.endFill();
            for (var i:int = 0; i < all.length; i++) {
                var r:Sprite = new Sprite();
                r.x = int(i / rows) * BOX_COL_W;
                r.y = (i % rows) * BOX_ROW_H;
                r.buttonMode = true;
                r.mouseChildren = false;
                r.name = "k" + i;
                paintRow(r, false);
                var t:TextField = boxField(i == at ? 0xE5483A : 0xD8D8D8);
                t.text = all[i][2];
                t.x = BOX_PAD;
                t.y = (BOX_ROW_H - t.height) / 2;
                t.width = BOX_COL_W - BOX_PAD - 4;
                r.addChild(t);
                r.addEventListener(MouseEvent.CLICK, guard(onBoxRow), false, 0, false);
                r.addEventListener(MouseEvent.ROLL_OVER, onBoxRowOver, false, 0, false);
                r.addEventListener(MouseEvent.ROLL_OUT, onBoxRowOut, false, 0, false);
                boxList.addChild(r);
            }
            layer.addChild(boxList);
            if (stage != null) {
                boxStage = stage;
                boxStage.addEventListener(MouseEvent.MOUSE_DOWN, onAnyDown, true, 0, false);
            }
            drawBox();
        }

        private var boxStage:Stage = null;

        private static function paintRow(r:Sprite, over:Boolean):void {
            r.graphics.clear();
            r.graphics.beginFill(over ? 0x3A1A14 : 0x000000, over ? 0.9 : 0.01);
            r.graphics.drawRect(1, 1, BOX_COL_W - 2, BOX_ROW_H - 1);
            r.graphics.endFill();
        }

        private static function onBoxRowOver(e:MouseEvent):void {
            paintRow(e.currentTarget as Sprite, true);
        }

        private static function onBoxRowOut(e:MouseEvent):void {
            paintRow(e.currentTarget as Sprite, false);
        }

        private function closeBox():void {
            if (boxStage != null) {
                boxStage.removeEventListener(MouseEvent.MOUSE_DOWN, onAnyDown, true);
                boxStage = null;
            }
            if (boxList != null) {
                if (boxList.parent != null) {
                    boxList.parent.removeChild(boxList);
                }
                boxList = null;
                drawBox();
            }
        }

        // a press outside the box and the list closes the list
        private function onAnyDown(e:MouseEvent):void {
            var d:DisplayObject = e.target as DisplayObject;
            while (d != null) {
                if (d == boxList || d == box) {
                    return;
                }
                d = d.parent;
            }
            closeBox();
        }

        private function onBoxRow(e:Event):void {
            var i:int = int(String(e.currentTarget.name).substr(1));
            closeBox();
            if (i == at) {
                return;
            }
            leaveSet(function ():void {
                show(i, 0);
                share(i);
            });
        }

        // the other tabs follow, unless they show all shapers or a loadout that isn't saved
        private function share(i:int):void {
            var s:Object = shapers();
            var key:int = ItemSetData.SHAPERS[i][0];
            if (s == null || int(s.shaperKey) == 0 || int(s.shaperKey) == key || screen.ext.IsLoadoutModified()) {
                return;
            }
            s.pick(key);
            api.keep("seen", key);
        }

        // ---- the right side ----

        private function drawSide():void {
            while (side.numChildren > 0) {
                side.removeChildAt(0);
            }
            if (sel == null) {
                sideFits(0);
                return;
            }
            var it:Object = sel.item;
            var y:Number = 66;
            place(pic(it.icon, 64), SIDE_X, y, side);
            var t:TextField = label(20, ItemSetData.colour(it));
            t.text = it.title;
            put(t, SIDE_X + 74, y - 2, SIDE_W - 74, side);
            t = label(13, 0xCCCCCC);
            t.text = ItemSetData.kindLabel(it);
            put(t, SIDE_X + 74, y + 24, SIDE_W - 74, side);
            place(vim(19), SIDE_X + 74, y + 43, side);
            t = gold(15, "left");
            t.text = ItemSetData.thousands(it.cost);
            put(t, SIDE_X + 92, y + 44, 120, side);
            y += 76;
            for each (var s:Array in it.stats) {
                put(html(13, ItemSetData.runs(s), SIDE_W), SIDE_X, y, SIDE_W, side);
                y += 17;
            }
            y += 5;
            for each (var p:String in ItemSetData.texts(it)) {
                t = html(13, p, SIDE_W);
                put(t, SIDE_X, y, SIDE_W, side);
                y += t.textHeight + 6;
            }
            sideFits(Math.max(y - 6, drawRoute(it, y + 4)));
        }

        // the details end at y: the panel's bar takes what lies under the panel's end
        private function sideFits(y:Number):void {
            sideOver = Math.max(0, Math.ceil(y - SIDE_END));
            sideBar.setScrollProperties(SIDE_END - SIDE_TOP, 0, sideOver, 42);
            sideBar.enabled = sideBar.mouseChildren = sideOver > 0;
            sideTo(0);
        }

        private function sideTo(p:Number):void {
            p = Math.round(Math.max(0, Math.min(sideOver, p)));
            side.y = -p;
            if (sideBar.position != p) {
                sideBar.position = p;
            }
        }

        // what the item is made from and into, from y 360 or under the text (top): a column per tier, 100 apart, lines and
        // arrows between them; returns where it ends
        private function drawRoute(it:Object, top:Number):Number {
            var cols:Array = data.route(it);
            if (cols.length == 0) {
                return 0;
            }
            var most:int = 1, own:int = 0;
            for (var c:int = 0; c < cols.length; c++) {
                most = Math.max(most, cols[c].length);
                if (cols[c].indexOf(it) >= 0) {
                    own = c;
                }
            }
            var y:Number = Math.max(top, 360);
            var roomy:Boolean = y + most * 48 <= SIDE_END - 2;
            var size:Number = roomy ? 32 : 24, step:Number = roomy ? 48 : 40;
            if (y + most * step > SIDE_END - 2) {
                y = Math.max(top, SIDE_END - 2 - most * step);
                step = Math.max(SIDE_ROW, Math.min(step, (SIDE_END - 2 - y) / most));
            }
            var mid:Number = y + (most * step - (step - size)) / 2;
            var art:Shape = new Shape();
            side.addChild(art);
            var g:Graphics = art.graphics;
            for (c = 0; c < cols.length; c++) {
                var x:Number = SIDE_X + c * 100;
                for (var i:int = 0; i < cols[c].length; i++) {
                    var m:Number = middleOf(mid, cols[c].length, i, size, step);
                    place(pic(cols[c][i].icon, size), x, m - size / 2, side);
                    var t:TextField = label(12, ItemSetData.colour(cols[c][i]));
                    t.text = cols[c][i].title;
                    put(t, x, m + size / 2 + 1, 98, side);
                    // from each item to the ones of the next column it goes into
                    for (var j:int = 0; c + 1 < cols.length && j < cols[c + 1].length; j++) {
                        var next:Object = cols[c + 1][j];
                        if (next.from.indexOf(cols[c][i].name) >= 0 || cols[c][i].into.indexOf(next.name) >= 0) {
                            link(g, x + size + 2, m, x + 100, middleOf(mid, cols[c + 1].length, j, size, step), x + 66);
                        }
                    }
                }
            }
            return y + most * step;
        }

        private static function middleOf(mid:Number, n:int, i:int, size:Number, step:Number):Number {
            return mid - (n * step - (step - size)) / 2 + i * step + size / 2;
        }

        private static function link(g:Graphics, x1:Number, y1:Number, x2:Number, y2:Number, turn:Number):void {
            g.lineStyle();
            g.beginFill(GREEN);
            g.drawRect(x1, y1 - 1, turn - x1, 2);
            g.drawRect(turn, y2 - 1, x2 - 8 - turn, 2);
            g.endFill();
            if (y1 != y2) {
                g.beginFill(GREEN);
                g.drawRect(turn, Math.min(y1, y2) - 1, 2, Math.abs(y2 - y1) + 2);
                g.endFill();
            }
            g.beginFill(GREEN);
            g.moveTo(x2 - 8, y2 - 5);
            g.lineTo(x2, y2);
            g.lineTo(x2 - 8, y2 + 5);
            g.lineTo(x2 - 8, y2 - 5);
            g.endFill();
        }

        // ---- the end ----

        private function onGone(e:Event):void {
            if (e.target != this) {
                return;
            }
            var was:Boolean = on && !ended;
            removeEventListener(Event.ENTER_FRAME, onFrame);
            try {
                if (was) {
                    on = false; // nothing is drawn any more
                    keepNote();
                }
                ended = true;
                endDrag();
                closeBox();
                hideStarTip();
                closePopup();
            } catch (err:Error) {
            }
            ended = true;
        }
    }
}
