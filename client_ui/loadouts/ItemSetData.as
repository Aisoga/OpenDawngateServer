// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// What the item set editor (ItemSetEditor.as) shows: the shop's items from the Collection's item list
// (UI/Scaleform/Collection/dgitems.json, a line format that patch_login_movie.py describes at item_list), their texts
// as the Collection's Items write them (client_ui/collection/CollectionItems.as), and the shapers. Nothing of the
// screen or the game is used here, so that a test can run the compiled class alone.
package {
    public class ItemSetData {
        public static const FILE:String = "Collection/dgitems.json";
        private static const MAGIC:String = "dawngate-collitems\t2";

        // the shop's order; the rest of the list goes by price, then name
        private static const BASIC:Array = ["Basic_Life", "Basic_Resilience", "Basic_Will", "Basic_Power", "Basic_Time",
            "Basic_Hunger"];
        private static const SECTIONS:Array = [["basic", "Basic"], ["advanced", "Advanced"], ["legendary", "Legendary"],
            ["consumable", "Consumables"]];

        // the shapers by name: the key LoadoutShapers counts by (the catalog id's low 23 bits), the server's name for it
        public static const SHAPERS:Array = [
            [5335516, "PC_TidalQueen", "Amarynth"], [39423, "PC_Dancer", "Ashabel"], [706428, "PC_Enforcer", "Basko"],
            [5335517, "PC_Warden", "Cerulean"], [5335504, "PC_Desecrator", "Desecrator"],
            [5335505, "PC_Dreamer", "Dibs"], [7662649, "PC_Golem", "Faris"], [5335501, "PC_Alpha", "Fenmore"],
            [2639703, "PC_HuTank", "Flin & Sgt. Buttersworth"], [5335515, "PC_Survivor", "Freia"],
            [39422, "PC_Raider", "Kahgen"], [5335514, "PC_Shepherd", "Kel"], [39417, "PC_Savage", "Kensu"],
            [5335513, "PC_ShadowAssassin", "Kindra"], [2809582, "PC_KingOfMasks", "King of Masks"],
            [281956, "PC_Planeswalker", "Lillin"], [39420, "PC_Druid", "Marah"],
            [5335510, "PC_MerchantPrincess", "Mikella"], [5299793, "PC_Doll", "Mina"], [5335511, "PC_Otter", "Moya"],
            [5335508, "PC_HighHuntress", "Nissa"], [5335502, "PC_Artificer", "Petrus"],
            [5335506, "PC_Guardian", "Raina"], [5335512, "PC_Sculptor", "Renzo"], [7812625, "PC_Outlaw", "Ronan"],
            [39419, "PC_SnowQueen", "Sakari"], [385591, "PC_Penitent", "Salous"], [2626246, "PC_SkyCaptain", "Tess"],
            [5335507, "PC_Gunman", "Varion"], [7152064, "PC_Creature", "Vex"], [6189022, "PC_DeepOne", "Viridian"],
            [4979674, "PC_BloodMage", "Viyana"], [5335518, "PC_WarlockKnight", "Voluc"],
            [5335509, "PC_LoreMaster", "Zalgus"], [5335503, "PC_Artist", "Zeri"]
        ];

        public var debug:Boolean = false;
        public var byName:Object = {};
        public var filters:Array = [];     // [{title, tags: [{tag, title}]}]: Offense, Utility, Defense
        public var sections:Array = [];    // [{title, items}]

        public function ItemSetData() {
        }

        // null when the text is no item list
        public static function parse(text:String):ItemSetData {
            var rows:Array = text.split("\r").join("").split("\n");
            if (rows.length < 2 || rows[0] != MAGIC) {
                return null;
            }
            var d:ItemSetData = new ItemSetData();
            var all:Array = [];
            var cur:Object = null;
            for (var i:int = 1; i < rows.length; i++) {
                var f:Array = rows[i].split("\t");
                var k:String = f[0];
                if (k == "debug" && f.length == 2) {
                    d.debug = f[1] == "1";
                } else if (k == "filter" && f.length == 4) {
                    d.addFilter(f[1], f[2], f[3]);
                } else if (k == "item" && f.length == 7) {
                    cur = {name: f[1], title: f[2], kind: f[3], cost: int(f[4]), icon: f[6], stats: [], passives: [],
                        active: null, from: [], into: [], tags: []};
                    all.push(cur);
                    d.byName[cur.name] = cur;
                } else if (cur == null) {
                    continue;
                } else if (k == "stat") {
                    cur.stats.push(f.slice(1));
                } else if (k == "passive" && f.length >= 3) {
                    cur.passives.push({kind: f[1], title: f[2], runs: f.slice(3)});
                } else if (k == "active" && f.length >= 4) {
                    cur.active = {kind: f[1], title: f[2], cooldown: int(f[3]), runs: f.slice(4)};
                } else if (k == "from" && f.length == 2) {
                    cur.from.push(f[1]);
                } else if (k == "into" && f.length == 2) {
                    cur.into.push(f[1]);
                } else if (k == "tags" && f.length == 2) {
                    cur.tags = f[1].split(" ");
                }
            }
            for (i = 0; i < SECTIONS.length; i++) {
                var items:Array = [];
                for (var j:int = 0; j < all.length; j++) {
                    if (all[j].kind == SECTIONS[i][0]) {
                        insert(items, all[j]);
                    }
                }
                if (items.length > 0) {
                    d.sections.push({title: SECTIONS[i][1], items: items});
                }
            }
            return d.sections.length > 0 ? d : null;
        }

        private function addFilter(group:String, tag:String, title:String):void {
            var g:Object = filters.length > 0 ? filters[filters.length - 1] : null;
            if (g == null || g.title != group) {
                g = {title: group, tags: []};
                filters.push(g);
            }
            g.tags.push({tag: tag, title: title});
        }

        private static function insert(items:Array, it:Object):void {
            var at:int = items.length;
            while (at > 0 && before(it, items[at - 1])) {
                at--;
            }
            items.splice(at, 0, it);
        }

        private static function before(a:Object, b:Object):Boolean {
            var i:int = BASIC.indexOf(a.name), j:int = BASIC.indexOf(b.name);
            if (i >= 0 && j >= 0) {
                return i < j;
            }
            return a.cost != b.cost ? a.cost < b.cost : a.title < b.title;
        }

        // the place in SHAPERS, by the server's name or by LoadoutShapers' key; -1: not there
        public static function shaperAt(by:Object):int {
            for (var i:int = 0; i < SHAPERS.length; i++) {
                if (SHAPERS[i][0] == by || SHAPERS[i][1] == by) {
                    return i;
                }
            }
            return -1;
        }

        // an item without one of the ticked tags is greyed (the Collection's rule)
        public static function greyed(it:Object, ticked:Array):Boolean {
            for (var i:int = 0; i < ticked.length; i++) {
                if (it.tags.indexOf(ticked[i]) < 0) {
                    return true;
                }
            }
            return false;
        }

        public static function colour(it:Object):uint {
            return it.kind == "basic" ? 0x33CC00 : it.kind == "advanced" ? 0x0066FF : it.kind == "legendary" ? 0x9932FF :
                0xE3DDA8;
        }

        public static function kindLabel(it:Object):String {
            return it.kind == "basic" ? "Basic Item" : it.kind == "advanced" ? "Advanced Item" :
                it.kind == "legendary" ? "Legendary Item" : "Consumable";
        }

        public function cost(groups:Array):int {
            var n:int = 0;
            for (var i:int = 0; i < groups.length; i++) {
                for (var j:int = 0; j < groups[i].items.length; j++) {
                    var it:Object = byName[groups[i].items[j]];
                    n += it != null ? it.cost : 0;
                }
            }
            return n;
        }

        // the way an item is made, a column per tier: what it's made from, the item, what it's made into; [] without any
        public function route(it:Object):Array {
            var cols:Array = [[it]];
            while (cols.length < 3) {
                var from:Array = [];
                for (var i:int = 0; i < cols[0].length; i++) {
                    known(cols[0][i].from, from);
                }
                if (from.length == 0) {
                    break;
                }
                cols.unshift(from);
            }
            var into:Array = known(it.into, []);
            if (into.length > 0) {
                cols.push(into);
            }
            return cols.length > 1 ? cols : [];
        }

        private function known(names:Array, out:Array):Array {
            for (var i:int = 0; i < names.length; i++) {
                var it:Object = byName[names[i]];
                if (it != null && out.indexOf(it) < 0) {
                    out.push(it);
                }
            }
            return out;
        }

        // ---- texts ----

        public static function thousands(n:int):String {
            var s:String = String(n), out:String = "";
            while (s.length > 3) {
                out = "," + s.substr(s.length - 3) + out;
                s = s.substr(0, s.length - 3);
            }
            return s + out;
        }

        // the item's texts, a paragraph each: the passives ("Unique Passive - Name: text"), the active with its cooldown
        public static function texts(it:Object):Array {
            var out:Array = [];
            for (var i:int = 0; i < it.passives.length; i++) {
                var p:Object = it.passives[i];
                out.push(kind(p.kind == "unique" ? "Unique Passive" : p.kind == "stackable" ? "Stackable Passive" :
                    "Passive") + " - " + title(p.title) + runs(p.runs));
            }
            var a:Object = it.active;
            if (a != null) {
                out.push(kind(a.kind == "unique" ? "UNIQUE ACTIVE:" : "ACTIVE:") + " " + title(a.title) + runs(a.runs) +
                    (a.cooldown > 0 ? '<br><font color="#AAAAAA">Cooldown: ' + a.cooldown + " seconds</font>" : ""));
            }
            return out;
        }

        private static function kind(s:String):String {
            return '<font color="#9999FF">' + s + "</font>";
        }

        private static function title(s:String):String {
            return s != "" ? '<font color="#FFFF99">' + esc(s) + "</font>: " : "";
        }

        // text runs (colour, text, ...) as HTML: "#RRGGBB" a coloured run, "" plain, "n" a line break
        public static function runs(r:Array):String {
            var out:String = "";
            for (var i:int = 0; i + 1 < r.length; i += 2) {
                var c:String = r[i];
                if (c == "n") {
                    out += "<br>";
                } else if (c.length == 7 && c.charAt(0) == "#") {
                    out += '<font color="' + c + '">' + esc(r[i + 1]) + "</font>";
                } else {
                    out += esc(r[i + 1]);
                }
            }
            return out;
        }

        public static function esc(s:String):String {
            return s.split("&").join("&amp;").split("<").join("&lt;").split(">").join("&gt;");
        }
    }
}
