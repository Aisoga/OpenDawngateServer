// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 the OpenDawngateServer contributors.
//
// The new players' sprouts on the match's scoreboard: the same mark as in the custom game lobby, behind the names of the
// players who were new and visible in the lobby's last state before the start.
//
// The names stay in this class (static, so they outlive the lobby's screen): a match opens no connection to the server
// and asks the game for nothing. LobbyReady hands them over at every lobby.state and tells when the lobby's screen goes;
// from then on this class looks once a second for the scoreboard (maxis.Hud.Scoreboard under the canvas "hud3", as the
// power levels' class does) and, while it is open, puts the marks on the rows with those names.
//
// The screen goes at the start of the match, but also when the player leaves the lobby or only opens another menu page:
// the client takes the lobby's screen down at every page. So the names stay however long the player is elsewhere, and
// the match may start meanwhile. They go when the scoreboard has been there and the main menu is back after it, and a
// new lobby's state replaces them. When the player's place in the lobby ends without a match (left, kicked, the lobby
// closed) the server says so (lobby.left) and LobbyReady hands over none. If the connection is down at that moment the
// names stay, and a game from the queue after it can show the mark of someone from that lobby. A client started anew has
// no names.
//
// The main menu's movie is what tells the menus from a match: the client builds it for the menus alone and takes it down
// for a match, before shaper select. This class looks at every frame whether it is still there and tells LobbyReady once
// when it isn't (menusGone), so that its connection, open on the other pages too, ends before a match.
//
// The mark is 16 units, 4 behind the end of the name, and never reaches past the name's column; in a match with power
// levels the column ends where their number begins (PowerBoard: the row's child POWER_NAME). A long name's field ends
// at the mark.
//
// Failure-isolated: the first exception takes everything off and switches the class off for the session.
package {
    import flash.display.DisplayObject;
    import flash.display.DisplayObjectContainer;
    import flash.display.Loader;
    import flash.display.Stage;
    import flash.events.Event;
    import flash.events.EventDispatcher;
    import flash.text.TextField;
    import flash.utils.getDefinitionByName;
    import flash.utils.getQualifiedClassName;
    import flash.utils.getTimer;

    import opendawngate.Sprout;

    public class NewBoard {
        private static const INJECTOR:String = "com.gravity.framework.core.inject.GInjector";
        private static const STAGE_CONTROLLER:String = "com.gravity.framework.core.IStageController";
        private static const SCOREBOARD:String = "maxis.Hud.Scoreboard";
        private static const HIT_TEST:String = "scaleform.gfx.InteractiveObjectEx";
        private static const HUD_NAME:String = "hud3";
        private static const MENU_CLASS:String = "maxis::MainMenuUI";
        private static const POWER_NAME:String = "dgPower"; // PowerBoard's number in a row
        private static const LOOK_EVERY:int = 1000;    // ms between looks for the board or the menu
        private static const DRAW_EVERY:int = 250;     // ms between draws while the board is open
        private static const NODES:int = 6000;         // display objects looked at in one search
        private static const HUD_DEPTH:int = 3;        // levels under the stage searched for the canvas
        private static const BOARD_DEPTH:int = 4;      // levels under the canvas searched for the board
        private static const MENU_DEPTH:int = 4;       // levels under the stage searched for the menu's loader
        // a row's places, in its own units
        private static const SIZE:int = 16;
        private static const GAP:int = 4;
        private static const TOP:int = 11;
        private static const NAME_END:int = 292;       // the name's field ends here
        private static const POWER_END:int = 246;      // or here, before a power level's number
        private static const PARKED_Y:int = 640;       // rows without a player are below this
        private static const MEASURE:int = 600;        // a field wide enough for every name

        private static var names:Object = {};          // the visible new players' names
        private static var any:Boolean = false;
        private static var off:Boolean = false;        // an exception: no more marks in this session

        private var frames:EventDispatcher;            // whose frames this class runs on, while it waits or draws
        private var menusGone:Function;                // LobbyReady's: a match begins (or the player logged out)
        private var running:Boolean = false;
        private var menu:Loader = null;                // the main menu's, while the menus are up
        private var inMenus:Boolean = false;           // menusGone is still to be told
        private var played:Boolean = false;            // a match's board was there since the lobby's screen went
        private var lastLook:int = 0;
        private var lastDraw:int = 0;
        private var stageRef:Stage = null;
        private var boardClass:Class = null;
        private var nodes:int = 0;
        private var board:Object = null;
        private var rows:Object = {};                  // a row's name -> {row, field, mark, text, width: the name's}

        public function NewBoard(frames:EventDispatcher, menusGone:Function) {
            this.frames = frames;
            this.menusGone = menusGone;
        }

        // the lobby's visible new players, at every change
        public function setNames(list:Array):void {
            names = {};
            any = list.length > 0;
            for each (var n:String in list) {
                names[n] = true;
            }
        }

        // the lobby's screen has gone: another page, or a match
        public function wait():void {
            if (off) {
                menusGone(); // nobody would see the match begin
                return;
            }
            menu = null;
            inMenus = true;
            played = false;
            lastLook = getTimer();
            if (!running) {
                running = true;
                frames.addEventListener(Event.ENTER_FRAME, onFrame, false, 0, false);
            }
        }

        // the lobby's screen is there: the names stay until its state comes
        public function rest():void {
            inMenus = false;
            menu = null;
            if (!running) {
                return;
            }
            running = false;
            frames.removeEventListener(Event.ENTER_FRAME, onFrame);
            try {
                letGo();
            } catch (err:Error) {
                off = true;
            }
        }

        private function forget():void {
            names = {};
            any = false;
            rest();
        }

        private function onFrame(e:Event):void {
            try {
                frame();
            } catch (err:Error) {
                off = true;
                leaveMenus();
                forget();
            }
        }

        private function leaveMenus():void {
            menu = null;
            if (inMenus) {
                inMenus = false;
                menusGone();
            }
        }

        private function frame():void {
            var now:int = getTimer();
            if (inMenus) {
                if (menu == null) { // the first frame
                    menu = findMenu();
                }
                if (menu == null || menu.stage == null || menu.content == null) {
                    leaveMenus();
                }
            }
            if (!any && !inMenus) {
                rest();
                return;
            }
            if (now - lastLook >= LOOK_EVERY) {
                lastLook = now;
                if (board != null && board.stage == null) {
                    letGo();
                }
                if (board == null) {
                    look();
                    if (!running) {
                        return;
                    }
                }
            }
            if (board != null && board.visible && now - lastDraw >= DRAW_EVERY) {
                lastDraw = now;
                draw();
            }
        }

        private function findStage():Boolean {
            if (stageRef == null) {
                var sc:Object = getDefinitionByName(INJECTOR).getInstance(getDefinitionByName(STAGE_CONTROLLER) as Class);
                if (sc == null || sc.stage == null) {
                    return false;
                }
                boardClass = getDefinitionByName(SCOREBOARD) as Class;
                stageRef = sc.stage as Stage;
            }
            return true;
        }

        private function findMenu():Loader {
            nodes = 0;
            return findStage() ? search(stageRef, MENU_DEPTH, isMenu) as Loader : null;
        }

        private function look():void {
            if (!findStage()) {
                return;
            }
            nodes = 0;
            var hud:DisplayObject = search(stageRef, HUD_DEPTH, isHud);
            if (hud != null) {
                board = search(hud as DisplayObjectContainer, BOARD_DEPTH, isBoard);
                if (board != null) {
                    played = true;
                    leaveMenus(); // a match, whatever became of the menu
                    board.addEventListener(Event.REMOVED_FROM_STAGE, onBoardGone, false, 0, false);
                    return;
                }
            }
            if (played && findMenu() != null) {
                forget();
            }
        }

        // breadth-first under `root` to `depth` levels: the first object `test` takes, or null
        private function search(root:DisplayObjectContainer, depth:int, test:Function):DisplayObject {
            var level:Array = [root];
            for (; depth > 0 && level.length > 0; depth--) {
                var next:Array = [];
                for each (var c:DisplayObjectContainer in level) {
                    for (var i:int = 0; i < c.numChildren; i++) {
                        var o:DisplayObject = c.getChildAt(i);
                        if (o == null) {
                            continue;
                        }
                        if (++nodes > NODES) {
                            return null;
                        }
                        if (test(o)) {
                            return o;
                        }
                        if (o is DisplayObjectContainer) {
                            next.push(o);
                        }
                    }
                }
                level = next;
            }
            return null;
        }

        private function isHud(o:DisplayObject):Boolean {
            return o.name == HUD_NAME && o is DisplayObjectContainer;
        }

        private function isBoard(o:DisplayObject):Boolean {
            return o is boardClass;
        }

        private function isMenu(o:DisplayObject):Boolean {
            var ld:Loader = o as Loader;
            return ld != null && ld.content != null && getQualifiedClassName(ld.content) == MENU_CLASS;
        }

        private function onBoardGone(e:Event):void {
            try {
                letGo();
            } catch (err:Error) {
                off = true;
                forget();
            }
        }

        private function letGo():void {
            if (board == null) {
                return;
            }
            var b:Object = board;
            board = null;
            b.removeEventListener(Event.REMOVED_FROM_STAGE, onBoardGone);
            for (var k:int = 0; k < 10; k++) {
                clear(rowKey(k));
            }
        }

        private function draw():void {
            for (var k:int = 0; k < 10; k++) {
                var row:Object = board[rowKey(k)];
                var field:TextField = row != null ? row.mcName as TextField : null;
                if (field != null && row.visible && row.y < PARKED_Y && names[trim(field.text)] === true) {
                    put(rowKey(k), row, field);
                } else {
                    clear(rowKey(k));
                }
            }
        }

        private static function rowKey(k:int):String {
            return k < 5 ? "mcBlue" + k : "mcRed" + (k - 5);
        }

        private function put(key:String, row:Object, field:TextField):void {
            var r:Object = rows[key];
            if (r == null) {
                r = {row: row, field: field, mark: new Sprout(SIZE), text: null, width: 0};
                rows[key] = r;
                r.mark.y = TOP;
                row.addChild(r.mark);
                getDefinitionByName(HIT_TEST)["setHitTestDisable"](r.mark, true);
            }
            if (r.text != field.text) { // the whole name on one line, however narrow its field is now
                var was:Number = field.width;
                field.width = MEASURE;
                r.width = field.textWidth;
                field.width = was;
                r.text = field.text;
            }
            var end:Number = row.getChildByName(POWER_NAME) != null ? POWER_END : NAME_END;
            var left:Number = field.getBounds(row as DisplayObject).x;
            var x:Number = Math.min(left + 2 + r.width + GAP, end - SIZE);
            var width:Number = (x < end - SIZE ? end : x) - left;
            if (Math.abs(field.width - width) >= 0.5) {
                field.width = width;
            }
            if (r.mark.x != x) {
                r.mark.x = x;
            }
        }

        // the row as it was: the name's field reaches to its end again
        private function clear(key:String):void {
            var r:Object = rows[key];
            if (r == null) {
                return;
            }
            delete rows[key];
            if (r.mark.parent != null) {
                r.mark.parent.removeChild(r.mark);
            }
            r.field.width = (r.row.getChildByName(POWER_NAME) != null ? POWER_END : NAME_END) - r.field.getBounds(r.row).x;
        }

        private static function trim(s:String):String {
            var a:int = 0;
            var b:int = s.length;
            while (a < b && s.charCodeAt(a) <= 32) {
                a++;
            }
            while (b > a && s.charCodeAt(b - 1) <= 32) {
                b--;
            }
            return s.substring(a, b);
        }
    }
}
