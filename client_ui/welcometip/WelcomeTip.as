// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// The Welcome tip opens by itself at the start of a guided practice: the game's first Game Tip ("Gameplay Tips", which
// says what the tips are and that reading one pauses the match) is opened once, without the player's click on its
// entry above the minimap. Every later tip stays click-to-open.
//
// The game opens a tip only from the click on its stack entry: the tips' movie (HUD/GameTips.gfx, maxis.Hud.GameTips)
// answers the entry button's click with ExternalInterface.call("GameTips.OnTipSelected", entry). This class makes that
// same call once, with the same entry, so the game's own code does everything a click does (the panel, the lit entry,
// the grey world, the message that holds the match, the tip's telemetry). Nothing of the tips' movie is changed.
//
// The class sits in the front end's code movie (UIRuntime.gfx), which also runs the match HUD (one stage) and stays
// loaded from the login to the quit:
//   - it does nothing unless its settings file (Collection/dgwelcometip.json) says "on 1";
//   - from START_MS after its construction it takes the stage (the framework's IStageController) and puts a marker
//     on it: an empty, invisible Sprite named MARKER, nothing drawn, no mouse. The play screen's class
//     (client_ui/matchtype/RegionPicker.as) finds the marker by its name and writes the account's Guided experience
//     into its x: 1 while the server has the guided area and the box is ticked, else 0. So the two classes share one
//     plain number and no listener: no class holds a callback on a game object, and none is called from the other's
//     movie (the play screen's movie is dropped at each visit's end);
//   - while the marker reads 1 (armed), four times a second: a bounded walk for the tips' movie (the canvas named
//     "popups" within CANVAS_DEPTH levels of the stage, maxis.Hud.GameTips under it; one that is on the stage at the
//     arming is an earlier match's and never taken) and for its stack entries (TipStackEntry). A solo practice's tips
//     start with the match (the game's tutorial_main queues Welcome first and only Welcome begins at once), so the
//     first entry of the stack is Welcome's;
//   - OPEN_AFTER_MS after the first entry was seen (its slide-in is over, the HUD has drawn), once: if that entry is
//     still the stack's only one and on the stage, and no tip is open (the movie's mcTipScreen hidden, which is the
//     game's own test, and the entry's button not selected), the call above. Whatever the outcome, the marker goes
//     back to 0: one attempt per arming, and only the play screen arms. So nothing opens for a later tip, a second
//     time in a match, after a reconnect in the same game process (not armed again) or after a restart of the game
//     (never armed: the rejoin doesn't pass the play screen);
//   - on a server without the guided area (an earlier one, or one with the original's first-time screen) the play
//     screen's class never writes 1, so the tips stay as the game made them: click to open.
// Failure-isolated: every frame runs in a try, and the first exception switches the class off for the rest of the
// session (the marker stays on the stage reading 0; it has no code).
//
// Settings: "dawngate-welcometip <TAB> 1", then "<key> <TAB> <value>" lines, then "end": on 1 (the class works),
// debug 1 (a few Assert lines "WT ..." in the game's log: the settings, the marker, each arming, the entry, the
// outcome; a test archive's file, never the setup's).
//
// Build: re/scripts/build_picker.py build welcometip (the Apache Flex SDK's mxmlc).
package {
    import flash.display.DisplayObject;
    import flash.display.DisplayObjectContainer;
    import flash.display.MovieClip;
    import flash.display.Sprite;
    import flash.display.Stage;
    import flash.events.Event;
    import flash.events.IOErrorEvent;
    import flash.external.ExternalInterface;
    import flash.net.URLLoader;
    import flash.net.URLRequest;
    import flash.utils.getDefinitionByName;
    import flash.utils.getQualifiedClassName;
    import flash.utils.getTimer;

    public class WelcomeTip extends MovieClip {
        private static const SETTINGS:String = "Collection/dgwelcometip.json";
        private static const MAGIC:String = "dawngate-welcometip\t1";
        private static const INJECTOR:String = "com.gravity.framework.core.inject.GInjector";
        private static const STAGE_CONTROLLER:String = "com.gravity.framework.core.IStageController";
        private static const MARKER:String = "dgWelcomeTip";       // the marker's name on the stage (RegionPicker.as)
        private static const CANVAS:String = "popups";             // stage > root1:UIContainer > popups:GSprite
        private static const TIPS_CLASS:String = "maxis.Hud::GameTips";
        private static const ENTRY_CLASS:String = "TipStackEntry";
        private static const OPEN_CALL:String = "GameTips.OnTipSelected";   // the entry button's click, as the movie calls it
        private static const START_MS:int = 5000;          // no look at the framework before then
        private static const STAGE_EVERY:int = 1000;       // ms between tries for the stage
        private static const LOOK_EVERY:int = 250;         // ms between looks while armed
        private static const OPEN_AFTER_MS:int = 1000;     // from the first entry's first sight to the call
        private static const WALK_NODES:int = 2000;
        private static const CANVAS_DEPTH:int = 3;         // levels under the stage searched for the canvas
        private static const TIPS_DEPTH:int = 4;           // levels under the canvas searched for the tips' movie
        private static const ENTRY_DEPTH:int = 2;          // levels under the tips' movie searched for stack entries
        private static const MAX_LOGS:int = 9;             // the game's log keeps the first ten lines of a site

        private var t0:int;
        private var off:Boolean = false;
        private var settingsRead:Boolean = false;
        private var on:Boolean = false;
        private var debug:Boolean = false;
        private var logged:int = 0;

        private var stageRef:Stage = null;
        private var marker:Sprite = null;
        private var lastLook:int = 0;
        private var walkNodes:int = 0;

        private var armed:Boolean = false;
        private var armings:int = 0;
        private var tips:DisplayObjectContainer = null;   // the tips' movie of this match
        private var stale:DisplayObject = null;           // a tips' movie that was there at the arming: not this match's
        private var entry:DisplayObject = null;           // its first stack entry
        private var entrySince:int = 0;

        public function WelcomeTip() {
            super();
            t0 = getTimer();
            mouseEnabled = false;
            mouseChildren = false;
            var ld:URLLoader = new URLLoader();
            ld.addEventListener(Event.COMPLETE, function (e:Event):void {
                try {
                    configure(String(ld.data));
                } catch (err:Error) {
                    on = false;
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
                if (f[0] == "on") {
                    on = f[1] == "1";
                } else if (f[0] == "debug") {
                    debug = f[1] == "1";
                }
            }
            log("settings: on " + (on ? 1 : 0));
        }

        private function secs():String {
            return ((getTimer() - t0) / 1000).toFixed(1);
        }

        // with "debug 1" only (a test archive's settings): each line is an assert in the game's log
        private function log(msg:String):void {
            if (!debug || logged >= MAX_LOGS) {
                return;
            }
            logged++;
            try {
                ExternalInterface.call("Assert", "WT " + secs() + " " + msg);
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
            armed = false;
            tips = null;
            entry = null;
            stale = null;
            try {
                if (marker != null) {
                    marker.x = 0;
                }
            } catch (e2:Error) {
            }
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
            if (!settingsRead || !on) {
                return;
            }
            var now:int = getTimer();
            if (marker == null) {
                if (now - t0 < START_MS || now - lastLook < STAGE_EVERY) {
                    return;
                }
                lastLook = now;
                var inj:Object = getDefinitionByName(INJECTOR);
                var sc:Object = inj.getInstance(getDefinitionByName(STAGE_CONTROLLER) as Class);
                if (sc == null || sc.stage == null) {
                    return;
                }
                stageRef = sc.stage as Stage;
                if (stageRef.getChildByName(MARKER) != null) {
                    throw new Error("a " + MARKER + " is on the stage already");
                }
                var m:Sprite = new Sprite();
                m.name = MARKER;
                m.visible = false;
                m.mouseEnabled = false;
                m.mouseChildren = false;
                m.x = 0;
                stageRef.addChild(m);
                marker = m;
                log("marker on the stage (" + stageRef.numChildren + " children)");
                return;
            }
            if (now - lastLook < LOOK_EVERY) {
                return;
            }
            lastLook = now;
            var want:Boolean = marker.x == 1;
            if (want != armed) {
                armed = want;
                tips = null;
                entry = null;
                stale = null;
                if (armed) {
                    // armed on the play screen, before the match: a tips' movie on the stage now is an earlier match's
                    walkNodes = 0;
                    stale = findTips();
                    armings++;
                    log("armed #" + armings + (stale != null ? ", an earlier tips' movie is on the stage" : ""));
                    return;
                }
            }
            if (armed) {
                look(now);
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

        private static function isCanvas(o:DisplayObject):Boolean {
            return o.name == CANVAS && o is DisplayObjectContainer;
        }

        private static function isTips(o:DisplayObject):Boolean {
            return o is DisplayObjectContainer && getQualifiedClassName(o) == TIPS_CLASS;
        }

        private static function isEntry(o:DisplayObject):Boolean {
            return getQualifiedClassName(o) == ENTRY_CLASS;
        }

        // the tips' movie under the popups canvas that wasn't there at the arming, or null
        private function findTips():DisplayObject {
            var canvases:Array = search(stageRef, CANVAS_DEPTH, isCanvas, true);
            if (canvases.length == 0) {
                return null;
            }
            var found:Array = search(canvases[0] as DisplayObjectContainer, TIPS_DEPTH, isTips, false);
            for (var i:int = 0; i < found.length; i++) {
                if (found[i] != stale) {
                    return found[i] as DisplayObject;
                }
            }
            return null;
        }

        // one attempt per arming: the marker back to 0 (the play screen writes it again at its next visit)
        private function done(what:String):void {
            armed = false;
            tips = null;
            entry = null;
            stale = null;
            marker.x = 0;
            log(what);
        }

        // the entry's title as the game wrote it (debug lines only)
        private static function labelOf(e:DisplayObject):String {
            try {
                return String(Object(e)["mcSelectButton"]["textField"]["text"]);
            } catch (err:Error) {
            }
            return "?";
        }

        // armed: the tips' movie, its first entry, and OPEN_AFTER_MS later the one call
        private function look(now:int):void {
            if (tips != null && tips.stage == null) {
                tips = null;   // that match's movie is gone (no entry came): the next one's
                entry = null;
            }
            walkNodes = 0;
            if (tips == null) {
                tips = findTips() as DisplayObjectContainer;
                if (tips == null) {
                    return;
                }
            }
            var entries:Array = search(tips, ENTRY_DEPTH, isEntry, false);
            if (entry == null) {
                if (entries.length == 0) {
                    return;
                }
                if (entries.length > 1) {
                    done("no open: " + entries.length + " entries at the first sight");
                    return;
                }
                entry = entries[0] as DisplayObject;
                entrySince = now;
                return;
            }
            if (now - entrySince < OPEN_AFTER_MS) {
                return;
            }
            var e:DisplayObject = entry;
            var title:String = labelOf(e);
            var why:String = null;
            if (e.stage == null || entries.length != 1 || entries[0] != e) {
                why = "the stack changed (" + entries.length + " entries)";
            } else if (!e.visible || !tips.visible) {
                why = "the stack is hidden";
            } else if (Object(tips)["mcTipScreen"] == null || Object(tips)["mcTipScreen"].visible) {
                why = "a tip is open";
            } else if (Object(e)["mcSelectButton"] == null || Object(e)["mcSelectButton"].selected) {
                why = "the entry is selected";
            }
            if (why != null) {
                done("no open of '" + title + "': " + why);
                return;
            }
            done("open '" + title + "' " + (now - entrySince) + " ms after its entry");
            ExternalInterface.call(OPEN_CALL, e);
        }
    }
}
