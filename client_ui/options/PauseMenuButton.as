// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// The PAUSE / UNPAUSE button of the menu a match's ESC opens (the game's own menu, UI/Scaleform/Options/optionsMM.gfx,
// document class maxis.OptionsMM).
//
// The setup places this class on the menu movie's root timeline with four added tags; the game's own bytecode stays
// as it is. The menu (the root's mcOptionMenu) plays one of two layouts: "frontEnd" (RESUME, SETTINGS, LOG OUT, QUIT)
// and "inGame" (RESUME, SETTINGS, QUIT, ABORT, SURRENDER). Only in the in-game layout, and not for a spectator
// (Global.IsPlayerSpectating), this class adds one more of the menu's own buttons (the library symbol
// OptMM_TaskButton) under SURRENDER GAME, at the list's own spacing, and makes the panel behind the list taller by the
// same step (the panel's frame is a nine-slice symbol inside the panel: only that inner frame is resized, so the
// menu's own animations still move the panel). When the layout ends (the menu closes or opens the settings) the
// button goes; the next opening makes a new one.
//
// A click closes the menu as its other buttons do (the menu's "outro") and then reports the action 6 to the game
// (OptionsMM.Closed(6)) in place of the menu's own report: maxis.OptionsMM keeps its action in a private member and
// reports it from the outro's last frame through its menu's optionsMM reference, so the class clears that reference
// for the outro and makes the call itself when the outro has ended (the menu's frame 1 sets the reference again at
// the next opening). The game's patched
// menu handler (OptionsMenu_OnButtonClicked, case 6) asks the match host to pause or resume, as the Pause key does.
// An unpatched game takes 6 as a plain close.
//
// The movie can't tell whether the game is paused or what kind of match it is, so the label fits both directions;
// the match host refuses a matchmade game's request (a System chat line says so).
//
// The label is the locale line ^Options!0x5e70f003 (the setup's locale package); where the copy lacks it, the English
// text below.
//
// In a match the class also cuts the panel's black corner notch (PanelCorner.as, compiled with this class), for every
// player and spectator, with or without the button.
//
// Build: re/scripts/build_picker.py build optionsmm (the Apache Flex SDK's mxmlc).
package {
    import flash.display.DisplayObject;
    import flash.display.DisplayObjectContainer;
    import flash.display.MovieClip;
    import flash.events.Event;
    import flash.external.ExternalInterface;
    import flash.utils.getDefinitionByName;

    public class PauseMenuButton extends MovieClip {
        private static const SKIN:String = "OptMM_TaskButton";  // the menu's own button (library symbol 16)
        private static const NAME:String = "btnDgPause";         // our button's name (no name the game knows)
        private static const LAYOUT:String = "inGame";          // the menu's in-game layout's frame label
        private static const OUTRO:String = "outro";            // the menu's closing animation's frame label
        private static const CLICK:String = "buttonClick";      // scaleform.clik.events.ButtonEvent.CLICK
        // The action the patched game takes as pause/resume. A Number, as the menu's own kAction_* are: the game's
        // handler reads the argument's double only (it arrives as a GFx Number, type 5).
        private static var ACTION:Number = 6;
        private static const KEY:String = "^Options!0x5e70f003";
        private static const LABEL:String = "PAUSE / UNPAUSE";
        private static const TAB_INDEX:int = 6;                 // after SURRENDER GAME's 5

        private var button:Object;     // our button while the in-game layout shows
        private var stretched:Object;  // the panel instance whose frame we made taller
        private var pending:Boolean;   // clicked: the outro plays, Closed(6) follows at its end
        private var corner:PanelCorner = new PanelCorner();  // the panel's notch shows the world (the player's choice)

        public function PauseMenuButton() {
            super();
            mouseEnabled = false;
            mouseChildren = false;
            addEventListener(Event.ENTER_FRAME, onFrame, false, 0, false);
        }

        private function menu():MovieClip {
            try {
                return parent != null ? Object(parent).mcOptionMenu as MovieClip : null;
            } catch (err:Error) {
            }
            return null;
        }

        private function onFrame(e:Event):void {
            var m:MovieClip = menu();
            corner.update(m);  // the panel's cut corner in a match (PanelCorner.as), in every layout and animation
            if (pending) {
                drop(m);  // the outro plays: our button goes with the menu's own
                finish(m);
                return;
            }
            if (m == null || m.currentLabel != LAYOUT) {
                drop(m);
                return;
            }
            if (button == null) {
                make(m);
            }
        }

        // The outro has ended: report action 6.
        private function finish(m:MovieClip):void {
            if (m == null) {
                pending = false;
                return;
            }
            if (m.currentLabel != OUTRO || m.currentFrame < m.totalFrames) {
                return;
            }
            pending = false;
            try {
                ExternalInterface.call("OptionsMM.Closed", ACTION);
            } catch (err:Error) {
            }
            // The menu's reference stays cleared: the playhead is on the outro's last frame already when this runs, and
            // that frame's own script runs after it, in the same frame; with the reference back it would report the
            // menu's own action as well (NaN), which the game stores over our 6. Frame 1 sets it anew at the next
            // opening.
            drop(m);
        }

        // Our button under SURRENDER GAME at the list's step, the panel's frame taller by the same step.
        private function make(m:MovieClip):void {
            try {
                var last:DisplayObject = Object(m).btnSurrender as DisplayObject;
                var prev:DisplayObject = Object(m).btnAbort as DisplayObject;
                if (last == null || prev == null || m.getChildByName(NAME) != null) {
                    return;
                }
                if (spectating()) {
                    button = {};  // nothing to show for this layout
                    return;
                }
                var step:Number = last.y - prev.y;
                var c:Class = getDefinitionByName(SKIN) as Class;
                var b:Object = new c();
                try {
                    b["componentInspectorSetting"] = true;
                } catch (err:Error) {
                }
                // as the menu sets up its own buttons (OptionMenu_2's __setProp_* functions)
                b.autoRepeat = false;
                b.autoSize = "none";
                b.data = "";
                b.enabled = true;
                b.enableInitCallback = false;
                b.focusable = true;
                b.label = label();
                b.selected = false;
                b.toggle = false;
                b.tooltipAlign = "top";
                b.tooltipText = "";
                b.visible = true;
                try {
                    b["componentInspectorSetting"] = false;
                } catch (err:Error) {
                }
                b.name = NAME;
                b.x = last.x;
                b.y = last.y + step;
                b.tabIndex = TAB_INDEX;
                m.addChild(b as DisplayObject);
                b.addEventListener(CLICK, onClick, false, 0, false);
                button = b;
                stretch(m, step);
            } catch (err:Error) {
                button = {};  // no such symbol: nothing to do in this layout
            }
        }

        // The panel is the menu's bottom child (depth 1); its frame, the panel's own first child, a nine-slice symbol.
        private function stretch(m:MovieClip, step:Number):void {
            try {
                var panel:DisplayObjectContainer = m.getChildAt(0) as DisplayObjectContainer;
                if (panel == null || panel == stretched || panel.numChildren < 1 || panel.scaleY == 0 ||
                        panel.name.indexOf("btn") == 0) {
                    return;
                }
                var frame:DisplayObject = panel.getChildAt(0);
                frame.height = frame.height + step / panel.scaleY;
                stretched = panel;
            } catch (err:Error) {
            }
        }

        private function spectating():Boolean {
            try {
                return ExternalInterface.call("Global.IsPlayerSpectating") == true;
            } catch (err:Error) {
            }
            return false;
        }

        private function onClick(e:Event):void {
            var m:MovieClip = menu();
            if (pending || m == null || m.currentLabel != LAYOUT) {
                return;
            }
            pending = true;
            try {
                button.visible = false;  // removed at the next frame, outside its own click
            } catch (err:Error) {
            }
            try {
                Object(m).optionsMM = null;  // the outro's own report (Closed with the menu's action) is skipped
            } catch (err:Error) {
            }
            m.gotoAndPlay(OUTRO);
        }

        // The layout has ended: our button goes (a new one with the next in-game layout).
        private function drop(m:MovieClip):void {
            if (button == null) {
                return;
            }
            try {
                if (button is DisplayObject) {
                    button.removeEventListener(CLICK, onClick);
                    if (m != null && DisplayObject(button).parent == m) {
                        m.removeChild(DisplayObject(button));
                    }
                }
            } catch (err:Error) {
            }
            button = null;
        }

        private function label():String {
            try {
                var t:Object = ExternalInterface.call("Global.ForceTranslateString", KEY);
                if (t != null && String(t) != "" && String(t).charAt(0) != "^") {
                    return KEY; // the line is there: the button's own translation shows it
                }
            } catch (err:Error) {
            }
            return LABEL;
        }
    }
}
