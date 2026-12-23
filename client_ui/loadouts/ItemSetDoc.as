// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// One item set while the player changes it (ItemSetEditor.as): its name, its headings with their items, the limits, and
// the steps for Undo and Redo. Nothing of the screen or the game is used here, so that a test can
// run the compiled class alone.
//
// The limits are the server's (server/internal/blaze/itemsets.go); it checks them again.
package {
    public class ItemSetDoc {
        public static const MAX_GROUPS:int = 5;
        public static const MAX_ITEMS:int = 16;
        public static const NAME_MAX:int = 24;
        public static const HEADING_MAX:int = 18;
        private static const STEPS:int = 100;

        private var cur:Object;           // {name, groups: [{name, items: [item name]}]}
        private var undos:Array = [];
        private var redos:Array = [];

        public function ItemSetDoc(set:Object) {
            cur = copy(set);
        }

        // ---- what it holds ----

        public function get name():String {
            return cur.name;
        }

        public function get groups():Array {
            return cur.groups;
        }

        public function get count():int {
            var n:int = 0;
            for (var i:int = 0; i < cur.groups.length; i++) {
                n += cur.groups[i].items.length;
            }
            return n;
        }

        public function get canUndo():Boolean {
            return undos.length > 0;
        }

        public function get canRedo():Boolean {
            return redos.length > 0;
        }

        // the set alone, as a new object
        public function get content():Object {
            return copy(cur);
        }

        // ---- the changes: each is one step for Undo; false: nothing changed ----

        // an item in front of place `at` of heading g
        public function add(g:int, at:int, item:String):Boolean {
            if (!has(g) || count >= MAX_ITEMS) {
                return false;
            }
            step();
            var items:Array = cur.groups[g].items;
            items.splice(at < 0 ? 0 : at > items.length ? items.length : at, 0, item);
            return true;
        }

        // item i of heading g in front of place `at` of heading to; the places count with the item still where it is
        public function move(g:int, i:int, to:int, at:int):Boolean {
            if (!has(g) || !has(to) || i < 0 || i >= cur.groups[g].items.length ||
                (g == to && (at == i || at == i + 1))) {
                return false;
            }
            step();
            var item:String = cur.groups[g].items[i];
            cur.groups[g].items.splice(i, 1);
            if (g == to && at > i) {
                at--;
            }
            var items:Array = cur.groups[to].items;
            items.splice(at < 0 ? 0 : at > items.length ? items.length : at, 0, item);
            return true;
        }

        public function remove(g:int, i:int):Boolean {
            if (!has(g) || i < 0 || i >= cur.groups[g].items.length) {
                return false;
            }
            step();
            cur.groups[g].items.splice(i, 1);
            return true;
        }

        public function addGroup(heading:String):Boolean {
            if (cur.groups.length >= MAX_GROUPS) {
                return false;
            }
            step();
            cur.groups.push({name: heading, items: []});
            return true;
        }

        public function renameGroup(g:int, heading:String):Boolean {
            if (!has(g) || heading == "" || cur.groups[g].name == heading) {
                return false;
            }
            step();
            cur.groups[g].name = heading;
            return true;
        }

        // only an empty heading, and never the last one
        public function removeGroup(g:int):Boolean {
            if (!canRemoveGroup(g)) {
                return false;
            }
            step();
            cur.groups.splice(g, 1);
            return true;
        }

        public function canRemoveGroup(g:int):Boolean {
            return has(g) && cur.groups.length > 1 && cur.groups[g].items.length == 0;
        }

        // typing is one step from the first letter to the end of it: `first` says that this letter begins it
        public function rename(to:String, first:Boolean):Boolean {
            if (cur.name == to) {
                return false;
            }
            if (first) {
                step();
            }
            cur.name = to;
            return true;
        }

        // the end of the typing: without a difference it was no step
        public function settle():void {
            if (undos.length > 0 && same(undos[undos.length - 1], cur)) {
                undos.pop();
            }
        }

        // the items go, the name and the headings stay
        public function clear():Boolean {
            if (count == 0) {
                return false;
            }
            step();
            for (var i:int = 0; i < cur.groups.length; i++) {
                cur.groups[i].items = [];
            }
            return true;
        }

        // the set as the server keeps it (a name's spaces at the ends dropped, say): no step, Undo stays
        public function take(set:Object):void {
            cur = copy(set);
        }

        public function undo():Boolean {
            return turn(undos, redos);
        }

        public function redo():Boolean {
            return turn(redos, undos);
        }

        private function turn(from:Array, to:Array):Boolean {
            if (from.length == 0) {
                return false;
            }
            to.push(cur);
            cur = from.pop();
            return true;
        }

        private function step():void {
            undos.push(copy(cur));
            if (undos.length > STEPS) {
                undos.shift();
            }
            redos = [];
        }

        private function has(g:int):Boolean {
            return g >= 0 && g < cur.groups.length;
        }

        // ---- kept while the screen is closed ----

        public function get note():Object {
            return {cur: cur, undos: undos, redos: redos};
        }

        public static function fromNote(note:Object):ItemSetDoc {
            var d:ItemSetDoc = new ItemSetDoc(note.cur);
            d.undos = note.undos;
            d.redos = note.redos;
            return d;
        }

        // ---- helpers ----

        public static function copy(set:Object):Object {
            var out:Object = {name: set.name, groups: []};
            for (var i:int = 0; i < set.groups.length; i++) {
                out.groups.push({name: set.groups[i].name, items: set.groups[i].items.concat()});
            }
            return out;
        }

        public static function same(a:Object, b:Object):Boolean {
            if (a.name != b.name || a.groups.length != b.groups.length) {
                return false;
            }
            for (var i:int = 0; i < a.groups.length; i++) {
                if (a.groups[i].name != b.groups[i].name || a.groups[i].items.join(" ") != b.groups[i].items.join(" ")) {
                    return false;
                }
            }
            return true;
        }

        // "<Shaper> <n>", the shaper's name cut where both together would be too long (as the server's default names of
        // loadouts: blaze/shaperpages.go unsavedPage)
        public static function defaultName(shaper:String, slot:int):String {
            var end:String = " " + slot;
            return trimEnd(shaper.substr(0, NAME_MAX - end.length)) + end;
        }

        // what may stand in a name or a heading: no '<', '>', '^' and no control characters, no space in front
        public static function clean(s:String, max:int):String {
            var out:String = "";
            for (var i:int = 0; i < s.length && out.length < max; i++) {
                var c:int = s.charCodeAt(i);
                if (c < 32 || (c >= 127 && c < 160) || c == 60 || c == 62 || c == 94 || (c == 32 && out == "")) {
                    continue;
                }
                out += s.charAt(i);
            }
            return out;
        }

        public static function trimEnd(s:String):String {
            while (s.length > 0 && s.charCodeAt(s.length - 1) == 32) {
                s = s.substr(0, s.length - 1);
            }
            return s;
        }
    }
}
