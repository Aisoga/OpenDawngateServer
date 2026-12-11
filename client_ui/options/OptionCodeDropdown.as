// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// A dropdown of the Options menu whose choice is stored as a 3-bit code in three hidden check boxes of the gameplay
// tab. The frame rate limit (FpsCapOption.as, its dropdown in the GRAPHICS tab) and the HUD scale (HudScaleOption.as,
// in the GAME tab) are two of them; OptionsLayout.as makes and places the dropdowns, this class keeps the code.
//
// The game's Options code saves and loads only the gameplay tab's check boxes, by name, so the choice is kept in three
// of that tab's own check boxes (bits[0..2], a 3-bit code; all off is the default, so the default needs nothing more):
// they are real children of the gameplay tab's root, visible as the save's loop wants, but transparent, without the
// mouse and out of the tab order, so the player never sees them. The dropdown and the boxes stay in step:
//   - the player picks a row: the three boxes take its code (SAVE then stores them in Preferences.prop);
//   - the game's load sets a box (at the tab's load, at every opening, at the gameplay tab's RESET TO DEFAULTS): the
//     dropdown shows the boxes' code (an unused code shows the row of the fallback code).
// A flag keeps each from echoing the other. resetAfter(button) gives the code 0 after a tab's own RESET TO DEFAULTS
// (the frame rate limit with the GRAPHICS tab's); keepThrough(button) keeps the code through a RESET that isn't this
// control's tab's (the gameplay tab's RESET leaves the frame rate limit alone).
//
// The dropdown's name is the caller's own: the game's code must not find it by a name it knows, and its String() must
// not contain "CheckBox" (the save would cast it to a check box); nor may this class's name.
package {
    import flash.display.DisplayObjectContainer;
    import flash.display.MovieClip;
    import flash.events.Event;
    import flash.external.ExternalInterface;
    import flash.utils.getDefinitionByName;

    public class OptionCodeDropdown {
        private static const BOX:String = "Options_GameSetCheckBox";        // the gameplay tab's own check box
        private static const PROVIDER:String = "scaleform.clik.data.DataProvider";
        private static const INDEX_CHANGE:String = "listIndexChange";       // scaleform.clik.events.ListEvent
        private static const CLICK:String = "buttonClick";                   // scaleform.clik.events.ButtonEvent

        private var root:DisplayObjectContainer;
        private var bits:Array;
        private var codes:Array;
        private var fallback:int;
        private var boxes:Array = [];
        private var menu:Object;
        private var syncing:Boolean = false;
        private var held:int = -1;

        // Makes the three boxes on the gameplay tab's root; late = after the game's first load, so the stored value is
        // read here. Null in a movie without the tab's check box symbol or with the boxes already.
        //   bits      the three boxes' names (the options the exe's table and the config define), bit 0 first
        //   codes     each row's code, in the rows' order
        //   fallback  the code whose row an unused code shows (100 for the frame rate, 0 = Auto for the HUD scale)
        public static function make(root:DisplayObjectContainer, late:Boolean, bits:Array, codes:Array,
                                    fallback:int):OptionCodeDropdown {
            try {
                if (root.getChildByName(bits[0]) == null) {
                    return new OptionCodeDropdown(root, late, bits, codes, fallback);
                }
            } catch (err:Error) {
            }
            return null;
        }

        public function OptionCodeDropdown(root:DisplayObjectContainer, late:Boolean, bits:Array, codes:Array,
                                           fallback:int) {
            this.root = root;
            this.bits = bits;
            this.codes = codes;
            this.fallback = fallback;
            var boxClass:Class = getDefinitionByName(BOX) as Class;
            for (var i:int = 0; i < bits.length; i++) {
                var b:Object = new boxClass();
                b.name = bits[i];
                b.autoSize = "none";
                b.data = "";
                b.enabled = true;
                b.focusable = false;
                b.selected = false;
                b.visible = true;   // the save's loop takes visible children only
                b.alpha = 0;
                b.mouseEnabled = false;
                b.mouseChildren = false;
                b.tabEnabled = false;
                b.tabChildren = false;
                b.x = 0;
                b.y = 0;
                Object(root)[bits[i]] = b; // the load finds it as tab[key]
                root.addChild(b as MovieClip);
                b.addEventListener(Event.SELECT, onBox, false, 0, false);
                boxes.push(b);
            }
            if (late) {
                readValue();
            }
        }

        // Gives the dropdown (made and placed by OptionsLayout) its rows and keeps it in step from now on.
        public function attach(m:Object, rows:Array, name:String):void {
            if (m == null || menu != null) {
                return;
            }
            try {
                var provider:Class = getDefinitionByName(PROVIDER) as Class;
                var items:Array = [];
                for (var j:int = 0; j < rows.length; j++) {
                    items.push({"label": String(rows[j]), "code": codes[j]});
                }
                m.name = name;
                m.menuRowCount = rows.length;
                m.labelField = "label";
                m.dataProvider = new provider(items);
                menu = m;
                show(code());
                m.addEventListener(INDEX_CHANGE, onMenu, false, 0, false);
            } catch (err:Error) {
            }
        }

        // After the button's own click handlers (a RESET TO DEFAULTS): the default, code 0.
        public function resetAfter(button:Object):void {
            if (button != null) {
                button.addEventListener(CLICK, onReset, false, -1, false);
            }
        }

        // Keeps the code through the button's click (another tab's RESET TO DEFAULTS, which reloads the boxes).
        public function keepThrough(button:Object):void {
            if (button != null) {
                button.addEventListener(CLICK, onHold, false, 1, false);
                button.addEventListener(CLICK, onRestore, false, -1, false);
            }
        }

        private function onReset(e:Event):void {
            setCode(0);
        }

        private function onHold(e:Event):void {
            held = code();
        }

        private function onRestore(e:Event):void {
            if (held >= 0) {
                setCode(held);
            }
            held = -1;
        }

        private function setCode(c:int):void {
            syncing = true;
            try {
                for (var i:int = 0; i < boxes.length; i++) {
                    boxes[i].selected = ((c >> i) & 1) == 1;
                }
            } finally {
                syncing = false;
            }
            show(code());
        }

        // The boxes' code (0..7).
        private function code():int {
            var c:int = 0;
            for (var i:int = 0; i < boxes.length; i++) {
                if (boxes[i].selected) {
                    c |= 1 << i;
                }
            }
            return c;
        }

        // The dropdown's row for a code; an unused code shows the fallback's.
        private function indexOf(c:int):int {
            var i:int = codes.indexOf(c);
            return i >= 0 ? i : codes.indexOf(fallback);
        }

        private function show(c:int):void {
            if (menu == null || menu.selectedIndex == indexOf(c)) {
                return;
            }
            syncing = true;
            try {
                menu.selectedIndex = indexOf(c);
            } finally {
                syncing = false;
            }
        }

        // A box changed (the game's load, or our own write): the dropdown follows.
        private function onBox(e:Event):void {
            if (!syncing) {
                show(code());
            }
        }

        // The player picked a row: the boxes take its code.
        private function onMenu(e:Event):void {
            if (syncing || menu.selectedIndex < 0 || menu.selectedIndex == indexOf(code())) {
                return;
            }
            var c:int = codes[menu.selectedIndex];
            syncing = true;
            try {
                for (var i:int = 0; i < boxes.length; i++) {
                    boxes[i].selected = ((c >> i) & 1) == 1;
                }
            } finally {
                syncing = false;
            }
        }

        private function readValue():void {
            try {
                var s:Object = ExternalInterface.call("Options.GetGameSettings", false);
                for (var i:int = 0; s != null && i < boxes.length; i++) {
                    if (typeof s[bits[i]] == "boolean") {
                        boxes[i].selected = s[bits[i]];
                    }
                }
            } catch (err:Error) {
            }
            show(code());
        }
    }
}
