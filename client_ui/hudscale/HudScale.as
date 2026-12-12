// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// The HUD scale: the Options menu's GAME tab has a "HUD Scale" choice (Auto, 80 %, 90 %, 100 %, 110 %, 125 %, 150 %);
// this class makes the match HUD that size. 100 % is the game's own HUD. A percentage multiplies what the game shows
// on this screen; Auto shows the HUD in the proportions it has at 1920 x 1080 on any larger screen (up to twice its
// size), and the game's own HUD at 1080 lines and fewer.
//
// What it scales: the bottom bars (the portrait, stats and items panel, the ability bar), the minimap, the team
// portraits, the score bar at the top with its right part, the target panel, the buffs, the cast bar, the alert line
// and the paused line, the chat, the skill book and skill pick, the surrender vote, the shop and the scoreboard. What
// it leaves as the game shows it: the health bars and names over the units, the ping wheel, the tooltips (they still
// open at the scaled button: the game places them from the button's place on the screen), the ESC menu, the Options
// dialog and the death recap.
//
// How: every part keeps the screen edge or corner the game anchors it to, and every distance to that edge grows with
// the part (a part flush with the bottom stays flush with it). The game lays most parts out by itself for a smaller
// "virtual" screen (W/c x H/c) whose parts see a size ratio of W/d x H/d; the class magnifies the three HUD canvases
// (hud, hud2, hud3) by c, and gives the parts outside them (the buffs, the cast bar, the skill pick) and the parts
// that lay themselves out for the real screen (the shaper panel, the score bar, the target panel, the surrender vote,
// the skill book, the alert line, the shop) a matrix of its own: the game's latest layout, rescaled about the part's
// anchor. A few caps keep parts apart where the plain magnification would make them collide (the score bar's two
// halves, the bottom row, the target panel and the score bar, the portraits above the bottom row, the chat beside the
// buffs), and the shop, the scoreboard and the skill book on the screen. The numbers are those of the project's layout
// model of the HUD (its tests run this class's plan against it).
// Auto: c = d = k, k = min(2, max(1, min(W/1920, H/1080))); a percentage p: c = p, d = 1.
//
// It only ever writes display objects' transform.matrix (a native property): it never calls a part's
// PositionOnScreen and never uses a component's scale or size setters (both make the game lay the part out again in
// every frame). It listens to each part's RENDER below the game's own layout (priority -100) and puts its matrix
// right after each layout of the game's; the chat's slide and the paused line (they move themselves) are checked at
// the end of each frame. Everything is undone when the HUD leaves the stage (the match's end), before the end screen
// lays itself out (a new view on a front-end canvas), and when the choice changes: the Options dialog closing in a
// match re-reads the choice (Options.GetGameSettings), so a change takes effect without a restart.
//
// The minimap's clicks (MINIMAPSCALE): the game takes minimap clicks (the camera jump and drag, right click to move,
// pings) in a screen rectangle the minimap reports to it (Minimap.PositionChanged, Minimap.SizeChanged), not in the
// picture; the minimap's own report misses the magnification, so the class reports the rectangle as drawn after each
// of the game's minimap layouts and once a second while it is applied.
//
// When (HUDSCALE6): from the HUD's first drawn frame. The hud canvas's ADDED of the shaper panel starts it, and the
// first application runs at the end of that frame (EXIT_FRAME, before the frame is drawn; the parts the game lays out
// later in that frame are put right by their RENDER listeners); a part added later under a handled canvas is taken on
// as it is added, a movie when its Loader completes; for 5 s after the start every part is also checked at the end of
// each frame. A walk once a second is the fallback. A front-end canvas's new child in the first 10 s is not the end.
//
// Where the choice comes from: the game's own config options OptionHudScaleBit0..2 (the setup adds them; the dialog's
// dropdown writes them), code = Bit0 | Bit1 << 1 | Bit2 << 2: 0 Auto, 1..6 = 80 .. 150 %, 7 Auto. A copy without the
// options reads Auto.
//
// Settings (Collection/dghudscale.json, lines "key<TAB>value" after the magic line; the setup's says "on 1"):
//   on     0 turns the class off (the game's own HUD)
//   debug  1: Assert lines "HS3 ..." (each one an assert in the game's log): the settings, each application with its
//          factors and caps, the parts' rectangles 2 s later (at the start: with the start's timeline, 2 s after the
//          application and the loading screen's end), the end, the undo, the front end 10 s after it
//   code   (tests) a choice code 0..6 in place of the stored one
//   k      (tests) Auto's factor in place of the screen's (c = d = k), e.g. 1.333 at 1080 lines
//
// No socket, no UI channel, no chat, nothing drawn of its own. Failure-isolated: every handler runs in a try; the first
// exception undoes everything and turns the class off.
//
// Build: re/scripts/build_picker.py build hudscale (the Apache Flex SDK's mxmlc).
package {
    import flash.display.DisplayObject;
    import flash.display.DisplayObjectContainer;
    import flash.display.Loader;
    import flash.display.MovieClip;
    import flash.display.Stage;
    import flash.events.Event;
    import flash.events.IOErrorEvent;
    import flash.events.MouseEvent;
    import flash.external.ExternalInterface;
    import flash.geom.Matrix;
    import flash.geom.Point;
    import flash.geom.Rectangle;
    import flash.net.URLLoader;
    import flash.net.URLRequest;
    import flash.utils.getDefinitionByName;
    import flash.utils.getQualifiedClassName;
    import flash.utils.getQualifiedSuperclassName;
    import flash.utils.getTimer;

    public class HudScale extends MovieClip {
        private static const MAGIC:String = "dawngate-hudscale";
        private static const SETTINGS:String = "Collection/dghudscale.json";
        private static const INJECTOR:String = "com.gravity.framework.core.inject.GInjector";
        private static const STAGE_CONTROLLER:String = "com.gravity.framework.core.IStageController";
        private static const RES_NAMES:Array = ["res1920x1080", "res1366x768", "res1024x768", "res1680x1050", "res1280x1024"];
        // the canvases the class magnifies; hud4 (the ping wheel, which the game places at the cursor in screen pixels)
        // and gameplay (the health bars) stay as they are
        private static const CANVASES:Array = ["hud", "hud2", "hud3"];
        // a new view on one of these while a match HUD is scaled: the match's end screen (it centres itself on the
        // stage controller's current resolution): undo first
        private static const END_CANVASES:Array = ["main", "loading", "background", "old_container_canvas"];
        private static const PAUSE_LINE:String = "dgPauseLine";
        private static const START_MS:int = 5000;
        private static const WALK_MS:int = 1000;          // the fallback walk for the HUD (the hud canvas's ADDED finds it)
        private static const CHOICE_WAIT_MS:int = 3000;   // no answer from Options.GetGameSettings yet: retry this long
        private static const START_CHECK_MS:int = 5000;   // after the start: every part checked at the end of each frame
        private static const END_GRACE_MS:int = 10000;    // a front-end canvas's new child this soon after the HUD: not the end
        private static const TIMELINE_MAX_MS:int = 30000; // (debug) the start's timeline is logged by then at the latest
        private static const RESCAN_MS:int = 5000;
        private static const CHECK_MS:int = 1000;
        private static const AFTER_CLOSE_MS:int = 2000;
        private static const POLL_FRAMES:int = 10;
        private static const REPORT_AFTER_MS:int = 2000;
        private static const FRONT_AFTER_MS:int = 10000;

        // model:begin (the tests compare these with the layout model's)
        // the choices by code (0 = Auto)
        public static const CHOICES:Array = [0, 0.8, 0.9, 1.0, 1.1, 1.25, 1.5, 0];
        private static const AUTO_MAX:Number = 2.0;
        private static const GAP:Number = 4.0;
        private static const SHAPER_VIS_W:Number = 397.0;
        private static const ABILITY_VIS_HALF:Number = 244.0;
        private static const SCORE_HALF:Number = 292.0;
        private static const SCORE_RIGHT:Number = 412.0;
        private static const SCORE_VIS_BOTTOM:Number = 80.0;
        private static const TARGET_W:Number = 540.0;
        private static const TARGET_GUTTER:Number = 2.0;
        private static const TEAM_TOP:Number = 82.0;
        private static const TEAM_TOP_S:Number = 108.0;
        private static const TEAM_BOTTOM:Number = 460.0;
        private static const ENEMY_BOTTOM:Number = 376.0;
        private static const SHAPER_TOP:Number = 161.0;
        private static const MINIMAP_VIS_TOP:Number = 320.0;
        private static const MINIMAP_GUTTER:Number = 3.0;
        private static const BOARD_L:Number = 450.0;
        private static const BOARD_R:Number = 539.0;
        private static const BOARD_T:Number = 290.0;
        private static const BOARD_B:Number = 271.0;
        private static const SHOP_L:Number = 514.0;
        private static const SHOP_R:Number = 513.0;
        private static const SHOP_T:Number = 384.0;
        private static const SHOP_B:Number = 428.0;
        private static const SPELLBOOK_UP:Number = 464.0;
        private static const SPELLBOOK_M:Number = 194.0;
        private static const PAUSE_TOP:Number = 0.085;
        // the minimap's picture: Minimap.RENDER_WIDTH / RENDER_HEIGHT, the size the game's Minimap.draw reports
        private static const MINIMAP_RENDER:Number = 260.0;
        // the parts: "PART:<class>:<kind>:<ax>:<ay>:<gx>:<gy>"
        //   kind D: the game lays it out for the virtual screen (on a magnified canvas: magnified with it; elsewhere
        //           its matrix times c); P: the game lays it out for the real screen, the class rescales it about its
        //           anchor (ax W, ay H) by T = its final size / the game's, the game's gutter g by c F; K: kept as the
        //           game shows it (counter-scaled on a magnified canvas); C: the chat, times c about the bottom left
        private static const PARTS:Array = [
            "PART:AbilityPanel:D:0.5:1:0:0", "PART:ShaperPanel:P:0:1:0:0", "PART:Minimap:D:1:1:0:0",
            "PART:TeamPanel:D:0:0:0:0", "PART:EnemyTeamPanel:D:1:0:0:0", "PART:TargetPanel:P:0:0:2:0",
            "PART:ScorePanel:P:0.5:0:0:0", "PART:HUDMessages:P:0.5:0.18:0:0", "PART:Buffs:D:0.5:1:0:0",
            "PART:TargetBuffs:D:0:0:0:0", "PART:ChannelBar:D:0.5:1:0:0", "PART:GameChatWindow:C:0:1:0:0",
            "PART:Surrender:P:1:1:-3:-3", "PART:SpellBook:P:0.5:1:0:0", "PART:ItemShopUI:P:0.5:0.5:0:0",
            "PART:Scoreboard:D:0.5:0.5:0:0", "PART:DeathRecap:K:0.5:0.5:0:0", "PART:SpellSelect:D:0:0:0:0",
            "PART:LevelUp:D:0.5:0:0:0", "PART:MouseInputCapture:K:0:0:0:0", "PART:PurchaseFlowUI:K:0:0:0:0"];
        // model:end

        // settings
        private var settingsRead:Boolean = false;
        private var on:Boolean = true;
        private var debug:Boolean = false;
        private var forceCode:int = -1;
        private var forceK:Number = 0;

        private var t0:int;
        private var off:Boolean = false;
        private var sc:Object = null;
        private var stageRef:Stage = null;
        private var container:DisplayObjectContainer = null;
        private var hudCanvas:DisplayObjectContainer = null;   // the canvas whose ADDED brings the shaper panel
        private var lastWalk:int = 0;
        private var frameNo:int = 0;
        private var table:Object = null;   // class name -> {kind, ax, ay, gx, gy}

        // the match HUD
        private var panel:DisplayObject = null;
        private var tFound:int = 0;
        private var finds:int = 0;
        private var started:Boolean = false;   // the first application happened (or was nothing to do)
        private var ended:Boolean = false;     // the end screen came: nothing more until the next HUD
        private var applied:Boolean = false;   // the canvases, globals and matrices are ours
        private var code:int = 0;
        private var c:Number = 1;
        private var d:Number = 1;
        private var W:Number = 0;
        private var H:Number = 0;
        private var swap:Boolean = false;
        private var F:Object = null;           // part -> cap factor
        private var parts:Array = [];          // {o, name, kind, mag, ax, ay, gx, gy, eaM, mine, listening, eaRight}
        private var canvases:Array = [];
        private var endCanvases:Array = [];
        private var origCanvas:Array = [];
        private var origRes:Array = [];
        private var pause:Object = null;      // {o, parent, mine, theirs}
        private var chat:Object = null;        // the chat window's record (in parts too)
        private var lastRescan:int = 0;
        private var lastCheck:int = 0;
        private var checkUntil:int = 0;
        private var frames:int = 0;
        private var shownBefore:Boolean = false;
        private var resized:Boolean = false;
        private var applies:int = 0;
        private var reportAt:int = 0;
        private var reportReason:String = "";
        private var scanCanvases:Array = [];   // the canvases whose ADDED brings a part that comes later
        private var scanPending:Boolean = false;
        private var loaders:Array = [];        // the movies still loading (their COMPLETE brings a part)
        private var choiceWaits:int = 0;
        // MINIMAPSCALE: the minimap's rectangle the game takes clicks in (it hit-tests the cursor itself)
        private var mm:Object = null;           // the minimap's record while the class tells the game its rectangle
        private var mmSends:int = 0;
        private var mmLast:String = "";

        // (debug) the start's timeline: what came when, in ms and frames after the shaper panel was added
        private var tl:Array = null;
        private var tlSeen:Object = null;
        private var fFound:int = 0;
        private var tApply:int = -1;
        private var lsObj:DisplayObject = null;   // the match's loading screen
        private var lsM:Matrix = null;
        private var lsGoneAt:int = -1;
        private var lsLeftAt:int = -1;            // (any time) the loading screen was last taken off its canvas
        private var lsLeftF:int = 0;
        private var hudVis:int = -1;
        private var layTag:String = "";           // which check saw the game's layout: r RENDER, x frame's end, e start

        // counts and cost (for the debug lines)
        private var eaLayouts:int = 0;
        private var lateFixes:int = 0;
        private var exitFixes:int = 0;
        private var pauseFixes:int = 0;
        private var costSum:Number = 0;
        private var costN:int = 0;
        private var costMax:int = 0;
        private var applyMs:int = 0;
        private var goneAt:int = 0;
        private var frontPending:Boolean = false;
        private var hits:Array = [];

        public function HudScale() {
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
            if (lines.length < 2 || lines[0] != MAGIC + "\t1") {
                return;   // not our file: the defaults (on)
            }
            for (var i:int = 1; i < lines.length; i++) {
                var kv:Array = String(lines[i]).split("\t");
                if (kv.length != 2) {
                    continue;
                }
                var k:String = kv[0];
                var v:String = kv[1];
                if (k == "on") {
                    on = v != "0";
                } else if (k == "debug") {
                    debug = v == "1";
                } else if (k == "code") {
                    var n:Number = Number(v);
                    forceCode = n >= 0 && n <= 7 ? int(n) : -1;
                } else if (k == "k") {
                    var kk:Number = Number(v);
                    forceK = kk >= 0.5 && kk <= AUTO_MAX ? kk : 0;
                }
            }
            if (debug) {
                log("settings on " + (on ? 1 : 0) + " code " + forceCode + " k " + forceK);
            }
        }

        // ---- the plan: the layout model's numbers ----
        // plan:begin (the tests run this block as JavaScript against the layout model)
        public static function clampN(v:Number, lo:Number, hi:Number):Number {
            return Math.max(lo, Math.min(hi, v));
        }

        public static function ratioOf(w:Number, h:Number):Number {
            return Math.min(w / 1920, h / 1080);
        }

        // [c, d] for a screen and a choice code (forcedK > 0: Auto's factor given)
        public static function factorsOf(w:Number, h:Number, choice:int, forcedK:Number):Array {
            var p:Number = choice >= 1 && choice <= 6 ? CHOICES[choice] : 0;
            if (p > 0) {
                return [p, 1];
            }
            var k:Number = forcedK > 0 ? forcedK : clampN(ratioOf(w, h), 1, AUTO_MAX);
            return [k, k];
        }

        // the game's own size scale of a part whose formula reads a screen of wr x hr (each part's own formula)
        public static function sOf(name:String, wr:Number, hr:Number):Number {
            var r:Number = ratioOf(wr, hr);
            if (name == "ShaperPanel") {
                return Math.min(r, 1);
            }
            if (name == "AbilityPanel") {
                return clampN(r, 0.1, 1);
            }
            if (name == "Minimap") {
                return clampN(r, 0.5, 1.2);
            }
            if (name == "TeamPanel" || name == "EnemyTeamPanel") {
                return clampN(r, 0.75, 1.2);
            }
            if (name == "TargetPanel") {
                return Math.min(r, 0.8);
            }
            if (name == "ScorePanel" || name == "Surrender") {
                return r;
            }
            if (name == "HUDMessages") {
                return clampN(hr > wr ? wr / 1366 : hr / 768, 0.75, 1.2);
            }
            if (name == "ItemShopUI") {
                return hr <= 784 ? 0.95 : 1;
            }
            if (name == "ChannelBar") {
                return clampN(Math.max(wr / 1366, hr / 768), 0.66, 2);
            }
            return 1;
        }

        // each part's cap factor (1: none) for a screen of w x h at the factors c, d; corners swapped or not
        public static function plan(w:Number, h:Number, c:Number, d:Number, swap:Boolean):Object {
            var wr:Number = w / d;
            var hr:Number = h / d;
            var rr:Number = ratioOf(wr, hr);
            var out:Object = {};
            var names:Array = ["AbilityPanel", "ShaperPanel", "Minimap", "TeamPanel", "EnemyTeamPanel", "TargetPanel",
                "ScorePanel", "HUDMessages", "Buffs", "TargetBuffs", "ChannelBar", "GameChatWindow", "Surrender",
                "SpellBook", "ItemShopUI", "Scoreboard"];
            for (var i:int = 0; i < names.length; i++) {
                out[names[i]] = 1;
            }
            if (c <= 1) {
                return out;   // 100 %, Auto at 1080 lines and below, 80 % and 90 %: no cap
            }
            var cap:Function = function (name:String, limit:Number, shrinkFree:Boolean):void {
                var want:Number = c * sOf(name, wr, hr);
                var floor:Number = shrinkFree ? 0 : Math.min(1, sOf(name, w, h) / want);
                var f:Number = clampN(limit, floor, 1);
                if (f < out[name] - 1e-9) {
                    out[name] = f;
                }
            };
            // the score bar: its main part and its right part apart
            var sSc:Number = c * sOf("ScorePanel", wr, hr);
            cap("ScorePanel", (w / (2 * (SCORE_HALF + SCORE_RIGHT))) / sSc, false);
            sSc = sSc * out["ScorePanel"];
            var scoreLeft:Number = w / 2 - SCORE_HALF * sSc;
            var scoreBottom:Number = SCORE_VIS_BOTTOM * sSc;
            // the bottom row: one factor for the shaper panel and the ability bar
            var sRow:Number = c * sOf("ShaperPanel", wr, hr);
            var row:Number = ((w / 2 - GAP) / (SHAPER_VIS_W + ABILITY_VIS_HALF)) / sRow;
            cap("ShaperPanel", row, false);
            cap("AbilityPanel", row, false);
            var fRow:Number = Math.min(out["ShaperPanel"], out["AbilityPanel"]);
            out["ShaperPanel"] = fRow;
            out["AbilityPanel"] = fRow;
            var sSh:Number = sRow * fRow;
            var sMm:Number = c * sOf("Minimap", wr, hr);
            var shaperTop:Number = h - SHAPER_TOP * sSh;
            var minimapTop:Number = h - MINIMAP_GUTTER * c - MINIMAP_VIS_TOP * sMm;
            // the target panel left of the score bar
            var sT:Number = sOf("TargetPanel", wr, hr);
            cap("TargetPanel", (scoreLeft - GAP) / (c * (TARGET_GUTTER + TARGET_W * sT)), false);
            // the allies' portraits above the shaper panel (the minimap when swapped), shrunk about their top
            var sTm:Number = sOf("TeamPanel", wr, hr);
            var teamTop:Number = c * (TEAM_TOP + TEAM_TOP_S * sTm);
            var teamH:Number = c * (TEAM_BOTTOM - TEAM_TOP_S) * sTm;
            cap("TeamPanel", ((swap ? minimapTop : shaperTop) - GAP - teamTop) / teamH, true);
            // the enemies' portraits above the minimap (the shaper panel when swapped), shrunk about their top
            var sEn:Number = sOf("EnemyTeamPanel", wr, hr);
            var enemyTop:Number = c * 85 * sEn;
            var enemyH:Number = c * (ENEMY_BOTTOM - 85) * sEn;
            cap("EnemyTeamPanel", ((swap ? shaperTop : minimapTop) - GAP - enemyTop) / enemyH, true);
            // the chat (607 px from x = -76) left of the buffs and the cast bar
            var sb:Number = clampN(rr, 0.5, 1.5);
            var buffsLeft:Number = w / 2 - 116.5 * sb * c;
            var sCb:Number = sOf("ChannelBar", wr, hr);
            var castLeft:Number = w / 2 - (93.15 - 5.7) * sCb * c;
            cap("GameChatWindow", (Math.min(buffsLeft, castLeft) - GAP) / (531 * c), true);
            // the alert line between the portraits
            var sAl:Number = sOf("HUDMessages", wr, hr);
            var teamRight:Number = 68 * sTm * c * out["TeamPanel"];
            var enemyW:Number = 64 * sEn * c * out["EnemyTeamPanel"];
            cap("HUDMessages", (w / 2 - Math.max(teamRight, enemyW) - GAP) / (355.8 * sAl * c), false);
            // the target's buffs left of the score bar where they reach down beside it
            var tbTop:Number = c * (110 * rr - 27);
            if (tbTop < scoreBottom + GAP) {
                cap("TargetBuffs", (scoreLeft - GAP) / (241 * c), false);
            }
            // the cast bar under the score bar
            cap("ChannelBar", (h - scoreBottom - GAP) / (350 * sCb * c), false);
            // the shop, the scoreboard, the skill book: on the screen
            cap("ItemShopUI", Math.min(w / (2 * SHOP_L), w / (2 * SHOP_R), h / (2 * SHOP_T), h / (2 * SHOP_B)) /
                (c * sOf("ItemShopUI", wr, hr)), false);
            cap("Scoreboard", Math.min(w / (2 * BOARD_L), w / (2 * BOARD_R), h / (2 * BOARD_T), h / (2 * BOARD_B)) / c,
                false);
            var up:Number = c * (SPELLBOOK_M * Math.min(rr, 0.75) + SPELLBOOK_UP);
            cap("SpellBook", up > h ? h / up : 1, false);
            return out;
        }
        // plan:end

        // ---- the frame ----

        private function secs():String {
            return ((getTimer() - t0) / 1000).toFixed(1);
        }

        private function log(msg:String):void {
            try {
                ExternalInterface.call("Assert", "HS3 " + secs() + " " + msg);
            } catch (err:Error) {
            }
        }

        private function fail(where:String, err:Error):void {
            if (off) {
                return;
            }
            off = true;
            try {
                removeEventListener(Event.ENTER_FRAME, onFrame);
                removeEventListener(Event.EXIT_FRAME, onExit);
            } catch (e1:Error) {
            }
            var u:String = "";
            try {
                u = undo();
            } catch (e2:Error) {
                u = "undo failed " + e2.errorID;
            }
            if (debug) {
                log("off at " + where + ": " + (err != null ? err.errorID + " " + err.message : "?") + " | " + u);
            }
        }

        private function onFrame(e:Event):void {
            if (off) {
                return;
            }
            var t1:int = getTimer();
            frameNo++;
            try {
                frame(t1);
            } catch (err:Error) {
                fail("frame", err);
                return;
            }
            if (applied) {
                var cost:int = getTimer() - t1;
                costSum += cost;
                costN++;
                if (cost > costMax) {
                    costMax = cost;
                }
            }
        }

        private function frame(now:int):void {
            if (now - t0 < START_MS || !settingsRead) {
                return;
            }
            if (!on) {
                removeEventListener(Event.ENTER_FRAME, onFrame);
                return;
            }
            if (stageRef == null) {
                if (now - lastWalk < WALK_MS) {
                    return;
                }
                lastWalk = now;
                var inj:Object = getDefinitionByName(INJECTOR);
                sc = inj.getInstance(getDefinitionByName(STAGE_CONTROLLER) as Class);
                if (sc == null || sc.stage == null) {
                    return;
                }
                stageRef = sc.stage as Stage;
                table = {};
                for each (var line:String in PARTS) {
                    var f:Array = line.split(":");
                    table[f[1]] = {kind: f[2], ax: Number(f[3]), ay: Number(f[4]), gx: Number(f[5]), gy: Number(f[6])};
                }
            }
            if (frontPending && now - goneAt >= FRONT_AFTER_MS) {
                frontPending = false;
                if (debug) {
                    log("front " + frontCheck());
                }
            }
            if (panel == null) {
                if (now - lastWalk >= WALK_MS) {
                    lastWalk = now;
                    findPanel(now);
                }
                return;
            }
            if (panel.stage == null) {
                gone("the HUD left");
                return;
            }
            if (tl != null) {
                watchStart(now);
            }
            if (ended) {
                return;
            }
            frames++;
            if (!started) {
                start(now, "enter");
                return;
            }
            if (scanPending) {
                rescan();
            }
            // the Options dialog: a choice saved in a match counts when it closes
            if (frames % POLL_FRAMES == 0) {
                var shown:Boolean = optionsShown();
                if (shownBefore && !shown) {
                    checkUntil = now + AFTER_CLOSE_MS;
                    var nc:int = readCode();
                    if (nc >= 0 && nc != code) {
                        reapply(nc, "options closed", now);
                        shownBefore = shown;
                        return;
                    }
                    rescan();
                }
                shownBefore = shown;
            }
            if (resized) {
                resized = false;
                if (stageRef.stageWidth != W || stageRef.stageHeight != H) {
                    reapply(code, "resized", now);
                    return;
                }
            }
            if (!applied) {
                return;
            }
            if (now - lastRescan >= RESCAN_MS) {
                lastRescan = now;
                rescan();
            }
            if (now - lastCheck >= CHECK_MS || now < checkUntil) {
                lastCheck = now;
                layTag = "e";
                checkAll(true);
                tellMinimap();
            }
            if (reportAt > 0 && now >= reportAt) {
                reportAt = 0;
                if (debug) {
                    log("layout #" + applies + " (" + reportReason + ") " + rects());
                }
            }
        }

        // the first application: in the frame the shaper panel came (at its end, before the frame is drawn), as soon
        // as the choice can be read
        private function start(now:int, where:String):void {
            var nc:int = readCode();
            if (nc < 0 && now - tFound < CHOICE_WAIT_MS) {
                choiceWaits++;
                return;
            }
            started = true;
            shownBefore = optionsShown();
            tApply = now;
            if (lsObj != null) {
                lsM = lsObj.transform.matrix;
            }
            note("apply(" + where + (choiceWaits > 0 ? ", waited " + choiceWaits : "") + ")", now);
            apply(nc < 0 ? 0 : nc, "start", now);
            checkUntil = now + START_CHECK_MS;
            if (tl != null && reportAt > 0) {
                reportAt = -1;   // the layout line waits for the timeline (watchStart)
            }
        }

        // the stored choice's code, or -1 while the game can't answer yet
        private function readCode():int {
            if (forceCode >= 0) {
                return forceCode;
            }
            try {
                var s:Object = ExternalInterface.call("Options.GetGameSettings", false);
                if (s == null) {
                    return -1;
                }
                return (s.OptionHudScaleBit0 ? 1 : 0) | (s.OptionHudScaleBit1 ? 2 : 0) | (s.OptionHudScaleBit2 ? 4 : 0);
            } catch (err:Error) {
            }
            return -1;
        }

        private function optionsShown():Boolean {
            try {
                return ExternalInterface.call("Options.IsShown") == true;
            } catch (err:Error) {
            }
            return false;
        }

        // ---- finding the HUD and its parts ----

        // the container and its hud canvas (listened to: the shaper panel's ADDED starts the scale in that frame), then
        // a walk of the hud canvas as the fallback (once a second, while no HUD is known)
        private function findPanel(now:int):void {
            container = null;
            for (var i:int = 0; i < stageRef.numChildren; i++) {
                var ch:DisplayObject = stageRef.getChildAt(i);
                if (short(getQualifiedClassName(ch)) == "UIContainer" && ch is DisplayObjectContainer) {
                    container = ch as DisplayObjectContainer;
                }
            }
            if (container == null) {
                return;
            }
            var hud:DisplayObjectContainer = container.getChildByName("hud") as DisplayObjectContainer;
            if (hud == null) {
                return;
            }
            if (hud != hudCanvas) {
                if (hudCanvas != null) {
                    hudCanvas.removeEventListener(Event.ADDED, onHudAdded);
                }
                hudCanvas = hud;
                hud.addEventListener(Event.ADDED, onHudAdded, false, 0, false);
                if (debug) {
                    // (debug) when the loading screen leaves, if before the HUD came (the timeline's "loading left")
                    var gp:DisplayObject = container.getChildByName("gameplay");
                    if (gp != null) {
                        gp.addEventListener(Event.REMOVED, onLsRemoved, false, 0, false);
                    }
                }
            }
            var f:DisplayObject = findIn(hud, "ShaperPanel", 4);
            if (f != null) {
                found(f, now, "walk");
            }
        }

        // a child added anywhere under the hud canvas (it bubbles): only the shaper panel, the canvas's own child, counts
        private function onHudAdded(e:Event):void {
            if (off || !on || table == null) {
                return;
            }
            try {
                var t:DisplayObject = e.target as DisplayObject;
                if (t == null || t.parent != hudCanvas || t == panel || partName(t) != "ShaperPanel") {
                    return;
                }
                var now:int = getTimer();
                if (panel != null) {
                    if (panel.stage != null) {
                        return;   // a second panel beside the known one: keep the known one
                    }
                    gone("the HUD left");
                }
                found(t, now, "added");
                // applied at the end of this frame (before it's drawn), when the game has built the rest of the HUD
                addEventListener(Event.EXIT_FRAME, onExit, false, 0, false);
            } catch (err:Error) {
                fail("added", err);
            }
        }

        private function found(f:DisplayObject, now:int, how:String):void {
            panel = f;
            finds++;
            tFound = now;
            started = false;
            ended = false;
            applied = false;
            code = 0;
            c = 1;
            d = 1;
            parts = [];
            choiceWaits = 0;
            scanPending = false;
            eaLayouts = lateFixes = exitFixes = pauseFixes = 0;
            costSum = 0;
            costN = 0;
            costMax = 0;
            hits = [];
            tl = null;
            if (debug) {
                stageRef.addEventListener(MouseEvent.MOUSE_DOWN, onDown, true, 1000, false);
                openTimeline(f, now, how);
            }
        }

        private function findIn(o:DisplayObjectContainer, name:String, depth:int):DisplayObject {
            for (var i:int = 0; i < o.numChildren; i++) {
                var ch:DisplayObject = o.getChildAt(i);
                if (partName(ch) == name) {
                    return ch;
                }
                if (depth > 1 && ch is DisplayObjectContainer && !(ch is Loader)) {
                    var r:DisplayObject = findIn(ch as DisplayObjectContainer, name, depth - 1);
                    if (r != null) {
                        return r;
                    }
                }
            }
            return null;
        }

        private static function short(q:String):String {
            if (q == null) {
                return "";
            }
            var i:int = q.lastIndexOf("::");
            if (i >= 0) {
                q = q.substr(i + 2);
            }
            i = q.lastIndexOf(".");
            return i >= 0 ? q.substr(i + 1) : q;
        }

        private function partName(o:DisplayObject):String {
            var n:String = short(getQualifiedClassName(o));
            if (table[n] != undefined) {
                return n;
            }
            var s:String = short(getQualifiedSuperclassName(o));
            return table[s] != undefined ? s : "";
        }

        // the canvases and the parts on them (a part seen before keeps its record)
        private function mapParts():void {
            var keep:Array = parts;
            parts = [];
            canvases = [];
            endCanvases = [];
            scanCanvases = [];
            chat = null;
            for (var i:int = 0; i < container.numChildren; i++) {
                var cv:DisplayObject = container.getChildAt(i);
                if (!(cv is DisplayObjectContainer)) {
                    continue;
                }
                if (END_CANVASES.indexOf(cv.name) >= 0) {
                    endCanvases.push(cv);
                    continue;
                }
                var mag:Boolean = CANVASES.indexOf(cv.name) >= 0;
                if (mag) {
                    canvases.push(cv);
                }
                if (mag || cv.name == "gameplay" || cv.name == "hud4" || cv.name == "chat") {
                    scanCanvases.push(cv);
                    collect(cv as DisplayObjectContainer, mag, 5, keep);
                }
            }
            for each (var r:Object in keep) {
                if (parts.indexOf(r) < 0) {
                    detach(r);
                }
            }
        }

        private function collect(o:DisplayObjectContainer, mag:Boolean, depth:int, keep:Array):void {
            for (var i:int = 0; i < o.numChildren; i++) {
                var ch:DisplayObject = o.getChildAt(i);
                var obj:DisplayObject = ch;
                if (ch is Loader) {
                    try {
                        obj = Loader(ch).content;
                    } catch (e:Error) {
                        obj = null;
                    }
                    if (obj == null) {
                        // a movie still loading: its part comes with its COMPLETE (after the game's own handler
                        // has laid it out)
                        if (loaders.indexOf(ch) < 0) {
                            loaders.push(ch);
                            Loader(ch).contentLoaderInfo.addEventListener(Event.COMPLETE, onLoaded, false, 0, false);
                        }
                        continue;
                    }
                }
                var n:String = partName(obj);
                if (n != "") {
                    var p:Object = null;
                    for each (var q:Object in keep) {
                        if (q.o == obj) {
                            p = q;
                            break;
                        }
                    }
                    if (p == null) {
                        p = record(obj, n);
                    }
                    p.mag = mag;
                    parts.push(p);
                    if (n == "GameChatWindow") {
                        chat = p;
                    }
                    if (n == "HUDMessages" && obj is DisplayObjectContainer) {
                        var pl:DisplayObject = DisplayObjectContainer(obj).getChildByName(PAUSE_LINE);
                        if (pl != null && (pause == null || pause.o != pl)) {
                            pause = {o: pl, mine: null, theirs: null};
                        }
                    }
                    continue;
                }
                if (depth > 1 && obj is DisplayObjectContainer) {
                    collect(obj as DisplayObjectContainer, mag, depth - 1, keep);
                }
            }
        }

        private function record(obj:DisplayObject, n:String):Object {
            var t:Object = table[n];
            return {o: obj, name: n, kind: t.kind, ax: t.ax, ay: t.ay, gx: t.gx, gy: t.gy, eaM: null, mine: null,
                listening: false, taken: false, eaRight: NaN, mag: false};
        }

        // a child added under a handled canvas while applied (it bubbles): a part is taken on at once (before the game
        // lays it out: its RENDER listener puts it right in the frame it's drawn first); a movie's Loader or its content
        // makes the next frame's end look again (rescan)
        private function onPartAdded(e:Event):void {
            if (off || !applied) {
                return;
            }
            try {
                var t:DisplayObject = e.target as DisplayObject;
                if (t == null) {
                    return;
                }
                if (t is Loader || t.parent is Loader) {
                    scanPending = true;
                    return;
                }
                var n:String = partName(t);
                if (n == "") {
                    return;
                }
                for each (var q:Object in parts) {
                    if (q.o == t) {
                        return;   // known (taken off the stage and back)
                    }
                }
                if (n == "HUDMessages" || n == "GameChatWindow") {
                    scanPending = true;   // the paused line inside it, the chat's record: the rescan sets them
                    return;
                }
                var cv:DisplayObject = t;
                while (cv != null && cv.parent != container) {
                    cv = cv.parent;
                }
                if (cv == null) {
                    return;
                }
                var p:Object = record(t, n);
                p.mag = CANVASES.indexOf(cv.name) >= 0;
                parts.push(p);
                takeOn(p);
                if (tl != null) {
                    note("add " + n, getTimer());
                }
            } catch (err:Error) {
                fail("part added", err);
            }
        }

        // a movie finished loading; the game's own COMPLETE handler (registered before ours) has laid it out
        private function onLoaded(e:Event):void {
            try {
                e.currentTarget.removeEventListener(Event.COMPLETE, onLoaded);
                if (off || !applied) {
                    return;
                }
                rescan();
                if (tl != null) {
                    note("loaded", getTimer());
                }
            } catch (err:Error) {
                fail("loaded", err);
            }
        }

        // ---- applying and undoing ----

        // the handled canvases' ADDED (a part that comes later); adding the same listener again does nothing
        private function listenParts():void {
            for each (var cv:DisplayObject in scanCanvases) {
                cv.addEventListener(Event.ADDED, onPartAdded, false, 0, false);
            }
        }

        private function reapply(nc:int, reason:String, now:int):void {
            undo();
            apply(nc, reason, now);
        }

        private function apply(nc:int, reason:String, now:int):void {
            var a0:int = getTimer();
            code = nc;
            W = stageRef.stageWidth;
            H = stageRef.stageHeight;
            var f:Array = factorsOf(W, H, code, forceK);
            c = f[0];
            d = f[1];
            stageRef.addEventListener(Event.RESIZE, onResize, false, -100, false);
            mapParts();
            // the corners: the shaper panel, laid out by the game for the real screen, on the right half
            swap = false;
            for each (var sp:Object in parts) {
                if (sp.name == "ShaperPanel") {
                    swap = sp.o.transform.matrix.tx > W / 2;
                }
            }
            applies++;
            if (Math.abs(c - 1) < 1e-6 && Math.abs(d - 1) < 1e-6) {
                F = null;
                applyMs = getTimer() - a0;
                if (debug) {
                    log("apply #" + applies + " (" + reason + ") " + W + "x" + H + " code " + code + ": the game's own HUD");
                }
                return;   // the game's own HUD: nothing to do
            }
            F = plan(W, H, c, d, swap);
            // the globals: the saved descriptors times d (Auto), the current resolution W/c x H/c
            origRes = [];
            for (var i:int = 0; i < RES_NAMES.length; i++) {
                var srd:Object = sc.getSavedResolution(RES_NAMES[i]);
                origRes.push(srd != null && srd != sc.currentStageResolution ? [RES_NAMES[i], srd.resX, srd.resY] : null);
            }
            applyGlobals();
            origCanvas = [];
            for each (var cv:DisplayObject in canvases) {
                origCanvas.push({o: cv, sx: cv.scaleX, sy: cv.scaleY});
                cv.scaleX = c;
                cv.scaleY = c;
            }
            for each (var ec:DisplayObject in endCanvases) {
                ec.addEventListener(Event.ADDED, onEndAdded, false, 0, false);
            }
            listenParts();
            addEventListener(Event.EXIT_FRAME, onExit, false, 0, false);
            applied = true;
            for each (var p:Object in parts) {
                takeOn(p);
            }
            placePause();
            applyMs = getTimer() - a0;
            lastRescan = lastCheck = now;
            reportAt = now + REPORT_AFTER_MS;
            reportReason = reason;
            if (debug) {
                log("apply #" + applies + " (" + reason + ") " + W + "x" + H + " code " + code + " c " + c.toFixed(3) +
                    " d " + d.toFixed(3) + (swap ? " swapped" : "") + " in " + applyMs + " ms; caps " + caps());
            }
        }

        // a part the class handles from now on: listen to the game's layouts, take its matrix, put it right
        private function takeOn(p:Object):void {
            p.taken = true;
            if (p.name == "Minimap") {
                watchMinimap(p);
            }
            if (p.kind == "D" && p.mag && !(F[p.name] < 1)) {
                // magnified with its canvas, laid out by the game for the virtual screen (no cap): invalidate once
                invalidatePart(p);
                return;
            }
            attach(p);
            p.eaM = p.o.transform.matrix.clone();
            if (p.name == "ScorePanel") {
                p.eaRight = rightSide(p);
            }
            if (p.kind == "D") {
                invalidatePart(p);   // the game lays it out again for the virtual screen; onRender places it
            }
            place(p);
        }

        // MINIMAPSCALE. The game hit-tests minimap clicks itself: Minimap.draw tells it the map's screen rectangle
        // (Minimap.PositionChanged: mcMinimap's origin through localToGlobal, Minimap.SizeChanged: 260 x the part's own
        // scale), and the minimap renderer maps the real cursor inside that rectangle to the world (camera jump and
        // drag, right click to move, pings, icon hover); Minimap.OnMouseDown/Up/Move are no-ops. The position takes
        // our magnification with it, the size doesn't: so after each of the game's layouts (its RENDER, below the
        // game's draw) and once a second the class tells the game the rectangle as it is drawn, 260 x the part's
        // scale on the screen. Undone: the game's next draw (undo invalidates it) tells it its own again.
        private function watchMinimap(p:Object):void {
            if (mm == p) {
                return;
            }
            unwatchMinimap();
            mm = p;
            p.o.addEventListener(Event.RENDER, onMinimapRender, false, -101, false);
            tellMinimap();
        }

        private function unwatchMinimap():void {
            if (mm != null) {
                try {
                    mm.o.removeEventListener(Event.RENDER, onMinimapRender);
                } catch (e:Error) {
                }
            }
            mm = null;
        }

        private function onMinimapRender(e:Event):void {
            if (off || !applied) {
                return;
            }
            try {
                tellMinimap();
            } catch (err:Error) {
                fail("minimap", err);
            }
        }

        private function tellMinimap():void {
            if (mm == null || mm.o.stage == null) {
                return;
            }
            var map:DisplayObject = Object(mm.o).mcMinimap as DisplayObject;
            if (map == null || map.parent == null) {
                return;
            }
            var at:Point = map.localToGlobal(new Point());
            var s:Matrix = map.parent.transform.concatenatedMatrix;
            var w:Number = MINIMAP_RENDER * s.a;
            var h:Number = MINIMAP_RENDER * s.d;
            if (!(w > 0) || !(h > 0) || !isFinite(at.x) || !isFinite(at.y)) {
                return;
            }
            ExternalInterface.call("Minimap.PositionChanged", Number(at.x), Number(at.y));
            ExternalInterface.call("Minimap.SizeChanged", Number(w), Number(h));
            mmSends++;
            mmLast = at.x.toFixed(1) + "," + at.y.toFixed(1) + " " + w.toFixed(1) + "x" + h.toFixed(1);
        }

        private function invalidatePart(p:Object):void {
            try {
                Object(p.o).invalidate();
            } catch (e:Error) {
            }
        }

        private function rightSide(p:Object):Number {
            try {
                return Number(Object(p.o).mcRightSide.x);
            } catch (e:Error) {
            }
            return NaN;
        }

        private function applyGlobals():void {
            for (var i:int = 0; i < RES_NAMES.length; i++) {
                var o:Array = origRes[i];
                if (o != null && d != 1) {
                    sc.saveResolution(RES_NAMES[i], o[1] * d, o[2] * d, true);
                }
            }
            var cur:Object = sc.currentStageResolution;
            if (cur != null) {
                cur.update(W / c, H / c);
            }
        }

        private function globalsHold():Boolean {
            var cur:Object = sc.currentStageResolution;
            if (cur != null && (Math.abs(cur.resX - W / c) > 0.01 || Math.abs(cur.resY - H / c) > 0.01)) {
                return false;
            }
            var o:Array = origRes[0];
            if (o != null && d != 1) {
                var srd:Object = sc.getSavedResolution(RES_NAMES[0]);
                if (srd == null || Math.abs(srd.resX - o[1] * d) > 0.01) {
                    return false;
                }
            }
            return true;
        }

        private function attach(p:Object):void {
            if (!p.listening) {
                p.o.addEventListener(Event.RENDER, onRender, false, -100, false);
                p.listening = true;
            }
        }

        private function detach(p:Object):void {
            if (p.listening) {
                try {
                    p.o.removeEventListener(Event.RENDER, onRender);
                } catch (e:Error) {
                }
                p.listening = false;
            }
        }

        // the part's matrix from the game's latest layout (p.eaM), by kind; all in screen pixels, then into the
        // parent's coordinates
        private function place(p:Object):void {
            var o:DisplayObject = p.o;
            var par:DisplayObjectContainer = o.parent;
            if (par == null || p.eaM == null) {
                return;
            }
            var pm:Matrix = par.transform.concatenatedMatrix;
            var mag:Number = p.mag ? c : 1;
            var e:Matrix = p.eaM.clone();
            var v:Matrix;
            var fc:Number = F[p.name] != undefined ? Number(F[p.name]) : 1;
            if (p.kind == "P") {
                // the game's layout for the real screen: its parent without our magnification
                var p0:Matrix = pm.clone();
                p0.scale(1 / mag, 1 / mag);
                e.concat(p0);
                var ax:Number = p.ax;
                if (p.name == "ShaperPanel") {
                    ax = swap ? 1 : 0;
                }
                var sEa:Number = sOf(p.name, W, H);
                var T:Number = c * sOf(p.name, W / d, H / d) * fc / sEa;
                var G:Number = c * fc;
                var Ax:Number = ax * W + p.gx;
                var Ay:Number = p.ay * H + p.gy;
                v = new Matrix(e.a * T, e.b * T, e.c * T, e.d * T, Ax - p.gx + p.gx * G + (e.tx - Ax) * T,
                    Ay - p.gy + p.gy * G + (e.ty - Ay) * T);
            } else if (p.kind == "K") {
                var k0:Matrix = pm.clone();
                k0.scale(1 / mag, 1 / mag);
                e.concat(k0);
                v = e;
            } else if (p.kind == "C") {
                // the chat: the game's on-screen layout times c about the screen's bottom left, then its cap about
                // its own bottom left (it stands on the shaper panel)
                e.concat(pm);
                v = scaleAbout(e, 0, H, c);
                if (fc < 1) {
                    v = scaleAbout(v, 0, bottomOf(o, v), fc);
                }
            } else {
                // D: laid out for the virtual screen; on a canvas we don't magnify, as if we did
                e.concat(pm);
                v = p.mag ? e : scaleAbout(e, 0, 0, c);
                if (fc < 1) {
                    if (p.name == "TeamPanel") {
                        v = scaleAbout(v, 0, topOf(o, v), fc);
                    } else if (p.name == "EnemyTeamPanel") {
                        v = scaleAbout(v, W, topOf(o, v), fc);
                    } else {
                        v = scaleAbout(v, p.ax * W, p.ay * H, fc);
                    }
                }
            }
            var inv:Matrix = pm.clone();
            inv.invert();
            v.concat(inv);
            o.transform.matrix = v;
            p.mine = o.transform.matrix;
            if (p.name == "ScorePanel" && !isNaN(p.eaRight)) {
                // ScorePanel.PositionOnScreen: its right part at the screen's right edge, again for our scale and place
                var s:Matrix = o.transform.concatenatedMatrix;
                try {
                    Object(o).mcRightSide.x = (W - SCORE_RIGHT * s.a - s.tx) / s.a;
                } catch (e2:Error) {
                }
            }
        }

        private static function scaleAbout(m:Matrix, px:Number, py:Number, f:Number):Matrix {
            return new Matrix(m.a * f, m.b * f, m.c * f, m.d * f, px + (m.tx - px) * f, py + (m.ty - py) * f);
        }

        private static function topOf(o:DisplayObject, m:Matrix):Number {
            var b:Rectangle = o.getBounds(o);
            return m.ty + b.y * m.d;
        }

        private static function bottomOf(o:DisplayObject, m:Matrix):Number {
            var b:Rectangle = o.getBounds(o);
            return m.ty + (b.y + b.height) * m.d;
        }

        // the paused line (client_ui/pauseline, in the alert line's movie) places itself in screen terms at each
        // pause code; it follows the score bar's factor about the top edge, so it stays under the score bar
        private function placePause():void {
            if (pause == null || pause.o.parent == null || F == null) {
                return;
            }
            var fsc:Number = c * sOf("ScorePanel", W / d, H / d) * Number(F["ScorePanel"]) / sOf("ScorePanel", W, H);
            if (Math.abs(fsc - 1) < 1e-6) {
                return;
            }
            var o:DisplayObject = pause.o;
            if (pause.theirs == null) {
                pause.theirs = o.transform.matrix;
            }
            var u:Number = H / 1080 * fsc;
            var v:Matrix = new Matrix(u, 0, 0, u, W / 2, PAUSE_TOP * H * fsc);
            var inv:Matrix = o.parent.transform.concatenatedMatrix;
            inv.invert();
            v.concat(inv);
            o.transform.matrix = v;
            pause.mine = o.transform.matrix;
        }

        private static function same(a:Matrix, b:Matrix):Boolean {
            return b != null && Math.abs(a.a - b.a) < 0.0001 && Math.abs(a.d - b.d) < 0.0001 &&
                Math.abs(a.tx - b.tx) < 0.01 && Math.abs(a.ty - b.ty) < 0.01;
        }

        // the game laid the part out again: take its new values (per component: some layouts set only x and y, the
        // chat's slide only y) and put the part right
        private function retake(p:Object, late:Boolean):void {
            var now:Matrix = p.o.transform.matrix;
            var m:Matrix = p.eaM != null ? p.eaM.clone() : now.clone();
            if (p.mine != null && p.eaM != null) {
                if (Math.abs(now.ty - p.mine.ty) > 0.01) {
                    m.ty = now.ty;
                }
                if (Math.abs(now.tx - p.mine.tx) > 0.01) {
                    m.tx = now.tx;
                }
                if (Math.abs(now.a - p.mine.a) > 0.0001 || Math.abs(now.d - p.mine.d) > 0.0001) {
                    m.a = now.a;
                    m.d = now.d;
                }
            } else {
                m = now.clone();
            }
            p.eaM = m;
            if (p.name == "ScorePanel") {
                p.eaRight = rightSide(p);
            }
            eaLayouts++;
            if (late) {
                lateFixes++;
            }
            if (tl != null) {
                // which of the game's values changed (a tween moves y only)
                var what:String = p.mine == null ? "" : (Math.abs(now.tx - p.mine.tx) > 0.01 ? "x" : "") +
                    (Math.abs(now.ty - p.mine.ty) > 0.01 ? "y" : "") +
                    (Math.abs(now.a - p.mine.a) > 0.0001 || Math.abs(now.d - p.mine.d) > 0.0001 ? "s" : "");
                note("lay " + p.name + "(" + layTag + (what != "" ? " " + what : "") + ")", getTimer());
            }
            if (p.name == "ShaperPanel" && (m.tx > W / 2) != swap) {
                // the corner, from the game's layout of the shaper panel (the start applies before its first layout;
                // ShaperPanel.SwapCorners lays it out again): everything again for that corner (apply reads it)
                reapply(code, "corner", getTimer());
                return;
            }
            place(p);
        }

        private function onRender(e:Event):void {
            if (off || !applied) {
                return;
            }
            try {
                var t1:int = getTimer();
                for each (var p:Object in parts) {
                    if (p.o == e.currentTarget && p.listening && !same(p.o.transform.matrix, p.mine)) {
                        layTag = "r";
                        retake(p, false);
                    }
                }
                costSum += getTimer() - t1;
            } catch (err:Error) {
                fail("render", err);
            }
        }

        // the chat's slide and the paused line move themselves: checked at the end of every frame (two numbers each;
        // a CLIK component's scaleX getter answers its own field, not the matrix we wrote: never compared)
        // At the start also: the first application (the frame the shaper panel came), the parts that came in this frame
        // and, for START_CHECK_MS, every part (a layout of the game's outside RENDER is put right before the frame is drawn).
        private function onExit(e:Event):void {
            if (off) {
                return;
            }
            try {
                var now:int = getTimer();
                if (panel != null && !started && !ended && panel.stage != null) {
                    start(now, "exit");
                }
                if (!applied) {
                    return;
                }
                if (scanPending) {
                    rescan();
                }
                if (now < checkUntil) {
                    layTag = "x";
                    checkAll(false);
                }
                if (chat != null && chat.listening && chat.mine != null) {
                    var o:DisplayObject = chat.o;
                    if (Math.abs(o.y - chat.mine.ty) > 0.06 || Math.abs(o.x - chat.mine.tx) > 0.06) {
                        retake(chat, false);
                        exitFixes++;
                    }
                }
                if (pause != null && pause.mine != null && pause.o.visible) {
                    var l:DisplayObject = pause.o;
                    if (Math.abs(l.y - pause.mine.ty) > 0.06 || Math.abs(l.x - pause.mine.tx) > 0.06) {
                        pause.theirs = l.transform.matrix;
                        placePause();
                        pauseFixes++;
                    }
                }
            } catch (err:Error) {
                fail("exit", err);
            }
        }

        // late: at the frame's start (the game's layout was drawn once); at its end (onExit) it is caught in time
        private function checkAll(late:Boolean):void {
            if (!globalsHold()) {
                applyGlobals();
                for each (var q:Object in parts) {
                    if (q.kind == "D") {
                        invalidatePart(q);
                    }
                }
            }
            for each (var p:Object in parts) {
                if (!p.listening || p.o.stage == null) {
                    continue;
                }
                if (!same(p.o.transform.matrix, p.mine)) {
                    retake(p, late);
                }
            }
        }

        // a part that came later (a movie loaded after the HUD, a part added to its canvas)
        private function rescan():void {
            scanPending = false;
            if (!applied) {
                return;
            }
            var before:Object = pause;
            mapParts();
            listenParts();
            for each (var p:Object in parts) {
                if (!p.taken) {
                    takeOn(p);
                    if (tl != null) {
                        note("scan " + p.name, getTimer());
                    }
                }
            }
            if (pause != before) {
                placePause();
            }
        }

        private function onResize(e:Event):void {
            resized = true;
        }

        // a new view on a front-end canvas: the match's end screen; undo before it lays itself out
        private function onEndAdded(e:Event):void {
            try {
                var t:DisplayObject = e.target as DisplayObject;
                if (!applied || t == null || t.parent == null || endCanvases.indexOf(t.parent) < 0) {
                    return;
                }
                if (getTimer() - tFound < END_GRACE_MS) {
                    // the match's start (the class now applies while the game still changes screens): not the end
                    if (tl != null) {
                        note("front " + t.parent.name + ":" + short(getQualifiedClassName(t)), getTimer());
                    }
                    return;
                }
                var u:String = undo();
                ended = true;
                if (debug) {
                    log("end: " + t.parent.name + " got " + short(getQualifiedClassName(t)) + "; undo: " + u + " | " +
                        counts());
                }
            } catch (err:Error) {
                fail("end", err);
            }
        }

        private function undo():String {
            var out:Array = [];
            try {
                if (stageRef != null) {
                    stageRef.removeEventListener(Event.RESIZE, onResize);
                }
                removeEventListener(Event.EXIT_FRAME, onExit);
                for each (var ec:DisplayObject in endCanvases) {
                    ec.removeEventListener(Event.ADDED, onEndAdded);
                }
                for each (var sv:DisplayObject in scanCanvases) {
                    sv.removeEventListener(Event.ADDED, onPartAdded);
                }
                for each (var ld:Loader in loaders) {
                    ld.contentLoaderInfo.removeEventListener(Event.COMPLETE, onLoaded);
                }
            } catch (e0:Error) {
            }
            loaders = [];
            scanPending = false;
            unwatchMinimap();
            if (!applied) {
                for each (var p0:Object in parts) {
                    detach(p0);
                }
                return "nothing applied";
            }
            applied = false;
            var n:int = 0;
            for each (var cv:Object in origCanvas) {
                cv.o.scaleX = cv.sx;
                cv.o.scaleY = cv.sy;
                n++;
            }
            origCanvas = [];
            out.push("canvases " + n);
            var r:int = 0;
            for (var i:int = 0; i < origRes.length; i++) {
                var o:Array = origRes[i];
                if (o != null && d != 1) {
                    sc.saveResolution(RES_NAMES[i], o[1], o[2], true);
                    r++;
                }
            }
            out.push("descriptors " + r);
            var cur:Object = sc.currentStageResolution;
            if (cur != null && stageRef != null) {
                cur.update(stageRef.stageWidth, stageRef.stageHeight);
            }
            var m:int = 0;
            for each (var q:Object in parts) {
                detach(q);
                if (q.eaM != null && q.mine != null) {
                    q.o.transform.matrix = q.eaM;
                    if (q.name == "ScorePanel" && !isNaN(q.eaRight)) {
                        try {
                            Object(q.o).mcRightSide.x = q.eaRight;
                        } catch (e4:Error) {
                        }
                    }
                    m++;
                }
                q.eaM = null;
                q.mine = null;
                q.taken = false;
                if (q.kind == "D") {
                    invalidatePart(q);
                }
            }
            out.push("parts " + m);
            if (pause != null && pause.mine != null && pause.theirs != null) {
                pause.o.transform.matrix = pause.theirs;
            }
            if (pause != null) {
                pause.mine = null;
                pause.theirs = null;
            }
            F = null;
            return out.join(", ");
        }

        private function gone(reason:String):void {
            var s:String = counts();
            var u:String = undo();
            if (debug) {
                try {
                    stageRef.removeEventListener(MouseEvent.MOUSE_DOWN, onDown, true);
                } catch (e0:Error) {
                }
                log("gone #" + finds + " (" + reason + ") after " + ((getTimer() - tFound) / 1000).toFixed(1) +
                    " s; undo: " + u + " | " + s + " | hits " + hits.join(" "));
            }
            hits = [];
            panel = null;
            parts = [];
            canvases = [];
            endCanvases = [];
            scanCanvases = [];
            tl = null;
            lsObj = null;
            pause = null;
            chat = null;
            goneAt = getTimer();
            frontPending = true;
        }

        // ---- the debug lines ----

        // (debug) the start's timeline: each event "+<ms>ms/f<frames>" after the shaper panel was added (f0: the same
        // frame); the loading screen (the game's LoadingScreen, on any canvas) and the hud canvas's visibility
        private function openTimeline(f:DisplayObject, now:int, how:String):void {
            tl = [];
            tlSeen = {};
            fFound = frameNo;
            tApply = -1;
            lsObj = null;
            lsM = null;
            lsGoneAt = -1;
            hudVis = hudCanvas != null && hudCanvas.visible ? 1 : 0;
            var where:String = "none";
            if (container != null) {
                for (var i:int = 0; i < container.numChildren && lsObj == null; i++) {
                    var cv:DisplayObjectContainer = container.getChildAt(i) as DisplayObjectContainer;
                    if (cv != null) {
                        lsObj = findClass(cv, "LoadingScreen", 3);
                        if (lsObj != null) {
                            where = cv.name + " " + (shown(lsObj) ? "shown" : "hidden");
                        }
                    }
                }
            }
            if (lsObj == null && lsLeftAt >= 0 && now - lsLeftAt < TIMELINE_MAX_MS) {
                where = "left " + (now - lsLeftAt) + "ms/f" + (frameNo - lsLeftF) + " before";
            }
            var m:Matrix = f.transform.matrix;
            note("found(" + how + ") hud " + hudVis + " panel " + (f.visible ? 1 : 0) + " at " + Math.round(m.tx) + "/" +
                Math.round(m.ty) + " s" + m.a.toFixed(2) + " loading " + where, now);
        }

        private function onLsRemoved(e:Event):void {
            try {
                var t:DisplayObjectContainer = e.target as DisplayObjectContainer;
                if (short(getQualifiedClassName(e.target)) == "LoadingScreen" || (t != null && t.numChildren > 0 &&
                        short(getQualifiedClassName(t.getChildAt(0))) == "LoadingScreen")) {
                    lsLeftAt = getTimer();
                    lsLeftF = frameNo;
                    if (tl != null) {
                        note("loading removed", lsLeftAt);
                    }
                }
            } catch (err:Error) {
            }
        }

        private function note(ev:String, now:int):void {
            if (tl == null || tl.length >= 60) {
                return;
            }
            if (ev.indexOf("lay ") == 0) {
                var key:String = ev.split("(")[0];
                if (tlSeen[key]) {
                    return;   // a part's first layout only
                }
                tlSeen[key] = true;
            }
            tl.push(ev + "+" + (now - tFound) + "ms/f" + (frameNo - fFound));
        }

        // (debug, each frame while the timeline is open) the loading screen leaving, the hud canvas shown or hidden;
        // the timeline is logged 2 s after both the application and the loading screen's end (with the layout line)
        private function watchStart(now:int):void {
            var hv:int = hudCanvas != null && hudCanvas.visible ? 1 : 0;
            if (hv != hudVis) {
                hudVis = hv;
                note("hud " + hv, now);
            }
            if (lsObj != null && lsGoneAt < 0 && !shown(lsObj)) {
                lsGoneAt = now;
                note("loading gone" + (lsM != null && !same(lsObj.transform.matrix, lsM) ? " (moved)" : ""), now);
            }
            if (now - tFound < TIMELINE_MAX_MS && (tApply < 0 || (lsObj != null && lsGoneAt < 0) ||
                    now - Math.max(tApply, lsGoneAt) < REPORT_AFTER_MS)) {
                return;
            }
            var line:String = "timeline #" + finds + " " + tl.join(" ");
            tl = null;
            if (applied && reportAt == -1) {
                reportAt = 0;
                log("layout #" + applies + " (" + reportReason + ") " + rects() + " | " + line);
            } else {
                log(line);
            }
        }

        private function shown(o:DisplayObject):Boolean {
            if (o.stage == null) {
                return false;
            }
            for (var x:DisplayObject = o; x != null && x != stageRef; x = x.parent) {
                if (!x.visible || x.alpha <= 0) {
                    return false;
                }
            }
            return true;
        }

        private function findClass(o:DisplayObjectContainer, cls:String, depth:int):DisplayObject {
            for (var i:int = 0; i < o.numChildren; i++) {
                var ch:DisplayObject = o.getChildAt(i);
                if (ch is Loader) {
                    try {
                        ch = Loader(ch).content;
                    } catch (e:Error) {
                        ch = null;
                    }
                    if (ch == null) {
                        continue;
                    }
                }
                if (short(getQualifiedClassName(ch)) == cls) {
                    return ch;
                }
                if (depth > 1 && ch is DisplayObjectContainer) {
                    var r:DisplayObject = findClass(ch as DisplayObjectContainer, cls, depth - 1);
                    if (r != null) {
                        return r;
                    }
                }
            }
            return null;
        }

        // (debug only) where a click landed: the HUD part above its target, the target's class and name
        private function onDown(e:MouseEvent):void {
            try {
                if (hits.length >= 24) {
                    return;
                }
                var t:DisplayObject = e.target as DisplayObject;
                var part:String = "world";
                for (var x:DisplayObject = t; x != null && x != container; x = x.parent) {
                    var n:String = partName(x);
                    if (n != "") {
                        part = n;
                        break;
                    }
                }
                var tn:String = t != null ? short(getQualifiedClassName(t)) + ":" + t.name : "?";
                hits.push(((getTimer() - tFound) / 1000).toFixed(1) + "@" + Math.round(e.stageX) + "," +
                    Math.round(e.stageY) + "=" + part + "(" + tn + ")");
            } catch (err:Error) {
            }
        }

        private function caps():String {
            var out:Array = [];
            for (var k:String in F) {
                if (F[k] < 1) {
                    out.push(k + " " + Number(F[k]).toFixed(3));
                }
            }
            return out.length > 0 ? out.join(", ") : "none";
        }

        private function counts():String {
            return "applies " + applies + ", game layouts " + eaLayouts + " (late " + lateFixes + "), chat " +
                exitFixes + ", pause line " + pauseFixes + "; cost avg " + (costN > 0 ? (costSum / costN).toFixed(3) :
                "-") + " ms max " + costMax + " ms over " + costN + " frames; apply " + applyMs + " ms; minimap rect " +
                mmSends + " sends, last " + (mmLast != "" ? mmLast : "-");
        }

        // every part's rectangle on the screen and its scale there
        private function rects():String {
            var out:Array = [];
            for each (var p:Object in parts) {
                if (p.o.stage == null) {
                    continue;
                }
                var b:Rectangle = p.o.getBounds(stageRef);
                var m:Matrix = p.o.transform.concatenatedMatrix;
                out.push(p.name + " " + Math.round(b.x) + "," + Math.round(b.y) + " " + Math.round(b.width) + "x" +
                    Math.round(b.height) + " s" + m.a.toFixed(3) + (p.o.visible ? "" : " hid"));
            }
            if (pause != null && pause.o.stage != null) {
                var pm:Matrix = pause.o.transform.concatenatedMatrix;
                out.push("PauseLine " + Math.round(pm.tx) + "," + Math.round(pm.ty) + " s" + pm.a.toFixed(3));
            }
            if (mmLast != "") {
                out.push("MinimapRect " + mmLast + " (" + mmSends + ")");
            }
            return out.join("; ");
        }

        private function frontCheck():String {
            var out:Array = [];
            if (container != null) {
                for (var i:int = 0; i < container.numChildren; i++) {
                    var cv:DisplayObject = container.getChildAt(i);
                    if (cv.scaleX != 1 || CANVASES.indexOf(cv.name) >= 0) {
                        out.push(cv.name + " " + cv.scaleX.toFixed(3));
                    }
                }
            }
            for (var j:int = 0; j < RES_NAMES.length; j++) {
                var srd:Object = sc.getSavedResolution(RES_NAMES[j]);
                if (srd != null && srd != sc.currentStageResolution) {
                    out.push(RES_NAMES[j] + "=" + srd.resX + "x" + srd.resY);
                }
            }
            var cur:Object = sc.currentStageResolution;
            if (cur != null && stageRef != null) {
                out.push("current " + cur.resX + "x" + cur.resY + " stage " + stageRef.stageWidth + "x" +
                    stageRef.stageHeight);
            }
            return out.join(", ");
        }
    }
}
