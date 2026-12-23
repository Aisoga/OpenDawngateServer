// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// Every player's power level on the match HUD's scoreboard: in a match whose rules have a power level, a number at the
// right end of the name column of each row, and an icon beside the Kills icon above each team's rows.
//
// Where the numbers come from: the match host keeps six icon-less modifiers on each human player's creature whose stack
// counts hold all ten players' teams and levels (gms/core/mods/powerboard.h); the server's script package
// DG_RoleVim.package holds the text script modifier_DG_Power, whose description reads them, so the game's own
// Global.GetAbilityDescription("modifier_DG_Power") answers "dgpower <t> <p0> ... <p9>": t is the player's own team (0:
// no power levels here), p<i> the player of index i: 0 nobody, else 10000 x the team, plus 1 and the level once it is
// known. Nothing else of the game is asked.
//
// The class sits in the front end's code movie (UIRuntime.gfx), which also runs the match HUD (one stage):
//   - it does nothing unless its settings (Collection/dgrolevim.json, the role-vim tooltip's file) say "package 1" and
//     "power 1": the setup step that installs the script package writes that file after the package, so a copy whose
//     package is older has no "power" line;
//   - should the package lack the script all the same, the game asserts on the unknown name. So before the script has
//     ever answered, a script of the game's own is asked first (it answers only while the player has a creature); then
//     ours once, and any answer that isn't ours switches the class off for the session;
//   - the scoreboard (maxis.Hud.Scoreboard) is looked for under the canvas "hud3" as the role-vim tooltip looks for its
//     panel; only while it is visible are the numbers asked for, every ASK_EVERY ms;
//   - which row is whose: the game fills mcBlue0.. with the player's own team and mcRed0.. with the other, each in the
//     order of the player index, players who left included (ScoreboardUI's list builder 0x00504A30). A team whose shown
//     rows are not as many as its players in the answer gets no number;
//   - a level not known yet draws nothing. With no numbers to show everything of ours is taken off again: the game's
//     own scoreboard.
// Failure-isolated: every handler runs in a try, and the first exception takes everything off and switches the class
// off for the rest of the session.
//
// Text: the HUD string table's line 0x5e70c110 that the server's setup adds ("Power Level", also the fallback).
// Settings: also "debug 1" (a few Assert lines in the game's log).
//
// Build: re/scripts/build_picker.py build powerboard (the Apache Flex SDK's mxmlc).
package {
    import flash.display.DisplayObject;
    import flash.display.DisplayObjectContainer;
    import flash.display.Loader;
    import flash.display.MovieClip;
    import flash.display.Sprite;
    import flash.display.Stage;
    import flash.events.Event;
    import flash.events.IOErrorEvent;
    import flash.events.MouseEvent;
    import flash.external.ExternalInterface;
    import flash.geom.Rectangle;
    import flash.net.URLLoader;
    import flash.net.URLRequest;
    import flash.text.TextField;
    import flash.text.TextFormat;
    import flash.text.TextFormatAlign;
    import flash.utils.getDefinitionByName;
    import flash.utils.getTimer;

    public class PowerBoard extends MovieClip {
        private static const SCRIPT:String = "modifier_DG_Power";
        private static const ANSWER:String = "dgpower";
        // a script of the game's own: an answer says the player has a creature
        private static const PROBE:String = "modifier_Item_Legendary_OnTookMagicalDamage_StoreDamage";
        private static const SETTINGS:String = "Collection/dgrolevim.json";
        private static const MAGIC:String = "dawngate-rolevim\t1";
        private static const INJECTOR:String = "com.gravity.framework.core.inject.GInjector";
        private static const STAGE_CONTROLLER:String = "com.gravity.framework.core.IStageController";
        private static const SCOREBOARD:String = "maxis.Hud.Scoreboard";
        private static const COMMON:String = "maxis.constants.Common";
        private static const HELPERS:String = "maxis.ToolTipHelpers";
        private static const HIT_TEST:String = "scaleform.gfx.InteractiveObjectEx";
        private static const ICON:String = "img://UI/Icons/Misc/textures/ui_shaperSelect_Role_Vim.dds";
        private static const ICON_TEXELS:Number = 32;
        private static const HUD_NAME:String = "hud3";     // the canvas that holds the board
        private static const START_MS:int = 5000;          // no look at the framework before then
        private static const WALK_EVERY:int = 1000;        // ms between walks while nothing is held, and between checks
        private static const ASK_EVERY:int = 250;          // ms between questions while the board is open
        private static const WALK_NODES:int = 6000;
        private static const HUD_DEPTH:int = 3;            // levels under the stage searched for the canvas
        private static const BOARD_DEPTH:int = 4;          // levels under the canvas searched for the scoreboard
        private static const SEATS:int = 10;
        private static const TEAM_UNIT:int = 10000;
        private static const MAX_LEVEL:int = 999;
        private static const PARKED_Y:Number = 640;        // ArrangeRows puts a row without a player at 644

        // the number's place in a row's units: right-aligned, its last digit ends at x 286, the Kills column begins at
        // 296; the name ends before it (the game's field reaches to 292)
        private static const NUMBER_X:Number = 246;
        private static const NUMBER_W:Number = 42;
        private static const NAME_RIGHT:Number = 246;
        private static const NAME_FULL:Number = 292;
        private static const NUMBER_NAME:String = "dgPower"; // the lobby's NewBoard looks for it: its mark ends before it
        private static const ICON_GAP:Number = 4;

        private var t0:int;
        private var off:Boolean = false;
        private var settingsRead:Boolean = false;
        private var havePackage:Boolean = false;
        private var havePower:Boolean = false;
        private var debug:Boolean = false;
        private var logged:int = 0;

        private var stageRef:Stage = null;
        private var boardClass:Class = null;
        private var lastWalk:int = 0;
        private var walkNodes:int = 0;

        private var board:Object = null;
        private var proven:Boolean = false;    // the script has answered once in this session
        private var lastAsk:int = 0;
        private var asks:int = 0;              // for the debug line: the questions and what they took, in ms
        private var askMs:int = 0;
        private var shownKey:String = "";      // the answer the rows show
        private var changed:Array = [];        // per row of ours: {row, name, width, number}
        private var icons:Array = [];          // per header: the icon's sprite
        private var tip:Object = null;
        private var label:String = null;

        public function PowerBoard() {
            super();
            t0 = getTimer();
            mouseEnabled = false;
            mouseChildren = false;
            var ld:URLLoader = new URLLoader();
            ld.addEventListener(Event.COMPLETE, function (e:Event):void {
                try {
                    configure(String(ld.data));
                } catch (err:Error) {
                    havePower = false;
                }
                settingsRead = true;
            }, false, 0, false);
            ld.addEventListener(IOErrorEvent.IO_ERROR, function (e:Event):void { settingsRead = true; }, false, 0, false);
            try {
                ld.load(new URLRequest(SETTINGS));
            } catch (err:Error) {
                settingsRead = true;
            }
            addEventListener(Event.ENTER_FRAME, onFrame, false, 0, false);
        }

        private function configure(text:String):void {
            var lines:Array = text.split("\r").join("").split("\n");
            if (lines.length < 2 || lines[0] != MAGIC) {
                return;
            }
            for (var i:int = 1; i < lines.length; i++) {
                var f:Array = String(lines[i]).split("\t");
                if (f.length != 2) {
                    continue;
                }
                if (f[0] == "package") {
                    havePackage = f[1] == "1";
                } else if (f[0] == "power") {
                    havePower = f[1] == "1";
                } else if (f[0] == "debug") {
                    debug = f[1] == "1";
                }
            }
        }

        // with "debug 1" only: the game's log keeps the first ten lines of a site, so a few lines in all
        private function log(msg:String):void {
            if (!debug || logged >= 9) {
                return;
            }
            logged++;
            try {
                ExternalInterface.call("Assert", "PWB " + ((getTimer() - t0) / 1000).toFixed(1) + " " + msg);
            } catch (err:Error) {
            }
        }

        // everything off for the rest of the session
        private function switchOff(why:String):void {
            if (off) {
                return;
            }
            off = true;
            try {
                removeEventListener(Event.ENTER_FRAME, onFrame);
            } catch (e1:Error) {
            }
            try {
                letGo();
            } catch (e2:Error) {
            }
            log("off: " + why);
        }

        private function onFrame(e:Event):void {
            if (off) {
                return;
            }
            try {
                frame();
            } catch (err:Error) {
                switchOff(err.errorID + " " + err.message);
            }
        }

        private function frame():void {
            if (!settingsRead) {
                return;
            }
            if (!havePackage || !havePower) {
                switchOff("no power levels in this copy");   // nothing is held yet: only the frame listener goes
                return;
            }
            var now:int = getTimer();
            if (now - t0 < START_MS) {
                return;
            }
            if (now - lastWalk >= WALK_EVERY) {
                lastWalk = now;
                if (board == null) {
                    walk();
                } else if (board.stage == null) {
                    letGo();
                }
            }
            if (board == null) {
                return;
            }
            if (!board.visible) {
                closeTip();
                return;
            }
            if (now - lastAsk >= ASK_EVERY) {
                lastAsk = now;
                show(ask());
                asks++;
                askMs += getTimer() - now;
                if (asks == 20) {
                    log("20 questions in " + askMs + " ms");
                }
            }
        }

        // breadth-first under `root` to `maxDepth` levels: the first object `test` takes, or null
        private function search(root:DisplayObjectContainer, maxDepth:int, test:Function):DisplayObject {
            var queue:Array = [root];
            var depths:Array = [0];
            for (var head:int = 0; head < queue.length; head++) {
                var c:DisplayObjectContainer = queue[head] as DisplayObjectContainer;
                var d:int = depths[head];
                var n:int = c.numChildren;
                for (var i:int = 0; i < n; i++) {
                    var o:DisplayObject = c.getChildAt(i);
                    if (o == null) {
                        continue;
                    }
                    walkNodes++;
                    if (walkNodes > WALK_NODES) {
                        return null;
                    }
                    if (test(o)) {
                        return o;
                    }
                    if (d + 1 < maxDepth && o is DisplayObjectContainer) {
                        queue.push(o);
                        depths.push(d + 1);
                    }
                }
            }
            return null;
        }

        private static function isHud(o:DisplayObject):Boolean {
            return o.name == HUD_NAME && o is DisplayObjectContainer;
        }

        private function isBoard(o:DisplayObject):Boolean {
            return o is boardClass;
        }

        private function walk():void {
            if (stageRef == null) {
                var inj:Object = getDefinitionByName(INJECTOR);
                var sc:Object = inj.getInstance(getDefinitionByName(STAGE_CONTROLLER) as Class);
                if (sc == null || sc.stage == null) {
                    return;
                }
                boardClass = getDefinitionByName(SCOREBOARD) as Class;
                stageRef = sc.stage as Stage;
            }
            walkNodes = 0;
            var hud:DisplayObject = search(stageRef, HUD_DEPTH, isHud);
            if (hud == null) {
                return;
            }
            var b:DisplayObject = search(hud as DisplayObjectContainer, BOARD_DEPTH, isBoard);
            if (b == null || b.stage == null) {
                return;
            }
            board = b;
            b.addEventListener(Event.REMOVED_FROM_STAGE, onBoardGone, false, 0, false);
            log("found, " + walkNodes + " nodes");
        }

        private function onBoardGone(e:Event):void {
            if (off) {
                return;
            }
            try {
                letGo();
            } catch (err:Error) {
                switchOff(err.errorID + " " + err.message);
            }
        }

        private function letGo():void {
            if (board == null) {
                return;
            }
            var b:Object = board;
            board = null;
            b.removeEventListener(Event.REMOVED_FROM_STAGE, onBoardGone);
            undo();
            log("gone");
        }

        // --- the question ---

        // [t, p0 .. p9], or null: no power levels to show
        private function ask():Array {
            if (!proven && words(describe(PROBE)).length == 0) {
                return null;   // no creature yet (or a spectator): ours isn't asked
            }
            var w:Array = words(describe(SCRIPT));
            if (w.length == 0 || w[0] != ANSWER) {
                if (!proven) {
                    switchOff("the script doesn't answer");
                }
                return null;
            }
            proven = true;
            return parse(w);
        }

        private static function describe(script:String):String {
            var r:* = ExternalInterface.call("Global.GetAbilityDescription", script);
            return r == null ? "" : String(r);
        }

        private static function parse(w:Array):Array {
            if (w.length != SEATS + 2) {
                return null;
            }
            var out:Array = [];
            for (var i:int = 1; i < w.length; i++) {
                var v:int = whole(String(w[i]));
                if (v < 0 || v % TEAM_UNIT > MAX_LEVEL + 1 || v >= 3 * TEAM_UNIT) {
                    return null;
                }
                out.push(v);
            }
            return out[0] == 1 || out[0] == 2 ? out : null;
        }

        // a non-negative whole number of at most five digits ("12", also "12.0"), else -1
        private static function whole(w:String):int {
            var dot:int = w.indexOf(".");
            var digits:String = dot >= 0 ? w.substring(0, dot) : w;
            if (digits.length == 0 || digits.length > 5) {
                return -1;
            }
            for (var i:int = 0; i < w.length; i++) {
                var c:Number = w.charCodeAt(i);
                if (i != dot && (c < 48 || c > 57 || (dot >= 0 && i > dot && c != 48))) {
                    return -1;
                }
            }
            return int(digits);
        }

        // the text's words, its HTML tags left out
        private static function words(s:String):Array {
            var out:Array = [];
            var word:String = "";
            var tag:Boolean = false;
            for (var i:int = 0; i < s.length; i++) {
                var c:String = s.charAt(i);
                if (c == "<") {
                    tag = true;
                } else if (tag) {
                    tag = c != ">";
                } else if (c == " " || c == "\t" || c == "\r" || c == "\n") {
                    if (word != "") {
                        out.push(word);
                        word = "";
                    }
                } else {
                    word += c;
                }
            }
            if (word != "") {
                out.push(word);
            }
            return out;
        }

        // --- the scoreboard ---

        private function show(v:Array):void {
            if (board == null) {
                return;
            }
            if (v == null) {
                undo();
                return;
            }
            var key:String = v.join(" ");
            for (var side:int = 0; side < 2; side++) {
                var team:int = side == 0 ? v[0] : 3 - v[0];
                var levels:Array = [];   // this team's players by player index: the level, -1 not known yet
                for (var i:int = 0; i < SEATS; i++) {
                    if (int(v[1 + i] / TEAM_UNIT) == team) {
                        levels.push(v[1 + i] % TEAM_UNIT - 1);
                    }
                }
                var rows:Array = shownRows(side);
                var fits:Boolean = rows.length > 0 && rows.length == levels.length;
                for (var k:int = 0; k < 5; k++) {
                    if (fits && k < levels.length) {
                        put(side * 5 + k, rows[k], levels[k] < 0 ? "" : String(levels[k]));
                    } else if (changed[side * 5 + k] != null) {
                        putBack(side * 5 + k);
                    }
                }
                header(side, fits);
                if (!fits) {
                    key += " /" + side + ":" + rows.length + "/" + levels.length;
                }
            }
            if (key != shownKey) {
                shownKey = key;
                log("shows " + key);
            }
        }

        // the block's rows that show a player, from the top
        private function shownRows(side:int):Array {
            var out:Array = [];
            for (var k:int = 0; k < 5; k++) {
                var r:Object = board[(side == 0 ? "mcBlue" : "mcRed") + k];
                if (r != null && r.visible && r.y < PARKED_Y) {
                    out.push(r);
                }
            }
            return out;
        }

        private function put(at:int, row:Object, text:String):void {
            var r:Object = changed[at];
            if (r != null && r.row !== row) {
                putBack(at);
                r = null;
            }
            var kills:TextField = row.mcKills as TextField;
            if (r == null) {
                var name:TextField = row.mcName as TextField;
                var tf:TextField = new TextField();
                tf.name = NUMBER_NAME;
                tf.embedFonts = kills.embedFonts;
                tf.selectable = false;
                tf.mouseEnabled = false;
                var fmt:TextFormat = kills.getTextFormat();
                fmt.align = TextFormatAlign.RIGHT;
                tf.defaultTextFormat = fmt;
                tf.x = NUMBER_X;
                tf.y = kills.y;
                tf.width = NUMBER_W;
                tf.height = kills.height;
                r = {row: row, name: name, width: name.width, number: tf};
                if (r.width < NAME_FULL - name.x) { // a new player's mark has cut it already
                    r.width = NAME_FULL - name.x;
                }
                changed[at] = r;
                row.addChild(tf);
                getDefinitionByName(HIT_TEST)["setHitTestDisable"](tf, true);
            }
            var want:Number = NAME_RIGHT - r.name.x;
            if (r.name.width - want >= 0.5) { // shorter is fine: a new player's mark ends the name before it
                r.name.width = want;
            }
            if (r.number.text != text) {
                r.number.text = text;
            }
            if (r.number.textColor != kills.textColor) {
                r.number.textColor = kills.textColor;
            }
        }

        private function putBack(at:int):void {
            var r:Object = changed[at];
            changed[at] = null;
            r.name.width = r.width;
            if (r.number.parent != null) {
                r.number.parent.removeChild(r.number);
            }
        }

        private function header(side:int, on:Boolean):void {
            var sp:Sprite = icons[side];
            if (sp != null && !on) {
                if (tip != null && tip.over === sp) {
                    closeTip();
                }
                icons[side] = null;
                if (sp.parent != null) {
                    sp.parent.removeChild(sp);
                }
            }
            if (sp != null || !on) {
                return;
            }
            var head:Object = board[side == 0 ? "mcBlueHeader" : "mcRedHeader"];
            var k:Rectangle = head.mcKills.getBounds(head);
            sp = new Sprite();
            icons[side] = sp;
            sp.graphics.beginFill(0, 0);   // the whole square takes the mouse
            sp.graphics.drawRect(0, 0, k.height, k.height);
            sp.graphics.endFill();
            var ld:Loader = new Loader();
            ld.scaleX = ld.scaleY = k.height / ICON_TEXELS;
            ld.mouseEnabled = ld.mouseChildren = false;
            ld.contentLoaderInfo.addEventListener(IOErrorEvent.IO_ERROR, onNoIcon, false, 0, false);
            sp.addChild(ld);
            sp.x = Math.min(NUMBER_X + NUMBER_W - 2, k.x - ICON_GAP) - k.height;
            sp.y = k.y;
            sp.addEventListener(MouseEvent.ROLL_OVER, onOver, false, 0, false);
            sp.addEventListener(MouseEvent.ROLL_OUT, onOut, false, 0, false);
            head.addChild(sp);
            ld.load(new URLRequest(ICON));
        }

        private function onNoIcon(e:Event):void {
            log("the icon didn't load");
        }

        private function undo():void {
            closeTip();
            for (var i:int = 0; i < changed.length; i++) {
                if (changed[i] != null) {
                    putBack(i);
                }
            }
            for (var side:int = 0; side < 2; side++) {
                if (icons[side] != null) {
                    header(side, false);
                }
            }
            if (shownKey != "") {
                shownKey = "";
                log("nothing to show");
            }
        }

        // --- the icon's tooltip, as the other columns' (Scoreboard._OnHeaderRollOver) ---

        private function onOver(e:MouseEvent):void {
            if (off) {
                return;
            }
            try {
                closeTip();
                var common:Object = getDefinitionByName(COMMON);
                var box:Object = common.GetContainer();
                var data:Object = getDefinitionByName(HELPERS)["BuildSimpleTooltip"](title(), true);
                var mc:Object = box.ShowToolTip(e.currentTarget, data, "Hud", "Scoreboard", common.kToolTipAlign_TopCenter);
                if (mc != null) {
                    tip = {box: box, mc: mc, over: e.currentTarget};
                    getDefinitionByName(HIT_TEST)["setHitTestDisable"](mc, true);
                }
            } catch (err:Error) {
                switchOff(err.errorID + " " + err.message);
            }
        }

        private function onOut(e:MouseEvent):void {
            if (off) {
                return;
            }
            try {
                closeTip();
            } catch (err:Error) {
                switchOff(err.errorID + " " + err.message);
            }
        }

        private function closeTip():void {
            if (tip == null) {
                return;
            }
            var t:Object = tip;
            tip = null;
            t.box.HideToolTipMc(t.mc);
        }

        // the HUD string table's line, or the fallback when the table lacks it (read once)
        private function title():String {
            if (label == null) {
                label = "Power Level";
                var got:* = ExternalInterface.call("Global.ForceTranslateString", "^HUD!0x5e70c110");
                if (got != null && String(got) != "" && String(got).charAt(0) != "^" && String(got).indexOf("!0x") < 0 &&
                    String(got).indexOf("*UNKNOWN") < 0) {
                    label = String(got);
                }
            }
            return label;
        }
    }
}
