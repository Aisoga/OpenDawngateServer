// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// The player's own item sets in the match's shop: the drop-down over the row of recommended items lists "Recommended
// Items" and then the played shaper's sets by slot, and shows the set the player marked at the first opening.
//
// The sets come from ItemSets (client_ui/itemsets/ItemSets.as, in the front end's code movie), found by its name; this
// class only reads them, and opens no connection. Everything on the screen is the game's own: the drop-down, the
// headings, the icons, their tooltips, ticks and clicks. The sets become more entries of the game's own list of builds,
// through two of the shop's callbacks that the movie never uses and the exe patch "shopsets" fills
// (server/internal/setup/exepatch/shopsets.go):
//   MaxisItemShop.OnSearchSubmit(o)        writes o.shaper, the played shaper's Noun name ("PC_Alpha.Noun")
//   MaxisItemShop.OnResultClicked(op, v)   1 a new build, 2 a new heading in it, 3 the character v, 4 the item with the
//                                          index v of the match's item list: true when done, false when refused
//                                          5 the name of the item with the index v ("Basic_Life.Item"), false past the end
//                                          6 the row's selection frame put on the selected item, hidden without it
//                                          each answers null without the patch
//
// When: opening the shop fills the match's item list, then the drop-down's provider (mcRecItems.Builds) and calls the
// provider's invalidate(), all in one call before the shop is drawn. This class listens to that CHANGE behind the movie's
// own handler and adds the sets in the same call, so no frame shows the shop without them; after every refill again. What
// the player picked stays for the match (`pick`).
//
// Before every redraw of the row (clean()) the icon whose tooltip is up gets its roll-out, and all icons and headings are
// taken off and the headings widened: a part taken off the stage gets no roll-out by itself, and the movie gives a
// heading its text's width only when it puts it on. After it (6) the game puts its selection frame right. The drop-down
// gets no scroll bar (all entries show; the bar logs errors), and the open list is closed with the shop, as it lies on the
// stage and not in the shop.
//
// No set leaves the row (shorten()): where the game would draw it wider than its room, the widest headings end in "...",
// only as far as needed; so does a name too long for the drop-down. A set that fits stays as the player typed it.
//
// Without a set to show for the played shaper, for a spectator (the game's player is the watched one there), without
// ItemSets or without the patch nothing of the shop is touched. An error ends the class for the match, with the shop on
// Recommended Items; nothing is logged.
//
// Build: re/scripts/build_picker.py build shopsets (the Apache Flex SDK's mxmlc).
package {
    import flash.display.MovieClip;
    import flash.events.Event;
    import flash.events.MouseEvent;
    import flash.external.ExternalInterface;
    import flash.utils.getDefinitionByName;

    public class ShopSets extends MovieClip {
        private static const SETS:String = "ItemSets";
        private static const INDEX_CHANGE:String = "listIndexChange";   // scaleform.clik.events.ListEvent
        private static const LIST_MAX:int = 128;               // the game's own limit of the match's item list
        private static const WIDE:Number = 400;                // a heading's width while the game measures its text
        private static const HEADING_MAX:int = 18;             // the patch's limit of a heading's letters
        private static const DOTS:String = "...";
        // the row as the game lays it out: icons 44 wide, 52 apart, a group as wide as its heading or its icons, 32 between
        // two groups, the whole on the panel's middle; the panel is 1010 wide inside
        private static const ICON:int = 52;
        private static const ICON_GAP:int = 8;
        private static const GROUP_GAP:int = 32;
        private static const ROOM:int = 976;
        private static const NAME_ROOM:int = 254;              // the drop-down's 220, its font 12 high and a heading's 14
        private static const VARIANT:String = "_mod_";         // <name>_mod_<id>: the match's mod's own record

        private var shop:Object = null;
        private var builds:Object = null;                      // the drop-down's DataProvider
        private var select:Object = null;                      // the drop-down
        private var shown:Boolean = false;
        private var look:Boolean = true;                       // the list may lack the sets
        private var touched:Boolean = false;                   // the shop had sets of ours
        private var over:Boolean = false;                      // an error ended the class
        private var base:int = 0;                              // the game's entries before ours
        private var slots:Array = [];                          // our entries' slots
        private var last:Object = null;                        // our last entry: at the provider's end while ours are in
        private var shaper:String = "";                        // whose sets they are
        private var pick:int = -1;                             // the slot the player picked, 0 Recommended Items, -1 none

        public function ShopSets() {
            super();
            mouseEnabled = false;
            mouseChildren = false;
            addEventListener(Event.ENTER_FRAME, onFrame);
        }

        private function onFrame(e:Event):void {
            try {
                if (shop == null) {
                    var r:Object = root;
                    if (r == null || r.mcRecItems == null || r.mcRecItems.Builds == null || r.mcRecItems.mcBuildSelect == null) {
                        return;
                    }
                    shop = r;
                    builds = shop.mcRecItems.Builds;
                    select = shop.mcRecItems.mcBuildSelect;
                    builds.addEventListener(Event.CHANGE, onRedraw, false, 10);      // before the movie's own handlers
                    select.addEventListener(INDEX_CHANGE, onRedraw, false, 10);
                    builds.addEventListener(Event.CHANGE, onRedrawn, false, -5);     // behind them
                    select.addEventListener(INDEX_CHANGE, onPicked, false, -5);
                    builds.addEventListener(Event.CHANGE, onRefilled, false, -10);
                } else if (shop.mcRecItems == null || shop.mcRecItems.Builds == null) {
                    detach();                                                       // the shop's end
                    return;
                }
                if (shop.visible != shown) {
                    shown = shop.visible;
                    if (shown) {
                        look = true;
                    } else if (touched) {
                        rollOut();
                        if (select.isOpen()) {
                            select.close();
                        }
                    }
                }
                if (look) {
                    add();
                }
            } catch (err:Error) {
                quit();
            }
        }

        // the provider was filled, by the game or by us: before the movie asks the game to draw the row
        private function onRedraw(e:Event):void {
            if (touched) {
                try {
                    clean();
                } catch (err:Error) {
                    quit();
                }
            }
        }

        // after the game drew it: its selection frame stays where the build before had it
        private function onRedrawn(e:Event):void {
            if (touched) {
                try {
                    call(6, 0);
                } catch (err:Error) {
                    quit();
                }
            }
        }

        private function onPicked(e:Event):void {
            if (!touched) {
                return;
            }
            try {
                call(6, 0);
                if (ours()) {                                  // not while a refill puts it back to 0
                    var i:int = select.selectedIndex - base;
                    pick = i >= 0 && i < slots.length ? slots[i] : 0;
                }
            } catch (err:Error) {
                quit();
            }
        }

        private function onRefilled(e:Event):void {
            if (over || ours()) {
                return;                                        // the event's rest after quit(), or our own invalidate()
            }
            look = true;
            try {
                add();
            } catch (err:Error) {
                quit();
            }
        }

        private function ours():Boolean {
            return last != null && builds.length > 0 && builds[builds.length - 1] === last;
        }

        // the row as before its first set: no tooltip, no icon and no heading on it, so that the game measures each
        // heading in one line and SetVisibleCount gives each the width of its own text
        private function clean():void {
            if (shop.mcRecItems.Items == null) {
                return;
            }
            rollOut();
            shop.mcRecItems.SetVisibleCount(0, 0);
            for each (var label:Object in shop.mcRecItems.Labels) {
                label.width = WIDE;
            }
        }

        // the game's own roll-out for the icon whose tooltip is up
        private function rollOut():void {
            for each (var icon:Object in shop.mcRecItems.Items) {
                if (icon != null && icon.Tooltip != null) {
                    icon.dispatchEvent(new MouseEvent(MouseEvent.ROLL_OUT));
                }
            }
        }

        private function add():void {
            if (builds.length == 0) {
                return;                                        // not filled yet: the next frame or refill
            }
            look = false;
            if (ours()) {
                return;
            }
            var sets:Object = itemSets();
            if (sets == null || !sets.known || ExternalInterface.call("Global.IsPlayerSpectating") == true) {
                return;
            }
            var who:Object = {};
            ExternalInterface.call("MaxisItemShop.OnSearchSubmit", who);
            if (who.shaper == null) {
                return;                                        // no patch, or no player
            }
            var key:String = baseName(String(who.shaper), ".Noun");
            var state:Object = sets.state(key);
            if (state == null || state.sets == null || state.sets.length == 0) {
                return;
            }
            var ids:Object = catalog();
            if (ids == null) {
                look = true;                                   // no item list yet: the next frame or refill
                return;
            }
            if (key != shaper) {
                shaper = key;
                pick = -1;
            }
            var list:Array = [];
            for each (var set:Object in state.sets) {
                var rows:Array = sold(set, ids);
                if (rows.length > 0) {
                    list.push({slot: int(set.slot), name: String(set.name), rows: rows});
                }
            }
            shorten(list);
            var n:int = builds.length;
            var mine:Array = [];
            var at:Array = [];
            for each (var one:Object in list) {
                if (call(1, 0) !== true) {
                    if (mine.length == 0) {
                        return;                                // the list isn't this player's now: the next refill
                    }
                    throw new Error("build");
                }
                make(one.rows);
                mine.push({id: uint(n + mine.length), label: one.name});
                at.push(one.slot);
            }
            if (mine.length == 0) {
                return;
            }
            touched = true;
            base = n;
            slots = at;
            last = mine[mine.length - 1];
            for each (var entry:Object in mine) {
                builds.push(entry);
            }
            select.scrollBar = null;
            builds.invalidate();                               // the movie's own handler: active, entry 0 drawn
            if (over) {
                return;                                        // an error in onRedraw
            }
            select.menuRowCount = builds.length;
            var show:int = slots.indexOf(pick >= 0 ? pick : int(state.marked));
            if (show >= 0) {
                select.selectedIndex = n + show;               // no event while the list is closed: drawn below
                select.invalidateSelectedIndex();
                clean();
                ExternalInterface.call("MaxisItemShop.OnBuildSelected", mine[show].id);
                call(6, 0);
            }
        }

        private static function itemSets():Object {
            try {
                return getDefinitionByName(SETS);
            } catch (err:Error) {
            }
            return null;
        }

        // the match's item list: an item's name -> its index, the mod's variant before the item itself
        private static function catalog():Object {
            var plain:Object = {};
            var variants:Object = {};
            for (var i:int = 0; i < LIST_MAX; i++) {
                var name:* = call(5, i);
                if (!(name is String)) {
                    break;
                }
                var b:String = baseName(name, ".Item");
                (b + ".Item" == name ? plain : variants)[b] = i;
            }
            for (var v:String in variants) {
                plain[v] = variants[v];
            }
            return i > 0 ? plain : null;
        }

        // "Basic_Life_mod_x.Item" -> "Basic_Life"
        private static function baseName(asset:String, ending:String):String {
            var end:int = asset.length - ending.length;
            if (end > 0 && asset.lastIndexOf(ending) == end) {
                asset = asset.substr(0, end);
            }
            end = asset.lastIndexOf(VARIANT);
            return end > 0 ? asset.substr(0, end) : asset;
        }

        // a set's headings with an item this match sells: [[heading, index, index ...], ...]
        private static function sold(set:Object, ids:Object):Array {
            var rows:Array = [];
            for each (var group:Object in set.groups) {
                var row:Array = [String(group.name)];
                for each (var item:String in group.items) {
                    if (ids[item] is int) {
                        row.push(ids[item]);
                    }
                }
                if (row.length > 1) {
                    rows.push(row);                            // the game asserts on a heading without items
                }
            }
            return rows;
        }

        // names and headings with more letters than room, measured in the last heading's own field, which is as before
        // afterwards; what can't be measured stays as typed
        private function shorten(list:Array):void {
            var field:Object = null;
            try {
                var labels:Array = shop.mcRecItems.Labels;
                var label:Object = labels[labels.length - 1];
                var text:String = label.text;
                var width:Number = label.width;
                field = label;
                field.width = WIDE;
                for each (var one:Object in list) {
                    var heads:Array = fit(field, one.rows);
                    var name:String = one.name;
                    for (var keep:int = name.length - 1; keep > 0 && measure(field, name) > NAME_ROOM; keep--) {
                        name = cut(one.name, keep);
                    }
                    one.name = name;
                    for (var i:int = 0; i < heads.length; i++) {
                        one.rows[i][0] = heads[i];
                    }
                }
            } catch (err:Error) {
            }
            if (field != null) {
                try {
                    field.text = text;
                    field.width = width;
                } catch (err2:Error) {
                }
            }
        }

        // the headings of a row that fits: a letter less for the widest one until it does
        private static function fit(field:Object, rows:Array):Array {
            var heads:Array = [];
            var widths:Array = [];
            var keep:Array = [];
            for each (var row:Array in rows) {
                heads.push(row[0]);
                widths.push(measure(field, row[0]));
                keep.push(Math.min(row[0].length, HEADING_MAX - DOTS.length + 1));
            }
            while (true) {
                var total:Number = -GROUP_GAP;
                var widest:int = -1;
                for (var i:int = 0; i < rows.length; i++) {
                    var icons:int = (rows[i].length - 1) * ICON - ICON_GAP;
                    total += Math.max(widths[i], icons) + GROUP_GAP;
                    if (widths[i] > icons && keep[i] > 1 && (widest < 0 || widths[i] > widths[widest])) {
                        widest = i;
                    }
                }
                if (widest < 0 || !(total > ROOM)) {
                    return heads;
                }
                keep[widest]--;
                heads[widest] = cut(rows[widest][0], keep[widest]);
                widths[widest] = measure(field, heads[widest]);
            }
            return heads;
        }

        private static function measure(field:Object, text:String):Number {
            field.text = text;
            return field.textWidth;
        }

        // the first letters and "...", without a blank before it and without half of a letter made of two units
        private static function cut(text:String, keep:int):String {
            while (keep > 1 && (text.charAt(keep - 1) == " " || (text.charCodeAt(keep - 1) & 0xFC00) == 0xD800)) {
                keep--;
            }
            return text.substr(0, keep) + DOTS;
        }

        // the last new build's headings; the server keeps the limits, so a refusal is an error
        private static function make(rows:Array):void {
            for each (var row:Array in rows) {
                must(2, 0);
                var text:String = row[0];
                for (var c:int = 0; c < text.length; c++) {
                    must(3, text.charCodeAt(c));
                }
                for (var i:int = 1; i < row.length; i++) {
                    must(4, row[i]);
                }
            }
        }

        private static function must(op:uint, value:uint):void {
            if (call(op, value) !== true) {
                throw new Error("refused");
            }
        }

        private static function call(op:uint, value:uint):* {
            return ExternalInterface.call("MaxisItemShop.OnResultClicked", op, value);
        }

        private function detach():void {
            removeEventListener(Event.ENTER_FRAME, onFrame);
            if (builds != null) {
                builds.removeEventListener(Event.CHANGE, onRedraw);
                builds.removeEventListener(Event.CHANGE, onRedrawn);
                builds.removeEventListener(Event.CHANGE, onRefilled);
                select.removeEventListener(INDEX_CHANGE, onRedraw);
                select.removeEventListener(INDEX_CHANGE, onPicked);
            }
        }

        // an error: the class ends for this match, the shop shows Recommended Items and its drop-down is grey as before
        private function quit():void {
            try {
                over = true;
                detach();
                var had:Boolean = touched;
                touched = false;                               // the removed listeners may still get this event
                if (had && shop.mcRecItems != null && shop.mcRecItems.Builds != null) {
                    if (select.isOpen()) {
                        select.close();
                    }
                    if (ours()) {
                        while (builds.length > base) {
                            builds.pop();
                        }
                    }
                    clean();
                    builds.invalidate();
                    call(6, 0);
                }
            } catch (err:Error) {
            }
        }
    }
}
