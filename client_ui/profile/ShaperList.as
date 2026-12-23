// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// The Profile's Career panel with every shaper the player has games with (PROFILE4), in the place of EA's chart of the
// five most played: a row per shaper with its icon, its name, EA's three bars (games, wins, losses, in EA's colours and
// under EA's legend) with their numbers, and the win rate in whole percent; two of the game's tabs sort it (Most
// played, Win rate), and it scrolls by whole rows (the wheel over the list, or the game's scroll bar).
//
// ProfileModes drives it: step() every frame while the screen shows, drop() when it goes. The server sends every
// shaper, and the exe patch allshapers makes the client keep them (as shipped it drops all but five, and the list shows
// those). EA's chart stays under the list, its boxes hidden: it draws every shaper too, but has room for five, so when
// anything here fails it shows again without its bars past the fifth (fail(), cutChart()). It isn't given another list:
// its setter throws while its icons are still being made.
//
// The list lies in the screen's own container (a layout box takes the mouse over its whole width), placed by the
// panel's bounds and drawn in the panel's units, and shows no earlier than the panel does. It calls no native but the
// layout's lookup of the two boxes.
package {
    import flash.display.Bitmap;
    import flash.display.DisplayObject;
    import flash.display.DisplayObjectContainer;
    import flash.display.Loader;
    import flash.display.LoaderInfo;
    import flash.display.Shape;
    import flash.display.Sprite;
    import flash.events.Event;
    import flash.events.IOErrorEvent;
    import flash.events.MouseEvent;
    import flash.geom.Point;
    import flash.geom.Rectangle;
    import flash.net.URLRequest;
    import flash.text.TextField;
    import flash.text.TextFormat;
    import flash.utils.getDefinitionByName;
    import flash.utils.getQualifiedClassName;
    import opendawngate.GameTabs;

    public class ShaperList {
        private static const EA_ROWS:int = 5;                 // EA's chart: its icon boxes and its bars' height
        private static const CHART_ROW:String = "ChartBars";   // a row's three bars (ShaperChartView.as)
        private static const CHART_BOXES:Array = ["chartContent", "iconContent"]; // its boxes (gameStatsChartViewLayout)
        private static const SCROLL_BAR:String = "MSCScrollBar003"; // the front end's (the Collection's sort list)
        private static const GAMES:String = "games";
        private static const RATE:String = "rate";
        // in the panel's units (playerprofile_manifest.json's shaperChartRoot: borders 7, 35 to the legend, 22 high, 6)
        private static const SIDE:Number = 7;
        private static const TOP:Number = 63;
        private static const BOTTOM:Number = 7;
        private static const TITLE_BOTTOM:Number = 30;        // the title's bar, whose middle the sort tabs take
        private static const TAB_SCALE:Number = 0.8;
        private static const TAB_LEAST:Number = 70;
        private static const TAB_MOST:Number = 160;
        private static const ROW_LEAST:Number = 58;           // a row's least height; the rows fill the list's
        private static const ICON:Number = 48;
        private static const TEXT_X:Number = 60;              // the name and the bars, right of the icon
        private static const RATE_W:Number = 78;
        private static const NUMBER_W:Number = 34;            // a bar's number, right of it
        private static const BAR_Y:Number = 24;               // the first bar, under the name
        private static const BAR_H:Number = 7;
        private static const BAR_GAP:Number = 5;              // between the list and the scroll bar
        private static const COLORS:Array = [0x99683D, 0x7092BD, 0xBE382A]; // games, wins, losses (shaperChartCustomData)
        private static const NAME_COLOR:uint = 0xEBE3D3;
        private static const TEXT_COLOR:uint = 0xBFBFBF;
        private static const LINE_COLOR:uint = 0x808080;
        private static const WAIT_FRAMES:int = 60;            // without a place for the list, then EA's chart
        private static const FADE:Number = 0.1;               // a frame's share of the first showing

        private var note:Function;                      // ProfileModes' note(key, text)
        private var sort:String = GAMES;                // the chosen order, until the game closes
        private var boxes:Array = [];                   // EA's chart: the CHART_BOXES
        private var root:Sprite = null;                 // everything of ours while a screen is shown
        private var hit:Sprite = null;                  // takes the wheel between the rows
        private var tabs:GameTabs = null;
        private var bar:Object = null;                  // the scroll bar, null: the wheel alone
        private var barWidth:Number = 0;
        private var data:Object = null;                 // the numbers shown: the screen's data and its list
        private var source:Array = null;
        private var shapers:Array = [];                 // {id, name, icon, games, wins}, in the shown order
        private var most:int = 1;                       // the most games of any shaper: the bars' scale
        private var rows:Object = {};                   // id -> a row, made when first shown
        private var loaders:Array = [];
        private var top:int = 0;                        // the first row shown
        private var shown:int = 1;                      // and how many
        private var w:Number = 0;                       // the panel's size the rows are laid out for
        private var h:Number = 0;
        private var fade:Number = 0;
        private var failed:Boolean = false;             // EA's chart until the screen opens again
        private var waited:int = 0;                     // frames with data but no place for the list

        public function ShaperList(note:Function) {
            this.note = note;
        }

        // Every frame while the Profile screen shows: view is its PlayerProfileView, box the screen's container.
        // Whenever our list isn't the one that shows, for whatever reason, EA's chart is kept to its five rows.
        public function step(view:Object, box:DisplayObjectContainer):void {
            var ours:Boolean = false;
            if (!failed) {
                try {
                    ours = update(view, box);
                } catch (err:Error) {
                    fail(view, err);
                }
            }
            if (!ours) {
                try {
                    cutChart(view.gameStatsChartView);
                    if (failed || waited >= WAIT_FRAMES) {
                        showChart(view.gameStatsChartView);
                    }
                } catch (err2:Error) {
                }
            }
        }

        // true: the list has taken the panel over (also without a shaper to show)
        private function update(view:Object, box:DisplayObjectContainer):Boolean {
            var panel:Object = view.gameStatsChartView;
            var d:Object = view.playerProfileData;
            var list:Array = d != null ? d.shaperStatusList as Array : null;
            var dc:DisplayObject = panel != null ? panel.displayContainer as DisplayObject : null;
            if (list == null || dc == null || dc.stage == null || panel.viewLayout == null) {
                return false; // not there yet
            }
            var size:Rectangle = panel.bounds as Rectangle;
            if (size == null || !(size.width > 2 * RATE_W + TEXT_X) || !(size.height > TOP + BOTTOM + ROW_LEAST)
                    || !hideChart(panel)) {
                giveBack(panel); // no size or no layout yet, or no room for a list
                return false;
            }
            waited = 0;
            if (root == null) {
                make(box);
            }
            if (d !== data || list !== source) {
                data = d;
                source = list;
                take(list);
                top = 0;
                w = 0; // laid out again
            }
            place(box, dc);
            if (size.width != w || size.height != h) {
                w = size.width;
                h = size.height;
                layout();
            }
            // no earlier than the panel (its reveal), then faded in once
            var a:Number = shapers.length > 0 ? alphaOf(dc, box) : 0;
            if (a > 0.99 && fade < 1) {
                fade = Math.min(1, fade + FADE);
            }
            root.alpha = a * fade;
            root.visible = root.alpha > 0;
            if (box.getChildIndex(root) < box.numChildren - 2) { // the game types' row may be above it
                box.setChildIndex(root, box.numChildren - 1);
            }
            return true;
        }

        // The list goes, with one line in the log, once it couldn't have the panel for WAIT_FRAMES in a row (a reload may
        // take the layout away for a frame); step() then shows EA's chart.
        private function giveBack(panel:Object):void {
            if (++waited != WAIT_FRAMES) {
                return;
            }
            if (root != null) {
                root.visible = false;
            }
            note("room", "no room for the list of shapers, the game's chart shows: " + panel.bounds);
        }

        // The screen goes, or a new one comes: everything of ours out of it (our own objects only).
        public function drop():void {
            failed = false;
            waited = 0;
            boxes = [];
            data = null;
            source = null;
            shapers = [];
            top = 0;
            w = h = 0;
            fade = 0;
            for each (var ld:Loader in loaders) {
                try {
                    ld.contentLoaderInfo.removeEventListener(Event.COMPLETE, onIcon);
                    ld.contentLoaderInfo.removeEventListener(IOErrorEvent.IO_ERROR, onNoIcon);
                    ld.unload();
                } catch (err:Error) {
                }
            }
            loaders = [];
            rows = {};
            if (tabs != null) {
                tabs.drop();
                tabs = null;
            }
            if (bar != null) {
                bar.removeEventListener(Event.SCROLL, onScroll);
                bar = null;
            }
            hit = null;
            if (root != null) {
                root.removeEventListener(MouseEvent.MOUSE_WHEEL, onWheel, true);
                if (root.parent != null) {
                    root.parent.removeChild(root);
                }
                root = null;
            }
        }

        // EA's chart again (showChart, cutChart), until the screen opens the next time
        private function fail(view:Object, err:Error):void {
            note("shapers", "the list of shapers failed, the game's chart shows: " + err.message);
            try {
                drop();
            } catch (err2:Error) {
            }
            failed = true;
        }

        // ---- EA's chart ----

        // The chart's bars past the ones it has icon boxes for, hidden: every frame without our list, as each load makes
        // a new chart and places its bars at its first drawing. Its other children are the scale's numbers.
        private static function cutChart(panel:Object):void {
            var c:Object = panel != null ? panel.shaperChartView : null;
            var dc:DisplayObjectContainer = c != null && !c.disposed ? c.displayContainer as DisplayObjectContainer : null;
            if (dc == null || c.bounds == null || !(c.bounds.height > 0)) {
                return;
            }
            for (var i:int = 0; i < dc.numChildren; i++) {
                var o:DisplayObject = dc.getChildAt(i);
                if (getQualifiedClassName(o).indexOf(CHART_ROW) >= 0) {
                    o.visible = o.y < c.bounds.height * (EA_ROWS - 0.5) / EA_ROWS;
                }
            }
        }

        // its bars and icons hidden, every frame under our list (a box shows itself at its first draw with new content);
        // false: one of them isn't there (yet), and neither is changed
        private function hideChart(panel:Object):Boolean {
            for (var i:int = 0; i < CHART_BOXES.length; i++) {
                if (chartBox(panel, i) == null) {
                    return false;
                }
            }
            for each (var b:DisplayObject in boxes) {
                if (b.visible) {
                    b.visible = false;
                }
            }
            return true;
        }

        // and shown again, each one that is there, every frame while the list can't have the panel
        private function showChart(panel:Object):void {
            for (var i:int = 0; i < CHART_BOXES.length; i++) {
                var b:DisplayObject = chartBox(panel, i);
                if (b != null && !b.visible) {
                    b.visible = true;
                }
            }
        }

        // a box, looked up once (the lookup may be a native of the layout's) and again when it has left the stage
        private function chartBox(panel:Object, i:int):DisplayObject {
            var b:DisplayObject = boxes[i];
            if (b == null || b.stage == null) {
                b = boxes[i] = panel.viewLayout.find(CHART_BOXES[i]) as DisplayObject;
            }
            return b;
        }

        // ---- the numbers ----

        private function take(list:Array):void {
            shapers = [];
            most = 1;
            for each (var s:Object in list) {
                var games:int = int(s.gamesPlayed);
                if (games <= 0) {
                    continue;
                }
                // a shaper this copy doesn't have comes without a name and an icon
                shapers.push({id: String(s.shaperId), name: s.shaperName != null ? String(s.shaperName) : "",
                    icon: s.shaperIcon != null ? String(s.shaperIcon) : "", games: games,
                    wins: Math.max(0, Math.min(games, int(s.wins)))});
                most = Math.max(most, games);
            }
            shapers.sort(order);
        }

        // most played: games, then wins, then the name; win rate: the exact share, then games, then the name
        private function order(a:Object, b:Object):int {
            var d:Number = sort == RATE ? b.wins * a.games - a.wins * b.games : 0;
            if (d == 0) {
                d = b.games - a.games;
            }
            if (d == 0) {
                d = b.wins - a.wins;
            }
            if (d == 0) {
                return a.name < b.name ? -1 : (a.name > b.name ? 1 : 0);
            }
            return d < 0 ? -1 : 1;
        }

        // the win rate in whole percent: 100 only without a loss, 0 only without a win
        private static function percent(s:Object):int {
            if (s.wins == s.games || s.wins == 0) {
                return s.wins == 0 ? 0 : 100;
            }
            return Math.max(1, Math.min(99, Math.round(100 * s.wins / s.games)));
        }

        // ---- drawing ----

        private function make(box:DisplayObjectContainer):void {
            root = new Sprite();
            root.alpha = 0;
            root.visible = false;
            hit = new Sprite();
            root.addChild(hit);
            box.addChild(root);
            root.addEventListener(MouseEvent.MOUSE_WHEEL, onWheel, true, 0, false); // before the bar's own handler
            tabs = new GameTabs("ProfileShapers", onSort);
            root.addChild(tabs.bar);
            tabs.make([GAMES, RATE], ["Most played", "Win rate"], TAB_LEAST, false, TAB_MOST);
            tabs.paint(sort);
            try {
                bar = new (getDefinitionByName(SCROLL_BAR) as Class)();
                root.addChild(bar as DisplayObject);
                barWidth = bar.width;
                bar.focusable = false;
                bar.addEventListener(Event.SCROLL, onScroll, false, 0, false);
            } catch (err:Error) {
                note("bar", "no scroll bar " + SCROLL_BAR + ", the wheel alone: " + err.message);
                bar = null;
                barWidth = 0;
            }
        }

        // the panel's place and scale in the screen's container
        private function place(box:DisplayObjectContainer, dc:DisplayObject):void {
            var o:Point = box.globalToLocal(dc.localToGlobal(new Point(0, 0)));
            var p:Point = box.globalToLocal(dc.localToGlobal(new Point(100, 100)));
            root.x = o.x;
            root.y = o.y;
            root.scaleX = (p.x - o.x) / 100;
            root.scaleY = (p.y - o.y) / 100;
        }

        // how much of the panel shows: its own alpha and that of everything between it and the screen's container
        private static function alphaOf(dc:DisplayObject, box:DisplayObjectContainer):Number {
            var a:Number = 1;
            for (var o:DisplayObject = dc; o != null && o !== box; o = o.parent) {
                if (!o.visible) {
                    return 0;
                }
                a *= o.alpha;
            }
            return a;
        }

        // the tabs, the rows and the scroll bar for the panel's size and the shapers
        private function layout():void {
            var high:Number = h - TOP - BOTTOM;
            shown = Math.max(1, Math.floor(high / ROW_LEAST));
            var last:int = Math.max(0, shapers.length - shown);
            top = Math.max(0, Math.min(last, top));
            tabs.bar.scaleX = tabs.bar.scaleY = TAB_SCALE;
            tabs.bar.x = Math.round((w - tabs.rowWidth * TAB_SCALE) / 2);
            tabs.bar.y = TITLE_BOTTOM - tabs.rowHeight * TAB_SCALE;
            hit.graphics.clear();
            hit.graphics.beginFill(0, 0);
            hit.graphics.drawRect(0, TOP, w, high);
            hit.graphics.endFill();
            if (bar != null) {
                bar.visible = last > 0;
                bar.x = w - SIDE - barWidth;
                bar.y = TOP;
                bar.height = high;
                bar.setScrollProperties(shown, 0, last, 1);
                bar.position = top;
                bar.validateNow();
            }
            draw();
        }

        // the rows from top on; the others stay made, hidden
        private function draw():void {
            var listW:Number = w - 2 * SIDE - barWidth - BAR_GAP;
            var rowH:Number = (h - TOP - BOTTOM) / shown;
            var on:Object = {};
            for (var i:int = top; i < shapers.length && i < top + shown; i++) {
                var s:Object = shapers[i];
                var r:Object = rows[s.id];
                if (r == null) {
                    r = rows[s.id] = makeRow(s);
                }
                on[s.id] = true;
                r.sprite.x = SIDE;
                r.sprite.y = TOP + (i - top) * rowH;
                fill(r, s, listW, rowH, i > top);
            }
            for (var id:String in rows) {
                rows[id].sprite.visible = on[id] == true;
            }
        }

        private function makeRow(s:Object):Object {
            var r:Object = {sprite: new Sprite(), bars: [], numbers: []};
            var sp:Sprite = r.sprite;
            sp.mouseEnabled = false;
            sp.mouseChildren = false;
            r.line = sp.addChild(new Shape());
            r.icon = sp.addChild(icon(s.icon));
            r.name = sp.addChild(field("$Header", 17, NAME_COLOR, "left"));
            for (var k:int = 0; k < COLORS.length; k++) {
                r.bars.push(sp.addChild(new Shape())); // one Shape per figure: a Graphics joins its paths
                r.numbers.push(sp.addChild(field("$Body", 11, TEXT_COLOR, "left")));
            }
            r.rate = sp.addChild(field("$Header", 28, NAME_COLOR, "right"));
            root.addChildAt(sp, root.getChildIndex(hit) + 1);
            return r;
        }

        private function fill(r:Object, s:Object, listW:Number, rowH:Number, line:Boolean):void {
            r.line.graphics.clear();
            if (line) {
                r.line.graphics.beginFill(LINE_COLOR, 0.3);
                r.line.graphics.drawRect(0, 0, listW, 1);
                r.line.graphics.endFill();
            }
            r.icon.x = 4;
            r.icon.y = Math.round((rowH - ICON) / 2);
            r.name.text = s.name;
            r.name.x = TEXT_X - 2;
            r.name.y = 1;
            r.name.width = listW - TEXT_X - RATE_W;
            var room:Number = listW - TEXT_X - RATE_W - NUMBER_W;
            var values:Array = [s.games, s.wins, s.games - s.wins];
            var pitch:Number = (rowH - BAR_Y - 2) / values.length;
            for (var k:int = 0; k < values.length; k++) {
                var y:Number = Math.round(BAR_Y + k * pitch);
                var barW:Number = Math.max(2, Math.round(room * values[k] / most));
                var sh:Shape = r.bars[k];
                sh.graphics.clear();
                sh.graphics.beginFill(COLORS[k], 1);
                sh.graphics.drawRect(TEXT_X, y, barW, BAR_H);
                sh.graphics.endFill();
                var tf:TextField = r.numbers[k];
                tf.text = String(values[k]);
                tf.width = NUMBER_W;
                tf.x = TEXT_X + barW + 3;
                tf.y = y + BAR_H / 2 - tf.textHeight / 2 - 2;
            }
            r.rate.text = percent(s) + "%";
            r.rate.width = RATE_W;
            r.rate.x = listW - RATE_W;
            r.rate.y = Math.round((rowH - r.rate.textHeight) / 2) - 2;
        }

        private static function field(font:String, size:int, color:uint, align:String):TextField {
            var t:TextField = new TextField();
            t.embedFonts = true;
            t.selectable = false;
            t.mouseEnabled = false;
            t.multiline = false;
            t.wordWrap = false;
            t.defaultTextFormat = new TextFormat(font, size, color, null, null, null, null, null, align);
            t.height = size + 8;
            return t;
        }

        // a shaper's icon as the game's IconLoader loads it
        private function icon(path:String):Loader {
            var ld:Loader = new Loader();
            loaders.push(ld);
            ld.contentLoaderInfo.addEventListener(Event.COMPLETE, onIcon, false, 0, false);
            ld.contentLoaderInfo.addEventListener(IOErrorEvent.IO_ERROR, onNoIcon, false, 0, false);
            if (path.length > 0) {
                ld.load(new URLRequest("img://" + path));
            }
            return ld;
        }

        private function onIcon(e:Event):void {
            try {
                var ld:Loader = (e.target as LoaderInfo).loader;
                if (ld.content is Bitmap) {
                    (ld.content as Bitmap).smoothing = true;
                }
                ld.width = ld.height = ICON;
            } catch (err:Error) {
            }
        }

        private function onNoIcon(e:Event):void {
            note("icon", "a shaper's icon didn't load");
        }

        // ---- the mouse ----

        private function scrollTo(row:int):void {
            row = Math.max(0, Math.min(shapers.length - shown, row));
            if (row != top) {
                top = row;
                draw();
            }
        }

        // a notch is a row, whatever the event's delta
        private function onWheel(e:MouseEvent):void {
            try {
                e.stopPropagation();
                scrollTo(top + (e.delta > 0 ? -1 : 1));
                if (bar != null) {
                    bar.position = top;
                }
            } catch (err:Error) {
            }
        }

        // the scroll bar moved (dragged: between two rows, the nearer one shows)
        private function onScroll(e:Event):void {
            try {
                scrollTo(Math.round(bar.position));
            } catch (err:Error) {
            }
        }

        private function onSort(id:String):void {
            try {
                sort = id;
                tabs.paint(sort);
                shapers.sort(order);
                top = 0;
                layout();
            } catch (err:Error) {
            }
        }
    }
}
