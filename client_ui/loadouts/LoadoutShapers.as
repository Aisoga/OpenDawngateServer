// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// The Loadouts screen's shaper dropdown: each shaper has loadouts of its own beside the shared ones, and the page tabs
// show those of the shaper picked here ("All shapers": the shared ones, as the screen always showed them).
//
// The setup places this class on the Loadouts movie's root timeline with four added tags (the game's own bytecode stays
// as it is). The movie's root is the screen itself (maxis.Perks). The server sends every page in one list, each
// shaper's in a row and then the shared ones, and the page's id says whose it is: id >> 8 is the shaper's catalog id
// (its low 23 bits), 0 for a shared page (server/internal/blaze/shaperpages.go).
//
// How the tabs work: the game counts a page by its place in the whole list everywhere (its click, SetLoadoutIndex, the
// name field, UpdateLoadoutListItem after a save), so the class keeps that list whole. It gives EA's tab list a width
// with room for a tab for every page, moves the tabs so that the picked shaper's stand in view, and hides the others.
// The numbers on the tabs count within the shaper. A pick in the dropdown is a click on that shaper's tab, sent to the
// tab as the game's own click event: the game's "save your changes?" question and all else work as for any tab.
//
// The game first opens the screen on the first page of the list, which is a shaper's; the class then clicks the first
// shared one, once (not when the player left the screen on that very page). Without a shaper's page in the list (a
// server with --shaper-pages 0, an older one) it leaves the screen alone.
//
// Another class of ours in this movie can share the choice: LoadoutShapers.me, its shaperKey (0: all shapers), its
// shapers ([{key, name}], the dropdown's entries), pick(key), the event SHAPER on it after every change, and shown
// (false hides the dropdown; the page tabs are the screen's own, the class never touches their list's visibility).
package {
    import flash.display.DisplayObject;
    import flash.display.DisplayObjectContainer;
    import flash.display.Graphics;
    import flash.display.MovieClip;
    import flash.display.Sprite;
    import flash.events.Event;
    import flash.events.MouseEvent;
    import flash.external.ExternalInterface;
    import flash.text.TextField;
    import flash.text.TextFormat;
    import flash.utils.getDefinitionByName;

    public class LoadoutShapers extends MovieClip {
        public static const SHAPER:String = "dgShaper"; // dispatched on `me` when shaperKey or shapers changed
        public static var me:LoadoutShapers = null;     // the one of the screen on show, null without one

        // an empty sprite on the stage, named MARK and the page last open: the game loads this movie anew each time the
        // screen opens, so nothing here outlives it; the list's first page is shown again only to who picked it
        private static const MARK:String = "dgLoadoutPage";

        private static const ALL:String = "All shapers";
        private static const CHANGE:String = "change";       // flash.events.Event.CHANGE, the data provider's
        private static const CLICK:String = "buttonClick";   // scaleform.clik.events.ButtonEvent.CLICK
        private static const BUTTON_EVENT:String = "scaleform.clik.events.ButtonEvent";
        private static const MAX_ASSERTS:int = 3;
        private static const OPEN_FRAMES:int = 3; // the screen stands this many frames before the first shared tab's click

        // the shapers' names by key (the catalog id's low 23 bits), from the game's own data; a shaper that isn't here
        // is named after its unsaved pages ("<name> <n>")
        private static const NAMES:Array = [
            [5335516, "Amarynth"], [39423, "Ashabel"], [706428, "Basko"], [5335517, "Cerulean"],
            [5335504, "Desecrator"], [5335505, "Dibs"], [7662649, "Faris"], [5335501, "Fenmore"],
            [2639703, "Flin & Sgt. Buttersworth"], [5335515, "Freia"], [39422, "Kahgen"], [5335514, "Kel"],
            [39417, "Kensu"], [5335513, "Kindra"], [2809582, "King of Masks"], [281956, "Lillin"], [39420, "Marah"],
            [5335510, "Mikella"], [5299793, "Mina"], [5335511, "Moya"], [5335508, "Nissa"], [5335502, "Petrus"],
            [5335506, "Raina"], [5335512, "Renzo"], [7812625, "Ronan"], [39419, "Sakari"], [385591, "Salous"],
            [2626246, "Tess"], [5335507, "Varion"], [7152064, "Vex"], [6189022, "Viridian"], [4979674, "Viyana"],
            [5335518, "Voluc"], [5335509, "Zalgus"], [5335503, "Zeri"]
        ];

        // where things go, in the movie's coordinates (1366 x 768): the name field ends at x 745, the game's tabs
        // start at x 761 and may reach 1345; 26 is its tabs' width and height
        private static const BOX_X:Number = 761;
        private static const BOX_Y:Number = 3;
        private static const BOX_W:Number = 264;
        private static const BOX_H:Number = 26;
        private static const TABS_X:Number = 1041;
        private static const TAB_W:Number = 26;
        private static const COLUMNS:int = 3;
        private static const COL_W:Number = 194;
        private static const ROW_H:Number = 27;
        private static const TEXT_SIZE:int = 16;
        private static const PAD:Number = 10;

        private static const TEXT:uint = 0xD8D8D8;
        private static const PICKED:uint = 0xE5483A; // the game's selected tab's red
        private static const LINE:uint = 0x5C5C5C;
        private static const LINE_OVER:uint = 0x9A9A9A;
        private static const ARROW:uint = 0xA9A9A9;
        private static const ROW_OVER:uint = 0x3A1A14;

        private var screen:Object = null;    // maxis.Perks
        private var tabs:Object = null;      // its tab list (CLIK TileList)
        private var pages:Object = null;     // its pages (CLIK DataProvider), every shaper's and the shared ones
        private var groups:Array = [];       // [{key, name, first, count, last}]: a run of pages of one shaper
        private var view:int = -1;          // the group whose tabs stand in view
        private var opened:int = 0;          // frames since the pages came, until the first shared tab is clicked; -1 then
        private var own:Boolean = false;     // some page is a shaper's: the class rules the tabs
        private var broken:Boolean = false;
        private var ended:Boolean = false;
        private var asserts:int = 0;

        private var wanted:Boolean = true;   // shown's value, also before the dropdown is made
        private var layer:Sprite = null;
        private var box:Sprite = null;
        private var boxText:TextField = null;
        private var boxOver:Boolean = false;
        private var list:Sprite = null;      // the open list, or null

        public function LoadoutShapers() {
            super();
            mouseEnabled = false;
            mouseChildren = false;
            addEventListener(Event.ENTER_FRAME, onFrame, false, 0, false);
            addEventListener(Event.REMOVED_FROM_STAGE, onGone, false, 0, false);
        }

        // ---- for another class of ours ----

        // the picked shaper's key, 0 for all shapers (the shared pages)
        public function get shaperKey():int {
            return view >= 0 ? int(groups[view].key) : 0;
        }

        // the dropdown's entries, [{key, name}]: all shapers (key 0) first, then the shapers by name
        public function get shapers():Array {
            var out:Array = [];
            for each (var g:Object in entries()) {
                out.push({key: g.key, name: g.name});
            }
            return out;
        }

        // whether the dropdown shows; hiding it closes its list. The choice stays and pick works all the same.
        public function get shown():Boolean {
            return wanted;
        }

        public function set shown(v:Boolean):void {
            wanted = v;
            if (!v) {
                closeList();
            }
            if (layer != null) {
                layer.visible = v;
            }
        }

        // shows a shaper's tabs and opens the page last open there (its first one before)
        public function pick(key:int):void {
            for (var i:int = 0; i < groups.length; i++) {
                if (groups[i].key == key) {
                    if (i != view) {
                        click(int(groups[i].last));
                    }
                    return;
                }
            }
        }

        // ---- the screen ----

        private function say(s:String):void {
            if (asserts >= MAX_ASSERTS) {
                return;
            }
            asserts++;
            try {
                ExternalInterface.call("Assert", "LoadoutShapers: " + s);
            } catch (e:Error) {
            }
        }

        private function onFrame(e:Event):void {
            if (ended || broken) {
                return;
            }
            try {
                if (screen == null && !find()) {
                    return;
                }
                if (!own) {
                    return;
                }
                follow();
                if (opened >= 0 && ++opened > OPEN_FRAMES) {
                    opened = -1;
                    if (int(tabs.selectedIndex) <= 0 && view >= 0 && groups[view].key == 0) {
                        click(int(groups[view].first)); // the game opened the list's first page, a shaper's
                    }
                }
            } catch (err:Error) {
                broken = true;
                say("frame: " + err.message);
            }
        }

        private function find():Boolean {
            var r:Object = parent;
            if (r == null || r.mcLoadoutList == null || r.LoadoutsData == null) {
                return false; // the screen makes its list a frame after it stands
            }
            screen = r;
            tabs = r.mcLoadoutList;
            pages = r.LoadoutsData;
            me = this;
            // after the tab list's own listener, which marks it for a redraw
            pages.addEventListener(CHANGE, onPages, false, -100, false);
            onPages(null);
            return true;
        }

        // the game filled the list (again): whose pages stand where, their numbers, a tab for each
        private function onPages(e:Event):void {
            if (ended || broken) {
                return;
            }
            try {
                var before:Array = groups;
                groups = [];
                own = false;
                var g:Object = null;
                for (var i:int = 0; i < pages.length; i++) {
                    var id:uint = uint(pages[i].id);
                    var key:int = id >>> 8;
                    if (g == null || g.key != key) {
                        g = {key: key, name: key == 0 ? ALL : "", first: i, count: 0, last: i};
                        groups.push(g);
                        own = own || key != 0;
                    }
                    g.count++;
                }
                if (!own) {
                    groups = [];
                    return;
                }
                for each (g in groups) {
                    if (g.key != 0) {
                        g.name = nameOf(g);
                    }
                    for each (var b:Object in before) {
                        if (b.key == g.key && b.last - b.first < g.count) {
                            g.last = g.first + (b.last - b.first);
                        }
                    }
                    for (i = 0; i < g.count; i++) {
                        pages[g.first + i].label = String(i + 1);
                    }
                }
                tabs.width = pages.length * TAB_W + 1;
                tabs.invalidateData();
                tabs.validateNow();
                build();
                view = -1;
                follow();
            } catch (err:Error) {
                broken = true;
                say("pages: " + err.message);
            }
        }

        private function nameOf(g:Object):String {
            for (var i:int = 0; i < NAMES.length; i++) {
                if (NAMES[i][0] == g.key) {
                    return NAMES[i][1];
                }
            }
            for (i = g.count - 1; i >= 0; i--) {
                var t:String = String(pages[g.first + i].tooltip);
                var end:String = " " + (i + 1);
                if (t.length > end.length && t.substr(t.length - end.length) == end) {
                    return t.substr(0, t.length - end.length);
                }
            }
            return "Shaper " + g.key;
        }

        // the tabs in view are the selected page's shaper's (a click here or in the dropdown, the game's own choice)
        private function follow():void {
            var i:int = int(tabs.selectedIndex);
            var at:int = -1;
            for (var k:int = 0; k < groups.length; k++) {
                if (i >= groups[k].first && i < groups[k].first + groups[k].count) {
                    at = k;
                }
            }
            if (opened >= 0 && i <= 0 && !marked(uint(pages[0].id))) { // before the first shared tab's click: the shared ones stand there already
                for (k = 0; k < groups.length; k++) {
                    if (groups[k].key == 0) {
                        at = k;
                    }
                }
            } else if (at >= 0) {
                groups[at].last = i;
                mark(uint(pages[i].id));
            }
            if (at < 0) {
                at = view >= 0 ? view : 0;
            }
            var g:Object = groups[at];
            var first:Object = tabs.getRendererAt(g.first);
            if (first == null) {
                return; // no tabs yet
            }
            // the list itself takes no clicks, only its tabs do: moved and this wide it lies over the whole row, the name
            // field and the Spiritstones and Sparks tabs with it
            if (tabs.mouseEnabled) {
                tabs.mouseEnabled = false;
            }
            // the tab before and the tab after tell whether a redraw showed the others again
            var other:int = g.first > 0 ? g.first - 1 : g.first + g.count;
            var o:Object = tabs.getRendererAt(other);
            if (at == view && (o == null || !o.visible)) {
                return;
            }
            for (k = 0; k < pages.length; k++) {
                var t:Object = tabs.getRendererAt(k);
                var on:Boolean = k >= g.first && k < g.first + g.count;
                if (t != null && t.visible != on) {
                    t.visible = on;
                }
            }
            // the tabs' container undoes its list's stretching, so a shift inside the list counts by its scale
            var c:DisplayObject = DisplayObject(first).parent;
            c.x = (TABS_X - tabs.x - g.first * TAB_W) * c.scaleX;
            if (at != view) {
                view = at;
                redraw();
                dispatchEvent(new Event(SHAPER));
            }
        }

        private var marker:Sprite = null;

        private function marked(id:uint):Boolean {
            return stage != null && stage.getChildByName(MARK + id) != null;
        }

        private function mark(id:uint):void {
            if (stage == null || (marker != null && marker.name == MARK + id)) {
                return;
            }
            for (var i:int = 0; marker == null && i < stage.numChildren; i++) {
                var d:DisplayObject = stage.getChildAt(i);
                if (d.name != null && d.name.indexOf(MARK) == 0) {
                    marker = d as Sprite;
                }
            }
            if (marker == null) {
                marker = new Sprite();
                marker.mouseEnabled = false;
                marker.visible = false;
                stage.addChild(marker);
            }
            marker.name = MARK + id;
        }

        // the game's own click on a tab
        private function click(i:int):void {
            var t:Object = tabs.getRendererAt(i);
            if (t == null) {
                return;
            }
            var c:Class = getDefinitionByName(BUTTON_EVENT) as Class;
            t.dispatchEvent(new c(CLICK));
        }

        // ---- the dropdown ----

        private function entries():Array {
            var out:Array = [];
            for each (var g:Object in groups) {
                if (g.key == 0) {
                    out.unshift(g);
                } else {
                    out.push(g);
                }
            }
            return out;
        }

        private function build():void {
            if (layer != null) {
                return;
            }
            layer = new Sprite();
            layer.visible = wanted;
            box = new Sprite();
            box.x = BOX_X;
            box.y = BOX_Y;
            box.buttonMode = true;
            box.mouseChildren = false;
            boxText = field(TEXT_SIZE, TEXT);
            boxText.x = PAD;
            boxText.y = (BOX_H - boxText.height) / 2;
            boxText.width = BOX_W - 2 * PAD - 16;
            box.addChild(boxText);
            box.addEventListener(MouseEvent.CLICK, onBoxClick, false, 0, false);
            box.addEventListener(MouseEvent.ROLL_OVER, onBoxOver, false, 0, false);
            box.addEventListener(MouseEvent.ROLL_OUT, onBoxOut, false, 0, false);
            layer.addChild(box);
            DisplayObjectContainer(screen).addChild(layer);
            redraw();
        }

        private function redraw():void {
            if (box == null) {
                return;
            }
            var g:Graphics = box.graphics;
            g.clear();
            g.lineStyle(1, boxOver || list != null ? LINE_OVER : LINE);
            g.beginFill(0x000000, 0.55);
            g.drawRect(0, 0, BOX_W, BOX_H);
            g.endFill();
            g.lineStyle();
            g.beginFill(ARROW);
            var x:Number = BOX_W - PAD - 10, y:Number = BOX_H / 2 - 2;
            g.moveTo(x, y);
            g.lineTo(x + 10, y);
            g.lineTo(x + 5, y + 5);
            g.lineTo(x, y);
            g.endFill();
            boxText.text = view >= 0 ? String(groups[view].name) : ALL;
        }

        private function onBoxClick(e:MouseEvent):void {
            if (list != null) {
                closeList();
            } else {
                openList();
            }
        }

        private function onBoxOver(e:MouseEvent):void {
            boxOver = true;
            redraw();
        }

        private function onBoxOut(e:MouseEvent):void {
            boxOver = false;
            redraw();
        }

        private function openList():void {
            if (broken || ended) {
                return;
            }
            var es:Array = entries();
            var rows:int = Math.ceil(es.length / COLUMNS);
            list = new Sprite();
            list.x = BOX_X;
            list.y = BOX_Y + BOX_H;
            list.graphics.lineStyle(1, LINE_OVER);
            list.graphics.beginFill(0x0E0E0E, 0.97);
            list.graphics.drawRect(0, 0, COLUMNS * COL_W, rows * ROW_H);
            list.graphics.endFill();
            for (var i:int = 0; i < es.length; i++) {
                var row:Sprite = new Sprite();
                row.x = int(i / rows) * COL_W;
                row.y = (i % rows) * ROW_H;
                row.buttonMode = true;
                row.mouseChildren = false;
                row.name = "k" + es[i].key;
                paintRow(row, false);
                var t:TextField = field(TEXT_SIZE, view >= 0 && es[i] == groups[view] ? PICKED : TEXT);
                t.text = String(es[i].name);
                t.x = PAD;
                t.y = (ROW_H - t.height) / 2;
                t.width = COL_W - PAD - 4;
                row.addChild(t);
                row.addEventListener(MouseEvent.CLICK, onRowClick, false, 0, false);
                row.addEventListener(MouseEvent.ROLL_OVER, onRowOver, false, 0, false);
                row.addEventListener(MouseEvent.ROLL_OUT, onRowOut, false, 0, false);
                list.addChild(row);
            }
            layer.addChild(list);
            DisplayObjectContainer(screen).addChild(layer); // above the board, which puts its own things on top
            if (stage != null) {
                stage.addEventListener(MouseEvent.MOUSE_DOWN, onAnyDown, true, 0, false);
            }
            redraw();
        }

        private static function paintRow(row:Sprite, over:Boolean):void {
            row.graphics.clear();
            row.graphics.beginFill(over ? ROW_OVER : 0x000000, over ? 0.9 : 0.01);
            row.graphics.drawRect(1, 1, COL_W - 2, ROW_H - 1);
            row.graphics.endFill();
        }

        private function closeList():void {
            if (list == null) {
                return;
            }
            for (var i:int = 0; i < list.numChildren; i++) {
                var row:DisplayObject = list.getChildAt(i);
                row.removeEventListener(MouseEvent.CLICK, onRowClick);
                row.removeEventListener(MouseEvent.ROLL_OVER, onRowOver);
                row.removeEventListener(MouseEvent.ROLL_OUT, onRowOut);
            }
            if (list.parent != null) {
                list.parent.removeChild(list);
            }
            list = null;
            if (stage != null) {
                stage.removeEventListener(MouseEvent.MOUSE_DOWN, onAnyDown, true);
            }
            redraw();
        }

        private function onRowClick(e:MouseEvent):void {
            var key:int = int(DisplayObject(e.currentTarget).name.substr(1));
            closeList();
            try {
                pick(key);
            } catch (err:Error) {
                say("pick: " + err.message);
            }
        }

        private function onRowOver(e:MouseEvent):void {
            paintRow(e.currentTarget as Sprite, true);
        }

        private function onRowOut(e:MouseEvent):void {
            paintRow(e.currentTarget as Sprite, false);
        }

        // a press outside the box and the list closes the list
        private function onAnyDown(e:MouseEvent):void {
            var d:DisplayObject = e.target as DisplayObject;
            while (d != null) {
                if (d == list || d == box) {
                    return;
                }
                d = d.parent;
            }
            closeList();
        }

        // ---- the end ----

        private function onGone(e:Event):void {
            if (e.target != this) {
                return;
            }
            ended = true;
            closeList();
            removeEventListener(Event.ENTER_FRAME, onFrame);
            if (pages != null) {
                pages.removeEventListener(CHANGE, onPages, false);
            }
            if (me == this) {
                me = null;
            }
        }

        private static function field(size:int, color:uint):TextField {
            var t:TextField = new TextField();
            t.embedFonts = true;
            t.selectable = false;
            t.mouseEnabled = false;
            t.multiline = false;
            t.wordWrap = false;
            t.defaultTextFormat = new TextFormat("$Body", size, color);
            t.height = size + 8;
            return t;
        }
    }
}
