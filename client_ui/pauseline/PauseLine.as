// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// The paused line: while a custom or practice match is paused, one line at the top of the screen says so ("The game is
// paused", "Paused by the Mortal team", "Paused by the Spirit team"), and while it counts down to the resume it says
// "Resuming in 3", "2", "1". The moment the game runs again the line is gone.
//
// The class lives in the match HUD's alert movie (HUD_Messages, whose announcer line says the kills and objectives) and
// draws one text field of its own: centred just under the score bar, in the game's header font, white with a dark
// outline, its size a share of the screen's height (the movie itself sits lower and scales with the window). It
// changes nothing of the movie's own lines: while the game is paused the game draws no alerts, and the line is hidden
// the moment the game runs again.
//
// Who calls it: the game's executable, patched by the server's setup (the client's pause state is the byte the match
// host sends: 0 running, 1 paused, 2 or 3 paused by team 1 or 2, 0x11-0x19 resuming in 1-9 seconds). Each frame of a
// match it compares that byte with the last one it passed on; when it changed (or the HUD's alert movie is a new one)
// it asks the movie's root for its child named dgPauseLine (getChildByName: a movie without this class answers null,
// and nothing more happens) and calls that child's Show(code). So the class holds two instances: the one the movie
// places (invisible, it only makes the other) and the named one it adds beside it, which shows the line.
//
// No socket, no UI channel, no chat: the class draws a text field and asks the game only for its own string table's
// lines (Global.ForceTranslateString, once, on the first frame after it was made; English fallbacks until then).
//
// Build: re/scripts/build_picker.py build pauseline (the Apache Flex SDK's mxmlc).
package {
    import flash.display.DisplayObjectContainer;
    import flash.display.MovieClip;
    import flash.events.Event;
    import flash.external.ExternalInterface;
    import flash.filters.GlowFilter;
    import flash.geom.Point;
    import flash.text.TextField;
    import flash.text.TextFieldAutoSize;
    import flash.text.TextFormat;
    import flash.text.TextFormatAlign;

    public class PauseLine extends MovieClip {
        // the name the executable asks the movie's root for (patch_client.py's PAUSE_LINE_NAME)
        public static const NAME:String = "dgPauseLine";
        // the pause codes (the match host's CD 01 <code>)
        private static const RUNNING:int = 0;
        private static const PAUSED_MORTAL:int = 2;
        private static const PAUSED_SPIRIT:int = 3;
        private static const RESUMING_MIN:int = 0x11; // resuming in 1 s
        private static const RESUMING_MAX:int = 0x19; // resuming in 9 s
        // the alert table's lines the server's setup adds (patch_locale.py's ALERT_LINES, localepatch.LabsAlertsLines)
        // and their fallbacks; ~n~ is the countdown's number
        private static const LINE_PAUSED:String = "^LabsAlerts!0x5e70e030";
        private static const LINE_MORTAL:String = "^LabsAlerts!0x5e70e031";
        private static const LINE_SPIRIT:String = "^LabsAlerts!0x5e70e032";
        private static const LINE_RESUMING:String = "^LabsAlerts!0x5e70e033";
        private static const PAUSED_EN:String = "The game is paused";
        private static const MORTAL_EN:String = "Paused by the Mortal team";
        private static const SPIRIT_EN:String = "Paused by the Spirit team";
        private static const RESUMING_EN:String = "Resuming in ~n~";
        // the look: the game's header font, its size and the line's box in units of a 1080-pixel-high screen, and its
        // top as a share of the screen's height (under the score bar, above the name plates, the shop and the menus)
        private static const FONT:String = "$Header";
        private static const FONT_SIZE:int = 30;
        private static const REF_HEIGHT:Number = 1080;
        private static const LINE_WIDTH:Number = 1200;
        private static const LINE_HEIGHT:Number = 44;
        private static const TOP:Number = 0.085;

        private static var making:Boolean = false; // set while the placed instance makes the named one

        private var shown:PauseLine; // the placed instance: the named one it made
        private var field:TextField; // the named instance: its line
        private var code:int = RUNNING;
        private var texts:Object = null; // the translated lines, once read
        private var styled:Boolean = false;
        private var off:Boolean = false; // an error turned the class off: it shows nothing more

        public function PauseLine() {
            super();
            mouseEnabled = false;
            mouseChildren = false;
            if (making) {
                visible = false;
                return; // the named instance: Show and the first frame do the rest
            }
            try {
                visible = false;
                making = true;
                try {
                    shown = new PauseLine();
                } finally {
                    making = false;
                }
                shown.name = NAME;
                if (parent != null) {
                    attach();
                } else {
                    addEventListener(Event.ADDED, onAdded, false, 0, false);
                }
            } catch (err:Error) {
                shown = null;
            }
        }

        // the placed instance: puts the named one beside itself, in the movie's root
        private function onAdded(e:Event):void {
            if (e.target == this && parent != null) {
                removeEventListener(Event.ADDED, onAdded);
                attach();
            }
        }

        private function attach():void {
            try {
                var p:DisplayObjectContainer = parent;
                if (shown != null && shown.parent == null && p.getChildByName(NAME) == null) {
                    p.addChild(shown);
                    shown.addEventListener(Event.ENTER_FRAME, shown.firstFrame, false, 0, false);
                }
            } catch (err:Error) {
            }
        }

        // the named instance's first frame in the movie: the lines from the string table, then the look
        private function firstFrame(e:Event):void {
            removeEventListener(Event.ENTER_FRAME, firstFrame);
            if (off) {
                return;
            }
            try {
                var t:Object = {paused: line(LINE_PAUSED, PAUSED_EN), mortal: line(LINE_MORTAL, MORTAL_EN),
                                spirit: line(LINE_SPIRIT, SPIRIT_EN)};
                for (var n:int = 1; n <= RESUMING_MAX - RESUMING_MIN + 1; n++) {
                    t["r" + n] = counted(n);
                }
                texts = t;
                render();
            } catch (err:Error) {
                turnOff();
            }
        }

        // Show is what the executable calls with the client's pause code whenever it changes: 0 hides the line, any
        // other code shows the line for it (an unknown one as "The game is paused": the client stays paused).
        public function Show(c:int):void {
            if (off) {
                return;
            }
            try {
                code = c;
                render();
            } catch (err:Error) {
                turnOff();
            }
        }

        private function render():void {
            if (code == RUNNING) {
                visible = false;
                if (field != null) {
                    field.text = "";
                }
                return;
            }
            if (!styled) {
                style();
            }
            place();
            field.text = textFor(code);
            visible = true;
        }

        private function textFor(c:int):String {
            if (c == PAUSED_MORTAL) {
                return texts != null ? texts.mortal : MORTAL_EN;
            }
            if (c == PAUSED_SPIRIT) {
                return texts != null ? texts.spirit : SPIRIT_EN;
            }
            if (c >= RESUMING_MIN && c <= RESUMING_MAX) {
                var n:int = c - RESUMING_MIN + 1;
                return texts != null ? texts["r" + n] : RESUMING_EN.split("~n~").join(String(n));
            }
            return texts != null ? texts.paused : PAUSED_EN;
        }

        // the line: the game's header font, white with a dark outline, centred under the score bar
        private function style():void {
            styled = true;
            field = new TextField();
            field.selectable = false;
            field.mouseEnabled = false;
            field.multiline = false;
            field.wordWrap = false;
            field.embedFonts = true;
            var f:TextFormat = new TextFormat(FONT, FONT_SIZE, 0xFFFFFF);
            f.align = TextFormatAlign.CENTER;
            field.defaultTextFormat = f;
            field.autoSize = TextFieldAutoSize.NONE;
            field.width = LINE_WIDTH;
            field.height = LINE_HEIGHT;
            field.x = -LINE_WIDTH / 2;
            field.y = 0;
            field.filters = [new GlowFilter(0x000000, 0.9, 6, 6, 4, 2)];
            addChild(field);
        }

        // the line's place and size on the screen, whatever the alert movie's own place and scale (it sits lower and
        // scales with the window): its top at TOP of the screen's height, centred, its units REF_HEIGHT to the screen
        private function place():void {
            if (stage == null || parent == null) {
                return;
            }
            var w:Number = stage.stageWidth;
            var h:Number = stage.stageHeight;
            if (!(w > 0 && h > 0)) {
                return;
            }
            try {
                var unit:Number = parent.transform.concatenatedMatrix.d; // the movie's scale on the screen
                if (!(unit > 0)) {
                    unit = 1;
                }
                scaleX = scaleY = (h / REF_HEIGHT) / unit;
                var at:Point = parent.globalToLocal(new Point(w / 2, h * TOP));
                x = at.x;
                y = at.y;
            } catch (err:Error) {
                // the line stays where it was (the movie's own units)
            }
        }

        private function turnOff():void {
            off = true;
            try {
                visible = false;
                removeEventListener(Event.ENTER_FRAME, firstFrame);
            } catch (err:Error) {
            }
        }

        // a line of the game's string tables, or the fallback when the table lacks it
        private static function line(key:String, fallback:String):String {
            try {
                var t:* = ExternalInterface.call("Global.ForceTranslateString", key);
                if (found(t)) {
                    return String(t);
                }
            } catch (err:Error) {
            }
            return fallback;
        }

        // the countdown's line with its ~n~ filled by the game's own token replacement
        private static function counted(n:int):String {
            var s:String = String(n);
            try {
                var t:* = ExternalInterface.call("Global.ForceTranslateStringReplace", LINE_RESUMING, "n", s);
                if (found(t)) {
                    return String(t);
                }
            } catch (err:Error) {
            }
            return RESUMING_EN.split("~n~").join(s);
        }

        private static function found(t:*):Boolean {
            return t != null && String(t) != "" && String(t).charAt(0) != "^" && String(t).indexOf("!0x") < 0 &&
                   String(t).indexOf("*UNKNOWN") < 0;
        }
    }
}
