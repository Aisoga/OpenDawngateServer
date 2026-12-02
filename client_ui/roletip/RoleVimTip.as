// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// The role's vim in the match HUD's role icon tooltip: hovering the role icon of the shaper panel shows
// "Total Vim gained from <role>  +N", one green line per bonus of the role with its vim on the right (the Tactician's
// ranged and melee hits on separate lines), a rule, and then the game's own description of the role as it was.
//
// Where the numbers come from: the match host keeps four icon-less modifiers on each human player and sets their
// stack counts (the role, then up to three parts in whole vim); the server's script package DG_RoleVim.package holds
// the text script modifier_DG_RoleVim, whose description reads those stacks, so the game's own
// Global.GetAbilityDescription("modifier_DG_RoleVim") answers "dgrolevim <r> <a> <b> <c>" (r: 1 Gladiator,
// 2 Tactician, 3 Hunter, 4 Predator, 0 none). Nothing else of the game is asked or changed.
//
// The class sits in the front end's code movie (UIRuntime.gfx), which also runs the match HUD (one stage):
//   - it does nothing at all unless its settings file (Collection/dgrolevim.json) says "package 1": the setup step that
//     installs the script package writes that file, so the class never asks for a script the copy lacks (the game
//     asserts on an unknown name). The front end's archive holds the default, "package 0";
//   - from START_MS after its construction, once a second while nothing is held: the stage (the framework's
//     IStageController), then a bounded walk (at most WALK_NODES objects) for the HUD canvas (a container named "hud"
//     within HUD_DEPTH levels of the stage) and the shaper panel (maxis.Hud.ShaperPanel) under it; nothing is drawn;
//   - the panel found: strong ROLL_OVER / ROLL_OUT listeners on its role icon (mcRole) at priority -1, after the game's
//     own, so the game's tooltip is open by then, and REMOVED_FROM_STAGE on the panel; when the panel leaves the stage
//     (the match ends) every listener comes off and the walk starts again;
//   - while the icon is hovered and the game shows its role tooltip (rollover type 6), the description is asked twice a
//     second. Only "dgrolevim" and four whole numbers are taken; with r 0 (no role vim for this player: a spectator,
//     a match host without it) or any other answer the game's tooltip stays as it is. The tooltip gets our lines in
//     front of the game's lines through the tooltip's own data class and applyData, again whenever the game puts its
//     own data back (the first line's format is ours: that tells our data from the game's);
//   - placed the way the game places its tooltips: the game's roll-over (UIContainer.ShowToolTip) puts the tooltip's
//     bottom above the icon for the game's own height (PositionToolTip) and starts a 0.25-s slide-in
//     (TweenLite.from: alpha 0, y - 10), which writes the tooltip's y on every frame until it ends. So our roll-over
//     handler, right after the game's in the same event, asks for the numbers, applies our lines and places the
//     taller tooltip again: the game's slide stopped (the tooltip made visible first), the game's own PositionToolTip
//     with the icon and its alignment, and the same slide started from there. The bottom stays where the game puts
//     it, the tooltip grows upwards; later applies that change its size place it again (no slide);
//   - the first native call is made only once the match HUD's panel is found and hovered.
// Failure-isolated: every handler runs in a try, and the first exception switches the class off for the rest of the
// session (its frame listener and every listener on the game's objects taken off).
//
// Texts: the HUD string table's lines 0x5e70c102-0x5e70c10e that the server's setup adds (English fallbacks without
// them); the role names as the game writes them.
// Settings: "dawngate-rolevim <TAB> 1", then "<key> <TAB> <value>" lines, then "end": package 1 (the script package is
// installed), debug 1 (a few Assert lines in the game's log: the settings, the panel found and gone, a summary).
//
// Build: re/scripts/build_picker.py build roletip (the Apache Flex SDK's mxmlc).
package {
    import flash.display.DisplayObject;
    import flash.display.DisplayObjectContainer;
    import flash.display.MovieClip;
    import flash.display.Stage;
    import flash.events.Event;
    import flash.events.IEventDispatcher;
    import flash.events.IOErrorEvent;
    import flash.events.MouseEvent;
    import flash.external.ExternalInterface;
    import flash.geom.Rectangle;
    import flash.net.URLLoader;
    import flash.net.URLRequest;
    import flash.utils.getDefinitionByName;
    import flash.utils.getTimer;

    public class RoleVimTip extends MovieClip {
        private static const DISPLAY:String = "modifier_DG_RoleVim";
        private static const ANSWER:String = "dgrolevim";
        private static const SETTINGS:String = "Collection/dgrolevim.json";
        private static const MAGIC:String = "dawngate-rolevim\t1";
        private static const INJECTOR:String = "com.gravity.framework.core.inject.GInjector";
        private static const STAGE_CONTROLLER:String = "com.gravity.framework.core.IStageController";
        private static const SHAPER_PANEL:String = "maxis.Hud.ShaperPanel";
        private static const TOOLTIP_DATA:String = "maxis.ToolTipData";
        private static const LINE_FORMAT:String = "maxis.LineFormatData";
        private static const TWEEN:String = "com.greensock.TweenLite";   // the game's slide-in (UIContainer.ShowToolTip)
        private static const EXPO:String = "com.greensock.easing.Expo";
        private static const SLIDE_S:Number = 0.25;        // the game's slide: 0.25 s from alpha 0 and 10 units higher
        private static const SLIDE_DY:Number = 10;
        private static const SLIDE_MS:int = 300;           // a size change this soon after the roll-over slides in again
        private static const PLACE_LOGS:int = 6;           // place lines only while fewer log lines than this
        private static const HUD_NAME:String = "hud";      // the HUD canvas: stage > root1:UIContainer > hud:GSprite
        private static const ROLL_TYPE_STRING:int = 6;     // the role icon's tooltip: the game's text tooltip
        private static const START_MS:int = 5000;          // no look at the framework before then
        private static const WALK_EVERY:int = 1000;        // ms between walks while nothing is held, and between checks
        private static const ASK_EVERY:int = 500;          // ms between descriptions while hovered
        private static const WALK_NODES:int = 6000;
        private static const HUD_DEPTH:int = 3;            // levels under the stage searched for the canvas
        private static const PANEL_DEPTH:int = 4;          // levels under the canvas searched for the panel
        private static const MAX_VALUE:int = 8000000;      // the carriers' maxStackCount
        private static const MAX_DIGITS:int = 8;

        private static const TOTAL_COLOR:uint = 0xFFFFFF;
        private static const PART_COLOR:uint = 0x66FF66;

        // per role (r): its name, its total's line and its parts (the line, the token a = 0, b = 1, c = 2)
        private static const ROLES:Array = [null,
            {name: "Gladiator", total: ["^HUD!0x5e70c102", "Total Vim gained from Gladiator"],
             parts: [["^HUD!0x5e70c106", "Killing blows on lane minions", 0],
                     ["^HUD!0x5e70c107", "Stored vim (melee only)", 1]]},
            {name: "Tactician", total: ["^HUD!0x5e70c103", "Total Vim gained from Tactician"],
             parts: [["^HUD!0x5e70c108", "Near minions and creatures when they die", 0],
                     ["^HUD!0x5e70c109", "Ranged hits on enemy shapers", 1],
                     ["^HUD!0x5e70c10a", "Melee hits on enemy shapers", 2]]},
            {name: "Hunter", total: ["^HUD!0x5e70c104", "Total Vim gained from Hunter"],
             parts: [["^HUD!0x5e70c10b", "Bonus vim from jungle creatures", 0]]},
            {name: "Predator", total: ["^HUD!0x5e70c105", "Total Vim gained from Predator"],
             parts: [["^HUD!0x5e70c10c", "Kills", 0],
                     ["^HUD!0x5e70c10d", "Assists", 1],
                     ["^HUD!0x5e70c10e", "Spirit well workers", 2]]}];

        private var t0:int;
        private var off:Boolean = false;
        private var settingsRead:Boolean = false;
        private var havePackage:Boolean = false;
        private var debug:Boolean = false;
        private var logged:int = 0;

        private var stageRef:Stage = null;
        private var panelClass:Class = null;
        private var lastWalk:int = 0;
        private var walkNodes:int = 0;

        private var panel:IEventDispatcher = null;
        private var role:IEventDispatcher = null;
        private var finds:int = 0;

        private var hovered:Boolean = false;
        private var lastAsk:int = 0;
        private var answer:Array = null;      // [r, a, b, c] of the last answer that was ours with r 1-4, else null
        private var calls:int = 0;
        private var applies:int = 0;
        private var restores:int = 0;         // the game's own data back in an open tooltip after ours

        private var texts:Object = {};        // the HUD lines by key, once read
        private var dataClass:Class = null;
        private var formatClass:Class = null;
        private var fmtTotal:Object = null;   // ours only: the first line's format marks our data
        private var fmtPart:Object = null;
        private var fmtPartLast:Object = null;   // the last part line: the rule under it
        private var eaLeft:Array = null;      // the game's own lines of the open tooltip
        private var eaRight:Array = null;
        private var eaFormats:Array = null;
        private var eaVersion:int = 0;
        private var appliedKey:String = "";
        private var appliedHover:Boolean = false;   // ours applied during this hover
        private var overAt:int = 0;           // getTimer() of the last roll-over
        private var overs:int = 0;            // roll-overs, placements and slides for this panel (the gone line)
        private var places:int = 0;
        private var slides:int = 0;
        private var tweenLooked:Boolean = false;
        private var tweenClass:Object = null;  // com.greensock.TweenLite, or null: then no placement at all
        private var ease:Object = null;        // Expo.easeOut, the game's slide's ease

        public function RoleVimTip() {
            super();
            t0 = getTimer();
            mouseEnabled = false;
            mouseChildren = false;
            var ld:URLLoader = new URLLoader();
            ld.addEventListener(Event.COMPLETE, function (e:Event):void {
                try {
                    configure(String(ld.data));
                } catch (err:Error) {
                    havePackage = false;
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
                } else if (f[0] == "debug") {
                    debug = f[1] == "1";
                }
            }
            log("settings: package " + (havePackage ? 1 : 0));
        }

        private function secs():String {
            return ((getTimer() - t0) / 1000).toFixed(1);
        }

        // with "debug 1" only: the game's log keeps the first ten lines of a site, so a few lines in all
        private function log(msg:String):void {
            if (!debug || logged >= 9) {
                return;
            }
            logged++;
            try {
                ExternalInterface.call("Assert", "RVT " + secs() + " " + msg);
            } catch (err:Error) {
            }
        }

        // the first exception: everything off for the rest of the session
        private function fail(where:String, err:Error):void {
            if (off) {
                return;
            }
            off = true;
            try {
                removeEventListener(Event.ENTER_FRAME, onFrame);
            } catch (e1:Error) {
            }
            detach();
            log("off at " + where + ": " + (err != null ? err.errorID + " " + err.message : "?"));
        }

        private function onFrame(e:Event):void {
            if (off) {
                return;
            }
            try {
                frame();
            } catch (err:Error) {
                fail("frame", err);
            }
        }

        private function frame():void {
            if (!settingsRead || !havePackage) {
                return;   // no script package in this copy: nothing at all
            }
            var now:int = getTimer();
            if (now - t0 < START_MS) {
                return;
            }
            if (stageRef == null) {
                if (now - lastWalk < WALK_EVERY) {
                    return;
                }
                lastWalk = now;
                var inj:Object = getDefinitionByName(INJECTOR);
                var sc:Object = inj.getInstance(getDefinitionByName(STAGE_CONTROLLER) as Class);
                if (sc == null || sc.stage == null) {
                    return;
                }
                stageRef = sc.stage as Stage;
                panelClass = getDefinitionByName(SHAPER_PANEL) as Class;
            }
            if (now - lastWalk >= WALK_EVERY) {
                lastWalk = now;
                if (panel == null) {
                    walk();
                } else {
                    check();
                }
            }
            if (hovered && role != null) {
                if (now - lastAsk >= ASK_EVERY) {
                    lastAsk = now;
                    ask();
                }
                tooltip();
            }
        }

        // breadth-first under `root` to `maxDepth` levels, at most WALK_NODES objects in all; `test` picks the hits,
        // which are not descended into; `first` stops at the first hit
        private function search(root:DisplayObjectContainer, maxDepth:int, test:Function, first:Boolean):Array {
            var queue:Array = [root];
            var depths:Array = [0];
            var head:int = 0;
            var hits:Array = [];
            while (head < queue.length && walkNodes < WALK_NODES) {
                var c:DisplayObjectContainer = queue[head] as DisplayObjectContainer;
                var d:int = depths[head];
                head++;
                var n:int = c.numChildren;
                for (var i:int = 0; i < n && walkNodes < WALK_NODES; i++) {
                    var o:DisplayObject = c.getChildAt(i);
                    if (o == null) {
                        continue;
                    }
                    walkNodes++;
                    if (test(o)) {
                        hits.push(o);
                        if (first) {
                            return hits;
                        }
                        continue;
                    }
                    if (d + 1 < maxDepth && o is DisplayObjectContainer) {
                        queue.push(o);
                        depths.push(d + 1);
                    }
                }
            }
            return hits;
        }

        private static function isHud(o:DisplayObject):Boolean {
            return o.name == HUD_NAME && o is DisplayObjectContainer;
        }

        private function isPanel(o:DisplayObject):Boolean {
            return o is panelClass;
        }

        // the match HUD's canvas, then the shaper panel under it (one per match)
        private function walk():void {
            walkNodes = 0;
            var huds:Array = search(stageRef, HUD_DEPTH, isHud, true);
            if (huds.length == 0) {
                return;
            }
            var found:Array = search(huds[0] as DisplayObjectContainer, PANEL_DEPTH, isPanel, true);
            if (found.length > 0) {
                attach(found[0] as DisplayObject);
            }
        }

        private function attach(p:DisplayObject):void {
            var r:Object = Object(p)["mcRole"];
            if (!(r is IEventDispatcher) || p.stage == null) {
                return;
            }
            panel = p as IEventDispatcher;
            role = r as IEventDispatcher;
            role.addEventListener(MouseEvent.ROLL_OVER, onOver, false, -1, false);
            role.addEventListener(MouseEvent.ROLL_OUT, onOut, false, -1, false);
            panel.addEventListener(Event.REMOVED_FROM_STAGE, onPanelGone, false, 0, false);
            finds++;
            calls = 0;
            applies = 0;
            restores = 0;
            overs = 0;
            places = 0;
            slides = 0;
            log("found #" + finds + " " + walkNodes + " nodes");
        }

        // the panel still on the stage with the same role icon, else let go and search again
        private function check():void {
            var p:DisplayObject = panel as DisplayObject;
            if (p == null || p.stage == null || Object(p)["mcRole"] != role) {
                gone();
            }
        }

        private function onPanelGone(e:Event):void {
            if (off) {
                return;
            }
            try {
                gone();
            } catch (err:Error) {
                fail("panel gone", err);
            }
        }

        private function gone():void {
            log("gone #" + finds + " after " + calls + " calls, " + applies + " applies, " + restores + " restores, " +
                overs + " overs, " + places + " places, " + slides + " slides" +
                (answer != null ? ", last " + answer.join(" ") : ""));
            detach();
        }

        private function detach():void {
            if (role != null) {
                try {
                    role.removeEventListener(MouseEvent.ROLL_OVER, onOver);
                    role.removeEventListener(MouseEvent.ROLL_OUT, onOut);
                } catch (e1:Error) {
                }
            }
            if (panel != null) {
                try {
                    panel.removeEventListener(Event.REMOVED_FROM_STAGE, onPanelGone);
                } catch (e2:Error) {
                }
            }
            role = null;
            panel = null;
            hovered = false;
            answer = null;
            eaLeft = eaRight = eaFormats = null;
            appliedKey = "";
        }

        private function onOver(e:MouseEvent):void {
            if (off) {
                return;
            }
            try {
                hovered = true;
                appliedHover = false;
                overAt = getTimer();
                overs++;
                // the game's handler (priority 0) has just opened its tooltip: ours in it now, before a frame is drawn
                if (role != null) {
                    lastAsk = overAt;
                    ask();
                    tooltip();
                }
            } catch (err:Error) {
                fail("roll over", err);
            }
        }

        private function onOut(e:MouseEvent):void {
            if (off) {
                return;
            }
            try {
                hovered = false;
            } catch (err:Error) {
                fail("roll out", err);
            }
        }

        // the description, taken only when it is ours: [r, a, b, c] with r 1-4, else null
        private function ask():void {
            if (Object(role)["mRollOverType"] != ROLL_TYPE_STRING) {
                answer = null;   // the game shows no role tooltip (yet)
                return;
            }
            var r:* = ExternalInterface.call("Global.GetAbilityDescription", DISPLAY);
            calls++;
            answer = parse(r == null ? "" : String(r));
        }

        // "dgrolevim <r> <a> <b> <c>" (tags and spaces around it ignored), each a whole number
        private static function parse(text:String):Array {
            var words:Array = [];
            var parts:Array = plain(text).split("\t").join(" ").split("\n").join(" ").split(" ");
            for each (var w:String in parts) {
                if (w != "") {
                    words.push(w);
                }
            }
            if (words.length != 5 || words[0] != ANSWER) {
                return null;
            }
            var out:Array = [];
            for (var i:int = 1; i < 5; i++) {
                var v:int = whole(String(words[i]));
                if (v < 0) {
                    return null;
                }
                out.push(v);
            }
            return out[0] >= 1 && out[0] <= 4 ? out : null;
        }

        // a non-negative whole number ("12", also "12.0"), else -1
        private static function whole(w:String):int {
            var dot:int = w.indexOf(".");
            var digits:String = dot >= 0 ? w.substring(0, dot) : w;
            if (digits.length == 0 || digits.length > MAX_DIGITS) {
                return -1;
            }
            var i:int;
            for (i = 0; i < digits.length; i++) {
                var c:Number = digits.charCodeAt(i);
                if (c < 48 || c > 57) {
                    return -1;
                }
            }
            if (dot >= 0) {
                var frac:String = w.substring(dot + 1);
                if (frac.length == 0) {
                    return -1;
                }
                for (i = 0; i < frac.length; i++) {
                    if (frac.charAt(i) != "0") {
                        return -1;
                    }
                }
            }
            var v:int = int(digits);
            return v <= MAX_VALUE ? v : -1;
        }

        // the text without its HTML tags, by hand
        private static function plain(s:String):String {
            var out:String = "";
            var i:int = 0;
            while (i < s.length) {
                var lt:int = s.indexOf("<", i);
                if (lt < 0) {
                    out += s.substring(i);
                    break;
                }
                out += s.substring(i, lt);
                var gt:int = s.indexOf(">", lt);
                if (gt < 0) {
                    break;
                }
                i = gt + 1;
            }
            return out;
        }

        // the open tooltip: ours in front of the game's lines, again when the game puts its own data back, the game's
        // alone when the answer isn't ours
        private function tooltip():void {
            var tip:Object = Object(role)["Tooltip"];
            if (tip == null || tip.data == null || !(tip.data.leftLines is Array) || !(tip.data.formats is Array)) {
                return;
            }
            var formats:Array = tip.data.formats as Array;
            var ours:Boolean = fmtTotal != null && formats.length > 0 && formats[0] === fmtTotal;
            if (!ours) {
                if (appliedHover) {
                    restores++;   // the game put its own data back while the tooltip was open
                }
                eaLeft = copy(tip.data.leftLines as Array);
                eaRight = copy(tip.data.rightLines as Array);
                eaFormats = copy(formats);
                eaVersion++;
                appliedKey = "";
            }
            if (eaLeft == null) {
                return;   // ours shown without the game's lines known: only after a detach, which closes the tooltip
            }
            if (answer == null) {
                if (ours) {
                    show(tip, gameData(), false);
                    appliedKey = "";
                }
                return;
            }
            var key:String = answer.join(" ") + "|" + eaVersion;
            if (ours && key == appliedKey) {
                return;
            }
            show(tip, ourData(answer), !appliedHover && getTimer() - overAt < SLIDE_MS);
            appliedKey = key;
            appliedHover = true;
            applies++;
        }

        private static function copy(a:Array):Array {
            return a == null ? [] : a.slice();
        }

        private function classes():void {
            if (dataClass == null) {
                dataClass = getDefinitionByName(TOOLTIP_DATA) as Class;
                formatClass = getDefinitionByName(LINE_FORMAT) as Class;
                // colour, face, size, background, rule, bold, italic, underlined, HTML, colorized colour, leading,
                // letter spacing
                fmtTotal = new formatClass(TOTAL_COLOR, "$Body", 12, false, false, false, false, false, false,
                                           TOTAL_COLOR, -1, 0.5);
                fmtPart = new formatClass(PART_COLOR, "$Body", 12, false, false, false, false, false, false,
                                          PART_COLOR, -1, 0.5);
                fmtPartLast = new formatClass(PART_COLOR, "$Body", 12, false, true, false, false, false, false,
                                              PART_COLOR, -1, 0.5);
            }
        }

        private function gameData():Object {
            classes();
            var d:Object = new dataClass();
            for (var i:int = 0; i < eaLeft.length; i++) {
                d.addLine(eaLeft[i], i < eaRight.length ? eaRight[i] : "", eaFormats[i]);
            }
            return d;
        }

        private function ourData(v:Array):Object {
            classes();
            var r:Object = ROLES[v[0]];
            var d:Object = new dataClass();
            var total:int = v[1] + v[2] + v[3];
            // no title line (the Total line names the role) and no line of its own for the rule (the last part's
            // format draws it): the user's layout of 2026-12-02
            d.addLine(text(r.total[0], r.total[1]), "+" + total, fmtTotal);
            var parts:Array = r.parts as Array;
            for (var k:int = 0; k < parts.length; k++) {
                var p:Array = parts[k] as Array;
                d.addLine(text(p[0], p[1]), "+" + v[1 + p[2]], k == parts.length - 1 ? fmtPartLast : fmtPart);
            }
            for (var i:int = 0; i < eaLeft.length; i++) {
                d.addLine(eaLeft[i], i < eaRight.length ? eaRight[i] : "", eaFormats[i]);
            }
            return d;
        }

        // applyData; when that changed the tooltip's size, place it again as the game does (place)
        private function show(tip:Object, d:Object, slide:Boolean):void {
            var mc:DisplayObject = tip as DisplayObject;
            var w:Number = mc != null ? mc.width : 0;
            var h:Number = mc != null ? mc.height : 0;
            tip.applyData(d);
            if (mc != null && (Math.abs(mc.width - w) >= 0.5 || Math.abs(mc.height - h) >= 0.5)) {
                place(mc, slide);
            }
        }

        // the game's own placement for the tooltip's new size: its container's PositionToolTip with the icon and the
        // icon's alignment (the bottom above the icon, inside the screen), after the game's slide-in is stopped (it
        // would write the old y back for 0.25 s: why a plain move of y never stayed). The tooltip is made visible
        // before anything that could fail; with `slide` (the roll-over) the game's slide-in starts again from the new
        // place. Without the tween class nothing is moved (the game's slide would undo it). With debug the first few
        // placements log the tooltip's stage bounds, the icon's top and the stage's height.
        private function place(mc:DisplayObject, slide:Boolean):void {
            var box:Object = mc.parent;
            var icon:DisplayObject = role as DisplayObject;
            if (box == null || icon == null || !("PositionToolTip" in box)) {
                return;
            }
            if (!tweenLooked) {
                tweenLooked = true;
                try {
                    tweenClass = getDefinitionByName(TWEEN);
                    ease = getDefinitionByName(EXPO)["easeOut"];
                } catch (e1:Error) {
                    tweenClass = null;
                }
            }
            if (tweenClass == null) {
                return;
            }
            tweenClass.killTweensOf(mc, false, null);
            mc.alpha = 1;
            box.PositionToolTip(icon, mc, uint(Object(icon)["mTooltipAlign"]), null);
            places++;
            if (debug && logged < PLACE_LOGS && mc.stage != null && icon.stage != null) {
                var b:Rectangle = mc.getBounds(mc.stage);
                var t:Rectangle = icon.getBounds(icon.stage);
                log("place: " + Math.round(b.top) + "-" + Math.round(b.bottom) + ", icon top " + Math.round(t.top) +
                    ", stage " + Math.round(mc.stage.stageHeight) + ", slide " + (slide ? 1 : 0));
            }
            if (slide && ease != null) {
                tweenClass.from(mc, SLIDE_S, {alpha: 0, y: mc.y - SLIDE_DY, ease: ease});
                slides++;
            }
        }

        // a line of the HUD string table, or the fallback when the table lacks it (read once)
        private function text(key:String, fallback:String):String {
            if (texts.hasOwnProperty(key)) {
                return texts[key];
            }
            var t:String = fallback;
            try {
                var got:* = ExternalInterface.call("Global.ForceTranslateString", key);
                if (got != null && String(got) != "" && String(got).charAt(0) != "^" && String(got).indexOf("!0x") < 0 &&
                    String(got).indexOf("*UNKNOWN") < 0) {
                    t = String(got);
                }
            } catch (err:Error) {
            }
            texts[key] = t;
            return t;
        }
    }
}
